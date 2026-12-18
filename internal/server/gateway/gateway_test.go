package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

// ── Test doubles ─────────────────────────────────────────────────────────────

type mockServer struct {
	feed      *feed.StateFeed
	meta      *GatewayMeta
	remoteMgr *RemoteManager

	mu       sync.Mutex
	subChans map[string]chan LiveEvent
	lastCall struct {
		caller  CallerContext
		op      string
		payload json.RawMessage
	}
}

func newMockServer(meta *GatewayMeta) *mockServer {
	return &mockServer{
		feed:     feed.NewStateFeed(),
		meta:     meta,
		subChans: make(map[string]chan LiveEvent),
	}
}

func (m *mockServer) Feed() *feed.StateFeed { return m.feed }

func (m *mockServer) Server() *Server {
	return &Server{
		Call:      m.Call,
		Feed:      m.Feed,
		Subscribe: m.Subscribe,
	}
}

func (m *mockServer) Call(ctx context.Context, caller CallerContext, op string, payload json.RawMessage) protocol.Envelope {
	m.mu.Lock()
	m.lastCall.caller = caller
	m.lastCall.op = op
	m.lastCall.payload = slices.Clone(payload)
	rm := m.remoteMgr
	m.mu.Unlock()

	return RunRPC(
		ctx,
		m.meta,
		caller,
		op,
		payload,
		func(ctx context.Context, caller CallerContext, id protocol.EndpointId, norm json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			switch id {
			case protocol.EndpointServerHealthGet:
				return EncodeResult(protocol.Health{Ok: true, Version: "0.9.0-test"})
			case protocol.EndpointIssueList:
				return EncodeResult([]protocol.Issue{})
			case protocol.EndpointIssueDelete:
				var req struct {
					ID string `json:"id"`
				}
				if _, err := DecodeInput[struct {
					ID string `json:"id"`
				}](norm); err != nil {
					return nil, err
				}
				_ = req
				return nil, nil
			case protocol.EndpointDebugSnapshot:
				return EncodeResult(debugproto.DebugSnapshot{})
			case protocol.EndpointRemotePairExchange:
				if rm == nil {
					return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "no remote manager")
				}
				req, err := DecodeInput[protocol.RemotePairExchangeRequest](norm)
				if err != nil {
					return nil, err
				}
				res, apiErr := rm.ExchangePairCode(ctx, caller, req)
				if apiErr != nil {
					return nil, apiErr
				}
				return EncodeResult(res)
			case protocol.EndpointRemoteWhoami:
				if rm == nil {
					return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "no remote manager")
				}
				res, apiErr := rm.Whoami(ctx, caller)
				if apiErr != nil {
					return nil, apiErr
				}
				return EncodeResult(res)
			case protocol.EndpointSettingGet:
				return nil, protocol.NewApiError(protocol.BizCodeInternalError, "sqlite secret path /Users/leak/db")
			default:
				return EncodeResult(struct{ OK bool }{OK: true})
			}
		},
		func(_ context.Context, _ CallerContext, id protocol.NativeEndpointId, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return EncodeResult(struct {
				Op string `json:"op"`
			}{Op: id.Op()})
		},
	)
}

func (m *mockServer) Subscribe(_ context.Context, caller CallerContext, name string, _ json.RawMessage) (<-chan LiveEvent, func(), *protocol.ApiError) {
	spec, ok := protocol.SubscriptionByName(name)
	if !ok {
		return nil, nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown subscription "+name)
	}
	if denied := CheckSubscribe(caller, name, spec.Can); denied != nil {
		return nil, nil, denied.ApiErr()
	}
	ch := make(chan LiveEvent, 8)
	m.mu.Lock()
	m.subChans[name] = ch
	m.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			m.mu.Lock()
			if m.subChans[name] == ch {
				delete(m.subChans, name)
			}
			m.mu.Unlock()
		})
	}, nil
}

type bytesReadSeekCloser struct{ *bytes.Reader }

func (bytesReadSeekCloser) Close() error { return nil }

type mockMediaPort struct {
	attachments map[string][]byte
	covers      map[string][]byte
	htmlExports map[string]string
	inputs      map[string][]byte
	mu          sync.Mutex
}

func newMockMediaPort() *mockMediaPort {
	return &mockMediaPort{
		attachments: map[string][]byte{"att-1": []byte("0123456789abcdefghij")},
		covers:      map[string][]byte{"note-1": []byte("PNGDATA")},
		htmlExports: map[string]string{"note-1": "<html><body>Hello Note</body></html>"},
		inputs:      map[string][]byte{"in-1": []byte("media-bytes")},
	}
}

func (p *mockMediaPort) OpenAttachment(_ context.Context, id string) (*MediaFile, *protocol.ApiError) {
	p.mu.Lock()
	data, ok := p.attachments[id]
	p.mu.Unlock()
	if !ok {
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	cp := slices.Clone(data)
	return &MediaFile{
		ContentType: "application/octet-stream",
		Size:        int64(len(cp)),
		ModTime:     time.Unix(1_700_000_000, 0).UTC(),
		Open:        func() (io.ReadSeekCloser, error) { return bytesReadSeekCloser{bytes.NewReader(cp)}, nil },
	}, nil
}

func (p *mockMediaPort) OpenNoteCover(_ context.Context, id string) (*MediaFile, *protocol.ApiError) {
	p.mu.Lock()
	data, ok := p.covers[id]
	p.mu.Unlock()
	if !ok {
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "cover not found")
	}
	cp := slices.Clone(data)
	return &MediaFile{
		ContentType: "image/png",
		Size:        int64(len(cp)),
		ModTime:     time.Unix(1_700_000_000, 0).UTC(),
		Open:        func() (io.ReadSeekCloser, error) { return bytesReadSeekCloser{bytes.NewReader(cp)}, nil },
	}, nil
}

func (p *mockMediaPort) ExportNoteHTML(_ context.Context, id string) (string, *protocol.ApiError) {
	p.mu.Lock()
	s, ok := p.htmlExports[id]
	p.mu.Unlock()
	if !ok {
		return "", protocol.NewApiError(protocol.BizCodeNoteNotFound, "note not found")
	}
	return s, nil
}

func (p *mockMediaPort) OpenMediaInput(_ context.Context, id string) (*MediaFile, *protocol.ApiError) {
	p.mu.Lock()
	data, ok := p.inputs[id]
	p.mu.Unlock()
	if !ok {
		return nil, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	cp := slices.Clone(data)
	return &MediaFile{
		ContentType: "audio/wav",
		Size:        int64(len(cp)),
		ModTime:     time.Unix(1_700_000_000, 0).UTC(),
		Open:        func() (io.ReadSeekCloser, error) { return bytesReadSeekCloser{bytes.NewReader(cp)}, nil },
	}, nil
}

func (p *mockMediaPort) UploadMediaInput(_ context.Context, id string, contentType string, r io.Reader) (json.RawMessage, *protocol.ApiError) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	p.mu.Lock()
	p.inputs[id] = data
	p.mu.Unlock()
	return EncodeResult(struct {
		ID          string `json:"id"`
		Size        int    `json:"size"`
		ContentType string `json:"contentType"`
	}{ID: id, Size: len(data), ContentType: contentType})
}

func (p *mockMediaPort) asMediaPort() *MediaPort {
	return &MediaPort{
		OpenAttachment:   p.OpenAttachment,
		OpenNoteCover:    p.OpenNoteCover,
		ExportNoteHTML:   p.ExportNoteHTML,
		OpenMediaInput:   p.OpenMediaInput,
		UploadMediaInput: p.UploadMediaInput,
	}
}

type mockMCPDoor struct {
	mu          sync.Mutex
	lastHeaders map[string]string
	lastBearer  string
	lastBody    string
}

func (d *mockMCPDoor) HandleHTTP(_ context.Context, headers map[string]string, bearerToken string, body string) McpReply {
	d.mu.Lock()
	d.lastHeaders = headers
	d.lastBearer = bearerToken
	d.lastBody = body
	d.mu.Unlock()
	return McpReply{
		Status:          http.StatusOK,
		ProtocolVersion: "2025-03-26",
		CacheControl:    "no-store",
		Body:            `{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`,
	}
}

type recordingObserver struct {
	mu     sync.Mutex
	events []string
}

func (o *recordingObserver) OnCallStart(_ CallerContext, op string, _ json.RawMessage) {
	o.mu.Lock()
	o.events = append(o.events, "start:"+op)
	o.mu.Unlock()
}

func (o *recordingObserver) OnCallEnd(_ CallerContext, op string, bizCode uint32, _ uint64) {
	o.mu.Lock()
	o.events = append(o.events, "end:"+op+":"+protocol.BizCode(bizCode).Name())
	o.mu.Unlock()
}

type fixedFaultGate struct {
	delayMS int64
}

func (g fixedFaultGate) DelayMS(string) int64 { return g.delayMS }

// ── 1. RBAC Policy Matrix Tests ──────────────────────────────────────────────

func TestRBACPolicyMatrix(t *testing.T) {
	type namedPrincipal struct {
		name string
		ctx  CallerContext
	}
	principals := []namedPrincipal{
		{"local_owner", LocalOwnerContext()},
		{"local_anon", LocalAnonymousContext()},
		{"remote_pairing", RemotePairingContext()},
		{"remote_client", RemoteDeviceContext("dev-1", protocol.ScopeRemoteClient)},
		{"remote_client_empty_id", RemoteDeviceContext("", protocol.ScopeRemoteClient)},
		{"remote_machine", RemoteDeviceContext("mach-1", protocol.ScopeRemoteMachine)},
		{"remote_unknown_scope", RemoteDeviceContext("bad-1", "remote:admin")},
		{"connector_local", CallerContext{Caller: protocol.CallerUser, Principal: CallerPrincipal{Kind: PrincipalConnector, App: "slack"}}},
	}

	clientScope := RemoteScopeClient
	machineScope := RemoteScopeMachine

	actionCases := []struct {
		name    string
		action  GatewayAction
		allowed []string
	}{
		{
			"client_scope",
			GatewayAction{Kind: ActionClientScope},
			[]string{"local_owner", "remote_client", "remote_client_empty_id", "connector_local"},
		},
		{
			"machine_scope",
			GatewayAction{Kind: ActionMachineScope},
			[]string{"remote_machine"},
		},
		{
			"manage_remote",
			GatewayAction{Kind: ActionManageRemote},
			[]string{"local_owner"},
		},
		{
			"rotate_device_token",
			GatewayAction{Kind: ActionRotateDeviceToken},
			[]string{"remote_client", "remote_client_empty_id", "remote_machine", "remote_unknown_scope"},
		},
		{
			"sign_media",
			GatewayAction{Kind: ActionSignMedia},
			[]string{"local_owner", "remote_client"},
		},
		{
			"pair_device_unbound",
			GatewayAction{Kind: ActionPairDevice, Requested: &clientScope},
			[]string{"local_owner", "remote_pairing"},
		},
		{
			"pair_device_bound_match",
			GatewayAction{Kind: ActionPairDevice, Bound: &machineScope, Requested: &machineScope},
			[]string{"local_owner", "remote_pairing"},
		},
		{
			"pair_device_bound_mismatch",
			GatewayAction{Kind: ActionPairDevice, Bound: &clientScope, Requested: &machineScope},
			nil,
		},
	}

	for _, tc := range actionCases {
		for _, p := range principals {
			err := AuthorizeAPI(p.ctx, tc.action)
			wantAllow := slices.Contains(tc.allowed, p.name)
			if wantAllow && err != nil {
				t.Errorf("action=%s principal=%s: expected allow, got %v", tc.name, p.name, err)
			}
			if !wantAllow {
				if err == nil {
					t.Errorf("action=%s principal=%s: expected deny, got allow", tc.name, p.name)
				} else if err.BizCode != protocol.BizCodeForbidden {
					t.Errorf("action=%s principal=%s: expected BizCodeForbidden, got %v", tc.name, p.name, err.BizCode)
				}
			}
		}
	}

	// Endpoint & subscription matrix
	issueList := protocol.EndpointIssueList.Spec()
	settingUpdate := protocol.EndpointSettingUpdate.Spec()
	whoami := protocol.EndpointRemoteWhoami.Spec()
	health := protocol.EndpointServerHealthGet.Spec()
	pairExchange := protocol.EndpointRemotePairExchange.Spec()
	subReports := protocol.SubscriptionChannelReports.Spec()

	epCases := []struct {
		name    string
		action  GatewayAction
		allowed []string
	}{
		{"issue.list", GatewayAction{Kind: ActionInvokeEndpoint, Op: issueList.Op, Can: issueList.Can}, []string{"local_owner", "remote_client", "remote_client_empty_id", "connector_local"}},
		{"setting.update", GatewayAction{Kind: ActionInvokeEndpoint, Op: settingUpdate.Op, Can: settingUpdate.Can}, []string{"local_owner", "connector_local"}},
		{"remote.whoami", GatewayAction{Kind: ActionInvokeEndpoint, Op: whoami.Op, Can: whoami.Can}, []string{"local_owner", "remote_client", "remote_client_empty_id", "remote_machine", "connector_local"}},
		{"server.health.get", GatewayAction{Kind: ActionInvokeEndpoint, Op: health.Op, Can: health.Can}, []string{"local_owner", "local_anon", "remote_client", "remote_client_empty_id", "remote_machine", "connector_local"}},
		{"remote.pair.exchange", GatewayAction{Kind: ActionInvokeEndpoint, Op: pairExchange.Op, Can: pairExchange.Can}, []string{"local_owner", "remote_pairing", "remote_client", "remote_client_empty_id", "connector_local"}},
		{"sub.channel.reports", GatewayAction{Kind: ActionSubscribe, Name: subReports.Name, Can: subReports.Can}, []string{"local_owner", "remote_client", "remote_client_empty_id", "connector_local"}},
	}

	for _, tc := range epCases {
		for _, p := range principals {
			wantAllow := slices.Contains(tc.allowed, p.name)
			var env *protocol.Envelope
			if tc.action.Kind == ActionSubscribe {
				env = CheckSubscribe(p.ctx, tc.action.Name, tc.action.Can)
			} else {
				env = CheckCan(p.ctx, tc.action.Op, tc.action.Can)
			}
			if wantAllow && env != nil {
				t.Errorf("ep=%s principal=%s: expected allow, got %+v", tc.name, p.name, env)
			}
			if !wantAllow && (env == nil || env.BizCode != protocol.BizCodeForbidden.Code()) {
				t.Errorf("ep=%s principal=%s: expected forbidden envelope, got %+v", tc.name, p.name, env)
			}
		}
	}

	// Fail-closed: Remote caller with non-remote principal must be denied
	for _, bad := range []CallerPrincipal{
		{Kind: PrincipalLocalOwner},
		{Kind: PrincipalLocalAnonymous},
		{Kind: PrincipalConnector, App: "slack"},
	} {
		ctx := CallerContext{Caller: protocol.CallerRemote, Principal: bad}
		if CheckCan(ctx, issueList.Op, issueList.Can) == nil {
			t.Errorf("expected fail-closed deny for remote caller with principal %+v", bad)
		}
		if AuthorizeAPI(ctx, GatewayAction{Kind: ActionClientScope}) == nil {
			t.Errorf("expected ClientScope deny for remote caller with principal %+v", bad)
		}
	}

	// RemoteScope parsing & platform mapping
	if s, ok := ParseRemoteScope(protocol.ScopeRemoteClient); !ok || s != RemoteScopeClient {
		t.Fatalf("unexpected ParseRemoteScope client: %q %v", s, ok)
	}
	if s, ok := ParseRemoteScope(protocol.ScopeRemoteMachine); !ok || s != RemoteScopeMachine {
		t.Fatalf("unexpected ParseRemoteScope machine: %q %v", s, ok)
	}
	if _, ok := ParseRemoteScope("remote:admin"); ok {
		t.Fatalf("expected invalid scope to fail ParseRemoteScope")
	}
	if RemoteScopeForPlatform(protocol.RemotePlatformMachine) != RemoteScopeMachine ||
		RemoteScopeForPlatform(protocol.RemotePlatformSandbox) != RemoteScopeMachine ||
		RemoteScopeForPlatform(protocol.RemotePlatformIos) != RemoteScopeClient ||
		RemoteScopeForPlatform(protocol.RemotePlatformCli) != RemoteScopeClient {
		t.Fatalf("unexpected RemoteScopeForPlatform mapping")
	}
}

// ── 2. RunRPC Kernel Tests ───────────────────────────────────────────────────

func TestRunRPCKernel(t *testing.T) {
	obs := &recordingObserver{}
	meta := &GatewayMeta{
		FaultGate: fixedFaultGate{delayMS: 15},
		Observer:  obs,
	}
	srv := newMockServer(meta)

	// 1. Standard op with FaultGate delay + Observer + generated TraceID
	start := time.Now()
	env := srv.Call(context.Background(), LocalOwnerContext(), "server.health.get", nil)
	elapsed := time.Since(start)
	if env.BizCode != 0 {
		t.Fatalf("expected BizCode 0, got %+v", env)
	}
	if elapsed < 10*time.Millisecond {
		t.Fatalf("expected FaultGate delay >= 10ms, got %v", elapsed)
	}
	if env.TraceId == nil || !protocol.IsValidTraceID(*env.TraceId) {
		t.Fatalf("expected valid ULID traceId, got %v", env.TraceId)
	}

	// 2. Debug op bypasses FaultGate & Observer
	dbgStart := time.Now()
	dbgEnv := srv.Call(context.Background(), LocalOwnerContext(), "debug.snapshot", nil)
	if dbgEnv.BizCode != 0 {
		t.Fatalf("expected debug.snapshot ok, got %+v", dbgEnv)
	}
	if time.Since(dbgStart) > 10*time.Millisecond {
		t.Fatalf("debug op should bypass FaultGate delay")
	}

	// 3. Unknown op short-circuits with BizCodeRouteNotFound and is observed
	unk := srv.Call(context.Background(), LocalOwnerContext(), "does.not.exist", nil)
	if unk.BizCode != protocol.BizCodeRouteNotFound.Code() {
		t.Fatalf("expected RouteNotFound, got %d", unk.BizCode)
	}

	// 4. Native endpoint dispatch via RunRPC
	nat := srv.Call(context.Background(), LocalOwnerContext(), "attachment.file", json.RawMessage(`{"id":"a1"}`))
	if nat.BizCode != 0 {
		t.Fatalf("expected native endpoint ok via RunRPC, got %+v", nat)
	}

	// 5. Explicit trace ID echoed & bound to context
	caller := LocalOwnerContext()
	customTID := protocol.NewTraceID()
	caller.TraceID = customTID
	var ctxTraceID string
	customEnv := RunRPC(
		context.Background(),
		nil,
		caller,
		"server.health.get",
		nil,
		func(ctx context.Context, _ CallerContext, _ protocol.EndpointId, norm json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			ctxTraceID = core.TraceIDFromContext(ctx)
			if string(norm) != "null" {
				t.Errorf("expected void input normalized to null, got %s", string(norm))
			}
			return EncodeResult(protocol.Health{Ok: true, Version: "1.0"})
		},
		nil,
	)
	if customEnv.TraceId == nil || *customEnv.TraceId != customTID || ctxTraceID != customTID {
		t.Fatalf("trace ID mismatch: env=%v ctx=%s want=%s", customEnv.TraceId, ctxTraceID, customTID)
	}

	// Verify observer saw non-debug ops and skipped debug.snapshot
	obs.mu.Lock()
	gotEvents := slices.Clone(obs.events)
	obs.mu.Unlock()
	for _, ev := range gotEvents {
		if strings.Contains(ev, "debug.snapshot") {
			t.Fatalf("observer must skip debug.* ops, got %v", gotEvents)
		}
	}
	if !slices.Contains(gotEvents, "start:server.health.get") || !slices.Contains(gotEvents, "end:does.not.exist:RouteNotFound") {
		t.Fatalf("unexpected observer events: %v", gotEvents)
	}

	// NormalizePayload & FinishOutcome unit checks
	inputSpec := protocol.EndpointIssueList.Spec()
	if string(NormalizePayload(inputSpec, nil)) != "{}" {
		t.Fatalf("expected empty input normalized to {}, got %s", NormalizePayload(inputSpec, nil))
	}
	if string(NormalizePayload(inputSpec, json.RawMessage("null"))) != "{}" {
		t.Fatalf("expected null input normalized to {}, got %s", NormalizePayload(inputSpec, json.RawMessage("null")))
	}
	voidSpec := protocol.EndpointIssueDelete.Spec()
	if fin := FinishOutcome(voidSpec, json.RawMessage(`{"ignored":1}`), nil); fin.BizCode != 0 || len(fin.Data) != 0 {
		t.Fatalf("expected void FinishOutcome with empty Data, got %+v", fin)
	}
}

// ── 3. InProcBridge Zero-Copy & InvokeTyped Tests ────────────────────────────

func TestInProcBridgeZeroCopyAndInvokeTyped(t *testing.T) {
	srv := newMockServer(nil)
	bridge := NewInProcBridge(srv.Server())

	ch, unsub, ok := bridge.SubscribeSlice(protocol.SliceKindBoard)
	if !ok {
		t.Fatalf("expected SubscribeSlice to succeed")
	}
	defer unsub()

	published := srv.Feed().PublishBoard(protocol.BoardSlice{
		Issues: []protocol.Issue{{Id: "iss-42", Title: "Ship Go gateway"}},
	})

	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("expected board wake notification")
	}

	gotBoard := bridge.Board()
	if gotBoard != published {
		t.Fatalf("expected zero-copy identical snapshot pointer from InProcBridge.Board()")
	}
	if len(gotBoard.Data.Issues) != 1 || gotBoard.Data.Issues[0].Id != "iss-42" {
		t.Fatalf("unexpected board data: %+v", gotBoard.Data)
	}
	if bridge.Sessions() == nil || bridge.Collab() == nil || bridge.Inbox() == nil || bridge.Ops() == nil || bridge.Farm() == nil {
		t.Fatalf("expected all 6 slice accessors to return non-nil snapshots")
	}

	// InvokeTyped success
	health, apiErr := InvokeTyped[struct{}, protocol.Health](context.Background(), bridge, "server.health.get", struct{}{})
	if apiErr != nil {
		t.Fatalf("InvokeTyped health failed: %v", apiErr)
	}
	if !health.Ok || health.Version != "0.9.0-test" {
		t.Fatalf("unexpected health response: %+v", health)
	}

	// InvokeTyped error propagation
	_, apiErr = InvokeTyped[struct{}, protocol.Health](context.Background(), bridge, "no.such.op", struct{}{})
	if apiErr == nil || apiErr.BizCode != protocol.BizCodeRouteNotFound {
		t.Fatalf("expected RouteNotFound from InvokeTyped, got %v", apiErr)
	}

	// Subscribe through InProcBridge
	subCh, subUnsub, subErr := bridge.Subscribe(context.Background(), "channel.reports", json.RawMessage(`{}`))
	if subErr != nil {
		t.Fatalf("bridge Subscribe failed: %v", subErr)
	}
	defer subUnsub()
	srv.mu.Lock()
	srv.subChans["channel.reports"] <- LiveEvent{ID: "ev-1", Event: "report", Data: json.RawMessage(`{"ok":true}`)}
	srv.mu.Unlock()
	select {
	case ev := <-subCh:
		if ev.ID != "ev-1" || ev.Event != "report" {
			t.Fatalf("unexpected live event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for bridge subscription event")
	}
}

// ── 4. Loopback HTTP, SSE, Range Media & MCP Tests ───────────────────────────

func TestLoopbackHTTPAndSSEAndRangeAndMCP(t *testing.T) {
	srv := newMockServer(nil)
	media := newMockMediaPort()
	mcp := &mockMCPDoor{}
	ports := GatewayPorts{MCP: mcp, Media: media.asMediaPort()}

	// Non-loopback address rejected by Serve
	if _, err := Serve(srv.Server(), ports, "0.0.0.0:0"); err == nil {
		t.Fatalf("expected Serve to reject 0.0.0.0")
	}

	ln, err := Serve(srv.Server(), ports, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Serve failed: %v", err)
	}
	defer func() { _ = ln.Shutdown(context.Background()) }()

	if !strings.HasPrefix(ln.LocalToken(), LocalTokenPrefix) {
		t.Fatalf("expected LocalToken with prefix %q, got %q", LocalTokenPrefix, ln.LocalToken())
	}

	client := &http.Client{Timeout: 5 * time.Second}

	// 1. GET /api/v1/health allowed anonymously
	resp, err := client.Get(ln.URL() + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for GET health, got %d", resp.StatusCode)
	}
	var env protocol.Envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || env.BizCode != 0 {
		t.Fatalf("unexpected health envelope: %+v err=%v", env, err)
	}

	// 2. POST RPC without token rejected with 403
	req, _ := http.NewRequest(http.MethodPost, ln.URL()+"/api/v1/issue/list", strings.NewReader(`{}`))
	respNoAuth, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST without auth failed: %v", err)
	}
	respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", respNoAuth.StatusCode)
	}

	// 3. POST RPC with local token + X-Trace-Id propagation
	traceID := protocol.NewTraceID()
	reqAuth, _ := http.NewRequest(http.MethodPost, ln.URL()+"/api/v1/issue/list", strings.NewReader(`{}`))
	reqAuth.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	reqAuth.Header.Set("X-Trace-Id", traceID)
	respAuth, err := client.Do(reqAuth)
	if err != nil {
		t.Fatalf("POST issue/list failed: %v", err)
	}
	var listEnv protocol.Envelope
	_ = json.NewDecoder(respAuth.Body).Decode(&listEnv)
	respAuth.Body.Close()
	if respAuth.StatusCode != http.StatusOK || listEnv.BizCode != 0 {
		t.Fatalf("expected 200 ok for issue/list, got %d %+v", respAuth.StatusCode, listEnv)
	}
	if respAuth.Header.Get("X-Trace-Id") != traceID {
		t.Fatalf("expected echoed X-Trace-Id %q, got %q", traceID, respAuth.Header.Get("X-Trace-Id"))
	}

	// 4. Native endpoint refused over HTTP with 404 RouteNotFound
	reqNative, _ := http.NewRequest(http.MethodPost, ln.URL()+"/api/v1/attachment/file", strings.NewReader(`{"id":"a1"}`))
	reqNative.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	respNative, err := client.Do(reqNative)
	if err != nil {
		t.Fatalf("POST native failed: %v", err)
	}
	var nativeEnv protocol.Envelope
	_ = json.NewDecoder(respNative.Body).Decode(&nativeEnv)
	respNative.Body.Close()
	if respNative.StatusCode != http.StatusNotFound || nativeEnv.BizCode != protocol.BizCodeRouteNotFound.Code() {
		t.Fatalf("expected 404 RouteNotFound for native op, got %d %+v", respNative.StatusCode, nativeEnv)
	}

	// 5. 5xx error redaction on HTTP gateway
	req500, _ := http.NewRequest(http.MethodPost, ln.URL()+"/api/v1/setting/get", strings.NewReader(`{}`))
	req500.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	resp500, err := client.Do(req500)
	if err != nil {
		t.Fatalf("POST setting/get failed: %v", err)
	}
	var err500Env protocol.Envelope
	_ = json.NewDecoder(resp500.Body).Decode(&err500Env)
	resp500.Body.Close()
	if resp500.StatusCode != http.StatusInternalServerError || strings.Contains(err500Env.Message, "/Users/leak") {
		t.Fatalf("expected redacted 500 error, got %d %+v", resp500.StatusCode, err500Env)
	}

	// 6. GET /api/v1/slice/board?once=1
	srv.Feed().PublishBoard(protocol.BoardSlice{Issues: []protocol.Issue{{Id: "iss-1", Title: "One"}}})
	reqSliceOnce, _ := http.NewRequest(http.MethodGet, ln.URL()+"/api/v1/slice/board?once=1", nil)
	reqSliceOnce.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	respOnce, err := client.Do(reqSliceOnce)
	if err != nil {
		t.Fatalf("GET slice once failed: %v", err)
	}
	var snapBoard protocol.BoardSlice
	_ = json.NewDecoder(respOnce.Body).Decode(&snapBoard)
	respOnce.Body.Close()
	if respOnce.StatusCode != http.StatusOK || len(snapBoard.Issues) != 1 || snapBoard.Issues[0].Id != "iss-1" {
		t.Fatalf("unexpected slice once snapshot: %d %+v", respOnce.StatusCode, snapBoard)
	}

	// 7. GET /api/v1/slice/board SSE with Last-Event-ID resume
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer sseCancel()
	reqSSE, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ln.URL()+"/api/v1/slice/board", nil)
	reqSSE.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	reqSSE.Header.Set("Last-Event-ID", "1")
	respSSE, err := http.DefaultClient.Do(reqSSE)
	if err != nil {
		t.Fatalf("GET slice SSE failed: %v", err)
	}
	defer respSSE.Body.Close()
	if !strings.HasPrefix(respSSE.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", respSSE.Header.Get("Content-Type"))
	}

	// Publish seq 2 after subscribing with Last-Event-ID: 1 -> should receive only seq 2.
	tg := core.NewTaskGroup(context.Background())
	defer tg.Shutdown(time.Second)
	tg.Go("publish-board-2", func(_ context.Context) {
		time.Sleep(25 * time.Millisecond)
		srv.Feed().PublishBoard(protocol.BoardSlice{Issues: []protocol.Issue{{Id: "iss-2", Title: "Two"}}})
	})

	var received kitnet.SSEEvent
	err = kitnet.ReadSSEStream(sseCtx, respSSE.Body, func(ev kitnet.SSEEvent) (bool, error) {
		received = ev
		return true, nil
	})
	if err != nil {
		t.Fatalf("ReadSSEStream failed: %v", err)
	}
	if received.ID != "2" || !strings.Contains(received.Data, "iss-2") {
		t.Fatalf("expected resumed SSE event seq=2 with iss-2, got %+v", received)
	}

	// 8. HTTP Range streaming on GET /api/v1/attachment/att-1
	reqRange, _ := http.NewRequest(http.MethodGet, ln.URL()+"/api/v1/attachment/att-1", nil)
	reqRange.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	reqRange.Header.Set("Range", "bytes=2-5")
	respRange, err := client.Do(reqRange)
	if err != nil {
		t.Fatalf("GET attachment range failed: %v", err)
	}
	rangeBody, _ := io.ReadAll(respRange.Body)
	respRange.Body.Close()
	if respRange.StatusCode != http.StatusPartialContent || string(rangeBody) != "2345" {
		t.Fatalf("expected 206 with body '2345', got %d %q", respRange.StatusCode, string(rangeBody))
	}
	if respRange.Header.Get("Content-Range") != "bytes 2-5/20" {
		t.Fatalf("unexpected Content-Range: %q", respRange.Header.Get("Content-Range"))
	}

	// 9. Note cover, export.html, media input GET & PUT
	reqCover, _ := http.NewRequest(http.MethodGet, ln.URL()+"/api/v1/note/note-1/cover", nil)
	reqCover.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	respCover, err := client.Do(reqCover)
	if err != nil {
		t.Fatalf("GET cover failed: %v", err)
	}
	coverBody, _ := io.ReadAll(respCover.Body)
	respCover.Body.Close()
	if respCover.StatusCode != http.StatusOK || string(coverBody) != "PNGDATA" {
		t.Fatalf("unexpected cover response: %d %q", respCover.StatusCode, string(coverBody))
	}

	reqExport, _ := http.NewRequest(http.MethodGet, ln.URL()+"/api/v1/note/note-1/export.html", nil)
	reqExport.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	respExport, err := client.Do(reqExport)
	if err != nil {
		t.Fatalf("GET export.html failed: %v", err)
	}
	exportBody, _ := io.ReadAll(respExport.Body)
	respExport.Body.Close()
	if respExport.StatusCode != http.StatusOK || !strings.Contains(string(exportBody), "Hello Note") {
		t.Fatalf("unexpected export.html response: %d %q", respExport.StatusCode, string(exportBody))
	}

	reqPut, _ := http.NewRequest(http.MethodPut, ln.URL()+"/api/v1/media/input/in-2/content", strings.NewReader("uploaded-payload"))
	reqPut.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	reqPut.Header.Set("Content-Type", "application/octet-stream")
	respPut, err := client.Do(reqPut)
	if err != nil {
		t.Fatalf("PUT media input failed: %v", err)
	}
	respPut.Body.Close()
	if respPut.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on PUT media input, got %d", respPut.StatusCode)
	}
	reqGetInput, _ := http.NewRequest(http.MethodGet, ln.URL()+"/api/v1/media/input/in-2/content", nil)
	reqGetInput.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	respGetInput, err := client.Do(reqGetInput)
	if err != nil {
		t.Fatalf("GET media input failed: %v", err)
	}
	gotInput, _ := io.ReadAll(respGetInput.Body)
	respGetInput.Body.Close()
	if respGetInput.StatusCode != http.StatusOK || string(gotInput) != "uploaded-payload" {
		t.Fatalf("unexpected media input GET: %d %q", respGetInput.StatusCode, string(gotInput))
	}

	// 10. POST /mcp works on loopback and rejects vv_dev_ tokens
	reqMCP, _ := http.NewRequest(http.MethodPost, ln.URL()+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	reqMCP.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	respMCP, err := client.Do(reqMCP)
	if err != nil {
		t.Fatalf("POST /mcp failed: %v", err)
	}
	mcpBody, _ := io.ReadAll(respMCP.Body)
	respMCP.Body.Close()
	if respMCP.StatusCode != http.StatusOK || respMCP.Header.Get("MCP-Protocol-Version") != "2025-03-26" || !strings.Contains(string(mcpBody), `"ok":true`) {
		t.Fatalf("unexpected MCP response: %d %v %q", respMCP.StatusCode, respMCP.Header, string(mcpBody))
	}

	reqMCPDev, _ := http.NewRequest(http.MethodPost, ln.URL()+"/mcp", strings.NewReader(`{}`))
	reqMCPDev.Header.Set("Authorization", "Bearer vv_dev_forbidden")
	respMCPDev, err := client.Do(reqMCPDev)
	if err != nil {
		t.Fatalf("POST /mcp with dev token failed: %v", err)
	}
	respMCPDev.Body.Close()
	if respMCPDev.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for vv_dev_ token on /mcp, got %d", respMCPDev.StatusCode)
	}
}

// ── 5. RemoteManager, IP Guard, Pairing, Rotate/Revoke, Signed Media Tests ──

func TestIsAllowedRemoteIP(t *testing.T) {
	cases := []struct {
		ip       string
		allowLAN bool
		want     bool
	}{
		{"127.0.0.1", false, true},
		{"::1", false, true},
		{"100.64.0.1", false, true},
		{"100.127.255.254", false, true},
		{"100.63.255.255", false, false},
		{"100.128.0.1", false, false},
		{"192.168.1.50", false, false},
		{"192.168.1.50", true, true},
		{"10.0.0.5", false, false},
		{"10.0.0.5", true, true},
		{"172.16.0.1", true, true},
		{"fd7a:115c:a1e0::1", false, false},
		{"fd7a:115c:a1e0::1", true, true},
		{"0.0.0.0", true, false},
		{"8.8.8.8", true, false},
	}
	for _, tc := range cases {
		got := IsAllowedRemoteIP(net.ParseIP(tc.ip), tc.allowLAN)
		if got != tc.want {
			t.Errorf("IsAllowedRemoteIP(%s, allowLAN=%v) = %v, want %v", tc.ip, tc.allowLAN, got, tc.want)
		}
	}
}

func TestRemoteManagerLifecyclePairingAuthRotateRevokeAndSignedMedia(t *testing.T) {
	clock := core.NewManualClock(1_700_000_000_000)
	store := NewMemoryRemoteStore()
	srv := newMockServer(nil)
	media := newMockMediaPort()
	mcp := &mockMCPDoor{}
	rm := NewRemoteManager(clock, store, srv.Server(), GatewayPorts{MCP: mcp, Media: media.asMediaPort()}, "0.9.0-test")
	srv.remoteMgr = rm
	defer func() { _ = rm.Close(context.Background()) }()

	ctx := context.Background()
	owner := LocalOwnerContext()

	// 1. Default OFF
	st := rm.Status(ctx)
	if st.Enabled || st.Listening {
		t.Fatalf("expected RemoteManager default OFF, got %+v", st)
	}
	if _, err := rm.CreatePairCode(ctx, owner); err == nil || err.BizCode != protocol.BizCodeRefused {
		t.Fatalf("expected CreatePairCode refused while disabled, got %v", err)
	}

	// 2. Non-owner cannot enable
	if _, err := rm.Enable(ctx, RemoteDeviceContext("dev-1", protocol.ScopeRemoteClient), protocol.RemoteEnableRequest{}); err == nil || err.BizCode != protocol.BizCodeForbidden {
		t.Fatalf("expected non-owner Enable forbidden, got %v", err)
	}

	// 3. Disallowed public IP refused
	pubIP := "8.8.8.8"
	zeroPort := uint16(0)
	if _, err := rm.Enable(ctx, owner, protocol.RemoteEnableRequest{BindAddr: &pubIP, Port: &zeroPort}); err == nil || err.BizCode != protocol.BizCodeRefused {
		t.Fatalf("expected public IP refused, got %v", err)
	}

	// 4. Enable on loopback ephemeral port
	loopIP := "127.0.0.1"
	st, apiErr := rm.Enable(ctx, owner, protocol.RemoteEnableRequest{BindAddr: &loopIP, Port: &zeroPort})
	if apiErr != nil {
		t.Fatalf("Enable failed: %v", apiErr)
	}
	if !st.Enabled || !st.Listening || st.Url == nil || st.Port == 0 {
		t.Fatalf("expected enabled & listening status, got %+v", st)
	}

	// 5. Pairing code format, alphabet, TTL, max 8 active eviction
	var issuedCodes []string
	for i := range 10 {
		pc, err := rm.CreatePairCode(ctx, owner)
		if err != nil {
			t.Fatalf("CreatePairCode #%d failed: %v", i, err)
		}
		if len(pc.Code) != 6 {
			t.Fatalf("expected 6-char pair code, got %q", pc.Code)
		}
		for j := 0; j < len(pc.Code); j++ {
			if !strings.ContainsRune(pairCodeAlphabet, rune(pc.Code[j])) {
				t.Fatalf("pair code char %q outside alphabet", pc.Code[j])
			}
		}
		if pc.ExpiresAt != clock.NowMS()+pairCodeTTLMS {
			t.Fatalf("unexpected pair code TTL: %d", pc.ExpiresAt-clock.NowMS())
		}
		issuedCodes = append(issuedCodes, pc.Code)
		clock.Advance(time.Millisecond)
	}
	// Oldest code (index 0) was evicted when cap of 8 was exceeded
	if _, err := rm.ExchangePairCode(ctx, RemotePairingContext(), protocol.RemotePairExchangeRequest{
		Code:       issuedCodes[0],
		DeviceName: "Evicted",
		Platform:   protocol.RemotePlatformIos,
	}); err == nil || err.BizCode != protocol.BizCodeAuthRefused {
		t.Fatalf("expected evicted oldest code to fail with AuthRefused, got %v", err)
	}

	// 6. Rate limiting: 10 failed attempts within 60s triggers BizCodeRefused (already had 1 failure above)
	for i := range 9 {
		if _, err := rm.ExchangePairCode(ctx, RemotePairingContext(), protocol.RemotePairExchangeRequest{
			Code:       "ZZZZZZ",
			DeviceName: "Brute",
			Platform:   protocol.RemotePlatformIos,
		}); err == nil || err.BizCode != protocol.BizCodeAuthRefused {
			t.Fatalf("attempt %d: expected AuthRefused, got %v", i, err)
		}
	}
	// 11th attempt must be rate-limited even for a valid code
	if _, err := rm.ExchangePairCode(ctx, RemotePairingContext(), protocol.RemotePairExchangeRequest{
		Code:       issuedCodes[9],
		DeviceName: "RateLimited",
		Platform:   protocol.RemotePlatformIos,
	}); err == nil || err.BizCode != protocol.BizCodeRefused {
		t.Fatalf("expected rate-limited Refused, got %v", err)
	}

	// Advance past 60s rate-limit window (still within 5-min code TTL)
	clock.Advance(61 * time.Second)

	// 7. End-to-end HTTP pairing exchange over the live remote listener (unauthenticated RemotePairing)
	exchBody, _ := json.Marshal(protocol.RemotePairExchangeRequest{
		Code:       strings.ToLower(issuedCodes[9]), // case-insensitive
		DeviceName: "Lucas iPhone",
		Platform:   protocol.RemotePlatformIos,
	})
	respExch, err := http.Post(*st.Url+"/api/v1/remote/pair/exchange", "application/json", bytes.NewReader(exchBody))
	if err != nil {
		t.Fatalf("HTTP remote/pair/exchange failed: %v", err)
	}
	var exchEnv protocol.Envelope
	_ = json.NewDecoder(respExch.Body).Decode(&exchEnv)
	respExch.Body.Close()
	if respExch.StatusCode != http.StatusOK || exchEnv.BizCode != 0 {
		t.Fatalf("expected 200 on pair exchange, got %d %+v", respExch.StatusCode, exchEnv)
	}
	var exchRes protocol.RemotePairExchangeResult
	if err := json.Unmarshal(exchEnv.Data, &exchRes); err != nil {
		t.Fatalf("decode exchange result: %v", err)
	}
	if !strings.HasPrefix(exchRes.Token, DeviceTokenPrefix) || exchRes.Device.Scope != protocol.ScopeRemoteClient {
		t.Fatalf("unexpected exchange result: %+v", exchRes)
	}

	// Single-use: reusing the same code must fail
	if _, err := rm.ExchangePairCode(ctx, RemotePairingContext(), protocol.RemotePairExchangeRequest{
		Code:       issuedCodes[9],
		DeviceName: "Replay",
		Platform:   protocol.RemotePlatformIos,
	}); err == nil || err.BizCode != protocol.BizCodeAuthRefused {
		t.Fatalf("expected replay of single-use code to fail, got %v", err)
	}

	// 8. Bearer auth works on remote listener + /mcp rejected on remote listener
	reqWho, _ := http.NewRequest(http.MethodPost, *st.Url+"/api/v1/remote/whoami", strings.NewReader(`{}`))
	reqWho.Header.Set("Authorization", "Bearer "+exchRes.Token)
	respWho, err := http.DefaultClient.Do(reqWho)
	if err != nil {
		t.Fatalf("HTTP remote/whoami failed: %v", err)
	}
	var whoEnv protocol.Envelope
	_ = json.NewDecoder(respWho.Body).Decode(&whoEnv)
	respWho.Body.Close()
	if respWho.StatusCode != http.StatusOK || whoEnv.BizCode != 0 {
		t.Fatalf("expected 200 on remote/whoami, got %d %+v", respWho.StatusCode, whoEnv)
	}
	var whoRes protocol.RemoteWhoami
	_ = json.Unmarshal(whoEnv.Data, &whoRes)
	if whoRes.Device == nil || whoRes.Device.Id != exchRes.Device.Id {
		t.Fatalf("unexpected whoami device: %+v", whoRes)
	}

	reqRemoteMCP, _ := http.NewRequest(http.MethodPost, *st.Url+"/mcp", strings.NewReader(`{}`))
	reqRemoteMCP.Header.Set("Authorization", "Bearer "+exchRes.Token)
	respRemoteMCP, err := http.DefaultClient.Do(reqRemoteMCP)
	if err != nil {
		t.Fatalf("HTTP remote /mcp failed: %v", err)
	}
	respRemoteMCP.Body.Close()
	if respRemoteMCP.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on remote /mcp, got %d", respRemoteMCP.StatusCode)
	}

	// 9. Signed media URL works for all 5 signable paths & end-to-end on remote HTTP attachment route
	devCtx := RemoteDeviceContext(exchRes.Device.Id, protocol.ScopeRemoteClient)
	for _, p := range []string{
		"/api/v1/attachment/att-1",
		"/api/v1/note/note-1/cover",
		"/api/v1/note/note-1/export.html",
		"/api/v1/media/input/in-1/content",
		"/api/v1/media/speech/sp-1/stream",
	} {
		signed, err := rm.SignMedia(ctx, devCtx, protocol.RemoteMediaSignRequest{Path: p})
		if err != nil {
			t.Fatalf("SignMedia(%s) failed: %v", p, err)
		}
		u, _ := url.Parse(signed.Url)
		exp := signed.ExpiresAt
		sig := u.Query().Get("sig")
		if !rm.VerifyMediaSignature(p, exp, sig) {
			t.Fatalf("VerifyMediaSignature(%s) returned false", p)
		}
		if rm.VerifyMediaSignature(p, exp, sig+"x") {
			t.Fatalf("tampered sig must fail VerifyMediaSignature")
		}
	}
	// Non-signable path rejected
	if _, err := rm.SignMedia(ctx, devCtx, protocol.RemoteMediaSignRequest{Path: "/api/v1/setting/get"}); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
		t.Fatalf("expected non-signable path InvalidInput, got %v", err)
	}

	// End-to-end signed attachment download over remote listener (no Bearer header, signed query only)
	signedAtt, signErr := rm.SignMedia(ctx, devCtx, protocol.RemoteMediaSignRequest{Path: "/api/v1/attachment/att-1"})
	if signErr != nil {
		t.Fatalf("SignMedia attachment failed: %v", signErr)
	}
	respSigned, httpErr := http.Get(*st.Url + signedAtt.Url)
	if httpErr != nil {
		t.Fatalf("GET signed attachment failed: %v", httpErr)
	}
	attBytes, _ := io.ReadAll(respSigned.Body)
	respSigned.Body.Close()
	if respSigned.StatusCode != http.StatusOK || string(attBytes) != "0123456789abcdefghij" {
		t.Fatalf("expected 200 signed attachment download, got %d %q", respSigned.StatusCode, string(attBytes))
	}

	// Signed URL expires after 5 minutes
	clock.Advance(6 * time.Minute)
	respExpired, httpErr := http.Get(*st.Url + signedAtt.Url)
	if httpErr != nil {
		t.Fatalf("GET expired signed attachment failed: %v", httpErr)
	}
	respExpired.Body.Close()
	if respExpired.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired signed media URL, got %d", respExpired.StatusCode)
	}

	// 10. RotateDeviceToken invalidates old token and activates new token
	rotated, rotErr := rm.RotateDeviceToken(ctx, devCtx)
	if rotErr != nil {
		t.Fatalf("RotateDeviceToken failed: %v", rotErr)
	}
	if _, ok := rm.AuthenticateDevice(ctx, exchRes.Token); ok {
		t.Fatalf("old token must be invalid after rotation")
	}
	if ident, ok := rm.AuthenticateDevice(ctx, rotated.Token); !ok || ident.DeviceID != exchRes.Device.Id {
		t.Fatalf("rotated token must authenticate, got %+v %v", ident, ok)
	}

	// 11. RevokeDevice invalidates token immediately
	if revErr := rm.RevokeDevice(ctx, owner, protocol.RemoteDeviceRevokeRequest{Id: exchRes.Device.Id}); revErr != nil {
		t.Fatalf("RevokeDevice failed: %v", revErr)
	}
	if _, ok := rm.AuthenticateDevice(ctx, rotated.Token); ok {
		t.Fatalf("revoked device token must fail authentication")
	}

	// 12. Disable stops remote listener
	disabledSt, disErr := rm.Disable(ctx, owner)
	if disErr != nil {
		t.Fatalf("Disable failed: %v", disErr)
	}
	if disabledSt.Enabled || disabledSt.Listening {
		t.Fatalf("expected disabled status, got %+v", disabledSt)
	}
}

func TestLiveSSEEndpointWithLastEventID(t *testing.T) {
	srv := newMockServer(nil)
	h := Handler(srv.Server(), GatewayPorts{}, false, "vv_loc_testtoken")
	ts := httptest.NewServer(h)
	defer ts.Close()

	srv.Feed().PublishBoard(protocol.BoardSlice{Issues: []protocol.Issue{{Id: "b-1"}}})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/live", nil)
	req.Header.Set("Authorization", "Bearer vv_loc_testtoken")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/live failed: %v", err)
	}
	defer resp.Body.Close()

	var events []kitnet.SSEEvent
	err = kitnet.ReadSSEStream(ctx, resp.Body, func(ev kitnet.SSEEvent) (bool, error) {
		events = append(events, ev)
		return len(events) >= 6, nil
	})
	if err != nil {
		t.Fatalf("ReadSSEStream /live failed: %v", err)
	}
	if len(events) < 6 {
		t.Fatalf("expected 6 initial slice events on /live, got %d", len(events))
	}
}
