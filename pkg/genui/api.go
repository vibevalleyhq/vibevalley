package genui

import (
	"context"
	"encoding/json"
	"maps"
	"time"

	"github.com/MoeForge/moejs"
	"vibevalley.dev/vibevalley/pkg/js"
)

// TranspileTSX rewrites JSX element and fragment syntax (`<Card ...>...</Card>`, `<>...</>`)
// into `__jsx(...)` calls while preserving TypeScript annotations and 1:1 line numbers.
func TranspileTSX(src string) (string, bool) { return transpileTSXSource(src) }

// CompileTSX compiles a TypeScript/TSX Intelligent UI source string into a linked,
// immutable moejs ES Module backed exclusively by the virtual `"vv:ui"` SDK module.
func CompileTSX(src string) (*moejs.Module, error) { return compileLinkedTSXModule(src) }

// HealStreamingTSX auto-closes an incomplete streaming TypeScript/TSX source string
// across complete JSX tag checkpoints and returns a linked moejs ES Module when ready.
func HealStreamingTSX(src string) (*moejs.Module, bool) { return healStreamingTSXImpl(src) }

// StreamingShellHint summarizes already-visible header metadata and declared UI sections
// from an incomplete streaming TSX source string so hosts can mount a Card-first progressive
// shell immediately upon opening a ```ui fence.
type StreamingShellHint struct {
	Title       string
	Subtitle    string
	MetricCols  int
	HasControls bool
	HasMetrics  bool
	HasChart    bool
	HasTable    bool
}

// InspectStreamingShell extracts progressive Card-first shell hints from a partial TSX stream.
func InspectStreamingShell(src string) StreamingShellHint { return inspectStreamingShellImpl(src) }

// InteractivePrompt returns the canonical system prompt teaching models to emit
// modern TypeScript/TSX Intelligent UI inside ```ui fences.
func InteractivePrompt() string { return interactivePromptImpl() }

// CollabEntryKey returns the canonical collaborative CRDT state entry key ("widget:<stateKey>").
func CollabEntryKey(stateKey string) string { return formatCollabKey(stateKey) }

// CompileCanvas2DSVG compiles declarative `<Canvas2D>` commands into safe escaped SVG markup.
func CompileCanvas2DSVG(width, height float32, commands []CanvasCmd, fontFamily string) string {
	return compileCanvas2DSVGImpl(width, height, commands, fontFamily)
}

// Limits bounds CPU, memory, call-stack, and determinism settings for one moejs evaluation turn.
type Limits struct {
	MaxMemoryBytes int
	MaxCallStack   int
	Timeout        time.Duration
	TaskMode       bool
	Deterministic  *js.DeterministicConfig
}

// DefaultLimits returns standard 25ms / 16MiB interactive sandbox limits.
func DefaultLimits() Limits {
	return Limits{MaxMemoryBytes: defaultMaxMemoryBytes, MaxCallStack: defaultMaxCallStack, Timeout: defaultTimeout}
}

// TaskLimits returns opt-in 500ms task-mode sandbox limits.
func TaskLimits() Limits {
	l := DefaultLimits()
	l.Timeout, l.TaskMode = defaultTaskTimeout, true
	return l
}

// Context provides read-only theme, locale, props, and document metadata to Intelligent UI modules.
type Context struct {
	Dark         bool            `json:"dark"`
	ReduceMotion bool            `json:"reduceMotion"`
	Locale       string          `json:"locale,omitempty"`
	Props        json.RawMessage `json:"props,omitempty"`
	Note         json.RawMessage `json:"note,omitempty"`
	Base         json.RawMessage `json:"base,omitempty"`
	Issue        json.RawMessage `json:"issue,omitempty"`
}

// BuildContext constructs Context from optional props JSON, host context JSON, and theme flags.
func BuildContext(propsJSON, contextJSON string, dark, reduceMotion bool) Context {
	return buildHostContext(propsJSON, contextJSON, dark, reduceMotion)
}

// ActionPayload holds typed fields emitted by `actions.*` from an Intelligent UI module.
type ActionPayload struct {
	Text    string `json:"text,omitempty"`
	Path    string `json:"path,omitempty"`
	Href    string `json:"href,omitempty"`
	Content string `json:"content,omitempty"`
	Summary string `json:"summary,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Message string `json:"message,omitempty"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Source  string `json:"source,omitempty"`
}

// Action represents one host action emitted by `actions.*` during an Intelligent UI turn.
type Action struct {
	Name    string        `json:"action"`
	Payload ActionPayload `json:"payload"`
}

// FaultKind classifies compilation, linking, or sandbox execution errors.
type FaultKind string

const (
	FaultEmpty    FaultKind = "emptySource"
	FaultSyntax   FaultKind = "syntax"
	FaultRuntime  FaultKind = "runtime"
	FaultTimeout  FaultKind = "timeout"
	FaultMemory   FaultKind = "outOfMemory"
	FaultSecurity FaultKind = "security"
	FaultOutput   FaultKind = "invalidOutput"
)

// BadgeLabel returns the human-readable fault badge label.
func (k FaultKind) BadgeLabel() string { return faultBadgeLabel(k) }

// FaultError describes a structured compile, link, or runtime error in an Intelligent UI block.
type FaultError struct {
	Kind    FaultKind `json:"kind"`
	Message string    `json:"message"`
	Line    int       `json:"line,omitempty"`
	Column  int       `json:"column,omitempty"`
}

func (f *FaultError) Error() string { return formatFaultError(f) }

// LocationHint formats `"line N[, col M]"` when source coordinates are available.
func (f *FaultError) LocationHint() string { return formatFaultLocation(f) }

// ChartHitEvent is delivered to `<Chart onSelect={(hit) => ...} />` when a user clicks a datum.
type ChartHitEvent struct {
	Index          int     `json:"index"`
	Label          string  `json:"label"`
	SeriesIndex    int     `json:"seriesIndex"`
	SeriesName     string  `json:"seriesName"`
	Value          float64 `json:"value"`
	FormattedValue string  `json:"formattedValue"`
}

// CanvasCmd is a declarative vector draw operation inside `<Canvas2D commands={[...]} />`.
type CanvasCmd struct {
	Op          string   `json:"op"`
	X           float32  `json:"x,omitempty"`
	Y           float32  `json:"y,omitempty"`
	W           float32  `json:"w,omitempty"`
	H           float32  `json:"h,omitempty"`
	Rx          *float32 `json:"rx,omitempty"`
	Cx          float32  `json:"cx,omitempty"`
	Cy          float32  `json:"cy,omitempty"`
	R           float32  `json:"r,omitempty"`
	X1          float32  `json:"x1,omitempty"`
	Y1          float32  `json:"y1,omitempty"`
	X2          float32  `json:"x2,omitempty"`
	Y2          float32  `json:"y2,omitempty"`
	Text        string   `json:"text,omitempty"`
	Size        *float32 `json:"size,omitempty"`
	D           string   `json:"d,omitempty"`
	Fill        string   `json:"fill,omitempty"`
	Stroke      string   `json:"stroke,omitempty"`
	StrokeWidth *float32 `json:"strokeWidth,omitempty"`
}

// Tone selects semantic Papertrails styling on controls, metrics, and badges.
type Tone string

const (
	ToneDefault  Tone = "default"
	ToneMuted    Tone = "muted"
	ToneAccent   Tone = "accent"
	TonePositive Tone = "positive"
	ToneWarning  Tone = "warning"
	ToneDanger   Tone = "danger"
)

// TextSize selects typography scale for Text nodes.
type TextSize string

const (
	TextXS TextSize = "xs"
	TextSM TextSize = "sm"
	TextMD TextSize = "md"
	TextLG TextSize = "lg"
	TextXL TextSize = "xl"
)

// Pt returns the point size for s.
func (s TextSize) Pt() float32 { return resolveTextSizePt(s) }

// Align controls cross-axis alignment on Row and Col containers.
type Align string

const (
	AlignStart   Align = "start"
	AlignCenter  Align = "center"
	AlignEnd     Align = "end"
	AlignStretch Align = "stretch"
)

// Justify controls main-axis distribution on Row containers.
type Justify string

const (
	JustifyStart   Justify = "start"
	JustifyCenter  Justify = "center"
	JustifyEnd     Justify = "end"
	JustifyBetween Justify = "between"
)

// TextAlign controls column alignment inside Table nodes.
type TextAlign string

const (
	TextAlignLeft   TextAlign = "left"
	TextAlignCenter TextAlign = "center"
	TextAlignRight  TextAlign = "right"
)

// TabItem describes one page inside a `<Tabs>` node.
type TabItem struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	OnSelect string `json:"onSelect,omitempty"`
	Children []Node `json:"children,omitempty"`
}

// SelectOption describes one selectable choice inside `<Select>` or `<Segmented>`.
type SelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// TableColumn describes one column header in `<Table>`.
type TableColumn struct {
	Label string    `json:"label"`
	Align TextAlign `json:"align,omitempty"`
}

// Node is the strongly-typed declarative UI tree emitted by a sandboxed TSX module.
type Node struct {
	Kind          string          `json:"kind"`
	Key           string          `json:"key,omitempty"`
	Title         string          `json:"title,omitempty"`
	Subtitle      string          `json:"subtitle,omitempty"`
	Label         string          `json:"label,omitempty"`
	Text          string          `json:"text,omitempty"`
	Value         json.RawMessage `json:"value,omitempty"`
	Delta         string          `json:"delta,omitempty"`
	DeltaTone     Tone            `json:"deltaTone,omitempty"`
	Tone          Tone            `json:"tone,omitempty"`
	Size          TextSize        `json:"size,omitempty"`
	Align         Align           `json:"align,omitempty"`
	Justify       Justify         `json:"justify,omitempty"`
	Columns       int             `json:"columns,omitempty"`
	Gap           *float32        `json:"gap,omitempty"`
	Wrap          *bool           `json:"wrap,omitempty"`
	Mono          bool            `json:"mono,omitempty"`
	Bold          bool            `json:"bold,omitempty"`
	Active        string          `json:"active,omitempty"`
	Selected      bool            `json:"selected,omitempty"`
	Disabled      bool            `json:"disabled,omitempty"`
	Checked       bool            `json:"checked,omitempty"`
	SelectedValue string          `json:"selectedValue,omitempty"`
	Before        string          `json:"before,omitempty"`
	After         string          `json:"after,omitempty"`
	Unit          string          `json:"unit,omitempty"`
	Placeholder   string          `json:"placeholder,omitempty"`
	Language      string          `json:"language,omitempty"`
	Code          string          `json:"code,omitempty"`
	Source        string          `json:"source,omitempty"`
	MaxWidth      *float32        `json:"maxWidth,omitempty"`
	Markup        string          `json:"markup,omitempty"`
	Commands      []CanvasCmd     `json:"commands,omitempty"`
	Min           *float64        `json:"min,omitempty"`
	Max           *float64        `json:"max,omitempty"`
	Step          *float64        `json:"step,omitempty"`
	Width         *float32        `json:"width,omitempty"`
	Height        *float32        `json:"height,omitempty"`
	Options       []SelectOption  `json:"options,omitempty"`
	Tabs          []TabItem       `json:"tabs,omitempty"`
	TableColumns  []TableColumn   `json:"tableColumns,omitempty"`
	Rows          [][]string      `json:"rows,omitempty"`
	SelectedRow   *int            `json:"selectedRow,omitempty"`
	Spec          json.RawMessage `json:"spec,omitempty"`
	SelectedIndex *int            `json:"selectedIndex,omitempty"`
	Ranges        []string        `json:"ranges,omitempty"`
	ActiveRange   string          `json:"activeRange,omitempty"`
	OnPress       string          `json:"onPress,omitempty"`
	OnChange      string          `json:"onChange,omitempty"`
	OnSubmit      string          `json:"onSubmit,omitempty"`
	OnSelect      string          `json:"onSelect,omitempty"`
	OnRange       string          `json:"onRange,omitempty"`
	Children      []Node          `json:"children,omitempty"`
}

// ValueString decodes Value (or Text fallback) as a display string.
func (n Node) ValueString() string { return decodeNodeString(n) }

// ValueFloat64 decodes Value as a finite float64, defaulting to 0.
func (n Node) ValueFloat64() float64 { return decodeNodeFloat64(n) }

// Outcome holds one evaluated UI tree snapshot, serialized hook state, and emitted host actions.
type Outcome struct {
	Tree    Node                       `json:"tree"`
	State   map[string]json.RawMessage `json:"state"`
	Actions []Action                   `json:"actions,omitempty"`
}

// Eval evaluates a complete TypeScript/TSX Intelligent UI module inside an isolated moejs realm.
func Eval(ctx context.Context, source string, state map[string]json.RawMessage, ctxInfo Context, limits Limits) (*Outcome, *FaultError) {
	return evalImpl(ctx, source, state, ctxInfo, limits)
}

// Session manages stateful streaming TSX reconciliation, event dispatch, and host actions.
type Session struct {
	source       string
	activeModule *moejs.Module
	streaming    bool
	state        map[string]json.RawMessage
	userKeys     map[string]bool
	lastTree     *Node
	lastActions  []Action
	fault        *FaultError
	generation   uint64
	stateRev     uint64
	limits       Limits
}

// NewSession creates an isolated stateful Session for a TSX Intelligent UI block.
func NewSession() *Session { return NewSessionWithState(nil) }

// NewSessionWithState creates a Session pre-populated with optional persisted/CRDT state.
func NewSessionWithState(initial map[string]json.RawMessage) *Session {
	return newSessionFromState(initial)
}

// SetLimits configures custom sandbox limits (such as TaskLimits or Deterministic) on s.
func (s *Session) SetLimits(l Limits) { s.limits = l }

// Tree returns the latest reconciled UI node tree (or nil while awaiting initial JSX tokens).
func (s *Session) Tree() *Node { return s.lastTree }

// Fault returns any terminal syntax, link, or runtime fault.
func (s *Session) Fault() *FaultError { return s.fault }

// Streaming reports whether the block is currently streaming tokens.
func (s *Session) Streaming() bool { return s.streaming }

// IsComplete reports whether streaming has finished without any fault and produced a valid UI tree.
func (s *Session) IsComplete() bool { return !s.streaming && s.fault == nil && s.lastTree != nil }

// Generation returns the monotonically increasing UI tree revision counter.
func (s *Session) Generation() uint64 { return s.generation }

// StateRevision returns the monotonically increasing user state revision counter.
func (s *Session) StateRevision() uint64 { return s.stateRev }

// StateSnapshot returns a shallow copy of the current serialized state map.
func (s *Session) StateSnapshot() map[string]json.RawMessage { return maps.Clone(s.state) }

// StateJSON returns the serialized JSON representation of the current state map.
func (s *Session) StateJSON() string { return s.encodeStateJSON() }

// ResetState clears all hook state and active faults, forcing a clean re-evaluation on next Sync.
func (s *Session) ResetState() { s.resetSessionState() }

// DrainActions returns and clears any host actions emitted during the most recent Sync or Dispatch.
func (s *Session) DrainActions() []Action { return s.drainSessionActions() }

// Sync updates the session with the latest streamed or completed TSX source.
func (s *Session) Sync(ctx context.Context, source string, streaming bool, ctxInfo Context) bool {
	return s.syncImpl(ctx, source, streaming, ctxInfo)
}

// Dispatch invokes an event handler against the active compiled module.
func (s *Session) Dispatch(ctx context.Context, handlerID string, payloadJSON json.RawMessage, ctxInfo Context) (*Node, *FaultError) {
	return s.dispatchImpl(ctx, handlerID, payloadJSON, ctxInfo)
}
