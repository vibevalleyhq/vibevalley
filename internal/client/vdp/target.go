package vdp

import (
	"context"
	"encoding/json"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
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

// Target decouples VDP from desktop-specific shell/platform packages so both Desktop and Mobile
// clients share the exact same 36-command loopback VDP inspection and automation gate.
type Target interface {
	VDPBridge() *bridge.Bridge
	VDPAppVersion() string
	VDPMainWindow() *mygo.Window
	VDPRoot() *myui.Tester
	View()
	RunOnUI(ctx context.Context, fn func()) error
	VDPInvalidate()
	Bump()
	VDPShellState() ShellStateSnapshot
	Navigate(route string)
	VDPOpenPane(kind string, params json.RawMessage) error
	VDPClosePane(kind string, tabID *uint64, titleContains string) error
	SetTheme(theme string)
	RunVDPCommand(cmd string) (bool, error)
	VDPDispatchAction(raw json.RawMessage) (bool, error)
	TriggerVDPSave() (bool, error)
	VDPQuit()
	VDPUpdateStateJSON() any
	VDPSetDioramaClock(ms *int64)
	VDPMetricsJSON(width, height float32) any
	VDPTerminalGridJSON(termID string) (any, bool)
	SendTerminalInput(text string, enter bool) (bool, error)
}

// ParseVDPKeyChord parses a VDP key chord spec (exported for contract tests).
var ParseVDPKeyChord = parseVDPKeyChord
