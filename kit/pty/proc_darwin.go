//go:build darwin

package pty

import (
	"bytes"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	procPIDVnodePathInfo = 9
	procVnodePathSize    = 2352
	procVnodeCdirOffset  = 152
	procVnodePathMax     = 1024
)

var (
	darwinProcOnce sync.Once
	darwinProcInfo func(pid int32, flavor int32, arg uint64, buffer unsafe.Pointer, buffersize int32) int32
)

func initDarwinProc() {
	darwinProcOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		sym, err := purego.Dlsym(lib, "proc_pidinfo")
		if err != nil {
			return
		}
		purego.RegisterFunc(&darwinProcInfo, sym)
	})
}

// ProcessCwd queries the current working directory of pid via libSystem's proc_pidinfo.
func ProcessCwd(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	initDarwinProc()
	if darwinProcInfo == nil {
		return "", false
	}
	var buf [procVnodePathSize]byte
	written := darwinProcInfo(int32(pid), procPIDVnodePathInfo, 0, unsafe.Pointer(&buf[0]), int32(len(buf)))
	if int(written) < len(buf) {
		return "", false
	}
	pathSlice := buf[procVnodeCdirOffset : procVnodeCdirOffset+procVnodePathMax]
	if nul := bytes.IndexByte(pathSlice, 0); nul >= 0 {
		pathSlice = pathSlice[:nul]
	}
	if len(pathSlice) == 0 {
		return "", false
	}
	return string(pathSlice), true
}
