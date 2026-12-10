package profile

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/agent/machine/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Profile is the top-level facade grouping ProfileStore and RuntimeFleet.
type Profile struct {
	Store *ProfileStore
	Fleet *RuntimeFleet
}

// Open opens agent profiles under home and initializes RuntimeFleet over localProvider.
func Open(host ProfileHost, home string, starters []string, localProvider pool.LocalRuntimeProvider, background bool) (*Profile, error) {
	machines := pool.NewMachineRegistryWithLocal(localProvider)
	return OpenWithMachines(host, home, starters, localProvider, machines, background)
}

// OpenWithMachines opens agent profiles routing execution through a shared MachineRegistry.
func OpenWithMachines(host ProfileHost, home string, starters []string, localProvider pool.LocalRuntimeProvider, machines *pool.MachineRegistry, background bool) (*Profile, error) {
	store, err := OpenProfileStore(home, starters, "zh")
	if err != nil {
		return nil, err
	}
	fleet := NewRuntimeFleet(localProvider, machines, store, host, background)
	return &Profile{Store: store, Fleet: fleet}, nil
}

func (p *Profile) Close() { p.Fleet.Close() }

// AgentKey normalizes a user-written agent name/code/id to its profile ID when found.
func (p *Profile) AgentKey(written string) string {
	key := strings.TrimSpace(written)
	if key == "" {
		return ""
	}
	if a := p.Store.Named(key); a != nil {
		return a.Id
	}
	return key
}

func (p *Profile) All() []protocol.Agent            { return p.Store.All() }
func (p *Profile) Agents() []protocol.Agent         { return p.Store.Agents() }
func (p *Profile) ManagedWorkers() []protocol.Agent { return p.Store.ManagedWorkers() }
func (p *Profile) Orchestrators() []protocol.Agent  { return p.Store.Orchestrators() }
func (p *Profile) IsOrchestrator(id string) bool    { return p.Store.IsOrchestrator(id) }
func (p *Profile) Agent(id string) *protocol.Agent  { return p.Store.Agent(id) }
func (p *Profile) Named(key string) *protocol.Agent { return p.Store.Named(key) }
func (p *Profile) Skills() []protocol.Skill         { return p.Store.Skills() }
func (p *Profile) Templates() []protocol.AgentTemplate {
	return p.Store.Templates()
}
func (p *Profile) Runtimes() []protocol.RuntimeInfo { return p.Fleet.Runtimes() }

func (p *Profile) RuntimeRefresh(ctx context.Context, id string) (protocol.RuntimeInfo, *protocol.ApiError) {
	info := p.Fleet.Refresh(ctx, id)
	if info == nil {
		return protocol.RuntimeInfo{}, protocol.NewApiError(protocol.BizCodeRuntimeNotFound, fmt.Sprintf("runtime %q not found", id))
	}
	return *info, nil
}

func (p *Profile) RuntimeSettingUpdate(ctx context.Context, id string, settings protocol.RuntimeSettings) (protocol.RuntimeInfo, *protocol.ApiError) {
	info, err := p.Fleet.Update(ctx, id, settings)
	if err != nil {
		return protocol.RuntimeInfo{}, err
	}
	if info == nil {
		return protocol.RuntimeInfo{}, protocol.NewApiError(protocol.BizCodeRuntimeNotFound, fmt.Sprintf("runtime %q not found", id))
	}
	return *info, nil
}

func (p *Profile) AgentCreate(a protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	return p.Store.Create(a)
}

func (p *Profile) AgentUpdate(a protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	return p.Store.Save(a)
}

func (p *Profile) AgentRegister(input protocol.AgentRegisterInput) (protocol.Agent, *protocol.ApiError) {
	return p.Store.RegisterExternal(input)
}

func (p *Profile) AgentDelete(id string) *protocol.ApiError {
	return p.Store.Remove(id)
}

func (p *Profile) DefaultProfileForRuntime(runtimeID string) *protocol.Agent {
	return p.Store.DefaultProfileForRuntime(runtimeID)
}

// ResolveExternalCaller maps a terminal/MCP caller hint (profile id, runtime id, CLI alias like "agy", or User-Agent)
// to the corresponding Agent profile.
func (p *Profile) ResolveExternalCaller(hint string) *protocol.Agent {
	raw := strings.TrimSpace(hint)
	if raw == "" {
		return nil
	}
	if exact := p.Store.Agent(raw); exact != nil {
		return exact
	}
	lower := strings.ToLower(raw)
	if lower == "agy" {
		return p.Store.DefaultProfileForRuntime("antigravity")
	}
	if lower == "pi" || lower == "pi-agent" || lower == "pi-coding-agent" {
		return p.Store.DefaultProfileForRuntime("pi")
	}
	aliases := [...]string{
		"antigravity", "claude", "codex", "opencode",
		"qwen", "qoder", "codebuddy", "grok", "kimi",
	}
	for _, rt := range aliases {
		if strings.Contains(lower, rt) {
			return p.Store.DefaultProfileForRuntime(rt)
		}
	}
	return nil
}

func (p *Profile) AgentTemplateInstall(id string, runtimeOverride string) (protocol.Agent, *protocol.ApiError) {
	return p.Store.InstallTemplate(id, runtimeOverride, nil)
}

func (p *Profile) AgentTemplateUpdate(agentID string) (protocol.Agent, *protocol.ApiError) {
	return p.Store.UpdateFromTemplate(agentID)
}

func (p *Profile) AgentTemplateAdd(path string) (protocol.AgentTemplate, *protocol.ApiError) {
	return p.Store.AddTemplate(path)
}

func (p *Profile) AgentTemplateDelete(id string) *protocol.ApiError {
	return p.Store.RemoveTemplate(id)
}

func (p *Profile) SkillCreate(skill protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	return p.Store.CreateSkill(skill)
}

func (p *Profile) SkillUpdate(skill protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	return p.Store.SaveSkill(skill)
}

func (p *Profile) SkillDelete(id string) *protocol.ApiError {
	return p.Store.RemoveSkill(id)
}

func (p *Profile) Validate(agents []protocol.Agent) []protocol.AgentValidation {
	out := make([]protocol.AgentValidation, len(agents))
	for i := range agents {
		out[i] = protocol.AgentValidation{
			Id:       agents[i].Id,
			Problems: p.Fleet.ProblemsOf(&agents[i]),
		}
	}
	return out
}
