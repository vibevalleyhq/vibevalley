package design_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestViewerSurfaceModes(t *testing.T) {
	p := design.LightPalette
	st := design.NewViewerSurfaceState(design.ViewerSource)
	copied := ""
	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Box().Style(style.Width(640), style.Height(400)).Children(func() {
			design.ViewerSurface(p, st, design.ViewerSurfaceOptions{
				FilePath:   "README.md",
				Language:   "md",
				Content:    "# Hello\n\nUpdated line",
				OldContent: "# Hello\n\nOld line",
				Width:      620,
				OnCopy:     func(s string) { copied = s },
			})
		})
	}, 640, 400)
	defer tester.Close()

	tester.Frame()
	if err := tester.Click("Diff view"); err != nil {
		t.Fatalf("click Diff view: %v", err)
	}
	if st.Mode.Get() != design.ViewerDiff {
		t.Fatalf("expected ViewerDiff mode")
	}
	if err := tester.Click("Markdown preview"); err != nil {
		t.Fatalf("click Markdown preview: %v", err)
	}
	if st.Mode.Get() != design.ViewerMarkdown {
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
	p := design.DarkPalette
	cam := design.DefaultCameraState()
	cam.ZoomAt(100, 100, 2.0)
	wx, wy := cam.ScreenToWorld(100, 100)
	if wx != 100 || wy != 100 {
		t.Fatalf("expected anchor point invariant at (100,100), got (%v,%v)", wx, wy)
	}

	compiled, err := shader.Compile(pixelTestShader)
	if err != nil {
		t.Fatalf("compile pixel shader: %v", err)
	}
	pxState := design.NewPixelHostState(64, 64)
	drewWB := false
	drewPixel := false

	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Width(400), style.Height(200)).Children(func() {
			design.WhiteboardHost(p, &cam, func(painter *myui.Painter, r myui.Rect, _ design.CameraState) {
				drewWB = true
				painter.Fill(myui.Rect{X: r.X + 10, Y: r.Y + 10, W: 40, H: 40}, p.Accent, 4)
			}, nil)
			design.PixelHost(p, design.PixelHostOptions{
				State:  pxState,
				Shader: compiled,
				RenderOffscreen: func(cp *myui.Painter) {
					drewPixel = true
					cp.Fill(myui.Rect{W: 64, H: 64}, p.Leaf, 0)
				},
			})
		})
	}, 400, 200)
	defer tester.Close()

	tester.Frame()
	if !drewWB || !drewPixel {
		t.Fatalf("expected both whiteboard and pixel hosts to draw: wb=%v pixel=%v", drewWB, drewPixel)
	}
}
