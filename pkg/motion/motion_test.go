package motion

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenMultiFileTSXProjectEvalAndRenderStill(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "scenes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteEnvDTS(dir); err != nil {
		t.Fatalf("WriteEnvDTS: %v", err)
	}

	sceneSrc := `import { scene, Box, Text, Vector, ref } from "vv:motion"

function Badge(props: { label: string }) {
  return (
    <Box id="badge" w={260} h={54} radius={16} fill="#2563eb" pad={[10, 20]} align="center" justify="center">
      <Text size={22} color="#ffffff">{props.label}</Text>
    </Box>
  )
}

export default scene("intro", { duration: 4.0 }, ({ tl }) => {
  const cardRef = ref()
  const lineRef = ref()

  tl.to(cardRef, { opacity: 1, y: 0 }, { dur: 0.6, ease: "outCubic" })
    .to(lineRef, { end: 1 }, { dur: 0.6, ease: "outCubic" })
    .wait(0.8)

  return (
    <Box dir="row" w={1920} h={1080} pad={80} gap={48} align="center" justify="center">
      <Box id="hero-card" ref={cardRef} dir="col" w={820} h={640} radius={24} pad={40} fill="#161b24" stroke="#334155" lineWidth={2} opacity={0} y={40}>
        <Badge label="Direct TSX · moejs" />
      </Box>
      <Vector
        id="arrow"
        ref={lineRef}
        stroke="#60a5fa"
        width={6}
        trim={[0, 0]}
        endArrow
        points={[[-100, 0], [100, 0]]}
      />
    </Box>
  )
})
`
	projectSrc := `import { defineMotion } from "vv:motion"
import intro from "./scenes/intro.tsx"

export default defineMotion({
  title: "Direct TSX Test",
  fps: 60,
  background: "#0e1015",
  scenes: [intro],
})
`
	if err := os.WriteFile(filepath.Join(dir, "scenes", "intro.tsx"), []byte(sceneSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "project.tsx"), []byte(projectSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	proj, err := OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	defer proj.Close()

	if proj.Stage.Width != 1920 || proj.Stage.Height != 1080 || proj.Stage.FPS != 60 {
		t.Fatalf("unexpected stage: %+v", proj.Stage)
	}
	if len(proj.Scenes) != 1 || proj.Scenes[0].Name != "intro" {
		t.Fatalf("unexpected scenes: %+v", proj.Scenes)
	}
	if len(proj.OutlineAt(1.0)) == 0 {
		t.Fatalf("expected non-empty OutlineAt(1.0)")
	}

	img, err := proj.RenderStill(1.0, 320, 180)
	if err != nil {
		t.Fatalf("RenderStill: %v", err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 180 {
		t.Fatalf("unexpected still dims: %v", img.Bounds())
	}
	nonBG := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != img.Pix[0] || img.Pix[i+1] != img.Pix[1] || img.Pix[i+2] != img.Pix[2] {
			nonBG++
		}
	}
	if nonBG < 200 {
		t.Fatalf("expected rendered scene content pixels, got only %d non-background pixels", nonBG)
	}
}

func TestJailedImporterBlocksPathEscape(t *testing.T) {
	dir := t.TempDir()
	badSrc := `import secret from "../../etc/passwd"; export default secret;`
	_, err := CompileProjectSource(context.Background(), dir, "project.tsx", badSrc)
	if err == nil || !strings.Contains(err.Error(), "escapes project root") {
		t.Fatalf("expected path escape error, got %v", err)
	}
}

func TestBuiltinModulesAndShadersCompile(t *testing.T) {
	if _, err := resolveBuiltinModule("vv:motion", false); err != nil {
		t.Fatalf("resolveBuiltinModule(vv:motion) failed: %v", err)
	}
	if _, err := resolveBuiltinModule("vv:motion/kit", false); err != nil {
		t.Fatalf("resolveBuiltinModule(vv:motion/kit) failed: %v", err)
	}
	if _, _, err := getBuiltinShaders(); err != nil {
		t.Fatalf("getBuiltinShaders failed: %v", err)
	}
}

func TestDeclarativeJSXNoDuplication(t *testing.T) {
	src := `
import { defineMotion, scene, Box, Text } from "vv:motion";
const sc = scene("nodup", { duration: 2 }, () => (
  <Box dir="col" w={1920} h={1080} align="center" justify="center">
    <Box id="card" dir="row" w={800} h={400} gap={20}>
      <Text id="txt-a">A</Text>
      <Text id="txt-b">B</Text>
    </Box>
  </Box>
));
export default defineMotion({ title: "NoDup", scenes: [sc] });
`
	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource: %v", err)
	}
	defer proj.Close()
	items := proj.OutlineAt(0.5)
	seen := map[string]int{}
	for _, it := range items {
		seen[it.ID]++
	}
	if seen["card"] != 1 || seen["txt-a"] != 1 || seen["txt-b"] != 1 {
		t.Fatalf("unexpected outline counts: %+v", seen)
	}
}
