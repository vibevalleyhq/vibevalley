package desktop

import (
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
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
	sh.Navigate(string(shell.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Exercise all 6+1 board RPCs through Workbench actions and verify real Endpoint op strings.
	wb.Board.MoveIssueStatus(sh, "iss-1", protocol.IssueStatusInProgress)
	_ = wb.Board.CreateBoardIssue(sh, "New gateway retry policy", "Backoff details", "core-gateway", protocol.PriorityHigh)
	_ = wb.Board.UpdateBoardIssue(sh, "iss-1", "Updated title", "Updated desc", protocol.PriorityUrgent)
	_ = wb.Board.CommentOnBoardIssue(sh, "iss-1", "Looks good to ship")
	_ = wb.Board.RefineBoardIssue(sh, "iss-1", "Clarify acceptance criteria")
	_ = wb.Board.AttachIssueFile(sh, "iss-1", "evidence.md", "text/markdown", []byte("# Evidence"))
	_ = wb.Board.DeleteBoardIssue(sh, "iss-2")
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.EndpointIssueStatusUpdate,
		protocol.EndpointIssueCreate,
		protocol.EndpointIssueUpdate,
		protocol.EndpointIssueCommentCreate,
		protocol.EndpointIssueRefine,
		protocol.EndpointAttachmentCreate,
		protocol.EndpointIssueDelete,
	)
}

func TestFarmAllRPCsWired(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteFarm))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Click 小摊 ("Tend First Plot") -> triggers game.shop.list and opens stall overlay.
	if err := tester.Click("Tend First Plot"); err != nil {
		t.Fatalf("click Tend First Plot: %v", err)
	}
	tester.Frame()

	_ = wb.Farm.BuyShopItem(sh, "lantern-stone")
	_ = wb.Farm.ShareUpdateToChannel(sh, "general", "Harvest complete!")
	_ = wb.Farm.LoadRepoTemplates(sh, "core-gateway")
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.EndpointGameShopList,
		protocol.EndpointGameShopBuy,
		protocol.EndpointChannelMessageSend,
		protocol.EndpointRepoTemplateList,
	)
}

func TestSettingsAllRPCsWired(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteSettings))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	prov := wb.Settings.ProviderConfigs[0]
	_ = wb.Settings.UpdateProviderConfig(sh, prov, "sk-test-key")
	_ = wb.Settings.VerifyProviderConfig(sh, prov)
	_ = wb.Settings.ConnectorLogin(sh, "feishu", "app-1", "sec-1")
	_ = wb.Settings.ConnectorVerify(sh, "feishu", "123456")
	_ = wb.Settings.ConnectorSetChannel(sh, "feishu", "general")
	_ = wb.Settings.ConnectorLogout(sh, "feishu")
	_ = wb.Settings.RefreshGitHubStatus(sh)
	_ = wb.Settings.RefreshRemoteStatus(sh)
	_ = wb.Settings.EnableRemotePairing(sh, true)
	_ = wb.Settings.CreateRemotePairCode(sh)
	_ = wb.Settings.RevokeRemoteDevice(sh, "dev-mobile-1")
	_ = wb.Settings.DisableRemotePairing(sh)
	_ = wb.Settings.UninstallMcpHost(sh, protocol.McpHostIdClaude)
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.EndpointProviderUpdate,
		protocol.EndpointProviderVerify,
		protocol.EndpointConnectorLogin,
		protocol.EndpointConnectorVerify,
		protocol.EndpointConnectorChannelSet,
		protocol.EndpointConnectorLogout,
		protocol.EndpointGithubRefresh,
		protocol.EndpointRemoteStatus,
		protocol.EndpointRemoteEnable,
		protocol.EndpointRemoteDisable,
		protocol.EndpointRemotePairCreate,
		protocol.EndpointRemoteDeviceRevoke,
		protocol.EndpointRuntimeMcpUninstall,
	)
}

func TestChannelsAllRPCsWired(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	_ = wb.Channels.CreateChannel(sh, "release-ops", "Release coordination", "core-gateway")
	_ = wb.Channels.UpdateChannel(sh, "general", "general", "Updated topic")
	_ = wb.Channels.PreviewDeleteChannel(sh, "general")
	_ = wb.Channels.DeleteChannel(sh, "general")
	_ = wb.Channels.SetChannelArchived(sh, "general", true)
	_ = wb.Channels.OpenDirectChannel(sh, "orchestrator")
	_ = wb.Channels.MarkChannelRead(sh, "general", 5)
	_ = wb.Channels.MarkChannelUnread(sh, "general", 1)
	_ = wb.Channels.SetChannelNotify(sh, "general", protocol.NotifyMentions)
	wb.Channels.SendChannelMessage(sh, "general", "Hello live server", "")
	_ = wb.Channels.UpdateChannelMessage(sh, "msg-1", "Edited text")
	_ = wb.Channels.DeleteChannelMessage(sh, "msg-1")
	_ = wb.Channels.SearchChannelMessages(sh, "general", "gateway")
	_ = wb.Channels.LoadChannelPins(sh, "general")
	_ = wb.Channels.SetMessagePinned(sh, "msg-1", true)
	_ = wb.Channels.ToggleMessageReaction(sh, "msg-1", "👍", true)
	_ = wb.Channels.CreateMessageThread(sh, "msg-1")
	_ = wb.Channels.UploadChannelAttachment(sh, "spec.md", "text/markdown", []byte("# Spec"))
	_ = wb.Channels.CreateChannelIssue(sh, "Channel follow-up", "core-gateway")
	_ = wb.Channels.UpdateChannelCron(sh, "cron-1", false)
	_ = wb.Channels.DeleteChannelCron(sh, "cron-1")
	_ = wb.Channels.SaveMessageMemory(sh, "orchestrator", "Remember gateway timeout=150ms", "core-gateway")
	_ = wb.Channels.SpeakChannelMessage(sh, "msg-1", "Read this aloud")
	_ = wb.Channels.StopChannelSession(sh, "sess-1")
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.EndpointChannelCreate,
		protocol.EndpointChannelUpdate,
		protocol.EndpointChannelDelete,
		protocol.EndpointChannelPreviewDelete,
		protocol.EndpointChannelArchiveSet,
		protocol.EndpointChannelDirectCreate,
		protocol.EndpointChannelMarkRead,
		protocol.EndpointChannelMarkUnread,
		protocol.EndpointChannelNotifySet,
		protocol.EndpointChannelMessageSend,
		protocol.EndpointChannelMessageUpdate,
		protocol.EndpointChannelMessageDelete,
		protocol.EndpointChannelMessageSearch,
		protocol.EndpointChannelPinList,
		protocol.EndpointChannelPinSet,
		protocol.EndpointChannelReactionSet,
		protocol.EndpointChannelThreadCreate,
		protocol.EndpointAttachmentCreate,
		protocol.EndpointIssueCreate,
		protocol.EndpointCronUpdate,
		protocol.EndpointCronDelete,
		protocol.EndpointMemoryCreate,
		protocol.EndpointMediaSpeechCreate,
		protocol.EndpointSessionStop,
	)
}
