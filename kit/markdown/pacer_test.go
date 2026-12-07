package markdown

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestPacerSoftRampInAndBalancedCruise(t *testing.T) {
	pacer := NewDefaultPacer()
	initialBurst := strings.Repeat("a", 240)

	// First token emits immediately (0ms TTFT) but caps initial burst to RampInMaxBytesPerFrame (32B).
	d0 := pacer.Pace(initialBurst, true, 0)
	if !d0.ShouldEmit || d0.Phase != PhaseRampIn || d0.VisibleEnd != 32 || d0.BacklogBytes != 208 {
		t.Fatalf("unexpected d0: %+v", d0)
	}

	// Inside 24ms ramp-in window -> coalesced, does not emit.
	d1 := pacer.Pace(initialBurst, true, 10)
	if d1.ShouldEmit || d1.VisibleEnd != 32 || !d1.HasNextTick || d1.NextTickInMS != 14 {
		t.Fatalf("unexpected d1: %+v", d1)
	}

	// After 24ms -> emits next gentle ramp-in slice.
	d2 := pacer.Pace(initialBurst, true, 24)
	if !d2.ShouldEmit || d2.VisibleEnd != 64 {
		t.Fatalf("unexpected d2: %+v", d2)
	}

	// Fast-forward past RampInBytes (192B) into balanced Steady/LongDoc phase.
	now := uint64(48)
	for pacer.VisibleEnd() < 192 {
		_ = pacer.Pace(initialBurst, true, now)
		now += 24
	}
	bigger := strings.Repeat("a", 12000)
	phase, interval := pacer.PhaseAndInterval(len(bigger), true)
	if phase != PhaseLongDoc || interval != 64 {
		t.Fatalf("expected PhaseLongDoc/64ms, got %v/%d", phase, interval)
	}

	huge := strings.Repeat("a", 30000)
	hPhase, hInterval := pacer.PhaseAndInterval(len(huge), true)
	if hPhase != PhaseHugeDoc || hInterval != 88 {
		t.Fatalf("expected PhaseHugeDoc/88ms, got %v/%d", hPhase, hInterval)
	}

	// Final settle reveals 100% immediately regardless of interval.
	fin := pacer.Pace(bigger, false, now+1)
	if !fin.ShouldEmit || fin.VisibleEnd != len(bigger) || fin.BacklogBytes != 0 || fin.Phase != PhaseSettled {
		t.Fatalf("unexpected settle: %+v", fin)
	}
}

func TestPacerSnapsCJKUTF8BoundariesCleanly(t *testing.T) {
	pacer := NewDefaultPacer()
	zh := strings.Repeat("这是一个包含中文字符的流式输出测试，用来验证多字节字符边界绝对不会切坏。", 4)
	var now uint64
	for pacer.VisibleEnd() < len(zh) {
		d := pacer.Pace(zh, true, now)
		if d.VisibleEnd < len(zh) && !utf8.RuneStart(zh[d.VisibleEnd]) {
			t.Fatalf("split inside UTF-8 rune at byte %d", d.VisibleEnd)
		}
		if !utf8.ValidString(zh[:d.VisibleEnd]) {
			t.Fatalf("invalid UTF-8 prefix at %d", d.VisibleEnd)
		}
		now += 32
	}
	if pacer.VisibleEnd() != len(zh) {
		t.Fatalf("expected full reveal %d, got %d", len(zh), pacer.VisibleEnd())
	}
}

func TestPacerSeedExistingShrinkResetAndMermaidThrottle(t *testing.T) {
	pacer := NewDefaultPacer()
	pacer.SeedExisting(500, 100)
	if pacer.VisibleEnd() != 500 {
		t.Fatalf("expected seeded visibleEnd 500, got %d", pacer.VisibleEnd())
	}

	// Shrinking source resets cursor safely.
	d := pacer.Pace("short", true, 110)
	if !d.ShouldEmit || d.VisibleEnd != len("short") {
		t.Fatalf("expected immediate emit after shrink reset: %+v", d)
	}

	if AdaptiveMermaidThrottle(4) != 160*time.Millisecond {
		t.Fatalf("unexpected throttle for 4 nodes")
	}
	if AdaptiveMermaidThrottle(10) != 240*time.Millisecond {
		t.Fatalf("unexpected throttle for 10 nodes")
	}
	if AdaptiveMermaidThrottle(20) != 340*time.Millisecond {
		t.Fatalf("unexpected throttle for 20 nodes")
	}
}
