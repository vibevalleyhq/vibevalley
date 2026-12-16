package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// TaskMark paints a single check inside a 16 pt square. The parent owns
// input and accessibility so a whole row and a standalone toggle can share it.
func TaskMark(p Palette, checked bool) {
	fill, edge := style.Transparent, p.Muted.Alpha(.76)
	if checked {
		fill, edge = p.Accent, p.Accent
	}
	myui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true),
		style.Radius(DefaultRadii.SM), style.BorderWidth(1), style.BorderColor(edge),
		style.Align(style.Center), style.Justify(style.Center), style.Background(fill)).Children(func() {
		if checked {
			Icon("ticked", 13, p.OnAccent)
		}
	})
}
