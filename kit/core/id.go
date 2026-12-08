package core

import (
	"context"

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
