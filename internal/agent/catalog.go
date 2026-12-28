package agent

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	"cmp"
	"slices"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/x/frontmatter"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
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
		if ag.Code != "" {
			installedByTpl[ag.Code] = append(installedByTpl[ag.Code], ag.Id)
		} else {
			installedByTpl[ag.Id] = append(installedByTpl[ag.Id], ag.Id)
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
		id = xid.Prefixed(tpl.Id)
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
	}
	normalizeAgentDefaults(&ag)
	if err := a.saveAgentLocked(ag); err != nil {
		return protocol.Agent{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.bumpDomain(protocol.StampAgents)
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
	if header, rest, ok := frontmatter.Split(raw); ok {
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
	slices.SortFunc(out, func(a, b protocol.Skill) int { return cmp.Compare(a.Id, b.Id) })
	return out
}

// SkillCreate creates a new custom skill.
func (a *Service) SkillCreate(ctx context.Context, req protocol.Skill) (protocol.Skill, *protocol.ApiError) {
	_ = ctx
	id := strings.TrimSpace(req.Id)
	if id == "" {
		id = xid.Prefixed("skill")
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
	a.bumpDomain(protocol.StampSkills)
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
	a.bumpDomain(protocol.StampSkills)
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
	a.bumpDomain(protocol.StampSkills)
	return nil
}

// --- Runtimes & Host MCP Inventory ---

func (a *Service) runtimeSettingsForLocked(id string) protocol.RuntimeSettings {
	norm := NormalizeRuntimeAlias(id)
	settings := loadRuntimePresets("zh").DefaultSettings
	if saved, ok := a.runtimeSettings[norm]; ok {
		settings = saved
	}
	if settings.Env == nil {
		settings.Env = map[string]string{}
	}
	return settings
}

func (a *Service) runtimeInfoFor(id string, settings protocol.RuntimeSettings, rt RuntimePort) protocol.RuntimeInfo {
	id = NormalizeRuntimeAlias(id)
	if settings.Env == nil {
		settings.Env = map[string]string{}
	}
	if rt != nil {
		if cached, ok := rt.CachedRuntimeInfo(id, settings); ok {
			if cached.CheckedAt == 0 {
				cached.CheckedAt = a.nowMS()
			}
			return cached
		}
	}
	inst := protocol.NewInstallationNotFound()
	if id == orchestratorRuntimeID {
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
		Preset:       presetOf(id, "zh"),
		Support:      supportOf(id, "zh"),
		Installation: inst,
		Settings:     settings,
		CheckedAt:    a.nowMS(),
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
	_ = ctx
	a.triggerRuntimeProbe()

	presets := loadRuntimePresets("zh")
	a.mu.Lock()
	rt := a.runtime
	settingsSnap := a.snapshotRuntimeSettingsLocked()
	a.mu.Unlock()

	out := make([]protocol.RuntimeInfo, 0, len(presets.RuntimeIDs))
	for _, id := range presets.RuntimeIDs {
		settings := presets.DefaultSettings
		if saved, ok := settingsSnap[NormalizeRuntimeAlias(id)]; ok {
			settings = saved
		}
		out = append(out, a.runtimeInfoFor(id, settings, rt))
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
	rt := a.runtime
	settings := a.runtimeSettingsForLocked(normID)
	a.mu.Unlock()

	if rt != nil {
		_, _ = rt.ProbeRuntime(ctx, normID, settings, true)
	}

	a.bumpDomain(protocol.StampRuntimes)
	return a.runtimeInfoFor(normID, settings, rt), nil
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
	rt := a.runtime
	a.mu.Unlock()

	if rt != nil {
		rt.InvalidateRuntimeProbe(normID)
		_, _ = rt.ProbeRuntime(ctx, normID, nextSettings, true)
	}

	return a.runtimeInfoFor(normID, nextSettings, rt), nil
}

// --- Memories (SQL-backed via store.MemoryRepo + rules.go / gse.go) ---

const maxMemoryChars = 300

func memoryProtocolToRuleRow(m protocol.Memory) memoryRow {
	ak := actorKindBot
	if m.Author == protocol.ActorKindUser {
		ak = actorKindUser
	}
	return memoryRow{
		ID:         m.Id,
		Agent:      m.Agent,
		Kind:       memoryKind(m.Kind),
		Text:       m.Text,
		Author:     ak,
		Repo:       m.Repo,
		Session:    m.Session,
		At:         m.At,
		Recalled:   m.Recalled,
		RecalledAt: m.RecalledAt,
		Fading:     m.Fading,
		Source:     m.Source,
		Scope:      m.Scope,
		Title:      m.Title,
		Importance: m.Importance,
		ReplacedBy: m.ReplacedBy,
	}
}

func memoryProtocolSliceToRuleRows(items []protocol.Memory) []memoryRow {
	rows := make([]memoryRow, len(items))
	for i, m := range items {
		rows[i] = memoryProtocolToRuleRow(m)
	}
	return rows
}

// MemoryList returns active memories for an agent from store.MemoryRepo.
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

// MemoryRecall computes a bounded recall preview for an agent using rules.go ranking and records recall hits.
func (a *Service) MemoryRecall(ctx context.Context, req protocol.MemoryRecallInput) (protocol.RecallPreview, *protocol.ApiError) {
	items, err := a.memoryRepo.List(ctx, req.Agent)
	if err != nil {
		return protocol.RecallPreview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	repoStr := ""
	if req.Repo != nil {
		repoStr = strings.TrimSpace(*req.Repo)
	}
	queryText := ""
	if req.Text != nil {
		queryText = strings.TrimSpace(*req.Text)
	}
	matches := make(map[string]float64)
	if queryText != "" {
		if hits, sErr := a.memoryRepo.Search(ctx, req.Agent, queryText, 50); sErr == nil {
			for i, h := range hits {
				matches[h.Id] = max(float64(len(hits)-i)*0.5, 1.0)
			}
		}
	}
	rows := memoryProtocolSliceToRuleRows(items)
	cue := &intCue{
		Repo:    repoStr,
		Text:    queryText,
		Now:     a.nowMS(),
		Matches: matches,
	}
	picked := make([]memoryRow, 0, recallCount)
	seen := make(map[string]bool)
	for i := range rows {
		if rows[i].Kind == memoryKindProfile && rows[i].ReplacedBy == nil {
			picked = append(picked, rows[i])
			seen[rows[i].ID] = true
		}
	}
	for _, r := range pick(rows, cue) {
		if !seen[r.ID] {
			picked = append(picked, r)
			seen[r.ID] = true
		}
	}
	lines := make([]string, 0, len(picked))
	recalledIDs := make([]string, 0, len(picked))
	var chars int64
	for i := range picked {
		line := lineOf(&picked[i], repoStr)
		if chars+int64(utf16Len(line)) > recallChars && len(lines) > 0 {
			break
		}
		lines = append(lines, line)
		recalledIDs = append(recalledIDs, picked[i].ID)
		chars += int64(utf16Len(line))
	}
	if len(recalledIDs) > 0 {
		_, _ = a.memoryRepo.RecordRecalled(ctx, recalledIDs, a.nowMS())
	}
	return protocol.RecallPreview{
		Lines: lines,
		Chars: chars,
		Limit: recallChars,
	}, nil
}

// MemoryCreate scrubs secrets, clips length, deduplicates via 0.8 Jaccard similarity (protecting
// user-authored memories from bot overwrites), and enforces the memoryKeep eviction budget.
func (a *Service) MemoryCreate(ctx context.Context, req protocol.MemoryCreateInput) (protocol.Memory, *protocol.ApiError) {
	cleaned := clip(redact(strings.TrimSpace(req.Text)), maxMemoryChars)
	agentID := strings.TrimSpace(req.Agent)
	if agentID == "" || cleaned == "" {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "agent and memory text are required")
	}
	var titlePtr *string
	if req.Title != nil {
		if t := clip(redact(strings.TrimSpace(*req.Title)), 120); t != "" {
			titlePtr = &t
		}
	}
	kind := protocol.MemoryKindNote
	if req.Kind != nil && *req.Kind != "" {
		kind = *req.Kind
	}
	scope := "agent"
	if req.Scope != nil && strings.TrimSpace(*req.Scope) != "" {
		switch strings.TrimSpace(*req.Scope) {
		case "agent", "repo", "farm":
			scope = strings.TrimSpace(*req.Scope)
		}
	} else if req.Repo != nil && strings.TrimSpace(*req.Repo) != "" {
		scope = "repo"
	}
	importance := int64(1)
	if req.Importance != nil {
		importance = *req.Importance
	}
	now := a.nowMS()
	id := xid.Prefixed("mem")
	author := protocol.ActorKindUser
	if a.actorKindOf != nil {
		if k := a.actorKindOf(ctx); k != "" {
			author = k
		}
	}
	entry := store.NewMemory{
		ID:         id,
		Agent:      agentID,
		Kind:       kind,
		Scope:      scope,
		Title:      titlePtr,
		Body:       cleaned,
		Repo:       req.Repo,
		Author:     author,
		Importance: importance,
		CreatedAt:  now,
	}
	overlaps := func(existing protocol.Memory) bool {
		if existing.Author == protocol.ActorKindUser && author != protocol.ActorKindUser {
			return false
		}
		return isSimilar(existing.Text, cleaned)
	}
	if _, err := a.memoryRepo.InsertSuperseding(ctx, entry, overlaps); err != nil {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if active, err := a.memoryRepo.List(ctx, agentID); err == nil && len(active) > memoryKeep {
		for _, evictID := range nextForgotten(memoryProtocolSliceToRuleRows(active), 0) {
			if evictID != id {
				_, _ = a.memoryRepo.Delete(ctx, agentID, evictID)
			}
		}
	}
	created, err := a.memoryRepo.Get(ctx, id)
	if err != nil || created == nil {
		return protocol.Memory{}, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load created memory")
	}
	return *created, nil
}

// MemorySearch searches SQL-persisted memories using FTS5 candidates ranked by rules.go/gse.go.
func (a *Service) MemorySearch(ctx context.Context, req protocol.MemorySearchInput) (protocol.MemorySearch, *protocol.ApiError) {
	query := ""
	if req.Text != nil {
		query = strings.TrimSpace(*req.Text)
	}
	var items []protocol.Memory
	var err error
	if req.Agent != nil && strings.TrimSpace(*req.Agent) != "" {
		items, err = a.memoryRepo.List(ctx, strings.TrimSpace(*req.Agent))
	} else {
		items, err = a.memoryRepo.ListAllActive(ctx)
	}
	if err != nil {
		return protocol.MemorySearch{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	matches := make(map[string]float64)
	if query != "" && req.Agent != nil && strings.TrimSpace(*req.Agent) != "" {
		if ftsHits, fErr := a.memoryRepo.Search(ctx, strings.TrimSpace(*req.Agent), query, 50); fErr == nil {
			for i, h := range ftsHits {
				matches[h.Id] = max(float64(len(ftsHits)-i)*0.5, 1.0)
			}
		}
	}
	repoFilter := ""
	if req.Repo != nil {
		repoFilter = strings.TrimSpace(*req.Repo)
	}
	byID := make(map[string]protocol.Memory, len(items))
	for _, m := range items {
		byID[m.Id] = m
	}
	scored := search(memoryProtocolSliceToRuleRows(items), repoFilter, query, nil, 50, matches)
	found := make([]protocol.MemoryFound, 0, len(scored))
	for _, s := range scored {
		m := byID[s.Memory.ID]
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
			Score:      protocol.JsNumber(max(s.Score, 0.1)),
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
