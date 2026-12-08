package prompts

import (
	"strings"
	"testing"
)

func TestGetLoadsEmbeddedPrompts(t *testing.T) {
	t.Parallel()
	p := Get()
	if p == nil {
		t.Fatalf("Get() returned nil")
	}
	if Get() != p {
		t.Fatalf("Get() should return cached singleton pointer")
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

func TestRenderSubstitutesPlaceholders(t *testing.T) {
	t.Parallel()
	got := Render("hello {name}, status={state}, again={name}", Var{Key: "name", Value: "alice"}, Var{Key: "state", Value: "ready"})
	want := "hello alice, status=ready, again=alice"
	if got != want {
		t.Fatalf("Render() = %q, want %q", got, want)
	}
}
