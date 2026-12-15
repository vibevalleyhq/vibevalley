//go:build windows

package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func configureProcessGroup(_ *exec.Cmd) {
	// Windows process grouping handled by OS job/process kill.
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return true
	}
	switch ext {
	case ".exe", ".cmd", ".bat", ".com", ".ps1":
		return true
	default:
		return true
	}
}

func signalProcessGroupTerm(pid int) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func signalProcessGroupKill(pid int) {
	signalProcessGroupTerm(pid)
}

func signalSingleProcessTerm(pid int) error {
	return cancelProcessGroup(pid)
}

func signalSingleProcessKill(pid int) error {
	return cancelProcessGroup(pid)
}

func cancelProcessGroup(pid int) error {
	if pid <= 0 {
		return os.ErrProcessDone
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return os.ErrProcessDone
	}
	return p.Kill()
}

func ensureProcessGroupDead(pid int) {
	signalProcessGroupKill(pid)
}

func exitStatusCodeAndSignal(ps *os.ProcessState) (int, string) {
	if ps == nil {
		return 0, ""
	}
	return ps.ExitCode(), ""
}

// ReapProcessGroup terminates the child process on Windows and awaits exit.
func ReapProcessGroup(ctx context.Context, cmd *exec.Cmd, waitDone <-chan *os.ProcessState, pid int, grace time.Duration) *os.ProcessState {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	} else if pid > 0 {
		signalProcessGroupKill(pid)
	}
	if waitDone == nil {
		return nil
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case ps := <-waitDone:
		return ps
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return nil
	}
}

// ReapOrphanProcessGroup terminates a surviving orphan process by PID on Windows.
func ReapOrphanProcessGroup(_ context.Context, pgid uint32, _ time.Duration) bool {
	if pgid == 0 || int(pgid) == os.Getpid() {
		return false
	}
	p, err := os.FindProcess(int(pgid))
	if err != nil {
		return false
	}
	return p.Kill() == nil
}
