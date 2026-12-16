package nativeabi

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func openSystemTestLib(t *testing.T) *Library {
	t.Helper()
	switch runtime.GOOS {
	case "darwin":
		lib, err := Open("/usr/lib/libSystem.B.dylib")
		if err != nil {
			t.Fatalf("Open(libSystem.B.dylib): %v", err)
		}
		return lib
	case "linux":
		for _, candidate := range []string{"libc.so.6", "libc.so"} {
			if lib, err := Open(candidate); err == nil {
				return lib
			}
		}
		t.Fatalf("failed to open libc.so.6 or libc.so on linux")
		return nil
	default:
		t.Skipf("dynamic dlopen test skipped on %s", runtime.GOOS)
		return nil
	}
}

func TestBindExistingAndNonexistentSymbolNoPanic(t *testing.T) {
	lib := openSystemTestLib(t)

	var getpid func() int32
	if !lib.Bind(&getpid, "getpid") {
		t.Fatalf("Bind(getpid) returned false; err=%v", lib.Err())
	}
	if !lib.OK() || lib.Err() != nil {
		t.Fatalf("expected OK()=true and Err()=nil after getpid bind, got OK=%v Err=%v", lib.OK(), lib.Err())
	}
	if got, want := int(getpid()), os.Getpid(); got != want {
		t.Fatalf("getpid() = %d, want %d", got, want)
	}
	if addr, ok := lib.Sym("getpid"); !ok || addr == 0 {
		t.Fatalf("Sym(getpid) = (%#x, %v), want non-zero, true", addr, ok)
	}

	// Optional missing symbol must not panic and must preserve OK() == true.
	var optFn func()
	if lib.BindOptional(&optFn, "__vibevalley_optional_nonexistent_sym_2036__") {
		t.Fatalf("BindOptional unexpectedly succeeded for nonexistent symbol")
	}
	if !lib.OK() || lib.Err() != nil {
		t.Fatalf("BindOptional should keep OK()=true, got OK=%v Err=%v", lib.OK(), lib.Err())
	}
	if !lib.Degraded() {
		t.Fatalf("expected Degraded()=true after missing optional symbol")
	}

	// Required missing symbol must not panic, must set OK() == false, and must record Missing.
	const missingSym = "__vibevalley_nonexistent_sym_2036__"
	var missingFn func()
	if lib.Bind(&missingFn, missingSym) {
		t.Fatalf("Bind(%q) unexpectedly returned true", missingSym)
	}
	if lib.OK() {
		t.Fatalf("expected OK()=false after missing required symbol")
	}
	if !slices.Contains(lib.Missing(), missingSym) {
		t.Fatalf("expected %q in Missing(), got %v", missingSym, lib.Missing())
	}
	if err := lib.Err(); err == nil || !strings.Contains(err.Error(), missingSym) {
		t.Fatalf("expected Err() to mention %q, got %v", missingSym, err)
	}

	// Invalid trampoline target (non-function pointer) would panic in purego.RegisterFunc;
	// verify our recover() bulkhead catches it without crashing.
	var notAFunc int
	if lib.Bind(&notAFunc, "getpid") {
		t.Fatalf("Bind with non-function pointer unexpectedly succeeded")
	}
	if !slices.Contains(lib.Missing(), "getpid") {
		t.Fatalf("expected failed RegisterFunc symbol in Missing(), got %v", lib.Missing())
	}
}

func TestRunProbesDeterministicOrderAndBuiltinCore(t *testing.T) {
	t.Cleanup(func() {
		probesMu.Lock()
		delete(probes, "zz.test.beta")
		delete(probes, "aa.test.alpha")
		delete(probes, "mm.test.panic")
		probesMu.Unlock()
	})

	RegisterProbe("zz.test.beta", func() ProbeReport {
		return ProbeReport{Available: true, Bound: 2, Total: 2}
	})
	RegisterProbe("aa.test.alpha", func() ProbeReport {
		return ProbeReport{Subsystem: "aa.test.alpha", Available: true, Bound: 1, Total: 1}
	})
	RegisterProbe("mm.test.panic", func() ProbeReport {
		panic("simulated probe failure")
	})

	reports := RunProbes()
	if len(reports) < 4 {
		t.Fatalf("expected at least 4 probe reports, got %d: %+v", len(reports), reports)
	}

	names := make([]string, len(reports))
	var sawCore, sawPanicRecovered bool
	for i, r := range reports {
		names[i] = r.Subsystem
		switch r.Subsystem {
		case "os.core":
			sawCore = true
			if !r.Available {
				t.Fatalf("expected os.core probe Available=true, got %+v", r)
			}
		case "mm.test.panic":
			sawPanicRecovered = true
			if r.Available || !strings.Contains(r.Detail, "simulated probe failure") {
				t.Fatalf("expected recovered panic report, got %+v", r)
			}
		}
	}
	if !slices.IsSorted(names) {
		t.Fatalf("RunProbes() not sorted deterministically: %v", names)
	}
	if !sawCore {
		t.Fatalf("expected built-in os.core probe in %v", names)
	}
	if !sawPanicRecovered {
		t.Fatalf("expected recovered mm.test.panic probe in %v", names)
	}
}
