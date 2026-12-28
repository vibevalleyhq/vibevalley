package desktop

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func setupReply(t *testing.T, v any) (bridge.CallReply, error) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bridge.CallReply{Payload: b}, nil
}

type setupTester struct {
	*myui.Tester
	t *testing.T
}

func startSetup(t *testing.T, sh *Shell, route string) setupTester {
	sh.SetLocale(protocol.LocaleZh)
	sh.Navigate(route)
	tc := setupTester{myui.NewTester(sh.View, 1440, 900), t}
	t.Cleanup(tc.Close)
	tc.settle()
	return tc
}
func (tc setupTester) settle() {
	tc.Frame()
	tc.Advance(180 * time.Millisecond)
	tc.Frame()
}
func (tc setupTester) waitFor(label string) {
	tc.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tc.Frame()
		if _, ok := tc.Find(label); ok {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	tc.Frame()
}
func (tc setupTester) click(label string) {
	tc.t.Helper()
	if err := tc.Click(label); err != nil {
		tc.t.Fatalf("click %s: %v", label, err)
	}
	tc.settle()
}
func (tc setupTester) expect(label string, want bool) {
	tc.t.Helper()
	if _, ok := tc.Find(label); ok != want {
		tc.t.Fatalf("expected %q present=%t", label, want)
	}
}

func TestSettingsFirstProviderFlow(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	defer wb.Close()
	defer sh.Close()
	ps := protocol.ProviderStatus{Revision: 1, Providers: []protocol.Provider{
		{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek},
		{Id: "openai", Name: "OpenAI", Kind: protocol.ProviderKindOpenAi},
	}}
	attempts, updates := 0, 0
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpProviderGet.Op():
			return setupReply(t, ps)
		case protocol.OpProviderUpdate.Op():
			var u protocol.ProviderUpdate
			if err := json.Unmarshal(raw, &u); err != nil {
				t.Fatal(err)
			}
			updates++
			if u.Revision != ps.Revision || !u.Providers[0].Enabled {
				t.Fatal("stale or disabled provider update")
			}
			if updates == 1 {
				if u.Providers[0].Key.Value == nil || *u.Providers[0].Key.Value != "演示文字" {
					t.Fatal("first save lost the draft")
				}
				ps.Providers[0].Enabled = true
				ps.Providers[0].Key.Source = new(protocol.KeySourceSettings)
			} else if u.Providers[0].Key.Set {
				t.Fatal("model switch resent a key")
			}
			ps.Revision++
			ps.Orchestrator = u.Orchestrator
			ps.ScenePolicies = u.ScenePolicies
			return setupReply(t, ps)
		case protocol.OpProviderVerify.Op():
			var req protocol.ProviderVerifyRequest
			if err := json.Unmarshal(raw, &req); err != nil || req.Provider != "deepseek" || req.Revision != ps.Revision {
				t.Fatal("wrong verification target or revision")
			}
			attempts++
			item := &ps.Providers[0]
			// A stale catalog and a coarse Chat.Ready flag cannot override a failed check.
			item.Models = []protocol.ProviderModel{
				{Id: "deepseek-chat", Owner: item.Id, Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat}},
				{Id: "deepseek-reasoner", Owner: item.Id, Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat}},
			}
			ps.Chat = protocol.ReadinessReady()
			item.Verification = &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusFailed, Error: new("401 Unauthorized")}
			if attempts > 1 {
				item.Verification = &protocol.ProviderVerification{Status: protocol.ProviderVerificationStatusVerified}
				ps.Orchestrator = &protocol.ProviderBinding{Provider: item.Id, Model: item.Models[0].Id}
			}
			ps.Revision++
			return setupReply(t, ps)
		}
		return bridge.CallReply{}, nil
	}
	tc := startSetup(t, sh, "/settings/providers")
	defer tc.Close()
	tc.waitFor("provider-summary-deepseek")
	tc.click("onboarding-go-providers")
	tc.expect("onboarding-provider-openai", true)
	tc.click("onboarding-provider-deepseek")
	if !tc.Focused("provider-key-deepseek") {
		t.Fatal("API key did not receive focus")
	}
	tc.Type("演示文字")
	tc.settle()
	tc.click("provider-verify-deepseek")
	tc.expect("provider-retry-deepseek", true)
	tc.expect("settings-autosave-pill", false)
	if !tc.HasText("401 Unauthorized") || wb.Settings.HasConfiguredAIProvider(sh.App) || attempts != 1 || updates != 1 {
		t.Fatalf("failed verification accepted or duplicated: %d saves, %d checks", updates, attempts)
	}
	tc.click("settings-models")
	tc.click("models-pick-orchestrator")
	tc.expect("models-option-orchestrator-deepseek-deepseek-chat", false)
	tc.click("models-verify-deepseek")
	tc.click("provider-retry-deepseek")
	tc.expect("models-picker-orchestrator:bind", true)
	if !wb.Settings.HasConfiguredAIProvider(sh.App) || updates != 1 || attempts != 2 {
		t.Fatalf("retry did not refresh models: %d saves, %d checks", updates, attempts)
	}
	tc.click("models-filter-orchestrator:bind")
	tc.Type("deepseek")
	tc.settle()
	tc.Key(0, myui.KeyDown)
	tc.settle()
	tc.expect("models-current-deepseek-deepseek-chat", true)
	tc.expect("models-cursor-deepseek-deepseek-reasoner", true)
	tc.Key(0, myui.KeyEnter)
	tc.settle()
	tc.expect("models-switch-saved", true)
	tc.expect("models-save", false)
	if updates != 2 || ps.Orchestrator == nil || ps.Orchestrator.Model != "deepseek-reasoner" {
		t.Fatalf("expected one model switch, got %d total saves", updates)
	}
	tc.click("models-undo-switch")
	if updates != 3 || ps.Orchestrator == nil || ps.Orchestrator.Model != "deepseek-chat" {
		t.Fatal("undo did not restore the previous model")
	}
	tc.expect("models-undo-switch", false)
}

func TestSettingsSingleProviderSkipsChoice(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	defer wb.Close()
	defer sh.Close()
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpProviderGet.Op() {
			return setupReply(t, protocol.ProviderStatus{Revision: 1, Providers: []protocol.Provider{{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek}}})
		}
		return bridge.CallReply{}, nil
	}
	tc := startSetup(t, sh, "/settings/providers")
	defer tc.Close()
	tc.waitFor("provider-summary-deepseek")
	tc.click("onboarding-go-providers")
	if !tc.Focused("provider-key-deepseek") {
		t.Fatal("single connection should focus immediately")
	}
}

func setupRuntimeReply(t *testing.T, rts []protocol.RuntimeInfo, raw json.RawMessage) (bridge.CallReply, error) {
	var u protocol.RuntimeSettingUpdateInput
	if err := json.Unmarshal(raw, &u); err != nil {
		t.Fatal(err)
	}
	for i, r := range rts {
		if r.Id == u.Id {
			r.Settings = protocol.RuntimeSettings{Enabled: u.Enabled, BinPath: u.BinPath, DefaultModel: u.DefaultModel, DefaultEffort: u.DefaultEffort, Env: u.Env, MaxWorking: u.MaxWorking, DailyBudget: u.DailyBudget}
			rts[i] = r
			return setupReply(t, r)
		}
	}
	return bridge.CallReply{}, errors.New("unknown test runtime")
}

func testSetupRuntimes() []protocol.RuntimeInfo {
	claudeModels := []protocol.ModelEntry{
		{Id: "default", Name: "default"},
		{Id: "opus", Name: "claude-opus-4-6"},
		{Id: "sonnet", Name: "claude-sonnet-4-6"},
		{Id: "haiku", Name: "claude-haiku-4-5"},
		{Id: "claude-opus-4-6", Name: "Claude Opus 4.6"},
		{Id: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6"},
		{Id: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5"},
		{Id: "claude-haiku-4-5", Name: "Claude Haiku 4.5"},
		{Id: "claude-3-7-sonnet", Name: "Claude 3.7 Sonnet"},
		{Id: "claude-3-5-sonnet", Name: "Claude 3.5 Sonnet"},
		{Id: "claude-3-5-haiku", Name: "Claude 3.5 Haiku"},
		{Id: "claude-opus-4-1", Name: "Claude Opus 4.1"},
		{Id: "claude-sonnet-4-0", Name: "Claude Sonnet 4.0"},
		{Id: "claude-opus-4-0", Name: "Claude Opus 4.0"},
	}
	codexModels := []protocol.ModelEntry{
		{Id: "gpt-6.3-astra", Name: "GPT-6.3 Astra", EffortLevels: []string{"low", "medium", "high", "xhigh"}, IsDefault: true},
	}
	avail := func(id, label, cmd string, models *[]protocol.ModelEntry) protocol.RuntimeInfo {
		return protocol.RuntimeInfo{
			Id:           id,
			Preset:       protocol.RuntimePreset{Id: id, Label: label},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: cmd}),
			Models:       models,
			Settings:     protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		}
	}
	return []protocol.RuntimeInfo{
		avail("claude", "Claude Code", "claude", &claudeModels),
		avail("codex", "Codex", "codex", &codexModels),
		avail("dsh", "DeepSeek Harness", "dsh", nil),
		avail("opencode", "opencode", "opencode", nil),
		avail("vivian", "Vivian", "in-process", nil),
		avail("grok", "Grok", "grok", nil),
		avail("kimi", "Kimi", "kimi", nil),
		avail("antigravity", "Antigravity", "agy", nil),
		avail("pi", "Pi", "pi", nil),
	}
}

func seedSetupRuntimes(t *testing.T, wb *Workbench, stub *stubInProc) {
	rts := wb.Runtimes.Runtimes()
	if len(rts) == 0 {
		rts = testSetupRuntimes()
		wb.Runtimes.SeedRuntimes(rts, rts[0].Id)
	}
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpRuntimeSettingUpdate.Op() {
			return setupRuntimeReply(t, rts, raw)
		}
		return bridge.CallReply{}, nil
	}
}

func TestRuntimeSetupActions(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	defer wb.Close()
	defer sh.Close()
	rts := append(testSetupRuntimes(), protocol.RuntimeInfo{Id: "aider", Preset: protocol.RuntimePreset{Id: "aider", Label: "Aider"}, Installation: protocol.NewInstallationNotFound()})
	wb.Runtimes.SeedRuntimes(rts, "codex")
	var opened protocol.SessionOpenWorkspaceInput
	reject := false
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpRuntimeSettingUpdate.Op():
			if reject {
				return bridge.CallReply{}, errors.New("write failed")
			}
			return setupRuntimeReply(t, rts, raw)
		case protocol.OpSessionOpenWorkspace.Op():
			if err := json.Unmarshal(raw, &opened); err != nil {
				t.Fatal(err)
			}
			return bridge.CallReply{Payload: json.RawMessage(`{"id":"setup-session"}`)}, nil
		}
		return bridge.CallReply{}, nil
	}
	tc := startSetup(t, sh, "/settings/providers")
	defer tc.Close()
	tc.click("onboarding-go-runtimes")
	tc.expect("runtime-start-chat-codex", true)
	tc.click("Runtime Aider")
	tc.expect("runtime-missing-diagnostic-aider", true)
	tc.expect("runtime-start-chat-aider", false)
	tc.click("Runtime Claude Code")
	tc.click("Default Model Selector")
	if len(*rts[0].Models) != 14 {
		t.Fatal("expected 14 model choices")
	}
	box, ok := tc.Find("runtime-model-list")
	if !ok {
		t.Fatal("model list missing")
	}
	tc.Scroll(myui.Point{X: box.X + 12, Y: box.Y + 24}, 0, 650)
	tc.settle()
	tc.click("Claude Opus 4.0")
	tc.click("Default Model Selector")
	if wb.Runtimes.Runtimes()[0].Settings.DefaultModel != "claude-opus-4-0" {
		t.Fatal("14th model not retained")
	}
	tc.Key(0, myui.KeyEscape)
	tc.settle()
	tc.click("Runtime Codex")
	reject = true
	tc.click("Toggle Runtime codex")
	tc.expect("runtime-save-error-codex", true)
	if !wb.Runtimes.Runtimes()[1].Settings.Enabled || !tc.HasText("未能停用 Codex") {
		t.Fatal("failed disable changed runtime")
	}
	reject = false
	tc.click("runtime-save-retry-codex")
	tc.expect("runtime-save-error-codex", false)
	tc.expect("runtime-enable-hint-codex", true)
	if wb.Runtimes.Runtimes()[1].Settings.Enabled {
		t.Fatal("retry was not committed")
	}
	tc.click("Toggle Runtime codex")
	wb.Projects.Repos = []*projects.RepoEntry{{ID: "sandbox", Name: "fixture", Path: t.TempDir()}}
	wb.Projects.ActiveRepoID = "sandbox"
	tc.click("runtime-start-chat-codex")
	if sh.CurrentRoute() != state.RouteProjects || opened.Runtime != "codex" || opened.Cwd == nil || *opened.Cwd == "" {
		t.Fatalf("did not open Codex in workspace: %q %q", sh.CurrentRoute(), opened.Runtime)
	}
}

func TestTeammateSetupActions(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	defer wb.Close()
	defer sh.Close()
	fixtureAgents := []protocol.Agent{
		{Id: "worker-claude", Code: "W-01", PersonaMode: protocol.PersonaModeAppend, Name: "Claude Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "claude", Enabled: true},
		{Id: "worker-codex", Code: "W-02", PersonaMode: protocol.PersonaModeAppend, Name: "Codex Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "codex", Enabled: true},
		{Id: "worker-aider", Code: "W-03", PersonaMode: protocol.PersonaModeAppend, Name: "Aider Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "aider", Enabled: true},
		{Id: "worker-disabled", Code: "W-04", PersonaMode: protocol.PersonaModeAppend, Name: "Disabled Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "claude", Enabled: false},
	}
	var created protocol.Agent
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAgentList.Op():
			return setupReply(t, fixtureAgents)
		case protocol.OpRuntimeList.Op():
			return setupReply(t, testSetupRuntimes())
		case protocol.OpAgentCreate.Op():
			if err := json.Unmarshal(raw, &created); err != nil {
				t.Fatal(err)
			}
			created.Id = "created-agent"
			return setupReply(t, created)
		}
		return bridge.CallReply{}, nil
	}
	tc := startSetup(t, sh, "/agents")
	defer tc.Close()
	all := wb.Agents.Agents()
	tc.click("Toggle Unavailable Runtimes")
	shown := 0
	for _, ag := range all {
		if _, ok := tc.Find("Select Agent " + ag.Id); ok {
			shown++
		}
	}
	// One unavailable runtime (aider) and one disabled bot.
	if shown != 2 || len(all) != 4 {
		t.Fatalf("worker filter showed %d of %d", shown, len(all))
	}
	tc.click("Show Ready Runtimes")
	tc.click("Select Agent worker-claude")
	tc.click("agent-delete")
	tc.expect("agent-delete-impact", true)
	if !tc.HasText("Claude Code") || !tc.HasText("工单保留") {
		t.Fatal("missing target or deletion scope")
	}
	tc.click("agent-delete-cancel")
	if wb.Agents.SelectedAgentID() != "worker-claude" || !reflect.DeepEqual(all, wb.Agents.Agents()) || slices.Contains(stub.CallOps(), protocol.OpAgentDelete.Op()) {
		t.Fatal("cancel changed roster")
	}
	tc.click(locales.AgentsCloseDetail())
	tc.click(locales.RosterAdd())
	tc.click("agent-create-name")
	tc.Type("   ")
	tc.settle()
	tc.expect("agent-create-required", true)
	_ = tc.Click(locales.AgentsCreateTeammate())
	tc.settle()
	if slices.Contains(stub.CallOps(), protocol.OpAgentCreate.Op()) {
		t.Fatal("submitted whitespace name")
	}
	tc.click("agent-create-name")
	tc.Type("交互设计师")
	tc.settle()
	tc.expect("agent-create-required", false)
	tc.click(locales.AgentsCreateTeammate())
	if created.Name != "交互设计师" || len(wb.Agents.Agents()) != len(all)+1 || wb.Agents.HighlightedAgentID() != "created-agent" {
		t.Fatalf("unexpected created state: name=%q count=%d highlight=%q", created.Name, len(wb.Agents.Agents()), wb.Agents.HighlightedAgentID())
	}
}

func TestProfileBlurFailureRetry(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	defer wb.Close()
	defer sh.Close()
	calls := 0
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpSettingUpdate.Op() {
			var u protocol.SettingsUpdate
			if err := json.Unmarshal(raw, &u); err != nil {
				t.Fatal(err)
			}
			if u.Profile == nil || u.Profile.DisplayName == nil || *u.Profile.DisplayName != "林澈" {
				t.Fatal("profile draft lost")
			}
			calls++
			if calls == 1 {
				return bridge.CallReply{}, errors.New("offline")
			}
			return setupReply(t, protocol.SettingsStatus{Locale: protocol.LocaleZh, Profile: u.Profile})
		}
		return bridge.CallReply{}, nil
	}
	tc := startSetup(t, sh, "/settings/general")
	defer tc.Close()
	tc.click("profile-display-name")
	tc.Type("林澈")
	tc.settle()
	if calls != 0 {
		t.Fatal("saved while typing")
	}
	tc.click("profile-tagline")
	tc.expect("profile-save-retry", true)
	tc.click("profile-save-retry")
	tc.expect("profile-save-error", false)
	if calls != 2 {
		t.Fatalf("wanted failed blur save and one retry, got %d", calls)
	}
}
