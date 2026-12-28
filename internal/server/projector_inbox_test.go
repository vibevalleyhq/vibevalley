package server

import (
	"context"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestProjectorMentionsFollowReadCursorAndMessageChanges(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ch := app.router.d.projector.svcs.channel
	author := WithActor(ctx, ActorContext{UserID: "lin", DisplayName: "林夏", IsTeam: true})
	id, err := ch.Create(author, protocol.ChannelRequest{Name: "studio"})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ch.Send(author, protocol.SayRequest{Id: id, Text: "你好，@self @SELF 请看一下成片。"})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		app.Feed().FlushPendingSync(ctx)
		inbox := app.Feed().Inbox().Load().Data.Items
		mentions := app.Feed().Collab().Load().Data.Chat.UserMentions
		if len(inbox) != want || len(mentions) != want {
			t.Fatalf("want %d notifications, got inbox=%+v mentions=%+v", want, inbox, mentions)
		}
		if want == 0 {
			return
		}
		item := inbox[0]
		if item.Id != msg.Id || item.Kind != protocol.InboxKindMention || item.Who != "林夏" ||
			!strings.Contains(item.Words.Title, item.Who) || item.Target.Chat == nil || item.Target.Chat.Channel != id ||
			mentions[0].Message.Id != item.Id || mentions[0].Channel != id {
			t.Fatalf("inconsistent notification: %+v %+v", item, mentions)
		}
	}
	check(1)
	if err := ch.MarkRead(ctx, protocol.ChannelMarkReadInput{Id: id, Number: msg.Number}); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := ch.MarkUnread(ctx, protocol.ChannelMarkUnreadInput{Id: id, Number: msg.Number}); err != nil {
		t.Fatal(err)
	}
	check(1)
	if err := ch.ArchiveSet(author, protocol.OnSet{Id: id, On: true}); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := ch.ArchiveSet(author, protocol.OnSet{Id: id, On: false}); err != nil {
		t.Fatal(err)
	}
	check(1)
	if _, err := ch.MessageUpdate(author, protocol.MessageEdit{Id: msg.Id, Text: "info@self @agent:lin"}); err != nil {
		t.Fatal(err)
	}
	check(0)
	if _, err := ch.MessageUpdate(author, protocol.MessageEdit{Id: msg.Id, Text: "Please review @self."}); err != nil {
		t.Fatal(err)
	}
	check(1)
	if err := ch.MessageDelete(author, msg.Id); err != nil {
		t.Fatal(err)
	}
	check(0)
}

func TestProjectorMentionsRequireCurrentChannelAccess(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	p := app.router.d.projector
	ch := p.svcs.channel
	u, err := p.svcs.user.Create(ctx, protocol.UserCreateRequest{Handle: "mei", DisplayName: "小梅"})
	if err != nil {
		t.Fatal(err)
	}
	recipient := ActorContext{UserID: u.Id, IsTeam: true}
	id, err := ch.Create(ctx, protocol.ChannelRequest{Name: "design", Visibility: new(protocol.ChannelVisibilityPrivate), Members: []string{"@mei"}})
	if err != nil {
		t.Fatal(err)
	}
	root, err := ch.Send(ctx, protocol.SayRequest{Id: id, Text: "设计稿"})
	if err != nil {
		t.Fatal(err)
	}
	thread, err := ch.ThreadCreate(ctx, protocol.ChannelThreadCreateInput{Id: root.Id})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ch.Send(ctx, protocol.SayRequest{Id: thread, Text: "@mei 请过目"}); err != nil {
		t.Fatal(err)
	}
	check := func(caller ActorContext, want int) {
		t.Helper()
		mentions := p.BuildCollabSliceForActor(ctx, caller, 1).Chat.UserMentions
		inbox := p.BuildInboxSliceForActor(ctx, caller, 1).Items
		if len(mentions) != want || len(inbox) != want {
			t.Fatalf("caller %q want %d, got mentions=%+v inbox=%+v", caller.UserID, want, mentions, inbox)
		}
	}
	check(recipient, 1)
	check(SoloOwnerActor(), 0)
	if err := ch.MemberRemove(ctx, protocol.ChannelMemberRequest{Id: id, Participant: "@mei"}); err != nil {
		t.Fatal(err)
	}
	check(recipient, 0)
}

func TestProjectorMentionsRejectImpersonation(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := t.Context()
	ch := app.router.d.projector.svcs.channel
	author := WithActor(ctx, ActorContext{UserID: "lin", DisplayName: "林夏", IsTeam: true})
	for _, req := range []protocol.SayRequest{
		{Id: "general", Text: "@self", From: new(protocol.ParticipantUser("other"))},
		{Id: "general", Text: "@self", From: new(protocol.ParticipantAgent("other"))},
		{Id: "general", Text: "@self", FromName: new("other")},
	} {
		sent, e := ch.Send(author, req)
		if e != nil {
			t.Fatalf("expected forged From/FromName ignored and sent as caller: %v", e)
		}
		if sent.From != "user:lin" || sent.Name != "林夏" {
			t.Fatalf("forged sender was not ignored: from=%q name=%q", sent.From, sent.Name)
		}
	}
	original, e := ch.Send(author, protocol.SayRequest{Id: "general", Text: "@agent:review @user:self @self:other"})
	if e != nil {
		t.Fatal(e)
	}
	other := WithActor(ctx, ActorContext{UserID: "other", DisplayName: "Noah", IsTeam: true})
	if _, e := ch.MessageUpdate(other, protocol.MessageEdit{Id: original.Id, Text: "@self"}); e == nil || e.BizCode != protocol.BizCodeForbidden {
		t.Fatalf("third-party mention edit should be forbidden, got %v", e)
	}
	if len(app.Feed().Inbox().Load().Data.Items) != 0 || len(app.Feed().Collab().Load().Data.Chat.UserMentions) != 0 {
		t.Fatal("namespace or forged mention was projected")
	}
}
