package core

import (
	"math"
	"slices"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func retroPositiveTs(value *protocol.JsNumber) (int64, bool) {
	if value == nil {
		return 0, false
	}
	raw := value.Get()
	if math.IsNaN(raw) || math.IsInf(raw, 0) || raw <= 0.0 {
		return 0, false
	}
	return int64(math.Round(raw)), true
}

func satSubInt64(a, b int64) int64 {
	res := a - b
	if (a^b) < 0 && (a^res) < 0 {
		if a < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return res
}

func satAddInt64(a, b int64) int64 {
	res := a + b
	if (a^b) >= 0 && (a^res) < 0 {
		if a < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return res
}

func retroWindowStartAt(window protocol.RetroWindow, nowMs int64) *int64 {
	var days int64
	switch window {
	case protocol.RetroWindowDays7:
		days = 7
	case protocol.RetroWindowDays14:
		days = 14
	case protocol.RetroWindowDays30:
		days = 30
	case protocol.RetroWindowAll:
		return nil
	default:
		return nil
	}
	v := satSubInt64(nowMs, days*protocol.DayMs)
	return &v
}

func retroIssueActivityAt(issue *protocol.Issue, nowMs int64) int64 {
	if issue.Status.IsClosed() {
		if issue.ClosedAt != nil {
			return *issue.ClosedAt
		}
		if issue.ReviewedAt != nil {
			return *issue.ReviewedAt
		}
		if issue.QueuedAt != nil {
			return *issue.QueuedAt
		}
		return issue.CreatedAt
	}
	latest := issue.CreatedAt
	if issue.QueuedAt != nil && *issue.QueuedAt > latest {
		latest = *issue.QueuedAt
	}
	if issue.ReviewedAt != nil && *issue.ReviewedAt > latest {
		latest = *issue.ReviewedAt
	}
	if ts, ok := retroPositiveTs(issue.StartAt); ok && ts <= nowMs && ts > latest {
		latest = ts
	}
	if ts, ok := retroPositiveTs(issue.DueAt); ok && ts <= nowMs && ts > latest {
		latest = ts
	}
	for _, f := range issue.Findings {
		if f.At > latest {
			latest = f.At
		}
	}
	for _, a := range issue.Assignments {
		if a.AssignedAt > latest {
			latest = a.AssignedAt
		}
	}
	return latest
}

func retroIssueRepoKey(issue *protocol.Issue) string {
	if issue.Repo == nil {
		return ""
	}
	return strings.TrimSpace(*issue.Repo)
}

func retroIssueAgentKey(issue *protocol.Issue) string {
	if ag, ok := issue.OpenAssignedAgent(); ok {
		if s := strings.TrimSpace(ag); s != "" {
			return s
		}
	}
	if len(issue.Assignments) > 0 {
		if s := strings.TrimSpace(issue.Assignments[len(issue.Assignments)-1].Agent); s != "" {
			return s
		}
	}
	return ""
}

func retroNonEmptyOpt(s string) *string {
	if s == "" {
		return nil
	}
	cp := s
	return &cp
}

func retroRound1Pct(numerator, denominator int64) *protocol.JsNumber {
	if denominator <= 0 {
		return nil
	}
	pct := math.Round((float64(numerator)*1000.0)/float64(denominator)) / 10.0
	v := protocol.JsNumber(pct)
	return &v
}

// retroDurationStats computes median and P90 (nearest-rank: ceil(0.9 * n) - 1) over non-negative duration samples.
func retroDurationStats(samples []int64) protocol.RetroDurationStats {
	if len(samples) == 0 {
		return protocol.RetroDurationStats{}
	}
	slices.Sort(samples)
	n := len(samples)
	var median int64
	if n%2 == 1 {
		median = samples[n/2]
	} else {
		a, b := samples[n/2-1], samples[n/2]
		median = a/2 + b/2 + (a%2+b%2)/2
	}
	p90Idx := int(math.Ceil(0.9*float64(n))) - 1
	if p90Idx < 0 {
		p90Idx = 0
	}
	if p90Idx >= n {
		p90Idx = n - 1
	}
	p90 := samples[p90Idx]
	return protocol.RetroDurationStats{
		SampleCount: int64(n),
		MedianMs:    &median,
		P90Ms:       &p90,
	}
}

type retroBreakdownAccum struct {
	totalCount     int64
	completedCount int64
	canceledCount  int64
	overdueCount   int64
	reworkCount    int64
	cycleSamples   []int64
}

func (a *retroBreakdownAccum) record(status protocol.IssueStatus, overdue, rework bool, cycleMs *int64) {
	a.totalCount++
	switch status {
	case protocol.IssueStatusDone:
		a.completedCount++
	case protocol.IssueStatusCanceled:
		a.canceledCount++
	}
	if overdue {
		a.overdueCount++
	}
	if rework {
		a.reworkCount++
	}
	if cycleMs != nil {
		a.cycleSamples = append(a.cycleSamples, *cycleMs)
	}
}

func (a *retroBreakdownAccum) intoBucket(key string) protocol.RetroBreakdownBucket {
	medianCycleMs := retroDurationStats(a.cycleSamples).MedianMs
	return protocol.RetroBreakdownBucket{
		Key:            key,
		TotalCount:     a.totalCount,
		CompletedCount: a.completedCount,
		CanceledCount:  a.canceledCount,
		OverdueCount:   a.overdueCount,
		ReworkCount:    a.reworkCount,
		MedianCycleMs:  medianCycleMs,
	}
}

func retroFinalizeBuckets(m map[string]*retroBreakdownAccum) []protocol.RetroBreakdownBucket {
	buckets := make([]protocol.RetroBreakdownBucket, 0, len(m))
	for k, acc := range m {
		buckets = append(buckets, acc.intoBucket(k))
	}
	sort.Slice(buckets, func(i, j int) bool {
		a, b := buckets[i], buckets[j]
		if a.TotalCount != b.TotalCount {
			return a.TotalCount > b.TotalCount
		}
		if a.CompletedCount != b.CompletedCount {
			return a.CompletedCount > b.CompletedCount
		}
		aEmpty, bEmpty := a.Key == "", b.Key == ""
		if aEmpty != bEmpty {
			return !aEmpty
		}
		return a.Key < b.Key
	})
	return buckets
}

func retroGetAccum(m map[string]*retroBreakdownAccum, key string) *retroBreakdownAccum {
	acc, ok := m[key]
	if !ok {
		acc = &retroBreakdownAccum{}
		m[key] = acc
	}
	return acc
}

// IssueRetro computes deterministic issue cycle-time and retro analytics for window at nowMs.
func IssueRetro(issues []protocol.Issue, window protocol.RetroWindow, nowMs int64) protocol.IssueRetroReport {
	windowStart := retroWindowStartAt(window, nowMs)

	var totalIssues int64
	var openCount int64
	var completedCount int64
	var canceledCount int64

	var cycleSamples []int64
	var reviewWaitSamples []int64

	var withDueCount int64
	var withoutDueCount int64
	var onTimeCount int64
	var overdueCount int64
	var upcomingDueCount int64

	var reworkIssueCount int64
	var totalFindingsCount int64
	var unresolvedFindingsCount int64

	overdueItems := make([]protocol.RetroOverdueItem, 0)
	reworkItems := make([]protocol.RetroReworkItem, 0)

	byRepo := make(map[string]*retroBreakdownAccum)
	byTag := make(map[string]*retroBreakdownAccum)
	byAgent := make(map[string]*retroBreakdownAccum)

	for idx := range issues {
		issue := &issues[idx]
		if windowStart != nil && retroIssueActivityAt(issue, nowMs) < *windowStart {
			continue
		}

		totalIssues++
		switch issue.Status {
		case protocol.IssueStatusDone:
			completedCount++
		case protocol.IssueStatusCanceled:
			canceledCount++
		default:
			openCount++
		}

		var cycleMs *int64
		if issue.Status == protocol.IssueStatusDone && issue.ClosedAt != nil && *issue.ClosedAt >= issue.CreatedAt {
			v := *issue.ClosedAt - issue.CreatedAt
			cycleMs = &v
			cycleSamples = append(cycleSamples, v)
		}

		if issue.QueuedAt != nil && issue.ReviewedAt != nil && *issue.ReviewedAt >= *issue.QueuedAt {
			reviewWaitSamples = append(reviewWaitSamples, *issue.ReviewedAt-*issue.QueuedAt)
		}

		repoKey := retroIssueRepoKey(issue)
		agentKey := retroIssueAgentKey(issue)

		isOverdue := false
		if dueAt, ok := retroPositiveTs(issue.DueAt); !ok {
			withoutDueCount++
		} else {
			withDueCount++
			if issue.Status == protocol.IssueStatusDone {
				closedOrDone := issue.CreatedAt
				if issue.ClosedAt != nil {
					closedOrDone = *issue.ClosedAt
				} else if issue.ReviewedAt != nil {
					closedOrDone = *issue.ReviewedAt
				}
				if closedOrDone <= dueAt {
					onTimeCount++
				} else {
					isOverdue = true
					overdueCount++
					var closedCopy *int64
					if issue.ClosedAt != nil {
						v := *issue.ClosedAt
						closedCopy = &v
					}
					overdueItems = append(overdueItems, protocol.RetroOverdueItem{
						Id:        issue.Id,
						Number:    issue.Number,
						Title:     issue.Title,
						Status:    issue.Status,
						Repo:      retroNonEmptyOpt(repoKey),
						Agent:     retroNonEmptyOpt(agentKey),
						DueAt:     dueAt,
						ClosedAt:  closedCopy,
						OverdueMs: closedOrDone - dueAt,
					})
				}
			} else if !issue.Status.IsClosed() {
				if nowMs > dueAt {
					isOverdue = true
					overdueCount++
					overdueItems = append(overdueItems, protocol.RetroOverdueItem{
						Id:        issue.Id,
						Number:    issue.Number,
						Title:     issue.Title,
						Status:    issue.Status,
						Repo:      retroNonEmptyOpt(repoKey),
						Agent:     retroNonEmptyOpt(agentKey),
						DueAt:     dueAt,
						ClosedAt:  nil,
						OverdueMs: nowMs - dueAt,
					})
				} else {
					upcomingDueCount++
				}
			} else if issue.ClosedAt != nil && *issue.ClosedAt > dueAt {
				isOverdue = true
				overdueCount++
				closedCopy := *issue.ClosedAt
				overdueItems = append(overdueItems, protocol.RetroOverdueItem{
					Id:        issue.Id,
					Number:    issue.Number,
					Title:     issue.Title,
					Status:    issue.Status,
					Repo:      retroNonEmptyOpt(repoKey),
					Agent:     retroNonEmptyOpt(agentKey),
					DueAt:     dueAt,
					ClosedAt:  &closedCopy,
					OverdueMs: *issue.ClosedAt - dueAt,
				})
			}
		}

		findingsCount := int64(len(issue.Findings))
		var unresolvedCount int64
		for _, f := range issue.Findings {
			if !f.Resolved {
				unresolvedCount++
			}
		}
		hasRework := findingsCount > 0
		if hasRework {
			reworkIssueCount++
			totalFindingsCount += findingsCount
			unresolvedFindingsCount += unresolvedCount
			reworkItems = append(reworkItems, protocol.RetroReworkItem{
				Id:              issue.Id,
				Number:          issue.Number,
				Title:           issue.Title,
				Status:          issue.Status,
				Repo:            retroNonEmptyOpt(repoKey),
				Agent:           retroNonEmptyOpt(agentKey),
				FindingsCount:   findingsCount,
				UnresolvedCount: unresolvedCount,
			})
		}

		retroGetAccum(byRepo, repoKey).record(issue.Status, isOverdue, hasRework, cycleMs)
		retroGetAccum(byAgent, agentKey).record(issue.Status, isOverdue, hasRework, cycleMs)

		tagSet := make(map[string]bool)
		for _, rawTag := range issue.Tags {
			if t := strings.TrimSpace(rawTag); t != "" {
				tagSet[t] = true
			}
		}
		if len(tagSet) == 0 {
			retroGetAccum(byTag, "").record(issue.Status, isOverdue, hasRework, cycleMs)
		} else {
			for tag := range tagSet {
				retroGetAccum(byTag, tag).record(issue.Status, isOverdue, hasRework, cycleMs)
			}
		}
	}

	sort.Slice(overdueItems, func(i, j int) bool {
		a, b := overdueItems[i], overdueItems[j]
		if a.OverdueMs != b.OverdueMs {
			return a.OverdueMs > b.OverdueMs
		}
		if a.DueAt != b.DueAt {
			return a.DueAt < b.DueAt
		}
		if a.Number != b.Number {
			return a.Number < b.Number
		}
		return a.Id < b.Id
	})
	sort.Slice(reworkItems, func(i, j int) bool {
		a, b := reworkItems[i], reworkItems[j]
		if a.FindingsCount != b.FindingsCount {
			return a.FindingsCount > b.FindingsCount
		}
		if a.UnresolvedCount != b.UnresolvedCount {
			return a.UnresolvedCount > b.UnresolvedCount
		}
		if a.Number != b.Number {
			return a.Number > b.Number
		}
		return a.Id < b.Id
	})

	return protocol.IssueRetroReport{
		Window:                  window,
		GeneratedAt:             nowMs,
		WindowStartAt:           windowStart,
		TotalIssues:             totalIssues,
		OpenCount:               openCount,
		CompletedCount:          completedCount,
		CanceledCount:           canceledCount,
		CompletionRatePct:       retroRound1Pct(completedCount, completedCount+canceledCount),
		CycleTime:               retroDurationStats(cycleSamples),
		ReviewWait:              retroDurationStats(reviewWaitSamples),
		WithDueCount:            withDueCount,
		WithoutDueCount:         withoutDueCount,
		OnTimeCount:             onTimeCount,
		OverdueCount:            overdueCount,
		UpcomingDueCount:        upcomingDueCount,
		OnTimeRatePct:           retroRound1Pct(onTimeCount, onTimeCount+overdueCount),
		OverdueRatePct:          retroRound1Pct(overdueCount, onTimeCount+overdueCount),
		ReworkIssueCount:        reworkIssueCount,
		TotalFindingsCount:      totalFindingsCount,
		UnresolvedFindingsCount: unresolvedFindingsCount,
		ReworkRatePct:           retroRound1Pct(reworkIssueCount, totalIssues),
		OverdueItems:            overdueItems,
		ReworkItems:             reworkItems,
		ByRepo:                  retroFinalizeBuckets(byRepo),
		ByTag:                   retroFinalizeBuckets(byTag),
		ByAgent:                 retroFinalizeBuckets(byAgent),
	}
}
