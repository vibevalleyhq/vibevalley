package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const (
	killGrace          = 2 * time.Second
	stdoutEOFExitGrace = 5 * time.Second
	grandchildSettle   = 50 * time.Millisecond

	maxWireTraceSessions        = 8
	maxWireTraceLinesPerSession = 400
	maxWireTraceBytesPerSession = 128 * 1024
)

// AbortWatchdog disarms when the active turn finishes or the session exits;
// otherwise kills the child after grace and marks the exit as aborted.
type AbortWatchdog struct {
	turnsFinished atomic.Uint64
	abortKilled   atomic.Bool
	mu            sync.Mutex
	notifyCh      chan struct{}
}

func NewAbortWatchdog() *AbortWatchdog {
	return &AbortWatchdog{notifyCh: make(chan struct{})}
}

func (w *AbortWatchdog) signalWaiters() {
	w.mu.Lock()
	close(w.notifyCh)
	w.notifyCh = make(chan struct{})
	w.mu.Unlock()
}

func (w *AbortWatchdog) waitChan() <-chan struct{} {
	w.mu.Lock()
	ch := w.notifyCh
	w.mu.Unlock()
	return ch
}

func (w *AbortWatchdog) OnTurnFinished() {
	w.turnsFinished.Add(1)
	w.signalWaiters()
}

func (w *AbortWatchdog) Wake() {
	w.signalWaiters()
}

func (w *AbortWatchdog) Arm(grace time.Duration, core *SessionCore, child *LineChild) {
	w.ArmWith(grace, core, func() {
		child.Kill(context.Background())
	})
}

func (w *AbortWatchdog) ArmWith(grace time.Duration, core *SessionCore, onTimeout func()) <-chan struct{} {
	turn := w.turnsFinished.Load()
	done := make(chan struct{})
	core.Tasks().Go("oar.abort_watchdog", func(context.Context) {
		defer close(done)
		timer := time.NewTimer(grace)
		defer timer.Stop()
		for {
			ch := w.waitChan()
			if w.turnsFinished.Load() != turn || !core.TurnActive() {
				return
			}
			select {
			case <-ch:
			case <-timer.C:
				if w.turnsFinished.Load() != turn || !core.TurnActive() {
					return
				}
				w.abortKilled.Store(true)
				onTimeout()
				return
			}
		}
	})
	return done
}

func (w *AbortWatchdog) FinishOnExit(core *SessionCore, message string) {
	if w.abortKilled.Load() && core.TurnActive() {
		core.EmitRoot(EventKind{
			Type:   EventTurnFinished,
			Reason: StopAborted,
		})
		core.Finish(nil)
	} else {
		msg := message
		core.Finish(&msg)
	}
	w.signalWaiters()
}

// SpawnInProcessGroup starts cmd in its own OS process group.
func SpawnInProcessGroup(cmd *exec.Cmd) error {
	configureProcessGroup(cmd)
	return cmd.Start()
}

// WireTraceEntry is a single captured redacted wire line.
type WireTraceEntry struct {
	Dir  string `json:"dir"`
	Line string `json:"line"`
}

// WireTraceSnapshot captures recent wire traffic for one subprocess session.
type WireTraceSnapshot struct {
	Label   string           `json:"label"`
	PID     uint32           `json:"pid"`
	Entries []WireTraceEntry `json:"entries"`
}

type sessionWireBuffer struct {
	mu      sync.Mutex
	label   string
	pid     uint32
	bytes   int
	entries []WireTraceEntry
}

func (b *sessionWireBuffer) push(dir, line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = append(b.entries, WireTraceEntry{Dir: dir, Line: line})
	b.bytes += len(dir) + len(line)
	for len(b.entries) > maxWireTraceLinesPerSession || (b.bytes > maxWireTraceBytesPerSession && len(b.entries) > 1) {
		ev := b.entries[0]
		b.entries = b.entries[1:]
		b.bytes -= len(ev.Dir) + len(ev.Line)
	}
}

func (b *sessionWireBuffer) snapshot() WireTraceSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := make([]WireTraceEntry, len(b.entries))
	copy(cp, b.entries)
	return WireTraceSnapshot{Label: b.label, PID: b.pid, Entries: cp}
}

type wireTraceRing struct {
	mu          sync.Mutex
	maxSessions int
	sessions    []*sessionWireBuffer
}

func newWireTraceRing(maxSessions int) *wireTraceRing {
	if maxSessions < 1 {
		maxSessions = 1
	}
	return &wireTraceRing{maxSessions: maxSessions}
}

func (r *wireTraceRing) register(label string, pid uint32) *sessionWireBuffer {
	r.mu.Lock()
	defer r.mu.Unlock()
	buf := &sessionWireBuffer{label: label, pid: pid}
	if len(r.sessions) >= r.maxSessions {
		r.sessions = r.sessions[1:]
	}
	r.sessions = append(r.sessions, buf)
	return buf
}

func (r *wireTraceRing) snapshots() []WireTraceSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]WireTraceSnapshot, len(r.sessions))
	for i, s := range r.sessions {
		out[i] = s.snapshot()
	}
	return out
}

var globalWireRing = newWireTraceRing(maxWireTraceSessions)

// RecentWireTraces returns bounded redacted wire snapshots for recent subprocess sessions.
func RecentWireTraces() []WireTraceSnapshot {
	return globalWireRing.snapshots()
}

var wireSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(sk-[a-zA-Z0-9_\-]{8,})\b`),
	regexp.MustCompile(`(?i)\b(Bearer\s+[A-Za-z0-9._\-+/=]{8,})`),
	regexp.MustCompile(`(?i)("?(?:api[_-]?key|apikey|token|secret|password|authorization)"?\s*:\s*")([^"]{6,})(")`),
}

// RedactWireLine masks common credential patterns in wire traces.
func RedactWireLine(line string) string {
	out := wireSecretPatterns[0].ReplaceAllString(line, "[REDACTED]")
	out = wireSecretPatterns[1].ReplaceAllString(out, "Bearer [REDACTED]")
	out = wireSecretPatterns[2].ReplaceAllString(out, "${1}[REDACTED]${3}")
	return out
}

// WireTrace captures redacted wire lines into the global ring and optional VIBEVALLEY_AGENTS_TRACE file.
type WireTrace struct {
	fileMu   sync.Mutex
	file     *os.File
	ringSlot *sessionWireBuffer
	traceID  *string
}

func OpenWireTrace(label string, pid uint32, traceID *string) *WireTrace {
	var f *os.File
	if dir := os.Getenv("VIBEVALLEY_AGENTS_TRACE"); dir != "" {
		if os.MkdirAll(dir, 0o700) == nil {
			clean := strings.NewReplacer(":", "-", "/", "-").Replace(label)
			if created, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.jsonl", clean, pid))); err == nil {
				f = created
			}
		}
	}
	slot := globalWireRing.register(label, pid)
	return &WireTrace{
		file:     f,
		ringSlot: slot,
		traceID:  NormalizeTraceID(traceID),
	}
}

func (t *WireTrace) Log(direction, line string) {
	if t == nil {
		return
	}
	clean := RedactWireLine(line)
	t.ringSlot.push(direction, clean)
	if t.file != nil {
		var parsed json.RawMessage
		if json.Valid([]byte(clean)) {
			parsed = json.RawMessage(clean)
		} else {
			parsed, _ = json.Marshal(clean)
		}
		entry := struct {
			Dir     string          `json:"dir"`
			TraceID *string         `json:"traceId,omitempty"`
			Line    json.RawMessage `json:"line"`
		}{Dir: direction, TraceID: t.traceID, Line: parsed}
		b, _ := json.Marshal(entry)
		b = append(b, '\n')
		t.fileMu.Lock()
		_, _ = t.file.Write(b)
		t.fileMu.Unlock()
	}
}

func (t *WireTrace) Close() {
	if t == nil {
		return
	}
	t.fileMu.Lock()
	if t.file != nil {
		_ = t.file.Close()
		t.file = nil
	}
	t.fileMu.Unlock()
}

// SpawnSpec describes a subprocess for SpawnLineChild.
type SpawnSpec struct {
	Label     string
	Binary    string
	Args      []string
	Cwd       string
	Env       []EnvVar
	Options   *SessionOptions
	EnvRemove []string
}

// LineChild manages a line-oriented subprocess with PGID reaping and wire tracing.
type LineChild struct {
	stdinMu    sync.Mutex
	stdin      io.WriteCloser
	stderrMu   sync.Mutex
	stderrTail []string
	exitMu     sync.Mutex
	exitState  *os.ProcessState
	pid        int
	exited     atomic.Bool
	killed     atomic.Bool
	killCh     chan struct{}
	killOnce   sync.Once
	exitDone   chan struct{}
	tasks      *kitcore.TaskGroup
	Trace      *WireTrace
}

// SpawnLineChild spawns a line-oriented subprocess in its own process group.
// onLine runs sequentially for each non-empty trimmed stdout line; onExit runs once after stdout EOF and process exit.
func SpawnLineChild(spec SpawnSpec, onLine func(line string), onExit func(code *int, stderr string)) (*LineChild, error) {
	cmd := exec.Command(spec.Binary, spec.Args...)
	cmd.Dir = spec.Cwd
	cmd.Env = buildChildEnv(spec)

	stdinPipe, stdoutPipe, stdoutW, stderrPipe, stderrW, err := openChildPipes(cmd)
	if err != nil {
		return nil, err
	}
	if err := SpawnInProcessGroup(cmd); err != nil {
		_, _, _, _ = stdoutPipe.Close(), stdoutW.Close(), stderrPipe.Close(), stderrW.Close()
		return nil, NotAvailableError(fmt.Sprintf("cannot start %s: %v", spec.Binary, err))
	}
	_, _ = stdoutW.Close(), stderrW.Close()
	if cmd.Process == nil {
		_, _ = stdoutPipe.Close(), stderrPipe.Close()
		return nil, IoError("spawned child has no pid")
	}
	pid := cmd.Process.Pid
	var traceID *string
	if spec.Options != nil {
		traceID = spec.Options.TraceID
	}
	trace := OpenWireTrace(spec.Label, uint32(pid), traceID)
	slog.Info("oar.child.spawned", "label", spec.Label, "pid", pid, "trace_id", derefStr(traceID))

	tasks := kitcore.NewTaskGroup(context.Background())
	lc := &LineChild{
		stdin:    stdinPipe,
		pid:      pid,
		killCh:   make(chan struct{}),
		exitDone: make(chan struct{}),
		tasks:    tasks,
		Trace:    trace,
	}

	stdoutEOF := make(chan struct{})
	waitDone := make(chan *os.ProcessState, 1)
	tasks.Go("oar.child.wait", func(context.Context) {
		_ = cmd.Wait()
		waitDone <- cmd.ProcessState
	})

	// Goroutine A: reaper
	tasks.Go("oar.child.reaper", func(context.Context) {
		defer close(lc.exitDone)
		defer trace.Close()
		var ps *os.ProcessState
		select {
		case ps = <-waitDone:
			if lc.killed.Load() {
				signalProcessGroupKill(pid)
			}
		case <-lc.killCh:
			lc.closeStdin()
			ps = ReapProcessGroup(context.Background(), cmd, waitDone, pid, killGrace)
		case <-stdoutEOF:
			timer := time.NewTimer(stdoutEOFExitGrace)
			select {
			case ps = <-waitDone:
			case <-lc.killCh:
				lc.closeStdin()
				ps = ReapProcessGroup(context.Background(), cmd, waitDone, pid, killGrace)
			case <-timer.C:
				lc.closeStdin()
				ps = ReapProcessGroup(context.Background(), cmd, waitDone, pid, 500*time.Millisecond)
			}
			timer.Stop()
		}
		lc.exitMu.Lock()
		lc.exitState = ps
		lc.exitMu.Unlock()
		lc.exited.Store(true)
	})

	// Goroutine B: rolling 40-line stderr tail
	stderrDone := make(chan struct{})
	tasks.Go("oar.child.stderr", func(context.Context) {
		defer close(stderrDone)
		defer func() { _ = stderrPipe.Close() }()
		br := bufio.NewReader(stderrPipe)
		for {
			line, err := readLineBounded(br, MaxChildLineBytes)
			if len(line) > 0 {
				lc.appendStderr(strings.TrimRight(line, "\r\n"))
			}
			if err != nil {
				if errors.Is(err, ErrChildLineTooLong) {
					slog.Warn("oar.child.stderr.line_too_long", "label", spec.Label, "pid", pid, "limit_bytes", MaxChildLineBytes)
					lc.appendStderr(ErrChildLineTooLong.Error())
					lc.SignalKill()
				}
				break
			}
		}
	})

	// Goroutine C: stdout reader -> onLine -> wait exit + stderr -> onExit
	tasks.Go("oar.child.stdout", func(context.Context) {
		defer lc.tasks.Shutdown(0)
		defer func() { _ = stdoutPipe.Close() }()
		br := bufio.NewReaderSize(stdoutPipe, 64*1024)
		for {
			line, err := readLineBounded(br, MaxChildLineBytes)
			if len(line) > 0 {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					trace.Log("recv", trimmed)
					if onLine != nil {
						onLine(trimmed)
					}
				}
			}
			if err != nil {
				if errors.Is(err, ErrChildLineTooLong) {
					slog.Warn("oar.child.stdout.line_too_long", "label", spec.Label, "pid", pid, "limit_bytes", MaxChildLineBytes)
					lc.appendStderr(ErrChildLineTooLong.Error())
					lc.SignalKill()
				}
				break
			}
		}
		close(stdoutEOF)
		<-lc.exitDone
		<-stderrDone
		var code *int
		lc.exitMu.Lock()
		if lc.exitState != nil {
			c, sig := exitStatusCodeAndSignal(lc.exitState)
			if sig == "" {
				code = &c
			}
		}
		lc.exitMu.Unlock()
		if onExit != nil {
			onExit(code, lc.StderrText())
		}
	})

	return lc, nil
}

func (c *LineChild) PID() uint32 {
	if c == nil || c.pid <= 0 {
		return 0
	}
	return uint32(c.pid)
}

func (c *LineChild) closeStdin() {
	c.stdinMu.Lock()
	if c.stdin != nil {
		_ = c.stdin.Close()
		c.stdin = nil
	}
	c.stdinMu.Unlock()
}

func (c *LineChild) WriteLine(line string) error {
	c.stdinMu.Lock()
	defer c.stdinMu.Unlock()
	if c.stdin == nil {
		return IoError("the runtime's stdin is closed")
	}
	c.Trace.Log("send", line)
	if _, err := io.WriteString(c.stdin, line+"\n"); err != nil {
		return IoError(fmt.Sprintf("write to runtime failed: %v", err))
	}
	return nil
}

func (c *LineChild) WriteJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return ProtocolError(err.Error())
	}
	return c.WriteLine(string(b))
}

func (c *LineChild) appendStderr(line string) {
	c.stderrMu.Lock()
	if len(c.stderrTail) == 40 {
		c.stderrTail = c.stderrTail[1:]
	}
	c.stderrTail = append(c.stderrTail, line)
	c.stderrMu.Unlock()
}

func (c *LineChild) StderrText() string {
	c.stderrMu.Lock()
	defer c.stderrMu.Unlock()
	return strings.Join(c.stderrTail, "\n")
}

// Status returns (exitCode, signalReason, exited).
func (c *LineChild) Status() (int, string, bool) {
	c.exitMu.Lock()
	defer c.exitMu.Unlock()
	if c.exitState == nil {
		return 0, "", false
	}
	code, sig := exitStatusCodeAndSignal(c.exitState)
	return code, sig, true
}

func (c *LineChild) SignalKill() {
	if c == nil {
		return
	}
	if !c.killed.Swap(true) {
		signalProcessGroupTerm(c.pid)
		c.closeStdin()
		c.killOnce.Do(func() { close(c.killCh) })
	}
}

func (c *LineChild) Kill(ctx context.Context) {
	if c == nil {
		return
	}
	c.SignalKill()
	select {
	case <-c.exitDone:
	case <-ctx.Done():
	}
	if c.tasks != nil {
		grace := killGrace
		if dl, ok := ctx.Deadline(); ok {
			if rem := time.Until(dl); rem < grace {
				grace = max(rem, 0)
			}
		}
		c.tasks.Shutdown(grace)
	}
}
