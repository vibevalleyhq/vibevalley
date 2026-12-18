package acp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestAcpAgentSpecFromCommandLineAndBuiltins(t *testing.T) {
	spec, err := AcpAgentSpecFromCommandLine("acp:custom", "Custom Agent", `"/opt/my agent" --flag 'hello world' escaped\ arg`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spec.ID != "acp:custom" || spec.DisplayName != "Custom Agent" || spec.Command != "/opt/my agent" {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	wantArgs := []string{"--flag", "hello world", "escaped arg"}
	if !slices.Equal(spec.Args, wantArgs) {
		t.Fatalf("args mismatch: got %q, want %q", spec.Args, wantArgs)
	}

	if _, err := AcpAgentSpecFromCommandLine("x", "X", "   "); err == nil {
		t.Fatalf("expected error on empty command line")
	}
	if _, err := AcpAgentSpecFromCommandLine("x", "X", `my-agent "unterminated`); err == nil {
		t.Fatalf("expected error on unterminated quote")
	}

	builtins := BuiltinAgents()
	ids := make([]string, len(builtins))
	for i, b := range builtins {
		ids[i] = b.ID
	}
	wantIDs := []string{"antigravity", "dsh", "grok", "codebuddy", "opencode", "minimax-code"}
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("builtin ids mismatch: got %q, want %q", ids, wantIDs)
	}

	if FlavorOf("antigravity") != FlavorAntigravity || FlavorOf("acp:antigravity") != FlavorAntigravity {
		t.Fatalf("expected FlavorAntigravity")
	}
	if FlavorOf("opencode") != FlavorGeneric || FlavorOf("dsh") != FlavorGeneric {
		t.Fatalf("expected FlavorGeneric")
	}
	if !IsDSHRuntime("dsh") || !IsDSHRuntime("acp:dsh") || !IsDSHRuntime("deepseek-harness") || IsDSHRuntime("opencode") {
		t.Fatalf("unexpected IsDSHRuntime classification")
	}
}

func TestOptionSetAndMatchingMode(t *testing.T) {
	opts := OptionSetFromJSON(json.RawMessage(`[
		{"kind":"allow_once","optionId":"once"},
		{"kind":"allow_always","optionId":"always"},
		{"kind":"reject_once","optionId":"deny"}
	]`))
	id, err := opts.Pick(core.AllowOnce())
	if err != nil || id == nil || *id != "once" {
		t.Fatalf("AllowOnce pick mismatch: id=%v err=%v", id, err)
	}
	id, err = opts.Pick(core.AllowAlways())
	if err != nil || id == nil || *id != "always" {
		t.Fatalf("AllowAlways pick mismatch: id=%v err=%v", id, err)
	}
	id, err = opts.Pick(core.Deny(nil))
	if err != nil || id == nil || *id != "deny" {
		t.Fatalf("Deny pick mismatch: id=%v err=%v", id, err)
	}

	emptyOpts := OptionSetFromJSON(json.RawMessage(`[]`))
	if _, err := emptyOpts.Pick(core.AllowOnce()); err == nil {
		t.Fatalf("expected error when no allow option exists")
	}
	if id, err := emptyOpts.Pick(core.Deny(nil)); err != nil || id != nil {
		t.Fatalf("expected cancelled (nil, nil) on deny with no reject option, got id=%v err=%v", id, err)
	}

	avail := []string{"build", "accept-edits", "plan_mode", "yolo"}
	if m, ok := MatchingMode(core.PermissionAcceptEdits, avail); !ok || m != "accept-edits" {
		t.Fatalf("AcceptEdits match: got %q %v", m, ok)
	}
	if m, ok := MatchingMode(core.PermissionPlan, avail); !ok || m != "plan_mode" {
		t.Fatalf("Plan match: got %q %v", m, ok)
	}
	if m, ok := MatchingMode(core.PermissionBypass, avail); !ok || m != "yolo" {
		t.Fatalf("Bypass match: got %q %v", m, ok)
	}
	if _, ok := MatchingMode(core.PermissionAsk, avail); ok {
		t.Fatalf("Ask should not match any wire mode")
	}
}

func TestAllowOnceNeverSelectsPersistentGrant(t *testing.T) {
	opts := OptionSetFromJSON(json.RawMessage(`[{"kind":"allow_always","optionId":"persistent"},{"kind":"reject_once","optionId":"reject"}]`))
	if id, err := opts.Pick(core.AllowOnce()); err == nil || id != nil {
		t.Fatalf("allow_once without an exact choice: id=%v error=%v", id, err)
	}
	if id, err := opts.Pick(core.AllowAlways()); err != nil || id == nil || *id != "persistent" {
		t.Fatalf("explicit persistent grant: id=%v error=%v", id, err)
	}
	// A failed single-use choice must leave the live request available to deny.
	d := AcpDriver{shared: &acpShared{pending: core.NewPendingTable[*pendingPermission]()}}
	d.shared.pending.Insert("req", &pendingPermission{options: opts})
	if err := d.RespondPermission(t.Context(), "req", core.AllowOnce()); err == nil {
		t.Fatal("accepted an unsupported one-time grant")
	}
	if err := d.RespondPermission(t.Context(), "req", core.Deny(nil)); err != nil {
		t.Fatalf("cannot deny the pending request after an unsupported grant: %v", err)
	}
}

func TestAcpSessionNewFromOpencodeFixtureListsModels(t *testing.T) {
	fixturePath := filepath.Join("..", "testdata", "fixtures", "acp-opencode-error.jsonl")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixturePath, err)
	}
	type fixtureLine struct {
		Dir  string          `json:"dir"`
		Line json.RawMessage `json:"line"`
	}
	var sessionResult json.RawMessage
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var fl fixtureLine
		if err := json.Unmarshal([]byte(trimmed), &fl); err != nil {
			t.Fatalf("parse fixture line: %v", err)
		}
		if fl.Dir != "recv" {
			continue
		}
		obj := decodeJSONObj(fl.Line)
		if res, ok := obj["result"]; ok {
			if _, hasSID := strOf(res, "sessionId"); hasSID {
				sessionResult = res
				break
			}
		}
	}
	if len(sessionResult) == 0 {
		t.Fatalf("session/new result not found in fixture")
	}
	models := ModelsOf(sessionResult)
	if len(models) <= 10 {
		t.Fatalf("expected > 10 models, got %d", len(models))
	}
	hasDefault := false
	for _, m := range models {
		if m.ID == "" {
			t.Fatalf("found empty model ID")
		}
		if m.ID == "opencode/gemini-4-carbon" && m.IsDefault {
			hasDefault = true
		}
	}
	if !hasDefault {
		t.Fatalf("expected opencode/gemini-4-carbon to be marked IsDefault")
	}
	cfgOpts, ok := sessionConfigOptions(sessionResult)
	if !ok {
		t.Fatalf("expected configOptions")
	}
	levels, defEffort := ExtractEffortConfig(cfgOpts)
	if !slices.Equal(levels, []string{"low", "medium", "high", "default"}) {
		t.Fatalf("unexpected effort levels: %q", levels)
	}
	if defEffort == nil || *defEffort != "default" {
		t.Fatalf("unexpected default effort: %v", defEffort)
	}
}

func TestDeepSeekHarnessAcpModelsPermissionsAndResume(t *testing.T) {
	requirePython3(t)
	dir := t.TempDir()
	fakeDSH := filepath.Join(dir, "fake-dsh")
	script := `#!/usr/bin/env python3
import json, os, sys

if sys.argv[1:] != ["--profile", "acp"]:
    sys.stderr.write(f"unexpected args: {sys.argv[1:]}\n")
    sys.exit(2)

FLASH = '["deepseek-official","deepseek-v4-flash"]'
PRO = '["deepseek-official","deepseek-v4-pro"]'
cur_model = FLASH
cur_effort = "medium"

def config_options(model, effort):
    opts = [{
        "id": "model",
        "name": "Model",
        "category": "model",
        "type": "select",
        "currentValue": model,
        "options": [{
            "group": "deepseek-official",
            "name": "DeepSeek",
            "options": [
                {"value": FLASH, "name": "deepseek-v4-flash"},
                {"value": PRO, "name": "deepseek-v4-pro"},
            ],
        }],
    }]
    if model == PRO:
        opts.append({
            "id": "reasoning_effort",
            "name": "Reasoning Effort",
            "category": "thought_level",
            "type": "select",
            "currentValue": effort,
            "options": [
                {"value": "low", "name": "Low"},
                {"value": "medium", "name": "Medium"},
                {"value": "high", "name": "High"},
            ],
        })
    return opts

pending_perm_id = None
pending_prompt_id = None

for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    msg = json.loads(line)
    if "method" not in msg and msg.get("id") == pending_perm_id:
        opt = msg.get("result", {}).get("outcome", {}).get("optionId", "")
        mode = os.environ.get("DSH_PERMISSION_MODE", "")
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": "dsh-sess-1",
                "update": {
                    "sessionUpdate": "agent_message_chunk",
                    "content": {"type": "text", "text": f"dsh:{mode}:{opt}"},
                },
            },
        }) + "\n")
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "id": pending_prompt_id,
            "result": {"stopReason": "end_turn"},
        }) + "\n")
        sys.stdout.flush()
        continue

    method = msg.get("method")
    mid = msg.get("id")
    params = msg.get("params") or {}
    if method == "initialize":
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "id": mid,
            "result": {
                "protocolVersion": 1,
                "agentInfo": {"name": "deepseek-harness-acp", "version": "0.2.0"},
                "agentCapabilities": {
                    "mcpCapabilities": {"http": True},
                    "promptCapabilities": {"image": False, "audio": False, "embeddedContext": False},
                    "sessionCapabilities": {"close": {}, "list": {}, "resume": {}},
                },
                "authMethods": [],
            },
        }) + "\n")
    elif method == "session/new":
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "id": mid,
            "result": {
                "sessionId": "dsh-sess-1",
                "configOptions": config_options(cur_model, cur_effort),
            },
        }) + "\n")
    elif method == "session/resume":
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "id": mid,
            "result": {
                "configOptions": config_options(cur_model, cur_effort),
            },
        }) + "\n")
    elif method == "session/set_config_option":
        cid = params.get("configId")
        val = params.get("value")
        if cid == "model":
            cur_model = val
        elif cid == "reasoning_effort":
            cur_effort = val
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "id": mid,
            "result": {"configOptions": config_options(cur_model, cur_effort)},
        }) + "\n")
    elif method == "session/prompt":
        pending_prompt_id = mid
        pending_perm_id = 9001
        sys.stdout.write(json.dumps({
            "jsonrpc": "2.0",
            "id": pending_perm_id,
            "method": "session/request_permission",
            "params": {
                "sessionId": params.get("sessionId"),
                "toolCall": {"toolCallId": "tc-1", "title": "bash: ls", "kind": "execute"},
                "options": [
                    {"optionId": "allow-once", "name": "Allow once", "kind": "allow_once"},
                    {"optionId": "reject-once", "name": "Reject", "kind": "reject_once"},
                ],
            },
        }) + "\n")
    sys.stdout.flush()
`
	if err := os.WriteFile(fakeDSH, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	rt := NewAcpRuntime(NewAcpAgentSpec("dsh", "DeepSeek Harness", fakeDSH, "--profile", "acp"))
	models, err := rt.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels failed: %v", err)
	}
	if len(models) != 2 || models[0].DisplayName != "deepseek-v4-flash" || !models[0].IsDefault {
		t.Fatalf("unexpected models: %+v", models)
	}
	if !slices.Equal(models[1].EffortLevels, []string{"low", "medium", "high"}) {
		t.Fatalf("expected probed reasoning_effort levels on pro model, got %+v", models[1])
	}

	reqTimeout := 5 * time.Second
	sess, err := rt.Open(context.Background(), core.SessionOptions{
		Cwd:            dir,
		BinPath:        fakeDSH,
		PermissionMode: core.PermissionPlan,
		RequestTimeout: &reqTimeout,
	})
	if err != nil {
		t.Fatalf("Open in PermissionPlan failed: %v", err)
	}
	defer sess.Dispose(context.Background())

	evCh := sess.Events()
	if err := sess.Prompt(context.Background(), []core.ContentBlock{core.TextBlock("inspect")}); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	permEv := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
		return e.Kind.Type == core.EventPermissionRequested
	})
	if err := sess.RespondPermission(context.Background(), permEv.Kind.RequestID, core.AllowOnce()); err != nil {
		t.Fatalf("RespondPermission failed: %v", err)
	}

	var gotText string
	var gotTextSb363 strings.Builder
	for {
		ev := waitEvent(t, evCh, 5*time.Second, func(e core.Event) bool {
			return e.Kind.Type == core.EventTextDelta || e.Kind.Type == core.EventTurnFinished
		})
		if ev.Kind.Type == core.EventTextDelta {
			gotTextSb363.WriteString(ev.Kind.Text)
		}
		if ev.Kind.Type == core.EventTurnFinished {
			break
		}
	}
	gotText += gotTextSb363.String()
	if gotText != "dsh:read-only:allow-once" {
		t.Fatalf("expected DSH_PERMISSION_MODE=read-only and allow-once, got %q", gotText)
	}

	bypass := core.PermissionBypass
	if err := sess.SetConfig(context.Background(), nil, nil, &bypass); err == nil {
		t.Fatalf("expected SetConfig permission mode change on dsh to report UnsupportedError for launch recycle")
	}
}

func TestResolveSupportedEffortMapsAliasesForDeepSeekHarness(t *testing.T) {
	cfgOpts := []json.RawMessage{
		json.RawMessage(`{
			"id": "reasoning_effort",
			"category": "thought_level",
			"type": "select",
			"currentValue": "high",
			"options": [
				{"value": "off", "name": "Off"},
				{"value": "low", "name": "Low"},
				{"value": "high", "name": "High"},
				{"value": "max", "name": "Max"}
			]
		}`),
	}
	cases := map[string]string{
		"medium":  "high",
		"xhigh":   "max",
		"minimal": "low",
		"none":    "off",
		"low":     "low",
		"bogus":   "bogus",
	}
	for in, want := range cases {
		if got := resolveSupportedEffort(in, cfgOpts); got != want {
			t.Fatalf("resolveSupportedEffort(%q) = %q, want %q", in, got, want)
		}
	}
}
