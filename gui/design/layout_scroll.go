package design

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// PersistentScroll mounts a retained ScrollContainer tracked by state so
// fine-grained reactive regions inside body update without resetting scroll.
func PersistentScroll(p Palette, state *myui.ScrollState, body func()) myui.Element {
	sv := ScrollContainer(p, body)
	if state != nil {
		sv.TrackScroll(state)
	}
	return sv.Style(
		style.Grow(1),
		style.MinHeight(0),
		style.MinWidth(0),
		style.Width(style.Percent(100)),
		style.Height(style.Percent(100)),
	)
}
