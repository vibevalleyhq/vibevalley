package views

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChannelChatUIParseTypedTriggerAtAndHash(t *testing.T) {
	m, ok := ParseTypedChannelTrigger("hello @orc", len("hello @orc"))
	if !ok || m.Trigger != '@' || m.Start != 6 || m.Query != "orc" {
		t.Fatalf("expected @orc trigger, got %+v ok=%v", m, ok)
	}
	h, ok := ParseTypedChannelTrigger("see #12", len("see #12"))
	if !ok || h.Trigger != '#' || h.Start != 4 || h.Query != "12" {
		t.Fatalf("expected #12 trigger, got %+v ok=%v", h, ok)
	}
	if _, ok := ParseTypedChannelTrigger("email@example.com", len("email@example.com")); ok {
		t.Fatalf("expected embedded email @ not to trigger mention autocomplete")
	}
	if _, ok := ParseTypedChannelTrigger("done @orc ", len("done @orc ")); ok {
		t.Fatalf("expected trailing space to close mention trigger")
	}
}

func TestChannelChatUIInsertTokenAndSpellOutMentions(t *testing.T) {
	next, caret := InsertChannelToken("check @sh", len("check @sh"), 6, "@沈括")
	if next != "check @沈括 " || caret != len("check @沈括 ") {
		t.Fatalf("unexpected insert result: %q caret=%d", next, caret)
	}
	wire := SpellOutChannelMentions(next, []PickedChannelName{{Shown: "@沈括", Token: "@agent:ext-arch"}})
	if wire != "check @agent:ext-arch " {
		t.Fatalf("expected canonical mention spell-out, got %q", wire)
	}
}

func TestChannelChatUIFilterNameablesCapsAtSixAndMatchesSubstrings(t *testing.T) {
	all := []ChannelNameable{
		{Token: "@orchestrator", Name: "全能主助手"},
		{Token: "@w1", Name: "沈括"},
		{Token: "@w2", Name: "林徽"},
		{Token: "@w3", Name: "祖冲之"},
		{Token: "@w4", Name: "苏晴"},
		{Token: "@w5", Name: "顾言"},
		{Token: "@w6", Name: "周密"},
	}
	gotAll := FilterChannelNameables(all, "")
	if len(gotAll) != 6 {
		t.Fatalf("expected cap at 6 rows, got %d", len(gotAll))
	}
	gotLin := FilterChannelNameables(all, "林徽")
	if len(gotLin) != 1 || gotLin[0].Token != "@w2" {
		t.Fatalf("expected single match @w2, got %+v", gotLin)
	}
}

func TestChannelChatUIEmojiPickerReactionNextOnAndSearch(t *testing.T) {
	rx := []protocol.Reaction{{Emoji: "👍", By: []string{"user"}}}
	if ChannelReactionNextOn(rx, "👍", "user") {
		t.Fatalf("expected existing user reaction to toggle OFF")
	}
	if !ChannelReactionNextOn(rx, "🎉", "user") {
		t.Fatalf("expected new emoji reaction to toggle ON")
	}
	if len(FilterChannelEmojis("")) != len(QuickReactions) {
		t.Fatalf("expected quick reactions on empty query")
	}
	if got := FilterChannelEmojis("work"); len(got) < 8 {
		t.Fatalf("expected work emoji group hits, got %v", got)
	}
}

func TestChannelChatUIEmojiPickerPopoverUIAndRPC(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// Open EmojiPicker for message msg-1 and pick first emoji -> dispatches channel.reaction.set.
	wb.OpenEmojiPicker(sh, "msg-1")
	tester.Frame()
	if err := tester.Click("emoji-pick-0"); err != nil {
		t.Fatalf("click emoji-pick-0: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelReactionSet)

	// Open composer EmojiPicker -> appends glyph into ChannelDraft.
	wb.ChannelDraft.Set("Shipped ")
	wb.OpenEmojiPicker(sh, "")
	tester.Frame()
	if err := tester.Click("emoji-pick-0"); err != nil {
		t.Fatalf("click composer emoji-pick-0: %v", err)
	}
	tester.Frame()
	if !strings.Contains(wb.ChannelDraft.Get(), QuickReactions[0]) {
		t.Fatalf("expected draft to contain %s, got %q", QuickReactions[0], wb.ChannelDraft.Get())
	}
}

func TestChannelChatUIQuickSwitcherFuzzyJumpAndDirectCreate(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	wb.OpenQuickSwitcher(sh, true)
	tester.Frame()

	targets := FilterQuickSwitchTargets(sh.Bridge.Collab().Chat.Channels, sh.Bridge.Sessions().Sessions, "gen")
	if len(targets) == 0 || targets[0].ID != "general" {
		t.Fatalf("expected general match, got %+v", targets)
	}
	if err := tester.Click("switcher-item-channel-general"); err != nil {
		t.Fatalf("click switcher-item-channel-general: %v", err)
	}
	tester.Frame()
	if getChannelExtra(wb).quickSwitcherOpen {
		t.Fatalf("expected QuickSwitcher closed after selection")
	}

	// Open again and verify teammate profile click dispatches channel.direct.create.
	allTargets := FilterQuickSwitchTargets(nil, sh.Bridge.Sessions().Sessions, "")
	if len(allTargets) > 0 && allTargets[0].Kind == "profile" {
		wb.OpenQuickSwitcher(sh, true)
		tester.Frame()
		if err := tester.Click("switcher-item-profile-" + allTargets[0].ID); err != nil {
			t.Fatalf("click switcher profile: %v", err)
		}
		tester.Frame()
		assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelDirectCreate)
	}
}

func TestChannelChatUIRightPanelsThreadPinsSearchAndInfo(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// 1. Thread panel -> send reply dispatches channel.thread.create + channel.message.send.
	root := protocol.ChatMessage{Id: "msg-root", Name: "沈括", Text: "请核对 429 退避策略"}
	wb.OpenChannelPanel(sh, ChannelPanelThread, &root)
	tester.Frame()
	getChannelExtra(wb).threadReplyDraft.Set("已确认 150ms 阈值")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("channel-thread-reply-send"); err != nil {
		t.Fatalf("click channel-thread-reply-send: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelThreadCreate, protocol.EndpointChannelMessageSend)

	// 2. Pins panel -> refresh dispatches channel.pin.list.
	wb.OpenChannelPanel(sh, ChannelPanelPins, nil)
	tester.Frame()
	if err := tester.Click("channel-pins-refresh"); err != nil {
		t.Fatalf("click channel-pins-refresh: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelPinList)

	// 3. Search panel -> search dispatches channel.message.search.
	wb.OpenChannelPanel(sh, ChannelPanelSearch, nil)
	tester.Frame()
	getChannelExtra(wb).searchQuery.Set("gateway")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("channel-search-panel-submit"); err != nil {
		t.Fatalf("click channel-search-panel-submit: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelMessageSearch)

	// 4. Info/Settings panel -> save, notify, archive, previewDelete.
	wb.OpenChannelPanel(sh, ChannelPanelInfo, nil)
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
		protocol.EndpointChannelUpdate,
		protocol.EndpointChannelNotifySet,
		protocol.EndpointChannelArchiveSet,
		protocol.EndpointChannelPreviewDelete,
	)

	// Close drawer cleanly.
	if err := tester.Click("channel-panel-close"); err != nil {
		t.Fatalf("click channel-panel-close: %v", err)
	}
	tester.Frame()
	if getChannelExtra(wb).rightPanel != ChannelPanelNone {
		t.Fatalf("expected right panel closed, got %q", getChannelExtra(wb).rightPanel)
	}
}

func TestChannelChatUIComposerAutocompleteMentionAndHashRef(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)

	// Type @ -> autocomplete menu renders and inserts picked mention.
	wb.ChannelDraft.Set("请 @")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("composer-ac-0"); err != nil {
		t.Fatalf("click composer-ac-0 for @: %v", err)
	}
	tester.Frame()
	if !strings.Contains(wb.ChannelDraft.Get(), "@全能主助手") {
		t.Fatalf("expected @全能主助手 inserted, got %q", wb.ChannelDraft.Get())
	}

	// Type # -> issue ref autocomplete menu renders and inserts #N.
	wb.ChannelDraft.Set("关联 #")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("composer-ac-0"); err != nil {
		t.Fatalf("click composer-ac-0 for #: %v", err)
	}
	tester.Frame()
	if !strings.Contains(wb.ChannelDraft.Get(), "#") {
		t.Fatalf("expected #N issue ref inserted, got %q", wb.ChannelDraft.Get())
	}
}

func TestChannelChatUIShikiCodeCardWrapAndCopy(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			RenderShikiCodeCard(sh, sh.Env.Palette, wb, "blk-1", "go", "package main\nfunc main() {}")
		})
	}, 800, 300)
	tester.Frame()

	if err := tester.Click("code-wrap-blk-1"); err != nil {
		t.Fatalf("click code-wrap-blk-1: %v", err)
	}
	tester.Frame()
	if !getChannelExtra(wb).codeWrapMap["blk-1"] {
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
	presences := ActiveChannelPresences(sessions)
	if len(presences) != 2 {
		t.Fatalf("expected 2 active/waiting presences, got %+v", presences)
	}
	if !presences[0].Active || presences[1].Active {
		t.Fatalf("unexpected presence active flags: %+v", presences)
	}
}

func TestChannelChatUIInlineIssueChipNavigation(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			wb.renderChannelMessageInlineTokens(sh, sh.Env.Palette, "请查看 #1 与 @沈括 的评审意见")
		})
	}, 800, 120)
	tester.Frame()

	if err := tester.Click("channel-issue-chip-#1"); err != nil {
		t.Fatalf("click channel-issue-chip-#1: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteBoard {
		t.Fatalf("expected clicking #1 issue chip to navigate to /board, got %s", sh.Route)
	}
}

func TestChannelChatUIBuildCandidatesIncludesEveryoneForMultiSession(t *testing.T) {
	cands := BuildChannelMentionCandidates([]protocol.SessionView{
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
