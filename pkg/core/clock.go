package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/goccy/go-yaml"
)

// Clock provides wall-clock timestamps (injectable for deterministic testing).
type Clock interface {
	Now() time.Time
	NowMS() int64
}

// SystemClock implements Clock using the OS wall clock.
type SystemClock struct{}

// Now returns the current UTC time.
func (SystemClock) Now() time.Time {
	return time.Now().UTC() //ward:allow time-now
}

// NowMS returns the current Unix epoch timestamp in milliseconds.
func (SystemClock) NowMS() int64 {
	return time.Now().UnixMilli() //ward:allow time-now
}

var defaultSystemClock Clock = SystemClock{}

// DefaultClock returns the shared SystemClock singleton.
func DefaultClock() Clock {
	return defaultSystemClock
}

// ManualClock is a thread-safe deterministic clock for tests.
type ManualClock struct {
	ms atomic.Int64
}

// NewManualClock creates a ManualClock initialized to startMS (Unix epoch milliseconds).
func NewManualClock(startMS int64) *ManualClock {
	c := &ManualClock{}
	c.ms.Store(startMS)
	return c
}

// Now returns the manual clock's current UTC time.
func (c *ManualClock) Now() time.Time {
	return time.UnixMilli(c.ms.Load()).UTC()
}

// NowMS returns the manual clock's current Unix epoch milliseconds.
func (c *ManualClock) NowMS() int64 {
	return c.ms.Load()
}

// Set sets the manual clock to t.
func (c *ManualClock) Set(t time.Time) {
	c.ms.Store(t.UnixMilli())
}

// SetMS sets the manual clock to ms (Unix epoch milliseconds).
func (c *ManualClock) SetMS(ms int64) {
	c.ms.Store(ms)
}

// Advance moves the manual clock forward by d and returns the new timestamp in milliseconds.
func (c *ManualClock) Advance(d time.Duration) int64 {
	return c.ms.Add(d.Milliseconds())
}

// NewID generates a time-sortable UUID v7 string (RFC 9562).
func NewID() string {
	return uuid.NewV7().String()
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
	return uuid.New().String()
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

type keyLockEntry struct {
	ch   chan struct{}
	refs int
}

// KeyLock provides leak-free per-key mutual exclusion with context cancellation support.
// Idle keys are automatically reclaimed when the last holder/waiter releases.
type KeyLock[K comparable] struct {
	mu    sync.Mutex
	slots map[K]*keyLockEntry
}

// NewKeyLock creates an empty KeyLock.
func NewKeyLock[K comparable]() *KeyLock[K] {
	return &KeyLock[K]{
		slots: make(map[K]*keyLockEntry),
	}
}

// Len returns the number of keys currently tracked (active holders or waiters).
func (l *KeyLock[K]) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.slots)
}

// IsEmpty reports whether no keys are currently active.
func (l *KeyLock[K]) IsEmpty() bool {
	return l.Len() == 0
}

// Lock acquires exclusive ownership for key, respecting ctx cancellation.
// The returned unlock function must be called exactly once (idempotent if called multiple times).
func (l *KeyLock[K]) Lock(ctx context.Context, key K) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	l.mu.Lock()
	entry, ok := l.slots[key]
	if !ok {
		entry = &keyLockEntry{ch: make(chan struct{}, 1)}
		l.slots[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	select {
	case entry.ch <- struct{}{}:
		var released atomic.Bool
		return func() {
			if !released.CompareAndSwap(false, true) {
				return
			}
			<-entry.ch
			l.releaseRef(key, entry)
		}, nil
	case <-ctx.Done():
		l.releaseRef(key, entry)
		return nil, ctx.Err()
	}
}

func (l *KeyLock[K]) releaseRef(key K, entry *keyLockEntry) {
	l.mu.Lock()
	entry.refs--
	if entry.refs == 0 && l.slots[key] == entry {
		delete(l.slots, key)
	}
	l.mu.Unlock()
}

// UTF16Len returns the number of UTF-16 code units needed to encode s without allocating.
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// CollapseWhitespace collapses runs of Unicode whitespace into single ASCII spaces and trims ends.
func CollapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// FirstNonEmpty returns the first trimmed non-empty string in vals, or "".
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// SplitFrontMatter splits a Markdown document beginning with a `---` YAML front
// matter fence into (yamlHeader, body, true). If no valid front matter envelope
// exists, it returns ("", text, false).
func SplitFrontMatter(text string) (header string, body string, ok bool) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	rest, hasOpen := strings.CutPrefix(normalized, "---\n")
	if !hasOpen {
		return "", normalized, false
	}
	if afterEmpty, isEmpty := strings.CutPrefix(rest, "---\n"); isEmpty {
		return "", afterEmpty, true
	}
	if rest == "---" {
		return "", "", true
	}
	if fm, after, found := strings.Cut(rest, "\n---\n"); found {
		return fm, after, true
	}
	if fm, found := strings.CutSuffix(rest, "\n---"); found {
		return fm, "", true
	}
	return "", normalized, false
}

// ParseFrontMatterMap decodes a YAML front matter block into a flat string map
// using goccy/go-yaml (ordered MapSlice, zero map[string]any). String values
// are trimmed of surrounding whitespace/newlines.
func ParseFrontMatterMap(yamlHeader string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(yamlHeader) == "" {
		return out
	}
	var entries yaml.MapSlice
	if err := yaml.UnmarshalWithOptions([]byte(yamlHeader), &entries, yaml.UseOrderedMap(), yaml.AllowDuplicateMapKey()); err != nil {
		return out
	}
	for _, item := range entries {
		k, ok := item.Key.(string)
		if !ok {
			k = fmt.Sprint(item.Key)
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		if s, ok := yamlScalarToString(item.Value); ok {
			out[key] = s
		}
	}
	return out
}

func yamlScalarToString(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return strings.TrimSpace(x), true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case uint64:
		return strconv.FormatUint(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), true
	default:
		return "", false
	}
}
