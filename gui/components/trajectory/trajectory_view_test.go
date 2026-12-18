package trajectory_test

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizt "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestTrajectoryViewFiltersSearchFoldAndInspector(t *testing.T) {
	proj := fixtureProjection()
	state := bizt.NewViewState()
	var copied string
	var loadOlder int
	var req *protocol.SessionEvalRequest
	tt := myui.NewTester(func() {
		bizt.TrajectoryView(pal, bizt.TrajectoryViewProps{
			Projection: proj, State: state, SessionID: "sess-1", SessionCwd: "/work/repo", NowMs: 20_000,
			HasMore: true, OnLoadOlder: func() { loadOlder++ },
			OnCopy:      func(s string) { copied = s },
			OnMarkWrong: func(r protocol.SessionEvalRequest) { req = &r },
			Head:        func() { myui.Text("head slot").Label("head-slot") },
		})
	}, 1100, 900)
	defer tt.Close()
	tt.Frame()

	for _, id := range []string{"trajectory", "trajectory-toolbar", "head-slot", "trajectory-filters", "trajectory-filter-all", "trajectory-filter-tools", "trajectory-filter-thoughts", "trajectory-filter-messages", "trajectory-filter-errors", "trajectory-jump-error", "trajectory-search", "trajectory-toggle-timeline", "trajectory-toggle-all", "waterfall", "trajectory-list", "trajectory-summary", "trajectory-load-older", "trajectory-recent-hint"} {
		mustFind(t, tt, id)
	}
	// Newest run open, older folded.
	mustFind(t, tt, "trajectory-step-7")
	mustNotFind(t, tt, "trajectory-step-3")
	mustNotFind(t, tt, "trajectory-inspector")

	// Expand all opens the older run; clicking again folds back to defaults.
	click(t, tt, "trajectory-toggle-all")
	mustFind(t, tt, "trajectory-step-3")
	click(t, tt, "trajectory-toggle-all")
	mustNotFind(t, tt, "trajectory-step-3")
	// Fold the newest run via its header, unfold the older.
	click(t, tt, "trajectory-run-r1")
	mustFind(t, tt, "trajectory-step-3")

	// Select a step -> inspector opens; prev/next walk visible rows.
	click(t, tt, "trajectory-step-3")
	mustFind(t, tt, "trajectory-inspector")
	listRect, _ := tt.Find("trajectory-list")
	inspRect, _ := tt.Find("trajectory-inspector")
	if inspRect.Y != listRect.Y {
		t.Fatalf("inspector top Y = %.1f, want aligned with list top Y = %.1f", inspRect.Y, listRect.Y)
	}
	if state.Selected.Peek() != 3 {
		t.Fatalf("selected = %d", state.Selected.Peek())
	}
	click(t, tt, "trajectory-inspector-next")
	if state.Selected.Peek() == 3 {
		t.Fatalf("next must move the selection")
	}
	click(t, tt, "trajectory-inspector-prev")
	if state.Selected.Peek() != 3 {
		t.Fatalf("prev must return to 3, got %d", state.Selected.Peek())
	}
	click(t, tt, "trajectory-step-3")
	click(t, tt, "trajectory-copy-3")
	if !strings.Contains(copied, "#3") {
		t.Fatalf("row copy detail = %q", copied)
	}
	click(t, tt, "trajectory-inspector-close")
	mustNotFind(t, tt, "trajectory-inspector")

	// Inline detail expand.
	click(t, tt, "trajectory-expand-3")
	mustFind(t, tt, "trajectory-detail-3")
	click(t, tt, "trajectory-expand-3")
	mustNotFind(t, tt, "trajectory-detail-3")

	// Filter pills.
	click(t, tt, "trajectory-filter-errors")
	if state.Filter.Peek() != bizt.StepFilterErrors {
		t.Fatalf("filter = %s", state.Filter.Peek())
	}
	mustFind(t, tt, "trajectory-step-3")
	mustNotFind(t, tt, "trajectory-step-7")
	mustNotFind(t, tt, "trajectory-toggle-all") // hidden while a filter is active
	mustFind(t, tt, "trajectory-clear-filters")
	click(t, tt, "trajectory-clear-filters")
	mustFind(t, tt, "trajectory-step-1")

	click(t, tt, "trajectory-filter-thoughts")
	mustFind(t, tt, "trajectory-step-2")
	mustNotFind(t, tt, "trajectory-step-5")
	click(t, tt, "trajectory-filter-all")

	// Search.
	if err := tt.Focus("trajectory-search"); err != nil {
		t.Fatalf("focus search: %v", err)
	}
	tt.Type("all green")
	if state.Query.Peek() != "all green" {
		t.Fatalf("query = %q", state.Query.Peek())
	}
	mustFind(t, tt, "trajectory-step-7")
	mustNotFind(t, tt, "trajectory-step-1")
	state.Query.Set("zzz-nothing")
	tt.Frame()
	mustFind(t, tt, "trajectory-empty")
	state.Query.Set("")
	tt.Frame()

	// Next Error jumps to the failing step, unfolding its run and opening the inspector.
	click(t, tt, "trajectory-run-r1") // fold run 1
	mustNotFind(t, tt, "trajectory-step-3")
	click(t, tt, "trajectory-jump-error")
	if state.Selected.Peek() != 3 || !state.InspectorOpen.Peek() {
		t.Fatalf("jump-error must select seq 3, got %d open=%v", state.Selected.Peek(), state.InspectorOpen.Peek())
	}
	mustFind(t, tt, "trajectory-step-3")
	mustFind(t, tt, "trajectory-inspector")

	// Timeline toggle hides the waterfall.
	click(t, tt, "trajectory-toggle-timeline")
	mustNotFind(t, tt, "waterfall")
	click(t, tt, "trajectory-toggle-timeline")
	mustFind(t, tt, "waterfall")

	// Load older.
	click(t, tt, "trajectory-load-older")
	if loadOlder != 1 {
		t.Fatalf("loadOlder = %d", loadOlder)
	}

	// Mark wrong: opens dialog, Save disabled until text, request carries the eval fields.
	click(t, tt, "trajectory-mark-1")
	mustFind(t, tt, "trajectory-mark-wrong-input")
	if err := tt.Focus("trajectory-mark-wrong-input"); err != nil {
		t.Fatalf("focus mark input: %v", err)
	}
	_ = tt.Click("trajectory-mark-wrong-submit")
	if req != nil {
		t.Fatalf("empty Mark Wrong must not submit")
	}
	if err := tt.Focus("trajectory-mark-wrong-input"); err != nil {
		t.Fatalf("refocus mark input: %v", err)
	}
	tt.Type("should have run the race detector")
	click(t, tt, "trajectory-mark-wrong-submit")
	if req == nil || int64(req.On) != 1 || req.Want != "should have run the race detector" || req.Id == nil || *req.Id != "sess-1" {
		t.Fatalf("eval request wrong: %+v", req)
	}
	if state.MarkOpen.Peek() {
		t.Fatalf("dialog must close after submit")
	}
	assertClean(t, tt)
}

func TestTrajectoryViewKeyboardAndEmpty(t *testing.T) {
	state := bizt.NewViewState()
	tt := myui.NewTester(func() {
		bizt.TrajectoryView(pal, bizt.TrajectoryViewProps{Projection: fixtureProjection(), State: state, NowMs: 20_000})
	}, 1100, 800)
	defer tt.Close()
	tt.Frame()
	mustNotFind(t, tt, "trajectory-load-older")
	mustNotFind(t, tt, "trajectory-mark-1") // no OnMarkWrong -> no Mark Wrong
	click(t, tt, "trajectory-step-7")
	tt.Key(0, myui.KeyE)
	if state.Selected.Peek() != 3 {
		t.Fatalf("e must jump to the next error (seq 3), got %d", state.Selected.Peek())
	}
	tt.Key(myui.Shift, myui.KeyE)
	if state.Selected.Peek() != 3 {
		t.Fatalf("shift+e wraps within the single error, got %d", state.Selected.Peek())
	}
	assertClean(t, tt)

	empty := myui.NewTester(func() {
		bizt.TrajectoryView(pal, bizt.TrajectoryViewProps{Projection: bizt.EmptyProjection()})
	}, 800, 500)
	defer empty.Close()
	empty.Frame()
	mustFind(t, empty, "trajectory-empty")
	mustNotFind(t, empty, "trajectory-jump-error")
	mustNotFind(t, empty, "waterfall")
	assertClean(t, empty)
}

func TestContextSaturationMeterRender(t *testing.T) {
	used, window := int64(90_000), int64(100_000)
	sat := bizt.ContextSaturationOf(protocol.SessionTelemetry{ContextUsed: &used, ContextWindow: &window})
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizt.ContextSaturationMeter(pal, bizt.ContextSaturationMeterProps{Saturation: sat, TestID: "meter-a"})
			bizt.ContextSaturationMeter(pal, bizt.ContextSaturationMeterProps{Saturation: sat, Compact: true, TestID: "meter-b"})
			bizt.ContextSaturationMeter(pal, bizt.ContextSaturationMeterProps{TestID: "meter-none"})
		})
	}, 400, 120)
	defer tt.Close()
	tt.Frame()
	mustFind(t, tt, "meter-a")
	mustFind(t, tt, "meter-a-fill")
	mustFind(t, tt, "meter-b")
	mustNotFind(t, tt, "meter-none")
	if !tt.HasText("Context 90% · 90.0k / 100.0k") || !tt.HasText("90%") {
		t.Fatalf("meter text missing: %q", tt.Texts())
	}
	assertClean(t, tt)
}

func TestCodeModeDialogBody(t *testing.T) {
	script := myui.NewSignal("")
	var ran string
	var closed int
	var copied string
	result := &protocol.SessionRunCodeResult{OutputJson: `{"ok":true}`, ExecutedSteps: 3, ReplayedCalls: 2, ReplayedSleeps: 1}
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizt.CodeModeDialogBody(pal, bizt.CodeModeDialogBodyProps{
				Script: script, Result: result,
				OnRun:   func(s string) { ran = s },
				OnClose: func() { closed++ },
				OnCopy:  func(s string) { copied = s },
			})
		})
	}, 640, 700)
	defer tt.Close()
	tt.Frame()
	mustFind(t, tt, "run-codemode-output")
	if !tt.HasText("3 steps · 2 calls · 1 sleeps") {
		t.Fatalf("stats missing: %q", tt.Texts())
	}
	click(t, tt, "run-codemode-submit")
	if ran != "" {
		t.Fatalf("empty script must not run")
	}
	if err := tt.Focus("run-codemode-script"); err != nil {
		t.Fatalf("focus script: %v", err)
	}
	tt.Type("return 1+1")
	click(t, tt, "run-codemode-submit")
	if ran != "return 1+1" {
		t.Fatalf("ran = %q", ran)
	}
	click(t, tt, "run-codemode-copy")
	if copied != `{"ok":true}` {
		t.Fatalf("copied = %q", copied)
	}
	click(t, tt, "run-codemode-cancel")
	if closed != 1 {
		t.Fatalf("close callback not fired")
	}
	assertClean(t, tt)
}

func TestRerunDialogBodyAndCompactBanner(t *testing.T) {
	opts := []bizt.RerunOption{
		{Value: "agent:a1", Label: "Reviewer · claude", Group: "Expert agents"},
		{Value: "agent:a2", Label: "Builder · codex", Group: "Expert agents"},
		{Value: "runtime:claude", Label: "Claude", Group: "Engines"},
	}
	if got := bizt.DefaultRerunTarget(opts, "a1", "claude"); got != "agent:a2" {
		t.Fatalf("default skips current agent/runtime, got %q", got)
	}
	if got := bizt.DefaultRerunTarget(opts[:1], "a1", ""); got != "agent:a1" {
		t.Fatalf("falls back to first option, got %q", got)
	}
	if tg := bizt.ParseRerunTarget("agent:a2"); tg.Kind != "agent" || tg.ID != "a2" {
		t.Fatalf("parse agent: %+v", tg)
	}
	if tg := bizt.ParseRerunTarget("runtime:codex"); tg.Kind != "runtime" || tg.ID != "codex" {
		t.Fatalf("parse runtime: %+v", tg)
	}

	var got bizt.RerunTarget
	var gotLabel, gotNote string
	var cancelled int
	summary := "Kept the last 3 turns"
	reason := "Context is already small"
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizt.RerunDialogBody(pal, bizt.RerunDialogBodyProps{
				Options: opts, CurrentAgent: "a1", CurrentRuntime: "claude",
				OnSubmit: func(tg bizt.RerunTarget, label, note string) { got, gotLabel, gotNote = tg, label, note },
				OnCancel: func() { cancelled++ },
			})
			bizt.CompactResultBanner(pal, bizt.CompactResultBannerProps{Result: protocol.SessionCompactResult{Id: "s", Compacted: true, Summary: &summary}})
			bizt.CompactResultBanner(pal, bizt.CompactResultBannerProps{Result: protocol.SessionCompactResult{Id: "s", Reason: &reason}, OnDismiss: func() {}})
		})
	}, 640, 900)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"run-rerun-body", "run-rerun-target", "run-rerun-option-agent:a1", "run-rerun-option-runtime:claude", "run-rerun-note", "run-rerun-confirm", "compact-result-dismiss"} {
		mustFind(t, tt, id)
	}
	if !tt.HasText("Expert agents") || !tt.HasText("Engines") || !tt.HasText("Context compacted") || !tt.HasText(summary) || !tt.HasText("Nothing to compact") || !tt.HasText(reason) {
		t.Fatalf("groups/banners missing: %q", tt.Texts())
	}
	click(t, tt, "run-rerun-confirm")
	if got.ID != "a2" || got.Kind != "agent" || gotLabel != "Builder · codex" {
		t.Fatalf("default submit target wrong: %+v %q", got, gotLabel)
	}
	click(t, tt, "run-rerun-option-runtime:claude")
	if err := tt.Focus("run-rerun-note"); err != nil {
		t.Fatalf("focus note: %v", err)
	}
	tt.Type("be careful")
	click(t, tt, "run-rerun-confirm")
	if got.Kind != "runtime" || got.ID != "claude" || gotNote != "be careful" {
		t.Fatalf("picked submit wrong: %+v note=%q", got, gotNote)
	}
	click(t, tt, "run-rerun-cancel")
	if cancelled != 1 {
		t.Fatalf("cancel not fired")
	}
	assertClean(t, tt)
}
