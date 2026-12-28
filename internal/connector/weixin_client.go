package connector

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"uuid"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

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
			ClientID:     "vibevalley-" + uuid.New().String(),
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
			if item.FileItem != nil && item.FileItem.FileName != "" {
				part = fmt.Sprintf("[图片：%s]", item.FileItem.FileName)
			} else {
				part = "[图片]"
			}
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
			if item.FileItem != nil && item.FileItem.FileName != "" {
				part = fmt.Sprintf("[视频：%s]", item.FileItem.FileName)
			} else {
				part = "[视频]"
			}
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
