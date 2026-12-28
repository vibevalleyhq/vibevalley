package desktop

import (
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func assertOpsContain(t *testing.T, got []string, want ...protocol.EndpointId) {
	t.Helper()
	for _, ep := range want {
		op := ep.Op()
		if !slices.Contains(got, op) {
			t.Fatalf("expected RPC op %q in %v", op, got)
		}
	}
}

func TestBoardAllRPCsWired(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Exercise all 6+1 board RPCs through Workbench actions and verify real Endpoint op strings.
	wb.Board.MoveIssueStatus(sh.App, "iss-1", protocol.IssueStatusInProgress)
	_ = wb.Board.CreateBoardIssue(sh.App, "New gateway retry policy", "Backoff details", "core-gateway", protocol.PriorityHigh)
	_ = wb.Board.UpdateBoardIssue(sh.App, protocol.IssueUpdateInput{Id: "iss-1", Title: new("Updated title")})
	_ = wb.Board.CommentOnBoardIssue(sh.App, "iss-1", "Looks good to ship")
	_ = wb.Board.AppendIssueContext(sh.App, sh.Bridge.Board().Issues[0], "Clarify acceptance criteria")
	_ = wb.Board.AttachIssueFile(sh.App, "iss-1", "evidence.md", "text/markdown", []byte("# Evidence"))
	_ = wb.Board.DeleteBoardIssue(sh.App, "iss-2")
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.OpIssueStatusUpdate.ID(),
		protocol.OpIssueCreate.ID(),
		protocol.OpIssueUpdate.ID(),
		protocol.OpIssueCommentCreate.ID(),
		protocol.OpAttachmentCreate.ID(),
		protocol.OpIssueDelete.ID(),
	)
}

func TestFarmAllRPCsWired(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteFarm))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Click 小摊 ("Farm shop") -> triggers game.shop.list and opens stall overlay.
	if err := tester.Click(locales.FarmShop()); err != nil {
		t.Fatalf("click Farm shop: %v", err)
	}
	tester.Frame()

	for _, op := range stub.CallOps() {
		if op != protocol.OpGameShopList.Op() {
			t.Fatalf("shop also triggered %s", op)
		}
	}
	_ = wb.Farm.BuyShopItem(sh.App, "lantern-stone")
	wb.Farm.ShareUpdateToChannel(sh.App, protocol.SayRequest{Id: "general", Text: "Harvest complete!", SendKey: new("farm-report")}, func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	})
	_ = wb.Farm.LoadRepoTemplates(sh.App, "core-gateway")
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.OpGameShopList.ID(),
		protocol.OpGameShopBuy.ID(),
		protocol.OpChannelMessageSend.ID(),
		protocol.OpRepoTemplateList.ID(),
	)
}

func TestSettingsAllRPCsWired(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteSettings))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	wb.Settings.SaveProviders(sh.App)
	wb.Settings.VerifyProvider(sh.App, "deepseek")
	_ = wb.Settings.ConnectorLogin(sh.App, string(protocol.ConnectorIDWeixin), "app-1", "sec-1")
	_ = wb.Settings.ConnectorVerify(sh.App, string(protocol.ConnectorIDWeixin), "123456")
	_ = wb.Settings.ConnectorSetChannel(sh.App, string(protocol.ConnectorIDWeixin), "general")
	_ = wb.Settings.ConnectorLogout(sh.App, string(protocol.ConnectorIDWeixin))
	wb.Settings.RefreshGitHubStatus(sh.App)
	wb.Settings.RefreshRemoteStatus(sh.App)
	wb.Settings.EnableRemotePairing(sh.App, true)
	wb.Settings.CreateRemotePairCode(sh.App)
	wb.Settings.RevokeRemoteDevice(sh.App, "dev-mobile-1")
	wb.Settings.DisableRemotePairing(sh.App)
	_ = wb.Settings.UninstallMcpHost(sh.App, protocol.McpHostIdClaude)
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.OpProviderUpdate.ID(),
		protocol.OpProviderVerify.ID(),
		protocol.OpConnectorLogin.ID(),
		protocol.OpConnectorVerify.ID(),
		protocol.OpConnectorChannelSet.ID(),
		protocol.OpConnectorLogout.ID(),
		protocol.OpGithubRefresh.ID(),
		protocol.OpRemoteStatus.ID(),
		protocol.OpRemoteEnable.ID(),
		protocol.OpRemoteDisable.ID(),
		protocol.OpRemotePairCreate.ID(),
		protocol.OpRemoteDeviceRevoke.ID(),
		protocol.OpRuntimeMcpUninstall.ID(),
	)
}

func TestChannelsAllRPCsWired(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	_ = wb.Channels.CreateChannel(sh.App, "release-ops", "Release coordination", "core-gateway")
	_ = wb.Channels.UpdateChannel(sh.App, "general", "general", "Updated topic")
	_ = wb.Channels.PreviewDeleteChannel(sh.App, "general")
	_ = wb.Channels.DeleteChannel(sh.App, "general")
	_ = wb.Channels.SetChannelArchived(sh.App, "general", true)
	wb.Channels.OpenDirectChannel(sh.App, "orchestrator")
	_ = wb.Channels.MarkChannelRead(sh.App, "general", 5)
	_ = wb.Channels.MarkChannelUnread(sh.App, "general", 1)
	_ = wb.Channels.SetChannelNotify(sh.App, "general", protocol.NotifyMentions)
	wb.Channels.SendChannelMessage(sh.App, "general", "Hello live server", "")
	_ = wb.Channels.UpdateChannelMessage(sh.App, "msg-1", "Edited text")
	_ = wb.Channels.DeleteChannelMessage(sh.App, "msg-1")
	_ = wb.Channels.SearchChannelMessages(sh.App, "general", "gateway")
	_ = wb.Channels.LoadChannelPins(sh.App, "general")
	_ = wb.Channels.SetMessagePinned(sh.App, "msg-1", true)
	_ = wb.Channels.ToggleMessageReaction(sh.App, "msg-1", "👍", true)
	_ = wb.Channels.CreateMessageThread(sh.App, "msg-1")
	_ = wb.Channels.UploadChannelAttachment(sh.App, "spec.md", "text/markdown", []byte("# Spec"))
	_ = wb.Channels.CreateChannelIssue(sh.App, "Channel follow-up", "core-gateway")
	_ = wb.Channels.UpdateChannelCron(sh.App, "cron-1", false)
	_ = wb.Channels.DeleteChannelCron(sh.App, "cron-1")
	_ = wb.Channels.SaveMessageMemory(sh.App, "coder", "Remember gateway timeout=150ms", "core-gateway")
	_ = wb.Channels.SpeakChannelMessage(sh.App, "msg-1", "Read this aloud")
	_ = wb.Channels.StopChannelSession(sh.App, "sess-1")
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.OpChannelCreate.ID(),
		protocol.OpChannelUpdate.ID(),
		protocol.OpChannelDelete.ID(),
		protocol.OpChannelPreviewDelete.ID(),
		protocol.OpChannelArchiveSet.ID(),
		protocol.OpChannelDirectCreate.ID(),
		protocol.OpChannelMarkRead.ID(),
		protocol.OpChannelMarkUnread.ID(),
		protocol.OpChannelNotifySet.ID(),
		protocol.OpChannelMessageSend.ID(),
		protocol.OpChannelMessageUpdate.ID(),
		protocol.OpChannelMessageDelete.ID(),
		protocol.OpChannelMessageSearch.ID(),
		protocol.OpChannelPinList.ID(),
		protocol.OpChannelPinSet.ID(),
		protocol.OpChannelReactionSet.ID(),
		protocol.OpChannelThreadCreate.ID(),
		protocol.OpAttachmentCreate.ID(),
		protocol.OpIssueCreate.ID(),
		protocol.OpCronUpdate.ID(),
		protocol.OpCronDelete.ID(),
		protocol.OpMemoryCreate.ID(),
		protocol.OpMediaSpeechCreate.ID(),
		protocol.OpSessionStop.ID(),
	)
}

func TestFarmLinksRealIssueAndReturns(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.mu.Lock()
	issue := protocol.NewIssue("real-2", 2, "Check progress", 1)
	issue.Stage = protocol.IssueStage{State: protocol.IssueStageKindWorking}
	stub.bundle.Board.Issues = []protocol.Issue{issue}
	stub.bundle.Board.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatal(err)
	}
	sh.Navigate(string(state.RouteFarm))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()
	if err := tester.Click("#2 Check progress"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if sh.CurrentRoute() != state.RouteBoard || wb.Board.SelectedIssue() != issue.Id {
		t.Fatalf("wrong issue %s %s", sh.CurrentRoute(), wb.Board.SelectedIssue())
	}
	if !sh.ReturnToSource() || sh.CurrentRoute() != state.RouteFarm {
		t.Fatal("farm return missing")
	}
}
