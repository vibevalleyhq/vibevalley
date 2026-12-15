//go:build !darwin && !linux

package nativeabi

import (
	"errors"
	"fmt"
	"runtime"
)

// ErrUnsupported indicates dynamic dlopen/dlsym probing is not supported on the current OS.
var ErrUnsupported = errors.New("nativeabi: dynamic dlopen unsupported on platform")

func sysDlopen(path string) (uintptr, error) {
	return 0, fmt.Errorf("%w %s (%s)", ErrUnsupported, runtime.GOOS, path)
}

func sysDlsym(uintptr, string) (uintptr, error) {
	return 0, fmt.Errorf("%w %s", ErrUnsupported, runtime.GOOS)
}

func sysRegisterFunc(any, uintptr) bool {
	return false
}
