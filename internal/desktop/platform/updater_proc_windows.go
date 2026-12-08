//go:build windows

package platform

import "os/exec"

func detachProcessGroup(_ *exec.Cmd) {}

func processMissing(_ int) bool { return false }
