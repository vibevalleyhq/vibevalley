package server

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestSidebarPreviewsRespectVisibilityAndOrder(t *testing.T) {
	ctx := t.Context()
	st, err := store.OpenStore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := kitcore.NewManualClock(1_735_000_000_000)
	var synced protocol.SliceMask
	st.SetOnDomainDirty(func(mask protocol.SliceMask, _ []protocol.DomainStampKind) { synced |= mask })
	svc := openChannelService(ctx, channelDeps{
		ChannelRepo: st.Channel, UserRepo: st.User, Clock: clock,
	})

	for _, id := range []string{"manual", "alpha", "beta", "archive"} {
		if err := st.Channel.CreateChannel(ctx, store.NewChannel{ID: id, Name: id, At: clock.NowMS()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		return st.Channel.PlaceChannelInTx(ctx, tx, "manual", 1)
	}); err != nil {
		t.Fatal(err)
	}
	send := func(id, body string) protocol.ChatMessage {
		t.Helper()
		clock.Advance(time.Second)
		msg, e := svc.Send(ctx, protocol.SayRequest{Id: id, Text: body})
		if e != nil {
			t.Fatal(e)
		}
		return msg
	}
	first := send("beta", "Original")
	send("alpha", "Next")
	last := send("beta", strings.Repeat("海", 300))
	send("archive", "Archived")
	if e := svc.ArchiveSet(ctx, protocol.OnSet{Id: "archive", On: true}); e != nil {
		t.Fatal(e)
	}
	hidden, e := svc.Create(ctx, protocol.ChannelRequest{Name: "private", Visibility: new(protocol.ChannelVisibilityPrivate)})
	if e != nil {
		t.Fatal(e)
	}
	root := send(hidden, "Private")
	thread, e := svc.ThreadCreate(ctx, protocol.ChannelThreadCreateInput{Id: root.Id})
	if e != nil {
		t.Fatal(e)
	}
	send(thread, "Private reply")

	viewer := ActorContext{UserID: "guest", IsTeam: true}
	list := func(want ...string) []protocol.Channel {
		t.Helper()
		rows := svc.ListForActor(ctx, viewer)
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.Id
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("visible channels %v, want %v", ids, want)
		}
		return rows
	}
	rows := list("general", "manual", "beta", "alpha", "archive")
	if rows[0].Last != nil || rows[1].Last != nil {
		t.Fatal("empty channels acquired previews")
	}
	want := protocol.ChannelLast{From: last.From, Name: last.Name, At: last.At, Text: strings.Repeat("海", 240)}
	if got := rows[2].Last; got == nil || *got != want {
		t.Fatalf("latest preview = %+v, want %+v", got, want)
	}

	synced = 0
	if _, e := svc.MessageUpdate(ctx, protocol.MessageEdit{Id: last.Id, Text: "Changed"}); e != nil {
		t.Fatal(e)
	}
	rows = list("general", "manual", "beta", "alpha", "archive")
	if got := rows[2].Last; got == nil || got.Text != "Changed" || synced&protocol.SliceMaskCollab == 0 {
		t.Fatalf("edit did not refresh preview: %+v, mask %v", got, synced)
	}

	synced = 0
	if e := svc.MessageDelete(ctx, last.Id); e != nil {
		t.Fatal(e)
	}
	rows = list("general", "manual", "alpha", "beta", "archive")
	if got := rows[3].Last; got == nil || got.Text != first.Text || got.At != first.At || synced&protocol.SliceMaskCollab == 0 {
		t.Fatalf("delete did not restore previous preview: %+v, mask %v", got, synced)
	}
	if e := svc.MessageDelete(ctx, first.Id); e != nil {
		t.Fatal(e)
	}
	rows = list("general", "manual", "alpha", "beta", "archive")
	if rows[3].Last != nil || rows[3].LastNumber == nil || *rows[3].LastNumber != last.Number {
		t.Fatalf("deleted messages leaked into preview or changed sequence: %+v", rows[3])
	}
}

func TestTeamMessageChangesPreserveMentionAccess(t *testing.T) {
	ctx := t.Context()
	st, err := store.OpenStore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := openChannelService(ctx, channelDeps{
		ChannelRepo: st.Channel, UserRepo: st.User,
		ResolveHandle: func(_ context.Context, handle string) (*store.UserRow, error) {
			if handle == "mei" {
				return &store.UserRow{ID: "mei", DisplayName: "Mei"}, nil
			}
			return nil, nil
		},
	})
	lin := ActorContext{UserID: "lin", DisplayName: "Lin", IsTeam: true}
	mei := ActorContext{UserID: "mei", DisplayName: "Mei", IsTeam: true}
	author, reader := WithActor(ctx, lin), WithActor(ctx, mei)
	id, e := svc.Create(author, protocol.ChannelRequest{
		Name: "design", Visibility: new(protocol.ChannelVisibilityPrivate), Members: []string{"user:mei"},
	})
	if e != nil {
		t.Fatal(e)
	}
	msg, e := svc.Send(author, protocol.SayRequest{Id: id, Text: "For @mei"})
	if e != nil {
		t.Fatal(e)
	}
	forbidden := func(action string, e *protocol.ApiError) {
		t.Helper()
		if e == nil || e.BizCode != protocol.BizCodeForbidden {
			t.Errorf("%s: want forbidden, got %v", action, e)
		}
	}
	_, e = svc.MessageUpdate(reader, protocol.MessageEdit{Id: msg.Id, Text: "No mention"})
	forbidden("another member removes a mention", e)
	sent, e := svc.Send(author, protocol.SayRequest{Id: id, Text: "OK", From: new(mei.ParticipantID())})
	if e != nil {
		t.Fatalf("expected server to ignore spoofable From and send as author: %v", e)
	}
	if sent.From != lin.ParticipantString() {
		t.Fatalf("expected spoofed From to be ignored (got %q, want %q)", sent.From, lin.ParticipantString())
	}

	lin.DisplayName = "Lin Zhang"
	author = WithActor(ctx, lin)
	if _, e = svc.MessageUpdate(author, protocol.MessageEdit{Id: msg.Id, Text: "Edited for @mei"}); e != nil {
		t.Errorf("same author after a display name change: %v", e)
	}
	if e = svc.MemberRemove(reader, protocol.ChannelMemberRequest{Id: id, Participant: "user:lin"}); e != nil {
		t.Fatal(e)
	}
	_, e = svc.MessageUpdate(author, protocol.MessageEdit{Id: msg.Id, Text: "Edited after leaving"})
	forbidden("former member edits", e)
	forbidden("former member deletes", svc.MessageDelete(author, msg.Id))

	got := svc.ChatForActor(reader, mei).UserMentions
	if len(got) != 1 || got[0].Message.Id != msg.Id || got[0].Message.Text != "Edited for @mei" {
		t.Errorf("unexpected mentions after rejected writes: %+v", got)
	}
}
