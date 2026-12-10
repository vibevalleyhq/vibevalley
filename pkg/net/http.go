// Package net provides domain-agnostic networking primitives:
//   - HTTP client & server middleware helpers with bounded reads and Reportable errors
//   - Zero-alloc SSE encoder and UTF-8 chunk-split-safe SSE decoder (with Last-Event-ID)
//   - coder/websocket wrapper with context-aware typed messaging
//   - SSRF-guarded HTTP dialer & client with DNS pinning and redirect re-validation
//   - Lightweight pure-stdlib AWS SigV4 S3 object client
package net

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	DefaultHTTPTimeout      = 30 * time.Second
	DefaultMaxResponseBytes = 16 * 1024 * 1024
)

// HTTPErrorKind classifies HTTP client/transport errors.
type HTTPErrorKind int

const (
	HTTPErrCancelled HTTPErrorKind = iota
	HTTPErrTimeout
	HTTPErrStatus
	HTTPErrBodyTooLarge
	HTTPErrDecode
	HTTPErrTransport
)

// HTTPError is a typed HTTP error implementing core.Reportable.
type HTTPError struct {
	Kind       HTTPErrorKind
	Status     int
	Message    string
	RetryAfter time.Duration
	Retryable  bool
	MaxBytes   int64
	Cause      error
}

func (e *HTTPError) Error() string {
	switch e.Kind {
	case HTTPErrCancelled:
		return "http request cancelled"
	case HTTPErrTimeout:
		return "http request timed out"
	case HTTPErrStatus:
		if e.Message != "" {
			return fmt.Sprintf("http status %d: %s", e.Status, e.Message)
		}
		return fmt.Sprintf("http status %d", e.Status)
	case HTTPErrBodyTooLarge:
		return fmt.Sprintf("http body exceeds limit of %d bytes", e.MaxBytes)
	case HTTPErrDecode:
		return fmt.Sprintf("http decode error: %v", e.Cause)
	case HTTPErrTransport:
		return fmt.Sprintf("http transport error: %v", e.Cause)
	default:
		return "http error"
	}
}

func (e *HTTPError) Unwrap() error { return e.Cause }

func (e *HTTPError) ErrorClass() core.ErrorClass {
	switch e.Kind {
	case HTTPErrCancelled, HTTPErrTimeout:
		return core.ErrorUnavailable
	case HTTPErrBodyTooLarge, HTTPErrDecode:
		return core.ErrorInvalidInput
	case HTTPErrStatus:
		return core.ErrorClassFromHTTPStatus(e.Status)
	case HTTPErrTransport:
		if e.Retryable {
			return core.ErrorUnavailable
		}
		return core.ErrorInternal
	default:
		return core.ErrorInternal
	}
}

func (e *HTTPError) ShouldReport() bool { return e.ErrorClass().IsServerFault() }

func (e *HTTPError) RetryAfterMS() uint64 {
	if e.RetryAfter <= 0 {
		return 0
	}
	return uint64(e.RetryAfter.Milliseconds())
}

func (e *HTTPError) ClientMessage() string { return e.Error() }

// ReadBounded reads up to maxBytes from r, returning HTTPErrBodyTooLarge if r contains more bytes.
func ReadBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	limited := io.LimitReader(r, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, &HTTPError{Kind: HTTPErrTransport, Retryable: true, Cause: err}
	}
	if int64(len(data)) > maxBytes {
		return nil, &HTTPError{Kind: HTTPErrBodyTooLarge, MaxBytes: maxBytes}
	}
	return data, nil
}

// Client wraps *http.Client with defaults, bounded reads, and typed JSON helpers.
type Client struct {
	HTTP             *http.Client
	MaxResponseBytes int64
	UserAgent        string
}

// NewClient creates a Client with sensible default timeouts.
func NewClient(timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	return &Client{
		HTTP: &http.Client{
			Timeout: timeout,
		},
		MaxResponseBytes: DefaultMaxResponseBytes,
	}
}

// Do executes req, classifies transport/context errors into *HTTPError, and returns the raw response.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if c.UserAgent != "" && req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, &HTTPError{Kind: HTTPErrCancelled, Cause: err}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, &HTTPError{Kind: HTTPErrTimeout, Retryable: true, Cause: err}
		}
		return nil, &HTTPError{Kind: HTTPErrTransport, Retryable: true, Cause: err}
	}
	return resp, nil
}

// DoJSON sends an optional JSON body and decodes a JSON response into Resp (when non-nil).
func DoJSON[Req any, Resp any](
	ctx context.Context,
	client *Client,
	method string,
	rawURL string,
	headers map[string]string,
	body *Req,
) (Resp, error) {
	var zero Resp
	var bodyReader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return zero, &HTTPError{Kind: HTTPErrDecode, Cause: err}
		}
		bodyReader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return zero, &HTTPError{Kind: HTTPErrDecode, Cause: err}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()

	data, err := ReadBounded(resp.Body, client.MaxResponseBytes)
	if err != nil {
		return zero, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryAfter, _ := core.ParseRetryAfter(resp.Header.Get("Retry-After"))
		msg := strings.TrimSpace(string(data))
		if len(msg) > 256 {
			msg = msg[:256]
		}
		return zero, &HTTPError{
			Kind:       HTTPErrStatus,
			Status:     resp.StatusCode,
			Message:    msg,
			RetryAfter: retryAfter,
			Retryable:  core.IsRetryableHTTPStatus(resp.StatusCode),
		}
	}
	if len(data) == 0 {
		return zero, nil
	}
	var out Resp
	if err := json.Unmarshal(data, &out); err != nil {
		return zero, &HTTPError{Kind: HTTPErrDecode, Cause: err}
	}
	return out, nil
}

// ExtractBearerToken parses a Bearer token from an HTTP Authorization header.
func ExtractBearerToken(header string) (string, bool) {
	trimmed := strings.TrimSpace(header)
	if len(trimmed) < 7 || !strings.EqualFold(trimmed[:7], "bearer ") {
		return "", false
	}
	tok := strings.TrimSpace(trimmed[7:])
	if tok == "" {
		return "", false
	}
	return tok, true
}

// Middleware transforms an http.Handler.
type Middleware func(http.Handler) http.Handler

// Chain composes middlewares outer-to-inner around h.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for _, mw := range slices.Backward(mws) {
		if mw != nil {
			h = mw(h)
		}
	}
	return h
}

// TraceIDMiddleware ensures every HTTP request carries an x-trace-id header and context trace ID.
func TraceIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID := strings.TrimSpace(r.Header.Get("X-Trace-Id"))
		if traceID == "" {
			traceID = core.NewID()
		}
		w.Header().Set("X-Trace-Id", traceID)
		ctx := core.WithTraceID(r.Context(), traceID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RecoverMiddleware catches panics in HTTP handlers, logs the stack via slog, and returns HTTP 500.
func RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.ErrorContext(r.Context(), "http handler panic recovered",
					slog.String("method", r.Method),
					slog.String("path", r.URL.Path),
					slog.String("panic", fmt.Sprint(rec)),
					slog.String("stack", string(debug.Stack())),
				)
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
