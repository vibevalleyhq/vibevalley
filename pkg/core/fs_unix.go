//go:build !windows

package core

import "os"

func enforceOwnerOnly(path string) error {
	return os.Chmod(path, 0o600)
}
