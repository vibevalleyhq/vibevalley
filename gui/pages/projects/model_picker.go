package projects

import (
	"context"
	"maps"
	"time"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type modelProbe struct {
	loading, failed bool
	synced          time.Time
}

// Quota and background probes can arrive late or omit model data.
// A reported empty list is authoritative. Never inherit across configurations.
func mergeRuntimeObservation(old, rt protocol.RuntimeInfo) protocol.RuntimeInfo {
	if old.CheckedAt > rt.CheckedAt {
		return old
	}
	if rt.Models == nil && rt.Installation.Status == protocol.InstallationStatusAvailable &&
		old.Settings.BinPath == rt.Settings.BinPath && maps.Equal(old.Settings.Env, rt.Settings.Env) &&
		(old.MachineId == rt.MachineId || old.MachineId != nil && rt.MachineId != nil && *old.MachineId == *rt.MachineId) {
		rt.Models = old.Models
	}
	return rt
}

// A list request can finish behind a single-runtime refresh. Keep the
// newest observation for each runtime without mutating a shared query slice.
func mergeRuntimeCatalog(prev, next []protocol.RuntimeInfo) []protocol.RuntimeInfo {
	out := append([]protocol.RuntimeInfo(nil), next...)
	for i, rt := range out {
		for _, old := range prev {
			if !sameRuntimeID(old.Id, rt.Id) {
				continue
			}
			out[i] = mergeRuntimeObservation(old, rt)
			break
		}
	}
	return out
}

func (pg *Page) startModelProbeLocked(id string, force bool) bool {
	if pg.modelProbes == nil {
		pg.modelProbes = make(map[string]modelProbe)
	}
	probe := pg.modelProbes[id]
	if probe.loading {
		return false
	}
	if !force && !probe.failed && time.Since(probe.synced) < time.Minute {
		for _, rt := range pg.Runtimes {
			if sameRuntimeID(rt.Id, id) && rt.Models != nil && len(*rt.Models) > 0 {
				return false
			}
		}
	}
	probe.loading = true
	probe.failed = false
	pg.modelProbes[id] = probe
	return true
}

func (pg *Page) refreshModelPicker(s *state.App, id string, force bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	if id == "" {
		pg.scheduleRuntimesSync(s, true)
		return
	}
	if !pg.startModelProbeLocked(id, force) {
		return
	}
	pg.bumpDomains(s, DomainComposer)
	s.RunAsync("projects-models-"+id, func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 35*time.Second)
		defer cancel()
		info, err := s.Bridge.Call(ctx, protocol.OpRuntimeRefresh, protocol.RuntimeRefreshInput{Id: id})
		list, _ := s.Bridge.Call(ctx, protocol.OpRuntimeList, protocol.NoInput{})
		s.UpdateOnMain(func() {
			pg.finishModelProbeLocked(id, list, info, err == nil)
			pg.bumpDomains(s, DomainComposer)
		})
	})
}

func (pg *Page) finishModelProbeLocked(id string, list []protocol.RuntimeInfo, info protocol.RuntimeInfo, ok bool) {
	if len(list) == 0 {
		list = pg.Runtimes
	}
	merged := mergeRuntimeCatalog(pg.Runtimes, list)
	idx := -1
	for i, rt := range merged {
		if sameRuntimeID(rt.Id, id) {
			idx = i
			break
		}
	}
	valid := ok && sameRuntimeID(info.Id, id) && info.Models != nil && len(*info.Models) > 0
	if valid {
		if idx < 0 {
			merged = append(merged, info)
		} else if info.CheckedAt >= merged[idx].CheckedAt {
			merged[idx] = info
		}
	}
	pg.Runtimes = merged
	pg.modelProbes[id] = modelProbe{synced: time.Now(), failed: !valid}
}

// browseModelPickerRuntime previews another runtime's catalog without touching
// the active runtime/model or persisting any session configuration.
func (pg *Page) browseModelPickerRuntime(s *state.App, runtimeID string) {
	pg.browseModelPickerAgent(s, runtimeID, runtimeID)
}

// browseModelPickerAgent previews one specific agent/bot entry's runtime catalog
// without conflating sibling bots that share the same underlying runtime.
func (pg *Page) browseModelPickerAgent(s *state.App, agentID, runtimeID string) {
	if runtimeID == "" || pg.ModelMenuSig == nil || !pg.ModelMenuSig.Peek() {
		return
	}
	pg.ModelPickerAgentID = agentID
	pg.ModelPickerRuntime = runtimeID
	if pg.ModelSearch != nil {
		pg.ModelSearch.Set("")
	}
	pg.refreshModelPicker(s, runtimeID, false)
	pg.bumpDomains(s, DomainComposer)
}
