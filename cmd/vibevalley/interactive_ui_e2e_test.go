package main

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func initTempGitRepoForE2E(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "e2e@vibevalley.test"},
		{"config", "user.name", "E2E"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// gatedScriptedRuntime wraps oar.ScriptedRuntime so the E2E test can deterministically pause
// the live event stream right after chunk1, interact with the progressive UI mid-stream, and
// then release chunk2 without any timer flakiness.
type gatedScriptedRuntime struct {
	oarcore.Runtime
	gateSubstring string
	midReached    chan struct{}
	release       chan struct{}
	midOnce       sync.Once
}

func (r *gatedScriptedRuntime) Open(ctx context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	base, err := r.Runtime.Open(ctx, opts)
	if err != nil {
		return nil, err
	}
	return newGatedSession(base, r), nil
}

type gatedSession struct {
	oarcore.Session
	rt  *gatedScriptedRuntime
	out chan oarcore.Event
}

func newGatedSession(base oarcore.Session, rt *gatedScriptedRuntime) *gatedSession {
	// Subscribe synchronously before Open returns so Turn 1 events emitted
	// immediately after Open cannot be dropped before the forwarder goroutine runs.
	baseEvents := base.Events()
	gs := &gatedSession{
		Session: base,
		rt:      rt,
		out:     make(chan oarcore.Event, 64),
	}
	go func() {
		defer close(gs.out)
		gated := false
		for ev := range baseEvents {
			gs.out <- ev
			if !gated && ev.Kind.Type == oarcore.EventTextDelta && strings.Contains(ev.Kind.Text, rt.gateSubstring) {
				gated = true
				rt.midOnce.Do(func() { close(rt.midReached) })
				<-rt.release
			}
		}
	}()
	return gs
}

func (s *gatedSession) Events() <-chan oarcore.Event { return s.out }

// TestIntelligentUIFullChainEndToEnd exercises the complete Intelligent UI loop with zero mocks:
// Desktop ChatComposer -> SessionSend(InteractiveUI=true) -> InProc Gateway -> Real server.App (SQLite +
// svc/agent + runtimebridge) -> Gated Scripted OAR Runtime -> Mid-Stream Progressive Render ->
// Mid-Stream User Slider Interaction -> Stream Completion Preserving Edits -> Chart/Tab/Diff Selection ->
// Add Selection to Composer (with Undo) -> Follow-Up Turn Sent & Verified at OAR Runtime.
func TestIntelligentUIFullChainEndToEnd(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	repoDir := initTempGitRepoForE2E(t)

	app, err := server.CreateAppWithOverrides(ctx, server.Config{
		Home:      home,
		WorkRoot:  repoDir,
		Version:   "0.1.0-e2e",
		FakeMode:  false,
		TickCrons: false,
	}, server.TestOverrides{
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	const chunk1 = "CI estimate ready.\n\n```ui\n" +
		`import { useState, Card, Slider, Metric, Tabs, Tab, Select, Table, Diff } from "vv:ui";` + "\n" +
		`export default function CIPlan() {` + "\n" +
		`  const [n, setN] = useState(3);` + "\n" +
		`  const [plan, setPlan] = useState("Serial");` + "\n" +
		`  const [tab, setTab] = useState("compare");` + "\n" +
		`  const [cache, setCache] = useState(false);` + "\n" +
		`  const mins = 2 + 2 * Math.ceil(12 / n);` + "\n" +
		`  return (` + "\n" +
		`    <Card title="CI Workers">` + "\n" +
		`      <Slider label="Workers" value={n} min={1} max={6} step={1} unit="cores" onChange={setN} />` + "\n" +
		`      <Metric label="Minutes" value={String(mins)} />` + "\n"
	const chunk2 = `      <Tabs active={tab} onChange={setTab}>` + "\n" +
		`        <Tab id="compare" label="Compare">` + "\n" +
		`          <Select label="Plan" options={["Serial", "Parallel"]} value={plan} onChange={setPlan} />` + "\n" +
		`          <Table columns={["Choice", "Workers"]} rows={[[plan, String(n)]]} />` + "\n" +
		`        </Tab>` + "\n" +
		`        <Tab id="review" label="Review">` + "\n" +
		`          <Diff label="Cache deps" before="cache: false" after="cache: true" checked={cache} onChange={setCache} />` + "\n" +
		`        </Tab>` + "\n" +
		`      </Tabs>` + "\n" +
		`    </Card>` + "\n" +
		`  );` + "\n" +
		`}` + "\n```\n\nPick a plan above."

	var mu sync.Mutex
	var appendSys []string
	var prompts []string
	turn2Received := make(chan struct{})
	var turn2Once sync.Once

	script := oar.ComputedScript(func(ask *oar.TurnAsk) ([]oar.Step, error) {
		var sys string
		if ask.AppendSystemPrompt != nil {
			sys = *ask.AppendSystemPrompt
		}
		mu.Lock()
		appendSys = append(appendSys, sys)
		prompts = append(prompts, ask.Prompt)
		turnNum := len(prompts)
		mu.Unlock()

		if turnNum == 1 {
			return []oar.Step{
				oar.StepText(chunk1),
				oar.StepText(chunk2),
			}, nil
		}
		turn2Once.Do(func() { close(turn2Received) })
		return []oar.Step{
			oar.StepText("Applied your chosen plan."),
		}, nil
	})

	midReached := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseGate := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseGate()

	baseRT := oar.NewScriptedRuntime("rt-e2e-ui", script).WithCapabilities(oarcore.Capabilities{Resume: true})
	app.RuntimeBridge().RegisterRuntime(&gatedScriptedRuntime{
		Runtime:       baseRT,
		gateSubstring: `label="Minutes"`,
		midReached:    midReached,
		release:       release,
	})

	// Attach REAL server.App into Bridge & Shell.
	br := bridge.NewBridge(nil)
	defer br.Close()
	if err := br.AttachEmbedded(NewGatewayAdapter(app.InProc())); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := desktop.NewShell(br, nil, false)
	sh.Navigate(string(state.RouteProjects))

	// Open a real workspace session via server RPC.
	ws, err := sh.Bridge.Call(ctx, protocol.OpSessionOpenWorkspace, protocol.SessionOpenWorkspaceInput{
		Runtime: "rt-e2e-ui",
		Cwd:     &repoDir,
		Title:   new("Intelligent UI E2E"),
	})
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}

	pg := projects.New()
	pg.StreamPollInterval = 20 * time.Millisecond
	repo := projects.BuildRepoEntry("e2e-repo", repoDir, nil, nil)
	repo.Layout.Sessions = nil
	repo.Layout.OpenChatSession(ws.Id, "rt-e2e-ui", repoDir, new("Intelligent UI E2E"))
	pg.Repos = []*projects.RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ExpandedRepos[repo.ID] = true
	pg.SetActiveRuntime("rt-e2e-ui")

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			projects.ChatFeed(design.LightPalette, sh.App, pg)
			projects.ChatComposer(design.LightPalette, sh.App, pg)
		})
	}, 960, 1080)
	defer tt.Close()
	tt.Frame()

	// 1. User types Turn 1 prompt in ChatComposer and clicks Send.
	pg.ChatDraft.Set("Help me size CI workers")
	tt.Frame()
	if err := tt.Click("chat-send"); err != nil {
		t.Fatalf("click chat-send (Turn 1): %v", err)
	}

	// Wait until the real OAR runtime has emitted chunk1 and paused mid-stream.
	select {
	case <-midReached:
	case <-time.After(15 * time.Second):
		mu.Lock()
		pCount := len(prompts)
		mu.Unlock()
		t.Fatalf("timed out waiting for Turn 1 mid-stream gate (draft=%q notice=%q prompts=%d events=%d)", pg.ChatDraft.Peek(), pg.SessionStatusNotice, pCount, len(pg.SessionEvents[ws.Id]))
	}

	// Verify server delivered interactiveInstructions via AppendSystemPrompt.
	mu.Lock()
	gotSys := append([]string(nil), appendSys...)
	mu.Unlock()
	if len(gotSys) == 0 || !strings.Contains(gotSys[0], "```ui") || !strings.Contains(gotSys[0], "<Slider") {
		t.Fatalf("expected OAR runtime to receive interactiveInstructions via AppendSystemPrompt, got %+v", gotSys)
	}

	// Poll frames until the mid-stream progressive UI (Workers=3 cores, Minutes=10) appears in ChatFeed.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sh.Store.SyncSignalsFromBridge(protocol.SliceMaskSessions)
		sh.Bump()
		tt.Frame()
		if tt.HasExactText("3 cores") && tt.HasExactText("10") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !tt.HasExactText("3 cores") || !tt.HasExactText("10") {
		t.Fatalf("expected mid-stream progressive slider & metric (3 cores / 10), got texts=%v", tt.Texts())
	}
	if tt.HasText(locales.ChatAddSelection()) {
		t.Fatal("Add Selection button must NOT appear before the ui fence finishes streaming")
	}

	// 2. User begins a CONTINUOUS POINTER DRAG on StepSlider MID-STREAM (3 -> 4 cores, Minutes 10 -> 8),
	//    and holds the pointer down while Chunk 2 (Tabs + Chart + Table + Diff + closing fence) arrives!
	sliderInfo, ok := tt.AccessByRole(myui.RoleSlider, "Workers")
	if !ok {
		t.Fatalf("missing RoleSlider 'Workers' during mid-stream chunk 1: %+v", tt.AccessAll())
	}
	sr := sliderInfo.Bounds
	midY := sr.Y + sr.H*0.5
	tt.Press(myui.Point{X: sr.X + sr.W*0.4, Y: midY}, 0)
	tt.MoveTo(myui.Point{X: sr.X + sr.W*0.6, Y: midY})
	tt.Frame()
	if !tt.HasExactText("4 cores") || !tt.HasExactText("8") {
		t.Fatalf("expected mid-stream drag to update Workers=4 cores & Minutes=8, got %v", tt.Texts())
	}

	// 3. Release chunk2 (Tabs + Chart + Table + Diff + closing fence) WITHOUT releasing pointer drag!
	releaseGate()
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sh.Store.SyncSignalsFromBridge(protocol.SliceMaskSessions)
		sh.Bump()
		tt.Frame()
		if tt.HasText("Pick a plan above.") && tt.HasText(locales.ChatAddSelection()) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !tt.HasText("Pick a plan above.") || !tt.HasText(locales.ChatAddSelection()) {
		t.Fatalf("timed out waiting for Turn 1 completion & Add Selection button, texts=%v", tt.Texts())
	}

	// 4. Continue the EXACT SAME pointer drag to max (6 cores -> 6 min) and release!
	//    Reaching 6 cores proves ChatFeed + VvStreamingMarkdownFunc + genui.Render NEVER
	//    unmounted the slider or dropped pointer capture across Chunk 2 and turn completion!
	if latestInfo, ok := tt.AccessByRole(myui.RoleSlider, "Workers"); ok {
		sr = latestInfo.Bounds
		midY = sr.Y + sr.H*0.5
	}
	tt.MoveTo(myui.Point{X: sr.X + sr.W*0.98, Y: midY})
	tt.Release(myui.Point{X: sr.X + sr.W*0.98, Y: midY})
	tt.Frame()
	if !tt.HasExactText("6 cores") || !tt.HasExactText("6") {
		t.Fatalf("continuous mid-stream slider drag broke across Chunk 2 / completion! texts=%v", tt.Texts())
	}

	// 5. Interact with Chart ("Parallel") -> switch to Review tab & check Diff ->
	//    switch back to Compare tab -> click "Add selection" -> verify ONLY visible selections inserted.
	if err := tt.Click("Parallel"); err != nil {
		t.Fatalf("click Parallel chart bar: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Review"); err != nil {
		t.Fatalf("click Review tab: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Cache deps"); err != nil {
		t.Fatalf("click Cache deps diff checkbox: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Compare"); err != nil {
		t.Fatalf("click Compare tab: %v", err)
	}
	tt.Frame()

	if err := tt.Click(locales.ChatAddSelection()); err != nil {
		t.Fatalf("click Add Selection: %v", err)
	}
	tt.Frame()
	draft := pg.ChatDraft.Peek()
	if !strings.Contains(draft, "Workers = 6") || !strings.Contains(draft, "Plan = Parallel") || strings.Contains(draft, "Cache deps") {
		t.Fatalf("expected only visible Compare selections in draft, got %q", draft)
	}

	// Verify Cmd+Z undoes insertion cleanly and NO prompt was auto-sent yet.
	tt.Key(myui.Cmd, myui.KeyZ)
	tt.Frame()
	if pg.ChatDraft.Peek() != "" {
		t.Fatalf("expected Cmd+Z to undo selection insertion, got %q", pg.ChatDraft.Peek())
	}
	mu.Lock()
	turnsSoFar := len(prompts)
	mu.Unlock()
	if turnsSoFar != 1 {
		t.Fatalf("expected 0 auto-sends during interaction, got %d turns", turnsSoFar)
	}

	// 6. Re-insert selection and explicitly submit Turn 2 -> verify REAL OAR runtime receives chosen values!
	if err := tt.Click(locales.ChatAddSelection()); err != nil {
		t.Fatalf("re-click Add Selection: %v", err)
	}
	tt.Frame()
	if err := tt.Click("chat-send"); err != nil {
		t.Fatalf("click chat-send (Turn 2): %v", err)
	}
	select {
	case <-turn2Received:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for Turn 2 at OAR runtime")
	}

	mu.Lock()
	gotPrompts := append([]string(nil), prompts...)
	mu.Unlock()
	if len(gotPrompts) != 2 {
		t.Fatalf("expected 2 turns at OAR runtime, got %d", len(gotPrompts))
	}
	if !strings.Contains(gotPrompts[1], "Workers = 6") || !strings.Contains(gotPrompts[1], "Plan = Parallel") {
		t.Fatalf("expected Turn 2 prompt at OAR runtime to contain user selections, got %q", gotPrompts[1])
	}

	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 || len(tt.OwnedWrites()) > 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites())
	}
}
