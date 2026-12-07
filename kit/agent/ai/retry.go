package ai

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// MaxRetryAfter caps server-supplied Retry-After delays.
const MaxRetryAfter = 60 * time.Second

// RetryPolicy configures exponential backoff retries with Retry-After support.
type RetryPolicy struct {
	// MaxAttempts is the total number of attempts (1 = no retries, 4 = 1 initial + 3 retries).
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Jitter      bool
}

// DefaultRetryPolicy returns the standard policy (4 total attempts = 3 retries, 250ms..4s, no jitter).
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: 4,
		BaseDelay:   250 * time.Millisecond,
		MaxDelay:    4 * time.Second,
		Jitter:      false,
	}
}

// NoRetryPolicy returns a policy that performs only a single attempt with no retries.
func NoRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: 1,
	}
}

// NewRetryPolicy builds a policy allowing maxRetries retries after the initial attempt.
func NewRetryPolicy(maxRetries int, baseDelay, maxDelay time.Duration) RetryPolicy {
	if maxRetries < 0 {
		maxRetries = 0
	}
	return RetryPolicy{
		MaxAttempts: maxRetries + 1,
		BaseDelay:   baseDelay,
		MaxDelay:    maxDelay,
		Jitter:      false,
	}
}

// WithJitter returns a copy of p with jitter enabled or disabled.
func (p RetryPolicy) WithJitter(jitter bool) RetryPolicy {
	p.Jitter = jitter
	return p
}

// MaxRetries returns the number of retries permitted after the initial attempt.
func (p RetryPolicy) MaxRetries() int {
	if p.MaxAttempts <= 1 {
		return 0
	}
	return p.MaxAttempts - 1
}

// BackoffSchedule returns the bounded slice of exponential retry delays for p.
func (p RetryPolicy) BackoffSchedule() []time.Duration {
	n := p.MaxRetries()
	if n == 0 {
		return nil
	}
	out := make([]time.Duration, n)
	for i := range n {
		out[i] = p.DelayFor(i, nil)
	}
	return out
}

// DelayFor computes the backoff delay for zero-based retry attempt,
// honoring retryAfter (capped at MaxRetryAfter) when non-nil.
func (p RetryPolicy) DelayFor(attempt int, retryAfter *time.Duration) time.Duration {
	if retryAfter != nil {
		d := *retryAfter
		if d < 0 {
			return 0
		}
		if d > MaxRetryAfter {
			return MaxRetryAfter
		}
		return d
	}
	base := p.BaseDelay
	if p.MaxDelay > 0 && base > p.MaxDelay {
		base = p.MaxDelay
	}
	if base <= 0 {
		return 0
	}
	shift := attempt
	if shift < 0 {
		shift = 0
	}
	if shift > 30 {
		shift = 30
	}
	delay := base << shift
	if delay < 0 || (p.MaxDelay > 0 && delay > p.MaxDelay) {
		delay = p.MaxDelay
	}
	if p.Jitter && delay > 0 {
		half := delay / 2
		if half > 0 {
			delay = half + time.Duration(rand.Int64N(int64(half)+1))
		}
	}
	return delay
}

// ResolveDelay returns a capped retryAfter if non-nil, otherwise backoffDelay.
func ResolveDelay(backoffDelay time.Duration, retryAfter *time.Duration) time.Duration {
	if retryAfter == nil {
		return backoffDelay
	}
	d := *retryAfter
	if d < 0 {
		return 0
	}
	if d > MaxRetryAfter {
		return MaxRetryAfter
	}
	return d
}

// ParseRetryAfter parses an HTTP Retry-After header as either integer seconds or an HTTP-date.
func ParseRetryAfter(header string, now time.Time) (time.Duration, bool) {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return 0, false
	}
	if secs, err := strconv.ParseUint(trimmed, 10, 64); err == nil {
		if secs > uint64(MaxRetryAfter/time.Second)*1000 {
			return MaxRetryAfter, true
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(trimmed); err == nil {
		if !t.After(now) {
			return 0, true
		}
		return t.Sub(now), true
	}
	return 0, false
}

// IsRetryableStatus reports whether an HTTP response status code should be retried.
// Retries 408, 429, and 5xx; never retries other 4xx statuses.
func IsRetryableStatus(status int) bool {
	return status == http.StatusRequestTimeout ||
		status == http.StatusTooManyRequests ||
		(status >= 500 && status <= 599)
}

// IsRetryableError reports whether err is a transient transport error eligible for retry.
// Context cancellation, BrainError non-network kinds (including ContextOverflow and 4xx Model errors),
// and URL/request construction errors are never retried.
func IsRetryableError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var be *BrainError
	if errors.As(err, &be) {
		return be.Kind == ErrNetwork
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr)
}

// SleepContext sleeps for d or returns NewCancelledError() immediately if ctx is cancelled.
func SleepContext(ctx context.Context, d time.Duration) error {
	if ctx.Err() != nil {
		return NewCancelledError()
	}
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return NewCancelledError()
	case <-timer.C:
		return nil
	}
}
