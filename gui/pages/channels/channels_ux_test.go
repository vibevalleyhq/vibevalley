package channels

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func leftmostPaintedOffset(img *image.RGBA, r myui.Rect) int {
	bg := img.RGBAAt(int(r.X)+1, int(r.Y)+int(r.H)/2)
	y0, y1 := max(0, int(r.Y)+2), min(img.Bounds().Max.Y, int(r.Y+r.H)-2)
	x0, x1 := max(0, int(r.X)+1), min(img.Bounds().Max.X, int(r.X+r.W)-1)
	for x := x0; x < x1; x++ {
		for y := y0; y < y1; y++ {
			c := img.RGBAAt(x, y)
			dr := int(c.R) - int(bg.R)
			dg := int(c.G) - int(bg.G)
			db := int(c.B) - int(bg.B)
			if dr*dr+dg*dg+db*db > 400 {
				return x - int(r.X)
			}
		}
	}
	return -1
}

func TestFloatingToolbarInlineEditAndSoftDeleteUndo(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	var sharedText string
	sh.Port.OpenShareCard = func(req state.ShareCardRequest) { sharedText = req.Text }

	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	msgID := protocol.MessageId("msg-1")
	pg.SetSelectedChannel("general")
	pg.SetActiveMessage(sh, msgID)
	tester.Frame()

	for _, wantPrimary := range []string{"msg-react-", "msg-thread-", "msg-share-", "msg-more-"} {
		if _, ok := tester.Find(wantPrimary + string(msgID)); !ok {
			t.Fatalf("expected primary toolbar icon %s%s", wantPrimary, msgID)
		}
	}
	for _, wantHidden := range []string{"msg-pin-", "msg-edit-", "msg-reply-", "msg-delete-"} {
		if _, ok := tester.Find(wantHidden + string(msgID)); ok {
			t.Fatalf("expected %s%s tucked inside More menu", wantHidden, msgID)
		}
	}

	// Share button fires OnOpenShareCard callback.
	if err := tester.Click("msg-share-" + string(msgID)); err != nil {
		t.Fatalf("click msg-share: %v", err)
	}
	if sharedText == "" {
		t.Fatalf("expected OnOpenShareCard called with message text")
	}

	// Quote reply + cancel.
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more: %v", err)
	}
	tester.Frame()
	replyRect, ok := tester.Find("msg-reply-" + string(msgID))
	if !ok {
		t.Fatalf("expected msg-reply-%s inside More menu", msgID)
	}
	chatRect, ok := tester.Find("msg-to-chat-" + string(msgID))
	if !ok {
		t.Fatalf("expected msg-to-chat-%s inside More menu", msgID)
	}
	delRect, ok := tester.Find("msg-delete-" + string(msgID))
	if !ok {
		t.Fatalf("expected msg-delete-%s inside More menu", msgID)
	}
	if replyRect.X != chatRect.X || replyRect.X != delRect.X || replyRect.W != chatRect.W {
		t.Fatalf("expected More menu rows aligned on same left edge/width, got reply=%v chat=%v del=%v", replyRect, chatRect, delRect)
	}
	img := tester.Image()
	replyOff := leftmostPaintedOffset(img, replyRect)
	chatOff := leftmostPaintedOffset(img, chatRect)
	delOff := leftmostPaintedOffset(img, delRect)
	if replyOff < 0 || chatOff < 0 || delOff < 0 {
		t.Fatalf("expected visible painted content in More menu rows, got offsets reply=%d chat=%d del=%d", replyOff, chatOff, delOff)
	}
	if absInt(replyOff-chatOff) > 4 || absInt(replyOff-delOff) > 4 {
		t.Fatalf("expected More menu rows left-aligned at same X offset, got reply=%d chat=%d del=%d", replyOff, chatOff, delOff)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if se := tester.StaticEffects(); len(se) > 0 {
		t.Fatalf("unexpected static effects: %v", se)
	}
	if err := tester.Click("msg-reply-" + string(msgID)); err != nil {
		t.Fatalf("click msg-reply: %v", err)
	}
	tester.Frame()
	if pg.ReplyingMessage() == nil {
		t.Fatalf("expected ReplyingMessage set")
	}
	if err := tester.Click("channel-cancel-reply"); err != nil {
		t.Fatalf("click channel-cancel-reply: %v", err)
	}
	tester.Frame()
	if pg.ReplyingMessage() != nil {
		t.Fatalf("expected ReplyingMessage cleared")
	}

	// Soft-delete with 5s Undo Toast.
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more for delete: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-delete-" + string(msgID)); err != nil {
		t.Fatalf("click msg-delete: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("channel-msg-row-" + string(msgID)); ok {
		t.Fatalf("expected message immediately hidden on soft-delete")
	}
	if slices.Contains(stub.CallOps(), protocol.OpChannelMessageDelete.Op()) {
		t.Fatalf("expected delete RPC delayed during 5s undo window")
	}
	items := sh.Toasts.Items()
	if len(items) == 0 || items[len(items)-1].OnAction == nil {
		t.Fatalf("expected Undo toast pushed on message soft-delete")
	}
	sh.Toasts.TriggerAction(items[len(items)-1].ID)
	tester.Frame()
	if _, ok := tester.Find("channel-msg-row-" + string(msgID)); !ok {
		t.Fatalf("expected message restored after clicking Undo")
	}
	tester.Advance(6 * time.Second)
	tester.Frame()
	if slices.Contains(stub.CallOps(), protocol.OpChannelMessageDelete.Op()) {
		t.Fatalf("expected cancelled soft-delete never to dispatch channel.message.delete")
	}

	// Delete again without Undo -> commits after 5s.
	pg.SetActiveMessage(sh, msgID)
	tester.Frame()
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more final: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-delete-" + string(msgID)); err != nil {
		t.Fatalf("click msg-delete final: %v", err)
	}
	tester.Frame()
	tester.Advance(5*time.Second + 100*time.Millisecond)
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpChannelMessageDelete.ID())
}

func TestOptimisticReactionPinEditRollbackAndTimelineMemoization(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	pg.SetSelectedChannel("general")

	// Memoization check: 4 calls at same Collab.Seq sort once.
	pg.ResetTimelineCache()
	for range 4 {
		_ = pg.SnapshotTimeline(sh)
	}
	if got := pg.TimelineSortCount(); got != 1 {
		t.Fatalf("expected 4 SnapshotTimeline calls to sort once, got %d", got)
	}

	msgID := protocol.MessageId("msg-1")
	if err := pg.ToggleMessageReaction(sh, msgID, "🎉", true); err != nil {
		t.Fatalf("ToggleMessageReaction: %v", err)
	}
	if err := pg.SetMessagePinned(sh, msgID, true); err != nil {
		t.Fatalf("SetMessagePinned: %v", err)
	}
	if err := pg.UpdateChannelMessage(sh, msgID, "Optimistic body v2"); err != nil {
		t.Fatalf("UpdateChannelMessage: %v", err)
	}
	tl := pg.SnapshotTimeline(sh)
	var found *protocol.ChatMessage
	for i := range tl.ChanMsgs {
		if tl.ChanMsgs[i].Id == msgID {
			found = &tl.ChanMsgs[i]
			break
		}
	}
	if found == nil || found.Text != "Optimistic body v2" || found.Pinned == nil || found.Edited == nil {
		t.Fatalf("expected optimistic overlay applied, got %+v", found)
	}

	stub.mu.Lock()
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpChannelReactionSet.Op() || op == protocol.OpChannelMessageUpdate.Op() {
			return bridge.CallReply{}, errors.New("rpc rejected")
		}
		return bridge.CallReply{}, nil
	}
	stub.mu.Unlock()
	if err := pg.ToggleMessageReaction(sh, msgID, "🚀", true); err == nil {
		t.Fatalf("expected reaction RPC error")
	}
	if err := pg.UpdateChannelMessage(sh, msgID, "Should rollback"); err == nil {
		t.Fatalf("expected edit RPC error")
	}
	tl2 := pg.SnapshotTimeline(sh)
	for _, m := range tl2.ChanMsgs {
		if m.Id == msgID {
			if m.Text != "Optimistic body v2" || !ChannelReactionNextOn(m.Reactions, "🚀", "user") {
				t.Fatalf("expected rollback on RPC failure, got text=%q reactions=%+v", m.Text, m.Reactions)
			}
		}
	}
}

func TestLoadEarlierPreservesScrollAnchorAndHistoryPagination(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	const totalMsgs = 70
	lastNum := int64(totalMsgs)
	serverMsgs := make([]protocol.ChatMessage, 0, totalMsgs)
	for i := 1; i <= totalMsgs; i++ {
		serverMsgs = append(serverMsgs, protocol.ChatMessage{
			Id:      protocol.MessageId(fmt.Sprintf("anc-msg-%d", i)),
			Channel: "general",
			Number:  int64(i),
			Actor:   protocol.Actor{Kind: protocol.ActorKindUser, ID: "user"},
			Kind:    protocol.MessageKindChat,
			Name:    "沈括",
			Text:    fmt.Sprintf("Anchored line %02d with enough text to occupy height", i),
			At:      1_700_000_000_000 + int64(i)*1000,
		})
	}
	stub.mu.Lock()
	stub.bundle.Collab.Chat.UserMentions = nil
	stub.bundle.Collab.Chat.Channels[0].LastNumber = &lastNum
	stub.bundle.Collab.Seq++
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpChannelMessageList.Op() {
			var req protocol.ChannelMessageListInput
			_ = json.Unmarshal(payload, &req)
			if req.Before != nil && *req.Before <= 31 {
				raw, _ := json.Marshal(serverMsgs[:30])
				return bridge.CallReply{Payload: raw}, nil
			}
			raw, _ := json.Marshal(serverMsgs[30:])
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 720)
	defer tester.Close()
	tester.Frame()

	assertOpsContain(t, stub.CallOps(), protocol.OpChannelMessageList.ID())
	if _, ok := tester.Find("channel-msg-row-anc-msg-70"); !ok {
		t.Fatalf("expected latest hydrated message anc-msg-70 mounted")
	}
	if _, ok := tester.Find("channel-msg-row-anc-msg-1"); ok {
		t.Fatalf("expected oldest anc-msg-1 hidden before scrolling to top")
	}

	oldMaxY := pg.ScrollState().MaxY()
	pg.ScrollState().ScrollTo(0, 0)
	tester.Frame()
	tester.Frame()
	tester.Frame()

	if _, ok := tester.Find("channel-msg-row-anc-msg-31"); !ok {
		t.Fatalf("expected earlier message anc-msg-31 to auto-expand when scrolling to top without clicking a button")
	}

	if pg.ScrollState().MaxY() <= oldMaxY {
		t.Fatalf("expected MaxY to grow after load-earlier")
	}
	if pg.ScrollState().Y() <= 0 {
		t.Fatalf("expected scroll Y compensated (>0), got %v", pg.ScrollState().Y())
	}
}

func TestCronSoftDeleteUndoAutoCommitAndErrorPreservesList(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{Ops: protocol.OpsSlice{Crons: []protocol.CronView{{Id: "cron-undo-1", Name: "Morning Digest", Channel: "general", Enabled: true}}}})
	pg.SetTab("crons")

	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("cron-delete-cron-undo-1"); err != nil {
		t.Fatalf("click cron-delete-cron-undo-1: %v", err)
	}
	tester.Frame()
	if _, visible := tester.Find("cron-delete-cron-undo-1"); visible {
		t.Fatalf("expected cron removed immediately from active list")
	}
	if slices.Contains(stub.CallOps(), protocol.OpCronDelete.Op()) {
		t.Fatalf("expected cron.delete delayed during 5s undo window")
	}

	if err := tester.Click("cron-delete-undo-cron-undo-1"); err != nil {
		t.Fatalf("click cron-delete-undo: %v", err)
	}
	tester.Frame()
	if _, visible := tester.Find("cron-toggle-cron-undo-1"); !visible || !tester.HasText("Morning Digest") {
		t.Fatal("undo did not restore the server task")
	}

	// Delete failure preserves cron and sets error notice.
	stub.mu.Lock()
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpCronDelete.Op() {
			return bridge.CallReply{}, errors.New("cron locked")
		}
		return bridge.CallReply{}, nil
	}
	stub.mu.Unlock()

	if err := tester.Click("cron-delete-cron-undo-1"); err != nil {
		t.Fatalf("click cron-delete second time: %v", err)
	}
	tester.Frame()
	if err := tester.Click("cron-delete-confirm-cron-undo-1"); err != nil {
		t.Fatalf("click cron-delete-confirm: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("cron-delete-cron-undo-1"); !ok {
		t.Fatal("task missing after delete error")
	}
	if _, isErr := pg.StatusNotice(); !isErr {
		t.Fatalf("expected error status notice on cron delete error")
	}
	if _, ok := tester.Find("channel-cron-error"); !ok {
		t.Fatalf("expected channel-cron-error banner rendered")
	}
}

func TestSkeletonEmptyStatesPromoteToProjectsAndBacklogBanner(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)

	// Loading skeleton & panel empty states.
	stub.mu.Lock()
	stub.bundle.Collab.Chat.UserMentions = nil
	stub.bundle.Collab.Chat.Channels[0].Last = nil
	stub.bundle.Collab.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	pg.SetChannelMessagesLoading("general", true, false)

	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()
	if _, ok := tester.Find("channel-loading"); !ok {
		t.Fatalf("expected channel-loading skeleton")
	}

	pg.OpenChannelPanel(sh, ChannelPanelPins, nil)
	tester.Frame()
	if !pg.RightPanelOpenSig().Peek() {
		t.Fatalf("expected RightPanelOpenSig=true")
	}
	if _, ok := tester.Find("channel-pins-empty"); !ok {
		t.Fatalf("expected channel-pins-empty")
	}
	if err := tester.Click("channel-pins-back-btn"); err != nil {
		t.Fatalf("click channel-pins-back-btn: %v", err)
	}
	tester.Frame()
	if pg.RightPanelOpenSig().Peek() {
		t.Fatalf("expected RightPanelOpenSig=false after close")
	}

	// Continue in Projects carries thread context + repo via URL query params.
	pg.SetThreadReplies("m-ctx", []LocalChatMessage{{Author: "林徽", Body: "需要加 429 退避单测"}})
	pg.continueChannelMessageInProjects(sh, MessageView{
		ID: "m-ctx", ChannelID: "general", Author: "沈括", Repo: "vibevalley", Text: "请修复重试策略",
	})
	gotRepo := sh.Store.Router.Query("repo")
	gotPrompt := sh.Store.Router.Query("draft")
	if sh.CurrentRoute() != state.RouteProjects || gotRepo != "vibevalley" || !strings.Contains(gotPrompt, "需要加 429 退避单测") {
		t.Fatalf("unexpected project handoff: route=%s repo=%q prompt=%q", sh.CurrentRoute(), gotRepo, gotPrompt)
	}

	// Connector backlog banner > 100 pending: Clear & Auto-Clean.
	stub.mu.Lock()
	stub.bundle.Collab.Connectors = []protocol.ConnectorStatus{
		{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStatePaused, Pending: 2244},
	}
	stub.bundle.Collab.Seq++
	stub.mu.Unlock()
	_ = sh.Bridge.AttachEmbedded(stub)
	sh.Navigate(string(state.RouteChannels))
	sh.Bump()
	tester.Frame()

	if _, ok := tester.Find("channel-connector-backlog-banner"); !ok {
		t.Fatalf("expected channel-connector-backlog-banner when Pending=2244")
	}
	if err := tester.Click("channel-backlog-clear-btn"); err != nil {
		t.Fatalf("click channel-backlog-clear-btn: %v", err)
	}
	tester.Frame()
	if err := tester.Click("确认清理"); err != nil {
		t.Fatalf("confirm clear: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpConnectorOutboxClear.ID())
	if _, ok := tester.Find("channel-connector-backlog-banner"); ok {
		t.Fatalf("expected backlog banner hidden after clearing")
	}

	stub.mu.Lock()
	stub.bundle.Collab.Connectors[0].Pending = 3100
	stub.bundle.Collab.Seq++
	stub.mu.Unlock()
	_ = sh.Bridge.AttachEmbedded(stub)
	sh.Bump()
	tester.Frame()
	if err := tester.Click("channel-backlog-autoclean-btn"); err != nil {
		t.Fatalf("click channel-backlog-autoclean-btn: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpSettingUpdate.ID())
	if _, ok := tester.Find("channel-connector-backlog-banner"); ok {
		t.Fatalf("expected backlog banner dismissed after enabling auto-clean")
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
