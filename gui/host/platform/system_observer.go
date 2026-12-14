package platform

import (
	"sync"

	"github.com/egoist/mygo"
)

// SystemObserver tracks OS appearance (dark/light) changes and sleep/wake lifecycle notifications.
type SystemObserver struct {
	mu             sync.Mutex
	started        bool
	themeListeners []func(isDark bool)
	sleepListeners []func()
	wakeListeners  []func()
}

func NewSystemObserver() *SystemObserver { return &SystemObserver{} }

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

func (o *SystemObserver) OnThemeChange(fn func(isDark bool)) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.themeListeners = append(o.themeListeners, fn)
	o.mu.Unlock()
}

func (o *SystemObserver) OnSleep(fn func()) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.sleepListeners = append(o.sleepListeners, fn)
	o.mu.Unlock()
}

func (o *SystemObserver) OnWake(fn func()) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.wakeListeners = append(o.wakeListeners, fn)
	o.mu.Unlock()
}

func (o *SystemObserver) EmitThemeChange(isDark bool) {
	o.mu.Lock()
	ls := append([]func(bool){}, o.themeListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn(isDark)
	}
}

func (o *SystemObserver) EmitSleep() {
	o.mu.Lock()
	ls := append([]func(){}, o.sleepListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn()
	}
}

func (o *SystemObserver) EmitWake() {
	o.mu.Lock()
	ls := append([]func(){}, o.wakeListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn()
	}
}
