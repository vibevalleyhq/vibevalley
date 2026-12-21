package settings

import (
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func newTestSettingsHarness(t *testing.T) (*Page, *state.App, *connectorRecordingTransport) {
	t.Helper()
	tr := &connectorRecordingTransport{}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := state.NewApp(b, false)
	pg := New()
	sh.RouteView = func(*myui.Route) { pg.Render(sh) }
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

	srcConfig := protocol.KeySourceConfig
	srcSettings := protocol.KeySourceSettings
	if lbl, _ := pmVerifyTag(true, protocol.Provider{Id: "deepseek", Key: protocol.KeyStatus{Source: &srcConfig}}); lbl != "环境变量" {
		t.Fatalf("expected env var tag for config source, got %q", lbl)
	}
	if lbl, _ := pmVerifyTag(true, protocol.Provider{Id: "openai", Key: protocol.KeyStatus{Source: &srcSettings}}); lbl != "待验证" {
		t.Fatalf("expected unverified tag for saved unverified key, got %q", lbl)
	}
	if lbl, _ := pmVerifyTag(true, protocol.Provider{Id: "xai"}); lbl != "未配置" {
		t.Fatalf("expected unconfigured tag for empty key, got %q", lbl)
	}

	if pg.HasConfiguredAIProvider(sh) {
		t.Fatalf("expected HasConfiguredAIProvider=false when no verified chat provider loaded")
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
	if sh.CurrentRoute() != state.RouteRuntimes {
		t.Fatalf("expected route /runtimes after clicking onboarding-go-runtimes, got %s", sh.CurrentRoute())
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
	sh.BumpSlice(protocol.SliceMaskCollab)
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
	sh.Port.UpdateSnapshot = func() state.UpdateInfo {
		return state.UpdateInfo{
			Phase:          state.UpdateIdle,
			CurrentVersion: "0.0.1-alpha.33",
			BundlePath:     "/Applications/VibeValley-Alpha.app",
			FeedURL:        "file:///tmp/release.json",
		}
	}
	sh.Navigate("/settings")

	tester := myui.NewTester(sh.View, 1280, 900)
	defer tester.Close()
	tester.Frame()

	pg.ux.settingsSearch.Set("未投递清理")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("settings-search-result-outbox"); err != nil {
		t.Fatalf("click settings-search-result-outbox: %v", err)
	}
	tester.Frame()
	if pg.ActiveTab(sh) != "connectors" {
		t.Fatalf("expected ActiveTab=connectors after selecting outbox result, got %q", pg.ActiveTab(sh))
	}
	if _, ok := tester.Find("settings-search-highlight-outbox"); !ok {
		t.Fatalf("expected settings-search-highlight-outbox banner")
	}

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

	mcpTr := newMcpSettingsTestTransport(t)
	cmd := "npx"
	mcpTr.servers[protocol.McpHostIdClaude] = []protocol.McpServerEntry{{
		Host:      protocol.McpHostIdClaude,
		Name:      "context7",
		Transport: protocol.McpServerTransportKindStdio,
		Command:   &cmd,
		Args:      []string{"-y", "@upstash/context7-mcp"},
		Enabled:   true,
	}}
	if err := sh.Bridge.AttachEmbedded(mcpTr); err != nil {
		t.Fatalf("AttachEmbedded mcpTr: %v", err)
	}
	sh.Navigate("/settings/mcp")
	waitForSettingsAsync(t, tester, func() bool {
		_, ok := tester.Find("settings-mcp-server-remove-context7")
		return ok
	})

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
	mcpTr.mu.Lock()
	var ops []string
	for _, c := range mcpTr.calls {
		ops = append(ops, c.Op)
	}
	mcpTr.mu.Unlock()
	if !slices.Contains(ops, protocol.OpRuntimeMcpServerSave.Op()) {
		t.Fatalf("expected runtime.mcpServer.save on MCP undo, got %v", ops)
	}
	_ = tr
}
