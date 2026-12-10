package ai

import (
	"errors"
	"fmt"
)

// BrainErrorKind classifies errors returned by Layer 0 model clients and callers.
type BrainErrorKind int

const (
	ErrNoKey BrainErrorKind = iota + 1
	ErrContextOverflow
	ErrNetwork
	ErrModel
	ErrStore
	ErrBusy
	ErrCancelled
)

// String returns a human-readable identifier for the error kind.
func (k BrainErrorKind) String() string {
	switch k {
	case ErrNoKey:
		return "no_key"
	case ErrContextOverflow:
		return "context_overflow"
	case ErrNetwork:
		return "network"
	case ErrModel:
		return "model"
	case ErrStore:
		return "store"
	case ErrBusy:
		return "busy"
	case ErrCancelled:
		return "cancelled"
	default:
		return fmt.Sprintf("unknown(%d)", int(k))
	}
}

// BrainError is the structured error type shared across model communication and agent execution.
type BrainError struct {
	Kind    BrainErrorKind
	Message string
	Cause   error
}

// Error implements the error interface with messages matching the Rust BrainError variants.
func (e *BrainError) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case ErrNoKey:
		if e.Message != "" {
			return e.Message
		}
		return "no API key is set for the model"
	case ErrContextOverflow:
		return "model context window overflow: " + e.Message
	case ErrNetwork:
		return "network: " + e.Message
	case ErrModel:
		return "model: " + e.Message
	case ErrStore:
		return "store: " + e.Message
	case ErrBusy:
		if e.Message != "" {
			return e.Message
		}
		return "a turn is already unfinished; resume it first"
	case ErrCancelled:
		if e.Message != "" {
			return e.Message
		}
		return "cancelled"
	default:
		if e.Message != "" {
			return e.Message
		}
		return e.Kind.String()
	}
}

// Unwrap returns the underlying cause, if any.
func (e *BrainError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Is supports errors.Is matching against another *BrainError (or BrainError) by Kind.
func (e *BrainError) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	if t, ok := target.(*BrainError); ok && t != nil {
		return e.Kind == t.Kind
	}
	return false
}

// Sentinel BrainError values for convenience with errors.Is.
var (
	SentinelNoKey           = NewNoKeyError()
	SentinelContextOverflow = NewContextOverflowError("")
	SentinelNetwork         = NewNetworkError("")
	SentinelModel           = NewModelError("")
	SentinelStore           = NewStoreError("")
	SentinelBusy            = NewBusyError()
	SentinelCancelled       = NewCancelledError()
)

// NewNoKeyError constructs an ErrNoKey BrainError.
func NewNoKeyError() *BrainError {
	return &BrainError{Kind: ErrNoKey}
}

// NewContextOverflowError constructs an ErrContextOverflow BrainError.
func NewContextOverflowError(msg string) *BrainError {
	return &BrainError{Kind: ErrContextOverflow, Message: msg}
}

// NewNetworkError constructs an ErrNetwork BrainError.
func NewNetworkError(msg string) *BrainError {
	return &BrainError{Kind: ErrNetwork, Message: msg}
}

// NewNetworkErrorCause constructs an ErrNetwork BrainError wrapping cause.
func NewNetworkErrorCause(msg string, cause error) *BrainError {
	if msg == "" && cause != nil {
		msg = cause.Error()
	}
	return &BrainError{Kind: ErrNetwork, Message: msg, Cause: cause}
}

// NewModelError constructs an ErrModel BrainError.
func NewModelError(msg string) *BrainError {
	return &BrainError{Kind: ErrModel, Message: msg}
}

// NewStoreError constructs an ErrStore BrainError.
func NewStoreError(msg string) *BrainError {
	return &BrainError{Kind: ErrStore, Message: msg}
}

// NewBusyError constructs an ErrBusy BrainError.
func NewBusyError() *BrainError {
	return &BrainError{Kind: ErrBusy}
}

// NewCancelledError constructs an ErrCancelled BrainError.
func NewCancelledError() *BrainError {
	return &BrainError{Kind: ErrCancelled}
}

// IsKind reports whether err (or any error in its chain) is a *BrainError with the given Kind.
func IsKind(err error, kind BrainErrorKind) bool {
	var be *BrainError
	if errors.As(err, &be) && be != nil {
		return be.Kind == kind
	}
	return false
}
