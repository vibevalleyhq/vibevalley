package layouts

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// PersistentScroll mounts ScrollContainer outside myui.Dynamic and tracks
// scroll position in state so reactive updates inside body never reset scroll.
func PersistentScroll(p design.Palette, state *myui.ScrollState, body func()) myui.Element {
	sv := components.ScrollContainer(p, func() {
		myui.Dynamic(body)
	})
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
