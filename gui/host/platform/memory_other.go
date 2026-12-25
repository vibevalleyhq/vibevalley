//go:build !darwin

package platform

import "runtime"

// currentProcessMemory samples Go runtime.MemStats on non-darwin platforms.
func currentProcessMemory() ProcessMemorySnapshot {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ProcessMemorySnapshot{
		RSSBytes:               ms.Sys,
		PhysFootprintBytes:     ms.HeapInuse,
		PeakPhysFootprintBytes: max(ms.HeapSys, ms.HeapInuse),
		GoHeapAllocBytes:       ms.HeapAlloc,
		GoSysBytes:             ms.Sys,
	}
}
