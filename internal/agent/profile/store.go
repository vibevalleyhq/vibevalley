package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// KeepHook is run before Save/Create returns; a non-nil ApiError refuses the change.
type KeepHook func(agent *protocol.Agent) *protocol.ApiError

type storedConfig struct {
	Agents     []protocol.Agent                    `json:"agents"`
	Settings   map[string]protocol.RuntimeSettings `json:"settings"`
	UserSkills []protocol.Skill                    `json:"-"`
}

func (s *storedConfig) clone() storedConfig {
	agents := make([]protocol.Agent, len(s.Agents))
	for i, a := range s.Agents {
		cp := a
		cp.Skills = append([]string(nil), a.Skills...)
		cp.Toolsets = append([]protocol.Toolset(nil), a.Toolsets...)
		cp.McpServers = append([]protocol.MCPServer(nil), a.McpServers...)
		cp.DisallowedTools = append([]string(nil), a.DisallowedTools...)
		cp.Tags = append([]string(nil), a.Tags...)
		if a.Env != nil {
			cp.Env = make(map[string]string, len(a.Env))
			maps.Copy(cp.Env, a.Env)
		}
		agents[i] = cp
	}
	settings := make(map[string]protocol.RuntimeSettings, len(s.Settings))
	for k, v := range s.Settings {
		cp := v
		if v.Env != nil {
			cp.Env = make(map[string]string, len(v.Env))
			maps.Copy(cp.Env, v.Env)
		}
		settings[k] = cp
	}
	skills := append([]protocol.Skill(nil), s.UserSkills...)
	return storedConfig{
		Agents:     agents,
		Settings:   settings,
		UserSkills: skills,
	}
}

type rawConfigFile struct {
	Agents   []protocol.Agent                    `json:"agents"`
	Skills   []protocol.Skill                    `json:"skills,omitempty"`
	Settings map[string]protocol.RuntimeSettings `json:"settings"`
}

func ensureAgentCodes(agents []protocol.Agent) {
	seen := make(map[string]struct{}, len(agents))
	var needAssign []int
	for i := range agents {
		isOrch := agents[i].Role == protocol.AgentRoleOrchestrator
		if norm, ok := NormalizeCodeForRole(agents[i].Code, isOrch); ok {
			upper := strings.ToUpper(norm)
			if _, dup := seen[upper]; !dup {
				seen[upper] = struct{}{}
				agents[i].Code = norm
				continue
			}
		}
		needAssign = append(needAssign, i)
	}
	for _, idx := range needAssign {
		isOrch := agents[idx].Role == protocol.AgentRoleOrchestrator
		prefix := "W"
		if isOrch {
			prefix = "O"
		}
		for n := 1; ; n++ {
			cand := fmt.Sprintf("%s-%02d", prefix, n)
			upper := strings.ToUpper(cand)
			if _, dup := seen[upper]; !dup {
				seen[upper] = struct{}{}
				agents[idx].Code = cand
				break
			}
		}
	}
}

func resolveAgentCode(raw string, role protocol.AgentRole, beside []protocol.Agent, selfID string) (string, *protocol.ApiError) {
	isOrch := role == protocol.AgentRoleOrchestrator
	trimmed := strings.TrimSpace(raw)
	existingCodes := make([]string, 0, len(beside))
	for _, a := range beside {
		if selfID == "" || a.Id != selfID {
			existingCodes = append(existingCodes, a.Code)
		}
	}
	if trimmed == "" {
		if selfID != "" {
			for _, a := range beside {
				if a.Id == selfID {
					if norm, ok := NormalizeCodeForRole(a.Code, isOrch); ok {
						conflict := false
						for _, other := range beside {
							if other.Id != selfID && strings.EqualFold(other.Code, norm) {
								conflict = true
								break
							}
						}
						if !conflict {
							return norm, nil
						}
					}
				}
			}
		}
		return NextFreeCode(isOrch, existingCodes), nil
	}
	norm, ok := NormalizeCodeForRole(trimmed, isOrch)
	if !ok {
		return "", agentRefused(fmt.Sprintf("invalid teammate code %q", trimmed))
	}
	for _, other := range beside {
		if other.Id != selfID && strings.EqualFold(other.Code, norm) {
			return "", agentRefused(fmt.Sprintf("duplicate teammate code %q (used by %s)", norm, other.Name))
		}
	}
	return norm, nil
}

func agentRefused(msg string) *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeAgentRefused, msg)
}

func agentNotFound(id string) *protocol.ApiError {
	return protocol.NewApiError(protocol.BizCodeAgentNotFound, fmt.Sprintf("agent %q not found", id))
}

// ProfileStore manages <home>/config.json, user skills under <home>/skills/,
// and user-added templates under <home>/agent-templates/ with atomic copy-on-write persistence.
type ProfileStore struct {
	home    string
	file    string
	locale  string
	stored  atomic.Pointer[storedConfig]
	writeMu sync.Mutex
	keepsMu sync.RWMutex
	keeps   []KeepHook
}

// OpenProfileStore loads (or initializes) <home>/config.json.
// If config.json is unreadable/corrupted, it atomically renames it to
// config.json.unreadable-<ms> before re-initializing; if backup fails, startup fails.
func OpenProfileStore(home string, starters []string, locale string) (*ProfileStore, error) {
	if locale == "" {
		locale = "zh"
	}
	file := filepath.Join(home, "config.json")
	var loaded *rawConfigFile

	rawBytes, err := os.ReadFile(file)
	if err == nil {
		var parsed rawConfigFile
		if jErr := json.Unmarshal(rawBytes, &parsed); jErr == nil {
			loaded = &parsed
		} else {
			backup := fmt.Sprintf("%s.unreadable-%d", file, time.Now().UnixMilli())
			if rErr := os.Rename(file, backup); rErr != nil {
				return nil, fmt.Errorf("backup corrupted config.json failed: %w", rErr)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	builtIn := BuiltInTemplates(locale)
	var s storedConfig
	var migratedSkills []protocol.Skill

	if loaded != nil {
		s.Agents = loaded.Agents
		s.Settings = loaded.Settings
		if s.Settings == nil {
			s.Settings = make(map[string]protocol.RuntimeSettings)
		}
		migratedSkills = loaded.Skills
	} else {
		s.Settings = make(map[string]protocol.RuntimeSettings)
		for _, starterID := range starters {
			for i := range builtIn {
				if builtIn[i].Id == starterID {
					s.Agents = append(s.Agents, instantiateTemplate(&builtIn[i], s.Agents, ""))
					break
				}
			}
		}
	}

	builtInSkillIDs := make(map[string]struct{})
	for _, sk := range BuiltInSkills(locale) {
		builtInSkillIDs[sk.Id] = struct{}{}
	}
	for _, sk := range migratedSkills {
		if !ValidSkillID(sk.Id) {
			continue
		}
		if _, isBuiltIn := builtInSkillIDs[sk.Id]; isBuiltIn {
			continue
		}
		path := filepath.Join(home, "skills", sk.Id, "SKILL.md")
		if _, statErr := os.Stat(path); statErr == nil {
			continue
		}
		if err := writeUserSkillFile(home, &sk); err != nil {
			return nil, err
		}
	}

	// Ensure default orchestrator always exists and retains Orchestrator role.
	hasOrch := false
	for i := range s.Agents {
		if s.Agents[i].Id == DefaultOrchestratorID {
			s.Agents[i].Role = protocol.AgentRoleOrchestrator
			hasOrch = true
		}
	}
	if !hasOrch {
		for i := range builtIn {
			if builtIn[i].Id == DefaultOrchestratorID {
				orch := instantiateTemplate(&builtIn[i], s.Agents, DefaultOrchestratorID)
				s.Agents = append([]protocol.Agent{orch}, s.Agents...)
				break
			}
		}
	}

	// Ensure every built-in coding runtime has a default profile.
	for _, rtID := range RuntimeIDs() {
		expectedID := DefaultRuntimeProfileID(rtID)
		found := false
		for i := range s.Agents {
			if s.Agents[i].Id == expectedID || (s.Agents[i].DefaultRuntime != nil && *s.Agents[i].DefaultRuntime == rtID) {
				s.Agents[i].Runtime = rtID
				rtCopy := rtID
				s.Agents[i].DefaultRuntime = &rtCopy
				found = true
				break
			}
		}
		if !found {
			s.Agents = append(s.Agents, defaultRuntimeProfile(rtID, s.Agents))
		}
	}

	for i := range s.Agents {
		s.Agents[i] = withCast(s.Agents[i])
	}
	ensureAgentCodes(s.Agents)
	s.UserSkills = readUserSkills(home, builtInSkillIDs)

	store := &ProfileStore{
		home:   home,
		file:   file,
		locale: locale,
	}
	if err := store.writeConfig(&s); err != nil {
		return nil, err
	}
	store.stored.Store(&s)
	return store, nil
}

func (p *ProfileStore) writeConfig(s *storedConfig) error {
	return kitcore.WriteJSONAtomic(p.file, s, false)
}

func (p *ProfileStore) change(fn func(next *storedConfig) *protocol.ApiError) *protocol.ApiError {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()

	next := p.stored.Load().clone()
	if apiErr := fn(&next); apiErr != nil {
		return apiErr
	}
	if err := p.writeConfig(&next); err != nil {
		return agentRefused(fmt.Sprintf("failed to save %s: %v", p.file, err))
	}
	p.stored.Store(&next)
	return nil
}

func (p *ProfileStore) WhenKept(hook KeepHook) {
	p.keepsMu.Lock()
	p.keeps = append(p.keeps, hook)
	p.keepsMu.Unlock()
}

func (p *ProfileStore) runKeepHooks(agent protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	p.keepsMu.RLock()
	hooks := append([]KeepHook(nil), p.keeps...)
	p.keepsMu.RUnlock()
	for _, h := range hooks {
		if apiErr := h(&agent); apiErr != nil {
			return protocol.Agent{}, apiErr
		}
	}
	return agent, nil
}

func (p *ProfileStore) All() []protocol.Agent {
	return p.stored.Load().clone().Agents
}

func (p *ProfileStore) Agents() []protocol.Agent {
	all := p.All()
	out := make([]protocol.Agent, 0, len(all))
	for _, a := range all {
		if a.Role == protocol.AgentRoleWorker {
			out = append(out, a)
		}
	}
	return out
}

func (p *ProfileStore) ManagedWorkers() []protocol.Agent {
	all := p.All()
	out := make([]protocol.Agent, 0, len(all))
	for _, a := range all {
		if a.Role == protocol.AgentRoleWorker && a.Mode == protocol.AgentExecutionModeManaged {
			out = append(out, a)
		}
	}
	return out
}

func (p *ProfileStore) Orchestrators() []protocol.Agent {
	all := p.All()
	out := make([]protocol.Agent, 0, 1)
	for _, a := range all {
		if a.Role == protocol.AgentRoleOrchestrator {
			out = append(out, a)
		}
	}
	return out
}

func (p *ProfileStore) IsOrchestrator(id string) bool {
	for _, a := range p.stored.Load().Agents {
		if a.Id == id && a.Role == protocol.AgentRoleOrchestrator {
			return true
		}
	}
	return false
}

func (p *ProfileStore) Agent(id string) *protocol.Agent {
	for _, a := range p.All() {
		if a.Id == id {
			cp := a
			return &cp
		}
	}
	return nil
}

// Named looks up a worker by id, teammate code (W-XX), or name.
func (p *ProfileStore) Named(key string) *protocol.Agent {
	k := strings.TrimSpace(key)
	if k == "" {
		return nil
	}
	workers := p.Agents()
	for i := range workers {
		if workers[i].Id == k {
			return &workers[i]
		}
	}
	for i := range workers {
		if strings.EqualFold(workers[i].Code, k) {
			return &workers[i]
		}
	}
	for i := range workers {
		if workers[i].Name == k {
			return &workers[i]
		}
	}
	return nil
}

func (p *ProfileStore) DefaultProfileForRuntime(runtimeID string) *protocol.Agent {
	bare := strings.TrimSpace(strings.TrimPrefix(runtimeID, "acp:"))
	if bare == "" {
		return nil
	}
	expectedID := DefaultRuntimeProfileID(bare)
	for _, a := range p.All() {
		if a.Id == expectedID || (a.DefaultRuntime != nil && *a.DefaultRuntime == bare) {
			cp := a
			return &cp
		}
	}
	return nil
}

func (p *ProfileStore) Settings(runtimeID string) protocol.RuntimeSettings {
	s := p.stored.Load()
	if cfg, ok := s.Settings[runtimeID]; ok {
		cp := cfg
		cp.Env = make(map[string]string, len(cfg.Env))
		maps.Copy(cp.Env, cfg.Env)
		return cp
	}
	return DefaultSettings()
}

func (p *ProfileStore) SaveSettings(runtimeID string, settings protocol.RuntimeSettings) (protocol.RuntimeSettings, *protocol.ApiError) {
	if settings.Env == nil {
		settings.Env = make(map[string]string)
	}
	apiErr := p.change(func(next *storedConfig) *protocol.ApiError {
		next.Settings[runtimeID] = settings
		return nil
	})
	if apiErr != nil {
		return protocol.RuntimeSettings{}, apiErr
	}
	return settings, nil
}

func roleProblem(a *protocol.Agent) string {
	if a.Id == DefaultOrchestratorID && a.Role != protocol.AgentRoleOrchestrator {
		return "default orchestrator must keep orchestrator role"
	}
	if a.Role == protocol.AgentRoleOrchestrator && a.Runtime != OrchestratorRuntimeID {
		return fmt.Sprintf("orchestrator must use runtime %s", OrchestratorRuntimeID)
	}
	return ""
}

func upsertAgent(list []protocol.Agent, item protocol.Agent) []protocol.Agent {
	for i := range list {
		if list[i].Id == item.Id {
			list[i] = item
			return list
		}
	}
	return append(list, item)
}

func (p *ProfileStore) Save(a protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	if why := roleProblem(&a); why != "" {
		return protocol.Agent{}, agentRefused(why)
	}
	var saved protocol.Agent
	apiErr := p.change(func(next *storedConfig) *protocol.ApiError {
		var existing *protocol.Agent
		for i := range next.Agents {
			if next.Agents[i].Id == a.Id {
				existing = &next.Agents[i]
				break
			}
		}
		var defaultRT *string
		if existing != nil && existing.DefaultRuntime != nil {
			if a.Runtime != *existing.DefaultRuntime {
				return agentRefused(fmt.Sprintf("default runtime profile is pinned to %s", *existing.DefaultRuntime))
			}
			rt := *existing.DefaultRuntime
			defaultRT = &rt
		}
		rawCode := a.Code
		if existing != nil && existing.Role != a.Role && strings.TrimSpace(a.Code) == existing.Code {
			rawCode = ""
		}
		code, err := resolveAgentCode(rawCode, a.Role, next.Agents, a.Id)
		if err != nil {
			return err
		}
		a.Code = code
		a.DefaultRuntime = defaultRT
		saved = withCast(a)
		next.Agents = upsertAgent(next.Agents, saved)
		return nil
	})
	if apiErr != nil {
		return protocol.Agent{}, apiErr
	}
	return p.runKeepHooks(saved)
}

func (p *ProfileStore) Create(draft protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	if draft.Id != "" {
		return protocol.Agent{}, agentRefused("new agent must not specify an id")
	}
	if why := roleProblem(&draft); why != "" {
		return protocol.Agent{}, agentRefused(why)
	}
	var created protocol.Agent
	apiErr := p.change(func(next *storedConfig) *protocol.ApiError {
		var id string
		for n := 1; ; n++ {
			cand := fmt.Sprintf("agent-%d", n)
			taken := false
			for _, a := range next.Agents {
				if a.Id == cand {
					taken = true
					break
				}
			}
			if !taken {
				id = cand
				break
			}
		}
		code, err := resolveAgentCode(draft.Code, draft.Role, next.Agents, "")
		if err != nil {
			return err
		}
		draft.Id = id
		draft.Code = code
		draft.DefaultRuntime = nil
		created = withCast(draft)
		next.Agents = append(next.Agents, created)
		return nil
	})
	if apiErr != nil {
		return protocol.Agent{}, apiErr
	}
	return p.runKeepHooks(created)
}

// RegisterExternal idempotently registers or updates an External worker teammate.
func (p *ProfileStore) RegisterExternal(input protocol.AgentRegisterInput) (protocol.Agent, *protocol.ApiError) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return protocol.Agent{}, agentRefused("external agent name is required")
	}
	var explicitAvatar *string
	if input.Avatar != nil && strings.TrimSpace(*input.Avatar) != "" {
		av := strings.TrimSpace(*input.Avatar)
		if !IsValidRoleAvatar(av) {
			return protocol.Agent{}, agentRefused(fmt.Sprintf("invalid avatar %q", av))
		}
		explicitAvatar = &av
	}
	var explicitRuntime string
	if input.Runtime != nil {
		explicitRuntime = strings.TrimSpace(*input.Runtime)
	}
	id := ""
	if input.Id != nil && strings.TrimSpace(*input.Id) != "" {
		id = strings.TrimSpace(*input.Id)
	} else {
		rtForID := explicitRuntime
		if rtForID == "" {
			rtForID = "external"
		}
		id = DeriveExternalID(rtForID, name)
	}

	var saved protocol.Agent
	apiErr := p.change(func(next *storedConfig) *protocol.ApiError {
		usedAvatars := make([]string, 0, len(next.Agents))
		for _, a := range next.Agents {
			if a.Look.Avatar != nil && *a.Look.Avatar != "" {
				usedAvatars = append(usedAvatars, *a.Look.Avatar)
			}
		}
		for i := range next.Agents {
			if next.Agents[i].Id == id {
				existing := next.Agents[i]
				if existing.Role != protocol.AgentRoleWorker || existing.Mode != protocol.AgentExecutionModeExternal {
					return agentRefused(fmt.Sprintf("cannot overwrite managed agent %q", id))
				}
				rawCode := ""
				if input.Code != nil {
					rawCode = *input.Code
				}
				code, err := resolveAgentCode(rawCode, protocol.AgentRoleWorker, next.Agents, id)
				if err != nil {
					return err
				}
				look := existing.Look
				if explicitAvatar != nil {
					look.Avatar = explicitAvatar
				} else if look.Avatar == nil || *look.Avatar == "" {
					av := AssignWorkerAvatar(id, name, usedAvatars)
					look.Avatar = &av
				}
				existing.Code = code
				existing.Name = name
				existing.Enabled = true
				if explicitRuntime != "" {
					existing.Runtime = explicitRuntime
				}
				if input.Duty != nil {
					existing.Duty = strings.TrimSpace(*input.Duty)
				}
				if input.Tags != nil {
					existing.Tags = append([]string(nil), (*input.Tags)...)
				}
				existing.Look = look
				saved = withCast(existing)
				next.Agents[i] = saved
				return nil
			}
		}

		rawCode := ""
		if input.Code != nil {
			rawCode = *input.Code
		}
		code, err := resolveAgentCode(rawCode, protocol.AgentRoleWorker, next.Agents, "")
		if err != nil {
			return err
		}
		av := ""
		if explicitAvatar != nil {
			av = *explicitAvatar
		} else {
			av = AssignWorkerAvatar(id, name, usedAvatars)
		}
		rt := explicitRuntime
		if rt == "" {
			rt = "external"
		}
		duty := ""
		if input.Duty != nil {
			duty = strings.TrimSpace(*input.Duty)
		}
		var tags []string
		if input.Tags != nil {
			tags = append([]string(nil), (*input.Tags)...)
		}
		created := withCast(protocol.Agent{
			Id:              id,
			Code:            code,
			Name:            name,
			Role:            protocol.AgentRoleWorker,
			Mode:            protocol.AgentExecutionModeExternal,
			Duty:            duty,
			Enabled:         true,
			Runtime:         rt,
			PersonaMode:     protocol.PersonaModeAppend,
			Skills:          []string{},
			Toolsets:        []protocol.Toolset{},
			McpServers:      []protocol.MCPServer{},
			DisallowedTools: []string{},
			Env:             make(map[string]string),
			Tags:            tags,
			Look: protocol.Look{
				Build:  protocol.BuildBiped,
				Head:   protocol.HeadRounded,
				Avatar: &av,
			},
		})
		next.Agents = append(next.Agents, created)
		saved = created
		return nil
	})
	if apiErr != nil {
		return protocol.Agent{}, apiErr
	}
	return p.runKeepHooks(saved)
}

func (p *ProfileStore) deletableAgent(id string) (*protocol.Agent, *protocol.ApiError) {
	if id == DefaultOrchestratorID {
		return nil, agentRefused("default orchestrator cannot be deleted")
	}
	a := p.Agent(id)
	if a == nil {
		return nil, agentNotFound(id)
	}
	if a.DefaultRuntime != nil {
		return nil, agentRefused(fmt.Sprintf("default runtime profile for %s cannot be deleted", *a.DefaultRuntime))
	}
	return a, nil
}

func (p *ProfileStore) Remove(id string) *protocol.ApiError {
	if _, err := p.deletableAgent(id); err != nil {
		return err
	}
	return p.change(func(next *storedConfig) *protocol.ApiError {
		kept := next.Agents[:0]
		for _, a := range next.Agents {
			if a.Id != id {
				kept = append(kept, a)
			}
		}
		next.Agents = kept
		return nil
	})
}
