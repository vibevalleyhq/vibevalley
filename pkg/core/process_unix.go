//go:build !windows

package core

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func cancelProcessTree(cmd *exec.Cmd, processGroup bool) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	if processGroup && pid > 0 {
		if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		return nil
	}
	return cmd.Process.Signal(syscall.SIGTERM)
}

func ensureProcessGroupDead(pid int, processGroup bool) {
	if processGroup && pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
