package sessionmodel

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestQuestionItemWireNonNullOptionsAndNullTextDecode(t *testing.T) {
	q := QuestionItem{
		ID:       "q1",
		Question: "Target?",
	}
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatalf("marshal QuestionItem: %v", err)
	}
	if !strings.Contains(string(raw), `"options":[]`) {
		t.Fatalf("expected non-null options array on wire, got %s", string(raw))
	}

	var ans QuestionItemAnswer
	if err := json.Unmarshal([]byte(`{"selected":["prod"],"text":null}`), &ans); err != nil {
		t.Fatalf("unmarshal null text: %v", err)
	}
	if len(ans.Selected) != 1 || ans.Selected[0] != "prod" || ans.Text != "" {
		t.Fatalf("unexpected decoded answer: %+v", ans)
	}

	prompt := &QuestionPrompt{
		RequestID: "req-1",
		Questions: []QuestionItem{
			{ID: "tok", Question: "Token?", Secret: true},
			{ID: "env", Question: "Env?"},
		},
	}
	redacted := RedactQuestionAnswer(prompt, QuestionAnswer{
		Answers: map[string]QuestionItemAnswer{
			"tok": {Text: "sk-secret-123"},
			"env": {Selected: []string{"staging"}},
		},
	})
	if redacted.Answers["tok"].Text != "[REDACTED]" {
		t.Fatalf("expected secret answer redacted, got %q", redacted.Answers["tok"].Text)
	}
	if redacted.Answers["env"].Selected[0] != "staging" {
		t.Fatalf("expected non-secret answer preserved, got %+v", redacted.Answers["env"])
	}
}

func TestParseFailureAndAdvice(t *testing.T) {
	fd := ParseFailure("HTTP 429: rate limit exceeded for 5-hour window, retry after 15s")
	if fd.Class != FailureRateLimit || fd.Status == nil || *fd.Status != 429 {
		t.Fatalf("unexpected FailureDetail: %+v", fd)
	}
	if fd.RateLimitType == nil || *fd.RateLimitType != "5h_window" {
		t.Fatalf("expected 5h_window rateLimitType, got %+v", fd.RateLimitType)
	}
	adv := AdviceForFailure(fd)
	if adv.Action != AdviceRetryBackoff || !adv.Retryable || adv.BackoffMs == nil || *adv.BackoffMs != 15_000 {
		t.Fatalf("unexpected FailureAdvice: %+v", adv)
	}
}

func TestExtractToolMetaStrongClassification(t *testing.T) {
	okTrue := true
	okFalse := false

	readMeta := ExtractToolMeta(
		"read_file",
		"read_file",
		"",
		`{"Path":"pkg/sessionmodel/tool_meta.go","StartLine":12,"EndLine":48,"toolSummary":"Read ToolMeta types"}`,
		"Showing lines 12-48 of 340",
		&okTrue,
	)
	if readMeta == nil || readMeta.Kind != ToolMetaFile || readMeta.FileOp != FileOpRead ||
		readMeta.FilePath != "pkg/sessionmodel/tool_meta.go" || readMeta.Summary != "Read ToolMeta types" ||
		readMeta.StartLine == nil || *readMeta.StartLine != 12 || readMeta.EndLine == nil || *readMeta.EndLine != 48 {
		t.Fatalf("unexpected read ToolMeta: %+v", readMeta)
	}

	editMeta := ExtractToolMeta(
		"edit_file",
		"edit_file",
		"",
		`{"Path":"gui/pages/projects/keys.go","OldString":"old1\nold2","NewString":"new1\nnew2\nnew3"}`,
		"Applied 1 edit (+3/-2 lines).",
		&okTrue,
	)
	if editMeta == nil || editMeta.Kind != ToolMetaFile || editMeta.FileOp != FileOpEdit ||
		editMeta.Additions == nil || *editMeta.Additions != 3 || editMeta.Deletions == nil || *editMeta.Deletions != 2 {
		t.Fatalf("unexpected edit ToolMeta: %+v", editMeta)
	}

	cmdMeta := ExtractToolMeta(
		"run_command",
		"run_command",
		"",
		`{"CommandLine":"go test ./...","cwd":"/workspace","toolSummary":"Run unit tests"}`,
		"Command exited with code 2.\nFAIL",
		&okFalse,
	)
	if cmdMeta == nil || cmdMeta.Kind != ToolMetaCommand || cmdMeta.Command != "go test ./..." ||
		cmdMeta.Cwd != "/workspace" || cmdMeta.ExitCode == nil || *cmdMeta.ExitCode != 2 {
		t.Fatalf("unexpected command ToolMeta: %+v", cmdMeta)
	}

	mcpMeta := ExtractToolMeta(
		"vv_call_tool",
		"mcp",
		"",
		`{"namespace":"crew","tool":"spawn"}`,
		`{"memberId":"m-1"}`,
		&okTrue,
	)
	if mcpMeta == nil || mcpMeta.Kind != ToolMetaMcp || mcpMeta.Namespace != "crew" || mcpMeta.McpTool != "spawn" {
		t.Fatalf("unexpected MCP ToolMeta: %+v", mcpMeta)
	}
}

func TestSubagentActivityAndChildStepEnums(t *testing.T) {
	act := SubagentActivity{
		ThreadID:  "th-7",
		AgentName: "Code Reviewer",
		Phase:     SubagentPhaseCompleted,
		Targets:   []string{"th-7"},
		Detail:    "0 issues found",
	}
	if act.Summary() != "Code Reviewer · completed — 0 issues found" {
		t.Fatalf("unexpected SubagentActivity summary: %q", act.Summary())
	}
	raw, err := json.Marshal(act)
	if err != nil {
		t.Fatalf("marshal SubagentActivity: %v", err)
	}
	var decoded SubagentActivity
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded.ThreadID != act.ThreadID || decoded.Phase != act.Phase || len(decoded.Targets) != 1 {
		t.Fatalf("round-trip SubagentActivity mismatch: got %+v err=%v", decoded, err)
	}
	var badPhase SubagentActivityPhase
	if err := json.Unmarshal([]byte(`"unknown_phase"`), &badPhase); err == nil {
		t.Fatalf("expected invalid SubagentActivityPhase rejected")
	}

	if src := NormalizeChildStepSource("TOOL_RESULT"); src != ChildStepSourceTool {
		t.Fatalf("NormalizeChildStepSource = %q, want tool", src)
	}
	if kind := NormalizeChildStepKind("thought"); kind != ChildStepKindThinking {
		t.Fatalf("NormalizeChildStepKind(thought) = %q, want thinking", kind)
	}
	if st := NormalizeChildStepStatus("completed"); st == nil || *st != ChildStepStatusDone {
		t.Fatalf("NormalizeChildStepStatus(completed) = %v, want done", st)
	}
	var badKind ChildStepKind
	if err := json.Unmarshal([]byte(`"bogus_kind"`), &badKind); err == nil {
		t.Fatalf("expected invalid ChildStepKind rejected")
	}
}
