package views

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
	wb.MoveIssueStatus(sh, "iss-1", protocol.IssueStatusInProgress)
	_ = wb.CreateBoardIssue(sh, "New gateway retry policy", "Backoff details", "core-gateway", protocol.PriorityHigh)
	_ = wb.UpdateBoardIssue(sh, "iss-1", "Updated title", "Updated desc", protocol.PriorityUrgent)
	_ = wb.CommentOnBoardIssue(sh, "iss-1", "Looks good to ship")
	_ = wb.RefineBoardIssue(sh, "iss-1", "Clarify acceptance criteria")
	_ = wb.AttachIssueFile(sh, "iss-1", "evidence.md", "text/markdown", []byte("# Evidence"))
	_ = wb.DeleteBoardIssue(sh, "iss-2")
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

	_ = wb.CreateChannel(sh, "release-ops", "Release coordination", "core-gateway")
	_ = wb.UpdateChannel(sh, "general", "general", "Updated topic")
	_ = wb.PreviewDeleteChannel(sh, "general")
	_ = wb.DeleteChannel(sh, "general")
	_ = wb.SetChannelArchived(sh, "general", true)
	_ = wb.OpenDirectChannel(sh, "orchestrator")
	_ = wb.MarkChannelRead(sh, "general", 5)
	_ = wb.MarkChannelUnread(sh, "general", 1)
	_ = wb.SetChannelNotify(sh, "general", protocol.NotifyMentions)
	wb.SendChannelMessage(sh, "general", "Hello live server", "")
	_ = wb.UpdateChannelMessage(sh, "msg-1", "Edited text")
	_ = wb.DeleteChannelMessage(sh, "msg-1")
	_ = wb.SearchChannelMessages(sh, "general", "gateway")
	_ = wb.LoadChannelPins(sh, "general")
	_ = wb.SetMessagePinned(sh, "msg-1", true)
	_ = wb.ToggleMessageReaction(sh, "msg-1", "👍", true)
	_ = wb.CreateMessageThread(sh, "msg-1")
	_ = wb.UploadChannelAttachment(sh, "spec.md", "text/markdown", []byte("# Spec"))
	_ = wb.CreateChannelIssue(sh, "Channel follow-up", "core-gateway")
	_ = wb.UpdateChannelCron(sh, "cron-1", false)
	_ = wb.DeleteChannelCron(sh, "cron-1")
	_ = wb.SaveMessageMemory(sh, "orchestrator", "Remember gateway timeout=150ms", "core-gateway")
	_ = wb.SpeakChannelMessage(sh, "msg-1", "Read this aloud")
	_ = wb.StopChannelSession(sh, "sess-1")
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
