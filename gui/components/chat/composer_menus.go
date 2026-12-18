package chat

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// SlashMenu renders the `/` command autocomplete popup above Composer.
func SlashMenu(p design.Palette, items []SlashItem, activeIdx int, onSelect func(SlashItem)) {
	if len(items) == 0 {
		return
	}
	limit := min(8, len(items))
	myui.Column().
		Label("chat-slash-menu").
		Style(style.NoShrink(true), style.Padding(6), style.Gap(2), style.Radius(10), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			for i := range limit {
				item := items[i]
				rowBg := style.Transparent
				if i == activeIdx%limit {
					rowBg = p.Selected
				}
				myui.ButtonBase().
					Label("chat-slash-item-"+item.Name).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(rowBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						if onSelect != nil {
							onSelect(item)
						}
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							design.Icon(SkillIconFor(item.Name), 12.5, p.Accent)
							design.Text("/"+item.Name, design.RoleCode, p)
							if item.ArgumentHint != "" {
								myui.Text(item.ArgumentHint).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint))
							}
						})
						if item.Action == SlashActionCompact {
							design.Text(locales.ChatCompactNow(), design.RoleMuted, p, style.TextColor(p.Accent)).Label("chat-slash-execute-compact")
						} else {
							design.Text(TruncateRunes(item.Description, 44), design.RoleMuted, p)
						}
					})
			}
		})
}

// MentionMenu renders the `@` workspace file & agent autocomplete popup above Composer.
func MentionMenu(p design.Palette, items []MentionFileItem, gitStatusMap map[string]string, activeIdx int, onSelect func(MentionFileItem)) {
	if len(items) == 0 {
		return
	}
	myui.Column().
		Label("chat-mention-menu").
		Style(style.NoShrink(true), style.Padding(6), style.Gap(2), style.Radius(10), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			for idx, item := range items {
				cur := item
				rowBg := style.Transparent
				if idx == activeIdx%len(items) {
					rowBg = p.Selected
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-mention-item-%d", idx)).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(5, 8, 5, 8), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(rowBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						if onSelect != nil {
							onSelect(cur)
						}
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
							if cur.Kind == "agent" {
								design.Icon("agents", 12, p.Muted)
							} else {
								design.FileIcon(cur.Path, false, false, 12.5, p)
							}
							design.Text(MiddleTruncatePath(cur.Path, 52), design.RoleCode, p, style.SingleLine(true))
						})
						if gitCode := gitStatusMap[filepath.ToSlash(cur.Path)]; gitCode != "" {
							renderMentionGitBadge(p, gitCode)
						} else if cur.Badge != MentionBadgeNone {
							design.Tag(string(cur.Badge), design.TagToneNeutral, p)
						}
					})
			}
		})
}

func renderMentionGitBadge(p design.Palette, code string) {
	fg, bg := p.WarnInk, p.WarnSoft
	switch code {
	case "A":
		fg, bg = p.Leaf, p.OkSoft
	case "D":
		fg, bg = p.Berry, p.BadSoft
	}
	myui.Box().
		Label("mention-git-badge-"+code).
		Style(style.Padding(1, 5, 1, 5), style.Radius(4), style.Background(bg), style.NoShrink(true)).
		Children(func() {
			myui.Text(code).Style(design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightMedium), style.TextColor(fg), style.SingleLine(true))
		})
}

// HashRefMenu renders the `#` issue & note reference autocomplete popup above Composer.
func HashRefMenu(p design.Palette, items []HashRefItem, activeIdx int, onSelect func(HashRefItem)) {
	if len(items) == 0 {
		return
	}
	myui.Column().
		Label("chat-hashref-menu").
		Style(style.NoShrink(true), style.Padding(6), style.Gap(2), style.Radius(10), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			for idx, item := range items {
				cur := item
				icon := "issues"
				if cur.Kind == "note" {
					icon = "notes"
				}
				rowBg := style.Transparent
				if idx == activeIdx%len(items) {
					rowBg = p.Selected
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-hashref-item-%d", idx)).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(5, 8, 5, 8), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(rowBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						if onSelect != nil {
							onSelect(cur)
						}
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
							design.Icon(icon, 12, p.Accent)
							design.Text(cur.Token, design.RoleCode, p, style.SingleLine(true))
							design.Text(TruncateRunes(cur.Title, 36), design.RoleMuted, p, style.SingleLine(true))
						})
						if cur.Subtitle != "" {
							design.Tag(cur.Subtitle, design.TagToneNeutral, p)
						}
					})
			}
		})
}

// AttachmentStrip renders extracted draft parts (/skill, @file, #issue, [[note]]) and attached file/image thumbnails.
func AttachmentStrip(p design.Palette, attachments []AttachmentView, draft string, onRemovePart func(DraftInlinePart), onRemoveAttachment func(int)) {
	parts := ExtractDraftParts(draft)
	if len(attachments) == 0 && len(parts) == 0 {
		return
	}
	myui.Row().
		Label("chat-composer-attachments").
		Style(style.NoShrink(true), style.Wrap(true), style.Padding(10, 12, 0, 12), style.Gap(6), style.Align(style.Center)).
		Children(func() {
			for _, part := range parts {
				cur := part
				InlinePartChip(p, cur, func() {
					if onRemovePart != nil {
						onRemovePart(cur)
					}
				})
			}
			for idx, att := range attachments {
				i, cur := idx, att
				if cur.Image != nil {
					imgSrc := cur.Image
					myui.Box().
						Label(fmt.Sprintf("chat-att-thumb-%d", i)).
						Tooltip(cur.Name).
						Style(style.Position(style.Relative), style.Width(48), style.Height(48), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip), style.NoShrink(true)).
						Children(func() {
							myui.Image(func() myui.ImageSource { return imgSrc }).Fit(myui.Cover).Style(style.Width(48), style.Height(48))
							myui.Box().Style(style.Position(style.Absolute), style.Top(2), style.Right(2), style.ZIndex(5)).Children(func() {
								myui.ButtonBase().
									Label(fmt.Sprintf("chat-remove-att-%d", i)).
									Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.Background(p.Elevated.Alpha(0.9)), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
									OnClick(func() {
										if onRemoveAttachment != nil {
											onRemoveAttachment(i)
										}
									}).
									Children(func() { design.Icon("close", 9, p.Ink) })
							})
						})
					continue
				}
				if cur.IsDocument || IsDocumentFilename(cur.Name) {
					badge := DocumentExtBadge(cur.Name, cur.Size)
					myui.Row().
						Label(fmt.Sprintf("chat-att-doc-%d", i)).
						Tooltip(cur.Name).
						Style(style.Height(28), style.Padding(0, 6, 0, 8), style.Gap(6), style.Align(style.Center), style.Radius(7), style.Background(p.Selected), style.BorderWidth(1), style.BorderColor(p.LineStrong)).
						Children(func() {
							design.FileIcon(cur.Name, false, false, 13, p)
							myui.Text(TruncateRunes(cur.Name, 28)).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
							myui.Text(badge).Style(design.FontSans(), style.FontSize(9.5), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Accent), style.SingleLine(true))
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-remove-att-%d", i)).
								Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									if onRemoveAttachment != nil {
										onRemoveAttachment(i)
									}
								}).
								Children(func() { design.Icon("close", 10, p.Muted) })
						})
					continue
				}
				myui.Row().
					Label(fmt.Sprintf("chat-att-file-%d", i)).
					Style(style.Height(24), style.Padding(0, 6, 0, 8), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						design.FileIcon(cur.Name, false, false, 12.5, p)
						myui.Text(cur.Name).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink))
						myui.ButtonBase().
							Label(fmt.Sprintf("chat-remove-att-%d", i)).
							Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if onRemoveAttachment != nil {
									onRemoveAttachment(i)
								}
							}).
							Children(func() { design.Icon("close", 10, p.Muted) })
					})
			}
		})
}

// PastedSnippetStrip renders smart-pasted code/stack/PR snippet capsules inside Composer.
func PastedSnippetStrip(p design.Palette, snips []PastedSnippet, onToggle, onRemove func(int)) {
	if len(snips) == 0 {
		return
	}
	myui.Column().
		Label("chat-pasted-snippets").
		Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10), style.Gap(5), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				for idx, item := range snips {
					i, cur := idx, item
					icon, iconCol := "file", p.Accent
					switch cur.Kind {
					case "stack":
						icon, iconCol = "bug", p.Berry
					case "link":
						icon, iconCol = "link", p.Water
					}
					myui.Row().
						Style(style.Height(24), style.Padding(0, 5, 0, 7), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-pasted-snippet-%d", i)).
								Tooltip(TruncateRunes(cur.Preview, 140)).
								Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer)).
								OnClick(func() {
									if onToggle != nil {
										onToggle(i)
									}
								}).
								Children(func() {
									design.Icon(icon, 11.5, iconCol)
									myui.Text(cur.Title).Style(design.FontMono(), style.FontSize(10.5), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink), style.SingleLine(true))
								})
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-remove-snippet-%d", i)).
								Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									if onRemove != nil {
										onRemove(i)
									}
								}).
								Children(func() { design.Icon("close", 9.5, p.Muted) })
						})
				}
			})
			for _, item := range snips {
				if !item.Expanded {
					continue
				}
				myui.Box().
					Style(style.Width(style.Percent(100)), style.MaxHeight(120), style.Padding(6, 8, 6, 8), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Scroll)).
					Children(func() {
						design.Text(TruncateRunes(item.Content, 800), design.RoleCode, p, style.TextColor(p.Muted), style.FixedLineHeight(16)).Selectable()
					})
			}
		})
}

// BranchChip renders the compact git branch & +added/-removed badge in Composer's footer.
func BranchChip(p design.Palette, branch string, added, removed int) {
	if branch == "" {
		return
	}
	myui.Row().
		Label("chat-branch-chip").
		Style(style.Height(22), style.PaddingX(4), style.Gap(5), style.Align(style.Center), style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip)).
		Children(func() {
			design.Icon("branch", 11.5, p.Faint)
			design.Ellipsis(branch, design.RoleCode, p, style.TextColor(p.Muted), style.Shrink(1), style.MinWidth(0), style.MaxWidth(180))
			if added > 0 {
				myui.Textf("+%d", added).Style(style.NoShrink(true), design.FontMono(), style.FontSize(10.5), style.TextColor(p.OkInk), style.SingleLine(true))
			}
			if removed > 0 {
				myui.Textf("−%d", removed).Style(style.NoShrink(true), design.FontMono(), style.FontSize(10.5), style.TextColor(p.Berry), style.SingleLine(true))
			}
		})
}

func renderTelemetryMetric(p design.Palette, label, val string) {
	myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
		design.Text(label, design.RoleCaption, p)
		design.Text(val, design.RoleCode, p)
	})
}

// ModelPopoverProps configures the 2-column Agent/Runtime + Model + Thought-Level popover.
type ModelPopoverProps struct {
	ModelsLoading, ModelsFailed bool
	PermissionMode              string
	PermissionChanged           bool
	Agents                      []AgentOption
	Models                      []ModelOption
	EffortLevels                []string
	ActiveAgentID               string
	ActiveRuntime               string
	ActiveModel                 string
	ActiveEffort                string
	SearchSig                   *myui.Signal[string]
	ListScroll                  *myui.ScrollState
	Zh                          bool
	OnRefreshAgents             func()
	OnSelectAgent               func(agentID, runtimeID string)
	OnSelectModel               func(modelID string)
	OnSelectEffort              func(effort string)
}

// ModelPopover renders the 2-column Agent/Runtime + Model + Thought-Level picker.
func ModelPopover(p design.Palette, props ModelPopoverProps) {
	searchSig := props.SearchSig
	if searchSig == nil {
		searchSig = myui.NewSignal("")
	}
	width, agentWidth, maxH := computeModelPopoverSizes(props)
	myui.Row().
		Label("chat-model-popover").
		Style(style.Width(width+agentWidth), style.MaxHeight(maxH), style.NoShrink(true), style.Align(style.Start), style.Overflow(style.Scroll)).
		Children(func() {
			if len(props.Agents) > 0 {
				renderModelPopoverAgentsColumn(p, props, agentWidth, maxH)
			}
			renderModelPopoverModelsColumn(p, props, searchSig, width, maxH)
		})
}

func computeModelPopoverSizes(props ModelPopoverProps) (width, agentWidth, maxH float32) {
	// The two lists scroll independently. Fit the middle column to the
	// longest label, keeping a bounded footprint for a narrow chat pane.
	width = 232
	for _, m := range props.Models {
		w := 56 + 7*float32(design.StringDisplayWidth(m.Label))
		width = max(width, min(w, 354))
	}
	if len(props.EffortLevels) > 5 {
		width = max(width, 312)
	}
	agentWidth = 154
	if len(props.Agents) == 0 {
		agentWidth = 0
	}
	size := myui.Current().Size().Get()
	if size.Width > 0 {
		if size.Width < 420 && agentWidth > 0 {
			agentWidth = 112
		}
		width = min(width, max(140, size.Width-agentWidth-40))
	}
	maxH = max(160, min(418, size.Height-52))
	return width, agentWidth, maxH
}

func renderModelPopoverAgentsColumn(p design.Palette, props ModelPopoverProps, agentWidth, maxH float32) {
	myui.Column().
		Style(style.Width(agentWidth), style.MaxHeight(maxH), style.Overflow(style.Scroll), style.NoShrink(true), style.Padding(6), style.Gap(2), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(2, 6, 4, 6)).Children(func() {
				design.Text(locales.ChatAgent(), design.RoleCaption, p)
				if props.OnRefreshAgents != nil {
					design.CompactIconButton("refresh", locales.ChatRefreshRuntimes(), design.CompactToneDefault, p).
						Label("projects-refresh-runtimes").Disabled(func() bool { return props.ModelsLoading }).
						OnClick(props.OnRefreshAgents)
				}
			})
			for _, ag := range props.Agents {
				renderModelPopoverAgentOption(p, props, ag)
			}
		})
}

func renderModelPopoverAgentOption(p design.Palette, props ModelPopoverProps, cur AgentOption) {
	active := strings.EqualFold(props.ActiveRuntime, cur.Runtime) && (props.ActiveAgentID == "" || cur.ID == cur.Runtime || props.ActiveAgentID == cur.ID)
	bg := style.Transparent
	if active {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label("chat-agent-option-"+cur.ID).Tooltip(cur.Name).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.NoShrink(true), style.PaddingX(6), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if props.OnSelectAgent != nil {
				if props.ListScroll != nil {
					props.ListScroll.ScrollTo(0, 0)
				}
				props.OnSelectAgent(cur.ID, cur.Runtime)
			}
		}).
		Children(func() {
			design.EngineLogo(cur.Runtime, 15, p)
			design.Text(cur.Name, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if active {
				design.Icon("ticked", 12, p.Accent)
			}
		})
}

func renderModelPopoverModelsColumn(p design.Palette, props ModelPopoverProps, searchSig *myui.Signal[string], width, maxH float32) {
	myui.Column().Style(style.Width(width), style.NoShrink(true), style.Padding(6), style.Gap(4)).Children(func() {
		renderModelPopoverSearchBar(p, props, searchSig)
		if len(props.Agents) == 0 && props.OnRefreshAgents != nil {
			design.MenuRow("refresh", locales.ChatRefreshRuntimes(), "", false, p).
				Label("projects-refresh-runtimes").
				Disabled(func() bool { return props.ModelsLoading }).
				OnClick(props.OnRefreshAgents)
		}
		if props.PermissionChanged {
			renderModelPopoverPermissionBanner(p, props)
		}
		renderModelPopoverList(p, props, searchSig, maxH)
		if props.ModelsFailed && len(props.Models) > 0 {
			design.Text(design.PickLocale(props.Zh, "未能更新，显示上次结果", "Refresh failed · previous list"), design.RoleCaption, p)
		}
		if len(props.EffortLevels) > 0 {
			renderModelPopoverEffortPicker(p, props, width)
		}
	})
}

func renderModelPopoverSearchBar(p design.Palette, props ModelPopoverProps, searchSig *myui.Signal[string]) {
	myui.Row().
		Style(style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			design.Icon("search", 12, p.Faint)
			inp := design.BareInput(searchSig, p)
			inp.Placeholder(locales.ChatSearchModels())
			inp.OnChange(func() {
				if props.ListScroll != nil {
					props.ListScroll.ScrollTo(0, 0)
				}
			})
			inp.Label("chat-model-search").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(22), style.Padding(0), style.BorderWidth(0), design.FontSans(), style.FontSize(11.5), style.TextColor(p.Ink), style.Background(style.Transparent))
		})
}

func renderModelPopoverPermissionBanner(p design.Palette, props ModelPopoverProps) {
	icon, label, hint := PermissionModeDisplay(props.PermissionMode, props.Zh)
	myui.Column().Label("chat-model-permission-change").Style(style.Width(style.Percent(100)), style.Gap(2), style.Background(p.Selected), style.Padding(6), style.Radius(6)).Children(func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
			design.Icon(icon, 12, p.Accent)
			design.Text(locales.ChatNewPermissions()+" · "+label, design.RoleCaption, p, style.TextColor(p.Accent))
		})
		design.Text(hint, design.RoleCaption, p, style.Width(style.Percent(100)))
	})
}

func renderModelPopoverList(p design.Palette, props ModelPopoverProps, searchSig *myui.Signal[string], maxH float32) {
	modelCol := myui.Column()
	if props.ListScroll != nil {
		modelCol = modelCol.TrackScroll(props.ListScroll)
	}
	modelCol.Style(style.Width(style.Percent(100)), style.MaxHeight(min(270, maxH-94)), style.MinHeight(0), style.Overflow(style.Scroll), style.Padding(0, 2, 2, 0), style.Gap(2)).Children(func() {
		myui.Dynamic(func() {
			q := strings.ToLower(strings.TrimSpace(searchSig.Get()))
			directModels, orchModels := filterModelPopoverGroups(props.Models, q)
			if len(directModels)+len(orchModels) == 0 {
				renderModelPopoverEmpty(p, props)
				return
			}
			if len(directModels) > 0 {
				renderModelPopoverGroup(p, props, locales.CommonModel(), directModels)
			}
			if len(orchModels) > 0 {
				if len(directModels) > 0 {
					design.Divider(p)
				}
				renderModelPopoverGroup(p, props, locales.ChatOrchestrator(), orchModels)
			}
		})
	})
}

func filterModelPopoverGroups(models []ModelOption, q string) (direct, orch []ModelOption) {
	for _, m := range models {
		if q != "" && !strings.Contains(strings.ToLower(m.Label+" "+m.ID), q) {
			continue
		}
		if m.Orchestrator {
			orch = append(orch, m)
		} else {
			direct = append(direct, m)
		}
	}
	return direct, orch
}

func renderModelPopoverEmpty(p design.Palette, props ModelPopoverProps) {
	msg := design.PickLocale(props.Zh, "没有匹配的模型", "No matching models")
	if len(props.Models) == 0 {
		msg = design.PickLocale(props.Zh, "暂无可用模型", "No models available")
		if props.ModelsLoading {
			msg = design.PickLocale(props.Zh, "正在获取模型…", "Loading models…")
		} else if props.ModelsFailed {
			msg = design.PickLocale(props.Zh, "获取模型失败，请刷新重试", "Could not load models. Refresh to retry.")
		}
	}
	design.Text(msg, design.RoleMuted, p, style.Padding(6)).Label("chat-model-empty")
}

func renderModelPopoverGroup(p design.Palette, props ModelPopoverProps, header string, list []ModelOption) {
	design.Text(fmt.Sprintf("%s · %d", header, len(list)), design.RoleCaption, p, style.Padding(2, 6, 2, 6))
	for _, m := range list {
		renderModelPopoverItem(p, props, m)
	}
}

func renderModelPopoverItem(p design.Palette, props ModelPopoverProps, cur ModelOption) {
	active := props.ActiveModel == cur.ID
	bg := style.Transparent
	if active {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label("chat-model-option-"+cur.ID).Tooltip(cur.Label+" · "+cur.ID).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.NoShrink(true), style.PaddingX(6), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if props.OnSelectModel != nil {
				props.OnSelectModel(cur.ID)
			}
		}).
		Children(func() {
			design.Text(cur.Label, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if active {
				design.Icon("ticked", 12, p.Accent)
			}
		})
}

func renderModelPopoverEffortPicker(p design.Palette, props ModelPopoverProps, width float32) {
	myui.Column().Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 2, 0), style.Gap(4)).Children(func() {
		design.Text(locales.ChatThoughtLevel(), design.RoleCaption, p, style.Padding(0, 6, 0, 6))
		columns := max(1, int((width-16)/52))
		n := len(props.EffortLevels)
		rows := (n + columns - 1) / columns
		for row := range rows {
			start, end := row*n/rows, (row+1)*n/rows
			myui.Row().Style(style.Gap(4), style.PaddingX(4)).Children(func() {
				for _, cur := range props.EffortLevels[start:end] {
					renderModelPopoverEffortButton(p, props, cur)
				}
			})
		}
	})
}

func renderModelPopoverEffortButton(p design.Palette, props ModelPopoverProps, cur string) {
	lbl, _, tip := ThoughtLevelMeta(cur, props.Zh)
	bg, fg := p.Side, p.Muted
	if props.ActiveEffort == cur {
		bg, fg = p.Selected, p.Ink
	}
	myui.ButtonBase().
		Label("chat-thought-level-"+cur).
		Tooltip(tip).
		Style(style.Width(0), style.MinWidth(0), style.Height(26), style.Grow(1), style.PaddingX(6), style.Gap(1), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if props.OnSelectEffort != nil {
				props.OnSelectEffort(cur)
			}
		}).
		Children(func() {
			design.Ellipsis(lbl, design.RoleCaption, p, style.TextColor(fg), style.MinWidth(0), style.MaxWidth(style.Percent(100)))
		})
}

// PermissionPolicyMenu renders the OAR execution policy selector (YOLO default + Native inherit + Plan/Read-only)
// and the dedicated `userQuestions: "host"` (`AnswerQuestion`) interactive toggle.
func PermissionPolicyMenu(
	p design.Palette,
	activeMode string,
	userQuestionsOn bool,
	zh bool,
	onSelect func(SessionPermMode),
	onToggleUserQuestions func(),
) {
	modes := []SessionPermMode{
		SessionPermModeBypass,
		SessionPermModeAcceptEdits,
		SessionPermModeAsk,
		SessionPermModePlan,
	}
	myui.Column().
		Label("chat-permission-menu").
		Style(style.Width(288), style.NoShrink(true), style.Gap(2)).
		Children(func() {
			secHdr := design.PickLocale(zh, "OAR 执行权限策略", "OAR Execution Policy")
			design.Text(secHdr, design.RoleCaption, p, style.Padding(2, 8, 2, 8))
			for _, m := range modes {
				cur := m
				curStr := string(cur)
				icon, label, hint := PermissionModeDisplay(curStr, zh)
				active := activeMode == curStr || (activeMode == "" && cur == SessionPermModeBypass)
				bg := style.Transparent
				if active {
					bg = p.Selected
				}
				myui.ButtonBase().
					Label("chat-permission-mode-"+curStr).
					Tooltip(label+" — "+hint).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Padding(6, 8, 6, 8),
						style.Gap(8),
						style.Align(style.Start),
						style.Radius(6),
						style.Background(bg),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
						style.Pressed(style.Opacity(0.88)),
					).
					OnClick(func() {
						if onSelect != nil {
							onSelect(cur)
						}
					}).
					Children(func() {
						iconCol := p.Muted
						if active {
							iconCol = p.Accent
						}
						design.Icon(icon, 12.5, iconCol)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
								design.Text(label, design.RoleMuted, p, style.TextColor(p.Ink))
								if cur == SessionPermModeBypass {
									design.Tag(design.PickLocale(zh, "自动执行", "Auto-approve"), design.TagToneWait, p)
								}
							})
							design.Text(hint, design.RoleCaption, p, style.TextColor(p.Muted))
						})
						if active {
							design.Icon("check", 12, p.Accent)
						}
					})
			}

			myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line), style.Margin(4, 0, 4, 0))

			qTitle := design.PickLocale(zh, "允许向我提问 (host)", "Allow agent questions (host)")
			qHint := design.PickLocale(zh, "开启后助手会等待你回答，关闭后自动跳过提问", "Wait for your reply or skip questions when off")
			myui.ButtonBase().
				Label("chat-user-questions-toggle").
				Tooltip(qTitle+" — "+qHint).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Padding(6, 8, 6, 8),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(6),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
					style.Pressed(style.Opacity(0.88)),
				).
				OnClick(func() {
					if onToggleUserQuestions != nil {
						onToggleUserQuestions()
					}
				}).
				Children(func() {
					design.Icon("chat", 12.5, p.Water)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						design.Text(qTitle, design.RoleMuted, p, style.TextColor(p.Ink))
						design.Text(qHint, design.RoleCaption, p, style.TextColor(p.Muted))
					})
					pillBg, pillFg, pillTxt := p.Selected, p.Muted, "OFF"
					if userQuestionsOn {
						pillBg, pillFg, pillTxt = p.OkSoft, p.OkInk, "ON"
					}
					myui.Box().
						Style(style.Padding(2, 7, 2, 7), style.Radius(999), style.Background(pillBg), style.NoShrink(true)).
						Children(func() {
							myui.Text(pillTxt).Style(design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightMedium), style.TextColor(pillFg), style.SingleLine(true))
						})
				})
		})
}

// ShortcutHint renders the progressive-disclosure composer keyboard shortcut hint.
func ShortcutHint(p design.Palette, working bool, sentCount int, hintOpen bool, readTier func() uint8, zh bool, onToggle func()) {
	if working {
		return
	}
	tier := func() uint8 {
		if readTier == nil {
			return 0
		}
		return readTier()
	}
	fullHint := design.PickLocale(zh,
		"Enter 发送 · Shift+Enter 换行 · Shift+Tab 切模式 · Up/Down 历史 · / 聚焦 · Cmd+. 停止",
		"Enter send · Shift+Enter newline · Shift+Tab mode · Up/Down history · / focus · Cmd+. stop",
	)
	if sentCount < 5 {
		myui.Show(func() bool { return tier() == 0 }, func() {
			design.Ellipsis(locales.ChatEnterToSendShift(), design.RoleCaption, p, style.Shrink(1), style.MinWidth(0))
		})
	} else if hintOpen {
		myui.Show(func() bool { return tier() == 0 }, func() {
			design.Ellipsis(fullHint, design.RoleCaption, p, style.TextColor(p.Muted), style.Shrink(1), style.MinWidth(0))
		})
	}
	myui.Show(func() bool { return sentCount >= 5 || tier() >= 1 }, func() {
		bg := style.Transparent
		if hintOpen {
			bg = p.Selected
		}
		myui.ButtonBase().
			Label("chat-composer-shortcut-hint").
			Tooltip(fullHint).
			Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Radius(5), style.Background(bg), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Hover(style.Background(p.Hover))).
			OnClick(func() {
				if onToggle != nil {
					onToggle()
				}
			}).
			Children(func() { design.Icon("info", 11.5, p.Faint) })
	})
}

// QuotaWindowItem represents one rate-limit / quota window (e.g. 5h or 7d) for a runtime.
type QuotaWindowItem struct {
	Label    string
	UsedPct  int // 0..100
	LeftPct  int // 0..100
	ResetsAt string
}

// RuntimeQuotaSummary holds the active session runtime's live account quota / balance summary.
type RuntimeQuotaSummary struct {
	RuntimeID     string
	RuntimeLabel  string
	Status        string // "ok" | "balance" | "login_required" | "unavailable" | ""
	Plan          string
	BalanceText   string
	PrimaryWindow string
	PrimaryLeft   int // 0..100 remaining percentage, or -1 if unknown
	Windows       []QuotaWindowItem
	Reason        string
	Refreshing    bool
}

// QuotaTriggerText returns the compact label rendered beside the quota icon in the composer footer.
func QuotaTriggerText(q RuntimeQuotaSummary, zh bool, compact bool) string {
	if q.PrimaryLeft >= 0 {
		return fmt.Sprintf("%d%%", q.PrimaryLeft)
	}
	if b := strings.TrimSpace(q.BalanceText); b != "" {
		return b
	}
	if compact {
		return ""
	}
	return design.PickLocale(zh, "额度", "Quota")
}

// QuotaToneColor returns the semantic accent color for a remaining quota percentage.
func QuotaToneColor(q RuntimeQuotaSummary, p design.Palette) style.Color {
	if q.Status == "login_required" {
		return p.Wheat
	}
	if q.PrimaryLeft >= 0 {
		if q.PrimaryLeft <= 15 {
			return p.Berry
		}
		if q.PrimaryLeft <= 35 {
			return p.Wheat
		}
		return p.OkInk
	}
	return p.Muted
}

// TelemetryPopoverContent renders the context-window breakdown inside a floating design.Popover.
func TelemetryPopoverContent(p design.Palette, tel TelemetrySummary, lastTurnMs int64, zh bool, canCompact bool, onCompact func()) {
	fillCol := p.Accent
	if tel.ContextPct >= 90 {
		fillCol = p.Berry
	} else if tel.ContextPct >= 75 {
		fillCol = p.Wheat
	}
	myui.Column().
		Label("chat-telemetry-drawer").
		Style(style.Width(308), style.Padding(4, 6, 4, 6), style.Gap(8)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(locales.ChatContextWindow(), design.RoleMuted, p)
				myui.Textf("%d%% · %s / %s", tel.ContextPct, design.FormatCompactTokens(tel.ContextUsed), design.FormatCompactTokens(tel.ContextWindow)).
					Style(design.FontMono(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
			})
			myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
				pct := max(2, min(100, tel.ContextPct))
				myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(4), style.Radius(2), style.Background(fillCol))
			})
			myui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
				renderTelemetryMetric(p, locales.ChatInput(), design.FormatCompactTokens(tel.UncachedInput))
				renderTelemetryMetric(p, locales.ChatCached(), design.FormatCompactTokens(tel.CachedRead))
				if tel.CacheHitPct > 0 {
					renderTelemetryMetric(p, design.PickLocale(zh, "缓存命中", "Cache hit"), fmt.Sprintf("%d%%", tel.CacheHitPct))
				}
				renderTelemetryMetric(p, locales.ChatOutput(), design.FormatCompactTokens(tel.Output))
				if tel.Reasoning > 0 {
					renderTelemetryMetric(p, locales.ChatReasoning(), design.FormatCompactTokens(tel.Reasoning))
				}
				if tel.TotalCostMicro > 0 {
					renderTelemetryMetric(p, locales.ChatCost(), FormatUSD(tel.TotalCostMicro))
				}
				if tel.LastCostMicro > 0 && tel.LastCostMicro != tel.TotalCostMicro {
					renderTelemetryMetric(p, design.PickLocale(zh, "本轮", "Last"), FormatUSD(tel.LastCostMicro))
				}
				if d := FormatDuration(lastTurnMs); d != "" {
					renderTelemetryMetric(p, locales.ChatTurn(), d)
				}
			})
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 0, 0)).Children(func() {
				myui.Textf("%d %s", tel.Turns, locales.ChatTurns()).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint))
				cBtn := design.ActionButtonWithIcon("collapse", locales.ChatCompactCompact(), design.ButtonSecondary, p).
					Label("chat-telemetry-compact").
					Style(style.Height(24), style.PaddingX(8))
				if !canCompact || onCompact == nil {
					cBtn.AccessDisabled(true).Style(style.Cursor(style.CursorDefault), style.TextColor(p.Faint))
				} else {
					cBtn.OnClick(onCompact)
				}
			})
		})
}

// QuotaPopover renders the active runtime's live quota/balance card inside a floating design.Popover.
func QuotaPopover(p design.Palette, q RuntimeQuotaSummary, zh bool, onRefresh func()) {
	rtLabel := strings.TrimSpace(q.RuntimeLabel)
	if rtLabel == "" {
		rtLabel = strings.TrimSpace(q.RuntimeID)
	}
	if rtLabel == "" {
		rtLabel = design.PickLocale(zh, "当前引擎", "Active Runtime")
	}

	myui.Column().
		Label("chat-quota-popover-card").
		Style(style.Width(308), style.Padding(4, 6, 4, 6), style.Gap(8)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.MinWidth(0), style.Grow(1)).Children(func() {
					if q.RuntimeID != "" {
						design.EngineLogo(q.RuntimeID, 15, p)
					} else {
						design.Icon("bolt", 13, p.Muted)
					}
					design.Ellipsis(rtLabel, design.RoleBody, p, style.FontWeight(design.FontWeightMedium), style.MinWidth(0))
					if plan := strings.TrimSpace(q.Plan); plan != "" {
						design.Tag(plan, design.TagToneNeutral, p)
					}
				})
				if onRefresh != nil {
					refBtn := design.IconButton("refresh", design.PickLocale(zh, "刷新额度", "Refresh quota"), q.Refreshing, p).
						Label("chat-quota-refresh")
					if q.Refreshing {
						refBtn.Disabled(true)
					}
					refBtn.OnClick(onRefresh)
				}
			})

			switch {
			case len(q.Windows) > 0:
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					for _, w := range q.Windows {
						left := max(0, min(100, w.LeftPct))
						barCol := p.Leaf
						if left <= 15 {
							barCol = p.Berry
						} else if left <= 35 {
							barCol = p.Wheat
						}
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								design.Text(w.Label, design.RoleCaption, p, style.TextColor(p.Muted))
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									if w.ResetsAt != "" {
										design.Text(w.ResetsAt, design.RoleCaption, p, style.TextColor(p.Faint))
									}
									myui.Textf(design.PickLocale(zh, "剩余 %d%%", "%d%% left"), left).
										Style(design.FontMono(), style.FontSize(11), style.TextColor(barCol), style.SingleLine(true))
								})
							})
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
								myui.Box().Style(style.Width(style.Percent(float32(max(2, left)))), style.Height(4), style.Radius(2), style.Background(barCol))
							})
						})
					}
				})
			case strings.TrimSpace(q.BalanceText) != "":
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(6, 8, 6, 8), style.Radius(8), style.Background(p.Side)).
					Children(func() {
						design.Text(design.PickLocale(zh, "账户余额", "Account Balance"), design.RoleMuted, p)
						myui.Text(q.BalanceText).Style(design.FontMono(), style.FontSize(12.5), style.FontWeight(design.FontWeightSemibold), style.TextColor(p.Ink))
					})
			case q.Status == "login_required":
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(6, 8, 6, 8), style.Radius(8), style.Background(p.Side)).
					Children(func() {
						design.Icon("key", 12.5, p.WarnInk)
						design.Text(design.PickLocale(zh, "请先登录该 Runtime 账号以查看实时额度。", "Sign in to this runtime to inspect live quota."), design.RoleCaption, p, style.TextColor(p.WarnInk), style.Grow(1), style.MinWidth(0), style.Wrap(true))
					})
			default:
				msg := strings.TrimSpace(q.Reason)
				if msg == "" {
					msg = design.PickLocale(zh, "暂未获取到额度数据，可点击右上角刷新重新探测。", "No live quota data yet. Click Refresh to probe.")
				}
				design.Text(msg, design.RoleCaption, p, style.TextColor(p.Muted), style.Wrap(true))
			}

			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 0, 0)).
				Children(func() {
					statusTxt := design.PickLocale(zh, "实时额度", "Live Quota")
					if q.Refreshing {
						statusTxt = design.PickLocale(zh, "后台探测中…", "Refreshing in background…")
					}
					design.Text(statusTxt, design.RoleCaption, p, style.TextColor(p.Faint))
					if q.RuntimeID != "" {
						myui.Text(q.RuntimeID).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint))
					}
				})
		})
}
