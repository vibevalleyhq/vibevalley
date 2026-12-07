package domains

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ConnectorService manages external IM bridges (Feishu, QQ, Weixin) persisted via storesql.ConnectorService.
type ConnectorService struct {
	mu        sync.Mutex
	store     *Store
	pairCodes map[protocol.ConnectorID]string
	onChange  func(context.Context)
}

// OpenConnector initializes ConnectorService backed by storesql.ConnectorService.
func OpenConnector(_ context.Context, store *Store) *ConnectorService {
	return &ConnectorService{
		store:     store,
		pairCodes: make(map[protocol.ConnectorID]string),
	}
}

// SetOnChange sets a callback invoked whenever connector statuses change.
func (c *ConnectorService) SetOnChange(fn func(context.Context)) {
	c.mu.Lock()
	c.onChange = fn
	c.mu.Unlock()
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

// Login starts connector pairing or connects with app credentials via storesql.ConnectorService.
func (c *ConnectorService) Login(ctx context.Context, req protocol.ConnectorLoginInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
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
		cb := c.onChange
		c.mu.Unlock()
		if cb != nil {
			cb(ctx)
		}
		return c.statusOf(ctx, id), nil
	}
	code := strings.ToUpper(NewID("")[:6])
	c.mu.Lock()
	c.pairCodes[id] = code
	cb := c.onChange
	c.mu.Unlock()
	if cb != nil {
		cb(ctx)
	}
	return c.statusOf(ctx, id), nil
}

// Verify completes a pairing verification code and connects the connector account.
func (c *ConnectorService) Verify(ctx context.Context, req protocol.ConnectorVerifyInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "verification code required")
	}
	now := c.store.NowMS()
	if err := c.store.SQL.Connector.Connect(ctx, id, `{"verified":true}`, "paired-user", nil, now, "verified"); err != nil {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.mu.Lock()
	delete(c.pairCodes, id)
	cb := c.onChange
	c.mu.Unlock()
	if cb != nil {
		cb(ctx)
	}
	return c.statusOf(ctx, id), nil
}

// Logout disconnects a connector via storesql.ConnectorService.
func (c *ConnectorService) Logout(ctx context.Context, req protocol.ConnectorLogoutInput) (protocol.ConnectorStatus, *protocol.ApiError) {
	id, ok := protocol.ParseConnectorID(req.Id)
	if !ok {
		return protocol.ConnectorStatus{}, protocol.NewApiError(protocol.BizCodeConnectorRefused, "unknown connector id")
	}
	_ = c.store.SQL.Connector.Disconnect(ctx, id, "logout")
	c.mu.Lock()
	delete(c.pairCodes, id)
	cb := c.onChange
	c.mu.Unlock()
	if cb != nil {
		cb(ctx)
	}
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
	c.mu.Lock()
	cb := c.onChange
	c.mu.Unlock()
	if cb != nil {
		cb(ctx)
	}
	return c.statusOf(ctx, id), nil
}
