package connector

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

func TestWeixinDecodingInboundFailuresAndSplitting(t *testing.T) {
	page := `{"ret":0,"get_updates_buf":"b2","msgs":[
		{"message_id":7445566778899001122,"from_user_id":"u@im.wechat","message_type":1,"context_token":"ctx-1",
		 "item_list":[{"type":1,"text_item":{"text":" 看看 "}},{"type":4,"file_item":{"file_name":"a.pdf"}},
		              {"type":1,"ref_msg":{"svr_id":7445566778899001100}}]},
		{"message_id":"2","from_user_id":"bot","message_type":2,"item_list":[{"type":1,"text_item":{"text":"echo"}}]},
		{"message_id":"3","from_user_id":"u@im.wechat","group_id":"g1","item_list":[{"type":1,"text_item":{"text":"grp"}}]}
	]}`
	var updates weixinUpdatesResp
	if err := json.Unmarshal([]byte(page), &updates); err != nil {
		t.Fatalf("unmarshal updates: %v", err)
	}
	inbound := weixinInboundOf(&updates)
	if len(inbound) != 1 {
		t.Fatalf("expected 1 inbound message (filtering echo and group), got %+v", inbound)
	}
	got := inbound[0]
	if got.ID != "7445566778899001122" || got.From != "u@im.wechat" || got.Reply != "ctx-1" || got.Quoted != "7445566778899001100" {
		t.Fatalf("unexpected inbound metadata: %+v", got)
	}
	if !strings.Contains(got.Text, "看看") || !strings.Contains(got.Text, "[文件：a.pdf]") {
		t.Fatalf("unexpected inbound text: %q", got.Text)
	}

	var sent weixinSendResp
	if err := json.Unmarshal([]byte(`{"ret":0,"message_id":7445566778899001234}`), &sent); err != nil {
		t.Fatalf("unmarshal send resp: %v", err)
	}
	if string(sent.MessageID) != "7445566778899001234" {
		t.Fatalf("64-bit vendor id lost precision: got %q", sent.MessageID)
	}

	var bad vendorID
	if err := json.Unmarshal([]byte(`{"id":1}`), &bad); err == nil {
		t.Fatalf("expected object vendor id to fail")
	}

	if f := weixinHTTPFailure("sendmessage", 401, nil); f.Kind != connectorFailedStale {
		t.Fatalf("expected 401 -> Stale, got %v", f.Kind)
	}
	if f := weixinHTTPFailure("sendmessage", 429, nil); f.Kind != connectorFailedRestricted {
		t.Fatalf("expected 429 -> Restricted, got %v", f.Kind)
	}
	if f := weixinHTTPFailure("sendmessage", 400, []byte(`{"ret":-2,"errmsg":"window closed"}`)); f.Kind != connectorFailedRestricted {
		t.Fatalf("expected ret -2 -> Restricted, got %v", f.Kind)
	}
	if f := weixinHTTPFailure("getupdates", 403, []byte(`{"errcode":-14,"errmsg":"session expired"}`)); f.Kind != connectorFailedStale {
		t.Fatalf("expected errcode -14 -> Stale, got %v", f.Kind)
	}

	keys := weixinKeys{Token: "super-secret-bot-token-xyz", BotID: "bot@im.bot", BaseURL: "https://example.invalid"}
	if strings.Contains(keys.String(), "super-secret-bot-token-xyz") {
		t.Fatalf("weixinKeys.String() leaked token: %s", keys.String())
	}

	longText := "第一段内容需要保留在一起。\n\n第二段内容也很长，用于验证在段落或换行处拆分消息。"
	pieces := splitConnectorText(longText, 22)
	if len(pieces) < 2 {
		t.Fatalf("expected split into multiple pieces, got %v", pieces)
	}
	for _, p := range pieces {
		if utf16Len(p) > 22 {
			t.Fatalf("piece exceeds UTF-16 limit 22: %q (%d)", p, utf16Len(p))
		}
	}
}

type fakeConnectorHost struct {
	mu       sync.Mutex
	inbound  []InboundDispatch
	channels map[string]string
}

func (h *fakeConnectorHost) ChannelName(_ context.Context, channelID *string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := "general"
	if channelID != nil && *channelID != "" {
		id = *channelID
	}
	if name, ok := h.channels[id]; ok {
		return name
	}
	return id
}

func (h *fakeConnectorHost) ChannelExists(_ context.Context, channelID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if channelID == "general" {
		return true
	}
	_, ok := h.channels[channelID]
	return ok
}

func (h *fakeConnectorHost) HandleInbound(_ context.Context, req InboundDispatch) (string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.inbound = append(h.inbound, req)
	return "msg-" + req.InboundID, "", nil
}

func TestWeixinConnectorEndToEndMockILink(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	sqlSvc, err := store.OpenStore(ctx, home)
	if err != nil {
		t.Fatalf("open storesql: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	clock := core.NewManualClock(1_735_000_000_000)
	tasks := core.NewTaskGroup(ctx)
	t.Cleanup(func() { tasks.Shutdown(2 * time.Second) })

	type capturedSend struct {
		Auth         string
		AppID        string
		ClientVer    string
		WechatUIN    string
		ToUserID     string
		Text         string
		ContextToken string
	}

	var (
		mu              sync.Mutex
		qrPolls         int
		seenVerifyCodes []string
		updateCalls     int
		sends           []capturedSend
		sendMode        = "restricted-once"
	)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ilink/bot/get_bot_qrcode":
			_, _ = w.Write([]byte(`{"qrcode":"qr-tok-1","qrcode_img_content":"https://liteapp.weixin.qq.com/q/qr-tok-1"}`))
		case "/ilink/bot/get_qrcode_status":
			vc := r.URL.Query().Get("verify_code")
			mu.Lock()
			qrPolls++
			poll := qrPolls
			if vc != "" {
				seenVerifyCodes = append(seenVerifyCodes, vc)
			}
			mu.Unlock()
			switch {
			case poll == 1:
				_, _ = w.Write([]byte(`{"status":"scaned"}`))
			case vc == "":
				_, _ = w.Write([]byte(`{"status":"need_verifycode"}`))
			default:
				resp, _ := json.Marshal(weixinQRStatusResp{
					Status:      "confirmed",
					BotToken:    "wx-bot-secret-token",
					ILinkBotID:  "bot@im.bot",
					BaseURL:     srvURL,
					ILinkUserID: "user-1@im.wechat",
				})
				_, _ = w.Write(resp)
			}
		case "/ilink/bot/getupdates":
			mu.Lock()
			updateCalls++
			call := updateCalls
			mu.Unlock()
			if call == 1 {
				_, _ = w.Write([]byte(`{
					"ret": 0,
					"get_updates_buf": "cur-1",
					"msgs": [{
						"message_id": 7445566778899001122,
						"from_user_id": "user-1@im.wechat",
						"message_type": 1,
						"context_token": "ctx-reply-99",
						"item_list": [{"type": 1, "text_item": {"text": "你好，帮忙看下构建"}}]
					}]
				}`))
				return
			}
			select {
			case <-r.Context().Done():
			case <-time.After(200 * time.Millisecond):
				_, _ = w.Write([]byte(`{"ret":0,"get_updates_buf":"cur-1","msgs":[]}`))
			}
		case "/ilink/bot/sendmessage":
			raw, _ := io.ReadAll(r.Body)
			var req weixinSendReq
			_ = json.Unmarshal(raw, &req)
			text := ""
			if len(req.Msg.ItemList) > 0 {
				text = req.Msg.ItemList[0].TextItem.Text
			}
			mu.Lock()
			mode := sendMode
			if mode == "restricted-once" {
				sendMode = "ok"
				mu.Unlock()
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"ret":-2,"errmsg":"rate limit"}`))
				return
			}
			if mode == "stale" {
				mu.Unlock()
				_, _ = w.Write([]byte(`{"ret":-14,"errmsg":"token expired"}`))
				return
			}
			sends = append(sends, capturedSend{
				Auth:         r.Header.Get("Authorization"),
				AppID:        r.Header.Get("iLink-App-Id"),
				ClientVer:    r.Header.Get("iLink-App-ClientVersion"),
				WechatUIN:    r.Header.Get("X-WECHAT-UIN"),
				ToUserID:     req.Msg.ToUserID,
				Text:         text,
				ContextToken: req.Msg.ContextToken,
			})
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ret":0,"message_id":7445566778899001234}`))
		default:
			http.NotFound(w, r)
		}
	}))
	srvURL = srv.URL
	defer srv.Close()

	changeCh := make(chan struct{}, 32)
	notifyCollab := func(mask protocol.SliceMask) {
		if mask&protocol.SliceMaskCollab == 0 {
			return
		}
		select {
		case changeCh <- struct{}{}:
		default:
		}
	}
	sqlSvc.SetOnDomainDirty(func(mask protocol.SliceMask, _ []protocol.DomainStampKind) {
		notifyCollab(mask)
	})
	host := &fakeConnectorHost{channels: map[string]string{"general": "general", "ch-eng": "engineering"}}
	svc := New(Deps{
		Repo:  sqlSvc.Connector,
		Clock: clock,
		Tasks: tasks,
		Options: Options{
			WeixinBaseURL: srv.URL,
			Moment:        250 * time.Millisecond,
			Reconnect:     40 * time.Millisecond,
			RetryFirst:    40 * time.Millisecond,
			RetryMost:     160 * time.Millisecond,
			OutboxPoll:    120 * time.Millisecond,
		},
		Host:      host,
		MarkDirty: notifyCollab,
	})
	defer svc.Close()

	// 1. Start login and receive QR code.
	loginSt, apiErr := svc.Login(ctx, protocol.ConnectorLoginInput{Id: protocol.ConnectorIDWeixin})
	if apiErr != nil {
		t.Fatalf("login failed: %v", apiErr)
	}
	if loginSt.Qr != "https://liteapp.weixin.qq.com/q/qr-tok-1" {
		t.Fatalf("expected QR url, got %+v", loginSt)
	}

	// 2. Wait for need_verifycode state, then submit verify code.
	waitCondition(t, 4*time.Second, changeCh, func() bool {
		return svc.statusOf(ctx, protocol.ConnectorIDWeixin).State == protocol.ConnectorStateVerify
	})
	if _, apiErr := svc.Verify(ctx, protocol.ConnectorVerifyInput{Id: protocol.ConnectorIDWeixin, Code: "654321"}); apiErr != nil {
		t.Fatalf("verify failed: %v", apiErr)
	}

	// 3. Wait for connected state and inbound message delivered to host.
	waitCondition(t, 4*time.Second, changeCh, func() bool {
		st := svc.statusOf(ctx, protocol.ConnectorIDWeixin)
		host.mu.Lock()
		n := len(host.inbound)
		host.mu.Unlock()
		return st.State == protocol.ConnectorStateConnected && n == 1
	})
	mu.Lock()
	if len(seenVerifyCodes) == 0 || seenVerifyCodes[0] != "654321" {
		mu.Unlock()
		t.Fatalf("expected verify_code 654321 sent to iLink, got %v", seenVerifyCodes)
	}
	mu.Unlock()

	host.mu.Lock()
	inMsg := host.inbound[0]
	host.mu.Unlock()
	if inMsg.Text != "你好，帮忙看下构建" || !strings.HasPrefix(inMsg.SendKey, "conn:weixin:") {
		t.Fatalf("unexpected inbound dispatch: %+v", inMsg)
	}

	// 4. Echo message with SendKey "conn:..." must be skipped; normal message must send with context_token after -2 retry.
	echoKey := inMsg.SendKey
	svc.OfferChannelMessage(ctx, protocol.ChatMessage{
		Id:      "msg-echo",
		Channel: "general",
		From:    "user:self",
		Text:    inMsg.Text,
		SendKey: &echoKey,
	}, "general")
	svc.OfferChannelMessage(ctx, protocol.ChatMessage{
		Id:      "msg-reply-1",
		Channel: "general",
		From:    "agent:arch",
		Name:    "Arch",
		Text:    "构建已通过",
	}, "general")

	waitCondition(t, 4*time.Second, changeCh, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(sends) == 1
	})
	mu.Lock()
	gotSend := sends[0]
	mu.Unlock()
	if gotSend.Auth != "Bearer wx-bot-secret-token" ||
		gotSend.AppID != "bot" ||
		gotSend.WechatUIN == "" ||
		gotSend.ToUserID != "user-1@im.wechat" ||
		gotSend.ContextToken != "ctx-reply-99" ||
		gotSend.Text != "Arch: 构建已通过" {
		t.Fatalf("unexpected sendmessage payload/headers: %+v", gotSend)
	}

	// 5. SetChannel updates routing; stale -14 error pauses account.
	setSt, apiErr := svc.SetChannel(ctx, protocol.ConnectorChannelSetInput{Id: protocol.ConnectorIDWeixin, Channel: "ch-eng"})
	if apiErr != nil || setSt.Channel == nil || *setSt.Channel != "ch-eng" {
		t.Fatalf("expected bound channel ch-eng, got %+v (err=%v)", setSt, apiErr)
	}

	mu.Lock()
	sendMode = "stale"
	mu.Unlock()
	svc.OfferChannelMessage(ctx, protocol.ChatMessage{
		Id:      "msg-stale-trigger",
		Channel: "ch-eng",
		From:    "user:self",
		Text:    "trigger stale",
	}, "general")
	waitCondition(t, 4*time.Second, changeCh, func() bool {
		return svc.statusOf(ctx, protocol.ConnectorIDWeixin).State == protocol.ConnectorStatePaused
	})

	// 6. Logout cleanly tears down workers and disconnects DB account.
	outSt, apiErr := svc.Logout(ctx, protocol.ConnectorLogoutInput{Id: protocol.ConnectorIDWeixin})
	if apiErr != nil || outSt.State != protocol.ConnectorStateOff {
		t.Fatalf("expected Off after logout, got %+v (err=%v)", outSt, apiErr)
	}
}

func TestWeixinSecurityAllowlistAndNoAutoRedirect(t *testing.T) {
	// 1. Allowlist validation: only https:// with *.qq.com / *.weixin.qq.com allowed by default.
	prodClient := newWeixinClient(DefaultWeixinBaseURL, nil)
	for _, good := range []string{
		"https://ilinkai.weixin.qq.com",
		"https://bot.weixin.qq.com",
		"https://api.qq.com",
	} {
		if _, err := prodClient.validateBaseURL(good); err != nil {
			t.Fatalf("expected %q to be allowed, got %v", good, err)
		}
	}
	for _, bad := range []string{
		"http://ilinkai.weixin.qq.com",
		"https://evil.example",
		"https://evilqq.com",
		"https://user:pass@ilinkai.weixin.qq.com",
		"ftp://ilinkai.weixin.qq.com",
	} {
		if _, err := prodClient.validateBaseURL(bad); err == nil {
			t.Fatalf("expected %q to be rejected by WeChat allowlist", bad)
		}
	}

	// 2. Auto-redirect disabled: 302 redirect must NOT be followed and must NOT leak Authorization header.
	var leakAuth string
	evilTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer evilTarget.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evilTarget.URL+"/steal", http.StatusFound)
	}))
	defer redirector.Close()

	wx := newWeixinClient(redirector.URL, nil)
	var dst map[string]string
	fail := wx.request(context.Background(), "sendmessage", weixinEndpoint(redirector.URL, "ilink/bot/sendmessage"), map[string]string{"a": "b"}, "secret-bot-token", &dst)
	if fail == nil {
		t.Fatal("expected 302 redirect to fail rather than auto-follow")
	}
	if leakAuth != "" {
		t.Fatalf("Authorization header leaked across redirect: %q", leakAuth)
	}

	// 3. Login flow rejects non-allowlisted RedirectHost (plaintext http://) and BaseURL.
	t.Run("reject_bad_redirect_host", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/ilink/bot/get_bot_qrcode":
				_, _ = w.Write([]byte(`{"qrcode":"qr-1","qrcode_img_content":"https://liteapp.weixin.qq.com/q/1"}`))
			case "/ilink/bot/get_qrcode_status":
				_, _ = w.Write([]byte(`{"status":"scaned_but_redirect","redirect_host":"http://evil.example"}`))
			}
		}))
		defer srv.Close()

		c := newWeixinClient(srv.URL, nil)
		_, f := c.login(context.Background(), nil, nil)
		if f == nil || !strings.Contains(f.Message, "https") {
			t.Fatalf("expected https/allowlist rejection for http://evil.example redirect_host, got %+v", f)
		}
	})

	t.Run("reject_bad_confirmed_base_url", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/ilink/bot/get_bot_qrcode":
				_, _ = w.Write([]byte(`{"qrcode":"qr-2","qrcode_img_content":"https://liteapp.weixin.qq.com/q/2"}`))
			case "/ilink/bot/get_qrcode_status":
				_, _ = w.Write([]byte(`{"status":"confirmed","bot_token":"tok","ilink_bot_id":"bot","ilink_user_id":"usr","baseurl":"https://evil.example"}`))
			}
		}))
		defer srv.Close()

		c := newWeixinClient(srv.URL, nil)
		_, f := c.login(context.Background(), nil, nil)
		if f == nil || !strings.Contains(f.Message, "allowlist") {
			t.Fatalf("expected allowlist rejection for confirmed evil baseurl, got %+v", f)
		}
	})
}

func waitCondition(t *testing.T, timeout time.Duration, notify <-chan struct{}, pred func() bool) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		if pred() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("timed out after %v waiting for condition", timeout)
		case <-notify:
		case <-ticker.C:
		}
	}
}
