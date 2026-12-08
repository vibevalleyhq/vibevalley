package domains

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/google/uuid"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitnet "vibevalley.dev/vibevalley/kit/net"
)

const (
	// WeixinDefaultBaseURL is the default WeChat iLink bot endpoint.
	WeixinDefaultBaseURL = "https://ilinkai.weixin.qq.com"

	weixinVersionMajor       = 2
	weixinVersionMinor       = 4
	weixinVersionPatch       = 10
	weixinVersion            = "2.4.10"
	weixinClientVersion      = (weixinVersionMajor << 16) | (weixinVersionMinor << 8) | weixinVersionPatch
	weixinCodeStaleToken     = -14
	weixinCodeRestricted     = -2
	weixinDefaultPollTimeout = 35 * time.Second
	weixinLoginTimeout       = 8 * time.Minute
	weixinMaxChars           = 1800
)

type weixinKeys struct {
	Token   string `json:"token"`
	BotID   string `json:"botId"`
	BaseURL string `json:"baseUrl"`
}

func (k weixinKeys) String() string {
	return fmt.Sprintf("weixinKeys{botId:%q, baseUrl:%q, token:***}", k.BotID, k.BaseURL)
}

func (k weixinKeys) GoString() string {
	return k.String()
}

type vendorID string

func (v *vendorID) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*v = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*v = vendorID(s)
		return nil
	}
	if u, err := strconv.ParseUint(string(trimmed), 10, 64); err == nil {
		*v = vendorID(strconv.FormatUint(u, 10))
		return nil
	}
	if i, err := strconv.ParseInt(string(trimmed), 10, 64); err == nil {
		*v = vendorID(strconv.FormatInt(i, 10))
		return nil
	}
	return fmt.Errorf("invalid vendor id %q", string(trimmed))
}

type weixinQRCodeReq struct {
	LocalTokenList []string `json:"local_token_list"`
}

type weixinQRCodeResp struct {
	QRCode           string `json:"qrcode"`
	QRCodeImgContent string `json:"qrcode_img_content"`
}

type weixinQRStatusResp struct {
	Status       string `json:"status"`
	BotToken     string `json:"bot_token"`
	ILinkBotID   string `json:"ilink_bot_id"`
	BaseURL      string `json:"baseurl"`
	ILinkUserID  string `json:"ilink_user_id"`
	RedirectHost string `json:"redirect_host"`
}

type weixinBaseInfo struct {
	ChannelVersion string `json:"channel_version"`
	BotAgent       string `json:"bot_agent"`
}

type weixinUpdatesReq struct {
	GetUpdatesBuf string         `json:"get_updates_buf"`
	BaseInfo      weixinBaseInfo `json:"base_info"`
}

type weixinTextItem struct {
	Text string `json:"text"`
}

type weixinFileItem struct {
	FileName string `json:"file_name"`
}

type weixinQuoted struct {
	SvrID vendorID `json:"svr_id"`
}

type weixinItem struct {
	Type      int64           `json:"type"`
	TextItem  *weixinTextItem `json:"text_item,omitempty"`
	VoiceItem *weixinTextItem `json:"voice_item,omitempty"`
	FileItem  *weixinFileItem `json:"file_item,omitempty"`
	RefMsg    *weixinQuoted   `json:"ref_msg,omitempty"`
}

type weixinMessage struct {
	MessageID    vendorID     `json:"message_id"`
	FromUserID   string       `json:"from_user_id"`
	MessageType  int64        `json:"message_type"`
	ContextToken string       `json:"context_token"`
	GroupID      string       `json:"group_id"`
	ItemList     []weixinItem `json:"item_list"`
}

type weixinUpdatesResp struct {
	Ret                  *int64          `json:"ret"`
	ErrCode              *int64          `json:"errcode"`
	ErrMsg               string          `json:"errmsg"`
	Msgs                 []weixinMessage `json:"msgs"`
	GetUpdatesBuf        string          `json:"get_updates_buf"`
	LongPollingTimeoutMS int64           `json:"longpolling_timeout_ms"`
}

type weixinSendItem struct {
	Type     int            `json:"type"`
	TextItem weixinTextItem `json:"text_item"`
}

type weixinSendMsg struct {
	FromUserID   string           `json:"from_user_id"`
	ToUserID     string           `json:"to_user_id"`
	ClientID     string           `json:"client_id"`
	MessageType  int              `json:"message_type"`
	MessageState int              `json:"message_state"`
	ItemList     []weixinSendItem `json:"item_list"`
	ContextToken string           `json:"context_token,omitempty"`
}

type weixinSendReq struct {
	Msg      weixinSendMsg  `json:"msg"`
	BaseInfo weixinBaseInfo `json:"base_info"`
}

type weixinSendResp struct {
	Ret       *int64   `json:"ret"`
	ErrCode   *int64   `json:"errcode"`
	ErrMsg    string   `json:"errmsg"`
	MessageID vendorID `json:"message_id"`
}

type weixinErrorResp struct {
	Ret     *int64 `json:"ret"`
	ErrCode *int64 `json:"errcode"`
	ErrMsg  string `json:"errmsg"`
}

type connectorFailedKind int

const (
	connectorFailedNormal connectorFailedKind = iota
	connectorFailedRestricted
	connectorFailedStale
)

type connectorFailure struct {
	Kind    connectorFailedKind
	Message string
}

func (f *connectorFailure) Error() string {
	return f.Message
}

type connectorInbound struct {
	ID     string
	From   string
	Text   string
	Reply  string
	Quoted string
}

type connectorLinked struct {
	KeysJSON string
	User     string
}

type connectorLoginProgress struct {
	State protocol.ConnectorState
	QR    string
}

// weixinAllowBaseURLForTest is an optional test hook allowing unit tests to override
// the WeChat iLink base URL allowlist. Nil in production.
var weixinAllowBaseURLForTest func(rawURL string) bool

type weixinClient struct {
	base           string
	testBasePrefix string
	http           *http.Client
}

func isLoopbackTestURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isAllowedWeixinHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "qq.com" || strings.HasSuffix(h, ".qq.com")
}

func (c *weixinClient) validateBaseURL(raw string) (string, error) {
	clean := strings.TrimRight(strings.TrimSpace(raw), "/")
	if clean == "" {
		return "", errors.New("empty WeChat base URL")
	}
	if weixinAllowBaseURLForTest != nil && weixinAllowBaseURLForTest(clean) {
		return clean, nil
	}
	if c.testBasePrefix != "" && clean == c.testBasePrefix {
		return clean, nil
	}
	u, err := url.Parse(clean)
	if err != nil {
		return "", fmt.Errorf("invalid WeChat base URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("WeChat base URL must use https: %s", clean)
	}
	if u.User != nil {
		return "", errors.New("WeChat base URL must not contain credentials")
	}
	if !isAllowedWeixinHost(u.Hostname()) {
		return "", fmt.Errorf("WeChat base URL host %q is not in allowlist (*.qq.com)", u.Hostname())
	}
	return clean, nil
}

func (c *weixinClient) validateRequestURL(raw string) error {
	clean := strings.TrimSpace(raw)
	if weixinAllowBaseURLForTest != nil && weixinAllowBaseURLForTest(clean) {
		return nil
	}
	if c.testBasePrefix != "" && (clean == c.testBasePrefix || strings.HasPrefix(clean, c.testBasePrefix+"/")) {
		return nil
	}
	u, err := url.Parse(clean)
	if err != nil {
		return fmt.Errorf("invalid WeChat request URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("WeChat request URL must use https: %s", clean)
	}
	if u.User != nil {
		return errors.New("WeChat request URL must not contain credentials")
	}
	if !isAllowedWeixinHost(u.Hostname()) {
		return fmt.Errorf("WeChat request URL host %q is not in allowlist (*.qq.com)", u.Hostname())
	}
	return nil
}

func newWeixinClient(baseURL string, httpClient *http.Client) *weixinClient {
	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleanBase == "" {
		cleanBase = WeixinDefaultBaseURL
	}
	var testBasePrefix string
	if cleanBase != WeixinDefaultBaseURL && isLoopbackTestURL(cleanBase) {
		testBasePrefix = cleanBase
	}
	var clientCopy http.Client
	if httpClient != nil {
		clientCopy = *httpClient
	}
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &weixinClient{
		base:           cleanBase,
		testBasePrefix: testBasePrefix,
		http:           &clientCopy,
	}
}

func weixinEndpoint(base, path string) string {
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}

func weixinClientBaseInfo() weixinBaseInfo {
	return weixinBaseInfo{
		ChannelVersion: weixinVersion,
		BotAgent:       "vibevalley/0.1.0",
	}
}

func weixinRefusal(ret, errCode *int64) (int64, bool) {
	if ret != nil && *ret != 0 {
		return *ret, true
	}
	if errCode != nil && *errCode != 0 {
		return *errCode, true
	}
	return 0, false
}

func weixinFailureOf(label string, code int64, errMsg string) *connectorFailure {
	kind := connectorFailedNormal
	switch code {
	case weixinCodeStaleToken:
		kind = connectorFailedStale
	case weixinCodeRestricted:
		kind = connectorFailedRestricted
	}
	if kind == connectorFailedStale {
		return &connectorFailure{
			Kind:    kind,
			Message: "WeChat login expired, please scan QR again",
		}
	}
	why := strings.TrimSpace(errMsg)
	if why == "" {
		why = strconv.FormatInt(code, 10)
	}
	return &connectorFailure{
		Kind:    kind,
		Message: fmt.Sprintf("%s: %s", label, why),
	}
}

func weixinHTTPFailure(label string, status int, body []byte) *connectorFailure {
	var errResp weixinErrorResp
	if json.Unmarshal(body, &errResp) == nil {
		if code, ok := weixinRefusal(errResp.Ret, errResp.ErrCode); ok {
			return weixinFailureOf(label, code, errResp.ErrMsg)
		}
	}
	switch status {
	case http.StatusUnauthorized:
		return &connectorFailure{
			Kind:    connectorFailedStale,
			Message: "WeChat login expired, please scan QR again",
		}
	case http.StatusTooManyRequests:
		return &connectorFailure{
			Kind:    connectorFailedRestricted,
			Message: fmt.Sprintf("%s: 429", label),
		}
	default:
		return &connectorFailure{
			Kind:    connectorFailedNormal,
			Message: fmt.Sprintf("%s: %d", label, status),
		}
	}
}

func weixinRandUIN() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	v := binary.LittleEndian.Uint32(b[:])
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(v), 10)))
}

func (c *weixinClient) request(ctx context.Context, label, urlStr string, reqBody any, token string, dst any) *connectorFailure {
	if err := c.validateRequestURL(urlStr); err != nil {
		return &connectorFailure{Kind: connectorFailedNormal, Message: fmt.Sprintf("%s: %v", label, err)}
	}
	method := http.MethodGet
	var bodyReader *bytes.Reader
	if reqBody != nil {
		method = http.MethodPost
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return &connectorFailure{Kind: connectorFailedNormal, Message: fmt.Sprintf("%s: %v", label, err)}
		}
		bodyReader = bytes.NewReader(encoded)
	}

	var req *http.Request
	var err error
	if bodyReader != nil {
		req, err = http.NewRequestWithContext(ctx, method, urlStr, bodyReader)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, urlStr, nil)
	}
	if err != nil {
		return &connectorFailure{Kind: connectorFailedNormal, Message: fmt.Sprintf("%s: %v", label, err)}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("iLink-App-Id", "bot")
	req.Header.Set("iLink-App-ClientVersion", strconv.Itoa(weixinClientVersion))
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("AuthorizationType", "ilink_bot_token")
		req.Header.Set("X-WECHAT-UIN", weixinRandUIN())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return &connectorFailure{Kind: connectorFailedNormal, Message: fmt.Sprintf("%s: %v", label, err)}
	}
	defer resp.Body.Close()

	data, err := kitnet.ReadBounded(resp.Body, kitnet.DefaultMaxResponseBytes)
	if err != nil {
		return &connectorFailure{Kind: connectorFailedNormal, Message: fmt.Sprintf("%s: %v", label, err)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return weixinHTTPFailure(label, resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return &connectorFailure{Kind: connectorFailedNormal, Message: fmt.Sprintf("%s: %v", label, err)}
	}
	return nil
}

func (c *weixinClient) qrCode(ctx context.Context) (string, string, *connectorFailure) {
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var resp weixinQRCodeResp
	req := &weixinQRCodeReq{LocalTokenList: []string{}}
	if fail := c.request(qctx, "get_bot_qrcode", weixinEndpoint(c.base, "ilink/bot/get_bot_qrcode?bot_type=3"), req, "", &resp); fail != nil {
		return "", "", &connectorFailure{
			Kind:    connectorFailedNormal,
			Message: "failed to get WeChat QR code: " + fail.Message,
		}
	}
	if resp.QRCode == "" || resp.QRCodeImgContent == "" {
		return "", "", &connectorFailure{
			Kind:    connectorFailedNormal,
			Message: "failed to get WeChat QR code: empty qrcode response",
		}
	}
	return resp.QRCode, resp.QRCodeImgContent, nil
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (c *weixinClient) qrStatus(ctx context.Context, base, code, verifyCode string) weixinQRStatusResp {
	vals := url.Values{}
	vals.Set("qrcode", code)
	if verifyCode != "" {
		vals.Set("verify_code", verifyCode)
	}
	urlStr := weixinEndpoint(base, "ilink/bot/get_qrcode_status?"+vals.Encode())

	qctx, cancel := context.WithTimeout(ctx, weixinDefaultPollTimeout)
	defer cancel()

	var resp weixinQRStatusResp
	if fail := c.request(qctx, "get_qrcode_status", urlStr, nil, "", &resp); fail != nil {
		if ctx.Err() == nil {
			sleepContext(ctx, 2*time.Second)
		}
		return weixinQRStatusResp{}
	}
	return resp
}

func (c *weixinClient) login(
	ctx context.Context,
	onProgress func(connectorLoginProgress),
	getVerifyCode func() string,
) (connectorLinked, *connectorFailure) {
	lctx, cancel := context.WithTimeout(ctx, weixinLoginTimeout)
	defer cancel()

	code, show, fail := c.qrCode(lctx)
	if fail != nil {
		return connectorLinked{}, fail
	}
	if onProgress != nil {
		onProgress(connectorLoginProgress{State: protocol.ConnectorStateWaiting, QR: show})
	}

	base := c.base
	refreshes := 0
	for {
		if lctx.Err() != nil {
			if errors.Is(lctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: "WeChat QR login timed out"}
			}
			return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: lctx.Err().Error()}
		}

		var verifyCode string
		if getVerifyCode != nil {
			verifyCode = getVerifyCode()
		}
		status := c.qrStatus(lctx, base, code, verifyCode)
		if lctx.Err() != nil {
			if errors.Is(lctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: "WeChat QR login timed out"}
			}
			return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: lctx.Err().Error()}
		}

		switch status.Status {
		case "scaned":
			if onProgress != nil {
				onProgress(connectorLoginProgress{State: protocol.ConnectorStateScanned, QR: show})
			}
		case "need_verifycode":
			if onProgress != nil {
				onProgress(connectorLoginProgress{State: protocol.ConnectorStateVerify, QR: show})
			}
			sleepContext(lctx, time.Second)
		case "scaned_but_redirect":
			if host := strings.TrimSpace(status.RedirectHost); host != "" {
				candidate := strings.TrimRight(host, "/")
				if !strings.Contains(candidate, "://") {
					candidate = "https://" + candidate
				}
				validated, err := c.validateBaseURL(candidate)
				if err != nil {
					return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: err.Error()}
				}
				base = validated
			}
		case "expired", "verify_code_blocked":
			refreshes++
			if refreshes >= 3 {
				if status.Status == "expired" {
					return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: "WeChat QR code expired too many times"}
				}
				return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: "WeChat verification code failed too many times"}
			}
			code, show, fail = c.qrCode(lctx)
			if fail != nil {
				return connectorLinked{}, fail
			}
			if onProgress != nil {
				onProgress(connectorLoginProgress{State: protocol.ConnectorStateWaiting, QR: show})
			}
		case "binded_redirect":
			return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: "WeChat account is already bound to another endpoint"}
		case "confirmed":
			if status.BotToken == "" || status.ILinkBotID == "" || status.ILinkUserID == "" {
				return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: "WeChat login confirmed with incomplete credentials"}
			}
			targetBase := strings.TrimRight(strings.TrimSpace(status.BaseURL), "/")
			if targetBase == "" {
				targetBase = base
			}
			validatedBase, err := c.validateBaseURL(targetBase)
			if err != nil {
				return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: err.Error()}
			}
			keysJSON, err := json.Marshal(weixinKeys{
				Token:   status.BotToken,
				BotID:   status.ILinkBotID,
				BaseURL: validatedBase,
			})
			if err != nil {
				return connectorLinked{}, &connectorFailure{Kind: connectorFailedNormal, Message: err.Error()}
			}
			return connectorLinked{
				KeysJSON: string(keysJSON),
				User:     status.ILinkUserID,
			}, nil
		}
	}
}

func (c *weixinClient) updates(ctx context.Context, keys weixinKeys, buf string, within time.Duration) (weixinUpdatesResp, *connectorFailure) {
	if within <= 0 {
		within = weixinDefaultPollTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()

	var resp weixinUpdatesResp
	req := &weixinUpdatesReq{
		GetUpdatesBuf: buf,
		BaseInfo:      weixinClientBaseInfo(),
	}
	fail := c.request(pctx, "getupdates", weixinEndpoint(keys.BaseURL, "ilink/bot/getupdates"), req, keys.Token, &resp)
	if fail != nil {
		if ctx.Err() == nil && errors.Is(pctx.Err(), context.DeadlineExceeded) {
			zero := int64(0)
			return weixinUpdatesResp{Ret: &zero, GetUpdatesBuf: buf}, nil
		}
		return weixinUpdatesResp{}, fail
	}
	return resp, nil
}

func (c *weixinClient) receive(
	ctx context.Context,
	keys weixinKeys,
	cursor string,
	accept func(context.Context, []connectorInbound, string) *connectorFailure,
) *connectorFailure {
	buf := cursor
	within := weixinDefaultPollTimeout
	for {
		if ctx.Err() != nil {
			return &connectorFailure{Kind: connectorFailedNormal, Message: ctx.Err().Error()}
		}
		updates, fail := c.updates(ctx, keys, buf, within)
		if fail != nil {
			return fail
		}
		if code, refused := weixinRefusal(updates.Ret, updates.ErrCode); refused {
			return weixinFailureOf("getupdates", code, updates.ErrMsg)
		}
		if updates.LongPollingTimeoutMS > 0 {
			within = time.Duration(updates.LongPollingTimeoutMS) * time.Millisecond
		}
		next := updates.GetUpdatesBuf
		if accept != nil {
			if fail := accept(ctx, weixinInboundOf(&updates), next); fail != nil {
				return fail
			}
		}
		if next != "" {
			buf = next
		}
	}
}

func (c *weixinClient) send(ctx context.Context, keys weixinKeys, to, text, replyCtx string) (string, *connectorFailure) {
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req := &weixinSendReq{
		Msg: weixinSendMsg{
			FromUserID:   "",
			ToUserID:     to,
			ClientID:     "vibevalley-" + uuid.NewString(),
			MessageType:  2,
			MessageState: 2,
			ItemList: []weixinSendItem{
				{
					Type:     1,
					TextItem: weixinTextItem{Text: text},
				},
			},
			ContextToken: replyCtx,
		},
		BaseInfo: weixinClientBaseInfo(),
	}
	var resp weixinSendResp
	if fail := c.request(sctx, "sendmessage", weixinEndpoint(keys.BaseURL, "ilink/bot/sendmessage"), req, keys.Token, &resp); fail != nil {
		return "", fail
	}
	if code, refused := weixinRefusal(resp.Ret, resp.ErrCode); refused {
		return "", weixinFailureOf("sendmessage", code, resp.ErrMsg)
	}
	return string(resp.MessageID), nil
}

func weixinMessageText(m weixinMessage) string {
	var parts []string
	for _, item := range m.ItemList {
		var part string
		switch item.Type {
		case 1:
			if item.TextItem != nil {
				part = item.TextItem.Text
			}
		case 2:
			part = "[图片]"
		case 3:
			if item.VoiceItem != nil && item.VoiceItem.Text != "" {
				part = item.VoiceItem.Text
			} else {
				part = "[语音]"
			}
		case 4:
			if item.FileItem != nil && item.FileItem.FileName != "" {
				part = fmt.Sprintf("[文件：%s]", item.FileItem.FileName)
			} else {
				part = "[文件]"
			}
		case 5:
			part = "[视频]"
		}
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func weixinQuotedID(m weixinMessage) string {
	for _, item := range m.ItemList {
		if item.RefMsg != nil && item.RefMsg.SvrID != "" {
			return string(item.RefMsg.SvrID)
		}
	}
	return ""
}

func weixinInboundOf(updates *weixinUpdatesResp) []connectorInbound {
	if updates == nil || len(updates.Msgs) == 0 {
		return nil
	}
	out := make([]connectorInbound, 0, len(updates.Msgs))
	for _, m := range updates.Msgs {
		if m.MessageType == 2 || strings.TrimSpace(m.GroupID) != "" {
			continue
		}
		if m.FromUserID == "" {
			continue
		}
		out = append(out, connectorInbound{
			ID:     string(m.MessageID),
			From:   m.FromUserID,
			Text:   weixinMessageText(m),
			Reply:  m.ContextToken,
			Quoted: weixinQuotedID(m),
		})
	}
	return out
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// utf16PrefixByteOffset returns the byte index in s whose prefix fits within maxUnits UTF-16 code units.
func utf16PrefixByteOffset(s string, maxUnits int) int {
	units := 0
	for idx, r := range s {
		rl := utf16.RuneLen(r)
		if units+rl > maxUnits {
			return idx
		}
		units += rl
	}
	return len(s)
}

func splitConnectorText(text string, maxUnits int) []string {
	if text == "" {
		return nil
	}
	if maxUnits < 1 {
		maxUnits = 1
	}
	var pieces []string
	rest := text
	for utf16Len(rest) > maxUnits {
		windowEnd := utf16PrefixByteOffset(rest, maxUnits)
		window := rest[:windowEnd]

		at := -1
		if cut := strings.LastIndex(window, "\n\n"); cut >= 0 {
			if utf16Len(window[:cut])*3 >= maxUnits && strings.TrimRightFunc(rest[:cut], unicode.IsSpace) != "" {
				at = cut
			}
		}
		if at < 0 {
			if cut := strings.LastIndexByte(window, '\n'); cut >= 0 {
				if utf16Len(window[:cut])*2 > maxUnits && strings.TrimRightFunc(rest[:cut], unicode.IsSpace) != "" {
					at = cut
				}
			}
		}
		if at < 0 {
			if windowEnd > 0 {
				at = windowEnd
			} else {
				for idx := range rest {
					if idx > 0 {
						at = idx
						break
					}
				}
				if at <= 0 {
					at = len(rest)
				}
			}
		}
		pieces = append(pieces, strings.TrimRightFunc(rest[:at], unicode.IsSpace))
		rest = strings.TrimLeftFunc(rest[at:], unicode.IsSpace)
	}
	if rest != "" {
		pieces = append(pieces, rest)
	}
	return pieces
}

func shortConnectorID(id string) string {
	runes := []rune(id)
	if len(runes) <= 10 {
		return id
	}
	return string(runes[:4]) + "…" + string(runes[len(runes)-4:])
}
