package trajectory

import (
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// RowSpec is one step row: the event plus the server-settled per-step meta.
type RowSpec struct {
	Step       protocol.SessionEvent
	Tag        string
	DurationMs int64
	HasTiming  bool
	Meta       protocol.TrajectoryStepMeta
	HasMeta    bool
	// Markable is true for top-level user messages when a Mark Wrong handler exists.
	Markable bool
}

func (r RowSpec) strMeta(p *string) string {
	if !r.HasMeta || p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// ReadableInput is the server-formatted tool input, if any.
func (r RowSpec) ReadableInput() string { return r.strMeta(r.Meta.ReadableInput) }

// CollapsedSummary is the one-line summary the server computed.
func (r RowSpec) CollapsedSummary() string { return r.strMeta(r.Meta.CollapsedSummary) }

// ToolName is the display tool name (meta first, then the raw event).
func (r RowSpec) ToolName() string {
	if n := r.strMeta(r.Meta.ToolName); n != "" {
		return n
	}
	if r.Step.Tool != nil {
		return strings.TrimSpace(*r.Step.Tool)
	}
	return ""
}

// ArgSummary is the short argument summary.
func (r RowSpec) ArgSummary() string { return r.strMeta(r.Meta.ArgSummary) }

// ResultSummary is the short result summary.
func (r RowSpec) ResultSummary() string { return r.strMeta(r.Meta.ResultSummary) }

// Target is the file target of the step, if any.
func (r RowSpec) Target() *protocol.ToolTarget {
	if r.HasMeta && r.Meta.Target != nil {
		return r.Meta.Target
	}
	return nil
}

// PayloadText is the readable input, falling back to the raw input.
func (r RowSpec) PayloadText() string {
	if s := r.ReadableInput(); s != "" {
		return s
	}
	if r.Step.Input != nil {
		return strings.TrimSpace(*r.Step.Input)
	}
	return ""
}

// ResultText is the raw tool output.
func (r RowSpec) ResultText() string {
	if r.Step.Output != nil {
		return strings.TrimSpace(*r.Step.Output)
	}
	return ""
}

// RunGroup folds one run's rows with the header facts the list needs.
type RunGroup struct {
	Key        string
	Label      string
	Summary    string
	TookMs     int64
	StepsCount int
	ToolsCount int
	TokensIn   int64
	TokensOut  int64
	Live       bool
	HasError   bool
	Rows       []RowSpec
}

// GroupOptions configures BuildRunGroups.
type GroupOptions struct {
	Filter StepFilter
	// Query is a case-insensitive text search over step text, tool, input, output and meta summaries.
	Query string
	// Working marks the newest run live.
	Working bool
	// CanMark enables Mark Wrong on top-level user messages.
	CanMark bool
	NowMs   int64
}

// HasActiveFilter reports whether a query or non-default filter is applied.
func (o GroupOptions) HasActiveFilter() bool {
	return strings.TrimSpace(o.Query) != "" || (o.Filter != "" && o.Filter != StepFilterAll)
}

func metaIndex(proj protocol.SessionTrajectoryProjection) map[int64]protocol.TrajectoryStepMeta {
	m := make(map[int64]protocol.TrajectoryStepMeta, len(proj.StepMeta))
	for _, v := range proj.StepMeta {
		m[v.Seq] = v
	}
	return m
}

func durationIndex(proj protocol.SessionTrajectoryProjection) map[int64]int64 {
	m := make(map[int64]int64, len(proj.StepDurations))
	for _, v := range proj.StepDurations {
		m[v.Seq] = v.DurationMs
	}
	return m
}

func allSteps(v protocol.TrajectoryRunView) []protocol.SessionEvent {
	if v.Asked == nil {
		return v.Steps
	}
	return append([]protocol.SessionEvent{*v.Asked}, v.Steps...)
}

// BuildRunGroups folds a projection into newest-first run groups, applying filter and search.
// Runs without any matching row are dropped.
func BuildRunGroups(proj protocol.SessionTrajectoryProjection, opts GroupOptions) []RunGroup {
	meta := metaIndex(proj)
	durs := durationIndex(proj)
	q := strings.ToLower(strings.TrimSpace(opts.Query))
	var firstAsked int64 = -1
	for _, s := range proj.Shown {
		if s.Type == protocol.SessionEventTypeUserMessage && s.Under == nil {
			firstAsked = s.Seq
			break
		}
	}
	out := make([]RunGroup, 0, len(proj.Runs))
	n := 0
	for idx, view := range proj.Runs {
		if view.Run != nil {
			n++
		}
		steps := allSteps(view)
		rows := make([]RowSpec, 0, len(steps))
		for _, step := range steps {
			if opts.Filter != "" && !MatchesStepFilter(step, opts.Filter) {
				continue
			}
			tag := StepKindBadge(step).Label
			if step.Seq == firstAsked {
				tag = lblKindAsked()
			}
			m, hasMeta := meta[step.Seq]
			if q != "" && !rowMatches(step, tag, m, hasMeta, q) {
				continue
			}
			d, hasD := durs[step.Seq]
			rows = append(rows, RowSpec{
				Step: step, Tag: tag, DurationMs: d, HasTiming: hasD, Meta: m, HasMeta: hasMeta,
				Markable: opts.CanMark && step.Type == protocol.SessionEventTypeUserMessage && step.Under == nil,
			})
		}
		if len(rows) == 0 {
			continue
		}
		out = append(out, runGroupOf(view, idx == len(proj.Runs)-1, n, steps, rows, meta, opts))
	}
	slices.Reverse(out)
	return out
}

func rowMatches(step protocol.SessionEvent, tag string, m protocol.TrajectoryStepMeta, hasMeta bool, q string) bool {
	if strings.Contains(StepHaystack(step, tag), q) {
		return true
	}
	extra := []string{fmt.Sprintf("#%d", step.Seq)}
	if hasMeta {
		for _, p := range []*string{m.ToolName, m.ArgSummary, m.ResultSummary, m.CollapsedSummary} {
			if p != nil {
				extra = append(extra, *p)
			}
		}
	}
	return strings.Contains(strings.ToLower(strings.Join(extra, " ")), q)
}

func runGroupOf(view protocol.TrajectoryRunView, isLast bool, n int, steps []protocol.SessionEvent, rows []RowSpec, meta map[int64]protocol.TrajectoryStepMeta, opts GroupOptions) RunGroup {
	g := RunGroup{
		StepsCount: len(view.Steps),
		TokensIn:   view.Summary.Input + view.Summary.CacheRead,
		TokensOut:  view.Summary.Output,
		Live:       opts.Working && isLast,
		Rows:       rows,
	}
	var first int64
	if len(steps) > 0 {
		first = steps[0].Seq
	}
	if view.Run != nil {
		g.Key = *view.Run
		g.Label = lblRunN(n)
	} else {
		g.Key = fmt.Sprintf("earlier-%d", first)
		g.Label = lblEarlier()
	}
	for _, s := range steps {
		if s.Type == protocol.SessionEventTypeToolCall {
			g.ToolsCount++
		}
		if IsErrorStep(s) {
			g.HasError = true
		}
	}
	g.TookMs = view.Summary.ModelMs + view.Summary.ToolMs
	if g.Live && len(steps) > 0 && opts.NowMs > 0 {
		g.TookMs = max(0, opts.NowMs-steps[0].Time)
	}
	g.Summary = askPreview(view, steps, meta)
	return g
}

func askPreview(view protocol.TrajectoryRunView, steps []protocol.SessionEvent, meta map[int64]protocol.TrajectoryStepMeta) string {
	var ask *protocol.SessionEvent
	if view.Asked != nil {
		ask = view.Asked
	} else {
		for i := range steps {
			if steps[i].Type == protocol.SessionEventTypeUserMessage && steps[i].Under == nil {
				ask = &steps[i]
				break
			}
		}
	}
	if ask == nil {
		return ""
	}
	if m, ok := meta[ask.Seq]; ok && m.CollapsedSummary != nil {
		return strings.TrimSpace(*m.CollapsedSummary)
	}
	return strings.TrimSpace(trajectory.CollapsedStepSummaryRaw(ask.Type, StepText(*ask)))
}

// CollapsedRuns resolves which groups render folded. overrides holds explicit user choices
// (true = collapsed); otherwise only the newest group (index 0) is open.
func CollapsedRuns(groups []RunGroup, overrides map[string]bool) map[string]bool {
	out := make(map[string]bool, len(groups))
	for i, g := range groups {
		c, ok := overrides[g.Key]
		if !ok {
			c = i > 0
		}
		if c {
			out[g.Key] = true
		}
	}
	return out
}

// Entry is one visible row with its owning group label.
type Entry struct {
	Row        RowSpec
	GroupKey   string
	GroupLabel string
	Live       bool
}

// VisibleEntries flattens the rows not hidden by a collapsed group. An active filter shows everything.
func VisibleEntries(groups []RunGroup, collapsed map[string]bool, filtered bool) []Entry {
	var out []Entry
	for _, g := range groups {
		if !filtered && collapsed[g.Key] {
			continue
		}
		for _, r := range g.Rows {
			out = append(out, Entry{Row: r, GroupKey: g.Key, GroupLabel: g.Label, Live: g.Live})
		}
	}
	return out
}

// FindEntry looks a step up in all groups (even collapsed ones).
func FindEntry(groups []RunGroup, seq int64) (Entry, bool) {
	for _, g := range groups {
		for _, r := range g.Rows {
			if r.Step.Seq == seq {
				return Entry{Row: r, GroupKey: g.Key, GroupLabel: g.Label, Live: g.Live}, true
			}
		}
	}
	return Entry{}, false
}

// AllExpanded reports whether every group is open (or a filter forces them open).
func AllExpanded(groups []RunGroup, collapsed map[string]bool, filtered bool) bool {
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if !filtered && collapsed[g.Key] {
			return false
		}
	}
	return true
}

// StepSelection moves the selection by delta through entries, clamping at the ends.
// With no current selection, +1 picks the first and -1 the last entry.
func StepSelection(entries []Entry, cur int64, hasCur bool, delta int) (int64, bool) {
	if len(entries) == 0 {
		return 0, false
	}
	idx := -1
	if hasCur {
		idx = slices.IndexFunc(entries, func(e Entry) bool { return e.Row.Step.Seq == cur })
	}
	var next int
	switch {
	case idx < 0 && delta > 0:
		next = 0
	case idx < 0:
		next = len(entries) - 1
	default:
		next = max(0, min(len(entries)-1, idx+delta))
	}
	return entries[next].Row.Step.Seq, true
}

// ErrorSeqs lists error step seqs in visual (newest-first) order. When the active filter hides
// every error it falls back to errors across the whole projection.
func ErrorSeqs(groups []RunGroup, proj protocol.SessionTrajectoryProjection) []int64 {
	var seqs []int64
	for _, g := range groups {
		for _, r := range g.Rows {
			if IsErrorStep(r.Step) {
				seqs = append(seqs, r.Step.Seq)
			}
		}
	}
	if len(seqs) > 0 {
		return seqs
	}
	for _, run := range slices.Backward(proj.Runs) {
		for _, s := range allSteps(run) {
			if IsErrorStep(s) {
				seqs = append(seqs, s.Seq)
			}
		}
	}
	return seqs
}

// NextError cycles through errs by delta (wrapping). With no current selection, +1 picks the
// first and -1 the last error.
func NextError(errs []int64, cur int64, hasCur bool, delta int) (int64, bool) {
	if len(errs) == 0 {
		return 0, false
	}
	idx := -1
	if hasCur {
		idx = slices.Index(errs, cur)
	}
	switch {
	case idx < 0 && delta > 0:
		return errs[0], true
	case idx < 0:
		return errs[len(errs)-1], true
	}
	return errs[((idx+delta)%len(errs)+len(errs))%len(errs)], true
}

// CountSteps tallies total/tool/error steps of the shown events (for filter pill counts).
func CountSteps(shown []protocol.SessionEvent) (counts map[StepFilter]int) {
	counts = map[StepFilter]int{StepFilterAll: len(shown)}
	for _, s := range shown {
		for _, f := range StepFilters[1:] {
			if MatchesStepFilter(s, f) {
				counts[f]++
			}
		}
	}
	return counts
}

// CopyTextOfStep builds the Copy Detail clipboard text of a row.
func CopyTextOfStep(row RowSpec) string {
	b := StepKindBadge(row.Step)
	var sb strings.Builder
	fmt.Fprintf(&sb, "[%s] #%d", b.Label, row.Step.Seq)
	if name := row.ToolName(); name != "" {
		sb.WriteString(" " + name)
	}
	if row.HasTiming {
		sb.WriteString(" · " + SecondsText(row.DurationMs))
	}
	if body := strings.TrimSpace(StepText(row.Step)); body != "" {
		sb.WriteString("\n\n" + StripANSI(body))
	}
	if p := row.PayloadText(); p != "" {
		sb.WriteString("\n\n" + lblPayload() + ":\n" + StripANSI(p))
	}
	if r := row.ResultText(); r != "" {
		sb.WriteString("\n\n" + lblResult() + ":\n" + StripANSI(r))
	}
	return sb.String()
}
