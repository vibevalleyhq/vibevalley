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
	SessionID             string
	Repo                  *projectRepoEntry
	ActiveRuntime         string
	ActiveAgentID         string
	ActiveModel           string
	ActiveEffort          string
	PermissionMode        protocol.SessionPermissionMode
	Runtimes              []protocol.RuntimeInfo
	Agents                []protocol.Agent
	SlashCommands         []protocol.SessionSlashCommand
	Issues                []protocol.Issue
	Notes                 []protocol.Note
	PendingAttachIDs      []string
	PendingAttachName     []string
	Telemetry             ChatTelemetrySummary
	LastTurnMs            int64
	TelemetryOpen         bool
	ModelMenuOpen         bool
	ModeMenuOpen          bool
	ComposerFocused       bool
	TaskHudOpen           bool
	TaskHudPinned         bool
	SwarmOpen             bool
	VoiceRecording        bool
	Working               bool
	Todos                 *ChatTodoChecklist
	Subagents             []HudSubagentItem
	Swarm                 *protocol.SessionSwarmState
	HudIssues             []HudIssueItem
	EditedFiles           []HudEditedFileItem
	HudSummary            TaskHudSummary
	OpenFileTabs          []MentionTabHint
	EditingSeq            int64
	EditingPreview        string
	VerboseProcess        bool
	AutocompleteIdx       int
	AutocompleteDismissed string
	QueuedPrompts         []string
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
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "off":
		if zh {
			return "关"
		}
		return "Off"
	case "minimal":
		if zh {
			return "极简"
		}
		return "Min"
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
	case "xhigh", "max":
		if zh {
			return "极高"
		}
		return "Max"
	default:
		if zh {
			return "中"
		}
		return "Med"
	}
}

func chatPermissionModeDisplay(mode protocol.SessionPermissionMode, zh bool) (icon, label, hint string) {
	switch mode {
	case protocol.SessionPermissionModeAcceptEdits:
		if zh {
			return "edit", "自动改文件", "仅自动读写工作区内文件，执行命令仍需确认"
		}
		return "edit", "Accept edits", "Auto-edit workspace files only; ask before running commands"
	case protocol.SessionPermissionModeBypass:
		if zh {
			return "bolt", "自动放行", "自动批准常规命令与文件修改，无需逐次确认"
		}
		return "bolt", "Auto", "Auto-approve routine commands & file edits without prompting"
	case protocol.SessionPermissionModePlan:
		if zh {
			return "log", "先给方案", "仅只读分析并输出方案，批准后再修改文件"
		}
		return "log", "Plan", "Analyze and propose a plan first; edit only after approval"
	case protocol.SessionPermissionModeReadOnly:
		if zh {
			return "show", "只读模式", "仅允许读取与检索，禁止修改工作区或执行写命令"
		}
		return "show", "Read-only", "Inspect and search only; block workspace edits and writes"
	default:
		if zh {
			return "lock", "询问权限", "写入文件与执行命令需逐次确认"
		}
		return "lock", "Ask", "Ask before editing files or running commands"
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
	syncComposerPopoverLayer(s, "chat-task-hud-popover", opts.TaskHudOpen && !opts.TaskHudPinned, func() {
		st.mu.Lock()
		st.TaskHudOpen = false
		st.mu.Unlock()
		st.bump(s)
	})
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
									style.SingleLine(true),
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
									style.SingleLine(true),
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
												issueItem := iss
												myui.ButtonBase().
													Label(fmt.Sprintf("chat-task-hud-issue-%d", issueItem.Number)).
													Style(
														style.Direction(style.Horizontal),
														style.Width(style.Percent(100)),
														style.Align(style.Center),
														style.Gap(6),
														style.Padding(3, 6, 3, 6),
														style.Radius(5),
														style.Cursor(style.CursorPointer),
														style.Hover(style.Background(p.Hover)),
													).
													OnClick(func() {
														if s != nil {
															s.Navigate(string(shell.RouteBoard))
														}
													}).
													Children(func() {
														components.StatusDot(5.5, hudIssueStatusColor(issueItem.Status, p))
														myui.Textf("#%d", issueItem.Number).Style(
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(10.5),
															style.FontWeight(600),
															style.TextColor(p.Ink),
															style.SingleLine(true),
														)
														myui.Text(projectsTruncateRunes(issueItem.Title, 24)).Style(
															style.Grow(1),
															style.MinWidth(0),
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(11),
															style.TextColor(p.Muted),
															style.SingleLine(true),
														)
														if issueItem.HasPR {
															components.PillBadge("PR", p)
														}
														if issueItem.OpenQuestions > 0 {
															components.PillBadge(fmt.Sprintf("?%d", issueItem.OpenQuestions), p)
														}
														if issueItem.OpenFindings > 0 {
															components.PillBadge(fmt.Sprintf("!%d", issueItem.OpenFindings), p)
														}
													})
											}
											if len(opts.HudIssues) > 3 {
												moreLbl := fmt.Sprintf("+%d more", len(opts.HudIssues)-3)
												if zh {
													moreLbl = fmt.Sprintf("另有 %d 个事项", len(opts.HudIssues)-3)
												}
												myui.Text(moreLbl).Style(style.Padding(2, 6, 2, 6), style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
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
												case "skipped":
													icon = "minus"
													col = p.Faint
													txtCol = p.Faint
												}
												stepTextAttrs := []style.Attr{
													style.Grow(1),
													style.MinWidth(0),
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.LineHeight(1.35),
													style.TextColor(txtCol),
												}
												if step.Status == "skipped" {
													stepTextAttrs = append(stepTextAttrs, style.Strikethrough(true))
												}
												myui.Row().
													Label(fmt.Sprintf("chat-hud-step-%d", idx)).
													Style(style.Align(style.Start), style.Gap(6)).
													Children(func() {
														myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() {
															components.Icon(icon, 11, col)
														})
														myui.Text(step.Title).Style(stepTextAttrs...)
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
												subItem := sub
												dot := p.Faint
												if subItem.Status == "running" {
													dot = p.Leaf
												} else if subItem.Status == "failed" {
													dot = p.Berry
												}
												btn := myui.ButtonBase().
													Label(fmt.Sprintf("chat-task-hud-sub-%d", subItem.Seq)).
													Style(
														style.Direction(style.Horizontal),
														style.Width(style.Percent(100)),
														style.Align(style.Center),
														style.Gap(6),
														style.Padding(3, 4, 3, 4),
														style.Radius(5),
														style.Cursor(style.CursorPointer),
														style.Hover(style.Background(p.Hover)),
													)
												if subItem.ConversationID != "" {
													cid := subItem.ConversationID
													btn.OnClick(func() {
														st.loadChildTranscriptRPC(s, opts.SessionID, cid)
													})
												}
												btn.Children(func() {
													components.StatusDot(5.5, dot)
													myui.Text(projectsTruncateRunes(subItem.Title, 26)).Style(
														style.Grow(1),
														style.MinWidth(0),
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(11),
														style.TextColor(p.Ink),
														style.SingleLine(true),
													)
													if subItem.StepCount > 0 {
														myui.Textf("%d", subItem.StepCount).Style(
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(10),
															style.TextColor(p.Faint),
															style.SingleLine(true),
														)
													}
												})
											}
										})
								})
							}

							// 3.5 Swarm Members (prevents empty expanded HUD when only Swarm is active)
							if opts.Swarm != nil && len(opts.Swarm.Members) > 0 {
								lbl := "Swarm"
								if zh {
									lbl = "多代理协作"
								}
								myui.Column().Label("chat-task-hud-swarm").Style(style.Gap(4)).Children(func() {
									renderHudSectionHeader(p, lbl, len(opts.Swarm.Members))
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
											for _, mem := range opts.Swarm.Members[:min(5, len(opts.Swarm.Members))] {
												m := mem
												dot := p.Faint
												if m.State == protocol.SessionSwarmMemberStateWorking {
													dot = p.Leaf
												}
												myui.ButtonBase().
													Label("chat-task-hud-swarm-"+m.Name).
													Style(
														style.Direction(style.Horizontal),
														style.Width(style.Percent(100)),
														style.Align(style.Center),
														style.Gap(6),
														style.Padding(3, 6, 3, 6),
														style.Radius(5),
														style.Cursor(style.CursorPointer),
														style.Hover(style.Background(p.Hover)),
													).
													OnClick(func() {
														st.mu.Lock()
														st.SwarmOpen = true
														st.SwarmSelectedMember = m.Name
														st.SwarmTab = "roster"
														st.mu.Unlock()
														st.bump(s)
													}).
													Children(func() {
														components.StatusDot(5.5, dot)
														myui.Text(m.Name).Style(
															style.Grow(1),
															style.MinWidth(0),
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(11),
															style.TextColor(p.Ink),
															style.SingleLine(true),
														)
														myui.Text(string(m.State)).Style(
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(10),
															style.TextColor(p.Faint),
															style.SingleLine(true),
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
													Label("chat-task-hud-file-"+fileItem.Path).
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
															style.SingleLine(true),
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
									style.SingleLine(true),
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
												style.SingleLine(true),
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
				rowBg := style.Transparent
				if i == opts.AutocompleteIdx%limit {
					rowBg = p.Selected
				}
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
						style.Background(rowBg),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						st.executeSlashItemWithUX(s, opts.Repo, opts.SessionID, item)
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
	var changes []projectGitChange
	if opts.Repo != nil {
		treeFiles = FlattenTreeFiles(opts.Repo.Tree)
		changes = opts.Repo.Changes
	}
	ranked, gitStatusMap := rankMentionFilesGitFirst(treeFiles, opts.OpenFileTabs, changes, opts.Agents)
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
				rowBg := style.Transparent
				if idx == opts.AutocompleteIdx%len(filtered) {
					rowBg = p.Selected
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
						style.Background(rowBg),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						st.ChatDraft.Set(ApplyMention(st.ChatDraft.Get(), cur.Path))
						st.bump(s)
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
							components.Icon(icon, 12, p.Muted)
							myui.Text(MiddleTruncatePath(cur.Path, 52)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
						})
						if gitCode := gitStatusMap[filepath.ToSlash(cur.Path)]; gitCode != "" {
							renderMentionGitBadge(p, gitCode)
						} else if cur.Badge != MentionBadgeNone {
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
				rowBg := style.Transparent
				if idx == opts.AutocompleteIdx%len(items) {
					rowBg = p.Selected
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
						style.Background(rowBg),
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
								style.SingleLine(true),
							)
							myui.Text(projectsTruncateRunes(cur.Title, 36)).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
								style.SingleLine(true),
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
				style.SingleLine(true),
			)
			if added > 0 {
				myui.Textf("+%d", added).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(10.5),
					style.TextColor(p.OkInk),
					style.SingleLine(true),
				)
			}
			if removed > 0 {
				myui.Textf("−%d", removed).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(10.5),
					style.TextColor(p.Berry),
					style.SingleLine(true),
				)
			}
		})
}

func (st *projectsViewState) syncComposerMenuSignals(s *shell.Shell) {
	st.mu.Lock()
	modelOpen, modeOpen := st.ModelMenuOpen, st.ModeMenuOpen
	st.mu.Unlock()
	if st.ModelMenuSig != nil && st.ModelMenuSig.Peek() != modelOpen {
		st.ModelMenuSig.Set(modelOpen)
	}
	if st.ModeMenuSig != nil && st.ModeMenuSig.Peek() != modeOpen {
		st.ModeMenuSig.Set(modeOpen)
	}
	syncComposerPopoverLayer(s, "chat-model-popover", modelOpen, func() {
		st.mu.Lock()
		st.ModelMenuOpen = false
		st.mu.Unlock()
		st.bump(s)
	})
	syncComposerPopoverLayer(s, "chat-permission-popover", modeOpen, func() {
		st.mu.Lock()
		st.ModeMenuOpen = false
		st.mu.Unlock()
		st.bump(s)
	})
}

func syncComposerPopoverLayer(s *shell.Shell, id string, open bool, onClose func()) {
	if s == nil || s.Env == nil || s.Env.Layers == nil {
		return
	}
	if open {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             id,
			Kind:           components.LayerPopover,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      onClose,
		})
	} else {
		s.Env.Layers.Remove(id)
	}
}

// TelemetryPopover renders the context-window usage & cost breakdown drawer with one-click /compact.
func TelemetryPopover(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	syncComposerPopoverLayer(s, "chat-telemetry-popover", opts.TelemetryOpen, func() {
		st.mu.Lock()
		st.TelemetryOpen = false
		st.mu.Unlock()
		st.bump(s)
	})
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
					if tel.CacheHitPct > 0 {
						hitLbl := "Cache hit"
						if s != nil && s.Locale == protocol.LocaleZh {
							hitLbl = "缓存命中"
						}
						renderTelemetryMetric(p, hitLbl, fmt.Sprintf("%d%%", tel.CacheHitPct))
					}
					renderTelemetryMetric(p, locales.ChatOutput(), FormatChatTokens(tel.Output))
					if tel.Reasoning > 0 {
						renderTelemetryMetric(p, locales.ChatReasoning(), FormatChatTokens(tel.Reasoning))
					}
					if tel.TotalCostMicro > 0 {
						renderTelemetryMetric(p, locales.ChatCost(), FormatChatUSD(tel.TotalCostMicro))
					}
					if tel.LastCostMicro > 0 && tel.LastCostMicro != tel.TotalCostMicro {
						lastLbl := "Last"
						if s != nil && s.Locale == protocol.LocaleZh {
							lastLbl = "本轮"
						}
						renderTelemetryMetric(p, lastLbl, FormatChatUSD(tel.LastCostMicro))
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
					canCompact := opts.SessionID != ""
					cBtn := components.ActionButtonWithIcon("collapse", locales.ChatCompactCompact(), components.ButtonSecondary, p).
						Label("chat-telemetry-compact").
						Style(style.Height(24), style.PaddingX(8))
					if !canCompact {
						cBtn.AccessDisabled(true).Style(style.Cursor(style.CursorDefault), style.TextColor(p.Faint))
					} else {
						cBtn.OnClick(func() {
							st.mu.Lock()
							st.TelemetryOpen = false
							st.mu.Unlock()
							st.compactSessionRPC(s, opts.SessionID)
						})
					}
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
		Style(style.Width(402), style.NoShrink(true), style.Align(style.Start), style.Overflow(style.Clip)).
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
										style.SingleLine(true),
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

					// Only the filtered model rows react to st.ModelSearch (bounded scrollable height)
					myui.Column().Style(style.Width(style.Percent(100)), style.MaxHeight(260), style.Overflow(style.Scroll), style.Gap(2)).Children(func() {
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
												style.SingleLine(true),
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
												style.SingleLine(true),
											)
											if active {
												components.Icon("check", 12, p.Accent)
											}
										})
								}
							}
						})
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
									lbl, desc, tip := chatThoughtLevelMeta(cur, zh)
									active := opts.ActiveEffort == cur || (opts.ActiveEffort == "" && cur == "medium")
									bg, fg := p.Side, p.Muted
									if active {
										bg, fg = p.Selected, p.Ink
									}
									myui.ButtonBase().
										Label("chat-thought-level-"+cur).
										Tooltip(tip).
										Style(style.Direction(style.Vertical), style.Grow(1), style.Padding(4, 6, 4, 6), style.Gap(1), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
										OnClick(func() { st.selectChatEffortRPC(s, opts.SessionID, cur) }).
										Children(func() {
											myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
											myui.Text(desc).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(9.5), style.TextColor(p.Faint), style.SingleLine(true))
										})
								}
							})
							_, _, activeEffortTip := chatThoughtLevelMeta(opts.ActiveEffort, zh)
							myui.Text(activeEffortTip).Style(style.Padding(2, 6, 0, 6), style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Muted))
						})
				})
		})
}

// renderChatPermissionMenu renders the 5-mode Permission Mode menu aligned with protocol.SessionPermissionMode.
func renderChatPermissionMenu(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	modes := []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModeAcceptEdits,
		protocol.SessionPermissionModeBypass,
		protocol.SessionPermissionModePlan,
		protocol.SessionPermissionModeReadOnly,
	}

	myui.Column().
		Label("chat-permission-menu").
		Style(style.Width(260), style.NoShrink(true), style.Gap(2)).
		Children(func() {
			for _, m := range modes {
				cur := m
				icon, label, hint := chatPermissionModeDisplay(cur, zh)
				active := opts.PermissionMode == cur
				bg := style.Transparent
				if active {
					bg = p.Selected
				}
				myui.ButtonBase().
					Label("chat-permission-mode-"+string(cur)).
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
		OnShortcut(myui.Cmd, myui.KeyL, func() { st.focusComposerInput() }).
		OnShortcut(0, myui.KeySlash, func() {
			if !st.isComposerFocused() {
				st.focusComposerInput()
			}
		}).
		OnShortcut(myui.Cmd, myui.KeyPeriod, func() { st.stopActiveTurnIfWorking(s) }).
		OnShortcut(myui.Shift, myui.KeyTab, func() { st.cyclePermissionModeUX(s) }).
		OnShortcut(myui.Cmd, myui.KeyBracketLeft, func() { st.cycleActiveRepoSession(s, -1) }).
		OnShortcut(myui.Cmd, myui.KeyBracketRight, func() { st.cycleActiveRepoSession(s, 1) }).
		OnShortcut(myui.Cmd|myui.Alt, myui.KeyUp, func() { st.cycleActiveRepoSession(s, -1) }).
		OnShortcut(myui.Cmd|myui.Alt, myui.KeyDown, func() { st.cycleActiveRepoSession(s, 1) }).
		OnShortcut(myui.Cmd, myui.KeyN, func() { st.openNewSessionOptimistic(s, nil) }).
		OnShortcut(myui.Cmd, myui.KeyW, func() { st.archiveActiveSessionWithUndo(s) }).
		OnShortcut(0, myui.KeyEscape, func() { st.handleComposerEscapeStop(s) }).
		Style(
			style.NoShrink(true),
			style.Width(style.Percent(100)),
			style.Align(style.Center),
			style.Padding(6, 12, 10, 12),
			style.Background(p.Page),
		).
		Children(func() {
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.MaxWidth(800),
					style.Gap(6),
				).
				Children(func() {
					// Contextual autocomplete popovers reacting to draft + session options
					myui.Dynamic(func() {
						opts := readOpts()
						draft := st.ChatDraft.Get()
						if opts.AutocompleteDismissed != "" && opts.AutocompleteDismissed == draft {
							return
						}
						if sq, ok := SlashQuery(draft); ok {
							SlashMenu(p, s, st, opts, sq)
						} else if mq, ok := MentionQuery(draft); ok {
							MentionMenu(p, s, st, opts, mq)
						} else if hq, ok := HashQuery(draft); ok {
							HashRefMenu(p, s, st, opts, hq)
						}
					})

					// Queued follow-up messages strip while agent turn is running
					myui.Dynamic(func() {
						opts := readOpts()
						if len(opts.QueuedPrompts) == 0 {
							return
						}
						myui.Column().
							Label("chat-queued-prompts").
							Style(
								style.Width(style.Percent(100)),
								style.MinWidth(0),
								style.Padding(6, 10, 6, 10),
								style.Gap(4),
								style.Radius(10),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).
							Children(func() {
								for qIdx, qText := range opts.QueuedPrompts {
									i := qIdx
									txt := strings.ReplaceAll(qText, "\n", " ")
									myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
										components.Icon("clock", 11, p.Muted)
										components.EllipsisText(txt,
											style.Grow(1),
											style.MinWidth(0),
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.TextColor(p.Ink),
										)
										components.CompactIconButton("close", locales.CommonCancel(), components.CompactToneDefault, p).
											Label(fmt.Sprintf("chat-queue-remove-%d", i)).
											OnClick(func() {
												st.mu.Lock()
												if i >= 0 && i < len(st.QueuedPrompts) {
													st.QueuedPrompts = append(st.QueuedPrompts[:i], st.QueuedPrompts[i+1:]...)
												}
												st.mu.Unlock()
												st.bump(s)
											})
									})
								}
							})
					})

					watchMenuSig := func(sig *myui.Signal[bool], field *bool) {
						if sig == nil {
							return
						}
						first := true
						myui.Watch(sig.Get, func(open, _ bool) {
							if first {
								first = false
								return
							}
							st.mu.Lock()
							changed := *field != open
							*field = open
							st.mu.Unlock()
							if changed {
								st.bump(s)
							}
						})
					}
					watchMenuSig(st.ModelMenuSig, &st.ModelMenuOpen)
					watchMenuSig(st.ModeMenuSig, &st.ModeMenuOpen)
					myui.Dynamic(func() {
						opts := readOpts()
						TelemetryPopover(p, s, st, opts)
					})

					// ONE unified elevated rounded-xl floating composer card (DeepSeek Harness style)
					myui.Column().
						Label("chat-composer-card").
						Style(
							style.Width(style.Percent(100)),
							style.Radius(14),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(func() style.Color {
								if st.ComposerFocusedSig != nil && st.ComposerFocusedSig.Get() {
									return p.Focus
								}
								return p.LineStrong
							}),
							style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 10, Color: p.Raise}),
							style.Overflow(style.Clip),
						).
						Children(func() {
							// Optional editing banner when revising an earlier user message
							myui.Dynamic(func() {
								opts := readOpts()
								if opts.EditingSeq <= 0 {
									return
								}
								zh := s != nil && s.Locale == protocol.LocaleZh
								lbl := "Editing message"
								if zh {
									lbl = "正在编辑历史消息"
								}
								if opts.EditingPreview != "" {
									lbl += " · " + opts.EditingPreview
								}
								myui.Row().
									Label("chat-editing-banner").
									Style(
										style.Width(style.Percent(100)),
										style.Padding(5, 10, 5, 12),
										style.Gap(6),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Background(p.Side),
										style.BorderWidth(0, 0, 1, 0),
										style.BorderColor(p.Line),
									).
									Children(func() {
										myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(5)).Children(func() {
											components.Icon("edit", 11.5, p.Accent)
											myui.Text(lbl).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11),
												style.TextColor(p.Muted),
												style.SingleLine(true),
											)
										})
										components.CompactIconButton("close", locales.CommonCancel(), components.CompactToneDefault, p).
											Label("chat-editing-cancel").
											OnClick(func() {
												st.mu.Lock()
												st.EditingSeq = 0
												st.EditingPreview = ""
												st.mu.Unlock()
												st.ChatDraft.Set("")
												st.bump(s)
											})
									})
							})

							// Optional top parts/attachments + smart pasted snippets strip + double-Esc stop arm hint
							myui.Dynamic(func() {
								opts := readOpts()
								draft := st.ChatDraft.Get()
								AttachmentThumbs(p, s, st, opts.PendingAttachIDs, opts.PendingAttachName, draft)
								renderPastedSnippetChips(p, s, st)
								if opts.Working && st.isEscStopArmed() {
									msg := "Press Esc again to stop current turn"
									if s != nil && s.Locale == protocol.LocaleZh {
										msg = "再按一次 Esc 停止当前轮次"
									}
									myui.Row().Label("chat-esc-stop-hint").Style(style.Width(style.Percent(100)), style.Padding(4, 12, 4, 12), style.Gap(6), style.Align(style.Center), style.Background(p.WarnSoft), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
										components.Icon("stop", 11, p.WarnInk)
										myui.Text(msg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.WarnInk))
									})
								}
							})

							// Persistent borderless multi-line TextArea directly on bg-page (min-h=48, grows to 6 lines)
							inp := myui.TextAreaBase(st.ChatDraft)
							st.mu.Lock()
							st.ux.ComposerInputRef = inp.Element
							st.mu.Unlock()
							inp.Lines(1, 6)
							inp.OnPaste(func(pastedText string) bool {
								imgs := platform.ClipboardReadPastedImages(pastedText)
								if len(imgs) > 0 {
									for _, img := range imgs {
										st.attachBytesRPC(s, img.Name, img.Mime, img.Data)
									}
									return true
								}
								return st.handleSmartPaste(s, pastedText)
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
							inp.OnChange(func() {
								val := st.ChatDraft.Peek()
								repo, sid := st.activeSessionTarget()
								key := sessionDraftKey(repo, sid)
								st.mu.Lock()
								if st.DraftBySessionID == nil {
									st.DraftBySessionID = make(map[string]string)
								}
								st.DraftBySessionID[key] = val
								st.lastDraftSessionKey = key
								if trimmed := strings.TrimSpace(val); trimmed != "" && !strings.HasPrefix(trimmed, "/") {
									st.ux.LastNonSlashDraft = val
								}
								if st.HistoryIdx > 0 && val != st.HistoryRecalled {
									st.HistoryIdx = 0
									st.HistoryRecalled = ""
								}
								st.mu.Unlock()
							})
							inp.OnSubmit(func() {
								if inp.Composing() {
									return
								}
								repo, sid := st.activeSessionTarget()
								st.submitComposerWithUX(s, repo, sid)
							})
							inp.OnTextKey(func(ev myui.TextKey) bool {
								if inp.Composing() {
									return false
								}
								draft := st.ChatDraft.Peek()
								opts := st.snapshotComposerOptions(s)
								menuDismissed := opts.AutocompleteDismissed != "" && opts.AutocompleteDismissed == draft

								// Keyboard navigation for active /, @, # autocomplete menus (↑/↓/Tab/Enter/Esc)
								if !menuDismissed {
									if sq, ok := SlashQuery(draft); ok {
										items := SlashItems(opts.SlashCommands, sq)
										if len(items) > 0 {
											limit := min(8, len(items))
											switch ev.Key {
											case myui.KeyDown:
												st.mu.Lock()
												st.AutocompleteIdx = (st.AutocompleteIdx + 1) % limit
												st.mu.Unlock()
												st.bump(s)
												return true
											case myui.KeyUp:
												st.mu.Lock()
												st.AutocompleteIdx = (st.AutocompleteIdx - 1 + limit) % limit
												st.mu.Unlock()
												st.bump(s)
												return true
											case myui.KeyTab, myui.KeyEnter:
												if ev.Mods == 0 {
													chosen := items[opts.AutocompleteIdx%limit]
													st.mu.Lock()
													st.AutocompleteIdx = 0
													st.mu.Unlock()
													st.executeSlashItemWithUX(s, opts.Repo, opts.SessionID, chosen)
													return true
												}
											case myui.KeyEscape:
												st.mu.Lock()
												st.AutocompleteDismissed = draft
												st.mu.Unlock()
												st.bump(s)
												return true
											}
										}
									} else if mq, ok := MentionQuery(draft); ok {
										var treeFiles []MentionFileItem
										var changes []projectGitChange
										if opts.Repo != nil {
											treeFiles = FlattenTreeFiles(opts.Repo.Tree)
											changes = opts.Repo.Changes
										}
										ranked, _ := rankMentionFilesGitFirst(treeFiles, opts.OpenFileTabs, changes, opts.Agents)
										filtered := FilterMentionFiles(ranked, mq, 8)
										if len(filtered) > 0 {
											switch ev.Key {
											case myui.KeyDown:
												st.mu.Lock()
												st.AutocompleteIdx = (st.AutocompleteIdx + 1) % len(filtered)
												st.mu.Unlock()
												st.bump(s)
												return true
											case myui.KeyUp:
												st.mu.Lock()
												st.AutocompleteIdx = (st.AutocompleteIdx - 1 + len(filtered)) % len(filtered)
												st.mu.Unlock()
												st.bump(s)
												return true
											case myui.KeyTab, myui.KeyEnter:
												if ev.Mods == 0 {
													chosen := filtered[opts.AutocompleteIdx%len(filtered)]
													st.mu.Lock()
													st.AutocompleteIdx = 0
													st.mu.Unlock()
													st.ChatDraft.Set(ApplyMention(draft, chosen.Path))
													st.bump(s)
													return true
												}
											case myui.KeyEscape:
												st.mu.Lock()
												st.AutocompleteDismissed = draft
												st.mu.Unlock()
												st.bump(s)
												return true
											}
										}
									} else if hq, ok := HashQuery(draft); ok {
										items := FilterHashRefs(BuildHashRefItems(opts.Issues, opts.Notes), hq, 8)
										if len(items) > 0 {
											switch ev.Key {
											case myui.KeyDown:
												st.mu.Lock()
												st.AutocompleteIdx = (st.AutocompleteIdx + 1) % len(items)
												st.mu.Unlock()
												st.bump(s)
												return true
											case myui.KeyUp:
												st.mu.Lock()
												st.AutocompleteIdx = (st.AutocompleteIdx - 1 + len(items)) % len(items)
												st.mu.Unlock()
												st.bump(s)
												return true
											case myui.KeyTab, myui.KeyEnter:
												if ev.Mods == 0 {
													chosen := items[opts.AutocompleteIdx%len(items)]
													st.mu.Lock()
													st.AutocompleteIdx = 0
													st.mu.Unlock()
													st.ChatDraft.Set(ApplyHashReference(draft, chosen.Token))
													st.bump(s)
													return true
												}
											case myui.KeyEscape:
												st.mu.Lock()
												st.AutocompleteDismissed = draft
												st.mu.Unlock()
												st.bump(s)
												return true
											}
										}
									}
								}

								if st.handleComposerHistoryKey(inp, ev, draft, opts) {
									return true
								}
								if ev.Key == myui.KeyEnter && ev.Mods == 0 {
									repo, sid := st.activeSessionTarget()
									st.submitComposerWithUX(s, repo, sid)
									return true
								}
								if ev.Key == myui.KeyEscape {
									st.mu.Lock()
									closed := st.ModelMenuOpen || st.ModeMenuOpen || st.TelemetryOpen || st.TaskHudOpen
									st.ModelMenuOpen, st.ModeMenuOpen, st.TelemetryOpen, st.TaskHudOpen = false, false, false, false
									st.mu.Unlock()
									if closed {
										st.bump(s)
										return true
									}
									if st.handleComposerEscapeStop(s) {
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
												Tooltip(func() string {
													if zh {
														return "附加当前文件"
													}
													return "Attach active file"
												}()).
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
											modelBtn := myui.ButtonBase().
												Label("chat-model-select").
												Tooltip(chatModelTriggerTooltip(modelTriggerLabel, opts.ActiveEffort, zh)).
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
													components.EllipsisText(modelTriggerLabel,
														style.MaxWidth(160),
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.FontWeight(500),
														style.TextColor(p.Muted),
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
																style.SingleLine(true),
															)
														})
													components.Icon("expand", 9, p.Faint)
												})
											components.Popover(modelBtn, st.ModelMenuSig, components.PopoverOptions{
												Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
											}, func() {
												myui.Dynamic(func() { renderChatModelPopover(p, s, st, readOpts()) })
											}, p)

											// Permission Mode Trigger (chat-permission-mode)
											modeBg := style.Transparent
											if opts.ModeMenuOpen {
												modeBg = p.Selected
											}
											modeBtn := myui.ButtonBase().
												Label("chat-permission-mode").
												Tooltip(chatPermissionTriggerTooltip(opts.PermissionMode, zh)).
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
													components.EllipsisText(modeLabel,
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.FontWeight(500),
														style.TextColor(p.Muted),
													)
													components.Icon("expand", 9, p.Faint)
												})
											components.Popover(modeBtn, st.ModeMenuSig, components.PopoverOptions{
												Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
											}, func() {
												myui.Dynamic(func() { renderChatPermissionMenu(p, s, st, readOpts()) })
											}, p)
										})
									})

									// Right (inside card): optional Swarm pill + Microphone ("record") + 28x28 icon-only Send/Stop
									myui.Dynamic(func() {
										opts := readOpts()
										draft := st.ChatDraft.Get()
										zh := s != nil && s.Locale == protocol.LocaleZh
										canSend := strings.TrimSpace(draft) != "" || len(opts.PendingAttachIDs) > 0 || len(st.activePastedSnippets()) > 0
										showStop := opts.Working && opts.SessionID != ""

										myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
											if len([]rune(strings.TrimSpace(draft))) >= 20 || len(st.activePastedSnippets()) > 0 {
												clrTip := "Clear draft (undoable)"
												if zh {
													clrTip = "清空草稿（可撤销）"
												}
												components.CompactIconButton("delete", clrTip, components.CompactToneDefault, p).
													Label("chat-clear-draft").
													OnClick(func() { st.clearDraftWithUndo(s, opts.Repo) })
											}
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
													Tooltip("Swarm").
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
															style.SingleLine(true),
														)
													})
											}

											// 28x28 Microphone ("record") dictate button
											micBg := style.Transparent
											micCol := p.Muted
											micTip := "Voice dictate"
											if zh {
												micTip = "语音输入"
											}
											if opts.VoiceRecording {
												micBg = p.BadSoft
												micCol = p.Berry
											}
											myui.ButtonBase().
												Label("chat-voice-dictate").
												Tooltip(micTip).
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

											// Keep Stop button visible whenever working; when user also has draft text, show Queue/Send right beside it.
											if showStop {
												stopTip := "Stop current turn"
												if zh {
													stopTip = "停止当前轮次"
												}
												myui.ButtonBase().
													Label("chat-stop").
													Tooltip(stopTip).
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
											}
											if !showStop || canSend {
												sendBg := p.Hover
												sendBorder := style.Transparent
												sendIconCol := p.Faint
												cursor := style.CursorDefault
												if canSend {
													sendBg = p.Accent
													sendBorder = p.Accent
													sendIconCol = p.Page
													cursor = style.CursorPointer
												}
												sendTip := "Send (Enter)"
												if zh {
													sendTip = "发送 (Enter)"
												}
												if showStop && canSend {
													sendTip = "Queue follow-up (Enter)"
													if zh {
														sendTip = "加入待发队列 (Enter)"
													}
												}
												sendBtn := myui.ButtonBase().
													Label("chat-send").
													Tooltip(sendTip).
													Style(
														style.Width(28),
														style.Height(28),
														style.Align(style.Center),
														style.Justify(style.Center),
														style.Radius(6),
														style.Background(sendBg),
														style.BorderWidth(1),
														style.BorderColor(sendBorder),
														style.Cursor(cursor),
													)
												if !canSend {
													sendBtn.AccessDisabled(true)
												} else {
													sendBtn.OnClick(func() {
														st.submitComposerWithUX(s, opts.Repo, opts.SessionID)
													})
												}
												sendBtn.Children(func() {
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
								myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
									BranchChip(p, opts.Repo)
									st.renderOtherDraftsPill(p, s, opts.Repo, opts.SessionID, s != nil && s.Locale == protocol.LocaleZh)
								})

								myui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
									zh := s != nil && s.Locale == protocol.LocaleZh
									renderComposerShortcutHint(p, s, st, opts, zh)

									// Concise / Verbose transcript process toggle (DeepSeek Harness ui-chat.transcriptView)
									verboseIcon := "collapseAll"
									verboseLbl := "Concise"
									verboseTip := "Toggle detailed process view"
									if zh {
										verboseLbl = "简洁"
										verboseTip = "切换过程详细度（简洁折叠 / 详细展开）"
									}
									verboseBg := style.Transparent
									verboseFg := p.Faint
									if opts.VerboseProcess {
										verboseIcon = "expandAll"
										verboseLbl = "Verbose"
										if zh {
											verboseLbl = "详细"
										}
										verboseBg = p.Selected
										verboseFg = p.Ink
									}
									myui.ButtonBase().
										Label("chat-verbose-toggle").
										Tooltip(verboseTip).
										Style(
											style.Direction(style.Horizontal),
											style.Height(22),
											style.PaddingX(6),
											style.Gap(4),
											style.Align(style.Center),
											style.Radius(5),
											style.Background(verboseBg),
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(p.Hover)),
										).
										OnClick(func() {
											st.mu.Lock()
											st.VerboseProcess = !st.VerboseProcess
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											components.Icon(verboseIcon, 11, verboseFg)
											myui.Text(verboseLbl).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(10.5),
												style.TextColor(verboseFg),
												style.SingleLine(true),
											)
										})

									// Compact Telemetry Strip + Circular Context Ring (DeepSeek Harness Compact/Detailed usage style)
									pct := opts.Telemetry.ContextPct
									ringBg := style.Transparent
									if opts.TelemetryOpen {
										ringBg = p.Selected
									}
									ringCol := p.Muted
									if pct >= 90 {
										ringCol = p.Berry
									} else if pct >= 75 {
										ringCol = p.Wheat
									}
									var compactUsage string
									if opts.Telemetry.Turns > 0 || opts.Telemetry.ContextUsed > 0 {
										if opts.Telemetry.CacheHitPct > 0 {
											if zh {
												compactUsage = fmt.Sprintf("%d%% · 缓存 %d%%", pct, opts.Telemetry.CacheHitPct)
											} else {
												compactUsage = fmt.Sprintf("%d%% · %d%% hit", pct, opts.Telemetry.CacheHitPct)
											}
										} else {
											compactUsage = fmt.Sprintf("%d%%", pct)
										}
									}
									myui.ButtonBase().
										Label("chat-telemetry-toggle").
										Tooltip(locales.ChatContextWindow()).
										Style(
											style.Direction(style.Horizontal),
											style.Height(24),
											style.PaddingX(6),
											style.Gap(5),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(12),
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
											if compactUsage != "" {
												myui.Text(compactUsage).Style(
													style.Font(components.DefaultTypography.Mono),
													style.FontSize(10.5),
													style.TextColor(ringCol),
													style.SingleLine(true),
												)
											}
										})
								})
							})
					})
				})
		})
}
