package projects

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChatHarnessPriorityAntigravityFirstPiSecond(t *testing.T) {
	claudeModels := []protocol.ModelEntry{{Id: "claude-opus-4-6", Name: "Claude Opus 4.6", IsDefault: true}}
	piModels := []protocol.ModelEntry{{Id: "anthropic/claude-sonnet-4-6", Name: "Claude Sonnet 4.6 (anthropic)", IsDefault: true}}
	agyModels := []protocol.ModelEntry{{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", IsDefault: true}}

	avail := protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "bin"})
	missing := protocol.NewInstallationNotFound()

	// Case 1: Antigravity available -> #1 Antigravity wins regardless of slice order.
	all := []protocol.RuntimeInfo{
		{Id: "claude", Preset: protocol.RuntimePreset{Label: "Claude Code"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &claudeModels},
		{Id: "pi", Preset: protocol.RuntimePreset{Label: "Pi"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &piModels},
		{Id: "antigravity", Preset: protocol.RuntimePreset{Label: "Antigravity"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &agyModels},
	}
	if rt, mod := PickPreferredRuntime(all, "", false); rt != "antigravity" || mod != "gemini-2.5-pro" {
		t.Fatalf("case 1: got (%q, %q), want (antigravity, gemini-2.5-pro)", rt, mod)
	}

	// Case 2: Antigravity unavailable, Pi + Claude available -> #2 Pi wins over Claude.
	noAgy := []protocol.RuntimeInfo{
		{Id: "claude", Preset: protocol.RuntimePreset{Label: "Claude Code"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &claudeModels},
		{Id: "antigravity", Preset: protocol.RuntimePreset{Label: "Antigravity"}, Installation: missing, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &agyModels},
		{Id: "pi", Preset: protocol.RuntimePreset{Label: "Pi"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &piModels},
	}
	if rt, mod := PickPreferredRuntime(noAgy, "", false); rt != "pi" || mod != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("case 2: got (%q, %q), want (pi, anthropic/claude-sonnet-4-6)", rt, mod)
	}

	// Case 3: Composer agent options place Antigravity #1, Pi #2, then others.
	opts := buildAgentOptions(ChatComposerOptions{Runtimes: all})
	if len(opts) != 3 || opts[0].ID != "antigravity" || opts[1].ID != "pi" || opts[2].ID != "claude" {
		t.Fatalf("unexpected composer harness order: %+v", opts)
	}

	// Case 4: Fallback agent options without probed runtimes also place Antigravity #1 and Pi #2.
	fallback := buildAgentOptions(ChatComposerOptions{})
	if len(fallback) < 2 || fallback[0].ID != "antigravity" || fallback[1].ID != "pi" {
		t.Fatalf("unexpected fallback harness order: %+v", fallback)
	}

	// Case 5: Antigravity defaults to Auto (bypass) permission mode; other runtimes default to Ask.
	pg := New()
	if pg.ActivePermissionMode != protocol.SessionPermissionModeBypass {
		t.Fatalf("default Page.ActivePermissionMode = %q, want %q", pg.ActivePermissionMode, protocol.SessionPermissionModeBypass)
	}
	if got := defaultPermissionModeForRuntime("antigravity"); got != protocol.SessionPermissionModeBypass {
		t.Fatalf("defaultPermissionModeForRuntime(antigravity) = %q, want %q", got, protocol.SessionPermissionModeBypass)
	}
	if got := defaultPermissionModeForRuntime("agy"); got != protocol.SessionPermissionModeBypass {
		t.Fatalf("defaultPermissionModeForRuntime(agy) = %q, want %q", got, protocol.SessionPermissionModeBypass)
	}
	if got := defaultPermissionModeForRuntime("claude"); got != protocol.SessionPermissionModeAsk {
		t.Fatalf("defaultPermissionModeForRuntime(claude) = %q, want %q", got, protocol.SessionPermissionModeAsk)
	}
	pg.selectChatAgent(nil, "claude", "claude")
	if pg.ActivePermissionMode != protocol.SessionPermissionModeAsk {
		t.Fatalf("after switching to claude, ActivePermissionMode = %q, want %q", pg.ActivePermissionMode, protocol.SessionPermissionModeAsk)
	}
	pg.selectChatAgent(nil, "antigravity", "antigravity")
	if pg.ActivePermissionMode != protocol.SessionPermissionModeBypass {
		t.Fatalf("after switching back to antigravity, ActivePermissionMode = %q, want %q", pg.ActivePermissionMode, protocol.SessionPermissionModeBypass)
	}
}
