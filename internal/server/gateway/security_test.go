package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

func TestMCPAuthBypassBlocked(t *testing.T) {
	srv := &mockServer{}
	ports := GatewayPorts{
		MCP: &mockMCPDoor{},
	}
	ln, err := Serve(srv, ports, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	defer func() { _ = ln.Shutdown(context.Background()) }()

	client := &http.Client{}
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`

	cases := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{name: "missing authorization", authHeader: "", wantStatus: http.StatusUnauthorized},
		{name: "unrecognized bearer token", authHeader: "Bearer x", wantStatus: http.StatusUnauthorized},
		{name: "wrong local token", authHeader: "Bearer vv_loc_wrongtoken", wantStatus: http.StatusUnauthorized},
		{name: "device token forbidden", authHeader: "Bearer vv_dev_some_device", wantStatus: http.StatusForbidden},
		{name: "valid local token", authHeader: "Bearer " + ln.LocalToken(), wantStatus: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, ln.URL()+"/mcp", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("POST /mcp: %v", err)
			}
			_, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("got status %d, want %d", resp.StatusCode, tc.wantStatus)
			}
		})
	}
}

func TestRepoMountRestrictedToCallerUser(t *testing.T) {
	if err := AuthorizeAPI(
		RemoteDeviceContext("dev-1", string(RemoteScopeClient)),
		GatewayAction{Kind: ActionInvokeEndpoint, Op: "repo.mount", Can: protocol.OpRepoMount.Spec().Can},
	); err == nil || err.BizCode != protocol.BizCodeForbidden {
		t.Fatalf("expected BizCodeForbidden for CallerRemote on repo.mount, got %v", err)
	}
	if err := AuthorizeAPI(
		LocalOwnerContext(),
		GatewayAction{Kind: ActionInvokeEndpoint, Op: "repo.mount", Can: protocol.OpRepoMount.Spec().Can},
	); err != nil {
		t.Fatalf("expected LocalOwnerContext to be allowed on repo.mount, got %v", err)
	}
}

func TestLoopbackHostHeaderDNSRebindingBlocked(t *testing.T) {
	cases := []struct {
		host   string
		origin string
		want   bool
	}{
		{host: "127.0.0.1:7433", want: true},
		{host: "localhost:7433", want: true},
		{host: "[::1]:7433", want: true},
		{host: "localhost:7433", origin: "http://127.0.0.1:3000", want: true},
		{host: "evil.com:7433", want: false},
		{host: "127.0.0.1.nip.io:7433", want: false},
		{host: "192.168.1.5:7433", want: false},
		{host: "", want: false},
		{host: "127.0.0.1:7433", origin: "http://evil.com", want: false},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:7433/api/v1/health", nil)
		req.Host = tc.host
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if got := isLoopbackOriginAllowed(req); got != tc.want {
			t.Fatalf("isLoopbackOriginAllowed(host=%q, origin=%q) = %v, want %v", tc.host, tc.origin, got, tc.want)
		}
	}

	// End-to-end check against real loopback listener: spoofed Host header must be rejected with 403.
	ln, err := Serve(&mockServer{}, GatewayPorts{}, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	defer func() { _ = ln.Shutdown(context.Background()) }()

	req, err := http.NewRequest(http.MethodGet, ln.URL()+"/api/v1/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.com:7433"
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/health with spoofed Host: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host header, got %d", resp.StatusCode)
	}
}

func TestRemotePairAuthBeforeBurnAndPerIPRateLimit(t *testing.T) {
	ctx := context.Background()
	clock := core.NewManualClock(1_700_000_000_000)
	store := NewMemoryRemoteStore()
	srv := &mockServer{}
	rm := NewRemoteManager(clock, store, srv, GatewayPorts{}, "0.2.0-test")
	defer func() { _, _ = rm.Disable(ctx, LocalOwnerContext()) }()

	bind := "127.0.0.1"
	port := uint16(0)
	if _, err := rm.Enable(ctx, LocalOwnerContext(), protocol.RemoteEnableRequest{
		BindAddr: &bind,
		Port:     &port,
	}); err != nil {
		t.Fatalf("Enable failed: %v", err)
	}

	// 1. Unauthorized caller attempting to redeem a valid code must NOT burn the code.
	pc, err := rm.CreatePairCode(ctx, LocalOwnerContext())
	if err != nil {
		t.Fatalf("CreatePairCode: %v", err)
	}
	if _, err := rm.ExchangePairCode(
		WithRemoteIP(ctx, "100.64.0.5"),
		LocalAnonymousContext(),
		protocol.RemotePairExchangeRequest{Code: pc.Code, DeviceName: "Sneaky", Platform: "ios"},
	); err == nil || err.BizCode != protocol.BizCodeForbidden {
		t.Fatalf("expected BizCodeForbidden for unauthorized caller, got %v", err)
	}
	// Legitimate remote pairing caller can still redeem the same code.
	ex, err := rm.ExchangePairCode(
		WithRemoteIP(ctx, "100.64.0.5"),
		RemotePairingContext(),
		protocol.RemotePairExchangeRequest{Code: pc.Code, DeviceName: "iPhone", Platform: "ios"},
	)
	if err != nil || ex.Token == "" {
		t.Fatalf("expected valid code to survive unauthorized attempt, got ex=%+v err=%v", ex, err)
	}

	// 2. Per-IP rate limiting: 10 failed attempts from attacker IP must not block victim IP.
	pc2, err := rm.CreatePairCode(ctx, LocalOwnerContext())
	if err != nil {
		t.Fatalf("CreatePairCode 2: %v", err)
	}
	attackerCtx := WithRemoteIP(ctx, "100.64.0.10")
	for i := range maxFailedPairAttempts {
		if _, err := rm.ExchangePairCode(attackerCtx, RemotePairingContext(), protocol.RemotePairExchangeRequest{
			Code: "ZZZZZZ", DeviceName: "Attacker", Platform: "ios",
		}); err == nil {
			t.Fatalf("attempt %d unexpectedly succeeded", i)
		}
	}
	// Attacker IP is now rate-limited even with the real code.
	if _, err := rm.ExchangePairCode(attackerCtx, RemotePairingContext(), protocol.RemotePairExchangeRequest{
		Code: pc2.Code, DeviceName: "Attacker", Platform: "ios",
	}); err == nil || err.BizCode != protocol.BizCodeRefused {
		t.Fatalf("expected rate-limit BizCodeRefused for attacker IP, got %v", err)
	}
	// Different IP can still redeem pc2!
	victimCtx := WithRemoteIP(ctx, "100.64.0.20")
	ex2, err := rm.ExchangePairCode(victimCtx, RemotePairingContext(), protocol.RemotePairExchangeRequest{
		Code: pc2.Code, DeviceName: "LegitPhone", Platform: "ios",
	})
	if err != nil || ex2.Token == "" {
		t.Fatalf("expected different IP to pair despite attacker IP lockout, got ex=%+v err=%v", ex2, err)
	}
}

func TestRemoteEnableDisableSerialized(t *testing.T) {
	ctx := context.Background()
	clock := core.NewManualClock(1_700_000_000_000)
	store := NewMemoryRemoteStore()
	srv := &mockServer{}
	rm := NewRemoteManager(clock, store, srv, GatewayPorts{}, "0.2.0-test")
	defer func() { _, _ = rm.Disable(ctx, LocalOwnerContext()) }()

	bind := "127.0.0.1"
	port := uint16(0)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if n%2 == 0 {
				_, _ = rm.Enable(ctx, LocalOwnerContext(), protocol.RemoteEnableRequest{
					BindAddr: &bind,
					Port:     &port,
				})
			} else {
				_, _ = rm.Disable(ctx, LocalOwnerContext())
			}
		}(i)
	}
	wg.Wait()

	// Final clean Disable must succeed and leave listener nil.
	st, err := rm.Disable(ctx, LocalOwnerContext())
	if err != nil {
		t.Fatalf("final Disable: %v", err)
	}
	if st.Enabled || st.Listening {
		raw, _ := json.Marshal(st)
		t.Fatalf("expected disabled status after concurrent lifecycle ops, got %s", string(raw))
	}
}

func TestGatewaySchemaEndpoint(t *testing.T) {
	ln, err := Serve(&mockServer{}, GatewayPorts{}, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	defer func() { _ = ln.Shutdown(context.Background()) }()

	client := &http.Client{}
	for _, format := range []string{"", "openapi", "jsonschema", "mcp"} {
		u := ln.URL() + "/api/v1/schema"
		if format != "" {
			u += "?format=" + format
		}
		resp, err := client.Get(u)
		if err != nil {
			t.Fatalf("GET %s: %v", u, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: got status %d, want 200 (%s)", u, resp.StatusCode, string(body))
		}
		if !json.Valid(body) {
			t.Fatalf("GET %s: invalid JSON body", u)
		}
	}

	// Unsupported format returns 400.
	resp, err := client.Get(ln.URL() + "/api/v1/schema?format=xml")
	if err != nil {
		t.Fatalf("GET invalid format: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported schema format, got %d", resp.StatusCode)
	}
}

func TestMcpServerAdminOnlyRBACAndRemovedEventsAlias(t *testing.T) {
	member := TeamUserContext(UserTokenIdentity{UserID: "u-mem", Handle: "mem", Role: protocol.UserRoleMember})
	admin := TeamUserContext(UserTokenIdentity{UserID: "u-adm", Handle: "adm", Role: protocol.UserRoleAdmin})

	for _, spec := range []protocol.Endpoint{
		protocol.OpRuntimeMcpServerSave.Spec(),
		protocol.OpRuntimeMcpServerToggle.Spec(),
		protocol.OpRuntimeMcpServerRemove.Spec(),
	} {
		if err := AuthorizeAPI(member, GatewayAction{Kind: ActionInvokeEndpoint, Op: spec.Op, Can: spec.Can}); err == nil || err.BizCode != protocol.BizCodeForbidden {
			t.Fatalf("expected BizCodeForbidden for team member on %s, got %v", spec.Op, err)
		}
		if err := AuthorizeAPI(admin, GatewayAction{Kind: ActionInvokeEndpoint, Op: spec.Op, Can: spec.Can}); err != nil {
			t.Fatalf("expected team admin allowed on %s, got %v", spec.Op, err)
		}
	}

	srv := newMockServer(nil)
	ln, err := Serve(srv, GatewayPorts{}, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	defer func() { _ = ln.Shutdown(context.Background()) }()

	// Duplicate /api/v1/events alias removed -> rejected as non-GET route (405) under /api/v1/*.
	req, _ := http.NewRequest(http.MethodGet, ln.URL()+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/events: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for removed /api/v1/events alias, got %d", resp.StatusCode)
	}

	// LocalOnly native endpoint blocked over HTTP -> 404.
	postReq, _ := http.NewRequest(http.MethodPost, ln.URL()+"/api/v1/attachment/file", strings.NewReader(`{"id":"a1"}`))
	postReq.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	postResp, err := (&http.Client{}).Do(postReq)
	if err != nil {
		t.Fatalf("POST /api/v1/attachment/file: %v", err)
	}
	_, _ = io.ReadAll(postResp.Body)
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for LocalOnly op over HTTP, got %d", postResp.StatusCode)
	}
}

func TestWave1_AdminOnlyAndTeamScopeHardening(t *testing.T) {
	member := TeamUserContext(UserTokenIdentity{
		TokenID: "tok-m", UserID: "u-m", Handle: "member", DisplayName: "Member",
		Role: protocol.UserRoleMember, Scope: protocol.ScopeRemoteClient,
	})
	for _, spec := range []protocol.Endpoint{
		protocol.OpMachineExec.Spec(),
		protocol.OpAgentCreate.Spec(),
		protocol.OpAgentUpdate.Spec(),
		protocol.OpAgentDelete.Spec(),
		protocol.OpAgentTemplateInstall.Spec(),
		protocol.OpRuntimeInstall.Spec(),
		protocol.OpRuntimeUpgrade.Spec(),
		protocol.OpVoiceCallStart.Spec(),
		protocol.OpConnectorLogin.Spec(),
		protocol.OpConnectorChannelSet.Spec(),
	} {
		if err := AuthorizeAPI(member, GatewayAction{Kind: ActionInvokeEndpoint, Op: spec.Op, Can: spec.Can}); err == nil || err.BizCode != protocol.BizCodeForbidden {
			t.Fatalf("expected team member forbidden on %s, got %v", spec.Op, err)
		}
	}

	// Machine-scoped team PAT may only access remote.whoami / server.health.get.
	machinePAT := TeamUserContext(UserTokenIdentity{
		TokenID: "tok-pat", UserID: "u-a", Handle: "admin", DisplayName: "Admin",
		Role: protocol.UserRoleOwner, Scope: protocol.ScopeRemoteMachine,
	})
	if err := AuthorizeAPI(machinePAT, GatewayAction{Kind: ActionInvokeEndpoint, Op: protocol.OpIssueList.Op(), Can: protocol.OpIssueList.Spec().Can}); err == nil || err.BizCode != protocol.BizCodeForbidden {
		t.Fatalf("expected machine-scoped PAT forbidden on issue.list, got %v", err)
	}
	if err := AuthorizeAPI(machinePAT, GatewayAction{Kind: ActionInvokeEndpoint, Op: protocol.OpRemoteWhoami.Op(), Can: protocol.OpRemoteWhoami.Spec().Can}); err != nil {
		t.Fatalf("expected machine-scoped PAT allowed on remote.whoami, got %v", err)
	}

	// Unauthenticated principals must return empty UserID().
	if uid := PublicAuthContext().UserID(); uid != "" {
		t.Fatalf("PublicAuthContext().UserID() = %q, want empty", uid)
	}
	if uid := LocalAnonymousContext().UserID(); uid != "" {
		t.Fatalf("LocalAnonymousContext().UserID() = %q, want empty", uid)
	}
}
