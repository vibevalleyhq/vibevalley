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

	sceneSrc := `import { scene, Layout, Rect, Txt, Line, createRef } from "vv:motion/2d"

function Badge(props: { label: string }) {
  return (
    <Rect id="badge" width={260} height={54} radius={16} fill="#2563eb" padding={[10, 20]} layout>
      <Txt text={props.label} fontSize={22} fill="#ffffff" />
    </Rect>
  )
}

export default scene({ name: "intro", seconds: 4.0 }, ({ view, timeline: tl }) => {
  view.fill("#0e1015")
  const cardRef = createRef<Rect>()
  const lineRef = createRef<Line>()

  view.add(
    <Layout width={1920} height={1080} padding={80} gap={48} direction="row" alignItems="center" justifyContent="center" layout>
      <Rect id="hero-card" ref={cardRef} width={820} height={640} radius={24} padding={40} fill="#161b24" stroke="#334155" lineWidth={2} opacity={0} y={40} layout>
        <Badge label="Direct TSX · moejs" />
      </Rect>
      <Line
        id="arrow"
        ref={lineRef}
        stroke="#60a5fa"
        lineWidth={6}
        end={0}
        endArrow
        points={[[-100, 0], [100, 0]]}
      />
    </Layout>
  )

  tl.to(cardRef(), { opacity: 1, y: 0 }, { dur: 0.6, ease: "outCubic" })
    .to(lineRef(), { end: 1 }, { dur: 0.6, ease: "outCubic" })
    .wait(0.8)
})
`
	projectSrc := `import { makeProject } from "vv:motion"
import intro from "./scenes/intro.tsx"

export default makeProject({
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

	// RenderStill smoke verification (real mygo GPU/software canvas)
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

func TestReactiveScene2DAndBuiltinShadersCompile(t *testing.T) {
	if _, err := getVVScene2DModule(); err != nil {
		t.Fatalf("getVVScene2DModule failed: %v", err)
	}
	if _, _, err := getBuiltinShaders(); err != nil {
		t.Fatalf("getBuiltinShaders failed: %v", err)
	}
}

func TestDeclarativeJSXNoDuplication(t *testing.T) {
	src := `
import { defineProject, scene, Col, Row, Rect, Txt } from "vv:motion";
const sc = scene({ name: "nodup", duration: 2 }, ({ stage }) => {
  stage.add(
    <Col width={1920} height={1080}>
      <Rect id="card" width={800} height={400}>
        <Row gap={20}>
          <Txt text="A" />
          <Txt text="B" />
        </Row>
      </Rect>
    </Col>
  );
});
export default defineProject({ title: "NoDup", scenes: [sc] });
`
	proj, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatalf("CompileProjectSource: %v", err)
	}
	defer proj.Close()
	card := proj.Scenes[0].NodeByID["card"]
	if card == nil {
		t.Fatalf("missing card node")
	}
	if len(card.Children) != 1 {
		t.Fatalf("expected card to have 1 child (Row), got %d", len(card.Children))
	}
	row := card.Children[0]
	if len(row.Children) != 2 {
		t.Fatalf("expected row to have 2 children (Txt A, B), got %d", len(row.Children))
	}
}
