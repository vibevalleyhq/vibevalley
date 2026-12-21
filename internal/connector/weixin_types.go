package connector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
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
