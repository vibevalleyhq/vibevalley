package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// TaskMark paints a single check inside a 16 pt square. The parent owns
// input and accessibility so a whole row and a standalone toggle can share it.
func TaskMark(p Palette, checked bool) {
	fill, edge := style.Transparent, p.LineStrong
	if checked {
		fill, edge = p.OkSoft, p.Accent.Alpha(0.45)
	}
	myui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true),
		style.Radius(DefaultRadii.SM), style.BorderWidth(1), style.BorderColor(edge),
		style.Align(style.Center), style.Justify(style.Center), style.Background(fill)).Children(func() {
		if checked {
			IconWithOptions("check", IconOptions{Size: 11, Color: p.OkInk, Still: true})
		}
	})
}
