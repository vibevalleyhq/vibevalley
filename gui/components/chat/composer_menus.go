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
							myui.Text("/"+item.Name).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							if item.ArgumentHint != "" {
								myui.Text(item.ArgumentHint).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
							}
						})
						myui.Text(TruncateRunes(item.Description, 44)).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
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
							myui.Text(MiddleTruncatePath(cur.Path, 52)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Ink), style.SingleLine(true))
						})
						if gitCode := gitStatusMap[filepath.ToSlash(cur.Path)]; gitCode != "" {
							renderMentionGitBadge(p, gitCode)
						} else if cur.Badge != MentionBadgeNone {
							design.PillBadge(string(cur.Badge), p)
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
			myui.Text(code).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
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
							myui.Text(cur.Token).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
							myui.Text(TruncateRunes(cur.Title, 36)).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted), style.SingleLine(true))
						})
						if cur.Subtitle != "" {
							design.PillBadge(cur.Subtitle, p)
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
		Style(style.NoShrink(true), style.Wrap(true), style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10), style.Gap(6), style.Align(style.Center), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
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
				myui.Row().
					Style(style.Height(24), style.Padding(0, 6, 0, 8), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						design.FileIcon(cur.Name, false, false, 12.5, p)
						myui.Text(cur.Name).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink))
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
									myui.Text(cur.Title).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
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
						myui.Text(TruncateRunes(item.Content, 800)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.FixedLineHeight(16), style.TextColor(p.Muted)).Selectable()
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
			design.EllipsisText(branch, style.Shrink(1), style.MinWidth(0), style.MaxWidth(180), style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
			if added > 0 {
				myui.Textf("+%d", added).Style(style.NoShrink(true), style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.OkInk), style.SingleLine(true))
			}
			if removed > 0 {
				myui.Textf("−%d", removed).Style(style.NoShrink(true), style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Berry), style.SingleLine(true))
			}
		})
}

// TelemetryDrawer renders the context-window usage & cost breakdown drawer above Composer.
func TelemetryDrawer(p design.Palette, tel TelemetrySummary, lastTurnMs int64, zh bool, canCompact bool, onCompact func()) {
	fillCol := p.Accent
	if tel.ContextPct >= 90 {
		fillCol = p.Berry
	} else if tel.ContextPct >= 75 {
		fillCol = p.Wheat
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
		myui.Column().
			Label("chat-telemetry-drawer").
			Style(style.Width(320), style.NoShrink(true), style.Padding(10, 12, 10, 12), style.Gap(8), style.Radius(12), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float})).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(locales.ChatContextWindow()).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted))
					myui.Textf("%d%% · %s / %s", tel.ContextPct, FormatTokens(tel.ContextUsed), FormatTokens(tel.ContextWindow)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
				})
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
					pct := max(2, min(100, tel.ContextPct))
					myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(4), style.Radius(2), style.Background(fillCol))
				})
				myui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
					renderTelemetryMetric(p, locales.ChatInput(), FormatTokens(tel.UncachedInput))
					renderTelemetryMetric(p, locales.ChatCached(), FormatTokens(tel.CachedRead))
					if tel.CacheHitPct > 0 {
						renderTelemetryMetric(p, pickLoc(zh, "缓存命中", "Cache hit"), fmt.Sprintf("%d%%", tel.CacheHitPct))
					}
					renderTelemetryMetric(p, locales.ChatOutput(), FormatTokens(tel.Output))
					if tel.Reasoning > 0 {
						renderTelemetryMetric(p, locales.ChatReasoning(), FormatTokens(tel.Reasoning))
					}
					if tel.TotalCostMicro > 0 {
						renderTelemetryMetric(p, locales.ChatCost(), FormatUSD(tel.TotalCostMicro))
					}
					if tel.LastCostMicro > 0 && tel.LastCostMicro != tel.TotalCostMicro {
						renderTelemetryMetric(p, pickLoc(zh, "本轮", "Last"), FormatUSD(tel.LastCostMicro))
					}
					if d := FormatDuration(lastTurnMs); d != "" {
						renderTelemetryMetric(p, locales.ChatTurn(), d)
					}
				})
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 0, 0)).Children(func() {
					myui.Textf("%d %s", tel.Turns, locales.ChatTurns()).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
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
	})
}

func renderTelemetryMetric(p design.Palette, label, val string) {
	myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
		myui.Text(label).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
		myui.Text(val).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
	})
}

// ModelPopoverProps configures the 2-column Agent/Runtime + Model + Thought-Level popover.
type ModelPopoverProps struct {
	Agents          []AgentOption
	Models          []ModelOption
	EffortLevels    []string
	ActiveAgentID   string
	ActiveRuntime   string
	ActiveModel     string
	ActiveEffort    string
	SearchSig       *myui.Signal[string]
	Zh              bool
	OnRefreshAgents func()
	OnSelectAgent   func(agentID, runtimeID string)
	OnSelectModel   func(modelID string)
	OnSelectEffort  func(effort string)
}

// ModelPopover renders the 2-column Agent/Runtime + Model + Thought-Level picker.
func ModelPopover(p design.Palette, props ModelPopoverProps) {
	searchSig := props.SearchSig
	if searchSig == nil {
		searchSig = myui.NewSignal("")
	}
	myui.Row().
		Label("chat-model-popover").
		Style(style.Width(402), style.NoShrink(true), style.Align(style.Start), style.Overflow(style.Clip)).
		Children(func() {
			if len(props.Agents) > 0 {
				myui.Column().
					Style(style.Width(176), style.NoShrink(true), style.Padding(6), style.Gap(2), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line)).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(2, 6, 4, 6)).Children(func() {
							myui.Text(locales.ChatAgent()).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Faint))
							if props.OnRefreshAgents != nil {
								design.CompactIconButton("refresh", locales.ChatRefreshRuntimes(), design.CompactToneDefault, p).
									Label("projects-refresh-runtimes").
									OnClick(props.OnRefreshAgents)
							}
						})
						for _, ag := range props.Agents {
							cur := ag
							active := (props.ActiveAgentID != "" && props.ActiveAgentID == cur.ID) ||
								(props.ActiveAgentID == "" && strings.EqualFold(props.ActiveRuntime, cur.Runtime))
							bg := style.Transparent
							if active {
								bg = p.Selected
							}
							myui.ButtonBase().
								Label("chat-agent-option-"+cur.ID).
								Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(7), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									if props.OnSelectAgent != nil {
										props.OnSelectAgent(cur.ID, cur.Runtime)
									}
								}).
								Children(func() {
									design.EngineLogo(cur.Runtime, 15, p)
									myui.Text(cur.Name).Style(style.Grow(1), style.MinWidth(0), style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink), style.SingleLine(true))
									if active {
										design.Icon("check", 12, p.Accent)
									}
								})
						}
					})
			}

			myui.Column().Style(style.Width(224), style.NoShrink(true), style.Padding(6), style.Gap(4)).Children(func() {
				myui.Row().
					Style(style.Height(26), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						design.Icon("search", 12, p.Faint)
						inp := myui.TextInputBase(searchSig)
						inp.Placeholder(locales.ChatSearchModels())
						inp.Label("chat-model-search").Style(style.Grow(1), style.MinWidth(0), style.Height(22), style.Font(design.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Ink), style.Background(style.Transparent))
					})

				myui.Column().Style(style.Width(style.Percent(100)), style.MaxHeight(260), style.Overflow(style.Scroll), style.Gap(2)).Children(func() {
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
						renderModelGroup := func(header string, list []ModelOption) {
							myui.Text(header).Style(style.Padding(2, 6, 2, 6), style.Font(design.DefaultTypography.Sans), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Faint))
							for _, m := range list {
								cur := m
								active := props.ActiveModel == cur.ID
								bg := style.Transparent
								if active {
									bg = p.Selected
								}
								myui.ButtonBase().
									Label("chat-model-option-"+cur.ID).
									Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
									OnClick(func() {
										if props.OnSelectModel != nil {
											props.OnSelectModel(cur.ID)
										}
									}).
									Children(func() {
										myui.Text(cur.Label).Style(style.Grow(1), style.MinWidth(0), style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink), style.SingleLine(true))
										if active {
											design.Icon("check", 12, p.Accent)
										}
									})
							}
						}
						if len(directModels) > 0 {
							renderModelGroup(locales.CommonModel(), directModels)
						}
						if len(orchModels) > 0 {
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line), style.Margin(2, 0, 2, 0))
							renderModelGroup(locales.ChatOrchestrator(), orchModels)
						}
					})
				})

				myui.Column().Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 2, 0), style.Gap(4)).Children(func() {
					myui.Text(locales.ChatThoughtLevel()).Style(style.Padding(0, 6, 0, 6), style.Font(design.DefaultTypography.Sans), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Faint))
					myui.Row().Style(style.Gap(4), style.PaddingX(4)).Children(func() {
						for _, lvl := range props.EffortLevels {
							cur := lvl
							lbl, desc, tip := ThoughtLevelMeta(cur, props.Zh)
							active := props.ActiveEffort == cur || (props.ActiveEffort == "" && cur == "medium")
							bg, fg := p.Side, p.Muted
							if active {
								bg, fg = p.Selected, p.Ink
							}
							myui.ButtonBase().
								Label("chat-thought-level-"+cur).
								Tooltip(tip).
								Style(style.Direction(style.Vertical), style.Grow(1), style.Padding(4, 6, 4, 6), style.Gap(1), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									if props.OnSelectEffort != nil {
										props.OnSelectEffort(cur)
									}
								}).
								Children(func() {
									myui.Text(lbl).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
									myui.Text(desc).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(9.5), style.TextColor(p.Faint), style.SingleLine(true))
								})
						}
					})
					_, _, activeEffortTip := ThoughtLevelMeta(props.ActiveEffort, props.Zh)
					myui.Text(activeEffortTip).Style(style.Padding(2, 6, 0, 6), style.Font(design.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Muted))
				})
			})
		})
}

// PermissionModeMenu renders the 5-mode Permission Mode menu.
func PermissionModeMenu(p design.Palette, activeMode string, zh bool, onSelect func(string)) {
	modes := []string{"ask", "acceptEdits", "bypass", "plan", "readOnly"}
	myui.Column().
		Label("chat-permission-menu").
		Style(style.Width(260), style.NoShrink(true), style.Gap(2)).
		Children(func() {
			for _, m := range modes {
				cur := m
				icon, label, hint := PermissionModeDisplay(cur, zh)
				active := activeMode == cur || (activeMode == "" && cur == "ask")
				bg := style.Transparent
				if active {
					bg = p.Selected
				}
				myui.ButtonBase().
					Label("chat-permission-mode-"+cur).
					Tooltip(label+" — "+hint).
					Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(8), style.Align(style.Start), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						if onSelect != nil {
							onSelect(cur)
						}
					}).
					Children(func() {
						design.Icon(icon, 12.5, p.Muted)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(label).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							myui.Text(hint).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Muted))
						})
						if active {
							design.Icon("check", 12, p.Accent)
						}
					})
			}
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
	fullHint := pickLoc(zh,
		"Enter 发送 · Shift+Enter 换行 · Shift+Tab 切模式 · Up/Down 历史 · / 聚焦 · Cmd+. 停止",
		"Enter send · Shift+Enter newline · Shift+Tab mode · Up/Down history · / focus · Cmd+. stop",
	)
	if sentCount < 5 {
		myui.Show(func() bool { return tier() == 0 }, func() {
			design.EllipsisText(locales.ChatEnterToSendShift(), style.Shrink(1), style.MinWidth(0), style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
		})
	} else if hintOpen {
		myui.Show(func() bool { return tier() == 0 }, func() {
			design.EllipsisText(fullHint, style.Shrink(1), style.MinWidth(0), style.Font(design.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Muted))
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
