package platform

import (
	"strings"

	"github.com/egoist/mygo"
)

// AppRunning reports whether mygo's native OS event loop is currently running.
func AppRunning() bool {
	return appRunning.Load()
}

// ChannelWindowTitle formats the desktop window title for the active release channel,
// matching the Rust macOS shell ("VibeValley" on release, "VibeValley (<channel>)" otherwise).
func ChannelWindowTitle(channel string) string {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "dev":
		return "VibeValley (dev)"
	case "alpha":
		return "VibeValley (alpha)"
	case "beta":
		return "VibeValley (beta)"
	default:
		return "VibeValley"
	}
}

// SetAppIcon applies the channel-specific Dock / Command-Tab application icon PNG
// and promotes/activates the native desktop application on macOS.
func SetAppIcon(pngBytes []byte) error {
	var setErr error
	if len(pngBytes) > 0 {
		setErr = mygo.App.Dock.SetIcon(pngBytes)
	}
	activateRegularApp()
	return setErr
}

// SetupBrandTray installs a full-color channel-scoped menu-bar / system tray icon.
// Unlike monochrome template icons, VibeValley's tray-{dev,alpha,beta,release}.png
// assets carry distinct channel badge colors and must render with IconIsTemplate=false.
func (h *Host) SetupBrandTray(channel, title, tooltip string, iconPNG []byte, menu *mygo.Menu) error {
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		ch = "release"
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "vibevalley-tray-" + ch,
		Title:          title,
		ToolTip:        tooltip,
		Icon:           iconPNG,
		IconIsTemplate: false,
		Menu:           menu,
	})
	if err != nil {
		return err
	}
	h.mu.Lock()
	if h.tray != nil {
		h.tray.Destroy()
	}
	h.tray = tray
	h.mu.Unlock()
	return nil
}

// BuildTrayMenu constructs the standard menu-bar tray menu with Show Window,
// Open Farm, and Quit actions.
func BuildTrayMenu(channel string, onShow func(), onFarm func(), onQuit func()) *mygo.Menu {
	title := ChannelWindowTitle(channel)
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: title, Disabled: true},
		mygo.Separator(),
		{Label: "Show Workbench", Click: menuClick(onShow)},
		{Label: "Open Jiangnan Farm", Click: menuClick(onFarm)},
		mygo.Separator(),
		{Label: "Quit VibeValley", Click: menuClick(onQuit)},
	})
}
