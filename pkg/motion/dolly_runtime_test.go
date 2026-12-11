package motion

import (
	"context"
	"testing"
)

func TestDollyDrawnSceneVerticalAndCoreAPI(t *testing.T) {
	const src = `
import { makeProject, clamp, lerp, smoothstep, easeOutCubic, mixHex, rgba, createTimeline, beatClock } from "@dolly/core";
import { drawnScene } from "@dolly/graphics/2d";
import { rect, roundRect, circle, path, linear, radial, layer, lineBatch, discBatch } from "@dolly/graphics/draw";
import { paper, Hand } from "@dolly/graphics/hand";
import { createStage, sfx } from "@dolly/audio";

// Verify @dolly/core clamp(val, min, max) argument order!
if (clamp(15, 0, 10) !== 10 || clamp(-5, 0, 10) !== 0 || clamp(4, 0, 10) !== 4) {
  throw new Error("clamp arg order mismatch");
}
if (Math.abs(lerp(10, 20, 0.25) - 12.5) > 1e-6) {
  throw new Error("lerp mismatch");
}
if (smoothstep(0, 1, 0.5) !== 0.5) {
  throw new Error("smoothstep mismatch");
}
createStage();
sfx.click();

const tl = createTimeline([{ name: "intro", duration: 2 }, { name: "body", duration: 4 }]);
const bc = beatClock(120);

const sc = drawnScene({ width: 1080, height: 1920, seconds: tl.duration, name: "vertical-demo" }, (d, t) => {
  paper(d, "#111318");
  const u = easeOutCubic(clamp(t / 2, 0, 1));
  const grad = linear(0, 0, 1080, 1920, [[0, "#1e293b"], [1, mixHex("#0f172a", "#38bdf8", u)]]);
  d.fill(rect(0, 0, d.width, d.height), grad);

  const l = layer(400, 400).draw((ld) => {
    ld.fill(roundRect(20, 20, 360, 360, 28), radial(200, 200, 180, [[0, "#38bdf8"], [1, rgba("#0284c7", 0.2)]]));
  });
  d.image(l, { x: 340, y: 400, alpha: 0.9 });

  d.group({ x: 540, y: 1100, rotate: u * 0.2, scale: 0.9 + 0.1 * u }, () => {
    d.fill(circle(0, 0, 160), "#f97316");
    d.stroke(path().moveTo(-120, 0).lineTo(120, 0), { color: "#ffffff", width: 8, cap: "round" });
  });

  const lb = lineBatch(4).add(100, 1500, 980, 1500, 4, "#94a3b8");
  d.lines(lb);
  const db = discBatch(4).add(540, 1650, 36, "#22d3ee", 0.4);
  d.discs(db);

  new Hand(d).text("BEAT " + Math.floor(bc.beat(t)), 540, 220, {
    font: '700 64px "Inter"',
    color: "#f8fafc",
    align: "center",
    baseline: "middle",
  });
});

export default makeProject({
  title: "Vertical Dolly Test",
  width: 1080,
  height: 1920,
  fps: 30,
  scenes: [sc],
});
`
	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource failed: %v", err)
	}
	defer proj.Close()

	if proj.Stage.Width != 1080 || proj.Stage.Height != 1920 {
		t.Fatalf("stage size = %dx%d, want 1080x1920", proj.Stage.Width, proj.Stage.Height)
	}
	if proj.Stage.FPS != 30 {
		t.Fatalf("stage fps = %.1f, want 30", proj.Stage.FPS)
	}
	if proj.Stage.Duration < 5.9 || proj.Stage.Duration > 6.1 {
		t.Fatalf("stage duration = %.2f, want 6.0", proj.Stage.Duration)
	}

	img, err := proj.RenderStill(1.2, 270, 480)
	if err != nil {
		t.Fatalf("RenderStill failed: %v", err)
	}
	nonUniform := 0
	r0, g0, b0 := img.Pix[0], img.Pix[1], img.Pix[2]
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != r0 || img.Pix[i+1] != g0 || img.Pix[i+2] != b0 {
			nonUniform++
		}
	}
	if nonUniform < 5000 {
		t.Fatalf("expected rich vertical render, got only %d non-uniform pixels", nonUniform)
	}
}

func TestDollyPhase2GPUAndScene3D(t *testing.T) {
	const src = `
import { makeProject, ramp, outCubic, punch, settle, easeOutCubic } from "@dolly/core";
import { drawnScene } from "@dolly/graphics/2d";
import { rect } from "@dolly/graphics/draw";
import { target, pass } from "@dolly/graphics/gpu";
import { scene3d, Mesh, box, sphere, physical, DirectionalLight, HemisphereLight, Sky } from "@dolly/graphics/3d";

if (Math.abs(ramp(0.5, 0, 1, easeOutCubic) - easeOutCubic(0.5)) > 1e-6) throw new Error("ramp ease mismatch");
if (Math.abs(outCubic(0.5, 0, 1) - easeOutCubic(0.5)) > 1e-6) throw new Error("outCubic 3-arg mismatch");
if (punch(0.5, 1.0, 0.2, 0.1) !== 1) throw new Error("punch before at mismatch");
if (settle(1.0, 0, 1) < 0.99) throw new Error("settle mismatch");

const gpuSc = drawnScene({ width: 960, height: 540, seconds: 2, name: "gpu" }, (d, t) => {
  d.fill(rect(0, 0, 960, 540), "#10141c");
  const out = target(320, 180, { format: "display" });
  const solid = pass({
    uniforms: { color: "vec4" },
    source: "float4 shade(PassIn in, constant Uniforms& u) { return float4(in.uv.x, in.uv.y, u.color.z, 1.0); }",
  });
  solid.render(out, { uniforms: { color: [1, 0, 0.5 + 0.5 * Math.sin(t), 1] } });
  d.image(out, { x: 40, y: 40, w: 320, h: 180 });
});

const sc3d = scene3d({ width: 960, height: 540, seconds: 2, name: "s3d" }, ({ scene, camera }) => {
  camera.position.set(0, 2, 6);
  camera.lookAt(0, 0, 0);
  scene.add(new Sky({ top: "#0f172a", bottom: "#1e293b" }));
  scene.add(new HemisphereLight("#93c5fd", "#1e293b", 0.5));
  const dl = new DirectionalLight("#ffffff", 1.1);
  dl.position.set(4, 6, 4);
  scene.add(dl);
  const cube = new Mesh(box(1.8, 1.8, 1.8), physical({ color: "#38bdf8", roughness: 0.3 }));
  cube.rotation.set(0.4, 0.6, 0);
  scene.add(cube);
  const ball = new Mesh(sphere(0.9), physical({ color: "#f97316", roughness: 0.4 }));
  ball.position.set(2.2, 0, 0);
  scene.add(ball);
});

export default makeProject({ title: "Phase 2 GPU+3D Test", width: 960, height: 540, fps: 30, scenes: [gpuSc, sc3d] });
`
	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource failed: %v", err)
	}
	defer proj.Close()

	for _, ts := range []float64{0.5, 2.5} {
		img, err := proj.RenderStill(ts, 480, 270)
		if err != nil {
			t.Fatalf("RenderStill(%.1f) failed: %v", ts, err)
		}
		nonUniform := 0
		r0, g0, b0 := img.Pix[0], img.Pix[1], img.Pix[2]
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] != r0 || img.Pix[i+1] != g0 || img.Pix[i+2] != b0 {
				nonUniform++
			}
		}
		if nonUniform < 1000 {
			t.Fatalf("t=%.1f expected rich GPU/3D render, got only %d non-uniform pixels", ts, nonUniform)
		}
	}
}

