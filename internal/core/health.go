package core

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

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
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Name < sorted[j].Name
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
			out[asciiLower(w)] = true
		}
	}
	return out
}

func healthTitlesLookDuplicate(a, b string) bool {
	ta := asciiLower(strings.TrimSpace(a))
	tb := asciiLower(strings.TrimSpace(b))
	if ta == "" || tb == "" {
		return false
	}
	if ta == tb {
		return true
	}
	wa := healthTitleTokens(a)
	wb := healthTitleTokens(b)
	if len(wa) < 2 || len(wb) < 2 {
		return false
	}
	overlap := 0
	for w := range wa {
		if wb[w] {
			overlap++
		}
	}
	maxLen := max(len(wb), len(wa))
	return overlap*2 >= maxLen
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
	sort.SliceStable(backlog, func(i, j int) bool {
		return backlog[i].Number < backlog[j].Number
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
					(briefOptStrEqual(issue.Repo, other.Repo) || issue.Repo == nil || other.Repo == nil) &&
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
			lower := asciiLower(issue.Title)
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
	var derived []protocol.Issue
	if len(input.Sessions) == 0 {
		derived = make([]protocol.Issue, len(input.Issues))
		copy(derived, input.Issues)
	} else {
		derived = deriveIssuesLocal(input.Issues, input.Sessions)
	}

	progress := protocol.DigestProgressSummary{
		Asking:          []protocol.DigestIssueRef{},
		Reviewing:       []protocol.DigestIssueRef{},
		Stuck:           []protocol.DigestIssueRef{},
		Working:         []protocol.DigestIssueRef{},
		CompletedRecent: []protocol.DigestIssueRef{},
	}

	sessionSummaryFor := func(issue *protocol.Issue) string {
		sid, ok := issue.LatestSessionId()
		if !ok {
			return ""
		}
		for idx := range input.Sessions {
			s := &input.Sessions[idx]
			if s.Id == sid && s.LastRun != nil && s.LastRun.Summary != "" {
				return s.LastRun.Summary
			}
		}
		return ""
	}

	for idx := range derived {
		issue := &derived[idx]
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
					Detail: clipDigestText(sessionSummaryFor(issue), 60),
				})
			}
		case protocol.IssueStageKindStuck:
			var detail string
			if issue.Stage.Stuck != nil && *issue.Stage.Stuck == protocol.StuckReasonConflict && issue.Conflict != nil {
				limit := min(len(issue.Conflict.Files), 3)
				detail = strings.Join(issue.Conflict.Files[:limit], ", ")
			} else {
				detail = sessionSummaryFor(issue)
				if detail == "" && len(issue.Questions) > 0 {
					detail = issue.Questions[0].Question
				}
			}
			var stuckCopy *protocol.StuckReason
			if issue.Stage.Stuck != nil {
				v := *issue.Stage.Stuck
				stuckCopy = &v
			}
			progress.Stuck = append(progress.Stuck, protocol.DigestIssueRef{
				Id:     issue.Id,
				Number: issue.Number,
				Title:  clipDigestText(issue.Title, 40),
				Detail: clipDigestText(detail, 60),
				Stuck:  stuckCopy,
			})
		case protocol.IssueStageKindWorking:
			if issue.Status == protocol.IssueStatusInProgress {
				progress.Working = append(progress.Working, protocol.DigestIssueRef{
					Id:     issue.Id,
					Number: issue.Number,
					Title:  clipDigestText(issue.Title, 40),
				})
			}
		case protocol.IssueStageKindDone:
			if issue.ClosedAt != nil && *issue.ClosedAt >= input.WindowStart && *issue.ClosedAt <= input.WindowEnd {
				progress.CompletedRecent = append(progress.CompletedRecent, protocol.DigestIssueRef{
					Id:     issue.Id,
					Number: issue.Number,
					Title:  clipDigestText(issue.Title, 44),
				})
			}
		}
	}

	seenRuns := make(map[string]bool)
	for _, run := range input.Runs {
		inWindow := (run.StartedAt >= input.WindowStart && run.StartedAt <= input.WindowEnd) ||
			(run.EndedAt != nil && *run.EndedAt >= input.WindowStart && *run.EndedAt <= input.WindowEnd)
		if !inWindow || seenRuns[run.Id] {
			continue
		}
		seenRuns[run.Id] = true
		progress.RunsTotal++
		if run.Spent != nil {
			progress.TokensSpent = satAddInt64(progress.TokensSpent, run.Spent.Tokens)
		}
		if run.Outcome != nil {
			switch *run.Outcome {
			case protocol.OutcomeCompleted:
				progress.RunsCompleted++
			case protocol.OutcomeFailed:
				progress.RunsFailed++
			case protocol.OutcomeInterrupted:
				progress.RunsInterrupted++
			}
		}
	}

	if progress.RunsTotal == 0 {
		for idx := range derived {
			issue := &derived[idx]
			if issue.LastRun == nil {
				continue
			}
			at := issue.LastRun.StartedAt
			if issue.LastRun.EndedAt != nil {
				at = *issue.LastRun.EndedAt
			}
			if at >= input.WindowStart && at <= input.WindowEnd {
				progress.RunsTotal++
				if issue.LastRun.Outcome != nil {
					switch *issue.LastRun.Outcome {
					case protocol.OutcomeCompleted:
						progress.RunsCompleted++
					case protocol.OutcomeFailed:
						progress.RunsFailed++
					case protocol.OutcomeInterrupted:
						progress.RunsInterrupted++
					}
				}
			}
		}
	}

	repoHealth := AssessReposHealth(input.Repos, derived, nil, input.WindowEnd)
	triage := SuggestBacklogTriage(derived, input.Repos, input.WindowEnd, input.DismissedIds)
	for _, custom := range input.CustomTriage {
		if input.DismissedIds[custom.Id] {
			continue
		}
		dup := false
		for _, t := range triage {
			if t.Id == custom.Id {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		inBacklog := false
		for idx := range derived {
			if derived[idx].Id == custom.IssueId && derived[idx].Status == protocol.IssueStatusBacklog {
				inBacklog = true
				break
			}
		}
		if inBacklog {
			triage = append(triage, custom)
		}
	}

	return protocol.MorningDigest{
		GeneratedAt: input.WindowEnd,
		WindowStart: input.WindowStart,
		WindowEnd:   input.WindowEnd,
		Progress:    progress,
		RepoHealth:  repoHealth,
		Triage:      triage,
	}
}
