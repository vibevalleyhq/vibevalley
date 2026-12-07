package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

var templateFiles = [...]string{"agent.json", "agent.en.json", "persona.md", "persona.en.md"}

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
			for k, v := range a.Env {
				cp.Env[k] = v
			}
		}
		agents[i] = cp
	}
	settings := make(map[string]protocol.RuntimeSettings, len(s.Settings))
	for k, v := range s.Settings {
		cp := v
		if v.Env != nil {
			cp.Env = make(map[string]string, len(v.Env))
			for ek, ev := range v.Env {
				cp.Env[ek] = ev
			}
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

type templateJSONFile struct {
	ID          string                     `json:"id"`
	Version     int64                      `json:"version"`
	Role        protocol.AgentRole         `json:"role"`
	Name        string                     `json:"name"`
	Duty        *string                    `json:"duty,omitempty"`
	Category    *protocol.TemplateCategory `json:"category,omitempty"`
	Style       *string                    `json:"style,omitempty"`
	Tags        []string                   `json:"tags,omitempty"`
	Runtime     *string                    `json:"runtime,omitempty"`
	Model       *string                    `json:"model,omitempty"`
	Effort      *string                    `json:"effort,omitempty"`
	PersonaMode *protocol.PersonaMode      `json:"personaMode,omitempty"`
	Look        *templateLookFile          `json:"look,omitempty"`
	Skills      []string                   `json:"skills,omitempty"`
}

type templateLookFile struct {
	Species      *protocol.Species          `json:"species,omitempty"`
	Outfit       *protocol.Outfit           `json:"outfit,omitempty"`
	Orchestrator *protocol.OrchestratorLook `json:"orchestrator,omitempty"`
	Build        *protocol.Build            `json:"build,omitempty"`
	Head         *protocol.Head             `json:"head,omitempty"`
	Body         *string                    `json:"body,omitempty"`
	Trim         *string                    `json:"trim,omitempty"`
	Hat          *string                    `json:"hat,omitempty"`
	Eye          *string                    `json:"eye,omitempty"`
	Avatar       *string                    `json:"avatar,omitempty"`
}

type templateWordsFile struct {
	Name  *string  `json:"name,omitempty"`
	Duty  *string  `json:"duty,omitempty"`
	Style *string  `json:"style,omitempty"`
	Tags  []string `json:"tags,omitempty"`
}

func withCast(a protocol.Agent) protocol.Agent {
	if a.Look.Species == nil {
		sp := protocol.AllSpecies[int(CastHash(a.Id))%len(protocol.AllSpecies)]
		a.Look.Species = &sp
	}
	if a.Look.Outfit == nil {
		o := protocol.OutfitFarmer
		a.Look.Outfit = &o
	}
	if a.Role == protocol.AgentRoleOrchestrator {
		if a.Look.Orchestrator == nil {
			ol := protocol.OrchestratorLookFarmer
			a.Look.Orchestrator = &ol
		}
	} else {
		a.Look.Orchestrator = nil
	}
	if a.Look.Build == "" {
		a.Look.Build = protocol.BuildBiped
	}
	if a.Look.Head == "" {
		a.Look.Head = protocol.HeadRounded
	}
	if a.Mode == "" {
		a.Mode = protocol.AgentExecutionModeManaged
	}
	if len(a.Toolsets) == 0 && a.Mode == protocol.AgentExecutionModeManaged {
		a.Toolsets = protocol.ToolsetDefaultsFor(a.Role)
	}
	if a.Env == nil {
		a.Env = make(map[string]string)
	}
	return a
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

func parseTemplateFrom(readText func(rel string) (string, bool), dir string, source protocol.AgentTemplateSource, locale string) (protocol.AgentTemplate, error) {
	rawJSON, ok := readText(dir + "/agent.json")
	if !ok {
		return protocol.AgentTemplate{}, fmt.Errorf("missing %s/agent.json", dir)
	}
	var item templateJSONFile
	if err := json.Unmarshal([]byte(rawJSON), &item); err != nil {
		return protocol.AgentTemplate{}, fmt.Errorf("unreadable %s/agent.json: %w", dir, err)
	}
	if !GoodTemplateID(item.ID) {
		return protocol.AgentTemplate{}, fmt.Errorf("invalid template id %q", item.ID)
	}
	if item.Version < 1 {
		return protocol.AgentTemplate{}, fmt.Errorf("invalid template version %d", item.Version)
	}
	if item.Role == protocol.AgentRoleOrchestrator && item.Runtime != nil && *item.Runtime != "" && *item.Runtime != OrchestratorRuntimeID {
		return protocol.AgentTemplate{}, fmt.Errorf("orchestrator runtime must be %s", OrchestratorRuntimeID)
	}
	if item.Role == protocol.AgentRoleWorker && (item.Runtime == nil || *item.Runtime == "") {
		return protocol.AgentTemplate{}, fmt.Errorf("worker template %q missing runtime", item.ID)
	}

	en := strings.EqualFold(locale, "en")
	var words templateWordsFile
	if en {
		if wRaw, ok := readText(dir + "/agent.en.json"); ok {
			_ = json.Unmarshal([]byte(wRaw), &words)
		}
	}
	var persona string
	if en {
		if p, ok := readText(dir + "/persona.en.md"); ok {
			persona = strings.TrimSpace(p)
		}
	}
	if persona == "" {
		if p, ok := readText(dir + "/persona.md"); ok {
			persona = strings.TrimSpace(p)
		}
	}

	name := item.Name
	if words.Name != nil && *words.Name != "" {
		name = *words.Name
	}
	duty := ""
	if words.Duty != nil {
		duty = *words.Duty
	} else if item.Duty != nil {
		duty = *item.Duty
	}
	tags := item.Tags
	if len(words.Tags) > 0 {
		tags = words.Tags
	}
	var style *string
	if words.Style != nil && strings.TrimSpace(*words.Style) != "" {
		s := strings.TrimSpace(*words.Style)
		style = &s
	} else if item.Style != nil && strings.TrimSpace(*item.Style) != "" {
		s := strings.TrimSpace(*item.Style)
		style = &s
	}

	rt := OrchestratorRuntimeID
	if item.Role != protocol.AgentRoleOrchestrator && item.Runtime != nil && *item.Runtime != "" {
		rt = *item.Runtime
	}
	model := ""
	if item.Model != nil {
		model = *item.Model
	}
	effort := ""
	if item.Effort != nil {
		effort = *item.Effort
	}
	pm := protocol.PersonaModeAppend
	if item.PersonaMode != nil {
		pm = *item.PersonaMode
	}
	look := protocol.Look{
		Build: protocol.BuildBiped,
		Head:  protocol.HeadRounded,
	}
	if item.Look != nil {
		look.Species = item.Look.Species
		look.Outfit = item.Look.Outfit
		look.Orchestrator = item.Look.Orchestrator
		if item.Look.Build != nil {
			look.Build = *item.Look.Build
		}
		if item.Look.Head != nil {
			look.Head = *item.Look.Head
		}
		if item.Look.Body != nil {
			look.Body = *item.Look.Body
		}
		if item.Look.Trim != nil {
			look.Trim = *item.Look.Trim
		}
		if item.Look.Hat != nil {
			look.Hat = *item.Look.Hat
		}
		if item.Look.Eye != nil {
			look.Eye = *item.Look.Eye
		}
		if item.Look.Avatar != nil && *item.Look.Avatar != "" {
			av := *item.Look.Avatar
			look.Avatar = &av
		}
	}

	return protocol.AgentTemplate{
		Id:          item.ID,
		Version:     item.Version,
		Role:        item.Role,
		Name:        name,
		Duty:        duty,
		Tags:        tags,
		Runtime:     rt,
		Model:       model,
		Effort:      effort,
		PersonaMode: pm,
		Look:        look,
		Persona:     persona,
		Source:      source,
		Category:    item.Category,
		Style:       style,
		Skills:      item.Skills,
		Installed:   []string{},
	}, nil
}

// BuiltInTemplates returns all 14 embedded agent templates in canonical order.
func BuiltInTemplates(locale string) []protocol.AgentTemplate {
	ids := BuiltInTemplateIDs()
	readEmbedded := func(rel string) (string, bool) {
		b, err := ReadEmbeddedAsset(rel)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
	out := make([]protocol.AgentTemplate, 0, len(ids))
	for _, id := range ids {
		tpl, err := parseTemplateFrom(readEmbedded, "templates/"+id, protocol.AgentTemplateSourceBuiltIn, locale)
		if err == nil {
			out = append(out, tpl)
		}
	}
	return out
}

// BuiltInSkills returns all embedded read-only skills.
func BuiltInSkills(locale string) []protocol.Skill {
	entries := ReadBuiltInSkillEntries(locale)
	out := make([]protocol.Skill, 0, len(entries))
	for _, e := range entries {
		t := true
		out = append(out, protocol.Skill{
			Id:          e.ID,
			Name:        e.Name,
			Description: e.Description,
			Body:        e.Body,
			BuiltIn:     &t,
		})
	}
	return out
}

func profileFromTemplate(tpl *protocol.AgentTemplate, id, code, name string) protocol.Agent {
	return protocol.Agent{
		Id:              id,
		Code:            code,
		Name:            name,
		Role:            tpl.Role,
		Mode:            protocol.AgentExecutionModeManaged,
		Duty:            tpl.Duty,
		Enabled:         true,
		Runtime:         tpl.Runtime,
		Model:           tpl.Model,
		Effort:          tpl.Effort,
		Persona:         tpl.Persona,
		PersonaMode:     tpl.PersonaMode,
		Skills:          append([]string(nil), tpl.Skills...),
		Toolsets:        protocol.ToolsetDefaultsFor(tpl.Role),
		McpServers:      []protocol.MCPServer{},
		DisallowedTools: []string{},
		Env:             make(map[string]string),
		Tags:            append([]string(nil), tpl.Tags...),
		Look:            tpl.Look,
		From: &protocol.AgentFrom{
			Template: tpl.Id,
			Version:  tpl.Version,
		},
	}
}

func defaultRuntimeProfile(runtimeID string, beside []protocol.Agent) protocol.Agent {
	preset := PresetOf(runtimeID, "zh")
	id := DefaultRuntimeProfileID(runtimeID)
	existingCodes := make([]string, len(beside))
	for i, a := range beside {
		existingCodes[i] = a.Code
	}
	code := NextFreeCode(false, existingCodes)
	rtCopy := runtimeID
	return protocol.Agent{
		Id:              id,
		Code:            code,
		Name:            preset.Label,
		Role:            protocol.AgentRoleWorker,
		Mode:            protocol.AgentExecutionModeManaged,
		Duty:            preset.Blurb,
		Enabled:         true,
		Runtime:         runtimeID,
		PersonaMode:     protocol.PersonaModeAppend,
		Skills:          []string{},
		Toolsets:        protocol.ToolsetDefaultsFor(protocol.AgentRoleWorker),
		McpServers:      []protocol.MCPServer{},
		DisallowedTools: []string{},
		Env:             make(map[string]string),
		Tags:            []string{},
		Look: protocol.Look{
			Build: protocol.BuildBiped,
			Head:  protocol.HeadRounded,
		},
		DefaultRuntime: &rtCopy,
	}
}

func freeName(want string, taken []string, join string) string {
	set := make(map[string]struct{}, len(taken))
	for _, t := range taken {
		set[t] = struct{}{}
	}
	if _, ok := set[want]; !ok {
		return want
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s%s%d", want, join, n)
		if _, ok := set[cand]; !ok {
			return cand
		}
	}
}

func instantiateTemplate(tpl *protocol.AgentTemplate, beside []protocol.Agent, forcedID string) protocol.Agent {
	ids := make([]string, len(beside))
	names := make([]string, len(beside))
	codes := make([]string, len(beside))
	for i, a := range beside {
		ids[i] = a.Id
		names[i] = a.Name
		codes[i] = a.Code
	}
	id := forcedID
	if id == "" {
		id = freeName(tpl.Id, ids, "-")
	}
	code := NextFreeCode(tpl.Role == protocol.AgentRoleOrchestrator, codes)
	return profileFromTemplate(tpl, id, code, freeName(tpl.Name, names, " "))
}

func updatedFromTemplate(tpl *protocol.AgentTemplate, cur protocol.Agent) protocol.Agent {
	skills := append([]string(nil), cur.Skills...)
	seen := make(map[string]struct{}, len(skills))
	for _, s := range skills {
		seen[s] = struct{}{}
	}
	for _, s := range tpl.Skills {
		if _, ok := seen[s]; !ok {
			skills = append(skills, s)
			seen[s] = struct{}{}
		}
	}
	look := cur.Look
	if look.Avatar == nil || *look.Avatar == "" {
		look.Avatar = tpl.Look.Avatar
	}
	cur.Duty = tpl.Duty
	cur.Tags = append([]string(nil), tpl.Tags...)
	cur.Persona = tpl.Persona
	cur.PersonaMode = tpl.PersonaMode
	cur.Look = look
	cur.Skills = skills
	cur.From = &protocol.AgentFrom{Template: tpl.Id, Version: tpl.Version}
	return cur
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

func (p *ProfileStore) Skills() []protocol.Skill {
	out := BuiltInSkills(p.locale)
	out = append(out, p.stored.Load().clone().UserSkills...)
	return out
}

func (p *ProfileStore) Settings(runtimeID string) protocol.RuntimeSettings {
	s := p.stored.Load()
	if cfg, ok := s.Settings[runtimeID]; ok {
		cp := cfg
		cp.Env = make(map[string]string, len(cfg.Env))
		for k, v := range cfg.Env {
			cp.Env[k] = v
		}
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

func (p *ProfileStore) notBuiltInSkill(id string) *protocol.ApiError {
	for _, sk := range BuiltInSkills(p.locale) {
		if sk.Id == id {
			return agentRefused(fmt.Sprintf("built-in skill %q is read-only", sk.Name))
		}
	}
	return nil
}

func (p *ProfileStore) SaveSkill(skill protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	if err := p.notBuiltInSkill(skill.Id); err != nil {
		return protocol.Skill{}, err
	}
	if !ValidSkillID(skill.Id) {
		return protocol.Skill{}, agentRefused(fmt.Sprintf("invalid skill id %q", skill.Id))
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()

	kept := skill
	kept.BuiltIn = nil
	if err := writeUserSkillFile(p.home, &kept); err != nil {
		return protocol.Skill{}, agentRefused(fmt.Sprintf("failed to save skill %q: %v", kept.Id, err))
	}
	next := p.stored.Load().clone()
	replaced := false
	for i := range next.UserSkills {
		if next.UserSkills[i].Id == kept.Id {
			next.UserSkills[i] = kept
			replaced = true
			break
		}
	}
	if !replaced {
		next.UserSkills = append(next.UserSkills, kept)
	}
	p.stored.Store(&next)
	return kept, nil
}

func (p *ProfileStore) CreateSkill(draft protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	if draft.Id != "" {
		return protocol.Skill{}, agentRefused("new skill must not specify an id")
	}
	stem := SlugASCII(draft.Name)
	if stem == "" {
		stem = "skill"
	}
	builtInSet := make(map[string]struct{})
	for _, sk := range BuiltInSkills(p.locale) {
		builtInSet[sk.Id] = struct{}{}
	}

	p.writeMu.Lock()
	defer p.writeMu.Unlock()

	existingSet := make(map[string]struct{})
	for _, sk := range readUserSkills(p.home, builtInSet) {
		existingSet[sk.Id] = struct{}{}
	}
	id := stem
	for n := 2; ; n++ {
		_, isBI := builtInSet[id]
		_, isEx := existingSet[id]
		_, statErr := os.Stat(filepath.Join(p.home, "skills", id))
		if !isBI && !isEx && errors.Is(statErr, os.ErrNotExist) {
			break
		}
		id = fmt.Sprintf("%s-%d", stem, n)
	}
	created := draft
	created.Id = id
	created.BuiltIn = nil
	if err := writeUserSkillFile(p.home, &created); err != nil {
		return protocol.Skill{}, agentRefused(fmt.Sprintf("failed to save skill %q: %v", id, err))
	}
	next := p.stored.Load().clone()
	next.UserSkills = append(next.UserSkills, created)
	p.stored.Store(&next)
	return created, nil
}

// RemoveSkill deletes a user skill and atomically strips references from every agent profile.
func (p *ProfileStore) RemoveSkill(id string) *protocol.ApiError {
	if err := p.notBuiltInSkill(id); err != nil {
		return err
	}
	found := false
	for _, sk := range p.stored.Load().UserSkills {
		if sk.Id == id {
			found = true
			break
		}
	}
	if !found {
		return protocol.NewApiError(protocol.BizCodeNotFound, fmt.Sprintf("skill %q not found", id))
	}
	if apiErr := p.change(func(next *storedConfig) *protocol.ApiError {
		kept := next.UserSkills[:0]
		for _, sk := range next.UserSkills {
			if sk.Id != id {
				kept = append(kept, sk)
			}
		}
		next.UserSkills = kept
		for i := range next.Agents {
			filtered := next.Agents[i].Skills[:0]
			for _, ref := range next.Agents[i].Skills {
				if ref != id {
					filtered = append(filtered, ref)
				}
			}
			next.Agents[i].Skills = filtered
		}
		return nil
	}); apiErr != nil {
		return apiErr
	}
	dir := filepath.Join(p.home, "skills", id)
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return agentRefused(fmt.Sprintf("failed to delete skill directory %s: %v", dir, err))
	}
	return nil
}

// Templates returns built-in templates followed by user-added templates with installed agent IDs populated.
func (p *ProfileStore) Templates() []protocol.AgentTemplate {
	agents := p.All()
	all := BuiltInTemplates(p.locale)
	all = append(all, readAddedTemplates(p.home, p.locale)...)
	for i := range all {
		var inst []string
		for _, a := range agents {
			if a.From != nil && a.From.Template == all[i].Id {
				inst = append(inst, a.Id)
			}
		}
		all[i].Installed = inst
	}
	return all
}

func (p *ProfileStore) TemplateOf(id string) *protocol.AgentTemplate {
	for _, tpl := range p.Templates() {
		if tpl.Id == id {
			cp := tpl
			return &cp
		}
	}
	return nil
}

// InstallTemplate installs a profile from template id with optional runtime/personaMode override.
func (p *ProfileStore) InstallTemplate(id string, runtimeOverride string, personaOverride *protocol.PersonaMode) (protocol.Agent, *protocol.ApiError) {
	tpl := p.TemplateOf(id)
	if tpl == nil {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeNotFound, fmt.Sprintf("template %q not found", id))
	}
	if runtimeOverride != "" && tpl.Role != protocol.AgentRoleOrchestrator {
		tpl.Runtime = runtimeOverride
		if personaOverride != nil {
			tpl.PersonaMode = *personaOverride
		}
	}
	var made protocol.Agent
	apiErr := p.change(func(next *storedConfig) *protocol.ApiError {
		made = withCast(instantiateTemplate(tpl, next.Agents, ""))
		next.Agents = append(next.Agents, made)
		return nil
	})
	if apiErr != nil {
		return protocol.Agent{}, apiErr
	}
	return p.runKeepHooks(made)
}

// UpdateFromTemplate refreshes duty/tags/persona/personaMode while keeping user's name/look/runtime/model.
func (p *ProfileStore) UpdateFromTemplate(agentID string) (protocol.Agent, *protocol.ApiError) {
	cur := p.Agent(agentID)
	if cur == nil {
		return protocol.Agent{}, agentNotFound(agentID)
	}
	if cur.From == nil {
		return protocol.Agent{}, agentRefused(fmt.Sprintf("agent %q was not installed from a template", cur.Name))
	}
	tpl := p.TemplateOf(cur.From.Template)
	if tpl == nil {
		return protocol.Agent{}, agentRefused(fmt.Sprintf("template %q no longer exists", cur.From.Template))
	}
	updated := withCast(updatedFromTemplate(tpl, *cur))
	apiErr := p.change(func(next *storedConfig) *protocol.ApiError {
		next.Agents = upsertAgent(next.Agents, updated)
		return nil
	})
	if apiErr != nil {
		return protocol.Agent{}, apiErr
	}
	return p.runKeepHooks(updated)
}

// AddTemplate copies a template directory into <home>/agent-templates/<id>.
func (p *ProfileStore) AddTemplate(dirPath string) (protocol.AgentTemplate, *protocol.ApiError) {
	tpl, err := readTemplateDir(dirPath, protocol.AgentTemplateSourceAdded, p.locale)
	if err != nil {
		return protocol.AgentTemplate{}, agentRefused(err.Error())
	}
	if p.TemplateOf(tpl.Id) != nil {
		return protocol.AgentTemplate{}, agentRefused(fmt.Sprintf("template id %q already exists", tpl.Id))
	}
	dest := filepath.Join(p.home, "agent-templates", tpl.Id)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return protocol.AgentTemplate{}, agentRefused(err.Error())
	}
	for _, f := range templateFiles {
		data, rErr := os.ReadFile(filepath.Join(dirPath, f))
		if errors.Is(rErr, os.ErrNotExist) {
			continue
		}
		if rErr != nil {
			return protocol.AgentTemplate{}, agentRefused(rErr.Error())
		}
		if wErr := kitcore.WriteAtomic(filepath.Join(dest, f), data); wErr != nil {
			return protocol.AgentTemplate{}, agentRefused(wErr.Error())
		}
	}
	tpl.Installed = []string{}
	return tpl, nil
}

// RemoveTemplate removes a user-added template (built-in templates cannot be deleted).
func (p *ProfileStore) RemoveTemplate(id string) *protocol.ApiError {
	tpl := p.TemplateOf(id)
	if tpl == nil {
		return protocol.NewApiError(protocol.BizCodeNotFound, fmt.Sprintf("template %q not found", id))
	}
	if tpl.Source == protocol.AgentTemplateSourceBuiltIn {
		return agentRefused(fmt.Sprintf("built-in template %q cannot be deleted", id))
	}
	dir := filepath.Join(p.home, "agent-templates", tpl.Id)
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return agentRefused(err.Error())
	}
	return nil
}

func writeUserSkillFile(home string, skill *protocol.Skill) error {
	path := filepath.Join(home, "skills", skill.Id, "SKILL.md")
	return kitcore.WriteAtomic(path, []byte(FormatSkillMarkdown(skill.Name, skill.Description, skill.Body)))
}

func readUserSkills(home string, builtInIDs map[string]struct{}) []protocol.Skill {
	root := filepath.Join(home, "skills")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	var out []protocol.Skill
	for _, id := range ids {
		if !ValidSkillID(id) {
			continue
		}
		if _, isBI := builtInIDs[id]; isBI {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(root, id, "SKILL.md"))
		if rErr != nil {
			continue
		}
		meta, body := ParseSkillFrontMatter(string(raw))
		name := meta["name"]
		if name == "" {
			name = id
		}
		out = append(out, protocol.Skill{
			Id:          id,
			Name:        name,
			Description: meta["description"],
			Body:        body,
		})
	}
	return out
}

func readTemplateDir(dir string, source protocol.AgentTemplateSource, locale string) (protocol.AgentTemplate, error) {
	texts := make(map[string]string, len(templateFiles))
	for _, f := range templateFiles {
		raw, err := os.ReadFile(filepath.Join(dir, f))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return protocol.AgentTemplate{}, err
		}
		texts[dir+"/"+f] = string(raw)
	}
	return parseTemplateFrom(func(rel string) (string, bool) {
		v, ok := texts[rel]
		return v, ok
	}, dir, source, locale)
}

func readAddedTemplates(home, locale string) []protocol.AgentTemplate {
	root := filepath.Join(home, "agent-templates")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(root, e.Name()))
		}
	}
	sort.Strings(dirs)
	var out []protocol.AgentTemplate
	for _, d := range dirs {
		if tpl, err := readTemplateDir(d, protocol.AgentTemplateSourceAdded, locale); err == nil {
			out = append(out, tpl)
		}
	}
	return out
}
