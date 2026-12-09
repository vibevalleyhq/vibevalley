package layouts

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ClampFloat32 bounds v to the inclusive range [lo, hi].
func ClampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// CollapsibleResizeDivider renders a 1px hairline with a 6px hit target that
// drags widthSig horizontally and double-clicks back to resetW.
func CollapsibleResizeDivider(
	p design.Palette,
	widthSig *myui.Signal[float32],
	minW, maxW, resetW float32,
	secondPane bool,
) {
	hovered := myui.NewSignal(false)
	dragging := false
	var dragFrom, dragStartX float32

	myui.Box().
		Style(
			style.Position(style.Relative),
			style.Width(1),
			style.Height(style.Percent(100)),
			style.NoShrink(true),
			style.Background(func() style.Color {
				if hovered.Get() {
					return p.Accent
				}
				return p.Line
			}),
		).
		Children(func() {
			myui.Box().
				Label("Divider").
				Style(
					style.Position(style.Absolute),
					style.Left(-3),
					style.Width(6),
					style.Top(0),
					style.Bottom(0),
					style.ZIndex(5),
					style.Cursor(style.CursorResizeEW),
				).
				OnHover(func(in bool) {
					hovered.Set(in)
				}).
				OnPointer(func(ev myui.PointerEvent) {
					if widthSig == nil {
						return
					}
					if ev.Button != 0 && (ev.Kind == myui.PointerPress || ev.Kind == myui.PointerMove) {
						return
					}
					switch ev.Kind {
					case myui.PointerPress:
						if ev.Clicks == 2 {
							widthSig.Set(resetW)
							dragging = false
							return
						}
						dragFrom = ClampFloat32(widthSig.Peek(), minW, maxW)
						dragStartX = ev.Window.X
						dragging = true
					case myui.PointerMove:
						if !dragging {
							return
						}
						delta := ev.Window.X - dragStartX
						next := dragFrom + delta
						if secondPane {
							next = dragFrom - delta
						}
						widthSig.Set(ClampFloat32(next, minW, maxW))
					case myui.PointerRelease, myui.PointerCancel:
						dragging = false
					}
				})
		})
}
