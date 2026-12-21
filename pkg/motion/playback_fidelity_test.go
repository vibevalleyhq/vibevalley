package motion

import (
	"context"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func meanAbsRGBADiff(a, b *image.RGBA) float64 {
	if a == nil || b == nil {
		return 255
	}
	ab := a.Bounds()
	bb := b.Bounds()
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() || len(a.Pix) != len(b.Pix) {
		return 255
	}
	var sum int64
	for i := range a.Pix {
		d := int64(a.Pix[i]) - int64(b.Pix[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return float64(sum) / float64(max(1, len(a.Pix)))
}

func TestCachedLayerAndPolylineAnd3DBehaviorPreservation(t *testing.T) {
	dir := t.TempDir()
	src := `import { defineMotion, scene, Canvas, createLayer, svgPath, useTime } from "vv:motion";

const boxPath = (x: number, y: number, w: number, h: number) => ({ toSpec: () => ({ box: [x, y, w, h] }) });
const circPath = (cx: number, cy: number, r: number) => ({ toSpec: () => ({ circle: [cx, cy, r] }) });
const ellPath = (cx: number, cy: number, rx: number, ry: number) => ({ toSpec: () => ({ ellipse: [cx, cy, rx, ry] }) });

const backdrop = createLayer(640, 360, (d: any) => {
  d.fill(boxPath(0, 0, 640, 360), "#14161f");
  for (let i = 0; i < 24; i++) {
    d.fill(circPath(20 + i * 25, 60 + (i % 5) * 45, 8), "rgba(96, 165, 250, 0.35)");
  }
  let gridD = "";
  for (let x = 0; x <= 640; x += 32) {
    gridD += "M" + x + " 0L" + x + " 360";
  }
  d.stroke(svgPath(gridD), { color: "rgba(255,255,255,0.12)", width: 1.5 });
});

const mutLayer = createLayer(120, 80);

export default defineMotion({
  width: 640,
  height: 360,
  fps: 60,
  scenes: [
    scene("fidelity", { duration: 2.0 }, () => {
      return (
        <Canvas w={640} h={360} draw={(d: any) => {
          const t = useTime();
          // 1. Static offscreen layer drawn across frames 0, 1, 2 (exercises group -> cachedLayer bake -> cachedLayer blit)
          d.image(backdrop, { x: 0, y: 0, w: 640, h: 360 });

          // 2. Dynamic offscreen layer redrawn when t >= 0.5 to verify cache invalidation on .draw()
          if (t < 0.5) {
            if (mutLayer.cmds.length === 0) {
              mutLayer.draw((g: any) => {
                for (let k = 0; k < 10; k++) g.fill(boxPath(k * 10, 0, 8, 80), "#ef4444");
              });
            }
          } else {
            mutLayer.draw((g: any) => {
              for (let k = 0; k < 10; k++) g.fill(boxPath(k * 10, 0, 8, 80), "#22c55e");
            });
          }
          d.image(mutLayer, { x: 24, y: 24, w: 120, h: 80 });

          // 3. Pure M/L polyline chart series + analytical soft blurred shapes + direct multiply/screen blends
          d.stroke(svgPath("M40 300L180 240L320 265L480 160L600 110"), { color: "#38bdf8", width: 5, cap: "round", join: "round" });
          d.fill(ellPath(460, 240, 48, 26), "#f59e0b", { alpha: 0.75, filter: [{ blur: 6 }] });
          d.fill(circPath(260, 180, 36), "#a855f7", { alpha: 0.8, blend: "screen" });
          d.stroke(svgPath("M200 150L320 210"), { color: "#3b82f6", width: 8, cap: "round", blend: "multiply" });
        }} />
      );
    }),
  ],
});
`
	if err := os.WriteFile(filepath.Join(dir, "project.tsx"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	proj, err := OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	defer proj.Close()

	// Frame 0 (draws==1: group), Frame 1 (draws==2: cachedLayer bake), Frame 2 (draws==3: cachedLayer zero-JSON blit)
	img0, err := proj.RenderStill(0.05, 640, 360)
	if err != nil {
		t.Fatalf("RenderStill frame 0: %v", err)
	}
	img1, err := proj.RenderStill(0.10, 640, 360)
	if err != nil {
		t.Fatalf("RenderStill frame 1: %v", err)
	}
	img2, err := proj.RenderStill(0.15, 640, 360)
	if err != nil {
		t.Fatalf("RenderStill frame 2: %v", err)
	}

	t.Logf("cachedLayer L1 diff (0..255): group->bake=%.4f, bake->retained=%.4f", meanAbsRGBADiff(img0, img1), meanAbsRGBADiff(img1, img2))
	if diff01 := meanAbsRGBADiff(img0, img1); diff01 > 1.25 {
		t.Fatalf("cachedLayer bake frame differed from uncached group replay: meanAbsDiff=%.4f (> 1.25/255)", diff01)
	}
	if diff12 := meanAbsRGBADiff(img1, img2); diff12 > 0.05 {
		t.Fatalf("cachedLayer retained blit differed from bake frame: meanAbsDiff=%.4f", diff12)
	}

	imgAfter, err := proj.RenderStill(0.60, 640, 360)
	if err != nil {
		t.Fatalf("RenderStill after mutLayer redraw: %v", err)
	}
	beforePx := img2.RGBAAt(26, 40)
	afterPx := imgAfter.RGBAAt(26, 40)
	if !(beforePx.R > 180 && beforePx.G < 100) {
		t.Fatalf("expected red bar before t=0.5 at (26,40), got %+v", beforePx)
	}
	if !(afterPx.G > 160 && afterPx.R < 100) {
		t.Fatalf("expected green bar after Layer.draw() invalidation at (26,40), got %+v", afterPx)
	}
}

func TestHeavyCharts3DAndTypedArrayMeshExceed100FPS(t *testing.T) {
	requireMotionHardwareTest(t)
	if runtime.GOOS != "darwin" {
		t.Skip("Metal GPU 100+ FPS benchmark requires darwin")
	}
	dir := t.TempDir()
	src := `import { defineMotion, scene, Box, Canvas, World3D, Mesh3D, Light3D, geo, mat, createLayer, svgPath, gpu, useTime } from "vv:motion";

const W = 1280, H = 720;
const boxPath = (x: number, y: number, w: number, h: number) => ({ toSpec: () => ({ box: [x, y, w, h] }) });
const circPath = (cx: number, cy: number, r: number) => ({ toSpec: () => ({ circle: [cx, cy, r] }) });
const ellPath = (cx: number, cy: number, rx: number, ry: number) => ({ toSpec: () => ({ ellipse: [cx, cy, rx, ry] }) });

const paper = createLayer(W, H, (d: any) => {
  d.fill(boxPath(0, 0, W, H), "#0c0f17");
  for (let i = 0; i < 400; i++) {
    d.fill(circPath((i * 73) % W, (i * 137) % H, 1.5), "rgba(148, 163, 184, 0.14)");
  }
  let g = "";
  for (let x = 0; x <= W; x += 40) g += "M" + x + " 0L" + x + " " + H;
  for (let y = 0; y <= H; y += 40) g += "M0 " + y + "L" + W + " " + y;
  d.stroke(svgPath(g), { color: "rgba(148, 163, 184, 0.08)", width: 1 });
});

const NX = 150, NZ = 150;
const VERTS = new Float32Array((NX + 1) * (NZ + 1) * 3);
for (let z = 0; z <= NZ; z++) {
  for (let x = 0; x <= NX; x++) {
    const o = (z * (NX + 1) + x) * 3;
    const fx = (x / NX - 0.5) * 8, fz = (z / NZ - 0.5) * 8;
    VERTS[o] = fx;
    VERTS[o + 1] = Math.sin(fx * 1.4) * Math.cos(fz * 1.4) * 0.65;
    VERTS[o + 2] = fz;
  }
}
const IDXS = new Uint32Array(NX * NZ * 6);
let ptr = 0;
for (let z = 0; z < NZ; z++) {
  for (let x = 0; x < NX; x++) {
    const a = z * (NX + 1) + x, b = a + 1, c = a + (NX + 1), d = c + 1;
    IDXS[ptr++] = a; IDXS[ptr++] = c; IDXS[ptr++] = b;
    IDXS[ptr++] = b; IDXS[ptr++] = c; IDXS[ptr++] = d;
  }
}

const surfTarget = gpu.target(640, 360, { format: "half" });
const surfOut = gpu.target(640, 360, { format: "display" });
const surfChain = gpu.postChain(640, 360);
const surfMesh = gpu.mesh({
  uniforms: { angle: "float" },
  source: ` + "`" + `
struct VOut { float4 pos [[position]]; float h; };
vertex VOut meshVertex(uint vid [[vertex_id]], constant Uniforms& u [[buffer(0)]], const device float* v [[buffer(1)]]) {
  float3 p = float3(v[vid*3], v[vid*3+1], v[vid*3+2]);
  float ca = cos(u.angle), sa = sin(u.angle);
  float3 r = float3(p.x*ca - p.z*sa, p.y, p.x*sa + p.z*ca);
  r.z += 9.0;
  VOut o;
  o.pos = float4(r.x * 1.3, r.y * 2.1 + 0.2, r.z * 0.05, r.z);
  o.h = clamp(p.y + 0.7, 0.0, 1.4);
  return o;
}
fragment float4 meshFragment(VOut in [[stage_in]]) {
  float3 c = mix(float3(0.08, 0.32, 0.85), float3(0.22, 0.92, 0.74), in.h);
  return float4(c, 1.0);
}
` + "`" + `,
});

export default defineMotion({
  width: W,
  height: H,
  fps: 60,
  scenes: [
    scene("bench", { duration: 4.0 }, () => {
      return (
        <Box w={W} h={H}>
          <Canvas w={W} h={H} draw={(d: any) => {
            const t = useTime();
            surfTarget.clear([0.02, 0.03, 0.06, 1]);
            surfMesh.draw(surfTarget, {
              vertices: VERTS,
              indices: IDXS,
              indexCount: IDXS.length,
              uniforms: { angle: t * 0.8 },
            });
            surfChain.render(surfTarget, surfOut, { exposure: 1.1, vignette: 0.2 });

            d.image(paper, { x: 0, y: 0, w: W, h: H });
            d.image(surfOut, { x: 616, y: 24, w: 640, h: 340 });

            const colors = ["#38bdf8", "#a855f7", "#34d399"];
            for (let s = 0; s < 3; s++) {
              let pathStr = "";
              for (let i = 0; i <= 120; i++) {
                const x = (32 + (i / 120) * 550).toFixed(2);
                const y = (200 + Math.sin(i * 0.11 + t * 3.0 + s * 1.4) * (55 - s * 10)).toFixed(2);
                pathStr += (i === 0 ? "M" : "L") + x + " " + y;
              }
              d.stroke(svgPath(pathStr), { color: colors[s], width: 3.5, cap: "round", join: "round" });
            }

            for (let b = 0; b < 8; b++) {
              d.fill(ellPath(80 + b * 65, 520 + Math.sin(t * 2 + b) * 20, 26, 16), "#38bdf8", {
                alpha: 0.25, filter: [{ blur: 6 }],
              });
            }
          }} />
          <World3D x={620} y={380} w={636} h={316} fov={42} cameraPos={[0, 1.8, 5.5]} lookAt={[0, 0, 0]} transparent>
            <Light3D kind="directional" pos={[4, 7, 5]} intensity={2.2} color="#ffffff" />
            <Light3D kind="ambient" intensity={0.45} color="#93c5fd" />
            <Mesh3D geo={geo.torus(0.95, 0.32, 28, 72)} mat={mat.physical({ color: "#60a5fa", metalness: 0.65, roughness: 0.22 })} rot={() => [useTime() * 0.7, useTime() * 1.1, 0]} />
          </World3D>
        </Box>
      );
    }),
  ],
});
`
	if err := os.WriteFile(filepath.Join(dir, "project.tsx"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	proj, err := OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	defer proj.Close()

	const warmup = 3
	const measured = 30
	var evalAndPaintDur time.Duration

	comp := render.Composition{
		Width:  1280,
		Height: 720,
		FPS:    60,
		Frames: warmup + measured,
		View: func(f render.Frame) {
			var el ui.Element
			ui.Dynamic(func() {
				_ = f.Index()
				if el.Valid() {
					el.Repaint()
				}
			})
			ui.Box().Ref(&el).Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
				idx := f.Index()
				ts := 0.1 + float64(idx)/60.0
				if idx < warmup {
					proj.Paint(p, r, ts)
					return
				}
				t0 := time.Now()
				proj.Paint(p, r, ts)
				evalAndPaintDur += time.Since(t0)
			})
		},
	}
	if err := render.Frames(context.Background(), comp, render.Options{Workers: 1}, func(_ int, _ *image.RGBA) error {
		return nil
	}); err != nil {
		t.Fatalf("render.Frames: %v", err)
	}

	avgMS := float64((evalAndPaintDur / measured).Microseconds()) / 1000.0
	fps := 1000.0 / math.Max(0.01, avgMS)
	t.Logf("Combined Charts + CachedLayer + 30K-Vertex Metal Mesh + World3D PBR: %.2f ms/frame (%.1f FPS)", avgMS, fps)
	if fps < 100.0 {
		t.Fatalf("expected >= 100 FPS (< 10.0 ms/frame) on combined Charts + 3D + GPU Mesh benchmark, got %.1f FPS (%.2f ms/frame)", fps, avgMS)
	}
}

func TestNativeAVAssetReaderZeroFFmpegAndMultiStream100FPS(t *testing.T) {
	requireMotionHardwareTest(t)
	if runtime.GOOS != "darwin" {
		t.Skip("AVAssetReader hardware video decoder test requires macOS")
	}
	// Clear PATH so any accidental ffmpeg/ffprobe subprocess invocation fails immediately.
	t.Setenv("PATH", "")

	srcDir := t.TempDir()
	clipSrc := `import { defineMotion, scene, Box, useTime } from "vv:motion";
export default defineMotion({
  width: 640,
  height: 360,
  fps: 30,
  scenes: [
    scene("clip", { duration: 1.2 }, () => (
      <Box w={640} h={360} fill={() => (useTime() >= 0.5 ? "#10d950" : "#eb2838")} />
    )),
  ],
});
`
	if err := os.WriteFile(filepath.Join(srcDir, "project.tsx"), []byte(clipSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	srcProj, err := OpenProject(srcDir)
	if err != nil {
		t.Fatalf("OpenProject clip: %v", err)
	}
	wallDir := t.TempDir()
	mp4Path := filepath.Join(wallDir, "sample.mp4")
	_, err = srcProj.ExportVideo(context.Background(), mp4Path, ExportOptions{
		Width:    640,
		Height:   360,
		FPS:      30,
		Duration: 1.2,
	})
	srcProj.Close()
	if err != nil {
		t.Fatalf("ExportVideo sample.mp4: %v", err)
	}

	wallTSX := `import { defineMotion, scene, Box, Media } from "vv:motion";
export default defineMotion({
  width: 1280,
  height: 720,
  fps: 60,
  scenes: [
    scene("wall", { duration: 1.0 }, () => (
      <Box w={1280} h={720} dir="col" fill="#090b10">
        <Box w={1280} h={360} dir="row">
          <Media src="sample.mp4" w={320} h={360} trim={[0.0, 1.2]} />
          <Media src="sample.mp4" w={320} h={360} trim={[0.6, 1.2]} />
          <Media src="sample.mp4" w={320} h={360} trim={[0.1, 1.2]} />
          <Media src="sample.mp4" w={320} h={360} trim={[0.55, 1.2]} />
        </Box>
        <Box w={1280} h={360} dir="row">
          <Media src="sample.mp4" w={320} h={360} trim={[0.2, 1.2]} />
          <Media src="sample.mp4" w={320} h={360} trim={[0.65, 1.2]} />
          <Media src="sample.mp4" w={320} h={360} trim={[0.15, 1.2]} />
          <Media src="sample.mp4" w={320} h={360} trim={[0.7, 1.2]} />
        </Box>
      </Box>
    )),
  ],
});
`
	if err := os.WriteFile(filepath.Join(wallDir, "project.tsx"), []byte(wallTSX), 0o644); err != nil {
		t.Fatal(err)
	}
	wallProj, err := OpenProject(wallDir)
	if err != nil {
		t.Fatalf("OpenProject wall: %v", err)
	}
	defer wallProj.Close()

	still, err := wallProj.RenderStill(0.1, 1280, 720)
	if err != nil {
		t.Fatalf("RenderStill wall: %v", err)
	}
	// Card 0 (x=20..310, y=20..340) at trim=0.0 + t=0.1 -> 0.1s (RED: R > 180, G < 90).
	cRed := still.RGBAAt(160, 180)
	if cRed.R < 180 || cRed.G > 95 {
		t.Fatalf("expected red video pixel on card 0 via AVAssetReader, got RGBA=%+v", cRed)
	}
	// Card 1 (x=335..625, y=20..340) at trim=0.6 + t=0.1 -> 0.7s (GREEN: G > 170, R < 90).
	cGreen := still.RGBAAt(480, 180)
	if cGreen.G < 170 || cGreen.R > 95 {
		t.Fatalf("expected green video pixel on card 1 via AVAssetReader, got RGBA=%+v", cGreen)
	}

	const warmup = 2
	const measured = 24
	var paintDur time.Duration
	comp := render.Composition{
		Width:  1280,
		Height: 720,
		FPS:    60,
		Frames: warmup + measured,
		View: func(f render.Frame) {
			var el ui.Element
			ui.Dynamic(func() {
				_ = f.Index()
				if el.Valid() {
					el.Repaint()
				}
			})
			ui.Box().Ref(&el).Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
				idx := f.Index()
				ts := 0.05 + float64(idx)/60.0
				if idx < warmup {
					wallProj.Paint(p, r, ts)
					return
				}
				t0 := time.Now()
				wallProj.Paint(p, r, ts)
				paintDur += time.Since(t0)
			})
		},
	}
	if err := render.Frames(context.Background(), comp, render.Options{Workers: 1}, func(_ int, _ *image.RGBA) error {
		return nil
	}); err != nil {
		t.Fatalf("render.Frames wall: %v", err)
	}

	avgMS := float64((paintDur / measured).Microseconds()) / 1000.0
	fps := 1000.0 / math.Max(0.01, avgMS)
	t.Logf("8-Stream Native AVAssetReader Video Wall (PATH=\"\", zero ffmpeg): %.2f ms/frame (%.1f FPS)", avgMS, fps)
	if fps < 100.0 {
		t.Fatalf("expected >= 100 FPS on 8-stream AVAssetReader video wall, got %.1f FPS (%.2f ms/frame)", fps, avgMS)
	}
}
