package shell

import (
	"context"
	"errors"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/desktop/platform"
)

// TerminalGridSnapshot captures the visible character grid of an active embedded PTY terminal.
type TerminalGridSnapshot struct {
	TerminalID string   `json:"terminalId,omitempty"`
	Cols       int      `json:"cols"`
	Rows       int      `json:"rows"`
	Text       []string `json:"text"`
}

// VDPHooks holds optional terminal inspection callbacks bound to a Shell instance.
type VDPHooks struct {
	uiMu                 sync.Mutex
	TerminalGridProvider func(terminalID string) TerminalGridSnapshot
	TerminalInputSender  func(text string, enter bool) error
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
