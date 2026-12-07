//go:build windows

package pty

import "time"

// Start initiates graceful shutdown on Windows ConPTY by sending Ctrl-C then waiting.
func (s *ShutdownStage) Start(p *Pty, childExited bool, now time.Time) {
	if childExited || s.Kind != ShutdownNone || p == nil {
		return
	}
	// Send ETX (Ctrl-C) to give interactive shells/commands a chance to flush.
	p.Write([]byte{0x03})
	*s = ShutdownStage{
		Kind:     ShutdownSighup,
		Deadline: now.Add(SighupGrace),
	}
}

// Advance progresses Windows ConPTY shutdown, falling back to TerminateProcess.
func (s *ShutdownStage) Advance(p *Pty, childExited bool, now time.Time) {
	if childExited {
		*s = ShutdownStage{}
		return
	}
	if s.Kind == ShutdownSighup && !now.Before(s.Deadline) {
		ForceKill(p, childExited)
		*s = ShutdownStage{}
	}
}

// Hangup sends Ctrl-C on Windows ConPTY.
func Hangup(p *Pty) {
	if p != nil {
		p.Write([]byte{0x03})
	}
}

// ForceKill terminates the Windows child process.
func ForceKill(p *Pty, childExited bool) {
	if childExited || p == nil {
		return
	}
	p.terminateProcess()
}
