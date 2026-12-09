package design

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// ProgressDial renders a label-less circular pie progress glyph of the given edge size:
// a faint ring with a filled wedge covering ratio (0..1) clockwise from 12 o'clock.
func ProgressDial(ratio, size float32, color style.Color) myui.Element {
	if size <= 0 {
		size = 14
	}
	ratio = min(max(ratio, 0), 1)
	return myui.Box().Role(myui.RoleProgress).Style(style.Width(size), style.Height(size), style.NoShrink(true)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
			outer := min(r.W, r.H)*0.5 - 0.75
			var ring myui.Path
			ring.Circle(cx, cy, outer)
			pt.StrokePath(&ring, 1.3, color.Alpha(0.3))
			switch {
			case ratio >= 0.999:
				var full myui.Path
				full.Circle(cx, cy, outer-1.6)
				pt.FillPath(&full, color)
			case ratio > 0:
				inner := outer - 1.6
				steps := max(6, int(ratio*28))
				var wedge myui.Path
				wedge.MoveTo(cx, cy)
				for i := 0; i <= steps; i++ {
					a := -math.Pi/2 + 2*math.Pi*float64(ratio)*float64(i)/float64(steps)
					wedge.LineTo(cx+inner*float32(math.Cos(a)), cy+inner*float32(math.Sin(a)))
				}
				wedge.Close()
				pt.FillPath(&wedge, color)
			}
		})
}
