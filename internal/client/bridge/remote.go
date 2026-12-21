package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

const (
	defaultRemoteDialTimeout           = 5 * time.Second
	defaultRemoteTLSHandshakeTimeout   = 5 * time.Second
	defaultRemoteResponseHeaderTimeout = 15 * time.Second
	defaultRemoteIdleConnTimeout       = 90 * time.Second
	defaultRemoteRequestTimeout        = 30 * time.Second
)

func newRemoteHTTPTransport() *http.Transport {
	return &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   defaultRemoteDialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   defaultRemoteTLSHandshakeTimeout,
		ResponseHeaderTimeout: defaultRemoteResponseHeaderTimeout,
		IdleConnTimeout:       defaultRemoteIdleConnTimeout,
		MaxIdleConnsPerHost:   16,
	}
}

// RemoteTransport speaks VibeValley's /api/v1 HTTP + Bearer + SSE (Last-Event-ID) wire protocol.
type RemoteTransport struct {
	baseURL   string
	token     kitcore.Secret[string]
	client    *http.Client
	sseClient *http.Client

	mu          sync.Mutex
	tasks       *kitcore.TaskGroup
	cancel      context.CancelFunc
	lastEventID string
}

// NewRemoteTransport validates baseURL and prepares an authenticated HTTP/SSE client.
func NewRemoteTransport(baseURL, bearerToken string) (*RemoteTransport, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" || (!strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://")) {
		return nil, errors.New("bridge: invalid remote server URL")
	}
	return &RemoteTransport{
		baseURL: trimmed,
		token:   kitcore.NewSecret(bearerToken),
		client: &http.Client{
			Timeout:   defaultRemoteRequestTimeout,
			Transport: newRemoteHTTPTransport(),
		},
		sseClient: &http.Client{
			// SSE streams stay open indefinitely; only dial/TLS/header timeouts apply.
			Transport: newRemoteHTTPTransport(),
		},
	}, nil
}

// BaseURL returns the normalized remote server URL.
func (rt *RemoteTransport) BaseURL() string { return rt.baseURL }

// Call executes POST /api/v1/<op> with Bearer auth and decodes the envelope.
func (rt *RemoteTransport) Call(ctx context.Context, op string, body json.RawMessage) (CallReply, error) {
	path := strings.ReplaceAll(strings.TrimPrefix(op, "/"), ".", "/")
	url := rt.baseURL + "/api/v1/" + path
	payload := body
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return CallReply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if tok := rt.token.Expose(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := rt.client.Do(req)
	if err != nil {
		return CallReply{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return CallReply{}, err
	}
	if resp.StatusCode >= 400 {
		return CallReply{}, fmt.Errorf("remote call %s: HTTP %d: %s", op, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var env struct {
		protocol.Envelope
		Seq int64 `json:"seq,omitempty"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return CallReply{}, fmt.Errorf("remote call %s: decode envelope: %w", op, err)
	}
	if env.BizCode != 0 {
		return CallReply{}, env.ApiErr()
	}
	return CallReply{Seq: env.Seq, Payload: env.Data}, nil
}

// HydrateAll fetches all 6 initial slices concurrently from GET /api/v1/slice/{name}.
func (rt *RemoteTransport) HydrateAll(ctx context.Context, target *Bridge) error {
	fetchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type sliceResult struct {
		kind protocol.SliceKind
		raw  []byte
		err  error
	}
	results := make([]sliceResult, len(protocol.AllSliceKinds))

	var wg sync.WaitGroup
	tg := kitcore.NewTaskGroup(fetchCtx)
	defer tg.Shutdown(time.Second)

	for i, kind := range protocol.AllSliceKinds {
		idx, k := i, kind
		wg.Add(1)
		if !tg.Go("hydrate-slice-"+string(k), func(runCtx context.Context) {
			defer wg.Done()
			raw, err := rt.fetchSlice(runCtx, k)
			results[idx] = sliceResult{kind: k, raw: raw, err: err}
			if err != nil {
				cancel()
			}
		}) {
			wg.Done()
			results[idx] = sliceResult{kind: k, err: fetchCtx.Err()}
		}
	}
	wg.Wait()

	var bundle protocol.SliceBundle
	for _, res := range results {
		if res.err != nil {
			return res.err
		}
		if err := decodeSliceInto(&bundle, res.kind, res.raw); err != nil {
			return err
		}
	}
	target.ApplyBundle(protocol.SliceMaskAll, bundle)
	return nil
}

func (rt *RemoteTransport) fetchSlice(ctx context.Context, kind protocol.SliceKind) ([]byte, error) {
	url := rt.baseURL + "/api/v1/slice/" + string(kind) + "?once=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if tok := rt.token.Expose(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := rt.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bridge: slice %s HTTP %d", kind, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

// StartSSE subscribes to GET /api/v1/live via kit/core.TaskGroup (zero bare goroutines)
// forwarding slice frames into target and tracking Last-Event-ID for seamless resume.
func (rt *RemoteTransport) StartSSE(parent context.Context, target *Bridge) {
	rt.mu.Lock()
	if rt.cancel != nil {
		rt.cancel()
	}
	ctx, cancel := context.WithCancel(parent)
	tg := kitcore.NewTaskGroup(ctx)
	rt.cancel = cancel
	rt.tasks = tg
	rt.mu.Unlock()

	tg.Go("remote-sse-watch", func(runCtx context.Context) {
		_ = rt.runSSEOnce(runCtx, target)
	})
}

func (rt *RemoteTransport) runSSEOnce(ctx context.Context, target *Bridge) error {
	url := rt.baseURL + "/api/v1/live"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if tok := rt.token.Expose(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rt.mu.Lock()
	lastID := rt.lastEventID
	rt.mu.Unlock()
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}

	sseClient := rt.sseClient
	if sseClient == nil {
		sseClient = rt.client
	}
	resp, err := sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bridge: sse HTTP %d", resp.StatusCode)
	}

	return kitnet.ReadSSEStream(ctx, resp.Body, func(ev kitnet.SSEEvent) (bool, error) {
		if ev.ID != "" {
			rt.mu.Lock()
			rt.lastEventID = ev.ID
			rt.mu.Unlock()
		}
		kindStr := strings.TrimPrefix(ev.Event, "slice:")
		if kind, ok := protocol.ParseSliceKind(kindStr); ok && len(ev.Data) > 0 {
			var bundle protocol.SliceBundle
			if err := decodeSliceInto(&bundle, kind, []byte(ev.Data)); err == nil {
				if idSeq, err := strconv.ParseInt(ev.ID, 10, 64); err == nil && bundle.Seq < idSeq {
					bundle.Seq = idSeq
				}
				target.ApplyBundle(protocol.SliceMaskFor(kind), bundle)
			}
		}
		return false, nil
	})
}

// LastEventID returns the most recent SSE Last-Event-ID watermark observed.
func (rt *RemoteTransport) LastEventID() string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.lastEventID
}

// Close cancels the SSE stream and drains the managed TaskGroup.
func (rt *RemoteTransport) Close() {
	rt.mu.Lock()
	cancel := rt.cancel
	tg := rt.tasks
	rt.cancel = nil
	rt.tasks = nil
	rt.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if tg != nil {
		_ = tg.Shutdown(2 * time.Second)
	}
	if rt.client != nil {
		rt.client.CloseIdleConnections()
	}
	if rt.sseClient != nil {
		rt.sseClient.CloseIdleConnections()
	}
}

func decodeSliceInto(bundle *protocol.SliceBundle, kind protocol.SliceKind, raw []byte) error {
	switch kind {
	case protocol.SliceKindBoard:
		return json.Unmarshal(raw, &bundle.Board)
	case protocol.SliceKindSessions:
		return json.Unmarshal(raw, &bundle.Sessions)
	case protocol.SliceKindCollab:
		return json.Unmarshal(raw, &bundle.Collab)
	case protocol.SliceKindInbox:
		return json.Unmarshal(raw, &bundle.Inbox)
	case protocol.SliceKindOps:
		return json.Unmarshal(raw, &bundle.Ops)
	case protocol.SliceKindFarm:
		return json.Unmarshal(raw, &bundle.Farm)
	default:
		return nil
	}
}
