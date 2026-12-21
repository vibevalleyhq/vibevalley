package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

const (
	// DefaultMaxResponseBytes bounds JSON/envelope responses read from remote HTTP endpoints.
	DefaultMaxResponseBytes int64 = 64 << 20

	defaultRemoteDialTimeout           = 5 * time.Second
	defaultRemoteTLSHandshakeTimeout   = 5 * time.Second
	defaultRemoteResponseHeaderTimeout = 15 * time.Second
	defaultRemoteIdleConnTimeout       = 90 * time.Second
	defaultRemoteRequestTimeout        = 30 * time.Second
)

// IsLoopbackURL reports whether rawURL targets localhost, 127.0.0.0/8, or ::1.
func IsLoopbackURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func newRemoteHTTPTransport(baseURL string) *http.Transport {
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   defaultRemoteDialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   defaultRemoteTLSHandshakeTimeout,
		ResponseHeaderTimeout: defaultRemoteResponseHeaderTimeout,
		IdleConnTimeout:       defaultRemoteIdleConnTimeout,
		MaxIdleConnsPerHost:   16,
	}
	if IsLoopbackURL(baseURL) {
		tr.Proxy = nil
	} else {
		tr.Proxy = http.ProxyFromEnvironment
	}
	return tr
}

// RemoteOption customizes a RemoteTransport (headers, request timeout, etc.).
type RemoteOption func(*RemoteTransport)

// WithHeaderHook installs a callback invoked on every outgoing HTTP and SSE request
// after default Bearer authentication headers are attached.
func WithHeaderHook(fn func(*http.Request)) RemoteOption {
	return func(rt *RemoteTransport) {
		rt.headerHook = fn
	}
}

// WithTimeout overrides the request timeout on the non-SSE HTTP client.
// Passing 0 disables both the overall request timeout and the non-SSE response header timeout
// so long-running RPCs rely on their context deadline.
func WithTimeout(d time.Duration) RemoteOption {
	return func(rt *RemoteTransport) {
		if rt.client != nil {
			rt.client.Timeout = d
			if d == 0 {
				if tr, ok := rt.client.Transport.(*http.Transport); ok && tr != nil {
					tr.ResponseHeaderTimeout = 0
				}
			}
		}
	}
}

// HTTPStatusError is returned when an HTTP endpoint replies with a non-2xx status code.
type HTTPStatusError struct {
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Body)
}

// RawResponse holds the HTTP status code, headers, and bounded response body of an HTTP call.
type RawResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// EnvelopeResponse holds the HTTP status, raw body, and decoded protocol.Envelope
// (plus optional top-level seq) from an /api/v1 HTTP request.
type EnvelopeResponse struct {
	StatusCode int
	RawBody    []byte
	Envelope   protocol.Envelope
	Seq        int64
	Decoded    bool
	DecodeErr  error
}

// OK reports whether the response has a 2xx HTTP status and BizCode == 0.
func (r EnvelopeResponse) OK() bool {
	return r.Decoded && r.StatusCode >= 200 && r.StatusCode < 300 && r.Envelope.BizCode == 0
}

// Data returns the unwrapped envelope payload, defaulting to JSON `null` when empty.
func (r EnvelopeResponse) Data() json.RawMessage {
	if len(r.Envelope.Data) == 0 {
		return json.RawMessage("null")
	}
	return r.Envelope.Data
}

// DecodeEnvelopeResponse decodes a raw HTTP response into a structured EnvelopeResponse.
func DecodeEnvelopeResponse(raw RawResponse) EnvelopeResponse {
	res := EnvelopeResponse{
		StatusCode: raw.StatusCode,
		RawBody:    raw.Body,
	}
	var env struct {
		protocol.Envelope
		Seq int64 `json:"seq,omitempty"`
	}
	if err := json.Unmarshal(raw.Body, &env); err != nil {
		res.DecodeErr = err
		return res
	}
	res.Envelope = env.Envelope
	res.Seq = env.Seq
	res.Decoded = true
	return res
}

// RemoteTransport speaks VibeValley's /api/v1 HTTP + Bearer + SSE (Last-Event-ID) wire protocol.
type RemoteTransport struct {
	baseURL    string
	token      kitcore.Secret[string]
	headerHook func(*http.Request)
	client     *http.Client
	sseClient  *http.Client

	mu          sync.Mutex
	tasks       *kitcore.TaskGroup
	cancel      context.CancelFunc
	lastEventID string
}

// NewRemoteTransport validates baseURL and prepares an authenticated HTTP/SSE client.
func NewRemoteTransport(baseURL, bearerToken string, opts ...RemoteOption) (*RemoteTransport, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" || (!strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://")) {
		return nil, errors.New("bridge: invalid remote server URL")
	}
	rt := &RemoteTransport{
		baseURL: trimmed,
		token:   kitcore.NewSecret(bearerToken),
		client: &http.Client{
			Timeout:   defaultRemoteRequestTimeout,
			Transport: newRemoteHTTPTransport(trimmed),
		},
		sseClient: &http.Client{
			// SSE streams stay open indefinitely; only dial/TLS/header timeouts apply.
			Transport: newRemoteHTTPTransport(trimmed),
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(rt)
		}
	}
	return rt, nil
}

// BaseURL returns the normalized remote server URL.
func (rt *RemoteTransport) BaseURL() string { return rt.baseURL }

// WithoutRedirects returns a derived transport sharing connection pools whose HTTP client
// refuses redirects (http.ErrUseLastResponse), preventing credential/body forwarding on 307/308.
func (rt *RemoteTransport) WithoutRedirects() *RemoteTransport {
	clientCopy := *rt.client
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &RemoteTransport{
		baseURL:    rt.baseURL,
		token:      rt.token,
		headerHook: rt.headerHook,
		client:     &clientCopy,
		sseClient:  rt.sseClient,
	}
}

func (rt *RemoteTransport) attachHeaders(req *http.Request) {
	if tok := rt.token.Expose(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if rt.headerHook != nil {
		rt.headerHook(req)
	}
}

func (rt *RemoteTransport) resolveURL(path string) string {
	if strings.HasPrefix(path, "/") {
		return rt.baseURL + path
	}
	return rt.baseURL + "/" + path
}

// DoRaw executes an authenticated HTTP request against path (relative to baseURL)
// and returns the status, headers, and bounded response body.
func (rt *RemoteTransport) DoRaw(ctx context.Context, method, path, contentType, accept string, body []byte, maxBytes int64) (RawResponse, error) {
	var bodyReader *bytes.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	var req *http.Request
	var err error
	if bodyReader != nil {
		req, err = http.NewRequestWithContext(ctx, method, rt.resolveURL(path), bodyReader)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, rt.resolveURL(path), nil)
	}
	if err != nil {
		return RawResponse{}, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	rt.attachHeaders(req)

	resp, err := rt.client.Do(req)
	if err != nil {
		return RawResponse{}, err
	}
	defer resp.Body.Close()

	limit := maxBytes
	if limit <= 0 {
		limit = DefaultMaxResponseBytes
	}
	if (resp.StatusCode < 200 || resp.StatusCode >= 300) && limit > DefaultMaxResponseBytes {
		limit = DefaultMaxResponseBytes
	}
	raw, err := kitnet.ReadBounded(resp.Body, limit)
	if err != nil {
		return RawResponse{}, err
	}
	return RawResponse{
		StatusCode: resp.StatusCode,
		Header:     resp.Header.Clone(),
		Body:       raw,
	}, nil
}

// CallEnvelope executes POST /api/v1/<op> and returns the decoded EnvelopeResponse.
func (rt *RemoteTransport) CallEnvelope(ctx context.Context, op string, body json.RawMessage) (EnvelopeResponse, error) {
	path := "/api/v1/" + strings.ReplaceAll(strings.TrimPrefix(op, "/"), ".", "/")
	payload := body
	if len(bytes.TrimSpace(payload)) == 0 {
		payload = json.RawMessage("{}")
	}
	raw, err := rt.DoRaw(ctx, http.MethodPost, path, "application/json", "application/json", payload, DefaultMaxResponseBytes)
	if err != nil {
		return EnvelopeResponse{}, err
	}
	return DecodeEnvelopeResponse(raw), nil
}

// GetEnvelope executes GET path and decodes the response as a protocol.Envelope.
func (rt *RemoteTransport) GetEnvelope(ctx context.Context, path string) (EnvelopeResponse, error) {
	raw, err := rt.DoRaw(ctx, http.MethodGet, path, "", "application/json", nil, DefaultMaxResponseBytes)
	if err != nil {
		return EnvelopeResponse{}, err
	}
	return DecodeEnvelopeResponse(raw), nil
}

// PutEnvelope executes PUT path with body and decodes the response as a protocol.Envelope.
func (rt *RemoteTransport) PutEnvelope(ctx context.Context, path, contentType string, body []byte) (EnvelopeResponse, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	raw, err := rt.DoRaw(ctx, http.MethodPut, path, contentType, "application/json", body, DefaultMaxResponseBytes)
	if err != nil {
		return EnvelopeResponse{}, err
	}
	return DecodeEnvelopeResponse(raw), nil
}

// Call executes POST /api/v1/<op> with Bearer auth and decodes the envelope.
func (rt *RemoteTransport) Call(ctx context.Context, op string, body json.RawMessage) (CallReply, error) {
	res, err := rt.CallEnvelope(ctx, op, body)
	if err != nil {
		return CallReply{}, err
	}
	if res.StatusCode >= 400 {
		return CallReply{}, fmt.Errorf("remote call %s: HTTP %d: %s", op, res.StatusCode, strings.TrimSpace(string(res.RawBody)))
	}
	if !res.Decoded {
		return CallReply{}, fmt.Errorf("remote call %s: decode envelope: %w", op, res.DecodeErr)
	}
	if res.Envelope.BizCode != 0 {
		return CallReply{}, res.Envelope.ApiErr()
	}
	return CallReply{Seq: res.Seq, Payload: res.Envelope.Data}, nil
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
	resp, err := rt.DoRaw(ctx, http.MethodGet, "/api/v1/slice/"+string(kind)+"?once=1", "", "application/json", nil, DefaultMaxResponseBytes)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bridge: slice %s HTTP %d", kind, resp.StatusCode)
	}
	return resp.Body, nil
}

// StreamSSE opens an authenticated Server-Sent Events stream at path (relative to baseURL)
// using the long-lived SSE HTTP client and invokes onEvent for each event.
func (rt *RemoteTransport) StreamSSE(ctx context.Context, path, lastEventID string, onEvent func(kitnet.SSEEvent) (bool, error)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.resolveURL(path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	rt.attachHeaders(req)
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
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
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := kitnet.ReadBounded(resp.Body, 4096)
		return &HTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(errBody)),
		}
	}
	return kitnet.ReadSSEStream(ctx, resp.Body, onEvent)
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
	rt.mu.Lock()
	lastID := rt.lastEventID
	rt.mu.Unlock()

	err := rt.StreamSSE(ctx, "/api/v1/live", lastID, func(ev kitnet.SSEEvent) (bool, error) {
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
	if httpErr, ok := errors.AsType[*HTTPStatusError](err); ok {
		return fmt.Errorf("bridge: sse HTTP %d", httpErr.StatusCode)
	}
	return err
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
