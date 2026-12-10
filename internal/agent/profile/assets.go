package profile

import (
	"encoding/json"
	"io/fs"
	"path"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/pkg/core"
)

// Prompts holds the orchestrator & workplace prompt templates loaded from server/agent/prompts.json.
type Prompts struct {
	System    string     `json:"system"`
	Agent     string     `json:"agent"`
	Voice     string     `json:"voice"`
	Env       string     `json:"env"`
	Skills    string     `json:"skills"`
	Memory    string     `json:"memory"`
	Workplace Workplaces `json:"workplace"`
	Talk      string     `json:"talk"`
}

// Workplaces holds issue execution workplace prompt templates.
type Workplaces struct {
	Branch      string `json:"branch"`
	PullRequest string `json:"pullRequest"`
	Folder      string `json:"folder"`
	Draft       string `json:"draft"`
	Answer      string `json:"answer"`
}

// LoadPrompts decodes the embedded orchestrator/workplace prompt templates.
func LoadPrompts() (Prompts, error) {
	return assets.ReadServerJSON[Prompts]("agent/prompts.json")
}

// BuiltInTemplateIDs returns the ordered list of built-in template IDs from agent/templates/index.json.
func BuiltInTemplateIDs() []string {
	ids, err := assets.ReadServerJSON[[]string]("agent/templates/index.json")
	if err != nil {
		return nil
	}
	return ids
}

// ParseSkillFrontMatter parses YAML front matter (`--- ... ---`) at the top of a SKILL.md.
func ParseSkillFrontMatter(text string) (meta map[string]string, body string) {
	header, rawBody, ok := core.SplitFrontMatter(text)
	if !ok {
		return make(map[string]string), strings.TrimSpace(rawBody)
	}
	return core.ParseFrontMatterMap(header), strings.TrimSpace(rawBody)
}

// EmbeddedSkillEntry holds a parsed built-in skill definition.
type EmbeddedSkillEntry struct {
	ID          string
	Name        string
	Description string
	Body        string
}

// ReadBuiltInSkillEntries loads all built-in skills from agent/skills/<id>/SKILL[.en].md.
func ReadBuiltInSkillEntries(locale string) []EmbeddedSkillEntry {
	entries, err := fs.ReadDir(assets.ServerFS(), "agent/skills")
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	en := strings.EqualFold(locale, "en")
	out := make([]EmbeddedSkillEntry, 0, len(ids))
	for _, id := range ids {
		var raw []byte
		var readErr error
		if en {
			raw, readErr = assets.ReadServerFile(path.Join("agent/skills", id, "SKILL.en.md"))
		}
		if readErr != nil || len(raw) == 0 {
			raw, readErr = assets.ReadServerFile(path.Join("agent/skills", id, "SKILL.md"))
		}
		if readErr != nil {
			continue
		}
		meta, body := ParseSkillFrontMatter(string(raw))
		name := meta["name"]
		if name == "" {
			name = id
		}
		out = append(out, EmbeddedSkillEntry{
			ID:          id,
			Name:        name,
			Description: meta["description"],
			Body:        body,
		})
	}
	return out
}

// ReadEmbeddedAsset reads a file relative to server/agent/ (e.g. "presets.json").
func ReadEmbeddedAsset(rel string) ([]byte, error) {
	var _ = json.Unmarshal
	return assets.ReadServerFile(path.Join("agent", rel))
}
