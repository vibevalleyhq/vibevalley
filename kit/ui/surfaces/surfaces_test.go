package surfaces_test

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/kit/termvt"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
)

type fakeTermBackend struct {
	snap    surfaces.TerminalSnapshot
	written bytes.Buffer
	cols    int
	rows    int
}

func (b *fakeTermBackend) Snapshot() surfaces.TerminalSnapshot { return b.snap }
func (b *fakeTermBackend) WriteInput(data []byte) error {
	b.written.Write(data)
	return nil
}
func (b *fakeTermBackend) Resize(cols, rows int) error {
	b.cols = cols
	b.rows = rows
	return nil
}

func TestTerminalSurfaceBatchingAndIME(t *testing.T) {
	p := components.DarkPalette
	cols, rows := 20, 4
	cells := make([]surfaces.TerminalCell, cols*rows)
	line := "echo hello"
	for i, r := range line {
		cells[i] = surfaces.TerminalCell{
			Text:  string(r),
			FG:    p.Terminal.ANSI[2],
			HasFG: true,
		}
	}
	snap := surfaces.TerminalSnapshot{
		Cols:       cols,
		Rows:       rows,
		Cells:      cells,
		CursorRow:  0,
		CursorCol:  len(line),
		CursorShow: true,
	}

	runs := surfaces.BatchRowRuns(snap, 0, p.Terminal)
	if len(runs) != 2 {
		t.Fatalf("expected 2 batched runs, got %d: %+v", len(runs), runs)
	}
	if runs[0].Text != "echo hello" || runs[0].Span != 10 {
		t.Fatalf("unexpected first run: %+v", runs[0])
	}

	backend := &fakeTermBackend{snap: snap}
	st := surfaces.NewTerminalSurfaceState()
	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Box().Style(style.Width(320), style.Height(120)).Children(func() {
			surfaces.TerminalSurface(p, st, backend)
		})
	}, 320, 120)

	tester.Frame()
	if backend.cols <= 0 || backend.rows <= 0 {
		t.Fatalf("expected terminal auto-resize on layout, got cols=%d rows=%d", backend.cols, backend.rows)
	}

	if err := tester.Click("terminal-surface"); err != nil {
		t.Fatalf("focus terminal-surface: %v", err)
	}
	tester.Compose("zhong", 5)
	if st.Preedit() != "zhong" {
		t.Fatalf("expected preedit 'zhong', got %q", st.Preedit())
	}
	tester.Type("中文")
	if st.Preedit() != "" {
		t.Fatalf("expected preedit cleared after commit, got %q", st.Preedit())
	}
	if got := backend.written.String(); got != "中文" {
		t.Fatalf("expected PTY to receive '中文', got %q", got)
	}

	if seq := surfaces.EncodeTerminalKey(myui.KeyC, myui.Ctrl); !bytes.Equal(seq, []byte{3}) {
		t.Fatalf("expected Ctrl+C => 0x03, got %x", seq)
	}
	if seq := surfaces.EncodeTerminalKey(myui.KeyUp, 0); string(seq) != "\x1b[A" {
		t.Fatalf("expected Up => ESC[A, got %q", string(seq))
	}
}

func TestViewerSurfaceModes(t *testing.T) {
	p := components.LightPalette
	st := surfaces.NewViewerSurfaceState(surfaces.ViewerSource)
	copied := ""
	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Box().Style(style.Width(640), style.Height(400)).Children(func() {
			surfaces.ViewerSurface(p, st, surfaces.ViewerSurfaceOptions{
				FilePath:   "README.md",
				Language:   "md",
				Content:    "# Hello\n\nUpdated line",
				OldContent: "# Hello\n\nOld line",
				Width:      620,
				OnCopy:     func(s string) { copied = s },
			})
		})
	}, 640, 400)

	tester.Frame()
	if err := tester.Click("Diff view"); err != nil {
		t.Fatalf("click Diff view: %v", err)
	}
	if st.Mode.Get() != surfaces.ViewerDiff {
		t.Fatalf("expected ViewerDiff mode")
	}
	if err := tester.Click("Markdown preview"); err != nil {
		t.Fatalf("click Markdown preview: %v", err)
	}
	if st.Mode.Get() != surfaces.ViewerMarkdown {
		t.Fatalf("expected ViewerMarkdown mode")
	}
	if err := tester.Click("Copy content"); err != nil {
		t.Fatalf("click Copy content: %v", err)
	}
	if copied != "# Hello\n\nUpdated line" {
		t.Fatalf("unexpected copied content: %q", copied)
	}
}

const pixelTestShader = `package main

func Fragment(dst vec4, pos vec2) vec4 {
	return image0At(pos)
}
`

func TestHostSurfacesCameraAndPixelShader(t *testing.T) {
	p := components.DarkPalette
	cam := surfaces.DefaultCameraState()
	cam.ZoomAt(100, 100, 2.0)
	wx, wy := cam.ScreenToWorld(100, 100)
	if wx != 100 || wy != 100 {
		t.Fatalf("expected anchor point invariant at (100,100), got (%v,%v)", wx, wy)
	}

	compiled, err := shader.Compile(pixelTestShader)
	if err != nil {
		t.Fatalf("compile pixel shader: %v", err)
	}
	pxState := surfaces.NewPixelHostState(64, 64)
	drewWB := false
	drewPixel := false

	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Row().Style(style.Width(400), style.Height(200)).Children(func() {
			surfaces.WhiteboardHost(p, &cam, func(painter *myui.Painter, r myui.Rect, _ surfaces.CameraState) {
				drewWB = true
				painter.Fill(myui.Rect{X: r.X + 10, Y: r.Y + 10, W: 40, H: 40}, p.Accent, 4)
			}, nil)
			surfaces.PixelHost(p, surfaces.PixelHostOptions{
				State:  pxState,
				Shader: compiled,
				RenderOffscreen: func(cp *myui.Painter) {
					drewPixel = true
					cp.Fill(myui.Rect{W: 64, H: 64}, p.Leaf, 0)
				},
			})
		})
	}, 400, 200)

	tester.Frame()
	if !drewWB || !drewPixel {
		t.Fatalf("expected both whiteboard and pixel hosts to draw: wb=%v pixel=%v", drewWB, drewPixel)
	}
}

func TestSnapshotFromTermVTBridge(t *testing.T) {
	size := termvt.TermSize{Cols: 30, Rows: 4}
	eng := termvt.NewTermEngine(size, 64)
	eng.FeedBytes([]byte("\x1b[1;32mhi\x1b[0m 世界"))
	builder := termvt.NewBuilder()
	frame := builder.Build(eng, surfaces.TermVTTheme(components.DarkPalette.Terminal))
	vtSnap := &termvt.Snapshot{
		Size:   size,
		Rows:   frame.Rows,
		Cursor: frame.Cursor,
	}
	snap := surfaces.SnapshotFromTermVT(vtSnap, "/tmp")
	if snap.Cols != 30 || snap.Rows != 4 || snap.CWD != "/tmp" {
		t.Fatalf("unexpected converted snapshot dims: %dx%d cwd=%q", snap.Cols, snap.Rows, snap.CWD)
	}
	runs := surfaces.BatchRowRuns(snap, 0, components.DarkPalette.Terminal)
	if len(runs) == 0 {
		t.Fatalf("expected non-empty batched runs from real TermEngine snapshot")
	}
	foundHi := false
	for _, run := range runs {
		if run.Text == "hi" && run.Attrs&surfaces.TermAttrBold != 0 {
			foundHi = true
		}
	}
	if !foundHi {
		t.Fatalf("expected bold 'hi' run in %+v", runs)
	}
}
