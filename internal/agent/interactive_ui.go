package agent

import (
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/genui"
)

// The desktop advertises this capability when opening a live conversation.
// Keep the user's turn, persisted transcript and other clients' prompts clean.
func sessionInstructions(profile *protocol.Agent, interactive bool) *string {
	var instructions string
	if profile != nil {
		instructions = strings.TrimSpace(profile.Persona)
	}
	if interactive {
		if instructions != "" {
			instructions += "\n\n"
		}
		instructions += genui.InteractivePrompt()
	}
	if instructions == "" {
		return nil
	}
	return &instructions
}
