package shell

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

// TerminalGridSnapshot captures the visible character grid of an active embedded PTY terminal.
type TerminalGridSnapshot struct {
	TerminalID string   `json:"terminalId,omitempty"`
	Cols       int      `json:"cols"`
	Rows       int      `json:"rows"`
	Text       []string `json:"text"`
}

// VDPHooks holds optional VDP automation callbacks bound to a Shell instance.
type VDPHooks struct {
	uiMu                 sync.Mutex
	TerminalGridProvider func(terminalID string) TerminalGridSnapshot
	TerminalInputSender  func(text string, enter bool) error
	OpenPaneHandler      func(kind string, params json.RawMessage) error
	ClosePaneHandler     func(kind string, tabID *uint64, titleContains string) error
	CommandRunner        func(command string) error
	SaveHandler          func() error
	ActionDispatcher     func(action hostproto.HostAction) error
	RootProvider         func() *myui.Tester
}

var (
	vdpHooksMu      sync.RWMutex
	vdpHooksByShell = map[*Shell]*VDPHooks{}
)

func getOrCreateVDPHooks(s *Shell) *VDPHooks {
	h, ok := vdpHooksByShell[s]
	if !ok {
		h = &VDPHooks{}
		vdpHooksByShell[s] = h
	}
	return h
}

// SetTerminalHooks registers both terminal grid readback and terminal input injection callbacks on s.
func (s *Shell) SetTerminalHooks(
	gridFn func(terminalID string) TerminalGridSnapshot,
	sendFn func(text string, enter bool) error,
) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	h := getOrCreateVDPHooks(s)
	h.TerminalGridProvider = gridFn
	h.TerminalInputSender = sendFn
	vdpHooksMu.Unlock()
}

// SetTerminalGridProvider registers a callback returning the active PTY terminal grid for VDP.
func (s *Shell) SetTerminalGridProvider(fn func(terminalID string) TerminalGridSnapshot) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).TerminalGridProvider = fn
	vdpHooksMu.Unlock()
}

// SetTerminalInputSender registers a callback sending text/enter input to the active PTY terminal for VDP.
func (s *Shell) SetTerminalInputSender(fn func(text string, enter bool) error) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).TerminalInputSender = fn
	vdpHooksMu.Unlock()
}

// TerminalGrid queries the registered terminal grid provider, returning ok=false when none is registered.
func (s *Shell) TerminalGrid(terminalID string) (TerminalGridSnapshot, bool) {
	if s == nil {
		return TerminalGridSnapshot{}, false
	}
	vdpHooksMu.RLock()
	var fn func(string) TerminalGridSnapshot
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.TerminalGridProvider
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return TerminalGridSnapshot{}, false
	}
	snap := fn(terminalID)
	if snap.Text == nil {
		snap.Text = []string{}
	}
	return snap, true
}

// SendTerminalInput forwards input text to the registered terminal sender.
func (s *Shell) SendTerminalInput(text string, enter bool) (bool, error) {
	if s == nil {
		return false, nil
	}
	vdpHooksMu.RLock()
	var fn func(string, bool) error
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.TerminalInputSender
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return false, nil
	}
	return true, fn(text, enter)
}

// SetPaneHooks registers workspace open/close pane callbacks for VDP Shell.openPane and Shell.closePane.
func (s *Shell) SetPaneHooks(
	openFn func(kind string, params json.RawMessage) error,
	closeFn func(kind string, tabID *uint64, titleContains string) error,
) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	h := getOrCreateVDPHooks(s)
	h.OpenPaneHandler = openFn
	h.ClosePaneHandler = closeFn
	vdpHooksMu.Unlock()
}

// SetOpenPaneHandler registers a callback handling VDP Shell.openPane(kind, params).
func (s *Shell) SetOpenPaneHandler(fn func(kind string, params json.RawMessage) error) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).OpenPaneHandler = fn
	vdpHooksMu.Unlock()
}

// SetClosePaneHandler registers a callback handling VDP Shell.closePane(kind, tabId, titleContains).
func (s *Shell) SetClosePaneHandler(fn func(kind string, tabID *uint64, titleContains string) error) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).ClosePaneHandler = fn
	vdpHooksMu.Unlock()
}

// OpenVDPPane invokes the registered workspace pane open handler, returning handled=false if unset.
func (s *Shell) OpenVDPPane(kind string, params json.RawMessage) (bool, error) {
	if s == nil {
		return false, nil
	}
	vdpHooksMu.RLock()
	var fn func(string, json.RawMessage) error
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.OpenPaneHandler
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return false, nil
	}
	return true, fn(kind, params)
}

// CloseVDPPane invokes the registered workspace pane close handler, returning handled=false if unset.
func (s *Shell) CloseVDPPane(kind string, tabID *uint64, titleContains string) (bool, error) {
	if s == nil {
		return false, nil
	}
	vdpHooksMu.RLock()
	var fn func(string, *uint64, string) error
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.ClosePaneHandler
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return false, nil
	}
	return true, fn(kind, tabID, titleContains)
}

// SetVDPCommandRunner registers a callback for VDP Shell.runCommand.
func (s *Shell) SetVDPCommandRunner(fn func(command string) error) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).CommandRunner = fn
	vdpHooksMu.Unlock()
}

// RunVDPCommand invokes the registered VDP command runner, if any.
func (s *Shell) RunVDPCommand(command string) (bool, error) {
	if s == nil {
		return false, nil
	}
	vdpHooksMu.RLock()
	var fn func(string) error
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.CommandRunner
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return false, nil
	}
	return true, fn(command)
}

// SetVDPSaveHandler registers a callback for VDP Shell.save.
func (s *Shell) SetVDPSaveHandler(fn func() error) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).SaveHandler = fn
	vdpHooksMu.Unlock()
}

// TriggerVDPSave invokes the registered VDP save callback, if any.
func (s *Shell) TriggerVDPSave() (bool, error) {
	if s == nil {
		return false, nil
	}
	vdpHooksMu.RLock()
	var fn func() error
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.SaveHandler
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return false, nil
	}
	return true, fn()
}

// SetVDPActionDispatcher registers a callback for VDP Shell.dispatchAction.
func (s *Shell) SetVDPActionDispatcher(fn func(action hostproto.HostAction) error) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).ActionDispatcher = fn
	vdpHooksMu.Unlock()
}

// DispatchVDPAction invokes the registered VDP host-action dispatcher, if any.
func (s *Shell) DispatchVDPAction(action hostproto.HostAction) (bool, error) {
	if s == nil {
		return false, nil
	}
	vdpHooksMu.RLock()
	var fn func(hostproto.HostAction) error
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.ActionDispatcher
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return false, nil
	}
	return true, fn(action)
}

// SetVDPRootProvider registers an explicit myui.Tester provider for VDP introspection & input automation.
func (s *Shell) SetVDPRootProvider(fn func() *myui.Tester) {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	getOrCreateVDPHooks(s).RootProvider = fn
	vdpHooksMu.Unlock()
}

// VDPRoot returns the registered myui.Tester from Shell hooks, or nil if unset.
func (s *Shell) VDPRoot() *myui.Tester {
	if s == nil {
		return nil
	}
	vdpHooksMu.RLock()
	var fn func() *myui.Tester
	if h, ok := vdpHooksByShell[s]; ok {
		fn = h.RootProvider
	}
	vdpHooksMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn()
}

// ClearVDPHooks removes all VDP hook registrations associated with s.
func (s *Shell) ClearVDPHooks() {
	if s == nil {
		return
	}
	vdpHooksMu.Lock()
	delete(vdpHooksByShell, s)
	vdpHooksMu.Unlock()
}

// RunOnUI executes fn on the main UI thread when a live Cocoa/MyGo application loop is active,
// or serialized on a per-shell UI mutex in headless/test environments.
func (s *Shell) RunOnUI(ctx context.Context, fn func()) error {
	if fn == nil {
		return nil
	}
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil && platform.IsAppRunning() {
		done := make(chan struct{})
		s.Host.Update(func() {
			defer close(done)
			fn()
		})
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errors.New("shell: ui thread dispatch timed out")
		}
	}
	if s != nil {
		vdpHooksMu.Lock()
		h := getOrCreateVDPHooks(s)
		vdpHooksMu.Unlock()
		h.uiMu.Lock()
		defer h.uiMu.Unlock()
	}
	fn()
	return nil
}
