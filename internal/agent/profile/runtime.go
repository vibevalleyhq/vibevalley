package profile

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/agent/machine/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcache "vibevalley.dev/vibevalley/kit/cache"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

const (
	probeTimeout      = 10 * time.Second
	heldCacheCapacity = 128
)

// ProfileHost decouples RuntimeFleet from server Context and LiveState.
type ProfileHost interface {
	Now() int64
	Tasks() *kitcore.TaskGroup
	PublishRuntime(at int64, info protocol.RuntimeInfo)
	PublishNotice(at int64, level protocol.NoticeLevel, message string)
}

// Resolved holds the resolved OAR runtime and merged settings for opening a session on a profile.
type Resolved struct {
	Runtime   oarcore.Runtime
	MachineID string
	IsLocal   bool
	BinPath   string
	Model     string
	Effort    string
	Env       map[string]string
}

// Assessment evaluates a profile against its runtime's latest probe state.
type Assessment struct {
	Agent    protocol.Agent
	Info     *protocol.RuntimeInfo
	Problems []protocol.AgentProblem
	Blocking []protocol.AgentProblem
}

func (a Assessment) Usable() bool {
	return a.Agent.Enabled && len(a.Blocking) == 0
}

type probeIntent uint8

const (
	probeBackground probeIntent = iota
	probeExplicit
)

type observation struct {
	info   protocol.RuntimeInfo
	locale string
	read   uint64
}

// DailySpend tracks per-runtime CNY spend for the current local calendar day.
type DailySpend struct {
	day       string
	byRuntime map[string]float64
}

func newDailySpend() DailySpend {
	return DailySpend{
		day:       time.Now().Format("2006-01-02"),
		byRuntime: make(map[string]float64),
	}
}

func (d *DailySpend) syncDay() {
	today := time.Now().Format("2006-01-02")
	if d.day != today {
		d.day = today
		clear(d.byRuntime)
	}
}

func (d *DailySpend) Add(runtimeID string, cny float64) float64 {
	d.syncDay()
	key := strings.TrimPrefix(runtimeID, "acp:")
	d.byRuntime[key] += cny
	return d.byRuntime[key]
}

func (d *DailySpend) Get(runtimeID string) *protocol.JsNumber {
	d.syncDay()
	key := strings.TrimPrefix(runtimeID, "acp:")
	if v := d.byRuntime[key]; v > 0 {
		n := protocol.JsNumber(v)
		return &n
	}
	return nil
}

// RuntimeFleet probes and caches runtime installation, model catalogs, and quota
// across local and remote machines with monotonic probe generations to prevent stale overwrites.
type RuntimeFleet struct {
	localProvider pool.LocalRuntimeProvider
	machines      *pool.MachineRegistry
	profiles      *ProfileStore
	host          ProfileHost
	background    bool
	locale        string

	mu      sync.Mutex
	held    *kitcache.LRU[string, observation]
	spend   DailySpend
	probing map[string]struct{}

	reads  atomic.Uint64
	ctx    context.Context
	cancel context.CancelFunc
}

// NewRuntimeFleet creates a RuntimeFleet backed by localProvider and machines.
func NewRuntimeFleet(localProvider pool.LocalRuntimeProvider, machines *pool.MachineRegistry, profiles *ProfileStore, host ProfileHost, background bool) *RuntimeFleet {
	ctx, cancel := host.Tasks().ChildContext()
	f := &RuntimeFleet{
		localProvider: localProvider,
		machines:      machines,
		profiles:      profiles,
		host:          host,
		background:    background,
		locale:        profiles.locale,
		held:          kitcache.NewLRU[string, observation](heldCacheCapacity),
		spend:         newDailySpend(),
		probing:       make(map[string]struct{}),
		ctx:           ctx,
		cancel:        cancel,
	}
	if background {
		for _, id := range f.knownIDs() {
			rtID := id
			host.Tasks().Go("runtime.probe."+rtID, func(ctx context.Context) {
				_, _ = f.probe(ctx, rtID, probeBackground)
			})
		}
	}
	return f
}

// Close cancels any background probe tasks.
func (f *RuntimeFleet) Close() {
	f.cancel()
}

// RecordSpend adds CNY spend for runtimeID on the current local calendar day.
func (f *RuntimeFleet) RecordSpend(runtimeID string, cny float64) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.spend.Add(runtimeID, cny)
}

func (f *RuntimeFleet) knownIDs() []string {
	ids := RuntimeIDs()
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		seen[id] = struct{}{}
	}
	if f.localProvider != nil {
		for _, rt := range f.localProvider.List() {
			bare := strings.TrimPrefix(rt.ID(), "acp:")
			if _, ok := seen[bare]; !ok {
				ids = append(ids, bare)
				seen[bare] = struct{}{}
			}
		}
	}
	return ids
}

func (f *RuntimeFleet) findRuntime(id string) oarcore.Runtime {
	if f.localProvider != nil {
		if rt := f.localProvider.Get(id); rt != nil {
			return rt
		}
		if rt := oarcore.FindRuntime(f.localProvider.List(), id); rt != nil {
			return rt
		}
	}
	if f.machines != nil {
		if _, rt := f.machines.ResolveLocalOrAny(id); rt != nil {
			return rt
		}
	}
	return nil
}

func (f *RuntimeFleet) placeholderInfo(id string) protocol.RuntimeInfo {
	settings := f.profiles.Settings(id)
	f.mu.Lock()
	spent := f.spend.Get(id)
	f.mu.Unlock()

	info := protocol.RuntimeInfo{
		Id:           id,
		Preset:       PresetOf(id, f.locale),
		Support:      SupportOf(id, f.locale),
		Installation: protocol.NewInstallationChecking(),
		Settings:     settings,
		SpentToday:   spent,
		CheckedAt:    0,
	}
	info.Stop = MoneyStop(&info, f.locale)
	return info
}

// Runtimes returns cached RuntimeInfo snapshots for every known runtime.
func (f *RuntimeFleet) Runtimes() []protocol.RuntimeInfo {
	ids := f.knownIDs()
	out := make([]protocol.RuntimeInfo, 0, len(ids))
	f.mu.Lock()
	for _, id := range ids {
		if obs, ok := f.held.Get(id); ok {
			info := obs.info
			info.Settings = f.profiles.Settings(id)
			info.SpentToday = f.spend.Get(id)
			info.Stop = MoneyStop(&info, f.locale)
			out = append(out, info)
		} else {
			f.mu.Unlock()
			out = append(out, f.placeholderInfo(id))
			f.mu.Lock()
		}
	}
	f.mu.Unlock()
	return out
}

// Refresh explicitly probes runtime id and returns the updated RuntimeInfo (or nil if unknown).
func (f *RuntimeFleet) Refresh(ctx context.Context, id string) *protocol.RuntimeInfo {
	info, ok := f.probe(ctx, id, probeExplicit)
	if !ok {
		return nil
	}
	return &info
}

// Update persists updated RuntimeSettings for id and re-probes it explicitly.
func (f *RuntimeFleet) Update(ctx context.Context, id string, settings protocol.RuntimeSettings) (*protocol.RuntimeInfo, *protocol.ApiError) {
	if f.findRuntime(id) == nil {
		known := false
		for _, k := range f.knownIDs() {
			if k == id {
				known = true
				break
			}
		}
		if !known {
			return nil, nil
		}
	}
	if _, err := f.profiles.SaveSettings(id, settings); err != nil {
		return nil, err
	}
	info, ok := f.probe(ctx, id, probeExplicit)
	if !ok {
		ph := f.placeholderInfo(id)
		return &ph, nil
	}
	return &info, nil
}

func (f *RuntimeFleet) probe(ctx context.Context, id string, intent probeIntent) (protocol.RuntimeInfo, bool) {
	rt := f.findRuntime(id)
	if rt == nil {
		return protocol.RuntimeInfo{}, false
	}
	gen := f.reads.Add(1)

	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	var inst protocol.Installation
	if intent == probeBackground && rt.ProbesStartAgent() {
		inst = protocol.NewInstallationChecking()
	} else {
		inst = convertInstallation(rt.Installation(probeCtx), rt.ID())
	}

	var modelsPtr *[]protocol.ModelEntry
	var usagePtr *protocol.AccountUsage
	if inst.Status == protocol.InstallationStatusAvailable {
		if models, err := rt.ListModels(probeCtx); err == nil {
			entries := make([]protocol.ModelEntry, len(models))
			for i, m := range models {
				entries[i] = protocol.ModelEntry{
					Id:            m.ID,
					Name:          m.DisplayName,
					EffortLevels:  append([]string(nil), m.EffortLevels...),
					DefaultEffort: m.DefaultEffort,
					IsDefault:     m.IsDefault,
				}
			}
			modelsPtr = &entries
		}
		if usage, err := rt.AccountUsage(probeCtx); err == nil {
			u := convertAccountUsage(usage)
			usagePtr = &u
		}
	}

	now := f.host.Now()
	settings := f.profiles.Settings(id)
	f.mu.Lock()
	spent := f.spend.Get(id)
	info := protocol.RuntimeInfo{
		Id:           id,
		Preset:       PresetOf(id, f.locale),
		Support:      SupportOf(id, f.locale),
		Installation: inst,
		Models:       modelsPtr,
		Usage:        usagePtr,
		Settings:     settings,
		SpentToday:   spent,
		Quota:        QuotaOf(usagePtr),
		CheckedAt:    now,
	}
	info.Stop = MoneyStop(&info, f.locale)

	// Monotonic generation guard: never let an older probe overwrite a newer one.
	if prev, ok := f.held.Get(id); !ok || gen >= prev.read {
		f.held.Insert(id, observation{info: info, locale: f.locale, read: gen})
	} else {
		info = prev.info
	}
	f.mu.Unlock()

	f.host.PublishRuntime(now, info)
	return info, true
}

// ProblemsOf returns blocking and warning problems for agent against its latest runtime state.
func (f *RuntimeFleet) ProblemsOf(agent *protocol.Agent) []protocol.AgentProblem {
	var info *protocol.RuntimeInfo
	f.mu.Lock()
	if obs, ok := f.held.Get(agent.Runtime); ok {
		cp := obs.info
		info = &cp
	}
	f.mu.Unlock()
	if info == nil && f.findRuntime(agent.Runtime) != nil {
		ph := f.placeholderInfo(agent.Runtime)
		info = &ph
	}
	return AgentProblems(agent, info, f.locale)
}

// Resolve resolves the concrete OAR Runtime and merged settings/env for agent.
func (f *RuntimeFleet) Resolve(agent *protocol.Agent) (*Resolved, *protocol.ApiError) {
	if agent.Mode == protocol.AgentExecutionModeExternal {
		return nil, protocol.NewApiError(protocol.BizCodeRuntimeRefused, fmt.Sprintf("external agent %q cannot be auto-dispatched", agent.Id))
	}
	var rt oarcore.Runtime
	machineID := pool.LocalMachineID
	isLocal := true

	if agent.MachineId != nil && strings.TrimSpace(*agent.MachineId) != "" && *agent.MachineId != pool.LocalMachineID {
		machineID = strings.TrimSpace(*agent.MachineId)
		isLocal = false
		if f.machines != nil {
			m, found := f.machines.Resolve(protocol.NewRuntimeRef(machineID, agent.Runtime))
			if m == nil || found == nil {
				return nil, protocol.NewApiError(protocol.BizCodeRuntimeRefused, fmt.Sprintf("runtime %s/%s not found", machineID, agent.Runtime))
			}
			if m.Descriptor().Status != protocol.MachineStatusOnline {
				return nil, protocol.NewApiError(protocol.BizCodeRuntimeRefused, fmt.Sprintf("machine %s is %s", machineID, m.Descriptor().Status))
			}
			rt = found
		}
	} else {
		rt = f.findRuntime(agent.Runtime)
	}
	if rt == nil {
		return nil, protocol.NewApiError(protocol.BizCodeRuntimeNotFound, fmt.Sprintf("runtime %q not found", agent.Runtime))
	}

	settings := f.profiles.Settings(agent.Runtime)
	model := strings.TrimSpace(agent.Model)
	if model == "" {
		model = strings.TrimSpace(settings.DefaultModel)
	}
	effort := strings.TrimSpace(agent.Effort)
	if effort == "" {
		effort = strings.TrimSpace(settings.DefaultEffort)
	}
	env := make(map[string]string, len(settings.Env)+len(agent.Env))
	for k, v := range settings.Env {
		env[k] = v
	}
	for k, v := range agent.Env {
		env[k] = v
	}

	return &Resolved{
		Runtime:   rt,
		MachineID: machineID,
		IsLocal:   isLocal,
		BinPath:   settings.BinPath,
		Model:     model,
		Effort:    effort,
		Env:       env,
	}, nil
}

func convertInstallation(inst oarcore.Installation, runtimeID string) protocol.Installation {
	switch inst.Kind {
	case oarcore.InstallAvailable:
		via := protocol.ViaExecutable
		if spec, ok := oarcore.LookupRuntimeSpec(runtimeID); ok && spec.InProcess {
			via = protocol.ViaBundled
		}
		return protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     via,
			Command: inst.Path,
			Version: inst.Version,
		})
	case oarcore.InstallNotInstalled:
		return protocol.NewInstallationNotFound()
	case oarcore.InstallMissingApiKey:
		fix := protocol.MissingDeepseekKey
		return protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{
			Reason: "API key not configured",
			Fix:    &fix,
		})
	case oarcore.InstallLoginRequired:
		return protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{
			Reason: "local sign-in required",
		})
	default:
		reason := inst.Reason
		if reason == "" {
			reason = "runtime unusable"
		}
		return protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{
			Reason: reason,
		})
	}
}

func convertAccountUsage(u oarcore.AccountUsage) protocol.AccountUsage {
	switch u.Kind {
	case oarcore.AccountUsageAvailable:
		windows := make([]protocol.UsageWindow, len(u.Windows))
		for i, w := range u.Windows {
			var resetsAt *int64
			if w.ResetsAt != nil && *w.ResetsAt != "" {
				if parsed, err := time.Parse(time.RFC3339, *w.ResetsAt); err == nil {
					ms := parsed.UnixMilli()
					resetsAt = &ms
				}
			}
			windows[i] = protocol.UsageWindow{
				Label:       w.Label,
				UsedPercent: protocol.JsNumber(w.UsedRatio * 100.0),
				ResetsAt:    resetsAt,
			}
		}
		return protocol.NewAccountUsageOk(protocol.AccountUsageOk{
			Subscription: u.Plan,
			Windows:      windows,
		})
	case oarcore.AccountUsageReauthRequired:
		return protocol.NewAccountUsageLoginRequired()
	default:
		return protocol.NewAccountUsageUnavailable(protocol.AccountUsageUnavailable{
			Reason: u.Reason,
		})
	}
}
