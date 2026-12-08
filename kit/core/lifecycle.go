package core

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ShutdownPhase orders application teardown so upper modules drain before runtimes and storage.
type ShutdownPhase int

const (
	// PhaseModules drains domain services, connectors, pollers, and UI/gateway bridges (before TaskGroup).
	PhaseModules ShutdownPhase = iota
	// PhaseRuntime drains execution runtimes and child-process supervisors (after TaskGroup).
	PhaseRuntime
	// PhasePersistence drains database pools and durable storage engines (last).
	PhasePersistence
)

func (p ShutdownPhase) String() string {
	switch p {
	case PhaseModules:
		return "modules"
	case PhaseRuntime:
		return "runtime"
	case PhasePersistence:
		return "persistence"
	default:
		return "unknown"
	}
}

// ServiceProvider is a pluggable boot/teardown unit registered with Application.
type ServiceProvider interface {
	Name() string
	Phase() ShutdownPhase
	Boot(ctx context.Context, kit *Kit) error
	Close(ctx context.Context) error
}

type shutdownHook struct {
	phase ShutdownPhase
	name  string
	fn    func(ctx context.Context)
}

// Lifecycle manages ordered phased shutdown hooks.
type Lifecycle struct {
	mu    sync.Mutex
	hooks []shutdownHook
}

// NewLifecycle creates an empty Lifecycle registry.
func NewLifecycle() *Lifecycle {
	return &Lifecycle{}
}

// OnShutdown registers a teardown hook to execute when phase drains.
func (l *Lifecycle) OnShutdown(phase ShutdownPhase, name string, fn func(ctx context.Context)) {
	if fn == nil {
		return
	}
	l.mu.Lock()
	l.hooks = append(l.hooks, shutdownHook{
		phase: phase,
		name:  name,
		fn:    fn,
	})
	l.mu.Unlock()
}

// RegisterProvider registers provider.Close under provider.Phase().
func (l *Lifecycle) RegisterProvider(provider ServiceProvider) {
	if provider == nil {
		return
	}
	l.OnShutdown(provider.Phase(), provider.Name(), func(ctx context.Context) {
		if err := provider.Close(ctx); err != nil {
			slog.Warn("kit.core provider close error",
				slog.String("provider", provider.Name()),
				slog.String("phase", provider.Phase().String()),
				slog.Any("err", err),
			)
		}
	})
}

// PendingCount returns the number of hooks not yet drained.
func (l *Lifecycle) PendingCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hooks)
}

// DrainPhase concurrently drains all remaining hooks in phase up to grace.
// Returns true if all hooks completed within grace.
func (l *Lifecycle) DrainPhase(phase ShutdownPhase, grace time.Duration) bool {
	l.mu.Lock()
	var taken []shutdownHook
	var keep []shutdownHook
	for _, h := range l.hooks {
		if h.phase == phase {
			taken = append(taken, h)
		} else {
			keep = append(keep, h)
		}
	}
	l.hooks = keep
	l.mu.Unlock()

	if len(taken) == 0 {
		return true
	}

	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()

	var wg sync.WaitGroup
	for _, hook := range taken {
		h := hook
		wg.Add(1)
		go func() { //ward:allow bare-go
			defer func() {
				if r := recover(); r != nil {
					slog.Error("kit.core shutdown hook panic",
						slog.String("phase", phase.String()),
						slog.String("hook", h.name),
						slog.String("panic", fmt.Sprint(r)),
					)
				}
				wg.Done()
			}()
			h.fn(ctx)
		}()
	}

	done := make(chan struct{})
	go func() { //ward:allow bare-go
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return true
	case <-ctx.Done():
		slog.Warn("kit.core lifecycle phase drain timed out",
			slog.String("phase", phase.String()),
			slog.Int64("timeout_ms", grace.Milliseconds()),
		)
		return false
	}
}

// ShutdownAll orchestrates full ordered teardown:
// 1. PhaseModules -> 2. TaskGroup.Shutdown -> 3. PhaseRuntime -> 4. PhasePersistence.
func (l *Lifecycle) ShutdownAll(tasks *TaskGroup, moduleGrace, taskGrace time.Duration) bool {
	modOK := l.DrainPhase(PhaseModules, moduleGrace)
	taskOK := true
	if tasks != nil {
		taskOK = tasks.Shutdown(taskGrace)
	}
	rtOK := l.DrainPhase(PhaseRuntime, moduleGrace)
	persistOK := l.DrainPhase(PhasePersistence, moduleGrace)
	return modOK && taskOK && rtOK && persistOK
}

// Kit is the composite application kernel bundle carrying Clock, TaskGroup, EventBus, and Lifecycle.
type Kit struct {
	Clock     Clock
	Tasks     *TaskGroup
	Events    *EventBus
	Lifecycle *Lifecycle
}

// NewKit creates a production Kit using SystemClock.
func NewKit(parent context.Context) *Kit {
	return NewKitWithClock(parent, DefaultClock())
}

// NewKitWithClock creates a Kit with an explicit Clock.
func NewKitWithClock(parent context.Context, clock Clock) *Kit {
	if clock == nil {
		clock = DefaultClock()
	}
	return &Kit{
		Clock:     clock,
		Tasks:     NewTaskGroup(parent),
		Events:    NewEventBus(),
		Lifecycle: NewLifecycle(),
	}
}

// NewFakeKit creates a deterministic test Kit backed by a ManualClock starting at startMS.
func NewFakeKit(startMS int64) (*Kit, *ManualClock) {
	mc := NewManualClock(startMS)
	return NewKitWithClock(context.Background(), mc), mc
}

// Close runs full ordered shutdown on the Kit.
func (k *Kit) Close(grace time.Duration) bool {
	return k.Lifecycle.ShutdownAll(k.Tasks, grace, grace)
}

// Application is an explicit immutable composition root for booting and tearing down ServiceProviders.
type Application struct {
	kit       *Kit
	providers []ServiceProvider
	booted    bool
}

// NewApplication constructs an Application over kit (or a default Kit if nil).
func NewApplication(kit *Kit) *Application {
	if kit == nil {
		kit = NewKit(context.Background())
	}
	return &Application{kit: kit}
}

// Kit returns the underlying application Kit.
func (a *Application) Kit() *Kit { return a.kit }

// Register appends a ServiceProvider to the boot sequence.
func (a *Application) Register(provider ServiceProvider) *Application {
	if provider != nil {
		a.providers = append(a.providers, provider)
	}
	return a
}

// Boot boots all registered ServiceProviders in registration order, registering each provider's
// Close hook into Lifecycle. If any provider fails to boot, already-booted providers are drained.
func (a *Application) Boot(ctx context.Context) error {
	if a.booted {
		return nil
	}
	for _, p := range a.providers {
		if err := p.Boot(ctx, a.kit); err != nil {
			a.kit.Close(5 * time.Second)
			return WrapBizError("APP_BOOT_FAILED", ErrorInternal, fmt.Sprintf("boot provider %s failed", p.Name()), err)
		}
		a.kit.Lifecycle.RegisterProvider(p)
	}
	a.booted = true
	return nil
}

// Shutdown executes ordered teardown across all phases and managed tasks.
func (a *Application) Shutdown(grace time.Duration) bool {
	return a.kit.Close(grace)
}
