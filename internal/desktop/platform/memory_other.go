//go:build !darwin

package platform

import "runtime"

// ProcessMemorySnapshot reports live resident/heap memory metrics for VDP and DevTools.
type ProcessMemorySnapshot struct {
	RSSBytes               uint64 `json:"rssBytes"`
	PhysFootprintBytes     uint64 `json:"physFootprintBytes"`
	PeakPhysFootprintBytes uint64 `json:"peakPhysFootprintBytes"`
	GoHeapAllocBytes       uint64 `json:"goHeapAllocBytes"`
	GoSysBytes             uint64 `json:"goSysBytes"`
}

// CurrentProcessMemory samples Go runtime.MemStats on non-darwin platforms.
func CurrentProcessMemory() ProcessMemorySnapshot {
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
