package channels

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"vibevalley.dev/vibevalley/gui/design"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	ops    []string
	callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)
}

func (st *stubTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	st.ops = append(st.ops, op)
	fn := st.callFn
	st.bundle.Seq++
	seq := st.bundle.Seq
	st.mu.Unlock()
	if fn != nil {
		reply, err := fn(op, payload)
		if reply.Seq == 0 {
			reply.Seq = seq
		}
		return reply, err
	}
	if op == protocol.EndpointChannelThreadCreate.Op() {
		return bridge.CallReply{Seq: seq, Payload: json.RawMessage(`"thread-answered"`)}, nil
	}
	if op == protocol.EndpointAgentList.Op() {
		raw, _ := json.Marshal([]protocol.Agent{{
			Id:          "shenkuo",
			Code:        "shenkuo",
			Name:        "沈括",
			Role:        protocol.AgentRoleWorker,
			Mode:        protocol.AgentExecutionModeManaged,
			PersonaMode: protocol.PersonaModeAppend,
			Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
			Enabled:     true,
			Runtime:     "codex",
		}})
		return bridge.CallReply{Seq: seq, Payload: raw}, nil
	}
	if op == protocol.EndpointConnectorOutboxClear.Op() {
		var input protocol.ConnectorOutboxClearInput
		_ = json.Unmarshal(payload, &input)
		resp, _ := json.Marshal(protocol.ConnectorOutboxClearResult{Id: input.Id})
		return bridge.CallReply{Seq: seq, Payload: resp}, nil
	}
	return bridge.CallReply{Seq: seq}, nil
}

func (st *stubTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *stubTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (st *stubTransport) CallOps() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.ops...)
}

func assertOpsContain(t *testing.T, got []string, want ...protocol.EndpointId) {
	t.Helper()
	for _, ep := range want {
		op := ep.Op()
		if !slices.Contains(got, op) {
			t.Fatalf("expected RPC op %q in %v", op, got)
		}
	}
}

func newSeededChannelsHarness(t *testing.T) (*Page, *shell.Shell, *stubTransport) {
	t.Helper()
	repo := "core-gateway"
	generalMembers := []string{"user:self", "agent:shenkuo"}
	baseTs := int64(1765153560000)
	stub := &stubTransport{
		bundle: protocol.SliceBundle{
			Seq: 1,
			Board: protocol.BoardSlice{
				Seq: 1,
				Issues: []protocol.Issue{
					{Id: "iss-1", Number: 1, Title: "Fix 429 retry backoff", Status: protocol.IssueStatusInProgress, Repo: &repo},
					{Id: "iss-2", Number: 2, Title: "Add channel paging tests", Status: protocol.IssueStatusTodo, Repo: &repo},
				},
			},
			Sessions: protocol.SessionsSlice{
				Seq: 1,
				Sessions: []protocol.SessionView{
					{Id: "sess-1", Name: "沈括", Runtime: "codex", Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking}},
					{Id: "sess-2", Name: "林徽", Runtime: "claude", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
				},
			},
			Collab: protocol.CollabSlice{
				Seq: 1,
				Chat: &protocol.Chat{
					Channels: []protocol.Channel{
						{
							Id:          "general",
							Title:       "general",
							Description: "Core gateway coordination",
							Type:        protocol.ChannelTypeChannel,
							Default:     true,
							Repo:        &repo,
							Members:     &generalMembers,
							Last: &protocol.ChannelLast{
								Name: "沈括",
								Text: "请查看 #1 进度",
								At:   baseTs,
							},
						},
						{
							Id:          "release-ops",
							Title:       "release-ops",
							Description: "Release checklist",
							Type:        protocol.ChannelTypeChannel,
						},
					},
					UserMentions: []protocol.UserMention{
						{
							Channel: "general",
							Message: protocol.ChatMessage{
								Id:      "msg-1",
								Channel: "general",
								Number:  1,
								Actor:   protocol.Actor{Kind: protocol.ActorKindAgent, ID: "sess-1"},
								Kind:    protocol.MessageKindChat,
								Name:    "沈括",
								Text:    "请核对 #1 的 429 退避策略",
								At:      baseTs,
							},
						},
					},
				},
			},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), false)
	pg := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { pg.Render(s) }
	sh.ExtraOverlay = func(p design.Palette) { pg.RenderQuickSwitcher(sh, p, nil, nil) }
	sh.OnSelectTarget = func(route shell.RouteID, id string) bool {
		if route == shell.RouteChannels {
			pg.LocateChannel(sh, id)
		}
		return true
	}
	sh.OnOpenQuickSwitcher = func() { pg.OpenQuickSwitcher(sh, true) }
	t.Cleanup(func() {
		pg.Close()
		sh.Close()
		b.Close()
	})
	return pg, sh, stub
}

func TestParseTypedTriggerInsertAndFilterNameables(t *testing.T) {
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

	next, caret := InsertChannelToken("check @sh", len("check @sh"), 6, "@沈括")
	if next != "check @沈括 " || caret != len("check @沈括 ") {
		t.Fatalf("unexpected insert result: %q caret=%d", next, caret)
	}
	wire := SpellOutChannelMentions(next, []PickedChannelName{{Shown: "@沈括", Token: "@agent:ext-arch"}})
	if wire != "check @agent:ext-arch " {
		t.Fatalf("expected canonical mention spell-out, got %q", wire)
	}

	all := []ChannelNameable{
		{Token: "@orchestrator", Name: "全能主助手"},
		{Token: "@w1", Name: "沈括"},
		{Token: "@w2", Name: "林徽"},
		{Token: "@w3", Name: "祖冲之"},
		{Token: "@w4", Name: "苏晴"},
		{Token: "@w5", Name: "顾言"},
		{Token: "@w6", Name: "周密"},
	}
	if got := FilterChannelNameables(all, ""); len(got) != 6 {
		t.Fatalf("expected cap at 6 rows, got %d", len(got))
	}
	if got := FilterChannelNameables(all, "林徽"); len(got) != 1 || got[0].Token != "@w2" {
		t.Fatalf("expected single match @w2, got %+v", got)
	}
}

func TestEmojiPickerPresenceAndReactionPartition(t *testing.T) {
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

	part := PartitionChannelReactions([]protocol.Reaction{
		{Emoji: "👀", By: []string{"orchestrator", "user"}},
		{Emoji: "📌", By: []string{"user"}},
	})
	if len(part.HandedBy) != 1 || part.HandedBy[0] != "orchestrator" {
		t.Fatalf("expected orchestrator in HandedBy, got %+v", part.HandedBy)
	}
	if len(part.Emojis) != 2 || part.Emojis[0].Emoji != "👀" || len(part.Emojis[0].By) != 1 {
		t.Fatalf("expected human 👀 + 📌 reactions preserved, got %+v", part.Emojis)
	}

	sessions := []protocol.SessionView{
		{Id: "s1", Name: "沈括", Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking}},
		{Id: "s2", Name: "祖冲之", Phase: protocol.PhaseView{Tag: protocol.PhaseKindFailed}},
		{Id: "s3", Name: "林徽", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
	}
	presences := ActiveChannelPresences(sessions)
	if len(presences) != 2 || !presences[0].Active || presences[1].Active {
		t.Fatalf("unexpected presences: %+v", presences)
	}
	cands := BuildChannelMentionCandidates([]protocol.Agent{
		{Id: "s1", Code: "shenkuo", Name: "沈括", Enabled: true},
		{Id: "s2", Code: "zuchongzhi", Name: "祖冲之", Enabled: true},
	})
	foundEveryone := false
	for _, c := range cands {
		if c.Token == "@everyone" {
			foundEveryone = true
			break
		}
	}
	if !foundEveryone {
		t.Fatalf("expected @everyone candidate when >1 sessions exist")
	}
}

func TestEmojiPickerPopoverUIAndRPC(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	pg.OpenEmojiPicker(sh, "msg-1")
	tester.Frame()
	if err := tester.Click("emoji-pick-0"); err != nil {
		t.Fatalf("click emoji-pick-0: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelReactionSet)

	pg.ChannelDraft.Set("Shipped ")
	pg.OpenEmojiPicker(sh, "")
	tester.Frame()
	if err := tester.Click("emoji-pick-0"); err != nil {
		t.Fatalf("click composer emoji-pick-0: %v", err)
	}
	tester.Frame()
	if !strings.Contains(pg.ChannelDraft.Get(), QuickReactions[0]) {
		t.Fatalf("expected draft to contain %s, got %q", QuickReactions[0], pg.ChannelDraft.Get())
	}
}

func TestQuickSwitcherFuzzyJumpRankingAndLayerStack(t *testing.T) {
	u2, u5 := int64(2), int64(5)
	chs := []protocol.Channel{
		{Id: "zeta", Title: "zeta-ops"},
		{Id: "alpha", Title: "alpha-core"},
		{Id: "dev-cn", Title: "开发讨论", Unread: &u2},
		{Id: "hot", Title: "发布频道", Unread: &u5},
		{Id: "design", Title: "设计评审"},
	}
	sessions := []protocol.SessionView{{Id: "s-sk", Name: "沈括", Runtime: "codex"}}
	ranked := FilterQuickSwitchTargetsRanked(chs, sessions, "", []string{"zeta", "design"})
	if len(ranked) < 5 || ranked[0].ID != "hot" || ranked[1].ID != "dev-cn" || ranked[2].ID != "zeta" || ranked[3].ID != "design" || ranked[4].ID != "alpha" {
		t.Fatalf("unexpected QuickSwitcher ranking: %+v", ranked)
	}
	if hits := FilterQuickSwitchTargetsRanked(chs, sessions, "kftl", nil); len(hits) != 1 || hits[0].ID != "dev-cn" {
		t.Fatalf("expected pinyin initials 'kftl' to match 开发讨论, got %+v", hits)
	}

	pg, sh, stub := newSeededChannelsHarness(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	sh.TriggerQuickSwitcher()
	tester.Frame()
	if !sh.Env.Layers.Contains("channel-quick-switcher-layer") {
		t.Fatalf("expected QuickSwitcher registered in LayerStack")
	}
	if !sh.Env.Layers.HandleEscape() {
		t.Fatalf("expected HandleEscape to dismiss QuickSwitcher")
	}
	tester.Frame()
	if pg.QuickSwitcherOpen() {
		t.Fatalf("expected QuickSwitcher closed after Escape")
	}

	pg.OpenQuickSwitcher(sh, true)
	tester.Frame()
	if err := tester.Click("switcher-item-channel-general"); err != nil {
		t.Fatalf("click switcher-item-channel-general: %v", err)
	}
	tester.Frame()
	if pg.QuickSwitcherOpen() {
		t.Fatalf("expected QuickSwitcher closed after selection")
	}

	pg.OpenQuickSwitcher(sh, true)
	tester.Frame()
	if err := tester.Click("switcher-item-session-sess-1"); err != nil {
		t.Fatalf("click switcher-item-session-sess-1: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteProjects || sh.SubRoute != "/sess-1" || slices.Contains(stub.CallOps(), protocol.EndpointChannelDirectCreate.Op()) {
		t.Fatalf("expected session routed to /projects/sess-1 without DM creation, got %s %s %v", sh.Route, sh.SubRoute, stub.CallOps())
	}
}

func TestRightPanelsComposerAutocompleteAndShikiCard(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// 1. Thread, Pins, Search, Info drawers.
	root := protocol.ChatMessage{Id: "msg-root", Name: "沈括", Text: "请核对 429 退避策略"}
	pg.OpenChannelPanel(sh, ChannelPanelThread, &root)
	tester.Frame()
	pg.ThreadReplyDraft().Set("已确认 150ms 阈值")
	sh.MarkDirty()
	tester.Frame()
	if err := tester.Click("channel-thread-reply-send"); err != nil {
		t.Fatalf("click channel-thread-reply-send: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelThreadCreate, protocol.EndpointChannelMessageSend)

	pg.OpenChannelPanel(sh, ChannelPanelPins, nil)
	tester.Frame()
	if err := tester.Click("channel-pins-refresh"); err != nil {
		t.Fatalf("click channel-pins-refresh: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelPinList)

	pg.OpenChannelPanel(sh, ChannelPanelSearch, nil)
	tester.Frame()
	pg.SearchQuery().Set("gateway")
	sh.MarkDirty()
	tester.Frame()
	if err := tester.Click("channel-search-panel-submit"); err != nil {
		t.Fatalf("click channel-search-panel-submit: %v", err)
	}
	tester.Frame()
	assertOpsContain(t, stub.CallOps(), protocol.EndpointChannelMessageSearch)

	pg.OpenChannelPanel(sh, ChannelPanelInfo, nil)
	tester.Frame()
	for _, btn := range []string{"channel-panel-save", "panel-notify-mentions", "panel-archive-toggle", "panel-delete-preview", "channel-panel-close"} {
		if err := tester.Click(btn); err != nil {
			t.Fatalf("click %s: %v", btn, err)
		}
	}
	tester.Frame()
	if pg.RightPanel() != ChannelPanelNone {
		t.Fatalf("expected right panel closed, got %q", pg.RightPanel())
	}

	// 2. Composer @ and # autocomplete + Enter inserts instead of sending.
	pg.ChannelDraft.Set("@")
	sh.MarkDirty()
	tester.Frame()
	if err := tester.Focus("channel-composer-input"); err != nil {
		t.Fatalf("focus channel-composer-input: %v", err)
	}
	opsBefore := len(stub.CallOps())
	tester.Key(0, myui.KeyEnter)
	tester.Frame()
	if len(stub.CallOps()) != opsBefore {
		t.Fatalf("expected Enter during autocomplete not to dispatch send")
	}
	if !strings.Contains(pg.ChannelDraft.Get(), "@沈括") {
		t.Fatalf("expected @沈括 inserted, got %q", pg.ChannelDraft.Get())
	}

	// 3. Optimistic send with NoteCard + click NoteCard navigates to /notes.
	pg.ChannelDraft.Set("Shipping native Go composer")
	pg.SetPendingChannelNoteCard(sh, "note-release-1")
	tester.Frame()
	if err := tester.Click("Send"); err != nil {
		t.Fatalf("click Send: %v", err)
	}
	tester.Frame()
	locals := pg.LocalMessagesFor("general")
	if len(locals) != 1 || !locals[0].Optimistic || locals[0].NoteCardID != "note-release-1" {
		t.Fatalf("expected 1 optimistic local message with NoteCard, got %+v", locals)
	}
	if err := tester.Click("NoteCard note-release-1"); err != nil {
		t.Fatalf("click NoteCard: %v", err)
	}
	tester.Frame()
	if sh.Route != shell.RouteNotes {
		t.Fatalf("expected RouteNotes after clicking NoteCard, got %s", sh.Route)
	}

	// 4. Shiki code card wrap + copy.
	shikiTester := myui.NewTester(func() {
		myui.Dynamic(func() {
			sh.TrackRev()
			pg.RenderShikiCodeCard(sh, sh.Env.Palette, "blk-1", "go", "package main\nfunc main() {}")
		})
	}, 800, 300)
	defer shikiTester.Close()
	shikiTester.Frame()
	if err := shikiTester.Click("code-wrap-blk-1"); err != nil {
		t.Fatalf("click code-wrap-blk-1: %v", err)
	}
	shikiTester.Frame()
	if !pg.CodeWrapped("blk-1") {
		t.Fatalf("expected CodeWrapped(blk-1)=true")
	}
	if err := shikiTester.Click("code-copy-blk-1"); err != nil {
		t.Fatalf("click code-copy-blk-1: %v", err)
	}
}

func TestInlineIssueChipCallbackAndAll24RPCsWired(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	var selectedIssue protocol.IssueId
	sh.OnSelectTarget = func(route shell.RouteID, id string) bool { selectedIssue = id; return route == shell.RouteBoard }

	sh.Navigate(string(shell.RouteChannels))
	chipTester := myui.NewTester(func() {
		myui.Dynamic(func() {
			sh.TrackRev()
			pg.RenderMessageInlineTokens(sh, sh.Env.Palette, "请查看 #1 与 @沈括 的评审意见")
		})
	}, 800, 120)
	defer chipTester.Close()
	chipTester.Frame()
	if err := chipTester.Click("channel-issue-chip-#1"); err != nil {
		t.Fatalf("click channel-issue-chip-#1: %v", err)
	}
	if sh.Route != shell.RouteBoard || selectedIssue != "iss-1" {
		t.Fatalf("expected RouteBoard + selectedIssue=iss-1, got route=%s issue=%q", sh.Route, selectedIssue)
	}

	// All 24 channel RPC endpoints.
	_ = pg.CreateChannel(sh, "release-ops", "Release coordination", "core-gateway")
	_ = pg.UpdateChannel(sh, "general", "general", "Updated topic")
	_ = pg.PreviewDeleteChannel(sh, "general")
	_ = pg.DeleteChannel(sh, "general")
	_ = pg.SetChannelArchived(sh, "general", true)
	pg.OpenDirectChannel(sh, "shenkuo")
	_ = pg.MarkChannelRead(sh, "general", 5)
	_ = pg.MarkChannelUnread(sh, "general", 1)
	_ = pg.SetChannelNotify(sh, "general", protocol.NotifyMentions)
	pg.SendChannelMessage(sh, "general", "Hello live server", "")
	_ = pg.UpdateChannelMessage(sh, "msg-1", "Edited text")
	_ = pg.DeleteChannelMessage(sh, "msg-1")
	_ = pg.SearchChannelMessages(sh, "general", "gateway")
	_ = pg.LoadChannelPins(sh, "general")
	_ = pg.SetMessagePinned(sh, "msg-1", true)
	_ = pg.ToggleMessageReaction(sh, "msg-1", "👍", true)
	_ = pg.CreateMessageThread(sh, "msg-1")
	_ = pg.UploadChannelAttachment(sh, "spec.md", "text/markdown", []byte("# Spec"))
	_ = pg.CreateChannelIssue(sh, "Channel follow-up", "core-gateway")
	_ = pg.UpdateChannelCron(sh, "cron-1", false)
	_ = pg.DeleteChannelCron(sh, "cron-1")
	_ = pg.SaveMessageMemory(sh, "shenkuo", "Remember gateway timeout=150ms", "core-gateway")
	_ = pg.SpeakChannelMessage(sh, "msg-1", "Read this aloud")
	_ = pg.StopChannelSession(sh, "sess-1")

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

func TestChannelsSidebarRecencyOrphanFilterAndMembers(t *testing.T) {
	agents := []protocol.Agent{
		{Id: "coder", Name: "Coder Bot", Enabled: true},
		{Id: "reviewer", Name: "Reviewer Bot", Enabled: true},
	}

	peer := "agent:coder"
	dmResolved := protocol.Channel{
		Id:    "01a2405a-5e3a-77bc-a0b1-f28638000001",
		Type:  protocol.ChannelTypeDirect,
		Title: "01a2405a-5e3a-77bc-a0b1-f28638000001",
		Peer:  &peer,
	}
	if got := channelDisplayNameWithAgents(dmResolved, agents); got != "Coder Bot" {
		t.Fatalf("expected direct channel name resolved to Coder Bot, got %q", got)
	}
	if isOrphanRawUUIDDirect(dmResolved, "Coder Bot", "general") {
		t.Fatalf("resolved direct channel must not be filtered as orphan")
	}

	orphanDM := protocol.Channel{
		Id:    "01a2405a-5e3a-77bc-a0b1-f28638000002",
		Type:  protocol.ChannelTypeDirect,
		Title: "01a2405a-5e3a-77bc-a0b1-f28638000002",
	}
	if !isOrphanRawUUIDDirect(orphanDM, channelDisplayNameWithAgents(orphanDM, agents), "general") {
		t.Fatalf("expected empty raw-UUID direct channel to be filtered as orphan")
	}

	older := protocol.Channel{Id: "ch-old", At: 1000, Last: &protocol.ChannelLast{At: 2000}}
	newer := protocol.Channel{Id: "ch-new", At: 500, Last: &protocol.ChannelLast{At: 5000}}
	if channelSortTime(newer) <= channelSortTime(older) {
		t.Fatalf("expected newer Last.At (%d) > older (%d)", channelSortTime(newer), channelSortTime(older))
	}

	pg, sh, stub := newSeededChannelsHarness(t)
	if err := pg.CreateChannelWithMembers(sh, "design-sync", "Multi-agent room", "", []string{"coder", "reviewer"}); err != nil {
		t.Fatalf("CreateChannelWithMembers: %v", err)
	}
	if err := pg.AddChannelMember(sh, "general", "agent:coder"); err != nil {
		t.Fatalf("AddChannelMember: %v", err)
	}
	if err := pg.RemoveChannelMember(sh, "general", "agent:coder"); err != nil {
		t.Fatalf("RemoveChannelMember: %v", err)
	}
	assertOpsContain(t, stub.CallOps(),
		protocol.EndpointChannelCreate,
		protocol.EndpointChannelMemberAdd,
		protocol.EndpointChannelMemberRemove,
	)

	if got := channelDisplayNameWithAgents(dmResolved, []protocol.Agent{{Id: "coder", Name: "全栈工程师", Enabled: true}}); got != "全栈工程师" {
		t.Fatalf("coder DM display name = %q, want %q", got, "全栈工程师")
	}
}
