package design

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

// BreadcrumbItem describes one segment in a Breadcrumb trail.
type BreadcrumbItem struct {
	ID      string
	Label   string
	OnClick func()
}

// NotificationOptions configures a Notification card.
type NotificationOptions struct {
	Title       string
	Body        string
	ActionLabel string
	Tone        TagTone
	OnAction    func()
	OnDismiss   func()
}

var (
	buiPageBtnBase = style.Of(
		style.Height(DefaultControlHeights.Compact),
		style.MinWidth(DefaultControlHeights.Compact),
		style.PaddingX(6),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(DefaultRadii.SM),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	buiNotifCardBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(10, 12),
		style.Gap(10),
		style.Align(style.Start),
		style.Radius(DefaultRadii.LG),
		style.BorderWidth(1),
	)
)

// Breadcrumb renders a horizontal navigation trail with clickable ancestor items.
func Breadcrumb(items []BreadcrumbItem, p Palette) myui.Element {
	return myui.Row().Role(myui.RoleNavigation).Label("breadcrumb").Style(
		style.Gap(4),
		style.Align(style.Center),
		style.MinWidth(0),
		style.Wrap(true),
	).Children(func() {
		for idx, item := range items {
			it := item
			isLast := idx == len(items)-1
			if idx > 0 {
				myui.Text("/").Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
			}
			if isLast || it.OnClick == nil {
				col := p.Muted
				if isLast {
					col = p.Ink
				}
				myui.Text(it.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.FontWeight(FontWeightRegular),
					style.TextColor(col),
					style.SingleLine(true),
				)
			} else {
				myui.ButtonBase().
					Label("breadcrumb-"+it.ID).
					Style(
						style.PaddingX(4),
						style.PaddingY(1),
						style.Radius(DefaultRadii.SM),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
						style.FocusVisible(style.BorderWidth(1), style.BorderColor(p.Focus)),
					).
					OnClick(it.OnClick).
					Children(func() {
						myui.Text(it.Label).Style(
							style.Font(DefaultTypography.Sans),
							style.FontSize(DefaultTypography.SizeSM.Size),
							style.FontWeight(FontWeightRegular),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
			}
		}
	})
}

// Pagination renders previous/next controls and numbered page buttons.
func Pagination(page, totalPages int, onPage func(int), p Palette) myui.Element {
	if totalPages < 1 {
		totalPages = 1
	}
	if page < 1 {
		page = 1
	}
	if page > totalPages {
		page = totalPages
	}
	return myui.Row().Role(myui.RoleNavigation).Label("pagination").Style(
		style.Gap(4),
		style.Align(style.Center),
		style.NoShrink(true),
	).Children(func() {
		prevDisabled := page <= 1
		prevBtn := myui.ButtonBase().Label("pagination-prev").AccessDisabled(prevDisabled).BaseStyle(
			buiPageBtnBase,
			style.Background(p.Page),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		)
		if !prevDisabled && onPage != nil {
			prevBtn.OnClick(func() { onPage(page - 1) })
		}
		var prevHG *HoverGroup
		if !prevDisabled {
			prevHG = NewHoverGroup()
			prevBtn = prevHG.Attach(prevBtn)
		}
		prevBtn.Children(func() {
			col := p.Muted
			if prevDisabled {
				col = p.Faint
				IconWithOptions("previous", IconOptions{Size: IconSizeXS, Color: col, Still: true})
				return
			}
			prevHG.Icon("previous", IconSizeXS, col)
		})

		start, end := paginationWindow(page, totalPages)
		for num := start; num <= end; num++ {
			n := num
			active := n == page
			bg, border, fg := p.Page, p.Line, p.Muted
			if active {
				bg, border, fg = p.Accent, p.Accent, p.OnAccent
			}
			btn := myui.ButtonBase().
				Label(fmt.Sprintf("pagination-page-%d", n)).
				AccessSelected(active).
				BaseStyle(
					buiPageBtnBase,
					style.Background(bg),
					style.BorderColor(border),
					style.FocusVisible(style.BorderColor(p.Focus)),
				)
			if !active {
				btn.Style(style.Hover(style.Background(p.Hover)))
				if onPage != nil {
					btn.OnClick(func() { onPage(n) })
				}
			}
			btn.Children(func() {
				myui.Text(strconv.Itoa(n)).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.FontWeight(FontWeightRegular),
					style.FontFeatures("tnum"),
					style.TextColor(fg),
					style.SingleLine(true),
				)
			})
		}

		nextDisabled := page >= totalPages
		nextBtn := myui.ButtonBase().Label("pagination-next").AccessDisabled(nextDisabled).BaseStyle(
			buiPageBtnBase,
			style.Background(p.Page),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		)
		if !nextDisabled && onPage != nil {
			nextBtn.OnClick(func() { onPage(page + 1) })
		}
		var nextHG *HoverGroup
		if !nextDisabled {
			nextHG = NewHoverGroup()
			nextBtn = nextHG.Attach(nextBtn)
		}
		nextBtn.Children(func() {
			col := p.Muted
			if nextDisabled {
				col = p.Faint
				IconWithOptions("next", IconOptions{Size: IconSizeXS, Color: col, Still: true})
				return
			}
			nextHG.Icon("next", IconSizeXS, col)
		})
	})
}

func paginationWindow(page, total int) (int, int) {
	const maxShown = 5
	if total <= maxShown {
		return 1, total
	}
	start := max(1, page-2)
	end := start + maxShown - 1
	if end > total {
		end = total
		start = max(1, end-maxShown+1)
	}
	return start, end
}

// Progress renders a horizontal linear progress bar supporting determinate ratios [0,1]
// and an animated indeterminate mode that honors MotionDisabled().
func Progress(ratio float32, indeterminate bool, p Palette) myui.Element {
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	return myui.Box().Role(myui.RoleProgress).Label("progress").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(60),
		style.Height(6),
		style.Radius(DefaultRadii.Full),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		rad := r.H * 0.5
		pt.Fill(r, p.Hover, rad)
		if indeterminate {
			segW := r.W * 0.34
			offset := float32(0.33)
			if !MotionDisabled() {
				t := float32(myui.Current().Now().UnixMilli()%1200) / 1200.0
				offset = t * (1.0 - 0.34)
				pt.AnimationFrame()
			}
			pt.Fill(myui.Rect{X: r.X + r.W*offset, Y: r.Y, W: segW, H: r.H}, p.Accent, rad)
			return
		}
		if ratio > 0 {
			pt.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W * ratio, H: r.H}, p.Accent, rad)
		}
	})
}

// Meter renders a labeled horizontal gauge bar with semantic tone fill and tabular percentage readout.
func Meter(value, maxVal float32, label string, tone TagTone, p Palette) myui.Element {
	if maxVal <= 0 {
		maxVal = 100
	}
	ratio := value / maxVal
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	fillCol := p.Accent
	switch tone {
	case TagToneOk:
		fillCol = p.Leaf
	case TagToneWarn:
		fillCol = p.Wheat
	case TagToneBad:
		fillCol = p.Berry
	case TagToneInfo:
		fillCol = p.Water
	case TagToneNeutral:
		fillCol = p.Muted
	}
	pct := int(ratio*100 + 0.5)
	return myui.Column().Role(myui.RoleMeter).Label("meter-"+label).Style(
		style.Width(style.Percent(100)),
		style.MinWidth(80),
		style.Gap(4),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.Text(label).Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.FontWeight(FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			myui.Textf("%d%%", pct).Style(
				style.NoShrink(true),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.FontWeight(FontWeightRegular),
				style.FontFeatures("tnum"),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
		})
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(6)).Draw(func(pt *myui.Painter, r myui.Rect) {
			rad := r.H * 0.5
			pt.Fill(r, p.Hover, rad)
			if ratio > 0 {
				pt.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W * ratio, H: r.H}, fillCol, rad)
			}
		})
	})
}

// TagToneWarn aliases TagToneWait for readability in Meter/Notification callers.
const TagToneWarn = TagToneWait

// Announcement renders a soft-tinted top-of-page announcement strip with optional action and dismiss controls.
func Announcement(title, body, actionLabel string, onAction, onDismiss func(), p Palette) myui.Element {
	return myui.Row().Role(myui.RoleStatus).Label("announcement").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(10, 14),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Radius(DefaultRadii.LG),
		style.Background(p.OkSoft),
		style.BorderWidth(1),
		style.BorderColor(p.Accent.Alpha(0.28)),
	).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			Icon("idea", IconSizeSM, p.OkInk)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				if title != "" {
					myui.Text(title).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.SizeSM.Size),
						style.LineHeight(DefaultTypography.SizeSM.LineHeight),
						style.FontWeight(FontWeightMedium),
						style.TextColor(p.OkInk),
						style.SingleLine(true),
					)
				}
				if body != "" {
					myui.Text(body).Style(
						style.Font(DefaultTypography.Sans),
						style.FontSize(DefaultTypography.SizeXS.Size),
						style.LineHeight(DefaultTypography.SizeXS.LineHeight),
						style.TextColor(p.Ink),
						style.MaxLines(2),
					)
				}
			})
		})
		myui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			if actionLabel != "" {
				btn := Button(actionLabel, ButtonOptions{Tone: ButtonPrimary, Size: ControlSizeSM}, p)
				if onAction != nil {
					btn.OnClick(onAction)
				}
			}
			if onDismiss != nil {
				CloseButton("Dismiss announcement", p).OnClick(onDismiss)
			}
		})
	})
}

// Notification renders a structured elevated notification card with tone icon, copy, action, and close button.
func Notification(opts NotificationOptions, p Palette) myui.Element {
	tone := opts.Tone
	if tone == "" {
		tone = TagToneInfo
	}
	_, fg := p.TagColors(tone)
	iconName := "info"
	switch tone {
	case TagToneOk:
		iconName = "ticked"
	case TagToneBad:
		iconName = "cross"
	case TagToneWait:
		iconName = "warn"
	}
	return myui.Row().Role(myui.RoleStatus).Label("notification").BaseStyle(
		buiNotifCardBase,
		style.Background(p.Elevated),
		style.BorderColor(p.Line),
		style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
	).Children(func() {
		myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() {
			Icon(iconName, IconSizeMD, fg)
		})
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			if opts.Title != "" {
				myui.Text(opts.Title).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.LineHeight(DefaultTypography.SizeSM.LineHeight),
					style.FontWeight(FontWeightMedium),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
			}
			if opts.Body != "" {
				myui.Text(opts.Body).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeXS.Size),
					style.LineHeight(DefaultTypography.SizeXS.LineHeight),
					style.TextColor(p.Muted),
					style.MaxLines(3),
				)
			}
			if opts.ActionLabel != "" {
				myui.Row().Style(style.PaddingTop(2)).Children(func() {
					btn := Button(opts.ActionLabel, ButtonOptions{Tone: ButtonSecondary, Size: ControlSizeSM}, p)
					if opts.OnAction != nil {
						btn.OnClick(opts.OnAction)
					}
				})
			}
		})
		if opts.OnDismiss != nil {
			CloseButton("Dismiss notification", p).OnClick(opts.OnDismiss)
		}
	})
}

// MetricCardOptions configures a MetricCard KPI readout.
type MetricCardOptions struct {
	Label         string
	Value         string
	Delta         string
	ValueColor    style.Color
	HasValueColor bool
}

// CalloutTone classifies semantic coloring for CalloutBox and CalloutCard.
type CalloutTone string

const (
	CalloutInfo    CalloutTone = "info"
	CalloutTip     CalloutTone = "tip"
	CalloutWarning CalloutTone = "warning"
	CalloutDanger  CalloutTone = "danger"
	CalloutSuccess CalloutTone = "success"
)

// TableColumn describes a column header and alignment for DataTable.
type TableColumn struct {
	Label string
	Align style.Alignment
}

// PillChoice describes one selectable pill tab or option.
type PillChoice struct {
	ID    string
	Label string
}

// CardBox renders a bordered surface card with optional title and subtitle header.
func CardBox(title, subtitle string, p Palette, children func()) myui.Element {
	return myui.Column().Style(
		style.Gap(8),
		style.Padding(12),
		style.Radius(DefaultRadii.LG),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		if title != "" || subtitle != "" {
			myui.Column().Style(style.Gap(2)).Children(func() {
				if title != "" {
					Text(title, RoleHeading, p)
				}
				if subtitle != "" {
					Text(subtitle, RoleMuted, p)
				}
			})
		}
		if children != nil {
			children()
		}
	})
}

// MetricCard renders a bordered KPI metric card with label, prominent value, and optional delta.
func MetricCard(opts MetricCardOptions, p Palette) myui.Element {
	valColor := p.Ink
	if opts.HasValueColor {
		valColor = opts.ValueColor
	}
	return myui.Column().Style(
		style.Gap(4),
		style.Padding(10),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		Text(opts.Label, RoleCaption, p)
		Text(opts.Value, RoleMetric, p, style.TextColor(valColor))
		if opts.Delta != "" {
			Text(opts.Delta, RoleCaption, p, style.TextColor(p.Accent))
		}
	})
}

// ProgressCard renders a bordered card with a label, tabular percentage readout, and Progress bar.
func ProgressCard(label string, ratio float64, p Palette) myui.Element {
	if math.IsNaN(ratio) || ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	pct := fmt.Sprintf("%d%%", int(math.Round(ratio*100)))
	return myui.Column().Style(
		style.Gap(6),
		style.Padding(10),
		style.Radius(DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			Text(label, RoleCaption, p)
			Text(pct, RoleCaption, p, style.TextColor(p.Ink), style.FontFeatures("tnum"), style.NoWrap(true))
		})
		Progress(float32(ratio), false, p)
	})
}

// CalloutColors returns (leftBorder, background, titleForeground) for a CalloutTone.
func CalloutColors(tone CalloutTone, p Palette) (border, bg, titleFG style.Color) {
	switch tone {
	case CalloutTip:
		return p.Accent, p.OkSoft, p.OkInk
	case CalloutWarning:
		return p.Wheat, p.WarnSoft, p.WarnInk
	case CalloutDanger:
		return p.Berry, p.BadSoft, p.Berry
	case CalloutSuccess:
		return p.Leaf, p.OkSoft, p.OkInk
	default:
		return p.Water, p.Side, p.Water
	}
}

// CalloutBox renders a left-accented tinted callout container with an optional title and custom body.
func CalloutBox(tone CalloutTone, title string, p Palette, body func()) myui.Element {
	border, bg, titleFG := CalloutColors(tone, p)
	return myui.Row().Style(
		style.Radius(DefaultRadii.MD),
		style.Background(bg),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Box().Style(style.Width(3), style.Background(border))
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.PaddingX(12), style.PaddingY(8)).Children(func() {
			if strings.TrimSpace(title) != "" {
				Text(title, RoleHeading, p, style.TextColor(titleFG))
			}
			if body != nil {
				body()
			}
		})
	})
}

// CalloutCard renders a left-accented tinted callout with an optional title and plain text body.
func CalloutCard(tone CalloutTone, title, body string, p Palette) myui.Element {
	return CalloutBox(tone, title, p, func() {
		Text(body, RoleBody, p)
	})
}

// LabeledDivider renders a horizontal rule with an optional centered muted label.
func LabeledDivider(label string, p Palette) myui.Element {
	return myui.Row().Style(style.Gap(8), style.Align(style.Center), style.MarginY(4)).Children(func() {
		myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
		if label != "" {
			Text(label, RoleCaption, p, style.TextColor(p.Faint), style.NoWrap(true))
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
		}
	})
}

// DataTable renders a bordered table with header row, dividers, and zebra-striped rows.
func DataTable(columns []TableColumn, rows [][]string, p Palette) myui.Element {
	return myui.Column().Style(
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(DefaultRadii.MD),
		style.Overflow(style.Clip),
	).Children(func() {
		if len(columns) > 0 {
			myui.Row().Style(style.Background(p.Side), style.PaddingX(8), style.PaddingY(6), style.Gap(8)).Children(func() {
				for _, col := range columns {
					Text(col.Label, RoleMuted, p,
						style.Grow(1),
						style.TextAlign(col.Align),
						style.FontWeight(FontWeightMedium),
						style.TextColor(p.Ink),
					)
				}
			})
		}
		for rIdx, row := range rows {
			Divider(p)
			rowAttrs := []style.Attr{style.PaddingX(8), style.PaddingY(5), style.Gap(8)}
			if rIdx%2 == 1 {
				rowAttrs = append(rowAttrs, style.Background(p.Hover))
			}
			myui.Row().Style(rowAttrs...).Children(func() {
				for cIdx, cell := range row {
					align := style.Start
					if cIdx < len(columns) {
						align = columns[cIdx].Align
					}
					Text(cell, RoleBody, p, style.Grow(1), style.TextAlign(align))
				}
			})
		}
	})
}

// PillButton renders a compact bordered pill button with explicit surface, border, and ink colors.
func PillButton(label string, bg, border, fg style.Color, onClick func()) myui.Element {
	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.PaddingX(10),
		style.PaddingY(4),
		style.Radius(DefaultRadii.MD),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Cursor(style.CursorPointer),
	).Label(label)
	if onClick != nil {
		el = el.OnClick(onClick)
	}
	return el.Children(func() {
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(fg),
			style.NoWrap(true),
		)
	})
}

// PillTabs renders a horizontal row of selectable pill tabs separated by a divider from body.
func PillTabs(tabs []PillChoice, activeID string, onSelect func(string), p Palette, body func()) myui.Element {
	return myui.Column().Style(style.Gap(8)).Children(func() {
		myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
			for _, tab := range tabs {
				t := tab
				bg, border, fg := p.Page, p.Line, p.Muted
				if t.ID == activeID {
					bg, border, fg = p.Selected, p.Accent, p.Ink
				}
				PillButton(t.Label, bg, border, fg, func() {
					if onSelect != nil {
						onSelect(t.ID)
					}
				})
			}
		})
		Divider(p)
		if body != nil {
			body()
		}
	})
}

// PillSelect renders a labeled group of selectable pill options.
func PillSelect(label string, options []PillChoice, selected string, onSelect func(string), p Palette) myui.Element {
	return myui.Column().Style(style.Gap(6)).Children(func() {
		if label != "" {
			Text(label, RoleMuted, p)
		}
		myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
			for _, opt := range options {
				o := opt
				bg, border, fg := p.Page, p.Line, p.Muted
				if o.ID == selected {
					bg, border, fg = p.Selected, p.Accent, p.Ink
				}
				PillButton(o.Label, bg, border, fg, func() {
					if onSelect != nil {
						onSelect(o.ID)
					}
				})
			}
		})
	})
}

// NavRowProps configures a unified sidebar navigation or selectable list row.
type NavRowProps struct {
	Label     string      // accessibility / test label (defaults to Text)
	Icon      string      // optional 14px leading icon name
	Leading   func()      // optional custom leading slot (takes precedence over Icon)
	Text      string      // primary single-line label
	Subtext   string      // optional secondary muted line below Text
	Trailing  func()      // optional right-aligned slot (count pill, timestamp, badge)
	Active    bool        // static active state
	ActiveFn  func() bool // optional reactive active state (overrides Active when non-nil)
	Compact   bool        // use compact 28px single-line height instead of standard 32px
	Emphasize bool        // lightly emphasize primary text (e.g. unread state) with Medium weight
	OnClick   func()
}

// NavRow renders the canonical Papertrails sidebar navigation / list row with unified
// background selection, hover, spacing, and typography (no ad-hoc accent bars).
func NavRow(props NavRowProps, p Palette) myui.Element {
	label := props.Label
	if label == "" {
		label = props.Text
	}
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.PaddingX(10),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.Start),
		style.Radius(DefaultRadii.MD),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderWidth(1), style.BorderColor(p.Focus)),
		style.Cursor(style.CursorPointer),
	}
	if props.Subtext != "" {
		attrs = append(attrs, style.PaddingY(7), style.MinHeight(40))
	} else if props.Compact {
		attrs = append(attrs, style.Height(28), style.Gap(8))
	} else {
		attrs = append(attrs, style.Height(32))
	}

	if props.ActiveFn != nil {
		isActive := props.ActiveFn
		attrs = append(attrs, style.Background(func() style.Color {
			if isActive() {
				return p.Selected
			}
			return style.Transparent
		}))
	} else if props.Active {
		attrs = append(attrs, style.Background(p.Selected))
	} else {
		attrs = append(attrs, style.Background(style.Transparent))
	}

	btn := myui.ButtonBase().Label(label).Style(attrs...)
	if props.ActiveFn == nil && props.Active {
		btn = btn.AccessSelected(true)
	}
	if props.OnClick != nil {
		btn = btn.OnClick(props.OnClick)
	}

	return btn.Children(func() {
		fgStatic := p.Muted
		if props.Active || props.Subtext != "" {
			fgStatic = p.Ink
		}
		if props.Leading != nil {
			props.Leading()
		} else if props.Icon != "" {
			if props.ActiveFn != nil {
				isActive := props.ActiveFn
				IconReactive(func() string { return props.Icon }, 14, func() style.Color {
					if isActive() {
						return p.Ink
					}
					return p.Muted
				})
			} else {
				Icon(props.Icon, 14, fgStatic)
			}
		}

		textExtra := []style.Attr{style.Grow(1), style.MinWidth(0)}
		if props.Emphasize {
			textExtra = append(textExtra, style.FontWeight(FontWeightMedium))
		}
		if props.ActiveFn != nil {
			isActive := props.ActiveFn
			textExtra = append(textExtra, style.TextColor(func() style.Color {
				if isActive() || props.Subtext != "" {
					return p.Ink
				}
				return p.Muted
			}))
		} else {
			textExtra = append(textExtra, style.TextColor(fgStatic))
		}

		if props.Subtext == "" {
			Ellipsis(props.Text, RoleBody, p, textExtra...)
		} else {
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				Ellipsis(props.Text, RoleBody, p, textExtra...)
				Ellipsis(props.Subtext, RoleMuted, p)
			})
		}

		if props.Trailing != nil {
			props.Trailing()
		}
	})
}

// SectionGroup renders a titled rounded-XL elevated card container shared by Settings,
// Runtimes, Agents, and inspector forms.
func SectionGroup(title, note string, p Palette, body func()) myui.Element {
	return myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		if title != "" || note != "" {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
				if title != "" {
					Text(title, RoleMuted, p)
				}
				if note != "" {
					Text(note, RoleCaption, p)
				}
			})
		}
		myui.Column().
			Style(
				style.Width(style.Percent(100)),
				style.Radius(DefaultRadii.XL),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Overflow(style.Clip),
			).
			Children(body)
	})
}

// SettingRow renders one horizontal setting/property row inside a SectionGroup with
// left title/hint and right-aligned control slot.
func SettingRow(title, hint string, last bool, p Palette, control func()) myui.Element {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(52),
		style.Padding(12, 16, 12, 16),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	return myui.Row().Style(attrs...).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			Text(title, RoleBody, p)
			if hint != "" {
				Text(hint, RoleMuted, p)
			}
		})
		if control != nil {
			control()
		}
	})
}

var sectionTitleBase = style.Of(
	style.Grow(1),
	style.MinWidth(0),
	style.Gap(2),
)

// ViewHeader renders a single Papertrails 44px toolbar shared across workbench pages.
func ViewHeader(p Palette, icon, title, subtitle string, right func()) myui.Element {
	return Toolbar(p, func() {
		if icon != "" {
			Icon(icon, 14, p.Muted)
		}
		Text(title, RoleHeading, p, style.SingleLine(true))
		if subtitle != "" {
			Tag(subtitle, TagToneNeutral, p)
		}
	}, right)
}

// SectionTitle renders a standard heading paired with an optional muted hint.
func SectionTitle(p Palette, title, hint string) myui.Element {
	return myui.Column().BaseStyle(sectionTitleBase).Children(func() {
		Text(title, RoleHeading, p)
		if hint != "" {
			Text(hint, RoleMuted, p)
		}
	})
}

// WindowWidthOf returns the current window width from a MyGo UI context, or 0 if nil.
func WindowWidthOf(ctx *myui.Context) float32 {
	if ctx != nil {
		return ctx.Size().Get().Width
	}
	return 0
}

// TruncateRunes truncates s to at most maxLen runes, appending an ellipsis when trimmed.
func TruncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

// PickLocale returns zhVal when zh is true, otherwise enVal.
func PickLocale(zh bool, zhVal, enVal string) string {
	if zh {
		return zhVal
	}
	return enVal
}

// FormatHumanBytes formats a byte count into human-readable B/KB/MB/GB text.
func FormatHumanBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// FormatCompactTokens formats token counts compactly (e.g. `12.4k`, `1.2M`).
func FormatCompactTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return strconv.FormatInt(n, 10)
	}
}

// EncodeQRBitmap renders text into a crisp pixelated QR code bitmap with a white quiet zone.
func EncodeQRBitmap(text string, quietZone, modulePx int) (*myui.Bitmap, error) {
	if text == "" {
		return nil, errors.New("qr text is empty")
	}
	if quietZone < 0 {
		quietZone = 2
	}
	if modulePx <= 0 {
		modulePx = 6
	}
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		code, err = qr.Encode(text, qr.L)
		if err != nil {
			return nil, err
		}
	}
	totalPx := (code.Size + 2*quietZone) * modulePx
	img := image.NewRGBA(image.Rect(0, 0, totalPx, totalPx))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}), image.Point{}, draw.Src)

	black := color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}
	for y := range code.Size {
		py0 := (y + quietZone) * modulePx
		for x := range code.Size {
			if !code.Black(x, y) {
				continue
			}
			px0 := (x + quietZone) * modulePx
			for dy := range modulePx {
				for dx := range modulePx {
					img.SetRGBA(px0+dx, py0+dy, black)
				}
			}
		}
	}
	return myui.NewBitmap(img).Pixelated(), nil
}
