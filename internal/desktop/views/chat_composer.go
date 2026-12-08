package views

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// ChatComposerOptions parameterizes the full Agent ChatComposer & FloatingTaskHud.
type ChatComposerOptions struct {
	SessionID         string
	Repo              *projectRepoEntry
	ActiveRuntime     string
	ActiveModel       string
	ActiveEffort      string
	PermissionMode    protocol.SessionPermissionMode
	Runtimes          []protocol.RuntimeInfo
	Agents            []protocol.Agent
	SlashCommands     []protocol.SessionSlashCommand
	Issues            []protocol.Issue
	Notes             []protocol.Note
	PendingAttachIDs  []string
	PendingAttachName []string
	Telemetry         ChatTelemetrySummary
	LastTurnMs        int64
	TelemetryOpen     bool
	TaskHudOpen       bool
	VoiceRecording    bool
	Working           bool
	Todos             *ChatTodoChecklist
	Subagents         []HudSubagentItem
	Swarm             *protocol.SessionSwarmState
	HudIssues         []HudIssueItem
	EditedFiles       []HudEditedFileItem
	HudSummary        TaskHudSummary
	PrimaryTabs       []projectPrimaryTab
	ActiveTabID       string
}

// FloatingTaskHud renders the collapsible live task checklist / subagents / edited files / issues
// HUD pinned directly above ChatComposer. Hidden when summary.HasContent is false.
func FloatingTaskHud(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	if !opts.HudSummary.HasContent {
		return
	}
	chev := "chevronUp"
	if opts.TaskHudOpen {
		chev = "chevronDown"
	}

	myui.Column().
		Label("chat-task-hud").
		Style(
			style.NoShrink(true),
			style.Width(style.Percent(100)),
			style.Padding(6, 16, 4, 16),
			style.Background(p.Page),
		).
		Children(func() {
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Radius(8),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// Summary header pill
					myui.ButtonBase().
						Label("chat-task-hud-toggle").
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(6, 10, 6, 10),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.mu.Lock()
							st.TaskHudOpen = !st.TaskHudOpen
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Grow(1), style.MinWidth(0)).Children(func() {
								components.Icon(chev, 11, p.Faint)
								if opts.HudSummary.TodoTotal > 0 {
									tone := components.TagToneInfo
									if opts.HudSummary.TodoFailed {
										tone = components.TagToneBad
									} else if opts.HudSummary.TodoDone == opts.HudSummary.TodoTotal {
										tone = components.TagToneOk
									}
									components.Tag(fmt.Sprintf("%d/%d", opts.HudSummary.TodoDone, opts.HudSummary.TodoTotal), tone, p)
								}
								activeText := s.L("任务进度", "Task HUD")
								if opts.Todos != nil && opts.Todos.ActiveStep != nil {
									activeText = opts.Todos.ActiveStep.Title
								} else if opts.HudSummary.RunningSubagents > 0 {
									activeText = fmt.Sprintf("%d %s", opts.HudSummary.RunningSubagents, s.L("个子代理运行中", "subagents running"))
								}
								myui.Text(projectsTruncateRunes(activeText, 48)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.NoWrap(true),
								)
							})

							myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
								if opts.HudSummary.PendingCount > 0 {
									components.Tag(fmt.Sprintf("%d %s", opts.HudSummary.PendingCount, s.L("待确认", "pending")), components.TagToneWait, p)
								}
								if len(opts.EditedFiles) > 0 {
									components.PillBadge(fmt.Sprintf("%d %s", len(opts.EditedFiles), s.L("文件", "files")), p)
								}
								if opts.HudSummary.TotalSwarmMembers > 0 {
									components.PillBadge(fmt.Sprintf("swarm %d/%d", opts.HudSummary.WorkingSwarmMembers, opts.HudSummary.TotalSwarmMembers), p)
								}
							})
						})

					if opts.TaskHudOpen {
						myui.Column().
							Label("chat-task-hud-body").
							Style(
								style.Width(style.Percent(100)),
								style.Padding(8, 12, 10, 12),
								style.Gap(6),
								style.Background(p.Page),
								style.BorderWidth(1, 0, 0, 0),
								style.BorderColor(p.Line),
							).
							Children(func() {
								if opts.Todos != nil && len(opts.Todos.Steps) > 0 {
									for idx, step := range opts.Todos.Steps {
										icon := "circle"
										col := p.Faint
										switch step.Status {
										case "done", "completed":
											icon = "check"
											col = p.Accent
										case "in_progress":
											icon = "play"
											col = p.Wheat
										case "failed":
											icon = "close"
											col = p.Berry
										}
										myui.Row().
											Label(fmt.Sprintf("chat-hud-step-%d", idx)).
											Style(style.Align(style.Center), style.Gap(6)).
											Children(func() {
												components.Icon(icon, 11, col)
												myui.Text(step.Title).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.TextColor(p.Ink),
												)
											})
									}
								}

								if len(opts.Subagents) > 0 {
									myui.Row().Style(style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
										for _, sub := range opts.Subagents {
											sb := sub
											tone := components.TagToneOk
											if sb.Status == "running" {
												tone = components.TagToneWait
											} else if sb.Status == "failed" {
												tone = components.TagToneBad
											}
											components.Tag(fmt.Sprintf("%s (%s)", projectsTruncateRunes(sb.Title, 24), sb.Status), tone, p)
										}
									})
								}

								if len(opts.EditedFiles) > 0 {
									myui.Row().Style(style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
										for _, ef := range opts.EditedFiles {
											components.PillBadge(fmt.Sprintf("%s +%d/-%d", ef.Path, ef.Added, ef.Removed), p)
										}
									})
								}

								if len(opts.HudIssues) > 0 {
									myui.Row().Style(style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
										for _, iss := range opts.HudIssues {
											components.PillBadge(fmt.Sprintf("#%d %s", iss.Number, projectsTruncateRunes(iss.Title, 20)), p)
										}
									})
								}
							})
					}
				})
		})
}

// SlashMenu renders the `/` command autocomplete popup above ChatComposer.
func SlashMenu(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions, query string) {
	items := SlashItems(opts.SlashCommands, query)
	if len(items) == 0 {
		return
	}
	limit := min(8, len(items))
	myui.Column().
		Label("chat-slash-menu").
		Style(
			style.NoShrink(true),
			style.Margin(0, 16, 4, 16),
			style.Padding(6),
			style.Gap(2),
			style.Radius(8),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for i := range limit {
				item := items[i]
				myui.ButtonBase().
					Label("chat-slash-item-"+item.Name).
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
					).
					OnClick(func() {
						st.executeSlashItem(s, opts.Repo, opts.SessionID, item)
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							components.Icon(SkillIconFor(item.Name), 12.5, p.Accent)
							myui.Text("/"+item.Name).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							if item.ArgumentHint != "" {
								myui.Text(item.ArgumentHint).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.TextColor(p.Faint),
								)
							}
						})
						myui.Text(projectsTruncateRunes(item.Description, 44)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
						)
					})
			}
		})
}

// MentionMenu renders the `@` workspace file & agent autocomplete popup above ChatComposer.
func MentionMenu(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions, query string) {
	var treeFiles []MentionFileItem
	var gitFiles []string
	if opts.Repo != nil {
		treeFiles = FlattenTreeFiles(opts.Repo.Tree)
		for _, ch := range opts.Repo.Changes {
			gitFiles = append(gitFiles, ch.Path)
		}
	}
	var tabHints []MentionTabHint
	for _, tab := range opts.PrimaryTabs {
		tabHints = append(tabHints, MentionTabHint{
			Title:  tab.Title,
			Active: tab.ID == opts.ActiveTabID,
			Kind:   string(tab.Kind),
		})
	}
	ranked := PrioritizeMentionFiles(treeFiles, tabHints, gitFiles)
	for _, ag := range opts.Agents {
		name := strings.TrimSpace(ag.Name)
		if name == "" {
			name = ag.Id
		}
		ranked = append(ranked, MentionFileItem{
			Path:  name,
			Name:  name,
			Badge: MentionBadgeAgent,
			Kind:  "agent",
		})
	}
	filtered := FilterMentionFiles(ranked, query, 8)
	if len(filtered) == 0 {
		return
	}

	myui.Column().
		Label("chat-mention-menu").
		Style(
			style.NoShrink(true),
			style.Margin(0, 16, 4, 16),
			style.Padding(6),
			style.Gap(2),
			style.Radius(8),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for idx, item := range filtered {
				cur := item
				icon := "file"
				if cur.Kind == "agent" {
					icon = "agents"
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-mention-item-%d", idx)).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Padding(5, 8, 5, 8),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Radius(6),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						st.ChatDraft.Set(ApplyMention(st.ChatDraft.Get(), cur.Path))
						st.bump(s)
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
							components.Icon(icon, 12, p.Muted)
							myui.Text(cur.Path).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						})
						if cur.Badge != MentionBadgeNone {
							components.PillBadge(string(cur.Badge), p)
						}
					})
			}
		})
}

// HashRefMenu renders the `#` issue & note reference autocomplete popup above ChatComposer.
func HashRefMenu(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions, query string) {
	items := FilterHashRefs(BuildHashRefItems(opts.Issues, opts.Notes), query, 8)
	if len(items) == 0 {
		return
	}

	myui.Column().
		Label("chat-hashref-menu").
		Style(
			style.NoShrink(true),
			style.Margin(0, 16, 4, 16),
			style.Padding(6),
			style.Gap(2),
			style.Radius(8),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for idx, item := range items {
				cur := item
				icon := "board"
				if cur.Kind == "note" {
					icon = "notes"
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-hashref-item-%d", idx)).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Padding(5, 8, 5, 8),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Radius(6),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						st.ChatDraft.Set(ApplyHashReference(st.ChatDraft.Get(), cur.Token))
						st.bump(s)
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
							components.Icon(icon, 12, p.Accent)
							myui.Text(cur.Token).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
							myui.Text(projectsTruncateRunes(cur.Title, 36)).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						})
						if cur.Subtitle != "" {
							components.PillBadge(cur.Subtitle, p)
						}
					})
			}
		})
}

// AttachmentThumbs renders attached file chips and extracted draft inline part chips with remove actions.
func AttachmentThumbs(p components.Palette, s *shell.Shell, st *projectsViewState, names []string, draft string) {
	parts := ExtractDraftParts(draft)
	if len(names) == 0 && len(parts) == 0 {
		return
	}
	myui.Row().
		Label("chat-attachment-thumbs").
		Style(
			style.NoShrink(true),
			style.Wrap(true),
			style.Padding(4, 16, 2, 16),
			style.Gap(6),
			style.Align(style.Center),
		).
		Children(func() {
			for idx, name := range names {
				i := idx
				myui.Row().
					Style(
						style.Padding(2, 7, 2, 7),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(5),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						components.Icon("attach", 11, p.Accent)
						myui.Text(name).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Ink),
						)
						myui.ButtonBase().
							Label(fmt.Sprintf("chat-remove-att-%d", i)).
							Style(style.Cursor(style.CursorPointer), style.Padding(1)).
							OnClick(func() {
								st.removePendingAttachment(s, i)
							}).
							Children(func() {
								components.Icon("close", 9.5, p.Faint)
							})
					})
			}
			for _, part := range parts {
				cur := part
				renderInlinePartChip(p, cur, func() {
					st.ChatDraft.Set(RemoveDraftPart(st.ChatDraft.Get(), cur.Token))
					st.bump(s)
				})
			}
		})
}

// BranchChip renders the compact active git branch & uncommitted delta badge inside ChatComposer.
func BranchChip(p components.Palette, repo *projectRepoEntry) {
	if repo == nil || repo.Branch == "" {
		return
	}
	added, removed := 0, 0
	for _, ch := range repo.Changes {
		added += ch.Added
		removed += ch.Removed
	}
	myui.Row().
		Label("chat-branch-chip").
		Style(
			style.Height(22),
			style.PaddingX(7),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(5),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			components.Icon("branch", 11, p.Muted)
			myui.Text(projectsTruncateRunes(repo.Branch, 20)).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10.5),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
			if added > 0 || removed > 0 {
				myui.Text(fmt.Sprintf("+%d/-%d", added, removed)).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(10),
					style.TextColor(p.OkInk),
					style.NoWrap(true),
				)
			}
		})
}

// TelemetryPopover renders the context-window usage ring trigger and expandable token/cost/compact drawer.
func TelemetryPopover(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	if opts.TelemetryOpen {
		tel := opts.Telemetry
		fillCol := p.Accent
		if tel.ContextPct >= 90 {
			fillCol = p.Berry
		} else if tel.ContextPct >= 75 {
			fillCol = p.Wheat
		}
		myui.Column().
			Label("chat-telemetry-drawer").
			Style(
				style.NoShrink(true),
				style.Margin(0, 16, 4, 16),
				style.Padding(10, 12, 10, 12),
				style.Gap(8),
				style.Radius(10),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(s.L("上下文窗口用量", "Context Window")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					myui.Text(fmt.Sprintf("%d%% · %s / %s", tel.ContextPct, FormatChatTokens(tel.ContextUsed), FormatChatTokens(tel.ContextWindow))).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
				})

				// Progress bar
				myui.Box().
					Style(style.Width(style.Percent(100)), style.Height(5), style.Radius(3), style.Background(p.Selected), style.Overflow(style.Clip)).
					Children(func() {
						pct := max(2, min(100, tel.ContextPct))
						myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(5), style.Radius(3), style.Background(fillCol))
					})

				myui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
					renderTelemetryMetric(p, s.L("输入", "Input"), FormatChatTokens(tel.UncachedInput))
					renderTelemetryMetric(p, s.L("缓存命中", "Cached"), FormatChatTokens(tel.CachedRead))
					renderTelemetryMetric(p, s.L("输出", "Output"), FormatChatTokens(tel.Output))
					if tel.Reasoning > 0 {
						renderTelemetryMetric(p, s.L("推理", "Reasoning"), FormatChatTokens(tel.Reasoning))
					}
					if tel.TotalCostMicro > 0 {
						renderTelemetryMetric(p, s.L("费用", "Cost"), FormatChatUSD(tel.TotalCostMicro))
					}
					if d := FormatChatDuration(opts.LastTurnMs); d != "" {
						renderTelemetryMetric(p, s.L("上轮耗时", "Last Turn"), d)
					}
				})

				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(fmt.Sprintf("%d %s", tel.Turns, s.L("轮对话", "turns"))).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(10.5),
						style.TextColor(p.Faint),
					)
					components.ActionButtonWithIcon("collapse", s.L("一键压缩 /compact", "Compact Context"), components.ButtonSecondary, p).
						Label("chat-telemetry-compact").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							st.compactSessionRPC(s, opts.SessionID)
						})
				})
			})
	}
}

func renderTelemetryMetric(p components.Palette, label, val string) {
	myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
		myui.Text(label).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
		myui.Text(val).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
	})
}

// ChatComposer renders the full Agent workspace composer with popup menus (SlashMenu / MentionMenu /
// HashRefMenu), AttachmentThumbs, TelemetryPopover, BranchChip, Model/Effort/Mode pills, Voice Dictate,
// and Send / Stop actions.
func ChatComposer(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	draft := st.ChatDraft.Get()

	// Floating popovers & HUD above composer
	FloatingTaskHud(p, s, st, opts)
	if sq, ok := SlashQuery(draft); ok {
		SlashMenu(p, s, st, opts, sq)
	} else if mq, ok := MentionQuery(draft); ok {
		MentionMenu(p, s, st, opts, mq)
	} else if hq, ok := HashQuery(draft); ok {
		HashRefMenu(p, s, st, opts, hq)
	}
	TelemetryPopover(p, s, st, opts)
	AttachmentThumbs(p, s, st, opts.PendingAttachName, draft)

	myui.Column().
		Label("chat-composer").
		Style(
			style.NoShrink(true),
			style.Width(style.Percent(100)),
			style.Padding(8, 16, 10, 16),
			style.Gap(7),
			style.Background(p.Page),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Primary composer input + Send / Stop
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.IconButton("attach", s.L("附加当前文件", "Attach Context"), len(opts.PendingAttachIDs) > 0, p).
					Label("projects-session-attach").
					OnClick(func() {
						st.attachCurrentFileRPC(s, opts.Repo)
					})
				components.TextField(st.ChatDraft, s.L("输入指令，/ 命令，@ 文件，# 工单或笔记...", "Send prompt (/ command, @ file, # issue or note)..."), p).
					Label("chat-composer-input").
					Style(style.Grow(1))
				components.IconToggleButton("audio", 14, s.L("语音输入", "Voice Dictate"), opts.VoiceRecording, p).
					Label("chat-voice-dictate").
					OnClick(func() {
						st.toggleVoiceDictate(s)
					})
				if opts.Working && opts.SessionID != "" {
					components.ActionButtonWithIcon("stop", s.L("停止", "Stop"), components.ButtonDanger, p).
						Label("chat-composer-stop").
						OnClick(func() {
							st.stopSessionRPC(s, opts.SessionID)
						})
				}
				components.ActionButtonWithIcon("send", s.L("发送", "Send"), components.ButtonPrimary, p).
					Label("projects-session-send").
					OnClick(func() {
						st.submitChatComposer(s, opts.Repo, opts.SessionID)
					})
			})

			// Footer pills: BranchChip, Runtime/Model, Effort, Permission Mode | Telemetry Ring
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(5), style.Wrap(true)).Children(func() {
					BranchChip(p, opts.Repo)

					modelLabel := opts.ActiveRuntime
					if opts.ActiveModel != "" {
						modelLabel = opts.ActiveRuntime + " · " + opts.ActiveModel
					}
					components.ActionButtonWithIcon("bolt", modelLabel, components.ButtonGhost, p).
						Label("chat-model-cycle").
						Style(style.Height(22), style.PaddingX(7)).
						OnClick(func() {
							st.cycleChatModelRPC(s, opts.SessionID)
						})

					effortLabel := opts.ActiveEffort
					if effortLabel == "" {
						effortLabel = "medium"
					}
					components.ActionButton(s.L("推理:", "Effort: ")+effortLabel, components.ButtonGhost, p).
						Label("chat-effort-cycle").
						Style(style.Height(22), style.PaddingX(7)).
						OnClick(func() {
							st.cycleChatEffortRPC(s, opts.SessionID)
						})

					components.ActionButton(string(opts.PermissionMode), components.ButtonGhost, p).
						Label("chat-mode-pill").
						Style(style.Height(22), style.PaddingX(7)).
						OnClick(func() {
							st.cycleSessionPermissionConfigRPC(s, opts.SessionID)
						})
				})

				// Circular context-window telemetry toggle ring
				pct := opts.Telemetry.ContextPct
				myui.ButtonBase().
					Label("chat-telemetry-toggle").
					Style(
						style.Direction(style.Horizontal),
						style.Height(22),
						style.PaddingX(7),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(11),
						style.Background(func() style.Color {
							if opts.TelemetryOpen {
								return p.Selected
							}
							return p.Side
						}()),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						st.mu.Lock()
						st.TelemetryOpen = !st.TelemetryOpen
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() {
						myui.Box().
							Style(style.Width(12), style.Height(12)).
							Draw(func(painter *myui.Painter, r myui.Rect) {
								cx := r.X + r.W/2
								cy := r.Y + r.H/2
								var bgRing myui.Path
								bgRing.Circle(cx, cy, 4.5)
								painter.StrokePath(&bgRing, 1.5, p.LineStrong)
								if pct > 0 {
									ringCol := p.Accent
									if pct >= 85 {
										ringCol = p.Wheat
									}
									// Draw proportional arc dots/segments cleanly without NaN
									steps := max(1, int(math.Round(float64(pct)/100.0*12.0)))
									var arc myui.Path
									for i := range steps + 1 {
										ang := -math.Pi/2 + (2*math.Pi*float64(i))/12.0
										x := cx + float32(4.5*math.Cos(ang))
										y := cy + float32(4.5*math.Sin(ang))
										if i == 0 {
											arc.MoveTo(x, y)
										} else {
											arc.LineTo(x, y)
										}
									}
									painter.StrokePath(&arc, 1.8, ringCol)
								}
							})
						myui.Text(fmt.Sprintf("%d%%", pct)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					})
			})
		})
}
