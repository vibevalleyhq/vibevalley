package settings

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type settingsMockTransport struct {
	mu       sync.Mutex
	bundle   protocol.SliceBundle
	calls    []connectorRPCCall
	provider protocol.ProviderStatus
	settings protocol.SettingsStatus
	github   protocol.GitHubStatus
	skills   []protocol.Skill
	agents   []protocol.Agent
}

func newSettingsMockTransport() *settingsMockTransport {
	srcSettings := protocol.KeySourceSettings
	hint := "abcd"
	ver := "2.60.0"
	acct := "octocat"
	baseURL := "https://api.deepseek.com/v1"
	mossURL := "https://api.moss.example/v1"
	name := "Alice"
	tagline := "Ship small"
	preset := "architect"
	builtIn := true
	storage := "localFs"
	return &settingsMockTransport{
		bundle: protocol.SliceBundle{
			Seq:   1,
			Inbox: protocol.InboxSlice{Seq: 1, Call: protocol.CallStateIdle},
		},
		settings: protocol.SettingsStatus{
			Version:        "0.2.0",
			Home:           "/tmp/vv-home",
			File:           "/tmp/vv-home/settings.json",
			Paths:          protocol.SpacePaths{Repos: "/tmp/vv-home/repos"},
			Locale:         protocol.LocaleZh,
			StorageBackend: &storage,
			GithubToken:    protocol.KeyStatus{Source: &srcSettings, Hint: &hint},
			Voice:          protocol.VoiceSettings{Persona: "Calm helper", Greeting: "Hello"},
			VoiceDefaults:  protocol.VoiceSettings{Persona: "Default persona", Greeting: "Hi there"},
			Profile: &protocol.UserProfile{
				DisplayName:  &name,
				Tagline:      &tagline,
				AvatarPreset: &preset,
			},
			Readiness: map[protocol.Feature]protocol.Readiness{
				protocol.FeatureOrchestrator: protocol.ReadinessReady(),
				protocol.FeatureCall:         protocol.ReadinessNotReady(protocol.MissingMossKey),
			},
		},
		provider: protocol.ProviderStatus{
			Revision: 3,
			Chat:     protocol.ReadinessReady(),
			Providers: []protocol.Provider{
				{
					Id:      "deepseek",
					Name:    "DeepSeek",
					Kind:    protocol.ProviderKindDeepSeek,
					Enabled: true,
					Key:     protocol.KeyStatus{Source: &srcSettings, Hint: &hint},
					BaseUrl: &baseURL,
					Models: []protocol.ProviderModel{
						{Id: "deepseek-chat", Owner: "deepseek", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat}},
						{Id: "deepseek-reasoner", Owner: "deepseek", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat}},
					},
				},
				{
					Id:      "moss",
					Name:    "MOSS",
					Kind:    protocol.ProviderKindMoss,
					Enabled: true,
					BaseUrl: &mossURL,
					Models: []protocol.ProviderModel{
						{Id: "moss-ttsd-v0.5", Owner: "moss", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityTts, protocol.ModelCapabilityAsr, protocol.ModelCapabilityRealtime}},
					},
				},
			},
			Orchestrator: &protocol.ProviderBinding{Provider: "deepseek", Model: "deepseek-chat"},
			Speech:       &protocol.ProviderBinding{Provider: "moss", Model: "moss-ttsd-v0.5"},
		},
		github: protocol.GitHubStatus{
			Installed: true,
			LoggedIn:  true,
			Account:   &acct,
			Version:   &ver,
			AuthMode:  protocol.GitHubAuthModeGh,
			Reason:    "gh authenticated",
		},
		skills: []protocol.Skill{
			{Id: "builtin-review", Name: "Code Review", Description: "Built-in review skill", Body: "# Review\nCheck diff.", BuiltIn: &builtIn},
			{Id: "custom-deploy", Name: "Deploy Checklist", Description: "Custom deploy flow", Body: "# Deploy\nRun tests."},
		},
		agents: []protocol.Agent{
			{Id: "orch", Code: "O-01", Name: "Orchestrator", Role: protocol.AgentRoleOrchestrator, PersonaMode: protocol.PersonaModeAppend, Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}, Skills: []string{"builtin-review", "custom-deploy"}},
			{Id: "backend", Code: "W-01", Name: "Backend Dev", Role: protocol.AgentRoleWorker, PersonaMode: protocol.PersonaModeAppend, Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}, Skills: []string{"custom-deploy"}},
		},
	}
}

func (m *settingsMockTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, connectorRPCCall{Op: op, Payload: append(json.RawMessage(nil), payload...)})
	m.bundle.Seq++
	seq := m.bundle.Seq

	encode := func(v any) bridge.CallReply {
		raw, _ := json.Marshal(v)
		return bridge.CallReply{Seq: seq, Payload: raw}
	}

	switch op {
	case protocol.OpSettingGet.Op():
		return encode(m.settings), nil
	case protocol.OpSettingValidate.Op():
		return encode(protocol.Validation{}), nil
	case protocol.OpSettingUpdate.Op():
		var upd protocol.SettingsUpdate
		if json.Unmarshal(payload, &upd) == nil {
			if upd.Locale != nil {
				m.settings.Locale = *upd.Locale
			}
			if upd.Profile != nil {
				m.settings.Profile = upd.Profile
			}
			if upd.Voice != nil {
				if upd.Voice.Persona != nil {
					m.settings.Voice.Persona = *upd.Voice.Persona
				}
				if upd.Voice.Greeting != nil {
					m.settings.Voice.Greeting = *upd.Voice.Greeting
				}
			}
			if upd.MemorySources != nil {
				var next []protocol.MemorySource
				for _, u := range *upd.MemorySources {
					ms := protocol.MemorySource{Kind: u.Kind, Url: u.Url, Enabled: u.Enabled, Read: u.Read, Write: u.Write, User: u.User}
					if u.Everything != nil {
						ms.Everything = *u.Everything
					}
					next = append(next, ms)
				}
				m.settings.MemorySources = next
			}
		}
		return encode(m.settings), nil
	case protocol.OpProviderGet.Op():
		return encode(m.provider), nil
	case protocol.OpProviderUpdate.Op():
		var upd protocol.ProviderUpdate
		if json.Unmarshal(payload, &upd) == nil {
			m.provider.Revision++
			m.provider.Orchestrator = upd.Orchestrator
			m.provider.ScenePolicies = upd.ScenePolicies
		}
		return encode(m.provider), nil
	case protocol.OpProviderVerify.Op():
		var req protocol.ProviderVerifyRequest
		if json.Unmarshal(payload, &req) == nil {
			m.provider.Revision++
			for i := range m.provider.Providers {
				if m.provider.Providers[i].Id == req.Provider {
					m.provider.Providers[i].Verification = &protocol.ProviderVerification{
						Status: protocol.ProviderVerificationStatusVerified,
					}
				}
			}
		}
		return encode(m.provider), nil
	case protocol.OpProviderVoiceList.Op():
		return encode(protocol.ProviderVoiceListing{
			Provider: "moss",
			Revision: m.provider.Revision,
			Voices: []protocol.ProviderVoiceListingVoices{
				{Id: "v1", Name: "MOSS Calm"},
				{Id: "v2", Name: "MOSS Crisp"},
			},
		}), nil
	case protocol.OpVoiceMossVerify.Op():
		return encode(protocol.Validation{}), nil
	case protocol.OpGithubGet.Op(), protocol.OpGithubRefresh.Op():
		return encode(m.github), nil
	case protocol.OpAgentList.Op():
		return encode(m.agents), nil
	case protocol.OpSkillList.Op():
		return encode(m.skills), nil
	case protocol.OpSkillCreate.Op():
		var sk protocol.Skill
		_ = json.Unmarshal(payload, &sk)
		if sk.Id == "" {
			sk.Id = "skill-created-1"
		}
		m.skills = append(m.skills, sk)
		return encode(sk), nil
	case protocol.OpSkillUpdate.Op():
		var sk protocol.Skill
		_ = json.Unmarshal(payload, &sk)
		for i := range m.skills {
			if m.skills[i].Id == sk.Id {
				m.skills[i] = sk
			}
		}
		return encode(sk), nil
	case protocol.OpSkillDelete.Op():
		var req protocol.SkillDeleteInput
		_ = json.Unmarshal(payload, &req)
		next := make([]protocol.Skill, 0, len(m.skills))
		for _, sk := range m.skills {
			if sk.Id != req.Id {
				next = append(next, sk)
			}
		}
		m.skills = next
		return bridge.CallReply{Seq: seq}, nil
	case protocol.OpAttachmentCreate.Op():
		return encode(protocol.Attachment{Id: "att-avatar-1", Name: "avatar.png", Type: "image/png", Size: 4}), nil
	default:
		return bridge.CallReply{Seq: seq}, nil
	}
}

func (m *settingsMockTransport) SnapshotBundle() protocol.SliceBundle {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bundle
}

func (m *settingsMockTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (m *settingsMockTransport) ops() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	for i, c := range m.calls {
		out[i] = c.Op
	}
	return out
}

func (m *settingsMockTransport) lastPayload(op string) (json.RawMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.calls) - 1; i >= 0; i-- {
		if m.calls[i].Op == op {
			return m.calls[i].Payload, true
		}
	}
	return nil, false
}

func newMigrationHarness(t *testing.T) (*Page, *state.App, *settingsMockTransport) {
	t.Helper()
	tr := newSettingsMockTransport()
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	b.SetStatus(bridge.ConnReady, "")
	sh := state.NewApp(b, false)
	sh.Locale = protocol.LocaleZh
	var islandCfg state.IslandSettings
	sh.Port.HasIsland = func() bool { return true }
	sh.Port.IslandSettings = func() state.IslandSettings { return islandCfg }
	sh.Port.UpdateIslandSettings = func(patch state.IslandSettingsPatch) {
		if patch.Enabled != nil {
			islandCfg.Enabled = *patch.Enabled
		}
		if patch.TriggerMode != nil {
			islandCfg.TriggerMode = *patch.TriggerMode
		}
		if patch.CompactStyle != nil {
			islandCfg.CompactStyle = *patch.CompactStyle
		}
		if patch.RedactDetails != nil {
			islandCfg.RedactDetails = *patch.RedactDetails
		}
		if patch.AgentPolicies != nil {
			islandCfg.AgentPolicies = *patch.AgentPolicies
		}
	}
	pg := New()
	sh.RouteView = func(*myui.Route) { pg.Render(sh) }
	t.Cleanup(func() {
		pg.Close()
		sh.Close()
		b.Close()
	})
	return pg, sh, tr
}

func waitForSettingsAsync(t *testing.T, tt *myui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	tt.Frame()
}

func assertNoReactiveIssues(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected 0 Untracked reads, got %v", u)
	}
	if s := tt.StaticEffects(); len(s) != 0 {
		t.Fatalf("expected 0 StaticEffects, got %v", s)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("expected 0 OwnedWrites, got %v", w)
	}
}

func TestSettingsMigrationAll13TabsAndAliases(t *testing.T) {
	pg, sh, _ := newMigrationHarness(t)
	sh.Navigate("/settings/general")
	tt := myui.NewTester(sh.View, 1280, 900)
	defer tt.Close()
	tt.Frame()

	tabExpect := map[string]string{
		"general":       "settings-general",
		"appearance":    "settings-appearance-panel",
		"island":        "settings-island",
		"island-agents": "settings-island-agents-panel",
		"providers":     "settings-providers",
		"models":        "settings-models",
		"voice":         "settings-voice-panel",
		"memory":        "settings-memory-panel",
		"skills":        "settings-skills-panel",
		"mcp":           "settings-mcp-panel",
		"github":        "settings-github-panel",
		"connectors":    "settings-connectors",
		"remote":        "settings-remote",
		"updates":       "settings-updates-panel",
		"storage":       "settings-storage-panel",
	}

	visited := 0
	for _, grp := range DefaultNavGroups() {
		for _, item := range grp.Items {
			visited++
			if err := tt.Click(item.Label); err != nil {
				t.Fatalf("click sidebar item %q (%s): %v", item.Label, item.ID, err)
			}
			tt.Frame()
			if pg.ActiveTab(sh) != item.ID {
				t.Fatalf("expected pg.ActiveTab=%q after click, got %q", item.ID, pg.ActiveTab(sh))
			}
			wantRoot := tabExpect[item.ID]
			waitForSettingsAsync(t, tt, func() bool {
				_, ok := tt.Find(wantRoot)
				return ok
			})
			if _, ok := tt.Find(wantRoot); !ok {
				t.Fatalf("tab %q: expected panel root %q", item.ID, wantRoot)
			}
		}
	}
	if visited != 15 {
		t.Fatalf("expected 15 nav items across 5 domains, got %d", visited)
	}

	// Route aliases: /profile -> general (inline profile), /about -> updates, /chat -> connectors.
	sh.Navigate("/settings/profile")
	tt.Frame()
	if _, ok := tt.Find("settings-profile-panel"); !ok {
		t.Fatalf("expected /settings/profile to render inline settings-profile-panel on general")
	}
	sh.Navigate("/settings/about")
	tt.Frame()
	if _, ok := tt.Find("settings-updates-panel"); !ok {
		t.Fatalf("expected /settings/about to render updates panel")
	}
	if _, ok := tt.Find("settings-updates"); !ok {
		t.Fatalf("expected /settings/about to preserve settings-updates label")
	}

	sh.Navigate("/settings/chat")
	tt.Frame()
	if _, ok := tt.Find("settings-connectors"); !ok {
		t.Fatalf("expected /settings/chat to render connectors panel")
	}

	assertNoReactiveIssues(t, tt)
}

func TestSettingsMigrationAutoSaveAndProviderAccordionLogos(t *testing.T) {
	pg, sh, tr := newMigrationHarness(t)
	sh.Navigate("/settings/general")
	tt := myui.NewTester(sh.View, 1280, 900)
	defer tt.Close()
	tt.Frame()

	// Edit profile display name on General -> inline Save button appears.
	pg.extra.profileDisplayName.Set("Bob")
	tt.Frame()
	if !pg.isTabDirty("general") {
		t.Fatalf("expected general/profile tab to be dirty")
	}
	if _, ok := tt.Find("profile-save"); !ok {
		t.Fatalf("expected inline profile-save button when dirty")
	}

	// Switching tabs auto-saves silently via setting.update without blocking with a modal dialog.
	if err := tt.Click("Providers (13)"); err != nil {
		t.Fatalf("click Providers (13) while profile dirty: %v", err)
	}
	tt.Frame()
	if pg.ActiveTab(sh) != "providers" {
		t.Fatalf("expected non-blocking switch to providers, got %q", pg.ActiveTab(sh))
	}
	if !slices.Contains(tr.ops(), protocol.OpSettingUpdate.Op()) {
		t.Fatalf("expected silent auto-save setting.update on tab switch, got %v", tr.ops())
	}

	// Provider logos render on every summary row, while drawer fields stay collapsed until clicked.
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("provider-logo-deepseek")
		return ok
	})
	if _, ok := tt.Find("provider-logo-deepseek"); !ok {
		t.Fatalf("expected embedded provider-logo-deepseek on provider summary row")
	}
	if _, ok := tt.Find("provider-logo-moss"); !ok {
		t.Fatalf("expected embedded provider-logo-moss on provider summary row")
	}
	if _, ok := tt.Find("provider-verify-deepseek"); ok {
		t.Fatalf("expected provider drawer collapsed initially")
	}
	if err := tt.Click("provider-summary-deepseek"); err != nil {
		t.Fatalf("click provider-summary-deepseek: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("provider-verify-deepseek"); !ok {
		t.Fatalf("expected provider drawer expanded after clicking summary row")
	}

	assertNoReactiveIssues(t, tt)
}

func TestSettingsMigrationSearchKeyboardAndAll13Sections(t *testing.T) {
	pg, sh, _ := newMigrationHarness(t)
	sh.Navigate("/settings/general")
	tt := myui.NewTester(sh.View, 1280, 900)
	defer tt.Close()
	tt.Frame()

	// Every one of the 13 nav IDs must appear in settingsSearchIndex.
	indexedTabs := map[string]bool{}
	for _, entry := range settingsSearchIndex {
		indexedTabs[entry.Tab] = true
	}
	for _, grp := range DefaultNavGroups() {
		for _, item := range grp.Items {
			if !indexedTabs[item.ID] {
				t.Fatalf("settingsSearchIndex missing section %q", item.ID)
			}
		}
	}

	// Keyboard Up/Down + Enter in search box.
	if err := tt.Focus("settings-search-input"); err != nil {
		t.Fatalf("focus settings-search-input: %v", err)
	}
	pg.ux.settingsSearch.Set("模型")
	tt.Frame()

	matches := matchSettingsSearch("模型")
	if len(matches) < 2 {
		t.Fatalf("expected >=2 matches for '模型', got %d", len(matches))
	}
	tt.Key(0, myui.KeyDown)
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if pg.ActiveTab(sh) != matches[1].Tab || pg.ux.searchIdx.Peek() != 1 {
		t.Fatalf("expected Down+Enter to activate 2nd match tab %q, got %q index %d", matches[1].Tab, pg.ActiveTab(sh), pg.ux.searchIdx.Peek())
	}

	assertNoReactiveIssues(t, tt)
}

func TestSettingsMigrationRPCRoundTrips(t *testing.T) {
	pg, sh, tr := newMigrationHarness(t)
	sh.Navigate("/settings/general")
	tt := myui.NewTester(sh.View, 1280, 3200)
	defer tt.Close()
	tt.Frame()

	// 1. General: locale switch sends setting.update; island trigger mode updates state.Island.
	if err := tt.Click("English"); err != nil {
		t.Fatalf("click English locale: %v", err)
	}
	tt.Frame()
	if sh.Locale != protocol.LocaleEn {
		t.Fatalf("expected LocaleEn, got %q", sh.Locale)
	}
	if err := tt.Click("settings-island-nav"); err != nil {
		t.Fatalf("click settings-island-nav: %v", err)
	}
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("settings-island-trigger-alerts")
		return ok
	})
	if err := tt.Click("settings-island-trigger-alerts"); err != nil {
		t.Fatalf("click island trigger alerts: %v", err)
	}
	tt.Frame()
	if sh.IslandSettings().TriggerMode != "alertsOnly" {
		t.Fatalf("expected IslandTriggerMode=alertsOnly, got %q", sh.IslandSettings().TriggerMode)
	}

	// 2. Appearance: motion off updates design.MotionDisabled.
	if err := tt.Click("settings-appearance"); err != nil {
		t.Fatalf("click settings-appearance: %v", err)
	}
	tt.Frame()
	if err := tt.Click("settings-motion-off"); err != nil {
		t.Fatalf("click settings-motion-off: %v", err)
	}
	tt.Frame()
	if !design.MotionDisabled() {
		t.Fatalf("expected design.MotionDisabled()=true after clicking Off")
	}
	design.SetMotionDisabled(false)

	// 3. Profile (inline on General): avatar upload via attachment.create + save.
	if err := tt.Click("General"); err != nil {
		t.Fatalf("click General: %v", err)
	}
	tt.Frame()
	pg.uploadProfileAvatarBytes(sh, "avatar.png", "image/png", []byte{0x89, 0x50, 0x4e, 0x47})
	tt.Frame()
	if got := pg.extra.profileDraft.Value().AvatarAttachmentID; got != "att-avatar-1" {
		t.Fatalf("expected uploaded avatar attachment id att-avatar-1, got %q", got)
	}
	if err := tt.Click("profile-save"); err != nil {
		t.Fatalf("click profile-save: %v", err)
	}
	tt.Frame()

	// 4. Providers: provider.get (rev=3), expand accordion, verify, add connection, save with rev.
	if err := tt.Click("Providers (13)"); err != nil {
		t.Fatalf("click Providers (13): %v", err)
	}
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("provider-summary-deepseek")
		return ok
	})
	if err := tt.Click("provider-summary-deepseek"); err != nil {
		t.Fatalf("click provider-summary-deepseek: %v", err)
	}
	tt.Frame()
	if err := tt.Click("provider-verify-deepseek"); err != nil {
		t.Fatalf("click provider-verify-deepseek: %v", err)
	}
	tt.Frame()
	pg.addProvider(sh, protocol.ProviderKindOpenAi)
	tt.Frame()
	if err := tt.Click("providers-save"); err != nil {
		t.Fatalf("click providers-save: %v", err)
	}
	tt.Frame()
	if raw, ok := tr.lastPayload(protocol.OpProviderUpdate.Op()); !ok {
		t.Fatalf("expected provider.update call")
	} else {
		var upd protocol.ProviderUpdate
		if err := json.Unmarshal(raw, &upd); err != nil || upd.Revision < 3 {
			t.Fatalf("expected real Revision>=3 in provider.update, got %d (err=%v)", upd.Revision, err)
		}
	}

	// 5. Models: toggling web search auto-saves immediately via Watch + progressive disclosure toggle.
	if err := tt.Click("settings-models"); err != nil {
		t.Fatalf("click settings-models: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("models-scene-polish"); ok {
		t.Fatalf("expected granular sub-scenes collapsed initially under models-advanced-toggle")
	}
	if err := tt.Click("models-advanced-toggle"); err != nil {
		t.Fatalf("click models-advanced-toggle: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("models-scene-polish"); !ok {
		t.Fatalf("expected models-scene-polish visible after expanding advanced routing")
	}
	pg.extra.providerWebSearchOn.Set(true)
	tt.Frame()

	// 6. Voice: voice.moss.verify + provider.voice.list.
	if err := tt.Click("settings-voice"); err != nil {
		t.Fatalf("click settings-voice: %v", err)
	}
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("voice-moss-verify")
		return ok
	})
	if err := tt.Click("voice-moss-verify"); err != nil {
		t.Fatalf("click voice-moss-verify: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("moss-ok"); !ok {
		t.Fatalf("expected moss-ok chip after voice.moss.verify")
	}

	// 7. Memory: enable Nowledge and save.
	if err := tt.Click("settings-memory"); err != nil {
		t.Fatalf("click settings-memory: %v", err)
	}
	tt.Frame()
	pg.flagSig(MemorySourceKey(protocol.MemorySourceKindNowledge, "enabled")).Set(true)
	pg.fieldSig(MemorySourceKey(protocol.MemorySourceKindNowledge, "url")).Set("http://127.0.0.1:14242/mcp/")
	tt.Frame()
	if err := tt.Click("memory-save"); err != nil {
		t.Fatalf("click memory-save: %v", err)
	}
	tt.Frame()

	// 8. GitHub: github.get + token save.
	if err := tt.Click("settings-github"); err != nil {
		t.Fatalf("click settings-github: %v", err)
	}
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("settings-github-panel")
		return ok
	})
	pg.extra.ghTokenDraft.Set("ghp_testtoken123")
	tt.Frame()
	if err := tt.Click("github-save"); err != nil {
		t.Fatalf("click github-save: %v", err)
	}
	tt.Frame()

	// 9. Skills: list, create, update, delete.
	if err := tt.Click("settings-skills"); err != nil {
		t.Fatalf("click settings-skills: %v", err)
	}
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("skill-new")
		return ok
	})
	if err := tt.Click("skill-new"); err != nil {
		t.Fatalf("click skill-new: %v", err)
	}
	tt.Frame()
	pg.fieldSig("skill:name").Set("Release Smoke")
	pg.fieldSig("skill:desc").Set("Verify release build")
	pg.fieldSig("skill:body").Set("# Smoke\nRun checks.")
	if err := tt.Click("skill-save"); err != nil {
		t.Fatalf("click skill-save (create): %v", err)
	}
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("skill-delete")
		return ok
	})
	pg.fieldSig("skill:desc").Set("Updated desc")
	if err := tt.Click("skill-save"); err != nil {
		t.Fatalf("click skill-save (update): %v", err)
	}
	tt.Frame()
	if err := tt.Click("skill-delete"); err != nil {
		t.Fatalf("click skill-delete: %v", err)
	}
	tt.Frame()

	ops := tr.ops()
	for _, want := range []protocol.EndpointId{
		protocol.OpAgentList.ID(),
		protocol.OpSettingGet.ID(),
		protocol.OpSettingValidate.ID(),
		protocol.OpSettingUpdate.ID(),
		protocol.OpAttachmentCreate.ID(),
		protocol.OpProviderGet.ID(),
		protocol.OpProviderVerify.ID(),
		protocol.OpProviderUpdate.ID(),
		protocol.OpProviderVoiceList.ID(),
		protocol.OpVoiceMossVerify.ID(),
		protocol.OpGithubGet.ID(),
		protocol.OpSkillList.ID(),
		protocol.OpSkillCreate.ID(),
		protocol.OpSkillUpdate.ID(),
		protocol.OpSkillDelete.ID(),
	} {
		if !slices.Contains(ops, want.Op()) {
			t.Fatalf("expected RPC op %q in %v", want.Op(), ops)
		}
	}

	assertNoReactiveIssues(t, tt)
}
