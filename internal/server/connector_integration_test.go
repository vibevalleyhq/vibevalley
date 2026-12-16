package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
)

func TestWeixinConnectorServerIntegration(t *testing.T) {
	t.Parallel()
	var (
		mu          sync.Mutex
		updateCalls int
		sentTexts   []string
		srvURL      string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ilink/bot/get_bot_qrcode":
			_, _ = w.Write([]byte(`{"qrcode":"integ-qr","qrcode_img_content":"https://liteapp.weixin.qq.com/q/integ-qr"}`))
		case "/ilink/bot/get_qrcode_status":
			resp, _ := json.Marshal(map[string]string{
				"status":        "confirmed",
				"bot_token":     "wx-integ-token",
				"ilink_bot_id":  "bot@im.bot",
				"baseurl":       srvURL,
				"ilink_user_id": "wx-user-1",
			})
			_, _ = w.Write(resp)
		case "/ilink/bot/getupdates":
			mu.Lock()
			updateCalls++
			call := updateCalls
			mu.Unlock()
			if call == 1 {
				// Deliver duplicate ext_id across 2 messages in same batch? Keep distinct polls to test SendKey dedup too.
				_, _ = w.Write([]byte(`{
					"ret": 0,
					"get_updates_buf": "c1",
					"msgs": [{
						"message_id": "wx-in-1",
						"from_user_id": "wx-user-1",
						"message_type": 1,
						"context_token": "ctx-integ-1",
						"item_list": [{"type": 1, "text_item": {"text": "来自微信的消息"}}]
					}]
				}`))
				return
			}
			select {
			case <-r.Context().Done():
			case <-time.After(150 * time.Millisecond):
				_, _ = w.Write([]byte(`{"ret":0,"get_updates_buf":"c1","msgs":[]}`))
			}
		case "/ilink/bot/sendmessage":
			raw, _ := io.ReadAll(r.Body)
			var payload struct {
				Msg struct {
					ItemList []struct {
						TextItem struct {
							Text string `json:"text"`
						} `json:"text_item"`
					} `json:"item_list"`
				} `json:"msg"`
			}
			_ = json.Unmarshal(raw, &payload)
			if len(payload.Msg.ItemList) > 0 {
				mu.Lock()
				sentTexts = append(sentTexts, payload.Msg.ItemList[0].TextItem.Text)
				mu.Unlock()
			}
			_, _ = w.Write([]byte(`{"ret":0,"message_id":"wx-out-1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	srvURL = srv.URL
	defer srv.Close()

	ctx := context.Background()
	cfg := ConfigForTest(t.TempDir())
	app, err := CreateAppWithOverrides(ctx, cfg, TestOverrides{
		ConnectorOptions: &svcconnector.ConnectorOptions{
			WeixinBaseURL: srv.URL,
			Moment:        200 * time.Millisecond,
			Reconnect:     40 * time.Millisecond,
			RetryFirst:    40 * time.Millisecond,
			RetryMost:     160 * time.Millisecond,
			OutboxPoll:    80 * time.Millisecond,
		},
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// Initial StateFeed CollabSlice must publish all connector statuses including weixin.
	collab := app.Feed().Bundle().Collab
	if len(collab.Connectors) != len(protocol.AllConnectorIDs) {
		t.Fatalf("expected initial CollabSlice connectors, got %+v", collab)
	}

	// Trigger connector.login via RPC.
	if _, apiErr := gateway.InvokeTyped[protocol.ConnectorLoginInput, protocol.ConnectorStatus](
		ctx, app.InProc(), protocol.EndpointConnectorLogin.Op(), protocol.ConnectorLoginInput{Id: string(protocol.ConnectorIDWeixin)},
	); apiErr != nil {
		t.Fatalf("connector.login: %v", apiErr)
	}

	// Wait for Weixin connected + inbound message posted to #general + no echo back to WeChat.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		msgs, _ := gateway.InvokeTyped[protocol.ChannelMessageListInput, []protocol.ChatMessage](
			ctx, app.InProc(), protocol.EndpointChannelMessageList.Op(), protocol.ChannelMessageListInput{Id: "general"},
		)
		col := app.Feed().Bundle().Collab
		connected := false
		for _, cs := range col.Connectors {
			if cs.Id == protocol.ConnectorIDWeixin && cs.State == protocol.ConnectorStateConnected {
				connected = true
			}
		}
		if connected && len(msgs) == 1 && msgs[0].Text == "来自微信的消息" {
			// Verify SendKey idempotency on replay of the exact same SendKey.
			if msgs[0].SendKey == nil || !strings.HasPrefix(*msgs[0].SendKey, "conn:weixin:") {
				t.Fatalf("expected conn:weixin SendKey on inbound message, got %+v", msgs[0].SendKey)
			}
			if _, apiErr := gateway.InvokeTyped[protocol.SayRequest, struct{}](
				ctx, app.InProc(), protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
					Id:      "general",
					Text:    "来自微信的消息",
					SendKey: msgs[0].SendKey,
				},
			); apiErr != nil {
				t.Fatalf("idempotent channel.message.send replay: %v", apiErr)
			}
			msgsAfter, _ := gateway.InvokeTyped[protocol.ChannelMessageListInput, []protocol.ChatMessage](
				ctx, app.InProc(), protocol.EndpointChannelMessageList.Op(), protocol.ChannelMessageListInput{Id: "general"},
			)
			if len(msgsAfter) != 1 || msgsAfter[0].Id != msgs[0].Id {
				t.Fatalf("expected idempotent replay to keep single message %q, got %+v", msgs[0].Id, msgsAfter)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	mu.Lock()
	echoCount := len(sentTexts)
	mu.Unlock()
	if echoCount != 0 {
		t.Fatalf("expected zero echo sends back to WeChat, got %v", sentTexts)
	}

	// Send a message in #general and verify it pushes out to WeChat.
	if _, apiErr := gateway.InvokeTyped[protocol.SayRequest, protocol.ChatMessage](
		ctx, app.InProc(), protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{Id: "general", Text: "来自桌面端的回复"},
	); apiErr != nil {
		t.Fatalf("channel.message.send: %v", apiErr)
	}

	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(sentTexts)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(sentTexts) != 1 || sentTexts[0] != "来自桌面端的回复" {
		mu.Unlock()
		t.Fatalf("expected outbound WeChat text '来自桌面端的回复', got %v", sentTexts)
	}
	mu.Unlock()

	// Logout disconnects cleanly.
	outSt, apiErr := gateway.InvokeTyped[protocol.ConnectorLogoutInput, protocol.ConnectorStatus](
		ctx, app.InProc(), protocol.EndpointConnectorLogout.Op(), protocol.ConnectorLogoutInput{Id: string(protocol.ConnectorIDWeixin)},
	)
	if apiErr != nil || outSt.State != protocol.ConnectorStateOff {
		t.Fatalf("expected Off after logout, got %+v (err=%v)", outSt, apiErr)
	}
}

func TestConnectorOutboxClearAndAutoDropSetting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app, err := CreateAppWithOverrides(ctx, ConfigForTest(t.TempDir()), TestOverrides{})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	now := time.Now().UnixMilli()
	for i := range 5 {
		msgID := fmt.Sprintf("backlog-%d", i+1)
		if err := app.store.SQL.Connector.AddOutgoing(ctx, protocol.ConnectorIDWeixin, msgID, []string{"text-" + msgID}, now-int64(5-i)*1000); err != nil {
			t.Fatalf("AddOutgoing %d: %v", i, err)
		}
	}

	// Enable auto-drop with MaxPending=2 -> immediately prunes 5 down to 2 and persists in settings.
	cfg := protocol.ConnectorOutboxSettings{
		AutoDropExcess: true,
		MaxPending:     2,
		MaxAgeHours:    24,
	}
	updated, apiErr := gateway.InvokeTyped[protocol.SettingsUpdate, protocol.SettingsStatus](
		ctx, app.InProc(), protocol.EndpointSettingUpdate.Op(), protocol.SettingsUpdate{
			ConnectorOutbox: &cfg,
		},
	)
	if apiErr != nil {
		t.Fatalf("setting.update: %v", apiErr)
	}
	if !updated.ConnectorOutbox.AutoDropExcess || updated.ConnectorOutbox.MaxPending != 2 {
		t.Fatalf("expected persisted ConnectorOutbox={true,2}, got %+v", updated.ConnectorOutbox)
	}
	pending, err := app.store.SQL.Connector.CountPending(ctx, protocol.ConnectorIDWeixin)
	if err != nil || pending != 2 {
		t.Fatalf("expected auto-drop to prune pending to 2, got %d (err=%v)", pending, err)
	}

	// Explicit connector.outbox.clear drops the remaining 2 rows.
	cleared, apiErr := gateway.InvokeTyped[protocol.ConnectorOutboxClearInput, protocol.ConnectorOutboxClearResult](
		ctx, app.InProc(), protocol.EndpointConnectorOutboxClear.Op(), protocol.ConnectorOutboxClearInput{
			Id: string(protocol.ConnectorIDWeixin),
		},
	)
	if apiErr != nil {
		t.Fatalf("connector.outbox.clear: %v", apiErr)
	}
	if cleared.Dropped != 2 || cleared.Pending != 0 {
		t.Fatalf("expected {Dropped:2, Pending:0}, got %+v", cleared)
	}
}
