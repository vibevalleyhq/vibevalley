package widgets

import (
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// ToastItem represents one notification toast managed by ToastStack.
type ToastItem struct {
	ID        string
	Title     string
	Body      string
	Tone      components.TagTone
	CreatedAt time.Time
	Duration  time.Duration
}

// ToastStack manages transient notifications with deterministic clock-based expiry.
type ToastStack struct {
	items  []ToastItem
	nextID uint64
}

// NewToastStack creates an empty ToastStack.
func NewToastStack() *ToastStack {
	return &ToastStack{}
}

// Push adds a toast notification and returns its assigned ID.
func (ts *ToastStack) Push(now time.Time, title, body string, tone components.TagTone, duration time.Duration) string {
	ts.nextID++
	if duration <= 0 {
		duration = 4 * time.Second
	}
	id := "toast-" + itoa(ts.nextID)
	ts.items = append(ts.items, ToastItem{
		ID:        id,
		Title:     title,
		Body:      body,
		Tone:      tone,
		CreatedAt: now,
		Duration:  duration,
	})
	return id
}

// Dismiss removes a toast by ID.
func (ts *ToastStack) Dismiss(id string) bool {
	for i := range ts.items {
		if ts.items[i].ID == id {
			ts.items = append(ts.items[:i], ts.items[i+1:]...)
			return true
		}
	}
	return false
}

// Prune removes toasts whose Duration has elapsed relative to now.
func (ts *ToastStack) Prune(now time.Time) int {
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

// Items returns a copy of currently visible toasts.
func (ts *ToastStack) Items() []ToastItem {
	out := make([]ToastItem, len(ts.items))
	copy(out, ts.items)
	return out
}

// Render renders active toasts stacked at the bottom-right corner of the window.
func (ts *ToastStack) Render(p components.Palette) myui.Element {
	ts.Prune(myui.Current().Now())
	if len(ts.items) == 0 {
		return myui.Element{}
	}
	return myui.Column().Style(
		style.Position(style.Absolute),
		style.Right(16),
		style.Bottom(16),
		style.Gap(8),
		style.ZIndex(2000),
	).Children(func() {
		for _, item := range ts.items {
			it := item
			_, fg := p.TagColors(it.Tone)
			components.FloatingCard(p, func() {
				myui.Row().Style(style.Padding(10), style.Gap(8), style.Width(320), style.Align(style.Center)).Children(func() {
					components.StatusDot(8, fg)
					myui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
						myui.Text(it.Title).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(components.DefaultTypography.SizeSM.Size),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						if it.Body != "" {
							myui.Text(it.Body).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(components.DefaultTypography.SizeXS.Size),
								style.TextColor(p.Muted),
							)
						}
					})
					components.IconButton("close", "Dismiss", false, p).OnClick(func() {
						ts.Dismiss(it.ID)
					})
				})
			})
		}
	})
}

// ModalOptions configures a ModalDialog registered in a LayerStack.
type ModalOptions struct {
	ID             string
	Title          string
	Width          float32
	CloseOnEscape  bool
	CloseOnOutside bool
	OnClose        func()
	Body           func()
	Footer         func()
}

// ModalDialog renders an accessible modal dialog coordinated with components.LayerStack.
func ModalDialog(p components.Palette, stack *components.LayerStack, open *myui.Signal[bool], opts ModalOptions) myui.Element {
	if opts.ID == "" {
		opts.ID = "modal-dialog"
	}
	if opts.Width <= 0 {
		opts.Width = 480
	}
	return myui.Box().Children(func() {
		myui.Dynamic(func() {
			if open == nil || !open.Get() {
				if stack != nil && opts.ID != "" {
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
			z := 1100
			if stack != nil {
				if !stack.Contains(opts.ID) {
					stack.Push(components.LayerEntry{
						ID:             opts.ID,
						Kind:           components.LayerModal,
						CloseOnEscape:  opts.CloseOnEscape,
						CloseOnOutside: opts.CloseOnOutside,
						TrapFocus:      true,
						OnDismiss:      dismiss,
					})
				}
				z = stack.ZIndexFor(opts.ID)
			}

			myui.Box().Style(
				style.Position(style.Absolute),
				style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.ZIndex(z),
				style.Background(p.Scrim),
				style.Align(style.Center),
				style.Justify(style.Center),
			).OnKey(func(ev myui.KeyEvent) bool {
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
				panel := components.FloatingCard(p, func() {
					myui.Row().Style(
						style.PaddingX(16),
						style.PaddingY(12),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
					).Children(func() {
						myui.Text(opts.Title).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(components.DefaultTypography.SizeLG.Size),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						components.IconButton("close", "Close", false, p).OnClick(func() {
							if stack != nil {
								stack.DismissByID(opts.ID)
							} else {
								dismiss()
							}
						})
					})
					components.Divider(p)
					myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
						if opts.Body != nil {
							opts.Body()
						}
					})
					if opts.Footer != nil {
						components.Divider(p)
						myui.Row().Style(style.PaddingX(16), style.PaddingY(10), style.Gap(8), style.Justify(style.End)).Children(func() {
							opts.Footer()
						})
					}
				}).Style(style.Width(opts.Width)).Modal()
				if stack != nil {
					stack.UpdateBounds(opts.ID, panel.Bounds())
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

// CommandPalette renders a searchable modal command palette coordinated with components.LayerStack.
func CommandPalette(p components.Palette, stack *components.LayerStack, state *CommandPaletteState, items []CommandItem) myui.Element {
	const layerID = "command-palette"
	return myui.Box().Children(func() {
		myui.Dynamic(func() {
			if state == nil || state.Open == nil || !state.Open.Get() {
				if stack != nil {
					stack.Remove(layerID)
				}
				return
			}
			dismiss := func() {
				state.Open.Set(false)
			}
			z := 1200
			if stack != nil {
				if !stack.Contains(layerID) {
					stack.Push(components.LayerEntry{
						ID:             layerID,
						Kind:           components.LayerCommandPalette,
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

			myui.Box().Style(
				style.Position(style.Absolute),
				style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
				style.ZIndex(z),
				style.Background(p.Scrim),
				style.PaddingTop(72),
				style.Align(style.Center),
			).OnKey(func(ev myui.KeyEvent) bool {
				filtered := FilterCommands(items, state.Query.Peek())
				switch ev.Key {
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
			}).Children(func() {
				panel := components.FloatingCard(p, func() {
					myui.Box().Style(style.Padding(10)).Children(func() {
						components.SearchField(state.Query, "Type a command...", p)
					})
					components.Divider(p)
					myui.Dynamic(func() {
						filtered := FilterCommands(items, state.Query.Get())
						sel := state.Selected.Get()
						if sel >= len(filtered) {
							sel = max(0, len(filtered)-1)
						}
						if len(filtered) == 0 {
							myui.Box().Style(style.Padding(20), style.Align(style.Center)).Children(func() {
								myui.Text("No matching commands").Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(components.DefaultTypography.SizeSM.Size),
									style.TextColor(p.Faint),
								)
							})
						} else {
							myui.Column().Style(style.Padding(6), style.Gap(2), style.MaxHeight(340)).Children(func() {
								limit := min(len(filtered), 12)
								for i := range limit {
									it := filtered[i]
									row := components.MenuRow(it.Icon, it.Title, it.Shortcut, false, p).OnClick(func() {
										trigger(it)
									})
									if i == sel {
										row.Style(style.Background(p.Selected))
									}
								}
							})
						}
					})
				}).Style(style.Width(520)).Modal()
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
