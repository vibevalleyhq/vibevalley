package channels

import (
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChannelLayoutFitsRichRepliesAndPanel(t *testing.T) {
	pg, sh, stub := newSeededChannelsHarness(t)
	first, last := int64(1), int64(2)
	chat := stub.bundle.Collab.Chat
	chat.Channels[0].Title = strings.Repeat("A very long title ", 16)
	chat.Channels[0].Read = &first
	chat.Channels[0].LastNumber = &last
	msg := chat.UserMentions[0].Message
	msg.Text = "A status update\n\n" + strings.Repeat("- another entry\n", 6)
	reply := msg
	reply.Id, reply.Text, reply.Number, reply.ReplyTo = "reply", "OK", last, &first
	chat.UserMentions = []protocol.UserMention{{Channel: "general", Message: msg}, {Channel: "general", Message: reply}}
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatal(err)
	}
	sh.Navigate(string(state.RouteChannels))
	tt := myui.NewTester(sh.View, 1280, 850)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	bounds := func(label string) myui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok || rect.W <= 0 || rect.H <= 0 {
			t.Fatalf("%s not visible: %+v", label, rect)
		}
		return rect
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	long := bounds("channel-msg-row-msg-1")
	short := bounds("channel-msg-row-reply")
	if long.H <= 120 || long.Y+long.H > short.Y || short.H >= long.H {
		t.Fatalf("rows must measure and stack: long=%+v short=%+v", long, short)
	}
	bounds("channel-quote-reply")
	if bounds("channel-options-toggle").X >= 1280 {
		t.Fatal("header overflowed")
	}
	click("channel-pins-toggle")
	assertOpsContain(t, stub.CallOps(), protocol.OpChannelPinList.ID())
	tt.Resize(860, 680)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("channel-sidebar"); ok {
		t.Fatal("narrow panel must leave room for the conversation")
	}
	composer := bounds("channel-composer-card")
	panel := bounds("channel-right-panel-" + string(ChannelPanelPins))
	if composer.W < 380 || composer.X+composer.W > panel.X || panel.X+panel.W > 860 {
		t.Fatalf("narrow panel covers composer: %+v %+v", composer, panel)
	}
	click("channel-panel-close")
	bounds("channel-sidebar")
	tt.Resize(1280, 850)
	tt.Frame()
	click("channel-search-toggle")
	pg.SearchQuery().Set("previous channel")
	tt.Frame()
	click("channel-item-release-ops")
	if pg.RightPanel() != ChannelPanelNone || pg.SearchQuery().Peek() != "" || pg.RightPanelOpenSig().Peek() {
		t.Fatal("panel state leaked across channels")
	}
	click("channel-tab-issues")
	if pg.Tab() != "issues" {
		t.Fatal("issues tab not selected")
	}
	click("channel-tab-chat")
	bounds("channel-composer")
}

func TestChannelContextUsesLocalCalendarAndAvailableMessages(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 1, 0, 0, time.Local)
	today, yesterday := now.UnixMilli(), now.Add(-2*time.Minute).UnixMilli()
	if dayHeading(now, today, today-1, true) != "" || dayHeading(now, today, yesterday, true) == "" || dayHeading(now, yesterday, 0, true) == dayHeading(now, today, 0, true) {
		t.Fatal("expected a single local date boundary at midnight")
	}
	first := int64(42)
	msgs := []protocol.ChatMessage{{Number: 43, ReplyTo: &first}}
	if replyPreviews(msgs)[first] != "" {
		t.Fatal("unloaded quote was populated")
	}
	msgs = append(msgs, protocol.ChatMessage{Number: first, Name: "Mori", Text: "One\n\ntwo"})
	if got := replyPreviews(msgs)[first]; got != "Mori · One two" {
		t.Fatalf("quote %q", got)
	}
}

func TestChannelFirstMessageToolbarFitsViewport(t *testing.T) {
	_, sh, stub := newSeededChannelsHarness(t)
	// With no day heading the first row has no space above it for a floating toolbar.
	stub.bundle.Collab.Chat.UserMentions[0].Message.At = 0
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatal(err)
	}
	sh.Navigate(string(state.RouteChannels))
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	check := func() {
		t.Helper()
		if err := tt.Hover("channel-msg-row-msg-1"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		list, ok := tt.Find("channel-messages")
		tools, shown := tt.Find("message-tools-msg-1")
		if !ok || !shown || tools.Empty() || list.Intersect(tools) != tools {
			t.Errorf("first message toolbar %+v clipped by viewport %+v", tools, list)
		}
	}
	check()
	click("channel-search-toggle")
	check()
	tt.Resize(920, 645)
	tt.Frame()
	check()
	click("msg-more-msg-1")
	if _, ok := tt.Find("msg-reply-msg-1"); !ok {
		t.Error("message menu did not open")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Errorf("untracked %v, static effects %v", tt.Untracked(), tt.StaticEffects())
	}
}
