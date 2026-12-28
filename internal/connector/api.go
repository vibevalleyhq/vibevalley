package connector

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

// DefaultWeixinBaseURL is the default WeChat iLink bot endpoint.
const DefaultWeixinBaseURL = "https://ilinkai.weixin.qq.com"

// Options configures external IM bridge endpoints, polling, and retry timing.
type Options struct {
	WeixinBaseURL string
	HTTPClient    *http.Client
	Moment        time.Duration
	Reconnect     time.Duration
	RetryFirst    time.Duration
	RetryMost     time.Duration
	OutboxPoll    time.Duration
}

// InboundDispatch describes an authenticated inbound IM message handed to the host.
type InboundDispatch struct {
	Connector       protocol.ConnectorID
	InboundID       string
	Text            string
	SendKey         string
	QuotedMessageID *string
	BoundChannelID  *string
}

// Host connects a connector Service to channels without importing domain siblings directly.
type Host interface {
	ChannelName(ctx context.Context, channelID *string) string
	ChannelExists(ctx context.Context, channelID string) bool
	HandleInbound(ctx context.Context, req InboundDispatch) (deliveredID string, replyText string, err error)
}

// Deps declares the explicit, immutable dependencies of the Connector service.
type Deps struct {
	Repo           *store.ConnectorRepo
	Clock          core.Clock
	Tasks          *core.TaskGroup
	Options        Options
	Host           Host
	OutboxSettings func() protocol.ConnectorOutboxSettings
	MarkDirty      func(protocol.SliceMask)
	BumpDomain     func(...protocol.DomainStampKind)
}

// Service manages external IM bridges (Weixin iLink) persisted via store.ConnectorRepo.
type Service struct {
	opMu           sync.Mutex
	mu             sync.Mutex
	repo           *store.ConnectorRepo
	clock          core.Clock
	tasks          *core.TaskGroup
	markDirty      func(protocol.SliceMask)
	bumpDomain     func(...protocol.DomainStampKind)
	opts           Options
	wx             *weixinClient
	host           Host
	pairCodes      map[protocol.ConnectorID]string
	outboxSettings func() protocol.ConnectorOutboxSettings

	wxGen         *core.TaskGroup
	wxSigning     *connectorSigningIn
	wxPendingChan *string
	wxErr         string
	wxLoginTry    uint64
	wxProgCh      chan struct{}
	wxWakeCh      chan struct{}
	closing       atomic.Bool
}

// DefaultOptions returns production defaults for external IM bridges.
func DefaultOptions() Options {
	return defaultOptions()
}

// New initializes a connector Service with explicit narrow dependencies.
func New(deps Deps) *Service {
	return newService(deps)
}
