package agent

import (
	"context"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/genui"
)

func TestInteractiveInstructions(t *testing.T) {
	profile := &protocol.Agent{Persona: "Reviewer"}
	if sessionInstructions(nil, false, genui.InteractivePrompt()) != nil || *sessionInstructions(profile, false, genui.InteractivePrompt()) != profile.Persona {
		t.Fatal("changed non-interactive session")
	}
	prompt := *sessionInstructions(profile, true, genui.InteractivePrompt())
	if !strings.HasPrefix(prompt, "Reviewer\n\n") {
		t.Fatal("missing persona")
	}
	_, tail, ok := strings.Cut(prompt, "```ui\n")
	example, _, closed := strings.Cut(tail, "```")
	if !ok || !closed {
		t.Fatal("missing ```ui TSX example")
	}
	out, fault := genui.Eval(context.Background(), example, nil, genui.Context{}, genui.DefaultLimits())
	if fault != nil || out == nil || out.Tree.Kind != "card" {
		t.Fatalf("example failed TSX evaluation: out=%+v fault=%v", out, fault)
	}
}
