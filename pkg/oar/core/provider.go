package core

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// AbortGrace is the grace period before an unresponsive aborted subprocess is killed.
const AbortGrace = 10 * time.Second

// StrOf extracts a string property from a JSON object raw message.
func StrOf(raw json.RawMessage, key string) (string, bool) {
	return getStringField(decodeJSONObj(raw), key)
}

// FormatExitMessage formats a subprocess exit code and optional stderr tail.
func FormatExitMessage(label string, code *int, stderr string) string {
	var msg string
	if code != nil {
		msg = fmt.Sprintf("%s exited with status %d", label, *code)
	} else {
		msg = fmt.Sprintf("%s exited", label)
	}
	AppendStderr(&msg, stderr)
	return msg
}

// AppendStderr appends trimmed stderr to msg if non-empty.
func AppendStderr(msg *string, stderr string) {
	trimmed := strings.TrimSpace(stderr)
	if trimmed != "" {
		*msg += ": " + trimmed
	}
}

// ParseStdoutJSON validates and returns one NDJSON line, logging malformed non-empty lines.
func ParseStdoutJSON(runtime, line string) (json.RawMessage, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil, false
	}
	raw := json.RawMessage(trimmed)
	if !json.Valid(raw) {
		slog.Warn("dropped malformed JSON stdout line", "runtime", runtime, "line_len", len(line))
		return nil, false
	}
	return raw, true
}

// RatioFromPercent converts [0.0, 100.0] to [0.0, 1.0] rounded to 6 decimal places.
func RatioFromPercent(percent float64) float64 {
	return math.Round(percent/100.0*1e6) / 1e6
}

// OpenSessionCore opens the optional voyage record file and initializes SessionCore.
func OpenSessionCore(runtimeID, sessionID string, opts *SessionOptions, model *string) (*SessionCore, error) {
	rf, err := OpenRecordFile(opts.RecordTo)
	if err != nil {
		return nil, err
	}
	recorder := StartRecorder(rf, runtimeID, sessionID, opts.Cwd, model)
	sc := NewSessionCore(runtimeID, sessionID, recorder)
	sc.SetSessionTraceID(opts.TraceID)
	return sc, nil
}

// ChildProcess wraps a LineChild, AbortWatchdog, and exit message latch.
type ChildProcess struct {
	mu       sync.Mutex
	child    *LineChild
	watchdog *AbortWatchdog
	exitMsg  *string
}

func NewChildProcess() *ChildProcess {
	return &ChildProcess{
		watchdog: NewAbortWatchdog(),
	}
}

func (p *ChildProcess) Attach(child *LineChild) {
	p.mu.Lock()
	if p.child == nil {
		p.child = child
	}
	p.mu.Unlock()
}

func (p *ChildProcess) PID() *uint32 {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return nil
	}
	pid := ch.PID()
	if pid == 0 {
		return nil
	}
	return &pid
}

func (p *ChildProcess) Require(label string) (*LineChild, error) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return nil, IoError(fmt.Sprintf("%s is not running", label))
	}
	return ch, nil
}

func (p *ChildProcess) Status() (int, string, bool) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return 0, "", false
	}
	return ch.Status()
}

func (p *ChildProcess) StderrText() string {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return ""
	}
	return ch.StderrText()
}

func (p *ChildProcess) OnTurnFinished() {
	p.watchdog.OnTurnFinished()
}

func (p *ChildProcess) ArmAbort(sc *SessionCore) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		p.watchdog.Arm(AbortGrace, sc, ch)
	}
}

func (p *ChildProcess) RecordExit(message string) {
	p.mu.Lock()
	msg := message
	p.exitMsg = &msg
	p.mu.Unlock()
}

func (p *ChildProcess) ExitMessage() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.exitMsg == nil {
		return "", false
	}
	return *p.exitMsg, true
}

func (p *ChildProcess) FinishExit(sc *SessionCore, message string) {
	if sc != nil {
		code, sig, ok := p.Status()
		sc.ObserveExit(code, sig, ok)
		p.watchdog.FinishOnExit(sc, message)
	} else {
		p.watchdog.Wake()
	}
}

func (p *ChildProcess) KillChild(ctx context.Context) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		ch.Kill(ctx)
	}
}

func (p *ChildProcess) Dispose(ctx context.Context, sc *SessionCore) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		ch.Kill(ctx)
		if sc != nil {
			code, sig, ok := ch.Status()
			sc.ObserveExit(code, sig, ok)
		}
	}
	p.watchdog.Wake()
}

func (p *ChildProcess) SignalDispose(sc *SessionCore) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		ch.SignalKill()
		if sc != nil {
			code, sig, ok := ch.Status()
			sc.ObserveExit(code, sig, ok)
		}
	}
	p.watchdog.Wake()
}

// PendingTable stores correlated pending permission or interaction requests.
type PendingTable[V any] struct {
	mu      sync.Mutex
	entries map[string]V
}

func NewPendingTable[V any]() *PendingTable[V] {
	return &PendingTable[V]{entries: make(map[string]V)}
}

func (t *PendingTable[V]) Insert(requestID string, entry V) {
	t.mu.Lock()
	t.entries[requestID] = entry
	t.mu.Unlock()
}

func (t *PendingTable[V]) Remove(requestID string) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.entries[requestID]
	if ok {
		delete(t.entries, requestID)
	}
	return v, ok
}

func (t *PendingTable[V]) Take(requestID, runtimeLabel string) (V, error) {
	v, ok := t.Remove(requestID)
	if !ok {
		var zero V
		return zero, Rejected(RejectionUnknownRequest, fmt.Sprintf("%s no longer waits on `%s`", runtimeLabel, requestID))
	}
	return v, nil
}

func (t *PendingTable[V]) WithLock(fn func(entries map[string]V) error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return fn(t.entries)
}

func (t *PendingTable[V]) Clear() {
	t.mu.Lock()
	clear(t.entries)
	t.mu.Unlock()
}

func (t *PendingTable[V]) DrainAll() map[string]V {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.entries
	t.entries = make(map[string]V)
	return out
}

func (t *PendingTable[V]) WithdrawPermission(requestID string, sc *SessionCore, agentPath func(V) []string, reason string) {
	if entry, ok := t.Remove(requestID); ok {
		msg := reason
		dec := Deny(&msg)
		sc.Emit(agentPath(entry), EventKind{
			Type:               EventPermissionResolved,
			RequestID:          requestID,
			PermissionDecision: &dec,
		})
	}
}

// PendingRPCCalls correlates outbound numbered RPC requests with their response channels.
type PendingRPCCalls[K comparable, V any] struct {
	nextID  atomic.Uint64
	mu      sync.Mutex
	waiters map[K]chan V
}

func NewPendingRPCCalls[K comparable, V any]() *PendingRPCCalls[K, V] {
	return &PendingRPCCalls[K, V]{waiters: make(map[K]chan V)}
}

func (p *PendingRPCCalls[K, V]) NextSeq() uint64 {
	return p.nextID.Add(1)
}

// Register creates a buffered response channel and returns it plus a cleanup function.
func (p *PendingRPCCalls[K, V]) Register(key K) (<-chan V, func()) {
	ch := make(chan V, 1)
	p.mu.Lock()
	p.waiters[key] = ch
	p.mu.Unlock()
	cleanup := func() {
		p.mu.Lock()
		if cur, ok := p.waiters[key]; ok && cur == ch {
			delete(p.waiters, key)
		}
		p.mu.Unlock()
	}
	return ch, cleanup
}

func (p *PendingRPCCalls[K, V]) Resolve(key K, value V) bool {
	p.mu.Lock()
	ch, ok := p.waiters[key]
	if ok {
		delete(p.waiters, key)
	}
	p.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- value:
	default:
	}
	return true
}

func (p *PendingRPCCalls[K, V]) ResolveAllWith(makeValue func(K) V) int {
	p.mu.Lock()
	all := p.waiters
	p.waiters = make(map[K]chan V)
	p.mu.Unlock()
	for k, ch := range all {
		select {
		case ch <- makeValue(k):
		default:
		}
	}
	return len(all)
}
