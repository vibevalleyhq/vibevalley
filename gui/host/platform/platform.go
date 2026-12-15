// Package platform is Layer 1 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It wraps github.com/egoist/mygo for native windows, menus, system tray, global shortcuts,
// clipboard, native dialogs, Dynamic Island flyout, light-applet WebView host, and pure-Go
// HTTP Range + SHA-512 + Ed25519 atomic self-updates. Zero CGo, zero business imports.
package platform

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/env"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

var (
	appRunning        atomic.Bool
	headlessClipMu    sync.Mutex
	headlessClipValue string
	headlessClipImage []byte
	headlessClipFiles []string
)

// SetAppRunning marks whether mygo's native OS main event loop is active.
// When false (headless tests, CLI, offscreen VDP), OS-main-thread queries
// (clipboard, theme probe, notifications, native dialogs) use safe non-blocking
// fallbacks instead of blocking on mygo.onMain.
func SetAppRunning(running bool) {
	appRunning.Store(running)
}

// IsAppRunning reports whether mygo's native OS main event loop is active.
func IsAppRunning() bool {
	return appRunning.Load()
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

// DefaultWindowConfig returns standard VibeValley main window dimensions (1440x900)
// and unified hidden titlebar with macOS traffic lights centered in the 76px left rail.
func DefaultWindowConfig(view func()) WindowConfig {
	return WindowConfig{
		Title:                "VibeValley",
		Width:                1440,
		Height:               900,
		MinWidth:             860,
		MinHeight:            580,
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 12, Y: 11},
		TitleBarHeight:       44,
		View:                 view,
	}
}

// StateDBPath returns the OS-native path for VibeValley's desktop shell state.db.
func StateDBPath() string {
	return env.DesktopStateDBPath()
}

// StateDBPathForOS resolves state.db for a specific OS (macOS Application Support,
// Windows %AppData%, Linux $XDG_STATE_HOME / $XDG_DATA_HOME).
func StateDBPathForOS(goos, userHome, appData, xdgData string) string {
	return env.DesktopAppSupportStateDBPathForOS(goos, userHome, appData, xdgData)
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

// DetectCapabilities inspects the current host OS environment without opening windows.
func DetectCapabilities() HostCapabilities {
	caps := HostCapabilities{
		GOOS:            runtime.GOOS,
		GOARCH:          runtime.GOARCH,
		StateDBPath:     StateDBPath(),
		HomeDir:         env.Home(),
		AnimationSilent: os.Getenv("VIBEVALLEY_NO_ANIMATION") == "1",
	}
	if IsAppRunning() {
		caps.Notifications = mygo.NotificationsSupported()
		caps.WebView = mygo.WebViewAvailable()
		caps.SystemDark = mygo.Theme.IsDark()
	}
	return caps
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

func menuClick(fn func()) func(*mygo.MenuItem, *mygo.Window) {
	return func(_ *mygo.MenuItem, _ *mygo.Window) {
		if fn != nil {
			fn()
		}
	}
}

// BuildAppMenu constructs VibeValley's cross-platform native menu bar.
func BuildAppMenu(actions MenuActions) *mygo.Menu {
	fileItems := []*mygo.MenuItem{
		{
			ID:          "new-item",
			Label:       actions.NewLabel,
			Accelerator: "CmdOrCtrl+N",
			Click:       menuClick(actions.OnNewItem),
		},
		{
			Label:       "New Terminal",
			Accelerator: "CmdOrCtrl+T",
			Click:       menuClick(actions.OnNewTerminal),
		},
		mygo.Separator(),
		{
			Label:       "Settings...",
			Accelerator: "CmdOrCtrl+,",
			Click:       menuClick(actions.OnSettings),
		},
		{
			Label: "Check for Updates...",
			Click: menuClick(actions.OnCheckUpdates),
		},
		mygo.Separator(),
		{
			Label:       "Quit VibeValley",
			Accelerator: "CmdOrCtrl+Q",
			Click: menuClick(func() {
				if actions.OnQuit != nil {
					actions.OnQuit()
					return
				}
				mygo.App.Quit()
			}),
		},
	}

	viewItems := []*mygo.MenuItem{
		{
			Label:       "Command Palette",
			Accelerator: "CmdOrCtrl+K",
			Click:       menuClick(actions.OnCommandPalette),
		},
		{
			Label:       "Toggle Sidebar",
			Accelerator: "CmdOrCtrl+B",
			Click:       menuClick(actions.OnToggleSidebar),
		},
		{
			Label:       "Toggle Dynamic Island",
			Accelerator: "CmdOrCtrl+Shift+I",
			Click:       menuClick(actions.OnToggleIsland),
		},
	}

	editItems := []*mygo.MenuItem{
		{Role: mygo.RoleUndo},
		{Role: mygo.RoleRedo},
		mygo.Separator(),
		{Role: mygo.RoleCut},
		{Role: mygo.RoleCopy},
		{Role: mygo.RolePaste},
		{Role: mygo.RoleSelectAll},
	}

	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "VibeValley", Submenu: fileItems},
		{Label: "Edit", Submenu: editItems},
		{Label: "View", Submenu: viewItems},
	})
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

// NewHost creates an empty platform Host controller.
func NewHost() *Host {
	return &Host{
		flyoutRev: myui.NewSignal(0),
		tasks:     kitcore.NewTaskGroup(context.Background()),
	}
}

// OpenMainWindow creates and stores the primary native GPU window.
func (h *Host) OpenMainWindow(cfg WindowConfig) *mygo.Window {
	if cfg.Width <= 0 {
		cfg.Width = 1440
	}
	if cfg.Height <= 0 {
		cfg.Height = 900
	}
	titleBarStyle := cfg.TitleBarStyle
	if titleBarStyle == "" && !cfg.Frameless {
		titleBarStyle = mygo.TitleBarHidden
	}
	trafficLights := cfg.TrafficLightPosition
	if trafficLights == nil && !cfg.Frameless && titleBarStyle == mygo.TitleBarHidden {
		trafficLights = &mygo.Point{X: 12, Y: 11}
	}
	titleBarHeight := cfg.TitleBarHeight
	if titleBarHeight <= 0 {
		titleBarHeight = 44
	}
	opts := mygo.WindowOptions{
		Title:                cfg.Title,
		Width:                cfg.Width,
		Height:               cfg.Height,
		MinWidth:             cfg.MinWidth,
		MinHeight:            cfg.MinHeight,
		Hidden:               cfg.Hidden,
		Frameless:            cfg.Frameless,
		TitleBarStyle:        titleBarStyle,
		TrafficLightPosition: trafficLights,
		TitleBarHeight:       titleBarHeight,
		BackgroundColor:      "light-dark(#fcfcfb, #191816)",
		Content:              myui.View(cfg.View),
	}
	win := mygo.NewWindow(opts)
	if cfg.OnClose != nil {
		win.OnClosed(cfg.OnClose)
	}
	h.mu.Lock()
	h.mainWin = win
	h.mu.Unlock()
	return win
}

// MainWindow returns the active main window, if created.
func (h *Host) MainWindow() *mygo.Window {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.mainWin
}

// FocusMainWindow unhides the application, restores any minimized main window,
// orders it to the front, and activates the application on the main UI thread.
func (h *Host) FocusMainWindow() {
	if h == nil || !IsAppRunning() {
		return
	}
	h.mu.Lock()
	win := h.mainWin
	h.mu.Unlock()
	mygo.App.Show()
	if win != nil && !win.IsDestroyed() {
		win.Restore()
		win.Show()
		win.Focus()
	}
	mygo.App.Focus()
}

// Invalidate schedules a repaint of the main window on the UI thread (safe from any goroutine).
func (h *Host) Invalidate() {
	h.mu.Lock()
	win := h.mainWin
	h.mu.Unlock()
	if win != nil {
		win.Invalidate()
	}
}

// Update executes fn on the main UI thread and triggers a redraw.
func (h *Host) Update(fn func()) {
	h.mu.Lock()
	win := h.mainWin
	h.mu.Unlock()
	if win != nil {
		win.Update(fn)
		return
	}
	if fn != nil {
		fn()
	}
}

// SetupTray installs the native status-bar / system tray icon with menu.
func (h *Host) SetupTray(title, tooltip string, iconPNG []byte, menu *mygo.Menu) error {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "vibevalley-tray",
		Title:          title,
		ToolTip:        tooltip,
		Icon:           iconPNG,
		IconIsTemplate: true,
		Menu:           menu,
	})
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.tray = tray
	h.mu.Unlock()
	return nil
}

// PickFilesAsync opens the native OS file picker in a background goroutine when the live
// desktop app is running, invoking onPicked with the selected paths. Returns false in
// headless/test mode so callers can keep deterministic test fallbacks.
func (h *Host) PickFilesAsync(title string, multiple bool, onPicked func(paths []string)) bool {
	if !IsAppRunning() || onPicked == nil {
		return false
	}
	var parent *mygo.Window
	var tg *kitcore.TaskGroup
	if h != nil {
		h.mu.Lock()
		parent = h.mainWin
		if h.tasks == nil {
			h.tasks = kitcore.NewTaskGroup(context.Background())
		}
		tg = h.tasks
		h.mu.Unlock()
	} else {
		tg = kitcore.NewTaskGroup(context.Background())
	}
	tg.Go("file-picker-dialog", func(_ context.Context) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   parent,
			Title:    title,
			Multiple: multiple,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		onPicked(paths)
	})
	return true
}

// RegisterShortcut binds a global OS hotkey and tracks it for cleanup.
func (h *Host) RegisterShortcut(accelerator string, fn func()) error {
	if err := mygo.GlobalShortcut.Register(accelerator, fn); err != nil {
		return err
	}
	h.mu.Lock()
	h.shortcuts = append(h.shortcuts, accelerator)
	h.mu.Unlock()
	return nil
}

// Cleanup releases global shortcuts and secondary flyout windows on quit.
func (h *Host) Cleanup() {
	h.mu.Lock()
	shortcuts := h.shortcuts
	h.shortcuts = nil
	island := h.islandWin
	h.islandWin = nil
	h.islandRender = nil
	h.islandVisible = false
	tg := h.tasks
	h.tasks = nil
	h.mu.Unlock()

	for _, acc := range shortcuts {
		mygo.GlobalShortcut.Unregister(acc)
	}
	if island != nil {
		island.Close()
	}
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

// ClipboardRead reads plain text from the OS clipboard (or headless fallback buffer).
func ClipboardRead() string {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		defer headlessClipMu.Unlock()
		return headlessClipValue
	}
	return mygo.Clipboard.ReadText()
}

// ClipboardWrite writes plain text to the OS clipboard (or headless fallback buffer).
func ClipboardWrite(text string) {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		headlessClipValue = text
		headlessClipImage = nil
		headlessClipFiles = nil
		headlessClipMu.Unlock()
		return
	}
	mygo.Clipboard.WriteText(text)
}

// ClipboardReadImage reads a PNG image from the OS clipboard (or headless fallback buffer).
func ClipboardReadImage() []byte {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		defer headlessClipMu.Unlock()
		if len(headlessClipImage) == 0 {
			return nil
		}
		return bytes.Clone(headlessClipImage)
	}
	return mygo.Clipboard.ReadImage()
}

// ClipboardWriteImage writes image bytes to the OS clipboard as PNG (auto-converting JPEG/GIF if needed).
func ClipboardWriteImage(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	pngBytes := ensurePNGBytes(data)
	if !IsAppRunning() {
		headlessClipMu.Lock()
		headlessClipImage = bytes.Clone(pngBytes)
		headlessClipValue = ""
		headlessClipFiles = nil
		headlessClipMu.Unlock()
		return nil
	}
	return mygo.Clipboard.WriteImage(pngBytes)
}

// ClipboardReadFiles reads local file paths from the OS clipboard (e.g. Finder Cmd+C).
func ClipboardReadFiles() []string {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		defer headlessClipMu.Unlock()
		if len(headlessClipFiles) == 0 {
			return nil
		}
		out := make([]string, len(headlessClipFiles))
		copy(out, headlessClipFiles)
		return out
	}
	files, err := mygo.Clipboard.ReadFiles()
	if err != nil {
		return nil
	}
	return files
}

// SetHeadlessClipboardFiles sets file paths in the headless fallback clipboard for unit tests.
func SetHeadlessClipboardFiles(paths []string) {
	headlessClipMu.Lock()
	headlessClipFiles = append([]string(nil), paths...)
	headlessClipValue = ""
	headlessClipImage = nil
	headlessClipMu.Unlock()
}

// PastedImage is a decoded image payload obtained from the OS clipboard (raw PNG or copied image file).
type PastedImage struct {
	Name string
	Mime string
	Data []byte
}

// ClipboardReadPastedImages checks whether the current paste action carries clipboard image data
// (either Finder-copied image files or raw pasteboard image bytes like macOS screenshots / browser Copy Image).
// Normal plain-text pastes return nil so text editing is never intercepted.
func ClipboardReadPastedImages(pastedText string) []PastedImage {
	trimmedText := strings.TrimSpace(pastedText)

	// 1. Check Finder-copied local image files first (macOS often places filenames as plain text alongside file URLs).
	if files := ClipboardReadFiles(); len(files) > 0 {
		var imgPaths []string
		for _, fp := range files {
			if isClipboardImagePath(fp) {
				imgPaths = append(imgPaths, fp)
			}
		}
		if len(imgPaths) > 0 && (trimmedText == "" || textMatchesCopiedFileNames(trimmedText, imgPaths)) {
			var out []PastedImage
			for _, fp := range imgPaths {
				raw, err := os.ReadFile(fp)
				if err != nil || len(raw) == 0 {
					continue
				}
				mt := http.DetectContentType(raw)
				if !strings.HasPrefix(mt, "image/") {
					mt = inferImageMimeFromExt(fp)
				}
				out = append(out, PastedImage{
					Name: filepath.Base(fp),
					Mime: mt,
					Data: raw,
				})
			}
			if len(out) > 0 {
				return out
			}
		}
	}

	// 2. Check raw pasteboard image bytes (screenshots, browser "Copy Image", Preview, VibeValley Copy Image).
	if trimmedText == "" {
		if raw := ClipboardReadImage(); len(raw) > 0 {
			mt := http.DetectContentType(raw)
			ext := ".png"
			if !strings.HasPrefix(mt, "image/") {
				mt = "image/png"
			} else if mt == "image/jpeg" {
				ext = ".jpg"
			} else if mt == "image/gif" {
				ext = ".gif"
			} else if mt == "image/webp" {
				ext = ".webp"
			}
			name := fmt.Sprintf("pasted-image-%s%s", time.Now().Format("150405"), ext)
			return []PastedImage{{Name: name, Mime: mt, Data: raw}}
		}
	}
	return nil
}

func isClipboardImagePath(fp string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(fp))) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func inferImageMimeFromExt(fp string) string {
	switch strings.ToLower(filepath.Ext(fp)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	default:
		return "image/png"
	}
}

func textMatchesCopiedFileNames(pastedText string, paths []string) bool {
	lines := strings.Split(strings.TrimSpace(pastedText), "\n")
	if len(lines) != len(paths) {
		return false
	}
	for i, line := range lines {
		l := strings.TrimSpace(line)
		p := strings.TrimSpace(paths[i])
		if l != p && l != filepath.Base(p) && l != "file://"+p {
			return false
		}
	}
	return true
}

func ensurePNGBytes(data []byte) []byte {
	// PNG magic header: 89 50 4E 47 0D 0A 1A 0A
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return data
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return data
	}
	return buf.Bytes()
}

// Notify shows a native OS desktop notification if supported and the GUI loop is active.
func Notify(title, body string) {
	if !IsAppRunning() || !mygo.NotificationsSupported() {
		return
	}
	n := mygo.NewNotification(mygo.NotificationOptions{
		Title: title,
		Body:  body,
	})
	n.Show()
}

// PickFiles opens a native file picker dialog when the GUI loop is active.
func PickFiles(title string, multiple bool) ([]string, error) {
	if !IsAppRunning() {
		return nil, nil
	}
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    title,
		Multiple: multiple,
	})
}

// PickFolder opens a native directory picker dialog when the GUI loop is active.
func PickFolder(title string) (string, error) {
	return pickFolder(nil, title)
}

// PickFolder presents a window-owned directory picker. Call it off the UI thread.
func (h *Host) PickFolder(title string) (string, error) {
	return pickFolder(h.MainWindow(), title)
}

func pickFolder(parent *mygo.Window, title string) (string, error) {
	if !IsAppRunning() {
		return "", nil
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    parent,
		Title:     title,
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// SaveFileDialog opens a native save-file dialog when the GUI loop is active.
func SaveFileDialog(title, defaultPath string) (string, error) {
	if !IsAppRunning() {
		return "", nil
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       title,
		DefaultPath: defaultPath,
	})
}

// ConfigureIslandFlyout registers the reactive render callback for the pure-Go Dynamic Island flyout
// without spawning a window while the island has nothing to display.
func (h *Host) ConfigureIslandFlyout(render func()) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.islandRender = render
	h.mu.Unlock()
}

// OpenIslandFlyout creates a hidden, transparent, fit-content native MyGo flyout window
// used on Windows/Linux and on macOS when VibeValleyIsland helper is not present.
func (h *Host) OpenIslandFlyout(render func()) *mygo.Window {
	h.mu.Lock()
	if render != nil {
		h.islandRender = render
	} else {
		render = h.islandRender
	}
	if h.islandWin != nil && !h.islandWin.IsDestroyed() {
		win := h.islandWin
		h.mu.Unlock()
		return win
	}
	tray := h.tray
	parent := h.mainWin
	rev := h.flyoutRev
	h.mu.Unlock()

	if (tray == nil && (parent == nil || parent.IsDestroyed())) || render == nil {
		return nil
	}
	opts := mygo.FlyoutOptions{
		Width:      440,
		Height:     46*3 + 64,
		MaxWidth:   440,
		MaxHeight:  46*3 + 64,
		FitContent: true,
		Placement:  mygo.PlacementBottom,
		Gap:        6,
		Hidden:     true,
		Content: myui.View(func() {
			if ctx := myui.Current(); ctx != nil {
				light, dark := myui.LightTheme(), myui.DarkTheme()
				light.Background, dark.Background = style.Transparent, style.Transparent
				ctx.SetThemes(light, dark)
			}
			myui.Dynamic(func() {
				if rev != nil {
					_ = rev.Get()
				}
				render()
			})
		}),
	}
	if tray != nil {
		opts.Tray = tray
	} else {
		opts.Parent = parent
	}
	win := mygo.NewFlyout(opts)
	h.mu.Lock()
	h.islandWin = win
	h.mu.Unlock()
	return win
}

// SyncIslandFlyout updates the pure-Go Dynamic Island flyout's visibility and triggers a reactive redraw.
func (h *Host) SyncIslandFlyout(visible bool) {
	if h == nil || !IsAppRunning() {
		return
	}
	mygo.RunOnMain(func() {
		h.mu.Lock()
		win := h.islandWin
		wasVisible := h.islandVisible
		render := h.islandRender
		rev := h.flyoutRev
		h.mu.Unlock()

		if rev != nil {
			rev.Update(func(v int) int { return v + 1 })
		}
		if !visible {
			if win != nil && !win.IsDestroyed() && wasVisible {
				h.mu.Lock()
				h.islandVisible = false
				h.mu.Unlock()
				win.Hide()
			}
			return
		}
		if win == nil || win.IsDestroyed() {
			if render == nil {
				return
			}
			win = h.OpenIslandFlyout(render)
			if win == nil {
				return
			}
		}
		if !wasVisible {
			h.mu.Lock()
			h.islandVisible = true
			h.mu.Unlock()
			win.ShowInactive()
		}
	})
}
