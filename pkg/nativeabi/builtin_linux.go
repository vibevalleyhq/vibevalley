//go:build linux

package nativeabi

import "sync"

var (
	linuxCoreOnce sync.Once
	linuxCoreRep  ProbeReport
)

func openLinuxLibc() (*Library, error) {
	candidates := []string{"libc.so.6", "libc.so"}
	var lastErr error
	for _, c := range candidates {
		lib, err := Open(c)
		if err == nil {
			return lib, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func probeLinuxCore() ProbeReport {
	linuxCoreOnce.Do(func() {
		libc, err := openLinuxLibc()
		if err != nil {
			linuxCoreRep = ProbeReport{
				Subsystem: "os.core",
				Available: false,
				Detail:    err.Error(),
			}
			return
		}
		var getpidFn func() int32
		libc.Bind(&getpidFn, "getpid")
		linuxCoreRep = Summarize("os.core", libc)
	})
	return linuxCoreRep
}

func init() {
	RegisterProbe("os.core", probeLinuxCore)
}
