package canvas

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func buildBenchCanvas400Nodes600Edges() *Canvas {
	c := &Canvas{
		Nodes: make([]Node, 0, 400),
		Edges: make([]Edge, 0, 600),
	}
	for i := range 400 {
		col := i % 20
		row := i / 20
		id := NodeID(fmt.Sprintf("n%d", i))
		bounds := NodeBounds{
			X:      int64(col * 280),
			Y:      int64(row * 180),
			Width:  220,
			Height: 120,
		}
		c.Nodes = append(c.Nodes, NewTextNode(id, bounds, fmt.Sprintf("## Node %d\nPayload summary line for node %d", i, i)))
	}
	for i := range 600 {
		from := NodeID(fmt.Sprintf("n%d", i%400))
		to := NodeID(fmt.Sprintf("n%d", (i*7+13)%400))
		if from == to {
			to = NodeID(fmt.Sprintf("n%d", (i+1)%400))
		}
		c.Edges = append(c.Edges, NewEdge(EdgeID(fmt.Sprintf("e%d", i)), from, to))
	}
	return c
}

func BenchmarkCanvasPaintWorld400Nodes600Edges(b *testing.B) {
	c := buildBenchCanvas400Nodes600Edges()
	opts := DefaultRenderOptions()
	frameSig := ui.NewSignal(0)
	var drawCount int

	tester := ui.NewTester(func() {
		ui.Dynamic(func() {
			_ = frameSig.Get()
			ui.Box().
				Style(style.Width(style.Px(1280)), style.Height(style.Px(800))).
				Draw(func(p *ui.Painter, bounds ui.Rect) {
					drawCount++
					PaintWorld(p, c, &opts, 0, 0, 0.5, bounds)
				})
		})
	}, 1280, 800)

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
