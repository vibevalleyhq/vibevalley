package pele

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func buildBenchFlowchart30Nodes() string {
	var sb strings.Builder
	sb.WriteString("flowchart TD\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&sb, "  N%d[Stage %d Processor]\n", i, i)
	}
	for i := 1; i < 30; i++ {
		fmt.Fprintf(&sb, "  N%d --> N%d\n", i, i+1)
		if i+3 <= 30 && i%3 == 0 {
			fmt.Fprintf(&sb, "  N%d -.->|async| N%d\n", i, i+3)
		}
	}
	return sb.String()
}

func BenchmarkPeleRenderFull30Nodes(b *testing.B) {
	src := buildBenchFlowchart30Nodes()
	opts := RenderOptions{}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		res, perr := Render(src, opts)
		if perr != nil || res == nil {
			b.Fatalf("Render failed: %v", perr)
		}
	}
}

func BenchmarkPeleRenderResultPaint30Nodes(b *testing.B) {
	src := buildBenchFlowchart30Nodes()
	res, perr := Render(src, RenderOptions{})
	if perr != nil || res == nil {
		b.Fatalf("Render failed: %v", perr)
	}
	frameSig := ui.NewSignal(0)
	var drawCount int

	tester := ui.NewTester(func() {
		ui.Dynamic(func() {
			_ = frameSig.Get()
			ui.Box().
				Style(style.Width(style.Px(960)), style.Height(style.Px(640))).
				Draw(func(p *ui.Painter, bounds ui.Rect) {
					drawCount++
					res.Paint(p, bounds, PaintOptions{})
				})
		})
	}, 960, 640)

	tester.Frame()
	frameSig.Set(1)
	tester.Frame()
	if drawCount < 2 {
		b.Fatalf("expected Draw to execute on each frame bump, got drawCount=%d", drawCount)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 2; b.Loop(); i++ {
		frameSig.Set(i)
		tester.Frame()
	}
}
