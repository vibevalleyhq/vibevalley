package widgets

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ToastLabels provides injectable localized labels for ToastStack.
type ToastLabels struct {
	DismissLabel string
}

// ToastItem represents one notification toast managed by ToastStack.
type ToastItem struct {
	ID          string
	Title       string
	Body        string
	Tone        design.TagTone
	CreatedAt   time.Time
	Duration    time.Duration
	ActionLabel string
	OnAction    func()
}

// ToastStack manages transient notifications with reactive repaint and clock-based expiry.
type ToastStack struct {
	mu           sync.Mutex
	items        []ToastItem
	timers       map[string]*time.Timer
	nextID       uint64
	rev          *myui.Signal[uint64]
	labels       ToastLabels
	onInvalidate func()
}

// NewToastStack creates an empty reactive ToastStack.
func NewToastStack() *ToastStack {
	return &ToastStack{
		rev:    myui.NewSignal[uint64](1),
		timers: map[string]*time.Timer{},
	}
}

func (ts *ToastStack) ensureInitLocked() {
	if ts.rev == nil {
		ts.rev = myui.NewSignal[uint64](1)
	}
	if ts.timers == nil {
		ts.timers = map[string]*time.Timer{}
	}
}

// Rev returns the reactive revision signal bumped on every Push, Dismiss, and Prune.
func (ts *ToastStack) Rev() *myui.Signal[uint64] {
	ts.mu.Lock()
	ts.ensureInitLocked()
	rev := ts.rev
	ts.mu.Unlock()
	return rev
}

// SetLabels configures localized labels for ToastStack controls.
func (ts *ToastStack) SetLabels(labels ToastLabels) {
	ts.mu.Lock()
	ts.labels = labels
	ts.mu.Unlock()
}

// SetOnInvalidate registers a callback (e.g. host.Update / shell.WakeFromBackground) invoked
// when a toast expires asynchronously from a timer or changes state.
func (ts *ToastStack) SetOnInvalidate(fn func()) {
	ts.mu.Lock()
	ts.onInvalidate = fn
	ts.mu.Unlock()
}

func (ts *ToastStack) bumpUI() {
	ts.mu.Lock()
	ts.ensureInitLocked()
	rev := ts.rev
	cb := ts.onInvalidate
	ts.mu.Unlock()
	rev.Update(func(v uint64) uint64 { return v + 1 })
	if cb != nil {
		cb()
	}
}

// Push adds a toast notification and returns its assigned ID.
func (ts *ToastStack) Push(now time.Time, title, body string, tone design.TagTone, duration time.Duration) string {
	return ts.PushWithAction(now, title, body, tone, duration, "", nil)
}

// PushWithAction adds a toast notification with an optional inline action button (such as Undo)
// and returns its assigned ID. Clicking the action button dismisses the toast and invokes onAction once.
func (ts *ToastStack) PushWithAction(now time.Time, title, body string, tone design.TagTone, duration time.Duration, actionLabel string, onAction func()) string {
	if duration <= 0 {
		duration = 4 * time.Second
	}
	actionLabel = strings.TrimSpace(actionLabel)
	ts.mu.Lock()
	ts.ensureInitLocked()
	ts.nextID++
	id := "toast-" + itoa(ts.nextID)
	ts.items = append(ts.items, ToastItem{
		ID:          id,
		Title:       title,
		Body:        body,
		Tone:        tone,
		CreatedAt:   now,
		Duration:    duration,
		ActionLabel: actionLabel,
		OnAction:    onAction,
	})
	ts.timers[id] = time.AfterFunc(duration, func() {
		ts.mu.Lock()
		delete(ts.timers, id)
		removed := ts.pruneLocked(time.Now())
		cb := ts.onInvalidate
		ts.mu.Unlock()
		if removed > 0 && cb != nil {
			cb()
		}
	})
	rev := ts.rev
	cb := ts.onInvalidate
	ts.mu.Unlock()

	rev.Update(func(v uint64) uint64 { return v + 1 })
	if cb != nil {
		cb()
	}
	return id
}

// TriggerAction removes the toast with id and invokes its OnAction callback at most once.
func (ts *ToastStack) TriggerAction(id string) bool {
	ts.mu.Lock()
	ts.ensureInitLocked()
	var fn func()
	found := false
	for i := range ts.items {
		if ts.items[i].ID == id {
			fn = ts.items[i].OnAction
			ts.items = append(ts.items[:i], ts.items[i+1:]...)
			found = true
			break
		}
	}
	if t, ok := ts.timers[id]; ok {
		t.Stop()
		delete(ts.timers, id)
	}
	ts.mu.Unlock()
	if found {
		ts.bumpUI()
		if fn != nil {
			fn()
		}
	}
	return found
}

// Dismiss removes a toast by ID and triggers an immediate reactive repaint.
func (ts *ToastStack) Dismiss(id string) bool {
	ts.mu.Lock()
	ts.ensureInitLocked()
	found := false
	for i := range ts.items {
		if ts.items[i].ID == id {
			ts.items = append(ts.items[:i], ts.items[i+1:]...)
			found = true
			break
		}
	}
	if t, ok := ts.timers[id]; ok {
		t.Stop()
		delete(ts.timers, id)
	}
	ts.mu.Unlock()
	if found {
		ts.bumpUI()
	}
	return found
}

func (ts *ToastStack) pruneLocked(now time.Time) int {
	ts.ensureInitLocked()
	kept := ts.items[:0]
	removed := 0
	for _, item := range ts.items {
		if item.Duration > 0 && now.Sub(item.CreatedAt) >= item.Duration {
			removed++
			if t, ok := ts.timers[item.ID]; ok {
				t.Stop()
				delete(ts.timers, item.ID)
			}
			continue
		}
		kept = append(kept, item)
	}
	ts.items = kept
	return removed
}

// Prune removes toasts whose Duration has elapsed relative to now.
// Must be called on the UI thread (or in tests); background expiry timers use pruneLocked + onInvalidate.
func (ts *ToastStack) Prune(now time.Time) int {
	ts.mu.Lock()
	removed := ts.pruneLocked(now)
	rev := ts.rev
	ts.mu.Unlock()
	if removed > 0 {
		rev.Update(func(v uint64) uint64 { return v + 1 })
	}
	return removed
}

// Items returns a copy of currently visible toasts.
func (ts *ToastStack) Items() []ToastItem {
	ts.mu.Lock()
	out := make([]ToastItem, len(ts.items))
	copy(out, ts.items)
	ts.mu.Unlock()
	return out
}

// Render renders active toasts stacked at the bottom-right corner of the window,
// reactively subscribed to ToastStack's revision signal.
func (ts *ToastStack) Render(p design.Palette) myui.Element {
	rev := ts.Rev()
	return myui.Column().Role(myui.RoleStatus).Style(
		style.Position(style.Absolute),
		style.Right(16),
		style.Bottom(16),
		style.Gap(8),
		style.ZIndex(2000),
	).Children(func() {
		myui.Dynamic(func() {
			_ = rev.Get()
			now := myui.Current().Now()
			ts.mu.Lock()
			ts.pruneLocked(now)
			items := make([]ToastItem, len(ts.items))
			copy(items, ts.items)
			dismissLabel := ts.labels.DismissLabel
			ts.mu.Unlock()
			if len(items) == 0 {
				return
			}
			if dismissLabel == "" {
				dismissLabel = "Dismiss"
			}
			for _, item := range items {
				it := item
				_, fg := p.TagColors(it.Tone)
				toastIcon := "info"
				switch it.Tone {
				case design.TagToneOk:
					toastIcon = "ticked"
				case design.TagToneBad:
					toastIcon = "cross"
				case design.TagToneWait:
					toastIcon = "warn"
				}
				design.FloatingCard(p, func() {
					cardWidth := float32(320)
					if it.ActionLabel != "" && it.OnAction != nil {
						cardWidth = 356
					}
					myui.Row().Style(style.Padding(10), style.Gap(8), style.Width(cardWidth), style.Align(style.Center)).Children(func() {
						design.Icon(toastIcon, 14, fg)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(it.Title).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.SizeSM.Size),
								style.LineHeight(design.DefaultTypography.SizeSM.LineHeight),
								style.FontWeight(design.FontWeightMedium),
								style.SingleLine(true),
								style.TextColor(p.Ink),
							)
							if it.Body != "" {
								myui.Text(it.Body).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(design.DefaultTypography.SizeXS.Size),
									style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
									style.MaxLines(2),
									style.TextColor(p.Muted),
								)
							}
						})
						if it.ActionLabel != "" && it.OnAction != nil {
							myui.ButtonBase().
								Label(it.ActionLabel).
								Style(
									style.Height(24),
									style.PaddingX(8),
									style.NoShrink(true),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(design.DefaultRadii.SM),
									style.Background(p.Accent.Alpha(0.10)),
									style.BorderWidth(1),
									style.BorderColor(p.Accent.Alpha(0.35)),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Accent.Alpha(0.18))),
									style.Pressed(style.Opacity(0.86)),
								).
								OnClick(func() {
									ts.TriggerAction(it.ID)
								}).
								Children(func() {
									myui.Text(it.ActionLabel).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(design.DefaultTypography.SizeXS.Size),
										style.FontWeight(design.FontWeightRegular),
										style.TextColor(p.Accent),
										style.SingleLine(true),
									)
								})
						}
						design.IconButton("close", dismissLabel, false, p).OnClick(func() {
							ts.Dismiss(it.ID)
						})
					})
				}).Style(design.DefaultMotion.Transition(design.MotionNormal, design.DefaultMotion.Out, func(tr *myui.Transition) {
					tr.Opacity = true
					tr.Pose = true
					tr.Position = true
				}))
			}
		})
	})
}

// ModalOptions configures a ModalDialog registered in a LayerStack.
type ModalOptions struct {
	ID             string
	Title          string
	CloseLabel     string
	Width          float32
	CloseOnEscape  bool
	CloseOnOutside bool
	OnClose        func()
	Body           func()
	Footer         func()
}

// ModalDialog renders an accessible `paper` modal dialog backed by MyGo's headless myui.DialogBase
// and coordinated with design.LayerStack.
func ModalDialog(p design.Palette, stack *design.LayerStack, open *myui.Signal[bool], opts ModalOptions) myui.Element {
	if opts.ID == "" {
		opts.ID = "modal-dialog"
	}
	if opts.Width <= 0 {
		opts.Width = 480
	}
	closeLabel := opts.CloseLabel
	if closeLabel == "" {
		closeLabel = "Close"
	}
	return myui.Box().Children(func() {
		if open == nil {
			return
		}
		if stack != nil {
			myui.Watch(func() bool { return open.Get() }, func(isOpen, _ bool) {
				if isOpen {
					if !stack.Contains(opts.ID) {
						stack.Push(design.LayerEntry{
							ID:             opts.ID,
							Kind:           design.LayerModal,
							CloseOnEscape:  opts.CloseOnEscape,
							CloseOnOutside: opts.CloseOnOutside,
							TrapFocus:      true,
							OnDismiss: func() {
								open.Set(false)
							},
						})
					}
				} else {
					stack.Remove(opts.ID)
				}
			})
		}
		design.Dialog(open, design.DialogOptions{
			ID:         opts.ID,
			Title:      opts.Title,
			CloseLabel: closeLabel,
			Width:      opts.Width,
			OnClose:    opts.OnClose,
			Body:       opts.Body,
			Footer:     opts.Footer,
		}, p)
	})
}

// PopoverOptions configures a PopoverHost registered in a LayerStack.
type PopoverOptions struct {
	ID             string
	CloseOnEscape  bool
	CloseOnOutside bool
	OnClose        func()
	Content        func() myui.Element
}

// PopoverHost coordinates a popover overlay with design.LayerStack so Escape and outside
// pointer presses reliably dismiss even when focus leaves the trigger or text input.
func PopoverHost(p design.Palette, stack *design.LayerStack, open *myui.Signal[bool], opts PopoverOptions) myui.Element {
	if opts.ID == "" {
		opts.ID = "popover-host"
	}
	return myui.Box().Children(func() {
		myui.Dynamic(func() {
			if open == nil || !open.Get() {
				if stack != nil {
					stack.Remove(opts.ID)
				}
				return
			}
			dismiss := func() {
				open.Set(false)
				if opts.OnClose != nil {
					opts.OnClose()
				}
			}
			z := 1000
			if stack != nil {
				if !stack.Contains(opts.ID) {
					stack.Push(design.LayerEntry{
						ID:             opts.ID,
						Kind:           design.LayerPopover,
						CloseOnEscape:  opts.CloseOnEscape,
						CloseOnOutside: opts.CloseOnOutside,
						OnDismiss:      dismiss,
					})
				}
				z = stack.ZIndexFor(opts.ID)
			}
			myui.Box().Label(opts.ID+"-backdrop").Style(
				style.Position(style.Absolute),
				style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.ZIndex(z),
				style.Background(style.Transparent),
			).OnPointer(func(ev myui.PointerEvent) {
				if ev.Kind != myui.PointerPress || !opts.CloseOnOutside {
					return
				}
				if stack != nil {
					if !stack.HandleOutsideClick(ev.Window.X, ev.Window.Y) {
						stack.DismissByID(opts.ID)
					}
					return
				}
				dismiss()
			}).OnKey(func(ev myui.KeyEvent) bool {
				if ev.Key == myui.KeyEscape {
					if stack != nil {
						return stack.HandleEscape()
					}
					if opts.CloseOnEscape {
						dismiss()
						return true
					}
				}
				return false
			}).Children(func() {
				if opts.Content != nil {
					el := opts.Content()
					if stack != nil {
						stack.UpdateBounds(opts.ID, el.Bounds())
					}
				}
			})
		})
	})
}

// CommandItem defines one actionable entry in CommandPalette.
type CommandItem struct {
	ID       string
	Title    string
	Subtitle string
	Category string
	Icon     string
	Shortcut string
	Keywords []string
	Action   func()
}

// CommandPaletteState holds the reactive open/query/selection state of CommandPalette.
type CommandPaletteState struct {
	Open     *myui.Signal[bool]
	Query    *myui.Signal[string]
	Selected *myui.Signal[int]
}

// NewCommandPaletteState constructs initialized reactive signals for CommandPalette.
func NewCommandPaletteState() *CommandPaletteState {
	return &CommandPaletteState{
		Open:     myui.NewSignal(false),
		Query:    myui.NewSignal(""),
		Selected: myui.NewSignal(0),
	}
}

// FilterCommands ranks and filters items against query using deterministic subsequence scoring.
func FilterCommands(items []CommandItem, query string) []CommandItem {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		out := make([]CommandItem, len(items))
		copy(out, items)
		return out
	}
	type scored struct {
		item  CommandItem
		score int
		idx   int
	}
	matches := make([]scored, 0, len(items))
	for i, it := range items {
		best := fuzzyCommandScore(strings.ToLower(it.Title), q)
		if sub := fuzzyCommandScore(strings.ToLower(it.Subtitle), q); sub > best {
			best = sub - 5
		}
		if cat := fuzzyCommandScore(strings.ToLower(it.Category), q); cat > best {
			best = cat - 8
		}
		for _, kw := range it.Keywords {
			if ks := fuzzyCommandScore(strings.ToLower(kw), q); ks > best {
				best = ks - 4
			}
		}
		if best > 0 {
			matches = append(matches, scored{item: it, score: best, idx: i})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].idx < matches[j].idx
	})
	out := make([]CommandItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	return out
}

func fuzzyCommandScore(haystack, needle string) int {
	if needle == "" || haystack == "" {
		return 0
	}
	if haystack == needle {
		return 1000
	}
	if strings.HasPrefix(haystack, needle) {
		return 800 - len(haystack)
	}
	if idx := strings.Index(haystack, needle); idx >= 0 {
		return 600 - idx*2 - len(haystack)
	}
	hi, ni := 0, 0
	score := 0
	consecutive := 0
	for hi < len(haystack) && ni < len(needle) {
		if haystack[hi] == needle[ni] {
			consecutive++
			score += 20 + consecutive*8
			ni++
		} else {
			consecutive = 0
		}
		hi++
	}
	if ni < len(needle) {
		return 0
	}
	return score
}

// CommandPaletteLabels provides injectable localized labels for CommandPalette.
type CommandPaletteLabels struct {
	Placeholder string
	EmptyText   string
	ClearLabel  string
}

// CommandPalette renders a searchable modal command palette coordinated with design.LayerStack.
func CommandPalette(p design.Palette, stack *design.LayerStack, state *CommandPaletteState, items []CommandItem) myui.Element {
	return CommandPaletteWithLabels(p, stack, state, items, CommandPaletteLabels{})
}

// CommandPaletteWithLabels renders CommandPalette with injectable localized labels,
// AutoFocus + OnTextKey navigation, scrim outside-click dismissal, and scrollable results.
func CommandPaletteWithLabels(p design.Palette, stack *design.LayerStack, state *CommandPaletteState, items []CommandItem, labels CommandPaletteLabels) myui.Element {
	const layerID = "command-palette"
	placeholder := labels.Placeholder
	if placeholder == "" {
		placeholder = "Type a command..."
	}
	emptyText := labels.EmptyText
	if emptyText == "" {
		emptyText = "No matching commands"
	}
	openMemo := myui.NewMemo(func() bool {
		return state != nil && state.Open != nil && state.Open.Get()
	})
	if stack != nil {
		myui.Watch(openMemo.Get, func(open, _ bool) {
			if !open {
				stack.Remove(layerID)
				return
			}
			if !stack.Contains(layerID) {
				stack.Push(design.LayerEntry{
					ID:             layerID,
					Kind:           design.LayerCommandPalette,
					CloseOnEscape:  true,
					CloseOnOutside: true,
					TrapFocus:      true,
					OnDismiss:      func() { state.Open.Set(false) },
				})
			}
		})
	}
	return myui.Box().Children(func() {
		myui.Show(openMemo, func() {
			dismiss := func() {
				state.Open.Set(false)
			}
			z := 1200
			if stack != nil {
				if !stack.Contains(layerID) {
					stack.Push(design.LayerEntry{
						ID:             layerID,
						Kind:           design.LayerCommandPalette,
						CloseOnEscape:  true,
						CloseOnOutside: true,
						TrapFocus:      true,
						OnDismiss:      dismiss,
					})
				}
				z = stack.ZIndexFor(layerID)
			}

			trigger := func(item CommandItem) {
				if stack != nil {
					stack.Remove(layerID)
				}
				state.Open.Set(false)
				if item.Action != nil {
					item.Action()
				}
			}

			handleNavKey := func(key myui.Key) bool {
				filtered := FilterCommands(items, state.Query.Peek())
				switch key {
				case myui.KeyEscape:
					if stack != nil {
						return stack.HandleEscape()
					}
					dismiss()
					return true
				case myui.KeyDown:
					if len(filtered) > 0 {
						state.Selected.Set((state.Selected.Peek() + 1) % len(filtered))
					}
					return true
				case myui.KeyUp:
					if len(filtered) > 0 {
						state.Selected.Set((state.Selected.Peek() - 1 + len(filtered)) % len(filtered))
					}
					return true
				case myui.KeyEnter:
					idx := state.Selected.Peek()
					if len(filtered) > 0 && idx >= 0 && idx < len(filtered) {
						trigger(filtered[idx])
						return true
					}
				}
				return false
			}

			myui.Box().Label("command-palette-scrim").Style(
				style.Position(style.Absolute),
				style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.ZIndex(z),
				style.Background(p.Scrim),
				style.PaddingTop(72),
				style.Align(style.Center),
				design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
					tr.Opacity = true
				}),
			).OnPointer(func(ev myui.PointerEvent) {
				if ev.Kind != myui.PointerPress {
					return
				}
				if stack != nil {
					if !stack.HandleOutsideClick(ev.Window.X, ev.Window.Y) {
						stack.DismissByID(layerID)
					}
					return
				}
				dismiss()
			}).OnKey(func(ev myui.KeyEvent) bool {
				return handleNavKey(ev.Key)
			}).Children(func() {
				panel := design.FloatingCard(p, func() {
					myui.Box().Style(style.Padding(10)).Children(func() {
						design.SearchFieldWithOptions(state.Query, design.SearchFieldOptions{
							Placeholder: placeholder,
							AutoFocus:   true,
							OnTextKey: func(tk myui.TextKey) bool {
								return handleNavKey(tk.Key)
							},
							Labels: design.SearchFieldLabels{ClearLabel: labels.ClearLabel},
						}, p)
					})
					design.Divider(p)
					filteredMemo := myui.NewMemoFunc(func() []CommandItem {
						return FilterCommands(items, state.Query.Get())
					}, nil)
					hasFiltered := myui.NewMemo(func() bool {
						return len(filteredMemo.Get()) > 0
					})
					myui.Show(hasFiltered, func() {
						myui.ScrollView().Style(style.MaxHeight(340), style.Width(style.Percent(100))).Children(func() {
							myui.Dynamic(func() {
								filtered := filteredMemo.Get()
								sel := state.Selected.Get()
								if sel >= len(filtered) {
									sel = max(0, len(filtered)-1)
								}
								myui.Column().Style(style.Padding(6), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
									for i, item := range filtered {
										it := item
										row := design.MenuRow(it.Icon, it.Title, it.Shortcut, false, p).
											AccessSelected(i == sel).
											OnClick(func() {
												trigger(it)
											})
										if i == sel {
											row.Style(style.Background(p.Selected))
										}
									}
								})
							})
						})
					}, func() {
						myui.Box().Style(style.Padding(20), style.Align(style.Center)).Children(func() {
							myui.Text(emptyText).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.SizeSM.Size),
								style.LineHeight(design.DefaultTypography.SizeSM.LineHeight),
								style.TextColor(p.Faint),
							)
						})
					})
				}).Role(myui.RoleDialog).Style(
					style.Width(520),
					design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
						tr.Opacity = true
						tr.Pose = true
					}),
				).Modal()
				if stack != nil {
					stack.UpdateBounds(layerID, panel.Bounds())
				}
			})
		})
	})
}

func itoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
