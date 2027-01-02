package settings

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// Group renders a titled Settings section card using the canonical design.SectionGroup.
func group(p design.Palette, title, note string, body func()) {
	design.SectionGroup(title, note, p, body)
}

// Row stacks its controls when the remaining column would force hints into
// very narrow lines. Keep the controls mounted through zoom and resize.
func intRow(p design.Palette, title, hint string, last bool, control func()) {
	row := design.SettingRow(title, hint, last, p, control)
	size := row.Size()
	row.Style(style.When(func() bool {
		return size.Get().Width < 440
	}, style.Direction(style.Vertical), style.Align(style.Start), style.Gap(8)))
}

func groupContainsTab(g NavGroup, activeTab string) bool {
	for _, it := range g.Items {
		if it.ID == activeTab {
			return true
		}
	}
	return false
}

// Sidebar renders the 216px two-level indented Settings navigation tree:
// 5 top-level mental domains with collapsible indented sub-items along a crisp vertical guide rail.
func sidebarImpl(p design.Palette, props SidebarProps) {
	myui.Column().
		Label("settings-sidebar").
		Style(
			style.Width(216),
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

			sv := design.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.Padding(8, 8, 10, 8), style.Gap(5)).
					Children(func() {
						myui.Dynamic(func() {
							if props.RenderSearchResults != nil && props.RenderSearchResults() {
								return
							}
							activeTab := props.ActiveTab
							if props.ActiveTabFn != nil {
								activeTab = props.ActiveTabFn()
							}
							groups := props.Groups
							if props.GroupsFn != nil {
								groups = props.GroupsFn()
							}
							if len(groups) == 0 {
								groups = DefaultNavGroups()
							}
							collapsedMap := props.CollapsedDomains
							if props.CollapsedDomainsFn != nil {
								collapsedMap = props.CollapsedDomainsFn()
							}
							for _, g := range groups {
								grp := g
								domainID := grp.ID
								if domainID == "" {
									domainID = grp.Title
								}
								hasActive := groupContainsTab(grp, activeTab)
								collapsed := collapsedMap != nil && collapsedMap[domainID] && !hasActive

								myui.Column().
									Style(style.Width(style.Percent(100)), style.Gap(2)).
									Children(func() {
										if grp.Title != "" {
											icoColor := p.Muted
											if hasActive {
												icoColor = p.Accent
											}
											caretIcon := "chevronDown"
											if collapsed {
												caretIcon = "chevronRight"
											}
											myui.ButtonBase().
												Label("settings-domain-"+domainID).
												Style(
													style.Direction(style.Horizontal),
													style.Width(style.Percent(100)),
													style.Height(28),
													style.PaddingX(8),
													style.Gap(7),
													style.Align(style.Center),
													style.Justify(style.Start),
													style.Radius(design.DefaultRadii.MD),
													style.Background(style.Transparent),
													style.Hover(style.Background(p.Hover)),
													style.Cursor(style.CursorPointer),
												).
												OnClick(func() {
													if !hasActive && len(grp.Items) > 0 && props.OnSelectTab != nil {
														if collapsed && props.OnToggleDomain != nil {
															props.OnToggleDomain(domainID)
														}
														props.OnSelectTab(grp.Items[0].ID)
														return
													}
													if props.OnToggleDomain != nil {
														props.OnToggleDomain(domainID)
													}
												}).
												Children(func() {
													if grp.Icon != "" {
														design.Icon(grp.Icon, 13.5, icoColor)
													}
													myui.Text(grp.Title).Style(
														design.FontSans(),
														style.FontSize(12.5),
														style.FontWeight(design.FontWeightMedium),
														style.TextColor(p.Ink),
														style.SingleLine(true),
														style.Grow(1),
														style.MinWidth(0),
													)
													design.Icon(caretIcon, 11, p.Faint)
												})
										}

										if !collapsed {
											// Indented Level-2 children along a vertical guide rail.
											myui.Column().
												Style(
													style.Width(style.Percent(100)),
													style.PaddingLeft(14),
												).
												Children(func() {
													myui.Column().
														Style(
															style.Width(style.Percent(100)),
															style.PaddingLeft(8),
															style.Gap(1),
															style.BorderWidth(0, 0, 0, 1),
															style.BorderColor(p.LineStrong),
														).
														Children(func() {
															for _, it := range grp.Items {
																cur := it
																renderTreeChildRow(p, cur, cur.ID == activeTab, props.OnSelectTab)
															}
														})
												})
										}
									})
							}
						})
					})
			})
			if props.ScrollState != nil {
				sv.TrackScroll(props.ScrollState)
			}
			sv.Style(style.Grow(1), style.MinHeight(0))

			myui.ButtonBase().
				Label("settings-shortcuts-btn").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(38),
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

func renderTreeChildRow(p design.Palette, item NavItem, active bool, onSelect func(string)) {
	bg := style.Transparent
	textCol := p.Muted
	weight := design.FontWeightRegular
	if active {
		bg = p.Selected
		textCol = p.Ink
		weight = design.FontWeightMedium
	}
	lbl := item.Label
	if lbl == "" {
		lbl = item.ID
	}

	btn := myui.ButtonBase().
		Label(lbl).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(28),
			style.PaddingX(10),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.Start),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Cursor(style.CursorPointer),
			style.FocusVisible(style.BorderWidth(1), style.BorderColor(p.Focus)),
		)
	if !active {
		btn.Style(style.Hover(style.Background(p.Hover)))
	}
	btn.OnClick(func() {
		if onSelect != nil {
			onSelect(item.ID)
		}
	}).Children(func() {
		myui.Text(item.Text).Style(
			design.FontSans(),
			style.FontSize(12.5),
			style.FontWeight(weight),
			style.TextColor(textCol),
			style.SingleLine(true),
			style.Grow(1),
			style.MinWidth(0),
		)
		if item.Badge != "" {
			myui.Text(item.Badge).Style(
				design.FontMono(),
				style.FontSize(10.5),
				style.TextColor(p.Faint),
				style.NoShrink(true),
			)
		}
	})
}
