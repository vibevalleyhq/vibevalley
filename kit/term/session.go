// Package term orchestrates live terminal sessions by composing kit/pty
// (cross-platform OS PTY, graceful shutdown, shell history & scoped hooks) with
// kit/termvt (pure synchronous VT state machine, immutable snapshots, input
// encoders, OSC 7/8/133 scanning, link detection, and status/title heuristics).
package term

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/pty"
	"vibevalley.dev/vibevalley/kit/termvt"
)

// Re-export core types from kit/termvt and kit/pty for ergonomic single-import usage.
type (
	TermSize           = termvt.TermSize
	Rgb                = termvt.Rgb
	Theme              = termvt.Theme
	CellStyle          = termvt.CellStyle
	Run                = termvt.Run
	Row                = termvt.Row
	CursorShape        = termvt.CursorShape
	Cursor             = termvt.Cursor
	Point              = termvt.Point
	SelectionRange     = termvt.SelectionRange
	Snapshot           = termvt.Snapshot
	CommandBlock       = termvt.CommandBlock
	TermEventKind      = termvt.TermEventKind
	TermEvent          = termvt.TermEvent
	Mods               = termvt.Mods
	KeyKind            = termvt.KeyKind
	Key                = termvt.Key
	KeyInput           = termvt.KeyInput
	MouseButton        = termvt.MouseButton
	MouseKind          = termvt.MouseKind
	MouseInput         = termvt.MouseInput
	SelectionMode      = termvt.SelectionMode
	LinkTargetKind     = termvt.LinkTargetKind
	LinkTarget         = termvt.LinkTarget
	LinkSpan           = termvt.LinkSpan
	LinkMatch          = termvt.LinkMatch
	LinkResolveContext = termvt.LinkResolveContext
	RunningState       = termvt.RunningState
	TerminalStatus     = termvt.TerminalStatus
	AgentTurnTracker   = termvt.AgentTurnTracker
	AgentTurnNotice    = termvt.AgentTurnNotice

	EnvVar                = pty.EnvVar
	BuiltinHookPreset     = pty.BuiltinHookPreset
	PathShimSpec          = pty.PathShimSpec
	TerminalHookTemplate  = pty.TerminalHookTemplate
	WorkspaceHookConfig   = pty.WorkspaceHookConfig
	TerminalHooksConfig   = pty.TerminalHooksConfig
	TabHookOverrides      = pty.TabHookOverrides
	HookSource            = pty.HookSource
	ActiveHookInfo        = pty.ActiveHookInfo
	ResolvedTerminalHooks = pty.ResolvedTerminalHooks
	HookBadgeItem         = pty.HookBadgeItem
	TerminalHookStatus    = pty.TerminalHookStatus
	HookToggleAction      = pty.HookToggleAction
)

// ErrorKind classifies terminal session errors.
type ErrorKind uint8

const (
	ErrSpawn ErrorKind = iota
	ErrBackend
	ErrExited
)

// Error represents a terminal session error.
type Error struct {
	Kind  ErrorKind
	Msg   string
	Cause error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrSpawn:
		return fmt.Sprintf("failed to spawn pty: %s", e.Msg)
	case ErrExited:
		return "session has exited"
	default:
		return fmt.Sprintf("terminal backend error: %s", e.Msg)
	}
}

func (e *Error) Unwrap() error { return e.Cause }

// SpawnOptions configures a new terminal session.
type SpawnOptions struct {
	Cwd string
	// Program is the executable to launch; empty string launches the user's login shell.
	Program         string
	Args            []string
	Env             []EnvVar
	Size            TermSize
	ScrollbackLines int
	Theme           Theme
	// HistoryCapacity optionally retains raw PTY output bytes in a ring buffer.
	HistoryCapacity int
}

func toPtySize(size TermSize) pty.Size {
	return pty.Size{
		Cols:         size.Cols,
		Rows:         size.Rows,
		CellWidthPx:  size.CellWidthPx,
		CellHeightPx: size.CellHeightPx,
	}
}

type subEntry struct {
	id uint64
	fn func(TermEvent)
}

type sharedState struct {
	snapshot     atomic.Pointer[Snapshot]
	dirtyPending atomic.Bool
	alive        atomic.Bool

	cwdMu sync.RWMutex
	cwd   string

	masterMu sync.Mutex
	master   *pty.MasterHandle
	shellPID int
	hasPID   bool

	subMu     sync.RWMutex
	nextSubID uint64
	subs      []subEntry
}

func newSharedState(size TermSize, master *pty.MasterHandle, pid int, hasPID bool) *sharedState {
	s := &sharedState{
		master:   master,
		shellPID: pid,
		hasPID:   hasPID,
	}
	s.alive.Store(true)
	s.snapshot.Store(&Snapshot{
		Seq:  0,
		Size: size,
		Cursor: Cursor{
			Shape: termvt.CursorBlock,
		},
	})
	return s
}

func (s *sharedState) emitToSubs(ev TermEvent) {
	s.subMu.RLock()
	subs := make([]func(TermEvent), len(s.subs))
	for i, entry := range s.subs {
		subs[i] = entry.fn
	}
	s.subMu.RUnlock()
	for _, fn := range subs {
		fn(ev)
	}
}

// Session is a handle to a running terminal session. All mutation methods are
// non-blocking and post commands to the single-owner Runner goroutine.
type Session struct {
	cmdCh      chan cmdMsg
	shutdownCh chan struct{}
	doneCh     chan struct{}
	shutOnce   sync.Once
	shared     *sharedState
}

// Spawn starts a PTY and session runner goroutine without scoped hooks.
func Spawn(opts SpawnOptions, onEvent func(TermEvent)) (*Session, error) {
	return SpawnWithHistoryAndHooks(opts, "", ResolvedTerminalHooks{}, onEvent)
}

// SpawnWithHooks starts a PTY and session runner goroutine with optional scoped hooks.
func SpawnWithHooks(opts SpawnOptions, hooks ResolvedTerminalHooks, onEvent func(TermEvent)) (*Session, error) {
	return SpawnWithHistoryAndHooks(opts, "", hooks, onEvent)
}

// SpawnWithHistory starts a session and pre-populates initial plain-text history
// above the new shell's prompt.
func SpawnWithHistory(opts SpawnOptions, history string, onEvent func(TermEvent)) (*Session, error) {
	return SpawnWithHistoryAndHooks(opts, history, ResolvedTerminalHooks{}, onEvent)
}

// SpawnWithHistoryAndHooks starts a session with both restored plain-text
// history and scoped terminal hooks.
func SpawnWithHistoryAndHooks(
	opts SpawnOptions,
	history string,
	resolvedHooks ResolvedTerminalHooks,
	onEvent func(TermEvent),
) (*Session, error) {
	ptyCh := make(chan pty.Event, 256)
	exitCh := make(chan pty.Event, 1)
	cmdCh := make(chan cmdMsg, 256)
	shutdownCh := make(chan struct{})
	doneCh := make(chan struct{})

	ptyOpts := pty.SpawnOptions{
		Cwd:             opts.Cwd,
		Program:         opts.Program,
		Args:            opts.Args,
		Env:             opts.Env,
		Size:            toPtySize(opts.Size),
		HistoryCapacity: opts.HistoryCapacity,
	}

	p, masterHandle, err := pty.Spawn(ptyOpts, resolvedHooks, func(ev pty.Event) bool {
		if ev.Kind == pty.EventChildExited {
			select {
			case exitCh <- ev:
			default:
			}
			return true
		}
		select {
		case ptyCh <- ev:
			return true
		case <-doneCh:
			return false
		}
	})
	if err != nil {
		return nil, &Error{Kind: ErrSpawn, Msg: err.Error(), Cause: err}
	}

	pid, hasPID := p.PID()
	shared := newSharedState(opts.Size, masterHandle, pid, hasPID)
	readyCh := make(chan error, 1)

	runner := NewRunner(opts, p, shared, onEvent)
	tasks := core.NewTaskGroup(context.Background())
	tasks.Go("term-session", func(context.Context) {
		defer close(doneCh)
		runner.RunWithHistory(history, ptyCh, exitCh, cmdCh, shutdownCh, readyCh)
	})

	if err := <-readyCh; err != nil {
		return nil, err
	}

	return &Session{
		cmdCh:      cmdCh,
		shutdownCh: shutdownCh,
		doneCh:     doneCh,
		shared:     shared,
	}, nil
}

func (s *Session) post(m cmdMsg) {
	select {
	case s.cmdCh <- m:
	case <-s.doneCh:
	}
}

// Subscribe registers an additional event listener for updates, exit, cwd, title, and OSC 133 events.
func (s *Session) Subscribe(fn func(TermEvent)) (unsubscribe func()) {
	if fn == nil {
		return func() {}
	}
	s.shared.subMu.Lock()
	s.shared.nextSubID++
	id := s.shared.nextSubID
	s.shared.subs = append(s.shared.subs, subEntry{id: id, fn: fn})
	s.shared.subMu.Unlock()

	return func() {
		s.shared.subMu.Lock()
		for i, entry := range s.shared.subs {
			if entry.id == id {
				s.shared.subs = append(s.shared.subs[:i], s.shared.subs[i+1:]...)
				break
			}
		}
		s.shared.subMu.Unlock()
	}
}

// Snapshot returns the latest immutable viewport snapshot (lock-free, safe every frame).
func (s *Session) Snapshot() *Snapshot {
	s.shared.dirtyPending.Store(false)
	return s.shared.snapshot.Load()
}

// SendKey encodes and sends a keyboard event to the PTY.
func (s *Session) SendKey(key KeyInput) {
	s.post(cmdMsg{kind: cmdKey, key: key})
}

// SendText sends committed IME text or plain typed text to the PTY.
func (s *Session) SendText(text string) {
	s.post(cmdMsg{kind: cmdText, text: text})
}

// Write sends raw UTF-8/byte input to the PTY.
func (s *Session) Write(data []byte) {
	if len(data) == 0 {
		return
	}
	s.post(cmdMsg{kind: cmdText, text: string(data)})
}

// Paste pastes text using bracketed paste when the running program enabled DEC 2004.
func (s *Session) Paste(text string) {
	s.post(cmdMsg{kind: cmdPaste, text: text})
}

// SendMouse forwards a mouse event when the running program enabled mouse reporting.
func (s *Session) SendMouse(mouse MouseInput) {
	s.post(cmdMsg{kind: cmdMouse, mouse: mouse})
}

// Resize updates the VT grid (with reflow) and notifies the OS PTY.
func (s *Session) Resize(size TermSize) {
	s.post(cmdMsg{kind: cmdResize, size: size})
}

// ScrollLines scrolls the viewport by delta lines (+ = older output).
// On the alternate screen with alternate scroll on, sends Up/Down arrow keys.
func (s *Session) ScrollLines(delta int) {
	s.post(cmdMsg{kind: cmdScrollLines, delta: delta})
}

// ScrollToBottom snaps the viewport back to live output.
func (s *Session) ScrollToBottom() {
	s.post(cmdMsg{kind: cmdScrollToBottom})
}

// SelectionStart begins a cell, word, or line selection at viewport point at.
func (s *Session) SelectionStart(at Point, mode SelectionMode) {
	s.post(cmdMsg{kind: cmdSelectionStart, point: at, selMode: mode})
}

// SelectionExtend extends the active selection to viewport point at.
func (s *Session) SelectionExtend(at Point) {
	s.post(cmdMsg{kind: cmdSelectionExtend, point: at})
}

// SelectionClear clears any active selection.
func (s *Session) SelectionClear() {
	s.post(cmdMsg{kind: cmdSelectionClear})
}

// SelectionText performs a blocking round-trip to read the selected text.
func (s *Session) SelectionText() (string, bool) {
	reply := make(chan optString, 1)
	select {
	case s.cmdCh <- cmdMsg{kind: cmdSelectionText, optReply: reply}:
	case <-s.doneCh:
		return "", false
	}
	select {
	case res := <-reply:
		return res.val, res.ok
	case <-s.doneCh:
		return "", false
	}
}

// SetTheme updates the terminal color theme and forces a full recolor snapshot.
func (s *Session) SetTheme(theme Theme) {
	s.post(cmdMsg{kind: cmdSetTheme, theme: theme})
}

// SetOptionAsAlt configures whether Alt/Option acts as Meta (ESC prefix).
func (s *Session) SetOptionAsAlt(enabled bool) {
	s.post(cmdMsg{kind: cmdOptionAsAlt, flag: enabled})
}

// Cwd returns the OSC 7 reported working directory, falling back to LocalCwd.
func (s *Session) Cwd() (string, bool) {
	s.shared.cwdMu.RLock()
	cwd := s.shared.cwd
	s.shared.cwdMu.RUnlock()
	if cwd != "" {
		return cwd, true
	}
	return s.LocalCwd()
}

// LocalCwd queries the OS working directory of the foreground process or shell PID.
func (s *Session) LocalCwd() (string, bool) {
	s.shared.masterMu.Lock()
	master := s.shared.master
	s.shared.masterMu.Unlock()
	if master != nil {
		if fg, ok := master.ForegroundPGID(); ok {
			if dir, ok := pty.ProcessCwd(fg); ok {
				return dir, true
			}
		}
	}
	if s.IsAlive() && s.shared.hasPID {
		if dir, ok := pty.ProcessCwd(s.shared.shellPID); ok {
			return dir, true
		}
	}
	return "", false
}

// ScrollbackText returns plain text of the last maxLines lines of scrollback + screen.
func (s *Session) ScrollbackText(maxLines int) string {
	reply := make(chan string, 1)
	select {
	case s.cmdCh <- cmdMsg{kind: cmdScrollbackText, maxLines: maxLines, strReply: reply}:
	case <-s.doneCh:
		return ""
	}
	select {
	case txt := <-reply:
		return txt
	case <-s.doneCh:
		return ""
	}
}

// CommandOutput returns the captured plain-text output of a finished OSC 133 command block.
func (s *Session) CommandOutput(blockID uint64) (string, bool) {
	reply := make(chan optString, 1)
	select {
	case s.cmdCh <- cmdMsg{kind: cmdCommandOutput, blockID: blockID, optReply: reply}:
	case <-s.doneCh:
		return "", false
	}
	select {
	case res := <-reply:
		return res.val, res.ok
	case <-s.doneCh:
		return "", false
	}
}

// HasForegroundProcess reports whether a process other than the shell owns the PTY foreground group.
func (s *Session) HasForegroundProcess() bool {
	if !s.IsAlive() || !s.shared.hasPID {
		return false
	}
	s.shared.masterMu.Lock()
	master := s.shared.master
	s.shared.masterMu.Unlock()
	if master == nil {
		return false
	}
	fg, ok := master.ForegroundPGID()
	return ok && fg != s.shared.shellPID
}

// IsAlive reports whether the terminal session has not yet finished exiting.
func (s *Session) IsAlive() bool {
	return s.shared.alive.Load()
}

// Kill triggers the two-stage graceful shutdown (SIGINT -> SIGHUP -> SIGKILL)
// while keeping the session event loop running until exit is observed.
func (s *Session) Kill() {
	s.post(cmdMsg{kind: cmdKill})
}

// BeginShutdown initiates session teardown without waiting for completion.
func (s *Session) BeginShutdown() {
	s.shutOnce.Do(func() {
		close(s.shutdownCh)
	})
}

// WaitShutdown blocks up to timeout waiting for session teardown to complete.
func (s *Session) WaitShutdown(timeout time.Duration) bool {
	select {
	case <-s.doneCh:
		return true
	case <-time.After(timeout):
		return false
	}
}

// ShutdownAndWait initiates teardown and waits up to timeout for the child to be reaped.
func (s *Session) ShutdownAndWait(timeout time.Duration) {
	s.BeginShutdown()
	_ = s.WaitShutdown(timeout)
}

// Close initiates graceful shutdown and waits up to 3 seconds for teardown.
func (s *Session) Close() error {
	s.ShutdownAndWait(3 * time.Second)
	return nil
}

// LinkAt hit-tests the latest snapshot for clickable OSC 8, URL, or file links.
func LinkAt(snapshot *Snapshot, at Point, ctx LinkResolveContext) *LinkMatch {
	return termvt.LinkAt(snapshot, at, ctx)
}
