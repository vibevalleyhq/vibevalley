package design

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// ChipOptions configures a BoardUI Chip badge.
type ChipOptions struct {
	Tone TagTone
	Icon string
	Soft bool
}

// BreadcrumbItem describes one segment in a Breadcrumb trail.
type BreadcrumbItem struct {
	ID      string
	Label   string
	OnClick func()
}

// NotificationOptions configures a BoardUI Notification card.
type NotificationOptions struct {
	Title       string
	Body        string
	ActionLabel string
	Tone        TagTone
	OnAction    func()
	OnDismiss   func()
}

var (
	buiChipBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(22),
		style.NoShrink(true),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(4),
		style.PaddingX(8),
		style.Radius(DefaultRadii.Full),
		style.BorderWidth(1),
	)
	buiCounterBase = style.Of(
		style.NoShrink(true),
		style.Radius(DefaultRadii.Full),
		style.PaddingX(6),
		style.PaddingY(1),
		style.Align(style.Center),
		style.Justify(style.Center),
	)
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

// Chip renders a compact semantic pill badge with optional leading icon and soft/outlined styling.
func Chip(label string, opts ChipOptions, p Palette) myui.Element {
	tone := opts.Tone
	if tone == "" {
		tone = TagToneNeutral
	}
	bg, fg := p.TagColors(tone)
	border := style.Transparent
	if !opts.Soft {
		border = fg.Alpha(0.25)
	}
	return myui.Row().BaseStyle(
		buiChipBase,
		style.Background(bg),
		style.BorderColor(border),
	).Children(func() {
		if opts.Icon != "" {
			Icon(opts.Icon, IconSizeXS, fg)
		}
		myui.Text(label).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.LineHeight(DefaultTypography.SizeXS.LineHeight),
			style.FontWeight(FontWeightMedium),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}

// Counter renders a tabular-numeral count pill badge.
func Counter(n int, active bool, p Palette) myui.Element {
	bg := p.Hover
	fg := p.Muted
	if active {
		bg = p.Accent.Alpha(0.14)
		fg = p.Accent
	}
	return myui.Box().BaseStyle(
		buiCounterBase,
		style.Background(bg),
	).Children(func() {
		myui.Text(strconv.Itoa(n)).Style(
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.LineHeight(DefaultTypography.Size2XS.LineHeight),
			style.FontWeight(FontWeightMedium),
			style.FontFeatures("tnum"),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}

// Kbd renders a tactile monospace keyboard shortcut cap.
func Kbd(keys string, p Palette) myui.Element {
	return KeyCap(keys, p)
}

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
				wt := style.Weight(FontWeightRegular)
				if isLast {
					col = p.Ink
					wt = FontWeightMedium
				}
				myui.Text(it.Label).Style(
					style.Font(DefaultTypography.Sans),
					style.FontSize(DefaultTypography.SizeSM.Size),
					style.FontWeight(wt),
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
		prevBtn.Children(func() {
			col := p.Muted
			if prevDisabled {
				col = p.Faint
			}
			Icon("previous", IconSizeXS, col)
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
					style.FontWeight(FontWeightMedium),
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
		nextBtn.Children(func() {
			col := p.Muted
			if nextDisabled {
				col = p.Faint
			}
			Icon("next", IconSizeXS, col)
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
				style.FontWeight(FontWeightMedium),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			myui.Textf("%d%%", pct).Style(
				style.NoShrink(true),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.FontWeight(FontWeightMedium),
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
