package platform

import (
	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"sync"
	"time"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// AppletSpec describes one installed light-applet that can be launched in an isolated
// sandboxed system WebView window via mygo.NewWindow (replacing Swift apps/shim).
type AppletSpec struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// RemoteLayer represents a hosted out-of-process compositing surface descriptor
// (matching apps/mac/src/platform/remote_layer_ffi.rs & hosted/applet/remote_layer.rs).
// In pure Go + MyGo, applets run in isolated native MyGo WebView windows and expose
// this structured RemoteLayer / CALayerHost-compatible context descriptor.
type RemoteLayer struct {
	ContextID uint32  `json:"contextId"`
	NoteID    string  `json:"noteId"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Scale     float64 `json:"scale"`
	Kind      string  `json:"kind"` // "mygo-webview" or "CALayerHost"
	Attached  bool    `json:"attached"`
}

// AppletRegistry manages installed light-applets, their optional sandboxed WebView windows,
// and attached RemoteLayer compositing descriptors.
type AppletRegistry struct {
	mu      sync.Mutex
	applets map[string]AppletSpec
	windows map[string]*mygo.Window
	layers  map[string]RemoteLayer
}

// PastedImage is a decoded image payload obtained from the OS clipboard (raw PNG or copied image file).
type PastedImage struct {
	Name string
	Mime string
	Data []byte
}

// HitchEvent records one main-thread stall exceeding the configured hitch threshold.
type HitchEvent struct {
	TimestampMS int64   `json:"timestampMs"`
	DurationMS  float64 `json:"durationMs"`
	Route       string  `json:"route,omitempty"`
	ActiveOp    string  `json:"activeOp,omitempty"`
}

// PerfSnapshot summarizes frame latency percentiles, hitch counts, and recent stalls.
type PerfSnapshot struct {
	SampleCount int                   `json:"sampleCount"`
	TotalFrames uint64                `json:"totalFrames"`
	HitchCount  uint64                `json:"hitchCount"`
	P50FrameMS  float64               `json:"p50FrameMs"`
	P95FrameMS  float64               `json:"p95FrameMs"`
	P99FrameMS  float64               `json:"p99FrameMs"`
	MaxFrameMS  float64               `json:"maxFrameMs"`
	RecentHitch []HitchEvent          `json:"recentHitches,omitempty"`
	Memory      ProcessMemorySnapshot `json:"memory"`
}

// PerfTrace maintains a bounded ring buffer of frame timings and main-thread hitches
// for VDP metrics and DevTools telemetry (mirroring apps/mac/src/platform/perf.rs).
type PerfTrace struct {
	mu             sync.Mutex
	hitchThreshold time.Duration
	frameBuf       []float64
	frameHead      int
	frameCount     int
	totalFrames    uint64
	hitchCount     uint64
	hitches        []HitchEvent
	maxHitches     int
}

// WindowConfig configures VibeValley's main native GPU window.
type WindowConfig struct {
	Title                string
	Width                int
	Height               int
	MinWidth             int
	MinHeight            int
	Hidden               bool
	Frameless            bool
	TitleBarStyle        mygo.TitleBarStyle
	TrafficLightPosition *mygo.Point
	TitleBarHeight       int
	View                 func()
	OnClose              func()
}

// HostCapabilities describes what native OS features are available at runtime.
type HostCapabilities struct {
	GOOS            string
	GOARCH          string
	Notifications   bool
	WebView         bool
	SystemDark      bool
	StateDBPath     string
	HomeDir         string
	AnimationSilent bool
}

// MenuActions wires standard application menu callbacks.
type MenuActions struct {
	NewLabel         string
	OnNewItem        func()
	OnNewTerminal    func()
	OnCommandPalette func()
	OnToggleSidebar  func()
	OnToggleIsland   func()
	OnSettings       func()
	OnCheckUpdates   func()
	OnQuit           func()
}

// Host owns the live MyGo windows, system tray, and registered global shortcuts.
type Host struct {
	mu            sync.Mutex
	mainWin       *mygo.Window
	islandWin     *mygo.Window
	islandRender  func()
	islandVisible bool
	flyoutRev     *myui.Signal[int]
	tray          *mygo.Tray
	shortcuts     []string
	tasks         *kitcore.TaskGroup
}

// ChannelWindowTitle formats the desktop window title for the active release channel,
// matching the Rust macOS shell ("VibeValley" on release, "VibeValley (<channel>)" otherwise).
func ChannelWindowTitle(channel string) string {
	return channelWindowTitleImpl(channel)
}

// SetAppIcon applies the channel-specific Dock / Command-Tab application icon PNG
// and promotes/activates the native desktop application on macOS.
func SetAppIcon(pngBytes []byte) error {
	return setAppIconImpl(pngBytes)
}

// BuildTrayMenu constructs the standard menu-bar tray menu with Show Window,
// Open Farm, and Quit actions.
func BuildTrayMenu(channel string, onShow func(), onFarm func(), onQuit func()) *mygo.Menu {
	return buildTrayMenuImpl(channel, onShow, onFarm, onQuit)
}

// NewAppletRegistry creates an empty AppletRegistry.
func NewAppletRegistry() *AppletRegistry {
	return newAppletRegistryImpl()
}

// ClipboardWrite writes plain text to the OS clipboard (or headless fallback buffer).
func ClipboardWrite(text string) {
	clipboardWriteImpl(text)
}

// ClipboardReadImage reads a PNG image from the OS clipboard (or headless fallback buffer).
func ClipboardReadImage() []byte {
	return clipboardReadImageImpl()
}

// ClipboardWriteImage writes image bytes to the OS clipboard as PNG (auto-converting JPEG/GIF if needed).
func ClipboardWriteImage(data []byte) error {
	return clipboardWriteImageImpl(data)
}

// ClipboardReadPastedFiles returns local filesystem paths copied to the OS clipboard
// (e.g. Finder Cmd+C) when the paste action represents those files rather than ordinary text.
// Callers should prefer referencing local files/videos/folders by path instead of duplicating bytes.
func ClipboardReadPastedFiles(pastedText string) []string {
	return clipboardReadPastedFilesImpl(pastedText)
}

// ClipboardReadPastedImages checks whether the current paste action carries clipboard image data
// (either Finder-copied image files or raw pasteboard image bytes like macOS screenshots / browser Copy Image).
// Normal plain-text pastes return nil so text editing is never intercepted.
func ClipboardReadPastedImages(pastedText string) []PastedImage {
	return clipboardReadPastedImagesImpl(pastedText)
}

// SaveClipboardTempImage persists a pure-clipboard image payload into a local temporary
// staging directory (sweeping files older than 24h) and returns its absolute file path.
func SaveClipboardTempImage(name string, raw []byte) (string, error) {
	return saveClipboardTempImageImpl(name, raw)
}

// OpenInEditor launches the requested external editor for targetPath at optional line.
func OpenInEditor(editorID, targetPath string, line int) error {
	return openInEditorImpl(editorID, targetPath, line)
}

// RevealInFileManager opens Finder / Explorer / file manager highlighting targetPath.
func RevealInFileManager(targetPath string) error {
	return revealInFileManagerImpl(targetPath)
}

// OpenExternalURL opens an http/https/mailto URL in the OS default browser.
func OpenExternalURL(rawURL string) error {
	return openExternalURLImpl(rawURL)
}

// GlobalPerfTrace returns the process-wide frame & hitch telemetry recorder.
func GlobalPerfTrace() *PerfTrace {
	return globalPerfTraceImpl()
}

// SetAppRunning marks whether mygo's native OS main event loop is active.
// When false (headless tests, CLI, offscreen VDP), OS-main-thread queries
// (clipboard, theme probe, notifications, native dialogs) use safe non-blocking
// fallbacks instead of blocking on mygo.onMain.
func SetAppRunning(running bool) {
	setAppRunningImpl(running)
}

// IsAppRunning reports whether mygo's native OS main event loop is active.
func IsAppRunning() bool {
	return isAppRunningImpl()
}

// DefaultWindowConfig returns standard VibeValley main window dimensions (1440x900)
// and unified hidden titlebar with macOS traffic lights centered in the 76px left rail.
func DefaultWindowConfig(view func()) WindowConfig {
	return defaultWindowConfigImpl(view)
}

// StateDBPathForOS resolves state.db for a specific OS (macOS Application Support,
// Windows %AppData%, Linux $XDG_STATE_HOME / $XDG_DATA_HOME).
func StateDBPathForOS(goos, userHome, appData, xdgData string) string {
	return stateDBPathForOSImpl(goos, userHome, appData, xdgData)
}

// DetectCapabilities inspects the current host OS environment without opening windows.
func DetectCapabilities() HostCapabilities {
	return detectCapabilitiesImpl()
}

// BuildAppMenu constructs VibeValley's cross-platform native menu bar.
func BuildAppMenu(actions MenuActions) *mygo.Menu {
	return buildAppMenuImpl(actions)
}

// NewHost creates an empty platform Host controller.
func NewHost() *Host {
	return newHostImpl()
}

// PickFiles opens a native file picker dialog when the GUI loop is active.
func PickFiles(title string, multiple bool) ([]string, error) {
	return pickFilesImpl(title, multiple)
}

// PickFolder opens a native directory picker dialog when the GUI loop is active.
func PickFolder(title string) (string, error) {
	return pickFolderImpl(title)
}

// SaveFileDialog opens a native save-file dialog when the GUI loop is active.
func SaveFileDialog(title, defaultPath string) (string, error) {
	return saveFileDialogImpl(title, defaultPath)
}

// ProcessMemorySnapshot reports live OS resident memory and physical footprint
// (or Go runtime.MemStats fallback outside macOS).
type ProcessMemorySnapshot struct {
	RSSBytes               uint64 `json:"rssBytes"`
	PhysFootprintBytes     uint64 `json:"physFootprintBytes"`
	PeakPhysFootprintBytes uint64 `json:"peakPhysFootprintBytes"`
	GoHeapAllocBytes       uint64 `json:"goHeapAllocBytes"`
	GoSysBytes             uint64 `json:"goSysBytes"`
}

// DisableDefaultFontSmoothing disables macOS CoreGraphics' default font-smoothing
// dilation before text rasterization (no-op on other OSes).
func DisableDefaultFontSmoothing() {
	disableDefaultFontSmoothing()
}
