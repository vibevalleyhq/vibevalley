package board

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (pg *Page) shiftIssueScheduleDays(s *state.App, iss protocol.Issue, deltaDays int64) {
	if s == nil || s.Bridge == nil || iss.Id == "" || deltaDays == 0 {
		return
	}
	const dayMs int64 = 86_400_000
	now := time.Now().UnixMilli()
	start := now
	if iss.StartAt != nil {
		start = int64(*iss.StartAt)
	} else if iss.CreatedAt > 0 {
		start = iss.CreatedAt
	}
	due := start + 2*dayMs
	if iss.DueAt != nil {
		due = int64(*iss.DueAt)
	}
	nextStart := protocol.JsNumber(start + deltaDays*dayMs)
	nextDue := protocol.JsNumber(due + deltaDays*dayMs)
	_, _ = s.Bridge.CallOptimistic(
		context.Background(),
		protocol.SliceKindBoard,
		fmt.Sprintf("board:sched:%s:%d", iss.Id, int64(nextStart)),
		fmt.Sprintf("Reschedule %s (%+dd)", iss.Id, deltaDays),
		protocol.EndpointIssueUpdate.Op(),
		protocol.IssueUpdateInput{
			Id:      string(iss.Id),
			StartAt: &nextStart,
			DueAt:   &nextDue,
		},
	)
	pg.ensureExtra().bumpAll(s)
}

func (pg *Page) fetchIssueMeta(s *state.App, issueID protocol.IssueId) (*protocol.IssueTimeline, *protocol.Changes) {
	var tlPtr *protocol.IssueTimeline
	if tl, err := state.CallRPC[protocol.IssueTimeline](context.Background(), s, protocol.EndpointIssueTimelineGet, protocol.IssueTimelineGetInput{Id: string(issueID)}); err == nil {
		tlPtr = &tl
	}
	var chPtr *protocol.Changes
	if ch, err := state.CallRPC[protocol.Changes](context.Background(), s, protocol.EndpointIssueDiffGet, protocol.IssueDiffGetInput{Id: string(issueID)}); err == nil {
		chPtr = &ch
	}
	return tlPtr, chPtr
}

func (pg *Page) ensureBoardCommentsLoaded(s *state.App, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !platform.IsAppRunning() {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if ex.commentsLoaded[issueID] || ex.commentsLoading[issueID] {
		pg.extraMu.Unlock()
		return
	}
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	ex.commentsLoading[issueID] = true
	tg := ex.tasks
	pg.extraMu.Unlock()

	tg.Go("board-comments-"+string(issueID), func(ctx context.Context) {
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		items, err := state.CallRPC[[]protocol.IssueComment](callCtx, s, protocol.EndpointIssueCommentList, protocol.IssueCommentListInput{Id: string(issueID)})
		pg.extraMu.Lock()
		delete(ex.commentsLoading, issueID)
		ex.commentsLoaded[issueID] = true
		if err == nil && len(items) > 0 {
			merged := make([]boardCommentItem, 0, len(items))
			for _, c := range items {
				author := strings.TrimSpace(c.Author.Id)
				if author == "" {
					author = "user"
				}
				merged = append(merged, boardCommentItem{
					Author: author,
					Text:   c.Body,
					At:     time.UnixMilli(c.CreatedAt),
				})
			}
			ex.localComments[issueID] = merged
		}
		pg.extraMu.Unlock()
		s.WakeFromBackground()
	})
}

func (pg *Page) ensureBoardIssueDetailsLoaded(s *state.App, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" || !platform.IsAppRunning() {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if ex.loadingMeta[issueID] {
		pg.extraMu.Unlock()
		return
	}
	_, hasTL := ex.timelineByIssue[issueID]
	_, hasDiff := ex.diffByIssue[issueID]
	if hasTL && hasDiff {
		pg.extraMu.Unlock()
		return
	}
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	ex.loadingMeta[issueID] = true
	tg := ex.tasks
	pg.extraMu.Unlock()

	tg.Go("board-issue-meta-"+string(issueID), func(_ context.Context) {
		tl, ch := pg.fetchIssueMeta(s, issueID)
		pg.extraMu.Lock()
		delete(ex.loadingMeta, issueID)
		if tl != nil {
			ex.timelineByIssue[issueID] = tl
		}
		if ch != nil {
			ex.diffByIssue[issueID] = ch
		}
		pg.extraMu.Unlock()
		if s.HasLiveWindow() {
			s.UpdateOnMain(func() { ex.bumpModalMeta(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

// LoadIssueDetails synchronously refreshes issue timeline and diff metadata for an issue.
func (pg *Page) LoadIssueDetails(s *state.App, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	ex := pg.ensureExtra()
	tl, ch := pg.fetchIssueMeta(s, issueID)
	pg.extraMu.Lock()
	if tl != nil {
		ex.timelineByIssue[issueID] = tl
	}
	if ch != nil {
		ex.diffByIssue[issueID] = ch
	}
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

// LoadBoardTriage refreshes pending backlog triage suggestions via issue.triage.list.
func (pg *Page) LoadBoardTriage(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	ex := pg.ensureExtra()
	if items, err := state.CallRPC[[]protocol.BacklogTriageSuggestion](context.Background(), s, protocol.EndpointIssueTriageList, struct{}{}); err == nil {
		pg.extraMu.Lock()
		ex.triageItems = items
		ex.triageLoaded = true
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
	}
}

func (pg *Page) scheduleBoardTriageLoad(s *state.App) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	if ex.triageLoaded || ex.triageLoading {
		pg.extraMu.Unlock()
		return
	}
	ex.triageLoading = true
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := ex.tasks
	pg.extraMu.Unlock()

	tg.Go("board-triage-list", func(_ context.Context) {
		items, err := state.CallRPC[[]protocol.BacklogTriageSuggestion](context.Background(), s, protocol.EndpointIssueTriageList, struct{}{})
		pg.extraMu.Lock()
		ex.triageLoading = false
		ex.triageLoaded = true
		if err == nil {
			ex.triageItems = items
		}
		pg.extraMu.Unlock()
		if s.HasLiveWindow() {
			s.UpdateOnMain(func() { ex.bumpChrome(s) })
		} else {
			s.WakeFromBackground()
		}
	})
}

// ConfirmBoardTriage applies a backlog triage suggestion via issue.triage.confirm.
func (pg *Page) ConfirmBoardTriage(s *state.App, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	_, err := s.Bridge.CallRaw(context.Background(), protocol.EndpointIssueTriageConfirm.Op(), protocol.BacklogTriageConfirmInput{Id: id})
	if err == nil {
		ex := pg.ensureExtra()
		pg.extraMu.Lock()
		ex.triageItems = filterOutTriage(ex.triageItems, id)
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
	}
}

// DismissBoardTriage dismisses a backlog triage suggestion via issue.triage.dismiss.
func (pg *Page) DismissBoardTriage(s *state.App, id string) {
	if s == nil || s.Bridge == nil || id == "" {
		return
	}
	_, err := s.Bridge.CallRaw(context.Background(), protocol.EndpointIssueTriageDismiss.Op(), protocol.BacklogTriageDismissInput{Id: id})
	if err == nil {
		ex := pg.ensureExtra()
		pg.extraMu.Lock()
		ex.triageItems = filterOutTriage(ex.triageItems, id)
		pg.extraMu.Unlock()
		ex.bumpChrome(s)
	}
}

// SwitchBoardMode preserves the selected/focused issue across Kanban/List/Schedule/Calendar switches & auto-scrolls (#028).
func (pg *Page) SwitchBoardMode(s *state.App, nextMode string) {
	if nextMode == "" {
		nextMode = "kanban"
	}
	ex := pg.ensureExtra()
	pg.mu.Lock()
	pg.Mode = nextMode
	sel := pg.SelectedIssueID
	pg.mu.Unlock()

	pg.extraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	targetID := sel
	if targetID == "" {
		targetID = ex.kb.FocusedID
	}
	if targetID == "" {
		targetID = ux.lastActiveIssueID
	}
	if targetID != "" {
		ex.kb.FocusedID = targetID
		ux.lastActiveIssueID = targetID
	}
	pg.extraMu.Unlock()

	if s != nil && targetID != "" && s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			filtered, _ := pg.effectiveBoardSnap(s, board)
			pg.scrollBoardModeToIssue(s, nextMode, board, filtered, targetID)
		}
	}
	ex.bumpChrome(s)
}

func (pg *Page) scrollBoardModeToIssue(s *state.App, mode string, board *protocol.BoardSlice, filtered []protocol.Issue, targetID protocol.IssueId) {
	if s == nil || targetID == "" || len(filtered) == 0 {
		return
	}
	switch mode {
	case "kanban":
		var targetLane protocol.IssueStatus
		for _, iss := range filtered {
			if iss.Id == targetID {
				targetLane = normalizeBoardStatus(iss.Status)
				break
			}
		}
		if targetLane == "" {
			return
		}
		laneIdx := 0
		for _, iss := range filtered {
			if normalizeBoardStatus(iss.Status) != targetLane {
				continue
			}
			if iss.Id == targetID {
				s.ScrollState("board:lane:"+string(targetLane)).ScrollTo(0, float32(laneIdx)*108)
				return
			}
			laneIdx++
		}
	case "list":
		grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
		for _, iss := range filtered {
			grouped[normalizeBoardStatus(iss.Status)] = append(grouped[normalizeBoardStatus(iss.Status)], iss)
		}
		y := float32(0)
		for _, col := range boardColumns {
			colIssues := grouped[col.Status]
			if len(colIssues) == 0 {
				continue
			}
			y += 28
			for _, iss := range colIssues {
				if iss.Id == targetID {
					s.ScrollState("board:list").ScrollTo(0, max(0, y-40))
					return
				}
				y += 40
			}
			y += 14
		}
	case "schedule":
		for i, iss := range filtered {
			if iss.Id == targetID {
				s.ScrollState("board:schedule").ScrollTo(0, float32(i)*56)
				return
			}
		}
	case "calendar":
		byDay := make(map[string][]protocol.Issue)
		var dayKeys []string
		for _, iss := range filtered {
			if d := issueCompactDate(iss, board); d != "" {
				if _, ok := byDay[d]; !ok {
					dayKeys = append(dayKeys, d)
				}
				byDay[d] = append(byDay[d], iss)
			}
		}
		slices.Sort(dayKeys)
		y := float32(0)
		for _, dk := range dayKeys {
			y += 32
			for _, iss := range byDay[dk] {
				if iss.Id == targetID {
					s.ScrollState("board:calendar").ScrollTo(0, max(0, y-32))
					return
				}
				y += 44
			}
			y += 16
		}
	}
}

func (pg *Page) activeBoardFilterTags(s *state.App) []string {
	var tags []string
	if pg.Filter != nil {
		if q := strings.TrimSpace(pg.Filter.Peek()); q != "" {
			tags = append(tags, uxText(s, "搜索: "+q, "Search: "+q))
		}
	}
	pg.mu.RLock()
	scope, repo := pg.Scope, pg.RepoFilter
	pg.mu.RUnlock()
	switch scope {
	case "active":
		tags = append(tags, locales.BoardActive())
	case "backlog":
		tags = append(tags, locales.BoardBacklog())
	case "closed":
		tags = append(tags, locales.BoardClosed())
	}
	if pulse := pg.PulseFilter(); pulse != "" && pulse != bizboard.PulseAll {
		tags = append(tags, bizboard.PulseLabel(pulse))
	}
	if repo != "" {
		tags = append(tags, uxText(s, "仓库: "+repo, "Repo: "+repo))
	}
	return tags
}

// ClearBoardFilters resets search query, scope, pulse, and repository filter in one click (#079).
func (pg *Page) ClearBoardFilters(s *state.App) {
	if pg.Filter != nil {
		pg.Filter.Set("")
	}
	pg.mu.Lock()
	pg.Scope = "all"
	pg.RepoFilter = ""
	pg.mu.Unlock()
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardExtLocked(ex).pulseFilter = bizboard.PulseAll
	pg.extraMu.Unlock()
	ex.bumpChrome(s)
}

// StartIssueInProjects opens a preview via URL routing. Only execution can change an issue's stage.
func (pg *Page) StartIssueInProjects(s *state.App, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	if sid := pg.ActiveSessionIDForIssue(s, iss.Id); sid != "" {
		s.NavigateFrom("/projects?session=" + url.QueryEscape(sid))
		return
	}
	q := url.Values{}
	q.Set("draft", BuildStartInProjectsPrompt(s, iss))
	if iss.Repo != nil && strings.TrimSpace(*iss.Repo) != "" {
		q.Set("repo", strings.TrimSpace(*iss.Repo))
	}
	s.NavigateFrom("/projects?" + q.Encode())
}
