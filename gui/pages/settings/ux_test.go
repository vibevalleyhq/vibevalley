package settings

import (
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func newTestSettingsHarness(t *testing.T) (*Page, *shell.Shell, *connectorRecordingTransport) {
	t.Helper()
	tr := &connectorRecordingTransport{}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), false)
	pg := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { pg.Render(s) }
	t.Cleanup(func() {
		pg.Close()
		sh.Close()
		b.Close()
	})
	return pg, sh, tr
}

func TestSetupUXProviderSourceAndOnboarding(t *testing.T) {
	pg, sh, _ := newTestSettingsHarness(t)
	sh.Locale = protocol.LocaleZh

	t.Setenv("DEEPSEEK_API_KEY", "sk-env-test-123456")
	lblEnv, _ := pg.providerSourceBadge(sh, ProviderConfig{ID: "deepseek"})
	if !strings.Contains(lblEnv, "环境变量") {
		t.Fatalf("expected env var badge for deepseek, got %q", lblEnv)
	}
	lblSet, _ := pg.providerSourceBadge(sh, ProviderConfig{ID: "openai", Configured: true})
	if !strings.Contains(lblSet, "settings.json") {
		t.Fatalf("expected settings.json badge for configured openai, got %q", lblSet)
	}
	lblNone, _ := pg.providerSourceBadge(sh, ProviderConfig{ID: "xai"})
	if lblNone != "未配置" {
		t.Fatalf("expected 未配置 badge for xai, got %q", lblNone)
	}

	for _, envKey := range providerEnvVars {
		t.Setenv(envKey, "")
	}
	pg.mu.Lock()
	for i := range pg.ProviderConfigs {
		pg.ProviderConfigs[i].Configured = false
	}
	pg.mu.Unlock()
	if pg.HasConfiguredAIProvider(sh) {
		t.Fatalf("expected HasConfiguredAIProvider=false when all providers cleared")
	}

	sh.Navigate("/settings/providers")
	tester := myui.NewTester(sh.View, 1280, 900)
	defer tester.Close()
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
	pg, sh, _ := newTestSettingsHarness(t)
	sh.Locale = protocol.LocaleZh
	user := "wx-user"
	ch := "general"
	sh.Bridge.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{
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
	sh.Navigate("/settings/connectors")

	tester := myui.NewTester(sh.View, 1280, 960)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("connector-pending-reason-weixin"); !ok {
		t.Fatalf("expected connector-pending-reason-weixin when paused with pending>0")
	}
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

	if err := tester.Click("connector-clear-outbox-weixin"); err != nil {
		t.Fatalf("click connector-clear-outbox-weixin: %v", err)
	}
	tester.Frame()
	if err := tester.Click("确认清理"); err != nil {
		t.Fatalf("confirm clear: %v", err)
	}
	tester.Frame()
	if got := pg.effectiveConnectorPending(sh, "weixin", 15); got != 0 {
		t.Fatalf("expected optimistic effective pending=0 after clear, got %d", got)
	}
	if _, ok := tester.Find("connector-pending-reason-weixin"); ok {
		t.Fatalf("expected pending reason to disappear once local pending cleared to 0")
	}
}

func TestSetupUXSettingsSearchAndMcpUndoAndUpdatesEnv(t *testing.T) {
	pg, sh, tr := newTestSettingsHarness(t)
	sh.Locale = protocol.LocaleZh
	sh.SetUpdater(updater.NewUpdater(updater.UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.33",
		BundlePath:     "/Applications/VibeValley-Alpha.app",
		FeedURL:        "file:///tmp/release.json",
	}))
	sh.Navigate("/settings")

	tester := myui.NewTester(sh.View, 1280, 900)
	defer tester.Close()
	tester.Frame()

	pg.ux.settingsSearch.Set("未投递清理")
	sh.MarkDirty()
	tester.Frame()
	if err := tester.Click("settings-search-result-outbox"); err != nil {
		t.Fatalf("click settings-search-result-outbox: %v", err)
	}
	tester.Frame()
	if pg.Tab != "connectors" {
		t.Fatalf("expected Tab=connectors after selecting outbox result, got %q", pg.Tab)
	}
	if _, ok := tester.Find("settings-search-highlight-outbox"); !ok {
		t.Fatalf("expected settings-search-highlight-outbox banner")
	}

	sh.Navigate("/settings/updates")
	sh.MarkDirty()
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

	cmd := "npx"
	pg.extraMu.Lock()
	pg.extra.mcpServers[protocol.McpHostIdClaude] = []protocol.McpServerEntry{{
		Host:      protocol.McpHostIdClaude,
		Name:      "context7",
		Transport: protocol.McpServerTransportKindStdio,
		Command:   &cmd,
		Args:      []string{"-y", "@upstash/context7-mcp"},
		Enabled:   true,
	}}
	pg.extraMu.Unlock()

	if err := pg.RemoveHostMcpServer(sh, protocol.McpHostIdClaude, "context7"); err != nil {
		t.Fatalf("RemoveHostMcpServer: %v", err)
	}
	toasts := sh.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected Undo toast after RemoveHostMcpServer, got %+v", toasts)
	}
	if ok := sh.Toasts.TriggerAction(toasts[len(toasts)-1].ID); !ok {
		t.Fatalf("expected TriggerAction to invoke MCP undo callback")
	}
	tr.mu.Lock()
	var ops []string
	for _, c := range tr.calls {
		ops = append(ops, c.Op)
	}
	tr.mu.Unlock()
	if !slices.Contains(ops, protocol.EndpointRuntimeMcpServerSave.Op()) {
		t.Fatalf("expected runtime.mcpServer.save on MCP undo, got %v", ops)
	}
}
