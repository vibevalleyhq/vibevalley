package agent

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

func (a *Service) TemplateList(ctx context.Context) []protocol.AgentTemplate {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.templateListLocked()
}

func (a *Service) templateListLocked() []protocol.AgentTemplate {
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

func (a *Service) findTemplateLocked(id string) (protocol.AgentTemplate, bool) {
	for _, tpl := range a.templateListLocked() {
		if tpl.Id == id {
			return tpl, true
		}
	}
	return protocol.AgentTemplate{}, false
}

// TemplateInstall creates an agent profile from a template.
func (a *Service) TemplateInstall(ctx context.Context, req protocol.AgentTemplateInstallInput) (protocol.Agent, *protocol.ApiError) {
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
		id = core.PrefixedID(tpl.Id)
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

// --- Skills ---

type skillDocFrontMatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

func parseSkillDocument(id string, raw string, builtIn bool) protocol.Skill {
	name := id
	desc := ""
	body := raw
	if header, rest, ok := core.SplitFrontMatter(raw); ok {
		body = strings.TrimLeft(rest, "\r\n")
		var fm skillDocFrontMatter
		if err := yaml.Unmarshal([]byte(header), &fm); err == nil {
			if n := strings.TrimSpace(fm.Name); n != "" {
				name = n
			}
			desc = strings.TrimSpace(fm.Description)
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
	rawYAML, err := yaml.Marshal(skillDocFrontMatter{
		Name:        s.Name,
		Description: s.Description,
	})
	if err != nil {
		rawYAML = []byte("name: \"\"\ndescription: \"\"\n")
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.Write(rawYAML)
	if len(rawYAML) > 0 && rawYAML[len(rawYAML)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.WriteString("---\n\n")
	b.WriteString(s.Body)
	if !strings.HasSuffix(s.Body, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

// SkillList returns built-in embedded skills merged with custom skills stored on disk.
func (a *Service) SkillList(ctx context.Context) []protocol.Skill {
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
func (a *Service) SkillCreate(ctx context.Context, req protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	_ = ctx
	id := strings.TrimSpace(req.Id)
	if id == "" {
		id = core.PrefixedID("skill")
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
func (a *Service) SkillUpdate(ctx context.Context, req protocol.Skill) (protocol.Skill, *protocol.ApiError) {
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
func (a *Service) SkillDelete(ctx context.Context, id string) *protocol.ApiError {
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

func (a *Service) runtimeInfoLocked(id string) protocol.RuntimeInfo {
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
	var quota *protocol.RuntimeQuota
	var stop string
	checkedAt := a.nowMS()
	if probed, ok := a.probeCache[id]; ok && a.fakeRuntime == nil {
		inst = probed.Installation
		models = probed.Models
		usage = probed.Usage
		quota = probed.Quota
		stop = probed.Stop
		if probed.CheckedAt > 0 {
			checkedAt = probed.CheckedAt
		}
	} else if id == "vivian" || a.fakeRuntime != nil {
		ver := a.version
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
		Quota:        quota,
		Stop:         stop,
		Settings:     settings,
		CheckedAt:    checkedAt,
	}
}

func (a *Service) snapshotRuntimeSettingsLocked() map[string]protocol.RuntimeSettings {
	out := make(map[string]protocol.RuntimeSettings, len(a.runtimeSettings))
	maps.Copy(out, a.runtimeSettings)
	return out
}

// RuntimeList returns status and settings for all known agent runtimes immediately.
// On first call with a live runtime bridge, external CLI probing runs asynchronously in
// store.Tasks so callers (e.g. desktop UI bootstrap) never block on slow subprocess probes.
func (a *Service) RuntimeList(ctx context.Context) []protocol.RuntimeInfo {
	a.triggerRuntimeProbe()

	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]protocol.RuntimeInfo, 0, len(a.presets.RuntimeIDs))
	for _, id := range a.presets.RuntimeIDs {
		out = append(out, a.runtimeInfoLocked(id))
	}
	return out
}

// RuntimeRefresh refreshes and returns runtime info for a single runtime id.
func (a *Service) RuntimeRefresh(ctx context.Context, id string) (protocol.RuntimeInfo, *protocol.ApiError) {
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
func (a *Service) RuntimeSettingUpdate(ctx context.Context, req protocol.RuntimeSettingUpdateInput) (protocol.RuntimeInfo, *protocol.ApiError) {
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
	snapshot := a.snapshotRuntimeSettingsLocked()
	snapshot[normID] = nextSettings
	if err := a.saveRuntimeSettingsLocked(snapshot); err != nil {
		a.mu.Unlock()
		return protocol.RuntimeInfo{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.runtimeSettings = snapshot
	delete(a.probeCache, normID)
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()

	if live != nil && fake == nil {
		if info, ok := live.ProbeRuntime(ctx, normID, nextSettings, true); ok {
			a.mu.Lock()
			a.probeCache[normID] = info
			a.mu.Unlock()
		}
	}

	a.notifySlices(ctx, protocol.SliceMaskSessions)
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runtimeInfoLocked(normID), nil
}

// --- Memories (SQL-backed via store.SQL.Memory) ---

// MemoryList returns active memories for an agent from store.MemoryService.
func (a *Service) MemoryList(ctx context.Context, req protocol.MemoryListInput) (protocol.MemoryList, *protocol.ApiError) {
	items, err := a.memoryRepo.List(ctx, req.Agent)
	if err != nil {
		return protocol.MemoryList{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.MemoryList{
		Memories: protocol.NonNilSlice(items),
		Sources:  []protocol.MemorySourceInfo{},
	}, nil
}

// MemoryRecall computes a bounded recall preview for an agent and records recall hits.
func (a *Service) MemoryRecall(ctx context.Context, req protocol.MemoryRecallInput) (protocol.RecallPreview, *protocol.ApiError) {
	items, err := a.memoryRepo.List(ctx, req.Agent)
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
		_, _ = a.memoryRepo.RecordRecalled(ctx, recalledIDs, a.nowMS())
	}
	return protocol.RecallPreview{
		Lines: lines,
		Chars: chars,
		Limit: charLimit,
	}, nil
}

// MemoryCreate inserts a new memory into store.MemoryService.
func (a *Service) MemoryCreate(ctx context.Context, req protocol.MemoryCreateInput) (protocol.Memory, *protocol.ApiError) {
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
	now := a.nowMS()
	id := core.PrefixedID("mem")
	entry := store.NewMemory{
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
	if _, err := a.memoryRepo.InsertSuperseding(ctx, entry, nil); err != nil {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	created, err := a.memoryRepo.Get(ctx, id)
	if err != nil || created == nil {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load created memory")
	}
	return *created, nil
}

// MemorySearch searches SQL-persisted memories.
func (a *Service) MemorySearch(ctx context.Context, req protocol.MemorySearchInput) (protocol.MemorySearch, *protocol.ApiError) {
	query := ""
	if req.Text != nil {
		query = strings.TrimSpace(*req.Text)
	}
	var items []protocol.Memory
	var err error
	if req.Agent != nil && strings.TrimSpace(*req.Agent) != "" {
		if query != "" {
			items, err = a.memoryRepo.Search(ctx, strings.TrimSpace(*req.Agent), query, 50)
		} else {
			items, err = a.memoryRepo.List(ctx, strings.TrimSpace(*req.Agent))
		}
	} else {
		items, err = a.memoryRepo.ListAllActive(ctx)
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
func (a *Service) MemoryDelete(ctx context.Context, req protocol.MemoryDeleteInput) *protocol.ApiError {
	n, err := a.memoryRepo.Delete(ctx, req.Agent, req.Memory)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if n == 0 {
		return protocol.NewApiError(protocol.BizCodeMemoryNotFound, "memory not found")
	}
	return nil
}

// MemoryPreviewDelete describes what deleting a memory will do.
func (a *Service) MemoryPreviewDelete(ctx context.Context, req protocol.MemoryDeleteInput) (protocol.Preview, *protocol.ApiError) {
	m, err := a.memoryRepo.Get(ctx, req.Memory)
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

func (a *Service) resolveRuntimeLifecycleContext(id string) (normID string, live LiveRuntimePort, hasFake bool, settings protocol.RuntimeSettings) {
	normID = NormalizeRuntimeAlias(id)
	a.mu.Lock()
	live = a.liveRuntime
	hasFake = a.fakeRuntime != nil
	settings = a.presets.DefaultSettings
	if saved, ok := a.runtimeSettings[normID]; ok {
		settings = saved
	}
	a.mu.Unlock()
	return normID, live, hasFake, settings
}

func (a *Service) refreshProbeAfterLifecycle(ctx context.Context, normID string, live LiveRuntimePort, settings protocol.RuntimeSettings) *protocol.RuntimeInfo {
	if live != nil {
		if info, ok := live.ProbeRuntime(ctx, normID, settings, true); ok {
			a.mu.Lock()
			a.probeCache[normID] = info
			a.mu.Unlock()
		}
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	a.mu.Lock()
	rt := a.runtimeInfoLocked(normID)
	a.mu.Unlock()
	return &rt
}

// RuntimeInstall invokes OAR's official vendor installer for id and refreshes its runtime info.
func (a *Service) RuntimeInstall(ctx context.Context, id string) (protocol.RuntimeInstallResult, *protocol.ApiError) {
	if strings.TrimSpace(id) == "" {
		return protocol.RuntimeInstallResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, live, hasFake, settings := a.resolveRuntimeLifecycleContext(id)
	if live == nil || hasFake {
		return protocol.RuntimeInstallResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime installer is unavailable in this server mode",
		}, nil
	}
	res := live.InstallRuntime(ctx, normID, settings)
	if res.Kind == "installed" || res.Kind == "already_installed" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, live, settings)
	}
	return res, nil
}

// RuntimeUpgrade invokes OAR's native CLI upgrade command for id and refreshes its runtime info.
func (a *Service) RuntimeUpgrade(ctx context.Context, id string) (protocol.RuntimeUpgradeResult, *protocol.ApiError) {
	if strings.TrimSpace(id) == "" {
		return protocol.RuntimeUpgradeResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, live, hasFake, settings := a.resolveRuntimeLifecycleContext(id)
	if live == nil || hasFake {
		return protocol.RuntimeUpgradeResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime upgrader is unavailable in this server mode",
		}, nil
	}
	res := live.UpgradeRuntime(ctx, normID, settings)
	if res.Kind == "upgraded" || res.Kind == "current" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, live, settings)
	}
	return res, nil
}

// RuntimeAuthLogin manages OAR's headless CLI login flow (start / status / submit_code / cancel).
func (a *Service) RuntimeAuthLogin(ctx context.Context, req protocol.RuntimeAuthLoginInput) (protocol.RuntimeAuthLoginResult, *protocol.ApiError) {
	if strings.TrimSpace(req.Id) == "" {
		return protocol.RuntimeAuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, live, hasFake, settings := a.resolveRuntimeLifecycleContext(req.Id)
	if live == nil || hasFake {
		return protocol.RuntimeAuthLoginResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime authentication is unavailable in this server mode",
		}, nil
	}
	req.Id = normID
	res := live.AuthLoginRuntime(ctx, req, settings, func(settledID string, loggedIn bool) {
		if !loggedIn {
			return
		}
		probeCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		_ = a.refreshProbeAfterLifecycle(probeCtx, settledID, live, settings)
	})
	if res.Kind == "logged_in" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, live, settings)
	}
	return res, nil
}

// RuntimeAuthLogout signs out of a runtime's native CLI and refreshes its runtime info.
func (a *Service) RuntimeAuthLogout(ctx context.Context, id string) (protocol.RuntimeAuthLogoutResult, *protocol.ApiError) {
	if strings.TrimSpace(id) == "" {
		return protocol.RuntimeAuthLogoutResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, live, hasFake, settings := a.resolveRuntimeLifecycleContext(id)
	if live == nil || hasFake {
		return protocol.RuntimeAuthLogoutResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime authentication is unavailable in this server mode",
		}, nil
	}
	res := live.AuthLogoutRuntime(ctx, normID, settings)
	if res.Kind == "logged_out" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, live, settings)
	}
	return res, nil
}
