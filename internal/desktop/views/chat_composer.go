package views

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// ChatComposerOptions parameterizes the 1:1 ChatComposer, Model/Mode Popovers, and FloatingTaskHud.
type ChatComposerOptions struct {
	SessionID         string
	Repo              *projectRepoEntry
	ActiveRuntime     string
	ActiveAgentID     string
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
	ModelMenuOpen     bool
	ModeMenuOpen      bool
	ComposerFocused   bool
	TaskHudOpen       bool
	TaskHudPinned     bool
	SwarmOpen         bool
	VoiceRecording    bool
	Working           bool
	Todos             *ChatTodoChecklist
	Subagents         []HudSubagentItem
	Swarm             *protocol.SessionSwarmState
	HudIssues         []HudIssueItem
	EditedFiles       []HudEditedFileItem
	HudSummary        TaskHudSummary
	OpenFileTabs      []MentionTabHint
}

type chatModelOption struct {
	ID           string
	Label        string
	Orchestrator bool
}

var defaultChatModels = []chatModelOption{
	{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
	{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
	{ID: "gpt-5.4", Label: "GPT-5.4"},
	{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
	{ID: "claude-opus-4-6-orch", Label: "Claude Opus 4.6 · Swarm", Orchestrator: true},
}

func runtimeModelsFor(runtimes []protocol.RuntimeInfo, runtimeID string) ([]chatModelOption, []string) {
	for _, rt := range runtimes {
		if strings.EqualFold(rt.Id, runtimeID) || (IsAntigravityRuntime(rt.Id) && IsAntigravityRuntime(runtimeID)) {
			if rt.Models != nil && len(*rt.Models) > 0 {
				opts := make([]chatModelOption, 0, len(*rt.Models))
				var efforts []string
				for _, m := range *rt.Models {
					label := strings.TrimSpace(m.Name)
					if label == "" {
						label = m.Id
					}
					opts = append(opts, chatModelOption{
						ID:           m.Id,
						Label:        label,
						Orchestrator: strings.Contains(strings.ToLower(m.Id), "orch") || strings.Contains(strings.ToLower(label), "swarm"),
					})
					if len(efforts) == 0 && len(m.EffortLevels) > 0 {
						efforts = append([]string(nil), m.EffortLevels...)
					}
				}
				if len(efforts) == 0 {
					efforts = []string{"low", "medium", "high"}
				}
				return opts, efforts
			}
		}
	}
	if IsAntigravityRuntime(runtimeID) {
		return []chatModelOption{
			{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
			{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
			{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
		}, []string{"low", "medium", "high"}
	}
	return defaultChatModels, []string{"low", "medium", "high"}
}

func chatModelDisplayLabel(runtimes []protocol.RuntimeInfo, modelID, runtimeName string) string {
	for _, rt := range runtimes {
		if rt.Models != nil {
			for _, m := range *rt.Models {
				if m.Id == modelID {
					if strings.TrimSpace(m.Name) != "" {
						return m.Name
					}
					return m.Id
				}
			}
		}
	}
	for _, m := range defaultChatModels {
		if m.ID == modelID {
			return m.Label
		}
	}
	if modelID != "" {
		return modelID
	}
	return RuntimeDisplayName(runtimes, runtimeName)
}

func chatThoughtDisplayLabel(effort string, zh bool) string {
	switch effort {
	case "low":
		if zh {
			return "低"
		}
		return "Low"
	case "high":
		if zh {
			return "高"
		}
		return "High"
	default:
		if zh {
			return "中"
		}
		return "Med"
	}
}

func chatPermissionModeDisplay(mode protocol.SessionPermissionMode, zh bool) (icon, label, hint string) {
	switch mode {
	case protocol.SessionPermissionModeBypass, protocol.SessionPermissionModeAcceptEdits:
		if zh {
			return "bolt", "自动放行", "自动批准常规命令与文件修改"
		}
		return "bolt", "Auto", "Approve routine commands & edits automatically"
	case protocol.SessionPermissionModePlan:
		if zh {
			return "log", "先给方案", "先输出执行方案，批准后再实施"
		}
		return "log", "Plan", "Propose a plan for approval before editing"
	default:
		if zh {
			return "lock", "询问权限", "执行命令或修改文件前先询问确认"
		}
		return "lock", "Ask", "Ask before running commands or editing files"
	}
}

func hudIssueStatusColor(status protocol.IssueStatus, p components.Palette) style.Color {
	switch status {
	case protocol.IssueStatusInProgress:
		return p.Water
	case protocol.IssueStatusDone:
		return p.Leaf
	case protocol.IssueStatusInReview:
		return p.Wheat
	case protocol.IssueStatusCanceled:
		return p.Berry
	default:
		return p.Faint
	}
}

// FloatingTaskHud renders the polished top-right floating task radar pill / compact card
// matching apps/mac/ui/workspace/chat/FloatingTaskHud.tsx. Renders NOTHING when !summary.HasContent.
func FloatingTaskHud(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	if !opts.HudSummary.HasContent {
		return
	}

	zh := s != nil && s.Locale == protocol.LocaleZh
	expanded := opts.TaskHudOpen || opts.TaskHudPinned
	activeAgents := opts.HudSummary.RunningSubagents + opts.HudSummary.WorkingSwarmMembers
	totalAgents := opts.HudSummary.TotalSubagents + opts.HudSummary.TotalSwarmMembers

	// Anchor tightly at top-right with intrinsic height (never Top(0)..Bottom(0)) so
	// pointer clicks and wheel scroll on the ChatFeed below are never obstructed.
	myui.Column().
		Label("chat-task-hud").
		Style(
			style.Position(style.Absolute),
			style.Top(12),
			style.Right(14),
			style.ZIndex(20),
			style.Align(style.End),
		).
		Children(func() {
			if !expanded {
				// Sleek vertical floating radar pill (FloatingTaskHud.tsx:154-230)
				myui.ButtonBase().
					Label("chat-task-hud-pill").
					Tooltip(locales.ChatTaskRadar()).
					Style(
						style.Direction(style.Vertical),
						style.MinWidth(46),
						style.Align(style.Center),
						style.Gap(6),
						style.Padding(8, 8, 8, 8),
						style.Radius(14),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover), style.BorderColor(p.LineStrong)),
					).
					OnClick(func() {
						st.mu.Lock()
						st.TaskHudOpen = true
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() {
						if opts.HudSummary.PendingCount > 0 {
							myui.Row().
								Label("chat-task-hud-pill-pending").
								Style(style.Align(style.Center), style.Gap(3), style.Padding(2, 6, 2, 6), style.Radius(99), style.Background(p.WarnSoft)).
								Children(func() {
									components.Icon("warn", 11, p.WarnInk)
									myui.Textf("%d", opts.HudSummary.PendingCount).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.FontWeight(600),
										style.TextColor(p.WarnInk),
									)
								})
						}

						if opts.HudSummary.TodoTotal > 0 {
							myui.Column().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
									icon := "partly"
									col := p.Muted
									if opts.HudSummary.TodoFailed {
										icon = "cross"
										col = p.Berry
									} else if opts.HudSummary.TodoDone == opts.HudSummary.TodoTotal {
										icon = "ticked"
										col = p.OkInk
									} else if opts.HudSummary.TodoActive {
										col = p.Accent
									}
									components.Icon(icon, 11, col)
									myui.Textf("%d/%d", opts.HudSummary.TodoDone, opts.HudSummary.TodoTotal).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.FontWeight(600),
										style.TextColor(p.Ink),
									)
								})
								myui.Box().
									Style(style.Width(36), style.Height(3.5), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).
									Children(func() {
										pct := max(4, min(100, opts.HudSummary.TodoPct))
										barCol := p.Accent
										if opts.HudSummary.TodoFailed {
											barCol = p.Berry
										} else if opts.HudSummary.TodoDone == opts.HudSummary.TodoTotal {
											barCol = p.OkInk
										}
										myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(3.5), style.Background(barCol))
									})
							})
						}

						if totalAgents > 0 {
							myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								dotCol := p.Faint
								txtCol := p.Muted
								if activeAgents > 0 {
									dotCol = p.Leaf
									txtCol = p.Ink
								}
								components.StatusDot(5.5, dotCol)
								components.Icon("agents", 11, txtCol)
								lbl := fmt.Sprintf("%d", totalAgents)
								if activeAgents > 0 {
									lbl = fmt.Sprintf("%d/%d", activeAgents, totalAgents)
								}
								myui.Text(lbl).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.FontWeight(500),
									style.TextColor(txtCol),
								)
							})
						}

						if len(opts.HudIssues) > 0 {
							iss := opts.HudIssues[0]
							myui.Row().
								Style(
									style.Align(style.Center),
									style.Gap(3),
									style.Padding(1, 5, 1, 5),
									style.Radius(5),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									components.StatusDot(5, hudIssueStatusColor(iss.Status, p))
									myui.Textf("#%d", iss.Number).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
								})
						}

						if len(opts.EditedFiles) > 0 && opts.HudSummary.TodoTotal == 0 && totalAgents == 0 && len(opts.HudIssues) == 0 {
							myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								components.Icon("diff", 11, p.Muted)
								myui.Textf("%d", len(opts.EditedFiles)).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.FontWeight(500),
									style.TextColor(p.Muted),
								)
							})
						}
					})
				return
			}

			// Expanded elevated compact floating radar card (w=272 r=12 border-line bg-elevated shadow)
			myui.Column().
				Label("chat-task-hud-card").
				Style(
					style.Width(272),
					style.MaxHeight(416),
					style.Radius(12),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.LineStrong),
					style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// Card Header with status icon, title, Pin & Collapse buttons
					headerIcon := "partly"
					headerIconCol := p.Muted
					if opts.HudSummary.TodoFailed {
						headerIcon = "cross"
						headerIconCol = p.Berry
					} else if opts.HudSummary.TodoTotal > 0 && opts.HudSummary.TodoDone == opts.HudSummary.TodoTotal {
						headerIcon = "ticked"
						headerIconCol = p.OkInk
					} else if opts.HudSummary.HasActiveWork && opts.Working {
						headerIconCol = p.Accent
					}

					myui.Row().
						Style(
							style.Height(36),
							style.NoShrink(true),
							style.PaddingX(10),
							style.Gap(6),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Background(p.Side),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
								components.Icon(headerIcon, 12, headerIconCol)
								title := locales.ChatTaskRadar()
								if opts.HudSummary.TodoTotal > 0 {
									title = fmt.Sprintf("%s %d/%d", locales.ChatTasks(), opts.HudSummary.TodoDone, opts.HudSummary.TodoTotal)
								}
								myui.Text(title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(600),
									style.TextColor(p.Ink),
									style.NoWrap(true),
								)
							})
							myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
								components.IconToggleButton("pin", 11.5, locales.ChatPinHud(), opts.TaskHudPinned, p).
									Label("chat-task-hud-pin").
									OnClick(func() {
										st.mu.Lock()
										st.TaskHudPinned = !st.TaskHudPinned
										if st.TaskHudPinned {
											st.TaskHudOpen = true
										}
										st.mu.Unlock()
										st.bump(s)
									})
								components.CompactIconButton("close", locales.ChatCollapse(), components.CompactToneDefault, p).
									Label("chat-task-hud-collapse").
									OnClick(func() {
										st.mu.Lock()
										st.TaskHudOpen = false
										st.TaskHudPinned = false
										st.mu.Unlock()
										st.bump(s)
									})
							})
						})

					// Pending approvals / questions amber alert banner (FloatingTaskHud.tsx:266-278)
					if opts.HudSummary.PendingCount > 0 {
						pendingLabel := fmt.Sprintf("%d pending approval", opts.HudSummary.PendingCount)
						if zh {
							pendingLabel = fmt.Sprintf("%d 项待你确认", opts.HudSummary.PendingCount)
						}
						myui.ButtonBase().
							Label("chat-task-hud-pending").
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.NoShrink(true),
								style.Padding(6, 10, 6, 10),
								style.Gap(6),
								style.Align(style.Center),
								style.Background(p.WarnSoft),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.jumpChatFeedToLatest()
							}).
							Children(func() {
								components.Icon("warn", 12, p.WarnInk)
								myui.Text(pendingLabel).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(500),
									style.TextColor(p.WarnInk),
									style.NoWrap(true),
								)
								components.Icon("moveDown", 10, p.WarnInk)
							})
					}

					// Scrollable Card Body with inset Papertrails sections
					components.ScrollContainer(p, func() {
						myui.Column().Style(style.Padding(10), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
							// 1. Related / Bound Issues
							if len(opts.HudIssues) > 0 {
								lbl := "Related Issues"
								if zh {
									lbl = "关联事项"
								}
								myui.Column().Label("chat-task-hud-issues").Style(style.Gap(4)).Children(func() {
									renderHudSectionHeader(p, lbl, len(opts.HudIssues))
									myui.Column().
										Style(
											style.Padding(4),
											style.Gap(2),
											style.Radius(8),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											for _, iss := range opts.HudIssues[:min(3, len(opts.HudIssues))] {
												myui.Row().
													Style(style.Align(style.Center), style.Gap(6), style.Padding(3, 6, 3, 6), style.Radius(5)).
													Children(func() {
														components.StatusDot(5.5, hudIssueStatusColor(iss.Status, p))
														myui.Textf("#%d", iss.Number).Style(
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(10.5),
															style.FontWeight(600),
															style.TextColor(p.Ink),
															style.NoWrap(true),
														)
														myui.Text(projectsTruncateRunes(iss.Title, 26)).Style(
															style.Grow(1),
															style.MinWidth(0),
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(11),
															style.TextColor(p.Muted),
															style.NoWrap(true),
														)
													})
											}
										})
								})
							}

							// 2. Todo Checklist Steps
							if opts.Todos != nil && len(opts.Todos.Steps) > 0 {
								lbl := "Steps"
								if zh {
									lbl = "执行步骤"
								}
								myui.Column().Style(style.Gap(4)).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
										myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.Muted))
										myui.Textf("%d/%d", opts.HudSummary.TodoDone, opts.HudSummary.TodoTotal).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
										)
									})
									myui.Box().
										Style(style.Width(style.Percent(100)), style.Height(3), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).
										Children(func() {
											pct := max(4, min(100, opts.HudSummary.TodoPct))
											myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(3), style.Background(p.Accent))
										})
									myui.Column().
										Style(
											style.Padding(6, 8, 6, 8),
											style.Gap(5),
											style.Radius(8),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											for idx, step := range opts.Todos.Steps {
												icon := "choose"
												col := p.Faint
												txtCol := p.Ink
												switch step.Status {
												case "done", "completed":
													icon = "ticked"
													col = p.OkInk
													txtCol = p.Muted
												case "in_progress":
													icon = "partly"
													col = p.Water
													txtCol = p.Ink
												case "failed":
													icon = "cross"
													col = p.Berry
													txtCol = p.Berry
												}
												myui.Row().
													Label(fmt.Sprintf("chat-hud-step-%d", idx)).
													Style(style.Align(style.Start), style.Gap(6)).
													Children(func() {
														myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() {
															components.Icon(icon, 11, col)
														})
														myui.Text(step.Title).Style(
															style.Grow(1),
															style.MinWidth(0),
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(11.5),
															style.LineHeight(1.35),
															style.TextColor(txtCol),
														)
													})
											}
										})
								})
							}

							// 3. Subagents
							if len(opts.Subagents) > 0 {
								lbl := "Subagents"
								if zh {
									lbl = "子代理"
								}
								myui.Column().Style(style.Gap(4)).Children(func() {
									renderHudSectionHeader(p, lbl, len(opts.Subagents))
									myui.Column().
										Style(
											style.Padding(5, 8, 5, 8),
											style.Gap(4),
											style.Radius(8),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											for _, sub := range opts.Subagents {
												dot := p.Faint
												if sub.Status == "running" {
													dot = p.Leaf
												} else if sub.Status == "failed" {
													dot = p.Berry
												}
												myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
													components.StatusDot(5.5, dot)
													myui.Text(projectsTruncateRunes(sub.Title, 28)).Style(
														style.Grow(1),
														style.MinWidth(0),
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11),
														style.TextColor(p.Ink),
														style.NoWrap(true),
													)
												})
											}
										})
								})
							}

							// 4. Changed Files (clickable to open adjacent file/diff)
							if len(opts.EditedFiles) > 0 {
								lbl := "Changed Files"
								if zh {
									lbl = "修改文件"
								}
								visibleFiles := opts.EditedFiles[:min(5, len(opts.EditedFiles))]
								hiddenCount := len(opts.EditedFiles) - len(visibleFiles)
								myui.Column().Label("chat-task-hud-files").Style(style.Gap(4)).Children(func() {
									renderHudSectionHeader(p, lbl, len(opts.EditedFiles))
									myui.Column().
										Style(
											style.Padding(4),
											style.Gap(2),
											style.Radius(8),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
										).
										Children(func() {
											for _, ef := range visibleFiles {
												fileItem := ef
												base := filepath.Base(fileItem.Path)
												iconName := "file"
												if fileItem.Added > 0 || fileItem.Removed > 0 {
													iconName = "diff"
												}
												myui.ButtonBase().
													Label("chat-task-hud-file-"+base).
													Tooltip(fileItem.Path).
													Style(
														style.Direction(style.Horizontal),
														style.Width(style.Percent(100)),
														style.Height(24),
														style.PaddingX(6),
														style.Gap(5),
														style.Align(style.Center),
														style.Radius(5),
														style.Cursor(style.CursorPointer),
														style.Hover(style.Background(p.Hover)),
													).
													OnClick(func() {
														if opts.Repo != nil {
															st.openFileInPrimarySource(s, opts.Repo, fileItem.Path)
														}
													}).
													Children(func() {
														components.Icon(iconName, 11, p.Muted)
														myui.Text(projectsTruncateRunes(base, 22)).Style(
															style.Grow(1),
															style.MinWidth(0),
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(10.5),
															style.TextColor(p.Ink),
															style.NoWrap(true),
														)
														if fileItem.Added > 0 || fileItem.Removed > 0 {
															myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
																if fileItem.Added > 0 {
																	myui.Textf("+%d", fileItem.Added).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(500), style.TextColor(p.OkInk))
																}
																if fileItem.Removed > 0 {
																	myui.Textf("−%d", fileItem.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(500), style.TextColor(p.Berry))
																}
															})
														}
													})
											}
											if hiddenCount > 0 {
												moreLbl := fmt.Sprintf("+%d more", hiddenCount)
												if zh {
													moreLbl = fmt.Sprintf("另有 %d 个文件", hiddenCount)
												}
												myui.Text(moreLbl).Style(
													style.Padding(2, 6, 2, 6),
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(10),
													style.TextColor(p.Faint),
												)
											}
										})
								})
							}
						})
					}).Style(style.MaxHeight(296), style.MinHeight(0))

					// Compact Context Footer with slim bar & optional /compact quick button
					if opts.Telemetry.ContextUsed > 0 {
						ctxPct := min(100, max(0, opts.Telemetry.ContextPct))
						barCol := p.Accent
						if ctxPct >= 90 {
							barCol = p.Berry
						} else if ctxPct >= 75 {
							barCol = p.Wheat
						}
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.NoShrink(true),
								style.Padding(7, 10, 7, 10),
								style.Gap(8),
								style.Align(style.Center),
								style.Background(p.Side),
								style.BorderWidth(1, 0, 0, 0),
								style.BorderColor(p.Line),
							).
							Children(func() {
								myui.Box().
									Style(style.Grow(1), style.MinWidth(40), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).
									Children(func() {
										myui.Box().Style(style.Width(style.Percent(float32(max(2, ctxPct)))), style.Height(4), style.Background(barCol))
									})
								myui.Textf("%d%% · %s", ctxPct, FormatChatTokens(opts.Telemetry.ContextUsed)).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.TextColor(p.Muted),
									style.NoWrap(true),
								)
								if ctxPct >= 75 && opts.SessionID != "" {
									myui.ButtonBase().
										Label("chat-task-hud-compact").
										Style(
											style.Padding(2, 6, 2, 6),
											style.Radius(4),
											style.Background(p.Hover),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Selected)),
										).
										OnClick(func() {
											st.compactSessionRPC(s, opts.SessionID)
										}).
										Children(func() {
											myui.Text(locales.ChatCompactCompact()).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(10),
												style.FontWeight(500),
												style.TextColor(p.Accent),
												style.NoWrap(true),
											)
										})
								}
							})
					}
				})
		})
}

func renderHudSectionHeader(p components.Palette, title string, count int) {
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(10.5),
			style.FontWeight(600),
			style.TextColor(p.Muted),
		)
		myui.Textf("%d", count).Style(
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(10.5),
			style.TextColor(p.Faint),
		)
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
			style.Padding(6),
			style.Gap(2),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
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
	ranked := PrioritizeMentionFiles(treeFiles, opts.OpenFileTabs, gitFiles)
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
			style.Padding(6),
			style.Gap(2),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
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
			style.Padding(6),
			style.Gap(2),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).
		Children(func() {
			for idx, item := range items {
				cur := item
				icon := "issues"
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

// AttachmentThumbs renders the optional top bar inside chat-composer-card (ChatComposer.tsx:480-562)
// holding extracted draft parts (/skill, @file, #issue, [[note]]) and attached files/image thumbnails.
func AttachmentThumbs(p components.Palette, s *shell.Shell, st *projectsViewState, ids, names []string, draft string) {
	parts := ExtractDraftParts(draft)
	if len(names) == 0 && len(parts) == 0 {
		return
	}
	myui.Row().
		Label("chat-composer-attachments").
		Style(
			style.NoShrink(true),
			style.Wrap(true),
			style.Width(style.Percent(100)),
			style.Padding(6, 10, 6, 10),
			style.Gap(6),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, part := range parts {
				cur := part
				renderInlinePartChip(p, cur, func() {
					st.ChatDraft.Set(RemoveDraftPart(st.ChatDraft.Get(), cur.Token))
					st.bump(s)
				})
			}
			for idx, name := range names {
				i := idx
				attID := ""
				if idx < len(ids) {
					attID = ids[idx]
				}
				if cached := st.cachedAttachmentImage(attID); cached != nil && cached.Source != nil {
					imgSrc := cached.Source
					myui.Box().
						Label(fmt.Sprintf("chat-att-thumb-%d", i)).
						Tooltip(name).
						Style(
							style.Position(style.Relative),
							style.Width(48),
							style.Height(48),
							style.Radius(8),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Overflow(style.Clip),
							style.NoShrink(true),
						).
						Children(func() {
							myui.Image(func() myui.ImageSource { return imgSrc }).
								Fit(myui.Cover).
								Style(style.Width(48), style.Height(48))
							myui.Box().
								Style(
									style.Position(style.Absolute),
									style.Top(2),
									style.Right(2),
									style.ZIndex(5),
								).
								Children(func() {
									myui.ButtonBase().
										Label(fmt.Sprintf("chat-remove-att-%d", i)).
										Style(
											style.Width(16),
											style.Height(16),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(8),
											style.Background(p.Elevated.Alpha(0.9)),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											st.removePendingAttachment(s, i)
										}).
										Children(func() {
											components.Icon("close", 9, p.Ink)
										})
								})
						})
					continue
				}
				myui.Row().
					Style(
						style.Height(24),
						style.Padding(0, 6, 0, 8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(6),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						components.Icon("file", 12, p.Muted)
						myui.Text(name).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Ink),
						)
						myui.ButtonBase().
							Label(fmt.Sprintf("chat-remove-att-%d", i)).
							Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								st.removePendingAttachment(s, i)
							}).
							Children(func() {
								components.Icon("close", 10, p.Muted)
							})
					})
			}
		})
}

// BranchChip renders the compact git branch & +added/-removed badge in chat-composer-footer.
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
			style.PaddingX(4),
			style.Gap(5),
			style.Align(style.Center),
			style.NoShrink(true),
		).
		Children(func() {
			components.Icon("branch", 11.5, p.Faint)
			myui.Text(projectsTruncateRunes(repo.Branch, 22)).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
			if added > 0 {
				myui.Textf("+%d", added).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(10.5),
					style.TextColor(p.OkInk),
					style.NoWrap(true),
				)
			}
			if removed > 0 {
				myui.Textf("−%d", removed).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(10.5),
					style.TextColor(p.Berry),
					style.NoWrap(true),
				)
			}
		})
}

// TelemetryPopover renders the context-window usage & cost breakdown drawer with one-click /compact.
func TelemetryPopover(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	if !opts.TelemetryOpen {
		return
	}
	tel := opts.Telemetry
	fillCol := p.Accent
	if tel.ContextPct >= 90 {
		fillCol = p.Berry
	} else if tel.ContextPct >= 75 {
		fillCol = p.Wheat
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
		myui.Column().
			Label("chat-telemetry-drawer").
			Style(
				style.Width(320),
				style.NoShrink(true),
				style.Padding(10, 12, 10, 12),
				style.Gap(8),
				style.Radius(12),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
			).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(locales.ChatContextWindow()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Muted),
					)
					myui.Textf("%d%% · %s / %s", tel.ContextPct, FormatChatTokens(tel.ContextUsed), FormatChatTokens(tel.ContextWindow)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
				})

				myui.Box().
					Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).
					Children(func() {
						pct := max(2, min(100, tel.ContextPct))
						myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(4), style.Radius(2), style.Background(fillCol))
					})

				myui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
					renderTelemetryMetric(p, locales.ChatInput(), FormatChatTokens(tel.UncachedInput))
					renderTelemetryMetric(p, locales.ChatCached(), FormatChatTokens(tel.CachedRead))
					renderTelemetryMetric(p, locales.ChatOutput(), FormatChatTokens(tel.Output))
					if tel.Reasoning > 0 {
						renderTelemetryMetric(p, locales.ChatReasoning(), FormatChatTokens(tel.Reasoning))
					}
					if tel.TotalCostMicro > 0 {
						renderTelemetryMetric(p, locales.ChatCost(), FormatChatUSD(tel.TotalCostMicro))
					}
					if d := FormatChatDuration(opts.LastTurnMs); d != "" {
						renderTelemetryMetric(p, locales.ChatTurn(), d)
					}
				})

				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 0, 0)).Children(func() {
					myui.Textf("%d %s", tel.Turns, locales.ChatTurns()).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(10.5),
						style.TextColor(p.Faint),
					)
					components.ActionButtonWithIcon("collapse", locales.ChatCompactCompact(), components.ButtonSecondary, p).
						Label("chat-telemetry-compact").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							st.compactSessionRPC(s, opts.SessionID)
						})
				})
			})
	})
}

func renderTelemetryMetric(p components.Palette, label, val string) {
	myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
		myui.Text(label).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
		myui.Text(val).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
	})
}

// renderChatModelPopover renders the exact 2-column chat-model-popover from ChatComposer.tsx:681-851:
// 176px Agent/Runtime column on the left + 224px Model column on the right with search,
// Direct (`模型`) & Orchestrator (`主控`) groups, and bottom `思考强度` segmented pills.
// Keeps the search TextInput outside the ModelSearch Dynamic so typing never drops focus.
func renderChatModelPopover(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	if !opts.ModelMenuOpen {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh

	type agentRow struct {
		ID      string
		Name    string
		Runtime string
	}
	var agentRows []agentRow
	if len(opts.Runtimes) > 0 {
		for _, rt := range opts.Runtimes {
			name := strings.TrimSpace(rt.Preset.Label)
			if name == "" {
				name = rt.Id
			}
			if IsAntigravityRuntime(rt.Id) {
				name = "Antigravity (agy)"
			}
			agentRows = append(agentRows, agentRow{ID: rt.Id, Name: name, Runtime: rt.Id})
		}
	} else if len(opts.Agents) > 0 {
		for _, a := range opts.Agents {
			name := strings.TrimSpace(a.Name)
			if name == "" {
				name = a.Id
			}
			agentRows = append(agentRows, agentRow{ID: a.Id, Name: name, Runtime: a.Runtime})
		}
	} else {
		agentRows = []agentRow{
			{ID: "antigravity", Name: "Antigravity (agy)", Runtime: "antigravity"},
			{ID: "claude", Name: "Claude Code", Runtime: "claude"},
			{ID: "codex", Name: "Codex", Runtime: "codex"},
			{ID: "opencode", Name: "OpenCode", Runtime: "opencode"},
		}
	}

	modelOptions, effortLevels := runtimeModelsFor(opts.Runtimes, opts.ActiveRuntime)

	myui.Row().
		Label("chat-model-popover").
		Style(
			style.Width(402),
			style.NoShrink(true),
			style.Align(style.Start),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Left 176px Agent/Runtime column (ChatComposer.tsx:683)
			if len(agentRows) > 0 {
				myui.Column().
					Style(
						style.Width(176),
						style.NoShrink(true),
						style.Padding(6),
						style.Gap(2),
						style.BorderWidth(0, 1, 0, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(2, 6, 4, 6)).Children(func() {
							myui.Text(locales.ChatAgent()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							components.CompactIconButton("refresh", locales.ChatRefreshRuntimes(), components.CompactToneDefault, p).
								Label("projects-refresh-runtimes").
								OnClick(func() {
									st.refreshRuntimesRPC(s)
								})
						})
						for _, ag := range agentRows {
							cur := ag
							active := (opts.ActiveAgentID != "" && opts.ActiveAgentID == cur.ID) ||
								(opts.ActiveAgentID == "" && strings.EqualFold(opts.ActiveRuntime, cur.Runtime))
							bg := style.Transparent
							if active {
								bg = p.Selected
							}
							myui.ButtonBase().
								Label("chat-agent-option-"+cur.ID).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Padding(6, 8, 6, 8),
									style.Gap(7),
									style.Align(style.Center),
									style.Justify(style.SpaceBetween),
									style.Radius(6),
									style.Background(bg),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.selectChatAgent(s, cur.ID, cur.Runtime)
								}).
								Children(func() {
									components.EngineLogo(cur.Runtime, 15, p)
									myui.Text(cur.Name).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
									if active {
										components.Icon("check", 12, p.Accent)
									}
								})
						}
					})
			}

			// Right 224px Model column + persistent search + reactive filtered list + Thought Level pills
			myui.Column().
				Style(style.Width(224), style.NoShrink(true), style.Padding(6), style.Gap(4)).
				Children(func() {
					// Persistent model search box (outside ModelSearch Dynamic so focus is preserved while typing)
					myui.Row().
						Style(
							style.Height(26),
							style.PaddingX(8),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							components.Icon("search", 12, p.Faint)
							inp := myui.TextInputBase(st.ModelSearch)
							inp.Placeholder(locales.ChatSearchModels())
							inp.Label("chat-model-search").Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Height(22),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
								style.Background(style.Transparent),
							)
						})

					// Only the filtered model rows react to st.ModelSearch
					myui.Dynamic(func() {
						q := strings.ToLower(strings.TrimSpace(st.ModelSearch.Get()))
						var directModels, orchModels []chatModelOption
						for _, m := range modelOptions {
							if q != "" && !strings.Contains(strings.ToLower(m.Label+" "+m.ID), q) {
								continue
							}
							if m.Orchestrator {
								orchModels = append(orchModels, m)
							} else {
								directModels = append(directModels, m)
							}
						}

						if len(directModels) > 0 {
							myui.Text(locales.CommonModel()).Style(
								style.Padding(2, 6, 2, 6),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							for _, m := range directModels {
								cur := m
								active := opts.ActiveModel == cur.ID
								bg := style.Transparent
								if active {
									bg = p.Selected
								}
								myui.ButtonBase().
									Label("chat-model-option-"+cur.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Padding(6, 8, 6, 8),
										style.Gap(6),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Radius(6),
										style.Background(bg),
										style.Cursor(style.CursorPointer),
										style.Hover(style.Background(p.Hover)),
									).
									OnClick(func() {
										st.selectChatModelRPC(s, opts.SessionID, cur.ID)
									}).
									Children(func() {
										myui.Text(cur.Label).Style(
											style.Grow(1),
											style.MinWidth(0),
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.TextColor(p.Ink),
											style.NoWrap(true),
										)
										if active {
											components.Icon("check", 12, p.Accent)
										}
									})
							}
						}

						if len(orchModels) > 0 {
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line), style.Margin(2, 0, 2, 0))
							myui.Text(locales.ChatOrchestrator()).Style(
								style.Padding(2, 6, 2, 6),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							for _, m := range orchModels {
								cur := m
								active := opts.ActiveModel == cur.ID
								bg := style.Transparent
								if active {
									bg = p.Selected
								}
								myui.ButtonBase().
									Label("chat-model-option-"+cur.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Padding(6, 8, 6, 8),
										style.Gap(6),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Radius(6),
										style.Background(bg),
										style.Cursor(style.CursorPointer),
										style.Hover(style.Background(p.Hover)),
									).
									OnClick(func() {
										st.selectChatModelRPC(s, opts.SessionID, cur.ID)
									}).
									Children(func() {
										myui.Text(cur.Label).Style(
											style.Grow(1),
											style.MinWidth(0),
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.TextColor(p.Ink),
											style.NoWrap(true),
										)
										if active {
											components.Icon("check", 12, p.Accent)
										}
									})
							}
						}
					})

					// Bottom 思考强度 segmented pills (ChatComposer.tsx:823-848)
					myui.Column().
						Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line), style.Padding(6, 0, 2, 0), style.Gap(4)).
						Children(func() {
							myui.Text(locales.ChatThoughtLevel()).Style(
								style.Padding(0, 6, 0, 6),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.Faint),
							)
							myui.Row().Style(style.Gap(4), style.PaddingX(4)).Children(func() {
								for _, lvl := range effortLevels {
									cur := lvl
									active := opts.ActiveEffort == cur || (opts.ActiveEffort == "" && cur == "medium")
									bg := p.Side
									fg := p.Muted
									if active {
										bg = p.Selected
										fg = p.Ink
									}
									myui.ButtonBase().
										Label("chat-thought-level-"+cur).
										Style(
											style.Grow(1),
											style.Padding(4, 8, 4, 8),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(6),
											style.Background(bg),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											st.selectChatEffortRPC(s, opts.SessionID, cur)
										}).
										Children(func() {
											myui.Text(chatThoughtDisplayLabel(cur, zh)).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11),
												style.FontWeight(500),
												style.TextColor(fg),
											)
										})
								}
							})
						})
				})
		})
}

// renderChatPermissionMenu renders the exact 3-item Permission Mode menu from ChatComposer.tsx:876-894.
func renderChatPermissionMenu(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	if !opts.ModeMenuOpen {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	modes := []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModeBypass,
		protocol.SessionPermissionModePlan,
	}

	myui.Column().
		Label("chat-permission-menu").
		Style(
			style.Width(260),
			style.NoShrink(true),
			style.Padding(6),
			style.Gap(2),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
		).
		Children(func() {
			for _, m := range modes {
				cur := m
				icon, label, hint := chatPermissionModeDisplay(cur, zh)
				active := opts.PermissionMode == cur || (cur == protocol.SessionPermissionModeBypass && opts.PermissionMode == protocol.SessionPermissionModeAcceptEdits)
				bg := style.Transparent
				if active {
					bg = p.Selected
				}
				myui.ButtonBase().
					Label("chat-permission-mode-"+string(cur)).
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
					).
					OnClick(func() {
						st.selectPermissionModeRPC(s, opts.SessionID, cur)
					}).
					Children(func() {
						components.Icon(icon, 12.5, p.Muted)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(label).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							myui.Text(hint).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Muted))
						})
						if active {
							components.Icon("check", 12, p.Accent)
						}
					})
			}
		})
}

// ChatComposer renders the exact 1:1 unified rounded-xl composer card + footer row from
// apps/mac/ui/workspace/chat/ChatComposer.tsx:443-976.
// The TextAreaBase input stays mounted across draft keystrokes and background s.Bump()
// refreshes so typing, caret position, undo history, and IME composition are never disrupted.
func ChatComposer(p components.Palette, s *shell.Shell, st *projectsViewState) {
	readOpts := func() ChatComposerOptions {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		if st.rev != nil {
			_ = st.rev.Get()
		}
		return st.snapshotComposerOptions(s)
	}

	myui.Column().
		Label("chat-composer").
		Style(
			style.NoShrink(true),
			style.Width(style.Percent(100)),
			style.Padding(8, 12, 10, 12),
			style.Gap(6),
			style.Background(p.Page),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Contextual autocomplete popovers reacting to draft + session options
			myui.Dynamic(func() {
				opts := readOpts()
				draft := st.ChatDraft.Get()
				if sq, ok := SlashQuery(draft); ok {
					SlashMenu(p, s, st, opts, sq)
				} else if mq, ok := MentionQuery(draft); ok {
					MentionMenu(p, s, st, opts, mq)
				} else if hq, ok := HashQuery(draft); ok {
					HashRefMenu(p, s, st, opts, hq)
				}
			})

			// Modal popovers reacting only to session/menu state (NOT draft keystrokes)
			myui.Dynamic(func() {
				opts := readOpts()
				renderChatModelPopover(p, s, st, opts)
				renderChatPermissionMenu(p, s, st, opts)
				TelemetryPopover(p, s, st, opts)
			})

			// ONE unified rounded-xl border bg-page card (ChatComposer.tsx:469-954)
			myui.Column().
				Label("chat-composer-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(12),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(func() style.Color {
						if st.ComposerFocusedSig != nil && st.ComposerFocusedSig.Get() {
							return p.Focus
						}
						return p.Line
					}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// Optional top parts/attachments strip
					myui.Dynamic(func() {
						opts := readOpts()
						draft := st.ChatDraft.Get()
						AttachmentThumbs(p, s, st, opts.PendingAttachIDs, opts.PendingAttachName, draft)
					})

					// Persistent borderless multi-line TextArea directly on bg-page (min-h=48, grows to 6 lines)
					inp := myui.TextAreaBase(st.ChatDraft)
					inp.Lines(1, 6)
					inp.OnPaste(func(pastedText string) bool {
						imgs := platform.ClipboardReadPastedImages(pastedText)
						if len(imgs) == 0 {
							return false
						}
						for _, img := range imgs {
							st.attachBytesRPC(s, img.Name, img.Mime, img.Data)
						}
						return true
					})
					inp.Placeholder(func() string {
						opts := readOpts()
						if opts.Working {
							return locales.ChatSteerTheCurrentRun()
						}
						rtName := RuntimeDisplayName(opts.Runtimes, opts.ActiveRuntime)
						return fmt.Sprintf(locales.ChatMessageSForCommands(), rtName)
					})
					inp.OnFocus(func(in bool) {
						st.mu.Lock()
						st.ComposerFocused = in
						st.mu.Unlock()
						if st.ComposerFocusedSig != nil {
							st.ComposerFocusedSig.Set(in)
						}
					})
					inp.OnSubmit(func() {
						if inp.Composing() {
							return
						}
						repo, sid := st.activeSessionTarget()
						st.submitChatComposer(s, repo, sid)
					})
					inp.OnTextKey(func(ev myui.TextKey) bool {
						if ev.Key == myui.KeyEnter && ev.Mods == 0 {
							repo, sid := st.activeSessionTarget()
							st.submitChatComposer(s, repo, sid)
							return true
						}
						if ev.Key == myui.KeyEscape {
							st.mu.Lock()
							closed := st.ModelMenuOpen || st.ModeMenuOpen || st.TelemetryOpen
							st.ModelMenuOpen = false
							st.ModeMenuOpen = false
							st.TelemetryOpen = false
							st.mu.Unlock()
							if closed {
								st.bump(s)
								return true
							}
						}
						return false
					})
					inp.Label("chat-composer-input").Style(
						style.Width(style.Percent(100)),
						style.MinHeight(48),
						style.Padding(10, 12, 4, 12),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(14),
						style.LineHeight(1.45),
						style.TextColor(p.Ink),
						style.Background(style.Transparent),
						style.BorderWidth(0),
					)

					// Bottom 36px toolbar INSIDE the unified card (ChatComposer.tsx:604-953)
					myui.Row().
						Style(
							style.Height(36),
							style.Width(style.Percent(100)),
							style.Padding(0, 8, 6, 8),
							style.Gap(4),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
						).
						Children(func() {
							// Left: attach (28x28) + Model/Thought trigger + Permission Mode trigger
							myui.Dynamic(func() {
								opts := readOpts()
								zh := s != nil && s.Locale == protocol.LocaleZh
								rtName := RuntimeDisplayName(opts.Runtimes, opts.ActiveRuntime)
								modeIcon, modeLabel, _ := chatPermissionModeDisplay(opts.PermissionMode, zh)
								modelTriggerLabel := chatModelDisplayLabel(opts.Runtimes, opts.ActiveModel, rtName)
								thoughtLabel := chatThoughtDisplayLabel(opts.ActiveEffort, zh)

								myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
									myui.ButtonBase().
										Label("chat-attach-file").
										Style(
											style.Width(28),
											style.Height(28),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(6),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
											style.NoShrink(true),
										).
										OnClick(func() {
											st.attachCurrentFileRPC(s, opts.Repo)
										}).
										Children(func() {
											components.Icon("attach", 15, p.Muted)
										})

									// Model + Thought-Level Popover Trigger (chat-model-select)
									modelBg := style.Transparent
									if opts.ModelMenuOpen {
										modelBg = p.Selected
									}
									myui.ButtonBase().
										Label("chat-model-select").
										Style(
											style.Direction(style.Horizontal),
											style.Height(28),
											style.PaddingX(8),
											style.Gap(6),
											style.Align(style.Center),
											style.Radius(6),
											style.Background(modelBg),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											st.mu.Lock()
											opening := !st.ModelMenuOpen
											st.ModelMenuOpen = opening
											st.ModeMenuOpen = false
											st.TelemetryOpen = false
											needRefresh := opening && !st.RuntimesProbed
											st.mu.Unlock()
											if needRefresh {
												st.scheduleRuntimesSync(s, true)
											}
											st.bump(s)
										}).
										Children(func() {
											myui.Text(projectsTruncateRunes(modelTriggerLabel, 24)).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Muted),
												style.NoWrap(true),
											)
											myui.Row().
												Label("chat-thought-level").
												Style(
													style.Align(style.Center),
													style.Gap(2),
													style.Padding(2, 4, 2, 4),
													style.Radius(4),
													style.Background(p.Hover),
												).
												Children(func() {
													components.Icon("idea", 10, p.Faint)
													myui.Text(thoughtLabel).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11),
														style.FontWeight(500),
														style.TextColor(p.Muted),
														style.NoWrap(true),
													)
												})
											components.Icon("expand", 9, p.Faint)
										})

									// Permission Mode Trigger (chat-permission-mode)
									modeBg := style.Transparent
									if opts.ModeMenuOpen {
										modeBg = p.Selected
									}
									myui.ButtonBase().
										Label("chat-permission-mode").
										Style(
											style.Direction(style.Horizontal),
											style.Height(28),
											style.PaddingX(8),
											style.Gap(4),
											style.Align(style.Center),
											style.Radius(6),
											style.Background(modeBg),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
											style.NoShrink(true),
										).
										OnClick(func() {
											st.mu.Lock()
											st.ModeMenuOpen = !st.ModeMenuOpen
											st.ModelMenuOpen = false
											st.TelemetryOpen = false
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											components.Icon(modeIcon, 12, p.Faint)
											myui.Text(modeLabel).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Muted),
												style.NoWrap(true),
											)
											components.Icon("expand", 9, p.Faint)
										})
								})
							})

							// Right (inside card): optional Swarm pill + Microphone ("record") + 28x28 icon-only Send/Stop
							myui.Dynamic(func() {
								opts := readOpts()
								draft := st.ChatDraft.Get()
								canSend := strings.TrimSpace(draft) != "" || len(opts.PendingAttachIDs) > 0
								showStop := opts.Working && !canSend && opts.SessionID != ""

								myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
									if opts.Swarm != nil {
										swBg := p.Side
										if opts.SwarmOpen {
											swBg = p.Selected
										}
										dotCol := p.Faint
										if opts.Swarm.WorkingCount > 0 {
											dotCol = p.Leaf
										}
										myui.ButtonBase().
											Label("chat-swarm-pill").
											Style(
												style.Direction(style.Horizontal),
												style.Height(24),
												style.PaddingX(6),
												style.Gap(4),
												style.Align(style.Center),
												style.Radius(6),
												style.Background(swBg),
												style.BorderWidth(1),
												style.BorderColor(p.Line),
												style.Cursor(style.CursorPointer),
												style.Hover(style.Background(p.Hover)),
											).
											OnClick(func() {
												st.mu.Lock()
												st.SwarmOpen = !st.SwarmOpen
												st.mu.Unlock()
												st.bump(s)
											}).
											Children(func() {
												components.StatusDot(6, dotCol)
												myui.Textf("%d/%d", opts.Swarm.WorkingCount, max(opts.Swarm.ActiveCount, int64(len(opts.Swarm.Members)))).Style(
													style.Font(components.DefaultTypography.Mono),
													style.FontSize(10.5),
													style.FontWeight(500),
													style.TextColor(p.Ink),
													style.NoWrap(true),
												)
											})
									}

									// 28x28 REAL Microphone ("record") dictate button
									micBg := style.Transparent
									micCol := p.Muted
									if opts.VoiceRecording {
										micBg = p.BadSoft
										micCol = p.Berry
									}
									myui.ButtonBase().
										Label("chat-voice-dictate").
										Style(
											style.Width(28),
											style.Height(28),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(6),
											style.Background(micBg),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											st.toggleVoiceDictate(s)
										}).
										Children(func() {
											components.Icon("record", 14.5, micCol)
										})

									// 28x28 icon-only Send button morphing into 28x28 berry Stop button (ChatComposer.tsx:921-951)
									if showStop {
										myui.ButtonBase().
											Label("chat-stop").
											Style(
												style.Width(28),
												style.Height(28),
												style.Align(style.Center),
												style.Justify(style.Center),
												style.Radius(6),
												style.Background(p.Berry),
												style.BorderWidth(1),
												style.BorderColor(p.Berry),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												st.stopSessionRPC(s, opts.SessionID)
											}).
											Children(func() {
												components.Icon("stop", 12, p.Page)
											})
									} else {
										sendBg := p.Hover
										sendBorder := style.Transparent
										sendIconCol := p.Faint
										if canSend {
											sendBg = p.Accent
											sendBorder = p.Accent
											sendIconCol = p.Page
										}
										myui.ButtonBase().
											Label("chat-send").
											Style(
												style.Width(28),
												style.Height(28),
												style.Align(style.Center),
												style.Justify(style.Center),
												style.Radius(6),
												style.Background(sendBg),
												style.BorderWidth(1),
												style.BorderColor(sendBorder),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												st.submitChatComposer(s, opts.Repo, opts.SessionID)
											}).
											Children(func() {
												components.Icon("send", 14, sendIconCol)
											})
									}
								})
							})
						})
				})

			// Footer row BELOW the card (ChatComposer.tsx:956-974): ONLY BranchChip on left | shortcut hints + Telemetry ring on right
			myui.Dynamic(func() {
				opts := readOpts()
				myui.Row().
					Label("chat-composer-footer").
					Style(
						style.Width(style.Percent(100)),
						style.PaddingX(4),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
					).
					Children(func() {
						myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center)).Children(func() {
							BranchChip(p, opts.Repo)
						})

						myui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
							if !opts.Working {
								myui.Text(locales.ChatEnterToSendShift()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Faint),
									style.NoWrap(true),
								)
							}

							// Telemetry circular ring trigger (28x28 rounded-full)
							pct := opts.Telemetry.ContextPct
							ringBg := style.Transparent
							if opts.TelemetryOpen {
								ringBg = p.Selected
							}
							myui.ButtonBase().
								Label("chat-telemetry-toggle").
								Style(
									style.Width(26),
									style.Height(26),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(13),
									style.Background(ringBg),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.mu.Lock()
									st.TelemetryOpen = !st.TelemetryOpen
									st.ModelMenuOpen = false
									st.ModeMenuOpen = false
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() {
									myui.Box().
										Style(style.Width(14), style.Height(14)).
										Draw(func(painter *myui.Painter, r myui.Rect) {
											cx := r.X + r.W/2
											cy := r.Y + r.H/2
											var bgRing myui.Path
											bgRing.Circle(cx, cy, 5)
											painter.StrokePath(&bgRing, 1.75, p.LineStrong)
											if pct > 0 {
												ringCol := p.Muted
												if pct >= 85 {
													ringCol = p.Wheat
												}
												steps := max(1, int(math.Round(float64(pct)/100.0*14.0)))
												var arc myui.Path
												for i := range steps + 1 {
													ang := -math.Pi/2 + (2*math.Pi*float64(i))/14.0
													x := cx + float32(5*math.Cos(ang))
													y := cy + float32(5*math.Sin(ang))
													if i == 0 {
														arc.MoveTo(x, y)
													} else {
														arc.LineTo(x, y)
													}
												}
												painter.StrokePath(&arc, 1.75, ringCol)
											}
										})
								})
						})
					})
			})
		})
}
