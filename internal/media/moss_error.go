package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrorCode is the closed vendor HTTP error code set with alias normalization.
// Unknown future codes from MOSS are preserved verbatim rather than failing decoding.
type errorCode string

const (
	errCodeInvalidRequest             errorCode = "invalid_request_error"
	errCodeMissingRequiredField       errorCode = "missing_required_field"
	errCodeInvalidFieldValue          errorCode = "invalid_field_value"
	errCodeInvalidRange               errorCode = "invalid_range"
	errCodeUnsupportedResponseFormat  errorCode = "unsupported_response_format"
	errCodeUnsupportedFeatureForModel errorCode = "unsupported_feature_for_model"
	errCodeInvalidURL                 errorCode = "invalid_url"
	errCodeURLNotAllowed              errorCode = "url_not_allowed"
	errCodeUnsupportedStream          errorCode = "unsupported_stream"
	errCodeUnsupportedForStream       errorCode = "unsupported_for_stream"
	errCodeUnsupportedWithAsync       errorCode = "unsupported_with_async"
	errCodeUnsupportedWithWebhook     errorCode = "unsupported_with_webhook"
	errCodeInvalidInputSource         errorCode = "invalid_input_source"
	errCodeInvalidKeyterms            errorCode = "invalid_keyterms"
	errCodeAuthentication             errorCode = "authentication_error"
	errCodePermission                 errorCode = "permission_error"
	errCodeSafetyBlocked              errorCode = "safety_guardrail_blocked"
	errCodeInsufficientCredits        errorCode = "insufficient_credits"
	errCodeNotFound                   errorCode = "not_found_error"
	errCodeVoiceNotFound              errorCode = "voice_not_found"
	errCodeTaskNotFound               errorCode = "task_not_found"
	errCodeConflict                   errorCode = "conflict_error"
	errCodeRateLimited                errorCode = "rate_limit_exceeded"
	errCodeConcurrencyLimited         errorCode = "concurrency_limit_exceeded"
	errCodeInternal                   errorCode = "internal"
	errCodeUpstream                   errorCode = "upstream"
	errCodeService                    errorCode = "service"
	errCodeTimeout                    errorCode = "timeout"
)

// ParseErrorCode normalizes a raw vendor error code or alias into an ErrorCode.
func parseErrorCode(raw string) errorCode {
	switch raw {
	case "invalid_request_error", "invalid_request":
		return errCodeInvalidRequest
	case "missing_required_field":
		return errCodeMissingRequiredField
	case "invalid_field_value":
		return errCodeInvalidFieldValue
	case "invalid_range":
		return errCodeInvalidRange
	case "unsupported_response_format":
		return errCodeUnsupportedResponseFormat
	case "unsupported_feature_for_model":
		return errCodeUnsupportedFeatureForModel
	case "invalid_url":
		return errCodeInvalidURL
	case "url_not_allowed":
		return errCodeURLNotAllowed
	case "unsupported_stream":
		return errCodeUnsupportedStream
	case "unsupported_for_stream":
		return errCodeUnsupportedForStream
	case "unsupported_with_async":
		return errCodeUnsupportedWithAsync
	case "unsupported_with_webhook":
		return errCodeUnsupportedWithWebhook
	case "invalid_input_source":
		return errCodeInvalidInputSource
	case "invalid_keyterms":
		return errCodeInvalidKeyterms
	case "authentication_error":
		return errCodeAuthentication
	case "permission_error":
		return errCodePermission
	case "safety_guardrail_blocked":
		return errCodeSafetyBlocked
	case "insufficient_credits", "billing_error":
		return errCodeInsufficientCredits
	case "not_found_error":
		return errCodeNotFound
	case "voice_not_found":
		return errCodeVoiceNotFound
	case "task_not_found":
		return errCodeTaskNotFound
	case "conflict_error":
		return errCodeConflict
	case "rate_limit_exceeded", "rate_limit_error":
		return errCodeRateLimited
	case "concurrency_limit_exceeded":
		return errCodeConcurrencyLimited
	case "internal":
		return errCodeInternal
	case "upstream":
		return errCodeUpstream
	case "service":
		return errCodeService
	case "timeout":
		return errCodeTimeout
	default:
		return errorCode(raw)
	}
}

// String returns the canonical wire string for the error code.
func (c errorCode) String() string {
	return string(c)
}

// UnmarshalJSON parses a JSON string through ParseErrorCode.
func (c *errorCode) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c = parseErrorCode(raw)
	return nil
}

func errorCodeOfStatus(status int) errorCode {
	switch status {
	case 400:
		return errCodeInvalidRequest
	case 401:
		return errCodeAuthentication
	case 402:
		return errCodeInsufficientCredits
	case 403:
		return errCodePermission
	case 404:
		return errCodeNotFound
	case 409:
		return errCodeConflict
	case 429:
		return errCodeRateLimited
	case 500:
		return errCodeInternal
	case 502:
		return errCodeUpstream
	case 503:
		return errCodeService
	case 504:
		return errCodeTimeout
	default:
		return errorCode(fmt.Sprintf("http_%d", status))
	}
}

const maxVendorMessageRunes = 500

// MossApiError represents a non-2xx MOSS HTTP response.
type mossApiError struct {
	Status  int
	Code    errorCode
	Message string
	Param   *string
}

type apiErrorEnvelope struct {
	Error *apiErrorDetail `json:"error"`
}

type apiErrorDetail struct {
	Code    *string `json:"code"`
	Kind    *string `json:"type"`
	Message *string `json:"message"`
	Param   *string `json:"param"`
}

func parseMossErrorEnvelope(raw []byte) (code, kind, message string, param *string, ok bool) {
	var env apiErrorEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Error == nil {
		return "", "", "", nil, false
	}
	if env.Error.Code != nil {
		code = *env.Error.Code
	}
	if env.Error.Kind != nil {
		kind = *env.Error.Kind
	}
	if env.Error.Message != nil {
		message = *env.Error.Message
	}
	return code, kind, message, env.Error.Param, true
}

func mossBearerAuth(apiKey string) string {
	return "Bearer " + apiKey
}

// MossApiErrorFromResponse parses an HTTP error envelope, falling back from error.code
// to error.type to HTTP status code, and truncating the message to 500 Unicode runes.
func mossApiErrorFromResponse(status int, body []byte) *mossApiError {
	var code errorCode
	rawCode, rawKind, message, param, ok := parseMossErrorEnvelope(body)
	if ok {
		chosen := rawCode
		if chosen == "" {
			chosen = rawKind
		}
		if chosen != "" {
			code = parseErrorCode(chosen)
		} else {
			code = errorCodeOfStatus(status)
		}
	} else {
		code = errorCodeOfStatus(status)
	}

	return &mossApiError{
		Status:  status,
		Code:    code,
		Message: takeRunes(message, maxVendorMessageRunes),
		Param:   param,
	}
}

// Retryable reports whether retrying the same request later may succeed.
func (e *mossApiError) Retryable() bool {
	if e == nil {
		return false
	}
	switch e.Code {
	case errCodeRateLimited, errCodeConcurrencyLimited, errCodeInternal, errCodeUpstream, errCodeService, errCodeTimeout:
		return true
	}
	return e.Status == 429 || e.Status >= 500
}

// RejectsKey reports whether the API key itself was refused.
func (e *mossApiError) RejectsKey() bool {
	if e == nil {
		return false
	}
	return e.Code == errCodeAuthentication || e.Code == errCodePermission || e.Status == 401
}

func (e *mossApiError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("HTTP %d %s", e.Status, e.Code)
}

// Limit is returned when a request is refused locally because it violates a documented MOSS limit.
type intLimit struct {
	What    string
	Got     string
	Allowed string
}

func (l *intLimit) Error() string {
	if l == nil {
		return ""
	}
	return fmt.Sprintf("%s is %s; MOSS allows %s", l.What, l.Got, l.Allowed)
}

func newLimit(what string, got any, allowed any) *intLimit {
	return &intLimit{
		What:    what,
		Got:     fmt.Sprint(got),
		Allowed: fmt.Sprint(allowed),
	}
}

func limitChars(what, s string, minRunes, maxRunes int) error {
	n := utf8.RuneCountInString(s)
	if n >= minRunes && n <= maxRunes {
		return nil
	}
	return newLimit(what, fmt.Sprintf("%d characters", n), fmt.Sprintf("%d..=%d", minRunes, maxRunes))
}

func limitBytes(what string, n, maxBytes int) error {
	if n <= maxBytes {
		return nil
	}
	return newLimit(what, fmt.Sprintf("%d bytes", n), fmt.Sprintf("at most %d", maxBytes))
}

func limitCount(what string, n, minCount, maxCount int) error {
	if n >= minCount && n <= maxCount {
		return nil
	}
	return newLimit(what, n, fmt.Sprintf("%d..=%d", minCount, maxCount))
}

func limitRangeUint32(what string, v, minVal, maxVal uint32) error {
	if v >= minVal && v <= maxVal {
		return nil
	}
	return newLimit(what, v, fmt.Sprintf("%d..=%d", minVal, maxVal))
}

func limitOneOfUint32(what string, v uint32, allowed []uint32) error {
	if slices.Contains(allowed, v) {
		return nil
	}
	parts := make([]string, len(allowed))
	for i, a := range allowed {
		parts[i] = fmt.Sprint(a)
	}
	return newLimit(what, v, "one of "+strings.Join(parts, ", "))
}

// ErrorKind categorizes high-level MOSS transport and client errors.
type errorKind string

const (
	errorKindAPI       errorKind = "api"
	errorKindNetwork   errorKind = "network"
	errorKindTimeout   errorKind = "timeout"
	errorKindDecode    errorKind = "decode"
	errorKindLimit     errorKind = "limit"
	errorKindCancelled errorKind = "cancelled"
)

// Error is the top-level transport/API error returned by MOSS connection helpers.
type intError struct {
	Kind     errorKind
	API      *mossApiError
	LimitErr *intLimit
	Detail   string
	Cause    error
}

// NewAPIError wraps a MossApiError.
func newAPIError(apiErr *mossApiError) *intError {
	return &intError{Kind: errorKindAPI, API: apiErr, Cause: apiErr}
}

// NewNetworkError wraps a network/transport failure.
func newNetworkError(detail string, cause error) *intError {
	return &intError{Kind: errorKindNetwork, Detail: detail, Cause: cause}
}

// NewTimeoutError constructs a timeout Error.
func newTimeoutError() *intError {
	return &intError{Kind: errorKindTimeout}
}

// NewCancelledError constructs a cancelled Error.
func newCancelledError() *intError {
	return &intError{Kind: errorKindCancelled}
}

func (e *intError) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case errorKindAPI:
		return fmt.Sprintf("MOSS refused the request: %v", e.API)
	case errorKindNetwork:
		return fmt.Sprintf("MOSS request failed: %s", e.Detail)
	case errorKindTimeout:
		return "MOSS request timed out"
	case errorKindDecode:
		return fmt.Sprintf("MOSS sent something this client cannot read: %s", e.Detail)
	case errorKindLimit:
		if e.LimitErr != nil {
			return e.LimitErr.Error()
		}
		return e.Detail
	case errorKindCancelled:
		return "MOSS request was cancelled"
	default:
		return e.Detail
	}
}

// Unwrap exposes the underlying error for errors.Is / errors.As.
func (e *intError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// LiveErrorCode is the closed taxonomy of MOSS Live delegation SDK failure codes
// (matching `@mossai/mosslive` and `crates/media/src/moss/error.rs`).
type liveErrorCode string

const (
	liveErrInvalidConcurrency       liveErrorCode = "INVALID_CONCURRENCY"
	liveErrInvalidQueue             liveErrorCode = "INVALID_QUEUE"
	liveErrInvalidTimeout           liveErrorCode = "INVALID_TIMEOUT"
	liveErrInvalidCancelGrace       liveErrorCode = "INVALID_CANCEL_GRACE"
	liveErrInvalidAckTimeout        liveErrorCode = "INVALID_ACK_TIMEOUT"
	liveErrInvalidProgressLimit     liveErrorCode = "INVALID_PROGRESS_LIMIT"
	liveErrInvalidPendingCapacity   liveErrorCode = "INVALID_PENDING_CAPACITY"
	liveErrInvalidTaskCapacity      liveErrorCode = "INVALID_TASK_CAPACITY"
	liveErrInvalidConnectTimeout    liveErrorCode = "INVALID_CONNECT_TIMEOUT"
	liveErrOutputMustBe1To2000Chars liveErrorCode = "OUTPUT_MUST_BE_1_TO_2000_CHARACTERS"
	liveErrInvalidPublicProgress    liveErrorCode = "INVALID_PUBLIC_PROGRESS"
	liveErrTaskCancelled            liveErrorCode = "TASK_CANCELLED"
	liveErrExecutionTimeout         liveErrorCode = "EXECUTION_TIMEOUT"
	liveErrCancellationUnconfirmed  liveErrorCode = "CANCELLATION_UNCONFIRMED"
	liveErrDeliveryCapacity         liveErrorCode = "DELIVERY_CAPACITY"
	liveErrDeliveryUnconfirmed      liveErrorCode = "DELIVERY_UNCONFIRMED"
	liveErrDeliveryFailed           liveErrorCode = "DELIVERY_FAILED"
	liveErrDeliveryRejected         liveErrorCode = "DELIVERY_REJECTED"
	liveErrExecutorFailed           liveErrorCode = "EXECUTOR_FAILED"
	liveErrInvalidEvent             liveErrorCode = "INVALID_EVENT"
	liveErrInvalidPublicEvent       liveErrorCode = "INVALID_PUBLIC_EVENT"
	liveErrClientDelegationRequired liveErrorCode = "CLIENT_DELEGATION_REQUIRED"
	liveErrSessionChanged           liveErrorCode = "SESSION_CHANGED"
	liveErrSessionNotAttached       liveErrorCode = "SESSION_NOT_ATTACHED"
	liveErrInvalidDelegation        liveErrorCode = "INVALID_DELEGATION"
	liveErrInvalidContext           liveErrorCode = "INVALID_CONTEXT"
	liveErrDelegationConflict       liveErrorCode = "DELEGATION_CONFLICT"
	liveErrSessionTaskCapacity      liveErrorCode = "SESSION_TASK_CAPACITY"
	liveErrConnectionClosed         liveErrorCode = "CONNECTION_CLOSED"
	liveErrConnectionFailed         liveErrorCode = "CONNECTION_FAILED"
	liveErrSendFailed               liveErrorCode = "SEND_FAILED"
	liveErrPublicWssURLRequired     liveErrorCode = "PUBLIC_WSS_URL_REQUIRED"
	liveErrAPIKeyRequired           liveErrorCode = "API_KEY_REQUIRED"
	liveErrAttachTimeout            liveErrorCode = "ATTACH_TIMEOUT"
	liveErrAttachRejected           liveErrorCode = "ATTACH_REJECTED"
)

// String returns the wire string of the LiveErrorCode.
func (c liveErrorCode) String() string {
	return string(c)
}

// LiveError is a structured error returned by the MOSS Live delegation bridge and connection helpers.
type liveError struct {
	Code   liveErrorCode
	Detail string
}

// NewLiveError creates a LiveError without extra detail.
func newLiveError(code liveErrorCode) *liveError {
	return &liveError{Code: code}
}

// NewLiveErrorWithDetail creates a LiveError with a descriptive detail string.
func newLiveErrorWithDetail(code liveErrorCode, detail string) *liveError {
	return &liveError{Code: code, Detail: detail}
}

func (e *liveError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Detail)
	}
	return string(e.Code)
}

// LiveErrorCodeOf extracts a LiveErrorCode from err when err wraps *LiveError.
func liveErrorCodeOf(err error) (liveErrorCode, bool) {
	var le *liveError
	if errors.As(err, &le) && le != nil {
		return le.Code, true
	}
	return "", false
}

func takeRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}
