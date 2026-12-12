package core

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func compareTextCaseFold(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// IssueRowSortKey is one lightweight issue-card grouping/sorting key passed from the board view.
type IssueRowSortKey struct {
	Priority  *protocol.Priority
	CreatedAt int64
	UpdatedAt int64
	Repo      *string
	Owner     *string
	Agent     *string
	Parent    *string
}

// IssueGroupBucket is one grouped bucket of indices into the caller's card slice.
type IssueGroupBucket struct {
	Key     string
	Indices []uint32
}

// TimelineTickData is one tick along the timeline horizontal axis.
type TimelineTickData struct {
	DayMs          int64
	DateKey        string
	DayOfMonth     uint32
	WeekdayIndex   uint32
	IsMonday       bool
	IsWeekend      bool
	IsToday        bool
	IsFirstOfMonth bool
}

// TimelineMonthBandData is one month header band spanning consecutive timeline ticks.
type TimelineMonthBandData struct {
	Key        string
	Year       int32
	Month      uint32
	StartIndex uint32
	SpanDays   uint32
}

// TimelineAxisData holds the computed timeline axis range, daily ticks, and month bands.
type TimelineAxisData struct {
	RangeStartMs int64
	RangeEndMs   int64
	TotalDays    uint32
	Ticks        []TimelineTickData
	Months       []TimelineMonthBandData
}

// MonthCellData is one calendar cell inside a Mon–Sun month grid.
type MonthCellData struct {
	DayMs        int64
	DateKey      string
	Year         int32
	Month        uint32
	Day          uint32
	WeekdayIndex uint32
	InMonth      bool
	IsToday      bool
	IsWeekend    bool
}

// MonthGridData is a complete Mon–Sun calendar month grid (len(Cells) is always a multiple of 7).
type MonthGridData struct {
	Year       int32
	Month      uint32
	StartMs    int64
	EndMs      int64
	TodayDayMs int64
	Cells      []MonthCellData
}

// TimelineDragOutcome is the result of dragging or resizing a timeline bar by deltaDays.
type TimelineDragOutcome struct {
	StartMs      int64
	EndMs        int64
	DurationDays int64
	StartAt      *int64
	DueAt        *int64
	Span         protocol.IssueScheduleSpan
}

func issuePriorityRank(p *protocol.Priority) uint8 {
	if p == nil {
		return 4
	}
	switch *p {
	case protocol.PriorityUrgent:
		return 0
	case protocol.PriorityHigh:
		return 1
	case protocol.PriorityMedium:
		return 2
	case protocol.PriorityLow:
		return 3
	default:
		return 4
	}
}

func parsePriorityKey(k string) *protocol.Priority {
	p, ok := protocol.ParsePriority(k)
	if !ok {
		return nil
	}
	return &p
}

func ownerGroupRank(key string) uint8 {
	switch {
	case key == "":
		return 3
	case key == protocol.LocalUserParticipant:
		return 0
	case strings.HasPrefix(key, "user:"):
		return 1
	default:
		return 2
	}
}

// EligibleParentIDs returns eligible parent issue IDs for issueID: excludes self and all
// transitive descendants, sorted by number ascending.
func EligibleParentIDs(issueID string, allIssues []protocol.Issue) []string {
	byParent := make(map[string][]string)
	for i := range allIssues {
		if allIssues[i].Parent != nil {
			byParent[*allIssues[i].Parent] = append(byParent[*allIssues[i].Parent], allIssues[i].Id)
		}
	}
	excluded := map[string]struct{}{issueID: {}}
	stack := []string{issueID}
	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, child := range byParent[curr] {
			if _, seen := excluded[child]; !seen {
				excluded[child] = struct{}{}
				stack = append(stack, child)
			}
		}
	}
	kept := make([]*protocol.Issue, 0, len(allIssues))
	for i := range allIssues {
		if _, skip := excluded[allIssues[i].Id]; !skip {
			kept = append(kept, &allIssues[i])
		}
	}
	slices.SortStableFunc(kept, func(a, b *protocol.Issue) int {
		return cmp.Compare(a.Number, b.Number)
	})
	out := make([]string, len(kept))
	for i, iss := range kept {
		out[i] = iss.Id
	}
	return out
}

// EligibleBlockerIDs returns eligible blocker issue IDs for issueID: excludes self and any
// issue that would form a dependency cycle.
func EligibleBlockerIDs(issueID string, allIssues []protocol.Issue) []string {
	edges := make(map[string][]string)
	for i := range allIssues {
		item := &allIssues[i]
		for _, blocker := range item.BlockedBy {
			edges[item.Id] = append(edges[item.Id], blocker)
		}
		if item.Parent != nil {
			edges[*item.Parent] = append(edges[*item.Parent], item.Id)
		}
	}
	reaches := func(start string) bool {
		if issueID == "" {
			return false
		}
		visited := map[string]struct{}{start: {}}
		stack := []string{start}
		for len(stack) > 0 {
			curr := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if curr == issueID {
				return true
			}
			for _, next := range edges[curr] {
				if _, seen := visited[next]; !seen {
					visited[next] = struct{}{}
					stack = append(stack, next)
				}
			}
		}
		return false
	}
	kept := make([]*protocol.Issue, 0, len(allIssues))
	for i := range allIssues {
		if allIssues[i].Id != issueID && !reaches(allIssues[i].Id) {
			kept = append(kept, &allIssues[i])
		}
	}
	slices.SortStableFunc(kept, func(a, b *protocol.Issue) int {
		return cmp.Compare(a.Number, b.Number)
	})
	out := make([]string, len(kept))
	for i, iss := range kept {
		out[i] = iss.Id
	}
	return out
}

// EligibleRelationIDs returns eligible non-blocking relation issue IDs for issueID:
// excludes self, sorted by number ascending.
func EligibleRelationIDs(issueID string, allIssues []protocol.Issue) []string {
	kept := make([]*protocol.Issue, 0, len(allIssues))
	for i := range allIssues {
		if allIssues[i].Id != issueID {
			kept = append(kept, &allIssues[i])
		}
	}
	slices.SortStableFunc(kept, func(a, b *protocol.Issue) int {
		return cmp.Compare(a.Number, b.Number)
	})
	out := make([]string, len(kept))
	for i, iss := range kept {
		out[i] = iss.Id
	}
	return out
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// GroupCardIndices groups card indices by groupBy (`none`, `repo`, `owner`, `agent`,
// `priority`, `parent`) in canonical display order.
func GroupCardIndices(entries []IssueRowSortKey, groupBy string, parentNumbers map[string]int64) []IssueGroupBucket {
	if groupBy == "none" {
		indices := make([]uint32, len(entries))
		for i := range entries {
			indices[i] = uint32(i)
		}
		return []IssueGroupBucket{{Key: "", Indices: indices}}
	}
	byKey := make(map[string][]uint32)
	for idx, row := range entries {
		key := ""
		switch groupBy {
		case "repo":
			key = derefStr(row.Repo)
		case "owner":
			key = derefStr(row.Owner)
		case "agent":
			key = derefStr(row.Agent)
		case "priority":
			if row.Priority != nil {
				key = string(*row.Priority)
			}
		case "parent":
			key = derefStr(row.Parent)
		}
		byKey[key] = append(byKey[key], uint32(idx))
	}
	buckets := make([]IssueGroupBucket, 0, len(byKey))
	for k, indices := range byKey {
		buckets = append(buckets, IssueGroupBucket{Key: k, Indices: indices})
	}
	slices.SortFunc(buckets, func(a, b IssueGroupBucket) int {
		switch groupBy {
		case "priority":
			return cmp.Compare(issuePriorityRank(parsePriorityKey(a.Key)), issuePriorityRank(parsePriorityKey(b.Key)))
		case "owner":
			if c := cmp.Compare(ownerGroupRank(a.Key), ownerGroupRank(b.Key)); c != 0 {
				return c
			}
			return compareTextCaseFold(a.Key, b.Key)
		case "parent":
			aEmpty := a.Key == ""
			bEmpty := b.Key == ""
			if aEmpty != bEmpty {
				if !aEmpty {
					return -1
				}
				return 1
			}
			na, okA := parentNumbers[a.Key]
			nb, okB := parentNumbers[b.Key]
			if okA && okB {
				return cmp.Compare(na, nb)
			}
			return compareTextCaseFold(a.Key, b.Key)
		default:
			aEmpty := a.Key == ""
			bEmpty := b.Key == ""
			if aEmpty != bEmpty {
				if !aEmpty {
					return -1
				}
				return 1
			}
			return compareTextCaseFold(a.Key, b.Key)
		}
	})
	return buckets
}

// OrderRowIndices returns a stable ordering of row indices by ordering (`manual`, `priority`, `updated`, `created`).
func OrderRowIndices(entries []IssueRowSortKey, ordering string) []uint32 {
	indices := make([]uint32, len(entries))
	for i := range entries {
		indices[i] = uint32(i)
	}
	if ordering == "manual" {
		return indices
	}
	slices.SortFunc(indices, func(ai, bi uint32) int {
		a := entries[ai]
		b := entries[bi]
		ord := 0
		switch ordering {
		case "priority":
			ord = cmp.Compare(issuePriorityRank(a.Priority), issuePriorityRank(b.Priority))
		case "updated":
			ord = cmp.Compare(b.UpdatedAt, a.UpdatedAt)
		case "created":
			ord = cmp.Compare(b.CreatedAt, a.CreatedAt)
		}
		if ord != 0 {
			return ord
		}
		return cmp.Compare(ai, bi)
	})
	return indices
}

func formatUTCDate(t time.Time) string {
	return fmt.Sprintf("%04d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
}

// FormatISODate formats UTC milliseconds as `YYYY-MM-DD`, or `""` when ms <= 0.
func FormatISODate(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return formatUTCDate(time.UnixMilli(ms).UTC())
}

func monSunIndex(t time.Time) uint32 {
	return uint32((int(t.Weekday()) + 6) % 7)
}

// BuildTimelineAxis builds the timeline horizontal axis (range bounds, daily ticks, and month bands)
// for scale (`week`, `month`, `quarter`).
func BuildTimelineAxis(scale string, minDayMs, maxDayMs, todayDayMs int64) TimelineAxisData {
	const dayMs = int64(protocol.DayMs)
	var minDays, padBefore, padAfter int64
	switch scale {
	case "week":
		minDays, padBefore, padAfter = 28, 7, 21
	case "quarter":
		minDays, padBefore, padAfter = 98, 14, 60
	default:
		minDays, padBefore, padAfter = 45, 10, 30
	}
	rangeStartMs := minDayMs - padBefore*dayMs
	if scale != "week" {
		d := time.UnixMilli(rangeStartMs).UTC()
		rangeStartMs -= int64(monSunIndex(d)) * dayMs
	}
	rangeEndMs := max(maxDayMs+padAfter*dayMs, rangeStartMs+(minDays-1)*dayMs)
	totalDaysSigned := max(((rangeEndMs-rangeStartMs)/dayMs)+1, 0)
	totalDays := uint32(totalDaysSigned)

	ticks := make([]TimelineTickData, 0, totalDays)
	var months []TimelineMonthBandData
	for i := range totalDays {
		dMs := rangeStartMs + int64(i)*dayMs
		date := time.UnixMilli(dMs).UTC()
		year := int32(date.Year())
		month := uint32(date.Month())
		dayOfMonth := uint32(date.Day())
		weekdayIdx := monSunIndex(date)
		ticks = append(ticks, TimelineTickData{
			DayMs:          dMs,
			DateKey:        formatUTCDate(date),
			DayOfMonth:     dayOfMonth,
			WeekdayIndex:   weekdayIdx,
			IsMonday:       weekdayIdx == 0,
			IsWeekend:      weekdayIdx >= 5,
			IsToday:        dMs == todayDayMs,
			IsFirstOfMonth: dayOfMonth == 1,
		})
		if n := len(months); n > 0 && months[n-1].Year == year && months[n-1].Month == month {
			months[n-1].SpanDays++
		} else {
			months = append(months, TimelineMonthBandData{
				Key:        fmt.Sprintf("%d-%d", year, month),
				Year:       year,
				Month:      month,
				StartIndex: i,
				SpanDays:   1,
			})
		}
	}
	if months == nil {
		months = []TimelineMonthBandData{}
	}
	return TimelineAxisData{
		RangeStartMs: rangeStartMs,
		RangeEndMs:   rangeEndMs,
		TotalDays:    totalDays,
		Ticks:        ticks,
		Months:       months,
	}
}

// BuildMonthGrid builds a Mon–Sun UTC calendar grid for (year, month) (1-based month,
// normalized across year overflow/underflow).
func BuildMonthGrid(year, month int32, todayDayMs int64) MonthGridData {
	const dayMs = int64(protocol.DayMs)
	totalMonths := int(year)*12 + (int(month) - 1)
	rem := totalMonths % 12
	if rem < 0 {
		rem += 12
	}
	targetYear := (totalMonths - rem) / 12
	targetMonth := rem + 1

	firstDate := time.Date(targetYear, time.Month(targetMonth), 1, 0, 0, 0, 0, time.UTC)
	daysInMonth := time.Date(targetYear, time.Month(targetMonth+1), 0, 0, 0, 0, 0, time.UTC).Day()
	firstDayMs := firstDate.UnixMilli()
	leading := int(monSunIndex(firstDate))
	totalCells := ((leading + daysInMonth + 6) / 7) * 7
	gridStartMs := firstDayMs - int64(leading)*dayMs
	gridEndMs := gridStartMs + int64(totalCells-1)*dayMs

	cells := make([]MonthCellData, 0, totalCells)
	for i := range totalCells {
		dMs := gridStartMs + int64(i)*dayMs
		date := time.UnixMilli(dMs).UTC()
		cellYear := int32(date.Year())
		cellMonth := uint32(date.Month())
		cellDay := uint32(date.Day())
		weekdayIdx := monSunIndex(date)
		cells = append(cells, MonthCellData{
			DayMs:        dMs,
			DateKey:      formatUTCDate(date),
			Year:         cellYear,
			Month:        cellMonth,
			Day:          cellDay,
			WeekdayIndex: weekdayIdx,
			InMonth:      cellYear == int32(targetYear) && cellMonth == uint32(targetMonth),
			IsToday:      dMs == todayDayMs,
			IsWeekend:    weekdayIdx >= 5,
		})
	}
	return MonthGridData{
		Year:       int32(targetYear),
		Month:      uint32(targetMonth),
		StartMs:    gridStartMs,
		EndMs:      gridEndMs,
		TodayDayMs: todayDayMs,
		Cells:      cells,
	}
}

// ComputeTimelineDrag computes snapped [StartMs, EndMs] and API date patch for timeline bar
// drag/resize (`move`, `resize-start`, `resize-end`).
func ComputeTimelineDrag(span protocol.IssueScheduleSpan, mode string, deltaDays int64) TimelineDragOutcome {
	const dayMs = int64(protocol.DayMs)
	shift := deltaDays * dayMs
	build := func(startMs, endMs int64, startAt, dueAt *int64) TimelineDragOutcome {
		durationDays := max(((endMs-startMs)/dayMs)+1, 1)
		hasExplicitStart := span.HasExplicitStart || startAt != nil
		hasExplicitDue := span.HasExplicitDue || dueAt != nil
		nextSpan := protocol.IssueScheduleSpan{
			StartMs:          startMs,
			EndMs:            endMs,
			DurationDays:     durationDays,
			HasExplicitStart: hasExplicitStart,
			HasExplicitDue:   hasExplicitDue,
			RolledUp:         span.RolledUp && !hasExplicitStart && !hasExplicitDue,
			Overdue:          span.Overdue,
		}
		return TimelineDragOutcome{
			StartMs:      startMs,
			EndMs:        endMs,
			DurationDays: durationDays,
			StartAt:      startAt,
			DueAt:        dueAt,
			Span:         nextSpan,
		}
	}
	switch mode {
	case "resize-start":
		startMs := min(span.EndMs, span.StartMs+shift)
		keepsDue := span.HasExplicitDue || span.EndMs != startMs
		sVal := startMs
		var dPtr *int64
		if keepsDue {
			dVal := span.EndMs
			dPtr = &dVal
		}
		return build(startMs, span.EndMs, &sVal, dPtr)
	case "resize-end":
		endMs := max(span.StartMs, span.EndMs+shift)
		keepsStart := span.HasExplicitStart || endMs != span.StartMs
		var sPtr *int64
		if keepsStart {
			sVal := span.StartMs
			sPtr = &sVal
		}
		eVal := endMs
		return build(span.StartMs, endMs, sPtr, &eVal)
	default:
		both := !span.HasExplicitStart && !span.HasExplicitDue
		startMs := span.StartMs + shift
		endMs := span.EndMs + shift
		var sPtr, ePtr *int64
		if both || span.HasExplicitStart {
			v := startMs
			sPtr = &v
		}
		if both || span.HasExplicitDue {
			v := endMs
			ePtr = &v
		}
		return build(startMs, endMs, sPtr, ePtr)
	}
}

func RankedTags(issues []protocol.Issue) []string {
	type stat struct {
		count  int
		latest int64
	}
	seen := make(map[string]stat)
	for _, issue := range issues {
		for _, raw := range issue.Tags {
			tag := strings.TrimSpace(raw)
			if tag == "" {
				continue
			}
			st, ok := seen[tag]
			if !ok {
				st = stat{count: 0, latest: issue.CreatedAt}
			}
			st.count++
			if issue.CreatedAt > st.latest {
				st.latest = issue.CreatedAt
			}
			seen[tag] = st
		}
	}
	type entry struct {
		tag string
		st  stat
	}
	ranked := make([]entry, 0, len(seen))
	for k, v := range seen {
		ranked = append(ranked, entry{tag: k, st: v})
	}
	slices.SortFunc(ranked, func(a, b entry) int {
		if c := cmp.Compare(b.st.count, a.st.count); c != 0 {
			return c
		}
		if c := cmp.Compare(b.st.latest, a.st.latest); c != 0 {
			return c
		}
		return strings.Compare(a.tag, b.tag)
	})
	out := make([]string, len(ranked))
	for i, e := range ranked {
		out[i] = e.tag
	}
	return out
}

const IssueListDefaultLimit uint32 = 10

func IssueListIssues(all []protocol.Issue, repo *string, status *protocol.IssueStatus, tag *string, limit *uint32) []protocol.Issue {
	present := func(v *string) *string {
		if v == nil {
			return nil
		}
		t := strings.TrimSpace(*v)
		if t == "" {
			return nil
		}
		return &t
	}
	lim := int64(IssueListDefaultLimit)
	if limit != nil && *limit > 0 {
		lim = int64(*limit)
	}
	filter := protocol.IssueFilter{
		Status: status,
		Repo:   present(repo),
		Tag:    present(tag),
		Limit:  &lim,
	}
	return PickIssues(all, filter, 0)
}
