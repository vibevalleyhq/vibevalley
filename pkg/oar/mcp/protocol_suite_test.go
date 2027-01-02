package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

type demoHandler struct {
	mcp.BaseMcpHandler
	skills *mcp.SkillCatalog
}

func newDemoHandler(skills *mcp.SkillCatalog) *demoHandler {
	return &demoHandler{skills: skills}
}

func (h *demoHandler) ServerInfo() mcp.ServerInfo {
	return mcp.NewServerInfo("vibevalley-test", "1.2.3")
}

func (h *demoHandler) Capabilities() mcp.ServerCapabilities {
	caps := mcp.ServerCapabilities{}.WithTools().WithResources()
	if !h.skills.IsEmpty() {
		caps = caps.WithSkillsExtension(true)
	}
	return caps
}

func (h *demoHandler) Skills() *mcp.SkillCatalog {
	return h.skills
}

func (h *demoHandler) ListTools(context.Context, *mcp.RequestContext) ([]mcp.ToolDef, *mcp.RpcError) {
	return []mcp.ToolDef{
		{
			Name:        "echo_meta",
			Description: "Echoes request metadata and arguments",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"msg":{"type":"string"}}}`),
		},
	}, nil
}

type echoMetaPayload struct {
	Tool                string          `json:"tool"`
	ProtocolVersion     string          `json:"protocolVersion"`
	MetaProtocolVersion string          `json:"metaProtocolVersion"`
	ClientCapabilities  json.RawMessage `json:"clientCapabilities"`
	Arguments           json.RawMessage `json:"arguments"`
}

func (h *demoHandler) CallTool(_ context.Context, reqCtx *mcp.RequestContext, name string, arguments json.RawMessage) (mcp.ToolCallResult, *mcp.RpcError) {
	if name != "echo_meta" {
		return mcp.ErrorToolResult(fmt.Sprintf("unknown tool: %s", name)), nil
	}
	return mcp.JSONToolResult(echoMetaPayload{
		Tool:                name,
		ProtocolVersion:     reqCtx.ProtocolVersion,
		MetaProtocolVersion: reqCtx.Meta.ProtocolVersion,
		ClientCapabilities:  reqCtx.Meta.ClientCapabilities,
		Arguments:           arguments,
	}), nil
}

func (h *demoHandler) ListResources(context.Context, *mcp.RequestContext) ([]mcp.ResourceDef, *mcp.RpcError) {
	return []mcp.ResourceDef{
		{
			URI:         "vv://issues",
			Name:        "Open Issues",
			Description: "All open issues",
			MimeType:    "application/json",
		},
	}, nil
}

func (h *demoHandler) ListResourceTemplates(context.Context, *mcp.RequestContext) ([]mcp.ResourceTemplateDef, *mcp.RpcError) {
	return []mcp.ResourceTemplateDef{
		{
			URITemplate: "vv://issue/{id}",
			Name:        "Issue",
			MimeType:    "application/json",
		},
	}, nil
}

func (h *demoHandler) ReadResource(_ context.Context, _ *mcp.RequestContext, uri string) (mcp.ResourceContent, *mcp.RpcError) {
	if uri == "vv://issues" {
		return mcp.TextResourceContent(uri, "application/json", "[]"), nil
	}
	return mcp.ResourceContent{}, mcp.ResourceNotFound(fmt.Sprintf("missing resource: %s", uri))
}

func sampleEmbeddedSkills() *mcp.SkillCatalog {
	return mcp.FromEmbeddedEntries("note", []mcp.EmbeddedSkillEntry{
		{
			Path:    "doc/SKILL.md",
			Content: "---\nname: doc\ndescription: Structured block document guide\ntags: [note, writing]\n---\n# Doc\nUse blocks.\n",
		},
		{
			Path:    "doc/references/format.md",
			Content: "# Doc JSON Format\nBlock ids and content.\n",
		},
		{
			Path:    "base/SKILL.md",
			Content: "# base: Multi-dimensional database\nTables, views, and agent columns.\n",
		},
	})
}

func TestSEP2575StatelessDiscoverAndMetaCallWithoutInitialize(t *testing.T) {
	ctx := context.Background()
	handler := newDemoHandler(sampleEmbeddedSkills())

	// 1. server/discover returns supported versions, skills extension, serverInfo, stateless=true.
	discoverReq := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{}}`
	reply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", discoverReq)
	if reply.Status != http.StatusOK {
		t.Fatalf("expected status 200, got %d", reply.Status)
	}
	if reply.Headers.ProtocolVersion != mcp.ProtocolStateless {
		t.Fatalf("expected protocol %q, got %q", mcp.ProtocolStateless, reply.Headers.ProtocolVersion)
	}
	if reply.Headers.CacheControl != "private, max-age=60" {
		t.Fatalf("expected cache-control private, max-age=60, got %q", reply.Headers.CacheControl)
	}

	var discoverResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(reply.Body), &discoverResp); err != nil {
		t.Fatalf("unmarshal discover response: %v", err)
	}
	var discoverRes mcp.ServerDiscoverResult
	if err := json.Unmarshal(discoverResp.Result, &discoverRes); err != nil {
		t.Fatalf("unmarshal discover result: %v", err)
	}
	if !discoverRes.Stateless {
		t.Fatalf("expected stateless=true")
	}
	if discoverRes.ServerInfo.Name != "vibevalley-test" || discoverRes.ServerInfo.Version != "1.2.3" {
		t.Fatalf("unexpected serverInfo: %+v", discoverRes.ServerInfo)
	}
	if !slices.Equal(discoverRes.SupportedProtocolVersions, mcp.SupportedProtocols) {
		t.Fatalf("expected supported protocols %v, got %v", mcp.SupportedProtocols, discoverRes.SupportedProtocolVersions)
	}
	if !slices.Equal(discoverRes.SupportedVersions, mcp.SupportedProtocols) {
		t.Fatalf("expected supportedVersions %v, got %v", mcp.SupportedProtocols, discoverRes.SupportedVersions)
	}
	var metaInfo mcp.ServerInfo
	if err := json.Unmarshal(discoverRes.Meta[mcp.MetaServerInfo], &metaInfo); err != nil || metaInfo.Name != "vibevalley-test" || metaInfo.Version != "1.2.3" {
		t.Fatalf("unexpected discover _meta serverInfo: raw=%s err=%v", string(discoverRes.Meta[mcp.MetaServerInfo]), err)
	}
	for _, wantVer := range []string{"2025-11-25", "2025-06-18", "2025-03-26"} {
		initReq := fmt.Sprintf(`{"jsonrpc":"2.0","id":"init-%s","method":"initialize","params":{"protocolVersion":%q}}`, wantVer, wantVer)
		initReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", initReq)
		if initReply.Status != http.StatusOK || initReply.Headers.ProtocolVersion != wantVer {
			t.Fatalf("initialize(%s) unexpected status=%d hdr=%q body=%s", wantVer, initReply.Status, initReply.Headers.ProtocolVersion, initReply.Body)
		}
		var initResp mcp.RpcResponse
		var initRes mcp.InitializeResult
		if err := json.Unmarshal([]byte(initReply.Body), &initResp); err != nil || json.Unmarshal(initResp.Result, &initRes) != nil || initRes.ProtocolVersion != wantVer {
			t.Fatalf("initialize(%s) result mismatch: %s", wantVer, initReply.Body)
		}
	}
	var skillsExt struct {
		DirectoryRead bool `json:"directoryRead"`
	}
	if err := json.Unmarshal(discoverRes.Capabilities.Extensions[mcp.ExtSkills], &skillsExt); err != nil {
		t.Fatalf("unmarshal skills extension: %v", err)
	}
	if !skillsExt.DirectoryRead {
		t.Fatalf("expected skills extension directoryRead=true")
	}

	// 2. Direct stateless tools/call with _meta works with ZERO prior initialize!
	callReq := fmt.Sprintf(`{
		"jsonrpc": "2.0",
		"id": "call-1",
		"method": "tools/call",
		"params": {
			"name": "echo_meta",
			"arguments": { "msg": "hello stateless" },
			"_meta": {
				%q: %q,
				%q: { "roots": { "listChanged": true } }
			}
		}
	}`, mcp.MetaProtocolVersion, mcp.ProtocolStateless, mcp.MetaClientCapabilities)

	callReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", callReq)
	if callReply.Status != http.StatusOK {
		t.Fatalf("expected status 200, got %d", callReply.Status)
	}
	if callReply.Headers.ProtocolVersion != mcp.ProtocolStateless {
		t.Fatalf("expected protocol %q, got %q", mcp.ProtocolStateless, callReply.Headers.ProtocolVersion)
	}
	if callReply.Headers.CacheControl != "no-store" {
		t.Fatalf("expected cache-control no-store, got %q", callReply.Headers.CacheControl)
	}

	var callResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(callReply.Body), &callResp); err != nil {
		t.Fatalf("unmarshal call response: %v", err)
	}
	if callResp.ID != mcp.StringID("call-1") {
		t.Fatalf("expected id call-1, got %+v", callResp.ID)
	}
	var callRes mcp.ToolCallResult
	if err := json.Unmarshal(callResp.Result, &callRes); err != nil {
		t.Fatalf("unmarshal tool result: %v", err)
	}
	if callRes.IsError {
		t.Fatalf("expected isError=false")
	}
	if !strings.Contains(string(callResp.Result), `"isError":false`) {
		t.Fatalf("expected explicit isError:false in wire JSON, got %s", string(callResp.Result))
	}

	var inner struct {
		MetaProtocolVersion string `json:"metaProtocolVersion"`
		ClientCapabilities  struct {
			Roots struct {
				ListChanged bool `json:"listChanged"`
			} `json:"roots"`
		} `json:"clientCapabilities"`
		Arguments struct {
			Msg string `json:"msg"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(callRes.Content[0].Text), &inner); err != nil {
		t.Fatalf("unmarshal inner payload: %v", err)
	}
	if inner.MetaProtocolVersion != mcp.ProtocolStateless {
		t.Fatalf("expected metaProtocolVersion %q, got %q", mcp.ProtocolStateless, inner.MetaProtocolVersion)
	}
	if !inner.ClientCapabilities.Roots.ListChanged {
		t.Fatalf("expected clientCapabilities.roots.listChanged=true")
	}
	if inner.Arguments.Msg != "hello stateless" {
		t.Fatalf("expected msg 'hello stateless', got %q", inner.Arguments.Msg)
	}
}

func TestSEP2243RoutableHTTPHeadersValidateMatchAndRejectMismatchWith32020(t *testing.T) {
	ctx := context.Background()
	handler := newDemoHandler(sampleEmbeddedSkills())
	req := fmt.Sprintf(`{
		"jsonrpc": "2.0",
		"id": 7,
		"method": "tools/call",
		"params": {
			"name": "echo_meta",
			"arguments": { "msg": "ok" },
			"_meta": {
				%q: %q
			}
		}
	}`, mcp.MetaProtocolVersion, mcp.ProtocolStateless)

	type mismatchData struct {
		Header   string  `json:"header"`
		Expected *string `json:"expected"`
		Actual   string  `json:"actual"`
	}

	// Matching headers succeed.
	good := mcp.ParseHttpHeaders(http.Header{
		mcp.HeaderProtocolVersion: {mcp.ProtocolStateless},
		mcp.HeaderMethod:          {"tools/call"},
		mcp.HeaderName:            {"echo_meta"},
	})
	okReply := mcp.DispatchHTTP(ctx, handler, good, "", req)
	if okReply.Status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", okReply.Status, okReply.Body)
	}
	if okReply.Headers.ProtocolVersion != mcp.ProtocolStateless {
		t.Fatalf("expected protocol %q, got %q", mcp.ProtocolStateless, okReply.Headers.ProtocolVersion)
	}
	var okResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(okReply.Body), &okResp); err != nil {
		t.Fatalf("unmarshal ok response: %v", err)
	}
	if okResp.Error != nil {
		t.Fatalf("expected no error, got %+v", okResp.Error)
	}

	// Mismatched MCP-Protocol-Version against _meta -> -32020.
	badVer := mcp.ParseHttpHeaders(http.Header{
		mcp.HeaderProtocolVersion: {"2025-03-26"},
	})
	verReply := mcp.DispatchHTTP(ctx, handler, badVer, "", req)
	if verReply.Status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", verReply.Status)
	}
	var verResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(verReply.Body), &verResp); err != nil {
		t.Fatalf("unmarshal ver error: %v", err)
	}
	if verResp.ID != mcp.IntID(7) {
		t.Fatalf("expected id 7, got %+v", verResp.ID)
	}
	if verResp.Error == nil || verResp.Error.Code != mcp.ErrHeaderMismatch {
		t.Fatalf("expected code %d, got %+v", mcp.ErrHeaderMismatch, verResp.Error)
	}
	var verData mismatchData
	if err := json.Unmarshal(verResp.Error.Data, &verData); err != nil {
		t.Fatalf("unmarshal ver error data: %v", err)
	}
	if verData.Header != mcp.HeaderProtocolVersion {
		t.Fatalf("expected header %q, got %q", mcp.HeaderProtocolVersion, verData.Header)
	}

	// Mismatched Mcp-Method -> -32020.
	badMethod := mcp.ParseHttpHeaders(http.Header{
		mcp.HeaderMethod: {"tools/list"},
	})
	methodReply := mcp.DispatchHTTP(ctx, handler, badMethod, "", req)
	if methodReply.Status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", methodReply.Status)
	}
	var methodResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(methodReply.Body), &methodResp); err != nil {
		t.Fatalf("unmarshal method error: %v", err)
	}
	if methodResp.Error == nil || methodResp.Error.Code != mcp.ErrHeaderMismatch {
		t.Fatalf("expected code %d, got %+v", mcp.ErrHeaderMismatch, methodResp.Error)
	}
	var methodData mismatchData
	if err := json.Unmarshal(methodResp.Error.Data, &methodData); err != nil {
		t.Fatalf("unmarshal method error data: %v", err)
	}
	if methodData.Header != mcp.HeaderMethod {
		t.Fatalf("expected header %q, got %q", mcp.HeaderMethod, methodData.Header)
	}

	// Mismatched Mcp-Name -> -32020.
	badName := mcp.ParseHttpHeaders(http.Header{
		mcp.HeaderName: {"other_tool"},
	})
	nameReply := mcp.DispatchHTTP(ctx, handler, badName, "", req)
	if nameReply.Status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", nameReply.Status)
	}
	var nameResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(nameReply.Body), &nameResp); err != nil {
		t.Fatalf("unmarshal name error: %v", err)
	}
	if nameResp.Error == nil || nameResp.Error.Code != mcp.ErrHeaderMismatch {
		t.Fatalf("expected code %d, got %+v", mcp.ErrHeaderMismatch, nameResp.Error)
	}
	var nameData mismatchData
	if err := json.Unmarshal(nameResp.Error.Data, &nameData); err != nil {
		t.Fatalf("unmarshal name error data: %v", err)
	}
	if nameData.Header != mcp.HeaderName {
		t.Fatalf("expected header %q, got %q", mcp.HeaderName, nameData.Header)
	}

	// Absent headers remain lenient for legacy clients.
	legacyReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", req)
	if legacyReply.Status != http.StatusOK {
		t.Fatalf("expected 200 for absent headers, got %d", legacyReply.Status)
	}
}

func TestInitializeNotificationsAndPingStandardizeOnStateless(t *testing.T) {
	ctx := context.Background()
	handler := newDemoHandler(mcp.NewSkillCatalog())

	for _, tc := range []struct {
		req  string
		want string
	}{
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, mcp.ProtocolStateless},
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`, mcp.ProtocolStateless},
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`, "2025-03-26"},
	} {
		initReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", tc.req)
		if initReply.Status != http.StatusOK {
			t.Fatalf("expected 200, got %d", initReply.Status)
		}
		if initReply.Headers.ProtocolVersion != tc.want {
			t.Fatalf("expected header protocolVersion %q, got %q", tc.want, initReply.Headers.ProtocolVersion)
		}
		var initResp mcp.RpcResponse
		if err := json.Unmarshal([]byte(initReply.Body), &initResp); err != nil {
			t.Fatalf("unmarshal init response: %v", err)
		}
		var initRes mcp.InitializeResult
		if err := json.Unmarshal(initResp.Result, &initRes); err != nil {
			t.Fatalf("unmarshal init result: %v", err)
		}
		if initRes.ProtocolVersion != tc.want {
			t.Fatalf("expected result protocolVersion %q, got %q", tc.want, initRes.ProtocolVersion)
		}
		if initRes.ServerInfo.Name != "vibevalley-test" {
			t.Fatalf("expected serverInfo.name vibevalley-test, got %q", initRes.ServerInfo.Name)
		}
	}

	// Notification returns 202 Accepted with no body.
	notifReq := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	notifReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", notifReq)
	if notifReply.Status != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", notifReply.Status)
	}
	if notifReply.Body != "" {
		t.Fatalf("expected empty body for notification, got %q", notifReply.Body)
	}

	// Ping returns empty object.
	pingReq := `{"jsonrpc":"2.0","id":2,"method":"ping"}`
	pingReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", pingReq)
	if pingReply.Status != http.StatusOK {
		t.Fatalf("expected 200, got %d", pingReply.Status)
	}
	var pingResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(pingReply.Body), &pingResp); err != nil {
		t.Fatalf("unmarshal ping response: %v", err)
	}
	if string(pingResp.Result) != "{}" {
		t.Fatalf("expected {}, got %s", string(pingResp.Result))
	}
}

func TestSEP2640SkillsListGetResourceReadAndDirectoryLoader(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "deploy")
	if err := os.MkdirAll(filepath.Join(skillDir, "references"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(skillDir, "SKILL.md"),
		[]byte("---\nname: deploy\ndescription: Zero-downtime deploy guide\ntags: [ops, release]\n---\n# Deploy\nFollow checklist.\n"),
		0o644,
	); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(skillDir, "references", "rollback.md"),
		[]byte("# Rollback\nRevert tag.\n"),
		0o644,
	); err != nil {
		t.Fatalf("write rollback.md: %v", err)
	}

	catalog, err := mcp.FromDirectory("ops", dir)
	if err != nil {
		t.Fatalf("FromDirectory: %v", err)
	}
	handler := newDemoHandler(catalog)

	// skills/list with tag filter.
	listReq := `{"jsonrpc":"2.0","id":1,"method":"skills/list","params":{"tag":"release"}}`
	listReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", listReq)
	var listResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(listReply.Body), &listResp); err != nil {
		t.Fatalf("unmarshal skills/list: %v", err)
	}
	var listPayload struct {
		Skills []mcp.SkillDef `json:"skills"`
	}
	if err := json.Unmarshal(listResp.Result, &listPayload); err != nil {
		t.Fatalf("unmarshal skills payload: %v", err)
	}
	if len(listPayload.Skills) != 1 {
		t.Fatalf("expected 1 skill, got %d", len(listPayload.Skills))
	}
	if listPayload.Skills[0].URI != "skill://ops/deploy" {
		t.Fatalf("unexpected URI: %q", listPayload.Skills[0].URI)
	}
	if listPayload.Skills[0].Description != "Zero-downtime deploy guide" {
		t.Fatalf("unexpected description: %q", listPayload.Skills[0].Description)
	}
	if !slices.Contains(listPayload.Skills[0].Files, "references/rollback.md") {
		t.Fatalf("expected references/rollback.md in files %v", listPayload.Skills[0].Files)
	}

	// skills/get by name with progressive disclosure sub-file.
	getSub := `{"jsonrpc":"2.0","id":2,"method":"skills/get","params":{"name":"deploy","file":"references/rollback.md"}}`
	subReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", getSub)
	var subResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(subReply.Body), &subResp); err != nil {
		t.Fatalf("unmarshal skills/get: %v", err)
	}
	var doc mcp.SkillDocument
	if err := json.Unmarshal(subResp.Result, &doc); err != nil {
		t.Fatalf("unmarshal SkillDocument: %v", err)
	}
	if doc.URI != "skill://ops/deploy/references/rollback.md" {
		t.Fatalf("unexpected doc URI: %q", doc.URI)
	}
	if !strings.Contains(doc.Content, "Revert tag") {
		t.Fatalf("unexpected doc content: %q", doc.Content)
	}

	// resources/read with skill:// URI and path traversal rejection.
	readMain := `{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"skill://ops/deploy"}}`
	mainReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", readMain)
	var mainResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(mainReply.Body), &mainResp); err != nil {
		t.Fatalf("unmarshal resources/read: %v", err)
	}
	var contentsPayload struct {
		Contents []mcp.ResourceContent `json:"contents"`
	}
	if err := json.Unmarshal(mainResp.Result, &contentsPayload); err != nil {
		t.Fatalf("unmarshal contents: %v", err)
	}
	if len(contentsPayload.Contents) != 1 || contentsPayload.Contents[0].MimeType != "text/markdown" {
		t.Fatalf("unexpected contents: %+v", contentsPayload.Contents)
	}
	if contentsPayload.Contents[0].Text == nil || !strings.Contains(*contentsPayload.Contents[0].Text, "Follow checklist") {
		t.Fatalf("unexpected resource text: %+v", contentsPayload.Contents[0].Text)
	}

	traversal := `{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"skill://ops/deploy/../etc/passwd"}}`
	travReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", traversal)
	var travResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(travReply.Body), &travResp); err != nil {
		t.Fatalf("unmarshal traversal response: %v", err)
	}
	if travResp.Error == nil || travResp.Error.Code != mcp.ErrResourceNotFound {
		t.Fatalf("expected RESOURCE_NOT_FOUND (-32002), got %+v", travResp.Error)
	}

	// resources/list includes both domain vv:// resources and skill:// entries.
	resList := `{"jsonrpc":"2.0","id":5,"method":"resources/list","params":{}}`
	resReply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", resList)
	var resResp mcp.RpcResponse
	if err := json.Unmarshal([]byte(resReply.Body), &resResp); err != nil {
		t.Fatalf("unmarshal resources/list: %v", err)
	}
	var resPayload struct {
		Resources []mcp.ResourceDef `json:"resources"`
	}
	if err := json.Unmarshal(resResp.Result, &resPayload); err != nil {
		t.Fatalf("unmarshal resources payload: %v", err)
	}
	hasIssues := slices.ContainsFunc(resPayload.Resources, func(r mcp.ResourceDef) bool { return r.URI == "vv://issues" })
	hasSkill := slices.ContainsFunc(resPayload.Resources, func(r mcp.ResourceDef) bool { return r.URI == "skill://ops/deploy" })
	if !hasIssues || !hasSkill {
		t.Fatalf("expected both vv://issues and skill://ops/deploy in %+v", resPayload.Resources)
	}
}

func TestConfigSpecRoundtripsStreamableHTTP(t *testing.T) {
	httpCfg := mcp.NewStreamableHTTPConfig("vibevalley-http", "http://127.0.0.1:8790/mcp", true).
		WithHeader("Authorization", "Bearer tok").
		WithHeader("X-Alpha", "1")

	raw, err := json.Marshal(httpCfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	// Deterministic key ordering for headers: Authorization before X-Alpha.
	if idxA, idxX := strings.Index(string(raw), `"Authorization"`), strings.Index(string(raw), `"X-Alpha"`); idxA < 0 || idxX < 0 || idxA > idxX {
		t.Fatalf("expected deterministic sorted headers, got %s", string(raw))
	}

	var back mcp.McpServerConfig
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if !reflect.DeepEqual(back, httpCfg) {
		t.Fatalf("roundtrip mismatch:\ngot:  %+v\nwant: %+v", back, httpCfg)
	}

	// Empty Type defaults to streamableHttp during MarshalJSON.
	emptyType := mcp.McpServerConfig{
		Name: "default-type",
		Transport: mcp.McpTransportSpec{
			URL:       "http://127.0.0.1:8790/mcp",
			Stateless: true,
		},
	}
	emptyTypeJSON, err := json.Marshal(emptyType)
	if err != nil {
		t.Fatalf("marshal empty type: %v", err)
	}
	if !strings.Contains(string(emptyTypeJSON), `"type":"streamableHttp"`) {
		t.Fatalf("expected default type streamableHttp in %s", string(emptyTypeJSON))
	}

	sample := `{"name":"remote","transport":{"type":"streamableHttp","url":"http://127.0.0.1:8790/mcp","stateless":true}}`
	var decoded mcp.McpServerConfig
	if err := json.Unmarshal([]byte(sample), &decoded); err != nil {
		t.Fatalf("unmarshal sample: %v", err)
	}
	if decoded.Transport.Type != mcp.TransportStreamableHTTP || !decoded.Transport.Stateless {
		t.Fatalf("unexpected decoded transport: %+v", decoded.Transport)
	}

	// Unknown transport type fails decode.
	bad := `{"name":"bad","transport":{"type":"stdio","url":"http://127.0.0.1:8790/mcp"}}`
	var badCfg mcp.McpServerConfig
	if err := json.Unmarshal([]byte(bad), &badCfg); err == nil {
		t.Fatalf("expected error for unsupported transport type")
	}
}

func TestSecretRedactionScrubsLongestFirstAcrossTextToolAndResource(t *testing.T) {
	scrubbed := mcp.ScrubSecrets("tok=abc and full=abcdef123", []string{"abc", "abcdef123", "  "})
	if scrubbed != "tok=[REDACTED] and full=[REDACTED]" {
		t.Fatalf("unexpected scrubbed string: %q", scrubbed)
	}

	result := mcp.ToolCallResult{
		Content: []mcp.ContentBlock{
			mcp.TextBlock("bearer secret-xyz"),
			mcp.ImageBlock("secret-xyz", "image/png"),
			mcp.ResourceBlock(mcp.TextResourceContent("vv://test", "text/plain", "embedded secret-xyz")),
		},
		IsError: false,
	}
	mcp.ScrubToolResult(&result, []string{"secret-xyz"})

	if result.Content[0] != mcp.TextBlock("bearer [REDACTED]") {
		t.Fatalf("unexpected text block: %+v", result.Content[0])
	}
	// Image payload bytes are untouched.
	if result.Content[1] != mcp.ImageBlock("secret-xyz", "image/png") {
		t.Fatalf("expected image block untouched, got %+v", result.Content[1])
	}
	if result.Content[2].Resource == nil || result.Content[2].Resource.Text == nil || *result.Content[2].Resource.Text != "embedded [REDACTED]" {
		t.Fatalf("unexpected embedded resource block: %+v", result.Content[2])
	}

	res := mcp.TextResourceContent("vv://x", "text/plain", "key=secret-xyz")
	mcp.ScrubResourceContent(&res, []string{"secret-xyz"})
	if res.Text == nil || *res.Text != "key=[REDACTED]" {
		t.Fatalf("unexpected scrubbed resource text: %+v", res.Text)
	}
}

func TestEmbeddedSkillsCatalogExposesGuidesAndMergesLocal(t *testing.T) {
	ctx := context.Background()
	entries := []mcp.EmbeddedSkillEntry{
		{Path: "doc/SKILL.md", Content: "# doc: Doc\nBody"},
		{Path: "doc/SKILL.en.md", Content: "# doc: Doc EN\nBody"},
		{Path: "base/SKILL.md", Content: "# base: Base\nBody"},
		{Path: "base/SKILL.en.md", Content: "# base: Base EN\nBody"},
		{Path: "canvas/SKILL.md", Content: "# canvas: Canvas\nBody"},
		{Path: "canvas/SKILL.en.md", Content: "# canvas: Canvas EN\nBody"},
		{Path: "media/SKILL.md", Content: "# media: Media\nBody"},
		{Path: "media/SKILL.en.md", Content: "# media: Media EN\nBody"},
		{Path: "widget/SKILL.md", Content: "# widget: Widget\nBody"},
		{Path: "widget/SKILL.en.md", Content: "# widget: Widget EN\nBody"},
	}
	catalog := mcp.FromEmbeddedEntries("note", entries)
	if catalog.Len() != 5 {
		t.Fatalf("expected 5 skills, got %d", catalog.Len())
	}
	for _, slug := range []string{"doc", "base", "canvas", "media", "widget"} {
		uri := "skill://note/" + slug
		doc, ok := catalog.Get(uri, "")
		if !ok {
			t.Fatalf("missing %s", uri)
		}
		if doc.URI != uri {
			t.Fatalf("expected URI %q, got %q", uri, doc.URI)
		}
		if !slices.Contains(doc.Files, "SKILL.en.md") {
			t.Fatalf("%s missing SKILL.en.md in %v", slug, doc.Files)
		}
	}

	dir := t.TempDir()
	localSkill := filepath.Join(dir, "triage")
	if err := os.MkdirAll(localSkill, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(localSkill, "SKILL.md"), []byte("# triage: Local triage\nCheck issues.\n"), 0o644); err != nil {
		t.Fatalf("write local SKILL.md: %v", err)
	}
	localCatalog, err := mcp.FromDirectory("local", dir)
	if err != nil {
		t.Fatalf("FromDirectory: %v", err)
	}
	catalog.Merge(localCatalog)
	if catalog.Len() != 6 {
		t.Fatalf("expected 6 skills after merge, got %d", catalog.Len())
	}

	handler := newDemoHandler(catalog)
	listReq := `{"jsonrpc":"2.0","id":1,"method":"skills/list","params":{"tag":"note"}}`
	reply := mcp.DispatchHTTP(ctx, handler, mcp.HttpHeaders{}, "", listReq)
	var resp mcp.RpcResponse
	if err := json.Unmarshal([]byte(reply.Body), &resp); err != nil {
		t.Fatalf("unmarshal reply: %v", err)
	}
	var payload struct {
		Skills []mcp.SkillDef `json:"skills"`
	}
	if err := json.Unmarshal(resp.Result, &payload); err != nil {
		t.Fatalf("unmarshal skills: %v", err)
	}
	if len(payload.Skills) != 5 {
		t.Fatalf("expected 5 note skills, got %d", len(payload.Skills))
	}
}

func TestRpcIdAndContentBlockAndDispatchHelpers(t *testing.T) {
	ctx := context.Background()

	// RpcId variants: int64, uint64 (> MaxInt64), string, null.
	ids := []struct {
		id   mcp.RpcId
		wire string
	}{
		{mcp.IntID(-42), "-42"},
		{mcp.UintID(uint64(math.MaxInt64) + 10), "9223372036854775817"},
		{mcp.StringID("req-1"), `"req-1"`},
		{mcp.NullID(), "null"},
	}
	for _, tc := range ids {
		b, err := json.Marshal(tc.id)
		if err != nil {
			t.Fatalf("marshal %+v: %v", tc.id, err)
		}
		if string(b) != tc.wire {
			t.Fatalf("marshal %+v: got %s want %s", tc.id, string(b), tc.wire)
		}
		var back mcp.RpcId
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.wire, err)
		}
		if back != tc.id {
			t.Fatalf("roundtrip %s: got %+v want %+v", tc.wire, back, tc.id)
		}
	}
	var badID mcp.RpcId
	if err := json.Unmarshal([]byte("1.5"), &badID); err == nil {
		t.Fatalf("expected float id to fail unmarshal")
	}

	// ContentBlock roundtrip including empty text.
	blocks := []mcp.ContentBlock{
		mcp.TextBlock(""),
		mcp.ImageBlock("AAAA", "image/png"),
		mcp.ResourceBlock(mcp.TextResourceContent("vv://a", "text/plain", "hi")),
	}
	bRaw, err := json.Marshal(blocks)
	if err != nil {
		t.Fatalf("marshal blocks: %v", err)
	}
	if !strings.Contains(string(bRaw), `{"type":"text","text":""}`) {
		t.Fatalf("expected empty text preserved in %s", string(bRaw))
	}
	var blocksBack []mcp.ContentBlock
	if err := json.Unmarshal(bRaw, &blocksBack); err != nil {
		t.Fatalf("unmarshal blocks: %v", err)
	}
	if !reflect.DeepEqual(blocksBack, blocks) {
		t.Fatalf("blocks roundtrip mismatch:\ngot:  %+v\nwant: %+v", blocksBack, blocks)
	}

	// DispatchLine and DispatchJSON coverage.
	handler := newDemoHandler(sampleEmbeddedSkills())
	if resp := mcp.DispatchLine(ctx, handler, nil, "   "); resp != nil {
		t.Fatalf("expected nil for blank line, got %+v", resp)
	}
	if resp := mcp.DispatchLine(ctx, handler, nil, "{bad json"); resp == nil || resp.Error == nil || resp.Error.Code != mcp.ErrParse {
		t.Fatalf("expected parse error for malformed line, got %+v", resp)
	}
	batchOut, rpcErr := mcp.DispatchJSON(ctx, handler, nil, `[
		{"jsonrpc":"2.0","method":"notifications/initialized"},
		{"jsonrpc":"2.0","id":1,"method":"ping"},
		{"jsonrpc":"2.0","id":2,"method":"resources/templates/list","params":{}}
	]`)
	if rpcErr != nil {
		t.Fatalf("batch DispatchJSON failed: %v", rpcErr)
	}
	var batchResps []mcp.RpcResponse
	if err := json.Unmarshal([]byte(batchOut), &batchResps); err != nil {
		t.Fatalf("unmarshal batch responses: %v", err)
	}
	if len(batchResps) != 2 {
		t.Fatalf("expected 2 non-notification batch responses, got %d", len(batchResps))
	}

	// CallerHint precedence: X-VibeValley-Agent > X-VibeValley-Runtime > User-Agent.
	hdrs := mcp.ParseHttpHeaders(http.Header{
		"User-Agent":           {"ua/1.0"},
		"X-VibeValley-Runtime": {"codex"},
		"X-VibeValley-Agent":   {"claude"},
	})
	if hdrs.CallerHint != "claude" {
		t.Fatalf("expected caller hint claude, got %q", hdrs.CallerHint)
	}
	hdrs2 := mcp.ParseHttpHeaders(http.Header{
		"User-Agent":           {"ua/1.0"},
		"X-VibeValley-Runtime": {"codex"},
	})
	if hdrs2.CallerHint != "codex" {
		t.Fatalf("expected caller hint codex, got %q", hdrs2.CallerHint)
	}
}
