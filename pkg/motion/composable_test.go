package motion

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hasNonUniformPixels(img *image.RGBA) bool {
	if img == nil || len(img.Pix) < 8 {
		return false
	}
	r0, g0, b0, a0 := img.Pix[0], img.Pix[1], img.Pix[2], img.Pix[3]
	for i := 4; i+3 < len(img.Pix); i += 4 {
		if img.Pix[i] != r0 || img.Pix[i+1] != g0 || img.Pix[i+2] != b0 || img.Pix[i+3] != a0 {
			return true
		}
	}
	return false
}

func TestKitHasZeroPrivateHostCalls(t *testing.T) {
	fullKit := sdkKitSource()
	if strings.Contains(fullKit, "__vv") {
		t.Fatalf("sdk/kit*.ts must be 100%% pure userland TSX with zero __vv host identifiers")
	}
	if !strings.Contains(fullKit, `from "vv:motion"`) {
		t.Fatalf("sdk/kit.ts should import from vv:motion")
	}
	for _, forbidden := range []string{`vv:motion/2d`, `vv:motion/draw`, `vv:motion/3d`, `vv:motion/gpu`, `vv:motion/_`} {
		if strings.Contains(fullKit, forbidden) {
			t.Fatalf("sdk/kit*.ts must only import vv:motion, found %q", forbidden)
		}
	}
}

func TestMotionRejectsLegacyAndInternalImports(t *testing.T) {
	for _, badSpec := range []string{
		"vv:motion/2d",
		"vv:motion/draw",
		"vv:motion/3d",
		"vv:motion/gpu",
		"vv:motion/hand",
		"vv:motion/film",
		"vv:motion/_scene2d",
		"vv:motion/_jsx",
		"@vv/motion",
	} {
		src := `import * as x from "` + badSpec + `"; export default x;`
		_, err := CompileProjectSource(context.Background(), t.TempDir(), "project.tsx", src)
		if err == nil {
			t.Fatalf("expected import %q to be rejected, but compile succeeded", badSpec)
		}
	}
}

func TestMotionCoreComposablePrimitives(t *testing.T) {
	requireMotionHardwareTest(t)
	src := `
import {
  defineMotion, scene, val, at, springAt, ease,
  Box, Text, Vector, Canvas, Shader, World3D, Group3D, Mesh3D, Light3D,
  fx, grad, geo, mat, svgPath,
} from "vv:motion";

const plasmaMSL = ` + "`" + `
float4 shade(PassIn in, Uniforms u) {
  float wave = 0.5f + 0.5f * sin(in.uv.x * 8.0f + u.u_time * 3.0f);
  return float4(0.15f, 0.35f + 0.4f * wave, 0.85f, 1.0f);
}
` + "`" + `;

const hero = scene("hero", { duration: 4 }, ({ tl }) => {
  const op = val(0);
  const shift = val(40);
  const items = [val(0), val(0), val(0)];

  tl.cue("enter")
    .to(op, 1, { dur: 0.6, ease: ease.outCubic })
    .to(shift, 0, { dur: 0.6, ease: ease.outCubic }, "<")
    .stagger(items, (s) => { tl.to(s, 1, 0.4); }, 0.1, "enter+0.2");

  const label = op.map((v: number) => "Opacity " + Math.round(v * 100) + "%");

  return (
    <Box dir="col" w={1280} h={720} pad={40} gap={24} align="center" justify="center"
         fill={grad.linear(135, [[0, "#0B1120"], [1, "#1E293B"]])}>
      <Box dir="row" gap={20} align="center" opacity={op} y={shift}
           effect={[fx.paper("warm"), fx.grain(0.04), fx.shadow({ blur: 16 })]}>
        <Text size={42} weight={800} color="#F8FAFC">{label}</Text>
        <Vector d="M -80 0 L 80 0" stroke="#38BDF8" width={5} trim={() => [0, at(0, 1.2, ease.outExpo)]} />
      </Box>

      <Box dir="row" gap={20} w={1100} h={280} align="center" justify="center">
        <Canvas w={320} h={240} draw={(g: any, time: number) => {
          g.fill(svgPath("M 20 20 L 300 20 L 300 220 L 20 220 Z"), "#0F172A");
          g.stroke(svgPath("M 40 120 Q 160 20 280 120"), "#38BDF8", { lineWidth: 4 });
          g.text("t=" + time.toFixed(1), 40, 180, { fill: "#E2E8F0", font: "600 22px Inter" });
        }} />

        <Shader w={320} h={240} source={plasmaMSL} uniforms={{ u_time: () => at(0, 4) * 4 }} />

        <World3D w={320} h={240} env="studio" camera={{ pos: [0, 1.5, 4], target: [0, 0, 0], fov: 40 }}>
          <Light3D kind="directional" pos={[4, 6, 5]} color="#FFFFFF" intensity={2.0} />
          <Group3D rot={() => [0.2, at(0, 4) * 3.14, 0]}>
            <Mesh3D geo={geo.box(1.2, 1.2, 1.2)} mat={mat.physical({ color: "#38BDF8", roughness: 0.25 })} />
          </Group3D>
        </World3D>
      </Box>

      <Box pos="absolute" w={240} h={240} x={420} y={-200}
           fill="#F59E0B"
           opacity={() => springAt(0.1)}
           effect={[fx.blur(3)]}
           mask={<Vector circle={90} fill="#FFFFFF" />}
           blend="screen" />
    </Box>
  );
});

export default defineMotion({ width: 1280, height: 720, fps: 30, scenes: [hero] });
`

	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource(core): %v", err)
	}
	defer proj.Close()

	if proj.Stage.Width != 1280 || proj.Stage.Height != 720 || proj.Stage.FPS != 30 {
		t.Fatalf("unexpected stage: %+v", proj.Stage)
	}
	for _, ts := range []float64{0.0, 1.0, 2.5} {
		img, err := proj.RenderStill(ts, 640, 360)
		if err != nil {
			t.Fatalf("RenderStill(%.2f): %v", ts, err)
		}
		if !hasNonUniformPixels(img) {
			t.Fatalf("RenderStill(%.2f) produced uniform blank frame", ts)
		}
	}
}

func TestKitAllBatteryPacks(t *testing.T) {
	src := `
import { Box, at, ease, fx } from "vv:motion";
import {
  story, WindowFrame, CodeView, Camera2D,
  RoughBox, WriteOn, NumberTicker, LineChart, BarGroup, Callout,
} from "vv:motion/kit";

export default story({
  width: 1280,
  height: 720,
  fps: 30,
  background: "#0B0F17",
  voice: [
    { from: 0.1, to: 1.8, text: "Pure userland vv:motion/kit" },
    { from: 2.0, to: 3.8, text: "Composable charts, code, and camera" },
  ],
  shots: [
    {
      id: "code-and-sketch",
      duration: 2.0,
      render: () => (
        <Camera2D x={0} y={0} zoom={() => 1 + at(0, 2) * 0.04} effect={[fx.vignette(0.2)]}>
          <Box dir="row" w={1280} h={720} gap={32} align="center" justify="center">
            <WindowFrame title="hello.ts" w={560} h={340}>
              <CodeView lang="ts" focus={[1, 2]} code={"const speed = 100;\nexport function run() { return speed; }"} />
            </WindowFrame>
            <RoughBox w={320} h={200} fill="rgba(245,158,11,0.12)" stroke="#F59E0B">
              <WriteOn d="M -90 20 Q 0 -40 90 20" start={0.1} end={1.2} stroke="#F59E0B" width={4} />
            </RoughBox>
          </Box>
        </Camera2D>
      ),
    },
    {
      id: "charts-and-hud",
      duration: 2.0,
      render: () => (
        <Box dir="col" w={1280} h={720} gap={24} align="center" justify="center">
          <NumberTicker value={() => at(0, 1.5, ease.outCubic) * 99.4} decimals={1} suffix="%" />
          <Box dir="row" gap={40} align="center">
            <LineChart data={[12, 28, 22, 48, 64, 88]} w={420} h={200} progress={() => at(0, 1.4)} />
            <BarGroup
              w={420} h={200}
              progress={() => at(0.1, 1.5)}
              data={[
                { label: "Core", value: 18, color: "#38BDF8" },
                { label: "Kit", value: 5, color: "#A78BFA" },
                { label: "3D", value: 9, color: "#34D399" },
              ]}
            />
          </Box>
          <Callout from={[-40, 20]} to={[100, -40]} label="60fps GPU" progress={() => at(0.2, 1.0)} />
        </Box>
      ),
    },
  ],
});
`

	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource(kit): %v", err)
	}
	defer proj.Close()

	if len(proj.Scenes) != 2 {
		t.Fatalf("expected 2 story scenes, got %d", len(proj.Scenes))
	}
	for _, ts := range []float64{0.8, 2.8} {
		img, err := proj.RenderStill(ts, 640, 360)
		if err != nil {
			t.Fatalf("RenderStill(%.2f): %v", ts, err)
		}
		if !hasNonUniformPixels(img) {
			t.Fatalf("RenderStill(%.2f) produced uniform blank frame", ts)
		}
	}
}

func TestShowcaseProjectsInMoviesVibeValley(t *testing.T) {
	requireMotionHardwareTest(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	root := filepath.Join(home, "Movies", "VibeValley")
	if _, err := os.Stat(root); err != nil {
		t.Skip("local Movies/VibeValley showcase directory not present")
	}
	for _, name := range []string{"P067-vibevalley-workbench", "P932-asset-code"} {
		dir := filepath.Join(root, name)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		proj, err := OpenProject(dir)
		if err != nil {
			t.Fatalf("OpenProject(%s): %v", name, err)
		}
		sampleT := proj.PosterTime
		if sampleT <= 0 {
			sampleT = 1.0
		}
		img, err := proj.RenderStill(sampleT, 320, 180)
		proj.Close()
		if err != nil {
			t.Fatalf("RenderStill(%s): %v", name, err)
		}
		if !hasNonUniformPixels(img) {
			t.Fatalf("RenderStill(%s) produced blank frame", name)
		}
	}
}
