//go:build windows

package tools

import (
	"os/exec"
	"time"
)

func buildBashCommand(command string) *exec.Cmd {
	return exec.Command("cmd.exe", "/C", command)
}

func reapBashProcessGroup(cmd *exec.Cmd, _ time.Duration) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
