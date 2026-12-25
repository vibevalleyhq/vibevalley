package telemetry

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

// RedactingHandler is a slog.Handler that automatically redacts sensitive attribute keys
// and secret/token patterns in messages and attribute values before writing to a RotatingLogSink
// and/or an io.Writer (e.g. stderr).
type RedactingHandler struct {
	level  slog.Leveler
	sink   *RotatingLogSink
	writer io.Writer
	mu     *sync.Mutex
	clock  core.Clock
	groups []string
	attrs  []slog.Attr
}

// RedactingHandlerOptions configures RedactingHandler.
type RedactingHandlerOptions struct {
	Level  slog.Leveler
	Sink   *RotatingLogSink
	Writer io.Writer
	Clock  core.Clock
}

// NewRedactingHandler constructs a RedactingHandler.
func NewRedactingHandler(opts RedactingHandlerOptions) *RedactingHandler {
	lvl := opts.Level
	if lvl == nil {
		lvl = slog.LevelInfo
	}
	clk := opts.Clock
	if clk == nil {
		clk = core.DefaultClock()
	}
	return &RedactingHandler{
		level:  lvl,
		sink:   opts.Sink,
		writer: opts.Writer,
		mu:     &sync.Mutex{},
		clock:  clk,
	}
}

func (h *RedactingHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *RedactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cp := *h
	cp.attrs = append(slices.Clone(h.attrs), attrs...)
	return &cp
}

func (h *RedactingHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	cp := *h
	cp.groups = append(slices.Clone(h.groups), name)
	return &cp
}

func (h *RedactingHandler) Handle(ctx context.Context, r slog.Record) error {
	redactor := core.GlobalRedactor()

	ts := r.Time
	if ts.IsZero() {
		ts = h.clock.Now()
	}
	msg, _ := redactor.RedactString(r.Message)

	var fields []string
	if traceID := xid.TraceFromContext(ctx); traceID != "" {
		fields = append(fields, "trace_id="+traceID)
	}
	prefix := ""
	if len(h.groups) > 0 {
		prefix = strings.Join(h.groups, ".") + "."
	}
	appendAttr := func(a slog.Attr) {
		a.Value = a.Value.Resolve()
		if a.Equal(slog.Attr{}) {
			return
		}
		key := prefix + a.Key
		if core.IsSensitiveKey(a.Key) || core.IsSensitiveKey(key) {
			fields = append(fields, key+"="+core.Redacted)
			return
		}
		valStr, _ := redactor.RedactString(a.Value.String())
		fields = append(fields, key+"="+valStr)
	}

	for _, a := range h.attrs {
		appendAttr(a)
	}
	r.Attrs(func(a slog.Attr) bool {
		appendAttr(a)
		return true
	})

	var b strings.Builder
	b.Grow(64 + len(msg) + len(fields)*16)
	fmt.Fprintf(&b, "[%02d:%02d:%02d.%03d] %-5s %s",
		ts.Hour(), ts.Minute(), ts.Second(), ts.Nanosecond()/1_000_000,
		r.Level.String(), msg,
	)
	for _, f := range fields {
		b.WriteByte(' ')
		b.WriteString(f)
	}
	line := b.String()

	if h.sink != nil {
		h.sink.PushLine(line)
	}
	if h.writer != nil {
		h.mu.Lock()
		_, err := io.WriteString(h.writer, line+"\n")
		h.mu.Unlock()
		return err
	}
	return nil
}

// MultiHandler fans out slog records to multiple underlying handlers (e.g. RedactingHandler + TimelineHandler).
type MultiHandler struct {
	handlers []slog.Handler
}

// NewMultiHandler creates a slog.Handler dispatching to all non-nil handlers.
func NewMultiHandler(handlers ...slog.Handler) *MultiHandler {
	out := make([]slog.Handler, 0, len(handlers))
	for _, h := range handlers {
		if h != nil {
			out = append(out, h)
		}
	}
	return &MultiHandler{handlers: out}
}

func (m *MultiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range m.handlers {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (m *MultiHandler) Handle(ctx context.Context, r slog.Record) error {
	var firstErr error
	for _, h := range m.handlers {
		if h.Enabled(ctx, r.Level) {
			if err := h.Handle(ctx, r.Clone()); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (m *MultiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		next[i] = h.WithAttrs(attrs)
	}
	return &MultiHandler{handlers: next}
}

func (m *MultiHandler) WithGroup(name string) slog.Handler {
	next := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		next[i] = h.WithGroup(name)
	}
	return &MultiHandler{handlers: next}
}
