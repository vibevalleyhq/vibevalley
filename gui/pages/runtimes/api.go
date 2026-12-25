package runtimes

import (
	"context"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Page owns UI state and env/MCP editors for the `/runtimes` route on the main UI thread.
type Page struct {
	rev                *myui.Signal[uint64]
	pendingSettings    map[string]bool
	failedSettings     map[string]protocol.RuntimeSettings
	refreshingRuntimes map[string]bool
	loadStatus         state.AsyncStatus
	hasProbedModels    bool
	lastSessionsSeq    int64
	runtimes           []protocol.RuntimeInfo
	selectedID         string
	sidebarOpen        bool
	inspectorOpen      bool
	modelPickerSig     *myui.Signal[bool]
	editorDraft        *state.Draft[runtimeEditorDraft]
	binPathInput       *myui.Signal[string]
	maxWorkingInput    *myui.Signal[string]
	EnvKeyInput        *myui.Signal[string]
	EnvValInput        *myui.Signal[string]
	MCPNameInput       *myui.Signal[string]
	MCPCmdInput        *myui.Signal[string]
	refreshCount       int
	envExpanded        map[string]bool
	envReveal          map[string]bool
	oarInventory       map[string]runtimeOarInventory
	oarTabSigs         map[string]*myui.Signal[string]
	oarLifecycle       map[string]runtimeOarLifecycle
	oarAuthCodeSigs    map[string]*myui.Signal[string]
	oarLoginCancels    map[string]context.CancelFunc
}

// New constructs a Runtimes page with initialized editor signals.
func New() *Page {
	return newPage()
}

// MaskEnvValue redacts an environment variable value for display.
func MaskEnvValue(val string) string {
	return maskEnvValue(val)
}
