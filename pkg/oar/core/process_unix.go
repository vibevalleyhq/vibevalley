//go:build unix

package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func configureProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}

func killProcessGroup(pid int, sig syscall.Signal) error {
	if pid <= 0 {
		return syscall.ESRCH
	}
	return syscall.Kill(-pid, sig)
}

func processGroupAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(-pid, 0)
	return !errors.Is(err, syscall.ESRCH)
}

func signalProcessGroupTerm(pid int) {
	_ = killProcessGroup(pid, syscall.SIGTERM)
}

func signalProcessGroupKill(pid int) {
	_ = killProcessGroup(pid, syscall.SIGKILL)
}

func signalSingleProcessTerm(pid int) error {
	if pid <= 0 {
		return syscall.ESRCH
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}

func signalSingleProcessKill(pid int) error {
	if pid <= 0 {
		return syscall.ESRCH
	}
	return syscall.Kill(pid, syscall.SIGKILL)
}

func cancelProcessGroup(pid int) error {
	if pid <= 0 {
		return os.ErrProcessDone
	}
	if err := killProcessGroup(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return nil
}

func ensureProcessGroupDead(pid int) {
	if pid <= 0 || !processGroupAlive(pid) {
		return
	}
	signalProcessGroupKill(pid)
}

func exitStatusCodeAndSignal(ps *os.ProcessState) (int, string) {
	if ps == nil {
		return 0, ""
	}
	ws, ok := ps.Sys().(syscall.WaitStatus)
	if ok && ws.Signaled() {
		sig := ws.Signal()
		var reason string
		switch sig {
		case syscall.SIGINT:
			reason = "interrupt"
		case syscall.SIGKILL:
			reason = "killed"
		case syscall.SIGTERM:
			reason = "terminated"
		default:
			reason = sig.String()
		}
		return 128 + int(sig), reason
	}
	return ps.ExitCode(), ""
}

// ReapProcessGroup sends SIGTERM to the process group, waits up to grace for leader exit,
// ensures any remaining grandchildren settle or receive SIGKILL, and returns the ProcessState.
func ReapProcessGroup(ctx context.Context, cmd *exec.Cmd, waitDone <-chan *os.ProcessState, pid int, grace time.Duration) *os.ProcessState {
	if pid <= 0 {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		if waitDone != nil {
			return <-waitDone
		}
		return nil
	}
	signalProcessGroupTerm(pid)
	timer := time.NewTimer(grace)
	defer timer.Stop()

	select {
	case ps := <-waitDone:
		if processGroupAlive(pid) {
			time.Sleep(grandchildSettle)
			if processGroupAlive(pid) {
				signalProcessGroupKill(pid)
			}
		}
		return ps
	case <-timer.C:
	case <-ctx.Done():
	}
	signalProcessGroupKill(pid)
	return <-waitDone
}

// ReapOrphanProcessGroup terminates a surviving orphan process group left by a crashed server.
// Returns true if the process group was alive when checked.
func ReapOrphanProcessGroup(ctx context.Context, pgid uint32, grace time.Duration) bool {
	if pgid == 0 || int(pgid) == os.Getpid() {
		return false
	}
	pid := int(pgid)
	if !processGroupAlive(pid) {
		return false
	}
	signalProcessGroupTerm(pid)
	deadline := time.Now().Add(grace)
	for {
		if !processGroupAlive(pid) {
			return true
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		step := min(rem, 50*time.Millisecond)
		select {
		case <-ctx.Done():
			signalProcessGroupKill(pid)
			return true
		case <-time.After(step):
		}
	}
	signalProcessGroupKill(pid)
	return true
}
