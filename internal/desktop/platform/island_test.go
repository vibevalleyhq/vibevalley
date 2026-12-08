package platform_test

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
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/protocol"
)

//go:fix inline
func strPtr(s string) *string { return new(s) }

//go:fix inline
func int64Ptr(n int64) *int64 { return new(n) }

func sampleIslandGlance() protocol.HostIslandGlance {
	since := int64(1700000048000)
	return protocol.HostIslandGlance{
		Working: 2,
		Waiting: 1,
		Strip: protocol.HostIslandGlanceStrip{
			Working: "2 working",
			Waiting: "1 waiting",
			Idle:    "Quiet courtyard",
		},
		CompactStyle: protocol.HostIslandCompactStyleAvatarsAndAction,
		TriggerMode:  protocol.HostIslandTriggerModeActiveOrWaiting,
		Rows: []protocol.HostIslandGlanceRow{
			{
				Issue:            "iss-42",
				Number:           42,
				Title:            "Preserve Dynamic Island polish",
				Doing:            "Waiting on confirmation",
				Tone:             "waiting",
				AgentId:          new("agent-1"),
				AgentName:        new("Lin"),
				AgentCode:        new("UX"),
				ActivityKind:     protocol.HostIslandActivityKindAsking,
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
				ActivityKind:     protocol.HostIslandActivityKindEditing,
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
				ActivityKind:     protocol.HostIslandActivityKindRunningCmd,
				ActivityDetail:   "go test -race",
				NeedsHuman:       false,
				RingTone:         new("#4F8FBD"),
				ShowRuntimeBadge: false,
			},
		},
	}
}

func TestIslandGeometryNotchFallbackOverflowAndAvatars(t *testing.T) {
	notchScreen := platform.ScreenShape{
		Frame:         platform.IslandRect{X: 0, Y: 0, W: 1512, H: 982},
		Notch:         platform.ComputeNotch(platform.IslandRect{X: 0, Y: 0, W: 1512, H: 982}, 38, 660, 660),
		MenuBarHeight: 38,
	}
	if notchScreen.Notch == nil || notchScreen.Notch.W != 192 || notchScreen.Notch.H != 38 {
		t.Fatalf("unexpected notch rect: %+v", notchScreen.Notch)
	}
	if h := platform.IslandStripHeight(notchScreen); h != 38 {
		t.Fatalf("expected notch strip height 38, got %.1f", h)
	}

	// Non-notch external display clamps strip height to 24..32pt and falls back to centered menu-bar tab.
	extScreen := platform.ScreenShape{
		Frame:         platform.IslandRect{X: 0, Y: 0, W: 1920, H: 1080},
		MenuBarHeight: 20,
	}
	if h := platform.IslandStripHeight(extScreen); h != 24 {
		t.Fatalf("expected clamped strip height 24, got %.1f", h)
	}
	tabClosed := platform.IslandFrame(extScreen, false, 2, protocol.HostIslandCompactStyleAvatarsAndAction, false)
	if tabClosed.W != platform.IslandTabWidth || tabClosed.H != 24 {
		t.Fatalf("unexpected external tab closed frame: %+v", tabClosed)
	}
	minClosed := platform.IslandFrame(extScreen, false, 2, protocol.HostIslandCompactStyleMinimalBar, false)
	if minClosed.W != platform.IslandMinimalTabWidth {
		t.Fatalf("expected minimalTabWidth %.0f, got %.0f", platform.IslandMinimalTabWidth, minClosed.W)
	}

	// Expanded frame with overflow footer + stable canvas frame.
	openFrame := platform.IslandFrame(notchScreen, true, 6, protocol.HostIslandCompactStyleAvatarsAndAction, true)
	expectedH := 38 + platform.IslandOpenPadding + 6*platform.IslandRowHeight + platform.IslandOverflowFooterHeight + platform.IslandOpenPadding
	if openFrame.H != expectedH || openFrame.W < platform.IslandOpenWidth {
		t.Fatalf("unexpected open frame: %+v (want H=%.1f)", openFrame, expectedH)
	}
	canvas := platform.IslandCanvasFrame(notchScreen)
	if canvas.W <= openFrame.W || canvas.H <= openFrame.H {
		t.Fatalf("canvas frame must include bleed around max expanded island: canvas=%+v open=%+v", canvas, openFrame)
	}
	hit := platform.IslandHitFrame(openFrame, notchScreen, true)
	if !hit.Contains(openFrame.MidX(), notchScreen.Frame.MaxY()+2) {
		t.Fatalf("expected hit frame to bleed past top screen bezel")
	}

	// CompactAvatars 6-tier priority & agentId dedup: working+avatar first, deduplicating agent-dup.
	rows := []protocol.HostIslandGlanceRow{
		{Issue: "w1", Tone: "waiting", AgentId: new("a-wait"), AgentName: new("Waiter"), AvatarPath: new("/a.png")},
		{Issue: "k1", Tone: "working", AgentId: new("a-dup"), AgentName: new("Dup"), AvatarPath: new("/b.png")},
		{Issue: "k2", Tone: "working", AgentId: new("a-dup"), AgentName: new("Dup"), AvatarPath: new("/b.png")},
		{Issue: "k3", Tone: "working", AgentId: new("a-noimg"), AgentName: new("Runner")},
	}
	picked := platform.CompactAvatars(rows, 2)
	if len(picked) != 2 || picked[0].Issue != "k1" || picked[1].Issue != "k3" {
		t.Fatalf("unexpected CompactAvatars priority/dedup: %+v", picked)
	}
}

func TestIslandTransitionsPulseElapsedAndHoverIntentDwell(t *testing.T) {
	empty := protocol.HostIslandGlance{Rows: []protocol.HostIslandGlanceRow{}}
	working := protocol.HostIslandGlance{
		Working: 1,
		Rows: []protocol.HostIslandGlanceRow{
			{Issue: "i-1", Tone: "working", ActivityKind: protocol.HostIslandActivityKindEditing, ActivityDetail: "a.go"},
		},
	}
	if p := platform.DiffGlance(empty, working); p.Kind != platform.PulseWorkStarted {
		t.Fatalf("expected PulseWorkStarted, got %+v", p)
	}

	shifted := working
	shifted.Rows = []protocol.HostIslandGlanceRow{
		{Issue: "i-1", Tone: "working", ActivityKind: protocol.HostIslandActivityKindRunningCmd, ActivityDetail: "go test"},
	}
	if p := platform.DiffGlance(working, shifted); p.Kind != platform.PulseActivityChanged || p.Activity != protocol.HostIslandActivityKindRunningCmd {
		t.Fatalf("expected PulseActivityChanged(runningCmd), got %+v", p)
	}

	urgent := shifted
	urgent.Waiting = 1
	urgent.Rows = append([]protocol.HostIslandGlanceRow{
		{Issue: "i-2", Tone: "stuck", NeedsHuman: true, ActivityKind: protocol.HostIslandActivityKindError},
	}, shifted.Rows...)
	if p := platform.DiffGlance(shifted, urgent); p.Kind != platform.PulseUrgentArrived || p.Tone != "stuck" {
		t.Fatalf("expected PulseUrgentArrived(stuck), got %+v", p)
	}
	if p := platform.DiffGlance(urgent, empty); p.Kind != platform.PulseAllClear {
		t.Fatalf("expected PulseAllClear, got %+v", p)
	}

	if got := platform.FormatElapsed(8); got != "8s" {
		t.Fatalf("FormatElapsed(8)=%q", got)
	}
	if got := platform.FormatElapsed(245); got != "4m" {
		t.Fatalf("FormatElapsed(245)=%q", got)
	}
	if got := platform.FormatElapsed(4320); got != "1h12m" {
		t.Fatalf("FormatElapsed(4320)=%q", got)
	}
	if mono := platform.AgentMonogram(protocol.HostIslandGlanceRow{AgentName: new("  codex ")}); mono != "C" {
		t.Fatalf("expected monogram C, got %q", mono)
	}

	// Hover-intent dwell (65ms), drag guard, click suppression, and exit grace (260ms).
	var h platform.HoverIntentState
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
	if id, ok := platform.ParseIslandOpenLine(`{"open":"issue-123"}`); !ok || id != "issue-123" {
		t.Fatalf("expected issue-123, got %q %v", id, ok)
	}
	if id, ok := platform.ParseIslandOpenLine(`{"open":"antigravity:sess_1.2"}`); !ok || id != "antigravity:sess_1.2" {
		t.Fatalf("expected antigravity:sess_1.2, got %q %v", id, ok)
	}
	for _, bad := range []string{`{"open":"../../settings"}`, `{"open":"bad..id"}`, `{"open":""}`, `broken`} {
		if _, ok := platform.ParseIslandOpenLine(bad); ok {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}

	// Test JSON-lines stdin writer + stdout click reader over in-memory pipes.
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()

	var mu sync.Mutex
	var clicked []string
	gotClick := make(chan string, 2)

	proc := platform.NewIslandHelperFromPipes(context.Background(), stdinW, stdoutR, func(issueID string) {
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
		Glance protocol.HostIslandGlance `json:"glance"`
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
	if sh, err := platform.CompileObsidianAuraShader(); err != nil || sh == nil || sh.Shader == nil {
		t.Fatalf("CompileObsidianAuraShader failed: %v", err)
	}

	// 2. Verify NotchIslandPath geometry bounds & waveform amplitudes.
	path := platform.NotchIslandPath(myui.Rect{X: 0, Y: 0, W: 440, H: 180}, 22, 11)
	if !path.Contains(220, 90) {
		t.Fatalf("expected NotchIslandPath to contain center point")
	}
	fracs := platform.WaveformBarFractions(protocol.HostIslandActivityKindEditing, 1.5, true, false)
	for i, f := range fracs {
		if f < 0.25 || f > 1.01 {
			t.Fatalf("waveform bar %d out of range: %v", i, f)
		}
	}

	// 3. Render all 3 compact styles + expanded rows + click -> OnOpenIssue + zen idle.
	g := sampleIslandGlance()
	var openedIssue string
	ctrl := platform.NewIslandController(platform.NewHost(), func(id string) {
		openedIssue = id
	}, nil)
	ctrl.ApplyGlance(g)
	ctrl.ToggleOpen()

	for _, cs := range []protocol.HostIslandCompactStyle{
		protocol.HostIslandCompactStyleAvatarsAndAction,
		protocol.HostIslandCompactStyleCountDots,
		protocol.HostIslandCompactStyleMinimalBar,
	} {
		styleCopy := cs
		ctrl.UpdateSettings(&protocol.HostIslandPayload{CompactStyle: &styleCopy})
		tester := myui.NewTester(func() {
			ctrl.RenderMyGoFlyout(1700000060000, 1.0)
		}, 460, 260)
		tester.Frame()
		if cs == protocol.HostIslandCompactStyleAvatarsAndAction {
			if err := tester.Click("island-row-iss-42"); err != nil {
				t.Fatalf("click expanded island row iss-42: %v", err)
			}
			if openedIssue != "iss-42" {
				t.Fatalf("expected OnOpenIssue(iss-42), got %q", openedIssue)
			}
		}
	}

	// Zen idle view when rows is empty and TriggerMode == always.
	always := protocol.HostIslandTriggerModeAlways
	ctrl.UpdateSettings(&protocol.HostIslandPayload{TriggerMode: &always})
	ctrl.ApplyGlance(protocol.HostIslandGlance{
		Strip: protocol.HostIslandGlanceStrip{Idle: "Quiet courtyard"},
		Rows:  []protocol.HostIslandGlanceRow{},
	})
	ctrl.ToggleOpen()
	zenTester := myui.NewTester(func() {
		ctrl.RenderMyGoFlyout(1700000060000, 1.0)
	}, 460, 120)
	zenTester.Frame()

	// 4. SnapshotIsland headless export (closed.png, open.png, frames.txt).
	snapDir := t.TempDir()
	if err := platform.SnapshotIsland(g, snapDir); err != nil {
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
	out := platform.BuildGlanceFromSlices(board, nil, nil, false, platform.DefaultIslandSettings(), true)
	if out.Working != 1 || out.Waiting != 2 || len(out.Rows) != 3 {
		t.Fatalf("unexpected counts: working=%d waiting=%d rows=%d", out.Working, out.Waiting, len(out.Rows))
	}
	if out.Rows[0].Issue != "i-2" || out.Rows[0].Tone != "waiting" ||
		out.Rows[1].Issue != "i-3" || out.Rows[1].Tone != "stuck" ||
		out.Rows[2].Issue != "i-1" || out.Rows[2].Tone != "working" {
		t.Fatalf("unexpected row order/tones: %+v", out.Rows)
	}

	// AlertsOnly hides pure working items; RedactDetails strips titles.
	cfg := platform.DefaultIslandSettings()
	cfg.IslandTriggerMode = protocol.HostIslandTriggerModeAlertsOnly
	cfg.IslandRedactDetails = true
	redacted := platform.BuildGlanceFromSlices(board, nil, nil, true, cfg, true)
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
	en := platform.BuildGlanceFromSlices(board, nil, nil, false, platform.DefaultIslandSettings(), true)
	if platform.IslandGlancePrefersChinese(en) {
		t.Fatalf("expected English glance to not prefer Chinese")
	}
	if got := platform.IslandRowCTALabel(en.Rows[0], en); got != "Decide" {
		t.Fatalf("expected English waiting CTA Decide, got %q", got)
	}
	if got := platform.IslandRowCTALabel(en.Rows[1], en); got != "Handle" {
		t.Fatalf("expected English stuck CTA Handle, got %q", got)
	}
	if got := platform.IslandOverflowLabel(platform.IslandOverflowCount(en), en); got != "+2 more" {
		t.Fatalf("expected English overflow '+2 more', got %q", got)
	}

	// Chinese glance
	zh := platform.BuildGlanceFromSlices(board, nil, nil, false, platform.DefaultIslandSettings(), false)
	if !platform.IslandGlancePrefersChinese(zh) {
		t.Fatalf("expected Chinese glance to prefer Chinese")
	}
	if got := platform.IslandRowCTALabel(zh.Rows[0], zh); got != "去拍板" {
		t.Fatalf("expected Chinese waiting CTA 去拍板, got %q", got)
	}
	if got := platform.IslandRowCTALabel(zh.Rows[1], zh); got != "去处理" {
		t.Fatalf("expected Chinese stuck CTA 去处理, got %q", got)
	}
	if got := platform.IslandOverflowLabel(platform.IslandOverflowCount(zh), zh); got != "还有 +2 项" {
		t.Fatalf("expected Chinese overflow '还有 +2 项', got %q", got)
	}

	// Protocol accepts {"open":"inbox"}
	if id, ok := platform.ParseIslandOpenLine(`{"open":"inbox"}`); !ok || id != "inbox" {
		t.Fatalf("expected inbox to parse, got %q %v", id, ok)
	}

	// Clicking the overflow footer emits "inbox"
	var opened string
	ctrl := platform.NewIslandController(platform.NewHost(), func(id string) {
		opened = id
	}, nil)
	ctrl.ApplyGlance(en)
	ctrl.ToggleOpen()

	tester := myui.NewTester(func() {
		ctrl.RenderMyGoFlyout(1700000060000, 1.0)
	}, 460, 420)
	tester.Frame()
	if err := tester.Click("island-overflow-footer"); err != nil {
		t.Fatalf("click island-overflow-footer: %v", err)
	}
	if opened != "inbox" {
		t.Fatalf("expected overflow footer click to open 'inbox', got %q", opened)
	}
}
