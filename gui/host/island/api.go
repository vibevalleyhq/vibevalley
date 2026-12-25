package island

import (
	"context"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"io"
	"os/exec"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// ComputerFeedback is transient RPC feedback. Only InboxSlice can confirm a stop.
type ComputerFeedback uint8

const (
	ComputerIdle ComputerFeedback = iota
	ComputerStopping
	ComputerResetting
	ComputerChecking
	ComputerStopUnknown
	ComputerStateUnknown
)

const (
	ComputerStop    = "computer:stop"
	ComputerResume  = "computer:resume"
	ComputerDetails = "computer:details"
)

// Mode selects the Dynamic Island flyout presentation state.
type Mode uint8

const (
	IslandHidden Mode = iota
	IslandCompact
	IslandExpanded
)

// BackendKind reports whether the Dynamic Island is driven by the native macOS
// apps/island Swift companion binary or the cross-platform pure-Go MyGo flyout.
type BackendKind string

const (
	IslandBackendNativeMacHelper BackendKind = "macos-swift-helper"
	IslandBackendMyGoFlyout      BackendKind = "mygo-flyout"
)

// Snapshot captures lightweight glance data displayed by RenderIslandView.
type Snapshot struct {
	Mode          Mode
	ActiveAgents  int
	RunningTitle  string
	StatusSummary string
	VoiceActive   bool
	VoiceMuted    bool
	UnreadCount   int
	Dark          bool
}

// Actions handles user interactions on the lightweight RenderIslandView flyout.
type Actions struct {
	OnToggleExpand func()
	OnOpenMain     func()
	OnToggleMute   func()
	OnEndVoice     func()
}

// Controller unifies the macOS native apps/island Swift companion process and the
// full-parity cross-platform pure-Go mygo/ui + mygo/ui/shader Dynamic Island flyout.
type Controller struct {
	mu          sync.RWMutex
	host        *platform.Host
	helper      *HelperProcess
	helperBin   string
	backend     BackendKind
	settings    hostproto.HostIslandSettings
	glance      hostproto.HostIslandGlance
	hasGlance   bool
	targets     map[string]ClickTarget
	targetOrder []string
	hover       HoverIntentState
	lastPulse   GlancePulse
	onOpenIssue func(issueID string)
	onChange    func()

	tasks               *kitcore.TaskGroup
	closed              bool
	consecutiveFailures int
	maxRestarts         int
	baseBackoff         time.Duration
	lastStartAt         time.Time
}

// HelperProcess drives a native macOS VibeValleyIsland helper process (or injected test pipes)
// over its JSON-lines stdin/stdout protocol using coalesced latest-frame delivery, stderr logging,
// cmd.Wait() reaping, and a 300ms clean-EOF teardown grace window before SIGKILL.
type HelperProcess struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	latest     string
	lastSent   string
	lastGlance hostproto.HostIslandGlance
	hasFrame   bool
	notify     chan struct{}
	exited     chan struct{}
	onExit     func(error)
	tasks      *kitcore.TaskGroup
	cancel     context.CancelFunc
	closed     bool
	closeOnce  sync.Once
}

// Rect is a screen-space rectangle in logical points (origin bottom-left on macOS AppKit,
// matching apps/island/Sources/IslandCore/Geometry.swift).
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// ScreenShape describes display geometry needed to anchor the Dynamic Island.
type ScreenShape struct {
	Frame         Rect
	Notch         *Rect
	MenuBarHeight float64
}

// Exact layout constants matching apps/island/Sources/IslandCore/Geometry.swift.
const (
	islandWing                  float64 = 116
	islandMinimalWing           float64 = 64
	IslandTabWidth              float64 = 250
	IslandMinimalTabWidth       float64 = 172
	IslandOpenWidth             float64 = 440
	IslandRowHeight             float64 = 46
	IslandOverflowFooterHeight  float64 = 24
	IslandOpenPadding           float64 = 10
	islandMaxRows               int     = 6
	islandClosedEarRadius       float64 = 7
	islandOpenEarRadius         float64 = 11
	islandCanvasHorizontalBleed float64 = 32
	islandCanvasBottomBleed     float64 = 34
	islandHoverIntentDelay              = 65 * time.Millisecond
	islandCloseGraceDelay               = 260 * time.Millisecond
)

// TargetKind discriminates what a Dynamic Island row click should open.
type TargetKind uint8

const (
	IslandTargetIssue TargetKind = iota
	IslandTargetInbox
	IslandTargetWorkspaceSession
	IslandTargetChannel
	IslandTargetOrchestrator
	IslandTargetSessionRun
	IslandTargetComputerDetails
)

// ClickTarget describes the resolved navigation destination for a Dynamic Island row ID.
type ClickTarget struct {
	Kind      TargetKind
	IssueID   string
	SessionID string
	ChannelID string
	AgentID   string
	Repo      string
	Cwd       string
	Runtime   string
}

// GlancePulseKind classifies the most salient transition between two consecutive glances.
type GlancePulseKind string

const (
	PulseNone            GlancePulseKind = "none"
	PulseUrgentArrived   GlancePulseKind = "urgentArrived"
	PulseWorkStarted     GlancePulseKind = "workStarted"
	PulseActivityChanged GlancePulseKind = "activityChanged"
	PulseAllClear        GlancePulseKind = "allClear"
)

// GlancePulse describes the micro-animation trigger emitted by DiffGlance.
type GlancePulse struct {
	Kind     GlancePulseKind
	Tone     string
	Activity hostproto.HostIslandActivityKind
}

// HoverIntentState tracks hover-intent dwell (65ms), exit grace (260ms), drag guard,
// and post-click suppression until pointer exit — matching Controller in Island.swift.
type HoverIntentState struct {
	Open                       bool
	PointerInside              bool
	SuppressedUntilPointerExit bool

	hoverEnteredAt time.Time
	hoverArmed     bool
	leftAt         time.Time
	closeArmed     bool
}

// ObsidianAuraShader holds the compiled Kage shader and cached uniform handles.
type ObsidianAuraShader struct {
	Shader    *shader.Shader
	Time      shader.Uniform
	Intensity shader.Uniform
	Expanded  shader.Uniform
	Accent    shader.Uniform
}

// ViewModel holds all visual state for rendering the pure-Go Dynamic Island.
type ViewModel struct {
	Glance       hostproto.HostIslandGlance
	Open         bool
	HasNotch     bool
	NotchWidth   float32
	StripHeight  float32
	NowMs        int64
	AnimTimeSec  float64
	ReduceMotion bool
	SnapshotMode bool
	Pulse        GlancePulse
}

// GlanceActions wires user interactions on the pure-Go Dynamic Island.
type GlanceActions struct {
	OnStripTap  func()
	OnOpenIssue func(issueID string)
}

// ComputerControl shares a localized presentation between the main window,
// native island and MyGo flyout. Never display keys, coordinates or raw reasons.
func ComputerControl(inbox *protocol.InboxSlice, feedback ComputerFeedback, en bool) hostproto.HostIslandGlanceRow {
	return computerControlImpl(inbox, feedback, en)
}

// DefaultIslandSettings returns VibeValley's canonical HostIslandSettings defaults.
func DefaultIslandSettings() hostproto.HostIslandSettings {
	return defaultIslandSettingsImpl()
}

// NewIslandController constructs a Dynamic Island controller bound to host.
func NewIslandController(host *platform.Host, onOpenIssue func(issueID string), onChange func()) *Controller {
	return newIslandControllerImpl(host, onOpenIssue, onChange)
}

// RenderIslandView renders the compact/expanded Dynamic Island flyout card natively via mygo/ui.
func RenderIslandView(snap Snapshot, actions Actions) myui.Element {
	return renderIslandViewImpl(snap, actions)
}

// ParseIslandOpenLine decodes and validates one {"open": "<issue>"} line from apps/island stdout,
// matching apps/mac/src/platform/island.rs opened_issue() character-for-character.
func ParseIslandOpenLine(line string) (string, bool) {
	return parseIslandOpenLineImpl(line)
}

// StartIslandHelperProcess spawns the companion binary at binaryPath and wires stdout clicks to onOpen.
func StartIslandHelperProcess(ctx context.Context, binaryPath string, onOpen func(issueID string)) (*HelperProcess, error) {
	return startIslandHelperProcessImpl(ctx, binaryPath, onOpen)
}

// NewIslandHelperFromPipes constructs an HelperProcess over arbitrary stdin/stdout pipes
// (used both by StartIslandHelperProcess and deterministic unit tests).
func NewIslandHelperFromPipes(ctx context.Context, stdin io.WriteCloser, stdout io.ReadCloser, onOpen func(issueID string)) *HelperProcess {
	return newIslandHelperFromPipesImpl(ctx, stdin, stdout, onOpen)
}

// ComputeNotch derives the hardware camera notch rectangle from top menu bar insets.
func ComputeNotch(frame Rect, topInset, leftWidth, rightWidth float64) *Rect {
	return computeNotchImpl(frame, topInset, leftWidth, rightWidth)
}

// StripHeight returns the collapsed top strip height (notch height or clamped 24..32pt menu bar).
func StripHeight(s ScreenShape) float64 {
	return islandStripHeightImpl(s)
}

// OverflowCount returns how many tracked items exceed IslandMaxRows.
func OverflowCount(g hostproto.HostIslandGlance) int {
	return islandOverflowCountImpl(g)
}

// CompactAvatars picks up to limit rows for the collapsed left-wing avatar cluster using the
// exact 6-tier priority order and agentId deduplication from Geometry.swift.
func CompactAvatars(rows []hostproto.HostIslandGlanceRow, limit int) []hostproto.HostIslandGlanceRow {
	return compactAvatarsImpl(rows, limit)
}

// HitFrame computes the pointer hit region bleeding past the screen's top bezel so
// a cursor resting against the camera notch still hovers the island.
func HitFrame(panelFrame Rect, shape ScreenShape, open bool) Rect {
	return islandHitFrameImpl(panelFrame, shape, open)
}

// Frame computes the exact closed or expanded pill frame centered on the notch (or screen).
func Frame(s ScreenShape, open bool, rows int, compactStyle hostproto.HostIslandCompactStyle, hasOverflow bool) Rect {
	return islandFrameImpl(s, open, rows, compactStyle, hasOverflow)
}

// CanvasFrame returns the stable transparent canvas frame anchored to the top bezel,
// sized for maximum expansion plus horizontal/bottom bleed so springs & shadows never clip.
func CanvasFrame(s ScreenShape) Rect {
	return islandCanvasFrameImpl(s)
}

// ClickTargetForSession resolves the canonical click target for a session shown in the Dynamic Island.
func ClickTargetForSession(sess protocol.SessionView) ClickTarget {
	return clickTargetForSessionImpl(sess)
}

// BuildGlanceFromSlices projects live BoardSlice, SessionsSlice, InboxSlice, and voice state
// into a hostproto.HostIslandGlance matching apps/mac/src/platform/island_glance.rs (sorting
// waiting/stuck rows before working rows and enforcing TriggerMode, RedactDetails, and AgentPolicies).
func BuildGlanceFromSlices(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
) hostproto.HostIslandGlance {
	return buildGlanceFromSlicesImpl(board, sessions, inbox, voiceActive, settings, isEnglish)
}

// BuildGlanceAndTargetsFromSlices projects live slices into both a HostIslandGlance and a map
// of row ID -> ClickTarget for accurate click routing across issues, workspace sessions,
// channel sessions, orchestrator chats, and inbox overflow/voice items.
func BuildGlanceAndTargetsFromSlices(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
	feedback ComputerFeedback,
) (hostproto.HostIslandGlance, map[string]ClickTarget) {
	return buildGlanceAndTargetsFromSlicesImpl(board, sessions, inbox, voiceActive, settings, isEnglish, feedback)
}

// DiffGlance mirrors apps/island/Sources/IslandCore/Transitions.swift GlanceDiff.pulse 1:1.
func DiffGlance(previous, next hostproto.HostIslandGlance) GlancePulse {
	return diffGlanceImpl(previous, next)
}

// FormatElapsed formats elapsed seconds compactly (e.g. "8s", "4m", "1h12m", "2h").
func FormatElapsed(seconds int) string {
	return formatElapsedImpl(seconds)
}

// AgentMonogram returns the first uppercase alphanumeric rune of an agent's name.
func AgentMonogram(row hostproto.HostIslandGlanceRow) string {
	return agentMonogramImpl(row)
}

// NotchIslandPath constructs the exact organic Apple Dynamic Island silhouette with concave
// top "liquid ears" (kEar = 0.55228) and continuous-curvature bottom corners (kBottom = 0.60),
// matching NotchIslandShape in IslandVisuals.swift 1:1.
func NotchIslandPath(r myui.Rect, bottomRadius, earRadius float32) *myui.Path {
	return notchIslandPathImpl(r, bottomRadius, earRadius)
}

// CompileObsidianAuraShader compiles (once) the cross-platform mygo/ui/shader obsidian aura shader.
func CompileObsidianAuraShader() (*ObsidianAuraShader, error) {
	return compileObsidianAuraShaderImpl()
}

// WaveformBarFractions computes the exact 3-bar harmonic amplitudes from LivingWaveformView in IslandVisuals.swift.
func WaveformBarFractions(kind hostproto.HostIslandActivityKind, tSec float64, active, reduceMotion bool) [3]float32 {
	return waveformBarFractionsImpl(kind, tSec, active, reduceMotion)
}

// GlancePrefersChinese reports whether the host-supplied strip/row text is in Chinese.
func GlancePrefersChinese(g hostproto.HostIslandGlance) bool {
	return islandGlancePrefersChineseImpl(g)
}

// RowCTALabel returns the localized action pill label for a waiting/stuck island row.
func RowCTALabel(row hostproto.HostIslandGlanceRow, g hostproto.HostIslandGlance) string {
	return islandRowCTALabelImpl(row, g)
}

// OverflowLabel returns the localized overflow footer label for items beyond IslandMaxRows.
func OverflowLabel(overflow int, g hostproto.HostIslandGlance) string {
	return islandOverflowLabelImpl(overflow, g)
}

// RenderIslandGlanceView renders the full-parity pure-Go Dynamic Island (concave liquid ears,
// Kage obsidian aura shader, all 3 compact styles, living 3-bar waveforms, alert ripple dots,
// Papertrails avatars, tactile expanded rows, overflow footer, and calm zen idle state).
func RenderIslandGlanceView(vm ViewModel, actions GlanceActions) myui.Element {
	return renderIslandGlanceViewImpl(vm, actions)
}

// SnapshotIsland renders deterministic headless closed.png, open.png, and frames.txt
// into outDir using myui.NewTester — matching apps/island's --snapshot QA harness.
func SnapshotIsland(glance hostproto.HostIslandGlance, outDir string) error {
	return snapshotIslandImpl(glance, outDir)
}
