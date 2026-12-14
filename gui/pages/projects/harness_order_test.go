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

func TestSelectChatAgentClearsCrossRuntimeModelAndRebindsSession(t *testing.T) {
	avail := protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "bin"})
	agyModels := []protocol.ModelEntry{{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", IsDefault: true}}

	pg := New()
	pg.Runtimes = []protocol.RuntimeInfo{
		{Id: "antigravity", Preset: protocol.RuntimePreset{Label: "Antigravity"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &agyModels},
		{Id: "codex", Preset: protocol.RuntimePreset{Label: "Codex"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: nil},
	}
	dir := t.TempDir()
	repo := &RepoEntry{ID: "repo-1", Name: "demo", Path: dir}
	repo.Layout.OpenChatSession("sess-empty-agy", "antigravity", dir, new("Antigravity"))
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.ActiveRuntime = "antigravity"
	pg.ActiveModel = "gemini-2.5-pro"
	pg.ChatDraft.Set("draft for codex")

	// 1. Switching from an empty pre-created Antigravity session to unprobed Codex must:
	//    - clear ActiveModel instead of leaking "gemini-2.5-pro" into Codex
	//    - avoid spawning extra tabs while merely browsing the model popover
	//    - replace the empty Antigravity tab in-place with a pending Codex tab at Send time
	pg.selectChatAgent(nil, "codex", "codex")
	if pg.ActiveRuntime != "codex" {
		t.Fatalf("ActiveRuntime = %q, want codex", pg.ActiveRuntime)
	}
	if pg.ActiveModel != "" {
		t.Fatalf("ActiveModel leaked previous runtime model: got %q, want empty", pg.ActiveModel)
	}
	opts, _ := runtimeModelsFor(pg.Runtimes, "codex")
	if len(opts) == 0 || opts[0].ID != "gpt-6.3-astra" {
		t.Fatalf("expected Codex fallback models starting with gpt-6.3-astra, got %+v", opts)
	}
	if len(repo.Layout.Sessions) != 1 || repo.Layout.Sessions[0].SessionID() != "sess-empty-agy" {
		t.Fatalf("expected popover runtime browse not to spawn tabs yet, got %+v", repo.Layout.Sessions)
	}
	reboundSID, reboundKey := pg.rebindSessionForRuntimeMismatch(nil, repo, "sess-empty-agy", "sess:sess-empty-agy")
	if reboundSID != "" || reboundKey == "" {
		t.Fatalf("expected empty Antigravity session unbound at Send time, got sid=%q key=%q", reboundSID, reboundKey)
	}
	sw := repo.Layout.ActiveSessionPtr()
	if sw == nil || sw.SessionID() != "" || sw.Runtime != "codex" || len(repo.Layout.Sessions) != 1 {
		t.Fatalf("expected in-place pending Codex tab replacement (1 tab), got %+v (len=%d)", sw, len(repo.Layout.Sessions))
	}

	// 2. When the active session already has history on Antigravity, sending after switching
	//    to Codex must preserve the Antigravity session and open a second tab for Codex.
	repo.Layout.CloseSession(sw.Key())
	repo.Layout.OpenChatSession("sess-agy-history", "antigravity", dir, new("Existing Chat"))
	pg.SessionEvents["sess-agy-history"] = []protocol.SessionEvent{
		protocol.NewSessionEvent(1, 1, 1000, protocol.SessionEventTypeUserMessage, "hello"),
	}
	codexModels := []protocol.ModelEntry{{Id: "gpt-6.3-astra", Name: "GPT-6.3 Astra", IsDefault: true}}
	pg.Runtimes[1].Models = &codexModels
	pg.ActiveRuntime = "antigravity"
	pg.ActiveModel = "gemini-2.5-pro"

	pg.selectChatAgent(nil, "codex", "codex")
	if pg.ActiveModel != "gpt-6.3-astra" {
		t.Fatalf("ActiveModel = %q, want gpt-6.3-astra", pg.ActiveModel)
	}
	forkSID, forkKey := pg.rebindSessionForRuntimeMismatch(nil, repo, "sess-agy-history", "sess:sess-agy-history")
	if forkSID != "" || forkKey == "" {
		t.Fatalf("expected history session forked to pending Codex tab at Send time, got sid=%q key=%q", forkSID, forkKey)
	}
	if len(repo.Layout.Sessions) != 2 {
		t.Fatalf("expected 2 tabs (existing Antigravity + new Codex), got %d", len(repo.Layout.Sessions))
	}
	if repo.Layout.Sessions[0].SessionID() != "sess-agy-history" || repo.Layout.Sessions[0].Runtime != "antigravity" {
		t.Fatalf("expected first tab to remain sess-agy-history on antigravity, got %+v", repo.Layout.Sessions[0])
	}
	active := repo.Layout.ActiveSessionPtr()
	if active == nil || active.Runtime != "codex" {
		t.Fatalf("expected active tab to be new codex session, got %+v", active)
	}
	if ui := pg.SessionUI[forkKey]; ui == nil || ui.ActiveModel != "gpt-6.3-astra" || ui.ActiveRuntime != "codex" {
		t.Fatalf("expected new Codex tab UI to preserve ActiveModel=gpt-6.3-astra, got %+v", ui)
	}
}

func TestChatModelDisplayLabelUnwrapsDeepSeekTupleID(t *testing.T) {
	if got := chatModelDisplayLabel(nil, `["deepseek-official","deepseek-v4-flash"]`, "dsh"); got != "deepseek-v4-flash" {
		t.Fatalf("unprobed tuple model label = %q, want deepseek-v4-flash", got)
	}
	if got := chatModelDisplayLabel(nil, `["deepseek-official","deepseek-custom-model"]`, "dsh"); got != "deepseek-custom-model" {
		t.Fatalf("unknown tuple model label = %q, want deepseek-custom-model", got)
	}
	dshModels := []protocol.ModelEntry{
		{Id: `["deepseek-official","deepseek-v4-pro"]`, Name: "DeepSeek-V4-Pro"},
	}
	rts := []protocol.RuntimeInfo{{Id: "dsh", Models: &dshModels}}
	if got := chatModelDisplayLabel(rts, `["deepseek-official","deepseek-v4-pro"]`, "dsh"); got != "DeepSeek-V4-Pro" {
		t.Fatalf("probed model label = %q, want DeepSeek-V4-Pro", got)
	}
}

func TestBuildAgentOptionsHidesUninstalledAndDisabledRuntimes(t *testing.T) {
	avail := protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "bin"})
	missing := protocol.NewInstallationNotFound()
	unsupported := protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{Reason: "missing key"})

	runtimes := []protocol.RuntimeInfo{
		{Id: "antigravity", Preset: protocol.RuntimePreset{Label: "Antigravity"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}},
		{Id: "dsh", Preset: protocol.RuntimePreset{Label: "DeepSeek Harness"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}},
		{Id: "kimi", Preset: protocol.RuntimePreset{Label: "Kimi"}, Installation: missing, Settings: protocol.RuntimeSettings{Enabled: true}},
		{Id: "grok", Preset: protocol.RuntimePreset{Label: "Grok"}, Installation: unsupported, Settings: protocol.RuntimeSettings{Enabled: true}},
		{Id: "codex", Preset: protocol.RuntimePreset{Label: "Codex"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: false}},
	}
	opts := buildAgentOptions(ChatComposerOptions{Runtimes: runtimes})
	if len(opts) != 2 || opts[0].ID != "antigravity" || opts[1].ID != "dsh" {
		t.Fatalf("expected only installed+enabled runtimes (antigravity, dsh), got %+v", opts)
	}

	// If an uninstalled/disabled runtime is currently active, keep it visible until the user switches away.
	withActive := buildAgentOptions(ChatComposerOptions{Runtimes: runtimes, ActiveRuntime: "codex"})
	if len(withActive) != 3 || withActive[2].ID != "codex" {
		t.Fatalf("expected active runtime codex retained alongside available runtimes, got %+v", withActive)
	}
}
