package island

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// IslandHelperBinaryName is the native macOS Swift Dynamic Island companion binary name.
const IslandHelperBinaryName = "VibeValleyIsland"

// DiscoverIslandHelperBinary resolves the native macOS apps/island binary matching
// apps/mac/src/platform/island.rs 1:1 (respecting VIBEVALLEY_NO_ISLAND and VIBEVALLEY_ISLAND).
// Returns "" on non-darwin platforms or when the companion binary is not present.
func DiscoverIslandHelperBinary() string {
	if env.VarFlag("VIBEVALLEY_NO_ISLAND") {
		return ""
	}
	if runtime.GOOS != "darwin" {
		return ""
	}
	var candidates []string
	if envBin := strings.TrimSpace(os.Getenv("VIBEVALLEY_ISLAND")); envBin != "" {
		candidates = append(candidates, envBin)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), IslandHelperBinaryName))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "apps", "island", ".build", "release", IslandHelperBinaryName),
			filepath.Join(wd, "apps", "island", ".build", "debug", IslandHelperBinaryName),
		)
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

type islandGlanceEnvelope struct {
	Glance hostproto.HostIslandGlance `json:"glance"`
}

type islandOpenEnvelope struct {
	Open string `json:"open"`
}

// EncodeIslandGlanceLine encodes a single JSON-line payload {"glance": ...} for apps/island stdin.
func EncodeIslandGlanceLine(g hostproto.HostIslandGlance) ([]byte, error) {
	return json.Marshal(islandGlanceEnvelope{Glance: g})
}

// ParseIslandOpenLine decodes and validates one {"open": "<issue>"} line from apps/island stdout,
// matching apps/mac/src/platform/island.rs opened_issue() character-for-character.
func ParseIslandOpenLine(line string) (string, bool) {
	var env islandOpenEnvelope
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &env); err != nil {
		return "", false
	}
	open := env.Open
	if len(open) == 0 || len(open) > 256 || strings.Contains(open, "..") {
		return "", false
	}
	for i := 0; i < len(open); i++ {
		c := open[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == ':' || c == '.'
		if !ok {
			return "", false
		}
	}
	return open, true
}

const islandHelperCloseGrace = 300 * time.Millisecond

// IslandHelperProcess drives a native macOS VibeValleyIsland helper process (or injected test pipes)
// over its JSON-lines stdin/stdout protocol using coalesced latest-frame delivery, stderr logging,
// cmd.Wait() reaping, and a 300ms clean-EOF teardown grace window before SIGKILL.
type IslandHelperProcess struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	latest     string
	lastSent   string
	lastGlance hostproto.HostIslandGlance
	hasFrame   bool
	notify     chan struct{}
	exited     chan struct{}
	onExit     func(error)
	tasks      *kitcore.TaskGroup
	cancel     context.CancelFunc
	closed     bool
	closeOnce  sync.Once
}

// StartIslandHelperProcess spawns the companion binary at binaryPath and wires stdout clicks to onOpen.
func StartIslandHelperProcess(ctx context.Context, binaryPath string, onOpen func(issueID string)) (*IslandHelperProcess, error) {
	return StartIslandHelperProcessWithExit(ctx, binaryPath, onOpen, nil)
}

// StartIslandHelperProcessWithExit spawns the companion binary at binaryPath, captures stderr,
// reaps the child via cmd.Wait(), and invokes onExit if the child exits unexpectedly.
func StartIslandHelperProcessWithExit(ctx context.Context, binaryPath string, onOpen func(issueID string), onExit func(error)) (*IslandHelperProcess, error) {
	if strings.TrimSpace(binaryPath) == "" {
		return nil, errors.New("island helper: empty binary path")
	}
	cmd := exec.Command(binaryPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		return nil, err
	}
	proc := NewIslandHelperFromPipes(ctx, stdin, stdout, onOpen)
	proc.mu.Lock()
	proc.cmd = cmd
	proc.onExit = onExit
	proc.mu.Unlock()

	proc.tasks.Go("island-stderr-reader", func(c context.Context) {
		proc.readStderrLoop(c, stderr)
	})
	proc.tasks.Go("island-process-wait", func(_ context.Context) {
		waitErr := cmd.Wait()
		close(proc.exited)
		proc.mu.Lock()
		wasClosed := proc.closed
		exitCb := proc.onExit
		proc.mu.Unlock()
		if !wasClosed {
			slog.Warn("island.helper.exited", "pid", cmd.Process.Pid, "err", waitErr)
			if exitCb != nil {
				exitCb(waitErr)
			}
		}
	})
	return proc, nil
}

// NewIslandHelperFromPipes constructs an IslandHelperProcess over arbitrary stdin/stdout pipes
// (used both by StartIslandHelperProcess and deterministic unit tests).
func NewIslandHelperFromPipes(ctx context.Context, stdin io.WriteCloser, stdout io.ReadCloser, onOpen func(issueID string)) *IslandHelperProcess {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	tg := kitcore.NewTaskGroup(runCtx)

	p := &IslandHelperProcess{
		stdin:  stdin,
		notify: make(chan struct{}, 1),
		exited: make(chan struct{}),
		tasks:  tg,
		cancel: cancel,
	}

	tg.Go("island-stdin-writer", func(c context.Context) {
		p.writeLoop(c)
	})
	tg.Go("island-stdout-reader", func(c context.Context) {
		p.readLoop(c, stdout, onOpen)
	})
	return p
}

// PID returns the OS process ID of the spawned helper, or 0 for pipe-only test helpers.
func (p *IslandHelperProcess) PID() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// Exited returns a channel closed once cmd.Wait() has reaped the spawned child process.
func (p *IslandHelperProcess) Exited() <-chan struct{} {
	if p == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return p.exited
}

func (p *IslandHelperProcess) readStderrLoop(ctx context.Context, stderr io.ReadCloser) {
	if stderr == nil {
		return
	}
	defer func() { _ = stderr.Close() }()
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 0, 4096), 64*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			slog.Warn("island.helper.stderr", "line", line)
		}
	}
}

// Show encodes glance and queues it for coalesced delivery (skipping identical frames before json.Marshal).
func (p *IslandHelperProcess) Show(g hostproto.HostIslandGlance) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.closed || (p.hasFrame && glancesEqual(p.lastGlance, g)) {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	raw, err := EncodeIslandGlanceLine(g)
	if err != nil {
		return
	}
	frame := string(raw)

	p.mu.Lock()
	if p.closed || (p.hasFrame && p.latest == frame) {
		p.mu.Unlock()
		return
	}
	p.latest = frame
	p.lastGlance = g
	if len(g.Rows) > 0 {
		rows := make([]hostproto.HostIslandGlanceRow, len(g.Rows))
		copy(rows, g.Rows)
		p.lastGlance.Rows = rows
	}
	p.hasFrame = true
	p.mu.Unlock()

	select {
	case p.notify <- struct{}{}:
	default:
	}
}

func (p *IslandHelperProcess) writeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.notify:
			for {
				p.mu.Lock()
				if p.closed || !p.hasFrame || p.latest == p.lastSent {
					p.mu.Unlock()
					break
				}
				frame := p.latest
				p.lastSent = frame
				stdin := p.stdin
				p.mu.Unlock()

				if stdin == nil {
					return
				}
				if _, err := io.WriteString(stdin, frame+"\n"); err != nil {
					return
				}
			}
		}
	}
}

func (p *IslandHelperProcess) readLoop(ctx context.Context, stdout io.ReadCloser, onOpen func(issueID string)) {
	if stdout == nil {
		return
	}
	defer func() { _ = stdout.Close() }()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 4096), 64*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}
		if issueID, ok := ParseIslandOpenLine(scanner.Text()); ok && onOpen != nil {
			onOpen(issueID)
		}
	}
}

// Close closes stdin (giving apps/island a 300ms EOF grace window before SIGKILL),
// waits for cmd.Wait() reaping, and drains background reader/writer tasks.
func (p *IslandHelperProcess) Close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		stdin := p.stdin
		p.stdin = nil
		cmd := p.cmd
		p.mu.Unlock()

		if stdin != nil {
			_ = stdin.Close()
		}
		if cmd != nil && cmd.Process != nil {
			timer := time.NewTimer(islandHelperCloseGrace)
			select {
			case <-p.exited:
				timer.Stop()
			case <-timer.C:
				_ = cmd.Process.Kill()
				<-p.exited
			}
		}
		p.cancel()
		_ = p.tasks.Shutdown(2 * time.Second)
	})
}
