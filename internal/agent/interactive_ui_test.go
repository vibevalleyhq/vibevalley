package agent

import (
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
		t.Fatal("missing example")
	}
	var stream genui.ComponentStream
	rt := genui.NewRuntime()
	if err := stream.Push(rt, example, true); err != nil {
		t.Fatal(err)
	}
	doc := rt.ResolveTree()
	if !doc.IsComplete || len(doc.Diagnostics) > 0 || len(doc.Root.Kind.Children) != 3 || doc.Root.Kind.Children[1].Kind.ValueText != "10" {
		t.Fatal(doc)
	}
}
