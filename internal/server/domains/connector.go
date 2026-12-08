package domains

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
	"vibevalley.dev/vibevalley/kit/core"
)

const (
	weixinStalePause = 60 * time.Minute
)

// ConnectorOptions configures external IM bridge endpoints, polling, and retry timing.
type ConnectorOptions struct {
	WeixinBaseURL string
	HTTPClient    *http.Client
	Moment        time.Duration
	Reconnect     time.Duration
	RetryFirst    time.Duration
	RetryMost     time.Duration
	OutboxPoll    time.Duration
}

// DefaultConnectorOptions returns production defaults for external IM bridges.
func DefaultConnectorOptions() ConnectorOptions {
	return ConnectorOptions{
		WeixinBaseURL: WeixinDefaultBaseURL,
		Moment:        1500 * time.Millisecond,
		Reconnect:     2 * time.Second,
		RetryFirst:    30 * time.Second,
		RetryMost:     30 * time.Minute,
		OutboxPoll:    60 * time.Second,
	}
}

func normalizeConnectorOptions(opts ConnectorOptions) ConnectorOptions {
	def := DefaultConnectorOptions()
	if strings.TrimSpace(opts.WeixinBaseURL) == "" {
		opts.WeixinBaseURL = def.WeixinBaseURL
	}
	if opts.Moment <= 0 {
		opts.Moment = def.Moment
	}
	if opts.Reconnect <= 0 {
		opts.Reconnect = def.Reconnect
	}
	if opts.RetryFirst <= 0 {
		opts.RetryFirst = def.RetryFirst
	}
	if opts.RetryMost <= 0 {
		opts.RetryMost = def.RetryMost
	}
	if opts.OutboxPoll <= 0 {
		opts.OutboxPoll = def.OutboxPoll
	}
	return opts
}

// ConnectorInboundDispatch describes an authenticated inbound IM message handed to the host.
type ConnectorInboundDispatch struct {
	Connector       protocol.ConnectorID
	InboundID       string
	Text            string
	SendKey         string
	QuotedMessageID *string
	BoundChannelID  *string
}

// ConnectorHost connects a ConnectorService to channels without importing domain siblings directly.
type ConnectorHost interface {
	ChannelName(ctx context.Context, channelID *string) string
	HandleInbound(ctx context.Context, req ConnectorInboundDispatch) (deliveredID string, replyText string, err error)
}

type connectorSigningIn struct {
	Attempt    uint64
	State      protocol.ConnectorState
	QR         string
	VerifyCode string
}

// ConnectorService manages external IM bridges (Feishu, QQ, Weixin) persisted via storesql.ConnectorService.
type ConnectorService struct {
	opMu      sync.Mutex
	mu        sync.Mutex
	store     *Store
	opts      ConnectorOptions
	wx        *weixinClient
	host      ConnectorHost
	pairCodes map[protocol.ConnectorID]string
	onChange  func(context.Context)

	wxGen         *core.TaskGroup
	wxAcct        *storesql.ConnectorAccountRow
	wxSigning     *connectorSigningIn
	wxPendingChan *string
	wxErr         string
	wxLoginTry    uint64
	wxProgCh      chan struct{}
	wxWakeCh      chan struct{}
	closing       atomic.Bool
}

// OpenConnector initializes ConnectorService with default options backed by storesql.ConnectorService.
func OpenConnector(ctx context.Context, store *Store) *ConnectorService {
	return OpenConnectorWithOptions(ctx, store, DefaultConnectorOptions())
}

// OpenConnectorWithOptions initializes ConnectorService with explicit endpoint/timing options.
func OpenConnectorWithOptions(_ context.Context, store *Store, opts ConnectorOptions) *ConnectorService {
	norm := normalizeConnectorOptions(opts)
	return &ConnectorService{
		store:     store,
		opts:      norm,
		wx:        newWeixinClient(norm.WeixinBaseURL, norm.HTTPClient),
		pairCodes: make(map[protocol.ConnectorID]string),
		wxProgCh:  make(chan struct{}),
		wxWakeCh:  make(chan struct{}, 1),
	}
}

func (c *ConnectorService) rootContext() context.Context {
	if c.store != nil && c.store.Tasks != nil {
		return c.store.Tasks.Context()
	}
	return context.Background()
}

// SetHost wires the L4 orchestration host used for inbound dispatch and channel display names.
func (c *ConnectorService) SetHost(host ConnectorHost) {
	c.mu.Lock()
	c.host = host
	c.mu.Unlock()
}

// SetOnChange sets a callback invoked whenever connector statuses change.
func (c *ConnectorService) SetOnChange(fn func(context.Context)) {
	c.mu.Lock()
	c.onChange = fn
	c.mu.Unlock()
}

func (c *ConnectorService) notifyChange(ctx context.Context) {
	if c.closing.Load() {
		return
	}
	c.mu.Lock()
	cb := c.onChange
	c.mu.Unlock()
	if cb != nil {
		cb(ctx)
	}
}

func (c *ConnectorService) broadcastProgLocked() {
	if c.wxProgCh != nil {
		close(c.wxProgCh)
	}
	c.wxProgCh = make(chan struct{})
}

func (c *ConnectorService) wakeWeixinWorker() {
	select {
	case c.wxWakeCh <- struct{}{}:
	default:
	}
}

// Start loads persisted connector accounts, recovers in-flight outbox claims, and starts workers.
func (c *ConnectorService) Start(ctx context.Context) {
	if c.closing.Load() || c.store == nil || c.store.SQL == nil || c.store.SQL.Connector == nil {
		return
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if c.closing.Load() {
		return
	}

	acct, err := c.store.SQL.Connector.Account(ctx, protocol.ConnectorIDWeixin)
	if err != nil {
		c.mu.Lock()
		c.wxErr = err.Error()
		c.mu.Unlock()
		c.notifyChange(ctx)
		return
	}
	if acct == nil {
		return
	}
	var parsed weixinKeys
	if err := json.Unmarshal([]byte(acct.Secrets), &parsed); err != nil || parsed.Token == "" {
		c.mu.Lock()
		c.wxAcct = acct
		c.wxErr = "saved WeChat credentials cannot be decoded; please scan QR again"
		c.mu.Unlock()
		c.notifyChange(ctx)
		return
	}
	_, _ = c.store.SQL.Connector.RecoverProcessingOutbox(ctx)

	c.mu.Lock()
	c.wxAcct = acct
	if c.wxGen == nil && !c.closing.Load() {
		c.wxGen = c.startWeixinConnectedLocked()
	}
	c.mu.Unlock()
	c.notifyChange(ctx)
}

// Close stops all background connector workers and waits cooperatively for shutdown.
func (c *ConnectorService) Close() {
	c.closing.Store(true)
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()
	c.wxLoginTry++
	c.wxSigning = nil
	c.broadcastProgLocked()
	old := c.wxGen
	c.wxGen = nil
	c.mu.Unlock()

	if old != nil {
		old.Shutdown(5 * time.Second)
	}
}

// Statuses returns all connector statuses from storesql.ConnectorService in deterministic order.
func (c *ConnectorService) Statuses(ctx context.Context) []protocol.ConnectorStatus {
	out := make([]protocol.ConnectorStatus, 0, len(protocol.AllConnectorIDs))
	for _, id := range protocol.AllConnectorIDs {
		out = append(out, c.statusOf(ctx, id))
	}
	return out
}

func (c *ConnectorService) statusOf(ctx context.Context, id protocol.ConnectorID) protocol.ConnectorStatus {
	if id == protocol.ConnectorIDWeixin {
		return c.weixinStatusOf(ctx)
	}
	st := protocol.ConnectorStatus{Id: id, State: protocol.ConnectorStateOff}
	acct, err := c.store.SQL.Connector.Account(ctx, id)
	if err == nil && acct != nil {
		st.Channel = acct.Channel
		st.User = &acct.User
		st.Since = &acct.ConnectedAt
		if acct.PausedUntil > 0 {
			pu := acct.PausedUntil
			st.PausedUntil = &pu
		}
		if acct.PausedUntil > c.store.NowMS() {
			st.State = protocol.ConnectorStatePaused
		} else {
			st.State = protocol.ConnectorStateConnected
		}
		if pending, err := c.store.SQL.Connector.CountPending(ctx, id); err == nil {
			st.Pending = pending
		}
		return st
	}
	c.mu.Lock()
	code := c.pairCodes[id]
	c.mu.Unlock()
	if code != "" {
		st.State = protocol.ConnectorStatePairing
		st.PairCode = code
	}
	return st
}

func (c *ConnectorService) weixinStatusOf(ctx context.Context) protocol.ConnectorStatus {
	st := protocol.ConnectorStatus{
		Id:    protocol.ConnectorIDWeixin,
		State: protocol.ConnectorStateOff,
	}
	if c.store != nil && c.store.SQL != nil && c.store.SQL.Connector != nil {
		if pending, err := c.store.SQL.Connector.CountPending(ctx, protocol.ConnectorIDWeixin); err == nil {
			st.Pending = pending
		}
	}

	c.mu.Lock()
	acct := c.wxAcct
	var signingCopy *connectorSigningIn
	if c.wxSigning != nil {
		cp := *c.wxSigning
		signingCopy = &cp
	}
	host := c.host
	errMsg := c.wxErr
	c.mu.Unlock()

	if acct == nil && c.store != nil && c.store.SQL != nil && c.store.SQL.Connector != nil {
		if row, err := c.store.SQL.Connector.Account(ctx, protocol.ConnectorIDWeixin); err == nil && row != nil {
			acct = row
			c.mu.Lock()
			if c.wxAcct == nil {
				c.wxAcct = row
			}
			c.mu.Unlock()
		}
	}

	st.Error = errMsg
	if acct != nil {
		if host != nil {
			if chName := host.ChannelName(ctx, acct.Channel); chName != "" {
				st.Channel = &chName
			}
		} else if acct.Channel != nil && *acct.Channel != "" {
			ch := *acct.Channel
			st.Channel = &ch
		}
	}

	if signingCopy != nil {
		st.State = signingCopy.State
		st.Qr = signingCopy.QR
		return st
	}

	if acct == nil {
		return st
	}

	since := acct.ConnectedAt
	st.Since = &since
	if acct.User == "" {
		st.State = protocol.ConnectorStatePairing
		st.PairCode = acct.PairCode
		return st
	}

	nowMS := c.store.NowMS()
	if acct.PausedUntil > nowMS {
		st.State = protocol.ConnectorStatePaused
		pu := acct.PausedUntil
		st.PausedUntil = &pu
	} else {
		st.State = protocol.ConnectorStateConnected
	}
	shortUser := shortConnectorID(acct.User)
	st.User = &shortUser
	if acct.LastInbound != 0 {
		last := acct.LastInbound
		st.LastInbound = &last
	}
	return st
}

// Login starts connector pairing or connects with app credentials via storesql.ConnectorService.
func (c *ConnectorService) Login(ctx context.Context, req protocol.ConnectorLoginInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	if id == protocol.ConnectorIDWeixin {
		return c.loginWeixin(ctx, req)
	}

	now := c.store.NowMS()
	if req.AppId != nil && strings.TrimSpace(*req.AppId) != "" {
		type creds struct {
			AppID  string `json:"appId"`
			Secret string `json:"secret,omitempty"`
		}
		raw, _ := json.Marshal(creds{AppID: strings.TrimSpace(*req.AppId), Secret: derefStr(req.Secret)})
		if err := c.store.SQL.Connector.Connect(ctx, id, string(raw), strings.TrimSpace(*req.AppId), nil, now, "reconnected"); err != nil {
			return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		c.mu.Lock()
		delete(c.pairCodes, id)
		c.mu.Unlock()
		c.notifyChange(ctx)
		return c.statusOf(ctx, id), nil
	}
	code := strings.ToUpper(NewID("")[:6])
	c.mu.Lock()
	c.pairCodes[id] = code
	c.mu.Unlock()
	c.notifyChange(ctx)
	return c.statusOf(ctx, id), nil
}

func (c *ConnectorService) loginWeixin(ctx context.Context, req protocol.ConnectorLoginInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	if c.closing.Load() {
		return c.statusOf(ctx, protocol.ConnectorIDWeixin), nil
	}
	force := req.Force != nil && *req.Force

	c.opMu.Lock()
	c.mu.Lock()
	if c.wxSigning != nil && !force {
		attempt := c.wxLoginTry
		progCh := c.wxProgCh
		c.mu.Unlock()
		c.opMu.Unlock()
		c.waitWeixinMoment(ctx, attempt, progCh)
		return c.statusOf(ctx, protocol.ConnectorIDWeixin), nil
	}

	c.wxLoginTry++
	attempt := c.wxLoginTry
	c.wxErr = ""
	c.wxSigning = &connectorSigningIn{
		Attempt: attempt,
		State:   protocol.ConnectorStateWaiting,
	}
	c.broadcastProgLocked()
	oldGen := c.wxGen
	c.wxGen = nil
	c.mu.Unlock()

	if oldGen != nil {
		oldGen.Shutdown(5 * time.Second)
	}

	var progCh chan struct{}
	gen := core.NewTaskGroup(c.rootContext())
	c.mu.Lock()
	if !c.closing.Load() && c.wxLoginTry == attempt {
		c.wxGen = gen
		progCh = c.wxProgCh
		gen.Go("connector.weixin.login", func(genCtx context.Context) {
			defer gen.Shutdown(0)
			c.runWeixinLogin(genCtx, attempt)
		})
	} else {
		gen.Shutdown(0)
	}
	c.mu.Unlock()
	c.opMu.Unlock()

	c.notifyChange(ctx)
	c.waitWeixinMoment(ctx, attempt, progCh)
	return c.statusOf(ctx, protocol.ConnectorIDWeixin), nil
}

func (c *ConnectorService) waitWeixinMoment(ctx context.Context, attempt uint64, progCh chan struct{}) {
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

func (c *ConnectorService) runWeixinLogin(genCtx context.Context, attempt uint64) {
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

func (c *ConnectorService) finishWeixinLogin(genCtx context.Context, attempt uint64, linked connectorLinked, fail *connectorFailure) {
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
		now := c.store.NowMS()
		if err := c.store.SQL.Connector.Connect(genCtx, protocol.ConnectorIDWeixin, linked.KeysJSON, linked.User, nil, now, "switched"); err != nil {
			failureMsg = err.Error()
		} else if pendingChan != nil && *pendingChan != "" {
			_ = c.store.SQL.Connector.SetChannel(genCtx, protocol.ConnectorIDWeixin, pendingChan)
		}
	}

	acct, acctErr := c.store.SQL.Connector.Account(genCtx, protocol.ConnectorIDWeixin)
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

func (c *ConnectorService) startWeixinConnectedLocked() *core.TaskGroup {
	gen := core.NewTaskGroup(c.rootContext())
	gen.Go("connector.weixin.receive", c.runWeixinReceive)
	gen.Go("connector.weixin.work", c.runWeixinWork)
	return gen
}

func (c *ConnectorService) runWeixinReceive(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil && !c.closing.Load() {
		acct, err := c.store.SQL.Connector.Account(ctx, protocol.ConnectorIDWeixin)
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

		nowMS := c.store.NowMS()
		if acct.PausedUntil > nowMS {
			wait := time.Duration(acct.PausedUntil-nowMS) * time.Millisecond
			if !sleepContext(ctx, wait) {
				return
			}
			_ = c.store.SQL.Connector.Pause(ctx, protocol.ConnectorIDWeixin, nil)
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
			rows := make([]storesql.ConnectorInboundRow, 0, len(msgs))
			for _, m := range msgs {
				extID := m.ID
				if extID == "" {
					extID = NewID("wx")
				}
				rows = append(rows, storesql.ConnectorInboundRow{
					ID:     extID,
					From:   m.From,
					Text:   m.Text,
					Reply:  m.Reply,
					Quoted: m.Quoted,
				})
			}
			ok, err := c.store.SQL.Connector.Accept(acceptCtx, protocol.ConnectorIDWeixin, rows, nextCursor, c.store.NowMS())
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

func (c *ConnectorService) runWeixinWork(ctx context.Context) {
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
			if nextAt, err := c.store.SQL.Connector.NextPendingOutgoingAt(ctx, protocol.ConnectorIDWeixin); err == nil && nextAt != nil {
				delayMS := max(*nextAt-c.store.NowMS(), 1)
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

func (c *ConnectorService) outboxBackoffDelay(attempt int64) time.Duration {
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

func (c *ConnectorService) drainWeixinInbox(ctx context.Context) error {
	pending, err := c.store.SQL.Connector.PendingInbound(ctx, protocol.ConnectorIDWeixin)
	if err != nil {
		return err
	}
	for _, m := range pending {
		if ctx.Err() != nil || c.closing.Load() {
			return nil
		}
		acct, err := c.store.SQL.Connector.Account(ctx, protocol.ConnectorIDWeixin)
		if err != nil {
			return err
		}
		if acct == nil {
			return nil
		}
		if acct.User == "" || m.From != acct.User {
			if err := c.store.SQL.Connector.Delivered(ctx, protocol.ConnectorIDWeixin, m.ID, nil); err != nil {
				return err
			}
			continue
		}

		nowMS := c.store.NowMS()
		if err := c.store.SQL.Connector.Replied(ctx, protocol.ConnectorIDWeixin, m.Reply, nowMS); err != nil {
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
				if qid, qErr := c.store.SQL.Connector.MessageOfExt(ctx, protocol.ConnectorIDWeixin, m.Quoted); qErr == nil {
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
				if added, err := c.store.SQL.Connector.AddOutgoingOnce(ctx, protocol.ConnectorIDWeixin, receiptID, pieces, c.store.NowMS()); err == nil && added {
					c.notifyChange(ctx)
				}
			}
		}

		if err := c.store.SQL.Connector.Delivered(ctx, protocol.ConnectorIDWeixin, m.ID, deliveredPtr); err != nil {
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

func coalesceWeixinOutbox(rows []storesql.ConnectorOutgoingRow) []connectorOutboxBatch {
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

func (c *ConnectorService) drainWeixinOutbox(ctx context.Context) bool {
	acct, err := c.store.SQL.Connector.Account(ctx, protocol.ConnectorIDWeixin)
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

	nowMS := c.store.NowMS()
	if acct.PausedUntil > nowMS {
		return true
	}
	_, _ = c.store.SQL.Connector.ReclaimExpiredOutbox(ctx, nowMS)
	rows, err := c.store.SQL.Connector.PendingOutgoingDue(ctx, protocol.ConnectorIDWeixin, nowMS)
	if err != nil {
		c.setWeixinErr(ctx, err.Error())
		return false
	}
	if len(rows) == 0 {
		return true
	}

	leaseMS := storesql.DefaultConnectorOutboxLeaseMs
	batches := coalesceWeixinOutbox(rows)
	for _, batch := range batches {
		claimed, err := c.store.SQL.Connector.ClaimOutgoing(ctx, batch.seqs, c.store.NowMS(), leaseMS)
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
				_ = c.store.SQL.Connector.NotSent(context.Background(), batch.seqs, "")
				return false
			}
			extID, fail := c.wx.send(ctx, keys, acct.User, piece, acct.ReplyContext)
			if fail != nil {
				_ = c.store.SQL.Connector.NotSent(context.Background(), batch.seqs, fail.Message)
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
		if err := c.store.SQL.Connector.Sent(ctx, batch.seqs, c.store.NowMS(), lastExt); err != nil {
			c.setWeixinErr(ctx, err.Error())
			return false
		}
		c.clearTransientWeixinErr(ctx)
		c.notifyChange(ctx)
	}
	return true
}

func (c *ConnectorService) setWeixinErr(ctx context.Context, msg string) {
	c.mu.Lock()
	changed := c.wxErr != msg
	c.wxErr = msg
	c.mu.Unlock()
	if changed {
		c.notifyChange(ctx)
	}
}

func (c *ConnectorService) clearTransientWeixinErr(ctx context.Context) {
	nowMS := c.store.NowMS()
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

func (c *ConnectorService) reloadWeixinAccount(ctx context.Context, errMsg string) {
	acct, err := c.store.SQL.Connector.Account(ctx, protocol.ConnectorIDWeixin)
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

func (c *ConnectorService) pauseWeixin(ctx context.Context) {
	until := c.store.NowMS() + weixinStalePause.Milliseconds()
	if err := c.store.SQL.Connector.Pause(ctx, protocol.ConnectorIDWeixin, &until); err != nil {
		c.setWeixinErr(ctx, err.Error())
		return
	}
	c.reloadWeixinAccount(ctx, "WeChat login expired, please scan QR again")
}

// Verify completes a pairing or login verification code for a connector.
func (c *ConnectorService) Verify(ctx context.Context, req protocol.ConnectorVerifyInput) (protocol.ConnectorStatus, *protocol.ApiError) {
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

	now := c.store.NowMS()
	if err := c.store.SQL.Connector.Connect(ctx, id, `{"verified":true}`, "paired-user", nil, now, "verified"); err != nil {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.mu.Lock()
	delete(c.pairCodes, id)
	c.mu.Unlock()
	c.notifyChange(ctx)
	return c.statusOf(ctx, id), nil
}

// Logout disconnects a connector via storesql.ConnectorService.
func (c *ConnectorService) Logout(ctx context.Context, req protocol.ConnectorLogoutInput) (protocol.ConnectorStatus, *protocol.ApiError) {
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

		_ = c.store.SQL.Connector.Disconnect(ctx, id, "logout")
		c.mu.Lock()
		c.wxAcct = nil
		c.mu.Unlock()
		c.opMu.Unlock()

		c.notifyChange(ctx)
		return c.statusOf(ctx, id), nil
	}

	_ = c.store.SQL.Connector.Disconnect(ctx, id, "logout")
	c.mu.Lock()
	delete(c.pairCodes, id)
	c.mu.Unlock()
	c.notifyChange(ctx)
	return c.statusOf(ctx, id), nil
}

// SetChannel binds a connector's routing to a VibeValley channel via storesql.ConnectorService.
func (c *ConnectorService) SetChannel(ctx context.Context, req protocol.ConnectorChannelSetInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	ch := strings.TrimSpace(req.Channel)
	if ch == "" {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "channel id required")
	}
	if err := c.store.SQL.Connector.SetChannel(ctx, id, &ch); err != nil {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if id == protocol.ConnectorIDWeixin {
		c.mu.Lock()
		c.wxPendingChan = &ch
		c.mu.Unlock()
		if acct, err := c.store.SQL.Connector.Account(ctx, id); err == nil && acct != nil {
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
func (c *ConnectorService) OfferChannelMessage(ctx context.Context, msg protocol.ChatMessage, defaultChannelID string) {
	if c.closing.Load() || c.store == nil || c.store.SQL == nil || c.store.SQL.Connector == nil {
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
		row, err := c.store.SQL.Connector.Account(ctx, protocol.ConnectorIDWeixin)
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
	if added, err := c.store.SQL.Connector.AddOutgoingOnce(ctx, protocol.ConnectorIDWeixin, msg.Id, pieces, c.store.NowMS()); err == nil && added {
		c.wakeWeixinWorker()
		c.notifyChange(ctx)
	}
}

// PruneHistory removes delivered connector history older than the retention window.
func (c *ConnectorService) PruneHistory(ctx context.Context) {
	if c.store == nil || c.store.SQL == nil || c.store.SQL.Connector == nil {
		return
	}
	const keptMS = 30 * 24 * 60 * 60 * 1000
	cutoff := c.store.NowMS() - keptMS
	_ = c.store.SQL.Connector.Prune(ctx, cutoff)
}
