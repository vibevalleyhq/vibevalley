package views

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type boardStatusColumn struct {
	Status  protocol.IssueStatus
	TitleZh string
	TitleEn string
	Tone    components.TagTone
}

var boardColumns = []boardStatusColumn{
	{Status: protocol.IssueStatusBacklog, TitleZh: "需求池", TitleEn: "Backlog", Tone: components.TagToneNeutral},
	{Status: protocol.IssueStatusTodo, TitleZh: "待办", TitleEn: "Todo", Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusInProgress, TitleZh: "进行中", TitleEn: "In Progress", Tone: components.TagToneInfo},
	{Status: protocol.IssueStatusInReview, TitleZh: "待验收", TitleEn: "In Review", Tone: components.TagToneWait},
	{Status: protocol.IssueStatusDone, TitleZh: "已完成", TitleEn: "Done", Tone: components.TagToneOk},
	{Status: protocol.IssueStatusCanceled, TitleZh: "已取消", TitleEn: "Canceled", Tone: components.TagToneBad},
}

func boardColumnTitle(s *shell.Shell, col boardStatusColumn) string {
	return s.L(col.TitleZh, col.TitleEn)
}

func issueStatusLabel(s *shell.Shell, st protocol.IssueStatus) string {
	for _, c := range boardColumns {
		if c.Status == st {
			return boardColumnTitle(s, c)
		}
	}
	return string(st)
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

func (w *Workbench) triggerNewIssue(s *shell.Shell) {
	if s == nil {
		return
	}
	if s.Toasts != nil {
		s.Toasts.Push(time.Now(), s.L("新工单", "New Issue"), s.L("新建工单草稿已打开 (快捷键 C)", "New issue composer ready (shortcut C)"), components.TagToneInfo, 2500*time.Millisecond)
	}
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
	scope := w.BoardScope
	repoFilter := w.BoardRepoFilter
	filterOpen := w.BoardFilterOpen
	showClosed := w.BoardShowClosed
	selectedID := w.SelectedIssueID
	drag := w.Drag
	w.mu.RUnlock()
	if mode == "" {
		mode = "kanban"
	}
	if scope == "" {
		scope = "all"
	}

	query := strings.TrimSpace(strings.ToLower(w.BoardFilter.Get()))
	filtered := filterBoardIssuesScoped(board.Issues, query, scope, repoFilter)

	issueByID := make(map[protocol.IssueId]protocol.Issue, len(board.Issues))
	for _, iss := range board.Issues {
		issueByID[iss.Id] = iss
	}

	activeFilterCount := 0
	if scope != "all" {
		activeFilterCount++
	}
	if repoFilter != "" {
		activeFilterCount++
	}

	myui.Column().
		Label("board-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Single clean 44px Papertrails toolbar matching live VDP issues-board-light.png.
			components.Toolbar(p, func() {
				myui.Box().Style(style.Width(216), style.NoShrink(true)).Children(func() {
					components.SearchField(w.BoardFilter, s.L("搜索工单", "Filter issues..."), p)
				})

				filterBg := p.Page
				filterIconCol := p.Muted
				if filterOpen || activeFilterCount > 0 {
					filterBg = p.Selected
					filterIconCol = p.Accent
				}
				myui.ButtonBase().
					Label("Filter").
					Style(
						style.Direction(style.Horizontal),
						style.Height(28),
						style.PaddingX(10),
						style.Gap(6),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(filterBg),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						w.mu.Lock()
						w.BoardFilterOpen = !w.BoardFilterOpen
						w.mu.Unlock()
						s.Bump()
					}).
					Children(func() {
						components.Icon("filter", 14, filterIconCol)
						myui.Text(s.L("筛选", "Filter")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
						if activeFilterCount > 0 {
							countPill(activeFilterCount, p)
						}
					})
			}, func() {
				segmentedTabs([]labeledSegment{
					{ID: "kanban", Display: s.L("看板", "Board"), TestLabel: "Kanban"},
					{ID: "list", Display: s.L("列表", "List"), TestLabel: "List"},
					{ID: "schedule", Display: s.L("甘特图", "Schedule"), TestLabel: "Schedule"},
					{ID: "calendar", Display: s.L("日历", "Calendar"), TestLabel: "Calendar"},
				}, mode, false, func(next string) {
					w.mu.Lock()
					w.BoardMode = next
					w.mu.Unlock()
					s.Bump()
				}, p)

				dispBg := p.Page
				if showClosed {
					dispBg = p.Selected
				}
				myui.ButtonBase().
					Label("Display").
					Style(
						style.Direction(style.Horizontal),
						style.Height(28),
						style.PaddingX(10),
						style.Gap(6),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(dispBg),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						w.mu.Lock()
						w.BoardShowClosed = !w.BoardShowClosed
						w.mu.Unlock()
						s.Bump()
					}).
					Children(func() {
						components.Icon("settings", 14, p.Muted)
						myui.Text(s.L("显示", "Display")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})

				components.IconButton("refresh", s.L("刷新工单", "Refresh board"), false, p).OnClick(func() {
					s.Bump()
				})
				components.IconButton("sidebarRight", s.L("切换分屏", "Toggle split pane"), s.SplitPaneOpen, p).OnClick(func() {
					s.SplitPaneOpen = !s.SplitPaneOpen
					s.Bump()
				})

				components.ActionButtonWithIcon("add", s.L("新工单", "New Issue"), components.ButtonPrimary, p).OnClick(func() {
					w.triggerNewIssue(s)
				})
			})

			if filterOpen {
				w.renderBoardFilterBar(s, p, board, scope, repoFilter)
			}

			if drag.Phase != DragIdle {
				w.renderBoardDragBanner(s, p, drag)
			}

			myui.Row().
				Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
				Children(func() {
					switch mode {
					case "list":
						w.renderBoardList(s, p, board, filtered, issueByID, selectedID)
					case "schedule":
						w.renderBoardSchedule(s, p, board, filtered, selectedID)
					case "calendar":
						w.renderBoardCalendar(s, p, board, filtered, selectedID)
					default:
						w.renderBoardKanban(s, p, board, filtered, issueByID, selectedID, drag, showClosed)
					}
					if selectedID != "" {
						if iss := findIssueByID(board.Issues, selectedID); iss != nil {
							w.renderIssueDetailDrawer(s, p, board, iss)
						}
					}
				})
		})
}

func (w *Workbench) renderBoardFilterBar(s *shell.Shell, p components.Palette, board *protocol.BoardSlice, scope, repoFilter string) {
	repos := collectBoardRepos(board.Issues)
	myui.Row().
		Label("board-filter-bar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(7),
			style.Gap(10),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			segmentedTabs([]labeledSegment{
				{ID: "all", Display: s.L("全部", "All"), TestLabel: "Scope All"},
				{ID: "active", Display: s.L("活跃", "Active"), TestLabel: "Scope Active"},
				{ID: "backlog", Display: s.L("需求池", "Backlog"), TestLabel: "Scope Backlog"},
				{ID: "closed", Display: s.L("已结束", "Closed"), TestLabel: "Scope Closed"},
			}, scope, false, func(next string) {
				w.mu.Lock()
				w.BoardScope = next
				w.mu.Unlock()
				s.Bump()
			}, p)

			if len(repos) > 0 {
				myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line))
				for _, rp := range repos {
					repoName := rp
					active := repoFilter == repoName
					bg := p.Elevated
					fg := p.Muted
					border := p.ShellBorder
					if active {
						bg = p.OkSoft
						fg = p.OkInk
						border = p.Accent.Alpha(0.4)
					}
					myui.ButtonBase().Label("repo-filter-"+repoName).Style(
						style.Height(24),
						style.PaddingX(8),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.SM),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Cursor(style.CursorPointer),
					).OnClick(func() {
						w.mu.Lock()
						if w.BoardRepoFilter == repoName {
							w.BoardRepoFilter = ""
						} else {
							w.BoardRepoFilter = repoName
						}
						w.mu.Unlock()
						s.Bump()
					}).Children(func() {
						myui.Text(repoName).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(500),
							style.TextColor(fg),
							style.NoWrap(true),
						)
					})
				}
			}
		})
}

func (w *Workbench) renderBoardDragBanner(s *shell.Shell, p components.Palette, drag BoardDragState) {
	phaseText := s.L("拖拽中", "Dragging")
	if drag.Phase == DragDropTarget {
		phaseText = fmt.Sprintf("%s: %s", s.L("释放目标", "Drop target"), issueStatusLabel(s, drag.HoverStatus))
	}
	myui.Row().
		Label("board-drag-banner").
		Style(
			style.PaddingX(16),
			style.PaddingY(7),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.WarnSoft),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Wheat.Alpha(0.45)),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("moveUp", 14, p.WarnInk)
				myui.Text(fmt.Sprintf("%s · %s (%s)", phaseText, drag.IssueID, issueStatusLabel(s, drag.FromStatus))).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.WarnInk),
				)
			})
			components.ActionButton(s.L("取消拖拽", "Cancel Drag"), components.ButtonSecondary, p).OnClick(func() {
				w.CancelIssueDrag(s)
			})
		})
}

func (w *Workbench) renderBoardKanban(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	issueByID map[protocol.IssueId]protocol.Issue,
	selectedID protocol.IssueId,
	drag BoardDragState,
	showClosed bool,
) {
	grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
	for _, iss := range issues {
		col := normalizeBoardStatus(iss.Status)
		grouped[col] = append(grouped[col], iss)
	}

	// Match live VDP issues-board-light.png: show the 4 active working columns at full width
	// by default, expanding to all 6 lanes when Display->Closed is enabled or dragging.
	visibleCols := boardColumns[:4]
	if showClosed || drag.Phase != DragIdle {
		visibleCols = boardColumns
	}

	// Primary empty lane gets the full Papertrails lined EmptyCard illustration (Todo first).
	var primaryEmpty protocol.IssueStatus
	if len(grouped[protocol.IssueStatusTodo]) == 0 {
		primaryEmpty = protocol.IssueStatusTodo
	} else {
		for _, col := range visibleCols {
			if len(grouped[col.Status]) == 0 {
				primaryEmpty = col.Status
				break
			}
		}
	}

	myui.Box().
		Label("board-kanban").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16, 12, 16, 12)).
		Children(func() {
			myui.Row().
				Style(style.Grow(1), style.Height(style.Percent(100)), style.Gap(10), style.Align(style.Stretch)).
				Children(func() {
					for _, col := range visibleCols {
						colStatus := col.Status
						colIssues := grouped[colStatus]
						isDropHover := drag.Phase == DragDropTarget && drag.HoverStatus == colStatus
						colAttrs := []style.Attr{
							style.Grow(1),
							style.MinWidth(180),
							style.Height(style.Percent(100)),
							style.Radius(components.DefaultRadii.XL),
							style.Background(p.Side),
							style.Padding(10),
							style.Gap(6),
						}
						if isDropHover {
							colAttrs = append(colAttrs,
								style.Background(p.Selected),
								style.BorderWidth(1.5),
								style.BorderColor(p.Accent),
							)
						}

						myui.Column().
							Label("board-col-" + string(colStatus)).
							Style(colAttrs...).
							Children(func() {
								// Column header: status ring + title + muted count pill (TSX LaneHeader: h-[22px] gap-1.5 px-1)
								myui.Row().Style(
									style.Height(22),
									style.PaddingX(4),
									style.Align(style.Center),
									style.Justify(style.SpaceBetween),
									style.Gap(6),
								).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										statusMark(colStatus, 14, p)
										myui.Text(boardColumnTitle(s, col)).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(600),
											style.TextColor(p.Ink),
											style.NoWrap(true),
										)
										countPill(len(colIssues), p)
									})
									if drag.Phase != DragIdle && drag.FromStatus != colStatus {
										myui.Row().Style(style.Gap(4)).Children(func() {
											components.ActionButton("Hover "+col.TitleEn, components.ButtonGhost, p).OnClick(func() {
												w.HoverIssueDrag(s, colStatus)
											})
											components.ActionButton("Drop "+col.TitleEn, components.ButtonPrimary, p).OnClick(func() {
												w.HoverIssueDrag(s, colStatus)
												w.DropIssueDrag(s, colStatus)
											})
										})
									}
								})

								components.ScrollContainer(p, func() {
									myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
										if len(colIssues) == 0 {
											if colStatus == primaryEmpty {
												components.EmptyCard(
													s.L(col.TitleZh+"还是空的", col.TitleEn+" is empty"),
													s.L("选好仓库和角色就能派发，或由外部 Agent 认领推进。", "Pick a repo and agent to dispatch, or let an external agent claim it."),
													s.L("新工单", "New Issue"),
													"C",
													func() { w.triggerNewIssue(s) },
													p,
												)
											} else {
												myui.Row().Style(style.Width(style.Percent(100)), style.PaddingY(32), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
													myui.Box().Style(style.Width(32), style.Height(1), style.Radius(999), style.Background(p.Line))
												})
											}
										}
										for i := range colIssues {
											iss := colIssues[i]
											w.renderBoardIssueCard(
												s, p, board, iss, issueByID,
												iss.Id == selectedID,
												drag.Phase != DragIdle && drag.IssueID == iss.Id,
											)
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
	issueByID map[protocol.IssueId]protocol.Issue,
	selected bool,
	isDragging bool,
) {
	cardBg := p.Elevated
	border := p.Line
	if selected {
		cardBg = p.Selected
		border = p.Accent
	} else if isDragging {
		border = p.Wheat
	}

	issID := iss.Id
	attrs := []style.Attr{
		style.Direction(style.Vertical),
		style.Align(style.Start),
		style.Width(style.Percent(100)),
		style.Radius(components.DefaultRadii.LG),
		style.Background(cardBg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Padding(10, 12, 10, 12),
		style.Gap(6),
		style.Cursor(style.CursorPointer),
		style.Hover(style.BorderColor(p.LineStrong), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise})),
	}

	dateLabel := issueCompactDate(iss, board)
	hasProgress := iss.Acceptance != nil && iss.Acceptance.Total > 0
	liveLabel, liveBg, liveBorder, liveFg := issueLiveStatusChip(s, iss, p)
	hasMetaRow := liveLabel != "" || hasProgress || dateLabel != ""

	var parentNum string
	if iss.Parent != nil && *iss.Parent != "" {
		if parentIss, ok := issueByID[*iss.Parent]; ok && parentIss.Number > 0 {
			parentNum = fmt.Sprintf("#%d", parentIss.Number)
		} else {
			parentNum = *iss.Parent
		}
	}
	var blockerNum string
	if len(iss.BlockedBy) > 0 {
		bid := iss.BlockedBy[0]
		if bIss, ok := issueByID[bid]; ok && bIss.Number > 0 {
			blockerNum = fmt.Sprintf("#%d", bIss.Number)
		} else {
			blockerNum = string(bid)
		}
	}
	hasAgent := iss.AssignedAgent != nil && *iss.AssignedAgent != ""
	hasOwner := iss.Owner != nil && iss.Owner.Id != "" && (!hasAgent || iss.Owner.Id != *iss.AssignedAgent)
	hasBottomRow := parentNum != "" || blockerNum != "" || len(iss.Tags) > 0 || hasAgent || hasOwner

	// TSX CardView.tsx:134-135: only show loud PriorityMark for urgent/high.
	showPriority := iss.Priority == protocol.PriorityUrgent || iss.Priority == protocol.PriorityHigh

	myui.ButtonBase().
		Label(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).
		Style(attrs...).
		OnClick(func() {
			w.mu.Lock()
			w.SelectedIssueID = issID
			w.mu.Unlock()
			s.Bump()
		}).
		Children(func() {
			// Row 1: #N · repo on left | PriorityBars on right (TSX CardView.tsx:254-265)
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4)).Children(func() {
					myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
						style.NoWrap(true),
					)
					if iss.Repo != nil && *iss.Repo != "" {
						myui.Text("·").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
						myui.Text(*iss.Repo).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
					}
				})
				if showPriority {
					components.PriorityBars(string(iss.Priority), p)
				}
			})

			// Row 2: Crisp 13px issue title (TSX CardView.tsx:268: text-sm leading-[19px] font-medium text-ink)
			myui.Text(iss.Title).Style(
				style.Width(style.Percent(100)),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.LineHeight(1.46),
				style.TextColor(p.Ink),
			)

			// Row 3: Live status chip + ProgressRing + Calendar date
			if hasMetaRow {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
					if liveLabel != "" {
						liveChip := myui.Row().Style(
							style.NoShrink(true),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.SM),
							style.Background(liveBg),
							style.BorderWidth(1),
							style.BorderColor(liveBorder),
							style.PaddingX(6),
							style.PaddingY(1),
						).Children(func() {
							myui.Text(liveLabel).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(liveFg),
								style.NoWrap(true),
							)
						})
						_ = liveChip
					}
					if hasProgress {
						done := int(iss.Acceptance.Passed + iss.Acceptance.NotApplicable)
						components.ProgressRing(done, int(iss.Acceptance.Total), p)
					}
					if dateLabel != "" {
						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
							components.Icon("calendar", 10, p.Muted)
							myui.Text(dateLabel).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(400),
								style.TextColor(p.Faint),
								style.NoWrap(true),
							)
						})
					}
				})
			}

			// Row 4: Parent / Blocker / Tags on left | Real AgentAvatar(s) on bottom-right (TSX CardView.tsx:385-419)
			if hasBottomRow {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.End), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
						if parentNum != "" {
							softChip("> "+parentNum, p.Side, p.Line, p.Muted, "", p.Muted)
						}
						if blockerNum != "" {
							softChip(blockerNum, p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk, "lock", p.WarnInk)
						}
						maxTags := 3
						if parentNum != "" || blockerNum != "" {
							maxTags = 2
						}
						shownTags := min(len(iss.Tags), maxTags)
						for i := range shownTags {
							softChip(iss.Tags[i], p.Side, p.Line, p.Muted, "", p.Muted)
						}
						if len(iss.Tags) > shownTags {
							softChip(fmt.Sprintf("+%d", len(iss.Tags)-shownTags), p.Side, p.Line, p.Faint, "", p.Faint)
						}
					})
					if hasAgent || hasOwner {
						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
							if hasOwner {
								components.AgentAvatar(iss.Owner.Id, string(iss.Owner.Kind), 16, p)
							}
							if hasAgent {
								components.AgentAvatar(*iss.AssignedAgent, "worker", 18, p)
							}
						})
					}
				})
			}

			// Optional media preview badge when BoardSummary carries one.
			if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Preview != nil {
				previewLabel := s.L("媒体预览", "Media Preview")
				if summary.Preview.IsCompare {
					previewLabel = s.L("对比预览", "Compare Preview")
				} else if summary.Preview.Url != nil && *summary.Preview.Url != "" {
					previewLabel = *summary.Preview.Url
				}
				softChip(previewLabel, p.Side, p.Line, p.Muted, "image", p.Muted)
			}
		})
}

func (w *Workbench) renderBoardList(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	issueByID map[protocol.IssueId]protocol.Issue,
	selectedID protocol.IssueId,
) {
	grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
	for _, iss := range issues {
		st := normalizeBoardStatus(iss.Status)
		grouped[st] = append(grouped[st], iss)
	}

	myui.Column().
		Label("board-list").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
					if len(issues) == 0 {
						components.EmptyCard(
							s.L("没有匹配的工单", "No matching issues"),
							s.L("调整搜索词或筛选条件，或新建一张工单。", "Adjust search or filters, or create a new issue."),
							s.L("新工单", "New Issue"),
							"C",
							func() { w.triggerNewIssue(s) },
							p,
						)
						return
					}
					for _, col := range boardColumns {
						colIssues := grouped[col.Status]
						if len(colIssues) == 0 {
							continue
						}
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.PaddingX(4)).Children(func() {
								statusMark(col.Status, 14, p)
								myui.Text(boardColumnTitle(s, col)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12.5),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								countPill(len(colIssues), p)
							})
							myui.Column().Style(
								style.Width(style.Percent(100)),
								style.Radius(10),
								style.Background(p.Card),
								style.BorderWidth(1),
								style.BorderColor(p.ShellBorder),
								style.Overflow(style.Clip),
							).Children(func() {
								for i, iss := range colIssues {
									if i > 0 {
										components.Divider(p)
									}
									issID := iss.Id
									bg := style.Transparent
									if issID == selectedID {
										bg = p.Selected
									}
									dt := issueCompactDate(iss, board)
									myui.ButtonBase().
										Label("list-row-"+issID).
										Style(
											style.Direction(style.Horizontal),
											style.Width(style.Percent(100)),
											style.Height(40),
											style.PaddingX(12),
											style.Gap(10),
											style.Align(style.Center),
											style.Background(bg),
											style.Hover(style.Background(p.Hover)),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											w.mu.Lock()
											w.SelectedIssueID = issID
											w.mu.Unlock()
											s.Bump()
										}).
										Children(func() {
											components.PriorityBars(string(iss.Priority), p)
											myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
												style.Width(36),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11.5),
												style.TextColor(p.Faint),
												style.NoWrap(true),
											)
											myui.Text(iss.Title).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											if iss.Repo != nil && *iss.Repo != "" {
												softChip(*iss.Repo, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
											}
											if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
												components.ProgressRing(int(iss.Acceptance.Passed+iss.Acceptance.NotApplicable), int(iss.Acceptance.Total), p)
											}
											if dt != "" {
												myui.Text(dt).Style(
													style.Font(components.DefaultTypography.Mono),
													style.FontSize(11),
													style.TextColor(p.Faint),
													style.NoWrap(true),
												)
											}
											if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
												components.AgentAvatar(*iss.AssignedAgent, "worker", 20, p)
											}
										})
								}
							})
						})
					}
					_ = issueByID
				})
			})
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
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("calendar", 15, p.Accent)
				myui.Text(s.L("甘特图与排期", "Schedule Timeline")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.Scheduled), s.L("已排期", "scheduled")), p)
				components.PillBadge(fmt.Sprintf("%d %s", len(sched.UnscheduledIds), s.L("未排期", "unscheduled")), p)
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
						components.EmptyCard(
							s.L("当前排期为空", "No scheduled issues"),
							s.L("给工单加上开始或截止日期后会自动出现在时间线上。", "Add start or due dates to place issues on the timeline."),
							"", "", nil, p,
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
	bg := p.Card
	border := p.ShellBorder
	if selected {
		bg = p.Selected
		border = p.Accent
	}
	dateText := s.L("未排期", "Unscheduled")
	barColor := p.Accent
	if span != nil {
		dateText = fmt.Sprintf("%s → %s (%dd)", formatShortDay(span.StartMs), formatShortDay(span.EndMs), span.DurationDays)
		if span.Overdue {
			barColor = p.Berry
		} else if iss.Status == protocol.IssueStatusInProgress {
			barColor = p.Water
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
		dateText = startStr + " → " + dueStr
	}

	myui.ButtonBase().
		Label("schedule-row-"+iss.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Padding(10, 12, 10, 12),
			style.Gap(12),
			style.Align(style.Center),
			style.Radius(10),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Hover(style.BorderColor(p.LineStrong)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.mu.Lock()
			w.SelectedIssueID = issID
			w.mu.Unlock()
			s.Bump()
		}).
		Children(func() {
			statusMark(normalizeBoardStatus(iss.Status), 14, p)
			myui.Text(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).Style(
				style.Width(240),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
			components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
			myui.Box().Style(style.Grow(1), style.Height(8), style.Radius(4), style.Background(p.Well)).Children(func() {
				myui.Box().Style(style.Width(style.Percent(58)), style.Height(8), style.Radius(4), style.Background(barColor))
			})
			myui.Text(dateText).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
		})
}

func (w *Workbench) renderBoardCalendar(
	s *shell.Shell,
	p components.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	byDay := make(map[string][]protocol.Issue)
	var dayKeys []string
	var unscheduled []protocol.Issue
	for _, iss := range issues {
		d := issueCompactDate(iss, board)
		if d == "" {
			unscheduled = append(unscheduled, iss)
			continue
		}
		if _, ok := byDay[d]; !ok {
			dayKeys = append(dayKeys, d)
		}
		byDay[d] = append(byDay[d], iss)
	}
	slices.Sort(dayKeys)

	myui.Column().
		Label("board-calendar").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("calendar", 15, p.Accent)
				myui.Text(s.L("工单日历", "Issue Calendar")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.PillBadge(fmt.Sprintf("%d %s", len(dayKeys), s.L("天有排期", "scheduled days")), p)
			})

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					if len(dayKeys) == 0 && len(unscheduled) == 0 {
						components.EmptyCard(s.L("日历暂无排期工单", "Calendar is empty"), "", "", "", nil, p)
						return
					}
					for _, dk := range dayKeys {
						dayIssues := byDay[dk]
						myui.Column().Style(
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Gap(8),
							style.Radius(10),
							style.Background(p.Well),
						).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								components.Icon("calendar", 12.5, p.Accent)
								myui.Text(dk).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								countPill(len(dayIssues), p)
							})
							for _, iss := range dayIssues {
								issID := iss.Id
								border := p.ShellBorder
								if issID == selectedID {
									border = p.Accent
								}
								myui.ButtonBase().Label("cal-item-"+issID).Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Padding(8, 10, 8, 10),
									style.Gap(8),
									style.Align(style.Center),
									style.Radius(8),
									style.Background(p.Card),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
								).OnClick(func() {
									w.mu.Lock()
									w.SelectedIssueID = issID
									w.mu.Unlock()
									s.Bump()
								}).Children(func() {
									statusMark(normalizeBoardStatus(iss.Status), 13, p)
									myui.Text(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).Style(
										style.Grow(1),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
										style.NoWrap(true),
									)
									if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
										components.AgentAvatar(*iss.AssignedAgent, "worker", 18, p)
									}
								})
							}
						})
					}
					if len(unscheduled) > 0 {
						myui.Text(fmt.Sprintf("%s (%d)", s.L("未设置日期的工单", "Unscheduled issues"), len(unscheduled))).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
						)
					}
				})
			})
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
			style.Width(372),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
			style.Padding(16),
			style.Gap(12),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					statusMark(normalizeBoardStatus(iss.Status), 14, p)
					myui.Text(fmt.Sprintf("#%d", iss.Number)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12),
						style.FontWeight(600),
						style.TextColor(p.Muted),
					)
					components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					issID := iss.Id
					issStatus := iss.Status
					components.IconButton("moveUp", "Drag "+iss.Id, false, p).OnClick(func() {
						w.BeginIssueDrag(s, issID, issStatus)
					})
					components.IconButton("close", s.L("关闭详情", "Close Issue Detail"), false, p).OnClick(func() {
						w.mu.Lock()
						w.SelectedIssueID = ""
						w.mu.Unlock()
						s.Bump()
					})
				})
			})

			myui.Text(iss.Title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(15),
				style.FontWeight(600),
				style.LineHeight(1.4),
				style.TextColor(p.Ink),
			)

			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.PriorityBars(string(iss.Priority), p)
				if iss.Repo != nil && *iss.Repo != "" {
					softChip(*iss.Repo, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
				}
				if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
					myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						components.AgentAvatar(*iss.AssignedAgent, "worker", 18, p)
						myui.Text(*iss.AssignedAgent).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
					})
				}
			})

			if len(iss.Tags) > 0 {
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					for _, tg := range iss.Tags {
						softChip(tg, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
					}
				})
			}

			components.Divider(p)

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
					desc := strings.TrimSpace(iss.Description)
					if desc != "" {
						myui.Text(desc).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.LineHeight(1.5),
							style.TextColor(p.Ink),
						)
					}

					// Status Moves
					moves := iss.Moves
					if len(moves) == 0 {
						for _, col := range boardColumns[:4] {
							if col.Status != iss.Status {
								moves = append(moves, protocol.IssueMoveOption{To: col.Status, Does: protocol.IssueMoveTrack})
							}
						}
					}
					myui.Column().Style(style.Gap(6)).Children(func() {
						myui.Text(s.L("流转状态", "Move Status")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(600),
							style.TextColor(p.Muted),
						)
						myui.Row().Style(style.Gap(6)).Children(func() {
							limit := min(len(moves), 3)
							for i := range limit {
								mv := moves[i]
								target := mv.To
								issID := iss.Id
								components.ActionButton(issueStatusLabel(s, target), components.ButtonSecondary, p).OnClick(func() {
									w.MoveIssueStatus(s, issID, target)
								})
							}
						})
					})

					// Acceptance progress bar
					if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
						acc := iss.Acceptance
						pct := float32(acc.Passed) / float32(acc.Total) * 100.0
						myui.Column().Label("issue-acceptance-progress").Style(
							style.Gap(6),
							style.Padding(10),
							style.Radius(8),
							style.Background(p.Well),
						).Children(func() {
							myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
								myui.Text(s.L("验收进度", "Acceptance")).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								myui.Text(fmt.Sprintf("%d/%d", acc.Passed, acc.Total)).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11),
									style.TextColor(p.Muted),
								)
							})
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(6), style.Radius(3), style.Background(p.Line)).Children(func() {
								myui.Box().Style(style.Width(style.Percent(pct)), style.Height(6), style.Radius(3), style.Background(p.Accent))
							})
						})
					}

					// Open Findings
					if len(iss.Findings) > 0 {
						myui.Column().Label("issue-findings").Style(style.Gap(6)).Children(func() {
							myui.Text(fmt.Sprintf("%s (%d)", s.L("审阅发现", "Findings"), len(iss.Findings))).Style(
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
									components.Tag(boolLabel(f.Resolved, s.L("已解决", "resolved"), s.L("待处理", "open")), tone, p)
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
						myui.Column().Label("issue-questions").Style(style.Gap(6)).Children(func() {
							myui.Text(fmt.Sprintf("%s (%d)", s.L("待确认问题", "Questions"), len(iss.Questions))).Style(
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
						myui.Column().Label("issue-delivery-evidence").Style(style.Gap(6)).Children(func() {
							myui.Text(s.L("交付证据", "Delivery Evidence")).Style(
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
						components.ActionButtonWithIcon("notes", s.L("打开关联笔记", "Open Body Note"), components.ButtonSecondary, p).OnClick(func() {
							s.Navigate("/notes/" + noteID)
						})
					}
					_ = board
				})
			})
		})
}

func issueLiveStatusChip(s *shell.Shell, iss protocol.Issue, p components.Palette) (string, style.Color, style.Color, style.Color) {
	switch iss.Stage.State {
	case protocol.IssueStageKindWorking:
		return s.L("执行中", "Working"), p.InfoSoft, p.Water.Alpha(0.24), p.InfoInk
	case protocol.IssueStageKindAsking:
		return s.L("等你拍板", "Asking"), p.WarnSoft, p.Wheat.Alpha(0.35), p.WarnInk
	case protocol.IssueStageKindStuck:
		return s.L("受阻", "Stuck"), p.BadSoft, p.Berry.Alpha(0.3), p.Berry
	default:
		return "", style.Transparent, style.Transparent, style.Transparent
	}
}

func issueCompactDate(iss protocol.Issue, board *protocol.BoardSlice) string {
	if iss.DueAt != nil && int64(*iss.DueAt) > 0 {
		return formatShortDay(int64(*iss.DueAt))
	}
	if iss.StartAt != nil && int64(*iss.StartAt) > 0 {
		return formatShortDay(int64(*iss.StartAt))
	}
	if board != nil {
		if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Schedule != nil && summary.Schedule.EndMs > 0 {
			return formatShortDay(summary.Schedule.EndMs)
		}
	}
	return ""
}

func collectBoardRepos(issues []protocol.Issue) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, iss := range issues {
		if iss.Repo == nil || *iss.Repo == "" {
			continue
		}
		if _, ok := seen[*iss.Repo]; !ok {
			seen[*iss.Repo] = struct{}{}
			out = append(out, *iss.Repo)
		}
	}
	slices.Sort(out)
	return out
}

func filterBoardIssuesScoped(issues []protocol.Issue, query, scope, repoFilter string) []protocol.Issue {
	out := make([]protocol.Issue, 0, len(issues))
	for _, iss := range issues {
		if repoFilter != "" && (iss.Repo == nil || *iss.Repo != repoFilter) {
			continue
		}
		st := normalizeBoardStatus(iss.Status)
		switch scope {
		case "active":
			if st != protocol.IssueStatusTodo && st != protocol.IssueStatusInProgress && st != protocol.IssueStatusInReview {
				continue
			}
		case "backlog":
			if st != protocol.IssueStatusBacklog {
				continue
			}
		case "closed":
			if st != protocol.IssueStatusDone && st != protocol.IssueStatusCanceled {
				continue
			}
		}
		if query != "" {
			matches := strings.Contains(strings.ToLower(iss.Title), query) ||
				strings.Contains(strings.ToLower(iss.Description), query) ||
				strings.Contains(strings.ToLower(iss.Id), query) ||
				strings.Contains(fmt.Sprintf("#%d", iss.Number), query) ||
				(iss.Repo != nil && strings.Contains(strings.ToLower(*iss.Repo), query)) ||
				(iss.AssignedAgent != nil && strings.Contains(strings.ToLower(*iss.AssignedAgent), query))
			if !matches {
				for _, tg := range iss.Tags {
					if strings.Contains(strings.ToLower(tg), query) {
						matches = true
						break
					}
				}
			}
			if !matches {
				continue
			}
		}
		out = append(out, iss)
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

func statusTone(st protocol.IssueStatus) components.TagTone {
	switch st {
	case protocol.IssueStatusDone:
		return components.TagToneOk
	case protocol.IssueStatusCanceled:
		return components.TagToneBad
	case protocol.IssueStatusInReview:
		return components.TagToneWait
	case protocol.IssueStatusInProgress, protocol.IssueStatusTodo:
		return components.TagToneInfo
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
