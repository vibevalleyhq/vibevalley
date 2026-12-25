package platform

import (
	"sync"

	"github.com/egoist/mygo"
)

// SystemObserver tracks OS appearance (dark/light) changes and sleep/wake lifecycle notifications.
type systemObserver struct {
	mu             sync.Mutex
	started        bool
	themeListeners []func(isDark bool)
	sleepListeners []func()
	wakeListeners  []func()
}

func newSystemObserver() *systemObserver { return &systemObserver{} }

func (o *systemObserver) Start() {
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

func (o *systemObserver) OnThemeChange(fn func(isDark bool)) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.themeListeners = append(o.themeListeners, fn)
	o.mu.Unlock()
}

func (o *systemObserver) OnSleep(fn func()) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.sleepListeners = append(o.sleepListeners, fn)
	o.mu.Unlock()
}

func (o *systemObserver) OnWake(fn func()) {
	if fn == nil {
		return
	}
	o.mu.Lock()
	o.wakeListeners = append(o.wakeListeners, fn)
	o.mu.Unlock()
}

func (o *systemObserver) EmitThemeChange(isDark bool) {
	o.mu.Lock()
	ls := append([]func(bool){}, o.themeListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn(isDark)
	}
}

func (o *systemObserver) EmitSleep() {
	o.mu.Lock()
	ls := append([]func(){}, o.sleepListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn()
	}
}

func (o *systemObserver) EmitWake() {
	o.mu.Lock()
	ls := append([]func(){}, o.wakeListeners...)
	o.mu.Unlock()
	for _, fn := range ls {
		fn()
	}
}
