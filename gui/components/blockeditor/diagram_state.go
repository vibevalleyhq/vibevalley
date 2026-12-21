package blockeditor

import (
	"math"
	"strings"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/pele"
)

// ViewState holds pure, UI-agnostic state for an interactive Pele Mermaid diagram preview.
type ViewState struct {
	Source      string
	Zoom        float32
	ShowSource  bool
	DiagramType string
	SVG         string
	Width       float64
	Height      float64
	ErrMsg      string
	res         *pele.RenderResult
}

// NewViewState initializes a diagram preview state at 100% zoom.
func NewViewState(source string) *ViewState {
	return &ViewState{
		Source: source,
		Zoom:   1.0,
	}
}

func (v *ViewState) ZoomIn() float32 {
	v.Zoom = float32(math.Min(2.5, math.Round(float64(v.Zoom+0.25)*100)/100))
	return v.Zoom
}

func (v *ViewState) ZoomOut() float32 {
	v.Zoom = float32(math.Max(0.5, math.Round(float64(v.Zoom-0.25)*100)/100))
	return v.Zoom
}

func (v *ViewState) ResetZoom() float32 {
	v.Zoom = 1.0
	return v.Zoom
}

func (v *ViewState) ToggleSource() bool {
	v.ShowSource = !v.ShowSource
	return v.ShowSource
}

// Evaluate parses and renders Source via the shared cached design.RenderMermaid renderer,
// updating DiagramType, SVG, dimensions, and ErrMsg.
func (v *ViewState) Evaluate(dark bool, maxWidth float64) bool {
	src := strings.TrimSpace(v.Source)
	if src == "" {
		v.DiagramType, v.SVG, v.ErrMsg, v.res = "", "", "Empty diagram source", nil
		return false
	}
	if dt, ok := pele.Detect(src); ok {
		v.DiagramType = dt.String()
	} else {
		v.DiagramType = "mermaid"
	}
	res, perr := design.RenderMermaid(src, dark, float32(maxWidth))
	if perr != nil || res == nil || res.SVG == "" {
		v.SVG = ""
		v.res = nil
		if perr != nil {
			v.ErrMsg = perr.Message
		} else {
			v.ErrMsg = "Diagram render error"
		}
		return false
	}
	v.res = res
	v.SVG = res.SVG
	v.Width = res.Width
	v.Height = res.Height
	v.ErrMsg = ""
	return true
}
