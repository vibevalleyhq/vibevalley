package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	kitcore "vibevalley.dev/vibevalley/kit/core"
)

const (
	maxBashCaptureBytes = 4 * 1024 * 1024
	bashKillGrace       = 150 * time.Millisecond
)

// BashArgs are the JSON parameters for the bash tool.
type BashArgs struct {
	Command     string  `json:"command" desc:"Shell command to run in the workspace directory."`
	TimeoutSecs *uint64 `json:"timeout_secs,omitempty" desc:"Optional timeout in seconds overriding the workspace default."`
}

// BashDetails carries structured metadata for a bash tool call.
type BashDetails struct {
	ExitCode  *int `json:"exitCode"`
	TimedOut  bool `json:"timedOut"`
	Truncated bool `json:"truncated"`
}

// Bash runs shell commands inside a Workspace with streaming UTF-8 output,
// timeout/cancel enforcement, and process-group reaping.
type Bash struct {
	Workspace Workspace
}

// NewBash constructs a Bash tool bound to ws.
func NewBash(ws Workspace) *Bash {
	return &Bash{Workspace: ws}
}

func (b *Bash) Name() string {
	return "bash"
}

func (b *Bash) Description() string {
	return "Run a shell command in the working directory. Output is stdout and stderr together."
}

func (b *Bash) Replay() ReplayPolicy {
	return ReplayUnsafe
}

func (b *Bash) ExecuteTyped(ctx context.Context, args BashArgs, tctx *ToolContext) (TypedToolOutput[BashDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[BashDetails]{}, NewToolCancelledError()
	}
	if strings.TrimSpace(args.Command) == "" {
		return TypedToolOutput[BashDetails]{}, NewToolInvalidInputError("invalid arguments for `bash`: command is required")
	}

	timeout := b.Workspace.BashTimeout
	if timeout <= 0 {
		timeout = defaultBashTimeout
	}
	if args.TimeoutSecs != nil {
		timeout = time.Duration(*args.TimeoutSecs) * time.Second
	}

	runCtx, cancelRun := mergedContext(ctx, tctx)
	defer cancelRun()

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		return TypedToolOutput[BashDetails]{}, WrapToolError(ToolErrIO, "create bash output pipe", err)
	}

	cmd := buildBashCommand(args.Command)
	if b.Workspace.Cwd != "" {
		cmd.Dir = b.Workspace.Cwd
	}
	if len(b.Workspace.Env) > 0 {
		cmd.Env = mergeWorkspaceEnv(os.Environ(), b.Workspace.Env)
	}
	cmd.Stdin = nil
	cmd.Stdout = pipeW
	cmd.Stderr = pipeW

	if err := cmd.Start(); err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		return TypedToolOutput[BashDetails]{}, WrapToolError(ToolErrIO, "start bash command", err)
	}
	// Close parent's write end immediately so EOF triggers when all child processes exit.
	_ = pipeW.Close()

	tg := kitcore.NewTaskGroup(context.Background())
	defer tg.Shutdown(2 * time.Second)

	readDone := make(chan string, 1)
	tg.Go("bash-stdout-reader", func(_ context.Context) {
		defer func() { _ = pipeR.Close() }()
		readDone <- readBashStream(pipeR, tctx)
	})

	waitDone := make(chan error, 1)
	tg.Go("bash-process-wait", func(_ context.Context) {
		waitDone <- cmd.Wait()
	})

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	type outcomeKind uint8
	const (
		outcomeExited outcomeKind = iota
		outcomeTimedOut
		outcomeCancelled
	)

	var kind outcomeKind
	var waitErr error

	// Prioritize cancellation if already cancelled.
	if runCtx.Err() != nil {
		reapBashProcessGroup(cmd, bashKillGrace)
		<-waitDone
		kind = outcomeCancelled
	} else {
		select {
		case <-runCtx.Done():
			reapBashProcessGroup(cmd, bashKillGrace)
			<-waitDone
			kind = outcomeCancelled
		case waitErr = <-waitDone:
			kind = outcomeExited
		case <-timer.C:
			reapBashProcessGroup(cmd, bashKillGrace)
			<-waitDone
			kind = outcomeTimedOut
		}
	}

	captured := <-readDone

	if kind == outcomeCancelled {
		return TypedToolOutput[BashDetails]{}, NewToolCancelledError()
	}

	truncated := TruncateBytes(captured, DefaultMaxBytes)

	if kind == outcomeTimedOut {
		return TypedToolOutput[BashDetails]{
			Text: fmt.Sprintf("%s\n(timed out after %v)", truncated.Text, timeout),
			Details: &BashDetails{
				ExitCode:  nil,
				TimedOut:  true,
				Truncated: truncated.Truncated,
			},
			IsError: true,
		}, nil
	}

	if waitErr == nil {
		code := 0
		return TypedOKWith(truncated.Text, BashDetails{
			ExitCode:  &code,
			TimedOut:  false,
			Truncated: truncated.Truncated,
		}), nil
	}

	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		code := exitErr.ExitCode()
		return TypedToolOutput[BashDetails]{
			Text: fmt.Sprintf("%s\n(exit status %d)", truncated.Text, code),
			Details: &BashDetails{
				ExitCode:  &code,
				TimedOut:  false,
				Truncated: truncated.Truncated,
			},
			IsError: true,
		}, nil
	}

	return TypedToolOutput[BashDetails]{}, WrapToolError(ToolErrIO, "wait bash command", waitErr)
}

func mergeWorkspaceEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok {
			if _, replaced := overrides[k]; replaced {
				continue
			}
		}
		out = append(out, kv)
	}
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

func readBashStream(r io.Reader, tctx *ToolContext) string {
	var captured []byte
	var pending []byte
	buf := make([]byte, 4096)

	hasCallback := tctx != nil && tctx.OnUpdate != nil
	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if len(captured) < maxBashCaptureBytes {
				take := maxBashCaptureBytes - len(captured)
				if take > len(chunk) {
					take = len(chunk)
				}
				captured = append(captured, chunk[:take]...)
			}
			if hasCallback {
				pending = append(pending, chunk...)
				pending = emitValidUTF8(pending, tctx)
			}
		}
		if err != nil {
			break
		}
	}

	if hasCallback && len(pending) > 0 {
		tail := strings.ToValidUTF8(string(pending), "\uFFFD")
		if tail != "" {
			tctx.EmitUpdate(tail)
		}
	}

	if utf8.Valid(captured) {
		return string(captured)
	}
	return strings.ToValidUTF8(string(captured), "\uFFFD")
}

func emitValidUTF8(pending []byte, tctx *ToolContext) []byte {
	var out strings.Builder
	i := 0
	for i < len(pending) {
		if pending[i] < utf8.RuneSelf {
			out.WriteByte(pending[i])
			i++
			continue
		}
		if !utf8.FullRune(pending[i:]) {
			break
		}
		r, size := utf8.DecodeRune(pending[i:])
		if r == utf8.RuneError && size == 1 {
			out.WriteString("\uFFFD")
			i++
			continue
		}
		out.Write(pending[i : i+size])
		i += size
	}
	if out.Len() > 0 {
		tctx.EmitUpdate(out.String())
	}
	if i == 0 {
		return pending
	}
	remaining := copy(pending, pending[i:])
	return pending[:remaining]
}
