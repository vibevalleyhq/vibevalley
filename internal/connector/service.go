// Package connector implements the isolated external IM bridge service (Weixin iLink + outbox).
// It explicitly depends only on store.ConnectorRepo, kit/core.Clock, TaskGroup, and callbacks.
package connector

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	weixinStalePause     = 60 * time.Minute
	localUserParticipant = "user:self"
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

// Deps declares the explicit, immutable dependencies of the Connector service.
type Deps struct {
	Repo           *store.ConnectorRepo
	Clock          core.Clock
	Tasks          *core.TaskGroup
	Options        ConnectorOptions
	Host           ConnectorHost
	OutboxSettings func() protocol.ConnectorOutboxSettings
	SyncSlices     func(context.Context, protocol.SliceMask)
	BumpDomain     func(...protocol.DomainStampKind)
}

// Service manages external IM bridges (Feishu, QQ, Weixin) persisted via store.ConnectorRepo.
type Service struct {
	opMu           sync.Mutex
	mu             sync.Mutex
	repo           *store.ConnectorRepo
	clock          core.Clock
	tasks          *core.TaskGroup
	syncSlices     func(context.Context, protocol.SliceMask)
	bumpDomain     func(...protocol.DomainStampKind)
	opts           ConnectorOptions
	wx             *weixinClient
	host           ConnectorHost
	pairCodes      map[protocol.ConnectorID]string
	outboxSettings func() protocol.ConnectorOutboxSettings

	wxGen         *core.TaskGroup
	wxAcct        *store.ConnectorAccountRow
	wxSigning     *connectorSigningIn
	wxPendingChan *string
	wxErr         string
	wxLoginTry    uint64
	wxProgCh      chan struct{}
	wxWakeCh      chan struct{}
	closing       atomic.Bool
}

// New initializes Connector Service with explicit narrow dependencies.
func New(deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = core.SystemClock{}
	}
	norm := normalizeConnectorOptions(deps.Options)
	return &Service{
		repo:           deps.Repo,
		clock:          clk,
		tasks:          deps.Tasks,
		syncSlices:     deps.SyncSlices,
		bumpDomain:     deps.BumpDomain,
		opts:           norm,
		wx:             newWeixinClient(norm.WeixinBaseURL, norm.HTTPClient),
		host:           deps.Host,
		outboxSettings: deps.OutboxSettings,
		pairCodes:      make(map[protocol.ConnectorID]string),
		wxProgCh:       make(chan struct{}),
		wxWakeCh:       make(chan struct{}, 1),
	}
}

func (c *Service) nowMS() int64 {
	return c.clock.Now().UnixMilli()
}

func (c *Service) rootContext() context.Context {
	if c.tasks != nil {
		return c.tasks.Context()
	}
	return context.Background()
}

// SetHost wires the L4 orchestration host used for inbound dispatch and channel display names.
func (c *Service) SetHost(host ConnectorHost) {
	c.mu.Lock()
	c.host = host
	c.mu.Unlock()
}

func (c *Service) notifyChange(ctx context.Context) {
	if c.closing.Load() {
		return
	}
	if c.syncSlices != nil {
		c.syncSlices(ctx, protocol.SliceMaskCollab)
	}
}

func (c *Service) notifyInMemoryChange(ctx context.Context) {
	if c.closing.Load() {
		return
	}
	if c.bumpDomain != nil {
		c.bumpDomain(protocol.StampConnectors)
	}
	c.notifyChange(ctx)
}

func (c *Service) broadcastProgLocked() {
	if c.wxProgCh != nil {
		close(c.wxProgCh)
	}
	c.wxProgCh = make(chan struct{})
}

func (c *Service) wakeWeixinWorker() {
	select {
	case c.wxWakeCh <- struct{}{}:
	default:
	}
}

// Start loads persisted connector accounts, recovers in-flight outbox claims, and starts workers.
func (c *Service) Start(ctx context.Context) {
	if c.closing.Load() || c.repo == nil {
		return
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if c.closing.Load() {
		return
	}

	acct, err := c.repo.Account(ctx, protocol.ConnectorIDWeixin)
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
	_, _ = c.repo.RecoverProcessingOutbox(ctx)

	c.mu.Lock()
	c.wxAcct = acct
	if c.wxGen == nil && !c.closing.Load() {
		c.wxGen = c.startWeixinConnectedLocked()
	}
	c.mu.Unlock()
	c.notifyChange(ctx)
}

// Close stops all background connector workers and waits cooperatively for shutdown.
func (c *Service) Close() {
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

// Statuses returns all connector statuses from store.ConnectorRepo in deterministic order.
func (c *Service) Statuses(ctx context.Context) []protocol.ConnectorStatus {
	out := make([]protocol.ConnectorStatus, 0, len(protocol.AllConnectorIDs))
	for _, id := range protocol.AllConnectorIDs {
		out = append(out, c.statusOf(ctx, id))
	}
	return out
}

func (c *Service) statusOf(ctx context.Context, id protocol.ConnectorID) protocol.ConnectorStatus {
	if id == protocol.ConnectorIDWeixin {
		return c.weixinStatusOf(ctx)
	}
	st := protocol.ConnectorStatus{Id: id, State: protocol.ConnectorStateOff}
	acct, err := c.repo.Account(ctx, id)
	if err == nil && acct != nil {
		st.Channel = acct.Channel
		st.User = &acct.User
		st.Since = &acct.ConnectedAt
		if acct.PausedUntil > 0 {
			pu := acct.PausedUntil
			st.PausedUntil = &pu
		}
		if acct.PausedUntil > c.nowMS() {
			st.State = protocol.ConnectorStatePaused
		} else {
			st.State = protocol.ConnectorStateConnected
		}
		if pending, err := c.repo.CountPending(ctx, id); err == nil {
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

func (c *Service) weixinStatusOf(ctx context.Context) protocol.ConnectorStatus {
	st := protocol.ConnectorStatus{
		Id:    protocol.ConnectorIDWeixin,
		State: protocol.ConnectorStateOff,
	}
	if c.repo != nil {
		if pending, err := c.repo.CountPending(ctx, protocol.ConnectorIDWeixin); err == nil {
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

	if acct == nil && c.repo != nil {
		if row, err := c.repo.Account(ctx, protocol.ConnectorIDWeixin); err == nil && row != nil {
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

	nowMS := c.nowMS()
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

// Login starts connector pairing or connects with app credentials via store.ConnectorRepo.
func (c *Service) Login(ctx context.Context, req protocol.ConnectorLoginInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	if id == protocol.ConnectorIDWeixin {
		return c.loginWeixin(ctx, req)
	}

	now := c.nowMS()
	if req.AppId != nil && strings.TrimSpace(*req.AppId) != "" {
		type creds struct {
			AppID  string `json:"appId"`
			Secret string `json:"secret,omitempty"`
		}
		raw, _ := json.Marshal(creds{AppID: strings.TrimSpace(*req.AppId), Secret: core.DerefString(req.Secret)})
		if err := c.repo.Connect(ctx, id, string(raw), strings.TrimSpace(*req.AppId), nil, now, "reconnected"); err != nil {
			return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		c.mu.Lock()
		delete(c.pairCodes, id)
		c.mu.Unlock()
		c.notifyChange(ctx)
		return c.statusOf(ctx, id), nil
	}
	code := strings.ToUpper(core.PrefixedID("")[:6])
	c.mu.Lock()
	c.pairCodes[id] = code
	c.mu.Unlock()
	c.notifyInMemoryChange(ctx)
	return c.statusOf(ctx, id), nil
}

func (c *Service) loginWeixin(ctx context.Context, req protocol.ConnectorLoginInput) (protocol.ConnectorStatus, *protocol.ApiError) {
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

	c.notifyInMemoryChange(ctx)
	c.waitWeixinMoment(ctx, attempt, progCh)
	return c.statusOf(ctx, protocol.ConnectorIDWeixin), nil
}
