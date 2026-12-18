package settings

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type connectorRecordingTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	calls  []connectorRPCCall
}

type connectorRPCCall struct {
	Op      string
	Payload json.RawMessage
}

func (r *connectorRecordingTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	r.mu.Lock()
	r.calls = append(r.calls, connectorRPCCall{
		Op:      op,
		Payload: append(json.RawMessage(nil), payload...),
	})
	r.bundle.Seq++
	seq := r.bundle.Seq
	r.mu.Unlock()
	if op == protocol.EndpointConnectorOutboxClear.Op() {
		var input protocol.ConnectorOutboxClearInput
		_ = json.Unmarshal(payload, &input)
		resp, _ := json.Marshal(protocol.ConnectorOutboxClearResult{Id: input.Id})
		return bridge.CallReply{Seq: seq, Payload: resp}, nil
	}
	return bridge.CallReply{Seq: seq}, nil
}

func (r *connectorRecordingTransport) SnapshotBundle() protocol.SliceBundle {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bundle
}

func (r *connectorRecordingTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (r *connectorRecordingTransport) lastCallFor(op string) (connectorRPCCall, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.calls) - 1; i >= 0; i-- {
		if r.calls[i].Op == op {
			return r.calls[i], true
		}
	}
	return connectorRPCCall{}, false
}

func TestSettingsConnectorsWeixinQRAndCanonicalIDs(t *testing.T) {
	tr := &connectorRecordingTransport{
		bundle: protocol.SliceBundle{
			Seq: 1,
			Collab: protocol.CollabSlice{
				Seq: 1,
				Connectors: []protocol.ConnectorStatus{
					{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateOff},
					{Id: protocol.ConnectorIDFeishu, State: protocol.ConnectorStateOff},
					{Id: protocol.ConnectorIDQq, State: protocol.ConnectorStateOff},
				},
			},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	defer b.Close()
	b.SetStatus(bridge.ConnReady, "")

	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.Locale = protocol.LocaleZh
	wb := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { wb.Render(s) }
	sh.Navigate("/settings/connectors")

	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	// Canonical IDs render; legacy "wechat" / "slack" IDs must be gone.
	for _, wantLabel := range []string{"connector-login-weixin", "connector-login-feishu", "connector-login-qq"} {
		if _, ok := tester.Find(wantLabel); !ok {
			t.Fatalf("expected canonical connector button %q", wantLabel)
		}
	}
	for _, legacyLabel := range []string{"connector-login-wechat", "connector-login-slack"} {
		if _, ok := tester.Find(legacyLabel); ok {
			t.Fatalf("legacy connector button %q should not exist", legacyLabel)
		}
	}

	// Click Scan QR to Connect WeChat -> dispatches connector.login with id="weixin".
	if err := tester.Click("connector-login-weixin"); err != nil {
		t.Fatalf("click connector-login-weixin: %v", err)
	}
	tester.Frame()
	call, ok := tr.lastCallFor(protocol.EndpointConnectorLogin.Op())
	if !ok {
		t.Fatalf("expected connector.login call")
	}
	var loginReq protocol.ConnectorLoginInput
	if err := json.Unmarshal(call.Payload, &loginReq); err != nil || loginReq.Id != "weixin" {
		t.Fatalf("expected connector.login id=weixin, got %q (err=%v)", string(call.Payload), err)
	}

	// Apply waiting QR state -> QR bitmap renders cleanly without untracked signals.
	b.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{
		Seq: 2,
		Collab: protocol.CollabSlice{
			Seq: 2,
			Connectors: []protocol.ConnectorStatus{
				{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateWaiting, Qr: "https://liteapp.weixin.qq.com/q/test-qr"},
				{Id: protocol.ConnectorIDFeishu, State: protocol.ConnectorStateOff},
				{Id: protocol.ConnectorIDQq, State: protocol.ConnectorStateOff},
			},
		},
	})
	sh.MarkDirty()
	tester.Frame()
	if _, ok := tester.Find("connector-qr-weixin"); !ok {
		t.Fatalf("expected rendered QR image labeled connector-qr-weixin")
	}

	// Apply verify state -> enter verification code and click verify.
	b.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{
		Seq: 3,
		Collab: protocol.CollabSlice{
			Seq: 3,
			Connectors: []protocol.ConnectorStatus{
				{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateVerify, Qr: "https://liteapp.weixin.qq.com/q/test-qr"},
				{Id: protocol.ConnectorIDFeishu, State: protocol.ConnectorStateOff},
				{Id: protocol.ConnectorIDQq, State: protocol.ConnectorStateOff},
			},
		},
	})
	wb.extra.connectorVerifyCode.Set("123456")
	sh.MarkDirty()
	tester.Frame()
	if err := tester.Click("connector-verify-weixin"); err != nil {
		t.Fatalf("click connector-verify-weixin: %v", err)
	}
	tester.Frame()
	vCall, ok := tr.lastCallFor(protocol.EndpointConnectorVerify.Op())
	if !ok {
		t.Fatalf("expected connector.verify call")
	}
	var vReq protocol.ConnectorVerifyInput
	if err := json.Unmarshal(vCall.Payload, &vReq); err != nil || vReq.Id != "weixin" || vReq.Code != "123456" {
		t.Fatalf("expected connector.verify id=weixin code=123456, got %q", string(vCall.Payload))
	}

	// Apply connected state -> bind channel & logout dispatch canonical "weixin" RPCs.
	user := "user…chat"
	ch := "general"
	b.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{
		Seq: 4,
		Collab: protocol.CollabSlice{
			Seq: 4,
			Connectors: []protocol.ConnectorStatus{
				{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateConnected, User: &user, Channel: &ch},
				{Id: protocol.ConnectorIDFeishu, State: protocol.ConnectorStateOff},
				{Id: protocol.ConnectorIDQq, State: protocol.ConnectorStateOff},
			},
		},
	})
	sh.MarkDirty()
	tester.Frame()
	if err := tester.Click("connector-channel-weixin"); err != nil {
		t.Fatalf("click connector-channel-weixin: %v", err)
	}
	tester.Frame()
	chCall, ok := tr.lastCallFor(protocol.EndpointConnectorChannelSet.Op())
	if !ok {
		t.Fatalf("expected connector.channel.set call")
	}
	var chReq protocol.ConnectorChannelSetInput
	if err := json.Unmarshal(chCall.Payload, &chReq); err != nil || chReq.Id != "weixin" || chReq.Channel != "general" {
		t.Fatalf("expected connector.channel.set id=weixin channel=general, got %q", string(chCall.Payload))
	}

	if err := tester.Click("connector-logout-weixin"); err != nil {
		t.Fatalf("click connector-logout-weixin: %v", err)
	}
	tester.Frame()
	outCall, ok := tr.lastCallFor(protocol.EndpointConnectorLogout.Op())
	if !ok {
		t.Fatalf("expected connector.logout call")
	}
	var outReq protocol.ConnectorLogoutInput
	if err := json.Unmarshal(outCall.Payload, &outReq); err != nil || outReq.Id != "weixin" {
		t.Fatalf("expected connector.logout id=weixin, got %q", string(outCall.Payload))
	}

	if untracked := tester.Untracked(); len(untracked) != 0 {
		t.Fatalf("unexpected untracked signals: %+v", untracked)
	}
}

func TestSettingsConnectorOutboxClearAndAutoDropToggle(t *testing.T) {
	tr := &connectorRecordingTransport{}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	user := "user@im.wechat"
	ch := "general"
	b.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{
		Seq: 1,
		Collab: protocol.CollabSlice{
			Seq: 1,
			Connectors: []protocol.ConnectorStatus{
				{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateConnected, User: &user, Channel: &ch, Pending: 42},
				{Id: protocol.ConnectorIDFeishu, State: protocol.ConnectorStateOff},
				{Id: protocol.ConnectorIDQq, State: protocol.ConnectorStateOff},
			},
		},
	})

	sh := shell.NewShell(b, platform.NewHost(), false)
	wb := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { wb.Render(s) }
	wb.Tab = "connectors"
	sh.Navigate(string(shell.RouteSettings))

	tester := myui.NewTester(sh.View, 1280, 960)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("connector-clear-outbox-weixin"); err != nil {
		t.Fatalf("click connector-clear-outbox-weixin: %v", err)
	}
	tester.Frame()
	if _, ok := tr.lastCallFor(protocol.EndpointConnectorOutboxClear.Op()); ok {
		t.Fatal("clear sent before confirmation")
	}
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	if _, ok := tr.lastCallFor(protocol.EndpointConnectorOutboxClear.Op()); ok {
		t.Fatal("clear sent after cancel")
	}
	if err := tester.Click("connector-clear-outbox-weixin"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("确认清理"); err != nil {
		t.Fatalf("confirm clear: %v", err)
	}
	tester.Frame()
	clearCall, ok := tr.lastCallFor(protocol.EndpointConnectorOutboxClear.Op())
	if !ok {
		t.Fatalf("expected connector.outbox.clear RPC")
	}
	var clearReq protocol.ConnectorOutboxClearInput
	if err := json.Unmarshal(clearCall.Payload, &clearReq); err != nil || clearReq.Id != "weixin" {
		t.Fatalf("expected connector.outbox.clear id=weixin, got %q", string(clearCall.Payload))
	}

	if err := tester.Click("connector-outbox-auto-drop-toggle"); err != nil {
		t.Fatalf("click connector-outbox-auto-drop-toggle: %v", err)
	}
	tester.Frame()
	updCall, ok := tr.lastCallFor(protocol.EndpointSettingUpdate.Op())
	if !ok {
		t.Fatalf("expected setting.update RPC on auto-drop toggle")
	}
	var updReq protocol.SettingsUpdate
	if err := json.Unmarshal(updCall.Payload, &updReq); err != nil || updReq.ConnectorOutbox == nil || !updReq.ConnectorOutbox.AutoDropExcess {
		t.Fatalf("expected setting.update with connectorOutbox.autoDropExcess=true, got %q", string(updCall.Payload))
	}
}
