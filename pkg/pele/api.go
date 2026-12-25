package pele

type FlowchartConfig struct {
	Curve         *string
	NodeSpacing   *float64
	RankSpacing   *float64
	WrappingWidth *float64
	InheritDir    bool
	UseMaxWidth   *bool
}

type MessageAlign int

const (
	MessageAlignCenter MessageAlign = iota
	MessageAlignLeft
	MessageAlignRight
)

type SequenceConfig struct {
	Wrap                   bool
	MirrorActors           *bool
	RightAngles            bool
	ActorMargin            *float64
	Width                  *float64
	Height                 *float64
	MessageMargin          *float64
	NoteMargin             *float64
	BoxMargin              *float64
	MessageAlign           *MessageAlign
	ShowSequenceNumbers    bool
	HideUnusedParticipants bool
	UseMaxWidth            *bool
}

type PieConfig struct {
	TextPosition   *float64
	DonutHole      *float64
	LegendPosition *string
	UseMaxWidth    *bool
}

type GanttConfig struct {
	DisplayMode *string
	UseMaxWidth *bool
}

type ThemeVariables struct {
	Values             map[string]string
	XYPlotColorPalette *string
}

// DiagramConfig holds typed configuration decoded once at the front-matter / directive boundary.
type DiagramConfig struct {
	Wrap                 *bool
	Flowchart            FlowchartConfig
	Sequence             SequenceConfig
	Pie                  PieConfig
	Gantt                GanttConfig
	ThemeVariables       ThemeVariables
	UseMaxWidthBySection map[string]bool
	Sections             map[string]*YamlMap
}

// DiagramType enumerates all 33 supported Mermaid diagram families.
type DiagramType int

const (
	DiagramFlowchart DiagramType = iota
	DiagramSequence
	DiagramClass
	DiagramState
	DiagramEr
	DiagramPie
	DiagramGantt
	DiagramGitGraph
	DiagramMindmap
	DiagramTimeline
	DiagramJourney
	DiagramXyChart
	DiagramQuadrantChart
	DiagramRequirement
	DiagramC4
	DiagramSankey
	DiagramBlock
	DiagramPacket
	DiagramKanban
	DiagramArchitecture
	DiagramRadar
	DiagramTreemap
	DiagramInfo
	DiagramAgentflow
	DiagramUsecase
	DiagramRailroad
	DiagramTreeView
	DiagramVenn
	DiagramCynefin
	DiagramWardley
	DiagramSwimlane
	DiagramIshikawa
	DiagramEventModeling
)

// MermaidType preserves the specific Mermaid syntax variant detected.
type MermaidType int

const (
	MermaidFlowchartElk MermaidType = iota
	MermaidFlowchartV2
	MermaidMindmap
	MermaidArchitecture
	MermaidAgentflow
	MermaidC4
	MermaidKanban
	MermaidClassDiagram
	MermaidEr
	MermaidGantt
	MermaidInfo
	MermaidPie
	MermaidRequirement
	MermaidSequence
	MermaidSwimlane
	MermaidTimeline
	MermaidGitGraph
	MermaidStateDiagram
	MermaidJourney
	MermaidQuadrantChart
	MermaidSankey
	MermaidPacket
	MermaidXyChart
	MermaidBlock
	MermaidEventModeling
	MermaidTreeView
	MermaidRadar
	MermaidIshikawa
	MermaidTreemap
	MermaidRailroad
	MermaidRailroadEbnf
	MermaidRailroadAbnf
	MermaidRailroadPeg
	MermaidVenn
	MermaidWardley
	MermaidCynefin
	MermaidUsecase
)

type Detected struct {
	DiagramType DiagramType
	MermaidType MermaidType
}

// Detect returns the detected DiagramType for cleaned Mermaid text.
func Detect(cleaned string) (DiagramType, bool) {
	d, ok := detectDiagram(cleaned)
	return d.DiagramType, ok
}

type ErrorCode int

const (
	ErrorUnsupportedDiagram ErrorCode = iota
	ErrorSyntax
	ErrorSemantic
	ErrorLimit
)

type SourceLocation struct {
	Line    int
	Column  int
	Snippet string
}

type Error struct {
	Message     string
	Code        ErrorCode
	DiagramType *DiagramType
	MermaidType *MermaidType
	Line        int
	Column      int
	Snippet     string
}

type LinkTargetKind uint8

const (
	LinkTargetNone LinkTargetKind = iota
	LinkTargetIssue
	LinkTargetNote
	LinkTargetURL
)

// DiagramLinkTarget is a structured link target extracted from click hrefs or inline labels.
type DiagramLinkTarget struct {
	Kind   LinkTargetKind
	Issue  uint32
	NoteID string
	Alias  string
	URL    string
}

type DiagramNodeHit struct {
	ID         string
	Label      string
	X, Y, W, H float64 // Normalized [0.0, 1.0]
	LinkTarget *DiagramLinkTarget
}

type DiagramEdgeHit struct {
	ID         string
	FromID     string
	ToID       string
	Label      string
	X, Y, W, H float64
	Points     [][2]float64 // Normalized [0.0, 1.0]
}

type DiagramConnectivity struct {
	UpstreamNodes   []int
	DownstreamNodes []int
	UpstreamEdges   []int
	DownstreamEdges []int
}

type DiagramHitMap struct {
	Width      float64
	Height     float64
	Nodes      []DiagramNodeHit
	Edges      []DiagramEdgeHit
	Upstream   map[string][]int
	Downstream map[string][]int
}

// TextStyle is a bitmask of inline font/decoration flags.
type TextStyle uint8

const (
	TextStyleNone      TextStyle = 0
	TextStyleBold      TextStyle = 1
	TextStyleItalic    TextStyle = 2
	TextStyleMono      TextStyle = 4
	TextStyleSub       TextStyle = 8
	TextStyleSup       TextStyle = 16
	TextStyleUnderline TextStyle = 32
)

// TextMeasurer is a pluggable text width measurement interface.
type TextMeasurer interface {
	Width(text string, size float64, style TextStyle) float64
}

type IconResolver func(name string) string

type MathSvg struct {
	SVG    string
	Width  float64
	Height float64
}

type MathResolver func(tex string, fontSize float64) *MathSvg

type MonospacePart uint8

const (
	MonoMembers MonospacePart = iota
	MonoAttributes
	MonoFiles
	MonoMessages
)

type RenderOptions struct {
	Measurer            TextMeasurer
	ThemeMode           ThemeMode
	FontFamily          string
	FontFamilyMono      string
	Monospace           []MonospacePart
	FontSize            *float64
	IDPrefix            string
	Responsive          *bool
	MaxWidth            *float64
	AutoDirection       *bool
	DirectionBreakpoint *float64
	Padding             *float64
	Limit               int
	OutputLimit         int
	MaxEdges            int
	LinkSchemes         []string
	ImageSchemes        []string
	DisableLinks        bool
	DisableImages       bool
	LinkRel             *string
	Icons               IconResolver
	Math                MathResolver
	Config              *DiagramConfig
	NowMs               *int64
}

type LinkInfo struct {
	ID       string
	Href     string
	Internal bool
}

type RenderResult struct {
	DiagramType DiagramType
	MermaidType MermaidType
	SVG         string
	Width       float64
	Height      float64
	Links       []LinkInfo
	HitMap      DiagramHitMap
	Theme       *SvgTheme
}

func Render(text string, options RenderOptions) (*RenderResult, *Error) {
	return defaultRegistry().Render(text, options)
}

// PaintOptions controls direct GPU rendering of a Pele diagram onto a mygo/ui *ui.Painter.
type PaintOptions struct {
	Scale          float64 // 0 => auto-fit to bounds
	OffsetX        float64
	OffsetY        float64
	HoverNodeID    string
	SelectedNodeID string
	HighlightColor string
	DimOpacity     float32
}

// DrawStyle captures resolved visual styling for vector primitives in the dual rendering IR.
type DrawStyle struct {
	Fill          string
	Stroke        string
	StrokeWidth   float64
	Opacity       float64
	FillOpacity   float64
	StrokeOpacity float64
	DashArray     []float64
	LineCap       string
	LineJoin      string
	FontSize      float64
	FontWeight    string
	FontStyle     string
	FontFamily    string
	TextAnchor    string
}

type DrawOpKind uint8

const (
	OpRect DrawOpKind = iota
	OpCircle
	OpEllipse
	OpLine
	OpPolygon
	OpPath
	OpText
	OpPushGroup
	OpPopGroup
)

// DrawOp is a strongly typed 2D vector drawing instruction in the Scene IR.
type DrawOp struct {
	Kind      DrawOpKind
	X, Y      float64
	W, H      float64
	RX, RY    float64
	X2, Y2    float64
	Points    [][2]float64
	Closed    bool
	PathData  string
	Text      string
	ClassName string
	DataID    string
	Style     DrawStyle
}

// RenderTarget is the dual rendering backend interface implemented by SceneRecorder, SVGTarget, and MyGoPainterTarget.
type RenderTarget interface {
	Begin(width, height float64, bg string)
	DrawRect(x, y, w, h, rx, ry float64, style DrawStyle)
	DrawCircle(cx, cy, r float64, style DrawStyle)
	DrawEllipse(cx, cy, rx, ry float64, style DrawStyle)
	DrawLine(x1, y1, x2, y2 float64, style DrawStyle)
	DrawPolygon(points [][2]float64, closed bool, style DrawStyle)
	DrawPath(d string, style DrawStyle)
	DrawText(x, y float64, text string, style DrawStyle)
	PushGroup(tx, ty float64, className, dataID string, style DrawStyle)
	PopGroup()
}

// Scene is a retained sequence of 2D vector primitives that can replay into any RenderTarget (SVG or mygo/ui Painter).
type Scene struct {
	Width  float64
	Height float64
	Bg     string
	Ops    []DrawOp
}

type InkTone uint8

const (
	InkNone InkTone = iota
	InkOnLight
	InkOnDark
)

type PaletteOverrides struct {
	Style  string
	Colors [paletteSlots]string
	Inks   [paletteSlots]InkTone
}

type ThemePalette struct {
	Bg             string    `json:"bg"`
	Fg             string    `json:"fg"`
	Muted          string    `json:"muted"`
	Line           string    `json:"line"`
	Surface        string    `json:"surface"`
	SurfaceAlt     string    `json:"surface_alt"`
	Border         string    `json:"border"`
	Accent         string    `json:"accent"`
	Critical       string    `json:"critical"`
	FgOnLight      string    `json:"fg_on_light"`
	FgOnDark       string    `json:"fg_on_dark"`
	Series         [8]string `json:"series"`
	Radius         float64   `json:"radius"`
	FontFamily     string    `json:"font_family"`
	FontFamilyMono string    `json:"font_family_mono"`
	TitleWeight    string    `json:"title_weight"`
	HeadingWeight  string    `json:"heading_weight"`
	BoldWeight     string    `json:"bold_weight"`
}

type ThemeModeKind uint8

const (
	ThemeModeResolved ThemeModeKind = iota
	ThemeModeCSSVariables
)

type ThemeMode struct {
	Kind    ThemeModeKind
	Palette ThemePalette
}

func ThemeModeLight() ThemeMode {
	return ThemeMode{Kind: ThemeModeResolved, Palette: lightPalette()}
}

func ThemeModeDark() ThemeMode {
	return ThemeMode{Kind: ThemeModeResolved, Palette: darkPalette()}
}

type SvgTheme struct {
	mode           ThemeMode
	fontFamily     string
	fontFamilyMono string
}

// YamlKind identifies the variant of a YamlValue.
type YamlKind uint8

const (
	YamlNull YamlKind = iota
	YamlBool
	YamlNumber
	YamlString
	YamlSeq
	YamlMapKind
)

// YamlEntry is one ordered key/value pair in a YamlMap.
type YamlEntry struct {
	Key   string
	Value YamlValue
}

// YamlMap preserves insertion order like Rust's IndexMap<String, YamlValue>.
type YamlMap struct {
	Entries []YamlEntry
	index   map[string]int
}

// YamlValue is the boundary representation for YAML front matter and `@{ ... }` metadata.
type YamlValue struct {
	Kind   YamlKind
	Bool   bool
	Number float64
	Str    string
	Seq    []YamlValue
	Map    *YamlMap
}
