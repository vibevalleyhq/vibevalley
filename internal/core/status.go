package core

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const KeepClosedIssues = 50

func isOnDuty(session protocol.Session) bool {
	return session.IsOrchestrator()
}

func IsHired(session protocol.Session) bool {
	return session.IsBoardWorker()
}

func IsFarmWorker(session protocol.Session) bool {
	return session.IsBoardWorker() || session.IsDirectTalker()
}

func sessionOf(state *protocol.SpaceState, id string) *protocol.Session {
	for i := range state.Sessions {
		if state.Sessions[i].Id == id {
			return &state.Sessions[i]
		}
	}
	return nil
}

func awaitsFeedback(issue *protocol.Issue, session *protocol.Session) bool {
	if session == nil {
		return false
	}
	return session.Phase.Tag == protocol.PhaseKindResting &&
		session.LastRun != nil &&
		session.LastRun.Outcome == protocol.OutcomeCompleted &&
		len(issue.Questions) == 0
}

func mkStage(state protocol.IssueStageKind, since *int64, lead *protocol.IssueAct, acts []protocol.IssueAction) protocol.IssueStage {
	return protocol.IssueStage{
		State: state,
		Since: since,
		Lead:  lead,
		Acts:  acts,
	}
}

func mkStuck(reason protocol.StuckReason, since *int64, lead protocol.IssueAct, acts []protocol.IssueAction) protocol.IssueStage {
	return protocol.IssueStage{
		State: protocol.IssueStageKindStuck,
		Since: since,
		Stuck: &reason,
		Lead:  &lead,
		Acts:  acts,
	}
}

func issueStageOf(t *protocol.Issue, session *protocol.Session, hasChildren bool) protocol.IssueStage {
	var last *protocol.LastRun
	if session != nil {
		last = session.LastRun
	}
	finishAct := protocol.IssueActComplete
	if t.Deliver == protocol.DeliverableAnswer {
		finishAct = protocol.IssueActAcknowledge
	}
	finish := protocol.IssueActionMove(finishAct, protocol.IssueStatusDone, protocol.ActWordsNone)
	closeAct := protocol.IssueActionMove(protocol.IssueActClose, protocol.IssueStatusCanceled, protocol.ActWordsNone)
	reopen := protocol.IssueActionMove(protocol.IssueActReopen, protocol.IssueStatusBacklog, protocol.ActWordsNone)
	if t.WasSent() {
		reopen = protocol.IssueActionMove(protocol.IssueActReopen, protocol.IssueStatusTodo, protocol.ActWordsRequired)
	}

	switch t.Status {
	case protocol.IssueStatusDone:
		return mkStage(protocol.IssueStageKindDone, t.ClosedAt, nil, []protocol.IssueAction{reopen})
	case protocol.IssueStatusCanceled:
		lead := protocol.IssueActReopen
		return mkStage(protocol.IssueStageKindCanceled, t.ClosedAt, &lead, []protocol.IssueAction{reopen})
	case protocol.IssueStatusBacklog:
		since := t.CreatedAt
		if t.Refining != nil {
			return mkStage(protocol.IssueStageKindDraft, &since, nil, []protocol.IssueAction{})
		}
		lead := protocol.IssueActStart
		return mkStage(protocol.IssueStageKindDraft, &since, &lead, []protocol.IssueAction{
			protocol.IssueActionMove(protocol.IssueActStart, protocol.IssueStatusTodo, protocol.ActWordsNone),
			closeAct,
		})
	case protocol.IssueStatusTodo:
		since := t.CreatedAt
		if t.QueuedAt != nil {
			since = *t.QueuedAt
		}
		return mkStage(protocol.IssueStageKindQueued, &since, nil, []protocol.IssueAction{closeAct})
	case protocol.IssueStatusInProgress:
		if awaitsFeedback(t, session) {
			var since *int64
			if last != nil {
				v := last.At
				since = &v
			}
			lead := protocol.IssueActTell
			return mkStage(protocol.IssueStageKindWorking, since, &lead, []protocol.IssueAction{
				protocol.IssueActionSay(protocol.IssueActTell),
				closeAct,
			})
		}
		if session != nil && session.Phase.Tag == protocol.PhaseKindWorking && session.Phase.Working != nil {
			p := session.Phase.Working
			if p.QuietSince != nil {
				q := *p.QuietSince
				return mkStuck(protocol.StuckReasonQuiet, &q, protocol.IssueActStop, []protocol.IssueAction{
					protocol.IssueActionStop(protocol.IssueActStop),
					protocol.IssueActionSay(protocol.IssueActTell),
					closeAct,
				})
			}
			since := p.Since
			return mkStage(protocol.IssueStageKindWorking, &since, nil, []protocol.IssueAction{
				protocol.IssueActionSay(protocol.IssueActTell),
				protocol.IssueActionStop(protocol.IssueActStop),
				closeAct,
			})
		}
		if last == nil && (t.LastRun == nil || t.LastRun.EndedAt == nil) {
			since := t.CreatedAt
			if t.LastRun != nil {
				since = t.LastRun.StartedAt
			}
			return mkStage(protocol.IssueStageKindWorking, &since, nil, []protocol.IssueAction{closeAct})
		}
		inReview := *t
		inReview.Status = protocol.IssueStatusInReview
		return issueStageOf(&inReview, session, hasChildren)
	case protocol.IssueStatusInReview:
		if session == nil && t.LastRun != nil {
			ended := protocol.OutcomeCompleted
			if t.LastRun.Outcome != nil {
				ended = *t.LastRun.Outcome
			}
			done := t.LastRun.EndedAt
			switch ended {
			case protocol.OutcomeFailed:
				return mkStuck(protocol.StuckReasonFailed, done, protocol.IssueActClose, []protocol.IssueAction{closeAct})
			case protocol.OutcomeInterrupted:
				return mkStuck(protocol.StuckReasonInterrupted, done, finishAct, []protocol.IssueAction{finish, closeAct})
			default:
				return mkStage(protocol.IssueStageKindReviewing, done, &finishAct, []protocol.IssueAction{finish, closeAct})
			}
		}
		var since *int64
		if last != nil {
			v := last.At
			since = &v
		}
		if t.Conflict != nil && t.Deliver == protocol.DeliverableChange {
			return mkStuck(protocol.StuckReasonConflict, since, protocol.IssueActResolve, []protocol.IssueAction{
				protocol.IssueActionMove(protocol.IssueActResolve, protocol.IssueStatusTodo, protocol.ActWordsNone),
				protocol.IssueActionSay(protocol.IssueActTell),
				closeAct,
			})
		}
		if len(t.Questions) > 0 {
			lead := protocol.IssueActAnswer
			return mkStage(protocol.IssueStageKindAsking, since, &lead, []protocol.IssueAction{
				protocol.IssueActionSay(protocol.IssueActAnswer),
				closeAct,
			})
		}
		if !hasChildren && session == nil && t.LastRun == nil {
			s := t.CreatedAt
			if t.ReviewedAt != nil {
				s = *t.ReviewedAt
			}
			return mkStage(protocol.IssueStageKindReviewing, &s, &finishAct, []protocol.IssueAction{finish, closeAct})
		}
		unread := t.Deliver == protocol.DeliverableAnswer && last != nil && last.Outcome == protocol.OutcomeCompleted && last.Answer == nil
		if (last != nil && last.Outcome == protocol.OutcomeFailed) || unread {
			return mkStuck(protocol.StuckReasonFailed, since, protocol.IssueActCure, []protocol.IssueAction{
				protocol.IssueActionMove(protocol.IssueActCure, protocol.IssueStatusTodo, protocol.ActWordsNone),
				protocol.IssueActionSay(protocol.IssueActTell),
				closeAct,
			})
		}
		if last != nil && last.Outcome == protocol.OutcomeInterrupted {
			return mkStuck(protocol.StuckReasonInterrupted, since, protocol.IssueActResume, []protocol.IssueAction{
				protocol.IssueActionMove(protocol.IssueActResume, protocol.IssueStatusTodo, protocol.ActWordsNone),
				finish,
				protocol.IssueActionSay(protocol.IssueActTell),
				closeAct,
			})
		}
		acts := []protocol.IssueAction{finish}
		if t.ReviewedAt == nil {
			acts = append(acts, protocol.IssueActionMove(protocol.IssueActReject, protocol.IssueStatusTodo, protocol.ActWordsRequired))
		}
		acts = append(acts, protocol.IssueActionSay(protocol.IssueActTell), closeAct)
		return mkStage(protocol.IssueStageKindReviewing, since, &finishAct, acts)
	default:
		return protocol.IssueStageDraft(t.CreatedAt)
	}
}

type statusLookup struct {
	sessions map[string]*protocol.Session
	refining map[string]protocol.IssueRefining
	children map[string][]*protocol.Issue
}

func lookupOf(issues []protocol.Issue, sessionsSlice []protocol.Session) statusLookup {
	sessions := make(map[string]*protocol.Session, len(sessionsSlice))
	for i := range sessionsSlice {
		sessions[sessionsSlice[i].Id] = &sessionsSlice[i]
	}
	refining := make(map[string]protocol.IssueRefining)
	children := make(map[string][]*protocol.Issue)
	for i := range issues {
		item := &issues[i]
		if item.Refining != nil {
			h := sessions[item.Refining.Session]
			if h == nil || h.Phase.Tag != protocol.PhaseKindClosed {
				refining[item.Id] = *item.Refining
			}
		}
		if item.Parent != nil {
			children[*item.Parent] = append(children[*item.Parent], item)
		}
	}
	return statusLookup{sessions: sessions, refining: refining, children: children}
}

func statusWithLookup(t *protocol.Issue, lookup *statusLookup) protocol.IssueStatus {
	if t.Delivered != nil || t.Canceled != nil || t.ClosedAt != nil {
		if t.Delivered != nil {
			return protocol.IssueStatusDone
		}
		return protocol.IssueStatusCanceled
	}
	latest, hasLatest := t.LatestSessionId()
	if hasLatest {
		if h := lookup.sessions[latest]; h != nil && h.Phase.IsWorking() {
			return protocol.IssueStatusInProgress
		}
	}
	if kids := lookup.children[t.Id]; len(kids) > 0 {
		allClosed := true
		anyNotBacklog := false
		for _, c := range kids {
			st := statusWithLookup(c, lookup)
			if !st.IsClosed() {
				allClosed = false
			}
			if st != protocol.IssueStatusBacklog {
				anyNotBacklog = true
			}
		}
		if allClosed {
			return protocol.IssueStatusInReview
		}
		if anyNotBacklog {
			return protocol.IssueStatusInProgress
		}
	}
	if hasLatest {
		if h := lookup.sessions[latest]; h != nil {
			unfinished := len(t.Questions) > 0 ||
				(h.LastRun == nil || h.LastRun.Outcome != protocol.OutcomeCompleted) ||
				(t.Deliver == protocol.DeliverableAnswer && (h.LastRun == nil || h.LastRun.Answer == nil))
			if isBusy(*h) || awaitsFeedback(t, h) || unfinished {
				return protocol.IssueStatusInProgress
			}
			return protocol.IssueStatusInReview
		}
	}
	// QueuedAt survives pickup for review-latency metrics. Only a queued
	// intent may override a previous execution when no live session wins.
	if t.Status == protocol.IssueStatusTodo && t.QueuedAt != nil {
		return protocol.IssueStatusTodo
	}
	if hasLatest {
		switch t.Status {
		case protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress, protocol.IssueStatusInReview:
			return t.Status
		default:
			return protocol.IssueStatusTodo
		}
	}
	if t.LastRun != nil {
		if t.LastRun.EndedAt == nil || t.LastRun.Outcome == nil || *t.LastRun.Outcome != protocol.OutcomeCompleted || len(t.Questions) > 0 {
			return protocol.IssueStatusInProgress
		}
		return protocol.IssueStatusInReview
	}
	if !t.WasSent() {
		switch t.Status {
		case protocol.IssueStatusTodo, protocol.IssueStatusInProgress, protocol.IssueStatusInReview:
			return t.Status
		}
	}
	return protocol.IssueStatusBacklog
}

func IssuePromptOf(issue *protocol.Issue) *protocol.IssuePromptKind {
	p := func(k protocol.IssuePromptKind) *protocol.IssuePromptKind { return &k }
	switch issue.Stage.State {
	case protocol.IssueStageKindAsking:
		return p(protocol.IssuePromptKindAsking)
	case protocol.IssueStageKindReviewing:
		if issue.DeliveryEvidence != nil && issue.DeliveryEvidence.Check != nil && issue.DeliveryEvidence.Check.Status == protocol.ProjectCheckStatusFailed {
			return p(protocol.IssuePromptKindReviewAfterFailedCheck)
		}
		if issue.ReviewedAt != nil {
			return p(protocol.IssuePromptKindReviewed)
		}
		return p(protocol.IssuePromptKindHandedBack)
	case protocol.IssueStageKindStuck:
		if issue.Stage.Stuck == nil {
			return p(protocol.IssuePromptKindStuckUnknown)
		}
		switch *issue.Stage.Stuck {
		case protocol.StuckReasonConflict:
			return p(protocol.IssuePromptKindStuckConflict)
		case protocol.StuckReasonFailed:
			return p(protocol.IssuePromptKindStuckFailed)
		case protocol.StuckReasonInterrupted:
			return p(protocol.IssuePromptKindStuckInterrupted)
		case protocol.StuckReasonQuiet:
			return p(protocol.IssuePromptKindStuckQuiet)
		default:
			return p(protocol.IssuePromptKindStuckUnknown)
		}
	case protocol.IssueStageKindCanceled:
		if issue.Stage.Lead != nil && *issue.Stage.Lead == protocol.IssueActReopen {
			return p(protocol.IssuePromptKindCanceledReopenable)
		}
		return nil
	default:
		return nil
	}
}

func applyIssueStatuses(issues []protocol.Issue, sessions []protocol.Session) bool {
	if len(issues) == 0 {
		return false
	}
	lookup := lookupOf(issues, sessions)
	type change struct {
		idx  int
		next protocol.Issue
	}
	var changes []change
	for i := range issues {
		t := &issues[i]
		status := statusWithLookup(t, &lookup)
		var drafting *protocol.IssueRefining
		if r, ok := lookup.refining[t.Id]; ok {
			cp := r
			drafting = &cp
		}
		var sess *protocol.Session
		if latest, ok := t.LatestSessionId(); ok {
			sess = lookup.sessions[latest]
		}
		hasChildren := len(lookup.children[t.Id]) > 0
		next := *t
		next.Status = status
		next.Refining = drafting
		next.Stage = issueStageOf(&next, sess, hasChildren)
		next.Stage.Prompt = IssuePromptOf(&next)
		next.Moves = StatusMoves(&next)
		next.FillAssignmentFields()
		if next.Status == t.Status &&
			ptrEqual(next.Refining, t.Refining) &&
			issueStageEqual(next.Stage, t.Stage) &&
			issueMovesEqual(next.Moves, t.Moves) &&
			ptrEqual(next.AssignedAgent, t.AssignedAgent) &&
			slices.Equal(next.Sessions, t.Sessions) {
			continue
		}
		changes = append(changes, change{idx: i, next: next})
	}
	for _, ch := range changes {
		issues[ch.idx] = ch.next
	}
	return len(changes) > 0
}

func withIssueStatuses(state *protocol.SpaceState) bool {
	return applyIssueStatuses(state.Issues, state.Sessions)
}

// IssueOrder orders closed issues newest-closed first, open never-sent issues by
// rank/createdAt/id, and open sent issues newest first.
func IssueOrder(a, b protocol.Issue) int {
	if a.ClosedAt != nil && b.ClosedAt != nil {
		if c := cmp.Compare(*b.ClosedAt, *a.ClosedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Number, a.Number); c != 0 {
			return c
		}
		return CompareText(a.Id, b.Id)
	}
	sentA := len(a.AllExecutions()) > 0
	sentB := len(b.AllExecutions()) > 0
	if !sentA && !sentB {
		var ra, rb int64
		if a.Rank != nil {
			ra = *a.Rank
		}
		if b.Rank != nil {
			rb = *b.Rank
		}
		if c := cmp.Compare(ra, rb); c != 0 {
			return c
		}
		if c := cmp.Compare(a.CreatedAt, b.CreatedAt); c != 0 {
			return c
		}
		return CompareText(a.Id, b.Id)
	}
	if !sentA && sentB {
		return -1
	}
	if sentA && !sentB {
		return 1
	}
	if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
		return c
	}
	return CompareText(a.Id, b.Id)
}

func retainRecentClosedAndSort(all *[]protocol.Issue) {
	type closedItem struct {
		id string
		at int64
	}
	var closed []closedItem
	for _, x := range *all {
		if x.Parent == nil && x.ClosedAt != nil {
			closed = append(closed, closedItem{id: x.Id, at: *x.ClosedAt})
		}
	}
	if len(closed) > KeepClosedIssues {
		slices.SortStableFunc(closed, func(a, b closedItem) int {
			return cmp.Compare(b.at, a.at)
		})
		drop := make(map[string]bool, len(closed)-KeepClosedIssues)
		for _, c := range closed[KeepClosedIssues:] {
			drop[c.id] = true
		}
		parentOf := make(map[string]string, len(*all))
		for _, x := range *all {
			if x.Parent != nil && *x.Parent != "" {
				parentOf[x.Id] = *x.Parent
			}
		}
		isDropped := func(id string) bool {
			cur := id
			for depth := 0; cur != "" && depth < 64; depth++ {
				if drop[cur] {
					drop[id] = true
					return true
				}
				cur = parentOf[cur]
			}
			return false
		}
		filtered := (*all)[:0]
		for _, x := range *all {
			if isDropped(x.Id) {
				continue
			}
			filtered = append(filtered, x)
		}
		*all = filtered
	}
	slices.SortStableFunc(*all, IssueOrder)
}

func withIssue(all *[]protocol.Issue, t protocol.Issue) {
	filtered := make([]protocol.Issue, 0, len(*all)+1)
	for _, x := range *all {
		if x.Id != t.Id {
			filtered = append(filtered, x)
		}
	}
	filtered = append(filtered, t)
	*all = filtered
	retainRecentClosedAndSort(all)
}

func PickIssues(all []protocol.Issue, f protocol.IssueFilter, now int64) []protocol.Issue {
	var words []string
	if f.Text != nil {
		words = strings.Fields(*f.Text)
	}
	repo := ""
	if f.Repo != nil {
		repo = strings.TrimSpace(*f.Repo)
	}
	tag := ""
	if f.Tag != nil {
		tag = strings.TrimSpace(*f.Tag)
	}
	found := make([]protocol.Issue, 0)
	for _, item := range all {
		if f.Status != nil {
			if item.Status != *f.Status {
				continue
			}
		} else if (f.Closed == nil || !*f.Closed) && !IssueScopeActive.Contains(item.Status) {
			continue
		}
		if f.WantsUser != nil && *f.WantsUser && !item.Stage.State.WantsUser() {
			continue
		}
		if repo != "" && (item.Repo == nil || *item.Repo != repo) {
			continue
		}
		if tag != "" && !slices.Contains(item.Tags, tag) {
			continue
		}
		if len(words) > 0 {
			hay := item.Title + "\n" + item.Description
			matched := true
			for _, w := range words {
				if !strings.Contains(hay, w) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		found = append(found, item)
	}
	if f.WantsUser != nil && *f.WantsUser {
		slices.SortStableFunc(found, func(a, b protocol.Issue) int {
			sa, sb := now, now
			if a.Stage.Since != nil {
				sa = *a.Stage.Since
			}
			if b.Stage.Since != nil {
				sb = *b.Stage.Since
			}
			return cmp.Compare(sa, sb)
		})
	}
	if f.Limit != nil && *f.Limit > 0 && int(*f.Limit) < len(found) {
		found = found[:int(*f.Limit)]
	}
	return found
}

func BoardSummaryOf(issues []protocol.Issue, sessions []protocol.Session, channels []protocol.Channel, evaluatedAt *int64) protocol.BoardSummary {
	lookup := lookupOf(issues, sessions)
	var evalMs int64
	if evaluatedAt != nil {
		evalMs = *evaluatedAt
	}
	boardSchedule, scheduleSpans := ComputeBoardScheduleWithSpans(issues, evalMs)

	onDutyAgents := map[string]bool{protocol.DefaultOrchestrator: true}
	for _, s := range sessions {
		if isOnDuty(s) && s.Profile != nil && *s.Profile != "" {
			onDutyAgents[*s.Profile] = true
		}
	}
	for _, c := range channels {
		if c.Members != nil {
			for _, m := range *c.Members {
				if id, ok := strings.CutPrefix(m, "agent:"); ok && id != "" {
					onDutyAgents[id] = true
				}
			}
		}
	}

	var laneCounts protocol.BoardLaneCounts
	byIssue := make(map[string]protocol.BoardIssueSummary, len(issues))
	for i := range issues {
		issue := &issues[i]
		lane := issue.Status.Lane()
		switch lane {
		case protocol.IssueLaneBacklog:
			laneCounts.Backlog++
		case protocol.IssueLaneTodo:
			laneCounts.Todo++
		case protocol.IssueLaneInProgress:
			laneCounts.InProgress++
		case protocol.IssueLaneInReview:
			laneCounts.InReview++
		case protocol.IssueLaneDone:
			laneCounts.Done++
		case protocol.IssueLaneCanceled:
			laneCounts.Canceled++
		}

		kids := lookup.children[issue.Id]
		familyTotal := int64(len(kids))
		var familyDone int64
		for _, k := range kids {
			if k.Status.IsClosed() {
				familyDone++
			}
		}

		assignedAgent, _ := issue.OpenAssignedAgent()
		hasOrchExec := false
		for _, e := range issue.AllExecutions() {
			if e.Kind == protocol.ExecutionKindOrchestrator {
				hasOrchExec = true
				break
			}
		}
		_, hasLatest := issue.LatestSessionId()
		isOrch := onDutyAgents[assignedAgent] || (!hasLatest && hasOrchExec)
		var cardKind protocol.IssueCardKind
		switch {
		case familyTotal > 0:
			cardKind = protocol.IssueCardKindFamily
		case isOrch:
			cardKind = protocol.IssueCardKindOrchestrator
		case len(issue.AllExecutions()) == 0:
			cardKind = protocol.IssueCardKindTodo
		default:
			cardKind = protocol.IssueCardKindIssue
		}

		var schedPtr *protocol.IssueScheduleSpan
		if sp, ok := scheduleSpans[issue.Id]; ok {
			cp := sp
			schedPtr = &cp
		}
		byIssue[issue.Id] = protocol.BoardIssueSummary{
			Lane:        lane,
			CardKind:    cardKind,
			FamilyDone:  familyDone,
			FamilyTotal: familyTotal,
			Preview:     CardPreviewOf(*issue),
			Schedule:    schedPtr,
		}
	}

	var runningSlots int64
	for _, s := range sessions {
		if IsHired(s) && isBusy(s) {
			runningSlots++
		}
	}

	return protocol.BoardSummary{
		LaneCounts:   laneCounts,
		RunningSlots: runningSlots,
		MaxRunning:   int64(protocol.MaxRunning),
		ByIssue:      byIssue,
		Schedule:     boardSchedule,
		Tags:         RankedTags(issues),
	}
}

const (
	staleActivityWindowMs int64 = 14 * 24 * 60 * 60_000
	staleBacklogWindowMs  int64 = 3 * 24 * 60 * 60_000
	urgentDueWindowMs     int64 = 48 * 60 * 60_000
)

func deriveIssuesLocal(issues []protocol.Issue, sessions []protocol.Session) []protocol.Issue {
	out := make([]protocol.Issue, len(issues))
	copy(out, issues)
	retainRecentClosedAndSort(&out)
	applyIssueStatuses(out, sessions)
	return out
}

// RepoHealthInput holds the minimal repo metadata needed by AssessRepoHealth and AssessReposHealth.
type RepoHealthInput struct {
	Name         string
	LastCommitAt *int64
}

func healthRepoMatches(issueRepo *string, repoName string) bool {
	if issueRepo == nil {
		return false
	}
	raw := strings.TrimSpace(*issueRepo)
	if raw == "" {
		return false
	}
	if raw == repoName {
		return true
	}
	idx := strings.LastIndexAny(raw, `/\`)
	if idx >= 0 {
		return raw[idx+1:] == repoName
	}
	return false
}

// AssessRepoHealth evaluates deterministic health (on_track / at_risk / off_track) for one repo
// from already-derived issues and repo commit recency.
func AssessRepoHealth(repo RepoHealthInput, issues []protocol.Issue, evaluatedAt int64) protocol.RepoHealth {
	settled := buildSettledIssueSet(issues)
	return assessRepoHealthWithSettled(repo, issues, settled, evaluatedAt)
}

func buildSettledIssueSet(issues []protocol.Issue) map[protocol.IssueId]struct{} {
	settled := make(map[protocol.IssueId]struct{}, len(issues))
	for i := range issues {
		if issues[i].Status.IsClosed() {
			settled[issues[i].Id] = struct{}{}
		}
	}
	return settled
}

func hasOpenBlockerWithSettled(issue *protocol.Issue, settled map[protocol.IssueId]struct{}) bool {
	for _, dep := range issue.BlockedBy {
		if _, done := settled[dep]; !done {
			return true
		}
	}
	return false
}

func assessRepoHealthWithSettled(repo RepoHealthInput, issues []protocol.Issue, settled map[protocol.IssueId]struct{}, evaluatedAt int64) protocol.RepoHealth {
	var openIssues int64
	var inProgressIssues int64
	var inReviewIssues int64
	var blockedCount int64
	var stuckIssues int64
	var askingIssues int64
	var failedChecks int64
	var overdueIssues int64

	for idx := range issues {
		issue := &issues[idx]
		if issue.Status.IsClosed() || !healthRepoMatches(issue.Repo, repo.Name) {
			continue
		}
		openIssues++
		switch issue.Status {
		case protocol.IssueStatusInProgress:
			inProgressIssues++
		case protocol.IssueStatusInReview:
			inReviewIssues++
		}
		if hasOpenBlockerWithSettled(issue, settled) {
			blockedCount++
		}
		switch issue.Stage.State {
		case protocol.IssueStageKindStuck:
			stuckIssues++
		case protocol.IssueStageKindAsking:
			askingIssues++
		}
		if issue.DeliveryEvidence != nil &&
			issue.DeliveryEvidence.Check != nil &&
			issue.DeliveryEvidence.Check.Status == protocol.ProjectCheckStatusFailed {
			failedChecks++
		}
		if evaluatedAt > 0 && issue.DueAt != nil && int64(issue.DueAt.Get()) < evaluatedAt {
			overdueIssues++
		}
	}

	reasons := make([]protocol.RepoHealthReason, 0, 4)
	if stuckIssues > 0 {
		reasons = append(reasons, protocol.RepoHealthReasonStuckIssues)
	}
	if failedChecks > 0 {
		reasons = append(reasons, protocol.RepoHealthReasonFailedChecks)
	}
	if overdueIssues > 0 {
		reasons = append(reasons, protocol.RepoHealthReasonOverdueIssues)
	}
	if askingIssues > 0 {
		reasons = append(reasons, protocol.RepoHealthReasonAskingUser)
	}
	if blockedCount > 0 {
		reasons = append(reasons, protocol.RepoHealthReasonBlockedIssues)
	}
	if openIssues > 0 && inProgressIssues == 0 && inReviewIssues == 0 {
		reasons = append(reasons, protocol.RepoHealthReasonNoActiveProgress)
	}
	if openIssues > 0 &&
		evaluatedAt > 0 &&
		repo.LastCommitAt != nil &&
		satSubInt64(evaluatedAt, *repo.LastCommitAt) > staleActivityWindowMs {
		reasons = append(reasons, protocol.RepoHealthReasonStaleActivity)
	}

	var status protocol.RepoHealthStatus
	if stuckIssues > 0 || failedChecks > 0 || overdueIssues >= 2 || (overdueIssues >= 1 && blockedCount > 0) {
		status = protocol.RepoHealthStatusOffTrack
	} else if len(reasons) > 0 {
		status = protocol.RepoHealthStatusAtRisk
	} else {
		reasons = append(reasons, protocol.RepoHealthReasonHealthy)
		status = protocol.RepoHealthStatusOnTrack
	}

	var lastCommitCopy *int64
	if repo.LastCommitAt != nil {
		v := *repo.LastCommitAt
		lastCommitCopy = &v
	}

	return protocol.RepoHealth{
		Repo:             repo.Name,
		Status:           status,
		Reasons:          reasons,
		OpenIssues:       openIssues,
		InProgressIssues: inProgressIssues,
		InReviewIssues:   inReviewIssues,
		BlockedIssues:    blockedCount,
		StuckIssues:      stuckIssues,
		AskingIssues:     askingIssues,
		FailedChecks:     failedChecks,
		OverdueIssues:    overdueIssues,
		LastCommitAt:     lastCommitCopy,
		EvaluatedAt:      evaluatedAt,
	}
}

// AssessReposHealth evaluates deterministic health across all given repos sorted by repo name.
// Derives issue stages from sessions when sessions are non-empty so every caller reads the exact same result.
func AssessReposHealth(repos []RepoHealthInput, issues []protocol.Issue, sessions []protocol.Session, evaluatedAt int64) []protocol.RepoHealth {
	effectiveIssues := issues
	if len(sessions) > 0 {
		effectiveIssues = deriveIssuesLocal(issues, sessions)
	}
	sorted := make([]RepoHealthInput, len(repos))
	copy(sorted, repos)
	slices.SortFunc(sorted, func(a, b RepoHealthInput) int {
		return cmp.Compare(a.Name, b.Name)
	})
	settled := buildSettledIssueSet(effectiveIssues)
	out := make([]protocol.RepoHealth, len(sorted))
	for i, r := range sorted {
		out[i] = assessRepoHealthWithSettled(r, effectiveIssues, settled, evaluatedAt)
	}
	return out
}

func healthTitleTokens(title string) map[string]bool {
	parts := strings.FieldsFunc(title, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-'
	})
	out := make(map[string]bool)
	for _, p := range parts {
		w := strings.TrimSpace(p)
		if utf8.RuneCountInString(w) >= 3 {
			out[strings.ToLower(w)] = true
		}
	}
	return out
}

func healthHasDuplicateRelation(issue *protocol.Issue, otherID string) bool {
	for _, r := range issue.Relations {
		if r.Kind == protocol.IssueRelationKindDuplicate && r.Issue == otherID {
			return true
		}
	}
	return false
}

func healthSingleRepoName(repos []RepoHealthInput) (string, bool) {
	if len(repos) == 1 {
		return repos[0].Name, true
	}
	return "", false
}

var urgentTitleKeywords = []string{"urgent", "blocker", "crash", "outage", "critical", "p0", "hotfix"}

// SuggestBacklogTriage computes deterministic, confirmable triage suggestions for open backlog issues.
// Never modifies any issue fields directly.
func SuggestBacklogTriage(
	issues []protocol.Issue,
	repos []RepoHealthInput,
	evaluatedAt int64,
	dismissedIds map[string]bool,
) []protocol.BacklogTriageSuggestion {
	out := make([]protocol.BacklogTriageSuggestion, 0)
	defaultRepo, hasDefaultRepo := healthSingleRepoName(repos)

	backlog := make([]*protocol.Issue, 0)
	for idx := range issues {
		if issues[idx].Status == protocol.IssueStatusBacklog {
			backlog = append(backlog, &issues[idx])
		}
	}
	slices.SortStableFunc(backlog, func(a, b *protocol.Issue) int {
		return cmp.Compare(a.Number, b.Number)
	})

	settled := buildSettledIssueSet(issues)
	// Pre-tokenize open issue titles once (O(I)) instead of O(B * I) inside the nested duplicate loop.
	type openTitleEntry struct {
		issue  *protocol.Issue
		tokens map[string]bool
	}
	openEntries := make([]openTitleEntry, 0, len(issues))
	for idx := range issues {
		if !issues[idx].Status.IsClosed() {
			openEntries = append(openEntries, openTitleEntry{
				issue:  &issues[idx],
				tokens: healthTitleTokens(issues[idx].Title),
			})
		}
	}
	tokensOverlap := func(a, b map[string]bool) bool {
		if len(a) < 2 || len(b) < 2 {
			return false
		}
		small, big := a, b
		if len(big) < len(small) {
			small, big = big, small
		}
		shared := 0
		for tok := range small {
			if big[tok] {
				shared++
			}
		}
		return shared >= 2 && float64(shared)/float64(len(small)) >= 0.6
	}

	for _, issue := range backlog {
		issueTokens := healthTitleTokens(issue.Title)
		var dupTarget *protocol.Issue
		if len(issueTokens) >= 2 {
			for idx := range openEntries {
				other := openEntries[idx].issue
				if other.Id != issue.Id &&
					!healthHasDuplicateRelation(issue, other.Id) &&
					(ptrEqual(issue.Repo, other.Repo) || issue.Repo == nil || other.Repo == nil) &&
					tokensOverlap(issueTokens, openEntries[idx].tokens) {
					dupTarget = other
					break
				}
			}
		}
		if dupTarget != nil {
			id := fmt.Sprintf("auto:%s:duplicate:%s", issue.Id, dupTarget.Id)
			if !dismissedIds[id] {
				nextRelations := make([]protocol.IssueRelation, len(issue.Relations)+1)
				copy(nextRelations, issue.Relations)
				nextRelations[len(issue.Relations)] = protocol.IssueRelation{
					Kind:  protocol.IssueRelationKindDuplicate,
					Issue: dupTarget.Id,
				}
				out = append(out, protocol.BacklogTriageSuggestion{
					Id:          id,
					IssueId:     issue.Id,
					IssueNumber: issue.Number,
					IssueTitle:  issue.Title,
					Reason:      fmt.Sprintf("Title overlaps with #%d (%s)", dupTarget.Number, dupTarget.Title),
					Summary:     fmt.Sprintf("Link #%d as duplicate of #%d", issue.Number, dupTarget.Number),
					Source:      protocol.ActorKindSystem,
					Patch: protocol.TriagePatch{
						Relations: &nextRelations,
					},
					CreatedAt: evaluatedAt,
				})
			}
		}

		if issue.Priority == protocol.PriorityMedium {
			dueSoon := evaluatedAt > 0 &&
				issue.DueAt != nil &&
				int64(issue.DueAt.Get()) <= satAddInt64(evaluatedAt, urgentDueWindowMs)
			lower := strings.ToLower(issue.Title)
			urgentKW := false
			for _, kw := range urgentTitleKeywords {
				if strings.Contains(lower, kw) {
					urgentKW = true
					break
				}
			}
			if dueSoon || urgentKW {
				id := fmt.Sprintf("auto:%s:priority", issue.Id)
				if !dismissedIds[id] {
					reason := "Urgent/blocker signal in title while priority is still Medium"
					if dueSoon {
						reason = "Due date is within 48 hours while priority is still Medium"
					}
					high := protocol.PriorityHigh
					out = append(out, protocol.BacklogTriageSuggestion{
						Id:          id,
						IssueId:     issue.Id,
						IssueNumber: issue.Number,
						IssueTitle:  issue.Title,
						Reason:      reason,
						Summary:     fmt.Sprintf("Raise #%d priority to High", issue.Number),
						Source:      protocol.ActorKindSystem,
						Patch: protocol.TriagePatch{
							Priority: &high,
						},
						CreatedAt: evaluatedAt,
					})
				}
			}
		}

		if issue.Repo == nil && hasDefaultRepo {
			id := fmt.Sprintf("auto:%s:repo", issue.Id)
			if !dismissedIds[id] {
				repoName := defaultRepo
				out = append(out, protocol.BacklogTriageSuggestion{
					Id:          id,
					IssueId:     issue.Id,
					IssueNumber: issue.Number,
					IssueTitle:  issue.Title,
					Reason:      fmt.Sprintf("Backlog issue has no repository; workspace only has `%s`", repoName),
					Summary:     fmt.Sprintf("Assign #%d to repo `%s`", issue.Number, repoName),
					Source:      protocol.ActorKindSystem,
					Patch: protocol.TriagePatch{
						Repo: &repoName,
					},
					CreatedAt: evaluatedAt,
				})
			}
		}

		readyToPromote := !hasOpenBlockerWithSettled(issue, settled) &&
			issue.Repo != nil && strings.TrimSpace(*issue.Repo) != "" &&
			issue.Acceptance != nil && issue.Acceptance.Total > 0 &&
			evaluatedAt > 0 &&
			satSubInt64(evaluatedAt, issue.CreatedAt) >= staleBacklogWindowMs
		if readyToPromote {
			id := fmt.Sprintf("auto:%s:promote", issue.Id)
			if !dismissedIds[id] {
				todo := protocol.IssueStatusTodo
				out = append(out, protocol.BacklogTriageSuggestion{
					Id:          id,
					IssueId:     issue.Id,
					IssueNumber: issue.Number,
					IssueTitle:  issue.Title,
					Reason:      "Has repo + acceptance standards, unblocked, and sitting in backlog > 3 days",
					Summary:     fmt.Sprintf("Move #%d from Backlog to Todo", issue.Number),
					Source:      protocol.ActorKindSystem,
					Patch: protocol.TriagePatch{
						Status: &todo,
					},
					CreatedAt: evaluatedAt,
				})
			}
		}
	}

	return out
}

func clipDigestText(input string, maxChars int) string {
	collapsed := strings.Join(strings.Fields(input), " ")
	runes := []rune(collapsed)
	if len(runes) > maxChars {
		return string(runes[:maxChars]) + "..."
	}
	return collapsed
}

// MorningDigestInput holds inputs for BuildMorningDigest.
type MorningDigestInput struct {
	Repos        []RepoHealthInput
	Issues       []protocol.Issue
	Sessions     []protocol.Session
	Runs         []protocol.Run
	WindowStart  protocol.Millis
	WindowEnd    protocol.Millis
	CustomTriage []protocol.BacklogTriageSuggestion
	DismissedIds map[string]bool
}

// BuildMorningDigest builds the 3-part morning digest combining (1) overnight progress,
// (2) deterministic repo health, and (3) confirmable backlog triage suggestions.
func BuildMorningDigest(input MorningDigestInput) protocol.MorningDigest {
	derived := deriveDigestIssues(input.Issues, input.Sessions)
	progress := collectDigestIssueBuckets(derived, input.Sessions, input.WindowStart, input.WindowEnd)
	accumulateDigestRuns(&progress, input.Runs, derived, input.WindowStart, input.WindowEnd)

	repoHealth := AssessReposHealth(input.Repos, derived, nil, input.WindowEnd)
	triage := SuggestBacklogTriage(derived, input.Repos, input.WindowEnd, input.DismissedIds)
	triage = mergeCustomDigestTriage(triage, input.CustomTriage, derived, input.DismissedIds)

	return protocol.MorningDigest{
		GeneratedAt: input.WindowEnd,
		WindowStart: input.WindowStart,
		WindowEnd:   input.WindowEnd,
		Progress:    progress,
		RepoHealth:  repoHealth,
		Triage:      triage,
	}
}

func deriveDigestIssues(issues []protocol.Issue, sessions []protocol.Session) []protocol.Issue {
	if len(sessions) == 0 {
		derived := make([]protocol.Issue, len(issues))
		copy(derived, issues)
		return derived
	}
	return deriveIssuesLocal(issues, sessions)
}

func collectDigestIssueBuckets(
	derived []protocol.Issue,
	sessions []protocol.Session,
	windowStart, windowEnd protocol.Millis,
) protocol.DigestProgressSummary {
	progress := protocol.DigestProgressSummary{
		Asking:          []protocol.DigestIssueRef{},
		Reviewing:       []protocol.DigestIssueRef{},
		Stuck:           []protocol.DigestIssueRef{},
		Working:         []protocol.DigestIssueRef{},
		CompletedRecent: []protocol.DigestIssueRef{},
	}
	for idx := range derived {
		appendDigestIssueBucket(&progress, &derived[idx], sessions, windowStart, windowEnd)
	}
	return progress
}

func appendDigestIssueBucket(
	progress *protocol.DigestProgressSummary,
	issue *protocol.Issue,
	sessions []protocol.Session,
	windowStart, windowEnd protocol.Millis,
) {
	switch issue.Stage.State {
	case protocol.IssueStageKindAsking:
		qText := ""
		if len(issue.Questions) > 0 {
			qText = issue.Questions[0].Question
		}
		progress.Asking = append(progress.Asking, protocol.DigestIssueRef{
			Id:     issue.Id,
			Number: issue.Number,
			Title:  clipDigestText(issue.Title, 40),
			Detail: clipDigestText(qText, 60),
		})
	case protocol.IssueStageKindReviewing:
		if issue.Parent == nil {
			progress.Reviewing = append(progress.Reviewing, protocol.DigestIssueRef{
				Id:     issue.Id,
				Number: issue.Number,
				Title:  clipDigestText(issue.Title, 40),
				Detail: clipDigestText(digestSessionSummaryFor(issue, sessions), 60),
			})
		}
	case protocol.IssueStageKindStuck:
		progress.Stuck = append(progress.Stuck, buildStuckDigestRef(issue, sessions))
	case protocol.IssueStageKindWorking:
		if issue.Status == protocol.IssueStatusInProgress {
			progress.Working = append(progress.Working, protocol.DigestIssueRef{
				Id:     issue.Id,
				Number: issue.Number,
				Title:  clipDigestText(issue.Title, 40),
			})
		}
	case protocol.IssueStageKindDone:
		if issue.ClosedAt != nil && *issue.ClosedAt >= windowStart && *issue.ClosedAt <= windowEnd {
			progress.CompletedRecent = append(progress.CompletedRecent, protocol.DigestIssueRef{
				Id:     issue.Id,
				Number: issue.Number,
				Title:  clipDigestText(issue.Title, 44),
			})
		}
	}
}

func digestSessionSummaryFor(issue *protocol.Issue, sessions []protocol.Session) string {
	sid, ok := issue.LatestSessionId()
	if !ok {
		return ""
	}
	for idx := range sessions {
		s := &sessions[idx]
		if s.Id == sid && s.LastRun != nil && s.LastRun.Summary != "" {
			return s.LastRun.Summary
		}
	}
	return ""
}

func buildStuckDigestRef(issue *protocol.Issue, sessions []protocol.Session) protocol.DigestIssueRef {
	var detail string
	if issue.Stage.Stuck != nil && *issue.Stage.Stuck == protocol.StuckReasonConflict && issue.Conflict != nil {
		limit := min(len(issue.Conflict.Files), 3)
		detail = strings.Join(issue.Conflict.Files[:limit], ", ")
	} else {
		detail = digestSessionSummaryFor(issue, sessions)
		if detail == "" && len(issue.Questions) > 0 {
			detail = issue.Questions[0].Question
		}
	}
	var stuckCopy *protocol.StuckReason
	if issue.Stage.Stuck != nil {
		v := *issue.Stage.Stuck
		stuckCopy = &v
	}
	return protocol.DigestIssueRef{
		Id:     issue.Id,
		Number: issue.Number,
		Title:  clipDigestText(issue.Title, 40),
		Detail: clipDigestText(detail, 60),
		Stuck:  stuckCopy,
	}
}

func accumulateDigestRuns(
	progress *protocol.DigestProgressSummary,
	runs []protocol.Run,
	derived []protocol.Issue,
	windowStart, windowEnd protocol.Millis,
) {
	seenRuns := make(map[string]bool)
	for _, run := range runs {
		inWindow := (run.StartedAt >= windowStart && run.StartedAt <= windowEnd) ||
			(run.EndedAt != nil && *run.EndedAt >= windowStart && *run.EndedAt <= windowEnd)
		if !inWindow || seenRuns[run.Id] {
			continue
		}
		seenRuns[run.Id] = true
		progress.RunsTotal++
		if run.Spent != nil {
			progress.TokensSpent = satAddInt64(progress.TokensSpent, run.Spent.Tokens)
		}
		tallyDigestOutcome(progress, run.Outcome)
	}
	if progress.RunsTotal == 0 {
		accumulateDigestRunsFromIssues(progress, derived, windowStart, windowEnd)
	}
}

func accumulateDigestRunsFromIssues(
	progress *protocol.DigestProgressSummary,
	derived []protocol.Issue,
	windowStart, windowEnd protocol.Millis,
) {
	for idx := range derived {
		lastRun := derived[idx].LastRun
		if lastRun == nil {
			continue
		}
		at := lastRun.StartedAt
		if lastRun.EndedAt != nil {
			at = *lastRun.EndedAt
		}
		if at >= windowStart && at <= windowEnd {
			progress.RunsTotal++
			tallyDigestOutcome(progress, lastRun.Outcome)
		}
	}
}

func tallyDigestOutcome(progress *protocol.DigestProgressSummary, outcome *protocol.Outcome) {
	if outcome == nil {
		return
	}
	switch *outcome {
	case protocol.OutcomeCompleted:
		progress.RunsCompleted++
	case protocol.OutcomeFailed:
		progress.RunsFailed++
	case protocol.OutcomeInterrupted:
		progress.RunsInterrupted++
	}
}

func mergeCustomDigestTriage(
	triage []protocol.BacklogTriageSuggestion,
	custom []protocol.BacklogTriageSuggestion,
	derived []protocol.Issue,
	dismissed map[string]bool,
) []protocol.BacklogTriageSuggestion {
	for _, item := range custom {
		if dismissed[item.Id] || hasTriageSuggestionID(triage, item.Id) {
			continue
		}
		if isIssueInBacklog(derived, item.IssueId) {
			triage = append(triage, item)
		}
	}
	return triage
}

func hasTriageSuggestionID(triage []protocol.BacklogTriageSuggestion, id string) bool {
	for _, t := range triage {
		if t.Id == id {
			return true
		}
	}
	return false
}

func isIssueInBacklog(derived []protocol.Issue, issueID string) bool {
	for idx := range derived {
		if derived[idx].Id == issueID && derived[idx].Status == protocol.IssueStatusBacklog {
			return true
		}
	}
	return false
}
