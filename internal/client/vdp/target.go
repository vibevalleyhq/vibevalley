package vdp

import (
	"context"

	"vibevalley.dev/vibevalley/internal/client/bridge"
)

// ShellStateSnapshot holds the shell state reported by Shell.getState across desktop and mobile shells.
type ShellStateSnapshot struct {
	Route         string
	SubRoute      string
	Theme         string
	SidebarOpen   bool
	SplitPaneOpen bool
	Opening       bool
	LayerCount    int
}

// Target decouples the slim VDP domain gate from desktop/mobile shell implementations.
// Native UI tree/input/screenshot automation is handled by github.com/egoist/mygo/plugins/automation.
type Target interface {
	VDPBridge() *bridge.Bridge
	VDPAppVersion() string
	RunOnUI(ctx context.Context, fn func()) error
	VDPShellState() ShellStateSnapshot
	Navigate(route string)
	SetTheme(theme string)
	VDPQuit()
	VDPUpdateStateJSON() any
	VDPSetDioramaClock(ms *int64)
	VDPMetricsJSON(width, height float32) any
	VDPTerminalGridJSON(termID string) (any, bool)
	SendTerminalInput(text string, enter bool) (bool, error)
}
