package desktop

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVoiceSyncFromInboxCrossPageStripAndIslandGlance(t *testing.T) {
	sh := NewShell(nil, nil, false)
	sh.OpeningVisible = false
	sh.Navigate(string(state.RouteNotes))

	tt := myui.NewTester(sh.View, 1200, 780)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find("shell-live-voice-strip"); ok {
		t.Fatal("expected shell-live-voice-strip hidden when idle")
	}

	vcStatus := &protocol.VoiceCallStatus{
		State:      protocol.CallStateLive,
		TurnPhase:  "delegating",
		SessionId:  "moss-sess-77",
		AgentId:    "orchestrator",
		Muted:      false,
		Said:       "正在帮你在浏览器查看 459 号 PR。",
		ActiveTask: "打开浏览器页面",
		UpdatedAt:  1_700_000_050_000,
	}
	inbox := &protocol.InboxSlice{
		Seq:       12,
		Call:      protocol.CallStateLive,
		VoiceCall: vcStatus,
		ComputerTakeover: &protocol.ComputerTakeoverStatus{
			Active:    true,
			UpdatedAt: 1_700_000_050_000,
		},
	}

	if !sh.Voice.SyncFromInbox(inbox) {
		t.Fatal("expected SyncFromInbox to report state change")
	}
	snap := sh.Voice.Snapshot()
	if !snap.Active || snap.ActiveTask != "打开浏览器页面" || snap.SessionID != "moss-sess-77" {
		t.Fatalf("unexpected voice snapshot: %+v", snap)
	}
	summary := VoiceTurnPhaseSummary(snap, false)
	if !strings.Contains(summary, "打开浏览器页面") {
		t.Fatalf("expected VoiceTurnPhaseSummary to include active task, got %q", summary)
	}

	sh.BumpChrome()
	tt.Frame()
	if _, ok := tt.Find("shell-live-voice-strip"); !ok {
		t.Fatal("expected shell-live-voice-strip mounted on /notes during live call")
	}

	// Verify Dynamic Island simultaneously surfaces Row 0 ComputerStop AND Row 1 voice:active with active task!
	glance, targets := island.BuildGlanceAndTargetsFromSlices(
		nil,
		nil,
		inbox,
		snap.Active,
		island.DefaultIslandSettings(),
		false,
		island.ComputerIdle,
	)
	if len(glance.Rows) < 2 {
		t.Fatalf("expected ComputerStop + voice:active rows, got %+v", glance.Rows)
	}
	if glance.Rows[0].Issue != island.ComputerStop {
		t.Fatalf("expected row 0 to reserve ComputerStop emergency stop, got %+v", glance.Rows[0])
	}
	if glance.Rows[1].Issue != "voice:active" || !strings.Contains(glance.Rows[1].Doing, "打开浏览器页面") {
		t.Fatalf("expected row 1 voice:active with active task, got %+v", glance.Rows[1])
	}
	if tgt, ok := targets["voice:active"]; !ok || tgt.Kind != island.IslandTargetInbox {
		t.Fatalf("expected voice:active target -> Inbox, got %+v", tgt)
	}

	// Clicking shell-voice-end stops the call and unmounts the strip.
	if err := tt.Click("shell-voice-end"); err != nil {
		t.Fatalf("click shell-voice-end: %v", err)
	}
	tt.Frame()
	if sh.Voice.Snapshot().Active {
		t.Fatal("expected voice call stopped after shell-voice-end click")
	}
	if _, ok := tt.Find("shell-live-voice-strip"); ok {
		t.Fatal("expected shell-live-voice-strip unmounted after hangup")
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) != 0 {
		t.Fatalf("unexpected static effects: %v", se)
	}
}
