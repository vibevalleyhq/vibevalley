package chat

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// AgentTaskListProps configures the collapsible AgentTaskList card and floating Task Radar HUD.
type AgentTaskListProps struct {
	SessionID        string
	Title            string
	Inline           bool
	Summary          TaskHudSummary
	Todos            *TodoChecklist
	Subagents        []HudSubagentItem
	Swarm            *SwarmView
	Issues           []HudIssueItem
	EditedFiles      []HudEditedFileItem
	Telemetry        TelemetrySummary
	Working          bool
	Open             bool
	Pinned           bool
	Zh               bool
	OnExpand         func()
	OnTogglePin      func()
	OnCollapse       func()
	OnJumpToPending  func()
	OnOpenIssue      func(HudIssueItem)
	OnOpenSubagent   func(convID string)
	OnInspectSwarm   func(memberName string)
	OnOpenFile       func(path string)
	OnCompactContext func()
}

// TaskHudProps is a forwarding alias for AgentTaskListProps until callers switch directly.
type TaskHudProps = AgentTaskListProps

var (
	taskHudFloatAnchorStyle = style.Of(
		style.Position(style.Absolute),
		style.Top(12),
		style.Right(14),
		style.ZIndex(20),
		style.Align(style.End),
	)
	taskHudInlineAnchorStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
	)
	taskHudStepRowStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Stretch),
		style.Gap(7),
	)
	taskHudStepTextBaseStyle = style.Of(
		style.Grow(1),
		style.MinWidth(0),
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(11.5),
		style.LineHeight(1.35),
	)
	taskHudFileChipRowStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Height(24),
		style.PaddingX(6),
		style.Gap(5),
		style.Align(style.Center),
		style.Radius(5),
		style.Cursor(style.CursorPointer),
	)
)

func hudIssueColor(status string, p design.Palette) style.Color {
	switch status {
	case "in_progress":
		return p.Water
	case "done":
		return p.Leaf
	case "in_review":
		return p.Wheat
	case "canceled":
		return p.Berry
	default:
		return p.Faint
	}
}

func renderHudHeader(p design.Palette, title string, count int) {
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
		design.Text(title, design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
		myui.Textf("%d", count).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
	})
}

func resolveTaskHudSummary(props AgentTaskListProps) TaskHudSummary {
	sum := props.Summary
	if sum.TodoTotal == 0 && props.Todos != nil && len(props.Todos.Steps) > 0 {
		sum.TodoTotal = len(props.Todos.Steps)
		for _, st := range props.Todos.Steps {
			switch st.Status {
			case "done", "completed":
				sum.TodoDone++
			case "in_progress":
				sum.TodoActive = true
				sum.HasActiveWork = true
			case "failed":
				sum.TodoFailed = true
			}
		}
		if sum.TodoTotal > 0 {
			sum.TodoPct = 100 * sum.TodoDone / sum.TodoTotal
		}
	}
	if sum.TotalSubagents == 0 && len(props.Subagents) > 0 {
		sum.TotalSubagents = len(props.Subagents)
		for _, sub := range props.Subagents {
			if sub.Status == "running" {
				sum.RunningSubagents++
				sum.HasActiveWork = true
			}
		}
	}
	if sum.TotalSwarmMembers == 0 && props.Swarm != nil && len(props.Swarm.Members) > 0 {
		sum.TotalSwarmMembers = len(props.Swarm.Members)
		for _, mem := range props.Swarm.Members {
			if mem.State == "working" {
				sum.WorkingSwarmMembers++
				sum.HasActiveWork = true
			}
		}
	}
	if !sum.HasContent {
		sum.HasContent = sum.TodoTotal > 0 || sum.TotalSubagents > 0 || sum.TotalSwarmMembers > 0 || len(props.Issues) > 0 || len(props.EditedFiles) > 0 || sum.PendingCount > 0
	}
	return sum
}

func todoStatusToStepState(status string) AgentStepState {
	switch status {
	case "done", "completed":
		return AgentStepDone
	case "in_progress":
		return AgentStepRunning
	case "failed":
		return AgentStepFailed
	default:
		return AgentStepPending
	}
}

// FloatingTaskHud forwards to AgentTaskList until callers switch directly.
func FloatingTaskHud(p design.Palette, props TaskHudProps) {
	AgentTaskList(p, props)
}

// AgentTaskList renders the collapsible task progress card (floating top-right HUD or inline card)
// with a done/total progress meter bar, vertical spine step checklist with pulsing p.Water running
// indicator and p.Leaf check icons, active subagent count, and changed-file chips.
// Preserves labels: chat-task-hud, chat-task-hud-pill, chat-task-hud-card.
func AgentTaskList(p design.Palette, props AgentTaskListProps) {
	sum := resolveTaskHudSummary(props)
	if !sum.HasContent {
		return
	}
	props.Summary = sum
	expanded := props.Open || props.Pinned || props.Inline
	activeAgents := sum.RunningSubagents + sum.WorkingSwarmMembers
	totalAgents := sum.TotalSubagents + sum.TotalSwarmMembers

	anchorStyle := taskHudFloatAnchorStyle
	if props.Inline {
		anchorStyle = taskHudInlineAnchorStyle
	}

	myui.Column().
		Label("chat-task-hud").
		BaseStyle(anchorStyle).
		Children(func() {
			if !expanded {
				myui.ButtonBase().
					Label("chat-task-hud-pill").
					Tooltip(locales.ChatTaskRadar()).
					Style(style.Direction(style.Vertical), style.MinWidth(46), style.Align(style.Center), style.Gap(6), style.Padding(8), style.Radius(14), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover), style.BorderColor(p.LineStrong))).
					OnClick(func() {
						if props.OnExpand != nil {
							props.OnExpand()
						}
					}).
					Children(func() {
						if sum.PendingCount > 0 {
							myui.Row().Label("chat-task-hud-pill-pending").Style(style.Align(style.Center), style.Gap(3), style.Padding(2, 6, 2, 6), style.Radius(99), style.Background(p.WarnSoft)).Children(func() {
								design.Icon("warn", 11, p.WarnInk)
								myui.Textf("%d", sum.PendingCount).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(design.FontWeightMedium), style.TextColor(p.WarnInk))
							})
						}
						if sum.TodoTotal > 0 {
							myui.Column().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
									icon, col := "partly", p.Muted
									if sum.TodoFailed {
										icon, col = "cross", p.Berry
									} else if sum.TodoDone == sum.TodoTotal {
										icon, col = "ticked", p.Leaf
									} else if sum.TodoActive {
										col = p.Water
									}
									design.Icon(icon, 11, col)
									myui.Textf("%d/%d", sum.TodoDone, sum.TodoTotal).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
								})
								myui.Box().Style(style.Width(36), style.Height(3.5), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
									pct := max(4, min(100, sum.TodoPct))
									barCol := p.Water
									if sum.TodoFailed {
										barCol = p.Berry
									} else if sum.TodoDone == sum.TodoTotal {
										barCol = p.Leaf
									}
									myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(3.5), style.Background(barCol))
								})
							})
						}
						if totalAgents > 0 {
							myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								if activeAgents > 0 {
									waterPulseDot(5.5, true, p.Water)
								} else {
									design.StatusDot(5.5, p.Faint)
								}
								txtCol := p.Muted
								if activeAgents > 0 {
									txtCol = p.Ink
								}
								design.Icon("agents", 11, txtCol)
								lbl := fmt.Sprintf("%d", totalAgents)
								if activeAgents > 0 {
									lbl = fmt.Sprintf("%d/%d", activeAgents, totalAgents)
								}
								myui.Text(lbl).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(design.FontWeightRegular), style.TextColor(txtCol))
							})
						}
						if len(props.Issues) > 0 {
							iss := props.Issues[0]
							myui.Row().Style(style.Align(style.Center), style.Gap(3), style.Padding(1, 5, 1, 5), style.Radius(5), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
								design.StatusDot(5, hudIssueColor(iss.Status, p))
								myui.Textf("#%d", iss.Number).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
							})
						}
						if len(props.EditedFiles) > 0 && sum.TodoTotal == 0 && totalAgents == 0 && len(props.Issues) == 0 {
							myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								design.Icon("diff", 11, p.Muted)
								myui.Textf("%d", len(props.EditedFiles)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
							})
						}
					})
				return
			}

			cardAttrs := []style.Attr{
				style.Radius(12),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.LineStrong),
				style.Overflow(style.Clip),
			}
			if props.Inline {
				cardAttrs = append(cardAttrs, style.Width(style.Percent(100)))
			} else {
				cardAttrs = append(cardAttrs, style.Width(276), style.MaxHeight(424), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}))
			}

			myui.Column().
				Label("chat-task-hud-card").
				Style(cardAttrs...).
				Children(func() {
					headerIcon, headerIconCol := "partly", p.Muted
					if sum.TodoFailed {
						headerIcon, headerIconCol = "cross", p.Berry
					} else if sum.TodoTotal > 0 && sum.TodoDone == sum.TodoTotal {
						headerIcon, headerIconCol = "ticked", p.Leaf
					} else if sum.HasActiveWork && (props.Working || sum.TodoActive) {
						headerIconCol = p.Water
					}
					myui.Row().
						Style(style.Height(36), style.NoShrink(true), style.PaddingX(10), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
								if sum.TodoActive || (sum.HasActiveWork && props.Working) {
									waterPulseDot(6, true, p.Water)
								} else {
									design.Icon(headerIcon, 12, headerIconCol)
								}
								title := props.Title
								if title == "" {
									title = locales.ChatTaskRadar()
									if sum.TodoTotal > 0 {
										title = fmt.Sprintf("%s %d/%d", locales.ChatTasks(), sum.TodoDone, sum.TodoTotal)
									}
								}
								design.Text(title, design.RoleHeading, p, style.SingleLine(true))
								if activeAgents > 0 {
									design.Tag(fmt.Sprintf("%d active", activeAgents), design.TagToneInfo, p)
								}
							})
							if !props.Inline {
								myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
									design.IconToggleButton("pin", 11.5, locales.ChatPinHud(), props.Pinned, p).
										Label("chat-task-hud-pin").
										OnClick(func() {
											if props.OnTogglePin != nil {
												props.OnTogglePin()
											}
										})
									design.CompactIconButton("close", locales.ChatCollapse(), design.CompactToneDefault, p).
										Label("chat-task-hud-collapse").
										OnClick(func() {
											if props.OnCollapse != nil {
												props.OnCollapse()
											}
										})
								})
							}
						})

					if sum.PendingCount > 0 {
						pendingLabel := pickLoc(props.Zh, fmt.Sprintf("%d 项待你确认", sum.PendingCount), fmt.Sprintf("%d pending approval", sum.PendingCount))
						myui.ButtonBase().
							Label("chat-task-hud-pending").
							Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.NoShrink(true), style.Padding(6, 10, 6, 10), style.Gap(6), style.Align(style.Center), style.Background(p.WarnSoft), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.OnJumpToPending != nil {
									props.OnJumpToPending()
								}
							}).
							Children(func() {
								design.Icon("warn", 12, p.WarnInk)
								design.Text(pendingLabel, design.RoleCaption, p, style.TextColor(p.WarnInk), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								design.Icon("moveDown", 10, p.WarnInk)
							})
					}

					if props.Inline {
						renderTaskHudBody(p, props)
					} else {
						design.ScrollContainer(p, func() {
							renderTaskHudBody(p, props)
						}).Style(style.MaxHeight(296), style.MinHeight(0))
					}

					if props.Telemetry.ContextUsed > 0 {
						ctxPct := min(100, max(0, props.Telemetry.ContextPct))
						barCol := p.Accent
						if ctxPct >= 90 {
							barCol = p.Berry
						} else if ctxPct >= 75 {
							barCol = p.Wheat
						}
						myui.Row().
							Style(style.Width(style.Percent(100)), style.NoShrink(true), style.Padding(7, 10, 7, 10), style.Gap(8), style.Align(style.Center), style.Background(p.Side), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
							Children(func() {
								myui.Box().Style(style.Grow(1), style.MinWidth(40), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
									myui.Box().Style(style.Width(style.Percent(float32(max(2, ctxPct)))), style.Height(4), style.Background(barCol))
								})
								myui.Textf("%d%% · %s", ctxPct, FormatTokens(props.Telemetry.ContextUsed)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
								if ctxPct >= 75 && props.SessionID != "" && props.OnCompactContext != nil {
									myui.ButtonBase().
										Label("chat-task-hud-compact").
										Style(style.Padding(2, 6, 2, 6), style.Radius(4), style.Background(p.Hover), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Selected))).
										OnClick(props.OnCompactContext).
										Children(func() {
											design.Text(locales.ChatCompactCompact(), design.RoleCaption, p, style.TextColor(p.Accent), style.SingleLine(true))
										})
								}
							})
					}
				})
		})
}

func renderTaskHudBody(p design.Palette, props TaskHudProps) {
	myui.Column().Style(style.Padding(10), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
		if len(props.Issues) > 0 {
			myui.Column().Label("chat-task-hud-issues").Style(style.Gap(4)).Children(func() {
				renderHudHeader(p, pickLoc(props.Zh, "关联事项", "Related Issues"), len(props.Issues))
				myui.Column().Style(style.Padding(4), style.Gap(2), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					for _, iss := range props.Issues[:min(3, len(props.Issues))] {
						cur := iss
						myui.ButtonBase().
							Label(fmt.Sprintf("chat-task-hud-issue-%d", cur.Number)).
							Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(3, 6, 3, 6), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnOpenIssue != nil {
									props.OnOpenIssue(cur)
								}
							}).
							Children(func() {
								design.StatusDot(5.5, hudIssueColor(cur.Status, p))
								myui.Textf("#%d", cur.Number).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink), style.SingleLine(true))
								design.Text(TruncateRunes(cur.Title, 24), design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								if cur.HasPR {
									design.Tag("PR", design.TagToneNeutral, p)
								}
								if cur.OpenQuestions > 0 {
									design.Tag(fmt.Sprintf("?%d", cur.OpenQuestions), design.TagToneNeutral, p)
								}
								if cur.OpenFindings > 0 {
									design.Tag(fmt.Sprintf("!%d", cur.OpenFindings), design.TagToneNeutral, p)
								}
							})
					}
					if len(props.Issues) > 3 {
						moreLbl := pickLoc(props.Zh, fmt.Sprintf("另有 %d 个事项", len(props.Issues)-3), fmt.Sprintf("+%d more", len(props.Issues)-3))
						design.Text(moreLbl, design.RoleCaption, p, style.Padding(2, 6, 2, 6))
					}
				})
			})
		}

		if props.Todos != nil && len(props.Todos.Steps) > 0 {
			barCol := p.Water
			if props.Summary.TodoFailed {
				barCol = p.Berry
			} else if props.Summary.TodoDone == props.Summary.TodoTotal {
				barCol = p.Leaf
			}
			myui.Column().Style(style.Gap(4)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
					design.Text(pickLoc(props.Zh, "执行步骤", "Steps"), design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
					myui.Textf("%d/%d", props.Summary.TodoDone, props.Summary.TodoTotal).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
				})
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
					pct := max(4, min(100, props.Summary.TodoPct))
					myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(4), style.Background(barCol))
				})
				myui.Column().Style(style.Padding(7, 8, 5, 8), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					lastIdx := len(props.Todos.Steps) - 1
					for idx, step := range props.Todos.Steps {
						st := todoStatusToStepState(step.Status)
						last := idx == lastIdx
						txtCol := p.Ink
						switch step.Status {
						case "done", "completed":
							txtCol = p.Muted
						case "in_progress":
							txtCol = p.Ink
						case "failed":
							txtCol = p.Berry
						case "skipped":
							txtCol = p.Faint
						}
						stepAttrs := []style.Attr{taskHudStepTextBaseStyle, style.TextColor(txtCol)}
						if step.Status == "in_progress" {
							stepAttrs = append(stepAttrs, style.FontWeight(design.FontWeightMedium))
						}
						if step.Status == "skipped" {
							stepAttrs = append(stepAttrs, style.Strikethrough(true))
						}
						myui.Row().Label(fmt.Sprintf("chat-hud-step-%d", idx)).BaseStyle(taskHudStepRowStyle).Children(func() {
							myui.Box().Style(style.Width(14), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
								if !last {
									pt.Fill(myui.Rect{X: r.X + r.W*0.5 - 0.5, Y: r.Y + 15, W: 1, H: max(0, r.H-15)}, p.Line, 0)
								}
								drawWaterStepNode(pt, st, myui.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: 14}, p)
							})
							myui.Box().Style(style.Grow(1), style.MinWidth(0), style.PaddingBottom(6)).Children(func() {
								myui.Text(step.Title).Style(stepAttrs...)
							})
						})
					}
				})
			})
		}

		if len(props.Subagents) > 0 {
			myui.Column().Style(style.Gap(4)).Children(func() {
				renderHudHeader(p, pickLoc(props.Zh, "子代理", "Subagents"), len(props.Subagents))
				myui.Column().Style(style.Padding(5, 8, 5, 8), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					for _, sub := range props.Subagents {
						cur := sub
						btn := myui.ButtonBase().Label(fmt.Sprintf("chat-task-hud-sub-%d", cur.Seq)).Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(3, 4, 3, 4), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)))
						if cur.ConversationID != "" && props.OnOpenSubagent != nil {
							cid := cur.ConversationID
							btn.OnClick(func() { props.OnOpenSubagent(cid) })
						}
						btn.Children(func() {
							if cur.Status == "running" {
								waterPulseDot(5.5, true, p.Water)
							} else {
								dot := p.Faint
								if cur.Status == "done" {
									dot = p.Leaf
								} else if cur.Status == "failed" {
									dot = p.Berry
								}
								design.StatusDot(5.5, dot)
							}
							design.Text(TruncateRunes(cur.Title, 26), design.RoleCaption, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							if cur.StepCount > 0 {
								myui.Textf("%d", cur.StepCount).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint), style.SingleLine(true))
							}
						})
					}
				})
			})
		}

		if props.Swarm != nil && len(props.Swarm.Members) > 0 {
			myui.Column().Label("chat-task-hud-swarm").Style(style.Gap(4)).Children(func() {
				renderHudHeader(p, pickLoc(props.Zh, "多代理协作", "Swarm"), len(props.Swarm.Members))
				myui.Column().Style(style.Padding(4), style.Gap(2), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					for _, mem := range props.Swarm.Members[:min(5, len(props.Swarm.Members))] {
						m := mem
						myui.ButtonBase().
							Label("chat-task-hud-swarm-"+m.Name).
							Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(3, 6, 3, 6), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnInspectSwarm != nil {
									props.OnInspectSwarm(m.Name)
								}
							}).
							Children(func() {
								if m.State == "working" {
									waterPulseDot(5.5, true, p.Water)
								} else {
									design.StatusDot(5.5, swarmDotColor(m.State, p))
								}
								design.Text(m.Name, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								design.Text(m.State, design.RoleCaption, p, style.SingleLine(true))
							})
					}
				})
			})
		}

		if len(props.EditedFiles) > 0 {
			visibleFiles := props.EditedFiles[:min(5, len(props.EditedFiles))]
			hiddenCount := len(props.EditedFiles) - len(visibleFiles)
			myui.Column().Label("chat-task-hud-files").Style(style.Gap(4)).Children(func() {
				renderHudHeader(p, pickLoc(props.Zh, "修改文件", "Changed Files"), len(props.EditedFiles))
				myui.Column().Style(style.Padding(4), style.Gap(2), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					for _, ef := range visibleFiles {
						cur := ef
						iconName := "file"
						if cur.Added > 0 || cur.Removed > 0 {
							iconName = "diff"
						}
						myui.ButtonBase().
							Label("chat-task-hud-file-"+cur.Path).
							Tooltip(cur.Path).
							BaseStyle(taskHudFileChipRowStyle, style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnOpenFile != nil {
									props.OnOpenFile(cur.Path)
								}
							}).
							Children(func() {
								design.Icon(iconName, 11, p.Muted)
								myui.Text(TruncateRunes(filepath.Base(cur.Path), 22)).Style(style.Grow(1), style.MinWidth(0), style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
								if cur.Added > 0 || cur.Removed > 0 {
									myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
										if cur.Added > 0 {
											myui.Textf("+%d", cur.Added).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(design.FontWeightRegular), style.TextColor(p.OkInk))
										}
										if cur.Removed > 0 {
											myui.Textf("−%d", cur.Removed).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Berry))
										}
									})
								}
							})
					}
					if hiddenCount > 0 {
						moreLbl := pickLoc(props.Zh, fmt.Sprintf("另有 %d 个文件", hiddenCount), fmt.Sprintf("+%d more", hiddenCount))
						design.Text(moreLbl, design.RoleCaption, p, style.Padding(2, 6, 2, 6))
					}
				})
			})
		}
	})
}
