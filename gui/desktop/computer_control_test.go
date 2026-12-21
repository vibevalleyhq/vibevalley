package desktop_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

// An in-process fake exercises the same request and feed boundary without
// granting permissions or touching real desktop input.
type controlTransport struct {
	inbox     protocol.InboxSlice
	onSlice   func(protocol.SliceMask, protocol.SliceBundle)
	actions   []string
	timeout   bool
	holdSlice bool
}

func (f *controlTransport) SnapshotBundle() protocol.SliceBundle {
	return protocol.SliceBundle{Seq: f.inbox.Seq, Inbox: f.inbox}
}

func (f *controlTransport) SubscribeSlices(onSlice func(protocol.SliceMask, protocol.SliceBundle)) func() {
	f.onSlice = onSlice
	return func() {}
}

func (f *controlTransport) Call(_ context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	if op != protocol.OpComputerKillSwitch.Op() {
		return bridge.CallReply{}, errors.New("unexpected operation")
	}
	var req protocol.ComputerKillSwitchInput
	if err := json.Unmarshal(body, &req); err != nil {
		return bridge.CallReply{}, err
	}
	f.actions = append(f.actions, req.Action)
	if f.timeout {
		return bridge.CallReply{}, context.DeadlineExceeded
	}
	f.inbox.Seq++
	switch req.Action {
	case "trip":
		f.inbox.ComputerTakeover = &protocol.ComputerTakeoverStatus{Tripped: true, UpdatedAt: f.inbox.Seq}
	case "reset":
		f.inbox.ComputerTakeover = nil
	}
	status := f.inbox.ComputerTakeover
	if status == nil {
		status = &protocol.ComputerTakeoverStatus{UpdatedAt: f.inbox.Seq}
	}
	if !f.holdSlice {
		f.onSlice(protocol.SliceMaskInbox, f.SnapshotBundle())
	}
	raw, err := json.Marshal(status)
	return bridge.CallReply{Seq: f.inbox.Seq, Payload: raw}, err
}

func controlShell(t *testing.T) (*desktop.Shell, *controlTransport, *myui.Tester) {
	t.Helper()
	f := &controlTransport{inbox: protocol.InboxSlice{Seq: 1, ComputerTakeover: &protocol.ComputerTakeoverStatus{Active: true, Summary: "key:private", UpdatedAt: 1}}}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(f); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	sh := desktop.NewShell(b, platform.NewHost(), false)
	b.SetOnWakeSlice(sh.Store.SyncSignalsFromBridge)
	t.Cleanup(sh.Close)
	sh.ToggleSidebar()
	sh.Island.UpdateSettings(&hostproto.HostIslandPayload{Enabled: new(false)})
	tt := myui.NewTester(sh.View, 800, 580)
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("最近有桌面操作") || tt.HasText("private") {
		t.Fatalf("unexpected control: %v", tt.Texts())
	}
	return sh, f, tt
}

func TestComputerResetWaitsForReplySequence(t *testing.T) {
	sh, f, tt := controlShell(t)
	sh.OpenIslandTarget(island.ComputerStop)
	sh.OpenIslandTarget(island.ComputerResume)
	tt.Frame()

	// One unrelated inbox update is still in transit when reset completes.
	f.holdSlice = true
	f.inbox.Seq++
	stale := f.SnapshotBundle()
	if err := tt.Click("确认解除急停"); err != nil {
		t.Fatal(err)
	}
	f.onSlice(protocol.SliceMaskInbox, stale)
	sh.BumpSlice(protocol.SliceMaskInbox)
	tt.Frame()
	if !tt.HasText("桌面操控状态未知") || tt.HasText("解除急停…") {
		t.Fatalf("pre-reset slice exposed a stale reset action: %v", tt.Texts())
	}
	f.onSlice(protocol.SliceMaskInbox, f.SnapshotBundle())
	sh.BumpSlice(protocol.SliceMaskInbox)
	tt.Frame()
	if tt.HasText("桌面操控状态未知") || tt.HasText("桌面操控已急停") || !slices.Equal(f.actions, []string{"trip", "reset"}) {
		t.Fatalf("later slice failed to settle reset: %v %v", f.actions, tt.Texts())
	}
}

func TestComputerControlStopAndExplicitReset(t *testing.T) {
	sh, f, tt := controlShell(t)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("%v, texts=%v", err, tt.Texts())
		}
		tt.Frame()
	}
	click("查看桌面操控详情")
	if len(f.actions) > 0 {
		t.Fatal("details sent an RPC")
	}
	click("急停桌面操控")
	sh.OpenIslandTarget(island.ComputerStop)
	tt.Frame()
	if !tt.HasText("桌面操控已急停") || !slices.Equal(f.actions, []string{"trip"}) {
		t.Fatalf("actions=%v texts=%v", f.actions, tt.Texts())
	}
	sh.OpenIslandTarget(island.ComputerResume)
	tt.Frame()
	if !tt.HasText("不会重放") {
		t.Fatalf("missing scope notice: %v", tt.Texts())
	}
	click("取消")
	if len(f.actions) != 1 || !tt.HasText("桌面操控已急停") {
		t.Fatal("cancel cleared the stop")
	}
	click("解除急停…")
	click("确认解除急停")
	if !slices.Equal(f.actions, []string{"trip", "reset"}) || tt.HasText("桌面操控已急停") {
		t.Fatalf("actions=%v texts=%v", f.actions, tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestComputerControlTimeoutStatusAndDelayedSlice(t *testing.T) {
	sh, f, tt := controlShell(t)
	f.timeout = true
	sh.OpenIslandTarget(island.ComputerStop)
	tt.Frame()
	if !tt.HasText("未确认急停") || tt.HasText("桌面操控已急停") {
		t.Fatalf("premature success: %v", tt.Texts())
	}
	sh.Bridge.SetStatus(bridge.ConnReconnecting, "offline")
	sh.Bump()
	tt.Frame()
	sh.Bridge.SetStatus(bridge.ConnReady, "")
	sh.Bump()
	tt.Frame()
	f.timeout = false
	if err := tt.Click("查询状态"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("最近有桌面操作") {
		t.Fatalf("status failed: %v", tt.Texts())
	}
	f.holdSlice = true
	sh.OpenIslandTarget(island.ComputerStop)
	tt.Frame()
	if tt.HasText("桌面操控已急停") {
		t.Fatalf("confirmed a stop without a slice: %v", tt.Texts())
	}
	f.onSlice(protocol.SliceMaskInbox, f.SnapshotBundle())
	sh.BumpSlice(protocol.SliceMaskInbox)
	tt.Frame()
	if !tt.HasText("桌面操控已急停") || !slices.Equal(f.actions, []string{"trip", "status", "trip"}) {
		t.Fatalf("actions=%v texts=%v", f.actions, tt.Texts())
	}
}
