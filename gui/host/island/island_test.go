package island_test

import (
	"bufio"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

func sampleIslandGlance() hostproto.HostIslandGlance {
	since := int64(1700000048000)
	return hostproto.HostIslandGlance{
		Working: 2,
		Waiting: 1,
		Strip: hostproto.HostIslandGlanceStrip{
			Working: "2 working",
			Waiting: "1 waiting",
			Idle:    "Quiet courtyard",
		},
		CompactStyle: hostproto.HostIslandCompactStyleAvatarsAndAction,
		TriggerMode:  hostproto.HostIslandTriggerModeActiveOrWaiting,
		Rows: []hostproto.HostIslandGlanceRow{
			{
				Issue:            "iss-42",
				Number:           42,
				Title:            "Preserve Dynamic Island polish",
				Doing:            "Waiting on confirmation",
				Tone:             "waiting",
				AgentId:          new("agent-1"),
				AgentName:        new("Lin"),
				AgentCode:        new("UX"),
				ActivityKind:     hostproto.HostIslandActivityKindAsking,
				ActivityDetail:   "Confirm notch ear radius",
				SinceMs:          &since,
				NeedsHuman:       true,
				ShowRuntimeBadge: true,
			},
			{
				Issue:            "iss-43",
				Number:           43,
				Title:            "Compile obsidian aura Kage shader",
				Doing:            "Editing island_visuals.go",
				Tone:             "working",
				AgentId:          new("agent-2"),
				AgentName:        new("Codex"),
				AgentCode:        new("GO"),
				ActivityKind:     hostproto.HostIslandActivityKindEditing,
				ActivityDetail:   "Editing island_visuals.go",
				SinceMs:          new(int64(1700000020000)),
				NeedsHuman:       false,
				RingTone:         new("leaf"),
				ShowRuntimeBadge: true,
			},
			{
				Issue:            "iss-44",
				Number:           44,
				Title:            "Verify cross-platform builds",
				Doing:            "Running go test -race",
				Tone:             "working",
				AgentId:          new("agent-3"),
				AgentName:        new("Verifier"),
				ActivityKind:     hostproto.HostIslandActivityKindRunningCmd,
				ActivityDetail:   "go test -race",
				NeedsHuman:       false,
				RingTone:         new("#4F8FBD"),
				ShowRuntimeBadge: false,
			},
		},
	}
}

func TestIslandGeometryNotchFallbackOverflowAndAvatars(t *testing.T) {
	notchScreen := island.ScreenShape{
		Frame:         island.Rect{X: 0, Y: 0, W: 1512, H: 982},
		Notch:         island.ComputeNotch(island.Rect{X: 0, Y: 0, W: 1512, H: 982}, 38, 660, 660),
		MenuBarHeight: 38,
	}
	if notchScreen.Notch == nil || notchScreen.Notch.W != 192 || notchScreen.Notch.H != 38 {
		t.Fatalf("unexpected notch rect: %+v", notchScreen.Notch)
	}
	if h := island.StripHeight(notchScreen); h != 38 {
		t.Fatalf("expected notch strip height 38, got %.1f", h)
	}

	// Non-notch external display clamps strip height to 24..32pt and falls back to centered menu-bar tab.
	extScreen := island.ScreenShape{
		Frame:         island.Rect{X: 0, Y: 0, W: 1920, H: 1080},
		MenuBarHeight: 20,
	}
	if h := island.StripHeight(extScreen); h != 24 {
		t.Fatalf("expected clamped strip height 24, got %.1f", h)
	}
	tabClosed := island.Frame(extScreen, false, 2, hostproto.HostIslandCompactStyleAvatarsAndAction, false)
	if tabClosed.W != island.IslandTabWidth || tabClosed.H != 24 {
		t.Fatalf("unexpected external tab closed frame: %+v", tabClosed)
	}
	minClosed := island.Frame(extScreen, false, 2, hostproto.HostIslandCompactStyleMinimalBar, false)
	if minClosed.W != island.IslandMinimalTabWidth {
		t.Fatalf("expected minimalTabWidth %.0f, got %.0f", island.IslandMinimalTabWidth, minClosed.W)
	}

	// Expanded frame with overflow footer + stable canvas frame.
	openFrame := island.Frame(notchScreen, true, 6, hostproto.HostIslandCompactStyleAvatarsAndAction, true)
	expectedH := 38 + island.IslandOpenPadding + 6*island.IslandRowHeight + island.IslandOverflowFooterHeight + island.IslandOpenPadding
	if openFrame.H != expectedH || openFrame.W < island.IslandOpenWidth {
		t.Fatalf("unexpected open frame: %+v (want H=%.1f)", openFrame, expectedH)
	}
	canvas := island.CanvasFrame(notchScreen)
	if canvas.W <= openFrame.W || canvas.H <= openFrame.H {
		t.Fatalf("canvas frame must include bleed around max expanded island: canvas=%+v open=%+v", canvas, openFrame)
	}
	hit := island.HitFrame(openFrame, notchScreen, true)
	if !hit.Contains(openFrame.MidX(), notchScreen.Frame.MaxY()+2) {
		t.Fatalf("expected hit frame to bleed past top screen bezel")
	}

	// CompactAvatars 6-tier priority & agentId dedup: working+avatar first, deduplicating agent-dup.
	rows := []hostproto.HostIslandGlanceRow{
		{Issue: "w1", Tone: "waiting", AgentId: new("a-wait"), AgentName: new("Waiter"), AvatarPath: new("/a.png")},
		{Issue: "k1", Tone: "working", AgentId: new("a-dup"), AgentName: new("Dup"), AvatarPath: new("/b.png")},
		{Issue: "k2", Tone: "working", AgentId: new("a-dup"), AgentName: new("Dup"), AvatarPath: new("/b.png")},
		{Issue: "k3", Tone: "working", AgentId: new("a-noimg"), AgentName: new("Runner")},
	}
	picked := island.CompactAvatars(rows, 2)
	if len(picked) != 2 || picked[0].Issue != "k1" || picked[1].Issue != "k3" {
		t.Fatalf("unexpected CompactAvatars priority/dedup: %+v", picked)
	}
}

func TestIslandTransitionsPulseElapsedAndHoverIntentDwell(t *testing.T) {
	empty := hostproto.HostIslandGlance{Rows: []hostproto.HostIslandGlanceRow{}}
	working := hostproto.HostIslandGlance{
		Working: 1,
		Rows: []hostproto.HostIslandGlanceRow{
			{Issue: "i-1", Tone: "working", ActivityKind: hostproto.HostIslandActivityKindEditing, ActivityDetail: "a.go"},
		},
	}
	if p := island.DiffGlance(empty, working); p.Kind != island.PulseWorkStarted {
		t.Fatalf("expected PulseWorkStarted, got %+v", p)
	}

	shifted := working
	shifted.Rows = []hostproto.HostIslandGlanceRow{
		{Issue: "i-1", Tone: "working", ActivityKind: hostproto.HostIslandActivityKindRunningCmd, ActivityDetail: "go test"},
	}
	if p := island.DiffGlance(working, shifted); p.Kind != island.PulseActivityChanged || p.Activity != hostproto.HostIslandActivityKindRunningCmd {
		t.Fatalf("expected PulseActivityChanged(runningCmd), got %+v", p)
	}

	urgent := shifted
	urgent.Waiting = 1
	urgent.Rows = append([]hostproto.HostIslandGlanceRow{
		{Issue: "i-2", Tone: "stuck", NeedsHuman: true, ActivityKind: hostproto.HostIslandActivityKindError},
	}, shifted.Rows...)
	if p := island.DiffGlance(shifted, urgent); p.Kind != island.PulseUrgentArrived || p.Tone != "stuck" {
		t.Fatalf("expected PulseUrgentArrived(stuck), got %+v", p)
	}
	if p := island.DiffGlance(urgent, empty); p.Kind != island.PulseAllClear {
		t.Fatalf("expected PulseAllClear, got %+v", p)
	}

	if got := island.FormatElapsed(8); got != "8s" {
		t.Fatalf("FormatElapsed(8)=%q", got)
	}
	if got := island.FormatElapsed(245); got != "4m" {
		t.Fatalf("FormatElapsed(245)=%q", got)
	}
	if got := island.FormatElapsed(4320); got != "1h12m" {
		t.Fatalf("FormatElapsed(4320)=%q", got)
	}
	if mono := island.AgentMonogram(hostproto.HostIslandGlanceRow{AgentName: new("  codex ")}); mono != "C" {
		t.Fatalf("expected monogram C, got %q", mono)
	}

	// Hover-intent dwell (65ms), drag guard, click suppression, and exit grace (260ms).
	var h island.HoverIntentState
	t0 := time.Unix(1700000000, 0)
	// Dragging across menu bar must never open.
	h.UpdatePointer(true, true, true, t0)
	h.UpdatePointer(true, true, true, t0.Add(200*time.Millisecond))
	if h.Open {
		t.Fatalf("drag guard failed: island opened during drag")
	}
	// Passive hover enters, waits 65ms dwell before opening.
	h.UpdatePointer(true, false, true, t0.Add(250*time.Millisecond))
	if h.Open {
		t.Fatalf("expected hover dwell before opening")
	}
	h.UpdatePointer(true, false, true, t0.Add(320*time.Millisecond))
	if !h.Open {
		t.Fatalf("expected island to open after 65ms dwell")
	}
	// Clicking a row dismisses and suppresses passive re-open until pointer exits.
	h.DismissFromAction()
	if h.Open || !h.SuppressedUntilPointerExit {
		t.Fatalf("expected dismissal + suppression while pointer inside")
	}
	h.UpdatePointer(true, false, true, t0.Add(500*time.Millisecond))
	if h.Open {
		t.Fatalf("expected suppression to hold while pointer remains inside")
	}
	// Pointer leaves, clearing suppression, then re-opens via strip tap and honors 260ms exit grace.
	h.UpdatePointer(false, false, true, t0.Add(550*time.Millisecond))
	h.ToggleFromStripTap(true)
	if !h.Open {
		t.Fatalf("expected ToggleFromStripTap to open")
	}
	h.UpdatePointer(false, false, true, t0.Add(600*time.Millisecond))
	if !h.Open {
		t.Fatalf("expected exit grace to keep island open briefly")
	}
	h.UpdatePointer(false, false, true, t0.Add(900*time.Millisecond))
	if h.Open {
		t.Fatalf("expected island to collapse after 260ms exit grace")
	}
}

func TestIslandHelperProtocolPipesAndValidation(t *testing.T) {
	// Validate strict issue ID parsing matching apps/mac/src/platform/island.rs.
	if id, ok := island.ParseIslandOpenLine(`{"open":"issue-123"}`); !ok || id != "issue-123" {
		t.Fatalf("expected issue-123, got %q %v", id, ok)
	}
	if id, ok := island.ParseIslandOpenLine(`{"open":"antigravity:sess_1.2"}`); !ok || id != "antigravity:sess_1.2" {
		t.Fatalf("expected antigravity:sess_1.2, got %q %v", id, ok)
	}
	for _, bad := range []string{`{"open":"../../settings"}`, `{"open":"bad..id"}`, `{"open":""}`, `broken`} {
		if _, ok := island.ParseIslandOpenLine(bad); ok {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}

	// Test JSON-lines stdin writer + stdout click reader over in-memory pipes.
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()

	var mu sync.Mutex
	var clicked []string
	gotClick := make(chan string, 2)

	proc := island.NewIslandHelperFromPipes(context.Background(), stdinW, stdoutR, func(issueID string) {
		mu.Lock()
		clicked = append(clicked, issueID)
		mu.Unlock()
		gotClick <- issueID
	})

	g := sampleIslandGlance()
	proc.Show(g)

	reader := bufio.NewReader(stdinR)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read glance frame: %v", err)
	}
	var env struct {
		Glance hostproto.HostIslandGlance `json:"glance"`
	}
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		t.Fatalf("unmarshal glance line: %v", err)
	}
	if env.Glance.Working != 2 || env.Glance.Waiting != 1 || len(env.Glance.Rows) != 3 {
		t.Fatalf("unexpected decoded glance: %+v", env.Glance)
	}

	// Simulate click line from VibeValleyIsland stdout.
	if _, err := io.WriteString(stdoutW, "{\"open\":\"iss-42\"}\n"); err != nil {
		t.Fatalf("write click line: %v", err)
	}
	select {
	case id := <-gotClick:
		if id != "iss-42" {
			t.Fatalf("expected clicked iss-42, got %q", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for stdout click callback")
	}

	_ = stdoutW.Close()
	proc.Close()
	// Confirm clean EOF delivered to helper stdin on Close.
	if _, err := reader.ReadString('\n'); err != io.EOF {
		t.Fatalf("expected EOF on helper stdin after Close, got %v", err)
	}
}

func TestIslandVisualsShaderAllStylesClickAndHeadlessSnapshot(t *testing.T) {
	// 1. Verify Kage ObsidianAura shader compiles cleanly.
	if sh, err := island.CompileObsidianAuraShader(); err != nil || sh == nil || sh.Shader == nil {
		t.Fatalf("CompileObsidianAuraShader failed: %v", err)
	}

	// 2. Verify NotchIslandPath geometry bounds & waveform amplitudes.
	path := island.NotchIslandPath(myui.Rect{X: 0, Y: 0, W: 440, H: 180}, 22, 11)
	if !path.Contains(220, 90) {
		t.Fatalf("expected NotchIslandPath to contain center point")
	}
	fracs := island.WaveformBarFractions(hostproto.HostIslandActivityKindEditing, 1.5, true, false)
	for i, f := range fracs {
		if f < 0.25 || f > 1.01 {
			t.Fatalf("waveform bar %d out of range: %v", i, f)
		}
	}

	// 3. Render all 3 compact styles + expanded rows + click -> OnOpenIssue + zen idle.
	g := sampleIslandGlance()
	var openedIssue string
	ctrl := island.NewIslandController(platform.NewHost(), func(id string) {
		openedIssue = id
	}, nil)
	ctrl.ApplyGlance(g)
	ctrl.ToggleOpen()

	for _, cs := range []hostproto.HostIslandCompactStyle{
		hostproto.HostIslandCompactStyleAvatarsAndAction,
		hostproto.HostIslandCompactStyleCountDots,
		hostproto.HostIslandCompactStyleMinimalBar,
	} {
		styleCopy := cs
		ctrl.UpdateSettings(&hostproto.HostIslandPayload{CompactStyle: &styleCopy})
		tester := myui.NewTester(func() {
			ctrl.RenderMyGoFlyout(1700000060000, 1.0)
		}, 460, 260)
		defer tester.Close()
		tester.Frame()
		if cs == hostproto.HostIslandCompactStyleAvatarsAndAction {
			if err := tester.Click("island-row-iss-42"); err != nil {
				t.Fatalf("click expanded island row iss-42: %v", err)
			}
			if openedIssue != "iss-42" {
				t.Fatalf("expected OnOpenIssue(iss-42), got %q", openedIssue)
			}
		}
	}

	// Zen idle view when rows is empty and TriggerMode == always.
	always := hostproto.HostIslandTriggerModeAlways
	ctrl.UpdateSettings(&hostproto.HostIslandPayload{TriggerMode: &always})
	ctrl.ApplyGlance(hostproto.HostIslandGlance{
		Strip: hostproto.HostIslandGlanceStrip{Idle: "Quiet courtyard"},
		Rows:  []hostproto.HostIslandGlanceRow{},
	})
	ctrl.ToggleOpen()
	zenTester := myui.NewTester(func() {
		ctrl.RenderMyGoFlyout(1700000060000, 1.0)
	}, 460, 120)
	defer zenTester.Close()
	zenTester.Frame()

	// 4. SnapshotIsland headless export (closed.png, open.png, frames.txt).
	snapDir := t.TempDir()
	if err := island.SnapshotIsland(g, snapDir); err != nil {
		t.Fatalf("SnapshotIsland failed: %v", err)
	}
	for _, imgName := range []string{"closed.png", "open.png"} {
		f, err := os.Open(filepath.Join(snapDir, imgName))
		if err != nil {
			t.Fatalf("open %s: %v", imgName, err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil || img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
			t.Fatalf("invalid %s: err=%v bounds=%v", imgName, err, img.Bounds())
		}
	}
	framesRaw, err := os.ReadFile(filepath.Join(snapDir, "frames.txt"))
	if err != nil || !strings.Contains(string(framesRaw), "closed:") || !strings.Contains(string(framesRaw), "open:") {
		t.Fatalf("unexpected frames.txt: err=%v content=%q", err, string(framesRaw))
	}
}

func TestBuildGlanceFromSlicesSortingAndPolicies(t *testing.T) {
	board := &protocol.BoardSlice{
		Seq: 5,
		Issues: []protocol.Issue{
			{Id: "i-1", Number: 1, Title: "Build", Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
			{Id: "i-2", Number: 2, Title: "Clarify", Stage: protocol.IssueStage{State: protocol.IssueStageKindAsking}},
			{Id: "i-3", Number: 3, Title: "Fix", Stage: protocol.IssueStage{State: protocol.IssueStageKindStuck}},
			{Id: "i-4", Number: 4, Title: "Done", Stage: protocol.IssueStage{State: protocol.IssueStageKindDone}},
		},
	}
	out := island.BuildGlanceFromSlices(board, nil, nil, false, island.DefaultIslandSettings(), "en")
	if out.Working != 1 || out.Waiting != 2 || len(out.Rows) != 3 {
		t.Fatalf("unexpected counts: working=%d waiting=%d rows=%d", out.Working, out.Waiting, len(out.Rows))
	}
	if out.Rows[0].Issue != "i-2" || out.Rows[0].Tone != "waiting" ||
		out.Rows[1].Issue != "i-3" || out.Rows[1].Tone != "stuck" ||
		out.Rows[2].Issue != "i-1" || out.Rows[2].Tone != "working" {
		t.Fatalf("unexpected row order/tones: %+v", out.Rows)
	}

	// AlertsOnly hides pure working items; RedactDetails strips titles.
	cfg := island.DefaultIslandSettings()
	cfg.IslandTriggerMode = hostproto.HostIslandTriggerModeAlertsOnly
	cfg.IslandRedactDetails = true
	redacted := island.BuildGlanceFromSlices(board, nil, nil, true, cfg, "en")
	if redacted.Working != 0 || redacted.Waiting != 3 {
		t.Fatalf("expected alertsOnly + voice to show 0 working, 3 waiting; got %d/%d", redacted.Working, redacted.Waiting)
	}
	if redacted.Rows[0].Issue != "voice:active" || redacted.Rows[1].Title != "Issue #2" {
		t.Fatalf("unexpected redacted rows: %+v", redacted.Rows)
	}
}

func TestIslandLocalizedCTAOverflowAndInboxClick(t *testing.T) {
	board := &protocol.BoardSlice{
		Seq: 7,
		Issues: []protocol.Issue{
			{Id: "i-1", Number: 1, Title: "Ask", Stage: protocol.IssueStage{State: protocol.IssueStageKindAsking}},
			{Id: "i-2", Number: 2, Title: "Stuck", Stage: protocol.IssueStage{State: protocol.IssueStageKindStuck}},
			{Id: "i-3", Number: 3, Title: "Work 3", Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
			{Id: "i-4", Number: 4, Title: "Work 4", Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
			{Id: "i-5", Number: 5, Title: "Work 5", Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
			{Id: "i-6", Number: 6, Title: "Work 6", Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
			{Id: "i-7", Number: 7, Title: "Work 7", Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
			{Id: "i-8", Number: 8, Title: "Work 8", Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
		},
	}

	// English glance
	en := island.BuildGlanceFromSlices(board, nil, nil, false, island.DefaultIslandSettings(), "en")
	if got := island.RowCTALabel(en.Rows[0], en); got != "Decide" {
		t.Fatalf("expected English waiting CTA Decide, got %q", got)
	}
	if got := island.RowCTALabel(en.Rows[1], en); got != "Handle" {
		t.Fatalf("expected English stuck CTA Handle, got %q", got)
	}
	if got := island.OverflowLabel(island.OverflowCount(en), en); got != "+2 more" {
		t.Fatalf("expected English overflow '+2 more', got %q", got)
	}

	// Chinese glance
	zh := island.BuildGlanceFromSlices(board, nil, nil, false, island.DefaultIslandSettings(), "zh-Hans")
	if got := island.RowCTALabel(zh.Rows[0], zh); got != "去拍板" {
		t.Fatalf("expected Chinese waiting CTA 去拍板, got %q", got)
	}
	if got := island.RowCTALabel(zh.Rows[1], zh); got != "去处理" {
		t.Fatalf("expected Chinese stuck CTA 去处理, got %q", got)
	}
	if got := island.OverflowLabel(island.OverflowCount(zh), zh); got != "还有 +2 项" {
		t.Fatalf("expected Chinese overflow '还有 +2 项', got %q", got)
	}

	// Protocol accepts {"open":"inbox"}
	if id, ok := island.ParseIslandOpenLine(`{"open":"inbox"}`); !ok || id != "inbox" {
		t.Fatalf("expected inbox to parse, got %q %v", id, ok)
	}

	// Clicking the overflow footer emits "inbox"
	var opened string
	ctrl := island.NewIslandController(platform.NewHost(), func(id string) {
		opened = id
	}, nil)
	ctrl.ApplyGlance(en)
	ctrl.ToggleOpen()

	tester := myui.NewTester(func() {
		ctrl.RenderMyGoFlyout(1700000060000, 1.0)
	}, 460, 420)
	defer tester.Close()
	tester.Frame()
	if err := tester.Click("island-overflow-footer"); err != nil {
		t.Fatalf("click island-overflow-footer: %v", err)
	}
	if opened != "inbox" {
		t.Fatalf("expected overflow footer click to open 'inbox', got %q", opened)
	}
}

func TestShouldShowMyGoFlyoutVisibilityLifecycle(t *testing.T) {
	ctrl := island.NewIslandController(platform.NewHost(), nil, nil)
	defer ctrl.Close()

	if backend := ctrl.StartWithBinary(context.Background(), ""); backend != island.IslandBackendMyGoFlyout {
		t.Fatalf("expected mygo-flyout backend, got %v", backend)
	}
	if ctrl.ShouldShowMyGoFlyout() {
		t.Fatalf("idle alerts_only flyout with 0 rows must stay hidden")
	}

	g := sampleIslandGlance()
	g.TriggerMode = hostproto.HostIslandTriggerModeAlertsOnly
	ctrl.ApplyGlance(g)
	if !ctrl.ShouldShowMyGoFlyout() {
		t.Fatalf("expected flyout visible when active rows are present")
	}

	ctrl.ApplyGlance(hostproto.HostIslandGlance{
		TriggerMode: hostproto.HostIslandTriggerModeAlertsOnly,
		Rows:        []hostproto.HostIslandGlanceRow{},
	})
	if ctrl.ShouldShowMyGoFlyout() {
		t.Fatalf("expected flyout hidden once active rows clear")
	}

	always := hostproto.HostIslandTriggerModeAlways
	ctrl.UpdateSettings(&hostproto.HostIslandPayload{TriggerMode: &always})
	if !ctrl.ShouldShowMyGoFlyout() {
		t.Fatalf("expected flyout visible when trigger mode is always")
	}

	disabled := false
	ctrl.UpdateSettings(&hostproto.HostIslandPayload{Enabled: &disabled})
	if ctrl.ShouldShowMyGoFlyout() {
		t.Fatalf("expected flyout hidden when island is disabled")
	}

	enabled := true
	ctrl.UpdateSettings(&hostproto.HostIslandPayload{Enabled: &enabled})
	if !ctrl.ShouldShowMyGoFlyout() {
		t.Fatalf("expected flyout visible after re-enabling island in always mode")
	}
	ctrl.Close()
	if ctrl.ShouldShowMyGoFlyout() {
		t.Fatalf("expected flyout hidden after Close")
	}
}

func TestBuildGlanceProjectsComputerTakeoverAndKillSwitchTargets(t *testing.T) {
	settings := island.DefaultIslandSettings()
	settings.IslandTriggerMode = hostproto.HostIslandTriggerModeAlertsOnly
	settings.IslandAgentPolicies = map[string]hostproto.HostIslandAgentPolicy{
		"pinned": {Visibility: new(hostproto.HostIslandAgentVisibilityPinned)},
	}
	board := &protocol.BoardSlice{}
	for i := range 7 {
		issue := protocol.Issue{Number: int64(i) + 1, Owner: &protocol.ActorRef{Kind: protocol.ActorRefKindBot, Id: "pinned"}}
		issue.Stage.State = protocol.IssueStageKindAsking
		board.Issues = append(board.Issues, issue)
	}
	inbox := &protocol.InboxSlice{ComputerTakeover: &protocol.ComputerTakeoverStatus{Active: true, Summary: "click(500,500)"}}
	active, targets := island.BuildGlanceAndTargetsFromSlices(board, nil, inbox, false, settings, "zh-Hans", island.ComputerIdle)
	if len(active.Rows) != 8 || active.Waiting != 7 || active.Working != 0 || active.Rows[0].Issue != island.ComputerStop || active.Rows[0].Tone == "stuck" || active.Rows[0].Title != "最近有桌面操作" || *active.Rows[0].CtaLabel != "急停桌面操控" {
		t.Fatalf("control must precede pinned alerts and stay out of counts: %+v", active)
	}
	if targets[island.ComputerDetails].Kind != island.IslandTargetComputerDetails || strings.Contains(active.Rows[0].ActivityDetail, "500") {
		t.Fatal("missing details or exposed raw input")
	}
	inbox.ComputerTakeover = &protocol.ComputerTakeoverStatus{Tripped: true, Reason: "private"}
	halted := island.BuildGlanceFromSlices(nil, nil, inbox, false, settings, "en")
	if len(halted.Rows) != 1 || halted.Rows[0].Issue != island.ComputerResume || *halted.Rows[0].CtaLabel != "Clear stop…" || strings.Contains(halted.Rows[0].ActivityDetail, "private") {
		t.Fatalf("unexpected stop presentation: %+v", halted)
	}
}

func TestDesktopControlSeparatesDetailsAndStop(t *testing.T) {
	inbox := &protocol.InboxSlice{ComputerTakeover: &protocol.ComputerTakeoverStatus{Active: true, Summary: "key:private"}}
	glance := island.BuildGlanceFromSlices(nil, nil, inbox, false, island.DefaultIslandSettings(), "zh-Hans")
	for _, expanded := range []bool{false, true} {
		var id string
		tt := myui.NewTester(func() {
			island.RenderIslandGlanceView(island.ViewModel{Glance: glance, Open: expanded}, island.GlanceActions{OnOpenIssue: func(target string) { id = target }})
		}, 460, 160)
		t.Cleanup(tt.Close)
		tt.Frame()
		if expanded {
			if err := tt.Click("查看桌面操控详情"); err != nil || id != island.ComputerDetails {
				t.Fatalf("details: err=%v id=%q", err, id)
			}
		}
		if err := tt.Click("急停桌面操控"); err != nil || id != island.ComputerStop {
			t.Fatalf("stop: err=%v id=%q", err, id)
		}
		if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
			t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
		}
	}
}

func TestSyncFromSlicesEnrichesBotWorkspaceIssueAndVoiceAvatars(t *testing.T) {
	cacheDir := t.TempDir()
	ctrl := island.NewIslandController(platform.NewHost(), nil, nil)
	defer ctrl.Close()
	ctrl.SetAssetCacheDir(cacheDir)

	agents := []protocol.Agent{
		{Id: "fullstack", Code: "fullstack", Name: "全栈工程师", Role: protocol.AgentRoleWorker, Runtime: "antigravity"},
		{Id: "foxbot", Code: "FX", Name: "阿狐", Avatar: "species-fox", Role: protocol.AgentRoleWorker, Runtime: "claude"},
		{Id: "architect", Code: "architect", Name: "系统架构师", Role: protocol.AgentRoleWorker, Runtime: "antigravity"},
	}
	if !ctrl.SetAgents(agents) {
		t.Fatal("expected initial SetAgents to report change")
	}
	if ctrl.SetAgents(agents) {
		t.Fatal("expected identical SetAgents to report no change")
	}

	since := int64(1700000012345)
	settings := island.DefaultIslandSettings()
	settings.IslandAgentPolicies = map[string]hostproto.HostIslandAgentPolicy{
		"architect": {RingTone: new("water"), ShowRuntimeBadge: new(false)},
	}
	_ = ctrl.UpdateSettings(&hostproto.HostIslandPayload{AgentPolicies: &settings.IslandAgentPolicies})

	board := &protocol.BoardSlice{
		Seq: 1,
		Issues: []protocol.Issue{
			{Id: "i-arch", Number: 501, Title: "Review arch", Owner: &protocol.ActorRef{Kind: protocol.ActorRefKindBot, Id: "architect"}, Stage: protocol.IssueStage{State: protocol.IssueStageKindAsking}},
			{Id: "i-user", Number: 502, Title: "Owner check", Owner: &protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: "self"}, Stage: protocol.IssueStage{State: protocol.IssueStageKindWorking}},
		},
	}
	sessions := &protocol.SessionsSlice{
		Seq: 1,
		Sessions: []protocol.SessionView{
			{
				Id:      "s-fs",
				Name:    "全栈工程师 · #general",
				Profile: new("fullstack"),
				Runtime: "antigravity",
				Phase: protocol.PhaseView{
					Tag: protocol.PhaseKindWorking,
					Working: &protocol.PhaseWorkingView{
						Since: since,
						Doing: protocol.DoingView{Action: protocol.SessionActionEditFile, Label: "Editing main.go"},
					},
				},
				PhaseText: "working",
			},
			{
				Id:       "s-fox",
				Name:     "阿狐 · #design",
				Profile:  new("foxbot"),
				Runtime:  "claude",
				Phase:    protocol.PhaseView{Tag: protocol.PhaseKindWorking},
				PhaseText: "working",
			},
			{
				Id:        "w7",
				Name:      "UX Principles",
				Runtime:   "antigravity",
				FreeUser:  true,
				Phase:     protocol.PhaseView{Tag: protocol.PhaseKindWorking},
				PhaseText: "working",
			},
		},
	}
	inbox := &protocol.InboxSlice{
		Seq:  1,
		Call: protocol.CallStateLive,
		VoiceCall: &protocol.VoiceCallStatus{
			State:     protocol.CallStateLive,
			TurnPhase: "speaking",
		},
	}

	ctrl.SyncFromSlices(board, sessions, inbox, true, "zh-Hans", island.ComputerIdle)
	glance, _ := ctrl.Glance()
	byID := make(map[string]hostproto.HostIslandGlanceRow, len(glance.Rows))
	for _, r := range glance.Rows {
		byID[r.Issue] = r
	}

	assertDiskPNG := func(label string, p *string, wantSub string) {
		t.Helper()
		if p == nil || *p == "" {
			t.Fatalf("%s: expected non-empty path containing %q", label, wantSub)
		}
		if !strings.Contains(filepath.Base(*p), wantSub) {
			t.Fatalf("%s: got %q, want basename containing %q", label, *p, wantSub)
		}
		info, err := os.Stat(*p)
		if err != nil || info.Size() == 0 {
			t.Fatalf("%s: file %q missing or empty: err=%v", label, *p, err)
		}
	}

	fsRow := byID["s-fs"]
	if fsRow.AgentName == nil || *fsRow.AgentName != "全栈工程师" || fsRow.Title != "#general" || fsRow.AgentCode == nil || *fsRow.AgentCode != "fullstack" {
		t.Fatalf("unexpected fullstack row: %+v", fsRow)
	}
	if fsRow.SinceMs == nil || *fsRow.SinceMs != since || fsRow.ActivityKind != hostproto.HostIslandActivityKindEditing {
		t.Fatalf("expected SinceMs=%d and editing activity, got %+v", since, fsRow)
	}
	assertDiskPNG("s-fs avatar", fsRow.AvatarPath, "avatar-fullstack-")
	assertDiskPNG("s-fs engine", fsRow.RuntimeIconPath, "engine-antigravity-")

	foxRow := byID["s-fox"]
	if foxRow.AgentCode == nil || *foxRow.AgentCode != "FX" {
		t.Fatalf("expected fox code FX, got %+v", foxRow)
	}
	assertDiskPNG("s-fox avatar", foxRow.AvatarPath, "species-fox-")
	assertDiskPNG("s-fox engine", foxRow.RuntimeIconPath, "engine-claude-")

	w7Row := byID["w7"]
	if w7Row.AgentName == nil || *w7Row.AgentName != "Antigravity" || w7Row.Title != "UX Principles" {
		t.Fatalf("unexpected free-user workspace row: %+v", w7Row)
	}
	assertDiskPNG("w7 avatar", w7Row.AvatarPath, "avatar-scout-")
	assertDiskPNG("w7 engine", w7Row.RuntimeIconPath, "engine-antigravity-")

	archRow := byID["i-arch"]
	if archRow.RingTone == nil || *archRow.RingTone != "water" || archRow.ShowRuntimeBadge {
		t.Fatalf("expected issue policy applied to architect row: %+v", archRow)
	}
	assertDiskPNG("i-arch avatar", archRow.AvatarPath, "avatar-architect-")
	assertDiskPNG("i-arch engine", archRow.RuntimeIconPath, "engine-antigravity-")

	userRow := byID["i-user"]
	assertDiskPNG("i-user avatar", userRow.AvatarPath, "owner-")

	voiceRow := byID["voice:active"]
	assertDiskPNG("voice avatar", voiceRow.AvatarPath, "avatar-orchestrator-")
}

func TestGlancesEqualComparesPointerValues(t *testing.T) {
	ctrl := island.NewIslandController(platform.NewHost(), nil, nil)
	defer ctrl.Close()

	makeGlance := func(avatar string) hostproto.HostIslandGlance {
		return hostproto.HostIslandGlance{
			Working: 1,
			Rows: []hostproto.HostIslandGlanceRow{
				{
					Issue:            "s1",
					Title:            "Task",
					Tone:             "working",
					AgentId:          new("a1"),
					AgentName:        new("Bot"),
					AvatarPath:       new(avatar),
					RuntimeIconPath:  new("/tmp/e.png"),
					SinceMs:          new(int64(12345)),
					ActivityKind:     hostproto.HostIslandActivityKindWorking,
					ShowRuntimeBadge: true,
				},
			},
		}
	}

	ctrl.ApplyGlance(makeGlance("/tmp/a.png"))
	// Fresh pointers with identical values must NOT trigger a redundant update.
	if p := ctrl.ApplyGlance(makeGlance("/tmp/a.png")); p.Kind != island.PulseNone {
		t.Fatalf("expected PulseNone for identical values, got %+v", p)
	}
	// Changing only AvatarPath must be stored by ApplyGlance.
	ctrl.ApplyGlance(makeGlance("/tmp/b.png"))
	got, _ := ctrl.Glance()
	if got.Rows[0].AvatarPath == nil || *got.Rows[0].AvatarPath != "/tmp/b.png" {
		t.Fatalf("expected updated AvatarPath /tmp/b.png, got %+v", got.Rows[0].AvatarPath)
	}
}
