package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// Re-exported core tool types via Go type aliases.
type (
	Tool                       = core.Tool
	TypedTool[A any, D any]    = core.TypedTool[A, D]
	TypedToolAdapter[A, D any] = core.TypedToolAdapter[A, D]
	ToolContext                = core.ToolContext
	ToolOutput                 = core.ToolOutput
	TypedToolOutput[D any]     = core.TypedToolOutput[D]
	ToolError                  = core.ToolError
	ToolErrorKind              = core.ToolErrorKind
	ToolUpdate                 = core.ToolUpdate
	ReplayPolicy               = core.ReplayPolicy
)

// Re-exported core replay policy and error kind constants.
const (
	ReplayUnsafe = core.ReplayUnsafe
	ReplaySafe   = core.ReplaySafe

	ToolErrCancelled        = core.ToolErrCancelled
	ToolErrInvalidInput     = core.ToolErrInvalidInput
	ToolErrNotFound         = core.ToolErrNotFound
	ToolErrPermissionDenied = core.ToolErrPermissionDenied
	ToolErrExecution        = core.ToolErrExecution
	ToolErrIO               = core.ToolErrIO
	ToolErrJSON             = core.ToolErrJSON
	ToolErrHTTP             = core.ToolErrHTTP
	ToolErrDurable          = core.ToolErrDurable
	ToolErrOAR              = core.ToolErrOAR
)

// Re-exported core helper functions.
var (
	BackgroundToolContext        = core.BackgroundToolContext
	ToolContextWithCancel        = core.ToolContextWithCancel
	ToolOutputOK                 = core.ToolOutputOK
	ToolOutputError              = core.ToolOutputError
	IsToolCancelled              = core.IsToolCancelled
	NewToolCancelledError        = core.NewToolCancelledError
	NewToolInvalidInputError     = core.NewToolInvalidInputError
	NewToolNotFoundError         = core.NewToolNotFoundError
	NewToolPermissionDeniedError = core.NewToolPermissionDeniedError
	NewToolExecutionError        = core.NewToolExecutionError
	WrapToolError                = core.WrapToolError
)

// AdaptTypedTool wraps a TypedTool[A, D] as a Tool with auto-derived JSON Schema.
func AdaptTypedTool[A any, D any](t TypedTool[A, D]) Tool {
	return core.AdaptTypedTool(t)
}

// TypedSpec builds an ai.ToolSpec for a TypedTool.
func TypedSpec[A any, D any](t TypedTool[A, D]) ai.ToolSpec {
	return core.TypedSpec(t)
}

// TypedExecute decodes JSON arguments into A and runs the TypedTool.
func TypedExecute[A any, D any](ctx context.Context, t TypedTool[A, D], args json.RawMessage, tctx *ToolContext) ToolOutput {
	return core.TypedExecute(ctx, t, args, tctx)
}

// SchemaFromType generates a JSON Schema object for Go struct type T.
func SchemaFromType[T any]() json.RawMessage {
	return core.SchemaFromType[T]()
}

// TypedOK constructs a successful TypedToolOutput without details.
func TypedOK[D any](text string) TypedToolOutput[D] {
	return core.TypedOK[D](text)
}

// TypedOKWith constructs a successful TypedToolOutput carrying details.
func TypedOKWith[D any](text string, details D) TypedToolOutput[D] {
	return core.TypedOKWith(text, details)
}

// TypedErr constructs an error TypedToolOutput.
func TypedErr[D any](text string) TypedToolOutput[D] {
	return core.TypedErr[D](text)
}

// CodingTools returns read, write, edit, bash, grep, find, and ls bound to ws.
func CodingTools(ws Workspace) []Tool {
	return []Tool{
		AdaptTypedTool(NewReadFile(ws)),
		AdaptTypedTool(NewWriteFile(ws)),
		AdaptTypedTool(NewEditFile(ws)),
		AdaptTypedTool(NewBash(ws)),
		AdaptTypedTool(NewGrep(ws)),
		AdaptTypedTool(NewFind(ws)),
		AdaptTypedTool(NewLs(ws)),
	}
}

// ReadOnlyTools returns read, grep, find, and ls bound to ws.
func ReadOnlyTools(ws Workspace) []Tool {
	return []Tool{
		AdaptTypedTool(NewReadFile(ws)),
		AdaptTypedTool(NewGrep(ws)),
		AdaptTypedTool(NewFind(ws)),
		AdaptTypedTool(NewLs(ws)),
	}
}

// WebTools returns web_search, web_fetch, and deep_search sharing TTL caches.
func WebTools(resolver SearchResolver) []Tool {
	search := NewWebSearchTool(resolver)
	fetch := NewWebFetchTool()
	deep := NewDeepSearchTool(search, fetch)
	return []Tool{
		AdaptTypedTool(search),
		AdaptTypedTool(fetch),
		AdaptTypedTool(deep),
	}
}

func isCancelled(ctx context.Context, tctx *ToolContext) bool {
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	return tctx != nil && tctx.IsCancelled()
}

func mergedContext(ctx context.Context, tctx *ToolContext) (context.Context, context.CancelFunc) {
	return tctx.MergeContext(ctx)
}

func pathIOError(path string, err error) *ToolError {
	return WrapToolError(ToolErrIO, path, err)
}

const defaultBashTimeout = 120 * time.Second

// Workspace defines the working directory, environment overrides, bash timeout,
// and confinement policy shared by coding tools.
type Workspace struct {
	Cwd          string
	Env          map[string]string
	BashTimeout  time.Duration
	AllowOutside bool
}

// NewWorkspace constructs a confined Workspace rooted at cwd with a 120s bash timeout.
func NewWorkspace(cwd string) Workspace {
	return Workspace{
		Cwd:          cwd,
		Env:          nil,
		BashTimeout:  defaultBashTimeout,
		AllowOutside: false,
	}
}

// Resolve resolves path relative to w.Cwd without confinement checks.
func (w Workspace) Resolve(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(w.Cwd, path)
}

// ResolveConfined resolves path while confining file tools inside w.Cwd unless w.AllowOutside is true.
// Rejects ".." traversal, absolute paths outside w.Cwd, and symlinks resolving outside w.Cwd.
func (w Workspace) ResolveConfined(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == "." {
		if w.Cwd == "" {
			return "", NewToolInvalidInputError("workspace cwd is empty")
		}
		return filepath.Clean(w.Cwd), nil
	}
	if w.AllowOutside {
		return w.Resolve(trimmed), nil
	}

	root, rel, displayPath, err := w.openConfined(trimmed)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	if err := verifyRootConfinement(root, rel, trimmed, w.Cwd); err != nil {
		return "", err
	}
	return displayPath, nil
}

// openConfined opens an os.Root anchored at canonical w.Cwd and maps path to a
// clean relative path beneath that root. Callers MUST close the returned *os.Root.
func (w Workspace) openConfined(path string) (*os.Root, string, string, error) {
	if strings.TrimSpace(w.Cwd) == "" {
		return nil, "", "", NewToolInvalidInputError("workspace cwd is empty")
	}
	absRoot, err := filepath.Abs(w.Cwd)
	if err != nil {
		return nil, "", "", WrapToolError(ToolErrIO, fmt.Sprintf("invalid workspace root %q", w.Cwd), err)
	}
	absRoot = filepath.Clean(absRoot)
	canonRoot := canonicalizePath(absRoot)

	root, err := os.OpenRoot(canonRoot)
	if err != nil {
		return nil, "", "", WrapToolError(ToolErrIO, fmt.Sprintf("invalid workspace root %q", w.Cwd), err)
	}

	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == "." {
		return root, ".", absRoot, nil
	}

	var rel string
	if filepath.IsAbs(trimmed) {
		cleaned := filepath.Clean(trimmed)
		var ok bool
		rel, ok = relativeInside(absRoot, cleaned)
		if !ok && canonRoot != absRoot {
			rel, ok = relativeInside(canonRoot, cleaned)
		}
		if !ok {
			canonCandidate := canonicalizeExistingPrefix(cleaned)
			rel, ok = relativeInside(canonRoot, canonCandidate)
		}
		if !ok {
			_ = root.Close()
			return nil, "", "", NewToolPermissionDeniedError(fmt.Sprintf("path '%s' is outside workspace '%s'", trimmed, w.Cwd))
		}
		if rel == "." || rel == "" {
			return root, ".", absRoot, nil
		}
		return root, rel, filepath.Join(absRoot, rel), nil
	}

	cleaned := filepath.Clean(trimmed)
	if cleaned == "." {
		return root, ".", absRoot, nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) {
		_ = root.Close()
		return nil, "", "", NewToolPermissionDeniedError(fmt.Sprintf("path '%s' escapes workspace '%s'", trimmed, w.Cwd))
	}
	return root, cleaned, filepath.Join(absRoot, cleaned), nil
}

func (w Workspace) rootIOError(displayPath, rawPath string, err error) *ToolError {
	if isRootEscapeError(err) {
		return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s'", rawPath, w.Cwd))
	}
	return pathIOError(displayPath, err)
}

func isRootEscapeError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "escapes from parent")
}

func verifyRootConfinement(root *os.Root, rel, rawPath, displayRoot string) error {
	if _, err := root.Stat(rel); err != nil && !errors.Is(err, os.ErrNotExist) {
		if isRootEscapeError(err) {
			return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s'", rawPath, displayRoot))
		}
	}
	return nil
}

func relativeInside(root, target string) (string, bool) {
	if target == root {
		return ".", true
	}
	prefix := root + string(filepath.Separator)
	if !strings.HasPrefix(target, prefix) {
		return "", false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func canonicalizePath(p string) string {
	cleaned := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return filepath.Clean(resolved)
	}
	return cleaned
}

func canonicalizeExistingPrefix(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			out := filepath.Clean(resolved)
			for _, seg := range slices.Backward(tail) {
				out = filepath.Join(out, seg)
			}
			return filepath.Clean(out)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

const (
	DefaultMaxBytes = 30_000
	DefaultMaxLines = 2_000
)

// TruncatedText captures text truncation metadata for tool outputs.
type TruncatedText struct {
	Text       string
	Truncated  bool
	ShownLines int
	TotalLines int
	ShownBytes int
	TotalBytes int
}

// SplitLines splits text into lines matching Rust's str::lines() semantics.
func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	if before, ok := strings.CutSuffix(text, "\n"); ok {
		text = before
		text = strings.TrimSuffix(text, "\r")
	}
	raw := strings.Split(text, "\n")
	for i := range raw {
		raw[i] = strings.TrimSuffix(raw[i], "\r")
	}
	return raw
}

// CountLines counts lines matching Rust's str::lines().count().
func CountLines(text string) int {
	return len(SplitLines(text))
}

// FloorCharBoundary returns the largest UTF-8 rune boundary <= maxBytes.
func FloorCharBoundary(text string, maxBytes int) int {
	if maxBytes >= len(text) {
		return len(text)
	}
	if maxBytes <= 0 {
		return 0
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return cut
}

// TruncateBytes truncates text at maxBytes on a UTF-8 and line boundary when possible.
func TruncateBytes(text string, maxBytes int) TruncatedText {
	totalBytes := len(text)
	totalLines := CountLines(text)
	if totalBytes <= maxBytes {
		return TruncatedText{
			Text:       text,
			Truncated:  false,
			ShownLines: totalLines,
			TotalLines: totalLines,
			ShownBytes: totalBytes,
			TotalBytes: totalBytes,
		}
	}

	cut := FloorCharBoundary(text, maxBytes)
	if nl := strings.LastIndexByte(text[:cut], '\n'); nl > 0 {
		cut = nl
	}
	kept := text[:cut]
	shownBytes := len(kept)
	shownLines := CountLines(kept)
	var hint string
	if shownLines < totalLines && shownLines > 0 {
		hint = fmt.Sprintf(
			"\n... (showing lines 1..%d of %d, %d of %d bytes; pass offset=%d to continue)",
			shownLines, totalLines, shownBytes, totalBytes, shownLines+1,
		)
	} else {
		hint = fmt.Sprintf(
			"\n... (showing %d of %d bytes across %d lines; truncated at %d bytes)",
			shownBytes, totalBytes, totalLines, maxBytes,
		)
	}
	return TruncatedText{
		Text:       kept + hint,
		Truncated:  true,
		ShownLines: shownLines,
		TotalLines: totalLines,
		ShownBytes: shownBytes,
		TotalBytes: totalBytes,
	}
}

// TruncateLines truncates text to at most maxLines lines.
func TruncateLines(text string, maxLines int) TruncatedText {
	totalBytes := len(text)
	lines := SplitLines(text)
	totalLines := len(lines)
	if totalLines <= maxLines {
		return TruncatedText{
			Text:       text,
			Truncated:  false,
			ShownLines: totalLines,
			TotalLines: totalLines,
			ShownBytes: totalBytes,
			TotalBytes: totalBytes,
		}
	}
	if maxLines <= 0 {
		return TruncatedText{
			Text:       fmt.Sprintf("... (showing 0 of %d lines, 0 of %d bytes; pass offset=1 to continue)", totalLines, totalBytes),
			Truncated:  true,
			ShownLines: 0,
			TotalLines: totalLines,
			ShownBytes: 0,
			TotalBytes: totalBytes,
		}
	}
	kept := strings.Join(lines[:maxLines], "\n")
	shownBytes := len(kept)
	hint := fmt.Sprintf(
		"\n... (showing lines 1..%d of %d, %d of %d bytes; pass offset=%d to continue)",
		maxLines, totalLines, shownBytes, totalBytes, maxLines+1,
	)
	return TruncatedText{
		Text:       kept + hint,
		Truncated:  true,
		ShownLines: maxLines,
		TotalLines: totalLines,
		ShownBytes: shownBytes,
		TotalBytes: totalBytes,
	}
}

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
		cmd.Env = core.MergeEnv(os.Environ(), b.Workspace.Env)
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

	if exitErr, ok := errors.AsType[*exec.ExitError](waitErr); ok {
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
				take := min(maxBashCaptureBytes-len(captured), len(chunk))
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
