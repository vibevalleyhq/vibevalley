package settings

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Group renders a titled Settings section card (header + rounded-XL elevated card).
func Group(p design.Palette, title, note string, body func()) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Muted),
			)
			if note != "" {
				myui.Text(note).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.FontWeight(400),
					style.TextColor(p.Faint),
				)
			}
		})
		myui.Column().
			Style(
				style.Width(style.Percent(100)),
				style.Radius(components.DefaultRadii.XL),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Overflow(style.Clip),
			).
			Children(body)
	})
}

// Row renders one horizontal setting row inside a Group card with title/hint on the left
// and a right-aligned control slot.
func Row(p design.Palette, title, hint string, last bool, control func()) {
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
	myui.Row().Style(attrs...).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.TextColor(p.Ink),
			)
			if hint != "" {
				myui.Text(hint).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
			}
		})
		if control != nil {
			control()
		}
	})
}

// Sidebar renders the 224px Settings navigation sidebar with exact 1-to-1 active highlighting,
// scrollable group list, optional search box/results slots, and pinned Shortcuts button.
func Sidebar(p design.Palette, props SidebarProps) {
	groups := props.Groups
	if len(groups) == 0 {
		groups = DefaultNavGroups()
	}

	myui.Column().
		Label("settings-sidebar").
		Style(
			style.Width(224),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			if props.RenderSearchBox != nil {
				myui.Row().
					DragWindow().
					Style(
						style.Height(44),
						style.PaddingX(10),
						style.Align(style.Center),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(props.RenderSearchBox)
			}

			components.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.Padding(8, 8, 8, 8), style.Gap(10)).
					Children(func() {
						myui.Dynamic(func() {
							if props.RenderSearchResults != nil && props.RenderSearchResults() {
								return
							}
							for _, g := range groups {
								grp := g
								myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
									if grp.Title != "" {
										myui.Box().Style(style.PaddingX(10), style.PaddingTop(4), style.PaddingBottom(2)).Children(func() {
											myui.Text(grp.Title).Style(
												style.Font(design.DefaultTypography.Sans),
												style.FontSize(11),
												style.FontWeight(500),
												style.TextColor(p.Faint),
											)
										})
									}
									for _, it := range grp.Items {
										cur := it
										isActive := cur.ID == props.ActiveTab
										bg := style.Transparent
										fg := p.Muted
										if isActive {
											bg = p.Selected
											fg = p.Ink
										}
										myui.ButtonBase().
											Label(cur.Label).
											Style(
												style.Direction(style.Horizontal),
												style.Width(style.Percent(100)),
												style.Height(32),
												style.PaddingX(10),
												style.Gap(10),
												style.Align(style.Center),
												style.Justify(style.Start),
												style.Radius(components.DefaultRadii.MD),
												style.Background(bg),
												style.Hover(style.Background(p.Hover)),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												if props.OnSelectTab != nil {
													props.OnSelectTab(cur.ID)
												}
											}).
											Children(func() {
												if isActive {
													myui.Box().Style(style.Width(2), style.Height(14), style.Radius(components.DefaultRadii.Full), style.Background(p.Accent), style.NoShrink(true))
												}
												components.Icon(cur.Icon, 14, fg)
												components.EllipsisText(cur.Text,
													style.Grow(1),
													style.MinWidth(0),
													style.Font(design.DefaultTypography.Sans),
													style.FontSize(13),
													style.FontWeight(500),
													style.TextColor(fg),
												)
											})
									}
								})
							}
						})
					})
			}).Style(style.Grow(1), style.MinHeight(0))

			myui.ButtonBase().
				Label("settings-shortcuts-btn").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(40),
					style.PaddingX(14),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
					style.Background(style.Transparent),
					style.Hover(style.Background(p.Hover)),
					style.FocusVisible(style.BorderColor(p.Focus)),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
				).
				OnClick(func() {
					if props.OnOpenShortcuts != nil {
						props.OnOpenShortcuts()
					}
				}).
				Children(func() {
					myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
						components.Icon("info", 13.5, p.Muted)
						myui.Text(locales.SettingsShortcuts()).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					})
					components.KeyCap("?", p)
				})
		})
}
