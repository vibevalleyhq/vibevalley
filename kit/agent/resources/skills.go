package resources

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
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

// FrontMatter parses simple YAML `key: value` front matter lines (including quotes and folded `>`/`|` blocks).
func FrontMatter(text string) map[string]string {
	out := make(map[string]string)
	rest, ok := stripFrontMatterHeader(text)
	if !ok {
		return out
	}
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return out
	}
	lines := splitLinesCompat(rest[:end])
	i := 0
	for i < len(lines) {
		line := lines[i]
		i++
		key, val, hasColon := strings.Cut(line, ":")
		if !hasColon {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" || startsWithWhitespace(line) {
			continue
		}
		value := strings.TrimSpace(val)
		if value == ">" || value == "|" || value == ">-" || value == "|-" {
			folded := strings.HasPrefix(value, ">")
			var block []string
			for i < len(lines) && startsWithWhitespace(lines[i]) && strings.TrimSpace(lines[i]) != "" {
				block = append(block, strings.TrimSpace(lines[i]))
				i++
			}
			sep := "\n"
			if folded {
				sep = " "
			}
			value = strings.Join(block, sep)
		}
		for _, q := range []byte{'"', '\''} {
			if len(value) >= 2 && value[0] == q && value[len(value)-1] == q {
				value = value[1 : len(value)-1]
			}
		}
		out[key] = value
	}
	return out
}

// SkillBody returns the markdown body after YAML front matter, trimmed.
func SkillBody(text string) string {
	rest, ok := stripFrontMatterHeader(text)
	if !ok {
		return strings.TrimSpace(text)
	}
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return strings.TrimSpace(text)
	}
	after := rest[end+4:]
	after = strings.TrimLeft(after, "\r\n")
	return strings.TrimSpace(after)
}

func stripFrontMatterHeader(text string) (string, bool) {
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		return rest, true
	}
	if rest, ok := strings.CutPrefix(text, "---\r\n"); ok {
		return rest, true
	}
	return "", false
}

func startsWithWhitespace(s string) bool {
	for _, r := range s {
		return unicode.IsSpace(r)
	}
	return false
}

func splitLinesCompat(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.TrimSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\r")
	raw := strings.Split(text, "\n")
	for i := range raw {
		raw[i] = strings.TrimSuffix(raw[i], "\r")
	}
	return raw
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
	p := prompts.Get().Skills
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
		msg := prompts.Render(p.NotFound,
			prompts.Var{Key: "name", Value: name},
			prompts.Var{Key: "list", Value: list},
		)
		return "", core.NewToolNotFoundError(msg)
	}

	var text string
	if skill.Content != nil {
		text = *skill.Content
	} else {
		raw, err := os.ReadFile(skill.Path)
		if err != nil {
			msg := prompts.Render(p.Unreadable, prompts.Var{Key: "path", Value: skill.Path})
			return "", core.WrapToolError(core.ToolErrExecution, msg, err)
		}
		text = string(raw)
	}

	body := SkillBody(text)
	return prompts.Render(p.Loaded,
		prompts.Var{Key: "name", Value: skill.Name},
		prompts.Var{Key: "path", Value: skill.Path},
		prompts.Var{Key: "body", Value: body},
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

// LoadSkill implements both core.TypedTool[LoadSkillArgs, LoadSkillDetails] and core.Tool.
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
	return prompts.Get().Skills.LoadDescription
}

func (l *LoadSkill) Replay() core.ReplayPolicy {
	return core.ReplaySafe
}

func (l *LoadSkill) ExecuteTyped(ctx context.Context, args LoadSkillArgs, tctx *core.ToolContext) (core.TypedToolOutput[LoadSkillDetails], error) {
	if (ctx != nil && ctx.Err() != nil) || (tctx != nil && tctx.IsCancelled()) {
		return core.TypedToolOutput[LoadSkillDetails]{}, core.NewToolCancelledError()
	}
	if strings.TrimSpace(args.Name) == "" {
		return core.TypedToolOutput[LoadSkillDetails]{}, core.NewToolInvalidInputError("invalid arguments for `load_skill`: name is required")
	}

	var skills []SkillInfo
	if l.Skills != nil {
		skills = l.Skills()
	}
	text, err := ReadSkill(skills, args.Name)
	if err != nil {
		return core.TypedToolOutput[LoadSkillDetails]{}, err
	}
	matched := FindSkill(skills, args.Name)
	name := args.Name
	path := ""
	if matched != nil {
		name = matched.Name
		path = matched.Path
	}
	return core.TypedOKWith(text, LoadSkillDetails{
		Name: name,
		Path: path,
	}), nil
}

// core.Tool interface implementation on *LoadSkill.

func (l *LoadSkill) Spec() ai.ToolSpec {
	return core.TypedSpec(l)
}

func (l *LoadSkill) IsMCP() bool {
	return false
}

func (l *LoadSkill) ReplaySafe() bool {
	return l.Replay() == core.ReplaySafe
}

func (l *LoadSkill) Execute(ctx context.Context, args json.RawMessage, tctx *core.ToolContext) core.ToolOutput {
	return core.TypedExecute(ctx, l, args, tctx)
}

var (
	_ core.TypedTool[LoadSkillArgs, LoadSkillDetails] = (*LoadSkill)(nil)
	_ core.Tool                                       = (*LoadSkill)(nil)
)
