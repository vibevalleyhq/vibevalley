//go:build !windows

package tools

import (
	"os/exec"
	"syscall"
	"time"
)

func buildBashCommand(command string) *exec.Cmd {
	// Merge stderr into stdout for the entire script, matching v/agent bash.rs.
	cmd := exec.Command("/bin/bash", "-c", "exec 2>&1\n"+command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func reapBashProcessGroup(cmd *exec.Cmd, grace time.Duration) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pgid := cmd.Process.Pid
	if pgid <= 0 {
		_ = cmd.Process.Kill()
		return
	}

	// Send SIGTERM to the entire process group first.
	_ = syscall.Kill(-pgid, syscall.SIGTERM)

	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); err == syscall.ESRCH {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Escalate to SIGKILL on the entire process group to reap SIGTERM-ignoring grandchildren.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}
