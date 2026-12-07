package profile

import (
	"embed"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

//go:embed all:assets
var embeddedAssets embed.FS

// Prompts holds the orchestrator & workplace prompt templates loaded from assets/prompts.json.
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
	raw, err := embeddedAssets.ReadFile("assets/prompts.json")
	if err != nil {
		return Prompts{}, err
	}
	var p Prompts
	if err := json.Unmarshal(raw, &p); err != nil {
		return Prompts{}, err
	}
	return p, nil
}

// BuiltInTemplateIDs returns the ordered list of built-in template IDs from templates/index.json.
func BuiltInTemplateIDs() []string {
	raw, err := embeddedAssets.ReadFile("assets/templates/index.json")
	if err != nil {
		return nil
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil
	}
	return ids
}

// ParseSkillFrontMatter parses simple YAML front matter (`--- ... ---`) at the top of a SKILL.md.
func ParseSkillFrontMatter(text string) (meta map[string]string, body string) {
	meta = make(map[string]string)
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return meta, strings.TrimSpace(normalized)
	}
	rest := normalized[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	endLen := len("\n---\n")
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - len("\n---")
			endLen = len("\n---")
		} else {
			return meta, strings.TrimSpace(normalized)
		}
	}
	header := rest[:end]
	body = strings.TrimSpace(rest[end+endLen:])
	for _, line := range strings.Split(header, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" {
			meta[key] = val
		}
	}
	return meta, body
}

// EmbeddedSkillEntry holds a parsed built-in skill definition.
type EmbeddedSkillEntry struct {
	ID          string
	Name        string
	Description string
	Body        string
}

// ReadBuiltInSkillEntries loads all built-in skills from assets/skills/<id>/SKILL[.en].md.
func ReadBuiltInSkillEntries(locale string) []EmbeddedSkillEntry {
	entries, err := embeddedAssets.ReadDir("assets/skills")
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
			raw, readErr = embeddedAssets.ReadFile(path.Join("assets/skills", id, "SKILL.en.md"))
		}
		if readErr != nil || len(raw) == 0 {
			raw, readErr = embeddedAssets.ReadFile(path.Join("assets/skills", id, "SKILL.md"))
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

// ReadEmbeddedAsset reads a file relative to assets/ (e.g. "presets.json").
func ReadEmbeddedAsset(rel string) ([]byte, error) {
	return embeddedAssets.ReadFile(path.Join("assets", rel))
}
