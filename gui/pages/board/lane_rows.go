package board

import (
	"fmt"
	"strings"

	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
	if iss.AssignedAgent != nil {
		sig.assignedAgent = *iss.AssignedAgent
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
	return uxText(
		s,
		fmt.Sprintf("已载入最近 %d / 共 %d 条", inWindow, displayTotal),
		fmt.Sprintf("Showing %d recent of %d total", inWindow, displayTotal),
	)
}
