//go:build !darwin && !linux

package nativeabi

import "runtime"

func init() {
	RegisterProbe("os.core", func() ProbeReport {
		return ProbeReport{
			Subsystem: "os.core",
			Available: true,
			Detail:    "static syscall ABI on " + runtime.GOOS,
		}
	})
}
