// Package pty provides cross-platform OS pseudo-terminal (PTY) process
// management, command building, isolated shell history shims, scoped shell
// hooks, ring history buffering, and two-stage graceful shutdown.
//
// Zero VT state machine or internal/* dependencies. Compiles with CGO_ENABLED=0
// on darwin, linux, and windows.
package pty

import (
	"fmt"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/kit/pty/hooks"
)

const (
	readChunkSize  = 64 * 1024
	maxOutstanding = 512 * 1024
)

// Re-export hook types so callers can import either kit/pty or kit/pty/hooks.
type (
	EnvVar                = hooks.EnvVar
	BuiltinHookPreset     = hooks.BuiltinHookPreset
	PathShimSpec          = hooks.PathShimSpec
	TerminalHookTemplate  = hooks.TerminalHookTemplate
	WorkspaceHookConfig   = hooks.WorkspaceHookConfig
	TerminalHooksConfig   = hooks.TerminalHooksConfig
	TabHookOverrides      = hooks.TabHookOverrides
	HookSource            = hooks.HookSource
	ActiveHookInfo        = hooks.ActiveHookInfo
	ResolvedTerminalHooks = hooks.ResolvedTerminalHooks
	HookBadgeItem         = hooks.HookBadgeItem
	TerminalHookStatus    = hooks.TerminalHookStatus
	HookToggleAction      = hooks.HookToggleAction
	HookRuntime           = hooks.HookRuntime
	ShellKind             = hooks.ShellKind
)

const (
	PresetIdegraph           = hooks.PresetIdegraph
	HookSourceWorkspace      = hooks.HookSourceWorkspace
	HookSourceTab            = hooks.HookSourceTab
	HookActionRespawnNow     = hooks.HookActionRespawnNow
	HookActionPendingRestart = hooks.HookActionPendingRestart
	ShellUnknown             = hooks.ShellUnknown
	ShellZsh                 = hooks.ShellZsh
	ShellBash                = hooks.ShellBash
	ShellFish                = hooks.ShellFish
	ShellPwsh                = hooks.ShellPwsh
)

// Error represents a PTY spawn or operation failure.
type Error struct {
	Msg   string
	Cause error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("failed to spawn pty: %s: %v", e.Msg, e.Cause)
	}
	return fmt.Sprintf("failed to spawn pty: %s", e.Msg)
}

func (e *Error) Unwrap() error { return e.Cause }

func spawnErr(err error) error {
	if err == nil {
		return nil
	}
	if pe, ok := err.(*Error); ok {
		return pe
	}
	return &Error{Msg: err.Error(), Cause: err}
}

// Size describes the terminal grid dimensions and optional pixel cell metrics.
type Size struct {
	Cols         uint16
	Rows         uint16
	CellWidthPx  uint16
	CellHeightPx uint16
}

// SpawnOptions configures a PTY child process launch.
type SpawnOptions struct {
	Cwd string
	// Program is the executable to run; empty string runs the user's login shell.
	Program string
	Args    []string
	Env     []EnvVar
	Size    Size
	// HistoryCapacity optionally enables an internal ring buffer of raw PTY output bytes.
	HistoryCapacity int
}

// EventKind identifies the type of PTY event delivered to the session callback.
type EventKind uint8

const (
	EventData EventKind = iota
	EventEOF
	EventChildExited
)

// Event is emitted by the PTY reader and child-waiter goroutines.
type Event struct {
	Kind     EventKind
	Data     []byte
	ExitCode *int
}

// Budget enforces bounded backpressure between the PTY reader goroutine and
// the consumer goroutine so output floods cannot queue without bound.
type Budget struct {
	mu          sync.Mutex
	cond        *sync.Cond
	outstanding int
	closed      bool
	limit       int
}

// NewBudget constructs a Budget with the default 512 KiB outstanding limit.
func NewBudget() *Budget {
	return NewBudgetWithLimit(maxOutstanding)
}

// NewBudgetWithLimit constructs a Budget with a custom byte limit.
func NewBudgetWithLimit(limit int) *Budget {
	if limit <= 0 {
		limit = maxOutstanding
	}
	b := &Budget{limit: limit}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// Acquire reserves n bytes, blocking if outstanding >= limit.
// Returns false once the budget is closed.
func (b *Budget) Acquire(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.closed && b.outstanding >= b.limit {
		b.cond.Wait()
	}
	if b.closed {
		return false
	}
	b.outstanding += n
	return true
}

// Release frees n previously acquired bytes and wakes a waiting reader.
func (b *Budget) Release(n int) {
	b.mu.Lock()
	if n >= b.outstanding {
		b.outstanding = 0
	} else {
		b.outstanding -= n
	}
	b.cond.Signal()
	b.mu.Unlock()
}

// Close unblocks any waiting Acquire calls and marks the budget closed.
func (b *Budget) Close() {
	b.mu.Lock()
	b.closed = true
	b.cond.Broadcast()
	b.mu.Unlock()
}

// Outstanding returns the current number of reserved bytes.
func (b *Budget) Outstanding() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.outstanding
}

// closedFlag wraps atomic.Bool for idempotent teardown guards.
type closedFlag struct {
	v atomic.Bool
}

func (f *closedFlag) mark() bool {
	return f.v.CompareAndSwap(false, true)
}

func (f *closedFlag) isClosed() bool {
	return f.v.Load()
}
