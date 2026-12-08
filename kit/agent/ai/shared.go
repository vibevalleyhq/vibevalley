package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	errorBodyMaxBytes  = 512 * 1024
	defaultHTTPTimeout = 600 * time.Second
)

// KeyFunc supplies an API key dynamically on each request (empty string means no key configured).
type KeyFunc func() string

// StaticKey returns a KeyFunc that always returns key.
func StaticKey(key string) KeyFunc {
	return func() string { return key }
}

// BuildHTTPClient builds the default net/http.Client used by model providers.
// Note: Timeout is intentionally unset on Client for streaming requests so long-lived SSE streams
// are bounded by context cancellation rather than a hard client-level body deadline, while
// transport handshake/header timeouts remain clean and zero-CGo.
func BuildHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = defaultHTTPTimeout
	return &http.Client{
		Transport: tr,
	}
}

// ProviderBase holds shared endpoint, credential, retry, and HTTP client plumbing for providers.
type ProviderBase struct {
	BaseURL string
	Key     KeyFunc
	Retry   RetryPolicy
	Client  *http.Client

	// nowFn and sleepFn are optional test hooks (defaulting to time.Now and SleepContext).
	nowFn   func() time.Time
	sleepFn func(ctx context.Context, d time.Duration) error
}

// NewProviderBase constructs a ProviderBase using the default HTTP client and DefaultRetryPolicy.
func NewProviderBase(baseURL string, key KeyFunc) ProviderBase {
	return NewProviderBaseWithClient(baseURL, key, BuildHTTPClient())
}

// NewProviderBaseWithClient constructs a ProviderBase with an explicit *http.Client.
func NewProviderBaseWithClient(baseURL string, key KeyFunc, client *http.Client) ProviderBase {
	if client == nil {
		client = BuildHTTPClient()
	}
	return ProviderBase{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Key:     key,
		Retry:   DefaultRetryPolicy(),
		Client:  client,
	}
}

func (b *ProviderBase) now() time.Time {
	if b.nowFn != nil {
		return b.nowFn()
	}
	return time.Now()
}

func (b *ProviderBase) sleep(ctx context.Context, d time.Duration) error {
	if b.sleepFn != nil {
		return b.sleepFn(ctx, d)
	}
	return SleepContext(ctx, d)
}

// ResolveKey checks cancellation and resolves a non-empty API key, returning ErrNoKey if absent.
func (b *ProviderBase) ResolveKey(ctx context.Context) (string, error) {
	if ctx != nil && ctx.Err() != nil {
		return "", NewCancelledError()
	}
	if b.Key == nil {
		return "", NewNoKeyError()
	}
	key := strings.TrimSpace(b.Key())
	if key == "" {
		return "", NewNoKeyError()
	}
	return key, nil
}

// HeaderPair represents a single HTTP request header name/value pair.
type HeaderPair struct {
	Key   string
	Value string
}

// PostSSE sends a JSON POST expecting an SSE stream, retrying transient errors and retryable statuses
// while honoring Retry-After headers and context cancellation.
func (b *ProviderBase) PostSSE(ctx context.Context, url string, headers []HeaderPair, body json.RawMessage) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqHeaders := make([]HeaderPair, 0, len(headers)+2)
	reqHeaders = append(reqHeaders,
		HeaderPair{Key: "Accept", Value: "text/event-stream"},
		HeaderPair{Key: "Content-Type", Value: "application/json"},
	)
	reqHeaders = append(reqHeaders, headers...)
	return b.doWithRetry(ctx, http.MethodPost, url, reqHeaders, body)
}

// GetJSON sends a GET request with retry support and decodes the 2xx JSON body into dst.
func (b *ProviderBase) GetJSON(ctx context.Context, url string, headers []HeaderPair, dst any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	resp, err := b.doWithRetry(ctx, http.MethodGet, url, headers, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	const maxJSONBodyBytes = 8 * 1024 * 1024
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBodyBytes))
	if err != nil {
		if ctx.Err() != nil {
			return NewCancelledError()
		}
		return NewNetworkErrorCause(err.Error(), err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return NewModelError(fmt.Sprintf("invalid JSON response: %v", err))
	}
	return nil
}

func (b *ProviderBase) doWithRetry(ctx context.Context, method, url string, headers []HeaderPair, body []byte) (*http.Response, error) {
	if ctx.Err() != nil {
		return nil, NewCancelledError()
	}
	client := b.Client
	if client == nil {
		client = BuildHTTPClient()
	}
	maxRetries := b.Retry.MaxRetries()

	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return nil, NewCancelledError()
		}
		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
		if err != nil {
			return nil, NewNetworkErrorCause(fmt.Sprintf("invalid request URL: %v", err), err)
		}
		for _, h := range headers {
			req.Header.Set(h.Key, h.Value)
		}

		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, NewCancelledError()
			}
			if attempt < maxRetries && IsRetryableError(err) {
				delay := b.Retry.DelayFor(attempt, nil)
				if sleepErr := b.sleep(ctx, delay); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, NewNetworkErrorCause(err.Error(), err)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}

		if attempt < maxRetries && IsRetryableStatus(resp.StatusCode) {
			var retryAfter *time.Duration
			if rawRA := resp.Header.Get("Retry-After"); rawRA != "" {
				if d, ok := ParseRetryAfter(rawRA, b.now()); ok {
					retryAfter = &d
				}
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()

			delay := b.Retry.DelayFor(attempt, retryAfter)
			if sleepErr := b.sleep(ctx, delay); sleepErr != nil {
				return nil, sleepErr
			}
			continue
		}

		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyMaxBytes))
		_ = resp.Body.Close()
		if ctx.Err() != nil {
			return nil, NewCancelledError()
		}
		return nil, ClassifyHTTPError(resp.StatusCode, string(errBody))
	}
}

type apiErrorEnvelope struct {
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ErrorMessage extracts `/error/message` from a JSON error body if present, otherwise returns text.
func ErrorMessage(text string) string {
	var env apiErrorEnvelope
	if err := json.Unmarshal([]byte(text), &env); err == nil && env.Error != nil && env.Error.Message != "" {
		return env.Error.Message
	}
	return text
}

// ClassifyHTTPError turns a non-2xx HTTP status and response body into a typed BrainError,
// detecting context window overflow errors across OpenAI/DeepSeek/Anthropic/Gemini providers.
func ClassifyHTTPError(status int, text string) *BrainError {
	msg := ErrorMessage(text)
	lower := strings.ToLower(msg)
	if (status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity) &&
		(strings.Contains(lower, "context length") ||
			strings.Contains(lower, "context window") ||
			strings.Contains(lower, "prompt is too long") ||
			strings.Contains(lower, "exceeds the maximum") ||
			strings.Contains(text, "context_length_exceeded")) {
		return NewContextOverflowError(msg)
	}
	return NewModelError(fmt.Sprintf("HTTP %d: %s", status, msg))
}
