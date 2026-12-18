package trajectory_test

import (
	"strconv"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizt "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestLayoutWaterfallScalesAndTestIDs(t *testing.T) {
	w := protocol.TrajectoryWaterfall{
		Runs: []protocol.TrajectoryWaterfallRun{{Start: 0, End: 1000, Share: 0.25}, {Start: 5000, End: 8000, Share: 0.75}},
		Spans: []protocol.TrajectoryLaneSpan{
			{Lane: protocol.TrajectoryWaterfallLaneModel, Start: 0, End: 500, Seq: 2},
			{Lane: protocol.TrajectoryWaterfallLaneTool, Start: 500, End: 1000, Seq: 2},
			{Lane: protocol.TrajectoryWaterfallLaneAsked, Start: 5000, End: 5300, Seq: 9},
			{Lane: protocol.TrajectoryWaterfallLaneTool, Start: 6000, End: 8000, Seq: 11},
		},
	}
	dur := bizt.LayoutWaterfall(w, bizt.ScaleDuration)
	if len(dur.Segments) != 2 || dur.Segments[0].Share != 0.25 || dur.Segments[1].Share != 0.75 {
		t.Fatalf("one segment per run sized by share: %+v", dur.Segments)
	}
	if len(dur.Segments[0].Bars) != 2 || len(dur.Segments[1].Bars) != 2 {
		t.Fatalf("bars assigned to runs: %+v", dur.Segments)
	}
	ids := map[string]bool{}
	for _, s := range dur.Segments {
		for _, b := range s.Bars {
			ids[b.TestID] = true
		}
	}
	for _, want := range []string{"waterfall-bar-model-2", "waterfall-bar-2", "waterfall-bar-9", "waterfall-bar-11"} {
		if !ids[want] {
			t.Fatalf("missing bar id %q in %v", want, ids)
		}
	}
	if b := dur.Segments[1].Bars[1]; b.Left < 0.33 || b.Left > 0.34 || b.Width < 0.66 || b.Width > 0.67 || !b.Critical {
		t.Fatalf("long tool bar geometry/critical wrong: %+v", b)
	}
	wall := bizt.LayoutWaterfall(w, bizt.ScaleWall)
	if len(wall.Segments) != 1 || len(wall.Dividers) != 1 {
		t.Fatalf("wall scale: one segment, one divider: %+v", wall)
	}
	if d := wall.Dividers[0]; d < 0.62 || d > 0.63 {
		t.Fatalf("divider at run 2 start (5000/8000), got %v", d)
	}
	if got := bizt.LayoutWaterfall(protocol.TrajectoryWaterfall{}, bizt.ScaleDuration); len(got.Segments) != 0 || len(got.Lanes) != 0 {
		t.Fatalf("empty waterfall has no lanes")
	}
	if len(dur.Lanes) != 3 {
		t.Fatalf("3 lanes expected, got %v", dur.Lanes)
	}
}

func TestWaterfallViewScaleToggleAndBarPick(t *testing.T) {
	proj := fixtureProjection()
	if len(proj.Waterfall.Spans) == 0 {
		t.Fatalf("fixture needs waterfall spans")
	}
	scale := myui.NewSignal(bizt.ScaleDuration)
	selected := myui.NewSignal(int64(-1))
	var picked int64 = -1
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizt.WaterfallView(pal, bizt.WaterfallProps{
				Waterfall:   proj.Waterfall,
				Scale:       scale,
				SelectedSeq: selected.Get,
				SummaryOf:   func(seq int64) string { return "step summary" },
				OnPick:      func(seq int64) { picked = seq; selected.Set(seq) },
			})
		})
	}, 640, 200)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"waterfall", "waterfall-scales", "waterfall-scale-duration", "waterfall-scale-wall", "waterfall-lane-model"} {
		mustFind(t, tt, id)
	}
	var barID string
	for _, s := range proj.Waterfall.Spans {
		if s.Lane == protocol.TrajectoryWaterfallLaneTool {
			barID = "waterfall-bar-" + itoa64(s.Seq)
			break
		}
	}
	if barID == "" {
		t.Fatalf("fixture needs a tool lane span")
	}
	mustFind(t, tt, barID)
	click(t, tt, "waterfall-scale-wall")
	if scale.Peek() != bizt.ScaleWall {
		t.Fatalf("wall scale not selected")
	}
	mustFind(t, tt, barID)
	click(t, tt, barID)
	if picked < 0 || selected.Peek() != picked {
		t.Fatalf("bar click must report its seq, got %d", picked)
	}
	click(t, tt, "waterfall-scale-duration")
	if scale.Peek() != bizt.ScaleDuration {
		t.Fatalf("duration scale not restored")
	}
	assertClean(t, tt)
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }

func TestStepInspectorTabsCopyAndTargets(t *testing.T) {
	proj := fixtureProjection()
	groups := bizt.BuildRunGroups(proj, bizt.GroupOptions{CanMark: true})
	toolEntry, ok := bizt.FindEntry(groups, 3)
	if !ok {
		t.Fatalf("tool step not found")
	}
	row := toolEntry.Row
	row.HasMeta = true
	row.Meta = protocol.TrajectoryStepMeta{
		Seq: 3, ToolName: new("bash"), ArgSummary: new("go test ./..."), ResultSummary: new("FAIL pkg/a"),
		ReadableInput: new("$ go test ./..."), Target: &protocol.ToolTarget{Path: "pkg/a/a_test.go", Line: new(int64(12)), CanDiff: true},
	}
	row.HasTiming, row.DurationMs = true, 2000
	userRow := groups[len(groups)-1].Rows[0]
	userRow.Markable = true

	var openedPath string
	var openedLine int64
	var diffPath string
	var copied string
	var prev, next, closed int
	var marked int64 = -1
	tab := myui.NewSignal(bizt.InspectorSummary)
	build := func(r bizt.RowSpec, hasPrev bool) func() {
		return func() {
			myui.Column().Children(func() {
				bizt.StepInspector(pal, bizt.StepInspectorProps{
					Row: r, GroupLabel: "Run 1", SessionCwd: "/work/repo", HasPrev: hasPrev, HasNext: true, Tab: tab,
					OnPrev: func() { prev++ }, OnNext: func() { next++ }, OnClose: func() { closed++ },
					OnCopy:      func(s string) { copied = s },
					OnOpenFile:  func(p string, l int64) { openedPath, openedLine = p, l },
					OnOpenDiff:  func(p string) { diffPath = p },
					OnMarkWrong: func(seq int64) { marked = seq },
				})
			})
		}
	}
	tt := myui.NewTester(build(row, true), 480, 700)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"trajectory-inspector", "trajectory-inspector-tabs", "trajectory-inspector-status", "trajectory-inspector-tool", "trajectory-inspector-duration", "trajectory-inspector-target", "trajectory-inspector-open-file", "trajectory-inspector-open-diff"} {
		mustFind(t, tt, id)
	}
	mustNotFind(t, tt, "trajectory-inspector-mark") // tool rows are not markable
	if !tt.HasText("Run 1 · Step #3") || !tt.HasText("2.0s") {
		t.Fatalf("meta line/duration missing; texts=%q", tt.Texts())
	}
	if tt.HasText("\x1b[31m") {
		t.Fatalf("ANSI must be stripped from rendered output")
	}
	click(t, tt, "trajectory-inspector-open-file")
	if openedPath != "/work/repo/pkg/a/a_test.go" || openedLine != 12 {
		t.Fatalf("file target must resolve against cwd, got %q:%d", openedPath, openedLine)
	}
	click(t, tt, "trajectory-inspector-open-diff")
	if diffPath != "/work/repo/pkg/a/a_test.go" {
		t.Fatalf("diff path %q", diffPath)
	}
	click(t, tt, "trajectory-inspector-copy")
	if !strings.Contains(copied, "bash") || !strings.Contains(copied, "FAIL pkg/a") || strings.Contains(copied, "\x1b") {
		t.Fatalf("Copy Detail text wrong: %q", copied)
	}
	click(t, tt, "trajectory-inspector-copy-payload")
	if copied != "$ go test ./..." {
		t.Fatalf("payload copy = %q", copied)
	}
	click(t, tt, "trajectory-inspector-prev")
	click(t, tt, "trajectory-inspector-next")
	click(t, tt, "trajectory-inspector-close")
	if prev != 1 || next != 1 || closed != 1 {
		t.Fatalf("callbacks prev=%d next=%d closed=%d", prev, next, closed)
	}
	click(t, tt, "trajectory-inspector-tab-payload")
	if tab.Peek() != bizt.InspectorPayload {
		t.Fatalf("payload tab not selected")
	}
	mustFind(t, tt, "trajectory-inspector-copy-payload-tab")
	click(t, tt, "trajectory-inspector-tab-result")
	mustFind(t, tt, "trajectory-inspector-copy-result-tab")
	click(t, tt, "trajectory-inspector-tab-summary")
	assertClean(t, tt)

	// A markable user row shows Mark Wrong; prev is disabled at the first step; payload tab with no
	// payload falls back to Summary.
	tab.Set(bizt.InspectorPayload)
	tt2 := myui.NewTester(build(userRow, false), 480, 600)
	defer tt2.Close()
	tt2.Frame()
	mustFind(t, tt2, "trajectory-inspector-mark")
	mustNotFind(t, tt2, "trajectory-inspector-open-file")
	mustNotFind(t, tt2, "trajectory-inspector-copy-payload-tab")
	mustFind(t, tt2, "trajectory-inspector-facts")
	click(t, tt2, "trajectory-inspector-mark")
	if marked != userRow.Step.Seq {
		t.Fatalf("mark wrong seq = %d", marked)
	}
	prevBefore := prev
	_ = tt2.Click("trajectory-inspector-prev")
	if prev != prevBefore {
		t.Fatalf("disabled prev must not fire")
	}
	assertClean(t, tt2)
}

func TestSubagentProgressNestedThreads(t *testing.T) {
	st := func(s protocol.SubagentStatus) *protocol.SubagentStatus { return &s }
	steps := []protocol.SubagentStep{
		{Step: "read code", Status: protocol.SubagentStepStatusCompleted},
		{Step: "write fix", Status: protocol.SubagentStepStatusInProgress},
		{Step: "run tests", Status: protocol.SubagentStepStatusPending},
	}
	sum := bizt.SubagentSummary{
		Run: "r1", RootThreadId: "root", DisconnectedAt: new(int64(1_000)),
		Threads: []protocol.SubagentThread{
			{ThreadId: "a", Task: new("explore repo"), Status: st(protocol.SubagentStatusRunning), Steps: &steps, UpdatedAt: 1_000, LastActivity: new("reading main.go"), ParentThreadId: new("root")},
			{ThreadId: "b", AgentName: new("fixer"), ParentThreadId: new("a"), Status: st(protocol.SubagentStatusErrored), UpdatedAt: 1_000, LastActivity: new("compile failed")},
		},
		Waits: []protocol.SubagentWait{{ThreadId: "root", CallId: "k", Targets: []string{"a"}}},
	}
	var toggled []string
	var logged []string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizt.SubagentProgress(pal, bizt.SubagentProgressProps{
				Session: "s1", Progress: sum, NowMs: 61_000,
				OnToggleThread: func(id string, open bool) {
					toggled = append(toggled, id+map[bool]string{true: ":open", false: ":closed"}[open])
				},
				RenderThreadLog: func(id string) { logged = append(logged, id); myui.Text("log of " + id).Label("thread-log-" + id) },
			})
		})
	}, 640, 700)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"subagent-progress", "subagent-disconnected", "subagent-wait", "subagent-thread-a", "subagent-thread-b", "subagent-status-a", "subagent-status-b", "subagent-activity-a"} {
		mustFind(t, tt, id)
	}
	if !tt.HasText("Running") || !tt.HasText("Failed") || !tt.HasText("1/3") || !tt.HasText("Created by explore repo") {
		t.Fatalf("badges/progress/creator missing; texts=%q", tt.Texts())
	}
	mustNotFind(t, tt, "subagent-body-a")
	click(t, tt, "subagent-toggle-a")
	mustFind(t, tt, "subagent-body-a")
	mustFind(t, tt, "subagent-steps")
	mustFind(t, tt, "thread-log-a")
	if !tt.HasText("Done") || !tt.HasText("In progress") || !tt.HasText("Pending") {
		t.Fatalf("step checklist statuses missing; texts=%q", tt.Texts())
	}
	click(t, tt, "subagent-toggle-a")
	mustNotFind(t, tt, "subagent-body-a")
	if len(toggled) != 2 || toggled[0] != "a:open" || toggled[1] != "a:closed" {
		t.Fatalf("toggle callbacks: %v", toggled)
	}
	assertClean(t, tt)
	_ = logged
}

func TestWorkLogRunStepsAndWorkLogStep(t *testing.T) {
	events := fixtureEvents()
	var selected []int64
	tt := myui.NewTester(func() {
		myui.Column().Style().Children(func() {
			bizt.WorkLog(pal, bizt.WorkLogProps{
				Steps: events, NowMs: 20_000,
				OnSelectStep: func(seq int64) { selected = append(selected, seq) },
			})
		})
	}, 720, 900)
	defer tt.Close()
	tt.Frame()
	mustFind(t, tt, "worklog")
	mustFind(t, tt, "run-fold-0")
	mustFind(t, tt, "run-fold-1")
	// Newest run (idx 1) starts open; the older run folds down to its answer plus a See-all button.
	mustFind(t, tt, "run-step-7")
	mustFind(t, tt, "run-see-0")
	mustNotFind(t, tt, "run-step-3")
	mustFind(t, tt, "run-answer-5")
	click(t, tt, "run-see-0")
	mustFind(t, tt, "run-step-3")
	click(t, tt, "run-step-3-head")
	mustFind(t, tt, "run-step-3-detail")
	if len(selected) == 0 || selected[len(selected)-1] != 3 {
		t.Fatalf("step click must report seq 3, got %v", selected)
	}
	click(t, tt, "run-fold-1")
	mustNotFind(t, tt, "run-step-7")
	assertClean(t, tt)

	r1 := events[:5]
	if got := bizt.RunLabel(r1, false); !strings.Contains(got, "5 steps") || !strings.Contains(got, "4.0s") {
		t.Fatalf("RunLabel = %q", got)
	}
	if bizt.RunLabel(nil, false) != "" {
		t.Fatalf("no steps, no label")
	}
	chips := bizt.RunToolsSummary(r1, 3)
	if len(chips) != 1 || chips[0].Name != "bash" || !chips[0].Failed {
		t.Fatalf("tool chips: %+v", chips)
	}

	tt2 := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizt.RunSteps(pal, bizt.RunStepsProps{Session: "s1", Run: "r1", Steps: r1, NowMs: 20_000})
			bizt.RunSteps(pal, bizt.RunStepsProps{Session: "s1", Run: "", Steps: r1})
		})
	}, 720, 600)
	defer tt2.Close()
	tt2.Frame()
	mustFind(t, tt2, "run-steps")
	mustFind(t, tt2, "run-tool-bash")
	mustFind(t, tt2, "run-tool-failed-bash")
	mustNotFind(t, tt2, "run-steps-log")
	click(t, tt2, "run-steps")
	mustFind(t, tt2, "run-steps-log")
	click(t, tt2, "run-steps")
	mustNotFind(t, tt2, "run-steps-log")
	assertClean(t, tt2)
}
