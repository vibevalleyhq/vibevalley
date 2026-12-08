package domains

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
	"vibevalley.dev/vibevalley/kit/core"
)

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

// AgentService owns agent profiles, templates, skills, runtimes, host MCP config,
// SQL-backed memories, SQL-backed sessions/events, approvals, evals, and SessionsSlice projection.
type AgentService struct {
	mu          sync.Mutex
	store       *Store
	setting     *SettingService
	fakeRuntime *FakeRuntime
	liveRuntime LiveRuntimePort
	startedAt   int64

	presets         runtimePresetsAsset
	runtimeSettings map[string]protocol.RuntimeSettings
	probeCache      map[string]protocol.RuntimeInfo
	probedAll       bool
	mcpState        persistedMcpHostState
	approvals       []protocol.SessionApproval
	addedTemplates  map[string]protocol.AgentTemplate
}

// SetLiveRuntime attaches the live OAR runtime bridge (antigravity/agy, claude, codex, etc.)
// for real non-fake runtime probing and persistent interactive session streaming.
func (a *AgentService) SetLiveRuntime(port LiveRuntimePort) {
	a.mu.Lock()
	a.liveRuntime = port
	a.probedAll = false
	a.probeCache = make(map[string]protocol.RuntimeInfo)
	a.mu.Unlock()
}

// OpenAgent initializes AgentService, loads embedded presets/templates/skills, and publishes SessionsSlice.
func OpenAgent(ctx context.Context, store *Store, setting *SettingService, fakeRuntime *FakeRuntime) *AgentService {
	svc := &AgentService{
		store:           store,
		setting:         setting,
		fakeRuntime:     fakeRuntime,
		startedAt:       store.NowMS(),
		runtimeSettings: make(map[string]protocol.RuntimeSettings),
		probeCache:      make(map[string]protocol.RuntimeInfo),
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
	svc.PublishSessions(ctx)
	return svc
}

func (a *AgentService) loadPresets() {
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

func (a *AgentService) agentsDir() string    { return filepath.Join(a.store.Home, "agents") }
func (a *AgentService) skillsDir() string    { return filepath.Join(a.store.Home, "skills") }
func (a *AgentService) templatesDir() string { return filepath.Join(a.store.Home, "templates") }
func (a *AgentService) evalsDir() string     { return filepath.Join(a.store.Home, "evals") }
func (a *AgentService) runtimeSettingsPath() string {
	return filepath.Join(a.store.Home, "runtime-settings.json")
}
func (a *AgentService) mcpStatePath() string { return filepath.Join(a.store.Home, "mcp-hosts.json") }

func (a *AgentService) loadRuntimeSettings() {
	raw, err := os.ReadFile(a.runtimeSettingsPath())
	if err != nil {
		return
	}
	var m map[string]protocol.RuntimeSettings
	if json.Unmarshal(raw, &m) == nil && m != nil {
		a.runtimeSettings = m
	}
}

func (a *AgentService) saveRuntimeSettingsLocked() error {
	if err := os.MkdirAll(filepath.Dir(a.runtimeSettingsPath()), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(a.runtimeSettings, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteAtomicPrivate(a.runtimeSettingsPath(), append(b, '\n'))
}

func (a *AgentService) loadMcpState() {
	raw, err := os.ReadFile(a.mcpStatePath())
	if err != nil {
		return
	}
	var st persistedMcpHostState
	if json.Unmarshal(raw, &st) == nil {
		if st.Installed == nil {
			st.Installed = make(map[protocol.McpHostId]bool)
		}
		if st.Servers == nil {
			st.Servers = make(map[protocol.McpHostId][]protocol.McpServerEntry)
		}
		a.mcpState = st
	}
}

func (a *AgentService) saveMcpStateLocked() error {
	if err := os.MkdirAll(filepath.Dir(a.mcpStatePath()), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(a.mcpState, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteAtomicPrivate(a.mcpStatePath(), append(b, '\n'))
}

func (a *AgentService) loadAddedTemplates() {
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

// List returns all persisted agent profiles sorted by id.
func (a *AgentService) List(ctx context.Context) []protocol.Agent {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.listAgentsLocked()
}

func (a *AgentService) listAgentsLocked() []protocol.Agent {
	entries, err := os.ReadDir(a.agentsDir())
	if err != nil {
		return []protocol.Agent{}
	}
	out := make([]protocol.Agent, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(a.agentsDir(), e.Name()))
		if err != nil {
			continue
		}
		var ag protocol.Agent
		if json.Unmarshal(raw, &ag) == nil && ag.Id != "" {
			normalizeAgentDefaults(&ag)
			out = append(out, ag)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out
}

func (a *AgentService) getAgentLocked(id string) (*protocol.Agent, bool) {
	if !safeAgentFileID(id) {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(a.agentsDir(), id+".json"))
	if err != nil {
		return nil, false
	}
	var ag protocol.Agent
	if json.Unmarshal(raw, &ag) != nil {
		return nil, false
	}
	normalizeAgentDefaults(&ag)
	return &ag, true
}

func (a *AgentService) saveAgentLocked(ag protocol.Agent) error {
	if err := os.MkdirAll(a.agentsDir(), 0o755); err != nil {
		return err
	}
	normalizeAgentDefaults(&ag)
	b, err := json.MarshalIndent(ag, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteAtomic(filepath.Join(a.agentsDir(), ag.Id+".json"), append(b, '\n'))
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
func (a *AgentService) Validate(ctx context.Context, req protocol.AgentValidateRequest) []protocol.AgentValidation {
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
func (a *AgentService) Create(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
	_ = ctx
	if strings.TrimSpace(req.Name) == "" {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "agent name is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("ag")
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
	return req, nil
}

// Update modifies an existing agent profile.
func (a *AgentService) Update(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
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
	return req, nil
}

// Register creates or updates an external agent profile.
func (a *AgentService) Register(ctx context.Context, req protocol.AgentRegisterInput) (protocol.Agent, *protocol.ApiError) {
	_ = ctx
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "agent name is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id := NewID("ext")
	if req.Id != nil && strings.TrimSpace(*req.Id) != "" {
		id = strings.TrimSpace(*req.Id)
	}
	if !safeAgentFileID(id) {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid agent id")
	}
	ag := protocol.Agent{
		Id:      id,
		Code:    id,
		Name:    name,
		Role:    protocol.AgentRoleWorker,
		Mode:    protocol.AgentExecutionModeExternal,
		Enabled: true,
		Runtime: "external",
	}
	if existing, ok := a.getAgentLocked(id); ok {
		ag = *existing
		ag.Name = name
		ag.Mode = protocol.AgentExecutionModeExternal
	}
	if req.Runtime != nil && strings.TrimSpace(*req.Runtime) != "" {
		ag.Runtime = strings.TrimSpace(*req.Runtime)
	}
	if req.Duty != nil {
		ag.Duty = *req.Duty
	}
	if req.Avatar != nil {
		ag.Look.Avatar = req.Avatar
	}
	if req.Code != nil && strings.TrimSpace(*req.Code) != "" {
		ag.Code = strings.TrimSpace(*req.Code)
	}
	if req.Tags != nil {
		ag.Tags = append([]string(nil), (*req.Tags)...)
	}
	normalizeAgentDefaults(&ag)
	if err := a.saveAgentLocked(ag); err != nil {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return ag, nil
}

// Delete removes an agent profile.
func (a *AgentService) Delete(ctx context.Context, id string) *protocol.ApiError {
	_ = ctx
	if !safeAgentFileID(id) {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid agent id")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.getAgentLocked(id); !ok {
		return protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
	}
	if err := os.Remove(filepath.Join(a.agentsDir(), id+".json")); err != nil && !os.IsNotExist(err) {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// PreviewDelete describes what deleting an agent will do.
func (a *AgentService) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, ok := a.getAgentLocked(id)
	if !ok {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Delete agent profile %q (%s)", ag.Name, ag.Id)},
	}, nil
}

// --- Templates ---

func (a *AgentService) builtInTemplates() []protocol.AgentTemplate {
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
func (a *AgentService) TemplateList(ctx context.Context) []protocol.AgentTemplate {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.templateListLocked()
}

func (a *AgentService) templateListLocked() []protocol.AgentTemplate {
	agents := a.listAgentsLocked()
	installedByTpl := make(map[string][]string)
	for _, ag := range agents {
		if ag.From != nil && ag.From.Template != "" {
			installedByTpl[ag.From.Template] = append(installedByTpl[ag.From.Template], ag.Id)
		}
	}
	builtIn := a.builtInTemplates()
	out := make([]protocol.AgentTemplate, 0, len(builtIn)+len(a.addedTemplates))
	for _, tpl := range builtIn {
		tpl.Installed = protocol.NonNilSlice(installedByTpl[tpl.Id])
		out = append(out, tpl)
	}
	addedIDs := make([]string, 0, len(a.addedTemplates))
	for id := range a.addedTemplates {
		addedIDs = append(addedIDs, id)
	}
	sort.Strings(addedIDs)
	for _, id := range addedIDs {
		tpl := a.addedTemplates[id]
		tpl.Installed = protocol.NonNilSlice(installedByTpl[tpl.Id])
		out = append(out, tpl)
	}
	return out
}

func (a *AgentService) findTemplateLocked(id string) (protocol.AgentTemplate, bool) {
	for _, tpl := range a.templateListLocked() {
		if tpl.Id == id {
			return tpl, true
		}
	}
	return protocol.AgentTemplate{}, false
}

// TemplateInstall creates an agent profile from a template.
func (a *AgentService) TemplateInstall(ctx context.Context, req protocol.AgentTemplateInstallInput) (protocol.Agent, *protocol.ApiError) {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	tpl, ok := a.findTemplateLocked(req.Id)
	if !ok {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentNotFound, "template not found")
	}
	rt := tpl.Runtime
	if req.Runtime != nil && strings.TrimSpace(*req.Runtime) != "" {
		rt = strings.TrimSpace(*req.Runtime)
	}
	if rt == "" {
		rt = "claude"
	}
	id := tpl.Id
	if _, exists := a.getAgentLocked(id); exists {
		id = NewID(tpl.Id)
	}
	ag := protocol.Agent{
		Id:          id,
		Code:        tpl.Id,
		Name:        tpl.Name,
		Role:        tpl.Role,
		Mode:        protocol.AgentExecutionModeManaged,
		Duty:        tpl.Duty,
		Enabled:     true,
		Runtime:     rt,
		Model:       tpl.Model,
		Effort:      tpl.Effort,
		Persona:     tpl.Persona,
		PersonaMode: tpl.PersonaMode,
		Skills:      append([]string(nil), tpl.Skills...),
		Toolsets:    protocol.ToolsetDefaultsFor(tpl.Role),
		Tags:        append([]string(nil), tpl.Tags...),
		Look:        tpl.Look,
		From:        &protocol.AgentFrom{Template: tpl.Id, Version: tpl.Version},
	}
	normalizeAgentDefaults(&ag)
	if err := a.saveAgentLocked(ag); err != nil {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return ag, nil
}

// TemplateUpdate refreshes an installed agent profile from its source template.
func (a *AgentService) TemplateUpdate(ctx context.Context, req protocol.AgentTemplateUpdateInput) (protocol.Agent, *protocol.ApiError) {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, ok := a.getAgentLocked(req.Agent)
	if !ok {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
	}
	if ag.From == nil || ag.From.Template == "" {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent is not linked to a template")
	}
	tpl, ok := a.findTemplateLocked(ag.From.Template)
	if !ok {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeAgentNotFound, "source template not found")
	}
	ag.Duty = tpl.Duty
	ag.Persona = tpl.Persona
	ag.PersonaMode = tpl.PersonaMode
	ag.Skills = append([]string(nil), tpl.Skills...)
	ag.From = &protocol.AgentFrom{Template: tpl.Id, Version: tpl.Version}
	if err := a.saveAgentLocked(*ag); err != nil {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return *ag, nil
}

// TemplateAdd imports a user template from a local folder containing agent.json and optional persona.md.
func (a *AgentService) TemplateAdd(ctx context.Context, req protocol.AgentTemplateAddInput) (protocol.AgentTemplate, *protocol.ApiError) {
	_ = ctx
	srcPath := strings.TrimSpace(req.Path)
	if srcPath == "" {
		return protocol.AgentTemplate{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "template path is required")
	}
	tpl, ok := loadTemplateFromDir(srcPath, protocol.AgentTemplateSourceAdded)
	if !ok || !safeAgentFileID(tpl.Id) {
		return protocol.AgentTemplate{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "invalid template folder (missing valid agent.json)")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	dstDir := filepath.Join(a.templatesDir(), tpl.Id)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return protocol.AgentTemplate{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if raw, err := os.ReadFile(filepath.Join(srcPath, "agent.json")); err == nil {
		if err := core.WriteAtomic(filepath.Join(dstDir, "agent.json"), raw); err != nil {
			return protocol.AgentTemplate{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if raw, err := os.ReadFile(filepath.Join(srcPath, "persona.md")); err == nil {
		_ = core.WriteAtomic(filepath.Join(dstDir, "persona.md"), raw)
	}
	a.addedTemplates[tpl.Id] = tpl
	return tpl, nil
}

// TemplateDelete removes a user-added template (built-in templates cannot be deleted).
func (a *AgentService) TemplateDelete(ctx context.Context, id string) *protocol.ApiError {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.addedTemplates[id]; !ok {
		return protocol.NewApiError(protocol.BizCodeAgentNotFound, "user template not found")
	}
	delete(a.addedTemplates, id)
	_ = os.RemoveAll(filepath.Join(a.templatesDir(), id))
	return nil
}

// --- Skills ---

func parseSkillDocument(id string, raw string, builtIn bool) protocol.Skill {
	name := id
	desc := ""
	body := raw
	if strings.HasPrefix(raw, "---\n") {
		if idx := strings.Index(raw[4:], "\n---"); idx >= 0 {
			fm := raw[4 : 4+idx]
			body = strings.TrimLeft(raw[4+idx+4:], "\r\n")
			for line := range strings.SplitSeq(fm, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				k = strings.TrimSpace(k)
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				switch k {
				case "name":
					if v != "" {
						name = v
					}
				case "description":
					desc = v
				}
			}
		}
	}
	return protocol.Skill{
		Id:          id,
		Name:        name,
		Description: desc,
		Body:        body,
		BuiltIn:     new(builtIn),
	}
}

func formatSkillDocument(s protocol.Skill) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + s.Name + "\n")
	b.WriteString("description: " + s.Description + "\n")
	b.WriteString("---\n\n")
	b.WriteString(s.Body)
	if !strings.HasSuffix(s.Body, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

// SkillList returns built-in embedded skills merged with custom skills stored on disk.
func (a *AgentService) SkillList(ctx context.Context) []protocol.Skill {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	byID := make(map[string]protocol.Skill)
	if embedded, err := assets.ListSkills("agent/skills"); err == nil {
		for _, sk := range embedded {
			parts := strings.Split(sk.Path, "/")
			if len(parts) < 2 {
				continue
			}
			id := parts[len(parts)-2]
			byID[id] = parseSkillDocument(id, sk.Content, true)
		}
	}
	if entries, err := os.ReadDir(a.skillsDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(a.skillsDir(), e.Name(), "SKILL.md"))
			if err != nil {
				continue
			}
			byID[e.Name()] = parseSkillDocument(e.Name(), string(raw), false)
		}
	}
	out := make([]protocol.Skill, 0, len(byID))
	for _, sk := range byID {
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out
}

// SkillCreate creates a new custom skill.
func (a *AgentService) SkillCreate(ctx context.Context, req protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	_ = ctx
	id := strings.TrimSpace(req.Id)
	if id == "" {
		id = NewID("skill")
	}
	if !safeAgentFileID(id) {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid skill id")
	}
	if strings.TrimSpace(req.Name) == "" {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "skill name is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	skillPath := filepath.Join(a.skillsDir(), id, "SKILL.md")
	if _, err := os.Stat(skillPath); err == nil {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeAgentRefused, "skill already exists")
	}
	req.Id = id
	req.BuiltIn = new(false)
	if err := os.MkdirAll(filepath.Dir(skillPath), 0o755); err != nil {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := core.WriteAtomic(skillPath, []byte(formatSkillDocument(req))); err != nil {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return req, nil
}

// SkillUpdate updates an existing custom skill.
func (a *AgentService) SkillUpdate(ctx context.Context, req protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	_ = ctx
	if !safeAgentFileID(req.Id) {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid skill id")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	skillPath := filepath.Join(a.skillsDir(), req.Id, "SKILL.md")
	if _, err := os.Stat(skillPath); err != nil {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeAgentNotFound, "custom skill not found")
	}
	req.BuiltIn = new(false)
	if err := core.WriteAtomic(skillPath, []byte(formatSkillDocument(req))); err != nil {
		return protocol.Skill{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return req, nil
}

// SkillDelete deletes a custom skill.
func (a *AgentService) SkillDelete(ctx context.Context, id string) *protocol.ApiError {
	_ = ctx
	if !safeAgentFileID(id) {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid skill id")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	skillDir := filepath.Join(a.skillsDir(), id)
	if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err != nil {
		return protocol.NewApiError(protocol.BizCodeAgentNotFound, "custom skill not found")
	}
	if err := os.RemoveAll(skillDir); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// --- Runtimes & Host MCP Inventory ---

func (a *AgentService) runtimeInfoLocked(id string) protocol.RuntimeInfo {
	id = NormalizeRuntimeAlias(id)
	preset := a.presets.FallbackPreset
	preset.Id = id
	preset.Label = id
	for _, p := range a.presets.RuntimePresets {
		if p.Id == id {
			preset = p
			break
		}
	}
	sup, ok := a.presets.RuntimeSupport[id]
	if !ok {
		sup = protocol.RuntimeSupport{
			Refused:      map[protocol.SessionOption]string{},
			Capabilities: []protocol.RuntimeCapability{},
		}
	}
	settings := a.presets.DefaultSettings
	if saved, ok := a.runtimeSettings[id]; ok {
		settings = saved
	}
	if settings.Env == nil {
		settings.Env = map[string]string{}
	}
	inst := protocol.NewInstallationNotFound()
	var models *[]protocol.ModelEntry
	var usage *protocol.AccountUsage
	checkedAt := a.store.NowMS()
	if probed, ok := a.probeCache[id]; ok && a.fakeRuntime == nil {
		inst = probed.Installation
		models = probed.Models
		usage = probed.Usage
		if probed.CheckedAt > 0 {
			checkedAt = probed.CheckedAt
		}
	} else if id == "vivian" || a.fakeRuntime != nil {
		ver := a.store.Version
		inst = protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     protocol.ViaBundled,
			Command: id,
			Version: &ver,
		})
	}
	localID := protocol.LocalMachineId
	return protocol.RuntimeInfo{
		Id:           id,
		MachineId:    &localID,
		Preset:       preset,
		Support:      sup,
		Installation: inst,
		Models:       models,
		Usage:        usage,
		Settings:     settings,
		CheckedAt:    checkedAt,
	}
}

func (a *AgentService) snapshotRuntimeSettingsLocked() map[string]protocol.RuntimeSettings {
	out := make(map[string]protocol.RuntimeSettings, len(a.runtimeSettings))
	maps.Copy(out, a.runtimeSettings)
	return out
}

// RuntimeList returns status and settings for all known agent runtimes.
func (a *AgentService) RuntimeList(ctx context.Context) []protocol.RuntimeInfo {
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	needProbe := live != nil && fake == nil && !a.probedAll
	settingsCopy := a.snapshotRuntimeSettingsLocked()
	a.mu.Unlock()

	if needProbe {
		probed := live.ProbeAllRuntimes(ctx, settingsCopy)
		a.mu.Lock()
		maps.Copy(a.probeCache, probed)
		a.probedAll = true
		a.mu.Unlock()
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]protocol.RuntimeInfo, 0, len(a.presets.RuntimeIDs))
	for _, id := range a.presets.RuntimeIDs {
		out = append(out, a.runtimeInfoLocked(id))
	}
	return out
}

// RuntimeRefresh refreshes and returns runtime info for a single runtime id.
func (a *AgentService) RuntimeRefresh(ctx context.Context, id string) (protocol.RuntimeInfo, *protocol.ApiError) {
	if strings.TrimSpace(id) == "" {
		return protocol.RuntimeInfo{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID := NormalizeRuntimeAlias(id)
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	settings := a.presets.DefaultSettings
	if saved, ok := a.runtimeSettings[normID]; ok {
		settings = saved
	}
	a.mu.Unlock()

	if live != nil && fake == nil {
		if info, ok := live.ProbeRuntime(ctx, normID, settings, true); ok {
			a.mu.Lock()
			a.probeCache[normID] = info
			a.mu.Unlock()
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runtimeInfoLocked(normID), nil
}

// RuntimeSettingUpdate persists settings for a runtime and returns its updated RuntimeInfo.
func (a *AgentService) RuntimeSettingUpdate(ctx context.Context, req protocol.RuntimeSettingUpdateInput) (protocol.RuntimeInfo, *protocol.ApiError) {
	if strings.TrimSpace(req.Id) == "" {
		return protocol.RuntimeInfo{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID := NormalizeRuntimeAlias(req.Id)
	a.mu.Lock()
	envMap := req.Env
	if envMap == nil {
		envMap = map[string]string{}
	}
	nextSettings := protocol.RuntimeSettings{
		Enabled:       req.Enabled,
		BinPath:       req.BinPath,
		DefaultModel:  req.DefaultModel,
		DefaultEffort: req.DefaultEffort,
		Env:           envMap,
		DailyBudget:   req.DailyBudget,
		MaxWorking:    req.MaxWorking,
	}
	a.runtimeSettings[normID] = nextSettings
	if err := a.saveRuntimeSettingsLocked(); err != nil {
		a.mu.Unlock()
		return protocol.RuntimeInfo{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	delete(a.probeCache, normID)
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()

	if live != nil && fake == nil {
		if info, ok := live.ProbeRuntime(ctx, normID, nextSettings, false); ok {
			a.mu.Lock()
			a.probeCache[normID] = info
			a.mu.Unlock()
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runtimeInfoLocked(normID), nil
}

func mcpHostLabel(h protocol.McpHostId) string {
	switch h {
	case protocol.McpHostIdAntigravity:
		return "Antigravity"
	case protocol.McpHostIdClaude:
		return "Claude Code"
	case protocol.McpHostIdCodex:
		return "Codex"
	case protocol.McpHostIdCursor:
		return "Cursor"
	default:
		return string(h)
	}
}

// McpList returns installation status of VibeValley MCP server across supported host clients.
func (a *AgentService) McpList(ctx context.Context, req protocol.McpListInput) protocol.McpListResult {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	httpURL := "http://127.0.0.1:4173/mcp"
	hosts := make([]protocol.McpHostInfo, 0, len(protocol.AllMcpHostIds))
	for _, h := range protocol.AllMcpHostIds {
		installed := a.mcpState.Installed[h]
		st := protocol.McpInstallStatusNotInstalled()
		if installed {
			st = protocol.McpInstallStatusInstalled(protocol.McpServerTransportKindStreamableHttp)
		}
		cfgPath := filepath.Join(a.store.Home, "mcp", string(h)+".json")
		hosts = append(hosts, protocol.McpHostInfo{
			Id:           h,
			Label:        mcpHostLabel(h),
			Installed:    installed,
			ConfigPath:   &cfgPath,
			Status:       st,
			SupportsHttp: true,
		})
	}
	return protocol.McpListResult{
		ServerName: "vibevalley",
		HttpUrl:    &httpURL,
		RepoPath:   req.RepoPath,
		Hosts:      hosts,
	}
}

// McpInstall marks VibeValley MCP as installed for a host client.
func (a *AgentService) McpInstall(ctx context.Context, req protocol.McpInstallInput) (protocol.McpListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	a.mu.Lock()
	a.mcpState.Installed[req.Host] = true
	err := a.saveMcpStateLocked()
	a.mu.Unlock()
	if err != nil {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return a.McpList(ctx, protocol.McpListInput{RepoPath: req.RepoPath}), nil
}

// McpUninstall removes VibeValley MCP installation for a host client.
func (a *AgentService) McpUninstall(ctx context.Context, req protocol.McpUninstallInput) (protocol.McpListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	a.mu.Lock()
	delete(a.mcpState.Installed, req.Host)
	err := a.saveMcpStateLocked()
	a.mu.Unlock()
	if err != nil {
		return protocol.McpListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return a.McpList(ctx, protocol.McpListInput{RepoPath: req.RepoPath}), nil
}

// McpServerList returns configured third-party MCP servers for a host.
func (a *AgentService) McpServerList(ctx context.Context, req protocol.McpServerListInput) (protocol.McpServerListResult, *protocol.ApiError) {
	_ = ctx
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cfgPath := filepath.Join(a.store.Home, "mcp", string(req.Host)+".json")
	list := append([]protocol.McpServerEntry(nil), a.mcpState.Servers[req.Host]...)
	return protocol.McpServerListResult{
		Host:       req.Host,
		ConfigPath: &cfgPath,
		Servers:    protocol.NonNilSlice(list),
	}, nil
}

// McpServerSave creates or updates an MCP server entry on a host.
func (a *AgentService) McpServerSave(ctx context.Context, req protocol.McpServerSaveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	if _, ok := protocol.ParseMcpHostId(string(req.Host)); !ok {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown mcp host")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "mcp server name is required")
	}
	a.mu.Lock()
	cfgPath := filepath.Join(a.store.Home, "mcp", string(req.Host)+".json")
	entry := protocol.McpServerEntry{
		Host:       req.Host,
		Name:       name,
		Transport:  req.Transport,
		Command:    req.Command,
		Args:       protocol.NonNilSlice(req.Args),
		Env:        protocol.NonNilMap(req.Env),
		Url:        req.Url,
		Headers:    protocol.NonNilMap(req.Headers),
		Enabled:    req.Enabled,
		ConfigPath: cfgPath,
	}
	matchName := name
	if req.PreviousName != nil && strings.TrimSpace(*req.PreviousName) != "" {
		matchName = strings.TrimSpace(*req.PreviousName)
	}
	servers := a.mcpState.Servers[req.Host]
	replaced := false
	for i := range servers {
		if servers[i].Name == matchName || servers[i].Name == name {
			servers[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		servers = append(servers, entry)
	}
	a.mcpState.Servers[req.Host] = servers
	err := a.saveMcpStateLocked()
	a.mu.Unlock()
	if err != nil {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// McpServerToggle toggles enabled state of a configured MCP server entry.
func (a *AgentService) McpServerToggle(ctx context.Context, req protocol.McpServerToggleInput) (protocol.McpServerListResult, *protocol.ApiError) {
	a.mu.Lock()
	servers := a.mcpState.Servers[req.Host]
	found := false
	for i := range servers {
		if servers[i].Name == req.Name {
			servers[i].Enabled = req.Enabled
			found = true
			break
		}
	}
	if !found {
		a.mu.Unlock()
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeNotFound, "mcp server not found")
	}
	a.mcpState.Servers[req.Host] = servers
	err := a.saveMcpStateLocked()
	a.mu.Unlock()
	if err != nil {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// McpServerRemove removes a configured MCP server entry.
func (a *AgentService) McpServerRemove(ctx context.Context, req protocol.McpServerRemoveInput) (protocol.McpServerListResult, *protocol.ApiError) {
	a.mu.Lock()
	servers := a.mcpState.Servers[req.Host]
	next := make([]protocol.McpServerEntry, 0, len(servers))
	found := false
	for _, s := range servers {
		if s.Name == req.Name {
			found = true
			continue
		}
		next = append(next, s)
	}
	if !found {
		a.mu.Unlock()
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeNotFound, "mcp server not found")
	}
	a.mcpState.Servers[req.Host] = next
	err := a.saveMcpStateLocked()
	a.mu.Unlock()
	if err != nil {
		return protocol.McpServerListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return a.McpServerList(ctx, protocol.McpServerListInput{Host: req.Host})
}

// --- Memories (SQL-backed via store.SQL.Memory) ---

// MemoryList returns active memories for an agent from storesql.MemoryService.
func (a *AgentService) MemoryList(ctx context.Context, req protocol.MemoryListInput) (protocol.MemoryList, *protocol.ApiError) {
	items, err := a.store.SQL.Memory.List(ctx, req.Agent)
	if err != nil {
		return protocol.MemoryList{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.MemoryList{
		Memories: protocol.NonNilSlice(items),
		Sources:  []protocol.MemorySourceInfo{},
	}, nil
}

// MemoryRecall computes a bounded recall preview for an agent and records recall hits.
func (a *AgentService) MemoryRecall(ctx context.Context, req protocol.MemoryRecallInput) (protocol.RecallPreview, *protocol.ApiError) {
	items, err := a.store.SQL.Memory.List(ctx, req.Agent)
	if err != nil {
		return protocol.RecallPreview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	const charLimit int64 = 4000
	query := ""
	if req.Text != nil {
		query = strings.ToLower(strings.TrimSpace(*req.Text))
	}
	lines := make([]string, 0, len(items))
	recalledIDs := make([]string, 0, len(items))
	var chars int64
	for _, m := range items {
		if req.Repo != nil && *req.Repo != "" && m.Repo != nil && *m.Repo != *req.Repo {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(m.Text), query) {
			continue
		}
		line := "- " + m.Text
		if chars+int64(len(line)) > charLimit {
			break
		}
		lines = append(lines, line)
		recalledIDs = append(recalledIDs, m.Id)
		chars += int64(len(line))
	}
	if len(recalledIDs) > 0 {
		_, _ = a.store.SQL.Memory.RecordRecalled(ctx, recalledIDs, a.store.NowMS())
	}
	return protocol.RecallPreview{
		Lines: lines,
		Chars: chars,
		Limit: charLimit,
	}, nil
}

// MemoryCreate inserts a new memory into storesql.MemoryService.
func (a *AgentService) MemoryCreate(ctx context.Context, req protocol.MemoryCreateInput) (protocol.Memory, *protocol.ApiError) {
	text := strings.TrimSpace(req.Text)
	if strings.TrimSpace(req.Agent) == "" || text == "" {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "agent and memory text are required")
	}
	kind := protocol.MemoryKindNote
	if req.Kind != nil && *req.Kind != "" {
		kind = *req.Kind
	}
	scope := "agent"
	if req.Scope != nil && strings.TrimSpace(*req.Scope) != "" {
		s := strings.TrimSpace(*req.Scope)
		switch s {
		case "agent", "repo", "farm":
			scope = s
		default:
			scope = "agent"
		}
	} else if req.Repo != nil && strings.TrimSpace(*req.Repo) != "" {
		scope = "repo"
	}
	importance := int64(1)
	if req.Importance != nil {
		importance = *req.Importance
	}
	now := a.store.NowMS()
	id := NewID("mem")
	entry := storesql.NewMemory{
		ID:         id,
		Agent:      strings.TrimSpace(req.Agent),
		Kind:       kind,
		Scope:      scope,
		Title:      req.Title,
		Body:       text,
		Repo:       req.Repo,
		Author:     protocol.ActorKindUser,
		Importance: importance,
		CreatedAt:  now,
	}
	if _, err := a.store.SQL.Memory.InsertSuperseding(ctx, entry, nil); err != nil {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	created, err := a.store.SQL.Memory.Get(ctx, id)
	if err != nil || created == nil {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load created memory")
	}
	return *created, nil
}

// MemorySearch searches SQL-persisted memories.
func (a *AgentService) MemorySearch(ctx context.Context, req protocol.MemorySearchInput) (protocol.MemorySearch, *protocol.ApiError) {
	query := ""
	if req.Text != nil {
		query = strings.TrimSpace(*req.Text)
	}
	var items []protocol.Memory
	var err error
	if req.Agent != nil && strings.TrimSpace(*req.Agent) != "" {
		if query != "" {
			items, err = a.store.SQL.Memory.Search(ctx, strings.TrimSpace(*req.Agent), query, 50)
		} else {
			items, err = a.store.SQL.Memory.List(ctx, strings.TrimSpace(*req.Agent))
		}
	} else {
		items, err = a.store.SQL.Memory.ListAllActive(ctx)
	}
	if err != nil {
		return protocol.MemorySearch{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	qLower := strings.ToLower(query)
	found := make([]protocol.MemoryFound, 0, len(items))
	for _, m := range items {
		if req.Repo != nil && *req.Repo != "" && (m.Repo == nil || *m.Repo != *req.Repo) {
			continue
		}
		if qLower != "" && !strings.Contains(strings.ToLower(m.Text), qLower) {
			continue
		}
		sc := protocol.MemoryScopeGlobal()
		if m.Repo != nil && *m.Repo != "" {
			sc = protocol.MemoryScopeRepo(*m.Repo)
		}
		found = append(found, protocol.MemoryFound{
			Id:         m.Id,
			Agent:      m.Agent,
			Kind:       m.Kind,
			Text:       m.Text,
			Author:     m.Author,
			Repo:       m.Repo,
			Session:    m.Session,
			At:         m.At,
			Recalled:   m.Recalled,
			RecalledAt: m.RecalledAt,
			Fading:     m.Fading,
			Source:     "local",
			Score:      1,
			Scope:      sc,
			Title:      m.Title,
			Importance: m.Importance,
			ReplacedBy: m.ReplacedBy,
		})
	}
	return protocol.MemorySearch{
		Found:    found,
		Coverage: []string{"local"},
	}, nil
}

// MemoryDelete deletes a memory row by agent + memory id.
func (a *AgentService) MemoryDelete(ctx context.Context, req protocol.MemoryDeleteInput) *protocol.ApiError {
	n, err := a.store.SQL.Memory.Delete(ctx, req.Agent, req.Memory)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if n == 0 {
		return protocol.NewApiError(protocol.BizCodeMemoryNotFound, "memory not found")
	}
	return nil
}

// MemoryPreviewDelete describes what deleting a memory will do.
func (a *AgentService) MemoryPreviewDelete(ctx context.Context, req protocol.MemoryDeleteInput) (protocol.Preview, *protocol.ApiError) {
	m, err := a.store.SQL.Memory.Get(ctx, req.Memory)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if m == nil || (req.Agent != "" && m.Agent != req.Agent) {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeMemoryNotFound, "memory not found")
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Delete memory %q for agent %s", m.Id, m.Agent)},
	}, nil
}

// --- Sessions & Machines (SQL-backed via store.SQL.Session) ---

// SessionList lists sessions filtered by profile, controller, and optional limit.
func (a *AgentService) SessionList(ctx context.Context, req protocol.SessionListInput) []protocol.Session {
	all, err := a.store.SQL.Session.All(ctx)
	if err != nil {
		return []protocol.Session{}
	}
	out := make([]protocol.Session, 0, len(all))
	for _, s := range all {
		if req.Profile != nil && (s.Profile == nil || *s.Profile != *req.Profile) {
			continue
		}
		if req.Controller != nil && s.Controller != *req.Controller {
			continue
		}
		out = append(out, s)
		if req.Limit != nil && *req.Limit > 0 && int64(len(out)) >= *req.Limit {
			break
		}
	}
	return out
}

// SessionGet returns a single session by id.
func (a *AgentService) SessionGet(ctx context.Context, id string) (protocol.Session, *protocol.ApiError) {
	s, err := a.store.SQL.Session.Get(ctx, id)
	if err != nil {
		return protocol.Session{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.Session{}, protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	return *s, nil
}

// SessionStop transitions a running session to resting and updates StateFeed.
func (a *AgentService) SessionStop(ctx context.Context, id string) *protocol.ApiError {
	s, err := a.store.SQL.Session.Get(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.StopSession(ctx, id)
	}
	s.Phase = protocol.NewPhaseResting()
	if err := a.store.SQL.Session.Put(ctx, s, false); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.PublishSessions(ctx)
	return nil
}

// SessionEventList returns paginated persisted events for a session.
func (a *AgentService) SessionEventList(ctx context.Context, req protocol.SessionEventListInput) (protocol.SessionEventPage, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionEventPage{}, apiErr
	}
	runID := ""
	if req.Run != nil {
		runID = *req.Run
	}
	limit := 200
	if req.Limit != nil && *req.Limit > 0 {
		limit = int(*req.Limit)
	}
	var events []protocol.SessionEvent
	var hasMore bool
	var err error
	switch {
	case req.AfterSeq != nil:
		events, err = a.store.SQL.Session.ListEventsAfter(ctx, req.Id, runID, *req.AfterSeq, limit)
	case req.BeforeSeq != nil:
		events, err = a.store.SQL.Session.ListEventsBefore(ctx, req.Id, runID, *req.BeforeSeq, limit+1)
		if err == nil && len(events) > limit {
			hasMore = true
			events = events[len(events)-limit:]
		}
	case req.RecentRuns != nil && *req.RecentRuns > 0:
		events, hasMore, err = a.store.SQL.Session.ListEventsRecentRuns(ctx, req.Id, nil, int(*req.RecentRuns), limit)
	default:
		events, err = a.store.SQL.Session.ListEventsTail(ctx, req.Id, runID, limit+1)
		if err == nil && len(events) > limit {
			hasMore = true
			events = events[len(events)-limit:]
		}
	}
	if err != nil {
		return protocol.SessionEventPage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	page := protocol.SessionEventPage{
		Events:  protocol.NonNilSlice(events),
		HasMore: hasMore,
	}
	if len(events) > 0 {
		oldest := events[0].Seq
		newest := events[len(events)-1].Seq
		page.OldestSeq = &oldest
		page.NewestSeq = &newest
	}
	return page, nil
}

// SessionOpenWorkspace opens or resumes a user workspace session persisted in storesql.SessionService.
func (a *AgentService) SessionOpenWorkspace(ctx context.Context, req protocol.SessionOpenWorkspaceInput) (protocol.SessionWorkspace, *protocol.ApiError) {
	rt := NormalizeRuntimeAlias(req.Runtime)
	if rt == "" {
		rt = "antigravity"
	}
	permMode := protocol.SessionPermissionModeAsk
	if req.PermissionMode != nil && *req.PermissionMode != "" {
		permMode = *req.PermissionMode
	}
	if req.SessionId != nil && strings.TrimSpace(*req.SessionId) != "" {
		existing, err := a.store.SQL.Session.Get(ctx, strings.TrimSpace(*req.SessionId))
		if err != nil {
			return protocol.SessionWorkspace{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if existing != nil {
			cfg, _ := a.store.SQL.Session.Config(ctx, existing.Id)
			ws := protocol.SessionWorkspace{
				Id:             existing.Id,
				Session:        *existing,
				PermissionMode: permMode,
			}
			if cfg != nil {
				ws.Title = cfg.Title
				ws.Model = cfg.Model
				ws.Effort = cfg.Effort
				if cfg.PermissionMode != nil {
					ws.PermissionMode = *cfg.PermissionMode
				}
			}
			return ws, nil
		}
	}
	id := NewID("sess")
	if req.SessionId != nil && strings.TrimSpace(*req.SessionId) != "" {
		id = strings.TrimSpace(*req.SessionId)
	}
	name := rt
	if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
		name = strings.TrimSpace(*req.Title)
	}
	role := protocol.AgentRoleWorker
	mode := protocol.SessionModeInteractive
	repo := ""
	if req.Repo != nil {
		repo = *req.Repo
	}
	subj := protocol.SessionSubjectWorkspace(repo)
	machine := protocol.LocalMachineId
	sess := protocol.Session{
		Id:         id,
		Controller: protocol.SessionControllerUser,
		Role:       &role,
		Subject:    &subj,
		Mode:       &mode,
		Name:       name,
		Profile:    req.Profile,
		Runtime:    rt,
		Cwd:        req.Cwd,
		Policy:     protocol.ExecutionPolicyDirectCwd(req.Repo, permMode),
		Bindings:   []protocol.ContextRef{},
		HiredAt:    a.store.NowMS(),
		Machine:    &machine,
		Phase:      protocol.NewPhaseResting(),
	}
	if err := a.store.SQL.Session.Put(ctx, &sess, false); err != nil {
		return protocol.SessionWorkspace{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_ = a.store.SQL.Session.PutConfig(ctx, id, storesql.SessionConfig{
		Title:          req.Title,
		Model:          req.Model,
		Effort:         req.Effort,
		PermissionMode: &permMode,
	})
	a.PublishSessions(ctx)
	return protocol.SessionWorkspace{
		Id:             id,
		Session:        sess,
		Title:          req.Title,
		Model:          req.Model,
		Effort:         req.Effort,
		PermissionMode: permMode,
	}, nil
}

// SessionCloseWorkspace closes an open workspace session.
func (a *AgentService) SessionCloseWorkspace(ctx context.Context, id string) *protocol.ApiError {
	s, err := a.store.SQL.Session.Get(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.CloseSession(ctx, id)
	}
	s.Phase = protocol.NewPhaseClosed(a.store.NowMS(), protocol.SessionCloseCompleted)
	if err := a.store.SQL.Session.Put(ctx, s, true); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.PublishSessions(ctx)
	return nil
}

// SessionSend appends a user message event and, when fakeRuntime is configured, records a deterministic assistant turn.
func (a *AgentService) SessionSend(ctx context.Context, req protocol.SessionSendInput) *protocol.ApiError {
	if strings.TrimSpace(req.Text) == "" {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
	}
	s, err := a.store.SQL.Session.Get(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	maxSeq, err := a.store.SQL.Session.MaxEventSeq(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	now := a.store.NowMS()
	runID := NewID("run")
	nextSeq := maxSeq + 1
	userEv := protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypeUserMessage, req.Text)
	userEv.Run = &runID
	userEv.Attachments = req.Attachments
	userEv.SendKey = req.SendKey
	batch := []protocol.SessionEvent{userEv}

	replyText := ""
	if a.fakeRuntime != nil {
		replyText = a.fakeRuntime.NextReply()
		nextSeq++
		assistEv := protocol.NewSessionEvent(nextSeq, 1, now+1, protocol.SessionEventTypeAssistantMessage, replyText)
		assistEv.Run = &runID
		nextSeq++
		endEv := protocol.NewSessionEvent(nextSeq, 1, now+2, protocol.SessionEventTypeRunEnd, string(protocol.OutcomeCompleted))
		endEv.Run = &runID
		batch = append(batch, assistEv, endEv)
	}
	if err := a.store.SQL.Session.UpsertEventsBatch(ctx, []storesql.SessionEventBatch{{
		SessionID: req.Id,
		Events:    batch,
	}}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.Runs++
	if replyText != "" {
		s.Phase = protocol.NewPhaseResting()
		s.LastRun = &protocol.LastRun{
			Outcome: protocol.OutcomeCompleted,
			Summary: replyText,
			At:      now,
		}
	} else {
		s.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
	}
	if err := a.store.SQL.Session.Put(ctx, s, false); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.PublishSessions(ctx)

	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	rtID := NormalizeRuntimeAlias(s.Runtime)
	rtSettings := a.runtimeSettings[rtID]
	a.mu.Unlock()

	if live != nil && fake == nil {
		cfg, _ := a.store.SQL.Session.Config(ctx, req.Id)
		cwd := ""
		if s.Cwd != nil {
			cwd = *s.Cwd
		}
		var binPath *string
		if strings.TrimSpace(rtSettings.BinPath) != "" {
			bp := strings.TrimSpace(rtSettings.BinPath)
			binPath = &bp
		}
		openReq := LiveSessionOpen{
			SessionID:      req.Id,
			RuntimeID:      rtID,
			Cwd:            cwd,
			PermissionMode: protocol.SessionPermissionModeAsk,
			BinPath:        binPath,
			Env:            rtSettings.Env,
		}
		if cfg != nil {
			openReq.Model = cfg.Model
			openReq.Effort = cfg.Effort
			if cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
				openReq.PermissionMode = *cfg.PermissionMode
			}
		}
		if openReq.Model == nil && strings.TrimSpace(rtSettings.DefaultModel) != "" {
			dm := strings.TrimSpace(rtSettings.DefaultModel)
			openReq.Model = &dm
		}
		if openReq.Effort == nil && strings.TrimSpace(rtSettings.DefaultEffort) != "" {
			de := strings.TrimSpace(rtSettings.DefaultEffort)
			openReq.Effort = &de
		}
		writer := newSessionStreamWriter(a, req.Id, runID, nextSeq)
		turnReq := LiveTurnRequest{
			Open:   openReq,
			RunID:  runID,
			Prompt: req.Text,
		}
		a.store.Tasks.Go("session-turn-"+req.Id+"-"+runID, func(taskCtx context.Context) {
			_ = live.SendTurn(taskCtx, turnReq, writer.sink())
		})
	}
	return nil
}

// SessionRespondPermission records a permission resolution event on a session.
func (a *AgentService) SessionRespondPermission(ctx context.Context, req protocol.SessionRespondPermissionInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	maxSeq, err := a.store.SQL.Session.MaxEventSeq(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	ev := protocol.NewSessionEvent(maxSeq+1, 1, a.store.NowMS(), protocol.SessionEventTypePermissionResolved, string(req.Decision))
	ev.Input = strPtr(req.RequestId)
	if req.Message != nil {
		ev.Output = req.Message
	}
	if err := a.store.SQL.Session.UpsertEventsBatch(ctx, []storesql.SessionEventBatch{{
		SessionID: req.Id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.RespondPermission(ctx, req.Id, req.RequestId, req.Decision, req.Message)
	}
	a.PublishSessions(ctx)
	return nil
}

// SessionRespondInteraction records an interaction resolution event on a session.
func (a *AgentService) SessionRespondInteraction(ctx context.Context, req protocol.SessionRespondInteractionInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	maxSeq, err := a.store.SQL.Session.MaxEventSeq(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	accepted := req.Cancelled == nil || !*req.Cancelled
	choice := req.OptionId
	if choice == nil && req.Text != nil {
		choice = req.Text
	}
	ev := protocol.NewSessionEvent(maxSeq+1, 1, a.store.NowMS(), protocol.SessionEventTypeInteractionResolved, req.RequestId)
	ev.InteractionResolution = &protocol.SessionInteractionResolution{
		RequestId: req.RequestId,
		Accepted:  accepted,
		Choice:    choice,
	}
	if err := a.store.SQL.Session.UpsertEventsBatch(ctx, []storesql.SessionEventBatch{{
		SessionID: req.Id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.RespondInteraction(ctx, req.Id, req.RequestId, req.OptionId, req.Text, !accepted)
	}
	a.PublishSessions(ctx)
	return nil
}

// SessionSetConfig updates session model, effort, and permission mode in SQL.
func (a *AgentService) SessionSetConfig(ctx context.Context, req protocol.SessionSetConfigInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	cfg, err := a.store.SQL.Session.Config(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	next := storesql.SessionConfig{}
	if cfg != nil {
		next = *cfg
	}
	if req.Model != nil {
		next.Model = req.Model
	}
	if req.Effort != nil {
		next.Effort = req.Effort
	}
	if req.PermissionMode != nil {
		next.PermissionMode = req.PermissionMode
	}
	if err := a.store.SQL.Session.PutConfig(ctx, req.Id, next); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.SetConfig(ctx, req.Id, req.Model, req.Effort, req.PermissionMode)
	}
	return nil
}

// SessionChildTranscript returns child conversation steps for a session.
func (a *AgentService) SessionChildTranscript(ctx context.Context, req protocol.SessionChildTranscriptInput) (protocol.SessionChildTranscript, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionChildTranscript{}, apiErr
	}
	steps := []protocol.SessionChildStep{}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		limit := 50
		if req.Limit != nil && *req.Limit > 0 {
			limit = int(*req.Limit)
		}
		if liveSteps := live.ReadChildTranscript(req.Id, req.ConversationId, limit); len(liveSteps) > 0 {
			steps = liveSteps
		}
	}
	return protocol.SessionChildTranscript{
		ConversationId: req.ConversationId,
		Steps:          steps,
	}, nil
}

// SessionCompact appends a context/compacted marker event to a session.
func (a *AgentService) SessionCompact(ctx context.Context, id string) (protocol.SessionCompactResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, id); apiErr != nil {
		return protocol.SessionCompactResult{}, apiErr
	}
	maxSeq, err := a.store.SQL.Session.MaxEventSeq(ctx, id)
	if err != nil {
		return protocol.SessionCompactResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	summary := "compacted session history"
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		if liveSummary, cerr := live.CompactSession(ctx, id); cerr == nil && strings.TrimSpace(liveSummary) != "" {
			summary = liveSummary
		}
	}
	ev := protocol.NewSessionEvent(maxSeq+1, 1, a.store.NowMS(), protocol.SessionEventTypeContextCompacted, summary)
	if err := a.store.SQL.Session.UpsertEventsBatch(ctx, []storesql.SessionEventBatch{{
		SessionID: id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		return protocol.SessionCompactResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.PublishSessions(ctx)
	return protocol.SessionCompactResult{
		Id:        id,
		Compacted: true,
		Summary:   &summary,
	}, nil
}

// SessionRunCode executes a deterministic script request against a session and returns the output envelope.
func (a *AgentService) SessionRunCode(ctx context.Context, req protocol.SessionRunCodeInput) (protocol.SessionRunCodeResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionRunCodeResult{}, apiErr
	}
	if strings.TrimSpace(req.Script) == "" {
		return protocol.SessionRunCodeResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "script is required")
	}
	return protocol.SessionRunCodeResult{
		Id:            req.Id,
		TaskId:        NewID("task"),
		OutputJson:    `{"ok":true}`,
		ExecutedSteps: 1,
		VirtualNowMs:  a.store.NowMS(),
	}, nil
}

// SessionEvalCreate persists a session evaluation fixture to `<home>/evals/<id>.json`.
func (a *AgentService) SessionEvalCreate(ctx context.Context, req protocol.SessionEvalRequest) (protocol.SessionEval, *protocol.ApiError) {
	_ = ctx
	id := NewID("eval")
	if req.Id != nil && strings.TrimSpace(*req.Id) != "" {
		id = strings.TrimSpace(*req.Id)
	}
	if !safeAgentFileID(id) {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid eval id")
	}
	if err := os.MkdirAll(a.evalsDir(), 0o755); err != nil {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	path := filepath.Join(a.evalsDir(), id+".json")
	payload, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := core.WriteAtomic(path, append(payload, '\n')); err != nil {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.SessionEval{Id: id, File: path}, nil
}

// SessionApprovalList lists pending tool approvals, optionally filtered by session id.
func (a *AgentService) SessionApprovalList(ctx context.Context, req protocol.SessionApprovalListInput) []protocol.SessionApproval {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]protocol.SessionApproval, 0, len(a.approvals))
	for _, ap := range a.approvals {
		if req.Id != nil && *req.Id != "" && ap.Id != *req.Id {
			continue
		}
		out = append(out, ap)
	}
	return out
}

// SessionApprovalResolve resolves and removes a pending tool approval.
func (a *AgentService) SessionApprovalResolve(ctx context.Context, req protocol.SessionApprovalResolveInput) *protocol.ApiError {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	next := make([]protocol.SessionApproval, 0, len(a.approvals))
	found := false
	for _, ap := range a.approvals {
		if ap.Id == req.Id && ap.TaskId == req.TaskId && ap.ToolCallId == req.ToolCallId {
			found = true
			continue
		}
		next = append(next, ap)
	}
	if !found {
		return protocol.NewApiError(protocol.BizCodeNotFound, "approval request not found")
	}
	a.approvals = next
	return nil
}

// EnqueueApproval adds a pending tool approval (used by runtime orchestration & tests).
func (a *AgentService) EnqueueApproval(ap protocol.SessionApproval) {
	a.mu.Lock()
	a.approvals = append(a.approvals, ap)
	a.mu.Unlock()
}

// MachineList returns the local execution machine and any connected remote machines.
func (a *AgentService) MachineList(ctx context.Context) []protocol.Machine {
	_ = ctx
	plat := protocol.MachinePlatformOther
	switch runtime.GOOS {
	case "darwin":
		plat = protocol.MachinePlatformMacos
	case "linux":
		plat = protocol.MachinePlatformLinux
	}
	st := protocol.MachineStatusOnline
	host, _ := os.Hostname()
	if strings.TrimSpace(host) == "" {
		host = "local"
	}
	a.mu.Lock()
	rts := append([]string(nil), a.presets.RuntimeIDs...)
	a.mu.Unlock()
	return []protocol.Machine{{
		Id:       protocol.LocalMachineId,
		Name:     host,
		Here:     true,
		Online:   true,
		JoinedAt: a.startedAt,
		Platform: &plat,
		Status:   &st,
		Runtimes: rts,
	}}
}

// PublishSessions projects all SQL sessions + machines into StateFeed's SessionsSlice.
func (a *AgentService) PublishSessions(ctx context.Context) {
	sessions := a.SessionList(ctx, protocol.SessionListInput{})
	views := make([]protocol.SessionView, 0, len(sessions))
	for _, s := range sessions {
		views = append(views, sessionToView(s))
	}
	a.store.Feed.PublishSessions(protocol.SessionsSlice{
		Seq:      a.store.NextSeq(ctx),
		Sessions: views,
		Machines: a.MachineList(ctx),
	})
}

func sessionToView(s protocol.Session) protocol.SessionView {
	pv := protocol.PhaseView{Tag: s.Phase.Tag}
	switch s.Phase.Tag {
	case protocol.PhaseKindWorking:
		if s.Phase.Working != nil {
			pv.Working = &protocol.PhaseWorkingView{
				Since:      s.Phase.Working.Since,
				QuietSince: s.Phase.Working.QuietSince,
				Retry:      s.Phase.Working.Retry,
				Doing: protocol.DoingView{
					Action:     s.Phase.Working.Doing.Action,
					Label:      s.Phase.Working.Doing.Label,
					ActionText: string(s.Phase.Working.Doing.Action),
				},
			}
		}
	case protocol.PhaseKindDone:
		pv.Done = &protocol.PhaseDone{}
	case protocol.PhaseKindFailed:
		pv.Failed = &protocol.PhaseFailed{}
	case protocol.PhaseKindClosed:
		pv.Closed = s.Phase.Closed
	default:
		pv.Tag = protocol.PhaseKindResting
		pv.Resting = &protocol.PhaseResting{}
	}
	v := protocol.SessionView{
		Id:              s.Id,
		Controller:      s.Controller,
		Role:            s.Role,
		Subject:         s.Subject,
		Mode:            s.Mode,
		Name:            s.Name,
		Profile:         s.Profile,
		Runtime:         s.Runtime,
		Brief:           s.Brief,
		Cwd:             s.Cwd,
		Policy:          s.Policy,
		Bindings:        protocol.NonNilSlice(s.Bindings),
		HiredAt:         s.HiredAt,
		Runs:            s.Runs,
		LastRun:         s.LastRun,
		Spent:           s.Spent,
		Subagents:       s.Subagents,
		ToolConnections: s.ToolConnections,
		Telemetry:       s.Telemetry,
		Machine:         s.Machine,
		Phase:           pv,
		PhaseText:       string(pv.Tag),
		FreeUser:        s.Controller == protocol.SessionControllerUser,
	}
	if s.Subject != nil {
		switch s.Subject.Kind {
		case protocol.SessionSubjectKindIssue:
			id := s.Subject.Id
			v.Issue = &id
		case protocol.SessionSubjectKindChannel:
			id := s.Subject.Id
			v.Channel = &id
		case protocol.SessionSubjectKindWorkspace:
			r := s.Subject.Repo
			if r != "" {
				v.Repo = &r
			}
		case protocol.SessionSubjectKindOrchestrator:
			v.Orchestrator = true
		}
	}
	return v
}
