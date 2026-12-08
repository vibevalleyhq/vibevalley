//go:build darwin

package platform

import (
	"sync"

	"github.com/egoist/mygo"
)

// SystemObserver tracks OS appearance (dark/light) changes and sleep/wake lifecycle
// notifications (mirroring apps/mac/src/platform/system_observer_ffi.rs).
type SystemObserver struct {
	mu             sync.Mutex
	started        bool
	themeListeners []func(isDark bool)
	sleepListeners []func()
	wakeListeners  []func()
}

// NewSystemObserver creates an OS appearance & power-state observer.
func NewSystemObserver() *SystemObserver {
	return &SystemObserver{}
}

// Start registers OS theme change subscriptions via mygo.Theme when the native loop is running.
func (o *SystemObserver) Start() {
	o.mu.Lock()
	if o.started {
		o.mu.Unlock()
		return
	}
	o.started = true
	o.mu.Unlock()

	if appRunning.Load() {
		_ = mygo.Theme.OnUpdated(func() {
			o.EmitThemeChange(mygo.Theme.IsDark())
		})
	}
}

// OnThemeChange subscribes to OS light/dark appearance changes.
func (o *SystemObserver) OnThemeChange(fn func(isDark bool)) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.themeListeners = append(o.themeListeners, fn)
	o.mu.Unlock()
}

// OnSleep subscribes to OS sleep notifications.
func (o *SystemObserver) OnSleep(fn func()) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.sleepListeners = append(o.sleepListeners, fn)
	o.mu.Unlock()
}

// OnWake subscribes to OS wake-from-sleep notifications.
func (o *SystemObserver) OnWake(fn func()) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.wakeListeners = append(o.wakeListeners, fn)
	o.mu.Unlock()
}

// EmitThemeChange dispatches a dark/light appearance change to all registered listeners.
func (o *SystemObserver) EmitThemeChange(isDark bool) {
	o.mu.Lock()
	ls := append([]func(bool){}, o.themeListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn(isDark)
	}
}

// EmitSleep dispatches a system sleep event to all registered listeners.
func (o *SystemObserver) EmitSleep() {
	o.mu.Lock()
	ls := append([]func(){}, o.sleepListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn()
	}
}

// EmitWake dispatches a system wake event to all registered listeners.
func (o *SystemObserver) EmitWake() {
	o.mu.Lock()
	ls := append([]func(){}, o.wakeListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn()
	}
}
