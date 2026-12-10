package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"github.com/google/uuid"
)

// NewID generates a time-sortable UUID v7 string (RFC 9562).
func NewID() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}

// PrefixedID generates a random 16-hex-char identifier with an optional prefix (e.g. "iss_...").
func PrefixedID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	if prefix == "" {
		return hex.EncodeToString(buf[:])
	}
	return prefix + "_" + hex.EncodeToString(buf[:])
}

// OptString returns nil for empty strings and a pointer to s otherwise.
func OptString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// DerefString returns the string pointed to by p, or "" when p is nil.
func DerefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// NewToken generates a random UUID v4 string.
func NewToken() string {
	return uuid.NewString()
}

type traceIDCtxKey struct{}

// WithTraceID attaches a trace ID to ctx.
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDCtxKey{}, traceID)
}

// TraceIDFromContext returns the trace ID stored in ctx, or empty string if absent.
func TraceIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(traceIDCtxKey{}).(string)
	return v
}
