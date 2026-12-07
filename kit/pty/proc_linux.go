//go:build linux

package pty

import (
	"fmt"
	"os"
)

// ProcessCwd reads /proc/<pid>/cwd on Linux.
func ProcessCwd(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	path, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	if err != nil || path == "" {
		return "", false
	}
	return path, true
}
