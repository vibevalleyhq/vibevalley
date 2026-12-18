//go:build darwin

package platform

import (
	"os"
	"runtime"
	"sync"
	"unsafe"

	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

func init() {
	nativeabi.RegisterProbe("host.platform", func() nativeabi.ProbeReport {
		initFoundationABI()
		initProcRusage()
		return nativeabi.Summarize("host.platform", foundationLib, procRusageLib)
	})
}

// ProcessMemorySnapshot reports live OS resident memory and physical footprint
// matching macOS Activity Monitor / apps/mac/src/platform/memory_ffi.rs.
type ProcessMemorySnapshot struct {
	RSSBytes               uint64 `json:"rssBytes"`
	PhysFootprintBytes     uint64 `json:"physFootprintBytes"`
	PeakPhysFootprintBytes uint64 `json:"peakPhysFootprintBytes"`
	GoHeapAllocBytes       uint64 `json:"goHeapAllocBytes"`
	GoSysBytes             uint64 `json:"goSysBytes"`
}

const rusageInfoV4Flavor = 4

// rusageInfoV4 mirrors macOS `<sys/resource.h>` `struct rusage_info_v4` (296 bytes, 8-byte aligned).
type rusageInfoV4 struct {
	UUID                   [16]byte
	UserTime               uint64
	SystemTime             uint64
	PkgIdleWkups           uint64
	InterruptWkups         uint64
	Pageins                uint64
	WiredSize              uint64
	ResidentSize           uint64
	PhysFootprint          uint64
	ProcStartAbstime       uint64
	ProcExitAbstime        uint64
	ChildUserTime          uint64
	ChildSystemTime        uint64
	ChildPkgIdleWkups      uint64
	ChildInterruptWkups    uint64
	ChildPageins           uint64
	ChildElapsedAbstime    uint64
	DiskIOBytesRead        uint64
	DiskIOBytesWritten     uint64
	CPUTimeQoSDefault      uint64
	CPUTimeQoSMaintenance  uint64
	CPUTimeQoSBackground   uint64
	CPUTimeQoSUtility      uint64
	CPUTimeQoSLegacy       uint64
	CPUTimeQoSUserInit     uint64
	CPUTimeQoSUserInteract uint64
	BilledSystemTime       uint64
	ServicedSystemTime     uint64
	LogicalWrites          uint64
	LifetimeMaxFootprint   uint64
	Instructions           uint64
	Cycles                 uint64
	BilledEnergy           uint64
	ServicedEnergy         uint64
	IntervalMaxFootprint   uint64
	RunnableTime           uint64
}

var (
	procRusageOnce sync.Once
	procRusageLib  *nativeabi.Library
	procPIDRusage  func(pid int32, flavor int32, buffer uintptr) int32
)

func initProcRusage() {
	procRusageOnce.Do(func() {
		lib, err := nativeabi.Open("/usr/lib/libSystem.B.dylib")
		if err != nil {
			return
		}
		lib.Bind(&procPIDRusage, "proc_pid_rusage")
		procRusageLib = lib
	})
}

// CurrentProcessMemory samples live macOS kernel `proc_pid_rusage(RUSAGE_INFO_V4)`
// (ri_resident_size, ri_phys_footprint, ri_lifetime_max_phys_footprint) via purego
// (zero CGO) alongside Go runtime.MemStats.
func CurrentProcessMemory() ProcessMemorySnapshot {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	snap := ProcessMemorySnapshot{
		GoHeapAllocBytes: ms.HeapAlloc,
		GoSysBytes:       ms.Sys,
	}

	initProcRusage()
	if procRusageLib != nil && procRusageLib.OK() && procPIDRusage != nil {
		var info rusageInfoV4
		if rc := procPIDRusage(int32(os.Getpid()), rusageInfoV4Flavor, uintptr(unsafe.Pointer(&info))); rc == 0 {
			snap.RSSBytes = info.ResidentSize
			snap.PhysFootprintBytes = info.PhysFootprint
			snap.PeakPhysFootprintBytes = max(info.LifetimeMaxFootprint, info.PhysFootprint)
			return snap
		}
	}

	// Fallback if kernel probe unavailable.
	snap.RSSBytes = ms.Sys
	snap.PhysFootprintBytes = ms.HeapAlloc
	snap.PeakPhysFootprintBytes = ms.HeapSys
	return snap
}
