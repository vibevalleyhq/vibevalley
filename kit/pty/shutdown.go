package pty

import "time"

const (
	// SigintGrace is the grace window after sending SIGINT to a foreground job.
	SigintGrace = 1500 * time.Millisecond
	// SighupGrace is the grace window after sending SIGHUP before falling back to SIGKILL.
	SighupGrace = 1000 * time.Millisecond
	// FgPollInterval is the polling cadence while waiting for a foreground job to return to the shell.
	FgPollInterval = 20 * time.Millisecond
	// ReapGrace is the short wait window after SIGKILL to reap the exited child.
	ReapGrace = 200 * time.Millisecond
)

// ShutdownKind identifies the current stage of graceful PTY teardown.
type ShutdownKind uint8

const (
	ShutdownNone ShutdownKind = iota
	// ShutdownSigint: SIGINT sent to foreground process group; waiting for it to exit or return to shell.
	ShutdownSigint
	// ShutdownSighup: SIGHUP sent to shell/group for history flush; waiting before SIGKILL.
	ShutdownSighup
)

// ShutdownStage drives the two-stage graceful shutdown state machine:
// SIGINT (foreground process group) -> SIGHUP (shell/group) -> SIGKILL.
type ShutdownStage struct {
	Kind     ShutdownKind
	FgPGID   int
	Deadline time.Time
}

// IsActive reports whether a shutdown sequence is currently in progress.
func (s ShutdownStage) IsActive() bool {
	return s.Kind != ShutdownNone
}

// StepDeadline returns the next timer deadline for advancing shutdown, if active.
func (s ShutdownStage) StepDeadline(now time.Time) (time.Time, bool) {
	switch s.Kind {
	case ShutdownNone:
		return time.Time{}, false
	case ShutdownSigint:
		next := now.Add(FgPollInterval)
		if next.After(s.Deadline) {
			return s.Deadline, true
		}
		return next, true
	case ShutdownSighup:
		return s.Deadline, true
	default:
		return time.Time{}, false
	}
}
