package chat

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// agentFlowPen builds a path in a 16×16 design grid scaled to the painted box; flip mirrors it vertically.
type agentFlowPen struct {
	path   myui.Path
	ox, oy float32
	s      float32
	flip   bool
}

func (g *agentFlowPen) pt(x, y float32) (float32, float32) {
	if g.flip {
		y = 16 - y
	}
	return g.ox + x*g.s, g.oy + y*g.s
}

func (g *agentFlowPen) Move(x, y float32) *agentFlowPen {
	px, py := g.pt(x, y)
	g.path.MoveTo(px, py)
	return g
}

func (g *agentFlowPen) Line(x, y float32) *agentFlowPen {
	px, py := g.pt(x, y)
	g.path.LineTo(px, py)
	return g
}

func (g *agentFlowPen) Quad(cx, cy, x, y float32) *agentFlowPen {
	ax, ay := g.pt(cx, cy)
	bx, by := g.pt(x, y)
	g.path.QuadTo(ax, ay, bx, by)
	return g
}

// agentFlowGlyph draws one of flag, thumbUp, thumbDown, mic, micOff on a size×size box; filled adds a soft body tint.
func agentFlowGlyph(kind string, size float32, c style.Color, filled bool) myui.Element {
	return myui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		s := min(r.W, r.H) / 16
		pen := func() *agentFlowPen {
			g := &agentFlowPen{ox: r.X + (r.W-16*s)/2, oy: r.Y + (r.H-16*s)/2, s: s, flip: kind == "thumbDown"}
			g.path.Cap(myui.RoundCap).Join(myui.RoundJoin)
			return g
		}
		stroke := func(g *agentFlowPen, tint bool) {
			if tint {
				pt.FillPath(&g.path, c.Alpha(0.3))
			}
			pt.StrokePath(&g.path, 1.3, c)
		}
		switch kind {
		case "flag":
			pole := pen().Move(4, 14).Line(4, 2)
			stroke(pole, false)
			stroke(pen().Move(4, 3).Line(13, 3).Line(10.5, 6.2).Line(13, 9.4).Line(4, 9.4), true)
		case "mic", "micOff":
			capsule := pen().Move(6, 4).Quad(6, 1.5, 8, 1.5).Quad(10, 1.5, 10, 4).Line(10, 6.5).Quad(10, 9, 8, 9).Quad(6, 9, 6, 6.5).Line(6, 4)
			stroke(capsule, filled || kind == "micOff")
			stand := pen().Move(3.5, 7.5).Quad(3.5, 12, 8, 12).Quad(12.5, 12, 12.5, 7.5).Move(8, 12).Line(8, 14.5).Move(5.5, 14.5).Line(10.5, 14.5)
			stroke(stand, false)
			if kind == "micOff" {
				pt.StrokePath(&pen().Move(2.5, 2.5).Line(13.5, 13.5).path, 1.6, c)
			}
		default:
			thumb := pen().Move(5.5, 7).Line(8, 2.5).Quad(9.6, 2.5, 9.6, 4.2).Line(9.1, 6.4).Line(12.4, 6.4).Quad(13.9, 6.4, 13.7, 7.8).Line(13, 12.2).Quad(12.8, 13.5, 11.6, 13.5).Line(5.5, 13.5).Line(5.5, 7)
			stroke(thumb, filled)
			stroke(pen().Move(2.2, 7).Line(5.5, 7).Line(5.5, 13.5).Line(2.2, 13.5).Line(2.2, 7), filled)
		}
	})
}
