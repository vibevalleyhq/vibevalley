package board

import (
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

type boardListRowKind uint8

const (
	boardListRowEmpty boardListRowKind = iota
	boardListRowGroupHeader
	boardListRowIssue
	boardListRowOlderLink
)

type boardListRow struct {
	key        string
	kind       boardListRowKind
	groupKey   string
	groupTitle string
	status     protocol.IssueStatus
	totalCount int
	issue      *protocol.Issue
	board      *protocol.BoardSlice
	look       bizboard.BoardLook
	rowH       float32
	selected   bool
	isFirst    bool
	isLast     bool
	hidden     int
	totalHint  string
	canToggle  bool
	sig        boardListRowSig
}

type boardListRowSig struct {
	key        string
	kind       boardListRowKind
	groupTitle string
	status     protocol.IssueStatus
	totalCount int
	rowH       float32
	selected   bool
	isFirst    bool
	isLast     bool
	hidden     int
	totalHint  string
	canToggle  bool
	issueSig   boardLaneRowSig
}

func boardListRowEqual(a, b boardListRow) bool {
	return a.sig == b.sig
}

func (pg *Page) buildBoardListRows(s *shell.Shell, ex *boardExtraState) []boardListRow {
	snap := pg.snapshotBoardRender(s, ex)
	issues, issueByID := pg.effectiveBoardSnap(s, snap.board)
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	cfg := ext.displayConfig
	pulse := ext.pulseFilter
	look := ps.look
	showOlder := make(map[protocol.IssueStatus]bool, len(ps.showOlderClosed))
	maps.Copy(showOlder, ps.showOlderClosed)
	pg.extraMu.Unlock()

	unfiltered := pg.isBoardUnfiltered(cfg, pulse, look)
	issues = applyDisplayFilters(issues, cfg, pulse, time.Now().UnixMilli())
	issues = applyBoardLookFiltersAndOrder(issues, look)

	groupKey := cfg.GroupBy
	if look.GroupBy == "none" && look.Grouping != "" && groupKey == "status" {
		switch look.Grouping {
		case "repo":
			groupKey = "repo"
		case "agent":
			groupKey = "assignee"
		case "none":
			groupKey = "none"
		}
	}
	var groups []boardIssueGroup
	if groupKey == "none" {
		groups = []boardIssueGroup{{Key: "all", Title: locales.CommonAll(), Issues: issues}}
	} else {
		groups = groupBoardIssues(s, issues, groupKey)
	}

	rowH := float32(40)
	if look.Density == "compact" {
		rowH = 32
	}

	if len(issues) == 0 {
		k := "empty"
		return []boardListRow{{
			key:  k,
			kind: boardListRowEmpty,
			sig:  boardListRowSig{key: k, kind: boardListRowEmpty},
		}}
	}

	rows := make([]boardListRow, 0, len(issues)+len(groups)*2)
	for _, grp := range groups {
		colIssues := grp.Issues
		inGroup := len(colIssues)
		if inGroup == 0 {
			continue
		}
		displayTotal := inGroup
		if grp.Status != "" {
			displayTotal = laneDisplayTotal(snap.board, grp.Status, inGroup, unfiltered)
		}
		hiddenOlder := 0
		if grp.Status != "" && isClosedIssueStatus(grp.Status) && inGroup > olderClosedVisibleLimit && !showOlder[grp.Status] {
			hiddenOlder = inGroup - olderClosedVisibleLimit
			colIssues = colIssues[:olderClosedVisibleLimit]
		}

		hdrKey := "group:" + grp.Key
		rows = append(rows, boardListRow{
			key:        hdrKey,
			kind:       boardListRowGroupHeader,
			groupKey:   grp.Key,
			groupTitle: grp.Title,
			status:     grp.Status,
			totalCount: displayTotal,
			sig: boardListRowSig{
				key:        hdrKey,
				kind:       boardListRowGroupHeader,
				groupTitle: grp.Title,
				status:     grp.Status,
				totalCount: displayTotal,
			},
		})

		for i := range colIssues {
			issCopy := colIssues[i]
			k := "issue:" + grp.Key + ":" + string(issCopy.Id)
			sel := issCopy.Id == snap.selectedID || pg.isBoardIssueFocused(issCopy.Id)
			isFirst := i == 0
			isLast := i == len(colIssues)-1
			issSig := buildIssueRowSig(issCopy, snap.board, issueByID, look)
			rows = append(rows, boardListRow{
				key:      k,
				kind:     boardListRowIssue,
				issue:    &issCopy,
				board:    snap.board,
				look:     look,
				rowH:     rowH,
				selected: sel,
				isFirst:  isFirst,
				isLast:   isLast,
				sig: boardListRowSig{
					key:      k,
					kind:     boardListRowIssue,
					rowH:     rowH,
					selected: sel,
					isFirst:  isFirst,
					isLast:   isLast,
					issueSig: issSig,
				},
			})
		}

		totalHint := ""
		if grp.Status != "" && isClosedIssueStatus(grp.Status) {
			totalHint = closedTotalHint(s, inGroup, displayTotal)
		}
		canToggleOlder := grp.Status != "" && isClosedIssueStatus(grp.Status) && (hiddenOlder > 0 || (showOlder[grp.Status] && inGroup > olderClosedVisibleLimit))
		if canToggleOlder || totalHint != "" {
			okKey := "older:" + grp.Key
			rows = append(rows, boardListRow{
				key:       okKey,
				kind:      boardListRowOlderLink,
				status:    grp.Status,
				hidden:    hiddenOlder,
				totalHint: totalHint,
				canToggle: canToggleOlder,
				sig: boardListRowSig{
					key:       okKey,
					kind:      boardListRowOlderLink,
					status:    grp.Status,
					hidden:    hiddenOlder,
					totalHint: totalHint,
					canToggle: canToggleOlder,
				},
			})
		}
	}
	return rows
}

func (pg *Page) renderBoardListPersistent(s *shell.Shell, p design.Palette, ex *boardExtraState) {
	rowsMemo := myui.NewMemoFunc(func() []boardListRow {
		return pg.buildBoardListRows(s, ex)
	}, func(a, b []boardListRow) bool {
		return slices.EqualFunc(a, b, boardListRowEqual)
	})

	listEl := myui.List(rowsMemo, func(r boardListRow) string {
		return r.key
	}, func(r boardListRow, _ myui.ListRow) {
		switch r.kind {
		case boardListRowEmpty:
			design.EmptyCard(
				locales.BoardNoMatchingIssues(),
				locales.BoardAdjustSearchOrFilters(),
				"", "", nil,
				p,
			)
		case boardListRowGroupHeader:
			myui.Row().
				Label("list-group-"+r.groupKey).
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Center),
					style.Gap(6),
					style.Padding(12, 4, 6, 4),
				).
				Children(func() {
					if r.status != "" {
						bizboard.StatusMark(string(r.status), 14, p)
					}
					myui.Text(r.groupTitle).Style(
						design.FontSans(),
						style.FontSize(12),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Ink),
					)
					design.CountPill(strconv.Itoa(r.totalCount), false, p)
				})
		case boardListRowIssue:
			if r.issue == nil {
				return
			}
			iss := *r.issue
			issID := iss.Id
			bg := p.Card
			if r.selected {
				bg = p.Selected
			}
			dt := issueCompactDate(iss, r.board)
			myui.Box().Style(style.Width(style.Percent(100)), style.PaddingBottom(3)).Children(func() {
				myui.ButtonBase().
					Label("list-row-"+issID).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Height(r.rowH),
						style.PaddingX(12),
						style.Gap(10),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(p.ShellBorder),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						pg.SelectIssue(s, issID)
					}).
					Children(func() {
						if r.look.Fields.Shown("priority") {
							design.PriorityBars(string(iss.Priority), p)
						}
						if r.look.Fields.Shown("number") {
							myui.Textf("#%d", iss.Number).Style(
								style.Width(36),
								design.FontMono(),
								style.FontSize(11),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						myui.Text(iss.Title).Style(
							style.Grow(1),
							style.MinWidth(0),
							design.FontSans(),
							style.FontSize(13),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						if r.look.Fields.Shown("repo") && iss.Repo != nil && *iss.Repo != "" {
							design.Tag(*iss.Repo, design.TagToneNeutral, p)
						}
						if r.look.Fields.Shown("progress") && iss.Acceptance != nil && iss.Acceptance.Total > 0 {
							design.ProgressRing(int(iss.Acceptance.Passed+iss.Acceptance.NotApplicable), int(iss.Acceptance.Total), p)
						}
						if r.look.Fields.Shown("dates") && dt != "" {
							myui.Text(dt).Style(
								design.FontMono(),
								style.FontSize(11),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						if r.look.Fields.Shown("agent") && iss.Owner != nil && iss.Owner.Id != "" {
							role := "worker"
							if iss.Owner.Kind == protocol.ActorRefKindUser {
								role = "user"
							}
							design.AgentAvatar(iss.Owner.Id, role, 20, p)
						}
					})
			})
		case boardListRowOlderLink:
			grpStatus := r.status
			var onClick func()
			if r.canToggle {
				onClick = func() {
					pg.extraMu.Lock()
					pSt := ensureBoardParityLocked(ex)
					pSt.showOlderClosed[grpStatus] = !pSt.showOlderClosed[grpStatus]
					pg.extraMu.Unlock()
					ex.bumpChrome(s)
				}
			}
			myui.Box().Style(style.Width(style.Percent(100)), style.PaddingY(6)).Children(func() {
				bizboard.OlderLink(p, bizboard.OlderLinkProps{
					Hidden:    r.hidden,
					TotalHint: r.totalHint,
					OnClick:   onClick,
				})
			})
		}
	}).
		EstimatedRowHeight(40).
		Overscan(6).
		Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
		)
	listEl.Element.TrackScroll(s.ScrollState("board:list"))
}

func (pg *Page) renderBoardSchedule(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	_ []protocol.Issue,
	selectedID protocol.IssueId,
) {
	pg.renderBoardTimelineGantt(s, p, board, selectedID)
}

func (pg *Page) renderBoardCalendar(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	issues []protocol.Issue,
	selectedID protocol.IssueId,
) {
	pg.renderBoardCalendarGrid(s, p, pg.ensureExtra(), board, issues, selectedID)
}
