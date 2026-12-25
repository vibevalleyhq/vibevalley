package projects

import (
	"encoding/json"
	"errors"
	"testing"

	"vibevalley.dev/vibevalley/internal/client/bridge"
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
	opts := buildAgentOptions(chatComposerOptions{Runtimes: all})
	if len(opts) != 3 || opts[0].ID != "antigravity" || opts[1].ID != "pi" || opts[2].ID != "claude" {
		t.Fatalf("unexpected composer harness order: %+v", opts)
	}

	if opts := buildAgentOptions(chatComposerOptions{}); len(opts) != 0 {
		t.Fatalf("unreported runtimes listed: %v", opts)
	}

	// Case 5: All runtimes default to OAR YOLO (bypass) permission mode with host userQuestions enabled.
	pg := New()
	if pg.activeUI().ActivePermissionMode != protocol.SessionPermissionModeBypass {
		t.Fatalf("default Page.ActivePermissionMode = %q, want %q", pg.activeUI().ActivePermissionMode, protocol.SessionPermissionModeBypass)
	}
	if pg.activeUI().DisableUserQuestions {
		t.Fatalf("expected userQuestions: host enabled by default on Page")
	}
	for _, rtID := range []string{"antigravity", "agy", "claude", "codex", "kimi", "minimax-code", "opencode"} {
		if got := defaultPermissionModeForRuntime(rtID); got != protocol.SessionPermissionModeBypass {
			t.Fatalf("defaultPermissionModeForRuntime(%s) = %q, want %q", rtID, got, protocol.SessionPermissionModeBypass)
		}
	}
	pg.selectChatAgent(nil, "claude", "claude")
	if pg.activeUI().ActivePermissionMode != protocol.SessionPermissionModeBypass {
		t.Fatalf("after switching to claude, ActivePermissionMode = %q, want %q", pg.activeUI().ActivePermissionMode, protocol.SessionPermissionModeBypass)
	}
	pg.selectChatAgent(nil, "antigravity", "antigravity")
	if pg.activeUI().ActivePermissionMode != protocol.SessionPermissionModeBypass {
		t.Fatalf("after switching back to antigravity, ActivePermissionMode = %q, want %q", pg.activeUI().ActivePermissionMode, protocol.SessionPermissionModeBypass)
	}
}

func TestSelectChatAgentClearsCrossRuntimeModelAndSwitchesSessionInPlace(t *testing.T) {
	avail := protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "bin"})
	agyModels := []protocol.ModelEntry{{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", IsDefault: true}}

	st, sh, stub := newSeededProjectsHarness(t)
	st.Runtimes = []protocol.RuntimeInfo{
		{Id: "antigravity", Preset: protocol.RuntimePreset{Label: "Antigravity"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: &agyModels},
		{Id: "codex", Preset: protocol.RuntimePreset{Label: "Codex"}, Installation: avail, Settings: protocol.RuntimeSettings{Enabled: true}, Models: nil},
	}
	dir := t.TempDir()
	repo := &RepoEntry{ID: "repo-rt-switch", Name: "demo", Path: dir}
	repo.Layout.OpenChatSession("sess-agy-history", "antigravity", dir, new("Existing Chat"))
	st.Repos = []*RepoEntry{repo}
	st.ActiveRepoID = repo.ID
	st.ActiveSessionUIKey = intSessionKey("sess-agy-history")
	st.activeUI().ActiveRuntime = "antigravity"
	st.activeUI().ActiveModel = "gemini-2.5-pro"
	st.SessionEvents["sess-agy-history"] = []protocol.SessionEvent{
		protocol.NewSessionEvent(1, 1, 1000, protocol.SessionEventTypeUserMessage, "hello"),
	}

	var recordedConfigs []protocol.SessionSetConfigInput
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpSessionSetConfig.Op() {
			var in protocol.SessionSetConfigInput
			if err := json.Unmarshal(raw, &in); err != nil {
				t.Fatalf("unmarshal SessionSetConfigInput: %v", err)
			}
			recordedConfigs = append(recordedConfigs, in)
		}
		return bridge.CallReply{}, nil
	}

	// 1. Switching from Antigravity to unprobed Codex on a history-bearing session must:
	//    - clear ActiveModel instead of leaking "gemini-2.5-pro" into Codex
	//    - keep the SAME single tab ("sess-agy-history") and update its runtime in-place
	//    - persist the switch immediately via session.setConfig
	st.selectChatAgent(sh, "codex", "codex")
	if st.activeUI().ActiveRuntime != "codex" {
		t.Fatalf("ActiveRuntime = %q, want codex", st.activeUI().ActiveRuntime)
	}
	if st.activeUI().ActiveModel != "" {
		t.Fatalf("ActiveModel leaked previous runtime model: got %q, want empty", st.activeUI().ActiveModel)
	}
	if len(repo.Layout.Sessions) != 1 || repo.Layout.Sessions[0].SessionID() != "sess-agy-history" || repo.Layout.Sessions[0].Runtime != "codex" {
		t.Fatalf("expected in-place runtime switch on sess-agy-history without opening a second tab, got %+v", repo.Layout.Sessions)
	}
	if len(recordedConfigs) != 1 || recordedConfigs[0].Id != "sess-agy-history" || recordedConfigs[0].Runtime == nil || *recordedConfigs[0].Runtime != "codex" {
		t.Fatalf("expected session.setConfig called with runtime=codex, got %+v", recordedConfigs)
	}

	// 2. While a turn is actively running, runtime switch attempts must be ignored cleanly.
	codexModels := []protocol.ModelEntry{{Id: "gpt-6.3-astra", Name: "GPT-6.3 Astra", IsDefault: true}}
	st.Runtimes[1].Models = &codexModels
	st.activeUI().ActiveModel = "gpt-6.3-astra"
	st.ensureTurnFactsMapLocked()
	st.TurnFacts[intSessionKey("sess-agy-history")] = SessionTurnFacts{EventWorking: true}

	st.selectChatAgent(sh, "antigravity", "antigravity")
	if st.activeUI().ActiveRuntime != "codex" || repo.Layout.Sessions[0].Runtime != "codex" {
		t.Fatalf("expected runtime switch blocked while turn is running, got ActiveRuntime=%q tab=%q", st.activeUI().ActiveRuntime, repo.Layout.Sessions[0].Runtime)
	}
	if len(recordedConfigs) != 1 {
		t.Fatalf("expected no session.setConfig RPC while busy, got %d calls", len(recordedConfigs))
	}

	// 3. If session.setConfig fails on the server, optimistic runtime/model/tab mutations must roll back.
	st.TurnFacts[intSessionKey("sess-agy-history")] = SessionTurnFacts{}
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpSessionSetConfig.Op() {
			return bridge.CallReply{}, errors.New("runtime refused")
		}
		return bridge.CallReply{}, nil
	}

	st.selectChatAgent(sh, "antigravity", "antigravity")
	if st.activeUI().ActiveRuntime != "codex" || st.activeUI().ActiveModel != "gpt-6.3-astra" || repo.Layout.Sessions[0].Runtime != "codex" {
		t.Fatalf("expected rollback on failed runtime switch, got rt=%q model=%q tab=%q", st.activeUI().ActiveRuntime, st.activeUI().ActiveModel, repo.Layout.Sessions[0].Runtime)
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
	opts := buildAgentOptions(chatComposerOptions{Runtimes: runtimes})
	if len(opts) != 2 || opts[0].ID != "antigravity" || opts[1].ID != "dsh" {
		t.Fatalf("expected only installed+enabled runtimes (antigravity, dsh), got %+v", opts)
	}

	// If an uninstalled/disabled runtime is currently active, keep it visible until the user switches away.
	withActive := buildAgentOptions(chatComposerOptions{Runtimes: runtimes, ActiveRuntime: "codex"})
	if len(withActive) != 3 || withActive[2].ID != "codex" {
		t.Fatalf("expected active runtime codex retained alongside available runtimes, got %+v", withActive)
	}
}
