package settings

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// Group renders a titled Settings section card using the canonical design.SectionGroup.
func Group(p design.Palette, title, note string, body func()) {
	design.SectionGroup(title, note, p, body)
}

// Row renders one horizontal setting row inside a Group card using design.SettingRow.
func Row(p design.Palette, title, hint string, last bool, control func()) {
	design.SettingRow(title, hint, last, p, control)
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

			design.ScrollContainer(p, func() {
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
											design.Text(grp.Title, design.RoleCaption, p)
										})
									}
									for _, it := range grp.Items {
										cur := it
										design.NavRow(design.NavRowProps{
											Label:  cur.Label,
											Icon:   cur.Icon,
											Text:   cur.Text,
											Active: cur.ID == props.ActiveTab,
											OnClick: func() {
												if props.OnSelectTab != nil {
													props.OnSelectTab(cur.ID)
												}
											},
										}, p)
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
						design.Icon("info", 13.5, p.Muted)
						design.Text(locales.SettingsShortcuts(), design.RoleMuted, p)
					})
					design.KeyCap("?", p)
				})
		})
}
