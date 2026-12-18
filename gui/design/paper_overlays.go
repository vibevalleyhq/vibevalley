package design

import (
	"slices"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// DialogOptions configures a `paper` modal Dialog backed by MyGo's headless myui.DialogBase.
type DialogOptions struct {
	ID         string
	Title      string
	CloseLabel string
	Width      float32
	OnClose    func()
	Body       func()
	Footer     func()
}

// Dialog renders a `paper` modal dialog backed by MyGo's headless myui.DialogBase
// (native focus trap, Escape/backdrop dismiss, Enter/Exit transition, VoiceOver modal isolation).
func Dialog(open *myui.Signal[bool], opts DialogOptions, p Palette) {
	if open == nil {
		return
	}
	if opts.Width <= 0 {
		opts.Width = 480
	}
	closeLabel := opts.CloseLabel
	if closeLabel == "" {
		closeLabel = "Close"
	}
	if opts.OnClose != nil {
		first := true
		myui.Watch(func() bool { return open.Get() }, func(v, prev bool) {
			if first {
				first = false
				return
			}
			if prev && !v {
				opts.OnClose()
			}
		})
	}
	myui.DialogBase(open, func(backdrop, panel myui.Element) {
		if opts.ID != "" {
			backdrop.Label(opts.ID + "-scrim")
		}
		backdrop.Style(
			style.Background(p.Scrim),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
			}),
		)
		panel.Style(
			style.Width(opts.Width),
			style.Radius(DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Color: p.Float}),
			style.Overflow(style.Clip),
			DefaultMotion.Transition(MotionNormal, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
				tr.Pose = true
			}),
		)
		myui.Row().Style(
			style.PaddingX(16),
			style.PaddingY(12),
			style.Gap(8),
			style.MinWidth(0),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
		).Children(func() {
			myui.Text(opts.Title).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeLG.Size),
				style.LineHeight(DefaultTypography.SizeLG.LineHeight),
				style.FontWeight(FontWeightMedium),
				style.SingleLine(true),
				style.TextColor(p.Ink),
			)
			IconButton("close", closeLabel, false, p).OnClick(func() {
				open.Set(false)
			})
		})
		Divider(p)
		myui.Column().Style(style.Padding(16), style.Gap(10), style.MinWidth(0)).Children(func() {
			if opts.Body != nil {
				opts.Body()
			}
		})
		if opts.Footer != nil {
			Divider(p)
			myui.Row().Style(
				style.PaddingX(16),
				style.PaddingY(10),
				style.Gap(8),
				style.Justify(style.End),
			).Children(func() {
				opts.Footer()
			})
		}
	})
}

// PopoverOptions configures a `paper` Popover backed by MyGo's headless myui.PopoverBase.
type PopoverOptions struct {
	Width     float32
	Placement *myui.Placement
	Flush     bool
}

// Popover renders an anchored `paper` floating surface backed by MyGo's headless myui.PopoverBase
// (anchor positioning, viewport flip/clamp, Tab traversal, click-outside & Escape dismiss).
func Popover(anchor myui.Element, open *myui.Signal[bool], opts PopoverOptions, body func(), p Palette) {
	if open == nil {
		return
	}
	var place []myui.Placement
	if opts.Placement != nil {
		place = []myui.Placement{*opts.Placement}
	}
	myui.PopoverBase(anchor, open, func(panel myui.Element) {
		pad, gap := float32(8), float32(4)
		if opts.Flush {
			pad, gap = 0, 0
		}
		attrs := []style.Attr{
			style.Padding(pad),
			style.Gap(gap),
			style.Radius(DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
				tr.Pose = true
			}),
		}
		if opts.Width > 0 {
			attrs = append(attrs, style.Width(opts.Width))
		}
		panel.Style(attrs...)
		if body != nil {
			body()
		}
	}, place...)
}

// Canonical fixed widths for PaperMenu popups so dropdowns stay proportional to their content.
const (
	MenuWidthCompact  float32 = 168
	MenuWidthStandard float32 = 200
	MenuWidthWide     float32 = 248
)

// PaperMenu wraps MyGo's headless myui.MenuParts with `paper` menu surface and row styling.
type PaperMenu struct {
	Parts   *myui.MenuParts
	Trigger myui.Element
	p       Palette
}

// Menu creates a `paper` dropdown menu backed by MyGo's headless myui.MenuBase.
func Menu(open *myui.Signal[bool], p Palette) *PaperMenu {
	if open == nil {
		open = myui.NewSignal(false)
	}
	parts := myui.MenuBase(open)
	return &PaperMenu{Parts: parts, Trigger: parts.Trigger, p: p}
}

// ContextMenu creates a `paper` right-click context menu backed by MyGo's headless myui.ContextMenuBase.
func ContextMenu(target myui.Element, open *myui.Signal[bool], p Palette) *PaperMenu {
	if open == nil {
		open = myui.NewSignal(false)
	}
	parts := myui.ContextMenuBase(target, open)
	return &PaperMenu{Parts: parts, Trigger: parts.Trigger, p: p}
}

// Popup mounts the `paper` floating menu panel with keyboard navigation and viewport clamping.
func (m *PaperMenu) Popup(width float32, fn func(), place ...myui.Placement) {
	m.Parts.Popup(func(panel myui.Element) {
		attrs := []style.Attr{
			style.Padding(4),
			style.Gap(1),
			style.Radius(DefaultRadii.LG),
			style.Background(m.p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(m.p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: m.p.Float}),
			DefaultMotion.Transition(MotionFast, DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
				tr.Pose = true
			}),
		}
		if width > 0 {
			attrs = append(attrs, style.Width(width))
		}
		panel.Style(attrs...)
		if fn != nil {
			fn()
		}
	}, place...)
}

// Item adds an interactive `paper` menu item row.
func (m *PaperMenu) Item(iconName, label, shortcut string, danger bool, onClick func()) myui.Element {
	hoverBg := m.p.Hover
	fg := m.p.Ink
	if danger {
		hoverBg = m.p.RemovedBg
		fg = m.p.Berry
	}
	el := m.Parts.Item().Label(label).Style(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Align(style.Center),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(hoverBg)),
		style.Focused(style.Background(hoverBg)),
		style.FocusVisible(style.BorderColor(m.p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	).Children(func() {
		if iconName != "" {
			Icon(iconName, IconSizeSM, fg)
		}
		myui.Text(label).Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.LineHeight(DefaultTypography.SizeSM.LineHeight),
			style.FontWeight(FontWeightRegular),
			style.TextColor(fg),
			style.SingleLine(true),
		)
		if shortcut != "" {
			myui.Text(shortcut).Style(
				style.Font(DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(m.p.Faint),
				style.SingleLine(true),
			)
		}
	})
	if onClick != nil {
		el.OnClick(onClick)
	}
	return el
}

// OptionItem adds a single-select menu option with a fixed leading checkmark gutter so
// selected and unselected option labels stay aligned along a single vertical axis.
func (m *PaperMenu) OptionItem(selected bool, label string, onClick func()) myui.Element {
	el := m.Parts.Item().Label(label).Style(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Align(style.Center),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(m.p.Hover)),
		style.Focused(style.Background(m.p.Hover)),
		style.FocusVisible(style.BorderColor(m.p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	).Children(func() {
		myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if selected {
				Icon("check", IconSizeXS, m.p.Accent)
			}
		})
		myui.Text(label).Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.LineHeight(DefaultTypography.SizeSM.LineHeight),
			style.FontWeight(FontWeightRegular),
			style.TextColor(m.p.Ink),
			style.SingleLine(true),
		)
	})
	if onClick != nil {
		el.OnClick(onClick)
	}
	return el
}

// CheckItem adds a checkable `paper` menu item backed by MenuParts.CheckItem.
func (m *PaperMenu) CheckItem(checked *myui.Signal[bool], label string, onToggle func(bool)) myui.Element {
	if checked == nil {
		checked = myui.NewSignal(false)
	}
	if onToggle != nil {
		first := true
		myui.Watch(func() bool { return checked.Get() }, func(v, _ bool) {
			if first {
				first = false
				return
			}
			onToggle(v)
		})
	}
	return m.Parts.CheckItem(checked).Label(label).Style(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Align(style.Center),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(m.p.Hover)),
		style.Focused(style.Background(m.p.Hover)),
		style.FocusVisible(style.BorderColor(m.p.Focus)),
	).Children(func() {
		myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			myui.Show(checked, func() {
				Icon("check", IconSizeXS, m.p.Accent)
			})
		})
		myui.Text(label).Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.LineHeight(DefaultTypography.SizeSM.LineHeight),
			style.FontWeight(FontWeightRegular),
			style.TextColor(m.p.Ink),
			style.SingleLine(true),
		)
	})
}

// Separator adds a `paper` hairline menu separator.
func (m *PaperMenu) Separator() myui.Element {
	return m.Parts.Separator().Style(
		style.Height(1),
		style.MarginY(2),
		style.MarginX(4),
		style.Background(m.p.Line),
	)
}

// Close closes the menu popup.
func (m *PaperMenu) Close() {
	m.Parts.Close()
}

// Tooltip attaches a `paper` tooltip (with optional KeyCap shortcut) to anchor via myui.TooltipBase.
func Tooltip(anchor myui.Element, text, shortcut string, p Palette) {
	accessText := text
	if shortcut != "" {
		accessText = text + " (" + shortcut + ")"
	}
	myui.TooltipBase(anchor, accessText, func(tip myui.Element) {
		tip.Style(
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.Gap(6),
			style.PaddingX(8),
			style.PaddingY(4),
			style.Radius(DefaultRadii.MD),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Color: p.Float}),
		)
		myui.Text(text).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.LineHeight(DefaultTypography.SizeXS.LineHeight),
			style.TextColor(p.Ink),
			style.SingleLine(true),
		)
		if shortcut != "" {
			KeyCap(shortcut, p)
		}
	})
}

// ComboboxOptions configures a `paper` searchable Combobox backed by MyGo's headless myui.ComboboxBase.
type ComboboxOptions struct {
	Placeholder string
	Label       string
	EmptyText   string
	Width       float32
	Placement   *myui.Placement
}

// PaperCombobox wraps MyGo's headless myui.ComboboxParts with `paper` input and popup styling.
type PaperCombobox struct {
	Parts *myui.ComboboxParts
	Input *myui.TextInputElement
	opts  ComboboxOptions
	p     Palette
}

// Combobox creates a `paper` searchable dropdown input backed by MyGo's headless myui.ComboboxBase.
func Combobox(query *myui.Signal[string], opts ComboboxOptions, p Palette) *PaperCombobox {
	if query == nil {
		query = myui.NewSignal("")
	}
	parts := myui.ComboboxBase(query)
	if opts.Placeholder != "" {
		parts.Input.Placeholder(opts.Placeholder)
	}
	if opts.Label != "" {
		parts.Input.Label(opts.Label)
	}
	inputAttrs := []style.Attr{
		style.Height(DefaultControlHeights.Input),
		style.PaddingX(10),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Font(DefaultTypography.Sans),
		style.FontSize(DefaultTypography.SizeSM.Size),
		style.TextColor(p.Ink),
		style.FocusVisible(style.BorderColor(p.Focus)),
	}
	if opts.Width > 0 {
		inputAttrs = append(inputAttrs, style.Width(opts.Width))
	}
	parts.Input.Style(inputAttrs...)
	return &PaperCombobox{Parts: parts, Input: parts.Input, opts: opts, p: p}
}

// Popup mounts the `paper` combobox dropdown panel.
func (cb *PaperCombobox) Popup(fn func()) {
	var place []myui.Placement
	if cb.opts.Placement != nil {
		place = []myui.Placement{*cb.opts.Placement}
	} else {
		place = []myui.Placement{{Side: myui.SideBottom, Offset: 4, MatchWidth: true}}
	}
	cb.Parts.Popup(func(panel myui.Element) {
		panel.Style(
			style.Padding(4),
			style.Gap(2),
			style.MaxHeight(260),
			style.Radius(DefaultRadii.LG),
			style.Background(cb.p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(cb.p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: cb.p.Float}),
		)
		if fn != nil {
			fn()
		}
	}, place...)
}

// Item adds a selectable `paper` option to the combobox popup.
func (cb *PaperCombobox) Item(value, label, iconName string, onSelect func()) myui.Element {
	if label == "" {
		label = value
	}
	el := cb.Parts.Item(value).Label(label).Style(
		style.Direction(style.Horizontal),
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.Align(style.Center),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(cb.p.Hover)),
		style.Focused(style.Background(cb.p.Selected)),
		style.Checked(style.Background(cb.p.Selected)),
	).Children(func() {
		if iconName != "" {
			Icon(iconName, IconSizeSM, cb.p.Muted)
		}
		myui.Text(label).Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.LineHeight(DefaultTypography.SizeSM.LineHeight),
			style.TextColor(cb.p.Ink),
			style.SingleLine(true),
		)
	})
	if onSelect != nil {
		el.OnClick(onSelect)
	}
	return el
}

// Empty mounts the empty-state message when no combobox items match the filter.
func (cb *PaperCombobox) Empty() {
	msg := cb.opts.EmptyText
	if msg == "" {
		msg = "No matches"
	}
	cb.Parts.Empty(func() {
		myui.Box().Style(style.Padding(12), style.Align(style.Center)).Children(func() {
			myui.Text(msg).Style(
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.LineHeight(DefaultTypography.SizeXS.LineHeight),
				style.TextColor(cb.p.Faint),
			)
		})
	})
}

// Close closes the combobox popup.
func (cb *PaperCombobox) Close() {
	cb.Parts.Close()
}

// LayerKind classifies a dismissible overlay registered in LayerStack.
type LayerKind uint8

const (
	LayerPopover LayerKind = iota
	LayerContextMenu
	LayerModal
	LayerCommandPalette
	LayerSheet
	LayerDrawer
)

// LayerEntry describes one active dismissible overlay layer.
type LayerEntry struct {
	ID             string
	Kind           LayerKind
	CloseOnEscape  bool
	CloseOnOutside bool
	TrapFocus      bool
	Bounds         myui.Rect // optional interactive surface bounds for outside-click hit testing
	OnDismiss      func()
}

// LayerStack is the single dismissible overlay stack for a window.
// Invariant: Escape and outside clicks are consumed exclusively by the topmost layer
// so each action closes at most one layer.
type LayerStack struct {
	mu      sync.Mutex
	entries []LayerEntry
}

// NewLayerStack creates an empty LayerStack.
func NewLayerStack() *LayerStack {
	return &LayerStack{}
}

// Push registers (or brings to front if ID already exists) a dismissible layer.
func (s *LayerStack) Push(entry LayerEntry) {
	if entry.ID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == entry.ID {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			break
		}
	}
	s.entries = append(s.entries, entry)
}

// UpdateBounds updates the recorded surface bounds for an active layer without changing z-order.
func (s *LayerStack) UpdateBounds(id string, bounds myui.Rect) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			s.entries[i].Bounds = bounds
			return
		}
	}
}

// Remove removes a layer by ID without invoking its OnDismiss callback.
func (s *LayerStack) Remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			return true
		}
	}
	return false
}

// Contains reports whether a layer with id is currently active.
func (s *LayerStack) Contains(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			return true
		}
	}
	return false
}

// Len returns the number of active layers.
func (s *LayerStack) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

// Top returns the topmost layer entry, if any.
func (s *LayerStack) Top() (LayerEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) == 0 {
		return LayerEntry{}, false
	}
	return s.entries[len(s.entries)-1], true
}

// IsTop reports whether id is currently the topmost active layer.
func (s *LayerStack) IsTop(id string) bool {
	top, ok := s.Top()
	return ok && top.ID == id
}

// ZIndexFor returns the deterministic z-index for layer id (base 1000 + stack depth*10).
func (s *LayerStack) ZIndexFor(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			return 1000 + i*10
		}
	}
	return 1000
}

// DismissTop pops and invokes OnDismiss for the topmost layer only.
func (s *LayerStack) DismissTop() bool {
	s.mu.Lock()
	if len(s.entries) == 0 {
		s.mu.Unlock()
		return false
	}
	top := s.entries[len(s.entries)-1]
	s.entries = s.entries[:len(s.entries)-1]
	s.mu.Unlock()

	if top.OnDismiss != nil {
		top.OnDismiss()
	}
	return true
}

// DismissByID removes a specific layer and invokes its OnDismiss callback.
func (s *LayerStack) DismissByID(id string) bool {
	s.mu.Lock()
	var found *LayerEntry
	for i := range s.entries {
		if s.entries[i].ID == id {
			e := s.entries[i]
			found = &e
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			break
		}
	}
	s.mu.Unlock()

	if found == nil {
		return false
	}
	if found.OnDismiss != nil {
		found.OnDismiss()
	}
	return true
}

// DismissAll pops all layers from top to bottom, invoking each OnDismiss callback.
func (s *LayerStack) DismissAll() {
	s.mu.Lock()
	old := s.entries
	s.entries = nil
	s.mu.Unlock()

	for _, o := range slices.Backward(old) {
		if o.OnDismiss != nil {
			o.OnDismiss()
		}
	}
}

// HandleEscape lets the topmost layer consume an Escape key press (closing at most one layer).
// Returns true if the event was consumed.
func (s *LayerStack) HandleEscape() bool {
	s.mu.Lock()
	if len(s.entries) == 0 {
		s.mu.Unlock()
		return false
	}
	top := s.entries[len(s.entries)-1]
	if !top.CloseOnEscape {
		s.mu.Unlock()
		return top.TrapFocus
	}
	s.entries = s.entries[:len(s.entries)-1]
	s.mu.Unlock()

	if top.OnDismiss != nil {
		top.OnDismiss()
	}
	return true
}

// HandleOutsideClick lets the topmost layer handle a click at (x, y) in window DIPs.
// If the click lies outside top.Bounds and CloseOnOutside is set, it dismisses only the top layer
// and returns true (consumed).
func (s *LayerStack) HandleOutsideClick(x, y float32) bool {
	s.mu.Lock()
	if len(s.entries) == 0 {
		s.mu.Unlock()
		return false
	}
	top := s.entries[len(s.entries)-1]
	if top.Bounds.W > 0 && top.Bounds.H > 0 && top.Bounds.Contains(myui.Point{X: x, Y: y}) {
		s.mu.Unlock()
		return false
	}
	if !top.CloseOnOutside {
		s.mu.Unlock()
		return top.TrapFocus
	}
	s.entries = s.entries[:len(s.entries)-1]
	s.mu.Unlock()

	if top.OnDismiss != nil {
		top.OnDismiss()
	}
	return true
}
