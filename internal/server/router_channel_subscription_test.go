package server

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

func TestTeamChannelSubscriptionsUseCurrentAccess(t *testing.T) {
	for _, sub := range []protocol.SubscriptionId{protocol.SubscriptionChannelFollow, protocol.SubscriptionChannelReports} {
		t.Run(sub.Name(), func(t *testing.T) {
			ctx := t.Context()
			cfg := ConfigForTest(t.TempDir())
			cfg.TeamMode = true
			cfg.FakeMode = true
			app, err := CreateAppWithOverrides(ctx, cfg, TestOverrides{SkipHomeLock: true})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = app.Close(ctx) }()
			ch := app.router.d.channel
			user, apiErr := app.router.d.user.Create(ctx, protocol.UserCreateRequest{Handle: "mei", DisplayName: "Mei"})
			if apiErr != nil {
				t.Fatal(apiErr)
			}
			viewer := gateway.TeamUserContext(gateway.UserTokenIdentity{
				UserID: user.Id, Handle: user.Handle, DisplayName: user.DisplayName, Role: user.Role,
			})
			private, apiErr := ch.Create(ctx, protocol.ChannelRequest{Name: "private", Visibility: new(protocol.ChannelVisibilityPrivate)})
			if apiErr != nil {
				t.Fatal(apiErr)
			}
			send := func(from context.Context, id, text string) protocol.ChatMessage {
				t.Helper()
				msg, e := ch.Send(from, protocol.SayRequest{Id: id, Text: text})
				if e != nil {
					t.Fatal(e)
				}
				return msg
			}
			author := actor.With(ctx, actor.Context{UserID: "lin", DisplayName: "Lin", IsTeam: true})
			send(author, "general", "@self owner notification")
			mine := send(author, "general", "@mei user notification")
			send(ctx, private, "private preview")
			target, err := json.Marshal(subFilterPayload{ChannelID: private})
			if err != nil {
				t.Fatal(err)
			}
			if _, stop, e := app.Server().Subscribe(ctx, viewer, sub.Name(), target); e == nil || e.BizCode != protocol.BizCodeForbidden {
				if stop != nil {
					stop()
				}
				t.Fatalf("private subscription should be forbidden, got %v", e)
			}
			next := func(events <-chan gateway.LiveEvent) (json.RawMessage, bool) {
				t.Helper()
				select {
				case ev, ok := <-events:
					return ev.Data, ok
				case <-time.After(5 * time.Second):
					t.Fatal("subscription did not update")
					return nil, false
				}
			}
			all, cancelAll, apiErr := app.Server().Subscribe(ctx, viewer, sub.Name(), json.RawMessage("{}"))
			if apiErr != nil {
				t.Fatal(apiErr)
			}
			defer cancelAll()
			data, ok := next(all)
			var snapshot protocol.CollabSlice
			if !ok || json.Unmarshal(data, &snapshot) != nil || snapshot.Chat == nil {
				t.Fatalf("invalid subscription event %s", data)
			}
			if bytes.Contains(data, []byte(private)) || bytes.Contains(data, []byte("private preview")) ||
				len(snapshot.Chat.UserMentions) != 1 || snapshot.Chat.UserMentions[0].Message.Id != mine.Id {
				t.Fatalf("received another user's channel or mention: %s", data)
			}
			member := protocol.ChannelMemberRequest{Id: private, Participant: "@mei"}
			if e := ch.MemberAdd(ctx, member); e != nil {
				t.Fatal(e)
			}
			if data, ok = next(all); !ok || !bytes.Contains(data, []byte("private preview")) {
				t.Fatalf("updated full subscription missing authorized preview: %s", data)
			}
			direct, cancelDirect, apiErr := app.Server().Subscribe(ctx, viewer, sub.Name(), target)
			if apiErr != nil {
				t.Fatal(apiErr)
			}
			defer cancelDirect()
			data, ok = next(direct)
			var channel protocol.Channel
			if !ok || json.Unmarshal(data, &channel) != nil || channel.Id != private || channel.Last == nil || channel.Last.Text != "private preview" {
				t.Fatalf("missing authorized preview: %s", data)
			}
			if e := ch.MemberRemove(ctx, member); e != nil {
				t.Fatal(e)
			}
			send(ctx, private, "later private message")
			if data, ok = next(all); !ok || bytes.Contains(data, []byte(private)) || bytes.Contains(data, []byte("private preview")) || bytes.Contains(data, []byte("later private message")) {
				t.Fatalf("unexpected full subscription after removal: %s", data)
			}
			if data, ok := next(direct); ok {
				t.Fatalf("subscription remained open after removal: %s", data)
			}
		})
	}
}
