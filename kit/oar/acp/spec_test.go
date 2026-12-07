package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/kit/oar/core"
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
	wantIDs := []string{"antigravity", "grok", "kimi", "codebuddy", "opencode"}
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("builtin ids mismatch: got %q, want %q", ids, wantIDs)
	}

	if FlavorOf("antigravity") != FlavorAntigravity || FlavorOf("acp:antigravity") != FlavorAntigravity {
		t.Fatalf("expected FlavorAntigravity")
	}
	if FlavorOf("opencode") != FlavorGeneric {
		t.Fatalf("expected FlavorGeneric")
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

func TestAcpSessionNewFromOpencodeFixtureListsModels(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "..", "v", "oar", "tests", "fixtures", "acp-opencode-error.jsonl")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixturePath, err)
	}
	type fixtureLine struct {
		Dir  string          `json:"dir"`
		Line json.RawMessage `json:"line"`
	}
	var sessionResult json.RawMessage
	for _, line := range strings.Split(string(raw), "\n") {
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
