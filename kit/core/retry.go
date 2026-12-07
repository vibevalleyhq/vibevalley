package core

import (
	"context"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
)

// MaxRetryAfter caps server-supplied Retry-After delays.
const MaxRetryAfter = 60 * time.Second

// RetryDecision instructs RetryPolicy.Run whether to retry and with what optional override delay.
type RetryDecision struct {
	Retry bool
	After time.Duration // if > 0, overrides exponential backoff (capped by MaxRetryAfter)
}

// RetryNow requests a retry using the policy's exponential backoff schedule.
func RetryNow() RetryDecision {
	return RetryDecision{Retry: true}
}

// RetryAfter requests a retry honoring the specified delay (capped at MaxRetryAfter).
func RetryAfter(d time.Duration) RetryDecision {
	return RetryDecision{Retry: true, After: d}
}

// StopRetry stops retrying immediately and returns the error.
func StopRetry() RetryDecision {
	return RetryDecision{Retry: false}
}

// RetryPolicy configures exponential backoff with optional jitter and Retry-After support.
type RetryPolicy struct {
	MaxRetries     int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	Jitter         bool
}

// DefaultRetryPolicy returns the standard policy (3 retries, 250ms..4s, no jitter).
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxRetries:     3,
		InitialBackoff: 250 * time.Millisecond,
		MaxBackoff:     4 * time.Second,
		Jitter:         false,
	}
}

// NoRetryPolicy returns a policy with zero retries.
func NoRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: 0}
}

// IsRetryableHTTPStatus reports whether an HTTP status code is transiently retryable.
func IsRetryableHTTPStatus(status int) bool {
	switch status {
	case 408, 429, 500, 502, 503, 504:
		return true
	default:
		return false
	}
}

// ParseRetryAfter parses an integer seconds Retry-After header value.
func ParseRetryAfter(raw string) (time.Duration, bool) {
	secs, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(secs) * time.Second, true
}

// DelayFor computes the backoff delay for zero-based attempt, honoring a capped retryAfter when > 0.
func (p RetryPolicy) DelayFor(attempt int, retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		if retryAfter > MaxRetryAfter {
			return MaxRetryAfter
		}
		return retryAfter
	}
	base := p.InitialBackoff
	if p.MaxBackoff > 0 && base > p.MaxBackoff {
		base = p.MaxBackoff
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
	if delay < 0 || (p.MaxBackoff > 0 && delay > p.MaxBackoff) {
		delay = p.MaxBackoff
	}
	if p.Jitter && delay > 0 {
		half := delay / 2
		if half > 0 {
			delay = half + time.Duration(rand.Int64N(int64(half)+1))
		}
	}
	return delay
}

// SleepContext sleeps for d or returns ctx.Err() immediately if ctx is cancelled.
func SleepContext(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Run executes op with exponential backoff until it succeeds, classify returns Stop,
// retries are exhausted, or ctx is cancelled.
func RunWithRetry[T any](
	ctx context.Context,
	policy RetryPolicy,
	classify func(error) RetryDecision,
	op func(ctx context.Context, attempt int) (T, error),
) (T, error) {
	var zero T
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		val, err := op(ctx, attempt)
		if err == nil {
			return val, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, ctxErr
		}
		if attempt >= policy.MaxRetries {
			return zero, err
		}
		dec := classify(err)
		if !dec.Retry {
			return zero, err
		}
		delay := policy.DelayFor(attempt, dec.After)
		if sleepErr := SleepContext(ctx, delay); sleepErr != nil {
			return zero, sleepErr
		}
	}
}
