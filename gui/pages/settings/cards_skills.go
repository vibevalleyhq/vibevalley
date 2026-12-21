package settings

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// SkillSource says where a skill comes from; it decides the filter tab and whether it is editable.
type SkillSource string

const (
	SkillSourceInstalled SkillSource = "installed" // provided by an agent runtime, read-only
	SkillSourceBuiltIn   SkillSource = "builtin"   // ships with VibeValley, read-only
	SkillSourceCustom    SkillSource = "custom"    // user-authored, editable
)

// SkillItem is the light view-model of one skill row / detail.
type SkillItem struct {
	ID          string
	Name        string
	Description string
	Body        string // Markdown
	Source      SkillSource
	Enabled     bool
	Users       []string // names of agents that use the skill
}

// SkillItemFromProtocol maps a protocol.Skill: BuiltIn skills are read-only, the rest are custom.
func SkillItemFromProtocol(s protocol.Skill) SkillItem {
	src := SkillSourceCustom
	if s.BuiltIn != nil && *s.BuiltIn {
		src = SkillSourceBuiltIn
	}
	return SkillItem{ID: s.Id, Name: s.Name, Description: s.Description, Body: s.Body, Source: src, Enabled: true}
}

// SkillsCatalogPanelProps configures the pure Skills master/detail panel.
// Selection, filter, search and editor drafts are caller-owned.
type SkillsCatalogPanelProps struct {
	Zh     bool
	Skills []SkillItem

	Filter   string // "installed" | "builtin" | "custom"; defaults to "installed"
	OnFilter func(filter string)
	Search   *myui.Signal[string]

	SelectedID string
	OnSelect   func(id string)

	Creating bool // detail shows an empty custom editor
	OnNew    func()

	Fields FieldSource // custom editor drafts: "name", "desc", "body"

	Busy   bool
	Error  string
	Notice string

	OnToggle func(id string, enabled bool)
	OnSave   func()
	OnCancel func() // leaves the "new skill" editor
	OnDelete func(id string)

	PreviewWidth float32 // markdown wrap width of the detail; defaults to 560
}

func skillSourceLabel(zh bool, s SkillSource) string {
	switch s {
	case SkillSourceBuiltIn:
		return tr(zh, "Built-in", "内置")
	case SkillSourceCustom:
		return tr(zh, "Custom", "自定义")
	default:
		return tr(zh, "Installed", "已安装")
	}
}

func skillMatches(s SkillItem, filter, query string) bool {
	if s.Source != SkillSource(filter) {
		return false
	}
	if query == "" {
		return true
	}
	hay := strings.ToLower(s.Name + "\n" + s.Description + "\n" + s.ID)
	return strings.Contains(hay, query)
}

func vmsSkillRow(p design.Palette, s SkillItem, selected bool, onSelect func(string)) {
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	id := s.ID
	myui.ButtonBase().
		Label("skill-row-"+s.ID).
		Style(
			style.Direction(style.Vertical),
			style.Width(style.Percent(100)),
			style.Padding(7, 10, 7, 10),
			style.Gap(1),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(func() {
			if onSelect != nil {
				onSelect(id)
			}
		}).
		Children(func() {
			design.Ellipsis(s.Name, design.RoleBody, p, style.Width(style.Percent(100)))
			if s.Description != "" {
				design.Ellipsis(s.Description, design.RoleMuted, p, style.Width(style.Percent(100)))
			}
		})
}

func vmsSkillsBook(p design.Palette, props SkillsCatalogPanelProps, filter string) {
	zh := props.Zh
	counts := map[SkillSource]int{}
	for _, s := range props.Skills {
		counts[s.Source]++
	}
	myui.Column().
		Label("skills-book").
		Style(
			style.Width(280),
			style.NoShrink(true),
			style.Padding(10),
			style.Gap(8),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			filterOpts := []design.SegmentedOption{
				{ID: "installed", TestLabel: "skills-filter-installed", Label: tr(zh, "Installed", "已安装"), Count: counts[SkillSourceInstalled]},
				{ID: "builtin", TestLabel: "skills-filter-builtin", Label: tr(zh, "Built-in", "内置"), Count: counts[SkillSourceBuiltIn]},
				{ID: "custom", TestLabel: "skills-filter-custom", Label: tr(zh, "Custom", "自定义"), Count: counts[SkillSourceCustom]},
			}
			filterSel := myui.NewSignal(max(0, slices.IndexFunc(filterOpts, func(o design.SegmentedOption) bool { return o.ID == filter })))
			design.Segmented(filterSel, filterOpts, true, p).OnChange(func() {
				if props.OnFilter != nil {
					props.OnFilter(filterOpts[filterSel.Peek()].ID)
				}
			})
			if props.Search != nil {
				design.SearchField(props.Search, tr(zh, "Search skills", "搜索技能"), p)
			}
			myui.Dynamic(func() {
				query := ""
				if props.Search != nil {
					query = strings.ToLower(strings.TrimSpace(props.Search.Get()))
				}
				shown := 0
				myui.Column().Label("skills-list").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
					for _, s := range props.Skills {
						if !skillMatches(s, filter, query) {
							continue
						}
						shown++
						vmsSkillRow(p, s, !props.Creating && s.ID == props.SelectedID, props.OnSelect)
					}
					if shown == 0 {
						caption(p, tr(zh, "No skills here", "这里还没有技能"), 12, 400, p.Faint).Label("skills-empty")
					}
				})
			})
			design.ActionButtonWithIcon("add", tr(zh, "New skill", "新建技能"), design.ButtonPrimary, p).
				Label("skill-new").
				OnClick(func() {
					if props.OnNew != nil {
						props.OnNew()
					}
				})
		})
}

func vmsSkillPreview(p design.Palette, props SkillsCatalogPanelProps, source string) {
	w := props.PreviewWidth
	if w <= 0 {
		w = 560
	}
	myui.Column().
		Label("skill-preview").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 14, 12, 14),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			if strings.TrimSpace(source) == "" {
				caption(p, tr(props.Zh, "Nothing to preview yet", "暂无可预览内容"), 12, 400, p.Faint)
				return
			}
			rich.VvMarkdown(p, rich.VvMarkdownProps{Source: source, Width: w})
		})
}

func vmsSkillHeader(p design.Palette, props SkillsCatalogPanelProps, s SkillItem) {
	zh := props.Zh
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Align(style.Center), style.Padding(12, 16, 12, 16), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				caption(p, s.Name, 15, design.FontWeightMedium, p.Ink).Label("skill-title")
				if s.Description != "" {
					caption(p, s.Description, 12, 400, p.Muted).Label("skill-description")
				}
			})
			design.Tag(skillSourceLabel(zh, s.Source), design.TagToneNeutral, p).Label("skill-source")
			enabledSig := myui.NewSignal(s.Enabled)
			design.Switch(enabledSig, tr(zh, "Enable skill", "启用技能"), p).
				Label("skill-enable").
				OnChange(func() {
					if props.OnToggle != nil {
						props.OnToggle(s.ID, enabledSig.Peek())
					}
				})
		})
}

func vmsSkillReadOnly(p design.Palette, props SkillsCatalogPanelProps, s SkillItem) {
	zh := props.Zh
	myui.Column().Label("skill-detail").Style(style.Width(style.Percent(100))).Children(func() {
		Group(p, tr(zh, "Skill", "技能"), skillSourceLabel(zh, s.Source), func() {
			vmsSkillHeader(p, props, s)
			note := tr(zh, "Ships with VibeValley and changes with it.", "随 VibeValley 发布，并随之更新。")
			if s.Source == SkillSourceInstalled {
				note = tr(zh, "Lives with the agent runtime; managed there.", "由智能体运行时提供，在运行时中管理。")
			}
			FormBlock(p, "", note, false, func() {
				vmsSkillPreview(p, props, s.Body)
			})
			FormBlock(p, tr(zh, "Used by", "使用者"), "", true, func() {
				myui.Row().Label("skill-users").Style(style.Gap(6), style.Wrap(true)).Children(func() {
					if len(s.Users) == 0 {
						caption(p, tr(zh, "Nobody uses this skill yet", "还没有人使用这个技能"), 12, 400, p.Muted)
					}
					for _, u := range s.Users {
						design.Tag(u, design.TagToneInfo, p)
					}
				})
			})
		})
	})
}

func vmsSkillEditor(p design.Palette, props SkillsCatalogPanelProps, s SkillItem) {
	zh := props.Zh
	title := tr(zh, "New skill", "新建技能")
	if !props.Creating {
		title = s.Name
	}
	myui.Column().Label("skill-editor").Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
		Group(p, tr(zh, "Custom skill", "自定义技能"), title, func() {
			if !props.Creating {
				vmsSkillHeader(p, props, s)
			}
			InputRow(p, tr(zh, "Name", "名称"), "", tr(zh, "e.g. Release checklist", "例如：发布检查清单"), "skill-name", props.Fields.Bind("name"), false)
			InputRow(p, tr(zh, "Description", "描述"), tr(zh, "One line shown in the list.", "列表里展示的一句话。"), "", "skill-desc", props.Fields.Bind("desc"), false)
			FormBlock(p, tr(zh, "Body", "正文"), tr(zh, "Markdown instructions the agent follows.", "智能体遵循的 Markdown 指令。"), false, func() {
				vmsTextArea(p, props.Fields.Bind("body"), "", "skill-body", 8, 18)
			})
			FormBlock(p, tr(zh, "Preview", "预览"), "", true, func() {
				body := props.Fields.Bind("body")
				myui.Dynamic(func() {
					src := ""
					if body != nil {
						src = body.Get()
					}
					vmsSkillPreview(p, props, src)
				})
			})
		})
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				switch {
				case props.Error != "":
					caption(p, props.Error, 12, 400, p.Berry).Label("skill-error")
				case props.Notice != "":
					caption(p, props.Notice, 12, 400, p.Leaf).Label("skill-notice")
				}
			})
			myui.Row().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
				if props.Creating {
					design.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).
						Label("skill-cancel").
						OnClick(func() {
							if props.OnCancel != nil {
								props.OnCancel()
							}
						})
				} else {
					id := s.ID
					design.ActionButton(locales.CommonDelete(), design.ButtonDanger, p).
						Label("skill-delete").
						OnClick(func() {
							if props.OnDelete != nil && !props.Busy {
								props.OnDelete(id)
							}
						})
				}
				label := locales.CommonSave()
				if props.Busy {
					label = tr(zh, "Saving…", "保存中…")
				}
				design.ActionButton(label, design.ButtonPrimary, p).
					Label("skill-save").
					OnClick(func() {
						if props.OnSave != nil && !props.Busy {
							props.OnSave()
						}
					})
			})
		})
	})
}

func vmsSkillEmpty(p design.Palette, props SkillsCatalogPanelProps) {
	zh := props.Zh
	myui.Column().
		Label("skill-detail-empty").
		Style(style.Width(style.Percent(100)), style.Padding(40, 16, 40, 16), style.Gap(10), style.Align(style.Center)).
		Children(func() {
			design.Icon("skill", 28, p.Faint)
			caption(p, tr(zh, "Pick a skill to read it, or write your own.", "选择一个技能查看，或自己写一个。"), 13, 400, p.Muted)
		})
}

// SkillsCatalogPanel renders the Skills page: a filterable list on the left and, on the right,
// a read-only Markdown preview for installed / built-in skills or an editor for custom ones.
func SkillsCatalogPanel(p design.Palette, props SkillsCatalogPanelProps) {
	filter := props.Filter
	if filter == "" {
		filter = string(SkillSourceInstalled)
	}
	var selected *SkillItem
	for i := range props.Skills {
		if props.Skills[i].ID == props.SelectedID {
			selected = &props.Skills[i]
			break
		}
	}
	myui.Row().
		Label("settings-skills-panel").
		Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).
		Children(func() {
			vmsSkillsBook(p, props, filter)
			myui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				switch {
				case props.Creating:
					vmsSkillEditor(p, props, SkillItem{Source: SkillSourceCustom})
				case selected != nil && selected.Source == SkillSourceCustom:
					vmsSkillEditor(p, props, *selected)
				case selected != nil:
					vmsSkillReadOnly(p, props, *selected)
				default:
					vmsSkillEmpty(p, props)
				}
			})
		})
}
