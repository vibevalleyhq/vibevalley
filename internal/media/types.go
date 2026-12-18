// Package media implements VibeValley's L1 media domain:
// container/image/audio validation, SSRF-guarded downloads, MOSS multimodal
// vendor pipelines, 11-state media job engine, streamed speech delivery, and
// confined workspace media imports.
package media

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

func refusedErr(key string) *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeMediaRefused, mediaMessage(key))
}

func missingErr() *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeMediaNotFound, mediaMessage("missing"))
}

func mediaMessage(key string) string {
	switch key {
	case "inputInvalid":
		return "media input is invalid"
	case "inputStorage":
		return "media input storage is unavailable"
	case "audioInvalid":
		return "audio request is invalid"
	case "audioAccountChanged":
		return "audio provider account changed"
	case "audioCleanupPending":
		return "remote audio cleanup is pending"
	case "audioRejected":
		return "audio generation was rejected"
	case "audioUnknown":
		return "audio generation outcome is unknown"
	case "audioPollingPaused":
		return "audio polling paused"
	case "invalid":
		return "media request is invalid"
	case "missing":
		return "media job not found"
	case "reusedId":
		return "media job id was already used with different parameters"
	case "busy":
		return "media job is busy"
	case "canceled":
		return "media job was canceled"
	case "restarted":
		return "media job interrupted by restart"
	case "noDownload":
		return "media job has no downloadable result"
	case "downloadFailed":
		return "image download failed"
	case "speechDownloadFailed":
		return "audio download failed"
	case "speechInvalid":
		return "speech request is invalid"
	case "speechChanged":
		return "speech provider account changed"
	case "speechRejected":
		return "speech generation was rejected"
	case "speechUnknown":
		return "speech generation outcome is unknown"
	case "speechPollPaused":
		return "speech polling paused"
	case "speechNoResume":
		return "speech job cannot be resumed"
	case "speechPartial":
		return "speech stream ended partially"
	case "speechStreamUnavailable":
		return "speech stream is unavailable"
	case "rejected":
		return "image generation was rejected"
	case "unknown":
		return "image generation outcome is unknown"
	case "remoteAccountChanged":
		return "provider account changed"
	case "remoteCleanupFailed":
		return "remote file cleanup failed"
	case "remoteUploadUnknown":
		return "remote file upload outcome is unknown"
	case "remoteUploadRejected":
		return "remote file upload was rejected"
	case "consentChanged":
		return "understanding consent or provider account changed"
	case "authorizationRequired":
		return "understanding authorization is required"
	case "authorizationExpired":
		return "understanding authorization expired"
	case "understandingRejected":
		return "media understanding was rejected"
	case "understandingUnknown":
		return "media understanding outcome is unknown"
	case "releaseUnavailable":
		return "media job cannot be released"
	case "userRequired":
		return "user permission required for this media action"
	default:
		return "server.media." + key
	}
}

// MediaAnnouncement is emitted (and persisted to transactional outbox) when an
// orchestrator-originated image job becomes ready.
type MediaAnnouncement struct {
	From        string   `json:"from"`
	Channel     string   `json:"channel"`
	Text        string   `json:"text"`
	Attachments []string `json:"attachments"`
	SendKey     string   `json:"sendKey"`
}

// SpeechStreamEventPayload aliases protocol.MediaSpeechEvent for streamed speech SSE delivery.
type SpeechStreamEventPayload = protocol.MediaSpeechEvent

// SpeechClaim is returned when a caller claims a streamed speech job's SSE feed.
type SpeechClaim struct {
	Events <-chan SpeechStreamEventPayload
	// Gone must be called once when the reader disconnects; cancels asynchronously.
	Gone func()
}

// SpeechStreams allows voice/HTTP hosts to claim an active streamed speech job.
type SpeechStreams interface {
	Claim(id string) (*SpeechClaim, error)
}

// Stop is a cooperative cancellation token for vendor and download tasks.
type Stop struct {
	ctx     context.Context
	cancel  context.CancelFunc
	aborted atomic.Bool
}

// NewStop creates a fresh cooperative cancellation token.
func NewStop(parent context.Context) *Stop {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &Stop{ctx: ctx, cancel: cancel}
}

// Abort cancels the token immediately.
func (s *Stop) Abort() {
	if s == nil {
		return
	}
	s.aborted.Store(true)
	s.cancel()
}

// Aborted reports whether the token has been canceled.
func (s *Stop) Aborted() bool {
	if s == nil {
		return false
	}
	return s.aborted.Load() || s.ctx.Err() != nil
}

// Context returns the underlying cancellable context.
func (s *Stop) Context() context.Context {
	if s == nil {
		return context.Background()
	}
	return s.ctx
}

// WaitTimeout waits for d or returns true early if aborted.
func (s *Stop) WaitTimeout(d time.Duration) bool {
	if s.Aborted() {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-s.ctx.Done():
		return true
	case <-timer.C:
		return false
	}
}

// HTTPRequest is the narrow outbound HTTP request passed to Fetcher.
type HTTPRequest struct {
	Method  string
	URL     string
	Headers [][2]string
	Body    io.Reader
	Timeout time.Duration
}

// HTTPResponse is the narrow outbound HTTP response returned by Fetcher.
type HTTPResponse struct {
	Status  int
	Headers [][2]string
	Body    io.ReadCloser
}

// Header returns the first case-insensitive matching header value.
func (r *HTTPResponse) Header(name string) string {
	for _, h := range r.Headers {
		if strings.EqualFold(h[0], name) {
			return h[1]
		}
	}
	return ""
}

// MediaType returns the lowercased MIME type stripped of parameters.
func (r *HTTPResponse) MediaType() string {
	ct := r.Header("content-type")
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = ct[:idx]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

// Fetcher abstracts outbound HTTP requests so unit tests run 100% offline.
type Fetcher interface {
	Fetch(ctx context.Context, req HTTPRequest) (*HTTPResponse, error)
}

// FetchFunc adapts a plain function to Fetcher.
type FetchFunc func(ctx context.Context, req HTTPRequest) (*HTTPResponse, error)

func (f FetchFunc) Fetch(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
	return f(ctx, req)
}

// ErrFetchTimeout signals a transport timeout.
var ErrFetchTimeout = errors.New("http fetch timeout")

// MediaHost decouples Media from provider settings, input CAS storage, attachments, and HTTP plumbing.
type MediaHost interface {
	Now() int64
	HTTP() Fetcher
	Download() Fetcher
	MarkDirty(mask protocol.SliceMask)

	SceneAccount(scene protocol.ProviderScene) (*protocol.SceneAccount, bool)
	ConnectionAccount(connection, model string) (*protocol.SceneAccount, bool)

	GetInput(ctx context.Context, id string) (protocol.MediaInput, error)
	OpenInput(ctx context.Context, id string) (io.ReadSeekCloser, error)
	StageInput(ctx context.Context, jobID string, kind protocol.MediaInputKind, name, mime string, data []byte) (protocol.MediaInputReference, error)
	AdoptPreviewInput(ctx context.Context, jobID, attachmentID string) (string, error)
	ReleaseInputPins(ctx context.Context, jobID string) error
	DeleteInput(ctx context.Context, id string) error

	KeepAttachment(ctx context.Context, data []byte, name, contentType string) (protocol.Attachment, error)
}

// MediaJobStore decouples Media from transactional SQLite job row persistence.
type MediaJobStore interface {
	FindMediaJob(ctx context.Context, id string) (*protocol.MediaJobRow, error)
	ListRecentMediaJobs(ctx context.Context, limit int) ([]protocol.MediaJobRow, error)
	ListMediaJobsByPhases(ctx context.Context, phases []string, oldestFirst bool) ([]protocol.MediaJobRow, error)
	MutateMediaJob(ctx context.Context, id string, activePhases []string, maxAdmitted int, patch func(row protocol.MediaJobRow) (protocol.MediaJobMutateDecision, error)) (bool, error)
	AdmitMediaJob(ctx context.Context, id string, activePhases []string, maxAdmitted int, decide func(existing *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error)) (protocol.MediaJobRow, bool, error)
}

// Fingerprint computes the lowercase hex SHA-256 of an API key.
func Fingerprint(key string) string {
	return core.SHA256Hex([]byte(key))
}

// broadcaster is a simple bounded non-blocking pub/sub fan-out for Media updates.
type broadcaster[T any] struct {
	mu   sync.RWMutex
	subs map[chan T]struct{}
	buf  int
}

func newBroadcaster[T any](buf int) *broadcaster[T] {
	return &broadcaster[T]{
		subs: make(map[chan T]struct{}),
		buf:  buf,
	}
}

func (b *broadcaster[T]) subscribe() (<-chan T, func()) {
	ch := make(chan T, b.buf)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	unsub := func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *broadcaster[T]) send(v T) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs {
		select {
		case ch <- v:
		default:
		}
	}
}
