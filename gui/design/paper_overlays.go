package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// syncLayerStack keeps a single LayerStack entry synchronized with an open signal
// without double-pushing when DialogBase mounts or closes.
func syncLayerStack(stack *LayerStack, open *myui.Signal[bool], entry LayerEntry) {
	if stack == nil || open == nil {
		return
	}
	myui.Watch(func() bool { return open.Get() }, func(isOpen, _ bool) {
		if isOpen {
			if !stack.Contains(entry.ID) {
				stack.Push(entry)
			}
		} else {
			stack.Remove(entry.ID)
		}
	})
}

// watchClose invokes onClose once on each true->false transition of open.
func watchClose(open *myui.Signal[bool], onClose func()) {
	if open == nil || onClose == nil {
		return
	}
	first := true
	myui.Watch(func() bool { return open.Get() }, func(v, prev bool) {
		if first {
			first = false
			return
		}
		if prev && !v {
			onClose()
		}
	})
}

// DialogOptions configures a `paper` modal Dialog backed by MyGo's headless myui.DialogBase.
type DialogOptions struct {
	ID                  string
	Title               string
	CloseLabel          string
	Width               float32
	Layers              *LayerStack
	DisableEscape       bool
	DisableOutsideClose bool
	OnClose             func()
	Body                func()
	Footer              func()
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
	if opts.Layers != nil {
		id := opts.ID
		if id == "" {
			id = "modal-dialog"
		}
		syncLayerStack(opts.Layers, open, LayerEntry{
			ID:             id,
			Kind:           LayerModal,
			CloseOnEscape:  !opts.DisableEscape,
			CloseOnOutside: !opts.DisableOutsideClose,
			TrapFocus:      true,
			OnDismiss:      func() { open.Set(false) },
		})
	}
	watchClose(open, opts.OnClose)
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

func styleMenuRow(el myui.Element, iconName, label, shortcut string, danger bool, p Palette) myui.Element {
	hoverBg := p.Hover
	fg := p.Ink
	if danger {
		hoverBg = p.RemovedBg
		fg = p.Berry
	}
	el = el.Label(label).Style(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Height(DefaultControlHeights.Control),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(8),
		style.Radius(DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Align(style.Center),
		style.Justify(style.Start),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(hoverBg)),
		style.Focused(style.Background(hoverBg)),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.Pressed(style.Opacity(0.86)),
	)
	var hg *HoverGroup
	if iconName != "" {
		hg = NewHoverGroup()
		el = hg.Attach(el)
	}
	return el.Children(func() {
		if iconName != "" {
			myui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				hg.Icon(iconName, IconSizeSM, fg)
			})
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
				style.TextColor(p.Faint),
				style.SingleLine(true),
			)
		}
	})
}

// MenuRow renders a standalone interactive menu row for popovers, command palettes, and slash menus.
func MenuRow(iconName, label, shortcut string, danger bool, p Palette) myui.Element {
	return styleMenuRow(myui.ButtonBase().Role(myui.RoleMenuItem), iconName, label, shortcut, danger, p)
}

// MenuDivider renders a hairline separator inside a popover or menu list.
func MenuDivider(p Palette) myui.Element {
	return myui.Box().Style(style.Height(1), style.MarginY(2), style.MarginX(4), style.Background(p.Line))
}

// Item adds an interactive `paper` menu item row.
func (m *PaperMenu) Item(iconName, label, shortcut string, danger bool, onClick func()) myui.Element {
	el := styleMenuRow(m.Parts.Item(), iconName, label, shortcut, danger, m.p)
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
		style.Justify(style.Start),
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
		style.Justify(style.Start),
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
		style.Justify(style.Start),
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
