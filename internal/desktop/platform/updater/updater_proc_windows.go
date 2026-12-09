//go:build windows

package updater

import "os/exec"

func detachProcessGroup(_ *exec.Cmd) {}

func processMissing(_ int) bool { return false }
