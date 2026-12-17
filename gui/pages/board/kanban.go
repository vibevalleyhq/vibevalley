package board

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type boardLaneRowKind uint8

const (
	boardLaneRowEmptyPrimary boardLaneRowKind = iota
	boardLaneRowEmptyMinimal
	boardLaneRowFiltered
	boardLaneRowDropGhost
	boardLaneRowIssue
	boardLaneRowOlderLink
)

type boardLaneRow struct {
	key        string
	kind       boardLaneRowKind
	cardGap    float32
	issue      *protocol.Issue
	board      *protocol.BoardSlice
	issueByID  *map[protocol.IssueId]protocol.Issue
	selected   bool
	isDragging bool
	dragged    *protocol.Issue
	hidden     int
	totalHint  string
	canToggle  bool
	sig        boardLaneRowSig
}

const (
	boardPadX    float32 = 12
	boardLaneGap float32 = 10
	boardLaneMin float32 = 288
	boardLaneMax float32 = 340
)

// boardLaneWidth mirrors legacy dragFsm.ts:boardLaneWidth so all 6 lanes keep a fixed,
// consistent width without shrinking or jumping during drag, hover, or display toggles.
func boardLaneWidth(availableWidth float32, laneCount int) float32 {
	if availableWidth <= 0 {
		return boardLaneMin
	}
	if laneCount <= 1 {
		w := float32(math.Floor(float64(availableWidth)))
		return min(boardLaneMax, max(boardLaneMin, w))
	}
	gaps := float32(laneCount-1) * boardLaneGap
	if availableWidth >= float32(laneCount)*boardLaneMin+gaps {
		w := float32(math.Floor(float64((availableWidth - gaps) / float32(laneCount))))
		return min(boardLaneMax, w)
	}
	for cols := laneCount - 1; cols >= 2; cols-- {
		cand := float32(math.Floor(float64((availableWidth - float32(cols-1)*boardLaneGap) / float32(cols))))
		if cand >= boardLaneMin {
			return min(boardLaneMax, cand)
		}
	}
	return boardLaneMin
}

// LaneStats computes total and blocked/stuck issue counts for a Kanban lane (#007).
func LaneStats(issues []protocol.Issue, status protocol.IssueStatus) (total int, blocked int) {
	for _, iss := range issues {
		if normalizeBoardStatus(iss.Status) != status {
			continue
		}
		total++
		if len(iss.BlockedBy) > 0 || iss.Stage.State == protocol.IssueStageKindStuck {
			blocked++
		}
	}
	return total, blocked
}

// LaneRuleTooltip formats the flow rule tooltip with total and blocked counts for a Kanban lane (#007).
func LaneRuleTooltip(s *shell.Shell, status protocol.IssueStatus, total, blocked int) string {
	var rule string
	switch status {
	case protocol.IssueStatusBacklog:
		rule = s.Text("需求池：待细化或排期的想法与工单，拖拽到「待办」即可进入开发队列", "Backlog: unscheduled ideas. Drag to Todo when ready.")
	case protocol.IssueStatusTodo:
		rule = s.Text("待办队列：已明确验收标准，随时可派发给 Agent 或在 Projects 开工", "Todo: refined issues ready to dispatch or start in Projects.")
	case protocol.IssueStatusInProgress:
		rule = s.Text("进行中（建议 WIP <= 5）：正在开发或由 Agent 执行中，完成后流转至「待验收」", "In Progress (WIP <= 5): active work moving to In Review.")
	case protocol.IssueStatusInReview:
		rule = s.Text("待验收：等待人工检查 Diff、测试证据并点击「通过验收」或「要求修改」", "In Review: awaiting human review to Accept or Request Changes.")
	case protocol.IssueStatusDone:
		rule = s.Text("已完成：验收通过的交付成果，将纳入晨间简报与交付复盘统计", "Done: accepted deliveries included in Digest and Retro.")
	case protocol.IssueStatusCanceled:
		rule = s.Text("已取消：不再推进的工单，支持 Cmd+Z 或撤销恢复原列", "Canceled: stopped work. Supports Cmd+Z or Undo toast.")
	default:
		rule = string(status)
	}
	if blocked > 0 {
		return fmt.Sprintf("%s (%s: %d, %s: %d)", rule, s.Text("总数", "Total"), total, s.Text("阻塞", "Blocked"), blocked)
	}
	return fmt.Sprintf("%s (%s: %d)", rule, s.Text("总数", "Total"), total)
}

func (pg *Page) isBoardIssueFocused(id protocol.IssueId) bool {
	if id == "" {
		return false
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	focused := ex.kb.FocusedID
	pg.extraMu.Unlock()
	return focused == id
}

func renderBoardDropGhost(s *shell.Shell, p design.Palette, col boardStatusColumn, dragged protocol.Issue) {
	bizboard.DropGhost(p, bizboard.DropGhostProps{
		StatusKey:   string(col.Status),
		ColumnTitle: boardColumnTitle(s, col),
		IssueNumber: dragged.Number,
		IssueTitle:  dragged.Title,
		RenderStatusMark: func() {
			bizboard.StatusMark(string(col.Status), 12, p)
		},
	})
}

func (pg *Page) renderBoardKanbanPersistent(s *shell.Shell, p design.Palette, ex *boardExtraState, hideClosed bool) {
	visibleCols := boardColumns
	if hideClosed {
		visibleCols = boardColumns[:4]
	}
	availW := float32(960)
	if c := myui.Current(); c != nil {
		if sz := c.Size().Peek(); sz.Width > 0 {
			railW := float32(76)
			if sz.Width < 640 {
				railW = 68
			}
			availW = max(240, sz.Width-railW-boardPadX*2)
		}
	}
	laneWidth := boardLaneWidth(availW, len(visibleCols))
	scroll := s.ScrollState("board:kanban:x")
	myui.Column().Style(style.Grow(1), style.Height(style.Fill), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		myui.Box().Label("board-kanban").
			TrackScroll(scroll).
			Style(
				style.Grow(1),
				style.MinHeight(0),
				style.MinWidth(0),
				style.Overflow(style.ScrollX),
				style.Padding(16, boardPadX, 16, boardPadX),
			).
			Children(func() {
				myui.Row().
					Style(
						style.Height(style.Percent(100)),
						style.MinHeight(0),
						style.Gap(boardLaneGap),
						style.Align(style.Stretch),
					).
					Children(func() {
						for _, colSpec := range visibleCols {
							col := colSpec
							colStatus := col.Status
							myui.Column().
								Label("board-col-"+string(colStatus)).
								Style(
									style.Width(laneWidth),
									style.MinWidth(laneWidth),
									style.MaxWidth(laneWidth),
									style.NoShrink(true),
									style.MinHeight(0),
									style.Height(style.Percent(100)),
									style.Radius(design.DefaultRadii.XL),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(style.Transparent),
									style.Padding(10),
									style.Gap(6),
								).
								OnDragOver(func(_ boardCardDrag, over bool) {
									pg.setBoardPointerHoverLane(s, colStatus, over)
								}).
								OnDrop(func(d boardCardDrag, _ myui.Point) {
									pg.clearBoardPointerDrag(s)
									pg.MoveOrPlaceIssue(s, d.ID, protocol.IssueStatus(d.From), colStatus, "")
								}).
								Children(func() {
									myui.Dynamic(func() {
										snap := pg.snapshotBoardRender(s, ex)
										pg.renderBoardKanbanLaneHeader(s, p, col, snap)
									})
									pg.renderBoardKanbanLaneList(s, p, ex, col, visibleCols)
								})
						}
					})
			})
		// Keep paging controls outside the scroll viewport so the last cards remain clickable.
		myui.Show(func() bool { return scroll.MaxX() > 0 }, func() {
			myui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.PaddingX(boardPadX), style.PaddingBottom(6), style.Align(style.Center)).Children(func() {
				myui.Show(func() bool { return scroll.X() > 0 }, func() {
					design.ActionButtonWithIcon("back", s.Text("返回首列", "First column"), design.ButtonSecondary, p).Label("board-first-column").OnClick(func() { scroll.ScrollTo(0, 0) })
				})
				myui.Box().Style(style.Grow(1))
				myui.DynamicOn(func() int { return int(math.Ceil(float64((scroll.MaxX() - scroll.X()) / (laneWidth + boardLaneGap)))) }, func(count int) {
					if count <= 0 {
						return
					}
					label := boardColumnTitle(s, visibleCols[max(0, len(visibleCols)-count)])
					if count > 1 {
						label += fmt.Sprintf(" +%d", count-1)
					}
					label += " →"
					design.ActionButton(label, design.ButtonSecondary, p).Label("board-more-columns").OnClick(func() {
						// Advance one viewport at a time on narrow windows.
						step := max(laneWidth+boardLaneGap, float32(math.Floor(float64((availW+boardLaneGap)/(laneWidth+boardLaneGap))))*(laneWidth+boardLaneGap))
						scroll.ScrollTo(min(scroll.MaxX(), scroll.X()+step), 0)
					})
				})
			})
		})
	})
}

func (pg *Page) renderBoardKanbanLaneHeader(s *shell.Shell, p design.Palette, col boardStatusColumn, snap boardRenderSnap) {
	colStatus := col.Status
	filtered, _ := pg.effectiveBoardSnap(s, snap.board)
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	look := ps.look
	pg.extraMu.Unlock()
	filtered = applyDisplayFilters(filtered, cfg, pulse, time.Now().UnixMilli())
	filtered = applyBoardLookFiltersAndOrder(filtered, look)
	total, blocked := LaneStats(filtered, colStatus)
	displayTotal := laneDisplayTotal(snap.board, colStatus, total, pg.isBoardUnfiltered(cfg, pulse, look))
	tip := LaneRuleTooltip(s, colStatus, displayTotal, blocked)

	myui.Row().
		Label("board-lane-header-"+string(colStatus)).
		Tooltip(tip).
		Style(style.Height(24), style.PaddingX(4), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(5), style.MinWidth(0)).Children(func() {
				bizboard.StatusMark(string(colStatus), 14, p)
				design.EllipsisText(boardColumnTitle(s, col),
					design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
				design.CountPill(fmt.Sprintf("%d", displayTotal), false, p)
				if blocked > 0 {
					myui.Row().
						Label("board-lane-blocked-"+string(colStatus)).
						Tooltip(s.Text(fmt.Sprintf("%d 个工单处于阻塞或卡住状态", blocked), fmt.Sprintf("%d blocked or stuck issues", blocked))).
						Style(style.NoShrink(true), style.Align(style.Center), style.Gap(3), style.Height(18), style.PaddingX(5),
							style.Radius(design.DefaultRadii.Full), style.Background(p.BadSoft), style.BorderWidth(1), style.BorderColor(p.Berry.Alpha(0.35))).
						Children(func() {
							design.Icon("lock", 9.5, p.Berry)
							myui.Textf("%d", blocked).Style(
								design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Berry), style.SingleLine(true))
						})
				}
			})
			if snap.drag.Phase != DragIdle && snap.drag.FromStatus != colStatus {
				myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
					design.ActionButton("Hover "+col.EnLabel, design.ButtonGhost, p).OnClick(func() { pg.HoverIssueDrag(s, colStatus) })
					design.ActionButton("Drop "+col.EnLabel, design.ButtonPrimary, p).OnClick(func() {
						pg.HoverIssueDrag(s, colStatus)
						pg.DropIssueDrag(s, colStatus)
					})
				})
				return
			}
			if colStatus != protocol.IssueStatusCanceled && len(snap.board.Issues) > 0 && !pg.CreateOpen() {
				design.IconButton("add", s.Text("在此列新建工单", "New issue in "+col.EnLabel), false, p).
					Key("board-lane-add-" + string(colStatus)).
					OnClick(func() { pg.TriggerNewIssueInLane(s, colStatus) })
			}
		})
}

func (pg *Page) buildBoardKanbanLaneRows(
	s *shell.Shell,
	ex *boardExtraState,
	col boardStatusColumn,
	visibleCols []boardStatusColumn,
) []boardLaneRow {
	snap := pg.snapshotBoardRender(s, ex)
	colStatus := col.Status
	effectiveFiltered, effectiveByID := pg.effectiveBoardSnap(s, snap.board)
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	look := ps.look
	showOlder := ps.showOlderClosed[colStatus]
	pg.extraMu.Unlock()

	pointerDragActive := snap.drag.Pointer && snap.drag.Phase != DragIdle
	pointerDragID := snap.drag.IssueID
	hoverLane := snap.drag.HoverStatus
	hoverBeforeID := snap.drag.HoverBeforeID

	effectiveFiltered = applyDisplayFilters(effectiveFiltered, cfg, pulse, time.Now().UnixMilli())
	effectiveFiltered = applyBoardLookFiltersAndOrder(effectiveFiltered, look)
	grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
	for _, iss := range effectiveFiltered {
		st := normalizeBoardStatus(iss.Status)
		grouped[st] = append(grouped[st], iss)
	}
	var primaryEmpty protocol.IssueStatus
	if len(grouped[protocol.IssueStatusTodo]) == 0 {
		primaryEmpty = protocol.IssueStatusTodo
	} else {
		for _, c := range visibleCols {
			if len(grouped[c.Status]) == 0 {
				primaryEmpty = c.Status
				break
			}
		}
	}
	var draggedIss protocol.Issue
	hasDragged := false
	if pointerDragActive && pointerDragID != "" {
		draggedIss, hasDragged = effectiveByID[pointerDragID]
	} else if snap.drag.Phase != DragIdle && snap.drag.IssueID != "" {
		draggedIss, hasDragged = effectiveByID[snap.drag.IssueID]
	}
	colIssues := grouped[colStatus]
	inWindow := len(colIssues)
	displayTotal := laneDisplayTotal(snap.board, colStatus, inWindow, pg.isBoardUnfiltered(cfg, pulse, look))
	hiddenOlder := 0
	if isClosedIssueStatus(colStatus) && inWindow > olderClosedVisibleLimit && !showOlder {
		hiddenOlder = inWindow - olderClosedVisibleLimit
		colIssues = colIssues[:olderClosedVisibleLimit]
	}
	showLaneEndGhost := hasDragged &&
		((pointerDragActive && hoverLane == colStatus && hoverBeforeID == "") ||
			(snap.drag.Phase == DragDropTarget && snap.drag.HoverStatus == colStatus))

	cardGap := float32(8)
	if look.Density == "compact" {
		cardGap = 4
	}
	rows := make([]boardLaneRow, 0, len(colIssues)+3)
	if len(colIssues) == 0 && !showLaneEndGhost {
		kind := boardLaneRowEmptyMinimal
		hidden := 0
		for _, issue := range effectiveByID {
			if normalizeBoardStatus(issue.Status) == colStatus {
				hidden++
			}
		}
		switch {
		case hidden > 0:
			kind = boardLaneRowFiltered
		case len(effectiveByID) > 0 && colStatus == primaryEmpty && !isClosedIssueStatus(colStatus):
			kind = boardLaneRowEmptyPrimary
		}
		k := fmt.Sprintf("empty:%s:%d:%d", colStatus, kind, hidden)
		rows = append(rows, boardLaneRow{key: k, kind: kind, hidden: hidden, sig: boardLaneRowSig{key: k, kind: kind, hidden: hidden}})
	}
	renderedBeforeGhost := false
	byIDPtr := &effectiveByID
	for i := range colIssues {
		iss := colIssues[i]
		if hasDragged && pointerDragActive && hoverLane == colStatus && hoverBeforeID == iss.Id && pointerDragID != iss.Id {
			dragCopy := draggedIss
			k := "ghost-before:" + string(iss.Id)
			rows = append(rows, boardLaneRow{
				key:     k,
				kind:    boardLaneRowDropGhost,
				cardGap: cardGap,
				dragged: &dragCopy,
				sig:     boardLaneRowSig{key: k, kind: boardLaneRowDropGhost, cardGap: cardGap, draggedID: dragCopy.Id},
			})
			renderedBeforeGhost = true
		}
		if pointerDragActive && pointerDragID == iss.Id {
			continue
		}
		issCopy := iss
		k := "issue:" + string(iss.Id)
		sel := iss.Id == snap.selectedID || pg.isBoardIssueFocused(iss.Id)
		drg := snap.drag.Phase != DragIdle && snap.drag.IssueID == iss.Id
		sig := buildIssueRowSig(issCopy, snap.board, effectiveByID, look)
		sig.key = k
		sig.kind = boardLaneRowIssue
		sig.cardGap = cardGap
		sig.selected = sel
		sig.isDragging = drg
		rows = append(rows, boardLaneRow{
			key:        k,
			kind:       boardLaneRowIssue,
			cardGap:    cardGap,
			issue:      &issCopy,
			board:      snap.board,
			issueByID:  byIDPtr,
			selected:   sel,
			isDragging: drg,
			sig:        sig,
		})
	}
	if showLaneEndGhost && !renderedBeforeGhost {
		dragCopy := draggedIss
		k := "ghost-end:" + string(colStatus)
		rows = append(rows, boardLaneRow{
			key:     k,
			kind:    boardLaneRowDropGhost,
			cardGap: cardGap,
			dragged: &dragCopy,
			sig:     boardLaneRowSig{key: k, kind: boardLaneRowDropGhost, cardGap: cardGap, draggedID: dragCopy.Id},
		})
	}
	totalHint := ""
	if isClosedIssueStatus(colStatus) {
		totalHint = closedTotalHint(s, inWindow, displayTotal)
	}
	canToggleOlder := isClosedIssueStatus(colStatus) && (hiddenOlder > 0 || (showOlder && inWindow > olderClosedVisibleLimit))
	if canToggleOlder || totalHint != "" {
		k := "older:" + string(colStatus)
		rows = append(rows, boardLaneRow{
			key:       k,
			kind:      boardLaneRowOlderLink,
			hidden:    hiddenOlder,
			totalHint: totalHint,
			canToggle: canToggleOlder,
			sig: boardLaneRowSig{
				key:       k,
				kind:      boardLaneRowOlderLink,
				hidden:    hiddenOlder,
				totalHint: totalHint,
				canToggle: canToggleOlder,
			},
		})
	}
	return rows
}

func (pg *Page) renderBoardKanbanLaneList(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	col boardStatusColumn,
	visibleCols []boardStatusColumn,
) {
	colStatus := col.Status
	rowsMemo := myui.NewMemoFunc(func() []boardLaneRow {
		return pg.buildBoardKanbanLaneRows(s, ex, col, visibleCols)
	}, func(a, b []boardLaneRow) bool {
		return slices.EqualFunc(a, b, boardLaneRowEqual)
	})

	laneList := myui.List(rowsMemo, func(r boardLaneRow) string {
		return r.key
	}, func(r boardLaneRow, _ myui.ListRow) {
		myui.Box().Style(style.Width(style.Percent(100)), style.PaddingBottom(r.cardGap)).Children(func() {
			switch r.kind {
			case boardLaneRowFiltered:
				design.Text(s.Text(fmt.Sprintf("本列无匹配，已隐藏 %d 张", r.hidden), fmt.Sprintf("No matches · %d hidden", r.hidden)), design.RoleMuted, p, style.PaddingY(16), style.PaddingX(8)).Label("board-filtered-" + string(colStatus))
			case boardLaneRowEmptyPrimary:
				design.Text(locales.BoardLaneEmpty(boardColumnTitle(s, col)), design.RoleMuted, p, style.Padding(12))
			case boardLaneRowEmptyMinimal:
				myui.Row().Style(style.Width(style.Percent(100)), style.PaddingY(32), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					myui.Box().Style(style.Width(32), style.Height(1), style.Radius(design.DefaultRadii.Full), style.Background(p.Line))
				})
			case boardLaneRowDropGhost:
				if r.dragged != nil {
					renderBoardDropGhost(s, p, col, *r.dragged)
				}
			case boardLaneRowIssue:
				if r.issue != nil && r.issueByID != nil {
					pg.renderBoardIssueCard(s, p, r.board, *r.issue, *r.issueByID, r.selected, r.isDragging)
				}
			case boardLaneRowOlderLink:
				var onClick func()
				if r.canToggle {
					onClick = func() {
						pg.extraMu.Lock()
						pSt := ensureBoardParityLocked(ex)
						pSt.showOlderClosed[colStatus] = !pSt.showOlderClosed[colStatus]
						pg.extraMu.Unlock()
						ex.bumpChrome(s)
					}
				}
				bizboard.OlderLink(p, bizboard.OlderLinkProps{
					Hidden:    r.hidden,
					TotalHint: r.totalHint,
					OnClick:   onClick,
				})
			}
		})
	}).
		EstimatedRowHeight(116).
		Overscan(4).
		Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
		)
	laneList.Element.TrackScroll(s.ScrollState("board:lane:" + string(colStatus)))
}

func projectActionLabel(iss protocol.Issue) string {
	if iss.Repo == nil || strings.TrimSpace(*iss.Repo) == "" {
		return locales.BoardChooseProject()
	}
	return locales.BoardBringToProjectChat()
}

func (pg *Page) renderBoardIssueCard(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	iss protocol.Issue,
	issueByID map[protocol.IssueId]protocol.Issue,
	selected bool,
	isDragging bool,
) {
	issID := iss.Id
	cardLane := normalizeBoardStatus(iss.Status)

	dateLabel := issueCompactDate(iss, board)
	hasProgress := iss.Acceptance != nil && iss.Acceptance.Total > 0
	var progressDone, progressTotal int
	if hasProgress {
		progressDone = int(iss.Acceptance.Passed + iss.Acceptance.NotApplicable)
		progressTotal = int(iss.Acceptance.Total)
	}
	var liveChip *bizboard.CardLiveChip
	if liveLabel, liveBg, liveBorder, liveFg := issueLiveStatusChip(s, iss, p); liveLabel != "" {
		liveChip = &bizboard.CardLiveChip{
			Label:  liveLabel,
			Bg:     liveBg,
			Border: liveBorder,
			Fg:     liveFg,
		}
	}

	var parentNum string
	if iss.Parent != nil && *iss.Parent != "" {
		if parentIss, ok := issueByID[*iss.Parent]; ok && parentIss.Number > 0 {
			parentNum = fmt.Sprintf("#%d", parentIss.Number)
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
	var repoName string
	if iss.Repo != nil {
		repoName = *iss.Repo
	}
	var ownerID, ownerKind string
	if iss.Owner != nil && iss.Owner.Id != "" {
		ownerID = iss.Owner.Id
		ownerKind = string(iss.Owner.Kind)
	}
	var previewLabel string
	if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Preview != nil {
		previewLabel = locales.BoardMediaPreview()
		if summary.Preview.IsCompare {
			previewLabel = locales.BoardComparePreview()
		} else if summary.Preview.Url != nil && *summary.Preview.Url != "" {
			previewLabel = *summary.Preview.Url
		}
	}

	showStart := cardLane == protocol.IssueStatusBacklog ||
		cardLane == protocol.IssueStatusTodo ||
		cardLane == protocol.IssueStatusInProgress
	issCopy := iss
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	look := ensureBoardParityLocked(ex).look
	pg.extraMu.Unlock()

	cardNum := iss.Number
	if !look.Fields.Shown("number") {
		cardNum = 0
	}
	cardPrio := string(iss.Priority)
	if !look.Fields.Shown("priority") {
		cardPrio = ""
	}
	if !look.Fields.Shown("repo") {
		repoName = ""
	}
	if !look.Fields.Shown("owner") {
		ownerID, ownerKind = "", ""
	}
	cardTags := iss.Tags
	if !look.Fields.Shown("tags") {
		cardTags = nil
	}
	if !look.Fields.Shown("dates") {
		dateLabel = ""
	}
	if !look.Fields.Shown("progress") {
		hasProgress = false
	}
	if !look.Fields.Shown("preview") {
		previewLabel = ""
	}

	bizboard.IssueCard(p, bizboard.IssueCardProps{
		ID:                  issID,
		LaneStatus:          string(cardLane),
		Number:              cardNum,
		Title:               iss.Title,
		Repo:                repoName,
		Priority:            cardPrio,
		Selected:            selected,
		IsDragging:          isDragging,
		LiveChip:            liveChip,
		HasProgress:         hasProgress,
		ProgressDone:        progressDone,
		ProgressTotal:       progressTotal,
		DateLabel:           dateLabel,
		ParentLabel:         parentNum,
		BlockerLabel:        blockerNum,
		Tags:                cardTags,
		ShowStartInProjects: showStart,
		StartLabel:          projectActionLabel(iss),
		OwnerID:             ownerID,
		OwnerKind:           ownerKind,
		PreviewLabel:        previewLabel,
		OnClick: func() {
			pg.SelectIssue(s, issID)
		},
		OnStartInProjects: func() {
			pg.StartIssueInProjects(s, issCopy)
		},
		OnDragging: func(active bool) {
			pg.setBoardPointerDragging(s, issID, active)
		},
		OnDragOver: func(_ bizboard.CardDrag, over bool) {
			pg.setBoardPointerHoverCard(s, cardLane, issID, over)
		},
		OnDrop: func(d bizboard.CardDrag) {
			pg.clearBoardPointerDrag(s)
			pg.MoveOrPlaceIssue(s, d.ID, protocol.IssueStatus(d.From), cardLane, issID)
		},
	})
}

func (pg *Page) renderBoardKanbanGrouped(s *shell.Shell, p design.Palette, ex *boardExtraState, groupBy string) {
	computeGroups := func() (boardRenderSnap, map[protocol.IssueId]protocol.Issue, []boardIssueGroup) {
		snap := pg.snapshotBoardRender(s, ex)
		effectiveFiltered, effectiveByID := pg.effectiveBoardSnap(s, snap.board)
		pg.extraMu.Lock()
		ext := ensureBoardExtLocked(ex)
		ps := ensureBoardParityLocked(ex)
		cfg := ext.displayConfig
		pulse := ext.pulseFilter
		look := ps.look
		pg.extraMu.Unlock()
		effectiveFiltered = applyDisplayFilters(effectiveFiltered, cfg, pulse, time.Now().UnixMilli())
		effectiveFiltered = applyBoardLookFiltersAndOrder(effectiveFiltered, look)
		return snap, effectiveByID, groupBoardIssues(s, effectiveFiltered, groupBy)
	}
	groupKeysMemo := myui.NewMemoFunc(func() []string {
		_, _, groups := computeGroups()
		keys := make([]string, len(groups))
		for i, grp := range groups {
			keys[i] = grp.Key
		}
		return keys
	}, slices.Equal)

	myui.Box().
		Label("board-kanban-grouped").
		TrackScroll(s.ScrollState("board:kanban-grouped:x:"+groupBy)).
		Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.MinWidth(0),
			style.Overflow(style.ScrollX),
			style.Padding(16, boardPadX, 16, boardPadX),
		).
		Children(func() {
			myui.Row().
				Style(style.Height(style.Percent(100)), style.MinHeight(0), style.Gap(boardLaneGap), style.Align(style.Stretch)).
				Children(func() {
					myui.For(groupKeysMemo, func(k string) string { return k }, func(groupKey string) {
						myui.Column().
							Label("board-group-col-"+groupKey).
							Style(
								style.Width(boardLaneMin),
								style.MinWidth(boardLaneMin),
								style.NoShrink(true),
								style.MinHeight(0),
								style.Height(style.Percent(100)),
								style.Radius(design.DefaultRadii.XL),
								style.Background(p.Side),
								style.Padding(10),
								style.Gap(8),
							).
							Children(func() {
								myui.Dynamic(func() {
									_, _, groups := computeGroups()
									var title string
									var count int
									for _, grp := range groups {
										if grp.Key == groupKey {
											title = grp.Title
											count = len(grp.Issues)
											break
										}
									}
									myui.Row().Style(style.Height(24), style.PaddingX(4), style.Align(style.Center), style.Gap(6)).Children(func() {
										design.EllipsisText(title, design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
										design.CountPill(fmt.Sprintf("%d", count), false, p)
									})
								})
								groupSV := design.ScrollContainer(p, func() {
									myui.Dynamic(func() {
										snap, effectiveByID, groups := computeGroups()
										var issues []protocol.Issue
										for _, grp := range groups {
											if grp.Key == groupKey {
												issues = grp.Issues
												break
											}
										}
										myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
											for _, iss := range issues {
												pg.renderBoardIssueCard(
													s, p, snap.board, iss, effectiveByID,
													iss.Id == snap.selectedID || pg.isBoardIssueFocused(iss.Id),
													false,
												)
											}
										})
									})
								})
								groupSV.TrackScroll(s.ScrollState("board:group-lane:" + groupBy + ":" + groupKey))
							})
					})
				})
		})
}

type boardLaneRowSig struct {
	key           string
	kind          boardLaneRowKind
	cardGap       float32
	selected      bool
	isDragging    bool
	hidden        int
	totalHint     string
	canToggle     bool
	draggedID     protocol.IssueId
	issueID       protocol.IssueId
	issueNum      int64
	issueStatus   protocol.IssueStatus
	issueTitle    string
	issuePriority protocol.Priority
	issueStage    protocol.IssueStageKind
	issueRepo     string
	parentNum     int64
	blockerLabel  string
	blockerCount  int
	assignedAgent string
	ownerID       string
	ownerKind     string
	dateLabel     string
	previewLabel  string
	progressDone  int
	progressTotal int
	tagsCount     int
	tagsFirst     string
	density       string
	fieldsMask    uint16
}

func boardLookFieldsMask(fields bizboard.IssueFieldVisibility) uint16 {
	var m uint16
	for i, k := range bizboard.IssueFieldKeys {
		if fields.Shown(k) {
			m |= 1 << uint(i)
		}
	}
	return m
}

func buildIssueRowSig(
	iss protocol.Issue,
	board *protocol.BoardSlice,
	issueByID map[protocol.IssueId]protocol.Issue,
	look bizboard.BoardLook,
) boardLaneRowSig {
	sig := boardLaneRowSig{
		issueID:       iss.Id,
		issueNum:      iss.Number,
		issueStatus:   normalizeBoardStatus(iss.Status),
		issueTitle:    iss.Title,
		issuePriority: iss.Priority,
		issueStage:    iss.Stage.State,
		blockerCount:  len(iss.BlockedBy),
		dateLabel:     issueCompactDate(iss, board),
		tagsCount:     len(iss.Tags),
		density:       look.Density,
		fieldsMask:    boardLookFieldsMask(look.Fields),
	}
	if iss.Repo != nil {
		sig.issueRepo = *iss.Repo
	}
	if iss.Parent != nil && *iss.Parent != "" {
		if pIss, ok := issueByID[*iss.Parent]; ok && pIss.Number > 0 {
			sig.parentNum = pIss.Number
		}
	}
	if len(iss.BlockedBy) > 0 {
		bid := iss.BlockedBy[0]
		if bIss, ok := issueByID[bid]; ok && bIss.Number > 0 {
			sig.blockerLabel = fmt.Sprintf("#%d", bIss.Number)
		} else {
			sig.blockerLabel = string(bid)
		}
	}
	if iss.Owner != nil {
		sig.ownerID = iss.Owner.Id
		sig.ownerKind = string(iss.Owner.Kind)
	}
	if iss.Acceptance != nil && iss.Acceptance.Total > 0 {
		sig.progressDone = int(iss.Acceptance.Passed + iss.Acceptance.NotApplicable)
		sig.progressTotal = int(iss.Acceptance.Total)
	}
	if len(iss.Tags) > 0 {
		sig.tagsFirst = iss.Tags[0]
	}
	if board != nil {
		if summary, ok := board.BoardSummary.ByIssue[iss.Id]; ok && summary.Preview != nil {
			if summary.Preview.IsCompare {
				sig.previewLabel = "compare"
			} else if summary.Preview.Url != nil {
				sig.previewLabel = *summary.Preview.Url
			} else {
				sig.previewLabel = "media"
			}
		}
	}
	return sig
}

func boardLaneRowEqual(a, b boardLaneRow) bool {
	return a.sig == b.sig
}

func (pg *Page) isBoardUnfiltered(cfg bizboard.DisplayConfig, pulse bizboard.PulseFilter, look bizboard.BoardLook) bool {
	pg.mu.RLock()
	scope := pg.Scope
	repoFilter := pg.RepoFilter
	pg.mu.RUnlock()
	if strings.TrimSpace(pg.Filter.Peek()) != "" {
		return false
	}
	if scope != "" && scope != "all" {
		return false
	}
	if repoFilter != "" {
		return false
	}
	if pulse != "" && pulse != bizboard.PulseAll {
		return false
	}
	if cfg.Hierarchy == "root" || look.Hierarchy == "top_level" || look.Hierarchy == "parents_only" {
		return false
	}
	return true
}

func laneDisplayTotal(board *protocol.BoardSlice, colStatus protocol.IssueStatus, inWindow int, unfiltered bool) int {
	if unfiltered && board != nil && board.TotalByStatus != nil {
		if dbTotal := int(board.TotalByStatus[colStatus]); dbTotal > inWindow {
			return dbTotal
		}
	}
	return inWindow
}

func closedTotalHint(s *shell.Shell, inWindow, displayTotal int) string {
	if displayTotal <= inWindow {
		return ""
	}
	return s.Text(
		fmt.Sprintf("已载入最近 %d / 共 %d 条", inWindow, displayTotal),
		fmt.Sprintf("Showing %d recent of %d total", inWindow, displayTotal),
	)
}
