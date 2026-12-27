package state

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// RouteID identifies one top-level workbench destination.
type RouteID string

const (
	RouteDashboard RouteID = "/dashboard"
	RouteBoard     RouteID = "/board"
	RouteProjects  RouteID = "/projects"
	RouteChannels  RouteID = "/channels"
	RouteInbox     RouteID = "/inbox"
	RouteNotes     RouteID = "/notes"
	RouteMedia     RouteID = "/media"
	RouteFarm      RouteID = "/farm"
	RouteRuntimes  RouteID = "/runtimes"
	RouteAgents    RouteID = "/agents"
	RouteStory     RouteID = "/story"
	RouteSettings  RouteID = "/settings"
	RouteDev       RouteID = "/dev"
)

// UpdatePhase enumerates pure-Go self-updater lifecycle phases for UI views without coupling to gui/host/updater.
type UpdatePhase string

const (
	UpdateDisabled    UpdatePhase = "disabled"
	UpdateIdle        UpdatePhase = "idle"
	UpdateChecking    UpdatePhase = "checking"
	UpdateDownloading UpdatePhase = "downloading"
	UpdateVerifying   UpdatePhase = "verifying"
	UpdateReady       UpdatePhase = "ready"
	UpdateInstalling  UpdatePhase = "installing"
	UpdateManual      UpdatePhase = "manual"
	UpdateError       UpdatePhase = "error"
)

// UpdateInfo is a pure-Go snapshot of self-updater state exposed to settings and chrome views.
type UpdateInfo struct {
	Phase           UpdatePhase
	CurrentVersion  string
	NextVersion     string
	FeedURL         string
	BundlePath      string
	Percent         int
	DownloadedBytes int64
	TotalBytes      int64
	Notes           []string
	ManualReason    string
	ErrorMessage    string
	CheckedAt       int64
}

// IslandAgentPolicy is a pure-Go mirror of per-agent Dynamic Island presentation settings.
type IslandAgentPolicy struct {
	Visibility       string
	RingTone         string
	ShowRuntimeBadge bool
}

// IslandSettings is a pure-Go snapshot of Dynamic Island settings.
type IslandSettings struct {
	Enabled       bool
	TriggerMode   string // "always" | "alertsOnly" | "active"
	CompactStyle  string // "countDots" | "minimalBar" | "full"
	RedactDetails bool
	AgentPolicies map[string]IslandAgentPolicy
}

// IslandSettingsPatch updates selected Dynamic Island settings fields.
type IslandSettingsPatch struct {
	Enabled       *bool
	TriggerMode   *string
	CompactStyle  *string
	RedactDetails *bool
	AgentPolicies *map[string]IslandAgentPolicy
}

// ResponsiveLayout describes adaptive window layout flags derived from the current viewport width.
type ResponsiveLayout struct {
	WindowWidth           float32
	AutoCollapseRightPane bool
	CompactRail           bool
	RailWidth             float32
}

const (
	ResponsiveCollapseRightPaneWidth = float32(1080)
	ResponsiveCompactRailWidth       = float32(860)
	ResponsiveMinMainReadingWidth    = float32(520)
	defaultFullRailWidth             = float32(76)
	defaultCompactRailWidth          = float32(52)
)

// ResponsiveLayoutForWidth computes responsive layout decisions for a given viewport width in DIPs.
func ResponsiveLayoutForWidth(windowW float32) ResponsiveLayout {
	compact := windowW > 0 && windowW < ResponsiveCompactRailWidth
	railW := defaultFullRailWidth
	if compact {
		railW = defaultCompactRailWidth
	}
	return ResponsiveLayout{
		WindowWidth:           windowW,
		AutoCollapseRightPane: windowW > 0 && windowW < ResponsiveCollapseRightPaneWidth,
		CompactRail:           compact,
		RailWidth:             railW,
	}
}

// ShareCardRequest carries text, attribution, and optional image context for opening Share Card Studio.
type ShareCardRequest struct {
	Text           string
	SourceLabel    string
	AuthorLabel    string
	ModelLabel     string
	Timestamp      string
	CodeLang       string
	ImageRaw       []byte
	ImageName      string
	CustomCaption  string
	UseCameraStyle bool
}

// HostPort decouples pages under gui/pages/* from desktop host packages (platform, island, updater)
// while keeping gui/state 100% pure Go and mobile-safe.
type HostPort struct {
	IsAppRunning            func() bool
	HasLiveWindow           func() bool
	Invalidate              func()
	WakeFromBackground      func()
	WakeSliceFromBackground func(protocol.SliceMask)
	OpenLocalPath           func(path string) error
	OpenMarkdownLink        func(url string)
	OpenShareCard           func(req ShareCardRequest)
	OpenImageLightbox       func(filePath, title string)
	OpenImageShare          func(raw []byte, alt, source, model string)
	OpenLocalProject        func()
	OpenSession             func(sessionID string) bool
	PickFile                func(title string) (string, bool)
	PickFilesAsync          func(title string, multiple bool, onPicked func([]string)) bool
	CanPickFiles            func() bool
	PickFolder              func(title string) (string, error)
	SaveExportFile          func(srcPath, defaultName string) (string, error)
	ResolveSystemDark       func() bool
	OnLocaleChanged         func(loc protocol.Locale)
	ToggleCommandPalette    func()
	TriggerQuickSwitcher    func()
	OpenShortcutsModal      func()
	SetSidebarOpen          func(open bool)
	SetSplitPaneOpen        func(open bool)
	RequestClearOutbox      func(id string, onCleared func(protocol.ConnectorOutboxClearResult))
	UpdateSnapshot          func() UpdateInfo
	CheckForUpdates         func() UpdateInfo
	InstallUpdateAndRestart func() error
	HasIsland               func() bool
	IslandSettings          func() IslandSettings
	UpdateIslandSettings    func(patch IslandSettingsPatch)
	SyncIsland              func()
	OnRouteNavigated        func(prev, next RouteID)
	OnLocationChanged       func(loc string)
	OnConnStatusChanged     func(bridge.ConnectionStatus)
}

// NotifyError pushes a danger toast to the ToastStack and triggers a chrome refresh.
func (a *App) NotifyError(title string, err error) {
	if a == nil || a.Toasts == nil {
		return
	}
	body := ""
	if err != nil {
		body = strings.TrimSpace(err.Error())
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = locales.StateOperationFailed()
	}
	a.Toasts.Push(time.Now(), title, body, design.TagToneBad, 6*time.Second)
	a.BumpChrome()
}

// NotifyInfo pushes a neutral informational toast to the ToastStack.
func (a *App) NotifyInfo(title, body string) {
	if a == nil || a.Toasts == nil {
		return
	}
	a.Toasts.Push(time.Now(), strings.TrimSpace(title), strings.TrimSpace(body), design.TagToneNeutral, 4*time.Second)
	a.BumpChrome()
}

// NotifyUndo pushes an actionable toast with an Undo button to the ToastStack.
func (a *App) NotifyUndo(title, body, undoLabel string, ttl time.Duration, onUndo func()) {
	if a == nil || a.Toasts == nil {
		return
	}
	title, body, undoLabel = strings.TrimSpace(title), strings.TrimSpace(body), strings.TrimSpace(undoLabel)
	if undoLabel == "" {
		undoLabel = locales.NotesUndo()
	}
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	a.Toasts.PushWithAction(time.Now(), title, body, design.TagToneNeutral, ttl, undoLabel, onUndo)
	a.BumpChrome()
}

// OpenLocalPath opens a local file path via OnOpenFile or HostPort.OpenLocalPath.
func (a *App) OpenLocalPath(path string) error {
	if a == nil || path == "" {
		return nil
	}
	if a.OnOpenFile != nil {
		a.OnOpenFile(path, 0)
		return nil
	}
	if a.Port.OpenLocalPath != nil {
		return a.Port.OpenLocalPath(path)
	}
	return nil
}

// OpenMarkdownLink routes a clicked markdown URL or local file link via HostPort.
func (a *App) OpenMarkdownLink(rawURL string) {
	if a != nil && a.Port.OpenMarkdownLink != nil {
		a.Port.OpenMarkdownLink(rawURL)
	}
}

// OpenShareCard opens Share Card Studio with the supplied request via HostPort.
func (a *App) OpenShareCard(req ShareCardRequest) {
	if a != nil && a.Port.OpenShareCard != nil {
		a.Port.OpenShareCard(req)
	}
}

// OpenImageLightbox opens an image file in the host lightbox modal via HostPort.
func (a *App) OpenImageLightbox(filePath, title string) {
	if a != nil && a.Port.OpenImageLightbox != nil {
		a.Port.OpenImageLightbox(filePath, title)
	}
}

// CanOpenImageLightbox reports whether the host wired an image lightbox handler.
func (a *App) CanOpenImageLightbox() bool {
	return a != nil && a.Port.OpenImageLightbox != nil
}

// OpenImageShare opens Share Card Studio directly for a raw image payload via HostPort.
func (a *App) OpenImageShare(raw []byte, alt, source, model string) {
	if a != nil && a.Port.OpenImageShare != nil {
		a.Port.OpenImageShare(raw, alt, source, model)
	}
}

// OpenLocalProject triggers the host's "open local project folder" flow via HostPort.
func (a *App) OpenLocalProject() {
	if a != nil && a.Port.OpenLocalProject != nil {
		a.Port.OpenLocalProject()
	}
}

// VDPBridge returns the underlying Bridge for VDP target adapters.
func (a *App) VDPBridge() *bridge.Bridge {
	if a == nil {
		return nil
	}
	return a.Bridge
}

// RunOnUI executes fn on the UI main thread via UpdateOnMain.
func (a *App) RunOnUI(_ context.Context, fn func()) error {
	a.UpdateOnMain(fn)
	return nil
}

// VDPUpdateStateJSON returns the default disabled self-updater state JSON (overridden by desktop.Shell).
func (a *App) VDPUpdateStateJSON() any {
	return struct {
		Tag string `json:"_tag"`
	}{Tag: "disabled"}
}

// VDPSetDioramaClock overrides the deterministic diorama clock in milliseconds for VDP snapshots.
func (a *App) VDPSetDioramaClock(ms *int64) {
	if a == nil {
		return
	}
	a.DioramaClockMS = ms
	a.Bump()
}

// VDPTerminalGridJSON returns no terminal grid by default (overridden by desktop.Shell).
func (a *App) VDPTerminalGridJSON(_ string) (any, bool) {
	return nil, false
}

// SendTerminalInput returns false by default on clients without a local PTY (overridden by desktop.Shell).
func (a *App) SendTerminalInput(_ string, _ bool) (bool, error) {
	return false, nil
}

// PickFile opens a single-file chooser dialog via HostPort.
func (a *App) PickFile(title string) (string, bool) {
	if a == nil || a.Port.PickFile == nil {
		return "", false
	}
	return a.Port.PickFile(title)
}

// PickFilesAsync opens an async native file picker via HostPort.
func (a *App) PickFilesAsync(title string, multiple bool, onPicked func([]string)) bool {
	if a == nil || a.Port.PickFilesAsync == nil {
		return false
	}
	return a.Port.PickFilesAsync(title, multiple, onPicked)
}

// CanPickFiles reports whether native file picking is wired.
func (a *App) CanPickFiles() bool {
	if a == nil {
		return false
	}
	if a.Port.CanPickFiles != nil {
		return a.Port.CanPickFiles()
	}
	return a.Port.PickFilesAsync != nil
}

// PickFolder opens a native folder picker via HostPort.
func (a *App) PickFolder(title string) (string, error) {
	if a == nil || a.Port.PickFolder == nil {
		return "", errors.New("folder picker unavailable")
	}
	return a.Port.PickFolder(title)
}

// SaveExportFile opens a native save-file dialog via HostPort.
func (a *App) SaveExportFile(srcPath, defaultName string) (string, error) {
	if a == nil || a.Port.SaveExportFile == nil {
		return "", errors.New("save file dialog unavailable")
	}
	return a.Port.SaveExportFile(srcPath, defaultName)
}

// ToggleCommandPalette toggles the global command palette when wired.
func (a *App) ToggleCommandPalette() {
	if a != nil && a.Port.ToggleCommandPalette != nil {
		a.Port.ToggleCommandPalette()
	}
}

// TriggerQuickSwitcher opens the global quick switcher when wired.
func (a *App) TriggerQuickSwitcher() {
	if a != nil && a.Port.TriggerQuickSwitcher != nil {
		a.Port.TriggerQuickSwitcher()
	}
}

// OpenShortcutsModal opens the global keyboard shortcuts modal when wired.
func (a *App) OpenShortcutsModal() {
	if a != nil && a.Port.OpenShortcutsModal != nil {
		a.Port.OpenShortcutsModal()
	}
}

// UpdateSnapshot returns the latest self-updater info snapshot.
func (a *App) UpdateSnapshot() UpdateInfo {
	if a != nil && a.Port.UpdateSnapshot != nil {
		return a.Port.UpdateSnapshot()
	}
	return UpdateInfo{Phase: UpdateDisabled, CurrentVersion: "0.0.0"}
}

// CheckForUpdates initiates a non-blocking update check and returns the immediate snapshot.
func (a *App) CheckForUpdates() UpdateInfo {
	if a != nil && a.Port.CheckForUpdates != nil {
		return a.Port.CheckForUpdates()
	}
	return a.UpdateSnapshot()
}

// InstallUpdateAndRestart installs a staged update and triggers app restart.
func (a *App) InstallUpdateAndRestart() error {
	if a != nil && a.Port.InstallUpdateAndRestart != nil {
		return a.Port.InstallUpdateAndRestart()
	}
	return errors.New("updater unavailable")
}

// HasIsland reports whether a Dynamic Island controller is attached.
func (a *App) HasIsland() bool {
	return a != nil && a.Port.HasIsland != nil && a.Port.HasIsland()
}

// IslandSettings returns the current Dynamic Island settings snapshot.
func (a *App) IslandSettings() IslandSettings {
	if a != nil && a.Port.IslandSettings != nil {
		return a.Port.IslandSettings()
	}
	return IslandSettings{}
}

// UpdateIslandSettings applies a partial Dynamic Island settings patch.
func (a *App) UpdateIslandSettings(patch IslandSettingsPatch) {
	if a != nil && a.Port.UpdateIslandSettings != nil {
		a.Port.UpdateIslandSettings(patch)
	}
}

// SyncIsland triggers a Dynamic Island glance projection refresh.
func (a *App) SyncIsland() {
	if a != nil && a.Port.SyncIsland != nil {
		a.Port.SyncIsland()
	}
}

// Close shuts down background tasks owned by App.
func (a *App) Close() {
	if a == nil {
		return
	}
	a.mu.Lock()
	tg := a.tasks
	a.tasks = nil
	a.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(2 * time.Second)
	}
}

// View mounts a minimal reactive root view for isolated page tests without desktop chrome.
// desktop.Shell overrides View with full desktop window chrome, rail, split pane, and ui.Router.
func (a *App) View() {
	myui.Watch(func() bool {
		return myui.Current().Preferences().ReduceMotion
	}, func(reduce, _ bool) {
		design.SetSystemReduceMotion(reduce)
	})
	if a.Store != nil && a.Store.Router != nil {
		myui.Watch(a.Store.Router.Location, func(loc, _ string) {
			a.SyncLocationFromRouter(loc)
		})
	}
	type outerKey struct {
		dark   bool
		locale protocol.Locale
	}
	myui.DynamicOn(func() outerKey {
		_ = a.ChromeRev.Get()
		dark := a.Env != nil && a.Env.Palette.Dark
		if a.Store != nil && a.Store.Dark != nil {
			dark = a.Store.Dark.Get()
		}
		if a.Store != nil && a.Store.Locale != nil {
			_ = a.Store.Locale.Get()
		}
		return outerKey{
			dark:   dark,
			locale: a.Locale,
		}
	}, func(_ outerKey) {
		if a.Env != nil {
			a.Env.BeginFrame()
		}
		p := design.LightPalette
		if a.Env != nil {
			p = a.Env.Palette
		}
		myui.Shortcut(myui.Cmd, myui.KeyJ, a.TriggerQuickSwitcher)
		myui.Column().
			Style(
				style.Grow(1),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.Background(p.Page),
			).
			OnKey(func(ev myui.KeyEvent) bool {
				if ev.Mods == 0 && ev.Key == myui.KeyEscape && a.Env != nil && a.Env.Layers != nil && a.Env.Layers.HandleEscape() {
					a.BumpChrome()
					return true
				}
				return false
			}).
			Children(func() {
				if a.Store != nil && a.Store.Router != nil {
					a.Store.Router.View(func(r *myui.Route) {
						if a.RouteView != nil {
							a.RouteView(r)
						}
					})
				}
				a.RenderClearOutbox(p)
				if a.ExtraOverlay != nil {
					a.ExtraOverlay(p)
				}
				if a.Toasts != nil {
					a.Toasts.Render(p)
				}
			})
	})
}

// FormatShortcut formats a logical chord like "Cmd+K" for the current OS ("⌘K" on macOS, "Ctrl+K" elsewhere).
func FormatShortcut(chord string) string {
	return FormatShortcutForOS(runtime.GOOS, chord)
}

// FormatShortcutForOS formats a logical chord for the given GOOS value.
func FormatShortcutForOS(goos, chord string) string {
	chord = strings.TrimSpace(chord)
	if chord == "" {
		return ""
	}
	parts := strings.Split(chord, "+")
	if goos == "darwin" {
		var b strings.Builder
		for _, p := range parts {
			switch strings.ToLower(strings.TrimSpace(p)) {
			case "cmd", "command", "mod", "meta", "super":
				b.WriteString("⌘")
			case "shift":
				b.WriteString("⇧")
			case "alt", "opt", "option":
				b.WriteString("⌥")
			case "ctrl", "control":
				b.WriteString("⌃")
			default:
				b.WriteString(strings.TrimSpace(p))
			}
		}
		return b.String()
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "cmd", "command", "mod", "meta", "super":
			out = append(out, "Ctrl")
		case "shift":
			out = append(out, "Shift")
		case "alt", "opt", "option":
			out = append(out, "Alt")
		case "ctrl", "control":
			out = append(out, "Ctrl")
		default:
			out = append(out, strings.TrimSpace(p))
		}
	}
	return strings.Join(out, "+")
}

// ExtractSelectedText reads the currently highlighted text inside a Selectable container.
func ExtractSelectedText(el myui.Element) string {
	parts := el.SelectedTexts()
	if len(parts) == 0 {
		return ""
	}
	var out []string
	for _, part := range parts {
		rs := []rune(part.Text)
		start := max(0, min(part.Start, len(rs)))
		end := max(start, min(part.End, len(rs)))
		if end > start {
			out = append(out, string(rs[start:end]))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
