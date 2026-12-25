package id

import (
	"context"
	"strings"
	"testing"
)

func TestNewAndToken(t *testing.T) {
	v7 := New()
	if len(v7) != 36 || v7[14] != '7' {
		t.Fatalf("New() = %q, want RFC 9562 UUID v7", v7)
	}
	tok := Token()
	if len(tok) != 36 || tok[14] != '4' {
		t.Fatalf("Token() = %q, want UUID v4", tok)
	}
	if v7 == tok {
		t.Fatalf("New() and Token() unexpectedly matched: %q", v7)
	}
}

func TestPrefixed(t *testing.T) {
	bare := Prefixed("")
	if len(bare) != 16 || strings.Contains(bare, "_") {
		t.Fatalf("Prefixed(\"\") = %q, want 16 hex chars", bare)
	}
	iss := Prefixed("iss")
	if !strings.HasPrefix(iss, "iss_") || len(iss) != 20 {
		t.Fatalf("Prefixed(\"iss\") = %q, want iss_<16 hex>", iss)
	}
}

func TestTraceContext(t *testing.T) {
	var nilCtx context.Context
	if got := TraceFromContext(nilCtx); got != "" {
		t.Fatalf("TraceFromContext(nil) = %q, want empty", got)
	}
	if got := TraceFromContext(context.Background()); got != "" {
		t.Fatalf("TraceFromContext(bg) = %q, want empty", got)
	}
	ctx := WithTrace(context.Background(), "tr_123")
	if got := TraceFromContext(ctx); got != "tr_123" {
		t.Fatalf("TraceFromContext = %q, want tr_123", got)
	}
}
