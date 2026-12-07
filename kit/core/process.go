package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const defaultMaxOutputBytes = 16 * 1024 * 1024

// ProcessOutput holds bounded subprocess execution output.
type ProcessOutput struct {
	ExitCode        int
	Stdout          []byte
	Stderr          []byte
	StdoutTruncated bool
	StderrTruncated bool
}

// Success reports whether the subprocess exited with code 0.
func (o ProcessOutput) Success() bool { return o.ExitCode == 0 }

// StdoutString returns stdout as a string.
func (o ProcessOutput) StdoutString() string { return string(o.Stdout) }

// StderrString returns stderr as a string.
func (o ProcessOutput) StderrString() string { return string(o.Stderr) }

// ProcessErrorKind classifies subprocess failures.
type ProcessErrorKind int

const (
	ProcessErrSpawn ProcessErrorKind = iota
	ProcessErrIO
	ProcessErrTimeout
	ProcessErrCancelled
	ProcessErrFailed
)

// ProcessError is a typed error returned by CommandBuilder.
type ProcessError struct {
	Kind     ProcessErrorKind
	Program  string
	ExitCode int
	Stdout   string
	Stderr   string
	Duration time.Duration
	Cause    error
}

func (e *ProcessError) Error() string {
	switch e.Kind {
	case ProcessErrSpawn:
		return fmt.Sprintf("failed to spawn %q: %v", e.Program, e.Cause)
	case ProcessErrIO:
		return fmt.Sprintf("subprocess %q I/O failed: %v", e.Program, e.Cause)
	case ProcessErrTimeout:
		return fmt.Sprintf("subprocess %q timed out after %dms", e.Program, e.Duration.Milliseconds())
	case ProcessErrCancelled:
		return fmt.Sprintf("subprocess %q cancelled", e.Program)
	case ProcessErrFailed:
		trimmed := strings.TrimSpace(e.Stderr)
		if trimmed != "" {
			return fmt.Sprintf("subprocess %q failed (exit %d): %s", e.Program, e.ExitCode, trimmed)
		}
		return fmt.Sprintf("subprocess %q failed (exit %d)", e.Program, e.ExitCode)
	default:
		return fmt.Sprintf("subprocess %q error", e.Program)
	}
}

func (e *ProcessError) Unwrap() error { return e.Cause }

func (e *ProcessError) ErrorClass() ErrorClass {
	switch e.Kind {
	case ProcessErrTimeout, ProcessErrCancelled:
		return ErrorUnavailable
	case ProcessErrSpawn:
		if errors.Is(e.Cause, exec.ErrNotFound) || errors.Is(e.Cause, os.ErrNotExist) {
			return ErrorNotFound
		}
		return ErrorInternal
	default:
		return ErrorInternal
	}
}

func (e *ProcessError) ShouldReport() bool   { return e.ErrorClass().IsServerFault() }
func (e *ProcessError) RetryAfterMS() uint64 { return 0 }
func (e *ProcessError) ClientMessage() string {
	return e.Error()
}

func (e *ProcessError) IsTimeout() bool   { return e != nil && e.Kind == ProcessErrTimeout }
func (e *ProcessError) IsCancelled() bool { return e != nil && e.Kind == ProcessErrCancelled }
func (e *ProcessError) IsFailed() bool    { return e != nil && e.Kind == ProcessErrFailed }
func (e *ProcessError) IsNotFound() bool {
	return e != nil && e.Kind == ProcessErrSpawn && (errors.Is(e.Cause, exec.ErrNotFound) || errors.Is(e.Cause, os.ErrNotExist))
}

// CommandBuilder is a fluent subprocess runner with bounded output capture,
// timeouts, cancellation, and optional process-group teardown.
type CommandBuilder struct {
	program        string
	args           []string
	dir            string
	envSet         []string
	envRemove      map[string]struct{}
	stdinBytes     []byte
	hasStdin       bool
	timeout        time.Duration
	maxOutputBytes int
	processGroup   bool
}

// Command starts building a subprocess command.
func Command(program string, args ...string) *CommandBuilder {
	copied := make([]string, len(args))
	copy(copied, args)
	return &CommandBuilder{
		program:        program,
		args:           copied,
		maxOutputBytes: defaultMaxOutputBytes,
	}
}

func (b *CommandBuilder) Arg(arg string) *CommandBuilder {
	b.args = append(b.args, arg)
	return b
}

func (b *CommandBuilder) Args(args ...string) *CommandBuilder {
	b.args = append(b.args, args...)
	return b
}

func (b *CommandBuilder) Dir(dir string) *CommandBuilder {
	b.dir = dir
	return b
}

func (b *CommandBuilder) Env(key, value string) *CommandBuilder {
	b.envSet = append(b.envSet, key+"="+value)
	return b
}

func (b *CommandBuilder) EnvRemove(key string) *CommandBuilder {
	if b.envRemove == nil {
		b.envRemove = make(map[string]struct{})
	}
	b.envRemove[key] = struct{}{}
	return b
}

func (b *CommandBuilder) StdinBytes(data []byte) *CommandBuilder {
	b.stdinBytes = data
	b.hasStdin = true
	return b
}

func (b *CommandBuilder) StdinNull() *CommandBuilder {
	b.stdinBytes = nil
	b.hasStdin = false
	return b
}

func (b *CommandBuilder) Timeout(d time.Duration) *CommandBuilder {
	b.timeout = d
	return b
}

func (b *CommandBuilder) MaxOutputBytes(n int) *CommandBuilder {
	if n < 0 {
		n = 0
	}
	b.maxOutputBytes = n
	return b
}

func (b *CommandBuilder) ProcessGroup(enabled bool) *CommandBuilder {
	b.processGroup = enabled
	return b
}

type boundedBuffer struct {
	limit     int
	buf       bytes.Buffer
	truncated bool
}

func (w *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	rem := w.limit - w.buf.Len()
	if rem > 0 {
		n := len(p)
		if n > rem {
			n = rem
		}
		_, _ = w.buf.Write(p[:n])
	}
	if len(p) > rem {
		w.truncated = true
	}
	return len(p), nil
}

func (b *CommandBuilder) buildEnv() []string {
	if len(b.envSet) == 0 && len(b.envRemove) == 0 {
		return nil
	}
	base := os.Environ()
	out := make([]string, 0, len(base)+len(b.envSet))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, rm := b.envRemove[k]; rm {
				continue
			}
		}
		out = append(out, entry)
	}
	out = append(out, b.envSet...)
	return out
}

// Output runs the subprocess and returns bounded stdout/stderr plus exit status.
func (b *CommandBuilder) Output(ctx context.Context) (ProcessOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ProcessOutput{}, &ProcessError{Kind: ProcessErrCancelled, Program: b.program, Cause: err}
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if b.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, b.timeout)
		defer cancel()
	}

	cmd := exec.Command(b.program, b.args...)
	if b.dir != "" {
		cmd.Dir = b.dir
	}
	if env := b.buildEnv(); env != nil {
		cmd.Env = env
	}
	if b.hasStdin {
		cmd.Stdin = bytes.NewReader(b.stdinBytes)
	}
	if b.processGroup {
		configureProcessGroup(cmd)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return ProcessOutput{}, &ProcessError{Kind: ProcessErrIO, Program: b.program, Cause: err}
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return ProcessOutput{}, &ProcessError{Kind: ProcessErrIO, Program: b.program, Cause: err}
	}

	if err := cmd.Start(); err != nil {
		return ProcessOutput{}, &ProcessError{Kind: ProcessErrSpawn, Program: b.program, Cause: err}
	}

	outBuf := &boundedBuffer{limit: b.maxOutputBytes}
	errBuf := &boundedBuffer{limit: b.maxOutputBytes}

	var readWG sync.WaitGroup
	readWG.Add(2)
	go func() { //ward:allow bare-go
		defer readWG.Done()
		_, _ = io.Copy(outBuf, stdoutPipe)
	}()
	go func() { //ward:allow bare-go
		defer readWG.Done()
		_, _ = io.Copy(errBuf, stderrPipe)
	}()

	waitCh := make(chan error, 1)
	go func() { //ward:allow bare-go
		readWG.Wait()
		waitCh <- cmd.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-runCtx.Done():
		killProcessTree(cmd, b.processGroup)
		<-waitCh
		if b.timeout > 0 && errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return ProcessOutput{}, &ProcessError{
				Kind:     ProcessErrTimeout,
				Program:  b.program,
				Duration: b.timeout,
				Cause:    runCtx.Err(),
			}
		}
		return ProcessOutput{}, &ProcessError{
			Kind:    ProcessErrCancelled,
			Program: b.program,
			Cause:   runCtx.Err(),
		}
	}

	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			return ProcessOutput{}, &ProcessError{Kind: ProcessErrIO, Program: b.program, Cause: waitErr}
		}
	}

	return ProcessOutput{
		ExitCode:        exitCode,
		Stdout:          append([]byte(nil), outBuf.buf.Bytes()...),
		Stderr:          append([]byte(nil), errBuf.buf.Bytes()...),
		StdoutTruncated: outBuf.truncated,
		StderrTruncated: errBuf.truncated,
	}, nil
}

// Run executes the command and returns ProcessErrFailed if exit code != 0.
func (b *CommandBuilder) Run(ctx context.Context) (ProcessOutput, error) {
	out, err := b.Output(ctx)
	if err != nil {
		return ProcessOutput{}, err
	}
	if !out.Success() {
		return out, &ProcessError{
			Kind:     ProcessErrFailed,
			Program:  b.program,
			ExitCode: out.ExitCode,
			Stdout:   out.StdoutString(),
			Stderr:   out.StderrString(),
		}
	}
	return out, nil
}

// Stdout runs the command, checks exit code 0, and returns stdout as a string.
func (b *CommandBuilder) Stdout(ctx context.Context) (string, error) {
	out, err := b.Run(ctx)
	if err != nil {
		return "", err
	}
	return out.StdoutString(), nil
}
