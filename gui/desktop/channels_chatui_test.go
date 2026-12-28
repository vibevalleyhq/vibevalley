package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	pageschannels "vibevalley.dev/vibevalley/gui/pages/channels"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestChannelChatUIParseTypedTriggerAtAndHash(t *testing.T) {
	m, ok := pageschannels.ParseTypedChannelTrigger("hello @orc", len("hello @orc"))
	if !ok || m.Trigger != '@' || m.Start != 6 || m.Query != "orc" {
		t.Fatalf("expected @orc trigger, got %+v ok=%v", m, ok)
	}
	h, ok := pageschannels.ParseTypedChannelTrigger("see #12", len("see #12"))
	if !ok || h.Trigger != '#' || h.Start != 4 || h.Query != "12" {
		t.Fatalf("expected #12 trigger, got %+v ok=%v", h, ok)
	}
	if _, ok := pageschannels.ParseTypedChannelTrigger("email@example.com", len("email@example.com")); ok {
		t.Fatalf("expected embedded email @ not to trigger mention autocomplete")
	}
	if _, ok := pageschannels.ParseTypedChannelTrigger("done @orc ", len("done @orc ")); ok {
		t.Fatalf("expected trailing space to close mention trigger")
	}
}

func TestChannelChatUIInsertTokenAndSpellOutMentions(t *testing.T) {
	next, caret := pageschannels.InsertChannelToken("check @sh", len("check @sh"), 6, "@沈括")
	if next != "check @沈括 " || caret != len("check @沈括 ") {
		t.Fatalf("unexpected insert result: %q caret=%d", next, caret)
	}
	wire := pageschannels.SpellOutChannelMentions(next, []pageschannels.PickedChannelName{{Shown: "@沈括", Token: "@agent:ext-arch"}})
	if wire != "check @agent:ext-arch " {
		t.Fatalf("expected canonical mention spell-out, got %q", wire)
	}
}

func TestChannelChatUIFilterNameablesCapsAtSixAndMatchesSubstrings(t *testing.T) {
	all := []pageschannels.ChannelNameable{
		{Token: "@orchestrator", Name: "全能主助手"},
		{Token: "@w1", Name: "沈括"},
		{Token: "@w2", Name: "林徽"},
		{Token: "@w3", Name: "祖冲之"},
		{Token: "@w4", Name: "苏晴"},
		{Token: "@w5", Name: "顾言"},
		{Token: "@w6", Name: "周密"},
	}
	gotAll := pageschannels.FilterChannelNameables(all, "")
	if len(gotAll) != 6 {
		t.Fatalf("expected cap at 6 rows, got %d", len(gotAll))
	}
	gotLin := pageschannels.FilterChannelNameables(all, "林徽")
	if len(gotLin) != 1 || gotLin[0].Token != "@w2" {
		t.Fatalf("expected single match @w2, got %+v", gotLin)
	}
}

func TestChannelChatUIEmojiPickerReactionNextOnAndSearch(t *testing.T) {
	rx := []protocol.Reaction{{Emoji: "👍", By: []string{"user"}}}
	if pageschannels.ChannelReactionNextOn(rx, "👍", "user") {
		t.Fatalf("expected existing user reaction to toggle OFF")
	}
	if !pageschannels.ChannelReactionNextOn(rx, "🎉", "user") {
		t.Fatalf("expected new emoji reaction to toggle ON")
	}
	if len(pageschannels.FilterChannelEmojis("")) != len(pageschannels.QuickReactions) {
		t.Fatalf("expected quick reactions on empty query")
	}
	if got := pageschannels.FilterChannelEmojis("work"); len(got) < 8 {
		t.Fatalf("expected work emoji group hits, got %v", got)
	}
}

func TestChannelChatUIEmojiPickerPopoverUIAndRPC(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Open EmojiPicker for message msg-1 and pick first emoji -> dispatches channel.reaction.set.
	wb.Channels.OpenEmojiPicker(sh.App, "msg-1")
	tester.Frame()
	if err := tester.Click("emoji-pick-0"); err != nil {
		t.Fatalf("click emoji-pick-0: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpChannelReactionSet.ID())

	// Open composer EmojiPicker -> appends glyph into ChannelDraft.
	wb.Channels.ChannelDraft.Set("Shipped ")
	wb.Channels.OpenEmojiPicker(sh.App, "")
	tester.Frame()
	if err := tester.Click("emoji-pick-0"); err != nil {
		t.Fatalf("click composer emoji-pick-0: %v", err)
	}
	tester.Frame()
	if !strings.Contains(wb.Channels.ChannelDraft.Get(), pageschannels.QuickReactions[0]) {
		t.Fatalf("expected draft to contain %s, got %q", pageschannels.QuickReactions[0], wb.Channels.ChannelDraft.Get())
	}
}

func TestChannelChatUIQuickSwitcherFuzzyJumpAndDirectCreate(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	wb.OpenQuickSwitcher(sh, true)
	tester.Frame()

	targets := pageschannels.FilterQuickSwitchTargets(sh.Bridge.Collab().Chat.Channels, sh.Bridge.Sessions().Sessions, "gen")
	if len(targets) == 0 || targets[0].ID != "general" {
		t.Fatalf("expected general match, got %+v", targets)
	}
	if err := tester.Click("switcher-item-channel-general"); err != nil {
		t.Fatalf("click switcher-item-channel-general: %v", err)
	}
	tester.Frame()
	if wb.Channels.QuickSwitcherOpen() {
		t.Fatalf("expected QuickSwitcher closed after selection")
	}

	// Open again and verify teammate profile click dispatches channel.direct.create.
	allTargets := pageschannels.FilterQuickSwitchTargets(nil, sh.Bridge.Sessions().Sessions, "")
	if len(allTargets) > 0 && allTargets[0].Kind == "profile" {
		wb.OpenQuickSwitcher(sh, true)
		tester.Frame()
		if err := tester.Click("switcher-item-profile-" + allTargets[0].ID); err != nil {
			t.Fatalf("click switcher profile: %v", err)
		}
		tester.Frame()
		assertOpsContain(t, stub.CallOps(), protocol.OpChannelDirectCreate.ID())
	}
}

func TestChannelChatUIRightPanelsThreadPinsSearchAndInfo(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// 1. Thread panel -> send reply dispatches channel.thread.create + channel.message.send.
	root := protocol.ChatMessage{Id: "msg-root", Name: "沈括", Text: "请核对 429 退避策略"}
	wb.Channels.OpenChannelPanel(sh.App, pageschannels.ChannelPanelThread, &root)
	tester.Frame()
	wb.Channels.ThreadReplyDraft().Set("已确认 150ms 阈值")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("channel-thread-reply-send"); err != nil {
		t.Fatalf("click channel-thread-reply-send: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpChannelThreadCreate.ID(), protocol.OpChannelMessageSend.ID())

	// 2. Pins panel -> refresh dispatches channel.pin.list.
	wb.Channels.OpenChannelPanel(sh.App, pageschannels.ChannelPanelPins, nil)
	tester.Frame()
	if err := tester.Click("channel-pins-refresh"); err != nil {
		t.Fatalf("click channel-pins-refresh: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpChannelPinList.ID())

	// 3. Search panel -> search dispatches channel.message.search.
	wb.Channels.OpenChannelPanel(sh.App, pageschannels.ChannelPanelSearch, nil)
	tester.Frame()
	wb.Channels.SearchQuery().Set("gateway")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("channel-search-panel-submit"); err != nil {
		t.Fatalf("click channel-search-panel-submit: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpChannelMessageSearch.ID())

	// 4. Info/Settings panel -> save, notify, archive, previewDelete.
	wb.Channels.OpenChannelPanel(sh.App, pageschannels.ChannelPanelInfo, nil)
	tester.Frame()
	if err := tester.Click("channel-panel-save"); err != nil {
		t.Fatalf("click channel-panel-save: %v", err)
	}
	if err := tester.Click("panel-notify-mentions"); err != nil {
		t.Fatalf("click panel-notify-mentions: %v", err)
	}
	if err := tester.Click("panel-archive-toggle"); err != nil {
		t.Fatalf("click panel-archive-toggle: %v", err)
	}
	if err := tester.Click("panel-delete-preview"); err != nil {
		t.Fatalf("click panel-delete-preview: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(),
		protocol.OpChannelUpdate.ID(),
		protocol.OpChannelNotifySet.ID(),
		protocol.OpChannelArchiveSet.ID(),
		protocol.OpChannelPreviewDelete.ID(),
	)

	// Close drawer cleanly.
	if err := tester.Click("channel-panel-close"); err != nil {
		t.Fatalf("click channel-panel-close: %v", err)
	}
	tester.Frame()
	if wb.Channels.RightPanel() != pageschannels.ChannelPanelNone {
		t.Fatalf("expected right panel closed, got %q", wb.Channels.RightPanel())
	}
}

func TestChannelChatUIComposerAutocompleteMentionAndHashRef(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpAgentList.Op() {
			return setupReply(t, []protocol.Agent{
				{Id: "coder", Code: "coder", Name: "Coder Bot", Enabled: true, Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, PersonaMode: protocol.PersonaModeAppend, Runtime: "claude"},
			})
		}
		return bridge.CallReply{}, nil
	}
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Type @ -> autocomplete menu renders and inserts picked mention.
	wb.Channels.ChannelDraft.Set("请 @")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("composer-ac-0"); err != nil {
		t.Fatalf("click composer-ac-0 for @: %v", err)
	}
	tester.Frame()
	if !strings.Contains(wb.Channels.ChannelDraft.Get(), "@coder") {
		t.Fatalf("expected @coder inserted, got %q", wb.Channels.ChannelDraft.Get())
	}

	// Type # -> issue ref autocomplete menu renders and inserts #N.
	wb.Channels.ChannelDraft.Set("关联 #")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("composer-ac-0"); err != nil {
		t.Fatalf("click composer-ac-0 for #: %v", err)
	}
	tester.Frame()
	if !strings.Contains(wb.Channels.ChannelDraft.Get(), "#") {
		t.Fatalf("expected #N issue ref inserted, got %q", wb.Channels.ChannelDraft.Get())
	}
}

func TestChannelChatUIShikiCodeCardWrapAndCopy(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			wb.Channels.RenderShikiCodeCard(sh.App, sh.Env.Palette, "blk-1", "go", "package main\nfunc main() {}")
		})
	}, 800, 300)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("code-wrap-blk-1"); err != nil {
		t.Fatalf("click code-wrap-blk-1: %v", err)
	}
	tester.Frame()
	if !wb.Channels.CodeWrapped("blk-1") {
		t.Fatalf("expected codeWrapMap[blk-1]=true after toggle")
	}
	if err := tester.Click("code-copy-blk-1"); err != nil {
		t.Fatalf("click code-copy-blk-1: %v", err)
	}
	tester.Frame()
}

func TestChannelChatUIPresenceStripTracksWorkingAndWaitingSessions(t *testing.T) {
	sessions := []protocol.SessionView{
		{Id: "s1", Name: "沈括", Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking}},
		{Id: "s2", Name: "祖冲之", Phase: protocol.PhaseView{Tag: protocol.PhaseKindFailed}},
		{Id: "s3", Name: "林徽", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
	}
	presences := pageschannels.ActiveChannelPresences(sessions)
	if len(presences) != 2 {
		t.Fatalf("expected 2 active/waiting presences, got %+v", presences)
	}
	if !presences[0].Active || presences[1].Active {
		t.Fatalf("unexpected presence active flags: %+v", presences)
	}
}

func TestChannelChatUIInlineIssueChipNavigation(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			wb.Channels.RenderMessageInlineTokens(sh.App, sh.Env.Palette, "请查看 #101 与 @沈括 的评审意见")
		})
	}, 800, 120)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("channel-issue-chip-#101"); err != nil {
		t.Fatalf("click channel-issue-chip-#101: %v", err)
	}
	tester.Frame()
	if sh.CurrentRoute() != state.RouteBoard || wb.Board.SelectedIssue() != "iss-1" {
		t.Fatalf("expected clicking #101 issue chip to navigate to /board, got %s", sh.CurrentRoute())
	}
}

func TestChannelChatUIBuildCandidatesIncludesEveryoneForMultiSession(t *testing.T) {
	cands := pageschannels.BuildChannelMentionCandidates([]protocol.SessionView{
		{Id: "s1", Name: "沈括", Runtime: "codex"},
		{Id: "s2", Name: "林徽", Runtime: "claude"},
	})
	foundEveryone := false
	for _, c := range cands {
		if c.Token == "@everyone" {
			foundEveryone = true
			break
		}
	}
	if !foundEveryone {
		t.Fatalf("expected @everyone candidate when >1 sessions exist: %+v", cands)
	}
}

func TestChannelChatUIPartitionReactionsHandedReceipts(t *testing.T) {
	part := pageschannels.PartitionChannelReactions([]protocol.Reaction{
		{Emoji: "👀", By: []string{"orchestrator", "user"}},
		{Emoji: "📌", By: []string{"user"}},
	})
	if len(part.HandedBy) != 1 || part.HandedBy[0] != "orchestrator" {
		t.Fatalf("expected orchestrator in HandedBy, got %+v", part.HandedBy)
	}
	if len(part.Emojis) != 2 || part.Emojis[0].Emoji != "👀" || len(part.Emojis[0].By) != 1 || part.Emojis[0].By[0] != "user" {
		t.Fatalf("expected human 👀 + 📌 reactions preserved, got %+v", part.Emojis)
	}
}

func TestChannelChatUIFloatingHoverToolbarActionsAndInlineEdit(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Locate a seeded message ID from collab user mentions.
	var msgID protocol.MessageId
	if col := sh.Bridge.Collab(); col != nil {
		for _, m := range col.Chat.UserMentions {
			if m.Message.Id != "" {
				msgID = m.Message.Id
				wb.Channels.SetSelectedChannel(m.Channel)
				break
			}
		}
	}
	if msgID == "" {
		t.Fatalf("expected at least one seeded channel message")
	}

	// Activate floating toolbar on message row (simulates hover/active state).
	wb.Channels.SetActiveMessage(sh.App, msgID)
	sh.Bump()
	tester.Frame()

	// #019: Primary hover pill exposes ONLY 4 high-frequency icons (React, Thread, Share, More);
	// Pin, Edit, Quote-Reply, Promote, and Delete are tucked inside More menu.
	for _, wantPrimary := range []string{"msg-react-", "msg-thread-", "msg-share-", "msg-more-"} {
		if _, ok := tester.Find(wantPrimary + string(msgID)); !ok {
			t.Fatalf("expected primary toolbar icon %s%s", wantPrimary, msgID)
		}
	}
	for _, wantHidden := range []string{"msg-pin-", "msg-edit-", "msg-reply-", "msg-delete-"} {
		if _, ok := tester.Find(wantHidden + string(msgID)); ok {
			t.Fatalf("expected %s%s tucked inside More menu (#019)", wantHidden, msgID)
		}
	}

	// 1. Quote reply via More menu -> shows replying banner above composer, cancel clears it.
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more for reply: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-reply-" + string(msgID)); err != nil {
		t.Fatalf("click msg-reply: %v", err)
	}
	tester.Frame()
	if wb.Channels.ReplyingMessage() == nil {
		t.Fatalf("expected replyingMsg set after clicking quote-reply button")
	}
	if err := tester.Click("channel-cancel-reply"); err != nil {
		t.Fatalf("click channel-cancel-reply: %v", err)
	}
	tester.Frame()
	if wb.Channels.ReplyingMessage() != nil {
		t.Fatalf("expected replyingMsg cleared after cancel")
	}

	// 2. React -> opens inline quick reactions -> click first emoji dispatches channel.reaction.set (#050).
	if err := tester.Click("msg-react-" + string(msgID)); err != nil {
		t.Fatalf("click msg-react: %v", err)
	}
	tester.Frame()
	if err := tester.Click("quick-react-" + string(msgID) + "-0"); err != nil {
		t.Fatalf("click quick-react-0: %v", err)
	}
	tester.Frame()

	// 3. Pin via More menu -> dispatches channel.pin.set (#051).
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more for pin: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-pin-" + string(msgID)); err != nil {
		t.Fatalf("click msg-pin: %v", err)
	}
	tester.Frame()

	// 4. Edit via More menu -> opens inline EditBox -> Save dispatches channel.message.update (#051).
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more for edit: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-edit-" + string(msgID)); err != nil {
		t.Fatalf("click msg-edit: %v", err)
	}
	tester.Frame()
	wb.Channels.EditMessageDraft().Set("Updated message body")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("msg-edit-save-" + string(msgID)); err != nil {
		t.Fatalf("click msg-edit-save: %v", err)
	}
	tester.Frame()

	// 5. More -> Promote to issue opens editable pre-filled modal -> Submit dispatches issue.create (#099).
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more for issue: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-to-issue-" + string(msgID)); err != nil {
		t.Fatalf("click msg-to-issue: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("channel-promote-issue-card"); !ok {
		t.Fatalf("expected channel-promote-issue-card dialog open (#099)")
	}
	if err := tester.Click("channel-promote-issue-submit"); err != nil {
		t.Fatalf("click channel-promote-issue-submit: %v", err)
	}
	tester.Frame()

	// 6. Delete via More menu (#061): immediately hides message & shows 5s Undo Toast; undo restores without RPC!
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more for delete: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-delete-" + string(msgID)); err != nil {
		t.Fatalf("click msg-delete: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("channel-msg-row-" + string(msgID)); ok {
		t.Fatalf("expected message immediately hidden on soft-delete (#061)")
	}
	if slices.Contains(stub.CallOps(), protocol.OpChannelMessageDelete.Op()) {
		t.Fatalf("expected delete RPC delayed during 5s undo window, got ops %v", stub.CallOps())
	}
	// Click Undo on toast -> restores message and cancels pending RPC.
	items := sh.Toasts.Items()
	if len(items) == 0 || items[len(items)-1].OnAction == nil {
		t.Fatalf("expected Undo toast pushed on message soft-delete (#061)")
	}
	sh.Toasts.TriggerAction(items[len(items)-1].ID)
	tester.Frame()
	if _, ok := tester.Find("channel-msg-row-" + string(msgID)); !ok {
		t.Fatalf("expected message restored after clicking Undo (#061)")
	}
	tester.Advance(6 * time.Second)
	tester.Frame()
	if slices.Contains(stub.CallOps(), protocol.OpChannelMessageDelete.Op()) {
		t.Fatalf("expected cancelled soft-delete never to dispatch channel.message.delete")
	}

	// Re-activate and delete again -> after 5s countdown without Undo, dispatches channel.message.delete.
	wb.Channels.SetActiveMessage(sh.App, msgID)
	tester.Frame()
	if err := tester.Click("msg-more-" + string(msgID)); err != nil {
		t.Fatalf("click msg-more for final delete: %v", err)
	}
	tester.Frame()
	if err := tester.Click("msg-delete-" + string(msgID)); err != nil {
		t.Fatalf("click msg-delete final: %v", err)
	}
	tester.Frame()
	tester.Advance(5*time.Second + 100*time.Millisecond)
	tester.Frame()

	assertOpsContain(t, stub.CallOps(),
		protocol.OpChannelReactionSet.ID(),
		protocol.OpChannelPinSet.ID(),
		protocol.OpChannelMessageUpdate.ID(),
		protocol.OpIssueCreate.ID(),
		protocol.OpChannelMessageDelete.ID(),
	)
}

func TestChannelChatUIComposerUnifiedToolbarButtons(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("channel-composer-mention"); err != nil {
		t.Fatalf("click channel-composer-mention: %v", err)
	}
	tester.Frame()
	if !strings.Contains(wb.Channels.ChannelDraft.Get(), "@") {
		t.Fatalf("expected @ inserted into composer draft, got %q", wb.Channels.ChannelDraft.Get())
	}

	wb.Channels.ChannelDraft.Set("help")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("channel-composer-command"); err != nil {
		t.Fatalf("click channel-composer-command: %v", err)
	}
	tester.Frame()
	if wb.Channels.ChannelDraft.Get() != "help" {
		t.Fatal("command menu modified the draft")
	}
	if _, ok := tester.Find(locales.ChannelsPinnedMessages()); !ok {
		t.Fatal("missing pinned messages action")
	}
	tester.Click("channel-composer-command")
	tester.Frame()

	wb.Channels.SetPendingChannelNoteCard(sh.App, "note-arch")
	tester.Frame()
	if err := tester.Click(locales.ChannelsRemoveNotecard()); err != nil {
		t.Fatalf("remove attached note card: %v", err)
	}
	tester.Frame()
	if wb.Channels.PendingNoteCardID() != "" || wb.Channels.ChannelDraft.Peek() != "help" {
		t.Fatal("removing the note card should preserve the message text")
	}
}

func TestChannelsLoadEarlierWithoutWhiteSpacerAndPersistHistory(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)

	// Clear UserMentions so history MUST hydrate via channel.message.list.
	const totalMsgs = 80
	lastNum := int64(totalMsgs)
	serverMsgs := make([]protocol.ChatMessage, 0, totalMsgs)
	for i := 1; i <= totalMsgs; i++ {
		num := int64(i)
		serverMsgs = append(serverMsgs, protocol.ChatMessage{
			Id:      protocol.MessageId(fmt.Sprintf("hist-msg-%d", i)),
			Channel: "general",
			Number:  num,
			Actor:   protocol.Actor{Kind: protocol.ActorKindUser, ID: "user"},
			Kind:    protocol.MessageKindChat,
			Name:    "沈括",
			Text:    fmt.Sprintf("channel history entry-%02d", i),
			At:      1_700_000_000_000 + int64(i)*1000,
		})
	}
	stub.mu.Lock()
	stub.bundle.Collab.Chat.UserMentions = nil
	if len(stub.bundle.Collab.Chat.Channels) > 0 {
		stub.bundle.Collab.Chat.Channels[0].LastNumber = &lastNum
	}
	stub.bundle.Collab.Seq++
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpChannelMessageList.Op() {
			var req protocol.ChannelMessageListInput
			_ = json.Unmarshal(payload, &req)
			if req.Before != nil && *req.Before <= 31 {
				raw, err := json.Marshal(serverMsgs[:30])
				return bridge.CallReply{Payload: raw}, err
			}
			raw, err := json.Marshal(serverMsgs[30:])
			return bridge.CallReply{Payload: raw}, err
		}
		return bridge.CallReply{}, nil
	}
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	assertOpsContain(t, stub.CallOps(), protocol.OpChannelMessageList.ID())
	if _, ok := tester.Find("channel-msg-row-hist-msg-80"); !ok {
		t.Fatalf("expected latest hydrated message hist-msg-80 to be mounted")
	}
	if _, ok := tester.Find("channel-msg-row-hist-msg-1"); ok {
		t.Fatalf("expected oldest message hist-msg-1 not mounted before scrolling to top")
	}

	wb.Channels.ScrollState().ScrollTo(0, 0)
	tester.Frame()
	tester.Frame()
	if _, ok := tester.Find("channel-msg-row-hist-msg-40"); !ok {
		t.Fatalf("expected earlier message hist-msg-40 to auto-load when scrolling to top without clicking a button")
	}
}

func TestChatFeedLoadingStateBeforeEventsLoaded(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := wb.Projects
	dir := t.TempDir()
	var layout workspace.Layout
	layout.OpenChatSession("sess-unloaded-1", "antigravity", dir, new("Antigravity"))
	layout.ActiveSession = 0
	st.Repos = []*pagesprojects.RepoEntry{
		{
			ID:             "repo-loading",
			Name:           "loading-repo",
			Path:           dir,
			Branch:         "main",
			Layout:         layout,
			ActiveWorktree: dir,
			Worktrees:      []pagesprojects.WorktreeItem{{Path: dir, Branch: "main", Main: true}},
		},
	}
	st.ActiveRepoID = "repo-loading"
	// Detach bridge so syncLiveSessionStreaming cannot mark SessionEventsLoaded.
	sh.Bridge = nil

	tester := myui.NewTester(func() {
		st.RenderChatFeed(design.LightPalette, sh.App)
	}, 960, 640)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("chat-loading"); !ok {
		t.Fatalf("expected chat-loading placeholder before initial session events load")
	}
	if _, ok := tester.Find("chat-empty-example-0"); ok {
		t.Fatalf("must not flash empty starter prompts while session events are still loading")
	}
}

func TestChannelUXQuickSwitcherRankingAndPinyin(t *testing.T) {
	u2, u5 := int64(2), int64(5)
	chs := []protocol.Channel{
		{Id: "zeta", Title: "zeta-ops"},
		{Id: "alpha", Title: "alpha-core"},
		{Id: "dev-cn", Title: "开发讨论", Unread: &u2},
		{Id: "hot", Title: "发布频道", Unread: &u5},
		{Id: "design", Title: "设计评审"},
	}
	sessions := []protocol.SessionView{
		{Id: "s-sk", Name: "沈括", Runtime: "codex"},
	}

	// #044: Default order is Unread (desc) > Recently Visited > Alphabetical.
	ranked := pageschannels.FilterQuickSwitchTargetsRanked(chs, sessions, "", []string{"zeta", "design"})
	if len(ranked) < 5 {
		t.Fatalf("expected at least 5 ranked targets, got %d", len(ranked))
	}
	if ranked[0].ID != "hot" || ranked[1].ID != "dev-cn" {
		t.Fatalf("expected unread channels first (hot, dev-cn), got %q, %q", ranked[0].ID, ranked[1].ID)
	}
	if ranked[2].ID != "zeta" || ranked[3].ID != "design" {
		t.Fatalf("expected recently visited channels next (zeta, design), got %q, %q", ranked[2].ID, ranked[3].ID)
	}
	if ranked[4].ID != "alpha" {
		t.Fatalf("expected alphabetical unvisited channel next (alpha), got %q", ranked[4].ID)
	}

	// #044: Pinyin initials & full pinyin fuzzy match via internal/rich/pinyin.go.
	if hits := pageschannels.FilterQuickSwitchTargetsRanked(chs, sessions, "kftl", nil); len(hits) != 1 || hits[0].ID != "dev-cn" {
		t.Fatalf("expected pinyin initials 'kftl' to match 开发讨论, got %+v", hits)
	}
	if hits := pageschannels.FilterQuickSwitchTargetsRanked(chs, sessions, "sk", nil); len(hits) != 1 || hits[0].ID != "s-sk" {
		t.Fatalf("expected pinyin initials 'sk' to match 沈括, got %+v", hits)
	}
}

func TestChannelUXOptimisticReactionPinEditRollback(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	var msgID protocol.MessageId
	for _, um := range sh.Bridge.Collab().Chat.UserMentions {
		if um.Message.Id != "" {
			msgID = um.Message.Id
			wb.Channels.SetSelectedChannel(um.Channel)
			break
		}
	}
	if msgID == "" {
		t.Fatalf("expected seeded channel message")
	}

	// 1. Optimistic reaction/pin/edit succeed -> reflected immediately in timeline snapshot.
	if err := wb.Channels.ToggleMessageReaction(sh.App, msgID, "🎉", true); err != nil {
		t.Fatalf("ToggleMessageReaction: %v", err)
	}
	if err := wb.Channels.SetMessagePinned(sh.App, msgID, true); err != nil {
		t.Fatalf("SetMessagePinned: %v", err)
	}
	if err := wb.Channels.UpdateChannelMessage(sh.App, msgID, "Optimistic body v2"); err != nil {
		t.Fatalf("UpdateChannelMessage: %v", err)
	}
	tl := wb.Channels.SnapshotTimeline(sh.App)
	var found *protocol.ChatMessage
	for i := range tl.ChanMsgs {
		if tl.ChanMsgs[i].Id == msgID {
			found = &tl.ChanMsgs[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected message %s in snapshot", msgID)
	}
	if found.Text != "Optimistic body v2" || found.Pinned == nil || found.Edited == nil {
		t.Fatalf("expected optimistic edit+pin applied, got text=%q pinned=%v edited=%v", found.Text, found.Pinned, found.Edited)
	}
	if pageschannels.ChannelReactionNextOn(found.Reactions, "🎉", "user") {
		t.Fatalf("expected optimistic 🎉 reaction active for user, got %+v", found.Reactions)
	}

	// 2. RPC error rolls back optimistic reaction & edit and pushes error toast.
	stub.mu.Lock()
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpChannelReactionSet.Op() || op == protocol.OpChannelMessageUpdate.Op() {
			return bridge.CallReply{}, errors.New("rpc rejected")
		}
		return bridge.CallReply{}, nil
	}
	stub.mu.Unlock()
	if err := wb.Channels.ToggleMessageReaction(sh.App, msgID, "🚀", true); err == nil {
		t.Fatalf("expected reaction RPC error")
	}
	if err := wb.Channels.UpdateChannelMessage(sh.App, msgID, "Should rollback"); err == nil {
		t.Fatalf("expected edit RPC error")
	}
	tl2 := wb.Channels.SnapshotTimeline(sh.App)
	for i := range tl2.ChanMsgs {
		if tl2.ChanMsgs[i].Id == msgID {
			if tl2.ChanMsgs[i].Text != "Optimistic body v2" {
				t.Fatalf("expected failed edit rolled back, got %q", tl2.ChanMsgs[i].Text)
			}
			if !pageschannels.ChannelReactionNextOn(tl2.ChanMsgs[i].Reactions, "🚀", "user") {
				t.Fatalf("expected failed 🚀 reaction rolled back, got %+v", tl2.ChanMsgs[i].Reactions)
			}
		}
	}
	if len(sh.Toasts.Items()) == 0 {
		t.Fatalf("expected error toast on failed optimistic RPC")
	}
}

func TestChannelUXLoadEarlierPreservesScrollAnchor(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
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

	scroll := wb.Channels.ScrollState()
	oldMaxY := scroll.MaxY()
	scroll.ScrollTo(0, 0)
	tester.Frame()
	tester.Frame()
	tester.Frame()

	newMaxY := scroll.MaxY()
	newY := scroll.Y()
	if newMaxY <= oldMaxY {
		t.Fatalf("expected MaxY to grow after loading earlier messages: old=%v new=%v", oldMaxY, newMaxY)
	}
	if newY <= 0 {
		t.Fatalf("expected scroll Y compensated by deltaH (>0) instead of jumping to top, got y=%v (oldMaxY=%v newMaxY=%v)", newY, oldMaxY, newMaxY)
	}
}

func TestChannelUXCronSoftDeleteUndoAndAutoCommit(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{Ops: protocol.OpsSlice{Crons: []protocol.CronView{{Id: "cron-undo-1", Name: "Morning Digest", Channel: "general", Enabled: true}}}})

	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	wb.Channels.SetTab("crons")
	sh.Bump()
	tester.Frame()

	// Click Delete -> immediately removed from active crons, Undo Toast pushed, RPC delayed.
	if err := tester.Click("cron-delete-cron-undo-1"); err != nil {
		t.Fatalf("click cron-delete-cron-undo-1: %v", err)
	}
	tester.Frame()
	if _, visible := tester.Find("cron-delete-cron-undo-1"); visible {
		t.Fatalf("expected cron removed immediately from active list (#062)")
	}
	if slices.Contains(stub.CallOps(), protocol.OpCronDelete.Op()) {
		t.Fatalf("expected cron.delete delayed during 5s undo window")
	}

	// Undo restores full Cron params.
	if err := tester.Click("cron-delete-undo-cron-undo-1"); err != nil {
		t.Fatalf("click cron-delete-undo: %v", err)
	}
	tester.Frame()
	if _, visible := tester.Find("cron-toggle-cron-undo-1"); !visible || !tester.HasText("Morning Digest") {
		t.Fatal("undo did not restore the server task")
	}

	// Delete again and let 5s timer expire -> auto-commits cron.delete.
	if err := tester.Click("cron-delete-cron-undo-1"); err != nil {
		t.Fatalf("click cron-delete second time: %v", err)
	}
	tester.Frame()
	tester.Advance(5*time.Second + 100*time.Millisecond)
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.OpCronDelete.ID())
}

func TestChannelUXInitialLoadingSkeletonAndEmptyStates(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.mu.Lock()
	stub.bundle.Collab.Chat.UserMentions = nil
	if len(stub.bundle.Collab.Chat.Channels) > 0 {
		stub.bundle.Collab.Chat.Channels[0].Last = nil
	}
	stub.bundle.Collab.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}

	// #075: Simulate in-flight initial fetch -> must show channel-loading skeleton, not empty state.
	wb.Channels.SetChannelMessagesLoading("general", true, false)

	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()
	if _, ok := tester.Find("channel-loading"); !ok {
		t.Fatalf("expected channel-loading skeleton while initial fetch is in progress (#075)")
	}

	// #080 + #031: Open Pins & Search panels -> verify rich empty states & rightPanelOpenSig sync.
	wb.Channels.OpenChannelPanel(sh.App, pageschannels.ChannelPanelPins, nil)
	tester.Frame()
	if !wb.Channels.RightPanelOpenSig().Peek() {
		t.Fatalf("expected rightPanelOpenSig=true when panel opens (#031)")
	}
	if _, ok := tester.Find("channel-pins-empty"); !ok {
		t.Fatalf("expected channel-pins-empty card (#080)")
	}
	if err := tester.Click("channel-pins-back-btn"); err != nil {
		t.Fatalf("click channel-pins-back-btn: %v", err)
	}
	tester.Frame()
	if wb.Channels.RightPanelOpenSig().Peek() {
		t.Fatalf("expected rightPanelOpenSig=false after closing panel (#031)")
	}

	wb.Channels.OpenChannelPanel(sh.App, pageschannels.ChannelPanelSearch, nil)
	tester.Frame()
	if _, ok := tester.Find("channel-search-hints"); !ok {
		t.Fatalf("expected channel-search-hints when search query is empty (#080)")
	}
	wb.Channels.SearchQuery().Set("nonexistent-xyz-token")
	sh.Bump()
	tester.Frame()
	if _, ok := tester.Find("channel-search-empty"); !ok {
		t.Fatalf("expected channel-search-empty on zero search matches (#080)")
	}
	if err := tester.Click("channel-search-clear-btn"); err != nil {
		t.Fatalf("click channel-search-clear-btn: %v", err)
	}
	tester.Frame()
	if wb.Channels.SearchQuery().Peek() != "" {
		t.Fatalf("expected search query cleared")
	}
}

func TestChannelUXContextPlaceholderPromoteAndBacklogBanner(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	members := []string{"agent:vivian"}
	repo := "vibevalley"

	// #090: Context-aware placeholder shows channel, repo, and responder.
	ph := pageschannels.BuildComposerPlaceholder(sh.App, pageschannels.TimelineSnapshot{
		DisplayName: "general",
		RepoName:    repo,
		ActiveCh:    &protocol.Channel{Id: "general", Type: protocol.ChannelTypeChannel, Members: &members},
	})
	if !strings.Contains(ph, "#general") || !strings.Contains(ph, "vibevalley") || !strings.Contains(ph, "@") {
		t.Fatalf("expected context-aware placeholder with channel+repo+responder, got %q", ph)
	}

	// #099: Thread replies are carried into Promote-to-Issue context and Projects ChatDraft.
	wb.Channels.SetThreadReplies("m-ctx", []pageschannels.LocalChatMessage{{Author: "林徽", Body: "需要加 429 退避单测"}})
	md := wb.Channels.BuildMessageContextMarkdown(pageschannels.MessageView{
		ID: "m-ctx", ChannelID: "general", Author: "沈括", Repo: repo, Text: "请修复重试策略",
	})
	if !strings.Contains(md, "请修复重试策略") || !strings.Contains(md, "需要加 429 退避单测") {
		t.Fatalf("expected message + thread context in promoted markdown, got %q", md)
	}
	wb.Channels.ContinueMessageInProjects(sh.App, pageschannels.MessageView{
		ID: "m-ctx", ChannelID: "general", Author: "沈括", Repo: repo, Text: "请修复重试策略",
	})
	if sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("expected RouteProjects after continueChannelMessageInProjects (#099)")
	}
	if got := wb.Projects.ChatDraft.Peek(); got != "" {
		t.Fatalf("thread preview must not overwrite the composer, got %q", got)
	}

	// #103: Connector backlog > 100 renders gentle dismissible banner with Clear & Auto-Clean.
	stub.mu.Lock()
	stub.bundle.Collab.Connectors = []protocol.ConnectorStatus{
		{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStatePaused, Pending: 2244},
	}
	stub.bundle.Collab.Seq++
	stub.mu.Unlock()
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded backlog: %v", err)
	}
	sh.Navigate(string(state.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("channel-connector-backlog-banner"); !ok {
		t.Fatalf("expected channel-connector-backlog-banner when Pending=2244 (#103)")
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
		t.Fatalf("expected backlog banner hidden immediately after clearing queue (#103)")
	}

	// Simulate higher pending count to test Auto-Clean button.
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
		t.Fatalf("expected backlog banner dismissed after enabling auto-clean (#103)")
	}
}
