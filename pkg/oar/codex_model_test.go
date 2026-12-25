package oar

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestApplyCodexConfiguredDefault(t *testing.T) {
	high := "high"
	med := "medium"
	catalog := []core.ModelInfo{
		{
			ID:            "gpt-6-luna",
			DisplayName:   "GPT-6 Luna",
			EffortLevels:  []string{"low", "medium", "high"},
			DefaultEffort: &med,
			IsDefault:     true,
		},
		{
			ID:            "gpt-6.3-astra",
			DisplayName:   "GPT-6.3 Astra",
			EffortLevels:  []string{"low", "medium", "high", "xhigh"},
			DefaultEffort: &med,
			IsDefault:     false,
		},
	}

	cfgModel := "gpt-6.3-astra"
	got := applyCodexConfiguredDefault(append([]core.ModelInfo(nil), catalog...), &cfgModel, &high)
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}
	if got[0].IsDefault {
		t.Fatalf("expected catalog default gpt-6-luna to be cleared")
	}
	if !got[1].IsDefault {
		t.Fatalf("expected configured model gpt-6.3-astra to become IsDefault")
	}
	if got[1].DefaultEffort == nil || *got[1].DefaultEffort != "high" {
		t.Fatalf("expected DefaultEffort=high, got %v", got[1].DefaultEffort)
	}

	customModel := "custom-provider/my-codex-model"
	gotCustom := applyCodexConfiguredDefault(append([]core.ModelInfo(nil), catalog...), &customModel, &high)
	if len(gotCustom) != 3 {
		t.Fatalf("len(gotCustom) = %d, want 3", len(gotCustom))
	}
	if gotCustom[0].ID != customModel || !gotCustom[0].IsDefault {
		t.Fatalf("expected custom model prepended as IsDefault, got %+v", gotCustom[0])
	}
	if gotCustom[1].IsDefault || gotCustom[2].IsDefault {
		t.Fatalf("expected catalog models IsDefault=false when custom model configured")
	}
}

func TestCodexDriverSetConfigAndTurnStartWire(t *testing.T) {
	initialModel := "gpt-6.2-sol"
	initialEffort := "medium"
	sess := &codexSessionState{
		threadID: "thr-1",
		model:    &initialModel,
		effort:   &initialEffort,
	}
	shared := &codexShared{session: sess}
	drv := &codexDriver{shared: shared}

	w0 := sess.buildTurnStartWire([]json.RawMessage{json.RawMessage(`{"type":"text","text":"hi"}`)})
	if w0.Model == nil || *w0.Model != "gpt-6.2-sol" {
		t.Fatalf("initial wire model = %v, want gpt-6.2-sol", w0.Model)
	}
	if w0.ApprovalPolicy != nil || w0.SandboxPolicy != nil {
		t.Fatalf("expected no policy override before SetConfig, got approval=%v sandbox=%v", w0.ApprovalPolicy, w0.SandboxPolicy)
	}

	nextModel := "gpt-6.3-astra"
	nextEffort := "high"
	nextPerm := core.PermissionBypass
	if err := drv.SetConfig(context.Background(), &nextModel, &nextEffort, &nextPerm); err != nil {
		t.Fatalf("SetConfig error: %v", err)
	}

	w1 := sess.buildTurnStartWire([]json.RawMessage{json.RawMessage(`{"type":"text","text":"go"}`)})
	if w1.Model == nil || *w1.Model != "gpt-6.3-astra" {
		t.Fatalf("updated wire model = %v, want gpt-6.3-astra", w1.Model)
	}
	if w1.Effort == nil || *w1.Effort != "high" {
		t.Fatalf("updated wire effort = %v, want high", w1.Effort)
	}
	if w1.ApprovalPolicy == nil || *w1.ApprovalPolicy != "never" {
		t.Fatalf("updated wire approvalPolicy = %v, want never", w1.ApprovalPolicy)
	}
	if w1.SandboxPolicy == nil || w1.SandboxPolicy.Type != "dangerFullAccess" {
		t.Fatalf("updated wire sandboxPolicy = %+v, want dangerFullAccess", w1.SandboxPolicy)
	}
}

func TestCodexSessionLiveSetConfigOverridesTurnModel(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "turns.jsonl")
	scriptPath := filepath.Join(dir, "codex")
	script := `#!/usr/bin/env python3
import json, sys

log_path = ` + `"` + logPath + `"` + `
for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    method = msg.get("method", "")
    req_id = msg.get("id")
    params = msg.get("params") or {}
    if method == "initialize":
        sys.stdout.write(json.dumps({"id": req_id, "result": {"userAgent": "fake"}}) + "\n")
        sys.stdout.flush()
    elif method == "thread/start":
        model = params.get("model") or "gpt-6.2-sol"
        sys.stdout.write(json.dumps({"id": req_id, "result": {"thread": {"id": "thr-live", "name": "Test"}, "model": model}}) + "\n")
        sys.stdout.flush()
    elif method == "turn/start":
        with open(log_path, "a", encoding="utf-8") as f:
            f.write(json.dumps(params) + "\n")
        sys.stdout.write(json.dumps({"id": req_id, "result": {"turn": {"id": "turn-1", "status": "inProgress"}}}) + "\n")
        sys.stdout.write(json.dumps({"method": "turn/started", "params": {"threadId": "thr-live", "turn": {"id": "turn-1", "status": "inProgress"}}}) + "\n")
        sys.stdout.write(json.dumps({"method": "item/agentMessage/delta", "params": {"threadId": "thr-live", "turnId": "turn-1", "itemId": "msg-1", "delta": "ok"}}) + "\n")
        sys.stdout.write(json.dumps({"method": "turn/completed", "params": {"threadId": "thr-live", "turn": {"id": "turn-1", "status": "completed"}}}) + "\n")
        sys.stdout.flush()
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake codex: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	rt := newCodexRuntime()
	startModel := "gpt-6.2-sol"
	sess, err := rt.Open(ctx, core.SessionOptions{
		Cwd:     dir,
		BinPath: scriptPath,
		Model:   &startModel,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sess.Dispose(context.Background())

	switchedModel := "gpt-6.3-astra"
	switchedEffort := "high"
	switchedPerm := core.PermissionAcceptEdits
	if err := sess.SetConfig(ctx, &switchedModel, &switchedEffort, &switchedPerm); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}

	events := sess.Events()
	if err := sess.Prompt(ctx, []core.ContentBlock{core.TextBlock("ping")}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	for ev := range events {
		if ev.Kind.Type == core.EventTurnFinished {
			break
		}
	}

	recorded, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read turn log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(recorded)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 turn/start call, got %d (%s)", len(lines), string(recorded))
	}
	var sent struct {
		Model          string `json:"model"`
		Effort         string `json:"effort"`
		ApprovalPolicy string `json:"approvalPolicy"`
		SandboxPolicy  struct {
			Type string `json:"type"`
		} `json:"sandboxPolicy"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &sent); err != nil {
		t.Fatalf("unmarshal turn/start params: %v", err)
	}
	if sent.Model != "gpt-6.3-astra" || sent.Effort != "high" || sent.ApprovalPolicy != "untrusted" || sent.SandboxPolicy.Type != "workspaceWrite" {
		t.Fatalf("unexpected turn/start params: %+v", sent)
	}
}

func TestCodexRuntimeListModelsHonorsConfigRead(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "codex")
	script := `#!/usr/bin/env python3
import json, sys

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    method = msg.get("method", "")
    req_id = msg.get("id")
    if method == "initialize":
        sys.stdout.write(json.dumps({"id": req_id, "result": {"userAgent": "fake"}}) + "\n")
        sys.stdout.flush()
    elif method == "model/list":
        sys.stdout.write(json.dumps({
            "id": req_id,
            "result": {
                "data": [
                    {"id": "gpt-6-luna", "model": "gpt-6-luna", "displayName": "GPT-6 Luna", "isDefault": True, "defaultReasoningEffort": "medium", "supportedReasoningEfforts": [{"reasoningEffort": "low"}, {"reasoningEffort": "medium"}, {"reasoningEffort": "high"}]},
                    {"id": "gpt-6.3-astra", "model": "gpt-6.3-astra", "displayName": "GPT-6.3 Astra", "isDefault": False, "defaultReasoningEffort": "medium", "supportedReasoningEfforts": [{"reasoningEffort": "low"}, {"reasoningEffort": "medium"}, {"reasoningEffort": "high"}]}
                ],
                "nextCursor": None
            }
        }) + "\n")
        sys.stdout.flush()
    elif method == "config/read":
        sys.stdout.write(json.dumps({
            "id": req_id,
            "result": {
                "config": {
                    "model": "gpt-6.3-astra",
                    "model_reasoning_effort": "high"
                }
            }
        }) + "\n")
        sys.stdout.flush()
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake codex: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	models, err := newCodexRuntime().ListModels(ctx)
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("len(models) = %d, want 2", len(models))
	}
	if models[0].IsDefault || !models[1].IsDefault {
		t.Fatalf("expected gpt-6.3-astra IsDefault=true and gpt-6-luna IsDefault=false, got %+v", models)
	}
	if models[1].DefaultEffort == nil || *models[1].DefaultEffort != "high" {
		t.Fatalf("expected DefaultEffort=high, got %v", models[1].DefaultEffort)
	}
}
