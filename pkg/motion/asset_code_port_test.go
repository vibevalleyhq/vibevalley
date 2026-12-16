package motion

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAssetCodeFullPortAll13Scenes(t *testing.T) {
	requireMotionHardwareTest(t)
	home, _ := os.UserHomeDir()
	dir := os.Getenv("VIBEVALLEY_ASSET_CODE_DIR")
	if dir == "" {
		dir = filepath.Join(home, "Movies", "VibeValley", "P932-asset-code")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("P932-asset-code not present: %v", err)
	}
	_ = WriteEnvDTS(dir)

	t0 := time.Now()
	proj, err := OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject(%s) failed: %v", dir, err)
	}
	defer proj.Close()
	t.Logf("OpenProject compiled+setup 13 scenes in %v (duration=%.2fs, scenes=%d)", time.Since(t0), proj.Stage.Duration, len(proj.Scenes))

	if len(proj.Scenes) != 13 {
		t.Fatalf("got %d scenes, want 13", len(proj.Scenes))
	}
	if proj.Stage.Duration < 540 || proj.Stage.Duration > 560 {
		t.Fatalf("unexpected total duration %.2fs, want ~548.37s", proj.Stage.Duration)
	}
	audioPath, _, _ := proj.PrimaryAudioClip()
	if audioPath == "" {
		t.Fatalf("expected primary voice.mp3 audio clip to resolve")
	}

	// Verify quantized 60fps scene handoff alignment matches Motion Canvas / Motion.
	if proj.Scenes[1].Start < 27.38 || proj.Scenes[1].Start > 27.39 {
		t.Fatalf("expected quantized S011 start ~27.3833s, got %.6fs", proj.Scenes[1].Start)
	}

	// Verify every scene evaluates across 4 distinct phases (52+ timestamps total)
	// and renders non-blank visuals across early/mid/late phases.
	var totalEval time.Duration
	evalCount := 0
	for _, sc := range proj.Scenes {
		sampleTs := []float64{
			sc.Start + min(1.0, sc.Duration*0.15),
			sc.Start + sc.Duration*0.35,
			sc.Start + sc.Duration*0.65,
			sc.Start + max(0.1, sc.Duration-0.5),
		}
		for _, ts := range sampleTs {
			evStart := time.Now()
			frame, evErr := proj.evalReactiveFrame(ts)
			totalEval += time.Since(evStart)
			evalCount++
			if evErr != nil {
				t.Fatalf("evalReactiveFrame(%s @ %.2fs) error: %v", sc.Name, ts, evErr)
			}
			if frame == nil || len(frame.Layers) == 0 {
				t.Fatalf("evalReactiveFrame(%s @ %.2fs) returned empty layers", sc.Name, ts)
			}
		}

		for _, frac := range []float64{0.25, 0.55} {
			ts := sc.Start + sc.Duration*frac
			img, rErr := proj.RenderStill(ts, 480, 270)
			if rErr != nil {
				t.Fatalf("RenderStill(%s @ %.2fs) error: %v", sc.Name, ts, rErr)
			}
			nonUniform := 0
			r0, g0, b0 := img.Pix[0], img.Pix[1], img.Pix[2]
			for i := 0; i < len(img.Pix); i += 4 {
				if img.Pix[i] != r0 || img.Pix[i+1] != g0 || img.Pix[i+2] != b0 {
					nonUniform++
				}
			}
			if nonUniform < 50 {
				t.Errorf("scene %s @ %.2fs rendered nearly blank (%d non-uniform pixels)", sc.Name, ts, nonUniform)
			}
		}
		t.Logf("scene %-20s start=%8.4fs dur=%6.2fs (4 phases verified)", sc.Name, sc.Start, sc.Duration)
	}

	avgEval := totalEval / time.Duration(max(1, evalCount))
	t.Logf("average reactive evalFrame latency across all 13 scenes: %v", avgEval)

	// Verify continuous motion (not static frames) in active scenes.
	motionChecks := []struct {
		label string
		t1    float64
		t2    float64
	}{
		{"S010-intro-sdf", 5.0, 5.4},
		{"S011-mesh-tetra", 33.0, 33.4},
		{"S013-blender-3d", 97.0, 97.4},
		{"S015-state-machine", 120.5, 121.0},
		{"S018-shader-graph", 274.0, 274.5},
		{"S020-reanimator", 355.0, 355.5},
		{"S021-ending-atlas", 514.0, 514.2},
	}
	hashFrame := func(ts float64) string {
		img, err := proj.RenderStill(ts, 480, 270)
		if err != nil {
			t.Fatalf("RenderStill(%.2f): %v", ts, err)
		}
		sum := sha256.Sum256(img.Pix)
		return hex.EncodeToString(sum[:8])
	}
	for _, mc := range motionChecks {
		h1 := hashFrame(mc.t1)
		h2 := hashFrame(mc.t2)
		if h1 == h2 {
			f1, _ := proj.evalReactiveFrame(mc.t1)
			t.Errorf("expected animated motion in %s between %.2fs and %.2fs, got identical hash %s (outline=%d)", mc.label, mc.t1, mc.t2, h1, len(f1.Outline))
			for i := 0; i < min(8, len(f1.Outline)); i++ {
				t.Logf("  item[%d]: %+v", i, f1.Outline[i])
			}
		}
	}

	// Verify O(1) backward-seek determinism: t=17.5 -> t=360.0 -> t=17.5 must be byte-identical.
	before := hashFrame(17.5)
	_ = hashFrame(360.0)
	after := hashFrame(17.5)
	if before != after {
		t.Fatalf("backward seek non-determinism at t=17.5: before=%s after=%s", before, after)
	}
}

func TestBenchmarkAssetCodePreviewSpeed(t *testing.T) {
	requireMotionHardwareTest(t)
	home, _ := os.UserHomeDir()
	dir := os.Getenv("VIBEVALLEY_ASSET_CODE_DIR")
	if dir == "" {
		dir = filepath.Join(home, "Movies", "VibeValley", "P932-asset-code")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("P932-asset-code not present: %v", err)
	}
	proj, err := OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	defer proj.Close()

	// Measure consecutive 60fps playback eval latency across heavy scenes.
	segments := []struct {
		name  string
		start float64
		count int
	}{
		{"S010-intro-sdf", 5.0, 30},
		{"S013-blender-3d-code", 86.0, 30},
		{"S015-state-machine", 150.0, 30},
		{"S017-yaml-260L-drag", 252.0, 30},
		{"S018-shader-graph", 280.0, 30},
		{"S019-editor-3d", 325.0, 30},
		{"S020-reanimator-cs", 410.0, 30},
	}
	var grandTotal time.Duration
	grandCount := 0
	for _, seg := range segments {
		// 1 warmup frame
		_, _ = proj.evalReactiveFrame(seg.start, false)
		t0 := time.Now()
		for i := 1; i <= seg.count; i++ {
			ts := seg.start + float64(i)/60.0
			if _, evErr := proj.evalReactiveFrame(ts, false); evErr != nil {
				t.Fatalf("eval(%s @ %.3fs): %v", seg.name, ts, evErr)
			}
		}
		dur := time.Since(t0)
		avg := dur / time.Duration(seg.count)
		grandTotal += dur
		grandCount += seg.count
		t.Logf("  %-22s %d frames @ 60fps: avg=%v (%.1f fps equiv)", seg.name, seg.count, avg, float64(time.Second)/float64(max(1, avg)))
	}
	overallAvg := grandTotal / time.Duration(max(1, grandCount))
	t.Logf("OVERALL 60fps evalReactiveFrame: avg=%v across %d frames (%.1f fps equiv)", overallAvg, grandCount, float64(time.Second)/float64(max(1, overallAvg)))
}
