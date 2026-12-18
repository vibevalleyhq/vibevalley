package settings

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// tr picks the Chinese or English copy for strings that have no locales catalog key yet.
func tr(zh bool, en, cn string) string {
	if zh {
		return cn
	}
	return en
}

// FieldSource resolves a stable, caller-owned draft signal for a keyed form field.
// Panels with a dynamic number of inputs (provider connections, skills, ...) call it
// during render; the owner must return the same signal for the same key every frame.
type FieldSource func(key string) *myui.Signal[string]

// Bind resolves key through fs, returning nil when fs is nil.
func (fs FieldSource) Bind(key string) *myui.Signal[string] {
	if fs == nil {
		return nil
	}
	return fs(key)
}

// BoolSource is the bool counterpart of FieldSource.
type BoolSource func(key string) *myui.Signal[bool]

// Bind resolves key through bs, returning nil when bs is nil.
func (bs BoolSource) Bind(key string) *myui.Signal[bool] {
	if bs == nil {
		return nil
	}
	return bs(key)
}

func caption(p design.Palette, text string, size float32, weight int, c style.Color) myui.Element {
	return myui.Text(text).Style(
		design.FontSans(),
		style.FontSize(size),
		style.FontWeight(weight),
		style.TextColor(c),
	)
}

func mono(p design.Palette, text string, size float32, c style.Color) myui.Element {
	return myui.Text(text).Style(
		design.FontMono(),
		style.FontSize(size),
		style.FontWeight(design.FontWeightRegular),
		style.TextColor(c),
	)
}

// FormBlock renders a padded vertical block (title, optional hint, then body) inside a Group card.
func FormBlock(p design.Palette, title, hint string, last bool, body func()) {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(12, 16, 12, 16),
		style.Gap(8),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Column().Style(attrs...).Children(func() {
		if title != "" {
			caption(p, title, 13, design.FontWeightRegular, p.Ink)
		}
		if hint != "" {
			caption(p, hint, 12, 400, p.Muted)
		}
		if body != nil {
			body()
		}
	})
}

// InputRow renders a labeled single-line text field bound to a caller-owned signal.
func InputRow(p design.Palette, title, hint, placeholder, testID string, value *myui.Signal[string], last bool) {
	FormBlock(p, title, hint, last, func() {
		if value == nil {
			return
		}
		inp := design.TextField(value, placeholder, p)
		if testID != "" {
			inp.Label(testID)
		}
		inp.Style(style.Width(style.Percent(100)))
	})
}

// SaveBarProps configures the sticky dirty/save/undo bar shared by every form panel.
type SaveBarProps struct {
	Zh     bool
	Dirty  bool
	Busy   bool
	Error  string // shown in berry on the left; keeps the bar visible
	Notice string // shown in leaf on the left once a save lands
	TestID string // label prefix; defaults to "settings"
	OnSave func()
	OnUndo func()
}

// SaveBar renders `<TestID>-savebar` with `<TestID>-save` / `<TestID>-undo` buttons.
// It renders nothing when the form is clean and there is no message to show.
func SaveBar(p design.Palette, props SaveBarProps) {
	if !props.Dirty && props.Error == "" && props.Notice == "" {
		return
	}
	id := props.TestID
	if id == "" {
		id = "settings"
	}
	myui.Row().
		Label(id+"-savebar").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 14, 10, 14),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				switch {
				case props.Error != "":
					caption(p, props.Error, 12, 400, p.Berry).Label(id + "-error")
				case props.Notice != "":
					caption(p, props.Notice, 12, 400, p.Leaf).Label(id + "-notice")
				case props.Dirty:
					caption(p, tr(props.Zh, "Unsaved changes", "有未保存的更改"), 12, 400, p.Muted)
				}
			})
			if !props.Dirty {
				return
			}
			myui.Row().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
				design.ActionButton(tr(props.Zh, "Undo", "撤销"), design.ButtonSecondary, p).
					Label(id + "-undo").
					OnClick(func() {
						if props.OnUndo != nil && !props.Busy {
							props.OnUndo()
						}
					})
				label := locales.CommonSave()
				if props.Busy {
					label = tr(props.Zh, "Saving…", "保存中…")
				}
				design.ActionButton(label, design.ButtonPrimary, p).
					Label(id + "-save").
					OnClick(func() {
						if props.OnSave != nil && props.Dirty && !props.Busy {
							props.OnSave()
						}
					})
			})
		})
}

// KeyRowProps configures one secret-key field (provider key, GitHub token, memory key ...).
type KeyRowProps struct {
	AutoFocus   bool
	Zh          bool
	Title       string
	Hint        string
	Status      protocol.KeyStatus
	Draft       *myui.Signal[string]
	Placeholder string
	TestID      string // input label; defaults to "settings-key"
	Removing    bool   // saved key staged for removal
	OnRemove    func(removing bool)
	Last        bool
}

// KeyRow renders the saved-key status chip, a password input for a replacement key and
// a stage/undo removal button. Real secrets never travel back to the UI; only KeyStatus does.
func KeyRow(p design.Palette, props KeyRowProps) {
	id := props.TestID
	if id == "" {
		id = "settings-key"
	}
	has := props.Status.Source != nil
	FormBlock(p, "", "", props.Last, func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
			if props.Title != "" {
				caption(p, props.Title, 13, design.FontWeightRegular, p.Ink)
			}
			myui.Box().Style(style.Grow(1))
			switch {
			case props.Removing:
				design.Tag(tr(props.Zh, "Will be removed", "将被移除"), design.TagToneBad, p).Label(id + "-status")
			case has && *props.Status.Source == protocol.KeySourceConfig:
				design.Tag(tr(props.Zh, "From config file", "来自配置文件"), design.TagToneInfo, p).Label(id + "-status")
			case has:
				txt := tr(props.Zh, "Configured", "已配置")
				if props.Status.Hint != nil && *props.Status.Hint != "" {
					txt += " · " + *props.Status.Hint
				}
				design.Tag(txt, design.TagToneOk, p).Label(id + "-status")
			default:
				design.Tag(tr(props.Zh, "Not set", "未设置"), design.TagToneNeutral, p).Label(id + "-status")
			}
		})
		if props.Hint != "" {
			caption(p, props.Hint, 12, 400, p.Muted)
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
			if props.Draft != nil {
				inp := design.TextField(props.Draft, props.Placeholder, p).
					Password(true).
					Label(id).
					Style(style.Grow(1), style.MinWidth(0), design.FontMono())
				if props.AutoFocus {
					inp.AutoFocus()
				}
			}
			if has && props.OnRemove != nil {
				txt := tr(props.Zh, "Remove", "移除")
				if props.Removing {
					txt = tr(props.Zh, "Keep", "保留")
				}
				design.ActionButton(txt, design.ButtonSecondary, p).
					Label(id + "-remove").
					OnClick(func() { props.OnRemove(!props.Removing) })
			}
		})
	})
}

// ReadinessCardProps configures the per-page "what works / what is missing" card.
type ReadinessCardProps struct {
	Zh                 bool
	Features           []protocol.Feature
	All                map[protocol.Feature]protocol.Readiness
	CollapseSameReason bool
	SelfTab            string // fix links that point at this tab are hidden
	OnFix              func(tab string, missing protocol.Missing)
}

// FeatureLabel returns the human label of a readiness feature.
func FeatureLabel(zh bool, f protocol.Feature) string {
	switch f {
	case protocol.FeatureOrchestrator:
		return tr(zh, "Orchestrator", "编排器")
	case protocol.FeatureImage:
		return tr(zh, "Image generation", "图像生成")
	case protocol.FeatureUnderstanding:
		return tr(zh, "Media understanding", "媒体理解")
	case protocol.FeatureSpeech:
		return tr(zh, "Speech", "语音合成")
	case protocol.FeatureSpeakers:
		return tr(zh, "Speakers", "说话人")
	case protocol.FeatureVoiceDesign:
		return tr(zh, "Voice design", "声音设计")
	case protocol.FeatureTranscription:
		return tr(zh, "Transcription", "语音转写")
	case protocol.FeatureLive:
		return tr(zh, "Live", "实时对话")
	case protocol.FeatureVision:
		return tr(zh, "Vision", "视觉")
	case protocol.FeatureCall:
		return tr(zh, "Voice call", "语音通话")
	default:
		return string(f)
	}
}

// MissingWords explains what is missing for a not-ready feature.
func MissingWords(zh bool, m protocol.Missing) string {
	switch m {
	case protocol.MissingDeepseekKey:
		return tr(zh, "a DeepSeek API key", "需要 DeepSeek API 密钥")
	case protocol.MissingMossAccount:
		return tr(zh, "a MOSS account", "需要 MOSS 账号")
	case protocol.MissingMossKey:
		return tr(zh, "a MOSS API key", "需要 MOSS API 密钥")
	case protocol.MissingMossOff:
		return tr(zh, "MOSS to be enabled", "需要启用 MOSS")
	case protocol.MissingBinding:
		return tr(zh, "a model binding", "需要绑定模型")
	default:
		return string(m)
	}
}

// FixTab maps a missing prerequisite to the Settings nav item that resolves it.
func FixTab(m protocol.Missing) string {
	if m == protocol.MissingBinding {
		return "models"
	}
	return "providers"
}

type readinessRow struct {
	key   string
	ready bool
	text  string
	tab   string
	miss  protocol.Missing
}

func buildReadinessRows(props ReadinessCardProps) []readinessRow {
	var rows []readinessRow
	readyText := func(names string) string {
		return tr(props.Zh, names+" ready", names+" 已就绪")
	}
	lacksText := func(names string, m protocol.Missing) string {
		return tr(props.Zh, names+" needs "+MissingWords(false, m), names+" "+MissingWords(true, m))
	}
	if props.CollapseSameReason {
		var readyNames []string
		order := []protocol.Missing{}
		lacking := map[protocol.Missing][]string{}
		for _, f := range props.Features {
			st, ok := props.All[f]
			if !ok {
				continue
			}
			if st.Ready {
				readyNames = append(readyNames, FeatureLabel(props.Zh, f))
				continue
			}
			m := protocol.MissingDeepseekKey
			if st.Missing != nil {
				m = *st.Missing
			}
			if _, seen := lacking[m]; !seen {
				order = append(order, m)
			}
			lacking[m] = append(lacking[m], FeatureLabel(props.Zh, f))
		}
		if len(readyNames) > 0 {
			rows = append(rows, readinessRow{key: "ready:" + strings.Join(readyNames, ","), ready: true, text: readyText(strings.Join(readyNames, ", "))})
		}
		for _, m := range order {
			rows = append(rows, readinessRow{key: "lacks:" + string(m), text: lacksText(strings.Join(lacking[m], ", "), m), tab: FixTab(m), miss: m})
		}
		return rows
	}
	for _, f := range props.Features {
		st, ok := props.All[f]
		if !ok {
			continue
		}
		name := FeatureLabel(props.Zh, f)
		if st.Ready {
			rows = append(rows, readinessRow{key: "ready:" + string(f), ready: true, text: readyText(name)})
			continue
		}
		m := protocol.MissingDeepseekKey
		if st.Missing != nil {
			m = *st.Missing
		}
		rows = append(rows, readinessRow{key: "lacks:" + string(f), text: lacksText(name, m), tab: FixTab(m), miss: m})
	}
	return rows
}

// ReadinessCard renders `readiness` with one `readiness-row-ready` / `readiness-row-lacking`
// row per feature (or per shared missing reason) and a `readiness-fix` jump link.
func ReadinessCard(p design.Palette, props ReadinessCardProps) {
	rows := buildReadinessRows(props)
	if len(rows) == 0 {
		return
	}
	myui.Column().
		Label("readiness").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(6),
			style.Padding(10, 14, 10, 14),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
		).
		Children(func() {
			for _, r := range rows {
				row := r
				lbl := "readiness-row-lacking"
				if row.ready {
					lbl = "readiness-row-ready"
				}
				myui.Row().Label(lbl).Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					if row.ready {
						design.Icon("check", 14, p.Leaf)
					} else {
						design.Icon("warn", 14, p.Wheat)
					}
					caption(p, row.text, 13, 400, p.Ink)
					if !row.ready && row.tab != props.SelfTab && props.OnFix != nil {
						myui.ButtonBase().
							Label("readiness-fix").
							Style(style.Cursor(style.CursorPointer), style.PaddingX(4)).
							OnClick(func() { props.OnFix(row.tab, row.miss) }).
							Children(func() {
								caption(p, tr(props.Zh, "Fix", "去修复"), 12, design.FontWeightRegular, p.Link)
							})
					}
				})
			}
		})
}

// UnsavedSwitchDialogProps configures the guard shown when leaving a dirty panel.
type UnsavedSwitchDialogProps struct {
	Zh          bool
	Open        *myui.Signal[bool]
	TargetLabel string // destination panel name, shown in the body
	OnSave      func() // save, then switch
	OnDiscard   func() // drop edits, then switch
	OnStay      func() // close and stay
}

// UnsavedSwitchDialog renders the `settings-unsaved-switch` modal with save / discard / stay actions.
func UnsavedSwitchDialog(p design.Palette, props UnsavedSwitchDialogProps) {
	if props.Open == nil {
		return
	}
	call := func(fn func()) {
		props.Open.Set(false)
		if fn != nil {
			fn()
		}
	}
	body := tr(props.Zh, "This page has unsaved changes.", "当前页面有未保存的更改。")
	if props.TargetLabel != "" {
		body = tr(props.Zh, "Leave for \""+props.TargetLabel+"\" with unsaved changes?", "带着未保存的更改前往「"+props.TargetLabel+"」？")
	}
	design.Dialog(props.Open, design.DialogOptions{
		ID:         "settings-unsaved-switch",
		Title:      tr(props.Zh, "Unsaved changes", "未保存的更改"),
		CloseLabel: tr(props.Zh, "Stay", "留下"),
		Width:      420,
		OnClose:    nil,
		Body: func() {
			caption(p, body, 13, 400, p.Ink).Label("settings-unsaved-body")
		},
		Footer: func() {
			design.ActionButton(tr(props.Zh, "Stay", "留下"), design.ButtonSecondary, p).
				Label("settings-unsaved-stay").OnClick(func() { call(props.OnStay) })
			design.ActionButton(tr(props.Zh, "Discard", "放弃更改"), design.ButtonDanger, p).
				Label("settings-unsaved-discard").OnClick(func() { call(props.OnDiscard) })
			design.ActionButton(tr(props.Zh, "Save & switch", "保存并切换"), design.ButtonPrimary, p).
				Label("settings-unsaved-save").OnClick(func() { call(props.OnSave) })
		},
	}, p)
}

// Group renders a titled Settings section card using the canonical design.SectionGroup.
func Group(p design.Palette, title, note string, body func()) {
	design.SectionGroup(title, note, p, body)
}

// Row stacks its controls when the remaining column would force hints into
// very narrow lines. Keep the controls mounted through zoom and resize.
func Row(p design.Palette, title, hint string, last bool, control func()) {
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
func Sidebar(p design.Palette, props SidebarProps) {
	groups := props.Groups
	if len(groups) == 0 {
		groups = DefaultNavGroups()
	}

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
							for _, g := range groups {
								grp := g
								domainID := grp.ID
								if domainID == "" {
									domainID = grp.Title
								}
								hasActive := groupContainsTab(grp, props.ActiveTab)
								collapsed := props.CollapsedDomains != nil && props.CollapsedDomains[domainID] && !hasActive

								myui.Column().
									Style(style.Width(style.Percent(100)), style.Gap(2)).
									Children(func() {
										if grp.Title != "" {
											icoColor := p.Muted
											if hasActive {
												icoColor = p.Ink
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
																renderTreeChildRow(p, cur, cur.ID == props.ActiveTab, props.OnSelectTab)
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

// AppearancePanel renders Theme, Motion, UI Scale, the searchable monospace font picker with
// focus preview, terminal font size and the live UI + `0O1lI` code specimen card.
// Every block beyond Theme is opt-in through its props so minimal hosts keep working.
func AppearancePanel(p design.Palette, props AppearancePanelProps) {
	myui.Column().
		Label("settings-appearance-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			if props.Error != "" {
				design.NoticeStrip("warn", props.Error, "", design.TagToneBad, nil, p).Label("appearance-error")
			}
			Group(p, tr(props.Zh, "Visuals", "界面视觉"), tr(props.Zh, "This device only", "仅当前设备"), func() {
				hasMore := props.OnSelectMotion != nil || props.OnSelectUIScale != nil ||
					props.FontPickerOpen != nil || props.OnSelectTerminalFontSize != nil
				Row(p, tr(props.Zh, "Theme", "外观主题"), locales.SettingsSwitchBetweenPapertrailsWarm(), !hasMore, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "light", TestLabel: "Light", Label: tr(props.Zh, "Light", "浅色")},
						{ID: "dark", TestLabel: "Dark", Label: tr(props.Zh, "Dark", "深色")},
						{ID: "system", TestLabel: "System", Label: tr(props.Zh, "System", "系统")},
					}, props.ThemeChoice, func(id string) {
						if props.OnSelectTheme != nil {
							props.OnSelectTheme(id)
						}
					}, p)
				})
				if props.OnSelectUIScale != nil {
					Row(p, tr(props.Zh, "UI scale", "界面缩放"), tr(props.Zh, "Scales text and controls in this window", "缩放当前窗口的文字与控件"), props.OnSelectMotion == nil && props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
						scale := props.UIScale
						if scale == 0 {
							scale = 100
						}
						opts := make([]design.SegmentedOption, 0, len(UIScales))
						for _, v := range UIScales {
							opts = append(opts, design.SegmentedOption{ID: strconv.Itoa(v), TestLabel: "settings-scale-" + strconv.Itoa(v), Label: strconv.Itoa(v) + "%"})
						}
						design.SegmentedControl(opts, strconv.Itoa(scale), func(id string) {
							if n, err := strconv.Atoi(id); err == nil {
								props.OnSelectUIScale(n)
							}
						}, p)
					})
				}
				if props.OnSelectMotion != nil {
					Row(p, tr(props.Zh, "Motion", "界面动效"), tr(props.Zh, "Animate transitions, or follow the system reduce-motion setting", "支持跟随系统“减少动态效果”"), props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
						motion := props.MotionChoice
						if motion == "" {
							motion = "system"
						}
						design.SegmentedControl([]design.SegmentedOption{
							{ID: "on", TestLabel: "settings-motion-on", Label: tr(props.Zh, "On", "开启")},
							{ID: "off", TestLabel: "settings-motion-off", Label: tr(props.Zh, "Off", "关闭")},
							{ID: "system", TestLabel: "settings-motion-system", Label: tr(props.Zh, "System", "系统")},
						}, motion, props.OnSelectMotion, p)
					})
				}
				if props.FontPickerOpen != nil {
					FormBlock(p, tr(props.Zh, "Code font", "代码字体"), tr(props.Zh, "Focus a font with the keyboard to preview it below.", "用键盘聚焦字体，在下方预览效果。"), props.OnSelectTerminalFontSize == nil, func() {
						MonoFontPicker(p, props)
					})
				}
				if props.OnSelectTerminalFontSize != nil {
					FormBlock(p, tr(props.Zh, "Preview size (pt)", "预览字号 (pt)"), tr(props.Zh, "Font and size apply only to this sample.", "字体和字号仅应用于本页示例。"), true, func() {
						size := props.TerminalFontSize
						if size == 0 {
							size = 13
						}
						opts := make([]design.SegmentedOption, 0, len(TerminalFontSizes))
						for _, v := range TerminalFontSizes {
							opts = append(opts, design.SegmentedOption{ID: strconv.Itoa(v), TestLabel: "settings-terminal-size-" + strconv.Itoa(v), Label: strconv.Itoa(v)})
						}
						design.SegmentedControlBlock(opts, strconv.Itoa(size), func(id string) {
							if n, err := strconv.Atoi(id); err == nil {
								props.OnSelectTerminalFontSize(n)
							}
						}, p)
					})
				}
			})
			if props.OnSelectUIScale != nil || props.FontPickerOpen != nil || props.OnSelectTerminalFontSize != nil {
				Group(p, tr(props.Zh, "Specimen", "字样预览"), "", func() {
					FontSpecimen(p, props)
				})
			}
		})
}

// GeneralPanel renders the concise General settings card (Language & Default Startup).
func GeneralPanel(p design.Palette, props GeneralPanelProps) {
	activeLang := props.Locale
	if activeLang == "" {
		activeLang = "zh"
	}
	startup := props.StartupLanding
	if startup == "" {
		startup = "workbench"
	}

	myui.Column().
		Label("settings-general").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, tr(props.Zh, "Language & Launch", "语言启动"), "", func() {
				Row(p, tr(props.Zh, "Language", "界面语言"), locales.SettingsAppliedAcrossUiOrchestrator(), false, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "zh", TestLabel: "简体中文", Label: "中文"},
						{ID: "en", TestLabel: "English", Label: "English"},
					}, activeLang, func(id string) {
						if props.OnSelectLocale != nil {
							props.OnSelectLocale(id)
						}
					}, p)
				})
				Row(p, tr(props.Zh, "Default view", "默认启动"), locales.SettingsWhereToLandWhen(), true, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "workbench", TestLabel: "settings-startup-workbench", Label: tr(props.Zh, "Workbench", "工作台")},
						{ID: "farm", TestLabel: "settings-startup-farm", Label: tr(props.Zh, "Cyber Farm", "赛博农场")},
					}, startup, func(id string) {
						if props.OnSelectStartup != nil {
							props.OnSelectStartup(id)
						}
					}, p)
				})
			})
		})
}

// NavItem defines one 2nd-level indented Settings sidebar destination.
// Every item's ID maps uniquely to a real settings panel so active highlight never drifts.
type NavItem struct {
	ID    string
	Label string // accessibility / test label
	Icon  string
	Text  string
	Badge string // optional compact right-aligned count / status meta
}

// NavGroup defines one 1st-level Settings mental domain containing indented 2nd-level items.
type NavGroup struct {
	ID    string
	Icon  string
	Title string
	Items []NavItem
}

// DefaultNavGroups returns the canonical 5-domain × 2-level indented Settings navigation tree
// using the active locale (all Chinese titles <= 4 characters).
func DefaultNavGroups() []NavGroup {
	zh := locales.SettingsGeneral() == "通用"
	return NavGroupsForLocale(zh)
}

// NavGroupsForLocale returns the 5-domain × 2-level indented Settings tree for zh or en.
func NavGroupsForLocale(zh bool) []NavGroup {
	pick := func(en, cn string) string {
		if zh {
			return cn
		}
		return en
	}
	return []NavGroup{
		{
			ID:    "prefs",
			Icon:  "appearance",
			Title: pick("Preferences", "偏好外观"),
			Items: []NavItem{
				{ID: "general", Label: "General", Text: pick("General", "通用偏好")},
				{ID: "appearance", Label: "settings-appearance", Text: pick("Appearance", "外观排版")},
			},
		},
		{
			ID:    "models-domain",
			Icon:  "generate",
			Title: pick("Models & Voice", "模型语音"),
			Items: []NavItem{
				{ID: "providers", Label: "Providers (13)", Text: pick("Providers", "服务商")},
				{ID: "models", Label: "settings-models", Text: pick("Routing", "模型路由")},
				{ID: "voice", Label: "settings-voice", Text: pick("Voice", "实时语音")},
			},
		},
		{
			ID:    "island-domain",
			Icon:  "realtime",
			Title: pick("Dynamic Island", "灵动岛"),
			Items: []NavItem{
				{ID: "island", Label: "settings-island-nav", Text: pick("Notch Style", "刘海样式")},
				{ID: "island-agents", Label: "settings-island-agents", Text: pick("Teammates", "队友策略")},
			},
		},
		{
			ID:    "integrations",
			Icon:  "plug",
			Title: pick("Integrations", "连接扩展"),
			Items: []NavItem{
				{ID: "mcp", Label: "settings-mcp", Text: pick("MCP", "MCP 服务")},
				{ID: "github", Label: "settings-github", Text: "GitHub"},
				{ID: "memory", Label: "settings-memory", Text: pick("Memory", "长期记忆")},
				{ID: "skills", Label: "settings-skills", Text: pick("Skills", "技能目录")},
				{ID: "remote", Label: "Remote Pairing", Text: pick("Remote", "远程配对")},
				{ID: "connectors", Label: "settings-chat", Text: pick("Channels", "消息渠道")},
			},
		},
		{
			ID:    "system",
			Icon:  "info",
			Title: pick("System", "系统关于"),
			Items: []NavItem{
				{ID: "updates", Label: "Updates", Text: pick("Updates", "版本更新")},
				{ID: "storage", Label: "settings-storage", Text: pick("Storage", "本地存储")},
			},
		},
	}
}

// SidebarProps configures the two-level indented Settings navigation sidebar component.
type SidebarProps struct {
	ActiveTab           string
	Groups              []NavGroup
	CollapsedDomains    map[string]bool
	ScrollState         *myui.ScrollState
	OnToggleDomain      func(domainID string)
	RenderSearchBox     func()
	RenderSearchResults func() bool
	OnSelectTab         func(id string)
	OnOpenShortcuts     func()
}

// AppearancePanelProps configures the pure Appearance settings panel.
// Optional blocks (Motion, UI Scale, Mono font picker, Terminal size, specimen) render only
// when their callbacks/signals are supplied, so a Theme-only host keeps working.
type AppearancePanelProps struct {
	Zh bool

	ThemeChoice   string // "light" | "dark" | "system"
	OnSelectTheme func(id string)

	MotionChoice   string // "on" | "off" | "system"
	OnSelectMotion func(id string)

	UIScale         int // 90 | 100 | 110 | 125 (percent)
	OnSelectUIScale func(percent int)

	MonoFont         string
	InstalledFonts   []string             // host-installed monospace families (empty = presets only)
	FontPickerOpen   *myui.Signal[bool]   // caller-owned
	FontQuery        *myui.Signal[string] // caller-owned search text
	PreviewFont      *myui.Signal[string] // caller-owned focus preview family ("" = none)
	FontListScroll   *myui.ScrollState
	OnSelectMonoFont func(family string)

	TerminalFontSize         int // pt
	OnSelectTerminalFontSize func(pt int)

	Error string
}

// IslandAgent is one agent row in the Dynamic Island per-agent policy table.
type IslandAgent struct {
	ID   string
	Name string
	Code string // short code badge, e.g. "SK"
	Role string // avatar role tint, e.g. "backend"
}

// IslandAgentPolicy is the per-agent Dynamic Island display policy.
type IslandAgentPolicy struct {
	Visibility       string // "pinned" | "normal" | "alertsOnly" | "muted" (empty = normal)
	RingTone         string // "auto" | "leaf" | "wheat" | "berry" | "water" (empty = auto)
	ShowRuntimeBadge bool
}

// GeneralPanelProps configures the pure General settings panel.
type GeneralPanelProps struct {
	Zh bool

	Locale          string // "zh" | "en"
	StartupLanding  string // "workbench" | "farm"
	OnSelectLocale  func(id string)
	OnSelectStartup func(id string)
}

// IslandPanelProps configures the pure Dynamic Island settings panel.
// All toggle signals must be owned outside render (never allocated per frame).
type IslandPanelProps struct {
	Zh bool

	IslandEnabled        *myui.Signal[bool]
	IslandTriggerMode    string // "always" | "active" | "alerts"
	IslandCompactStyle   string // "full" | "compact" | "minimal"
	IslandHidePaths      *myui.Signal[bool]
	OnSelectTriggerMode  func(id string)
	OnSelectCompactStyle func(id string)

	// Agents + AgentPolicies drive the typed AgentPolicyRow table and the live preview strip.
	Agents          []IslandAgent
	AgentPolicies   map[string]IslandAgentPolicy
	OnAgentVis      func(agentID, visibility string)
	OnAgentRingTone func(agentID, tone string)
	OnAgentBadge    func(agentID string, show bool)

	// OmitAgentTable hides the inline per-agent table when Teammates is rendered on its own sub-pane.
	OmitAgentTable bool

	// RenderAgentPolicies is an optional host slot rendered after the typed table.
	RenderAgentPolicies func()
}

// DefaultMonoFonts is the curated monospace preset order (also the fallback list).
var DefaultMonoFonts = []string{
	"Maple Mono NF CN",
	"JetBrainsMono Nerd Font",
	"JetBrains Maple Mono",
	"Sarasa Mono SC",
	"JetBrains Mono",
	"SF Mono",
	"Menlo",
	"IBM Plex Mono",
	"Fira Code",
	"Monaco",
}

// TerminalFontSizes are the selectable terminal font sizes (pt).
var TerminalFontSizes = []int{11, 12, 13, 14, 15, 16, 18, 20}

// UIScales are the selectable UI scale percentages.
var UIScales = []int{90, 100, 110, 125}

// MonoFontOption is one row in the searchable monospace font picker.
type MonoFontOption struct {
	Value     string
	Installed bool
}

// FontFamilyStack appends CJK and monospace fallbacks so every family renders Latin and Chinese cleanly.
func FontFamilyStack(family string) string {
	family = strings.TrimSpace(family)
	if family == "" {
		return "PingFang SC, Menlo, monospace"
	}
	return family + ", PingFang SC, Menlo, monospace"
}

// BuildMonoFontOptions puts genuinely installed fonts first (curated order, then alphabetical)
// followed by uninstalled preset fallbacks. Without a host font list only presets are returned.
func BuildMonoFontOptions(hostFonts []string, current string) []MonoFontOption {
	installed := map[string]bool{}
	var uniq []string
	for _, raw := range hostFonts {
		name := strings.TrimSpace(raw)
		if name != "" && !installed[name] {
			installed[name] = true
			uniq = append(uniq, name)
		}
	}
	current = strings.TrimSpace(current)
	if len(uniq) == 0 {
		presets := slices.Clone(DefaultMonoFonts)
		if current != "" && !slices.Contains(presets, current) {
			presets = append([]string{current}, presets...)
		}
		out := make([]MonoFontOption, 0, len(presets))
		for _, n := range presets {
			out = append(out, MonoFontOption{Value: n})
		}
		return out
	}
	seen := map[string]bool{}
	var out []MonoFontOption
	for _, n := range DefaultMonoFonts {
		if installed[n] && !seen[n] {
			seen[n] = true
			out = append(out, MonoFontOption{Value: n, Installed: true})
		}
	}
	var rest []string
	for _, n := range uniq {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	for _, n := range rest {
		seen[n] = true
		out = append(out, MonoFontOption{Value: n, Installed: true})
	}
	if current != "" && !seen[current] {
		seen[current] = true
		out = append(out, MonoFontOption{Value: current})
	}
	for _, n := range DefaultMonoFonts {
		if !seen[n] {
			seen[n] = true
			out = append(out, MonoFontOption{Value: n})
		}
	}
	return out
}

// FilterMonoFonts keeps options whose name contains query (case-insensitive, whitespace-insensitive).
func FilterMonoFonts(opts []MonoFontOption, query string) []MonoFontOption {
	q := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(query), " ", ""))
	if q == "" {
		return opts
	}
	var out []MonoFontOption
	for _, o := range opts {
		if strings.Contains(strings.ToLower(strings.ReplaceAll(o.Value, " ", "")), q) {
			out = append(out, o)
		}
	}
	return out
}

// MonoFontPicker renders the font row control: `mono-font-trigger` opens an anchored Popover with
// `mono-font-search` and `mono-font-option-<family>` rows. Focusing an option (keyboard navigation) previews it live
// through props.PreviewFont (consumed by the specimen card) before it is chosen.
func MonoFontPicker(p design.Palette, props AppearancePanelProps) {
	if props.FontPickerOpen == nil {
		return
	}
	opts := BuildMonoFontOptions(props.InstalledFonts, props.MonoFont)
	hasHost := len(props.InstalledFonts) > 0
	cur := props.MonoFont
	if cur == "" {
		cur = DefaultMonoFonts[0]
	}
	trigger := myui.ButtonBase().
		Label("mono-font-trigger").
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(design.DefaultControlHeights.Input),
			style.PaddingX(10),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.BorderColor(p.Faint)),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() { props.FontPickerOpen.Set(!props.FontPickerOpen.Peek()) }).
		Children(func() {
			myui.Text(cur).Style(
				style.Font(FontFamilyStack(cur)),
				style.FontSize(13),
				style.TextColor(p.Ink),
				style.SingleLine(true),
				style.Grow(1),
				style.MinWidth(0),
			)
			design.Icon("choose", 12, p.Muted)
		})
	design.Popover(trigger, props.FontPickerOpen, design.PopoverOptions{Width: 320}, func() {
		myui.Column().
			Label("mono-font-panel").
			Style(style.Width(style.Percent(100)), style.Gap(4)).
			Children(func() {
				if props.FontQuery != nil {
					myui.Box().Style(style.Padding(2)).Children(func() {
						design.SearchField(props.FontQuery, tr(props.Zh, "Search fonts", "搜索字体"), p).Label("mono-font-search")
					})
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(220)).Children(func() {
					sv := design.ScrollContainer(p, func() {
						myui.Dynamic(func() {
							q := ""
							if props.FontQuery != nil {
								q = props.FontQuery.Get()
							}
							shown := FilterMonoFonts(opts, q)
							if len(shown) == 0 {
								caption(p, tr(props.Zh, "No matching font", "没有匹配的字体"), 12, 400, p.Muted).Label("mono-font-empty")
								return
							}
							for _, o := range shown {
								monoFontOptionRow(p, props, o, hasHost && !o.Installed)
							}
						})
					})
					if props.FontListScroll != nil {
						sv.TrackScroll(props.FontListScroll)
					}
					sv.Style(style.Grow(1), style.MinHeight(0))
				})
			})
	}, p)
}

func monoFontOptionRow(p design.Palette, props AppearancePanelProps, o MonoFontOption, fallback bool) {
	selected := o.Value == props.MonoFont
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	fg := p.Ink
	if fallback {
		fg = p.Muted
	}
	myui.ButtonBase().
		Label("mono-font-option-"+o.Value).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(30),
			style.PaddingX(10),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnFocus(func(in bool) {
			if props.PreviewFont == nil {
				return
			}
			if in {
				props.PreviewFont.Set(o.Value)
			} else if props.PreviewFont.Peek() == o.Value {
				props.PreviewFont.Set("")
			}
		}).
		OnClick(func() {
			if props.PreviewFont != nil {
				props.PreviewFont.Set("")
			}
			props.FontPickerOpen.Set(false)
			if props.OnSelectMonoFont != nil {
				props.OnSelectMonoFont(o.Value)
			}
		}).
		Children(func() {
			myui.Text(o.Value).Style(
				style.Font(FontFamilyStack(o.Value)),
				style.FontSize(13),
				style.TextColor(fg),
				style.SingleLine(true),
				style.Grow(1),
				style.MinWidth(0),
			)
			if fallback {
				design.Tag(tr(props.Zh, "Not installed", "未安装"), design.TagToneNeutral, p)
			}
			if selected {
				design.Icon("check", 12, p.Accent)
			}
		})
}

// FontSpecimen renders `appearance-specimen`: a live UI text sample at the chosen scale and a
// monospace card (bilingual comment + the `0O1lI` confusables line) in the previewed or
// selected font at the terminal size.
func FontSpecimen(p design.Palette, props AppearancePanelProps) {
	scale := props.UIScale
	if scale <= 0 {
		scale = 100
	}
	term := props.TerminalFontSize
	if term <= 0 {
		term = 13
	}
	uiSize := float32(13*scale) / 100
	myui.Column().Label("appearance-specimen").Style(style.Width(style.Percent(100))).Children(func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(4), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
			Children(func() {
				myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					caption(p, tr(props.Zh, "Interface", "界面"), 11, design.FontWeightRegular, p.Faint)
					mono(p, "13 pt × "+strconv.Itoa(scale)+"% = "+strconv.FormatFloat(float64(uiSize), 'f', -1, 32)+"pt", 11, p.Muted).Label("specimen-ui-meta")
				})
				myui.Text(tr(props.Zh, "The quick brown fox jumps over the lazy dog. 1234567890", "敏捷的棕色狐狸跳过了懒狗。1234567890")).
					Label("specimen-ui-text").
					Style(design.FontSans(), style.FontSize(design.DefaultTypography.SizeSM.Size), style.TextColor(p.Ink))
			})
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(6), style.Background(p.Side)).
			Children(func() {
				myui.Dynamic(func() {
					font := props.MonoFont
					if props.PreviewFont != nil && props.PreviewFont.Get() != "" {
						font = props.PreviewFont.Get()
					}
					if font == "" {
						font = DefaultMonoFonts[0]
					}
					fam := FontFamilyStack(font)
					sz := float32(term)
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						caption(p, tr(props.Zh, "Code", "代码"), 11, design.FontWeightRegular, p.Faint)
						mono(p, font+" · "+strconv.Itoa(term)+" pt × "+strconv.Itoa(scale)+"% = "+strconv.FormatFloat(float64(term*scale)/100, 'f', -1, 64)+" pt", 11, p.Muted).Label("specimen-code-meta")
					})
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(10, 12, 10, 12),
							style.Gap(2),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							specimenLine("// 中英文等宽对齐：连字与易混淆字符", fam, sz, p.Muted, "specimen-code-comment")
							specimenLine("const check = (x: number) => x !== 0O1lI;", fam, sz, p.Ink, "specimen-code-line")
							specimenLine(`const font = "`+font+`"; // `+strconv.Itoa(term)+"pt", fam, sz, p.Accent, "specimen-code-meta-line")
						})
				})
			})
	})
}

func specimenLine(text, family string, size float32, c style.Color, label string) {
	myui.Text(text).Label(label).Style(style.Font(family), style.FontSize(size), style.TextColor(c))
}
