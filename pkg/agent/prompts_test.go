package agent

import (
	"strings"
	"testing"
)

func TestPromptsLoadsEmbeddedPrompts(t *testing.T) {
	t.Parallel()
	p := Prompts()
	if p == nil {
		t.Fatalf("Prompts() returned nil")
	}
	if Prompts() != p {
		t.Fatalf("Prompts() should return cached singleton pointer")
	}
	if strings.TrimSpace(p.TodoState.Working) == "" ||
		strings.TrimSpace(p.Grader.EvalSystem) == "" ||
		strings.TrimSpace(p.Memory.RememberDescription) == "" ||
		strings.TrimSpace(p.Subagent.SpawnDescription) == "" ||
		strings.TrimSpace(p.Todo.AddDescription) == "" ||
		strings.TrimSpace(p.Mcp.InvalidConfig) == "" ||
		strings.TrimSpace(p.Skills.LoadDescription) == "" {
		t.Fatalf("embedded prompts.json missing required template fields: %+v", p)
	}
}

func TestRenderPromptSubstitutesPlaceholders(t *testing.T) {
	t.Parallel()
	got := RenderPrompt("hello {name}, status={state}, again={name}", PromptVar{Key: "name", Value: "alice"}, PromptVar{Key: "state", Value: "ready"})
	want := "hello alice, status=ready, again=alice"
	if got != want {
		t.Fatalf("RenderPrompt() = %q, want %q", got, want)
	}
}
