package oar

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func writeFakePiRPCBinary(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake pi script")
	}
	script := `#!/usr/bin/env python3
import json, sys

if "--version" in sys.argv:
    print("1.9.0")
    sys.exit(0)

def emit(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    req = json.loads(line)
    t = req.get("type")
    rid = req.get("id", "")

    if t == "get_state":
        emit({
            "id": rid, "type": "response", "command": "get_state", "success": True,
            "data": {
                "model": {"id": "claude-sonnet-4-6", "name": "Claude Sonnet 4.6", "provider": "anthropic", "reasoning": True, "contextWindow": 200000},
                "thinkingLevel": "medium",
                "sessionFile": "/tmp/pi-fake-session.jsonl",
                "sessionId": "pi-fake-1",
                "sessionName": "Pi Fake Session",
            }
        })
    elif t == "get_available_models":
        emit({
            "id": rid, "type": "response", "command": "get_available_models", "success": True,
            "data": {
                "models": [
                    {"id": "claude-sonnet-4-6", "name": "Claude Sonnet 4.6", "provider": "anthropic", "reasoning": True, "contextWindow": 200000},
                    {"id": "gpt-6-astra", "name": "GPT-6 Astra", "provider": "openai", "reasoning": True, "contextWindow": 272000},
                ]
            }
        })
    elif t == "get_available_thinking_levels":
        emit({
            "id": rid, "type": "response", "command": "get_available_thinking_levels", "success": True,
            "data": {"levels": ["off", "low", "medium", "high", "xhigh"]}
        })
    elif t == "set_model":
        emit({"id": rid, "type": "response", "command": "set_model", "success": True, "data": {"id": req.get("modelId"), "provider": req.get("provider")}})
    elif t == "set_thinking_level":
        emit({"id": rid, "type": "response", "command": "set_thinking_level", "success": True})
    elif t == "compact":
        emit({"id": rid, "type": "response", "command": "compact", "success": True})
        emit({"type": "compaction_end", "reason": "manual", "tokensBefore": 5000, "tokensAfter": 1200})
    elif t == "clear_queue":
        emit({"id": rid, "type": "response", "command": "clear_queue", "success": True, "data": {"steering": [], "followUp": []}})
    elif t == "abort":
        emit({"id": rid, "type": "response", "command": "abort", "success": True})
        emit({"type": "agent_settled", "aborted": True})
    elif t == "steer":
        emit({"id": rid, "type": "response", "command": "steer", "success": True, "data": {"disposition": "queued"}})
    elif t == "prompt":
        msg = req.get("message", "")
        emit({"id": rid, "type": "response", "command": "prompt", "success": True, "data": {"disposition": "started"}})
        emit({"type": "extension_ui_request", "id": "ui-title", "method": "setTitle", "title": "Updated Pi Title"})
        emit({"type": "extension_ui_request", "id": "ui-note", "method": "notify", "message": "Pi hook ready", "notifyType": "info"})
        if "confirm" in msg:
            emit({"type": "extension_ui_request", "id": "ui-confirm-1", "method": "confirm", "title": "Run command?", "message": "Allow running deploy?"})
            continue
        if "select" in msg:
            emit({"type": "extension_ui_request", "id": "ui-select-1", "method": "select", "title": "Pick env", "options": ["staging", "prod"]})
            continue
        emit({"type": "message_update", "assistantMessageEvent": {"type": "thinking_delta", "delta": "Checking repo..."}})
        emit({"type": "tool_execution_start", "toolCallId": "tc-1", "toolName": "write", "args": {"path": "hello.txt", "content": "hi"}})
        emit({"type": "tool_execution_end", "toolCallId": "tc-1", "toolName": "write", "isError": False, "result": {"content": [{"type": "text", "text": "wrote hello.txt"}]}})
        emit({"type": "message_update", "usage": {"input": 120, "output": 45, "cost": {"total": 0.002}}, "assistantMessageEvent": {"type": "text_delta", "delta": "Hello from Pi: " + msg}})
        emit({"type": "message_end", "message": {"role": "assistant", "stopReason": "stop", "usage": {"input": 120, "output": 45, "cost": {"total": 0.002}}}})
        emit({"type": "agent_settled", "aborted": False})
    elif t == "extension_ui_response":
        uid = req.get("id")
        if uid == "ui-confirm-1":
            val = "confirmed" if req.get("confirmed") else "declined"
            emit({"type": "message_update", "assistantMessageEvent": {"type": "text_delta", "delta": "confirm=" + val}})
            emit({"type": "agent_settled", "aborted": False})
        elif uid == "ui-select-1":
            emit({"type": "message_update", "assistantMessageEvent": {"type": "text_delta", "delta": "picked=" + str(req.get("value"))}})
            emit({"type": "agent_settled", "aborted": False})
`
	binPath := filepath.Join(dir, "fake-pi")
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pi: %v", err)
	}
	return binPath
}

func TestPiRuntimeEndToEndRPCAndExtensionUI(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 required for fake pi rpc test")
	}
	dir := t.TempDir()
	bin := writeFakePiRPCBinary(t, dir)
	core.SetBinary("pi", bin)
	t.Cleanup(func() { core.SetBinary("pi", "") })

	rt := newPiRuntime()
	if rt.ID() != "pi" || rt.DisplayName() != "Pi" {
		t.Fatalf("unexpected runtime id/name: %q / %q", rt.ID(), rt.DisplayName())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. DefaultRuntimes places antigravity #1 and pi #2.
	reg := DefaultRuntimes()
	list := reg.List()
	if len(list) < 2 || list[0].ID() != "acp:antigravity" && list[0].ID() != "antigravity" {
		t.Fatalf("expected antigravity first in DefaultRuntimes, got %q", list[0].ID())
	}
	if list[1].ID() != "pi" {
		t.Fatalf("expected pi second in DefaultRuntimes, got %q", list[1].ID())
	}

	// 2. ListModels queries RPC and returns qualified provider/id + thinking levels.
	models, err := rt.ListModels(ctx)
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 || models[0].ID != "anthropic/claude-sonnet-4-6" || !models[0].IsDefault {
		t.Fatalf("unexpected models: %+v", models)
	}

	// 3. Open + streaming turn + tool_execution + FileChanged + Usage + extension UI title/notify.
	sess, err := rt.Open(ctx, core.SessionOptions{
		Cwd:           dir,
		UserQuestions: core.UserQuestionsHost,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sess.Dispose(context.Background())

	if rid := sess.ResumeID(); rid == nil || *rid != "/tmp/pi-fake-session.jsonl" {
		t.Fatalf("unexpected ResumeID: %v", rid)
	}
	events := sess.EventsWithHistory()

	if err := sess.Prompt(ctx, []core.ContentBlock{core.TextBlock("ping")}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}

	var gotThinking, gotText, gotToolStart, gotToolEnd, gotFileChanged, gotNotice, gotFinish bool
	deadline := time.After(5 * time.Second)
	for !gotFinish {
		select {
		case ev := <-events:
			switch ev.Kind.Type {
			case core.EventThinkingDelta:
				gotThinking = gotThinking || strings.Contains(ev.Kind.Text, "Checking")
			case core.EventTextDelta:
				gotText = gotText || strings.Contains(ev.Kind.Text, "Hello from Pi: ping")
			case core.EventToolCallStarted:
				gotToolStart = gotToolStart || ev.Kind.Name == "write"
			case core.EventToolCallFinished:
				gotToolEnd = gotToolEnd || (ev.Kind.OK && strings.Contains(ev.Kind.Output, "wrote hello.txt"))
			case core.EventFileChanged:
				gotFileChanged = gotFileChanged || ev.Kind.Path == "hello.txt"
			case core.EventHookNotice:
				gotNotice = gotNotice || strings.Contains(ev.Kind.Message, "Pi hook ready")
			case core.EventTurnFinished:
				gotFinish = true
			}
		case <-deadline:
			t.Fatalf("timeout waiting for turn finish")
		}
	}
	if !gotThinking || !gotText || !gotToolStart || !gotToolEnd || !gotFileChanged || !gotNotice {
		t.Fatalf("missing turn events: thinking=%v text=%v toolStart=%v toolEnd=%v file=%v notice=%v",
			gotThinking, gotText, gotToolStart, gotToolEnd, gotFileChanged, gotNotice)
	}
	if title := sess.SessionTitle(); title == nil || *title != "Updated Pi Title" {
		t.Fatalf("expected updated session title, got %v", title)
	}

	// 4. SetConfig (bare model ID resolved from catalog + thinking level).
	newModel := "gpt-6-astra"
	newEffort := "high"
	if err := sess.SetConfig(ctx, &newModel, &newEffort, nil); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}

	// 5. extension_ui_request: confirm -> RespondInteraction -> completes turn.
	if err := sess.Prompt(ctx, []core.ContentBlock{core.TextBlock("please confirm")}); err != nil {
		t.Fatalf("Prompt confirm: %v", err)
	}
	var confirmOut string
	gotFinish = false
	deadline = time.After(5 * time.Second)
	for !gotFinish {
		select {
		case ev := <-events:
			switch ev.Kind.Type {
			case core.EventInteractionRequested:
				if ev.Kind.RequestID != "ui-confirm-1" {
					t.Fatalf("unexpected confirm request id: %q", ev.Kind.RequestID)
				}
				if err := sess.RespondInteraction(ctx, ev.Kind.RequestID, core.InteractionDecision{Kind: core.InteractionSelect, OptionID: "confirm"}); err != nil {
					t.Fatalf("RespondInteraction confirm: %v", err)
				}
			case core.EventTextDelta:
				confirmOut += ev.Kind.Text
			case core.EventTurnFinished:
				gotFinish = true
			}
		case <-deadline:
			t.Fatalf("timeout waiting for confirm turn")
		}
	}
	if confirmOut != "confirm=confirmed" {
		t.Fatalf("confirm output = %q, want confirm=confirmed", confirmOut)
	}

	// 6. extension_ui_request: select -> RespondInteraction -> completes turn.
	if err := sess.Prompt(ctx, []core.ContentBlock{core.TextBlock("please select")}); err != nil {
		t.Fatalf("Prompt select: %v", err)
	}
	var selectOut string
	gotFinish = false
	deadline = time.After(5 * time.Second)
	for !gotFinish {
		select {
		case ev := <-events:
			switch ev.Kind.Type {
			case core.EventInteractionRequested:
				if len(ev.Kind.Options) != 2 || ev.Kind.Options[1].Label != "prod" {
					t.Fatalf("unexpected select options: %+v", ev.Kind.Options)
				}
				if err := sess.RespondInteraction(ctx, ev.Kind.RequestID, core.InteractionDecision{Kind: core.InteractionSelect, OptionID: ev.Kind.Options[1].ID}); err != nil {
					t.Fatalf("RespondInteraction select: %v", err)
				}
			case core.EventTextDelta:
				selectOut += ev.Kind.Text
			case core.EventTurnFinished:
				gotFinish = true
			}
		case <-deadline:
			t.Fatalf("timeout waiting for select turn")
		}
	}
	if selectOut != "picked=prod" {
		t.Fatalf("select output = %q, want picked=prod", selectOut)
	}
}

func TestPiRuntimeRealCLIIntegration(t *testing.T) {
	if _, err := exec.LookPath("pi"); err != nil {
		t.Skip("pi binary not installed on PATH")
	}
	core.SetBinary("pi", "")
	rt := newPiRuntime()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	inst := rt.Installation(ctx)
	if inst.Kind != core.InstallAvailable {
		t.Fatalf("expected pi installed, got %+v", inst)
	}
	models, err := rt.ListModels(ctx)
	if err != nil {
		t.Fatalf("real pi ListModels: %v", err)
	}
	if len(models) == 0 {
		t.Fatalf("expected non-empty model list from real pi CLI")
	}
}

func TestPiRuntimeRegistersMcpServersViaExtensionAndCleansUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake pi script")
	}
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args.txt")
	extCopy := filepath.Join(dir, "ext.mjs")
	script := `#!/usr/bin/env python3
import json, os, shutil, sys
if "--version" in sys.argv:
    print("1.11.0"); sys.exit(0)
with open(` + `"` + argsLog + `"` + `, "w") as f:
    f.write("\n".join(sys.argv[1:]))
if "--extension" in sys.argv:
    idx = sys.argv.index("--extension")
    shutil.copyfile(sys.argv[idx + 1], ` + `"` + extCopy + `"` + `)
for raw in sys.stdin:
    req = json.loads(raw)
    t = req.get("type")
    rid = req.get("id", "")
    if t == "get_state":
        sys.stdout.write(json.dumps({"id": rid, "type": "response", "command": "get_state", "success": True, "data": {"sessionId": "pi-mcp-1"}}) + "\n")
    elif t == "get_available_models":
        sys.stdout.write(json.dumps({"id": rid, "type": "response", "command": "get_available_models", "success": True, "data": {"models": []}}) + "\n")
    sys.stdout.flush()
`
	bin := filepath.Join(dir, "fake-pi-mcp")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := newPiRuntime()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sess, err := rt.Open(ctx, core.SessionOptions{
		Cwd:     dir,
		BinPath: bin,
		McpServers: []core.McpServer{
			{
				Kind:      core.McpServerHttp,
				Name:      "vibevalley",
				URL:       "http://127.0.0.1:8789/mcp",
				Headers:   []core.EnvVar{{Key: "Authorization", Value: "Bearer tok"}, {Key: "MCP-Protocol-Version", Value: "2026-07-28"}},
				Stateless: true,
			},
			core.NewStdioMcpServer("local-helper", "/usr/bin/env", []string{"helper"}, []core.EnvVar{{Key: "FOO", Value: "bar"}}, nil),
		},
	})
	if err != nil {
		t.Fatalf("Open with McpServers: %v", err)
	}
	rawArgs, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	parts := strings.Split(string(rawArgs), "\n")
	var extPath string
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "--extension" {
			extPath = parts[i+1]
		}
	}
	if extPath == "" {
		t.Fatalf("expected --extension passed to pi, got args=%q", string(rawArgs))
	}
	extBody, err := os.ReadFile(extCopy)
	if err != nil {
		t.Fatalf("read copied extension: %v", err)
	}
	src := string(extBody)
	if !strings.Contains(src, `pi.registerMcpServer("vibevalley"`) ||
		!strings.Contains(src, `"url":"http://127.0.0.1:8789/mcp"`) ||
		!strings.Contains(src, `"exposure":"direct"`) ||
		!strings.Contains(src, `"Authorization":"Bearer tok"`) ||
		strings.Contains(src, "MCP-Protocol-Version") ||
		!strings.Contains(src, `pi.registerMcpServer("local-helper"`) ||
		!strings.Contains(src, `"command":"/usr/bin/env"`) {
		t.Fatalf("unexpected generated pi MCP extension:\n%s", src)
	}
	sess.Dispose(context.Background())
	if _, err := os.Stat(filepath.Dir(extPath)); !os.IsNotExist(err) {
		t.Fatalf("expected pi MCP secrets dir removed on Dispose, stat err=%v", err)
	}
}
