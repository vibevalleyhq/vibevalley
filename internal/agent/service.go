// Package agent implements the deep stateful agent domain engine: teammate profiles,
// memory extraction/recall, remote machine registry, OAR runtime bridge, skills, MCP, and sessions.
package agent

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

// FakeRuntimePort provides scripted deterministic replies for offline tests and FakeMode.
type FakeRuntimePort interface {
	NextReply() string
	NextReplyForPrompt(prompt string) string
}

type runtimePresetsAsset struct {
	DefaultSettings protocol.RuntimeSettings           `json:"defaultSettings"`
	FallbackPreset  protocol.RuntimePreset             `json:"fallbackPreset"`
	RuntimePresets  []protocol.RuntimePreset           `json:"runtimePresets"`
	RuntimeSupport  map[string]protocol.RuntimeSupport `json:"runtimeSupport"`
	RuntimeIDs      []string                           `json:"runtimeIds"`
}

type templateAgentJSON struct {
	ID          string                     `json:"id"`
	Version     int64                      `json:"version"`
	Role        protocol.AgentRole         `json:"role"`
	Category    *protocol.TemplateCategory `json:"category,omitempty"`
	Name        string                     `json:"name"`
	Duty        string                     `json:"duty"`
	Style       *string                    `json:"style,omitempty"`
	Tags        []string                   `json:"tags"`
	Runtime     string                     `json:"runtime"`
	Model       string                     `json:"model"`
	Effort      string                     `json:"effort"`
	PersonaMode protocol.PersonaMode       `json:"personaMode"`
	Look        protocol.Look              `json:"look"`
	Skills      []string                   `json:"skills"`
}

type persistedMcpHostState struct {
	Installed map[protocol.McpHostId]bool                      `json:"installed"`
	Servers   map[protocol.McpHostId][]protocol.McpServerEntry `json:"servers"`
}

// Deps declares the explicit, immutable dependencies of the Agent service.
type Deps struct {
	SessionRepo        *store.SessionRepo
	MemoryRepo         *store.MemoryRepo
	KVRepo             *store.KVRepo
	StorageRepo        *store.StorageRepo
	Storage            storage.Backend
	Clock              core.Clock
	Home               string
	Version            string
	Tasks              *core.TaskGroup
	BumpDomain         func(...protocol.DomainStampKind)
	MarkDirty          func(protocol.SliceMask)
	NotifySessionEvent func(sessionID string)
	FakeRuntime        FakeRuntimePort
	LiveRuntime        LiveRuntimePort
	RemoteMachines     func() []protocol.Machine
	MCPURL             func() string
	SyncSlices         func(context.Context, protocol.SliceMask)
}

// Service owns agent profiles, templates, skills, runtimes, host MCP config,
// SQL-backed memories, SQL-backed sessions/events, approvals, and evals.
type Service struct {
	mu                sync.Mutex
	sessionRepo       *store.SessionRepo
	memoryRepo        *store.MemoryRepo
	kvRepo            *store.KVRepo
	storageRepo       *store.StorageRepo
	storage           storage.Backend
	clock             core.Clock
	home              string
	version           string
	tasks             *core.TaskGroup
	bumpDomainFn      func(...protocol.DomainStampKind)
	markDirtyFn       func(protocol.SliceMask)
	notifySessionEvFn func(sessionID string)
	syncSlices        func(context.Context, protocol.SliceMask)
	fakeRuntime       FakeRuntimePort
	liveRuntime       LiveRuntimePort
	mcpURL            func() string
	startedAt         int64

	presets         runtimePresetsAsset
	runtimeSettings map[string]protocol.RuntimeSettings
	probeCache      map[string]protocol.RuntimeInfo
	probedAll       bool
	probingAll      bool
	mcpState        persistedMcpHostState
	addedTemplates  map[string]protocol.AgentTemplate
	remoteMachines  func() []protocol.Machine
	liveStreams     liveStreamRegistry
}

func (a *Service) triggerRuntimeProbe() {
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	startProbe := live != nil && fake == nil && !a.probedAll && !a.probingAll
	var settingsCopy map[string]protocol.RuntimeSettings
	if startProbe {
		a.probingAll = true
		settingsCopy = a.snapshotRuntimeSettingsLocked()
	}
	a.mu.Unlock()

	if !startProbe {
		return
	}
	if a.tasks == nil {
		a.mu.Lock()
		a.probingAll = false
		a.mu.Unlock()
		return
	}
	a.tasks.Go("runtime-probe-all", func(bgCtx context.Context) {
		probeCtx, cancel := context.WithTimeout(bgCtx, 35*time.Second)
		defer cancel()
		probed := live.ProbeAllRuntimes(probeCtx, settingsCopy)
		a.mu.Lock()
		maps.Copy(a.probeCache, probed)
		a.probedAll = true
		a.probingAll = false
		a.mu.Unlock()
		a.bumpDomain(protocol.StampRuntimes)
		a.notifySlices(bgCtx, protocol.SliceMaskSessions)
	})
}

// RefreshVivianStatus immediately updates Vivian's cached installation status after a
// provider or setting key change, then refreshes balance/models asynchronously.
func (a *Service) RefreshVivianStatus(hasKey bool) {
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	settings := a.presets.DefaultSettings
	if saved, ok := a.runtimeSettings["vivian"]; ok {
		settings = saved
	}
	info := a.runtimeInfoLocked("vivian")
	if hasKey {
		ver := a.version
		info.Installation = protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     protocol.ViaBundled,
			Command: "(built in)",
			Version: &ver,
		})
	} else {
		fix := protocol.MissingDeepseekKey
		info.Installation = protocol.NewInstallationUnsupported(protocol.InstallationUnsupported{
			Reason: "API key not configured",
			Fix:    &fix,
		})
		info.Models = nil
		info.Usage = nil
	}
	info.CheckedAt = a.nowMS()
	a.probeCache["vivian"] = info
	a.mu.Unlock()

	if bumper, ok := live.(interface{ BumpCredentialGen() uint64 }); ok {
		bumper.BumpCredentialGen()
	}

	if live == nil || fake != nil || a.tasks == nil {
		a.bumpDomain(protocol.StampRuntimes)
		a.notifySlices(context.Background(), protocol.SliceMaskSessions)
		return
	}
	a.bumpDomain(protocol.StampRuntimes)
	a.tasks.Go("runtime-refresh-vivian", func(bgCtx context.Context) {
		probeCtx, cancel := context.WithTimeout(bgCtx, 35*time.Second)
		defer cancel()
		if probed, ok := live.ProbeRuntime(probeCtx, "vivian", settings, true); ok {
			a.mu.Lock()
			a.probeCache["vivian"] = probed
			a.mu.Unlock()
		}
		a.bumpDomain(protocol.StampRuntimes)
		a.notifySlices(bgCtx, protocol.SliceMaskSessions)
	})
}

// Open initializes Agent Service, loads embedded presets/templates/skills, and reconciles SQL sessions.
func Open(ctx context.Context, deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = core.SystemClock{}
	}
	svc := &Service{
		sessionRepo:       deps.SessionRepo,
		memoryRepo:        deps.MemoryRepo,
		kvRepo:            deps.KVRepo,
		storageRepo:       deps.StorageRepo,
		storage:           deps.Storage,
		clock:             clk,
		home:              deps.Home,
		version:           deps.Version,
		tasks:             deps.Tasks,
		bumpDomainFn:      deps.BumpDomain,
		markDirtyFn:       deps.MarkDirty,
		notifySessionEvFn: deps.NotifySessionEvent,
		syncSlices:        deps.SyncSlices,
		fakeRuntime:       deps.FakeRuntime,
		liveRuntime:       deps.LiveRuntime,
		remoteMachines:    deps.RemoteMachines,
		mcpURL:            deps.MCPURL,
		startedAt:         clk.Now().UnixMilli(),
		runtimeSettings:   make(map[string]protocol.RuntimeSettings),
		probeCache:        make(map[string]protocol.RuntimeInfo),
		mcpState: persistedMcpHostState{
			Installed: make(map[protocol.McpHostId]bool),
			Servers:   make(map[protocol.McpHostId][]protocol.McpServerEntry),
		},
		addedTemplates: make(map[string]protocol.AgentTemplate),
	}
	svc.loadPresets()
	svc.loadRuntimeSettings()
	svc.loadMcpState()
	svc.loadAddedTemplates()
	svc.reconcileSessionsOnBoot(ctx)
	if svc.liveRuntime != nil {
		svc.bindCrewHooks()
		svc.triggerRuntimeProbe()
	}
	return svc
}

func (a *Service) nowMS() int64 {
	return a.clock.Now().UnixMilli()
}

func (a *Service) notifySlices(ctx context.Context, mask protocol.SliceMask) {
	if a.syncSlices != nil && !mask.IsEmpty() {
		a.syncSlices(ctx, mask)
	}
}

func (a *Service) bumpDomain(kinds ...protocol.DomainStampKind) {
	if a.bumpDomainFn != nil && len(kinds) > 0 {
		a.bumpDomainFn(kinds...)
	}
}

func (a *Service) markDirty(mask protocol.SliceMask) {
	if a.markDirtyFn != nil && !mask.IsEmpty() {
		a.markDirtyFn(mask)
	}
}

func (a *Service) loadPresets() {
	if p, err := assets.ReadServerJSON[runtimePresetsAsset]("agent/presets.json"); err == nil {
		a.presets = p
		return
	}
	a.presets = runtimePresetsAsset{
		DefaultSettings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		RuntimeSupport:  map[string]protocol.RuntimeSupport{},
		RuntimeIDs:      []string{"claude", "codex", "vivian"},
	}
}

func (a *Service) agentsDir() string    { return filepath.Join(a.home, "agents") }
func (a *Service) skillsDir() string    { return filepath.Join(a.home, "skills") }
func (a *Service) templatesDir() string { return filepath.Join(a.home, "templates") }
func (a *Service) evalsDir() string     { return filepath.Join(a.home, "evals") }
func (a *Service) runtimeSettingsPath() string {
	return filepath.Join(a.home, "runtime-settings.json")
}
func (a *Service) mcpStatePath() string { return filepath.Join(a.home, "mcp-hosts.json") }

func (a *Service) loadRuntimeSettings() {
	if a.kvRepo == nil {
		return
	}
	raw, ok, err := a.kvRepo.Get(context.Background(), "agent", "runtime-settings")
	if err != nil || !ok {
		return
	}
	var m map[string]protocol.RuntimeSettings
	if json.Unmarshal([]byte(raw), &m) == nil && m != nil {
		a.runtimeSettings = m
	}
}

func (a *Service) saveRuntimeSettingsLocked(snapshot map[string]protocol.RuntimeSettings) error {
	if a.kvRepo == nil {
		return nil
	}
	b, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	return a.kvRepo.Put(context.Background(), "agent", "runtime-settings", string(b), a.nowMS())
}

func (a *Service) loadMcpState() {
	if a.kvRepo == nil {
		return
	}
	raw, ok, err := a.kvRepo.Get(context.Background(), "agent", "mcp-hosts")
	if err != nil || !ok {
		return
	}
	var st persistedMcpHostState
	if json.Unmarshal([]byte(raw), &st) == nil {
		if st.Installed == nil {
			st.Installed = make(map[protocol.McpHostId]bool)
		}
		if st.Servers == nil {
			st.Servers = make(map[protocol.McpHostId][]protocol.McpServerEntry)
		}
		a.mcpState = st
	}
}

func (a *Service) saveMcpStateLocked() error {
	if a.kvRepo == nil {
		return nil
	}
	b, err := json.Marshal(a.mcpState)
	if err != nil {
		return err
	}
	return a.kvRepo.Put(context.Background(), "agent", "mcp-hosts", string(b), a.nowMS())
}

func (a *Service) loadAddedTemplates() {
	entries, err := os.ReadDir(a.templatesDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		tpl, ok := loadTemplateFromDir(filepath.Join(a.templatesDir(), e.Name()), protocol.AgentTemplateSourceAdded)
		if ok {
			a.addedTemplates[tpl.Id] = tpl
		}
	}
}

func safeAgentFileID(id string) bool {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return false
	}
	return !strings.ContainsAny(trimmed, `/\`)
}

// --- Agents ---

// List returns all persisted agent profiles sorted by id (lock-free SQL read).
func (a *Service) List(ctx context.Context) []protocol.Agent {
	return a.listAgents(ctx)
}

func (a *Service) listAgentsLocked() []protocol.Agent {
	return a.listAgents(context.Background())
}

func (a *Service) listAgents(ctx context.Context) []protocol.Agent {
	if a.kvRepo == nil {
		return []protocol.Agent{}
	}
	items, err := a.kvRepo.ListNamespace(ctx, "agent_profile")
	if err != nil {
		return []protocol.Agent{}
	}
	out := make([]protocol.Agent, 0, len(items))
	for _, raw := range items {
		var ag protocol.Agent
		if json.Unmarshal([]byte(raw), &ag) == nil && ag.Id != "" {
			normalizeAgentDefaults(&ag)
			out = append(out, ag)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out
}

func (a *Service) getAgentLocked(id string) (*protocol.Agent, bool) {
	if !safeAgentFileID(id) || a.kvRepo == nil {
		return nil, false
	}
	raw, ok, err := a.kvRepo.Get(context.Background(), "agent_profile", id)
	if err != nil || !ok {
		return nil, false
	}
	var ag protocol.Agent
	if json.Unmarshal([]byte(raw), &ag) != nil {
		return nil, false
	}
	normalizeAgentDefaults(&ag)
	return &ag, true
}

func (a *Service) saveAgentLocked(ag protocol.Agent) error {
	if a.kvRepo == nil {
		return nil
	}
	normalizeAgentDefaults(&ag)
	b, err := json.Marshal(ag)
	if err != nil {
		return err
	}
	return a.kvRepo.Put(context.Background(), "agent_profile", ag.Id, string(b), a.nowMS())
}

func normalizeAgentDefaults(ag *protocol.Agent) {
	if ag.Role == "" {
		ag.Role = protocol.AgentRoleWorker
	}
	if ag.Mode == "" {
		ag.Mode = protocol.AgentExecutionModeManaged
	}
	if ag.PersonaMode == "" {
		ag.PersonaMode = protocol.PersonaModeAppend
	}
	if len(ag.Toolsets) == 0 {
		ag.Toolsets = protocol.ToolsetDefaultsFor(ag.Role)
	}
	if ag.Skills == nil {
		ag.Skills = []string{}
	}
	if ag.McpServers == nil {
		ag.McpServers = []protocol.MCPServer{}
	}
	if ag.DisallowedTools == nil {
		ag.DisallowedTools = []string{}
	}
	if ag.Env == nil {
		ag.Env = map[string]string{}
	}
	if ag.Tags == nil {
		ag.Tags = []string{}
	}
	if ag.Look.Build == "" {
		ag.Look.Build = protocol.BuildBiped
	}
	if ag.Look.Head == "" {
		ag.Look.Head = protocol.HeadRounded
	}
}

// Validate checks a slice of agent profiles for missing required fields.
func (a *Service) Validate(ctx context.Context, req protocol.AgentValidateRequest) []protocol.AgentValidation {
	_ = ctx
	out := make([]protocol.AgentValidation, 0, len(req.Agents))
	for _, ag := range req.Agents {
		problems := make([]protocol.AgentProblem, 0)
		if strings.TrimSpace(ag.Name) == "" {
			problems = append(problems, protocol.AgentProblem{
				Field: "name",
				Level: protocol.AgentProblemLevelError,
				Text:  "agent name is required",
			})
		}
		if ag.Mode != protocol.AgentExecutionModeExternal && strings.TrimSpace(ag.Runtime) == "" {
			problems = append(problems, protocol.AgentProblem{
				Field: "runtime",
				Level: protocol.AgentProblemLevelError,
				Text:  "agent runtime is required",
			})
		}
		out = append(out, protocol.AgentValidation{Id: ag.Id, Problems: problems})
	}
	return out
}

// Create validates and creates a new agent profile.
func (a *Service) Create(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	_ = ctx
	if strings.TrimSpace(req.Name) == "" {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "agent name is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.TrimSpace(req.Id) == "" {
		req.Id = core.PrefixedID("ag")
	}
	if !safeAgentFileID(req.Id) {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid agent id")
	}
	if _, exists := a.getAgentLocked(req.Id); exists {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "agent id already exists")
	}
	if strings.TrimSpace(req.Code) == "" {
		req.Code = req.Id
	}
	if strings.TrimSpace(req.Runtime) == "" {
		req.Runtime = "claude"
	}
	normalizeAgentDefaults(&req)
	if err := a.saveAgentLocked(req); err != nil {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.bumpDomain(protocol.StampAgents)
	return req, nil
}

// Update modifies an existing agent profile.
func (a *Service) Update(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	_ = ctx
	if !safeAgentFileID(req.Id) {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid agent id")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.getAgentLocked(req.Id); !ok {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
	}
	if strings.TrimSpace(req.Name) == "" {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "agent name is required")
	}
	normalizeAgentDefaults(&req)
	if err := a.saveAgentLocked(req); err != nil {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.bumpDomain(protocol.StampAgents)
	return req, nil
}

// Delete removes an agent profile.
func (a *Service) Delete(ctx context.Context, id string) *protocol.ApiError {
	_ = ctx
	if !safeAgentFileID(id) {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid agent id")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.getAgentLocked(id); !ok {
		return protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
	}
	if a.kvRepo != nil {
		if err := a.kvRepo.Delete(ctx, "agent_profile", id); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	a.bumpDomain(protocol.StampAgents)
	return nil
}

// --- Templates ---

func (a *Service) builtInTemplates() []protocol.AgentTemplate {
	ids, err := assets.ReadServerJSON[[]string]("agent/templates/index.json")
	if err != nil {
		return []protocol.AgentTemplate{}
	}
	fsys := assets.ServerFS()
	out := make([]protocol.AgentTemplate, 0, len(ids))
	for _, id := range ids {
		metaBytes, err := fs.ReadFile(fsys, "agent/templates/"+id+"/agent.json")
		if err != nil {
			continue
		}
		var raw templateAgentJSON
		if json.Unmarshal(metaBytes, &raw) != nil {
			continue
		}
		personaBytes, _ := fs.ReadFile(fsys, "agent/templates/"+id+"/persona.md")
		out = append(out, templateFromJSON(raw, string(personaBytes), protocol.AgentTemplateSourceBuiltIn))
	}
	return out
}

func loadTemplateFromDir(dir string, src protocol.AgentTemplateSource) (protocol.AgentTemplate, bool) {
	metaBytes, err := os.ReadFile(filepath.Join(dir, "agent.json"))
	if err != nil {
		return protocol.AgentTemplate{}, false
	}
	var raw templateAgentJSON
	if json.Unmarshal(metaBytes, &raw) != nil || strings.TrimSpace(raw.ID) == "" {
		return protocol.AgentTemplate{}, false
	}
	personaBytes, _ := os.ReadFile(filepath.Join(dir, "persona.md"))
	return templateFromJSON(raw, string(personaBytes), src), true
}

func templateFromJSON(raw templateAgentJSON, persona string, src protocol.AgentTemplateSource) protocol.AgentTemplate {
	pm := raw.PersonaMode
	if pm == "" {
		pm = protocol.PersonaModeAppend
	}
	role := raw.Role
	if role == "" {
		role = protocol.AgentRoleWorker
	}
	if raw.Look.Build == "" {
		raw.Look.Build = protocol.BuildBiped
	}
	if raw.Look.Head == "" {
		raw.Look.Head = protocol.HeadRounded
	}
	return protocol.AgentTemplate{
		Id:          raw.ID,
		Version:     raw.Version,
		Role:        role,
		Name:        raw.Name,
		Duty:        raw.Duty,
		Tags:        protocol.NonNilSlice(raw.Tags),
		Runtime:     raw.Runtime,
		Model:       raw.Model,
		Effort:      raw.Effort,
		PersonaMode: pm,
		Look:        raw.Look,
		Persona:     persona,
		Source:      src,
		Category:    raw.Category,
		Style:       raw.Style,
		Skills:      protocol.NonNilSlice(raw.Skills),
		Installed:   []string{},
	}
}

// TemplateList returns built-in and user-added agent templates with installed agent ids populated.
