package canvas

import (
	"encoding/json"
)

// Default spatial layout constants used by headless auto-placement on BoardDoc.
const (
	AutoOriginX       = 80.0
	AutoOriginY       = 120.0
	autoFrameGap      = 60.0
	AutoItemGap       = 24.0
	AutoFramePad      = 28.0
	AutoFrameHeaderH  = 52.0
	AutoMaxRowWidth   = 2600.0
	AutoDefaultFrameW = 640.0
	AutoDefaultFrameH = 420.0
	AutoStickyW       = 220.0
	AutoStickyH       = 148.0
	AutoNodeW         = 200.0
	AutoNodeH         = 84.0
	AutoFlowColGap    = 72.0
	AutoFlowRowGap    = 48.0
	autoImageW        = 320.0
	autoImageH        = 240.0
)

const (
	MinZoom = 0.1
	MaxZoom = 4.0
)

// Camera maps between screen pixels and infinite whiteboard world coordinates.
type Camera struct {
	PanX float64 `json:"panX"`
	PanY float64 `json:"panY"`
	Zoom float64 `json:"zoom"`
}

// CubicSegment is a 2D cubic Bezier curve segment.
type CubicSegment struct {
	P0 Point2
	C1 Point2
	C2 Point2
	P3 Point2
}

// DiagramFontSans is the default sans-serif font stack for canvas text.
const DiagramFontSans = diagramFontSans

// RouteShape represents a routed connector as either a polyline or a cubic Bezier chain.
type RouteShape struct {
	IsCubic  bool
	Polyline []Point2
	Cubics   []CubicSegment
}

// ArrowGeometry holds the computed curve, endpoints, tangents, and label anchor of an arrow.
type ArrowGeometry struct {
	Shape    RouteShape
	Start    Point2
	End      Point2
	StartDir Vec2
	EndDir   Vec2
	LabelPos Point2
}

// HeadShapeKind identifies arrowhead polygon/circle geometry.
type HeadShapeKind uint8

const (
	HeadTriangle HeadShapeKind = iota + 1
	HeadDiamond
	HeadCircle
)

// HeadShape represents the geometric shape of an arrowhead.
type HeadShape struct {
	Kind     HeadShapeKind
	Triangle [3]Point2
	Diamond  [4]Point2
	Center   Point2
	Radius   float64
}

// ResizeHandle8 identifies the 8 standard box resize handles.
type ResizeHandle8 uint8

const (
	HandleNw ResizeHandle8 = iota
	HandleN
	HandleNe
	HandleE
	HandleSe
	HandleS
	HandleSw
	HandleW
)

// AllResizeHandles lists all 8 resize handles in clockwise order from NW.
var AllResizeHandles = [8]ResizeHandle8{
	HandleNw, HandleN, HandleNe, HandleE, HandleSe, HandleS, HandleSw, HandleW,
}

// AnchorSnapTarget holds a snapped element anchor port and its world coordinate.
type AnchorSnapTarget struct {
	ID    ElementID
	Side  AnchorSide
	Point Point2
}

// WhiteboardController is the headless interaction, history, camera, and animation state machine.
type WhiteboardController struct {
	Doc               BoardDoc
	Spatial           SpatialIndex
	Lookup            map[ElementID]Rect2
	Camera            Camera
	ViewportW         float64
	ViewportH         float64
	Tool              Tool
	Mode              InteractionMode
	Selection         []ElementID
	Hovered           *ElementID
	ActiveGuides      []SnapGuide
	SnapConfig        SnapConfig
	History           UndoHistory
	Clipboard         []ElementRecord
	ActiveFill        WbFill
	ActiveInkColor    string
	ActiveStrokeWidth float32
	FollowActor       *string
	PresencePoses     map[string]AnimatedPresencePose
	presenceGlides    map[string]presenceGlide
	ElementAppear     map[ElementID]ElementAppearState
	SmoothAnimations  bool
	SketchMode        bool
	cameraTarget      *Camera
	nextIDSeq         uint64
	gestureSeq        uint64
	userMovedCamera   bool
}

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
	Kind           BoardActionKind
	AlignOp        AlignOp
	DistAxis       DistributeAxis
	ZDir           ZOrderDir
	Title          string
	ZoomDelta      float64
	Grid           GridStyle
	SketchMode     bool
	Fill           WbFill
	Shape          ShapeKind
	Curve          ArrowCurve
	StrokeStyle    StrokeStyle
	Sticker        *string
	Template       TemplateKind
	TemplateLocale string
	Actor          *string
	ExportFmt      ExportFormat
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

// HighlightSpan describes the split and background pill box for a highlighted substring.
type HighlightSpan struct {
	Before      string
	Highlighted string
	After       string
	BoxOffsetX  float64
	BoxWidth    float64
}

// CardTextLayout holds wrapped title/body lines and vertical anchor positions inside a card.
type CardTextLayout struct {
	TitleLines      []string
	BodyLines       []string
	TitleY          float64
	BodyY           float64
	LineHeightTitle float64
	LineHeightBody  float64
}

// TableLayout holds computed column and row metrics for a TableElement.
type TableLayout struct {
	ColCount     int
	ColWidth     float64
	HeaderHeight float64
	RowHeight    float64
}

// ZOrderDir controls z-ordering mutations.
type ZOrderDir uint8

const (
	ZOrderFront ZOrderDir = iota
	ZOrderBack
	ZOrderForward
	ZOrderBackward
)

// ElementDelta captures before/after state of a single element for undo/redo.
type ElementDelta struct {
	ID     ElementID
	Before *ElementRecord
	After  *ElementRecord
}

// MetaChange captures before/after BoardMeta for undo/redo.
type MetaChange struct {
	Before BoardMeta
	After  BoardMeta
}

// HistoryEntry is one atomic undo/redo step.
type HistoryEntry struct {
	Label         string
	CoalesceKey   *string
	ElementDeltas []ElementDelta
	MetaChange    *MetaChange
}

// UndoHistory maintains a bounded undo/redo stack with gesture coalescing.
type UndoHistory struct {
	limit int
	undo  []HistoryEntry
	redo  []HistoryEntry
}

// PresenceColor identifies one of the 6 collaborator palette accents.
type PresenceColor string

const (
	PresenceCoral    PresenceColor = "coral"
	PresenceTeal     PresenceColor = "teal"
	PresenceBlue     PresenceColor = "blue"
	PresenceLeaf     PresenceColor = "leaf"
	PresenceWheat    PresenceColor = "wheat"
	PresenceLavender PresenceColor = "lavender"
)

// PresenceKind classifies how a collaborator presence is rendered.
type PresenceKind string

const (
	PresenceKindCursor      PresenceKind = "cursor"
	PresenceKindBlockCursor PresenceKind = "block_cursor"
	PresenceKindSelection   PresenceKind = "selection"
	PresenceKindHighlight   PresenceKind = "highlight"
	PresenceKindClaim       PresenceKind = "claim"
	PresenceKindViewport    PresenceKind = "viewport"
)

// PresenceViewport describes a remote collaborator's visible world viewport.
type PresenceViewport struct {
	X    float64  `json:"x"`
	Y    float64  `json:"y"`
	W    float64  `json:"w"`
	H    float64  `json:"h"`
	Zoom *float64 `json:"zoom,omitempty"`
}

// Presence represents a live collaborator cursor, selection, highlight, claim, or viewport.
type Presence struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Color       PresenceColor     `json:"color"`
	CustomColor *string           `json:"custom_color,omitempty"`
	Kind        PresenceKind      `json:"kind"`
	X           float64           `json:"x"`
	Y           float64           `json:"y"`
	W           *float64          `json:"w,omitempty"`
	H           *float64          `json:"h,omitempty"`
	Status      *string           `json:"status,omitempty"`
	SelectedIDs []ElementID       `json:"selected_ids"`
	Viewport    *PresenceViewport `json:"viewport,omitempty"`
	UpdatedAt   *int64            `json:"updated_at,omitempty"`
	HasCursor   bool              `json:"has_cursor"`
	HideLabel   bool              `json:"hide_label"`
	Rev         int64             `json:"rev"`
}

// Guidance tracks collaborative camera guidance: following an actor,
// focusing an element or world region, and highlighting target elements.
type Guidance struct {
	FollowActorID  *string     `json:"followActorId,omitempty"`
	FocusRect      *Rect2      `json:"focusRect,omitempty"`
	FocusElementID *ElementID  `json:"focusElementId,omitempty"`
	HighlightIDs   []ElementID `json:"highlightIds,omitempty"`
	Banner         string      `json:"banner,omitempty"`
}

// SnapAxis identifies the X (vertical line) or Y (horizontal line) alignment axis.
type SnapAxis uint8

const (
	SnapAxisX SnapAxis = iota
	SnapAxisY
)

// SnapGuideKind differentiates alignment lines from equal-spacing measurement guides.
type SnapGuideKind uint8

const (
	SnapGuideAlign SnapGuideKind = iota
	SnapGuideSpacing
)

// SnapGuide describes a visual snapping guide drawn during move/resize drags.
type SnapGuide struct {
	Kind       SnapGuideKind
	Axis       SnapAxis
	Coord      float64 // Align: snapped coordinate; Spacing: unused
	SpanMin    float64 // Align: min cross coordinate
	SpanMax    float64 // Align: max cross coordinate
	CrossCoord float64 // Spacing: cross axis coordinate
	Start      float64 // Spacing: gap start
	End        float64 // Spacing: gap end
	Gap        float64 // Spacing: rounded gap distance
}

// SnapConfig configures object and grid snapping behavior.
type SnapConfig struct {
	SnapToGrid     bool
	GridStep       float64
	SnapToObjects  bool
	ThresholdWorld float64
}

// AlignOp identifies a multi-selection alignment operation.
type AlignOp uint8

const (
	AlignLeft AlignOp = iota
	AlignCenterH
	AlignRight
	AlignTop
	AlignCenterV
	AlignBottom
)

// DistributeAxis identifies horizontal or vertical equal-gap distribution.
type DistributeAxis uint8

const (
	DistributeHorizontal DistributeAxis = iota
	DistributeVertical
)

// SpatialIndex accelerates viewport culling and point/rectangle queries over BoardDoc elements.
type SpatialIndex struct {
	cells    map[gridCellKey][]int
	overflow []int
	rects    []Rect2
}

// TemplateKind selects one of the 6 starter whiteboard templates.
type TemplateKind string

const (
	TemplateTimeline     TemplateKind = "timeline"
	TemplateWorkshop     TemplateKind = "workshop"
	TemplateArchitecture TemplateKind = "architecture"
	TemplateUserJourney  TemplateKind = "user-journey"
	TemplateQuadrant     TemplateKind = "quadrant"
	TemplateComparison   TemplateKind = "comparison"
)

// AllTemplateKinds lists all 6 starter templates.
var AllTemplateKinds = [6]TemplateKind{
	TemplateTimeline,
	TemplateWorkshop,
	TemplateArchitecture,
	TemplateUserJourney,
	TemplateQuadrant,
	TemplateComparison,
}

// TemplateCopy holds localized copy for starter templates.
type TemplateCopy struct {
	TimelineTitle     string
	TimelineSubtitle  string
	TimelineHighlight string
	Days              [5]string
	RoadCaption       string
	Steps             [6][2]string
	Callout           string
	ArchTitle         string
	ArchSubtitle      string
	ArchHighlight     string
	UserLabel         string
	OrchestratorLabel string
	TeammateLabel     string
}

// BoardViewport is the saved viewport pan and zoom stored in board.json.
type BoardViewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

// BoardDoc is the complete in-memory whiteboard document IR.
type BoardDoc struct {
	Version   int64         `json:"version"`
	Theme     *string       `json:"theme,omitempty"`
	Viewport  BoardViewport `json:"viewport"`
	Meta      BoardMeta     `json:"meta"`
	Elements  []ElementRecord
	Presences []Presence
	Seq       int64       `json:"seq"`
	Extra     ExtraFields `json:"-"`
}

// TopLevelRectEntry describes a top-level element rect for layout consumers.
type TopLevelRectEntry struct {
	ID          string
	IsContainer bool
	Rect        Rect2
}

type StrokePoint struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Pressure float32 `json:"pressure"`
}

// InkMode selects pen vs translucent highlighter stroke rendering.
type InkMode string

const (
	InkPen         InkMode = "pen"
	InkHighlighter InkMode = "highlighter"
)

// ElementKind is the sealed union interface implemented by all 12 element variants.
type ElementKind interface {
	elementKindMarker()
	KindName() string
	Clone() ElementKind
}

// TextElement represents title, subtitle, callout, or body text.
type TextElement struct {
	X         float64     `json:"x"`
	Y         float64     `json:"y"`
	W         float64     `json:"w"`
	H         float64     `json:"h"`
	Variant   TextVariant `json:"variant"`
	Label     string      `json:"label"`
	Highlight *string     `json:"highlight,omitempty"`
	Icon      *string     `json:"icon,omitempty"`
	Align     TextAlign   `json:"align"`
	FontSize  *float32    `json:"fontSize,omitempty"`
	Fill      *WbFill     `json:"fill,omitempty"`
	Color     *string     `json:"color,omitempty"`
}

// ShapeElement represents cards, stickies, rectangles, pills, diamonds, ellipses, triangles, and cylinders.
type ShapeElement struct {
	X            float64     `json:"x"`
	Y            float64     `json:"y"`
	W            float64     `json:"w"`
	H            float64     `json:"h"`
	Shape        ShapeKind   `json:"shape"`
	Title        string      `json:"title"`
	Body         string      `json:"body"`
	Fill         WbFill      `json:"fill"`
	Stroke       *string     `json:"stroke,omitempty"`
	StrokeStyle  StrokeStyle `json:"strokeStyle"`
	Category     *string     `json:"category,omitempty"`
	CornerRadius *float32    `json:"cornerRadius,omitempty"`
	Sticker      *string     `json:"sticker,omitempty"`
	StickerSVG   *string     `json:"stickerSvg,omitempty"`
	Badge        *string     `json:"badge,omitempty"`
	Align        TextAlign   `json:"align"`
}

// ContainerElement represents a collapsible grouping frame/section.
type ContainerElement struct {
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	W         float64 `json:"w"`
	H         float64 `json:"h"`
	Title     string  `json:"title"`
	Fill      WbFill  `json:"fill"`
	Stroke    *string `json:"stroke,omitempty"`
	Collapsed bool    `json:"collapsed"`
}

// TimelineElement represents a curved gradient ribbon with milestones.
type TimelineElement struct {
	X          float64             `json:"x"`
	Y          float64             `json:"y"`
	W          float64             `json:"w"`
	H          float64             `json:"h"`
	Fill       WbFill              `json:"fill"`
	Points     []Point2            `json:"points"`
	Milestones []TimelineMilestone `json:"milestones"`
}

// ArrowElement represents a connector between two bound or free endpoints.
type ArrowElement struct {
	From        ArrowEndpoint `json:"from"`
	To          ArrowEndpoint `json:"to"`
	Bends       []Point2      `json:"bends,omitempty"`
	Curve       ArrowCurve    `json:"curve"`
	Style       StrokeStyle   `json:"style"`
	StartHead   ArrowHead     `json:"startHead"`
	EndHead     ArrowHead     `json:"endHead"`
	Stroke      *string       `json:"stroke,omitempty"`
	StrokeWidth float32       `json:"strokeWidth"`
	Label       *string       `json:"label,omitempty"`
}

// PathElement represents a freehand pressure-sensitive ink stroke.
type PathElement struct {
	Points      []StrokePoint `json:"points"`
	Stroke      string        `json:"stroke"`
	StrokeWidth float32       `json:"strokeWidth"`
	Mode        InkMode       `json:"mode"`
}

// StickerElement represents a standalone vector sticker.
type StickerElement struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Sticker string  `json:"sticker"`
	SVG     *string `json:"svg,omitempty"`
	Label   *string `json:"label,omitempty"`
}

// SVGElement represents an inline custom SVG graphic.
type SVGElement struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	SVG   string  `json:"svg"`
	Label *string `json:"label,omitempty"`
}

// ImageElement represents an attached or external image card.
type ImageElement struct {
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	W            float64 `json:"w"`
	H            float64 `json:"h"`
	AttachmentID *string `json:"attachmentId,omitempty"`
	URI          string  `json:"uri"`
	Alt          *string `json:"alt,omitempty"`
	Crop         *Rect2  `json:"crop,omitempty"`
}

// TableElement represents a structured tabular grid on the board.
type TableElement struct {
	X       float64    `json:"x"`
	Y       float64    `json:"y"`
	W       float64    `json:"w"`
	H       float64    `json:"h"`
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	Fill    WbFill     `json:"fill"`
}

// ClaimElement marks a collaborator/agent active editing claim region.
type ClaimElement struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Label   string  `json:"label"`
	AgentID *string `json:"agentId,omitempty"`
	Status  *string `json:"status,omitempty"`
}

// HTMLEmbedElement represents an embedded HTML snippet card.
type HTMLEmbedElement struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	HTML  string  `json:"html"`
	Title *string `json:"title,omitempty"`
}

// ElementRecord is a versioned, positioned element on a BoardDoc.
type ElementRecord struct {
	ID          ElementID   `json:"id"`
	Rev         int64       `json:"rev"`
	Z           int32       `json:"z"`
	Locked      bool        `json:"locked"`
	GroupID     *string     `json:"groupId,omitempty"`
	ParentID    *ElementID  `json:"parentId,omitempty"`
	RotationDeg float64     `json:"rotation"`
	Opacity     float32     `json:"opacity"`
	Kind        ElementKind `json:"-"`
	Extra       ExtraFields `json:"-"`
}

// ElementID uniquely identifies an element on a board.
type ElementID string

// Point2 is a 2D Cartesian point in world or screen space.
type Point2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Vec2 is a 2D displacement vector.
type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Rect2 is an axis-aligned 2D rectangle with float64 coordinates.
type Rect2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// ScreenRect is an axis-aligned rectangle in float32 canvas view points.
type ScreenRect struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
}

// ExtraFields preserves unrecognized wire fields across codec round-trips.
type ExtraFields map[string]json.RawMessage

// GridStyle controls the background grid rendering mode.
type GridStyle string

const (
	GridArchitectural GridStyle = "architectural"
	GridDots          GridStyle = "dots"
	GridNone          GridStyle = "none"
)

// BoardMeta holds board-level display metadata.
type BoardMeta struct {
	Title      string    `json:"title"`
	Grid       GridStyle `json:"grid"`
	Background *string   `json:"background,omitempty"`
}

// TextVariant classifies text element styles.
type TextVariant string

const (
	TextTitle    TextVariant = "title"
	TextSubtitle TextVariant = "subtitle"
	TextCallout  TextVariant = "callout"
	TextBody     TextVariant = "body"
)

// TextAlign controls horizontal text alignment.
type TextAlign string

const (
	TextAlignLeft   TextAlign = "left"
	TextAlignCenter TextAlign = "center"
	TextAlignRight  TextAlign = "right"
)

// ShapeKind identifies geometric shape variants.
type ShapeKind string

const (
	ShapeCard     ShapeKind = "card"
	ShapeSticky   ShapeKind = "sticky"
	ShapeRect     ShapeKind = "rect"
	ShapeRounded  ShapeKind = "rounded"
	ShapeDiamond  ShapeKind = "diamond"
	ShapeEllipse  ShapeKind = "ellipse"
	ShapePill     ShapeKind = "pill"
	ShapeTriangle ShapeKind = "triangle"
	ShapeCylinder ShapeKind = "cylinder"
)

// StrokeStyle controls solid/dashed/dotted stroke rendering.
type StrokeStyle string

const (
	StrokeSolid  StrokeStyle = "solid"
	StrokeDashed StrokeStyle = "dashed"
	StrokeDotted StrokeStyle = "dotted"
)

// AnchorSide identifies the four cardinal anchor ports on an element.
type AnchorSide string

const (
	AnchorN AnchorSide = "n"
	AnchorE AnchorSide = "e"
	AnchorS AnchorSide = "s"
	AnchorW AnchorSide = "w"
)

// AllAnchorSides lists the four cardinal anchor sides in canonical order.
var AllAnchorSides = [4]AnchorSide{AnchorN, AnchorE, AnchorS, AnchorW}

// WbFill represents either a semantic palette preset or a custom hex color string.
type WbFill string

const (
	FillDefault  WbFill = "default"
	FillSun      WbFill = "sun"
	FillPeach    WbFill = "peach"
	FillLeaf     WbFill = "leaf"
	FillWater    WbFill = "water"
	FillLavender WbFill = "lavender"
	FillBerry    WbFill = "berry"
	FillSide     WbFill = "side"
)

// ArrowEndpoint is either bound to an element anchor or free at a world Point2.
type ArrowEndpoint struct {
	Bound bool        `json:"-"`
	ID    ElementID   `json:"id,omitempty"`
	Side  *AnchorSide `json:"side,omitempty"`
	Point Point2      `json:"-"`
}

// ArrowCurve selects connector routing geometry.
type ArrowCurve string

const (
	ArrowSmooth     ArrowCurve = "smooth"
	ArrowOrthogonal ArrowCurve = "orthogonal"
	ArrowStraight   ArrowCurve = "straight"
)

// ArrowHead selects arrow endpoint markers.
type ArrowHead string

const (
	ArrowHeadArrow   ArrowHead = "arrow"
	ArrowHeadNone    ArrowHead = "none"
	ArrowHeadDiamond ArrowHead = "diamond"
	ArrowHeadDot     ArrowHead = "dot"
)

// MilestoneKind distinguishes major pill milestones from minor circle milestones.
type MilestoneKind string

const (
	MilestoneMajor MilestoneKind = "major"
	MilestoneMinor MilestoneKind = "minor"
)

// TimelineMilestone represents one milestone along a timeline ribbon.
type TimelineMilestone struct {
	T       *float64      `json:"t,omitempty"`
	Pos     *Point2       `json:"pos,omitempty"`
	Label   string        `json:"label"`
	Kind    MilestoneKind `json:"kind"`
	Tone    *string       `json:"tone,omitempty"`
	Caption *string       `json:"caption,omitempty"`
}

// WhiteboardEntryKind classifies a store entry payload.
type WhiteboardEntryKind string

const (
	EntryKindText  WhiteboardEntryKind = "text"
	EntryKindJson  WhiteboardEntryKind = "json"
	EntryKindAsset WhiteboardEntryKind = "asset"
)

// WhiteboardEntryOp identifies the write mutation applied to a store path.
type WhiteboardEntryOp string

const (
	EntryOpSet    WhiteboardEntryOp = "set"
	EntryOpPatch  WhiteboardEntryOp = "patch"
	EntryOpDelete WhiteboardEntryOp = "delete"
	EntryOpCopy   WhiteboardEntryOp = "copy"
)

// WhiteboardEntry is a single versioned CRDT/store entry on a whiteboard note.
type WhiteboardEntry struct {
	NoteID       string              `json:"noteId"`
	Path         string              `json:"path"`
	Kind         WhiteboardEntryKind `json:"kind"`
	Mime         string              `json:"mime"`
	Size         int64               `json:"size"`
	Rev          int64               `json:"rev"`
	UpdatedBy    string              `json:"updatedBy"`
	Updated      int64               `json:"updated"`
	Value        *string             `json:"value,omitempty"`
	AttachmentID *string             `json:"attachmentId,omitempty"`
}

// WhiteboardWriteInput is a single batch write instruction emitted by whiteboard operations.
type WhiteboardWriteInput struct {
	Op    WhiteboardEntryOp    `json:"op"`
	Path  string               `json:"path"`
	Kind  *WhiteboardEntryKind `json:"kind,omitempty"`
	Value *string              `json:"value,omitempty"`
	From  *string              `json:"from,omitempty"`
	Mime  *string              `json:"mime,omitempty"`
	IfRev *int64               `json:"ifRev,omitempty"`
}

// Round1 rounds v to one decimal place for deterministic layout coordinates.
func Round1(v float64) float64 {
	return round1Impl(v)
}

// ScanNonOverlapping scans row-by-row starting at cur until a non-overlapping Rect2 is found.
func ScanNonOverlapping(cur Rect2, obstacles []Rect2, margin, startX, maxRowRight float64) (Rect2, bool) {
	return scanNonOverlappingImpl(cur, obstacles, margin, startX, maxRowRight)
}

// ResolveNonOverlapping shifts candidate until it does not intersect any obstacle within margin.
func ResolveNonOverlapping(candidate Rect2, obstacles []Rect2, margin, maxRowRight float64) Rect2 {
	return resolveNonOverlappingImpl(candidate, obstacles, margin, maxRowRight)
}

// FindFrameRect chooses a non-overlapping Rect2 for a new container frame on doc.
// placement may be "below", "rightOf", or "" / "auto".
func FindFrameRect(doc *BoardDoc, w, h float64, placement string, nearElementID *string) Rect2 {
	return findFrameRectImpl(doc, w, h, placement, nearElementID)
}

// GridStyleFromRaw decodes a JSON boolean or string into a GridStyle.
func GridStyleFromRaw(raw json.RawMessage) GridStyle {
	return gridStyleFromRawImpl(raw)
}

// ViewportFromRaw decodes a JSON viewport object with defaults (0, 0, 1).
func ViewportFromRaw(raw json.RawMessage) BoardViewport {
	return viewportFromRawImpl(raw)
}

// ParseBoardJSON strictly parses structure/board.json into a BoardDoc.
func ParseBoardJSON(raw string) (BoardDoc, error) {
	return parseBoardJSONImpl(raw)
}

// EncodeBoardJSON serializes doc to canonical pretty-printed structure/board.json with trailing newline.
func EncodeBoardJSON(doc *BoardDoc) (string, error) {
	return encodeBoardJSONImpl(doc)
}

// EncodeBoardMetaRaw builds the canonical board/meta JSON object stored in CRDT entries.
func EncodeBoardMetaRaw(doc *BoardDoc) json.RawMessage {
	return encodeBoardMetaRawImpl(doc)
}

// CatmullRomCubics converts control points into a chain of Catmull-Rom cubic Bezier segments.
func CatmullRomCubics(points []Point2, tension float64) []CubicSegment {
	return catmullRomCubicsImpl(points, tension)
}

// SamplePolyline samples a Catmull-Rom spline (3+ pts) or polyline along normalized arc length t in [0, 1].
func SamplePolyline(points []Point2, t float64) Point2 {
	return samplePolylineImpl(points, t)
}

// DecodeElementRaw decodes raw JSON bytes into an ElementRecord, preserving unknown extra fields.
func DecodeElementRaw(fallbackID string, rev int64, raw json.RawMessage) (ElementRecord, error) {
	return decodeElementRawImpl(fallbackID, rev, raw)
}

// EncodeElementRaw encodes el to its canonical compacted wire JSON bytes.
func EncodeElementRaw(el *ElementRecord) json.RawMessage {
	return encodeElementRawImpl(el)
}

// ExportBounds computes the padded world bounding box enclosing all elements, container titles, and presences.
func ExportBounds(doc *BoardDoc) Rect2 {
	return exportBoundsImpl(doc)
}

// ExportJSON exports doc to a pretty-printed JSON payload matching v-whiteboard's export_json.
func ExportJSON(doc *BoardDoc) (string, error) {
	return exportJSONImpl(doc)
}

// SVGPageHex returns the default page background hex color for light/dark mode.
func SVGPageHex(dark bool) string {
	return sVGPageHexImpl(dark)
}

// ExportSVG renders doc to a standalone editorial SVG document.
func ExportSVG(doc *BoardDoc, dark bool) string {
	return exportSVGImpl(doc, dark)
}

// MatchesRenderPass reports whether kind belongs to render pass 0 (containers/timelines),
// pass 1 (content shapes/cards), or pass 2 (arrows/paths).
func MatchesRenderPass(kind ElementKind, pass int) bool {
	return matchesRenderPassImpl(kind, pass)
}

// TrimRouteShape progressively trims a RouteShape to arc-length fraction t in [0, 1].
func TrimRouteShape(shape RouteShape, t float64) RouteShape {
	return trimRouteShapeImpl(shape, t)
}

// TrimStrokePoints progressively trims freedraw StrokePoints along arc length t in [0, 1].
func TrimStrokePoints(points []StrokePoint, t float64) []StrokePoint {
	return trimStrokePointsImpl(points, t)
}

// RouteArrow computes full connector geometry for an arrow.
func RouteArrow(from, to ArrowEndpoint, bends []Point2, curve ArrowCurve, lookup map[ElementID]Rect2) (ArrowGeometry, bool) {
	return routeArrowImpl(from, to, bends, curve, lookup)
}

// ArrowheadGeometry computes arrowhead geometry at tip pointing along dir.
func ArrowheadGeometry(tip Point2, dir Vec2, kind ArrowHead, scale float64) (HeadShape, bool) {
	return arrowheadGeometryImpl(tip, dir, kind, scale)
}

// RotateHandlePos returns the world-space position of an element's top rotation handle.
func RotateHandlePos(rect Rect2, rotationDeg, worldOffset float64) Point2 {
	return rotateHandlePosImpl(rect, rotationDeg, worldOffset)
}

// AnchorPortPos returns the outward-offset world position of an anchor connection port.
func AnchorPortPos(rect Rect2, side AnchorSide, worldOutwardOffset float64) Point2 {
	return anchorPortPosImpl(rect, side, worldOutwardOffset)
}

// CanHostAnchorPort reports whether elements of kind expose N/E/S/W anchor ports.
func CanHostAnchorPort(kind ElementKind) bool {
	return canHostAnchorPortImpl(kind)
}

// BuildInkOutline generates a closed smooth contour polygon whose local half-width
// varies with pen pressure, stroke velocity, and endpoint taper.
func BuildInkOutline(points []StrokePoint, baseWidth float32, mode InkMode) []Point2 {
	return buildInkOutlineImpl(points, baseWidth, mode)
}

// EaseOutCubic maps t in [0, 1] along a smooth cubic ease-out curve.
func EaseOutCubic(t float32) float32 {
	return easeOutCubicImpl(t)
}

// EaseOutSpring maps t in [0, 1] with a gentle spring settle overshoot.
func EaseOutSpring(t float32) float32 {
	return easeOutSpringImpl(t)
}

// NewWhiteboardController initializes a controller for doc.
func NewWhiteboardController(doc BoardDoc) *WhiteboardController {
	return newWhiteboardControllerImpl(doc)
}

// LiveAnchorPoint resolves ep against lookup for live arrow preview rendering.
func LiveAnchorPoint(ep ArrowEndpoint, lookup map[ElementID]Rect2) (Point2, bool) {
	return liveAnchorPointImpl(ep, lookup)
}

// Convenience tool constructors.
func SelectTool() Tool {
	return selectToolImpl()
}

func HandTool() Tool {
	return handToolImpl()
}

func TextTool() Tool {
	return textToolImpl()
}

func CardTool() Tool {
	return cardToolImpl()
}

func StickyTool() Tool {
	return stickyToolImpl()
}

func ShapeTool(s ShapeKind) Tool {
	return shapeToolImpl(s)
}

func PenTool() Tool {
	return penToolImpl()
}

func HighlighterTool() Tool {
	return highlighterToolImpl()
}

func EraserTool() Tool {
	return eraserToolImpl()
}

func StickerTool(id string) Tool {
	return stickerToolImpl(id)
}

func ArrowTool() Tool {
	return arrowToolImpl()
}

func TimelineTool() Tool {
	return timelineToolImpl()
}

func TableTool() Tool {
	return tableToolImpl()
}

// NewElementAppearState constructs an ElementAppearState with clamped delay and duration.
func NewElementAppearState(delaySecs, durationSecs float32) ElementAppearState {
	return newElementAppearStateImpl(delaySecs, durationSecs)
}

// ParseAnyBoardJSON parses either a JSON Canvas 1.0 document ({"nodes":[...],"edges":[...]})
// or a native VibeValley BoardDoc ({"version":1,"elements":{...}}) into a unified BoardDoc.
func ParseAnyBoardJSON(raw []byte) (BoardDoc, error) {
	return parseAnyBoardJSONImpl(raw)
}

// MeasureTextSpan estimates advance width of mixed CJK + Latin text for consistent SVG and canvas alignment.
func MeasureTextSpan(text string, fontSize float64, bold bool) float64 {
	return measureTextSpanImpl(text, fontSize, bold)
}

// WrapText wraps text into at most maxLines lines within maxWidth, avoiding CJK orphans and adding ellipsis when truncated.
func WrapText(text string, maxWidth, fontSize float64, bold bool, maxLines int) []string {
	return wrapTextImpl(text, maxWidth, fontSize, bold, maxLines)
}

// LocateHighlightSpan splits text around highlight and computes the pill offset and width.
func LocateHighlightSpan(text, highlight string, fontSize, totalBoxW float64, align TextAlign) (HighlightSpan, bool) {
	return locateHighlightSpanImpl(text, highlight, fontSize, totalBoxW, align)
}

// LayoutCard lays out title and body text inside rect, accounting for optional perched top stickers.
func LayoutCard(rect Rect2, title, body string, hasTopSticker bool) CardTextLayout {
	return layoutCardImpl(rect, title, body, hasTopSticker)
}

// LayoutTable computes column count, width, header height, and row height for a TableElement.
func LayoutTable(rect Rect2, headers []string, rows [][]string) TableLayout {
	return layoutTableImpl(rect, headers, rows)
}

// ResolveArrowLabelPositions resolves non-overlapping world positions for all labeled arrows in doc.
func ResolveArrowLabelPositions(doc *BoardDoc, lookup map[ElementID]Rect2) map[ElementID]Point2 {
	return resolveArrowLabelPositionsImpl(doc, lookup)
}

// BuildSpatialIndex constructs a uniform-grid SpatialIndex for doc.
func BuildSpatialIndex(doc *BoardDoc) SpatialIndex {
	return buildSpatialIndexImpl(doc)
}

// ResolveStickerSVG prefers valid custom SVG markup over a built-in sticker ID.
func ResolveStickerSVG(sticker, customSVG *string) (string, bool) {
	return resolveStickerSVGImpl(sticker, customSVG)
}

// TemplateCopyZh returns Simplified Chinese starter template copy.
func TemplateCopyZh() TemplateCopy {
	return templateCopyZhImpl()
}

// TemplateCopyEn returns English starter template copy.
func TemplateCopyEn() TemplateCopy {
	return templateCopyEnImpl()
}

// BuildTemplateDoc constructs a starter BoardDoc with sequential z-order and auto-parented container children.
func BuildTemplateDoc(kind TemplateKind, copy *TemplateCopy) BoardDoc {
	return buildTemplateDocImpl(kind, copy)
}

// DefaultBoardDoc constructs an empty BoardDoc with canonical defaults.
func DefaultBoardDoc() BoardDoc {
	return defaultBoardDocImpl()
}

// NewBoardDoc creates a new empty board with the given title.
func NewBoardDoc(title string) BoardDoc {
	return newBoardDocImpl(title)
}

// NewElementRecord constructs an ElementRecord with default metadata.
func NewElementRecord(id ElementID, kind ElementKind) ElementRecord {
	return newElementRecordImpl(id, kind)
}

// NewPoint2 constructs a Point2.
func NewPoint2(x, y float64) Point2 {
	return newPoint2Impl(x, y)
}

// NewRect2 constructs a Rect2.
func NewRect2(x, y, w, h float64) Rect2 {
	return newRect2Impl(x, y, w, h)
}

// Rect2FromCorners builds the smallest Rect2 containing a and b.
func Rect2FromCorners(a, b Point2) Rect2 {
	return rect2FromCornersImpl(a, b)
}

// NewScreenRect constructs a ScreenRect.
func NewScreenRect(x, y, w, h float32) ScreenRect {
	return newScreenRectImpl(x, y, w, h)
}

// RotatePoint rotates pt around origin by angleDeg degrees clockwise.
func RotatePoint(pt, origin Point2, angleDeg float64) Point2 {
	return rotatePointImpl(pt, origin, angleDeg)
}

// WbFillFromWire normalizes a wire fill name or custom color string.
func WbFillFromWire(raw string) WbFill {
	return wbFillFromWireImpl(raw)
}

// BoundEndpoint constructs a bound ArrowEndpoint.
func BoundEndpoint(id ElementID, side *AnchorSide) ArrowEndpoint {
	return boundEndpointImpl(id, side)
}

// BoundEndpointSide constructs a bound ArrowEndpoint with an explicit side.
func BoundEndpointSide(id ElementID, side AnchorSide) ArrowEndpoint {
	return boundEndpointSideImpl(id, side)
}

// FreeEndpoint constructs an unbound ArrowEndpoint at pt.
func FreeEndpoint(pt Point2) ArrowEndpoint {
	return freeEndpointImpl(pt)
}

// ParseShapeKind parses a wire shape kind name (defaults to Card).
func ParseShapeKind(raw string) ShapeKind {
	return parseShapeKindImpl(raw)
}
