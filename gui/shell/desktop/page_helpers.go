package shell

import (
	"context"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/layouts"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// ScrollState returns a persistent ScrollState scoped to this Shell instance and key name,
// preserving scroll position across reactive updates without leaking global references.
func (s *Shell) ScrollState(name string) *myui.ScrollState {
	if s == nil {
		return myui.NewScrollState()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scrollStates == nil {
		s.scrollStates = make(map[string]*myui.ScrollState)
	}
	if st, ok := s.scrollStates[name]; ok && st != nil {
		return st
	}
	st := myui.NewScrollState()
	s.scrollStates[name] = st
	return st
}

// PersistentScroll mounts a ScrollContainer outside myui.Dynamic backed by a Shell-scoped ScrollState.
func (s *Shell) PersistentScroll(p components.Palette, name string, body func()) myui.Element {
	return layouts.PersistentScroll(p, s.ScrollState(name), body)
}

// TrackRev reads Shell's Rev and ChromeRev signals so a Dynamic block subscribes to shell refreshes.
func (s *Shell) TrackRev() {
	if s == nil {
		return
	}
	if s.Rev != nil {
		_ = s.Rev.Get()
	}
	if s.ChromeRev != nil {
		_ = s.ChromeRev.Get()
	}
}

// TrackSeqSig reads a slice sequence signal when non-nil so a Dynamic block subscribes to updates.
func TrackSeqSig(sig *myui.Signal[int64]) {
	if sig != nil {
		_ = sig.Get()
	}
}

// RunRPCAsync executes a Bridge.Call on Shell's TaskGroup with an explicit timeout when running
// as a native app, and delivers the result back on the UI thread via s.Host.Update.
// In headless test mode (!platform.IsAppRunning()), it runs synchronously for deterministic tests.
func (s *Shell) RunRPCAsync(
	name string,
	timeout time.Duration,
	op string,
	req any,
	onDone func(bridge.CallReply, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !platform.IsAppRunning() || s.Host == nil || s.Host.MainWindow() == nil {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		reply, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(reply, err)
		}
		return
	}
	s.tasks.Go("rpc-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		reply, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.Host.Update(func() {
				onDone(reply, err)
			})
		}
	})
}
