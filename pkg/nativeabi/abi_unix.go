//go:build darwin || linux

package nativeabi

import "github.com/ebitengine/purego"

func sysDlopen(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
}

func sysDlsym(handle uintptr, symbol string) (uintptr, error) {
	return purego.Dlsym(handle, symbol)
}

func sysRegisterFunc(fptr any, addr uintptr) bool {
	purego.RegisterFunc(fptr, addr)
	return true
}
