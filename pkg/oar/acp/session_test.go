package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

func TestAcpMcpForwardingPreservesHeadersStatelessMetaAndStdioV1V2(t *testing.T) {
	vvHTTP := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true).
		WithHeader("Authorization", "Bearer tok-xyz").
		WithHeader("X-VibeValley-Session", "sess-1")
	localStdio := core.NewStdioMcpServer(
		"local-tools",
		"/usr/local/bin/vibevalley",
		[]string{"mcp", "--channel", "alpha"},
		[]core.EnvVar{{Key: "VIBEVALLEY_CHANNEL", Value: "alpha"}},
		nil,
	)

	converted := core.McpServerFromConfig(&vvHTTP)
	roundTripped := converted.ToMcpConfig()
	if roundTripped == nil || roundTripped.Name != "vibevalley" || !roundTripped.Transport.Stateless ||
		roundTripped.Transport.URL != "http://127.0.0.1:8789/mcp" ||
		roundTripped.Transport.Headers["Authorization"] != "Bearer tok-xyz" ||
		roundTripped.Transport.Headers[mcp.HeaderProtocolVersion] != "" {
		t.Fatalf("unexpected round-trip: %+v", roundTripped)
	}
	if localStdio.ToMcpConfig() != nil {
		t.Fatalf("stdio server should not convert to streamable HTTP config")
	}

	// ACP v2 (Antigravity): HTTP preserves headers + stateless/skills _meta; stdio gets `"type":"stdio"`.
	v2, err := EncodeAcpMcpServers(FlavorAntigravity, []core.McpServer{converted, localStdio})
	if err != nil {
		t.Fatalf("EncodeAcpMcpServers v2: %v", err)
	}
	if len(v2) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(v2))
	}
	checkHTTP := func(raw json.RawMessage, expectProtoHeader bool) {
		t.Helper()
		typ, _ := strOf(raw, "type")
		name, _ := strOf(raw, "name")
		url, _ := strOf(raw, "url")
		if typ != "http" || name != "vibevalley" || url != "http://127.0.0.1:8789/mcp" {
			t.Fatalf("unexpected http entry: %s", string(raw))
		}
		var parsed struct {
			Headers []acpKVWire `json:"headers"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("unmarshal headers: %v", err)
		}
		if !slices.Contains(parsed.Headers, acpKVWire{Name: "Authorization", Value: "Bearer tok-xyz"}) ||
			!slices.Contains(parsed.Headers, acpKVWire{Name: "X-VibeValley-Session", Value: "sess-1"}) {
			t.Fatalf("missing expected headers: %+v", parsed.Headers)
		}
		hasProtoHeader := slices.Contains(parsed.Headers, acpKVWire{Name: mcp.HeaderProtocolVersion, Value: mcp.ProtocolStateless})
		if expectProtoHeader != hasProtoHeader {
			t.Fatalf("MCP-Protocol-Version header mismatch: want=%v got=%v headers=%+v", expectProtoHeader, hasProtoHeader, parsed.Headers)
		}
		pvRaw, ok := jsonPointer(raw, "/_meta/"+strings.ReplaceAll(mcp.MetaProtocolVersion, "/", "~1"))
		pv, _ := decodeJSONString(pvRaw)
		if !ok || pv != mcp.ProtocolStateless {
			t.Fatalf("missing stateless _meta: %s", string(raw))
		}
		schRaw, ok := jsonPointer(raw, "/_meta/"+strings.ReplaceAll(mcp.ExtSkills, "/", "~1")+"/scheme")
		sch, _ := decodeJSONString(schRaw)
		if !ok || sch != mcp.SkillURIScheme {
			t.Fatalf("missing skills scheme _meta: %s", string(raw))
		}
	}
	// ACP v2 (Antigravity): HTTP preserves auth/custom headers + stateless/skills _meta without static MCP-Protocol-Version; stdio gets `"type":"stdio"`.
	checkHTTP(v2[0], false)
	if typ, _ := strOf(v2[1], "type"); typ != "stdio" {
		t.Fatalf("v2 stdio must include type=stdio, got %s", string(v2[1]))
	}

	// ACP v1 (Generic): HTTP preserves auth/custom headers + _meta, omits static MCP-Protocol-Version; stdio is untagged.
	v1, err := EncodeAcpMcpServers(FlavorGeneric, []core.McpServer{converted, localStdio})
	if err != nil {
		t.Fatalf("EncodeAcpMcpServers v1: %v", err)
	}
	checkHTTP(v1[0], false)
	if _, hasType := strOf(v1[1], "type"); hasType {
		t.Fatalf("v1 stdio must omit type tag, got %s", string(v1[1]))
	}

	// Exported EncodeAcpMcpServerConfigs respects supportsHttp flag.
	withHTTP := EncodeAcpMcpServerConfigs([]core.McpServer{converted, localStdio}, true)
	if len(withHTTP) != 2 {
		t.Fatalf("expected 2 configs when supportsHttp=true, got %d", len(withHTTP))
	}
	noHTTP := EncodeAcpMcpServerConfigs([]core.McpServer{converted, localStdio}, false)
	if len(noHTTP) != 1 {
		t.Fatalf("expected 1 config when supportsHttp=false, got %d", len(noHTTP))
	}

	// AgentSupportsHttpMcp handles both ACP v1 and v2 shapes, wrapped or unwrapped.
	if !AgentSupportsHttpMcp(json.RawMessage(`{"agentCapabilities":{"mcpCapabilities":{"http":true}}}`)) {
		t.Fatalf("expected v1 wrapped http support")
	}
	if !AgentSupportsHttpMcp(json.RawMessage(`{"mcpCapabilities":{"http":true}}`)) {
		t.Fatalf("expected v1 direct http support")
	}
	if !AgentSupportsHttpMcp(json.RawMessage(`{"agentCapabilities":{"session":{"mcp":{"http":{}}}}}`)) {
		t.Fatalf("expected v2 wrapped http support")
	}
	if !AgentSupportsHttpMcp(json.RawMessage(`{"session":{"mcp":{"http":{}}}}`)) {
		t.Fatalf("expected v2 direct http support")
	}
	if AgentSupportsHttpMcp(json.RawMessage(`{"agentCapabilities":{}}`)) {
		t.Fatalf("expected false for empty capabilities")
	}
}

func requirePython3(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX python3 script test")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available on PATH")
	}
}

func waitEvent(t *testing.T, ch <-chan core.Event, timeout time.Duration, pred func(core.Event) bool) core.Event {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("event channel closed before matching event arrived")
			}
			if pred(ev) {
				return ev
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for event")
		}
	}
}

func TestAcpRuntimeOpenForwardsStatelessHttpMcpAndHeadersOverWire(t *testing.T) {
	requirePython3(t)
	dir := t.TempDir()
	logPath := filepath.Join(dir, "acp-wire.jsonl")
	fakeAgy := filepath.Join(dir, "fake-agy-acp")
	script := fmt.Sprintf(`#!/usr/bin/env python3
import json, sys

log_path = %q
for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    with open(log_path, "a", encoding="utf-8") as fh:
        fh.write(line + "\n")
    msg = json.loads(line)
    method = msg.get("method")
    msg_id = msg.get("id")
    if method == "initialize":
        reply = {
            "jsonrpc": "2.0",
            "id": msg_id,
            "result": {
                "protocolVersion": 2,
                "agentCapabilities": {"session": {"mcp": {"http": {}, "stdio": {}}}},
            },
        }
        sys.stdout.write(json.dumps(reply) + "\n")
        sys.stdout.flush()
    elif method == "session/new":
        reply = {
            "jsonrpc": "2.0",
            "id": msg_id,
            "result": {"sessionId": "sess-acp-1"},
        }
        sys.stdout.write(json.dumps(reply) + "\n")
        sys.stdout.flush()
`, logPath)
	if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	vvMCP := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true).
		WithHeader("Authorization", "Bearer vv-acp-token")
	rt := NewAcpRuntime(NewAcpAgentSpec("antigravity", "Antigravity CLI", "agy", "acp"))
	reqTimeout := 5 * time.Second
	sess, err := rt.Open(context.Background(), core.SessionOptions{
		Cwd:            dir,
		BinPath:        fakeAgy,
		RequestTimeout: &reqTimeout,
		McpServers:     []core.McpServer{core.McpServerFromConfig(&vvMCP)},
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	sess.Dispose(context.Background())

	captured, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read captured log: %v", err)
	}
	var newReq json.RawMessage
	for line := range strings.SplitSeq(string(captured), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		raw := json.RawMessage(trimmed)
		if m, ok := strOf(raw, "method"); ok && m == "session/new" {
			newReq = raw
			break
		}
	}
	if len(newReq) == 0 {
		t.Fatalf("session/new request not logged")
	}
	srvsRaw, ok := jsonPointer(newReq, "/params/mcpServers")
	if !ok {
		t.Fatalf("mcpServers missing: %s", string(newReq))
	}
	srvs := decodeJSONArray(srvsRaw)
	if len(srvs) != 1 {
		t.Fatalf("expected 1 server, got %d", len(srvs))
	}
	typ, _ := strOf(srvs[0], "type")
	name, _ := strOf(srvs[0], "name")
	url, _ := strOf(srvs[0], "url")
	if typ != "http" || name != "vibevalley" || url != "http://127.0.0.1:8789/mcp" {
		t.Fatalf("unexpected server entry: %s", string(srvs[0]))
	}
	var parsed struct {
		Headers []acpKVWire `json:"headers"`
	}
	if err := json.Unmarshal(srvs[0], &parsed); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(parsed.Headers, acpKVWire{Name: "Authorization", Value: "Bearer vv-acp-token"}) {
		t.Fatalf("Authorization header missing: %+v", parsed.Headers)
	}
	if slices.ContainsFunc(parsed.Headers, func(h acpKVWire) bool { return strings.EqualFold(h.Name, mcp.HeaderProtocolVersion) }) {
		t.Fatalf("static MCP-Protocol-Version must not be emitted in ACP headers: %+v", parsed.Headers)
	}
}

func TestAcpGenericFixturePromptChildSessionsAndUsage(t *testing.T) {
	requirePython3(t)
	fixturePath, err := filepath.Abs(filepath.Join("..", "testdata", "fixtures", "go-acp.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fakeAgent := filepath.Join(dir, "fake-generic-acp")
	script := fmt.Sprintf(`#!/usr/bin/env python3
import json, sys

if "--version" in sys.argv:
    print("2.3.0")
    sys.exit(0)

with open(%q, "r", encoding="utf-8") as fh:
    table = json.load(fh)

for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    msg = json.loads(line)
    method = msg.get("method")
    msg_id = msg.get("id")
    for resp in table.get(method, []):
        out = json.loads(json.dumps(resp))
        if "id" in out and msg_id is not None:
            out["id"] = msg_id
        sys.stdout.write(json.dumps(out) + "\n")
        sys.stdout.flush()
`, fixturePath)
	if err := os.WriteFile(fakeAgent, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	rt := NewAcpRuntime(NewAcpAgentSpec("opencode", "OpenCode (ACP)", "opencode", "acp"))
	reqTimeout := 5 * time.Second
	sess, err := rt.Open(context.Background(), core.SessionOptions{
		Cwd:            dir,
		BinPath:        fakeAgent,
		RequestTimeout: &reqTimeout,
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer sess.Dispose(context.Background())

	if sess.ID() != "vendor-root" {
		t.Fatalf("expected session ID vendor-root, got %q", sess.ID())
	}

	evCh := sess.Events()
	if err := sess.Prompt(context.Background(), []core.ContentBlock{core.TextBlock("hi")}); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}

	var gotRootText, gotChildText bool
	var childPath []string
	var finishedEv core.Event
	for {
		ev := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
			return e.Kind.Type == core.EventTextDelta || e.Kind.Type == core.EventTurnFinished
		})
		if ev.Kind.Type == core.EventTextDelta {
			if len(ev.AgentPath) == 0 && ev.Kind.Text == "acp hello" {
				gotRootText = true
			}
			if len(ev.AgentPath) > 0 && ev.Kind.Text == "child chunk" {
				gotChildText = true
				childPath = ev.AgentPath
			}
		}
		if ev.Kind.Type == core.EventTurnFinished {
			finishedEv = ev
			break
		}
	}
	if !gotRootText || !gotChildText || !slices.Equal(childPath, []string{"vendor-child"}) {
		t.Fatalf("missing expected text events: root=%v child=%v path=%q", gotRootText, gotChildText, childPath)
	}
	if finishedEv.Kind.Reason != core.StopCompleted {
		t.Fatalf("expected StopCompleted, got %v", finishedEv.Kind.Reason)
	}
	if finishedEv.Kind.Usage.InputTokens == nil || *finishedEv.Kind.Usage.InputTokens != 650 {
		t.Fatalf("expected 650 input tokens on TurnFinished, got %+v", finishedEv.Kind.Usage)
	}
}

func TestAntigravityInteractionNeverAutoApprovedInBypassAndAuthBannerIntercepted(t *testing.T) {
	requirePython3(t)
	dir := t.TempDir()

	// 1. Auth URL stdout banner intercepted before JSON-RPC framing.
	authFake := filepath.Join(dir, "fake-agy-auth-banner")
	if err := os.WriteFile(authFake, []byte("#!/usr/bin/env python3\nimport sys\nsys.stdout.write('Open the following link to authenticate the ACP server: https://auth.example/login\\n')\nsys.stdout.flush()\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := NewAcpRuntime(NewAcpAgentSpec("antigravity", "Antigravity CLI", "agy", "acp"))
	reqTimeout := 15 * time.Second
	_, err := rt.Open(context.Background(), core.SessionOptions{
		Cwd:            dir,
		BinPath:        authFake,
		RequestTimeout: &reqTimeout,
	})
	if err == nil || !strings.Contains(err.Error(), "https://auth.example/login") {
		t.Fatalf("expected auth URL NotAvailable error, got %v", err)
	}

	// 2. Interaction question in Bypass mode MUST emit InteractionRequested and wait for user reply.
	fakeInt := filepath.Join(dir, "fake-agy-interaction")
	intScript := `#!/usr/bin/env python3
import json, sys

prompt_id = None
for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    msg = json.loads(line)
    method = msg.get("method")
    msg_id = msg.get("id")
    if method == "initialize":
        sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":msg_id,"result":{"protocolVersion":2,"agentCapabilities":{}}}) + "\n")
        sys.stdout.flush()
    elif method == "session/new":
        sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":msg_id,"result":{"sessionId":"sess-int-1"}}) + "\n")
        sys.stdout.flush()
    elif method == "session/prompt":
        prompt_id = msg_id
        # Send interaction_* permission request
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "id": 99,
            "method": "session/request_permission",
            "params": {
                "sessionId": "sess-int-1",
                "toolCall": {
                    "toolCallId": "interaction_1",
                    "title": "Pick env",
                    "rawInput": {"question": "Which env?"}
                },
                "options": [
                    {"optionId": "staging", "name": "Staging"},
                    {"optionId": "prod", "name": "Production"}
                ]
            }
        }) + "\n")
        sys.stdout.flush()
    elif msg_id == 99 and "result" in msg:
        chosen = msg["result"]["outcome"]["optionId"]
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": "sess-int-1",
                "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "picked:" + chosen}}
            }
        }) + "\n")
        sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":prompt_id,"result":{"stopReason":"end_turn"}}) + "\n")
        sys.stdout.flush()
`
	if err := os.WriteFile(fakeInt, []byte(intScript), 0o755); err != nil {
		t.Fatal(err)
	}
	sess, err := rt.Open(context.Background(), core.SessionOptions{
		Cwd:            dir,
		BinPath:        fakeInt,
		PermissionMode: core.PermissionBypass,
		UserQuestions:  core.UserQuestionsHost,
		RequestTimeout: &reqTimeout,
	})
	if err != nil {
		t.Fatalf("Open interaction session failed: %v", err)
	}
	defer sess.Dispose(context.Background())

	evCh := sess.Events()
	if err := sess.Prompt(context.Background(), []core.ContentBlock{core.TextBlock("deploy")}); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}

	intEv := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
		return e.Kind.Type == core.EventInteractionRequested
	})
	if intEv.Kind.QuestionText != "Which env?" || len(intEv.Kind.Options) != 2 {
		t.Fatalf("unexpected interaction event: %+v", intEv.Kind)
	}
	if err := sess.RespondInteraction(context.Background(), intEv.Kind.RequestID, core.InteractionDecision{
		Kind:     core.InteractionSelect,
		OptionID: "staging",
	}); err != nil {
		t.Fatalf("RespondInteraction failed: %v", err)
	}

	txtEv := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
		return e.Kind.Type == core.EventTextDelta
	})
	if txtEv.Kind.Text != "picked:staging" {
		t.Fatalf("expected picked:staging, got %q", txtEv.Kind.Text)
	}
	finEv := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
		return e.Kind.Type == core.EventTurnFinished
	})
	if finEv.Kind.Reason != core.StopCompleted {
		t.Fatalf("expected StopCompleted, got %v", finEv.Kind.Reason)
	}
}

func TestAntigravityDetachedBackgroundContinuationAndSilentErrorDetection(t *testing.T) {
	requirePython3(t)
	dir := t.TempDir()
	geminiDir := filepath.Join(dir, "gemini-home")
	convDir := filepath.Join(geminiDir, "antigravity-cli", "conversations")
	if err := os.MkdirAll(convDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(convDir, "sess-bg-1.db")
	createStepsDB(t, dbPath)

	fakeAgy := filepath.Join(dir, "fake-agy-bg")
	script := fmt.Sprintf(`#!/usr/bin/env python3
import json, sqlite3, sys, time

db_path = %q
for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    msg = json.loads(line)
    method = msg.get("method")
    msg_id = msg.get("id")
    if method == "initialize":
        sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":msg_id,"result":{"protocolVersion":2,"agentCapabilities":{}}}) + "\n")
        sys.stdout.flush()
    elif method == "session/new":
        sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":msg_id,"result":{"sessionId":"sess-bg-1"}}) + "\n")
        sys.stdout.flush()
    elif method == "session/prompt":
        text = msg["params"]["prompt"][0]["text"]
        if text == "detached":
            # Open a non-daemon execute tool, return end_turn, then finish tool & emit usage_update.
            sys.stdout.write(json.dumps({
                "jsonrpc":"2.0","method":"session/update",
                "params":{"sessionId":"sess-bg-1","update":{
                    "sessionUpdate":"tool_call","toolCallId":"bg-1","title":"run_command","kind":"execute","status":"in_progress",
                    "rawInput":{"CommandLine":"sleep 1"}
                }}
            }) + "\n")
            sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":msg_id,"result":{"stopReason":"end_turn"}}) + "\n")
            sys.stdout.flush()
            time.sleep(0.05)
            sys.stdout.write(json.dumps({
                "jsonrpc":"2.0","method":"session/update",
                "params":{"sessionId":"sess-bg-1","update":{
                    "sessionUpdate":"tool_call_update","toolCallId":"bg-1","status":"completed","rawOutput":"bg done"
                }}
            }) + "\n")
            sys.stdout.write(json.dumps({
                "jsonrpc":"2.0","method":"session/update",
                "params":{"sessionId":"sess-bg-1","update":{
                    "sessionUpdate":"usage_update","used":100,"size":1000
                }}
            }) + "\n")
            sys.stdout.flush()
        else:
            conn = sqlite3.connect(db_path)
            conn.execute(
                "INSERT INTO steps (idx, step_type, step_payload) VALUES (?, ?, ?)",
                (1, 17, b"Error 400, Message: Invalid thinking signature, Status: INVALID_THINKING_SIGNATURE"),
            )
            conn.commit()
            conn.close()
            sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":msg_id,"result":{"stopReason":"end_turn"}}) + "\n")
            sys.stdout.flush()
`, dbPath)
	if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	rt := NewAcpRuntime(NewAcpAgentSpec("antigravity", "Antigravity CLI", "agy", "acp"))
	reqTimeout := 15 * time.Second
	sess, err := rt.Open(context.Background(), core.SessionOptions{
		Cwd:            dir,
		BinPath:        fakeAgy,
		Env:            []core.EnvVar{{Key: "GEMINI_HOME", Value: geminiDir}},
		RequestTimeout: &reqTimeout,
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer sess.Dispose(context.Background())

	evCh := sess.Events()
	if err := sess.Prompt(context.Background(), []core.ContentBlock{core.TextBlock("detached")}); err != nil {
		t.Fatalf("Prompt detached failed: %v", err)
	}

	var sawToolFinish bool
	for {
		ev := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
			return e.Kind.Type == core.EventToolCallFinished || e.Kind.Type == core.EventTurnFinished
		})
		if ev.Kind.Type == core.EventToolCallFinished && ev.Kind.ID == "bg-1" && ev.Kind.Output == "bg done" {
			sawToolFinish = true
		}
		if ev.Kind.Type == core.EventTurnFinished {
			if !sawToolFinish {
				t.Fatalf("TurnFinished fired before background tool finished!")
			}
			if ev.Kind.Reason != core.StopCompleted {
				t.Fatalf("expected StopCompleted, got %v", ev.Kind.Reason)
			}
			break
		}
	}

	// Second turn: fake agent writes silent INVALID_THINKING_SIGNATURE step_type=17 during prompt -> StopError + unresumable.
	if err := sess.Prompt(context.Background(), []core.ContentBlock{core.TextBlock("silent-err")}); err != nil {
		t.Fatalf("Prompt silent-err failed: %v", err)
	}
	var gotErrMsg string
	for {
		ev := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
			return e.Kind.Type == core.EventError || e.Kind.Type == core.EventTurnFinished
		})
		if ev.Kind.Type == core.EventError {
			gotErrMsg = ev.Kind.Message
		}
		if ev.Kind.Type == core.EventTurnFinished {
			if ev.Kind.Reason != core.StopError {
				t.Fatalf("expected StopError for silent DB error, got %v", ev.Kind.Reason)
			}
			break
		}
	}
	if !strings.Contains(gotErrMsg, "INVALID_THINKING_SIGNATURE") {
		t.Fatalf("expected INVALID_THINKING_SIGNATURE error, got %q", gotErrMsg)
	}
	if sess.ResumeID() != nil {
		t.Fatalf("expected session marked unresumable after INVALID_THINKING_SIGNATURE, got %v", *sess.ResumeID())
	}
}
