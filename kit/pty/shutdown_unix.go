//go:build darwin || linux

package pty

import (
	"time"

	"golang.org/x/sys/unix"
)

// Start initiates graceful shutdown on p at timestamp now.
func (s *ShutdownStage) Start(p *Pty, childExited bool, now time.Time) {
	if childExited || s.Kind != ShutdownNone || p == nil {
		return
	}
	pid, ok := p.PID()
	if !ok {
		return
	}
	if pgid, ok := p.ForegroundPGID(); ok && pgid != pid {
		Signal(-pgid, unix.SIGINT)
		*s = ShutdownStage{
			Kind:     ShutdownSigint,
			FgPGID:   pgid,
			Deadline: now.Add(SigintGrace),
		}
	} else {
		Hangup(p)
		*s = ShutdownStage{
			Kind:     ShutdownSighup,
			Deadline: now.Add(SighupGrace),
		}
	}
}

// Advance progresses the shutdown state machine according to elapsed time and
// whether the foreground process group has returned to the shell.
func (s *ShutdownStage) Advance(p *Pty, childExited bool, now time.Time) {
	if childExited {
		*s = ShutdownStage{}
		return
	}
	switch s.Kind {
	case ShutdownNone:
	case ShutdownSigint:
		pgid, ok := p.ForegroundPGID()
		if !ok || pgid != s.FgPGID || !now.Before(s.Deadline) {
			Hangup(p)
			*s = ShutdownStage{
				Kind:     ShutdownSighup,
				Deadline: now.Add(SighupGrace),
			}
		}
	case ShutdownSighup:
		if !now.Before(s.Deadline) {
			ForceKill(p, childExited)
			*s = ShutdownStage{}
		}
	}
}

// Hangup sends SIGHUP to the foreground process group (if distinct) and the shell.
func Hangup(p *Pty) {
	if p == nil {
		return
	}
	pid, ok := p.PID()
	if !ok {
		return
	}
	if pgid, ok := p.ForegroundPGID(); ok && pgid != pid {
		Signal(-pgid, unix.SIGHUP)
	}
	Signal(pid, unix.SIGHUP)
}

// ForceKill sends SIGKILL to the child session leader's process group and PID.
func ForceKill(p *Pty, childExited bool) {
	if childExited || p == nil {
		return
	}
	if pid, ok := p.PID(); ok {
		Signal(-pid, unix.SIGKILL)
		Signal(pid, unix.SIGKILL)
	}
}
