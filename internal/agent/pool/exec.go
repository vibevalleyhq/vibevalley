package pool

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultExecTimeout is the default wall-clock timeout for machine.exec bash commands.
	DefaultExecTimeout = 60 * time.Second
	// MaxExecTimeout is the hard upper bound for machine.exec bash commands.
	MaxExecTimeout = 300 * time.Second
	// MaxExecOutputBytes caps stdout and stderr individually to avoid OOM on noisy commands.
	MaxExecOutputBytes = 256 * 1024
)

// ExecRequest configures a direct bash command execution on a local or remote Machine.
type ExecRequest struct {
	Command string
	Cwd     string
	Timeout time.Duration
}

// ExecResult carries the bounded output and exit metadata of a bash execution.
type ExecResult struct {
	Cwd        string
	Stdout     string
	Stderr     string
	ExitCode   int
	DurationMs int64
	TimedOut   bool
	Truncated  bool
}

// ClampExecTimeout enforces [1s, MaxExecTimeout] with DefaultExecTimeout when <= 0.
func ClampExecTimeout(d time.Duration) time.Duration {
	if d <= 0 {
		return DefaultExecTimeout
	}
	if d < time.Second {
		return time.Second
	}
	if d > MaxExecTimeout {
		return MaxExecTimeout
	}
	return d
}

type boundedBuffer struct {
	mu        sync.Mutex
	limit     int
	buf       bytes.Buffer
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
			b.truncated = true
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *boundedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// RunLocalBash executes req.Command in a timeout-bounded bash subprocess on the local host.
func RunLocalBash(ctx context.Context, req ExecRequest) (ExecResult, error) {
	cmdText := strings.TrimSpace(req.Command)
	if cmdText == "" {
		return ExecResult{}, errors.New("command is required")
	}
	timeout := ClampExecTimeout(req.Timeout)
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cwd = home
		} else {
			cwd = os.TempDir()
		}
	} else if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		return ExecResult{}, fmt.Errorf("working directory %q does not exist", cwd)
	}

	shellBin, shellArgs := resolveShellCommand(cmdText)
	cmd := exec.CommandContext(execCtx, shellBin, shellArgs...)
	cmd.Dir = cwd
	cmd.WaitDelay = 2 * time.Second

	stdoutBuf := &boundedBuffer{limit: MaxExecOutputBytes}
	stderrBuf := &boundedBuffer{limit: MaxExecOutputBytes}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start).Milliseconds()

	res := ExecResult{
		Cwd:        cwd,
		Stdout:     stdoutBuf.String(),
		Stderr:     stderrBuf.String(),
		DurationMs: elapsed,
		Truncated:  stdoutBuf.Truncated() || stderrBuf.Truncated(),
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		res.TimedOut = true
		res.ExitCode = 124
		return res, nil
	}
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			res.ExitCode = exitErr.ExitCode()
			return res, nil
		}
		return res, fmt.Errorf("exec bash: %w", err)
	}
	return res, nil
}

func resolveShellCommand(cmdText string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd", []string{"/C", cmdText}
	}
	if bash, err := exec.LookPath("bash"); err == nil && bash != "" {
		return bash, []string{"-lc", cmdText}
	}
	return "/bin/sh", []string{"-c", cmdText}
}
