package trajectory_test

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizt "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/x/date"
)

func sp(s string) *string { return &s }
func bp(b bool) *bool     { return &b }
func i64p(v int64) *int64 { return &v }

var pal = design.LightPalette

func assertClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func mustFind(t *testing.T, tt *myui.Tester, id string) {
	t.Helper()
	if _, ok := tt.Find(id); !ok {
		t.Fatalf("expected element %q; texts=%q", id, tt.Texts())
	}
}

func mustNotFind(t *testing.T, tt *myui.Tester, id string) {
	t.Helper()
	if _, ok := tt.Find(id); ok {
		t.Fatalf("did not expect element %q", id)
	}
}

func click(t *testing.T, tt *myui.Tester, id string) {
	t.Helper()
	if err := tt.Click(id); err != nil {
		t.Fatalf("click %q: %v", id, err)
	}
}

func step(seq, ts int64, typ protocol.SessionEventType, run, text string) protocol.SessionEvent {
	e := protocol.NewSessionEvent(seq, 1, ts, typ, text)
	e.Run = sp(run)
	return e
}

func toolCall(seq, ts int64, run, tool, input string, ok *bool, output string) protocol.SessionEvent {
	e := step(seq, ts, protocol.SessionEventTypeToolCall, run, tool)
	act := protocol.ToolActionRunCommand
	e.Action = &act
	e.Tool = sp(tool)
	e.Input = sp(input)
	e.Ok = ok
	if output != "" {
		e.Output = sp(output)
	}
	return e
}

// fixtureEvents: run r1 (user, thinking, failing bash tool, assistant) then run r2 (user, assistant).
func fixtureEvents() []protocol.SessionEvent {
	res := protocol.NewSessionEvent(4, 1, 4_000, protocol.SessionEventTypeToolResult, "")
	res.Run = sp("r1")
	call := int64(3)
	res.Call = &call
	res.Ok = bp(false)
	res.Output = sp("\x1b[31mFAIL\x1b[0m pkg/a\nline2")
	return []protocol.SessionEvent{
		step(1, 1_000, protocol.SessionEventTypeUserMessage, "r1", "fix the flaky test"),
		step(2, 1_500, protocol.SessionEventTypeAssistantThinking, "r1", "need to run go test first"),
		toolCall(3, 2_000, "r1", "bash", `{"command":"go test ./..."}`, bp(false), "\x1b[31mFAIL\x1b[0m pkg/a\nline2"),
		res,
		step(5, 5_000, protocol.SessionEventTypeAssistantMessage, "r1", "the test fails because of a race"),
		step(6, 9_000, protocol.SessionEventTypeUserMessage, "r2", "now fix it"),
		step(7, 9_500, protocol.SessionEventTypeAssistantMessage, "r2", "done, all green"),
	}
}

func fixtureProjection() protocol.SessionTrajectoryProjection {
	return bizt.ProjectEvents(fixtureEvents(), 9_500)
}

func TestModelClassification(t *testing.T) {
	proj := fixtureProjection()
	byType := map[protocol.SessionEventType]protocol.SessionEvent{}
	for _, s := range proj.Shown {
		byType[s.Type] = s
	}
	tool := byType[protocol.SessionEventTypeToolCall]
	if !bizt.IsErrorStep(tool) || !bizt.IsToolStep(tool) || bizt.StepKindOf(tool) != bizt.KindTool || bizt.StepToneOf(tool) != bizt.ToneBad {
		t.Fatalf("failing tool call misclassified: %+v", tool)
	}
	cases := []struct {
		f    bizt.StepFilter
		ev   protocol.SessionEventType
		want bool
	}{
		{bizt.StepFilterThoughts, protocol.SessionEventTypeAssistantThinking, true},
		{bizt.StepFilterThoughts, protocol.SessionEventTypeAssistantMessage, false},
		{bizt.StepFilterMessages, protocol.SessionEventTypeUserMessage, true},
		{bizt.StepFilterMessages, protocol.SessionEventTypeToolCall, false},
		{bizt.StepFilterTools, protocol.SessionEventTypeToolCall, true},
		{bizt.StepFilterErrors, protocol.SessionEventTypeToolCall, true},
		{bizt.StepFilterErrors, protocol.SessionEventTypeUserMessage, false},
		{bizt.StepFilterAll, protocol.SessionEventTypeUserMessage, true},
	}
	for _, c := range cases {
		if got := bizt.MatchesStepFilter(byType[c.ev], c.f); got != c.want {
			t.Errorf("filter %s on %s = %v, want %v", c.f, c.ev, got, c.want)
		}
	}
	if len(bizt.StepFilters) != 5 {
		t.Fatalf("want 5 filters, got %d", len(bizt.StepFilters))
	}
	usage := protocol.NewSessionEvent(9, 1, 1, protocol.SessionEventTypeLlmUsage, "")
	usage.Tokens = &protocol.EventTokens{Input: 800, CacheRead: 400, Output: 950}
	if got := bizt.CompactTokenBadge(usage); got != "1.2k/950" {
		t.Fatalf("token badge = %q", got)
	}
	if got := bizt.StepText(usage); !strings.Contains(got, "1.2k") {
		t.Fatalf("usage text = %q", got)
	}
	if bizt.SecondsText(240) != "240ms" || bizt.SecondsText(3200) != "3.2s" || bizt.SecondsText(125_000) != "2m05s" {
		t.Fatalf("seconds text wrong: %s %s %s", bizt.SecondsText(240), bizt.SecondsText(3200), bizt.SecondsText(125_000))
	}
	sum := bizt.SummaryText(protocol.TrajectorySummary{Runs: 2, Steps: 7, ModelMs: 2500, ToolMs: 1000, Input: 100, CacheRead: 300, Output: 50})
	for _, want := range []string{"2 runs", "7 steps", "75% cache hit", "400 in / 50 out"} {
		if !strings.Contains(sum, want) {
			t.Fatalf("summary %q missing %q", sum, want)
		}
	}
	if !strings.Contains(bizt.StepHaystack(tool, "tool"), "go test") {
		t.Fatalf("haystack should include input")
	}
}

func TestBuildRunGroupsFilterSearchFold(t *testing.T) {
	proj := fixtureProjection()
	groups := bizt.BuildRunGroups(proj, bizt.GroupOptions{Filter: bizt.StepFilterAll, Working: true, CanMark: true, NowMs: 12_000})
	if len(groups) != 2 || groups[0].Label != "Run 2" || groups[1].Label != "Run 1" {
		t.Fatalf("expected newest-first Run 2/Run 1, got %+v", groups)
	}
	if !groups[0].Live || groups[1].Live {
		t.Fatalf("only the newest run is live: %+v", groups)
	}
	if groups[0].TookMs != 12_000-9_000 {
		t.Fatalf("live run ticks from its first step, got %d", groups[0].TookMs)
	}
	if !groups[1].HasError || groups[1].ToolsCount != 1 || groups[1].Summary != "fix the flaky test" {
		t.Fatalf("run1 header wrong: %+v", groups[1])
	}
	marks := 0
	for _, g := range groups {
		for _, r := range g.Rows {
			if r.Markable {
				marks++
			}
		}
	}
	if marks != 2 {
		t.Fatalf("both top-level user messages are markable, got %d", marks)
	}

	if g := bizt.BuildRunGroups(proj, bizt.GroupOptions{Filter: bizt.StepFilterErrors}); len(g) != 1 || g[0].Label != "Run 1" {
		t.Fatalf("errors filter should keep only run 1: %+v", g)
	}
	if g := bizt.BuildRunGroups(proj, bizt.GroupOptions{Query: "ALL GREEN"}); len(g) != 1 || len(g[0].Rows) != 1 || g[0].Rows[0].Step.Seq != 7 {
		t.Fatalf("case-insensitive search for run 2 answer failed: %+v", g)
	}
	if g := bizt.BuildRunGroups(proj, bizt.GroupOptions{Query: "#3"}); len(g) != 1 || g[0].Rows[0].Step.Seq != 3 {
		t.Fatalf("search by #seq failed: %+v", g)
	}
	if g := bizt.BuildRunGroups(proj, bizt.GroupOptions{Query: "no-such-text"}); len(g) != 0 {
		t.Fatalf("empty result expected, got %d", len(g))
	}

	collapsed := bizt.CollapsedRuns(groups, nil)
	if collapsed[groups[0].Key] || !collapsed[groups[1].Key] {
		t.Fatalf("default fold: newest open, older folded; got %v", collapsed)
	}
	collapsed = bizt.CollapsedRuns(groups, map[string]bool{groups[1].Key: false, groups[0].Key: true})
	if !collapsed[groups[0].Key] || collapsed[groups[1].Key] {
		t.Fatalf("overrides win: %v", collapsed)
	}
	entries := bizt.VisibleEntries(groups, collapsed, false)
	if len(entries) != len(groups[1].Rows) {
		t.Fatalf("collapsed group rows are hidden, got %d entries", len(entries))
	}
	if len(bizt.VisibleEntries(groups, collapsed, true)) != len(groups[0].Rows)+len(groups[1].Rows) {
		t.Fatalf("an active filter shows everything")
	}
	if bizt.AllExpanded(groups, collapsed, false) || !bizt.AllExpanded(groups, collapsed, true) || bizt.AllExpanded(nil, nil, false) {
		t.Fatalf("AllExpanded wrong")
	}
	if e, ok := bizt.FindEntry(groups, 3); !ok || e.GroupLabel != "Run 1" {
		t.Fatalf("FindEntry: %+v %v", e, ok)
	}
}

func TestStepSelectionAndNextError(t *testing.T) {
	groups := bizt.BuildRunGroups(fixtureProjection(), bizt.GroupOptions{})
	entries := bizt.VisibleEntries(groups, nil, true)
	first := entries[0].Row.Step.Seq
	last := entries[len(entries)-1].Row.Step.Seq
	if s, ok := bizt.StepSelection(entries, 0, false, 1); !ok || s != first {
		t.Fatalf("no selection +1 picks first, got %d", s)
	}
	if s, ok := bizt.StepSelection(entries, 0, false, -1); !ok || s != last {
		t.Fatalf("no selection -1 picks last, got %d", s)
	}
	if s, _ := bizt.StepSelection(entries, last, true, 1); s != last {
		t.Fatalf("selection clamps at the end, got %d", s)
	}
	if _, ok := bizt.StepSelection(nil, 0, false, 1); ok {
		t.Fatalf("empty entries cannot select")
	}

	errs := bizt.ErrorSeqs(groups, fixtureProjection())
	if len(errs) == 0 {
		t.Fatalf("expected at least one error seq")
	}
	hidden := bizt.BuildRunGroups(fixtureProjection(), bizt.GroupOptions{Query: "all green"})
	if got := bizt.ErrorSeqs(hidden, fixtureProjection()); len(got) == 0 {
		t.Fatalf("errors hidden by the filter must fall back to the whole projection")
	}
	cycle := []int64{10, 20, 30}
	if s, _ := bizt.NextError(cycle, 0, false, 1); s != 10 {
		t.Fatalf("first error, got %d", s)
	}
	if s, _ := bizt.NextError(cycle, 0, false, -1); s != 30 {
		t.Fatalf("last error, got %d", s)
	}
	if s, _ := bizt.NextError(cycle, 30, true, 1); s != 10 {
		t.Fatalf("wraps forward, got %d", s)
	}
	if s, _ := bizt.NextError(cycle, 10, true, -1); s != 30 {
		t.Fatalf("wraps backward, got %d", s)
	}
	if _, ok := bizt.NextError(nil, 0, false, 1); ok {
		t.Fatalf("no errors, no jump")
	}
	counts := bizt.CountSteps(fixtureProjection().Shown)
	if counts[bizt.StepFilterAll] == 0 || counts[bizt.StepFilterTools] != 1 || counts[bizt.StepFilterThoughts] != 1 || counts[bizt.StepFilterMessages] != 4 {
		t.Fatalf("counts wrong: %v", counts)
	}
}

func TestSubagentModelDepthStatusWaits(t *testing.T) {
	st := func(s protocol.SubagentStatus) *protocol.SubagentStatus { return &s }
	steps := []protocol.SubagentStep{
		{Step: "read code", Status: protocol.SubagentStepStatusCompleted},
		{Step: "write fix", Status: protocol.SubagentStepStatusInProgress},
	}
	sum := bizt.SubagentSummary{
		Run: "r1", RootThreadId: "root",
		Threads: []protocol.SubagentThread{
			{ThreadId: "a", Task: sp("explore"), Status: st(protocol.SubagentStatusRunning), Steps: &steps, UpdatedAt: 1000, ParentThreadId: sp("root")},
			{ThreadId: "b", AgentName: sp("worker"), ParentThreadId: sp("a"), Status: st(protocol.SubagentStatusErrored), UpdatedAt: 1000},
			// parent cycle must not blow the depth cap
			{ThreadId: "c", ParentThreadId: sp("d"), UpdatedAt: 1},
			{ThreadId: "d", ParentThreadId: sp("c"), UpdatedAt: 1},
		},
		Waits: []protocol.SubagentWait{{ThreadId: "root", CallId: "k1", Targets: []string{"a", "b"}}, {ThreadId: "a", CallId: "k2"}},
	}
	v := bizt.DescribeSubagents(sum)
	if v.Threads[0].Depth != 1 || v.Threads[1].Depth != 2 {
		t.Fatalf("depths wrong: %d %d", v.Threads[0].Depth, v.Threads[1].Depth)
	}
	if v.Threads[2].Depth > 4 || v.Threads[3].Depth > 4 {
		t.Fatalf("cycle depth must be capped")
	}
	if v.Threads[0].StepsDone != 1 || v.Threads[0].StepsTotal != 2 {
		t.Fatalf("step counts wrong: %+v", v.Threads[0])
	}
	if v.Name("root") != "Root" || v.Name("a") != "explore" || v.Name("b") != "worker" || v.Name("zzz") != "zzz" {
		t.Fatalf("names wrong")
	}
	if v.Threads[2].Status != bizt.ThreadUnknown || v.Threads[1].Status != bizt.ThreadErrored {
		t.Fatalf("statuses wrong")
	}
	if len(v.Waits) != 2 || !strings.Contains(v.Waits[0].Text, "Root is waiting for explore, worker") || !strings.Contains(v.Waits[1].Text, "message") {
		t.Fatalf("waits wrong: %+v", v.Waits)
	}
	sum.DisconnectedAt = i64p(5)
	if w := bizt.DescribeSubagents(sum).Waits[0].Text; !strings.Contains(w, "last waiting") {
		t.Fatalf("disconnected waits are past tense: %q", w)
	}
}

func TestContextSaturation(t *testing.T) {
	mk := func(used, window int64) bizt.ContextSaturation {
		return bizt.ContextSaturationOf(protocol.SessionTelemetry{ContextUsed: &used, ContextWindow: &window})
	}
	if s := mk(50, 100); s.Pct != 50 || s.Level() != bizt.SaturationOK || !s.HasContext {
		t.Fatalf("50%%: %+v", s)
	}
	if s := mk(70, 100); s.Level() != bizt.SaturationWarn {
		t.Fatalf("70%% should warn: %+v", s)
	}
	if s := mk(90, 100); s.Level() != bizt.SaturationBad {
		t.Fatalf("90%% should be bad: %+v", s)
	}
	if s := mk(500, 100); s.Pct != 100 {
		t.Fatalf("clamped to 100: %+v", s)
	}
	if s := bizt.ContextSaturationOf(protocol.SessionTelemetry{}); s.HasContext || s.Pct != 0 {
		t.Fatalf("no window means no context: %+v", s)
	}
}

func TestTextHelpers(t *testing.T) {
	if got := bizt.StripANSI("\x1b[31mred\x1b[0m \x1b[1;32mgreen\x1b[0m"); got != "red green" {
		t.Fatalf("StripANSI = %q", got)
	}
	long := strings.Repeat("line\n", 40)
	p := bizt.ClampPreview(long, bizt.SummaryPreviewMaxLines)
	if !p.Truncated || !strings.Contains(p.Text, "(+") || strings.Count(p.Text, "\n") > bizt.SummaryPreviewMaxLines+1 {
		t.Fatalf("line clamp failed: %q", p.Text)
	}
	if p := bizt.ClampPreview("short", 14); p.Truncated || p.Text != "short" {
		t.Fatalf("short text unchanged: %+v", p)
	}
	wide := bizt.ClampPreview(strings.Repeat("x", 5000), 14)
	if !wide.Truncated || !strings.Contains(wide.Text, "chars)") {
		t.Fatalf("char clamp failed: %.40q", wide.Text)
	}
	full := bizt.ClampFullText(strings.Repeat("é", bizt.FullTabMaxChars+10))
	if !strings.HasSuffix(full, "(+10 chars)") {
		t.Fatalf("full clamp must be rune-safe: %q", full[len(full)-30:])
	}
	for path, want := range map[string]string{
		"main.go":      "/work/repo/main.go",
		"./a/b.go":     "/work/repo/a/b.go",
		"/abs/x.go":    "/abs/x.go",
		`C:\proj\x.go`: `C:\proj\x.go`,
	} {
		if got := bizt.ResolveTargetPath(path, "/work/repo/"); got != want {
			t.Errorf("ResolveTargetPath(%q) = %q, want %q", path, got, want)
		}
	}
	if bizt.ResolveTargetPath("x.go", "") != "x.go" {
		t.Fatalf("no cwd leaves path alone")
	}
	opts := date.RelativeTimeOptions{IncludeSeconds: true}
	if date.FormatRelativeTime(9_000, 10_000, opts) != "just now" || date.FormatRelativeTime(10_000, 130_000, opts) != "2m ago" || date.FormatRelativeTime(100_000, 7_300_000, opts) != "2h ago" {
		t.Fatalf("FormatRelativeTime wrong")
	}
}
