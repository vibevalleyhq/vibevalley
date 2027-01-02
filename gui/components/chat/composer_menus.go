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
							design.Text(design.TruncateRunes(item.Description, 44), design.RoleMuted, p)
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
							design.Text(design.TruncateRunes(cur.Title, 36), design.RoleMuted, p, style.SingleLine(true))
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
							myui.Text(design.TruncateRunes(cur.Name, 28)).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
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
								Tooltip(design.TruncateRunes(cur.Preview, 140)).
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
				curItem := item
				design.ScrollContainer(p, func() {
					design.Text(design.TruncateRunes(curItem.Content, 800), design.RoleCode, p, style.TextColor(p.Muted), style.FixedLineHeight(16)).Selectable()
				}).Style(style.Grow(0), style.Width(style.Percent(100)), style.MaxHeight(120), style.Padding(6, 8, 6, 8), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line))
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
	Working                     bool
	PermissionMode              string
	PermissionChanged           bool
	Agents                      []AgentOption
	Models                      []ModelOption
	EffortLevels                []string
	ActiveAgentID               string
	ActiveRuntime               string
	ActiveModel                 string
	ActiveEffort                string
	PickerAgentID               string
	PickerRuntime               string
	PickerIsActive              bool
	SearchSig                   *myui.Signal[string]
	ListScroll                  *myui.ScrollState
	OnRefreshAgents             func()
	OnBrowseAgent               func(agentID, runtimeID string)
	OnSelectModel               func(modelID string)
	OnSelectEffort              func(effort string)
}

// ModelPopover renders the 2-column Agent/Runtime + Model + Thought-Level picker.
func ModelPopover(p design.Palette, props ModelPopoverProps) {
	searchSig := props.SearchSig
	if searchSig == nil {
		searchSig = myui.NewSignal("")
	}
	// The two lists scroll independently. Fit the middle column to the
	// longest label, keeping a bounded footprint for a narrow chat pane.
	width := float32(232)
	for _, m := range props.Models {
		w := 56 + 7*float32(design.StringDisplayWidth(m.Label))
		width = max(width, min(w, 354))
	}
	if len(props.EffortLevels) > 5 {
		width = max(width, 312)
	}
	agentWidth := float32(154)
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
	// Fixed panel height: search, optional notice, model list and thought-level
	// footer share one constant footprint so opening or browsing providers never
	// makes the popover jump. Only the tiny-viewport clamp shrinks it.
	popH := float32(max(160, min(418, size.Height-52)))
	pickerRuntime := props.PickerRuntime
	if pickerRuntime == "" {
		pickerRuntime = props.ActiveRuntime
	}
	myui.Row().
		Label("chat-model-popover").
		Style(style.Width(width+agentWidth), style.Height(popH), style.NoShrink(true), style.Align(style.Start), style.Overflow(style.Clip)).
		Children(func() {
			renderModelPopoverAgentsRail(p, props, pickerRuntime, agentWidth)

			myui.Column().Style(style.Width(width), style.Height(style.Percent(100)), style.MinHeight(0), style.NoShrink(true), style.Padding(6), style.Gap(4)).Children(func() {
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

				if len(props.Agents) == 0 && props.OnRefreshAgents != nil {
					design.MenuRow("refresh", locales.ChatRefreshRuntimes(), "", false, p).Label("projects-refresh-runtimes").Disabled(func() bool { return props.ModelsLoading }).OnClick(props.OnRefreshAgents)
				}
				if props.PermissionChanged {
					icon, label, hint := PermissionModeDisplay(props.PermissionMode)
					myui.Column().Label("chat-model-permission-change").Style(style.Width(style.Percent(100)), style.Gap(2), style.Background(p.Selected), style.Padding(6), style.Radius(6)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
							design.Icon(icon, 12, p.Accent)
							design.Text(locales.ChatNewPermissions()+" · "+label, design.RoleCaption, p, style.TextColor(p.Accent))
						})
						design.Text(hint, design.RoleCaption, p, style.Width(style.Percent(100)))
					})
				}
				modelCol := design.ScrollContainer(p, func() {
					myui.Dynamic(func() {
						q := strings.ToLower(strings.TrimSpace(searchSig.Get()))
						var directModels, orchModels []ModelOption
						for _, m := range props.Models {
							if q != "" && !strings.Contains(strings.ToLower(m.Label+" "+m.ID), q) {
								continue
							}
							if m.Orchestrator {
								orchModels = append(orchModels, m)
							} else {
								directModels = append(directModels, m)
							}
						}
						if len(directModels)+len(orchModels) == 0 {
							msg := locales.ChatNoMatchingModels()
							if len(props.Models) == 0 {
								msg = locales.ChatNoModelsAvailable()
								if props.ModelsLoading {
									msg = locales.ChatLoadingModels()
								} else if props.ModelsFailed {
									msg = locales.ChatCouldNotLoadModelsRefresh()
								}
							}
							design.Text(msg, design.RoleMuted, p, style.Padding(8)).Label("chat-model-empty")
						}
						renderModelGroup := func(header string, list []ModelOption) {
							design.Text(fmt.Sprintf("%s · %d", header, len(list)), design.RoleCaption, p, style.Padding(2, 6, 2, 6))
							for _, m := range list {
								cur := m
								active := props.PickerIsActive && props.ActiveModel == cur.ID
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
						}
						if len(directModels) > 0 {
							renderModelGroup(locales.CommonModel(), directModels)
						}
						if len(orchModels) > 0 {
							if len(directModels) > 0 {
								design.Divider(p)
							}
							renderModelGroup(locales.ChatOrchestrator(), orchModels)
						}
					})
				}).Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0), style.Padding(0, 5, 8, 0), style.Gap(2))
				if props.ListScroll != nil {
					modelCol.TrackScroll(props.ListScroll)
				}

				if props.ModelsFailed && len(props.Models) > 0 {
					design.Text(locales.ChatRefreshFailedPreviousList(), design.RoleCaption, p)
				}
				if len(props.EffortLevels) == 0 {
					return
				}
				// While browsing another runtime the footer keeps its footprint
				// but stays inert; effort commits belong to the active model.
				effortCursor := style.CursorPointer
				if !props.PickerIsActive {
					effortCursor = style.CursorDefault
				}
				myui.Column().Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 2, 0), style.Gap(4)).Children(func() {
					design.Text(locales.ChatThoughtLevel(), design.RoleCaption, p, style.Padding(0, 6, 0, 6))
					columns := max(1, int((width-16)/52))
					n := len(props.EffortLevels)
					rows := (n + columns - 1) / columns
					for row := range rows {
						start, end := row*n/rows, (row+1)*n/rows
						myui.Row().Style(style.Gap(4), style.PaddingX(4)).Children(func() {
							for _, lvl := range props.EffortLevels[start:end] {
								cur := lvl
								lbl, _, tip := ThoughtLevelMeta(cur)
								active := props.ActiveEffort == cur
								bg, fg := p.Side, p.Muted
								if active {
									bg, fg = p.Selected, p.Ink
								}
								btn := myui.ButtonBase().
									Label("chat-thought-level-"+cur).
									Tooltip(tip).
									Style(style.Width(0), style.MinWidth(0), style.Height(26), style.Grow(1), style.PaddingX(6), style.Gap(1), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(bg), style.Cursor(effortCursor))
								if props.PickerIsActive {
									btn = btn.Style(style.Hover(style.Background(p.Hover))).OnClick(func() {
										if props.OnSelectEffort != nil {
											props.OnSelectEffort(cur)
										}
									})
								}
								btn.
									Children(func() {
										design.Ellipsis(lbl, design.RoleCaption, p, style.TextColor(fg), style.MinWidth(0), style.MaxWidth(style.Percent(100)))
									})
							}
						})
					}

				})
			})
		})
}

func renderModelPopoverAgentsRail(p design.Palette, props ModelPopoverProps, pickerRuntime string, agentWidth float32) {
	if len(props.Agents) == 0 {
		return
	}
	design.ScrollContainer(p, func() {
		myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(2, 6, 4, 6)).Children(func() {
			design.Text(locales.ChatAgent(), design.RoleCaption, p)
			if props.OnRefreshAgents != nil {
				design.CompactIconButton("refresh", locales.ChatRefreshRuntimes(), design.CompactToneDefault, p).
					Label("projects-refresh-runtimes").Disabled(func() bool { return props.ModelsLoading }).
					OnClick(props.OnRefreshAgents)
			}
		})
		activeAgent := strings.TrimSpace(props.ActiveAgentID)
		if activeAgent == "" {
			activeAgent = strings.TrimSpace(props.ActiveRuntime)
		}
		pickerAgent := strings.TrimSpace(props.PickerAgentID)
		if pickerAgent == "" {
			pickerAgent = activeAgent
		}
		for _, ag := range props.Agents {
			cur := ag
			active := strings.EqualFold(activeAgent, cur.ID)
			browsing := strings.EqualFold(pickerAgent, cur.ID)
			locked := props.Working && !strings.EqualFold(props.ActiveRuntime, cur.Runtime)
			bg := style.Transparent
			if browsing {
				bg = p.Selected
			}
			tip := cur.Name
			if active {
				tip = locales.ChatRuntimeActiveSuffix(cur.Name)
			}
			cursor := style.CursorPointer
			textCol := p.Ink
			if locked {
				tip = locales.ChatPreviewOnlyWhileATurn()
				cursor = style.CursorDefault
				textCol = p.Faint
			}
			btn := myui.ButtonBase().
				Label("chat-agent-option-"+cur.ID).Tooltip(tip).
				Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.NoShrink(true), style.PaddingX(6), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(bg), style.Cursor(cursor))
			if !locked && props.OnBrowseAgent != nil {
				// Clicking a provider/runtime only browses its catalog;
				// the switch commits only when a model row is clicked.
				btn = btn.Style(style.Hover(style.Background(p.Hover))).OnClick(func() {
					if props.ListScroll != nil {
						props.ListScroll.ScrollTo(0, 0)
					}
					props.OnBrowseAgent(cur.ID, cur.Runtime)
				})
			}
			btn.Children(func() {
				design.EngineLogo(cur.Runtime, 15, p)
				design.Text(cur.Name, design.RoleMuted, p, style.TextColor(textCol), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				if active {
					design.Icon("ticked", 12, p.Accent)
				}
			})
		}
	}).Style(style.Grow(0), style.Width(agentWidth), style.Height(style.Percent(100)), style.MinHeight(0), style.NoShrink(true), style.Padding(6), style.Gap(2), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))
}

// PermissionPolicyMenu renders the OAR execution policy selector (YOLO default + Native inherit + Plan/Read-only)
// and the dedicated `userQuestions: "host"` (`AnswerQuestion`) interactive toggle.
func PermissionPolicyMenu(
	p design.Palette,
	activeMode string,
	userQuestionsOn bool,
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
			secHdr := locales.ChatOarExecutionPolicy()
			design.Text(secHdr, design.RoleCaption, p, style.Padding(2, 8, 2, 8))
			for _, m := range modes {
				cur := m
				curStr := string(cur)
				icon, label, hint := PermissionModeDisplay(curStr)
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
						style.Justify(style.Start),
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
									design.Tag(locales.ChatAutoApprove2(), design.TagToneWait, p)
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

			qTitle := locales.ChatAllowAgentQuestionsHost()
			qHint := locales.ChatWaitForYourReplyOr()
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
func ShortcutHint(p design.Palette, working bool, sentCount int, hintOpen bool, readTier func() uint8, onToggle func()) {
	if working {
		return
	}
	tier := func() uint8 {
		if readTier == nil {
			return 0
		}
		return readTier()
	}
	fullHint := locales.ChatEnterSendShiftEnterNewline()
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
