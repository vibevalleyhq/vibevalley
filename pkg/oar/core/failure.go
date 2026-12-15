package core

import (
	"regexp"
	"strconv"
	"strings"
)

// FailureClass categorizes why a turn or runtime operation failed.
type FailureClass string

const (
	FailureAuth             FailureClass = "auth"
	FailureBilling          FailureClass = "billing"
	FailureQuota            FailureClass = "quota"
	FailureRateLimit        FailureClass = "rate_limit"
	FailureOverloaded       FailureClass = "overloaded"
	FailureContextLength    FailureClass = "context_length"
	FailureModelUnavailable FailureClass = "model_unavailable"
	FailureTimeout          FailureClass = "timeout"
	FailureCancelled        FailureClass = "cancelled"
	FailureNetwork          FailureClass = "network"
	FailureRuntimeExited    FailureClass = "runtime_exited"
	FailureUnknown          FailureClass = "unknown"
)

// FailureDetail carries structured evidence extracted from a runtime error or failed turn.
type FailureDetail struct {
	Class         FailureClass `json:"class"`
	Reason        string       `json:"reason"`
	Status        *int         `json:"status,omitempty"`
	ResetsAt      *string      `json:"resetsAt,omitempty"`
	RetryAfterMs  *uint64      `json:"retryAfterMs,omitempty"`
	RateLimitType *string      `json:"rateLimitType,omitempty"`
	Credential    *string      `json:"credential,omitempty"`
}

// FailureAction recommends what an orchestrator or host should do next.
type FailureAction string

const (
	AdviceRetryBackoff      FailureAction = "retry_backoff"
	AdviceWaitUntilReset    FailureAction = "wait_until_reset"
	AdviceReauthenticate    FailureAction = "reauthenticate"
	AdviceTopUpBilling      FailureAction = "top_up_billing"
	AdviceCompactOrRecycle  FailureAction = "compact_or_recycle"
	AdviceSwitchModel       FailureAction = "switch_model"
	AdviceSwitchRuntime     FailureAction = "switch_runtime"
	AdviceAbort             FailureAction = "abort"
)

// FailureAdvice translates a FailureDetail into an actionable recovery policy.
type FailureAdvice struct {
	Action    FailureAction `json:"action"`
	Retryable bool          `json:"retryable"`
	BackoffMs *uint64       `json:"backoffMs,omitempty"`
	ResetsAt  *string       `json:"resetsAt,omitempty"`
}

var (
	reHTTPStatus  = regexp.MustCompile(`\b(?:status|http|code|error)[:=\s]+(401|402|403|404|408|413|429|500|502|503|504|529)\b`)
	reISOReset    = regexp.MustCompile(`\b(20\d{2}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))\b`)
	reRetryInSecs = regexp.MustCompile(`(?i)(?:retry|try again|resets?)\s+(?:after|in)\s+(\d+)\s*(ms|milliseconds?|s|sec|secs|seconds?|m|min|mins|minutes?|h|hr|hrs|hours?)\b`)
)

// ParseFailure extracts a structured FailureDetail from raw error prose or JSON text.
func ParseFailure(reason string) FailureDetail {
	trimmed := strings.TrimSpace(reason)
	lower := strings.ToLower(trimmed)
	detail := FailureDetail{
		Class:  classifyFailureClass(lower),
		Reason: trimmed,
	}

	if m := reHTTPStatus.FindStringSubmatch(lower); len(m) == 2 {
		if code, err := strconv.Atoi(m[1]); err == nil {
			detail.Status = &code
			if detail.Class == FailureUnknown {
				detail.Class = classFromHTTPStatus(code)
			}
		}
	}

	if m := reISOReset.FindStringSubmatch(trimmed); len(m) == 2 {
		iso := m[1]
		detail.ResetsAt = &iso
	}

	if m := reRetryInSecs.FindStringSubmatch(lower); len(m) == 3 {
		if n, err := strconv.ParseUint(m[1], 10, 64); err == nil {
			unit := m[2]
			var ms uint64
			switch {
			case strings.HasPrefix(unit, "ms") || strings.HasPrefix(unit, "millisecond"):
				ms = n
			case strings.HasPrefix(unit, "h"):
				ms = n * 3_600_000
			case strings.HasPrefix(unit, "m"):
				ms = n * 60_000
			default:
				ms = n * 1_000
			}
			detail.RetryAfterMs = &ms
		}
	}

	if detail.Class == FailureRateLimit || detail.Class == FailureQuota {
		if rl := detectRateLimitType(lower); rl != "" {
			detail.RateLimitType = &rl
		}
	}

	if detail.Class == FailureAuth {
		if cred := detectCredentialKind(lower); cred != "" {
			detail.Credential = &cred
		}
	}

	return detail
}

func classifyFailureClass(s string) FailureClass {
	classes := []struct {
		class FailureClass
		terms []string
	}{
		{FailureAuth, []string{
			"unauthorized", "invalid api key", "invalid_api_key", "missing_api_key",
			"missing api key", "reauth", "authentication", "not logged in", "login required",
			"token expired", "oauth", "401 ",
		}},
		{FailureBilling, []string{
			"insufficient balance", "insufficient_quota", "credit balance is too low",
			"billing", "payment required", "out of credits",
		}},
		{FailureRateLimit, []string{
			"rate limit", "rate_limit", "too many requests", "429",
		}},
		{FailureQuota, []string{
			"usage limit", "weekly limit", "5-hour limit", "5 hour limit",
			"monthly limit", "plan limit", "quota exceeded", "quota",
		}},
		{FailureOverloaded, []string{
			"overloaded", "server is busy", "capacity", "529", "service unavailable", "503",
		}},
		{FailureContextLength, []string{
			"context length", "context_length_exceeded", "prompt is too long",
			"too many tokens", "maximum context", "context window",
		}},
		{FailureModelUnavailable, []string{
			"model not found", "model_not_found", "model_unavailable",
			"does not exist or you do not have access", "unsupported model",
		}},
		{FailureTimeout, []string{
			"timeout", "timed out", "deadline exceeded",
		}},
		{FailureCancelled, []string{
			"cancel", "abort", "interrupt",
		}},
		{FailureRuntimeExited, []string{
			"exited with status", "runtime_exited", "runtime process has exited", "broken pipe",
		}},
		{FailureNetwork, []string{
			"network", "connection refused", "connection reset", "econnreset",
			"econnrefused", "enotfound", "dns", "tls handshake", "eof",
		}},
	}
	for _, entry := range classes {
		for _, term := range entry.terms {
			if strings.Contains(s, term) {
				return entry.class
			}
		}
	}
	return FailureUnknown
}

func classFromHTTPStatus(code int) FailureClass {
	switch code {
	case 401, 403:
		return FailureAuth
	case 402:
		return FailureBilling
	case 404:
		return FailureModelUnavailable
	case 408, 504:
		return FailureTimeout
	case 413:
		return FailureContextLength
	case 429:
		return FailureRateLimit
	case 503, 529:
		return FailureOverloaded
	default:
		return FailureUnknown
	}
}

func detectRateLimitType(s string) string {
	switch {
	case strings.Contains(s, "5-hour") || strings.Contains(s, "5 hour") || strings.Contains(s, "five-hour"):
		return "5h_window"
	case strings.Contains(s, "weekly") || strings.Contains(s, "7-day"):
		return "weekly_window"
	case strings.Contains(s, "daily") || strings.Contains(s, "24-hour"):
		return "daily_window"
	case strings.Contains(s, "tokens per minute") || strings.Contains(s, "tpm"):
		return "tpm"
	case strings.Contains(s, "requests per minute") || strings.Contains(s, "rpm"):
		return "rpm"
	case strings.Contains(s, "concurrent"):
		return "concurrency"
	default:
		return ""
	}
}

func detectCredentialKind(s string) string {
	switch {
	case strings.Contains(s, "api key") || strings.Contains(s, "api_key"):
		return "api_key"
	case strings.Contains(s, "oauth") || strings.Contains(s, "token expired") || strings.Contains(s, "reauth"):
		return "oauth_token"
	case strings.Contains(s, "not logged in") || strings.Contains(s, "login"):
		return "session_login"
	default:
		return ""
	}
}

// AdviceForFailure maps a structured FailureDetail to an orchestrator recovery policy.
func AdviceForFailure(detail FailureDetail) FailureAdvice {
	backoff := func(ms uint64) *uint64 {
		if detail.RetryAfterMs != nil {
			v := *detail.RetryAfterMs
			return &v
		}
		return &ms
	}
	switch detail.Class {
	case FailureRateLimit:
		if detail.ResetsAt != nil {
			return FailureAdvice{
				Action:    AdviceWaitUntilReset,
				Retryable: true,
				BackoffMs: detail.RetryAfterMs,
				ResetsAt:  detail.ResetsAt,
			}
		}
		return FailureAdvice{
			Action:    AdviceRetryBackoff,
			Retryable: true,
			BackoffMs: backoff(5_000),
		}
	case FailureQuota:
		return FailureAdvice{
			Action:    AdviceSwitchRuntime,
			Retryable: false,
			ResetsAt:  detail.ResetsAt,
		}
	case FailureOverloaded, FailureNetwork, FailureTimeout, FailureRuntimeExited:
		return FailureAdvice{
			Action:    AdviceRetryBackoff,
			Retryable: true,
			BackoffMs: backoff(2_000),
		}
	case FailureAuth:
		return FailureAdvice{
			Action:    AdviceReauthenticate,
			Retryable: false,
		}
	case FailureBilling:
		return FailureAdvice{
			Action:    AdviceTopUpBilling,
			Retryable: false,
		}
	case FailureContextLength:
		return FailureAdvice{
			Action:    AdviceCompactOrRecycle,
			Retryable: true,
		}
	case FailureModelUnavailable:
		return FailureAdvice{
			Action:    AdviceSwitchModel,
			Retryable: false,
		}
	case FailureCancelled:
		return FailureAdvice{
			Action:    AdviceAbort,
			Retryable: false,
		}
	default:
		return FailureAdvice{
			Action:    AdviceAbort,
			Retryable: false,
		}
	}
}
