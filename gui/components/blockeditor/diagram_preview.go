package blockeditor

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// PreviewProps configures an interactive Pele Mermaid diagram preview card.
type PreviewProps struct {
	Source   string
	MaxWidth float32
	OnCopy   func(source string)
}

// Preview renders a self-contained Pele diagram preview with zoom & source toggle controls.
func Preview(p design.Palette, props PreviewProps) {
	maxW := props.MaxWidth
	if maxW <= 0 {
		maxW = 640
	}
	st := NewViewState(props.Source)
	st.Evaluate(p.Dark, float64(maxW))

	zoomSig := myui.NewSignal(st.Zoom)
	showSourceSig := myui.NewSignal(st.ShowSource)

	myui.Column().
		Label("pele-diagram-preview").
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Toolbar
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Height(30),
					style.PaddingX(8),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					lbl := st.DiagramType
					if lbl == "" {
						lbl = "mermaid"
					}
					design.Tag(lbl, design.TagToneInfo, p)
					myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						design.CompactIconButton("minus", "Zoom out", design.CompactToneDefault, p).
							Label("pele-zoom-out").
							OnClick(func() { zoomSig.Set(st.ZoomOut()) })
						myui.Dynamic(func() {
							pct := int(math.Round(float64(zoomSig.Get()) * 100))
							design.ActionButton(fmt.Sprintf("%d%%", pct), design.ButtonGhost, p).
								Label("pele-zoom-reset").
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() { zoomSig.Set(st.ResetZoom()) })
						})
						design.CompactIconButton("add", "Zoom in", design.CompactToneDefault, p).
							Label("pele-zoom-in").
							OnClick(func() { zoomSig.Set(st.ZoomIn()) })
						design.ActionButton("Code", design.ButtonSecondary, p).
							Label("pele-toggle-source").
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() { showSourceSig.Set(st.ToggleSource()) })
						if props.OnCopy != nil {
							design.CompactIconButton("copy", "Copy source", design.CompactToneDefault, p).
								Label("pele-copy-source").
								OnClick(func() { props.OnCopy(props.Source) })
						}
					})
				})

			// Body
			myui.Dynamic(func() {
				if showSourceSig.Get() || st.SVG == "" {
					body := props.Source
					col := p.Ink
					if !showSourceSig.Get() && st.ErrMsg != "" {
						body = st.ErrMsg
						col = p.Berry
					}
					myui.Box().
						Label("pele-source-view").
						Style(style.Width(style.Percent(100)), style.Padding(10)).
						Children(func() {
							myui.Text(body).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.TextColor(col),
							)
						})
					return
				}
				z := zoomSig.Get()
				w := float32(st.Width) * z
				h := float32(st.Height) * z
				if w <= 0 {
					w = maxW * z
				}
				if h <= 0 {
					h = 180 * z
				}
				myui.Box().
					Label("pele-svg-view").
					Style(style.Width(style.Percent(100)), style.Padding(8)).
					Children(func() {
						if parsed, err := myui.ParseSVG([]byte(st.SVG)); err == nil && parsed != nil {
							myui.Image(parsed).Style(style.Width(w), style.Height(h))
						}
					})
			})
		})
}
