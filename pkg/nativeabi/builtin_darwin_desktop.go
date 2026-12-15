//go:build darwin && !ios

package nativeabi

import (
	"strings"
	"sync"
)

var (
	darwinDesktopOnce sync.Once
	darwinDesktopRep  ProbeReport
)

func probeDarwinDesktop() ProbeReport {
	darwinDesktopOnce.Do(func() {
		var libs []*Library
		var details []string

		if cgLib, err := Open("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics"); err != nil {
			details = append(details, "CoreGraphics: "+err.Error())
		} else {
			var (
				cgMainDisplayFn func() uint32
				cgBitmapCtxFn   func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uint32) uintptr
			)
			cgLib.BindOptional(&cgMainDisplayFn, "CGMainDisplayID")
			cgLib.BindOptional(&cgBitmapCtxFn, "CGBitmapContextCreate")
			libs = append(libs, cgLib)
		}

		if atLib, err := Open("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox"); err != nil {
			details = append(details, "AudioToolbox: "+err.Error())
		} else {
			var (
				auFindNextFn func(uintptr, uintptr) uintptr
				auInitFn     func(uintptr) int32
			)
			atLib.BindOptional(&auFindNextFn, "AudioComponentFindNext")
			atLib.BindOptional(&auInitFn, "AudioUnitInitialize")
			libs = append(libs, atLib)
		}

		if len(libs) == 0 {
			darwinDesktopRep = ProbeReport{
				Subsystem: "os.desktop",
				Available: false,
				Degraded:  true,
				Detail:    strings.Join(details, "; "),
			}
			return
		}
		rep := Summarize("os.desktop", libs...)
		if len(details) > 0 {
			rep.Degraded = true
			if rep.Detail != "" {
				details = append([]string{rep.Detail}, details...)
			}
			rep.Detail = strings.Join(details, "; ")
		}
		darwinDesktopRep = rep
	})
	return darwinDesktopRep
}

func init() {
	RegisterProbe("os.desktop", probeDarwinDesktop)
}
