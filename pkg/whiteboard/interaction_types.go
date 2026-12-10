package whiteboard

import "math"

// ToolKind selects the active whiteboard pointer tool.
type ToolKind uint8

const (
	ToolSelect ToolKind = iota
	ToolHand
	ToolText
	ToolCallout
	ToolContainer
	ToolCard
	ToolSticky
	ToolShape
	ToolPen
	ToolHighlighter
	ToolEraser
	ToolSticker
	ToolArrow
	ToolTimeline
	ToolTable
)

// Tool represents the active pointer tool (with optional ShapeKind or StickerID parameter).
type Tool struct {
	Kind      ToolKind
	Shape     ShapeKind
	StickerID string
}

// Convenience tool constructors.
func SelectTool() Tool           { return Tool{Kind: ToolSelect} }
func HandTool() Tool             { return Tool{Kind: ToolHand} }
func TextTool() Tool             { return Tool{Kind: ToolText} }
func CalloutTool() Tool          { return Tool{Kind: ToolCallout} }
func ContainerTool() Tool        { return Tool{Kind: ToolContainer} }
func CardTool() Tool             { return Tool{Kind: ToolCard} }
func StickyTool() Tool           { return Tool{Kind: ToolSticky} }
func ShapeTool(s ShapeKind) Tool { return Tool{Kind: ToolShape, Shape: s} }
func PenTool() Tool              { return Tool{Kind: ToolPen} }
func HighlighterTool() Tool      { return Tool{Kind: ToolHighlighter} }
func EraserTool() Tool           { return Tool{Kind: ToolEraser} }
func StickerTool(id string) Tool { return Tool{Kind: ToolSticker, StickerID: id} }
func ArrowTool() Tool            { return Tool{Kind: ToolArrow} }
func TimelineTool() Tool         { return Tool{Kind: ToolTimeline} }
func TableTool() Tool            { return Tool{Kind: ToolTable} }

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

// Modifiers captures keyboard modifier state during pointer/wheel/key events.
type Modifiers struct {
	Shift bool
	Alt   bool
	Accel bool
	Space bool
}

// PointerButton identifies primary, secondary, or middle mouse button.
type PointerButton uint8

const (
	PointerPrimary PointerButton = iota
	PointerSecondary
	PointerMiddle
)

// PointerInput carries normalized pointer event parameters.
type PointerInput struct {
	ScreenPos Point2
	Clicks    uint32
	Button    PointerButton
	Modifiers Modifiers
	Pressure  float32
}

// ExportFormat identifies supported whiteboard export formats.
type ExportFormat uint8

const (
	ExportFormatSVG ExportFormat = iota
	ExportFormatPNG
	ExportFormatJSON
	ExportFormatJSONCanvas
)

// InlineEditTarget describes the screen box and initial content for an inline text editor overlay.
type InlineEditTarget struct {
	ID             ElementID
	ScreenRect     Rect2
	Title          string
	Body           string
	MilestoneIndex *int
}

// AnimatedPresencePose holds smoothly interpolated presence coordinates and viewport.
type AnimatedPresencePose struct {
	X        float64
	Y        float64
	W        *float64
	H        *float64
	Viewport *PresenceViewport
}

// AnimatedPresencePoseFromPresence snapshots the target pose of p.
func AnimatedPresencePoseFromPresence(p *Presence) AnimatedPresencePose {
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
		return ZeroRect, false
	}
	w, h := *pose.W, *pose.H
	if !isFinite(w) || w <= 1.0 || !isFinite(h) || h <= 1.0 {
		return ZeroRect, false
	}
	if !isFinite(pose.X) || !isFinite(pose.Y) || kind == PresenceKindViewport {
		return ZeroRect, false
	}
	return Rect2{X: pose.X, Y: pose.Y, W: w, H: h}, true
}

// AnimationStepResult summarizes one call to StepAnimations.
type AnimationStepResult struct {
	PresenceMoved  bool
	CameraMoved    bool
	StillAnimating bool
}

// ElementAppearState tracks staggered pop-in / stroke-reveal entrance progress for an element.
type ElementAppearState struct {
	DelaySecs    float32
	Progress     float32
	DurationSecs float32
}

// NewElementAppearState constructs an ElementAppearState with clamped delay and duration.
func NewElementAppearState(delaySecs, durationSecs float32) ElementAppearState {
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

// ControllerEffectKind classifies side effects emitted by WhiteboardController.
type ControllerEffectKind uint8

const (
	EffectFlushBatch ControllerEffectKind = iota + 1
	EffectSelectionChanged
	EffectToolChanged
	EffectViewportChanged
	EffectFollowChanged
	EffectOpenInlineEditor
	EffectOpenContextMenu
	EffectOpenChatWithSelection
	EffectRequestExport
	EffectGridChanged
	EffectSketchModeChanged
	EffectHistoryChanged
)

// ControllerEffect is a typed side-effect returned by controller methods for the host UI/store.
type ControllerEffect struct {
	Kind       ControllerEffectKind
	Writes     []WhiteboardWriteInput
	Selection  []ElementID
	Tool       Tool
	Zoom       float64
	Follow     *string
	Inline     *InlineEditTarget
	ScreenPos  Point2
	WorldPos   Point2
	TargetID   *ElementID
	Format     ExportFormat
	Grid       GridStyle
	SketchMode bool
	CanUndo    bool
	CanRedo    bool
}

// BoardActionKind classifies high-level toolbar/shortcut/menu actions.
type BoardActionKind uint8

const (
	ActionUndo BoardActionKind = iota + 1
	ActionRedo
	ActionDeleteSelection
	ActionDuplicateSelection
	ActionCopySelection
	ActionCutSelection
	ActionPaste
	ActionSelectAll
	ActionAlign
	ActionDistribute
	ActionTidyGrid
	ActionReorder
	ActionGroupSelection
	ActionUngroupSelection
	ActionToggleLockSelection
	ActionWrapInContainer
	ActionFitToContent
	ActionZoomToSelection
	ActionResetZoom
	ActionZoomBy
	ActionSetGrid
	ActionSetSketchMode
	ActionSetFillSelection
	ActionSetShapeSelection
	ActionSetArrowCurveSelection
	ActionSetStrokeStyleSelection
	ActionSetStickerSelection
	ActionApplyTemplate
	ActionFollowActor
	ActionAskOrchestrator
	ActionExport
)

// BoardAction represents a single user command executed via RunAction.
type BoardAction struct {
	Kind        BoardActionKind
	AlignOp     AlignOp
	DistAxis    DistributeAxis
	ZDir        ZOrderDir
	Title       string
	ZoomDelta   float64
	Grid        GridStyle
	SketchMode  bool
	Fill        WbFill
	Shape       ShapeKind
	Curve       ArrowCurve
	StrokeStyle StrokeStyle
	Sticker     *string
	Template    TemplateKind
	TemplateZh  bool
	Actor       *string
	ExportFmt   ExportFormat
}

// InteractionModeKind identifies the active pointer state-machine mode.
type InteractionModeKind uint8

const (
	ModeIdle InteractionModeKind = iota
	ModePanning
	ModeMarquee
	ModeDragging
	ModeResizing
	ModeRotating
	ModeDrawingBox
	ModeDrawingInk
	ModeErasing
	ModeConnectingArrow
	ModeDraggingArrowEndpoint
	ModeDraggingTimelineControl
	ModeDraggingTimelineMilestone
)

// AllInteractionModeNames lists all 13 interaction mode state names.
var AllInteractionModeNames = []string{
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

// InteractionMode holds the active pointer gesture state.
type InteractionMode struct {
	Kind               InteractionModeKind
	LastScreen         Point2
	StartWorld         Point2
	PrevWorld          Point2
	CurWorld           Point2
	AnchorRect         Rect2
	StartRect          Rect2
	IDs                []ElementID
	ID                 ElementID
	Handle             ResizeHandle8
	Center             Point2
	StartAngleDeg      float64
	InitialRotationDeg float64
	MovedAny           bool
	Changed            bool
	OpKey              string
	InkPoints          []StrokePoint
	InkMode            InkMode
	ErasePoints        []Point2
	ErasedIDs          []ElementID
	From               ArrowEndpoint
	SnapTarget         *AnchorSnapTarget
	IsStart            bool
	Index              int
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
