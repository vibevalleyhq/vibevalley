package connector

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/kit/core"
)

func (c *Service) waitWeixinMoment(ctx context.Context, attempt uint64, progCh chan struct{}) {
	deadline := time.NewTimer(c.opts.Moment)
	defer deadline.Stop()
	for {
		c.mu.Lock()
		ready := c.closing.Load() ||
			c.wxLoginTry != attempt ||
			c.wxSigning == nil ||
			c.wxSigning.QR != "" ||
			c.wxErr != ""
		ch := c.wxProgCh
		c.mu.Unlock()
		if ready {
			return
		}
		if progCh != nil {
			ch = progCh
			progCh = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-ch:
		}
	}
}

func (c *Service) runWeixinLogin(genCtx context.Context, attempt uint64) {
	linked, fail := c.wx.login(
		genCtx,
		func(p connectorLoginProgress) {
			c.mu.Lock()
			if c.wxLoginTry != attempt || c.wxSigning == nil {
				c.mu.Unlock()
				return
			}
			c.wxSigning.State = p.State
			if p.QR != "" {
				c.wxSigning.QR = p.QR
			}
			c.broadcastProgLocked()
			c.mu.Unlock()
			c.notifyChange(genCtx)
		},
		func() string {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.wxLoginTry != attempt || c.wxSigning == nil {
				return ""
			}
			return c.wxSigning.VerifyCode
		},
	)
	c.finishWeixinLogin(genCtx, attempt, linked, fail)
}

func (c *Service) finishWeixinLogin(genCtx context.Context, attempt uint64, linked connectorLinked, fail *connectorFailure) {
	if genCtx.Err() != nil || c.closing.Load() {
		return
	}
	c.mu.Lock()
	staleAttempt := c.wxLoginTry != attempt
	pendingChan := c.wxPendingChan
	c.mu.Unlock()
	if staleAttempt {
		return
	}

	var failureMsg string
	if fail != nil {
		failureMsg = fail.Message
	} else {
		now := c.nowMS()
		if err := c.repo.Connect(genCtx, protocol.ConnectorIDWeixin, linked.KeysJSON, linked.User, nil, now, "switched"); err != nil {
			failureMsg = err.Error()
		} else if pendingChan != nil && *pendingChan != "" {
			_ = c.repo.SetChannel(genCtx, protocol.ConnectorIDWeixin, pendingChan)
		}
	}

	acct, acctErr := c.repo.Account(genCtx, protocol.ConnectorIDWeixin)
	if acctErr != nil && failureMsg == "" {
		failureMsg = acctErr.Error()
	}

	c.mu.Lock()
	if genCtx.Err() != nil || c.closing.Load() || c.wxLoginTry != attempt {
		c.mu.Unlock()
		return
	}
	c.wxSigning = nil
	c.wxPendingChan = nil
	c.wxErr = failureMsg
	if acctErr == nil {
		c.wxAcct = acct
	}
	c.broadcastProgLocked()
	if acct != nil && !c.closing.Load() {
		var keys weixinKeys
		if json.Unmarshal([]byte(acct.Secrets), &keys) == nil && keys.Token != "" {
			c.wxGen = c.startWeixinConnectedLocked()
		} else {
			c.wxGen = nil
		}
	} else {
		c.wxGen = nil
	}
	c.mu.Unlock()

	c.notifyChange(genCtx)
}

func (c *Service) startWeixinConnectedLocked() *core.TaskGroup {
	gen := core.NewTaskGroup(c.rootContext())
	gen.Go("connector.weixin.receive", c.runWeixinReceive)
	gen.Go("connector.weixin.work", c.runWeixinWork)
	return gen
}

func (c *Service) runWeixinReceive(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil && !c.closing.Load() {
		acct, err := c.repo.Account(ctx, protocol.ConnectorIDWeixin)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			c.setWeixinErr(ctx, err.Error())
			if !sleepContext(ctx, c.opts.Reconnect) {
				return
			}
			continue
		}
		if acct == nil {
			return
		}
		var keys weixinKeys
		if err := json.Unmarshal([]byte(acct.Secrets), &keys); err != nil || keys.Token == "" {
			c.setWeixinErr(ctx, "saved WeChat credentials cannot be decoded; please scan QR again")
			return
		}
		if keys.BaseURL == "" {
			keys.BaseURL = c.opts.WeixinBaseURL
		}

		nowMS := c.nowMS()
		if acct.PausedUntil > nowMS {
			wait := time.Duration(acct.PausedUntil-nowMS) * time.Millisecond
			if !sleepContext(ctx, wait) {
				return
			}
			_ = c.repo.Pause(ctx, protocol.ConnectorIDWeixin, nil)
			c.reloadWeixinAccount(ctx, "")
			continue
		}

		fail := c.wx.receive(ctx, keys, acct.Cursor, func(acceptCtx context.Context, msgs []connectorInbound, nextCursor string) *connectorFailure {
			if ctx.Err() != nil || c.closing.Load() {
				return &connectorFailure{Kind: connectorFailedNormal, Message: "connector stopped"}
			}
			if len(msgs) == 0 && nextCursor == "" {
				return nil
			}
			rows := make([]store.ConnectorInboundRow, 0, len(msgs))
			for _, m := range msgs {
				extID := m.ID
				if extID == "" {
					extID = core.PrefixedID("wx")
				}
				rows = append(rows, store.ConnectorInboundRow{
					ID:     extID,
					From:   m.From,
					Text:   m.Text,
					Reply:  m.Reply,
					Quoted: m.Quoted,
				})
			}
			ok, err := c.repo.Accept(acceptCtx, protocol.ConnectorIDWeixin, rows, nextCursor, c.nowMS())
			if err != nil {
				return &connectorFailure{Kind: connectorFailedNormal, Message: err.Error()}
			}
			if !ok {
				return &connectorFailure{Kind: connectorFailedNormal, Message: "connector account disconnected"}
			}
			if len(rows) > 0 {
				c.wakeWeixinWorker()
			}
			return nil
		})
		if ctx.Err() != nil || c.closing.Load() {
			return
		}
		if fail != nil {
			if fail.Kind == connectorFailedStale {
				c.pauseWeixin(ctx)
				continue
			}
			c.setWeixinErr(ctx, fail.Message)
			failures++
			wait := c.opts.Reconnect
			if failures >= 3 {
				wait *= 15
				failures = 0
			}
			if !sleepContext(ctx, wait) {
				return
			}
		}
	}
}

func (c *Service) runWeixinWork(ctx context.Context) {
	var retryAttempt int64
	for ctx.Err() == nil && !c.closing.Load() {
		inboxOK := true
		if err := c.drainWeixinInbox(ctx); err != nil {
			if ctx.Err() != nil || c.closing.Load() {
				return
			}
			c.setWeixinErr(ctx, err.Error())
			inboxOK = false
		}
		outboxOK := c.drainWeixinOutbox(ctx)
		if ctx.Err() != nil || c.closing.Load() {
			return
		}

		held := !inboxOK || !outboxOK
		var waitFor time.Duration
		if held {
			if retryAttempt == 0 {
				retryAttempt = 1
			}
			waitFor = c.outboxBackoffDelay(retryAttempt)
		} else {
			retryAttempt = 0
			waitFor = c.opts.OutboxPoll
			if nextAt, err := c.repo.NextPendingOutgoingAt(ctx, protocol.ConnectorIDWeixin); err == nil && nextAt != nil {
				delayMS := max(*nextAt-c.nowMS(), 1)
				d := time.Duration(delayMS) * time.Millisecond
				if d < waitFor {
					waitFor = d
				}
			}
		}

		timer := time.NewTimer(waitFor)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-c.wxWakeCh:
			timer.Stop()
		case <-timer.C:
			if held {
				retryAttempt++
			}
		}
	}
}

func (c *Service) outboxBackoffDelay(attempt int64) time.Duration {
	if attempt <= 1 {
		return c.opts.RetryFirst
	}
	delay := c.opts.RetryFirst
	for i := int64(1); i < attempt; i++ {
		if delay >= c.opts.RetryMost/2 {
			return c.opts.RetryMost
		}
		delay *= 2
	}
	if delay > c.opts.RetryMost {
		return c.opts.RetryMost
	}
	return delay
}

func (c *Service) drainWeixinInbox(ctx context.Context) error {
	pending, err := c.repo.PendingInbound(ctx, protocol.ConnectorIDWeixin)
	if err != nil {
		return err
	}
	for _, m := range pending {
		if ctx.Err() != nil || c.closing.Load() {
			return nil
		}
		acct, err := c.repo.Account(ctx, protocol.ConnectorIDWeixin)
		if err != nil {
			return err
		}
		if acct == nil {
			return nil
		}
		if acct.User == "" || m.From != acct.User {
			if err := c.repo.Delivered(ctx, protocol.ConnectorIDWeixin, m.ID, nil); err != nil {
				return err
			}
			continue
		}

		nowMS := c.nowMS()
		if err := c.repo.Replied(ctx, protocol.ConnectorIDWeixin, m.Reply, nowMS); err != nil {
			return err
		}
		c.reloadWeixinAccount(ctx, "")

		var deliveredPtr *string
		c.mu.Lock()
		host := c.host
		c.mu.Unlock()

		if strings.TrimSpace(m.Text) != "" && host != nil {
			var quotedMsgID *string
			if m.Quoted != "" {
				if qid, qErr := c.repo.MessageOfExt(ctx, protocol.ConnectorIDWeixin, m.Quoted); qErr == nil {
					quotedMsgID = qid
				}
			}
			sendKey := "conn:weixin:" + core.SHA256Hex([]byte("weixin:"+m.ID))
			deliveredID, replyText, hErr := host.HandleInbound(ctx, ConnectorInboundDispatch{
				Connector:       protocol.ConnectorIDWeixin,
				InboundID:       m.ID,
				Text:            m.Text,
				SendKey:         sendKey,
				QuotedMessageID: quotedMsgID,
				BoundChannelID:  acct.Channel,
			})
			if hErr != nil {
				return hErr
			}
			if deliveredID != "" {
				deliveredPtr = &deliveredID
			}
			if strings.TrimSpace(replyText) != "" {
				pieces := splitConnectorText(replyText, weixinMaxChars)
				receiptID := "push:receipt:" + m.ID
				if added, err := c.repo.AddOutgoingOnce(ctx, protocol.ConnectorIDWeixin, receiptID, pieces, c.nowMS()); err == nil && added {
					c.notifyChange(ctx)
				}
			}
		}

		if err := c.repo.Delivered(ctx, protocol.ConnectorIDWeixin, m.ID, deliveredPtr); err != nil {
			return err
		}
	}
	return nil
}

type connectorOutboxBatch struct {
	messageID string
	seqs      []int64
	pieces    []string
}

func coalesceWeixinOutbox(rows []store.ConnectorOutgoingRow) []connectorOutboxBatch {
	var batches []connectorOutboxBatch
	byMsg := make(map[string]int, len(rows))
	for _, r := range rows {
		if idx, ok := byMsg[r.Message]; ok {
			batches[idx].seqs = append(batches[idx].seqs, r.Seq)
			if r.Body != "" {
				batches[idx].pieces = append(batches[idx].pieces, r.Body)
			}
			continue
		}
		var pieces []string
		if r.Body != "" {
			pieces = []string{r.Body}
		}
		byMsg[r.Message] = len(batches)
		batches = append(batches, connectorOutboxBatch{
			messageID: r.Message,
			seqs:      []int64{r.Seq},
			pieces:    pieces,
		})
	}
	return batches
}

func (c *Service) drainWeixinOutbox(ctx context.Context) bool {
	acct, err := c.repo.Account(ctx, protocol.ConnectorIDWeixin)
	if err != nil {
		c.setWeixinErr(ctx, err.Error())
		return false
	}
	if acct == nil || acct.User == "" {
		return true
	}
	var keys weixinKeys
	if err := json.Unmarshal([]byte(acct.Secrets), &keys); err != nil || keys.Token == "" {
		c.setWeixinErr(ctx, "saved WeChat credentials cannot be decoded; please scan QR again")
		return false
	}
	if keys.BaseURL == "" {
		keys.BaseURL = c.opts.WeixinBaseURL
	}

	nowMS := c.nowMS()
	if acct.PausedUntil > nowMS {
		return true
	}
	_, _ = c.repo.ReclaimExpiredOutbox(ctx, nowMS)
	c.EnforceOutboxPolicy(ctx, protocol.ConnectorIDWeixin)
	rows, err := c.repo.PendingOutgoingDue(ctx, protocol.ConnectorIDWeixin, nowMS)
	if err != nil {
		c.setWeixinErr(ctx, err.Error())
		return false
	}
	if len(rows) == 0 {
		return true
	}

	leaseMS := store.DefaultConnectorOutboxLeaseMs
	batches := coalesceWeixinOutbox(rows)
	for _, batch := range batches {
		claimed, err := c.repo.ClaimOutgoing(ctx, batch.seqs, c.nowMS(), leaseMS)
		if err != nil {
			c.setWeixinErr(ctx, err.Error())
			return false
		}
		if !claimed {
			continue
		}
		var lastExt string
		for _, piece := range batch.pieces {
			if ctx.Err() != nil || c.closing.Load() {
				_ = c.repo.NotSent(context.Background(), batch.seqs, "")
				return false
			}
			extID, fail := c.wx.send(ctx, keys, acct.User, piece, acct.ReplyContext)
			if fail != nil {
				_ = c.repo.NotSent(context.Background(), batch.seqs, fail.Message)
				switch fail.Kind {
				case connectorFailedStale:
					c.pauseWeixin(ctx)
				case connectorFailedRestricted:
					c.clearTransientWeixinErr(ctx)
				default:
					c.setWeixinErr(ctx, fail.Message)
				}
				return false
			}
			lastExt = extID
		}
		if err := c.repo.Sent(ctx, batch.seqs, c.nowMS(), lastExt); err != nil {
			c.setWeixinErr(ctx, err.Error())
			return false
		}
		c.clearTransientWeixinErr(ctx)
		c.notifyChange(ctx)
	}
	return true
}

func (c *Service) setWeixinErr(ctx context.Context, msg string) {
	c.mu.Lock()
	changed := c.wxErr != msg
	c.wxErr = msg
	c.mu.Unlock()
	if changed {
		c.notifyChange(ctx)
	}
}

func (c *Service) clearTransientWeixinErr(ctx context.Context) {
	nowMS := c.nowMS()
	c.mu.Lock()
	paused := c.wxAcct != nil && c.wxAcct.PausedUntil > nowMS
	changed := !paused && c.wxErr != ""
	if changed {
		c.wxErr = ""
	}
	c.mu.Unlock()
	if changed {
		c.notifyChange(ctx)
	}
}

func (c *Service) reloadWeixinAccount(ctx context.Context, errMsg string) {
	acct, err := c.repo.Account(ctx, protocol.ConnectorIDWeixin)
	if err != nil {
		c.setWeixinErr(ctx, err.Error())
		return
	}
	c.mu.Lock()
	c.wxAcct = acct
	if errMsg != "" {
		c.wxErr = errMsg
	}
	c.mu.Unlock()
	c.notifyChange(ctx)
}

func (c *Service) pauseWeixin(ctx context.Context) {
	until := c.nowMS() + weixinStalePause.Milliseconds()
	if err := c.repo.Pause(ctx, protocol.ConnectorIDWeixin, &until); err != nil {
		c.setWeixinErr(ctx, err.Error())
		return
	}
	c.reloadWeixinAccount(ctx, "WeChat login expired, please scan QR again")
}

// Verify completes a pairing or login verification code for a connector.
func (c *Service) Verify(ctx context.Context, req protocol.ConnectorVerifyInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "verification code required")
	}
	if id == protocol.ConnectorIDWeixin {
		c.mu.Lock()
		if c.wxSigning != nil {
			c.wxSigning.VerifyCode = code
			if c.wxSigning.State == protocol.ConnectorStateVerify {
				c.wxSigning.State = protocol.ConnectorStateScanned
			}
			c.broadcastProgLocked()
		}
		c.mu.Unlock()
		c.notifyChange(ctx)
		return c.statusOf(ctx, id), nil
	}

	now := c.nowMS()
	if err := c.repo.Connect(ctx, id, `{"verified":true}`, "paired-user", nil, now, "verified"); err != nil {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.mu.Lock()
	delete(c.pairCodes, id)
	c.mu.Unlock()
	c.notifyChange(ctx)
	return c.statusOf(ctx, id), nil
}

// Logout disconnects a connector via store.ConnectorService.
func (c *Service) Logout(ctx context.Context, req protocol.ConnectorLogoutInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	if id == protocol.ConnectorIDWeixin {
		c.opMu.Lock()
		c.mu.Lock()
		c.wxLoginTry++
		c.wxSigning = nil
		c.wxPendingChan = nil
		c.wxErr = ""
		c.broadcastProgLocked()
		oldGen := c.wxGen
		c.wxGen = nil
		c.mu.Unlock()

		if oldGen != nil {
			oldGen.Shutdown(5 * time.Second)
		}

		_ = c.repo.Disconnect(ctx, id, "logout")
		c.mu.Lock()
		c.wxAcct = nil
		c.mu.Unlock()
		c.opMu.Unlock()

		c.notifyChange(ctx)
		return c.statusOf(ctx, id), nil
	}

	_ = c.repo.Disconnect(ctx, id, "logout")
	c.mu.Lock()
	delete(c.pairCodes, id)
	c.mu.Unlock()
	c.notifyChange(ctx)
	return c.statusOf(ctx, id), nil
}

// SetChannel binds a connector's routing to a VibeValley channel via store.ConnectorService.
func (c *Service) SetChannel(ctx context.Context, req protocol.ConnectorChannelSetInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	ch := strings.TrimSpace(req.Channel)
	if ch == "" {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "channel id required")
	}
	if err := c.repo.SetChannel(ctx, id, &ch); err != nil {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if id == protocol.ConnectorIDWeixin {
		c.mu.Lock()
		c.wxPendingChan = &ch
		c.mu.Unlock()
		if acct, err := c.repo.Account(ctx, id); err == nil && acct != nil {
			c.mu.Lock()
			c.wxAcct = acct
			c.wxPendingChan = nil
			c.mu.Unlock()
		}
	}
	c.notifyChange(ctx)
	return c.statusOf(ctx, id), nil
}

// OfferChannelMessage queues a new VibeValley channel message to the WeChat outbox when bound and not echoed.
func (c *Service) OfferChannelMessage(ctx context.Context, msg protocol.ChatMessage, defaultChannelID string) {
	if c.closing.Load() || c.repo == nil {
		return
	}
	if msg.SendKey != nil && strings.HasPrefix(*msg.SendKey, "conn:") {
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}

	c.mu.Lock()
	acct := c.wxAcct
	c.mu.Unlock()
	if acct == nil {
		row, err := c.repo.Account(ctx, protocol.ConnectorIDWeixin)
		if err != nil || row == nil {
			return
		}
		acct = row
	}
	if acct.User == "" {
		return
	}

	targetChannel := defaultChannelID
	if acct.Channel != nil && strings.TrimSpace(*acct.Channel) != "" {
		targetChannel = strings.TrimSpace(*acct.Channel)
	}
	if targetChannel == "" || msg.Channel != targetChannel {
		return
	}

	body := text
	if msg.Name != "" && msg.From != localUserParticipant {
		body = msg.Name + ": " + text
	}
	pieces := splitConnectorText(body, weixinMaxChars)
	if len(pieces) == 0 {
		return
	}
	if added, err := c.repo.AddOutgoingOnce(ctx, protocol.ConnectorIDWeixin, msg.Id, pieces, c.nowMS()); err == nil && added {
		c.EnforceOutboxPolicy(ctx, protocol.ConnectorIDWeixin)
		c.wakeWeixinWorker()
		c.notifyChange(ctx)
	}
}
