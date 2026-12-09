package views

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	pagesagents "vibevalley.dev/vibevalley/gui/pages/agents"
	pagesruntimes "vibevalley.dev/vibevalley/gui/pages/runtimes"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestSetupUXProviderSourceAndOnboarding(t *testing.T) {
	wb, sh, _ := newDashboardFixtureWorkbench(t, false)
	sh.Locale = protocol.LocaleZh

	// #005: env var vs settings.json vs unconfigured
	t.Setenv("DEEPSEEK_API_KEY", "sk-env-test-123456")
	lblEnv, _ := wb.providerSourceBadge(sh, ProviderConfig{ID: "deepseek"})
	if !strings.Contains(lblEnv, "环境变量") {
		t.Fatalf("expected env var badge for deepseek, got %q", lblEnv)
	}
	lblSet, _ := wb.providerSourceBadge(sh, ProviderConfig{ID: "openai", Configured: true})
	if !strings.Contains(lblSet, "settings.json") {
		t.Fatalf("expected settings.json badge for configured openai, got %q", lblSet)
	}
	lblNone, _ := wb.providerSourceBadge(sh, ProviderConfig{ID: "xai"})
	if lblNone != "未配置" {
		t.Fatalf("expected 未配置 badge for xai, got %q", lblNone)
	}

	// #082: when zero providers are configured, onboarding banner appears and navigates
	for _, envKey := range providerEnvVars {
		t.Setenv(envKey, "")
	}
	wb.mu.Lock()
	for i := range wb.ProviderConfigs {
		wb.ProviderConfigs[i].Configured = false
	}
	wb.mu.Unlock()
	if wb.HasConfiguredAIProvider(sh) {
		t.Fatalf("expected HasConfiguredAIProvider=false when all providers cleared")
	}

	sh.Navigate("/settings/providers")
	tester := myui.NewTester(sh.View, 1280, 900)
	tester.Frame()
	if _, ok := tester.Find("no-provider-onboarding-banner"); !ok {
		t.Fatalf("expected no-provider-onboarding-banner when no provider configured")
	}
	if err := tester.Click("onboarding-go-runtimes"); err != nil {
		t.Fatalf("click onboarding-go-runtimes: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteRuntimes {
		t.Fatalf("expected route /runtimes after clicking onboarding-go-runtimes, got %s", sh.Route)
	}
	if untracked := tester.Untracked(); len(untracked) != 0 {
		t.Fatalf("unexpected untracked signals: %+v", untracked)
	}
}

func TestSetupUXConnectorPendingReasonProgressiveAndOptimisticClear(t *testing.T) {
	tr := &connectorRecordingTransport{}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	defer b.Close()
	user := "wx-user"
	ch := "general"
	b.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{
		Seq: 1,
		Collab: protocol.CollabSlice{
			Seq: 1,
			Connectors: []protocol.ConnectorStatus{
				{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStatePaused, User: &user, Channel: &ch, Pending: 15},
				{Id: protocol.ConnectorIDFeishu, State: protocol.ConnectorStateVerify, Pending: 0},
				{Id: protocol.ConnectorIDQq, State: protocol.ConnectorStateConnected, Channel: &ch, Pending: 0},
			},
		},
	})

	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.Locale = protocol.LocaleZh
	wb := NewWorkbench()
	wb.Bind(sh)
	sh.Navigate("/settings/connectors")

	tester := myui.NewTester(sh.View, 1280, 960)
	tester.Frame()

	// #006: Paused + Pending>0 shows inline reason
	if _, ok := tester.Find("connector-pending-reason-weixin"); !ok {
		t.Fatalf("expected connector-pending-reason-weixin when paused with pending>0")
	}

	// #015: Feishu in Verify stage shows verify input only; QQ in Connected hides AppID/Secret and shows channel bind
	if _, ok := tester.Find("connector-stage-verify-feishu"); !ok {
		t.Fatalf("expected feishu verify stage")
	}
	if _, ok := tester.Find("connector-appid-feishu"); ok {
		t.Fatalf("feishu in verify stage should hide App ID input")
	}
	if _, ok := tester.Find("connector-stage-connected-qq"); !ok {
		t.Fatalf("expected qq connected stage")
	}
	if _, ok := tester.Find("connector-appid-qq"); ok {
		t.Fatalf("qq in connected stage should hide credentials")
	}

	// #055: Clicking clear immediately overrides local pending to 0 without waiting for new CollabSlice
	if err := tester.Click("connector-clear-outbox-weixin"); err != nil {
		t.Fatalf("click connector-clear-outbox-weixin: %v", err)
	}
	tester.Frame()
	if got := wb.effectiveConnectorPending(sh, "weixin", 15); got != 0 {
		t.Fatalf("expected optimistic effective pending=0 after clear, got %d", got)
	}
	if _, ok := tester.Find("connector-pending-reason-weixin"); ok {
		t.Fatalf("expected pending reason to disappear once local pending cleared to 0")
	}
}

func TestSetupUXSettingsSearchAndMcpUndoAndUpdatesEnv(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	sh.Locale = protocol.LocaleZh
	sh.SetUpdater(updater.NewUpdater(updater.UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.33",
		BundlePath:     "/Applications/VibeValley-Alpha.app",
		FeedURL:        "file:///tmp/release.json",
	}))
	sh.Navigate("/settings")

	tester := myui.NewTester(sh.View, 1280, 900)
	tester.Frame()

	// #048: Fuzzy search locates outbox cleanup setting and highlights target
	ux := getSetupUX(wb)
	ux.settingsSearch.Set("未投递清理")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("settings-search-result-outbox"); err != nil {
		t.Fatalf("click settings-search-result-outbox: %v", err)
	}
	tester.Frame()
	if wb.SettingsTab != "connectors" {
		t.Fatalf("expected SettingsTab=connectors after selecting outbox result, got %q", wb.SettingsTab)
	}
	if _, ok := tester.Find("settings-search-highlight-outbox"); !ok {
		t.Fatalf("expected settings-search-highlight-outbox banner")
	}

	// #093: Updates page shows Alpha + Local Feed badges and toggles highlighted fix notes
	sh.Navigate("/settings/updates")
	sh.Bump()
	tester.Frame()
	if _, ok := tester.Find("settings-update-env-badges"); !ok {
		t.Fatalf("expected settings-update-env-badges on updates page")
	}
	if err := tester.Click("settings-update-view-notes"); err != nil {
		t.Fatalf("click settings-update-view-notes: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("settings-update-notes-highlighted"); !ok {
		t.Fatalf("expected settings-update-notes-highlighted after clicking View Changes")
	}

	// #069: Removing an MCP server pushes an Undo toast that restores it via runtime.mcpServer.save
	cmd := "npx"
	ex := getSettingsExtra(wb)
	settingsExtraMu.Lock()
	ex.mcpServers[protocol.McpHostIdClaude] = []protocol.McpServerEntry{{
		Host:      protocol.McpHostIdClaude,
		Name:      "context7",
		Transport: protocol.McpServerTransportKindStdio,
		Command:   &cmd,
		Args:      []string{"-y", "@upstash/context7-mcp"},
		Enabled:   true,
	}}
	settingsExtraMu.Unlock()

	if err := wb.RemoveHostMcpServer(sh, protocol.McpHostIdClaude, "context7"); err != nil {
		t.Fatalf("RemoveHostMcpServer: %v", err)
	}
	toasts := sh.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected Undo toast after RemoveHostMcpServer, got %+v", toasts)
	}
	if ok := sh.Toasts.TriggerAction(toasts[len(toasts)-1].ID); !ok {
		t.Fatalf("expected TriggerAction to invoke MCP undo callback")
	}
	if !slices.Contains(stub.CallOps(), protocol.EndpointRuntimeMcpServerSave.Op()) {
		t.Fatalf("expected runtime.mcpServer.save on MCP undo, got %v", stub.CallOps())
	}
}

func TestSetupUXRuntimesDiagnosticMaskingAndEnvUndo(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	sh.Locale = protocol.LocaleZh
	st := wb.Runtimes
	st.SeedRuntimes([]protocol.RuntimeInfo{
		{
			Id:           "aider",
			Preset:       protocol.RuntimePreset{Id: "aider", Label: "Aider", Blurb: "Git pair programmer"},
			Installation: protocol.NewInstallationNotFound(),
			Settings: protocol.RuntimeSettings{
				Enabled: false,
				Env:     map[string]string{"OPENAI_API_KEY": "sk-123456789f2a"},
			},
		},
	}, "aider")

	// #021 mask helper check
	if got := pagesruntimes.MaskEnvValue("sk-123456789f2a"); got != "sk-••••9f2a" {
		t.Fatalf("expected sk-••••9f2a, got %q", got)
	}

	sh.Navigate("/runtimes")
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// #008: Unavailable runtime diagnostic card + copy install command button
	if _, ok := tester.Find("runtime-missing-diagnostic-aider"); !ok {
		t.Fatalf("expected runtime-missing-diagnostic-aider card")
	}
	if err := tester.Click("runtime-copy-install-aider"); err != nil {
		t.Fatalf("click runtime-copy-install-aider: %v", err)
	}
	tester.Frame()

	// #021: Env vars default collapsed when non-empty; expand button reveals edit controls
	if _, ok := tester.Find("Add Env Var"); ok {
		t.Fatalf("expected env var editor to be collapsed by default when env vars exist")
	}
	if err := tester.Click("runtime-env-expand-aider"); err != nil {
		t.Fatalf("click runtime-env-expand-aider: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("Add Env Var"); !ok {
		t.Fatalf("expected Add Env Var after expanding env section")
	}

	// #068: Removing env var triggers 6s Undo toast and restores exact value
	if err := tester.Click("Remove Env OPENAI_API_KEY"); err != nil {
		t.Fatalf("click Remove Env OPENAI_API_KEY: %v", err)
	}
	tester.Frame()
	if _, exists := st.Runtimes()[0].Settings.Env["OPENAI_API_KEY"]; exists {
		t.Fatalf("expected OPENAI_API_KEY removed")
	}
	toasts := sh.Toasts.Items()
	var undoID string
	for i := len(toasts) - 1; i >= 0; i-- {
		if toasts[i].ActionLabel != "" {
			undoID = toasts[i].ID
			break
		}
	}
	if undoID == "" {
		t.Fatalf("expected Undo toast after removing env var")
	}
	if !sh.Toasts.TriggerAction(undoID) {
		t.Fatalf("expected Undo action to succeed")
	}
	if got := st.Runtimes()[0].Settings.Env["OPENAI_API_KEY"]; got != "sk-123456789f2a" {
		t.Fatalf("expected restored OPENAI_API_KEY=sk-123456789f2a, got %q", got)
	}
	if !slices.Contains(stub.CallOps(), protocol.EndpointRuntimeSettingUpdate.Op()) {
		t.Fatalf("expected runtime.setting.update RPC on undo")
	}
}

func TestSetupUXAgentsCapabilitiesOptimisticAdoptAndDeleteUndo(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	sh.Locale = protocol.LocaleZh
	st := wb.Agents

	// #011: Natural-language capability tags
	reviewCaps := pagesagents.CapabilityLabels(true, protocol.Agent{
		Name:            "代码审查官",
		Role:            protocol.AgentRoleWorker,
		DisallowedTools: []string{"write_file"},
		Toolsets:        []protocol.Toolset{protocol.ToolsetIssue},
	})
	if len(reviewCaps) == 0 || reviewCaps[0].Label != "仅只读审查" {
		t.Fatalf("expected 仅只读审查 for read-only agent, got %+v", reviewCaps)
	}
	researchCaps := pagesagents.CapabilityLabels(true, protocol.Agent{
		Name: "Scout",
		Role: protocol.AgentRoleWorker,
		Duty: "联网调研竞品",
	})
	hasWeb := false
	for _, c := range researchCaps {
		if c.Label == "可联网检索" {
			hasWeb = true
		}
	}
	if !hasWeb {
		t.Fatalf("expected 可联网检索 tag, got %+v", researchCaps)
	}

	sh.Navigate("/agents")
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// #058: Adopting template highlights newly added agent
	st.AdoptTemplate(sh, protocol.AgentTemplate{
		Id:      "qa-pro",
		Name:    "测试专家",
		Role:    protocol.AgentRoleWorker,
		Duty:    "编写回归测试",
		Runtime: "claude",
	}, "claude")
	sh.Bump()
	tester.Frame()
	highlightedID := st.HighlightedAgentID()
	if highlightedID == "" {
		t.Fatalf("expected highlightedAgentID to be set after optimistic template adoption")
	}
	if _, ok := tester.Find("agent-highlighted-" + highlightedID); !ok {
		t.Fatalf("expected highlighted badge for newly adopted agent %s", highlightedID)
	}

	// #067: Deleting teammate caches JSON and 8s Undo rebuilds it via agent.create
	targetID := highlightedID
	st.DeleteByID(sh, targetID)
	sh.Bump()
	tester.Frame()
	toasts := sh.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected Undo toast after deleting agent, got %+v", toasts)
	}
	if !sh.Toasts.TriggerAction(toasts[len(toasts)-1].ID) {
		t.Fatalf("expected agent delete Undo action to run")
	}
	found := false
	for _, ag := range st.Agents() {
		if ag.Id == targetID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected deleted agent %s to be rebuilt into st.agents on undo", targetID)
	}
	if !slices.Contains(stub.CallOps(), protocol.EndpointAgentCreate.Op()) {
		t.Fatalf("expected agent.create RPC on undo, got %v", stub.CallOps())
	}
	_ = json.Valid
}
