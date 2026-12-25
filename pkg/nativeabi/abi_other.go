//go:build !darwin && !linux

package nativeabi

import (
	"fmt"
	"runtime"
)

func sysDlopen(path string) (uintptr, error) {
	return 0, fmt.Errorf("%w %s (%s)", ErrUnsupported, runtime.GOOS, path)
}

func sysDlsym(uintptr, string) (uintptr, error) {
	return 0, fmt.Errorf("%w %s", ErrUnsupported, runtime.GOOS)
}

func sysRegisterFunc(any, uintptr) bool {
	return false
}
