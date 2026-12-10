//go:build windows

package core

import "os/exec"

func configureProcessGroup(_ *exec.Cmd) {}

func cancelProcessTree(cmd *exec.Cmd, _ bool) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

func ensureProcessGroupDead(_ int, _ bool) {}
