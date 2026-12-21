package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func testChannelUI(t *testing.T, sh *state.App) (*myui.Tester, func(string)) {
	t.Helper()
	sh.SetLocale(protocol.LocaleZh)
	sh.Navigate(string(state.RouteChannels))
	tt := myui.NewTester(sh.View, 1440, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	return tt, func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
}

func TestChannelDirectOrGroupCreation(t *testing.T) {
	for _, group := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%v", group), func(t *testing.T) {
			pg, s, tr := newSeededChannelsHarness(t)
			var created protocol.ChannelRequest
			tr.callFn = func(op string, in json.RawMessage) (bridge.CallReply, error) {
				switch op {
				case protocol.OpAgentList.Op():
					mkAg := func(id, name string) protocol.Agent {
						return protocol.Agent{
							Id: id, Name: name, Enabled: true,
							Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged,
							PersonaMode: protocol.PersonaModeAppend,
							Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
						}
					}
					raw, _ := json.Marshal([]protocol.Agent{mkAg("he", "小何"), mkAg("han", "小韩")})
					return bridge.CallReply{Payload: raw}, nil
				case protocol.OpChannelDirectCreate.Op():
					return bridge.CallReply{Payload: json.RawMessage(`"dm-he"`)}, nil
				case protocol.OpChannelCreate.Op():
					if err := json.Unmarshal(in, &created); err != nil {
						t.Fatal(err)
					}
				}
				return bridge.CallReply{}, nil
			}
			tt, click := testChannelUI(t, s)
			waitForChannelsAsync(t, tt, func() bool {
				return len(pg.availableChannelAgents(pg.getExtra())) >= 3
			})
			click("channel-new-toggle")
			click("channel-create-member-he")
			if !tt.HasText(fmt.Sprintf(locales.ChannelsChatPrivatelyWith(), "小何")) {
				t.Fatal("direct action missing")
			}
			if group {
				click("channel-create-member-han")
				if !tt.HasText(locales.ChannelsNameGroupHint()) {
					t.Fatal("no group name hint")
				}
				click("channel-create-submit")
				if slices.Contains(tr.CallOps(), protocol.OpChannelCreate.Op()) {
					t.Fatal("created unnamed group")
				}
				click("channel-create-name")
				tt.Type("讨论")
				tt.Frame()
				if tt.HasText(locales.ChannelsNameGroupHint()) || !tt.HasText(locales.ChannelsCreate()) {
					t.Fatal("creation button did not update")
				}
				click("channel-create-submit")
				if created.Name != "讨论" || !slices.Equal(created.Members, []string{"agent:he", "agent:han"}) {
					t.Fatalf("wrong group %+v", created)
				}
			} else {
				click("channel-create-submit")
				if pg.SelectedChannel() != "dm-he" || created.Name != "" {
					t.Fatal("not routed to DM")
				}
			}
		})
	}
}

func TestChannelCompletionPreservesUnicodeAndFocus(t *testing.T) {
	for _, body := range []string{"麻烦看看", "hello", "🌱 任务"} {
		t.Run(body, func(t *testing.T) {
			pg, s, _ := newSeededChannelsHarness(t)
			tt, click := testChannelUI(t, s)
			click("channel-composer-mention")
			tt.Type("全")
			if got := pg.ChannelDraft.Peek(); got != "@全" || !tt.Focused("channel-composer-input") {
				t.Fatalf("mention draft %q", got)
			}
			click("composer-ac-0")
			tt.Type(body + " #")
			tt.Frame()
			click("composer-ac-0")
			if got := pg.ChannelDraft.Peek(); got != "@全能主助手 "+body+" #1 " {
				t.Fatalf("wrong completion %q", got)
			}
		})
	}
}

func TestChannelDeliveryRecovery(t *testing.T) {
	for _, refresh := range []bool{true, false} {
		t.Run(fmt.Sprintf("refresh=%v", refresh), func(t *testing.T) {
			pg, s, tr := newSeededChannelsHarness(t)
			var keys []string
			tr.callFn = func(op string, b json.RawMessage) (bridge.CallReply, error) {
				if op == protocol.OpChannelMessageSend.Op() {
					var req protocol.SayRequest
					if json.Unmarshal(b, &req) != nil || req.SendKey == nil {
						t.Fatal("missing key")
					}
					keys = append(keys, *req.SendKey)
					if len(keys) == 1 {
						return bridge.CallReply{}, context.DeadlineExceeded
					}
				}
				if op == protocol.OpChannelMessageList.Op() && len(keys) > 0 && refresh {
					data, _ := json.Marshal([]protocol.ChatMessage{{Channel: "general", Id: "sent", Number: 2, Kind: protocol.MessageKindChat, Actor: protocol.Actor{Kind: protocol.ActorKindUser}, SendKey: &keys[0], Text: "ok"}})
					return bridge.CallReply{Payload: data}, nil
				}
				return bridge.CallReply{}, nil
			}
			tt, click := testChannelUI(t, s)
			click("channel-composer-input")
			tt.Type("ok")
			click("Send")
			if !tt.HasText(locales.ChannelsCheckDelivery()) || pg.ChannelDraft.Peek() != "ok" {
				t.Fatal("missing timeout feedback or draft")
			}
			click("channel-pins-toggle")
			click("channel-panel-close")
			if refresh {
				pg.LocalMessages["general"] = []LocalChatMessage{{ID: "different", Body: "ok", Optimistic: true}, {ID: keys[0], Body: "local text", Optimistic: true}}
				click("channel-delivery-refresh")
				if got := pg.LocalMessages["general"]; len(got) != 1 || got[0].ID != "different" {
					t.Fatalf("matched on text instead of send key: %+v", got)
				}
				if len(keys) != 1 {
					t.Fatal("refresh sent a duplicate")
				}
			} else {
				click("channel-delivery-retry")
				if len(keys) != 2 || keys[0] != keys[1] {
					t.Fatalf("bad retry %v", keys)
				}
			}
			if _, ok := tt.Find("channel-delivery-error"); ok || pg.ChannelDraft.Peek() != "" {
				t.Fatalf("acknowledgement did not settle: %s %v %v %v", pg.ChannelDraft.Peek(), tr.CallOps(), pg.getExtra().channelMessages, pg.getExtra().deliveryError)
			}
		})
	}
}

func TestChannelThreadPreviewAndPanelNotices(t *testing.T) {
	_, s, tr := newSeededChannelsHarness(t)
	tt, click := testChannelUI(t, s)
	open := func() {
		if err := tt.Hover("channel-msg-row-msg-1"); err != nil {
			t.Fatal(err)
		}
		click("msg-thread-msg-1")
	}
	open()
	click("channel-panel-close")
	if slices.Contains(tr.CallOps(), protocol.OpChannelThreadCreate.Op()) {
		t.Fatal("preview created a thread")
	}
	open()
	click("channel-thread-reply-input")
	tt.Type("reply")
	click("channel-thread-reply-send")
	ops := strings.Join(tr.CallOps(), ",")
	if strings.Count(ops, protocol.OpChannelThreadCreate.Op()) != 1 || strings.Count(ops, protocol.OpChannelMessageSend.Op()) != 1 {
		t.Fatal(ops)
	}
	click("channel-panel-close")
	click("channel-pins-toggle")
	if !tt.HasText(locales.ChannelsNoticePinsRefreshed()) {
		t.Fatal("missing pins notice")
	}
	click("channel-pins-back-btn")
	click("channel-search-toggle")
	if tt.HasText(locales.ChannelsNoticePinsRefreshed()) {
		t.Fatal("stale notice in search")
	}
	click("channel-panel-close")
	click("channel-options-toggle")
	tt.Resize(920, 645)
	tt.Frame()
	if !tt.HasText(locales.ChannelsNameAndDescription()) {
		t.Fatal("save scope missing")
	}
	click("panel-notify-none")
	if notice, ok := tt.Find("channel-panel-notice"); !ok || notice.Y+notice.H > 645 || !tt.HasText(locales.ChannelsNoticeNotifyLevel()+locales.CommonMute()) {
		t.Fatal("missing notify feedback")
	}
	click("channel-panel-close")
}

func TestChannelTasksOnlyRenderActiveServerRecords(t *testing.T) {
	_, s, tr := newSeededChannelsHarness(t)
	tt, click := testChannelUI(t, s)
	click("channel-tab-crons")
	if _, ok := tt.Find("channel-crons-empty"); !ok || tt.HasText(locales.ChannelsDailyEngineeringDigest()) {
		t.Fatal("fake schedule")
	}
	for _, op := range []protocol.EndpointId{protocol.OpCronUpdate.ID(), protocol.OpCronDelete.ID()} {
		if slices.Contains(tr.CallOps(), op.Op()) {
			t.Fatal(op)
		}
	}
	for status, label := range map[bridge.ConnectionStatus]string{bridge.ConnBooting: "channel-crons-loading", bridge.ConnFailed: "channel-crons-unavailable"} {
		s.Bridge.SetStatus(status, "")
		s.Bump()
		tt.Frame()
		if _, ok := tt.Find(label); !ok {
			t.Fatal(label)
		}
	}
	s.Bridge.SetStatus(bridge.ConnReady, "")
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{Ops: protocol.OpsSlice{Seq: 8, Crons: []protocol.CronView{{Id: "server", Name: "server", Channel: "general"}, {Id: "other", Name: "other", Channel: "release-ops"}}}})
	s.Bump()
	tt.Frame()
	if _, ok := tt.Find("cron-delete-other"); ok {
		t.Fatal("another channel's task leaked")
	}
	click("cron-toggle-server")
	assertOpsContain(t, tr.CallOps(), protocol.OpCronUpdate.ID())
}
