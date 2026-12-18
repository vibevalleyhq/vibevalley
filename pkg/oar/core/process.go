package core

import (
	"bufio"
	"bytes"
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
	"runtime"
	"strconv"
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

const (
	captureKillGrace = 200 * time.Millisecond

	// MaxChildLineBytes caps a single stdout/stderr line read from a LineChild
	// subprocess so an unbounded line without '\n' cannot exhaust memory.
	MaxChildLineBytes = 16 * 1024 * 1024
)

// ErrChildLineTooLong is returned when a subprocess emits a single line
// exceeding MaxChildLineBytes without a newline terminator.
var ErrChildLineTooLong = errors.New("child output line exceeded 16 MiB limit")

func readLineBounded(br *bufio.Reader, maxBytes int) (string, error) {
	var buf bytes.Buffer
	for {
		frag, err := br.ReadSlice('\n')
		if buf.Len()+len(frag) > maxBytes {
			return "", ErrChildLineTooLong
		}
		if err == nil {
			if buf.Len() == 0 {
				return string(frag), nil
			}
			buf.Write(frag)
			return buf.String(), nil
		}
		if len(frag) > 0 {
			buf.Write(frag)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return buf.String(), err
	}
}

func buildChildEnv(spec SpawnSpec) []string {
	envMap := map[string]string{}
	var envOrder []string
	setEnv := func(k, v string) {
		if _, exists := envMap[k]; !exists {
			envOrder = append(envOrder, k)
		}
		envMap[k] = v
	}
	if spec.Options != nil && spec.Options.HasBaseEnv {
		for _, kv := range spec.Options.BaseEnv {
			setEnv(kv.Key, kv.Value)
		}
	} else {
		for _, entry := range os.Environ() {
			if k, v, ok := strings.Cut(entry, "="); ok {
				setEnv(k, v)
			}
		}
	}
	if _, ok := envMap["PATH"]; !ok || (spec.Options == nil || !spec.Options.HasBaseEnv) {
		setEnv("PATH", childPathEnv())
	}
	if spec.Options != nil {
		for _, name := range spec.Options.UnsetEnv {
			delete(envMap, name)
		}
	}
	for _, name := range spec.EnvRemove {
		delete(envMap, name)
	}
	for _, kv := range spec.Env {
		setEnv(kv.Key, kv.Value)
	}
	envSlice := make([]string, 0, len(envMap))
	for _, k := range envOrder {
		if v, ok := envMap[k]; ok {
			envSlice = append(envSlice, k+"="+v)
		}
	}
	return envSlice
}

// ExtraBinaryDirs returns the standard user and Homebrew CLI tool directories
// searched beyond PATH so GUI launches (without shell rc files) locate installed
// coding-agent runtimes such as claude, codex, kimi, grok, opencode, and agy.
func ExtraBinaryDirs() []string {
	var dirs []string
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home != "" {
		for _, sub := range []string{
			".local/bin",
			".kimi-code/bin",
			".grok/bin",
			".claude/local",
			".opencode/bin",
			".gemini/antigravity-cli/bin",
			".bun/bin",
			".npm-global/bin",
			".volta/bin",
			".vite-plus/bin",
			".vite-plus/fallback-bin",
			".cargo/bin",
			".local/share/mise/shims",
		} {
			dirs = append(dirs, filepath.Join(home, sub))
		}
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	return dirs
}

func searchDirs() []string {
	var dirs []string
	seen := make(map[string]struct{})
	if pathEnv := os.Getenv("PATH"); pathEnv != "" {
		for _, p := range filepath.SplitList(pathEnv) {
			if p == "" {
				continue
			}
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				dirs = append(dirs, p)
			}
		}
	}
	for _, dir := range ExtraBinaryDirs() {
		if _, ok := seen[dir]; !ok {
			seen[dir] = struct{}{}
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func childPathEnv() string {
	return strings.Join(searchDirs(), string(os.PathListSeparator))
}

var (
	binaryOverridesMu sync.Mutex
	binaryOverrides   = map[string]string{}
)

// SetBinary overrides the executable path for command (`claude`, `codex`, ...);
// empty path reverts to PATH lookup.
func SetBinary(command string, path string) {
	binaryOverridesMu.Lock()
	defer binaryOverridesMu.Unlock()
	if path == "" {
		delete(binaryOverrides, command)
	} else {
		binaryOverrides[command] = path
	}
}

func envBinaryOverride(name string) string {
	repl := strings.NewReplacer("-", "_", ":", "_", ".", "_")
	key := "OAR_" + strings.ToUpper(repl.Replace(name)) + "_BIN"
	return os.Getenv(key)
}

// FindBinary locates an executable honoring SetBinary, OAR_<CMD>_BIN, and extended PATH.
func FindBinary(name string) (string, bool) {
	binaryOverridesMu.Lock()
	chosen := binaryOverrides[name]
	binaryOverridesMu.Unlock()
	if chosen == "" {
		chosen = envBinaryOverride(name)
	}
	if chosen != "" {
		if isExecutableFile(chosen) {
			return chosen, true
		}
		return "", false
	}
	if filepath.IsAbs(name) || strings.ContainsRune(name, filepath.Separator) {
		if isExecutableFile(name) {
			return name, true
		}
		return "", false
	}
	for _, dir := range searchDirs() {
		candidate := filepath.Join(dir, name)
		if isExecutableFile(candidate) {
			return candidate, true
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	return "", false
}

// RequireBinary returns the binary path or NotAvailableError.
func RequireBinary(name string) (string, error) {
	if p, ok := FindBinary(name); ok {
		return p, nil
	}
	return "", NotAvailableError(fmt.Sprintf("`%s` was not found on PATH", name))
}

// ResolveBinary returns opts.BinPath if set, else RequireBinary(name).
func (o *SessionOptions) ResolveBinary(name string) (string, error) {
	if o != nil && o.BinPath != "" {
		return o.BinPath, nil
	}
	return RequireBinary(name)
}

// CommandOutput holds bounded captured output of RunOutputWithTimeout.
type CommandOutput struct {
	ProcessState    *os.ProcessState
	Stdout          []byte
	Stderr          []byte
	StdoutTruncated bool
	StderrTruncated bool
	TimedOut        bool
}

func (o *CommandOutput) Code() (int, bool) {
	if o == nil || o.ProcessState == nil {
		return 0, false
	}
	return o.ProcessState.ExitCode(), true
}

func (o *CommandOutput) Success() bool {
	return o != nil && !o.TimedOut && o.ProcessState != nil && o.ProcessState.Success()
}

func (o *CommandOutput) StdoutLossy() string {
	s := string(o.Stdout)
	if o.StdoutTruncated {
		s += "\n[truncated]"
	}
	return s
}

func (o *CommandOutput) StderrLossy() string {
	s := string(o.Stderr)
	if o.StderrTruncated {
		s += "\n[truncated]"
	}
	return s
}

type boundedPipeWriter struct {
	maxBytes  int
	buf       bytes.Buffer
	truncated bool
}

func (w *boundedPipeWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if w.maxBytes < 0 {
		_, _ = w.buf.Write(p)
		return len(p), nil
	}
	rem := w.maxBytes - w.buf.Len()
	if rem > 0 {
		take := min(len(p), rem)
		_, _ = w.buf.Write(p[:take])
	}
	if len(p) > rem {
		w.truncated = true
	}
	return len(p), nil
}

// RunOutputWithTimeout runs cmd in its own process group with a hard timeout and optional byte cap per stream (maxBytes < 0 means unlimited).
func RunOutputWithTimeout(ctx context.Context, cmd *exec.Cmd, timeout time.Duration, maxBytes int) (*CommandOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cmd.Err != nil {
		return nil, cmd.Err
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	runCmd := exec.CommandContext(runCtx, cmd.Path)
	if len(cmd.Args) > 0 {
		runCmd.Args = cmd.Args
	}
	runCmd.Dir = cmd.Dir
	runCmd.Env = cmd.Env
	runCmd.Stdin = cmd.Stdin
	runCmd.ExtraFiles = cmd.ExtraFiles
	if cmd.SysProcAttr != nil {
		attr := *cmd.SysProcAttr
		runCmd.SysProcAttr = &attr
	}
	configureProcessGroup(runCmd)

	outBuf := &boundedPipeWriter{maxBytes: maxBytes}
	errBuf := &boundedPipeWriter{maxBytes: maxBytes}
	runCmd.Stdout = outBuf
	runCmd.Stderr = errBuf
	runCmd.Cancel = func() error {
		if runCmd.Process == nil {
			return nil
		}
		return cancelProcessGroup(runCmd.Process.Pid)
	}
	runCmd.WaitDelay = captureKillGrace

	if err := runCmd.Start(); err != nil {
		return nil, err
	}
	pid := 0
	if runCmd.Process != nil {
		pid = runCmd.Process.Pid
	}

	waitErr := runCmd.Wait()
	if runCtx.Err() != nil {
		ensureProcessGroupDead(pid)
		return &CommandOutput{
			ProcessState:    nil,
			Stdout:          append([]byte(nil), outBuf.buf.Bytes()...),
			Stderr:          append([]byte(nil), errBuf.buf.Bytes()...),
			StdoutTruncated: outBuf.truncated,
			StderrTruncated: errBuf.truncated,
			TimedOut:        true,
		}, nil
	}
	if runCmd.ProcessState == nil && waitErr != nil {
		return nil, waitErr
	}
	return &CommandOutput{
		ProcessState:    runCmd.ProcessState,
		Stdout:          append([]byte(nil), outBuf.buf.Bytes()...),
		Stderr:          append([]byte(nil), errBuf.buf.Bytes()...),
		StdoutTruncated: outBuf.truncated,
		StderrTruncated: errBuf.truncated,
		TimedOut:        false,
	}, nil
}

// RunCapture runs binary with args and returns stdout if exit code is 0.
func RunCapture(ctx context.Context, binary string, args []string, timeout time.Duration) (string, bool) {
	ok, text, ran := RunCaptureStreams(ctx, binary, args, timeout, false)
	if !ran || !ok {
		return "", false
	}
	return text, true
}

// RunCaptureStreams runs binary with args and returns (success, text, ran).
func RunCaptureStreams(ctx context.Context, binary string, args []string, timeout time.Duration, withStderr bool) (bool, string, bool) {
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), "PATH="+childPathEnv())
	out, err := RunOutputWithTimeout(ctx, cmd, timeout, -1)
	if err != nil || out.TimedOut {
		return false, "", false
	}
	text := out.StdoutLossy()
	if withStderr {
		text += out.StderrLossy()
	}
	return out.Success(), text, true
}

// LoginStatus is the outcome of probing a CLI's login state.
type LoginStatus uint8

const (
	LoginSignedIn LoginStatus = iota + 1
	LoginSignedOut
	LoginUnknown
)

// LoginCheck describes how to probe whether a CLI is authenticated.
type LoginCheck struct {
	Args   []string
	Status func(ok bool, output string) LoginStatus
}

// ProbeInstallationWith runs `<binary> --version` and optional LoginCheck.
func ProbeInstallationWith(ctx context.Context, name string, login *LoginCheck) Installation {
	path, ok := FindBinary(name)
	if !ok {
		return Installation{Kind: InstallNotInstalled}
	}
	out, ok := RunCapture(ctx, path, []string{"--version"}, 15*time.Second)
	if !ok {
		return Installation{
			Kind:   InstallUnusable,
			Reason: fmt.Sprintf("`%s --version` failed", path),
		}
	}
	var version *string
	for line := range strings.SplitSeq(out, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			v := trimmed
			version = &v
			break
		}
	}
	if login != nil {
		var st = LoginUnknown
		if ok, text, ran := RunCaptureStreams(ctx, path, login.Args, 15*time.Second, true); ran {
			st = login.Status(ok, text)
		}
		switch st {
		case LoginSignedIn:
		case LoginSignedOut:
			return Installation{Kind: InstallLoginRequired, Path: path}
		default:
			return Installation{
				Kind:   InstallUnusable,
				Reason: fmt.Sprintf("could not determine login status: run `%s %s` to inspect the result", name, strings.Join(login.Args, " ")),
			}
		}
	}
	return Installation{Kind: InstallAvailable, Version: version, Path: path}
}

// PrivateDir creates a mode 0700 temporary directory.
func PrivateDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", IoError(err.Error())
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// WriteSecretFile creates a new mode 0600 file inside dir with data.
func WriteSecretFile(dir, name string, data []byte) (string, error) {
	p := filepath.Join(dir, name)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", IoError(err.Error())
	}
	_, wErr := f.Write(data)
	cErr := f.Close()
	if wErr != nil {
		return "", IoError(wErr.Error())
	}
	if cErr != nil {
		return "", IoError(cErr.Error())
	}
	return p, nil
}

// openChildPipes opens stdin via StdinPipe and stdout/stderr via independent os.Pipe pairs so
// concurrent cmd.Wait() cannot close the read ends before reader goroutines finish draining them.
func openChildPipes(cmd *exec.Cmd) (stdin io.WriteCloser, stdoutR, stdoutW, stderrR, stderrW *os.File, err error) {
	stdin, err = cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, nil, nil, IoError(err.Error())
	}
	stdoutR, stdoutW, err = os.Pipe()
	if err != nil {
		return nil, nil, nil, nil, nil, IoError(err.Error())
	}
	stderrR, stderrW, err = os.Pipe()
	if err != nil {
		_, _ = stdoutR.Close(), stdoutW.Close()
		return nil, nil, nil, nil, nil, IoError(err.Error())
	}
	cmd.Stdout, cmd.Stderr = stdoutW, stderrW
	return stdin, stdoutR, stdoutW, stderrR, stderrW, nil
}

const turnProcessReadBudget = 5 * time.Second

// TurnCleanupResult reports the outcome of ending turn-spawned processes on Abort.
type TurnCleanupResult struct {
	Kind      string `json:"kind"` // "completed" or "failed"
	Signalled int    `json:"signalled,omitempty"`
	Foreign   int    `json:"foreign,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type procTableRow struct {
	pid   int
	ppid  int
	pgid  int
	uid   int
	start string
}

func readProcessTableSnapshot(ctx context.Context) (map[int]procTableRow, error) {
	if runtime.GOOS == "windows" {
		return nil, UnsupportedError("endTurnProcessesOnAbort", "Windows has no POSIX process groups to isolate turn processes")
	}
	tCtx, cancel := context.WithTimeout(ctx, turnProcessReadBudget)
	defer cancel()
	out, err := exec.CommandContext(tCtx, "ps", "-ax", "-o", "pid=,ppid=,pgid=,uid=,lstart=").Output()
	if err != nil {
		return nil, IoError(err.Error())
	}
	table := make(map[int]procTableRow, 256)
	for line := range bytes.SplitSeq(out, []byte{'\n'}) {
		s := strings.TrimSpace(string(line))
		if s == "" {
			continue
		}
		fields := strings.Fields(s)
		if len(fields) < 5 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		pgid, err3 := strconv.Atoi(fields[2])
		uid, err4 := strconv.Atoi(fields[3])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || pid <= 0 {
			continue
		}
		start := strings.Join(fields[4:], " ")
		table[pid] = procTableRow{
			pid:   pid,
			ppid:  ppid,
			pgid:  pgid,
			uid:   uid,
			start: start,
		}
	}
	return table, nil
}

// descendantRows returns every process in snapshot that belongs to rootPID's descendant tree
// (excluding rootPID itself) or shares a process group started by one of those descendants,
// excluding anything already present with the same (pid, start) in baseline.
func turnTargetRows(rootPID int, baseline, snapshot map[int]procTableRow) []procTableRow {
	if rootPID <= 0 {
		return nil
	}
	rootRow, ok := baseline[rootPID]
	if !ok {
		return nil
	}
	snapRoot, ok := snapshot[rootPID]
	if !ok || snapRoot.start != rootRow.start {
		return nil
	}

	baselinePGIDs := map[int]bool{rootRow.pgid: true}
	for _, r := range baseline {
		baselinePGIDs[r.pgid] = true
	}

	inTree := map[int]bool{rootPID: true}
	changed := true
	for changed {
		changed = false
		for pid, r := range snapshot {
			if !inTree[pid] && inTree[r.ppid] {
				inTree[pid] = true
				changed = true
			}
		}
	}

	turnPGIDs := map[int]bool{}
	var targets []procTableRow
	seen := map[int]bool{}
	for pid, r := range snapshot {
		if pid == rootPID || !inTree[pid] {
			continue
		}
		if baseRow, existed := baseline[pid]; existed && baseRow.start == r.start {
			continue
		}
		seen[pid] = true
		targets = append(targets, r)
		if r.pgid > 0 && !baselinePGIDs[r.pgid] {
			turnPGIDs[r.pgid] = true
		}
	}
	// Also include detached grandchildren whose PPID became 1/launchd if they remain in a turn-created PGID.
	for pid, r := range snapshot {
		if pid == rootPID || seen[pid] || !turnPGIDs[r.pgid] {
			continue
		}
		if baseRow, existed := baseline[pid]; existed && baseRow.start == r.start {
			continue
		}
		seen[pid] = true
		targets = append(targets, r)
	}
	return targets
}

// TurnProcessGuard implements SessionOptions.EndTurnProcessesOnAbort by comparing a pre-turn
// process-table baseline against a pre-abort snapshot and revalidating before signaling.
type TurnProcessGuard struct {
	enabled  bool
	mu       sync.Mutex
	rootPID  int
	baseline map[int]procTableRow
	targets  []procTableRow
	aborted  bool
}

// NewTurnProcessGuard constructs a TurnProcessGuard when enabled is true.
func NewTurnProcessGuard(enabled bool) *TurnProcessGuard {
	return &TurnProcessGuard{enabled: enabled}
}

// Enabled reports whether turn-process cleanup is active for this session.
func (g *TurnProcessGuard) Enabled() bool {
	return g != nil && g.enabled
}

// BeforeTurn captures the pre-turn process-table baseline for rootPID.
func (g *TurnProcessGuard) BeforeTurn(ctx context.Context, rootPID *uint32) {
	if !g.Enabled() || rootPID == nil || *rootPID == 0 {
		return
	}
	table, err := readProcessTableSnapshot(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rootPID = int(*rootPID)
	g.targets = nil
	g.aborted = false
	if err == nil {
		g.baseline = table
	} else {
		g.baseline = nil
	}
}

// BeforeAbort captures the pre-interrupt process-table snapshot and computes turn-spawned targets.
func (g *TurnProcessGuard) BeforeAbort(ctx context.Context, rootPID *uint32) {
	if !g.Enabled() {
		return
	}
	g.mu.Lock()
	rpid := g.rootPID
	if rpid <= 0 && rootPID != nil && *rootPID > 0 {
		rpid = int(*rootPID)
		g.rootPID = rpid
	}
	base := g.baseline
	g.mu.Unlock()
	if rpid <= 0 || base == nil {
		return
	}
	snap, err := readProcessTableSnapshot(ctx)
	if err != nil {
		return
	}
	targets := turnTargetRows(rpid, base, snap)
	g.mu.Lock()
	g.targets = targets
	g.aborted = true
	g.mu.Unlock()
}

// FinishAbort revalidates and terminates turn-spawned processes after an aborted turn settles
// (or immediately after interrupt for runtimes whose interrupt finishes synchronously), recording
// a cleanup marker on sc when sc is non-nil.
func (g *TurnProcessGuard) FinishAbort(ctx context.Context, sc *SessionCore) TurnCleanupResult {
	if !g.Enabled() {
		return TurnCleanupResult{Kind: "completed"}
	}
	g.mu.Lock()
	aborted := g.aborted
	rpid := g.rootPID
	base := g.baseline
	targets := append([]procTableRow(nil), g.targets...)
	g.aborted = false
	g.targets = nil
	g.baseline = nil
	g.mu.Unlock()

	if !aborted {
		return TurnCleanupResult{Kind: "completed"}
	}
	if rpid <= 0 || base == nil {
		res := TurnCleanupResult{Kind: "failed", Reason: "no pre-turn process baseline available"}
		recordTurnCleanup(sc, res)
		return res
	}

	fresh, err := readProcessTableSnapshot(ctx)
	if err != nil {
		res := TurnCleanupResult{Kind: "failed", Reason: err.Error()}
		recordTurnCleanup(sc, res)
		return res
	}
	baseRoot, okBase := base[rpid]
	freshRoot, okFresh := fresh[rpid]
	if !okBase || !okFresh || baseRoot.start != freshRoot.start {
		res := TurnCleanupResult{Kind: "failed", Reason: "host runtime process is not present in revalidating process table"}
		recordTurnCleanup(sc, res)
		return res
	}
	// Union pre-abort targets with any descendants newly visible in fresh before turn exit.
	more := turnTargetRows(rpid, base, fresh)
	seen := make(map[int]bool, len(targets)+len(more))
	var combined []procTableRow
	for _, r := range targets {
		if !seen[r.pid] {
			seen[r.pid] = true
			combined = append(combined, r)
		}
	}
	for _, r := range more {
		if !seen[r.pid] {
			seen[r.pid] = true
			combined = append(combined, r)
		}
	}
	if len(combined) == 0 {
		res := TurnCleanupResult{Kind: "completed", Signalled: 0}
		recordTurnCleanup(sc, res)
		return res
	}

	selfUID := os.Getuid()
	var survivors []procTableRow
	signalled := 0
	foreign := 0
	failed := 0
	for _, target := range combined {
		cur, alive := fresh[target.pid]
		if !alive || cur.start != target.start {
			continue
		}
		if selfUID >= 0 && cur.uid != selfUID {
			foreign++
			continue
		}
		if err := signalSingleProcessTerm(target.pid); err == nil {
			signalled++
			survivors = append(survivors, target)
		} else {
			failed++
		}
	}

	if len(survivors) > 0 {
		time.Sleep(80 * time.Millisecond)
		if after, err := readProcessTableSnapshot(ctx); err == nil {
			for _, target := range survivors {
				if cur, alive := after[target.pid]; alive && cur.start == target.start {
					_ = signalSingleProcessKill(target.pid)
				}
			}
		}
	}

	res := TurnCleanupResult{
		Kind:      "completed",
		Signalled: signalled,
		Foreign:   foreign,
	}
	if failed > 0 {
		res.Kind = "failed"
		res.Reason = "one or more turn processes could not be signalled"
	}
	recordTurnCleanup(sc, res)
	return res
}

// ClearTurn resets per-turn baseline state when a turn completes normally without abort.
func (g *TurnProcessGuard) ClearTurn() {
	if !g.Enabled() {
		return
	}
	g.mu.Lock()
	g.baseline = nil
	g.targets = nil
	g.aborted = false
	g.mu.Unlock()
}

// OnTurnEnded settles turn-process cleanup when a root turn finishes with reason.
// Only an aborted turn signals turn-spawned processes; if an abort was requested
// after the turn had already completed normally, nothing is signalled.
func (g *TurnProcessGuard) OnTurnEnded(ctx context.Context, sc *SessionCore, reason StopReason) TurnCleanupResult {
	if !g.Enabled() {
		return TurnCleanupResult{Kind: "completed"}
	}
	if reason == StopAborted {
		return g.FinishAbort(ctx, sc)
	}
	g.mu.Lock()
	wasAborted := g.aborted
	g.baseline = nil
	g.targets = nil
	g.aborted = false
	g.mu.Unlock()
	if wasAborted {
		res := TurnCleanupResult{
			Kind:   "failed",
			Reason: "turn ended with status " + string(reason) + ", not by interrupt",
		}
		recordTurnCleanup(sc, res)
		return res
	}
	return TurnCleanupResult{Kind: "completed"}
}

func recordTurnCleanup(sc *SessionCore, res TurnCleanupResult) {
	if sc == nil {
		return
	}
	rec := NewVoyageRecord(VoyageMarker, sc.SessionID(), NowMs())
	rec.FrameType = "cleanup"
	rec.Marker = mustJSON(struct {
		Name   string            `json:"name"`
		Result TurnCleanupResult `json:"result"`
	}{Name: "cleanup", Result: res})
	sc.mu.Lock()
	if !sc.state.Lifecycle.Ended {
		sc.recordLocked(rec)
	}
	sc.mu.Unlock()
}
