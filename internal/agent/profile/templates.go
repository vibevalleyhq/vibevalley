package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

var templateFiles = [...]string{"agent.json", "agent.en.json", "persona.md", "persona.en.md"}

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

func (p *ProfileStore) Skills() []protocol.Skill {
	out := BuiltInSkills(p.locale)
	out = append(out, p.stored.Load().clone().UserSkills...)
	return out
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
