package canvas

import "math"

// Convenience tool constructors.
func selectToolImpl() Tool           { return Tool{Kind: ToolSelect} }
func handToolImpl() Tool             { return Tool{Kind: ToolHand} }
func textToolImpl() Tool             { return Tool{Kind: ToolText} }
func calloutTool() Tool              { return Tool{Kind: ToolCallout} }
func containerTool() Tool            { return Tool{Kind: ToolContainer} }
func cardToolImpl() Tool             { return Tool{Kind: ToolCard} }
func stickyToolImpl() Tool           { return Tool{Kind: ToolSticky} }
func shapeToolImpl(s ShapeKind) Tool { return Tool{Kind: ToolShape, Shape: s} }
func penToolImpl() Tool              { return Tool{Kind: ToolPen} }
func highlighterToolImpl() Tool      { return Tool{Kind: ToolHighlighter} }
func eraserToolImpl() Tool           { return Tool{Kind: ToolEraser} }
func stickerToolImpl(id string) Tool { return Tool{Kind: ToolSticker, StickerID: id} }
func arrowToolImpl() Tool            { return Tool{Kind: ToolArrow} }
func timelineToolImpl() Tool         { return Tool{Kind: ToolTimeline} }
func tableToolImpl() Tool            { return Tool{Kind: ToolTable} }

// Name returns the stable lowercase identifier for inspection and coverage reports.
func (t Tool) Name() string {
	switch t.Kind {
	case ToolSelect:
		return "select"
	case ToolHand:
		return "hand"
	case ToolText:
		return "text"
	case ToolCallout:
		return "callout"
	case ToolContainer:
		return "container"
	case ToolCard:
		return "card"
	case ToolSticky:
		return "sticky"
	case ToolShape:
		switch t.Shape {
		case ShapeRect:
			return "shape:rect"
		case ShapeRounded:
			return "shape:rounded"
		case ShapePill:
			return "shape:pill"
		case ShapeDiamond:
			return "shape:diamond"
		case ShapeEllipse:
			return "shape:ellipse"
		case ShapeTriangle:
			return "shape:triangle"
		case ShapeCylinder:
			return "shape:cylinder"
		case ShapeSticky:
			return "shape:sticky"
		default:
			return "shape:card"
		}
	case ToolPen:
		return "pen"
	case ToolHighlighter:
		return "highlighter"
	case ToolEraser:
		return "eraser"
	case ToolSticker:
		return "sticker"
	case ToolArrow:
		return "arrow"
	case ToolTimeline:
		return "timeline"
	case ToolTable:
		return "table"
	default:
		return "select"
	}
}

// AnimatedPresencePoseFromPresence snapshots the target pose of p.
func animatedPresencePoseFromPresence(p *Presence) AnimatedPresencePose {
	var vp *PresenceViewport
	if p.Viewport != nil {
		cp := p.Viewport.Clone()
		vp = &cp
	}
	return AnimatedPresencePose{
		X:        p.X,
		Y:        p.Y,
		W:        cloneF64Ptr(p.W),
		H:        cloneF64Ptr(p.H),
		Viewport: vp,
	}
}

// RegionRect returns the interpolated highlight/selection/claim box if valid.
func (pose AnimatedPresencePose) RegionRect(kind PresenceKind) (Rect2, bool) {
	if pose.W == nil || pose.H == nil {
		return zeroRect, false
	}
	w, h := *pose.W, *pose.H
	if !isFinite(w) || w <= 1.0 || !isFinite(h) || h <= 1.0 {
		return zeroRect, false
	}
	if !isFinite(pose.X) || !isFinite(pose.Y) || kind == PresenceKindViewport {
		return zeroRect, false
	}
	return Rect2{X: pose.X, Y: pose.Y, W: w, H: h}, true
}

// NewElementAppearState constructs an ElementAppearState with clamped delay and duration.
func newElementAppearStateImpl(delaySecs, durationSecs float32) ElementAppearState {
	if delaySecs < 0 {
		delaySecs = 0
	}
	if durationSecs < 0.01 {
		durationSecs = 0.01
	}
	return ElementAppearState{
		DelaySecs:    delaySecs,
		Progress:     0,
		DurationSecs: durationSecs,
	}
}

// IsFinished reports whether delay has elapsed and progress has reached completion.
func (s ElementAppearState) IsFinished() bool {
	return s.DelaySecs <= 0 && s.Progress >= 0.999
}

// Advance steps the animation by dtSecs, returning true if visible progress changed.
func (s *ElementAppearState) Advance(dtSecs float32) bool {
	remaining := dtSecs
	if remaining < 0 {
		remaining = 0
	}
	if s.DelaySecs > 0 {
		if remaining <= s.DelaySecs {
			s.DelaySecs -= remaining
			return false
		}
		remaining -= s.DelaySecs
		s.DelaySecs = 0
	}
	prev := s.Progress
	s.Progress = s.Progress + remaining/s.DurationSecs
	if s.Progress > 1.0 {
		s.Progress = 1.0
	}
	return math.Abs(float64(s.Progress-prev)) > 1e-6 || s.IsFinished()
}

type presenceGlide struct {
	from     AnimatedPresencePose
	to       AnimatedPresencePose
	elapsed  float64
	duration float64
}

// AllInteractionModeNames lists all 13 interaction mode state names.
var allInteractionModeNames = []string{
	"idle",
	"panning",
	"marquee",
	"dragging",
	"resizing",
	"rotating",
	"drawing_box",
	"drawing_ink",
	"erasing",
	"connecting_arrow",
	"dragging_arrow_endpoint",
	"dragging_timeline_control",
	"dragging_timeline_milestone",
}

// Name returns the stable lowercase name of m.Kind.
func (m InteractionMode) Name() string {
	switch m.Kind {
	case ModeIdle:
		return "idle"
	case ModePanning:
		return "panning"
	case ModeMarquee:
		return "marquee"
	case ModeDragging:
		return "dragging"
	case ModeResizing:
		return "resizing"
	case ModeRotating:
		return "rotating"
	case ModeDrawingBox:
		return "drawing_box"
	case ModeDrawingInk:
		return "drawing_ink"
	case ModeErasing:
		return "erasing"
	case ModeConnectingArrow:
		return "connecting_arrow"
	case ModeDraggingArrowEndpoint:
		return "dragging_arrow_endpoint"
	case ModeDraggingTimelineControl:
		return "dragging_timeline_control"
	case ModeDraggingTimelineMilestone:
		return "dragging_timeline_milestone"
	default:
		return "idle"
	}
}
