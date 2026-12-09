package runtimebridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/storesql"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	agentruntime "vibevalley.dev/vibevalley/kit/agent/runtime"
	kitnet "vibevalley.dev/vibevalley/kit/net"
)

type stubRemoteAuth struct {
	tokens map[string]gateway.RemoteDeviceIdentity
}

func (a *stubRemoteAuth) AuthenticateDevice(_ context.Context, token string) (gateway.RemoteDeviceIdentity, bool) {
	id, ok := a.tokens[token]
	return id, ok
}

func (a *stubRemoteAuth) VerifyMediaSignature(_ string, _ int64, _ string) bool {
	return false
}

func TestOpenBridgeSchemaScriptedTurnProbeAndRecall(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	storeSvc, err := storesql.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("storesql.OpenService: %v", err)
	}
	defer func() { _ = storeSvc.Close() }()

	bridge, err := OpenBridge(ctx, Options{
		Home:          home,
		Store:         storeSvc,
		ServerVersion: "0.2.0-test",
		FakeMode:      true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	// VerifySchema must report zero drift after durable.SqlStorage attaches to server.db.
	if err := storesql.VerifySchema(ctx, storeSvc.Pool(), storeSvc.Path()); err != nil {
		t.Fatalf("VerifySchema after OpenBridge: %v", err)
	}

	// ProbeRuntimes must return registered runtimes including scripted & vibevalley.
	probed := bridge.ProbeRuntimes(ctx)
	if len(probed) == 0 {
		t.Fatal("expected non-empty ProbeRuntimes output")
	}
	foundScripted := false
	foundVivian := false
	for _, info := range probed {
		switch info.Id {
		case "scripted":
			foundScripted = true
			if info.Installation.Status != protocol.InstallationStatusAvailable {
				t.Fatalf("expected scripted runtime available, got %+v", info.Installation)
			}
		case agentruntime.ID:
			foundVivian = true
		}
	}
	if !foundScripted || !foundVivian {
		t.Fatalf("expected scripted=%v and %s=%v in ProbeRuntimes", foundScripted, agentruntime.ID, foundVivian)
	}

	// Execute a scripted turn and verify it returns output and persists an entry in durable_entry.
	reply, err := bridge.RunDurableSessionTurn(ctx, "sess-1", "scripted", home, "hello pure go bridge")
	if err != nil {
		t.Fatalf("RunDurableSessionTurn: %v", err)
	}
	if !strings.Contains(reply, "hello pure go bridge") {
		t.Fatalf("unexpected scripted reply: %q", reply)
	}

	var entries []durable.Entry
	if err := bridge.DurableStore.Read(ctx, func(r *durable.Read) error {
		var rErr error
		entries, rErr = r.Entries("bridge:sess-1", 0)
		return rErr
	}); err != nil {
		t.Fatalf("DurableStore.Read: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != "session_turn" {
		t.Fatalf("expected 1 persisted durable session_turn entry, got %+v", entries)
	}

	// RecallMemories must rank both Chinese (GSE segmentation) and ASCII matches cleanly.
	memories := []protocol.Memory{
		{
			Id:     "m-zh-sql",
			Agent:  "backend",
			Kind:   protocol.MemoryKindNote,
			Text:   "数据库迁移必须使用纯 Go 的 SQLite WAL 双池架构",
			Author: protocol.ActorKindAgent,
			At:     1000,
		},
		{
			Id:     "m-en-ws",
			Agent:  "backend",
			Kind:   protocol.MemoryKindNote,
			Text:   "MachineBus WebSocket requires RemoteScopeMachine bearer token",
			Author: protocol.ActorKindAgent,
			At:     1000,
		},
		{
			Id:     "m-unrelated",
			Agent:  "backend",
			Kind:   protocol.MemoryKindNote,
			Text:   "pixel farm rain particle shader tint",
			Author: protocol.ActorKindAgent,
			At:     1000,
		},
	}

	zhHits := bridge.RecallMemories(memories, "数据库迁移 SQLite 架构", 2)
	if len(zhHits) == 0 || zhHits[0].Id != "m-zh-sql" {
		t.Fatalf("expected m-zh-sql top recall hit for Chinese query, got %+v", zhHits)
	}

	enHits := bridge.RecallMemories(memories, "WebSocket RemoteScopeMachine token", 2)
	if len(enHits) == 0 || enHits[0].Id != "m-en-ws" {
		t.Fatalf("expected m-en-ws top recall hit for ASCII query, got %+v", enHits)
	}
}

func TestMachineWSHandlerAuthAndHandshake(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	bridge, err := OpenBridge(ctx, Options{
		Home:          home,
		ServerVersion: "0.2.0-test",
		FakeMode:      true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	auth := &stubRemoteAuth{
		tokens: map[string]gateway.RemoteDeviceIdentity{
			"vv_dev_client": {
				DeviceID: "dev-phone",
				Scope:    string(gateway.RemoteScopeClient),
				Name:     "iPhone",
			},
			"vv_dev_machine": {
				DeviceID: "dev-linux",
				Scope:    string(gateway.RemoteScopeMachine),
				Name:     "Linux Runner",
			},
		},
	}

	srv := httptest.NewServer(bridge.MachineWSHandler(auth))
	defer srv.Close()

	// 1. Missing token -> 401 Unauthorized.
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET without token: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 2. Client-scoped token -> 403 Forbidden.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer vv_dev_client")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET with client scope: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for client scope, got %d", resp.StatusCode)
	}

	// 3. Valid RemoteScopeMachine token -> WS upgrade + MachineHello -> MachineHelloAck + registry entry.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	headers := http.Header{}
	headers.Set("Authorization", "Bearer vv_dev_machine")
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	ws, _, err := kitnet.DialWS(dialCtx, wsURL, &kitnet.WSDialOptions{Headers: headers})
	if err != nil {
		t.Fatalf("DialWS with machine token: %v", err)
	}

	hello := machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineHello,
		MachineHello: &machineproto.MachineHello{
			MachineId: "runner-linux-01",
			Name:      "Linux Runner 01",
			Platform:  protocol.MachinePlatformLinux,
			Ephemeral: true,
			Runtimes: []protocol.MachineRuntimeSummary{
				{Id: "codex", Label: "Codex", Available: true},
			},
		},
	}
	if err := ws.WriteJSON(dialCtx, hello); err != nil {
		t.Fatalf("WriteJSON hello: %v", err)
	}

	var ack machineproto.MachineWireFrame
	if err := ws.ReadJSON(dialCtx, &ack); err != nil {
		t.Fatalf("ReadJSON hello_ack: %v", err)
	}
	if ack.Type != machineproto.MachineWireFrameTypeMachineHelloAck || ack.MachineHelloAck == nil {
		t.Fatalf("expected machine.hello_ack, got %+v", ack)
	}
	if ack.MachineHelloAck.MachineId != "runner-linux-01" || ack.MachineHelloAck.ServerVersion != "0.2.0-test" {
		t.Fatalf("unexpected hello_ack payload: %+v", ack.MachineHelloAck)
	}

	if got := bridge.Machines.ResolveMachine("runner-linux-01"); got == nil {
		t.Fatal("expected runner-linux-01 to be registered in MachineRegistry")
	}

	_ = ws.CloseNormal("done")

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if bridge.Machines.ResolveMachine("runner-linux-01") == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if bridge.Machines.ResolveMachine("runner-linux-01") != nil {
		t.Fatal("expected ephemeral runner-linux-01 to be removed after WS close")
	}
}

func TestMachineWSHandlerRejectsQueryTokenAndCrossOrigin(t *testing.T) {
	ctx := context.Background()
	bridge, err := OpenBridge(ctx, Options{
		Home:          t.TempDir(),
		ServerVersion: "0.2.0-test",
		FakeMode:      true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	auth := &stubRemoteAuth{
		tokens: map[string]gateway.RemoteDeviceIdentity{
			"vv_dev_machine": {
				DeviceID: "dev-linux",
				Scope:    string(gateway.RemoteScopeMachine),
				Name:     "Linux Runner",
			},
		},
	}

	srv := httptest.NewServer(bridge.MachineWSHandler(auth))
	defer srv.Close()

	// 1. Query string ?token= without Authorization header must return 401.
	resp, err := http.Get(srv.URL + "?token=vv_dev_machine")
	if err != nil {
		t.Fatalf("GET ?token=: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for ?token= query param, got %d", resp.StatusCode)
	}

	// 2. Query string ?token= even with valid Authorization header must return 401.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"?token=vv_dev_machine", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer vv_dev_machine")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET ?token= with Authorization: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when ?token= query param is present, got %d", resp.StatusCode)
	}

	// 3. Cross-origin WebSocket upgrade must be rejected (InsecureSkipVerify is false).
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	headers := http.Header{}
	headers.Set("Authorization", "Bearer vv_dev_machine")
	headers.Set("Origin", "https://evil.example")
	dialCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	ws, dialResp, err := kitnet.DialWS(dialCtx, wsURL, &kitnet.WSDialOptions{Headers: headers})
	if ws != nil {
		_ = ws.CloseNormal("unexpected")
	}
	if err == nil {
		t.Fatal("expected cross-origin WS upgrade to be rejected")
	}
	if dialResp != nil && dialResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin WS upgrade, got %d", dialResp.StatusCode)
	}
}
