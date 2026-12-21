package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	pkgcore "vibevalley.dev/vibevalley/pkg/core"
)

// SkillInfo describes a discovered or inline agent skill.
type SkillInfo struct {
	ID          string
	Name        string
	Description string
	Path        string
	Content     *string
}

// InlineSkill creates an in-memory SkillInfo backed by embedded markdown instead of a file on disk.
func InlineSkill(id, name, description, path, content string) SkillInfo {
	c := content
	return SkillInfo{
		ID:          id,
		Name:        name,
		Description: description,
		Path:        path,
		Content:     &c,
	}
}

// DefaultSkillDirs returns the standard skill search directories for cwd.
func DefaultSkillDirs(cwd string) []string {
	home := strings.TrimSpace(os.Getenv("HOME"))
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	return []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".claude", "skills"),
		filepath.Join(cwd, ".agents", "skills"),
	}
}

// FrontMatter parses YAML front matter lines using goccy/go-yaml.
func FrontMatter(text string) map[string]string {
	header, _, ok := pkgcore.SplitFrontMatter(text)
	if !ok {
		return make(map[string]string)
	}
	return pkgcore.ParseFrontMatterMap(header)
}

// SkillBody returns the markdown body after YAML front matter, trimmed.
func SkillBody(text string) string {
	_, body, ok := pkgcore.SplitFrontMatter(text)
	if !ok {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(body)
}

// ScanSkills scans dirs for `<folder>/SKILL.md` entries.
// The first occurrence of a skill name wins; unreadable folders and files are skipped.
func ScanSkills(dirs []string) []SkillInfo {
	var found []SkillInfo
	seenNames := make(map[string]struct{})

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var subdirs []string
		for _, entry := range entries {
			subPath := filepath.Join(dir, entry.Name())
			info, statErr := os.Stat(subPath)
			if statErr != nil || !info.IsDir() {
				continue
			}
			subdirs = append(subdirs, subPath)
		}
		slices.Sort(subdirs)

		for _, sub := range subdirs {
			skillPath := filepath.Join(sub, "SKILL.md")
			raw, readErr := os.ReadFile(skillPath)
			if readErr != nil {
				continue
			}
			text := string(raw)
			fm := FrontMatter(text)
			folder := filepath.Base(sub)
			name := strings.TrimSpace(fm["name"])
			if name == "" {
				name = folder
			}
			if _, exists := seenNames[name]; exists {
				continue
			}
			seenNames[name] = struct{}{}
			found = append(found, SkillInfo{
				ID:          folder,
				Name:        name,
				Description: fm["description"],
				Path:        skillPath,
				Content:     nil,
			})
		}
	}

	slices.SortFunc(found, func(a, b SkillInfo) int {
		al := strings.ToLower(a.Name)
		bl := strings.ToLower(b.Name)
		if al != bl {
			return strings.Compare(al, bl)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return found
}

// SkillIndex formats skills as bullet lines for the system prompt skill section.
func SkillIndex(skills []SkillInfo, max int) string {
	lines := make([]string, 0, len(skills))
	for _, s := range skills {
		runes := []rune(s.Description)
		desc := s.Description
		if max >= 0 && len(runes) > max {
			desc = string(runes[:max]) + "…"
		}
		lines = append(lines, "- "+s.Name+"："+desc)
	}
	return strings.Join(lines, "\n")
}

// FindSkill resolves a skill by exact name, exact ID, or ASCII case-insensitive name/ID.
func FindSkill(skills []SkillInfo, key string) *SkillInfo {
	trimmed := strings.TrimSpace(key)
	for i := range skills {
		if skills[i].Name == trimmed {
			return &skills[i]
		}
	}
	for i := range skills {
		if skills[i].ID != "" && skills[i].ID == trimmed {
			return &skills[i]
		}
	}
	for i := range skills {
		if strings.EqualFold(skills[i].Name, trimmed) || (skills[i].ID != "" && strings.EqualFold(skills[i].ID, trimmed)) {
			return &skills[i]
		}
	}
	return nil
}

// ReadSkill loads and renders the full markdown body of a named skill.
func ReadSkill(skills []SkillInfo, name string) (string, error) {
	p := Prompts().Skills
	skill := FindSkill(skills, name)
	if skill == nil {
		known := make([]string, len(skills))
		for i, s := range skills {
			known[i] = s.Name
		}
		list := p.None
		if len(known) > 0 {
			list = strings.Join(known, p.ListSep)
		}
		msg := RenderPrompt(p.NotFound,
			PromptVar{Key: "name", Value: name},
			PromptVar{Key: "list", Value: list},
		)
		return "", tools.NewToolNotFoundError(msg)
	}

	var text string
	if skill.Content != nil {
		text = *skill.Content
	} else {
		raw, err := os.ReadFile(skill.Path)
		if err != nil {
			msg := RenderPrompt(p.Unreadable, PromptVar{Key: "path", Value: skill.Path})
			return "", tools.WrapToolError(tools.ToolErrExecution, msg, err)
		}
		text = string(raw)
	}

	body := SkillBody(text)
	return RenderPrompt(p.Loaded,
		PromptVar{Key: "name", Value: skill.Name},
		PromptVar{Key: "path", Value: skill.Path},
		PromptVar{Key: "body", Value: body},
	), nil
}

// LoadSkillArgs are the JSON parameters for the load_skill tool.
type LoadSkillArgs struct {
	Name string `json:"name" desc:"Name of the skill to load."`
}

// LoadSkillDetails carries structured metadata for a load_skill tool call.
type LoadSkillDetails struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// LoadSkill implements both tools.TypedTool[LoadSkillArgs, LoadSkillDetails] and tools.Tool.
type LoadSkill struct {
	Skills func() []SkillInfo
}

// NewLoadSkill constructs a LoadSkill tool backed by the dynamic provider fn.
func NewLoadSkill(fn func() []SkillInfo) *LoadSkill {
	return &LoadSkill{Skills: fn}
}

func (l *LoadSkill) Name() string {
	return "load_skill"
}

func (l *LoadSkill) Description() string {
	return Prompts().Skills.LoadDescription
}

func (l *LoadSkill) Replay() tools.ReplayPolicy {
	return tools.ReplaySafe
}

func (l *LoadSkill) ExecuteTyped(ctx context.Context, args LoadSkillArgs, tctx *tools.ToolContext) (tools.TypedToolOutput[LoadSkillDetails], error) {
	if (ctx != nil && ctx.Err() != nil) || (tctx != nil && tctx.IsCancelled()) {
		return tools.TypedToolOutput[LoadSkillDetails]{}, tools.NewToolCancelledError()
	}
	if strings.TrimSpace(args.Name) == "" {
		return tools.TypedToolOutput[LoadSkillDetails]{}, tools.NewToolInvalidInputError("invalid arguments for `load_skill`: name is required")
	}

	var skills []SkillInfo
	if l.Skills != nil {
		skills = l.Skills()
	}
	text, err := ReadSkill(skills, args.Name)
	if err != nil {
		return tools.TypedToolOutput[LoadSkillDetails]{}, err
	}
	matched := FindSkill(skills, args.Name)
	name := args.Name
	path := ""
	if matched != nil {
		name = matched.Name
		path = matched.Path
	}
	return tools.TypedOKWith(text, LoadSkillDetails{
		Name: name,
		Path: path,
	}), nil
}

// tools.Tool interface implementation on *LoadSkill.

func (l *LoadSkill) Spec() ai.ToolSpec {
	return tools.TypedSpec(l)
}

func (l *LoadSkill) IsMCP() bool {
	return false
}

func (l *LoadSkill) ReplaySafe() bool {
	return l.Replay() == tools.ReplaySafe
}

func (l *LoadSkill) Execute(ctx context.Context, args json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput {
	return tools.TypedExecute(ctx, l, args, tctx)
}

var (
	_ tools.TypedTool[LoadSkillArgs, LoadSkillDetails] = (*LoadSkill)(nil)
	_ tools.Tool                                       = (*LoadSkill)(nil)
)
