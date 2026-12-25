package id

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"uuid"
)

// New generates a time-sortable UUID v7 string (RFC 9562).
func New() string {
	return uuid.NewV7().String()
}

// Prefixed generates a random 16-hex-char identifier with an optional prefix (e.g. "iss_...").
func Prefixed(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	if prefix == "" {
		return hex.EncodeToString(buf[:])
	}
	return prefix + "_" + hex.EncodeToString(buf[:])
}

// Token generates a random UUID v4 string.
func Token() string {
	return uuid.New().String()
}

type traceIDCtxKey struct{}

// WithTrace attaches a trace ID to ctx.
func WithTrace(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDCtxKey{}, traceID)
}

// TraceFromContext returns the trace ID stored in ctx, or empty string if absent.
func TraceFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(traceIDCtxKey{}).(string)
	return v
}
