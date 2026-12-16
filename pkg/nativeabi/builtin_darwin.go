//go:build darwin

package nativeabi

import "sync"

var (
	darwinCoreOnce sync.Once
	darwinCoreRep  ProbeReport
)

func probeDarwinCore() ProbeReport {
	darwinCoreOnce.Do(func() {
		sysLib, err := Open("/usr/lib/libSystem.B.dylib")
		if err != nil {
			darwinCoreRep = ProbeReport{
				Subsystem: "os.core",
				Available: false,
				Detail:    err.Error(),
			}
			return
		}
		var (
			getpidFn       func() int32
			osLogCreateFn  func(uintptr, uintptr) uintptr
			osLogEnabledFn func(uintptr, uint8) bool
			procRusageFn   func(int32, int32, uintptr) int32
		)
		sysLib.Bind(&getpidFn, "getpid")
		sysLib.BindOptional(&osLogCreateFn, "os_log_create")
		sysLib.BindOptional(&osLogEnabledFn, "os_log_type_enabled")
		sysLib.BindOptional(&procRusageFn, "proc_pid_rusage")

		cfLib, cfErr := Open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
		if cfErr != nil {
			rep := Summarize("os.core", sysLib)
			rep.Available = false
			rep.Detail = cfErr.Error()
			darwinCoreRep = rep
			return
		}
		var (
			cfReleaseFn   func(uintptr)
			cfStrCreateFn func(uintptr, *byte, uint32) uintptr
		)
		cfLib.Bind(&cfReleaseFn, "CFRelease")
		cfLib.Bind(&cfStrCreateFn, "CFStringCreateWithCString")
		darwinCoreRep = Summarize("os.core", sysLib, cfLib)
	})
	return darwinCoreRep
}

func init() {
	RegisterProbe("os.core", probeDarwinCore)
}
