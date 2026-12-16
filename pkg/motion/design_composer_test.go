package motion

import (
	"bytes"
	"context"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func countDistinctColors(img *image.RGBA) int {
	if img == nil {
		return 0
	}
	seen := make(map[uint32]struct{}, 512)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		c := uint32(img.Pix[i])<<24 | uint32(img.Pix[i+1])<<16 | uint32(img.Pix[i+2])<<8 | uint32(img.Pix[i+3])
		seen[c] = struct{}{}
	}
	return len(seen)
}

func frameDiffL1(a, b *image.RGBA) float64 {
	if a == nil || b == nil || len(a.Pix) != len(b.Pix) || len(a.Pix) == 0 {
		return 0
	}
	var sum float64
	for i := range a.Pix {
		sum += math.Abs(float64(a.Pix[i]) - float64(b.Pix[i]))
	}
	return sum / float64(len(a.Pix))
}

func TestGPUShadersLiveFXGlassMaskBlendAnd25DPerspective(t *testing.T) {
	requireMotionHardwareTest(t)
	src := `
import { defineMotion, scene, Box, Text, Vector, fx, grad, at } from "vv:motion";

const s = scene("gpu-fx", { duration: 2.0 }, () => (
  <Box w={960} h={540} fill={grad.linear(120, [[0, "#090D16"], [1, "#1E293B"]])} align="center" justify="center">
    {/* Backdrop colorful shapes to verify live fx.glass backdrop blur & screen blend */}
    <Vector pos="absolute" x={-160} y={-40} circle={110} fill="#38BDF8" effect={[fx.bloom(0.65, 0.45, 18)]} />
    <Vector pos="absolute" x={150} y={50} circle={120} fill="#F43F5E" effect={[fx.blur(14)]} blend="screen" />

    {/* Masked gradient card */}
    <Box
      pos="absolute"
      x={-240}
      y={90}
      w={220}
      h={160}
      fill="#F59E0B"
      effect={[fx.paper("kraft"), fx.grain(0.06)]}
      mask={<Vector circle={68} fill="#FFFFFF" />}
      blend="overlay"
    />

    {/* Frosted glass + 2.5D perspective tilted card */}
    <Box
      w={460}
      h={250}
      radius={22}
      stroke="rgba(255,255,255,0.28)"
      lineWidth={2}
      rotateX={() => 14 - at(0, 2) * 14}
      rotateY={() => -18 + at(0, 2) * 32}
      perspective={900}
      effect={[
        fx.glass({ blur: 20, tint: "rgba(15,23,42,0.42)", sheen: 0.28 }),
        fx.sheen(0.20, 38),
        fx.vignette(0.22),
      ]}
      align="center"
      justify="center"
    >
      <Text size={34} weight={800} color="#F8FAFC">2.5D Metal Glass</Text>
    </Box>
  </Box>
));

export default defineMotion({ width: 960, height: 540, fps: 30, scenes: [s] });
`
	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource: %v", err)
	}
	defer proj.Close()

	img0, err := proj.RenderStill(0.1, 480, 270)
	if err != nil {
		t.Fatalf("RenderStill(0.1): %v", err)
	}
	img1, err := proj.RenderStill(1.6, 480, 270)
	if err != nil {
		t.Fatalf("RenderStill(1.6): %v", err)
	}
	if c := countDistinctColors(img0); c < 120 {
		t.Fatalf("expected rich shaded GPU FX output, got only %d distinct colors", c)
	}
	if diff := frameDiffL1(img0, img1); diff < 0.8 {
		t.Fatalf("expected 2.5D perspective tilt animation to change pixels across frames, diff=%.4f", diff)
	}
}

func TestDesignComposerPrimitivesAndProceduralSFXParallelExport(t *testing.T) {
	requireMotionHardwareTest(t)
	src := `
import { defineMotion, scene, Box, Text, grad } from "vv:motion";
import { StageCamera, SplitText, CodeMorph, MorphSurface, CursorRig } from "vv:motion/kit";

const STEP_1 = [
  "function sum(xs: number[]) {",
  "  let acc = 0;",
  "  return acc;",
  "}",
].join("\n");

const STEP_2 = [
  "export function sum(xs: number[]) {",
  "  return xs.reduce((a, b) => a + b, 0);",
  "}",
].join("\n");

const STEP_3 = [
  "export function sumGPU(xs: Float32Array) {",
  "  return gpu.reduceAdd(xs);",
  "}",
].join("\n");

const main = scene("composer", { duration: 2.4 }, ({ tl }) => {
  tl.cue("open", 0.05)
    .sfx("whoosh", { gain: 0.5 }, "open")
    .sfx("tick", { pitch: 1.1 }, 0.4)
    .sfx("shutter", { gain: 0.45 }, 1.2)
    .sfx("thud", { gain: 0.5 }, 1.8)
    .sfx("chime", { gain: 0.5 }, 2.0);

  return (
    <StageCamera
      vignette={0.24}
      shots={[
        { at: 0.0, zoom: 0.95, tiltX: 8, tiltY: -10 },
        { at: 0.9, zoom: 1.04, tiltX: 2, tiltY: 6, x: 24 },
        { at: 1.7, zoom: 1.0, tiltX: 0, tiltY: 0, x: 0 },
      ]}
    >
      <Box
        w={1280}
        h={720}
        dir="col"
        gap={22}
        align="center"
        justify="center"
        fill={grad.linear(135, [[0, "#080C16"], [1, "#162033"]])}
      >
        <SplitText
          text="Design Composer Engine"
          mode="word"
          size={52}
          weight={800}
          start={0.05}
          stagger={0.05}
          blur={8}
        />

        <CodeMorph
          title="reduce.ts"
          lang="ts"
          steps={[STEP_1, STEP_2, STEP_3]}
          at={[0.7, 1.45]}
          tl={tl}
        />

        <MorphSurface
          tl={tl}
          glass={{ blur: 16 }}
          at={[1.1]}
          states={[
            { y: 220, w: 220, h: 46, radius: 23, render: () => <Text size={16} color="#E2E8F0">Drafting...</Text> },
            { y: 220, w: 360, h: 56, radius: 16, render: () => <Text size={17} color="#34D399">Compiled to Metal</Text> },
          ]}
        />

        <CursorRig
          tl={tl}
          from={[420, 260]}
          steps={[
            { to: [40, 10], at: 0.25, dur: 0.45, cursor: "ibeam", action: "drag", dragTo: [180, 48], dragDur: 0.35 },
            { to: [0, 220], at: 1.15, dur: 0.42, cursor: "pointer", action: "doubleClick" },
          ]}
        />
      </Box>
    </StageCamera>
  );
});

export default defineMotion({ width: 1280, height: 720, fps: 20, scenes: [main] });
`
	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource(design-composer): %v", err)
	}
	defer proj.Close()

	if len(proj.SFX) < 8 {
		t.Fatalf("expected timeline + kit auto-scheduled SFX events (>=8), got %d", len(proj.SFX))
	}

	audioPath, _, dur := proj.PrimaryAudioClip()
	if audioPath == "" || dur < 2.3 {
		t.Fatalf("expected synthesized WAV from PrimaryAudioClip, got path=%q dur=%.2f", audioPath, dur)
	}
	peaks := proj.EnsureAudioPeaks()
	if len(peaks) == 0 {
		t.Fatalf("expected non-empty waveform peaks for procedural SFX track")
	}
	var maxPeak float32
	for _, pk := range peaks {
		if pk > maxPeak {
			maxPeak = pk
		}
	}
	if maxPeak <= 0.02 {
		t.Fatalf("expected audible synthesized SFX waveform peaks, maxPeak=%.4f", maxPeak)
	}

	// Verify lookahead PrefetchFrame populates cache safely without races.
	proj.PrefetchFrame(0.85)
	fA, err := proj.RenderStill(0.35, 320, 180)
	if err != nil {
		t.Fatalf("RenderStill(0.35): %v", err)
	}
	fB, err := proj.RenderStill(1.25, 320, 180)
	if err != nil {
		t.Fatalf("RenderStill(1.25): %v", err)
	}
	fC, err := proj.RenderStill(2.05, 320, 180)
	if err != nil {
		t.Fatalf("RenderStill(2.05): %v", err)
	}
	if frameDiffL1(fA, fB) < 0.5 || frameDiffL1(fB, fC) < 0.5 {
		t.Fatalf("expected distinct visual states across CodeMorph/CursorRig/StageCamera timeline")
	}

	if runtime.GOOS == "linux" && os.Getenv("CI") != "" {
		return
	}

	outMP4 := filepath.Join(t.TempDir(), "composer.mp4")
	receipt, err := proj.ExportVideo(context.Background(), outMP4, ExportOptions{
		Width:    320,
		Height:   180,
		FPS:      15,
		Duration: 1.0,
	})
	if err != nil {
		t.Fatalf("ExportVideo(parallel + procedural SFX): %v", err)
	}
	if !receipt.HasAudio || receipt.Frames != 15 || receipt.Bytes < 1024 {
		t.Fatalf("unexpected export receipt: %+v", receipt)
	}
	mp4Bytes, err := os.ReadFile(outMP4)
	if err != nil || !bytes.Contains(mp4Bytes[:min(64, len(mp4Bytes))], []byte("ftyp")) {
		t.Fatalf("expected valid ISO BMFF MP4 output")
	}
}
