//go:build windows

package core

import "os/exec"

func configureProcessGroup(_ *exec.Cmd) {}

func killProcessTree(cmd *exec.Cmd, _ bool) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
