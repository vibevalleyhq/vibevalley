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
type ErrorCode string

const (
	ErrCodeInvalidRequest             ErrorCode = "invalid_request_error"
	ErrCodeMissingRequiredField       ErrorCode = "missing_required_field"
	ErrCodeInvalidFieldValue          ErrorCode = "invalid_field_value"
	ErrCodeInvalidRange               ErrorCode = "invalid_range"
	ErrCodeUnsupportedResponseFormat  ErrorCode = "unsupported_response_format"
	ErrCodeUnsupportedFeatureForModel ErrorCode = "unsupported_feature_for_model"
	ErrCodeInvalidURL                 ErrorCode = "invalid_url"
	ErrCodeURLNotAllowed              ErrorCode = "url_not_allowed"
	ErrCodeUnsupportedStream          ErrorCode = "unsupported_stream"
	ErrCodeUnsupportedForStream       ErrorCode = "unsupported_for_stream"
	ErrCodeUnsupportedWithAsync       ErrorCode = "unsupported_with_async"
	ErrCodeUnsupportedWithWebhook     ErrorCode = "unsupported_with_webhook"
	ErrCodeInvalidInputSource         ErrorCode = "invalid_input_source"
	ErrCodeInvalidKeyterms            ErrorCode = "invalid_keyterms"
	ErrCodeAuthentication             ErrorCode = "authentication_error"
	ErrCodePermission                 ErrorCode = "permission_error"
	ErrCodeSafetyBlocked              ErrorCode = "safety_guardrail_blocked"
	ErrCodeInsufficientCredits        ErrorCode = "insufficient_credits"
	ErrCodeNotFound                   ErrorCode = "not_found_error"
	ErrCodeVoiceNotFound              ErrorCode = "voice_not_found"
	ErrCodeTaskNotFound               ErrorCode = "task_not_found"
	ErrCodeConflict                   ErrorCode = "conflict_error"
	ErrCodeRateLimited                ErrorCode = "rate_limit_exceeded"
	ErrCodeConcurrencyLimited         ErrorCode = "concurrency_limit_exceeded"
	ErrCodeInternal                   ErrorCode = "internal"
	ErrCodeUpstream                   ErrorCode = "upstream"
	ErrCodeService                    ErrorCode = "service"
	ErrCodeTimeout                    ErrorCode = "timeout"
)

// ParseErrorCode normalizes a raw vendor error code or alias into an ErrorCode.
func ParseErrorCode(raw string) ErrorCode {
	switch raw {
	case "invalid_request_error", "invalid_request":
		return ErrCodeInvalidRequest
	case "missing_required_field":
		return ErrCodeMissingRequiredField
	case "invalid_field_value":
		return ErrCodeInvalidFieldValue
	case "invalid_range":
		return ErrCodeInvalidRange
	case "unsupported_response_format":
		return ErrCodeUnsupportedResponseFormat
	case "unsupported_feature_for_model":
		return ErrCodeUnsupportedFeatureForModel
	case "invalid_url":
		return ErrCodeInvalidURL
	case "url_not_allowed":
		return ErrCodeURLNotAllowed
	case "unsupported_stream":
		return ErrCodeUnsupportedStream
	case "unsupported_for_stream":
		return ErrCodeUnsupportedForStream
	case "unsupported_with_async":
		return ErrCodeUnsupportedWithAsync
	case "unsupported_with_webhook":
		return ErrCodeUnsupportedWithWebhook
	case "invalid_input_source":
		return ErrCodeInvalidInputSource
	case "invalid_keyterms":
		return ErrCodeInvalidKeyterms
	case "authentication_error":
		return ErrCodeAuthentication
	case "permission_error":
		return ErrCodePermission
	case "safety_guardrail_blocked":
		return ErrCodeSafetyBlocked
	case "insufficient_credits", "billing_error":
		return ErrCodeInsufficientCredits
	case "not_found_error":
		return ErrCodeNotFound
	case "voice_not_found":
		return ErrCodeVoiceNotFound
	case "task_not_found":
		return ErrCodeTaskNotFound
	case "conflict_error":
		return ErrCodeConflict
	case "rate_limit_exceeded", "rate_limit_error":
		return ErrCodeRateLimited
	case "concurrency_limit_exceeded":
		return ErrCodeConcurrencyLimited
	case "internal":
		return ErrCodeInternal
	case "upstream":
		return ErrCodeUpstream
	case "service":
		return ErrCodeService
	case "timeout":
		return ErrCodeTimeout
	default:
		return ErrorCode(raw)
	}
}

// String returns the canonical wire string for the error code.
func (c ErrorCode) String() string {
	return string(c)
}

// UnmarshalJSON parses a JSON string through ParseErrorCode.
func (c *ErrorCode) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c = ParseErrorCode(raw)
	return nil
}

func errorCodeOfStatus(status int) ErrorCode {
	switch status {
	case 400:
		return ErrCodeInvalidRequest
	case 401:
		return ErrCodeAuthentication
	case 402:
		return ErrCodeInsufficientCredits
	case 403:
		return ErrCodePermission
	case 404:
		return ErrCodeNotFound
	case 409:
		return ErrCodeConflict
	case 429:
		return ErrCodeRateLimited
	case 500:
		return ErrCodeInternal
	case 502:
		return ErrCodeUpstream
	case 503:
		return ErrCodeService
	case 504:
		return ErrCodeTimeout
	default:
		return ErrorCode(fmt.Sprintf("http_%d", status))
	}
}

const maxVendorMessageRunes = 500

// MossApiError represents a non-2xx MOSS HTTP response.
type MossApiError struct {
	Status  int
	Code    ErrorCode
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
func MossApiErrorFromResponse(status int, body []byte) *MossApiError {
	var code ErrorCode
	rawCode, rawKind, message, param, ok := parseMossErrorEnvelope(body)
	if ok {
		chosen := rawCode
		if chosen == "" {
			chosen = rawKind
		}
		if chosen != "" {
			code = ParseErrorCode(chosen)
		} else {
			code = errorCodeOfStatus(status)
		}
	} else {
		code = errorCodeOfStatus(status)
	}

	return &MossApiError{
		Status:  status,
		Code:    code,
		Message: takeRunes(message, maxVendorMessageRunes),
		Param:   param,
	}
}

// Retryable reports whether retrying the same request later may succeed.
func (e *MossApiError) Retryable() bool {
	if e == nil {
		return false
	}
	switch e.Code {
	case ErrCodeRateLimited, ErrCodeConcurrencyLimited, ErrCodeInternal, ErrCodeUpstream, ErrCodeService, ErrCodeTimeout:
		return true
	}
	return e.Status == 429 || e.Status >= 500
}

// RejectsKey reports whether the API key itself was refused.
func (e *MossApiError) RejectsKey() bool {
	if e == nil {
		return false
	}
	return e.Code == ErrCodeAuthentication || e.Code == ErrCodePermission || e.Status == 401
}

func (e *MossApiError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("HTTP %d %s", e.Status, e.Code)
}

// Limit is returned when a request is refused locally because it violates a documented MOSS limit.
type Limit struct {
	What    string
	Got     string
	Allowed string
}

func (l *Limit) Error() string {
	if l == nil {
		return ""
	}
	return fmt.Sprintf("%s is %s; MOSS allows %s", l.What, l.Got, l.Allowed)
}

func newLimit(what string, got any, allowed any) *Limit {
	return &Limit{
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
type ErrorKind string

const (
	ErrorKindAPI       ErrorKind = "api"
	ErrorKindNetwork   ErrorKind = "network"
	ErrorKindTimeout   ErrorKind = "timeout"
	ErrorKindDecode    ErrorKind = "decode"
	ErrorKindLimit     ErrorKind = "limit"
	ErrorKindCancelled ErrorKind = "cancelled"
)

// Error is the top-level transport/API error returned by MOSS connection helpers.
type Error struct {
	Kind     ErrorKind
	API      *MossApiError
	LimitErr *Limit
	Detail   string
	Cause    error
}

// NewAPIError wraps a MossApiError.
func NewAPIError(apiErr *MossApiError) *Error {
	return &Error{Kind: ErrorKindAPI, API: apiErr, Cause: apiErr}
}

// NewNetworkError wraps a network/transport failure.
func NewNetworkError(detail string, cause error) *Error {
	return &Error{Kind: ErrorKindNetwork, Detail: detail, Cause: cause}
}

// NewTimeoutError constructs a timeout Error.
func NewTimeoutError() *Error {
	return &Error{Kind: ErrorKindTimeout}
}

// NewDecodeError constructs a decode Error.
func NewDecodeError(detail string, cause error) *Error {
	return &Error{Kind: ErrorKindDecode, Detail: detail, Cause: cause}
}

// NewLimitError wraps a local Limit violation.
func NewLimitError(lim *Limit) *Error {
	return &Error{Kind: ErrorKindLimit, LimitErr: lim, Cause: lim}
}

// NewCancelledError constructs a cancelled Error.
func NewCancelledError() *Error {
	return &Error{Kind: ErrorKindCancelled}
}

// Retryable reports whether the failure is transient and worth retrying.
func (e *Error) Retryable() bool {
	if e == nil {
		return false
	}
	switch e.Kind {
	case ErrorKindAPI:
		return e.API.Retryable()
	case ErrorKindNetwork, ErrorKindTimeout:
		return true
	default:
		return false
	}
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case ErrorKindAPI:
		return fmt.Sprintf("MOSS refused the request: %v", e.API)
	case ErrorKindNetwork:
		return fmt.Sprintf("MOSS request failed: %s", e.Detail)
	case ErrorKindTimeout:
		return "MOSS request timed out"
	case ErrorKindDecode:
		return fmt.Sprintf("MOSS sent something this client cannot read: %s", e.Detail)
	case ErrorKindLimit:
		if e.LimitErr != nil {
			return e.LimitErr.Error()
		}
		return e.Detail
	case ErrorKindCancelled:
		return "MOSS request was cancelled"
	default:
		return e.Detail
	}
}

// Unwrap exposes the underlying error for errors.Is / errors.As.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// LiveErrorCode is the closed taxonomy of MOSS Live delegation SDK failure codes
// (matching `@mossai/mosslive` and `crates/media/src/moss/error.rs`).
type LiveErrorCode string

const (
	LiveErrInvalidConcurrency       LiveErrorCode = "INVALID_CONCURRENCY"
	LiveErrInvalidQueue             LiveErrorCode = "INVALID_QUEUE"
	LiveErrInvalidTimeout           LiveErrorCode = "INVALID_TIMEOUT"
	LiveErrInvalidCancelGrace       LiveErrorCode = "INVALID_CANCEL_GRACE"
	LiveErrInvalidAckTimeout        LiveErrorCode = "INVALID_ACK_TIMEOUT"
	LiveErrInvalidProgressLimit     LiveErrorCode = "INVALID_PROGRESS_LIMIT"
	LiveErrInvalidPendingCapacity   LiveErrorCode = "INVALID_PENDING_CAPACITY"
	LiveErrInvalidTaskCapacity      LiveErrorCode = "INVALID_TASK_CAPACITY"
	LiveErrInvalidConnectTimeout    LiveErrorCode = "INVALID_CONNECT_TIMEOUT"
	LiveErrOutputMustBe1To2000Chars LiveErrorCode = "OUTPUT_MUST_BE_1_TO_2000_CHARACTERS"
	LiveErrInvalidPublicProgress    LiveErrorCode = "INVALID_PUBLIC_PROGRESS"
	LiveErrTaskCancelled            LiveErrorCode = "TASK_CANCELLED"
	LiveErrExecutionTimeout         LiveErrorCode = "EXECUTION_TIMEOUT"
	LiveErrCancellationUnconfirmed  LiveErrorCode = "CANCELLATION_UNCONFIRMED"
	LiveErrDeliveryCapacity         LiveErrorCode = "DELIVERY_CAPACITY"
	LiveErrDeliveryUnconfirmed      LiveErrorCode = "DELIVERY_UNCONFIRMED"
	LiveErrDeliveryFailed           LiveErrorCode = "DELIVERY_FAILED"
	LiveErrDeliveryRejected         LiveErrorCode = "DELIVERY_REJECTED"
	LiveErrExecutorFailed           LiveErrorCode = "EXECUTOR_FAILED"
	LiveErrInvalidEvent             LiveErrorCode = "INVALID_EVENT"
	LiveErrInvalidPublicEvent       LiveErrorCode = "INVALID_PUBLIC_EVENT"
	LiveErrClientDelegationRequired LiveErrorCode = "CLIENT_DELEGATION_REQUIRED"
	LiveErrSessionChanged           LiveErrorCode = "SESSION_CHANGED"
	LiveErrSessionNotAttached       LiveErrorCode = "SESSION_NOT_ATTACHED"
	LiveErrInvalidDelegation        LiveErrorCode = "INVALID_DELEGATION"
	LiveErrInvalidContext           LiveErrorCode = "INVALID_CONTEXT"
	LiveErrDelegationConflict       LiveErrorCode = "DELEGATION_CONFLICT"
	LiveErrSessionTaskCapacity      LiveErrorCode = "SESSION_TASK_CAPACITY"
	LiveErrConnectionClosed         LiveErrorCode = "CONNECTION_CLOSED"
	LiveErrConnectionFailed         LiveErrorCode = "CONNECTION_FAILED"
	LiveErrSendFailed               LiveErrorCode = "SEND_FAILED"
	LiveErrPublicWssURLRequired     LiveErrorCode = "PUBLIC_WSS_URL_REQUIRED"
	LiveErrAPIKeyRequired           LiveErrorCode = "API_KEY_REQUIRED"
	LiveErrAttachTimeout            LiveErrorCode = "ATTACH_TIMEOUT"
	LiveErrAttachRejected           LiveErrorCode = "ATTACH_REJECTED"
)

// String returns the wire string of the LiveErrorCode.
func (c LiveErrorCode) String() string {
	return string(c)
}

// LiveError is a structured error returned by the MOSS Live delegation bridge and connection helpers.
type LiveError struct {
	Code   LiveErrorCode
	Detail string
}

// NewLiveError creates a LiveError without extra detail.
func NewLiveError(code LiveErrorCode) *LiveError {
	return &LiveError{Code: code}
}

// NewLiveErrorWithDetail creates a LiveError with a descriptive detail string.
func NewLiveErrorWithDetail(code LiveErrorCode, detail string) *LiveError {
	return &LiveError{Code: code, Detail: detail}
}

// CodeStr returns the string representation of the error code.
func (e *LiveError) CodeStr() string {
	if e == nil {
		return ""
	}
	return string(e.Code)
}

func (e *LiveError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Detail)
	}
	return string(e.Code)
}

// LiveErrorCodeOf extracts a LiveErrorCode from err when err wraps *LiveError.
func LiveErrorCodeOf(err error) (LiveErrorCode, bool) {
	var le *LiveError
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
