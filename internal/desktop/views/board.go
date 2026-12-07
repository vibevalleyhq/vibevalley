package views

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type boardStatusColumn struct {
	Status protocol.IssueStatus
	Title  string
	Tone   components.TagTone
}

var boardColumns = []boardStatusColumn{
	{Status: protocol.IssueStatusBacklog, Title: "Backlog", Tone: components.TagToneNeutral},
	{Status: protocol.IssueStatusTodo, Title: "Todo", Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusInProgress, Title: "In Progress", Tone: components.TagToneWait},
	{Status: protocol.IssueStatusInReview, Title: "In Review", Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusDone, Title: "Done", Tone: components.TagToneOk},
	{Status: protocol.IssueStatusCanceled, Title: "Canceled", Tone: components.TagToneBad},
}

// BeginIssueDrag enters DragDragging for issueID from its current status column.
func (w *Workbench) BeginIssueDrag(s *shell.Shell, issueID protocol.IssueId, from protocol.IssueStatus) {
	w.mu.Lock()
	w.Drag = BoardDragState{
		Phase:       DragDragging,
		IssueID:     issueID,
		FromStatus:  from,
		HoverStatus: from,
	}
	w.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// HoverIssueDrag transitions an active drag into DragDropTarget over targetStatus.
func (w *Workbench) HoverIssueDrag(s *shell.Shell, targetStatus protocol.IssueStatus) {
	w.mu.Lock()
	if w.Drag.Phase == DragIdle {
		w.mu.Unlock()
		return
	}
	w.Drag.Phase = DragDropTarget
	w.Drag.HoverStatus = targetStatus
	w.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// CancelIssueDrag resets the Kanban drag FSM back to DragIdle without emitting an RPC.
func (w *Workbench) CancelIssueDrag(s *shell.Shell) {
	w.mu.Lock()
	w.Drag = BoardDragState{Phase: DragIdle}
	w.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// DropIssueDrag completes an active drag onto targetStatus, resets the FSM to DragIdle,
// and dispatches an optimistic status move through s.Bridge.CallOptimistic.
func (w *Workbench) DropIssueDrag(s *shell.Shell, targetStatus protocol.IssueStatus) {
	w.mu.Lock()
	drag := w.Drag
	w.Drag = BoardDragState{Phase: DragIdle}
	w.mu.Unlock()
	if drag.Phase == DragIdle || drag.IssueID == "" {
		if s != nil {
			s.Bump()
		}
		return
	}
	if drag.FromStatus != targetStatus {
		w.MoveIssueStatus(s, drag.IssueID, targetStatus)
		return
	}
	if s != nil {
		s.Bump()
	}
}

type issueMovePayload struct {
	Id         protocol.IssueId     `json:"id"`
	Status     protocol.IssueStatus `json:"status"`
	RequestKey string               `json:"requestKey"`
}

// MoveIssueStatus dispatches an optimistic issue status transition via Bridge.CallOptimistic.
func (w *Workbench) MoveIssueStatus(s *shell.Shell, issueID protocol.IssueId, to protocol.IssueStatus) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()

	reqKey := fmt.Sprintf("board:move:%s:%s:%d", issueID, to, seq)
	label := fmt.Sprintf("Move %s -> %s", issueID, to)
	_, _ = s.Bridge.CallOptimistic(
		context.Background(),
		protocol.SliceKindBoard,
		reqKey,
		label,
		"issue.status",
		issueMovePayload{Id: issueID, Status: to, RequestKey: reqKey},
	)
	s.Bump()
}

func (w *Workbench) renderBoardView(s *shell.Shell) {
	p := s.Env.Palette
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}

	w.mu.RLock()
	mode := w.BoardMode
	selectedID := w.SelectedIssueID
	drag := w.Drag
	w.mu.RUnlock()
	if mode == "" {
		mode = "kanban"
	}

	query := strings.TrimSpace(strings.ToLower(w.BoardFilter.Get()))
	filtered := filterBoardIssues(board.Issues, query)

	maxRunning := board.BoardSummary.MaxRunning
	if maxRunning <= 0 {
		maxRunning = int64(protocol.MaxRunning)
	}
	slotsLabel := fmt.Sprintf("%d/%d running", board.BoardSummary.RunningSlots, maxRunning)

	myui.Column().
		Label("board-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			viewHeader(p, "issues", "Board & Issues", fmt.Sprintf("%d issues", len(filtered)), func() {
				components.Tag(slotsLabel, runningSlotsTone(board.BoardSummary.RunningSlots, maxRunning), p)
				for _, rh := range board.RepoHealth {
					components.Tag(rh.Repo+": "+string(rh.Status), repoHealthTone(rh.Status), p)
				}
				myui.Box().Style(style.Width(200)).Children(func() {
					components.SearchField(w.BoardFilter, "Filter issues...", p)
				})
				kanbanVar := components.ButtonSecondary
				schedVar := components.ButtonSecondary
				if mode == "schedule" {
					schedVar = components.ButtonPrimary
				} else {
					kanbanVar = components.ButtonPrimary
				}
				components.ActionButton("Kanban", kanbanVar, p).OnClick(func() {
					w.mu.Lock()
					w.BoardMode = "kanban"
					w.mu.Unlock()
					s.Bump()
				})
				components.ActionButton("Schedule", schedVar, p).OnClick(func() {
					w.mu.Lock()
					w.BoardMode = "schedule"
					w.mu.Unlock()
					s.Bump()
				})
			})

			if drag.Phase != DragIdle {
				w.renderBoardDragBanner(s, p, drag)
			}

			myui.Row().
				Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
				Children(func() {
					if mode == "schedule" {
						w.renderBoardSchedule(s, p, board, filtered, selectedID)
					} else {
						w.renderBoardKanban(s, p, board, filtered, selectedID, drag)
					}
					if selectedID != "" {
						if iss := findIssueByID(board.Issues, selectedID); iss != nil {
							w.renderIssueDetailDrawer(s, p, board, iss)
						}
					}
				})
		})
}

func (w *Workbench) renderBoardDragBanner(s *shell.Shell, p components.Palette, drag BoardDragState) {
	phaseText := "Dragging"
	if drag.Phase == DragDropTarget {
		phaseText = fmt.Sprintf("Drop target: %s", drag.HoverStatus)
	}
	myui.Row().
		Label("board-drag-banner").
		Style(
			style.PaddingX(16),
			style.PaddingY(6),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("moveUp", 14, p.WarnInk)
				myui.Text(fmt.Sprintf("%s issue %s (from %s)", phaseText, drag.IssueID, drag.FromStatus)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.WarnInk),
				)
			})
			components.ActionButton("Cancel Drag", components.ButtonSecondary, p).OnClick(func() {
				w.CancelIssueDrag(s)
			})
		})
}

func (w *Workbench) renderBoardKanban(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
	drag BoardDragState,
) {
	grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
	for _, iss := range issues {
		col := normalizeBoardStatus(iss.Status)
		grouped[col] = append(grouped[col], iss)
	}

	myui.Box().
		Label("board-kanban").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(12)).
		Children(func() {
			myui.Row().
				Style(style.Grow(1), style.Height(style.Percent(100)), style.Gap(10), style.Align(style.Stretch)).
				Children(func() {
					for _, col := range boardColumns {
						colStatus := col.Status
						colIssues := grouped[colStatus]
						isDropHover := drag.Phase == DragDropTarget && drag.HoverStatus == colStatus
						bg := p.Side
						border := p.Line
						if isDropHover {
							bg = p.Selected
							border = p.Accent
						}
						myui.Column().
							Label("board-col-"+string(colStatus)).
							Style(
								style.Grow(1),
								style.MinWidth(120),
								style.Height(style.Percent(100)),
								style.Radius(components.DefaultRadii.LG),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Padding(8),
								style.Gap(8),
							).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										components.Tag(col.Title, col.Tone, p)
										components.PillBadge(formatCount(len(colIssues)), p)
									})
									if drag.Phase != DragIdle && drag.FromStatus != colStatus {
										myui.Row().Style(style.Gap(4)).Children(func() {
											components.ActionButton("Hover "+col.Title, components.ButtonGhost, p).OnClick(func() {
												w.HoverIssueDrag(s, colStatus)
											})
											components.ActionButton("Drop "+col.Title, components.ButtonPrimary, p).OnClick(func() {
												w.HoverIssueDrag(s, colStatus)
												w.DropIssueDrag(s, colStatus)
											})
										})
									}
								})

								components.ScrollContainer(p, func() {
									myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
										if len(colIssues) == 0 {
											myui.Text("No issues").Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11.5),
												style.TextColor(p.Faint),
												style.Padding(6),
											)
										}
										for i := range colIssues {
											iss := colIssues[i]
											w.renderBoardIssueCard(s, p, board, iss, iss.Id == selectedID, drag.Phase != DragIdle && drag.IssueID == iss.Id)
										}
									})
								})
							})
					}
				})
		})
}

func (w *Workbench) renderBoardIssueCard(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	iss protocol.Issue,
	selected bool,
	isDragging bool,
) {
	bg := p.Elevated
	border := p.Line
	if selected {
		bg = p.Selected
		border = p.Accent
	} else if isDragging {
		border = p.Wheat
	}

	issID := iss.Id
	issStatus := iss.Status

	myui.Column().
		Label("issue-card-"+iss.Id).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Padding(8),
			style.Gap(6),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(4)).Children(func() {
				myui.ButtonBase().
					Label(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).
					Style(style.Grow(1), style.Cursor(style.CursorPointer)).
					OnClick(func() {
						w.mu.Lock()
						w.SelectedIssueID = issID
						w.mu.Unlock()
						s.Bump()
					}).
					Children(func() {
						myui.Column().Style(style.Gap(2)).Children(func() {
							myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(p.Muted),
							)
							myui.Text(iss.Title).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(600),
								style.TextColor(p.Ink),
							)
						})
					})
				components.IconButton("moveUp", "Drag "+iss.Id, isDragging, p).OnClick(func() {
					w.BeginIssueDrag(s, issID, issStatus)
				})
			})

			myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				components.Tag(string(iss.Priority), priorityTone(iss.Priority), p)
				components.Tag(string(iss.Stage.State), stageTone(iss.Stage.State), p)
				if iss.Repo != nil && *iss.Repo != "" {
					components.PillBadge(*iss.Repo, p)
				}
			})

			if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
				acc := iss.Acceptance
				components.PillBadge(fmt.Sprintf("Acceptance %d/%d", acc.Passed, acc.Total), p)
			}
			if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Preview != nil {
				previewLabel := "Media Preview"
				if summary.Preview.IsCompare {
					previewLabel = "Compare Preview"
				} else if summary.Preview.Url != nil && *summary.Preview.Url != "" {
					previewLabel = *summary.Preview.Url
				}
				components.PillBadge(previewLabel, p)
			}
		})
}

func (w *Workbench) renderBoardSchedule(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	byID := make(map[protocol.IssueId]protocol.Issue, len(issues))
	for _, iss := range issues {
		byID[iss.Id] = iss
	}
	sched := board.BoardSummary.Schedule

	myui.Column().
		Label("board-schedule").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(16), style.Gap(12)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("calendar", 15, p.Accent)
				myui.Text("Schedule Timeline").Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d scheduled", len(sched.Scheduled)), p)
				components.PillBadge(fmt.Sprintf("%d unscheduled", len(sched.UnscheduledIds)), p)
			})

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					if len(sched.Scheduled) > 0 {
						for _, entry := range sched.Scheduled {
							iss, ok := byID[entry.IssueId]
							if !ok {
								continue
							}
							w.renderScheduleRow(s, p, iss, &entry.Span, iss.Id == selectedID)
						}
					} else {
						for _, iss := range issues {
							var span *protocol.IssueScheduleSpan
							if bi, ok := board.BoardSummary.ByIssue[iss.Id]; ok {
								span = bi.Schedule
							}
							w.renderScheduleRow(s, p, iss, span, iss.Id == selectedID)
						}
					}
					if len(issues) == 0 {
						myui.Text("No matching issues in schedule").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
						)
					}
				})
			})
		})
}

func (w *Workbench) renderScheduleRow(
	s *shell.Shell,
	p components.Palette,
	iss protocol.Issue,
	span *protocol.IssueScheduleSpan,
	selected bool,
) {
	issID := iss.Id
	bg := p.Side
	border := p.Line
	if selected {
		bg = p.Selected
		border = p.Accent
	}
	dateText := "Unscheduled"
	barColor := p.Water
	if span != nil {
		dateText = fmt.Sprintf("%s -> %s (%dd)", formatShortDay(span.StartMs), formatShortDay(span.EndMs), span.DurationDays)
		if span.Overdue {
			barColor = p.Berry
		}
	} else if iss.StartAt != nil || iss.DueAt != nil {
		startStr := "—"
		dueStr := "—"
		if iss.StartAt != nil {
			startStr = formatShortDay(int64(*iss.StartAt))
		}
		if iss.DueAt != nil {
			dueStr = formatShortDay(int64(*iss.DueAt))
		}
		dateText = startStr + " -> " + dueStr
	}

	myui.ButtonBase().
		Label("schedule-row-"+iss.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(12),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.mu.Lock()
			w.SelectedIssueID = issID
			w.mu.Unlock()
			s.Bump()
		}).
		Children(func() {
			myui.Text(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).Style(
				style.Width(220),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
			components.Tag(string(iss.Status), statusTone(iss.Status), p)
			myui.Box().Style(style.Grow(1), style.Height(10), style.Radius(5), style.Background(p.Hover)).Children(func() {
				myui.Box().Style(style.Width(style.Percent(60)), style.Height(10), style.Radius(5), style.Background(barColor))
			})
			myui.Text(dateText).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
		})
}

func (w *Workbench) renderIssueDetailDrawer(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	iss *protocol.Issue,
) {
	myui.Column().
		Label("issue-detail-drawer").
		Style(
			style.Width(360),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Padding(14),
			style.Gap(10),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
					components.Tag(string(iss.Status), statusTone(iss.Status), p)
				})
				components.IconButton("close", "Close Issue Detail", false, p).OnClick(func() {
					w.mu.Lock()
					w.SelectedIssueID = ""
					w.mu.Unlock()
					s.Bump()
				})
			})

			myui.Text(iss.Title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(15),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)

			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Tag(string(iss.Priority), priorityTone(iss.Priority), p)
				components.Tag(string(iss.Stage.State), stageTone(iss.Stage.State), p)
				if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
					components.PillBadge("@"+*iss.AssignedAgent, p)
				}
				for _, tg := range iss.Tags {
					components.PillBadge("#"+tg, p)
				}
			})

			components.Divider(p)

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(12), style.Width(style.Percent(100))).Children(func() {
					desc := strings.TrimSpace(iss.Description)
					if desc != "" {
						myui.Text(desc).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.TextColor(p.Ink),
						)
					}

					// Status Moves
					moves := iss.Moves
					if len(moves) == 0 {
						for _, col := range boardColumns {
							if col.Status != iss.Status {
								moves = append(moves, protocol.IssueMoveOption{To: col.Status, Does: protocol.IssueMoveTrack})
							}
						}
					}
					myui.Column().Style(style.Gap(6)).Children(func() {
						myui.Text("Move Status").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(600),
							style.TextColor(p.Muted),
						)
						myui.Row().Style(style.Gap(6)).Children(func() {
							limit := min(len(moves), 4)
							for i := 0; i < limit; i++ {
								mv := moves[i]
								target := mv.To
								issID := iss.Id
								components.ActionButton("Move "+string(target), components.ButtonSecondary, p).OnClick(func() {
									w.MoveIssueStatus(s, issID, target)
								})
							}
						})
					})

					// Acceptance progress bar
					if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
						acc := iss.Acceptance
						pct := float32(acc.Passed) / float32(acc.Total) * 100.0
						myui.Column().Label("issue-acceptance-progress").Style(style.Gap(4)).Children(func() {
							myui.Row().Style(style.Justify(style.SpaceBetween)).Children(func() {
								myui.Text("Acceptance Progress").Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(600),
									style.TextColor(p.Muted),
								)
								myui.Text(fmt.Sprintf("%d passed · %d failed · %d pending", acc.Passed, acc.Failed, acc.Pending)).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.TextColor(p.Muted),
								)
							})
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(8), style.Radius(4), style.Background(p.Hover)).Children(func() {
								myui.Box().Style(style.Width(style.Percent(pct)), style.Height(8), style.Radius(4), style.Background(p.Leaf))
							})
						})
					}

					// Open Findings
					if len(iss.Findings) > 0 {
						myui.Column().Label("issue-findings").Style(style.Gap(4)).Children(func() {
							myui.Text(fmt.Sprintf("Findings (%d)", len(iss.Findings))).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(600),
								style.TextColor(p.Muted),
							)
							for _, f := range iss.Findings {
								tone := components.TagToneBad
								if f.Resolved {
									tone = components.TagToneOk
								}
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									components.Tag(boolLabel(f.Resolved, "resolved", "open"), tone, p)
									myui.Text(f.Text).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.TextColor(p.Ink),
									)
								})
							}
						})
					}

					// Open Questions
					if len(iss.Questions) > 0 {
						myui.Column().Label("issue-questions").Style(style.Gap(4)).Children(func() {
							myui.Text(fmt.Sprintf("Questions (%d)", len(iss.Questions))).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(600),
								style.TextColor(p.Muted),
							)
							for _, q := range iss.Questions {
								myui.Text("• "+q.Question).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.TextColor(p.Ink),
								)
							}
						})
					}

					// Delivery Evidence & Pull Request
					if iss.DeliveryEvidence != nil || iss.PullRequest != nil {
						myui.Column().Label("issue-delivery-evidence").Style(style.Gap(4)).Children(func() {
							myui.Text("Delivery Evidence").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(600),
								style.TextColor(p.Muted),
							)
							if iss.PullRequest != nil {
								components.PillBadge(fmt.Sprintf("PR #%d (%s)", iss.PullRequest.Number, iss.PullRequest.State), p)
							}
							if iss.DeliveryEvidence != nil {
								if iss.DeliveryEvidence.MergedCommit != nil && *iss.DeliveryEvidence.MergedCommit != "" {
									components.PillBadge("commit "+*iss.DeliveryEvidence.MergedCommit, p)
								}
								if iss.DeliveryEvidence.Check != nil {
									components.Tag("checks: "+string(iss.DeliveryEvidence.Check.Status), checkTone(iss.DeliveryEvidence.Check.Status), p)
								}
							}
						})
					}

					if iss.BodyNoteId != "" {
						noteID := iss.BodyNoteId
						components.ActionButton("Open Body Note", components.ButtonSecondary, p).OnClick(func() {
							s.Navigate("/notes/" + noteID)
						})
					}
				})
			})
		})
}

func filterBoardIssues(issues []protocol.Issue, query string) []protocol.Issue {
	if query == "" {
		return issues
	}
	out := make([]protocol.Issue, 0, len(issues))
	for _, iss := range issues {
		if strings.Contains(strings.ToLower(iss.Title), query) ||
			strings.Contains(strings.ToLower(iss.Description), query) ||
			strings.Contains(strings.ToLower(iss.Id), query) ||
			strings.Contains(fmt.Sprintf("#%d", iss.Number), query) {
			out = append(out, iss)
			continue
		}
		if iss.Repo != nil && strings.Contains(strings.ToLower(*iss.Repo), query) {
			out = append(out, iss)
		}
	}
	return out
}

func findIssueByID(issues []protocol.Issue, id protocol.IssueId) *protocol.Issue {
	for i := range issues {
		if issues[i].Id == id {
			return &issues[i]
		}
	}
	return nil
}

func formatShortDay(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("01-02")
}

func runningSlotsTone(running, maxSlots int64) components.TagTone {
	if running >= maxSlots && maxSlots > 0 {
		return components.TagToneWait
	}
	if running > 0 {
		return components.TagToneOk
	}
	return components.TagToneNeutral
}

func repoHealthTone(st protocol.RepoHealthStatus) components.TagTone {
	switch st {
	case protocol.RepoHealthStatusOnTrack:
		return components.TagToneOk
	case protocol.RepoHealthStatusAtRisk:
		return components.TagToneWait
	case protocol.RepoHealthStatusOffTrack:
		return components.TagToneBad
	default:
		return components.TagToneNeutral
	}
}

func priorityTone(pr protocol.Priority) components.TagTone {
	switch pr {
	case protocol.PriorityUrgent, protocol.PriorityHigh:
		return components.TagToneBad
	case protocol.PriorityMedium:
		return components.TagToneWait
	default:
		return components.TagToneNeutral
	}
}

func statusTone(st protocol.IssueStatus) components.TagTone {
	switch st {
	case protocol.IssueStatusDone:
		return components.TagToneOk
	case protocol.IssueStatusCanceled:
		return components.TagToneBad
	case protocol.IssueStatusInProgress:
		return components.TagToneWait
	case protocol.IssueStatusInReview, protocol.IssueStatusTodo:
		return components.TagToneInfo
	default:
		return components.TagToneNeutral
	}
}

func stageTone(st protocol.IssueStageKind) components.TagTone {
	switch st {
	case protocol.IssueStageKindWorking:
		return components.TagToneWait
	case protocol.IssueStageKindStuck, protocol.IssueStageKindAsking:
		return components.TagToneBad
	case protocol.IssueStageKindReviewing:
		return components.TagToneInfo
	case protocol.IssueStageKindDone:
		return components.TagToneOk
	default:
		return components.TagToneNeutral
	}
}

func checkTone(st protocol.ProjectCheckStatus) components.TagTone {
	switch st {
	case protocol.ProjectCheckStatusPassed:
		return components.TagToneOk
	case protocol.ProjectCheckStatusFailed:
		return components.TagToneBad
	default:
		return components.TagToneWait
	}
}

func normalizeBoardStatus(st protocol.IssueStatus) protocol.IssueStatus {
	switch st {
	case protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress,
		protocol.IssueStatusInReview, protocol.IssueStatusDone, protocol.IssueStatusCanceled:
		return st
	case protocol.IssueStatus("queued"):
		return protocol.IssueStatusTodo
	default:
		return protocol.IssueStatusBacklog
	}
}

func boolLabel(v bool, t, f string) string {
	if v {
		return t
	}
	return f
}
