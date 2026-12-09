package chat

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// TaskHudProps configures the floating top-right Task Radar pill and expanded card.
type TaskHudProps struct {
	SessionID          string
	Summary            TaskHudSummary
	Todos              *TodoChecklist
	Subagents          []HudSubagentItem
	Swarm              *SwarmView
	Issues             []HudIssueItem
	EditedFiles        []HudEditedFileItem
	Telemetry          TelemetrySummary
	Working            bool
	Open               bool
	Pinned             bool
	Zh                 bool
	OnExpand           func()
	OnTogglePin        func()
	OnCollapse         func()
	OnJumpToPending    func()
	OnOpenIssue        func(HudIssueItem)
	OnOpenSubagent     func(convID string)
	OnInspectSwarm     func(memberName string)
	OnOpenFile         func(path string)
	OnCompactContext   func()
}

func hudIssueColor(status string, p components.Palette) style.Color {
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

func renderHudHeader(p components.Palette, title string, count int) {
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
		myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.Muted))
		myui.Textf("%d", count).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
	})
}

// FloatingTaskHud renders the top-right floating task radar pill or expanded card.
func FloatingTaskHud(p components.Palette, props TaskHudProps) {
	if !props.Summary.HasContent {
		return
	}
	expanded := props.Open || props.Pinned
	activeAgents := props.Summary.RunningSubagents + props.Summary.WorkingSwarmMembers
	totalAgents := props.Summary.TotalSubagents + props.Summary.TotalSwarmMembers

	myui.Column().
		Label("chat-task-hud").
		Style(style.Position(style.Absolute), style.Top(12), style.Right(14), style.ZIndex(20), style.Align(style.End)).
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
						if props.Summary.PendingCount > 0 {
							myui.Row().Label("chat-task-hud-pill-pending").Style(style.Align(style.Center), style.Gap(3), style.Padding(2, 6, 2, 6), style.Radius(99), style.Background(p.WarnSoft)).Children(func() {
								components.Icon("warn", 11, p.WarnInk)
								myui.Textf("%d", props.Summary.PendingCount).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.WarnInk))
							})
						}
						if props.Summary.TodoTotal > 0 {
							myui.Column().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
									icon, col := "partly", p.Muted
									if props.Summary.TodoFailed {
										icon, col = "cross", p.Berry
									} else if props.Summary.TodoDone == props.Summary.TodoTotal {
										icon, col = "ticked", p.OkInk
									} else if props.Summary.TodoActive {
										col = p.Accent
									}
									components.Icon(icon, 11, col)
									myui.Textf("%d/%d", props.Summary.TodoDone, props.Summary.TodoTotal).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.Ink))
								})
								myui.Box().Style(style.Width(36), style.Height(3.5), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
									pct := max(4, min(100, props.Summary.TodoPct))
									barCol := p.Accent
									if props.Summary.TodoFailed {
										barCol = p.Berry
									} else if props.Summary.TodoDone == props.Summary.TodoTotal {
										barCol = p.OkInk
									}
									myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(3.5), style.Background(barCol))
								})
							})
						}
						if totalAgents > 0 {
							myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								dotCol, txtCol := p.Faint, p.Muted
								if activeAgents > 0 {
									dotCol, txtCol = p.Leaf, p.Ink
								}
								components.StatusDot(5.5, dotCol)
								components.Icon("agents", 11, txtCol)
								lbl := fmt.Sprintf("%d", totalAgents)
								if activeAgents > 0 {
									lbl = fmt.Sprintf("%d/%d", activeAgents, totalAgents)
								}
								myui.Text(lbl).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(txtCol))
							})
						}
						if len(props.Issues) > 0 {
							iss := props.Issues[0]
							myui.Row().Style(style.Align(style.Center), style.Gap(3), style.Padding(1, 5, 1, 5), style.Radius(5), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
								components.StatusDot(5, hudIssueColor(iss.Status, p))
								myui.Textf("#%d", iss.Number).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(500), style.TextColor(p.Ink))
							})
						}
						if len(props.EditedFiles) > 0 && props.Summary.TodoTotal == 0 && totalAgents == 0 && len(props.Issues) == 0 {
							myui.Row().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
								components.Icon("diff", 11, p.Muted)
								myui.Textf("%d", len(props.EditedFiles)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Muted))
							})
						}
					})
				return
			}

			myui.Column().
				Label("chat-task-hud-card").
				Style(style.Width(272), style.MaxHeight(416), style.Radius(12), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.LineStrong), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}), style.Overflow(style.Clip)).
				Children(func() {
					headerIcon, headerIconCol := "partly", p.Muted
					if props.Summary.TodoFailed {
						headerIcon, headerIconCol = "cross", p.Berry
					} else if props.Summary.TodoTotal > 0 && props.Summary.TodoDone == props.Summary.TodoTotal {
						headerIcon, headerIconCol = "ticked", p.OkInk
					} else if props.Summary.HasActiveWork && props.Working {
						headerIconCol = p.Accent
					}
					myui.Row().
						Style(style.Height(36), style.NoShrink(true), style.PaddingX(10), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
								components.Icon(headerIcon, 12, headerIconCol)
								title := locales.ChatTaskRadar()
								if props.Summary.TodoTotal > 0 {
									title = fmt.Sprintf("%s %d/%d", locales.ChatTasks(), props.Summary.TodoDone, props.Summary.TodoTotal)
								}
								myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink), style.SingleLine(true))
							})
							myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
								components.IconToggleButton("pin", 11.5, locales.ChatPinHud(), props.Pinned, p).
									Label("chat-task-hud-pin").
									OnClick(func() {
										if props.OnTogglePin != nil {
											props.OnTogglePin()
										}
									})
								components.CompactIconButton("close", locales.ChatCollapse(), components.CompactToneDefault, p).
									Label("chat-task-hud-collapse").
									OnClick(func() {
										if props.OnCollapse != nil {
											props.OnCollapse()
										}
									})
							})
						})

					if props.Summary.PendingCount > 0 {
						pendingLabel := pickLoc(props.Zh, fmt.Sprintf("%d 项待你确认", props.Summary.PendingCount), fmt.Sprintf("%d pending approval", props.Summary.PendingCount))
						myui.ButtonBase().
							Label("chat-task-hud-pending").
							Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.NoShrink(true), style.Padding(6, 10, 6, 10), style.Gap(6), style.Align(style.Center), style.Background(p.WarnSoft), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.OnJumpToPending != nil {
									props.OnJumpToPending()
								}
							}).
							Children(func() {
								components.Icon("warn", 12, p.WarnInk)
								myui.Text(pendingLabel).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.WarnInk), style.SingleLine(true))
								components.Icon("moveDown", 10, p.WarnInk)
							})
					}

					components.ScrollContainer(p, func() {
						renderTaskHudBody(p, props)
					}).Style(style.MaxHeight(296), style.MinHeight(0))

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
								myui.Textf("%d%% · %s", ctxPct, FormatTokens(props.Telemetry.ContextUsed)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
								if ctxPct >= 75 && props.SessionID != "" && props.OnCompactContext != nil {
									myui.ButtonBase().
										Label("chat-task-hud-compact").
										Style(style.Padding(2, 6, 2, 6), style.Radius(4), style.Background(p.Hover), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Selected))).
										OnClick(props.OnCompactContext).
										Children(func() {
											myui.Text(locales.ChatCompactCompact()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.FontWeight(500), style.TextColor(p.Accent), style.SingleLine(true))
										})
								}
							})
					}
				})
		})
}

func renderTaskHudBody(p components.Palette, props TaskHudProps) {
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
								components.StatusDot(5.5, hudIssueColor(cur.Status, p))
								myui.Textf("#%d", cur.Number).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.Ink), style.SingleLine(true))
								myui.Text(TruncateRunes(cur.Title, 24)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
								if cur.HasPR {
									components.PillBadge("PR", p)
								}
								if cur.OpenQuestions > 0 {
									components.PillBadge(fmt.Sprintf("?%d", cur.OpenQuestions), p)
								}
								if cur.OpenFindings > 0 {
									components.PillBadge(fmt.Sprintf("!%d", cur.OpenFindings), p)
								}
							})
					}
					if len(props.Issues) > 3 {
						moreLbl := pickLoc(props.Zh, fmt.Sprintf("另有 %d 个事项", len(props.Issues)-3), fmt.Sprintf("+%d more", len(props.Issues)-3))
						myui.Text(moreLbl).Style(style.Padding(2, 6, 2, 6), style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
					}
				})
			})
		}

		if props.Todos != nil && len(props.Todos.Steps) > 0 {
			myui.Column().Style(style.Gap(4)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
					myui.Text(pickLoc(props.Zh, "执行步骤", "Steps")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.FontWeight(600), style.TextColor(p.Muted))
					myui.Textf("%d/%d", props.Summary.TodoDone, props.Summary.TodoTotal).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
				})
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(3), style.Radius(2), style.Background(p.Selected), style.Overflow(style.Clip)).Children(func() {
					pct := max(4, min(100, props.Summary.TodoPct))
					myui.Box().Style(style.Width(style.Percent(float32(pct))), style.Height(3), style.Background(p.Accent))
				})
				myui.Column().Style(style.Padding(6, 8, 6, 8), style.Gap(5), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					for idx, step := range props.Todos.Steps {
						icon, col, txtCol := "choose", p.Faint, p.Ink
						switch step.Status {
						case "done", "completed":
							icon, col, txtCol = "ticked", p.OkInk, p.Muted
						case "in_progress":
							icon, col, txtCol = "partly", p.Water, p.Ink
						case "failed":
							icon, col, txtCol = "cross", p.Berry, p.Berry
						case "skipped":
							icon, col, txtCol = "minus", p.Faint, p.Faint
						}
						stepAttrs := []style.Attr{style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.LineHeight(1.35), style.TextColor(txtCol)}
						if step.Status == "skipped" {
							stepAttrs = append(stepAttrs, style.Strikethrough(true))
						}
						myui.Row().Label(fmt.Sprintf("chat-hud-step-%d", idx)).Style(style.Align(style.Start), style.Gap(6)).Children(func() {
							myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() { components.Icon(icon, 11, col) })
							myui.Text(step.Title).Style(stepAttrs...)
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
						dot := p.Faint
						if cur.Status == "running" {
							dot = p.Leaf
						} else if cur.Status == "failed" {
							dot = p.Berry
						}
						btn := myui.ButtonBase().Label(fmt.Sprintf("chat-task-hud-sub-%d", cur.Seq)).Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(3, 4, 3, 4), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)))
						if cur.ConversationID != "" && props.OnOpenSubagent != nil {
							cid := cur.ConversationID
							btn.OnClick(func() { props.OnOpenSubagent(cid) })
						}
						btn.Children(func() {
							components.StatusDot(5.5, dot)
							myui.Text(TruncateRunes(cur.Title, 26)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Ink), style.SingleLine(true))
							if cur.StepCount > 0 {
								myui.Textf("%d", cur.StepCount).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint), style.SingleLine(true))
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
						dot := p.Faint
						if m.State == "working" {
							dot = p.Leaf
						}
						myui.ButtonBase().
							Label("chat-task-hud-swarm-"+m.Name).
							Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(3, 6, 3, 6), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnInspectSwarm != nil {
									props.OnInspectSwarm(m.Name)
								}
							}).
							Children(func() {
								components.StatusDot(5.5, dot)
								myui.Text(m.Name).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink), style.SingleLine(true))
								myui.Text(m.State).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint), style.SingleLine(true))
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
							Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(24), style.PaddingX(6), style.Gap(5), style.Align(style.Center), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnOpenFile != nil {
									props.OnOpenFile(cur.Path)
								}
							}).
							Children(func() {
								components.Icon(iconName, 11, p.Muted)
								myui.Text(TruncateRunes(filepath.Base(cur.Path), 22)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
								if cur.Added > 0 || cur.Removed > 0 {
									myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
										if cur.Added > 0 {
											myui.Textf("+%d", cur.Added).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(500), style.TextColor(p.OkInk))
										}
										if cur.Removed > 0 {
											myui.Textf("−%d", cur.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(500), style.TextColor(p.Berry))
										}
									})
								}
							})
					}
					if hiddenCount > 0 {
						moreLbl := pickLoc(props.Zh, fmt.Sprintf("另有 %d 个文件", hiddenCount), fmt.Sprintf("+%d more", hiddenCount))
						myui.Text(moreLbl).Style(style.Padding(2, 6, 2, 6), style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
					}
				})
			})
		}
	})
}
