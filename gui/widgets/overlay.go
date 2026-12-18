package widgets

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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
	actionRan   *atomic.Bool
}

// ToastStack manages transient notifications backed by MyGo's native ToastViewportBase
// while preserving headless Items/Push/Dismiss/TriggerAction/Prune operations before mount.
type ToastStack struct {
	mu           sync.Mutex
	items        []ToastItem
	nextID       uint64
	rev          *myui.Signal[uint64]
	labels       ToastLabels
	onInvalidate func()
}

// NewToastStack creates an empty reactive ToastStack.
func NewToastStack() *ToastStack {
	return &ToastStack{
		rev: myui.NewSignal[uint64](1),
	}
}

func (ts *ToastStack) ensureInitLocked() {
	if ts.rev == nil {
		ts.rev = myui.NewSignal[uint64](1)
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
		actionRan:   &atomic.Bool{},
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
	var ran *atomic.Bool
	found := false
	for i := range ts.items {
		if ts.items[i].ID == id {
			fn = ts.items[i].OnAction
			ran = ts.items[i].actionRan
			ts.items = append(ts.items[:i], ts.items[i+1:]...)
			found = true
			break
		}
	}
	ts.mu.Unlock()
	if found {
		ts.bumpUI()
		if fn != nil && (ran == nil || ran.CompareAndSwap(false, true)) {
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
			continue
		}
		kept = append(kept, item)
	}
	ts.items = kept
	return removed
}

// Prune removes toasts whose Duration has elapsed relative to now.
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

func (ts *ToastStack) dismissLabel() string {
	ts.mu.Lock()
	lbl := ts.labels.DismissLabel
	ts.mu.Unlock()
	if lbl == "" {
		return "Dismiss"
	}
	return lbl
}

func toastToneIcon(tone design.TagTone) string {
	switch tone {
	case design.TagToneOk:
		return "ticked"
	case design.TagToneBad:
		return "cross"
	case design.TagToneWait:
		return "warn"
	default:
		return "info"
	}
}

// Render mounts MyGo's native ToastViewportBase at the bottom-right corner and
// synchronizes ToastStack items into the window's toast queue.
func (ts *ToastStack) Render(p design.Palette) myui.Element {
	rev := ts.Rev()
	ctx := myui.Current()
	synced := make(map[string]bool)

	syncToasts := func() {
		if ctx == nil {
			return
		}
		items := ts.Items()
		active := make(map[string]bool, len(items))
		for _, item := range items {
			it := item
			active[it.ID] = true
			if synced[it.ID] {
				continue
			}
			synced[it.ID] = true
			var onAction func()
			if it.ActionLabel != "" && it.OnAction != nil {
				onAction = func() {
					if !ts.TriggerAction(it.ID) && (it.actionRan == nil || it.actionRan.CompareAndSwap(false, true)) {
						it.OnAction()
					}
				}
			}
			ctx.AddToast(myui.Toast{
				ID:          it.ID,
				Title:       it.Title,
				Description: it.Body,
				Type:        string(it.Tone),
				Timeout:     it.Duration,
				Action:      it.ActionLabel,
				OnAction:    onAction,
				OnClose: func() {
					delete(synced, it.ID)
					ts.Dismiss(it.ID)
				},
			})
		}
		for id := range synced {
			if !active[id] {
				delete(synced, id)
				ctx.CloseToast(id)
			}
		}
	}

	syncToasts()
	myui.Watch(rev.Get, func(_, _ uint64) {
		syncToasts()
	})

	var viewportEl myui.Element
	myui.ToastViewportBase(func(v myui.Element) {
		viewportEl = v
		v.Style(
			style.Position(style.Absolute),
			style.Right(16),
			style.Bottom(16),
			style.Gap(8),
			style.ZIndex(2000),
		)
	}, func(t myui.ToastParts) {
		tone := design.TagTone(t.Type)
		_, fg := p.TagColors(tone)
		cardWidth := float32(320)
		if t.Action != "" {
			cardWidth = 356
		}
		dismissLabel := ts.dismissLabel()
		t.Root.Style(
			style.Padding(10),
			style.Gap(8),
			style.Width(cardWidth),
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 32, Color: p.Float}),
			design.DefaultMotion.Transition(design.MotionNormal, design.DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
				tr.Pose = true
				tr.Position = true
			}),
		)
		design.Icon(toastToneIcon(tone), 14, fg)
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(t.Title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.LineHeight(design.DefaultTypography.SizeSM.LineHeight),
				style.FontWeight(design.FontWeightMedium),
				style.SingleLine(true),
				style.TextColor(p.Ink),
			)
			if t.Description != "" {
				myui.Text(t.Description).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
					style.MaxLines(2),
					style.TextColor(p.Muted),
				)
			}
		})
		if t.Action != "" {
			t.ActionButton().
				Label(t.Action).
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
				Children(func() {
					myui.Text(t.Action).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.SizeXS.Size),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Accent),
						style.SingleLine(true),
					)
				})
		}
		t.CloseButton().
			Label(dismissLabel).
			Tooltip(dismissLabel).
			Style(
				style.Width(24),
				style.Height(24),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Radius(design.DefaultRadii.SM),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				design.Icon("close", 13, p.Muted)
			})
	})
	return viewportEl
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
	return FilterCommandsWith(items, query, nil)
}

// FilterCommandsWith ranks and filters items against query with an optional locale-aware extra scorer (e.g. pinyin).
func FilterCommandsWith(items []CommandItem, query string, extraScore func(haystack, needle string) int) []CommandItem {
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
		best := fuzzyCommandScore(it.Title, q, extraScore)
		if sub := fuzzyCommandScore(it.Subtitle, q, extraScore); sub-5 > best && sub > 0 {
			best = sub - 5
		}
		if cat := fuzzyCommandScore(it.Category, q, extraScore); cat-8 > best && cat > 0 {
			best = cat - 8
		}
		for _, kw := range it.Keywords {
			if ks := fuzzyCommandScore(kw, q, extraScore); ks-4 > best && ks > 0 {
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

func fuzzyCommandScore(rawHaystack, needle string, extraScore func(haystack, needle string) int) int {
	if needle == "" || rawHaystack == "" {
		return 0
	}
	haystack := strings.ToLower(rawHaystack)
	if haystack == needle {
		return 1000
	}
	if strings.HasPrefix(haystack, needle) {
		return 800 - len(haystack)
	}
	if idx := strings.Index(haystack, needle); idx >= 0 {
		return 600 - idx*2 - len(haystack)
	}
	if extraScore != nil {
		if s := extraScore(rawHaystack, needle); s > 0 {
			return s
		}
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

// CommandPaletteLabels provides injectable localized labels and optional extra scorer for CommandPalette.
type CommandPaletteLabels struct {
	Placeholder string
	EmptyText   string
	ClearLabel  string
	ExtraScore  func(haystack, needle string) int
}

// CommandPalette renders a searchable modal command palette coordinated with design.LayerStack.
func CommandPalette(p design.Palette, stack *design.LayerStack, state *CommandPaletteState, items []CommandItem) myui.Element {
	return CommandPaletteWithLabels(p, stack, state, func() []CommandItem { return items }, CommandPaletteLabels{})
}

// CommandPaletteWithLabels renders CommandPalette backed by MyGo's native DialogBase + virtualized List
// with AutoFocus + OnTextKey navigation, LayerStack coordination, and keyboard selection.
func CommandPaletteWithLabels(p design.Palette, stack *design.LayerStack, state *CommandPaletteState, items func() []CommandItem, labels CommandPaletteLabels) myui.Element {
	const layerID = "command-palette"
	placeholder := labels.Placeholder
	if placeholder == "" {
		placeholder = "Type a command..."
	}
	emptyText := labels.EmptyText
	if emptyText == "" {
		emptyText = "No matching commands"
	}
	return myui.Box().Children(func() {
		if state == nil || state.Open == nil {
			return
		}
		if stack != nil {
			myui.Watch(func() bool { return state.Open.Get() }, func(open, _ bool) {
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

		myui.DialogBase(state.Open, func(backdrop, panel myui.Element) {
			dismiss := func() {
				state.Open.Set(false)
			}
			if stack != nil && !stack.Contains(layerID) {
				stack.Push(design.LayerEntry{
					ID:             layerID,
					Kind:           design.LayerCommandPalette,
					CloseOnEscape:  true,
					CloseOnOutside: true,
					TrapFocus:      true,
					OnDismiss:      dismiss,
				})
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

			filteredMemo := myui.NewMemoFunc(func() []CommandItem {
				return FilterCommandsWith(items(), state.Query.Get(), labels.ExtraScore)
			}, nil)
			selectionID := func(filtered []CommandItem, idx int) string {
				if len(filtered) == 0 {
					return ""
				}
				if idx < 0 {
					idx = 0
				} else if idx >= len(filtered) {
					idx = len(filtered) - 1
				}
				return filtered[idx].ID
			}
			selID := myui.NewSignal(selectionID(filteredMemo.Peek(), state.Selected.Peek()))
			myui.Watch(state.Query.Get, func(_, _ string) { state.Selected.Set(0) })
			myui.Watch(func() string {
				return selectionID(filteredMemo.Get(), state.Selected.Get())
			}, func(id, _ string) { selID.Set(id) })
			myui.Watch(selID.Get, func(id, _ string) {
				if id == "" {
					return
				}
				filtered := filteredMemo.Peek()
				for i, it := range filtered {
					if it.ID == id {
						if state.Selected.Peek() != i {
							state.Selected.Set(i)
						}
						return
					}
				}
			})

			handleNavKey := func(key myui.Key) bool {
				filtered := filteredMemo.Peek()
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

			backdrop.Label("command-palette-scrim").Style(
				style.Background(p.Scrim),
				style.PaddingTop(72),
				style.Align(style.Center),
				style.Justify(style.Start),
				design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
					tr.Opacity = true
				}),
			)
			panel.Style(
				style.Width(520),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Radius(design.DefaultRadii.XL),
				style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 32, Color: p.Float}),
				style.Overflow(style.Clip),
				design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
					tr.Opacity = true
					tr.Pose = true
				}),
			).OnKey(func(ev myui.KeyEvent) bool {
				return handleNavKey(ev.Key)
			})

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
			hasFiltered := myui.NewMemo(func() bool {
				return len(filteredMemo.Get()) > 0
			})
			myui.Show(hasFiltered, func() {
				myui.List(filteredMemo, func(it CommandItem) string {
					return it.ID
				}, func(it CommandItem, _ myui.ListRow) {
					item := it
					design.MenuRow(item.Icon, item.Title, item.Shortcut, false, p).
						OnClick(func() {
							trigger(item)
						})
				}).
					Select(selID).
					SelectionColor(p.Selected).
					SelectionTextColor(p.Ink).
					KeepFocus().
					Overscan(8).
					OnActivate(func(item CommandItem) {
						trigger(item)
					}).
					Style(
						style.MaxHeight(340),
						style.Width(style.Percent(100)),
						style.Padding(6),
					)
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
