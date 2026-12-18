package server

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
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

type stubMachineWSAuth struct {
	tokens map[string]gateway.RemoteDeviceIdentity
}

func (a *stubMachineWSAuth) AuthenticateDevice(_ context.Context, token string) (gateway.RemoteDeviceIdentity, bool) {
	id, ok := a.tokens[token]
	return id, ok
}

func (a *stubMachineWSAuth) VerifyMediaSignature(_ string, _ int64, _ string) bool {
	return false
}

func TestMachineWSHandlerAuthAndHandshake(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	tasks := kitcore.NewTaskGroup(ctx)
	defer func() { _ = tasks.Shutdown(2 * time.Second) }()

	bridge, err := runtimebridge.OpenBridge(ctx, runtimebridge.Options{
		Home:          home,
		Tasks:         tasks,
		ServerVersion: "0.2.0-test",
		FakeMode:      true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	auth := &stubMachineWSAuth{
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

	srv := httptest.NewServer(machineWSHandler(bridge.Machines, tasks, auth))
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
	tasks := kitcore.NewTaskGroup(ctx)
	defer func() { _ = tasks.Shutdown(2 * time.Second) }()

	bridge, err := runtimebridge.OpenBridge(ctx, runtimebridge.Options{
		Home:          t.TempDir(),
		Tasks:         tasks,
		ServerVersion: "0.2.0-test",
		FakeMode:      true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	auth := &stubMachineWSAuth{
		tokens: map[string]gateway.RemoteDeviceIdentity{
			"vv_dev_machine": {
				DeviceID: "dev-linux",
				Scope:    string(gateway.RemoteScopeMachine),
				Name:     "Linux Runner",
			},
		},
	}

	srv := httptest.NewServer(machineWSHandler(bridge.Machines, tasks, auth))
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
		t.Fatal("expected cross-origin WS dial to be rejected")
	}
	if err == nil {
		t.Fatal("expected error on cross-origin WS dial")
	}
	if dialResp != nil && dialResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin WS dial, got %d", dialResp.StatusCode)
	}
}
