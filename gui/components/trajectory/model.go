package trajectory

import (
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// StepFilter narrows the step list by semantic kind.
type StepFilter string

const (
	StepFilterAll      StepFilter = "all"
	StepFilterTools    StepFilter = "tools"
	StepFilterThoughts StepFilter = "thoughts"
	StepFilterMessages StepFilter = "messages"
	StepFilterErrors   StepFilter = "errors"
)

// StepFilters lists every filter pill in display order.
var StepFilters = []StepFilter{StepFilterAll, StepFilterTools, StepFilterThoughts, StepFilterMessages, StepFilterErrors}

// SwimlaneScale picks how the waterfall maps time to width.
type SwimlaneScale string

const (
	// ScaleDuration gives every run a width proportional to its active time.
	ScaleDuration SwimlaneScale = "duration"
	// ScaleWall lays runs out on one shared wall-clock axis.
	ScaleWall SwimlaneScale = "wall"
)

// SwimlaneScales lists the scale toggle options.
var SwimlaneScales = []SwimlaneScale{ScaleDuration, ScaleWall}

// InspectorTab selects the StepInspector body.
type InspectorTab string

const (
	InspectorSummary InspectorTab = "summary"
	InspectorPayload InspectorTab = "payload"
	InspectorResult  InspectorTab = "result"
)

// InspectorTabs lists the inspector tabs in display order.
var InspectorTabs = []InspectorTab{InspectorSummary, InspectorPayload, InspectorResult}

// StepKind is the semantic classification of one trajectory event.
type StepKind string

const (
	KindMessage StepKind = "message"
	KindThought StepKind = "thought"
	KindTool    StepKind = "tool"
	KindError   StepKind = "error"
	KindTurn    StepKind = "turn"
	KindStatus  StepKind = "status"
)

// StepTone is the semantic colour family of one step.
type StepTone string

const (
	ToneLeaf  StepTone = "leaf"
	ToneWheat StepTone = "wheat"
	ToneBerry StepTone = "berry"
	ToneWater StepTone = "water"
	ToneBad   StepTone = "bad"
	ToneMuted StepTone = "muted"
)

// IsErrorStep reports run errors, failed run ends and failed tool calls/results.
func IsErrorStep(ev protocol.SessionEvent) bool {
	switch ev.Type {
	case protocol.SessionEventTypeRunError:
		return true
	case protocol.SessionEventTypeRunEnd:
		return ev.IsFailure()
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return ev.Ok != nil && !*ev.Ok
	}
	return false
}

// IsToolStep reports tool calls.
func IsToolStep(ev protocol.SessionEvent) bool { return ev.Type == protocol.SessionEventTypeToolCall }

// IsThoughtStep reports assistant thinking.
func IsThoughtStep(ev protocol.SessionEvent) bool {
	return ev.Type == protocol.SessionEventTypeAssistantThinking
}

// IsMessageStep reports user and assistant messages.
func IsMessageStep(ev protocol.SessionEvent) bool {
	return ev.Type == protocol.SessionEventTypeUserMessage || ev.Type == protocol.SessionEventTypeAssistantMessage
}

// MatchesStepFilter applies filter to one step.
func MatchesStepFilter(ev protocol.SessionEvent, filter StepFilter) bool {
	switch filter {
	case StepFilterTools:
		return IsToolStep(ev)
	case StepFilterThoughts:
		return IsThoughtStep(ev)
	case StepFilterMessages:
		return IsMessageStep(ev)
	case StepFilterErrors:
		return IsErrorStep(ev)
	}
	return true
}

// StepKindOf classifies one event.
func StepKindOf(ev protocol.SessionEvent) StepKind {
	if IsErrorStep(ev) && ev.Type == protocol.SessionEventTypeRunError {
		return KindError
	}
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeAssistantMessage:
		return KindMessage
	case protocol.SessionEventTypeAssistantThinking:
		return KindThought
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return KindTool
	case protocol.SessionEventTypeRunError:
		return KindError
	case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeRunEnd:
		return KindTurn
	}
	return KindStatus
}

// StepBadge is the localized label and icon of one step.
type StepBadge struct {
	Label string
	Icon  string
}

// StepIcon maps an event to its icon name.
func StepIcon(ev protocol.SessionEvent) string {
	if IsErrorStep(ev) {
		return "cross"
	}
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeAssistantMessage:
		return "chat"
	case protocol.SessionEventTypeAssistantThinking:
		return "idea"
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		if ev.Tool != nil {
			if ic := toolIconFromName(*ev.Tool); ic != "" {
				return ic
			}
		}
		if ev.Action != nil {
			switch *ev.Action {
			case protocol.ToolActionReadFile:
				return "file"
			case protocol.ToolActionEditFile:
				return "edit"
			case protocol.ToolActionSearch:
				return "search"
			case protocol.ToolActionWeb:
				return "web"
			case protocol.ToolActionMcp:
				return "plug"
			case protocol.ToolActionWait:
				return "wait"
			}
		}
		return "terminal"
	case protocol.SessionEventTypePermissionRequest, protocol.SessionEventTypePermissionResolved:
		return "lock"
	case protocol.SessionEventTypeInteractionRequest, protocol.SessionEventTypeInteractionResolved:
		return "reply"
	case protocol.SessionEventTypeLlmRetry:
		return "retry"
	case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeRunEnd:
		return "log"
	case protocol.SessionEventTypeHookNotice:
		return "warn"
	case protocol.SessionEventTypeSubagentReport, protocol.SessionEventTypeSubagentActivity:
		return "agents"
	}
	return "bolt"
}

func toolIconFromName(toolName string) string {
	low := strings.ToLower(strings.TrimSpace(toolName))
	switch {
	case strings.Contains(low, "plan") || strings.Contains(low, "todo") || strings.Contains(low, "update_steps"):
		return "listOrdered"
	case strings.Contains(low, "subagent") || strings.Contains(low, "swarm") || low == "task" || low == "agent":
		return "agents"
	case strings.Contains(low, "ask") || strings.Contains(low, "question"):
		return "help"
	case strings.Contains(low, "delete") || strings.Contains(low, "remove"):
		return "delete"
	case strings.Contains(low, "write_file") || strings.Contains(low, "write_to_file") || low == "write":
		return "add"
	case strings.Contains(low, "edit") || strings.Contains(low, "replace") || strings.Contains(low, "patch"):
		return "edit"
	case strings.Contains(low, "list_dir") || low == "ls":
		return "folder"
	case strings.Contains(low, "read") || strings.Contains(low, "view_file"):
		return "file"
	case strings.Contains(low, "memory"):
		return "memory"
	case strings.Contains(low, "note") || strings.Contains(low, "wiki"):
		return "notes"
	default:
		return ""
	}
}

// StepKindBadge returns the semantic badge for one step.
func StepKindBadge(ev protocol.SessionEvent) StepBadge {
	if IsErrorStep(ev) {
		return StepBadge{Label: lblKindError(), Icon: "cross"}
	}
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage:
		return StepBadge{Label: lblKindAsked(), Icon: "chat"}
	case protocol.SessionEventTypeAssistantMessage:
		return StepBadge{Label: lblKindReply(), Icon: "chat"}
	case protocol.SessionEventTypeAssistantThinking:
		return StepBadge{Label: lblKindThought(), Icon: "idea"}
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return StepBadge{Label: lblKindTool(), Icon: StepIcon(ev)}
	case protocol.SessionEventTypeLlmRetry:
		return StepBadge{Label: lblKindStatus(), Icon: "retry"}
	case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeRunEnd:
		return StepBadge{Label: lblKindTurn(), Icon: "log"}
	}
	return StepBadge{Label: lblKindStatus(), Icon: "info"}
}

// StepToneOf returns the semantic colour family of one step.
func StepToneOf(ev protocol.SessionEvent) StepTone {
	if IsErrorStep(ev) {
		return ToneBad
	}
	switch ev.Type {
	case protocol.SessionEventTypeToolCall:
		if ev.Action != nil {
			switch *ev.Action {
			case protocol.ToolActionEditFile:
				return ToneLeaf
			case protocol.ToolActionRunCommand:
				return ToneWheat
			case protocol.ToolActionWait:
				return ToneMuted
			}
		}
		return ToneWater
	case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeMemoryRecalled,
		protocol.SessionEventTypeAssistantThinking, protocol.SessionEventTypeToolResult:
		return ToneWater
	case protocol.SessionEventTypeAssistantMessage:
		return ToneLeaf
	case protocol.SessionEventTypeLlmRetry, protocol.SessionEventTypePermissionRequest,
		protocol.SessionEventTypeInteractionRequest, protocol.SessionEventTypeHookNotice,
		protocol.SessionEventTypeSubagentActivity:
		return ToneWheat
	case protocol.SessionEventTypeSubagentReport:
		return ToneWater
	case protocol.SessionEventTypeRunError:
		return ToneBerry
	}
	return ToneMuted
}

// FormatCompactTokens renders 950 / 1.2k / 3.4m.
func FormatCompactTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fm", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	}
	return fmt.Sprintf("%d", n)
}

// StepText is the primary display text of a step (usage steps show tokens).
func StepText(ev protocol.SessionEvent) string {
	if ev.Text != "" {
		return ev.Text
	}
	if ev.Type == protocol.SessionEventTypeLlmUsage && ev.Tokens != nil {
		return lblTokensInOut(FormatCompactTokens(ev.Tokens.Input+ev.Tokens.CacheRead), FormatCompactTokens(ev.Tokens.Output))
	}
	return ""
}

// CompactTokenBadge renders `in/out` when the step carries non-zero usage.
func CompactTokenBadge(ev protocol.SessionEvent) string {
	if ev.Tokens == nil {
		return ""
	}
	in := ev.Tokens.Input + ev.Tokens.CacheRead
	out := ev.Tokens.Output
	if in+out <= 0 {
		return ""
	}
	return FormatCompactTokens(in) + "/" + FormatCompactTokens(out)
}

// StepHaystack is the lower-case searchable text of a step: tag, body, tool, input and output.
func StepHaystack(ev protocol.SessionEvent, tag string) string {
	parts := []string{tag, StepText(ev)}
	if ev.Tool != nil {
		parts = append(parts, *ev.Tool)
	}
	if ev.Input != nil {
		parts = append(parts, *ev.Input)
	}
	if ev.Output != nil {
		parts = append(parts, *ev.Output)
	}
	return strings.ToLower(strings.Join(parts, "\n"))
}

// SecondsText formats a millisecond duration (`240ms`, `3.2s`, `2m05s`).
func SecondsText(ms int64) string {
	switch {
	case ms < 0:
		ms = 0
		fallthrough
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	}
	return fmt.Sprintf("%dm%02ds", ms/60_000, (ms%60_000)/1000)
}

// TokensText formats a token count for summaries.
func TokensText(n int64) string { return FormatCompactTokens(n) }

// CacheHit returns the cache-hit ratio (0..1) of a summary and whether any input exists.
func CacheHit(s protocol.TrajectorySummary) (float64, bool) {
	total := s.Input + s.CacheRead
	if total <= 0 {
		return 0, false
	}
	return float64(s.CacheRead) / float64(total), true
}

// SummaryText renders the bottom summary line of a trajectory.
func SummaryText(s protocol.TrajectorySummary) string {
	parts := []string{
		lblRunsN(s.Runs),
		lblStepsN(s.Steps),
		lblModelTime(SecondsText(s.ModelMs)),
		lblToolTime(SecondsText(s.ToolMs)),
	}
	if hit, ok := CacheHit(s); ok {
		parts = append(parts,
			lblCacheHit(int(hit*100+0.5)),
			lblTokensInOut(TokensText(s.Input+s.CacheRead), TokensText(s.Output)),
		)
	}
	return strings.Join(parts, " · ")
}

// EmptyProjection is what a trajectory view draws before the first projection arrives.
func EmptyProjection() protocol.SessionTrajectoryProjection {
	return trajectory.ProjectTrajectory(nil, 0)
}

// ProjectEvents builds a projection from raw events (convenience for callers/tests).
func ProjectEvents(events []protocol.SessionEvent, endMs int64) protocol.SessionTrajectoryProjection {
	return trajectory.ProjectTrajectory(events, endMs)
}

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

// SubagentSummary is the per-run subagent progress the server settles.
type SubagentSummary = protocol.SessionSubagents

// maxThreadDepth caps nesting so a malformed parent cycle cannot recurse the indent.
const maxThreadDepth = 4

// ThreadStatus is a subagent status with an "unknown" fallback for threads that report none.
type ThreadStatus string

const (
	ThreadPendingInit ThreadStatus = "pendingInit"
	ThreadRunning     ThreadStatus = "running"
	ThreadInterrupted ThreadStatus = "interrupted"
	ThreadCompleted   ThreadStatus = "completed"
	ThreadErrored     ThreadStatus = "errored"
	ThreadShutdown    ThreadStatus = "shutdown"
	ThreadNotFound    ThreadStatus = "notFound"
	ThreadUnknown     ThreadStatus = "unknown"
)

// ThreadView is one subagent thread with its derived display facts.
type ThreadView struct {
	Thread     protocol.SubagentThread
	Name       string
	Depth      int
	Status     ThreadStatus
	Activity   string
	Parent     string
	StepsDone  int
	StepsTotal int
}

// Key identifies a thread within a session+run for expand state.
func (t ThreadView) Key(session, run string) string {
	return session + ":" + run + ":" + t.Thread.ThreadId
}

// WaitLine is one "who waits on whom" banner line.
type WaitLine struct {
	Key  string
	Text string
}

// SubagentView is the derived model of a SubagentSummary.
type SubagentView struct {
	Threads []ThreadView
	Waits   []WaitLine
	names   map[string]string
	root    string
}

// Name resolves a thread id to its display name ("Root" for the root thread).
func (v SubagentView) Name(id string) string {
	if id == v.root {
		return lblSubagentRoot()
	}
	if n, ok := v.names[id]; ok {
		return n
	}
	return id
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// DescribeSubagents derives names, nesting depth, status and wait banners.
func DescribeSubagents(s SubagentSummary) SubagentView {
	v := SubagentView{names: make(map[string]string, len(s.Threads)), root: s.RootThreadId}
	parentOf := make(map[string]string, len(s.Threads))
	for _, th := range s.Threads {
		name := deref(th.Task)
		if name == "" {
			name = deref(th.AgentName)
		}
		if name == "" {
			name = th.ThreadId
		}
		v.names[th.ThreadId] = name
		parentOf[th.ThreadId] = deref(th.ParentThreadId)
	}
	for _, th := range s.Threads {
		tv := ThreadView{Thread: th, Name: v.names[th.ThreadId], Status: ThreadUnknown, Parent: parentOf[th.ThreadId]}
		if th.Status != nil {
			tv.Status = ThreadStatus(*th.Status)
		}
		tv.Depth = threadDepth(th.ThreadId, parentOf)
		tv.Activity = deref(th.LastActivity)
		if tv.Activity == "" && th.LastAction != nil {
			tv.Activity = string(*th.LastAction)
		}
		if th.Steps != nil {
			tv.StepsTotal = len(*th.Steps)
			for _, st := range *th.Steps {
				if st.Status == protocol.SubagentStepStatusCompleted {
					tv.StepsDone++
				}
			}
		}
		v.Threads = append(v.Threads, tv)
	}
	disconnected := s.DisconnectedAt != nil
	for _, w := range s.Waits {
		who := v.Name(w.ThreadId)
		targets := make([]string, len(w.Targets))
		for i, t := range w.Targets {
			targets[i] = v.Name(t)
		}
		v.Waits = append(v.Waits, WaitLine{
			Key:  w.ThreadId + "/" + w.CallId,
			Text: waitText(who, targets, disconnected),
		})
	}
	return v
}

func threadDepth(id string, parentOf map[string]string) int {
	seen := map[string]bool{id: true}
	d := 0
	cur := parentOf[id]
	for cur != "" && !seen[cur] && d < maxThreadDepth {
		seen[cur] = true
		d++
		cur = parentOf[cur]
	}
	return d
}

func waitText(who string, targets []string, disconnected bool) string {
	switch {
	case len(targets) == 0 && disconnected:
		return fmt.Sprintf("%s was last waiting for a message", who)
	case len(targets) == 0:
		return fmt.Sprintf("%s is waiting for a message", who)
	case disconnected:
		return fmt.Sprintf("%s was last waiting for %s", who, strings.Join(targets, ", "))
	}
	return fmt.Sprintf("%s is waiting for %s", who, strings.Join(targets, ", "))
}

// StatusLabel is the English status pill text.
func (s ThreadStatus) Label() string {
	switch s {
	case ThreadPendingInit:
		return "Starting"
	case ThreadRunning:
		return "Running"
	case ThreadInterrupted:
		return "Interrupted"
	case ThreadCompleted:
		return "Completed"
	case ThreadErrored:
		return "Failed"
	case ThreadShutdown:
		return "Shut down"
	case ThreadNotFound:
		return "Not found"
	}
	return "Unknown"
}

// ContextSaturation is the context-window fill of a session.
type ContextSaturation struct {
	Used       int64
	Window     int64
	Pct        int
	HasContext bool
}

// SaturationLevel buckets Pct: ok (<65), warn (>=65), bad (>=85).
type SaturationLevel int

const (
	SaturationOK SaturationLevel = iota
	SaturationWarn
	SaturationBad
)

// ContextSaturationOf derives saturation from settled telemetry.
func ContextSaturationOf(t protocol.SessionTelemetry) ContextSaturation {
	var c ContextSaturation
	if t.ContextUsed != nil {
		c.Used = *t.ContextUsed
	}
	if t.ContextWindow != nil {
		c.Window = *t.ContextWindow
	}
	c.HasContext = c.Window > 0
	if c.HasContext {
		pct := (float64(c.Used)/float64(c.Window))*100 + 0.5
		c.Pct = int(min(100, max(0, pct)))
	}
	return c
}

// Level returns the warning bucket of the saturation.
func (c ContextSaturation) Level() SaturationLevel {
	switch {
	case c.Pct >= 85:
		return SaturationBad
	case c.Pct >= 65:
		return SaturationWarn
	}
	return SaturationOK
}
