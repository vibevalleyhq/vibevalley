// Package durable provides persistent conversations, entries, documents,
// submissions, tasks, signals, pluggable storage backends (Memory, JSONL, SQL),
// a durable state-machine scheduler, task graph projection, conversation export,
// and metadata-only telemetry.
package durable

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	// ConversationScope is the document scope kind for conversation-scoped documents.
	ConversationScope = "conversation"
	// TaskScope is the document scope kind for task-scoped documents.
	TaskScope = "task"
)

// ErrorKind classifies typed errors returned by package durable.
// ErrorKind itself implements error so callers can use errors.Is(err, ErrMissing)
// or IsKind(err, ErrMissing) directly.
type ErrorKind uint8

const (
	ErrInvalid ErrorKind = iota + 1
	ErrMissingApiKey
	ErrMissing
	ErrClosed
	ErrCommit
	ErrTimeout
	ErrSQL
	ErrJSON
)

// Error returns the canonical description of the error kind.
func (k ErrorKind) Error() string {
	switch k {
	case ErrInvalid:
		return "durable: invalid argument or state"
	case ErrMissingApiKey:
		return "no API key is set for the model"
	case ErrMissing:
		return "missing durable record"
	case ErrClosed:
		return "durable store is closed"
	case ErrCommit:
		return "transaction commit failed"
	case ErrTimeout:
		return "waiting for task timed out"
	case ErrSQL:
		return "durable SQL error"
	case ErrJSON:
		return "durable JSON error"
	default:
		return "durable: unknown error"
	}
}

// Error is a structured durable runtime error with a typed ErrorKind and optional cause.
type Error struct {
	Kind    ErrorKind
	Message string
	Cause   error
}

// NewError constructs a typed durable *Error.
func NewError(kind ErrorKind, msg string) *Error {
	return &Error{Kind: kind, Message: msg}
}

// WrapError constructs a typed durable *Error wrapping cause.
func WrapError(kind ErrorKind, msg string, cause error) *Error {
	return &Error{Kind: kind, Message: msg, Cause: cause}
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case ErrMissing:
		if e.Message != "" {
			return fmt.Sprintf("missing durable record %s", e.Message)
		}
		return e.Kind.Error()
	case ErrCommit:
		if e.Message != "" && e.Cause != nil {
			return fmt.Sprintf("transaction commit failed: %s: %v", e.Message, e.Cause)
		}
		if e.Message != "" {
			return fmt.Sprintf("transaction commit failed: %s", e.Message)
		}
		if e.Cause != nil {
			return fmt.Sprintf("transaction commit failed: %v", e.Cause)
		}
		return e.Kind.Error()
	case ErrMissingApiKey, ErrClosed, ErrTimeout:
		if e.Message != "" {
			return e.Message
		}
		return e.Kind.Error()
	default:
		if e.Message != "" && e.Cause != nil {
			return fmt.Sprintf("%s: %v", e.Message, e.Cause)
		}
		if e.Message != "" {
			return e.Message
		}
		if e.Cause != nil {
			return e.Cause.Error()
		}
		return e.Kind.Error()
	}
}

// Unwrap returns the underlying cause error if present.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Is supports errors.Is(err, ErrClosed) and errors.Is(err, &Error{Kind: ErrClosed}).
func (e *Error) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	if k, ok := target.(ErrorKind); ok {
		return e.Kind == k
	}
	if other, ok := target.(*Error); ok {
		return e.Kind == other.Kind
	}
	return false
}

// IsKind reports whether err (or any wrapped error in its chain) has ErrorKind kind.
func IsKind(err error, kind ErrorKind) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, kind)
}

// NowMS returns the current Unix epoch timestamp in milliseconds via kit/core's default clock.
func NowMS() int64 {
	return core.DefaultClock().NowMS()
}

// NewID generates a strictly monotonic, lexicographically time-ordered lowercase
// RFC 9562 UUID v7 identifier using Go's stdlib uuid package.
func NewID() string {
	return uuid.NewV7().String()
}

// NewPrefixedID generates a prefixed monotonic UUID v7 identifier (`{prefix}_{uuid}`).
// If prefix is empty, it returns the unprefixed UUID v7.
func NewPrefixedID(prefix string) string {
	if prefix == "" {
		return NewID()
	}
	return prefix + "_" + NewID()
}

// V7TimestampMS extracts the 48-bit Unix epoch millisecond timestamp from a raw or
// `<prefix>_<uuid>` UUID v7 string. Returns (0, false) for non-v7 or invalid inputs.
func V7TimestampMS(raw string) (int64, bool) {
	parsed, err := uuid.Parse(raw)
	if err != nil {
		idx := strings.LastIndexByte(raw, '_')
		if idx < 0 || idx+1 >= len(raw) {
			return 0, false
		}
		parsed, err = uuid.Parse(raw[idx+1:])
		if err != nil {
			return 0, false
		}
	}
	if (parsed[6] >> 4) != 7 {
		return 0, false
	}
	return int64(binary.BigEndian.Uint64(parsed[:8]) >> 16), true
}

// normalizeJSON ensures raw is valid compact JSON, defaulting to fallback when empty.
func normalizeJSON(raw json.RawMessage, fallback string) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage(fallback), nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return nil, WrapError(ErrJSON, "invalid JSON payload", err)
	}
	return json.RawMessage(buf.Bytes()), nil
}

// mustCompactJSON compacts a known-valid JSON literal or returns fallback.
func mustCompactJSON(raw json.RawMessage, fallback string) json.RawMessage {
	out, err := normalizeJSON(raw, fallback)
	if err != nil {
		return json.RawMessage(fallback)
	}
	return out
}

func cloneJSON(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	cp := make(json.RawMessage, len(raw))
	copy(cp, raw)
	return cp
}

// jsonObject parses a JSON object into key -> json.RawMessage without map[string]any.
func decodeJSONObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("JSON value is null, expected object")
	}
	return obj, nil
}

func encodeJSONObject(obj map[string]json.RawMessage) (json.RawMessage, error) {
	b, err := json.Marshal(obj)
	if err != nil {
		return nil, WrapError(ErrJSON, "marshal JSON object", err)
	}
	return json.RawMessage(b), nil
}

func jsonString(raw json.RawMessage, fallback string) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fallback
	}
	return string(trimmed)
}
