package oar

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/goccy/go-yaml"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// InventoryStatus categorizes the outcome of a native runtime inventory query.
type InventoryStatus string

const (
	InventoryOK          InventoryStatus = "ok"
	InventoryUnsupported InventoryStatus = "unsupported"
	InventoryUnavailable InventoryStatus = "unavailable"
)

// InventoryView describes the completeness of an InventoryOK catalog.
type InventoryView string

const (
	ViewFull       InventoryView = "full"
	ViewDiscovered InventoryView = "discovered"
	ViewRegistered InventoryView = "registered"
	ViewContext    InventoryView = "context"
	ViewMcpOnly    InventoryView = "mcp-only"
)

// InventoryOptions configures independent, zero-prompt native inventory discovery.
type InventoryOptions struct {
	Cwd       string
	HomeDir   string
	Binary    string
	ProbeLive bool
}

// InventoryResult wraps a discovered catalog of items with scope, timestamp, and partial-read evidence.
type InventoryResult[T any] struct {
	Kind       InventoryStatus `json:"kind"`
	Items      []T             `json:"items,omitempty"`
	Cwd        string          `json:"cwd,omitempty"`
	ObservedAt uint64          `json:"observedAt"`
	View       InventoryView   `json:"view,omitempty"`
	Partial    bool            `json:"partial,omitempty"`
	Reason     string          `json:"reason,omitempty"`
}

// SkillEntry describes one native SKILL.md discovered for a runtime.
type SkillEntry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	Scope       string `json:"scope"` // "project" or "user"
}

// CommandEntry describes one native slash command or prompt template discovered for a runtime.
type CommandEntry struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argumentHint,omitempty"`
	Path         string `json:"path,omitempty"`
	Scope        string `json:"scope"` // "project" or "user"
}

// McpInventoryEntry describes one configured MCP server visible to a runtime.
type McpInventoryEntry struct {
	Name      string `json:"name"`
	Transport string `json:"transport"` // "stdio" or "http"
	Scope     string `json:"scope"`     // "project" or "user"
	Enabled   bool   `json:"enabled"`
}

func resolveInventoryDirs(opts InventoryOptions) (cwd, home string, err error) {
	cwd = strings.TrimSpace(opts.Cwd)
	if cwd == "" {
		cwd, err = os.Getwd()
		if err != nil {
			return "", "", err
		}
	}
	home = strings.TrimSpace(opts.HomeDir)
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return cwd, home, nil
}

type scopedDir struct {
	path  string
	scope string
}

func runtimeSkillDirs(runtimeID, cwd, home string) ([]scopedDir, bool) {
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
	var relProject, relUser []string
	switch bare {
	case "antigravity":
		relProject = []string{".agents/skills", ".gemini/skills"}
		relUser = []string{".gemini/config/skills", ".gemini/antigravity-cli/builtin/skills"}
	case "claude":
		relProject = []string{".claude/skills", ".agents/skills"}
		relUser = []string{".claude/skills"}
	case "codex":
		relProject = []string{".codex/skills", ".agents/skills"}
		relUser = []string{".codex/skills"}
	case "pi":
		relProject = []string{".pi/skills", ".agents/skills"}
		relUser = []string{".pi/agent/skills", ".pi/skills"}
	case "opencode":
		relProject = []string{".opencode/skills", ".agents/skills"}
		relUser = []string{".config/opencode/skills", ".opencode/skills"}
	case "grok":
		relProject = []string{".grok/skills", ".agents/skills"}
		relUser = []string{".grok/skills"}
	case "kimi":
		relProject = []string{".kimi/skills", ".agents/skills"}
		relUser = []string{".kimi/skills"}
	case "dsh":
		relProject = []string{".dsh/skills", ".agents/skills"}
		relUser = []string{".dsh/skills"}
	case "qwen":
		relProject = []string{".qwen/skills", ".agents/skills"}
		relUser = []string{".qwen/skills"}
	case "minimax-code":
		relProject = []string{".minimax/skills", ".agents/skills"}
		relUser = []string{".minimax/skills"}
	case "vivian":
		relProject = []string{".agents/skills"}
	default:
		return nil, false
	}

	var dirs []scopedDir
	seen := map[string]bool{}
	add := func(base, rel, scope string) {
		if base == "" {
			return
		}
		full := filepath.Clean(filepath.Join(base, filepath.FromSlash(rel)))
		if !seen[full] {
			seen[full] = true
			dirs = append(dirs, scopedDir{path: full, scope: scope})
		}
	}
	for _, r := range relProject {
		add(cwd, r, "project")
	}
	for _, r := range relUser {
		add(home, r, "user")
	}
	return dirs, true
}

type frontmatterMeta struct {
	Name         string `yaml:"name"`
	Description  string `yaml:"description"`
	ArgumentHint string `yaml:"argument-hint"`
	ArgHintCamel string `yaml:"argumentHint"`
}

func parseMarkdownFrontmatter(content []byte) (frontmatterMeta, bool) {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return frontmatterMeta{}, true
	}
	rest := text[4:]
	yamlBlock, _, hasEnd := strings.Cut(rest, "\n---")
	if !hasEnd {
		return frontmatterMeta{}, false
	}
	var meta frontmatterMeta
	if err := yaml.Unmarshal([]byte(yamlBlock), &meta); err != nil {
		return frontmatterMeta{}, false
	}
	if meta.ArgumentHint == "" {
		meta.ArgumentHint = meta.ArgHintCamel
	}
	return meta, true
}

// DiscoverSkills discovers native SKILL.md entries visible to runtimeID in opts.Cwd and user home
// without launching an agent turn or sending a model prompt.
func DiscoverSkills(_ context.Context, runtimeID string, opts InventoryOptions) InventoryResult[SkillEntry] {
	now := core.NowMs()
	cwd, home, err := resolveInventoryDirs(opts)
	if err != nil {
		return InventoryResult[SkillEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     err.Error(),
		}
	}
	dirs, supported := runtimeSkillDirs(runtimeID, cwd, home)
	if !supported {
		return InventoryResult[SkillEntry]{
			Kind:       InventoryUnsupported,
			ObservedAt: now,
			Reason:     "runtime does not expose a native skill directory catalog",
		}
	}

	var items []SkillEntry
	seenNames := map[string]bool{}
	partial := false

	for _, d := range dirs {
		entries, err := os.ReadDir(d.path)
		if err != nil {
			if !os.IsNotExist(err) {
				partial = true
			}
			continue
		}
		for _, entry := range entries {
			skillDir := filepath.Join(d.path, entry.Name())
			info, statErr := os.Stat(skillDir)
			if statErr != nil || !info.IsDir() {
				continue
			}
			skillFile := filepath.Join(skillDir, "SKILL.md")
			raw, readErr := os.ReadFile(skillFile)
			if readErr != nil {
				if !os.IsNotExist(readErr) {
					partial = true
				}
				continue
			}
			meta, ok := parseMarkdownFrontmatter(raw)
			if !ok {
				partial = true
			}
			name := strings.TrimSpace(meta.Name)
			if name == "" {
				name = entry.Name()
			}
			if seenNames[name] {
				continue // project-first precedence over user scope
			}
			seenNames[name] = true
			items = append(items, SkillEntry{
				Name:        name,
				Description: strings.TrimSpace(meta.Description),
				Path:        skillFile,
				Scope:       d.scope,
			})
		}
	}

	slices.SortFunc(items, func(a, b SkillEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	if items == nil {
		items = []SkillEntry{}
	}
	return InventoryResult[SkillEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewDiscovered,
		Partial:    partial,
	}
}

func runtimeCommandDirs(runtimeID, cwd, home string) ([]scopedDir, bool) {
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
	var relProject, relUser []string
	switch bare {
	case "claude":
		relProject = []string{".claude/commands"}
		relUser = []string{".claude/commands"}
	case "pi":
		relProject = []string{".pi/prompts"}
		relUser = []string{".pi/agent/prompts", ".pi/prompts"}
	case "opencode":
		relProject = []string{".opencode/commands"}
		relUser = []string{".config/opencode/commands", ".opencode/commands"}
	default:
		return nil, false
	}

	var dirs []scopedDir
	for _, r := range relProject {
		if cwd != "" {
			dirs = append(dirs, scopedDir{path: filepath.Join(cwd, filepath.FromSlash(r)), scope: "project"})
		}
	}
	for _, r := range relUser {
		if home != "" {
			dirs = append(dirs, scopedDir{path: filepath.Join(home, filepath.FromSlash(r)), scope: "user"})
		}
	}
	return dirs, true
}

// DiscoverCommands discovers native custom slash commands / prompt templates for runtimeID.
func DiscoverCommands(_ context.Context, runtimeID string, opts InventoryOptions) InventoryResult[CommandEntry] {
	now := core.NowMs()
	cwd, home, err := resolveInventoryDirs(opts)
	if err != nil {
		return InventoryResult[CommandEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     err.Error(),
		}
	}
	dirs, supported := runtimeCommandDirs(runtimeID, cwd, home)
	if !supported {
		return InventoryResult[CommandEntry]{
			Kind:       InventoryUnsupported,
			ObservedAt: now,
			Reason:     "runtime does not expose independent command discovery",
		}
	}

	var items []CommandEntry
	seen := map[string]bool{}
	partial := false

	for _, d := range dirs {
		entries, err := os.ReadDir(d.path)
		if err != nil {
			if !os.IsNotExist(err) {
				partial = true
			}
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
				continue
			}
			full := filepath.Join(d.path, entry.Name())
			raw, readErr := os.ReadFile(full)
			if readErr != nil {
				partial = true
				continue
			}
			meta, ok := parseMarkdownFrontmatter(raw)
			if !ok {
				partial = true
			}
			cmdName := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			if strings.TrimSpace(meta.Name) != "" {
				cmdName = strings.TrimSpace(meta.Name)
			}
			if seen[cmdName] {
				continue
			}
			seen[cmdName] = true
			items = append(items, CommandEntry{
				Name:         cmdName,
				Description:  strings.TrimSpace(meta.Description),
				ArgumentHint: strings.TrimSpace(meta.ArgumentHint),
				Path:         full,
				Scope:        d.scope,
			})
		}
	}

	slices.SortFunc(items, func(a, b CommandEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	if items == nil {
		items = []CommandEntry{}
	}
	return InventoryResult[CommandEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewDiscovered,
		Partial:    partial,
	}
}

// DiscoverMcpServers discovers configured project- and user-scoped MCP servers for runtimeID.
func DiscoverMcpServers(_ context.Context, runtimeID string, opts InventoryOptions) InventoryResult[McpInventoryEntry] {
	now := core.NowMs()
	cwd, home, err := resolveInventoryDirs(opts)
	if err != nil {
		return InventoryResult[McpInventoryEntry]{
			Kind:       InventoryUnavailable,
			ObservedAt: now,
			Reason:     err.Error(),
		}
	}
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")

	var spec *hostSpec
	for i := range mcpHostSpecs {
		if mcpHostSpecs[i].runtimeID == bare || string(mcpHostSpecs[i].id) == bare {
			spec = &mcpHostSpecs[i]
			break
		}
	}
	if spec == nil {
		return InventoryResult[McpInventoryEntry]{
			Kind:       InventoryUnsupported,
			ObservedAt: now,
			Reason:     "runtime does not expose static MCP configuration discovery",
		}
	}

	var items []McpInventoryEntry
	seen := map[string]bool{}
	partial := false

	scanFile := func(path, scope string) {
		if path == "" {
			return
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			if !os.IsNotExist(readErr) {
				partial = true
			}
			return
		}
		if spec.format == hostFormatTOML {
			var doc struct {
				McpServers map[string]struct {
					Command string  `toml:"command"`
					URL     string  `toml:"url"`
					Enabled *bool   `toml:"enabled"`
				} `toml:"mcp_servers"`
			}
			if toml.Unmarshal(raw, &doc) != nil {
				partial = true
				return
			}
			for name, entry := range doc.McpServers {
				if seen[name] {
					continue
				}
				seen[name] = true
				transport := "stdio"
				if entry.URL != "" {
					transport = "http"
				}
				enabled := entry.Enabled == nil || *entry.Enabled
				items = append(items, McpInventoryEntry{
					Name:      name,
					Transport: transport,
					Scope:     scope,
					Enabled:   enabled,
				})
			}
			return
		}

		var doc struct {
			McpServers      map[string]json.RawMessage `json:"mcpServers"`
			DisabledServers []string                   `json:"disabledMcpServers"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			partial = true
			return
		}
		for name, entryRaw := range doc.McpServers {
			if seen[name] {
				continue
			}
			seen[name] = true
			var entry struct {
				Command  string `json:"command"`
				URL      string `json:"url"`
				HTTPURL  string `json:"httpUrl"`
				Disabled bool   `json:"disabled"`
				Enabled  *bool  `json:"enabled"`
			}
			if json.Unmarshal(entryRaw, &entry) != nil {
				partial = true
				continue
			}
			transport := "stdio"
			if entry.URL != "" || entry.HTTPURL != "" {
				transport = "http"
			}
			enabled := !entry.Disabled && !slices.Contains(doc.DisabledServers, name)
			if entry.Enabled != nil && !*entry.Enabled {
				enabled = false
			}
			items = append(items, McpInventoryEntry{
				Name:      name,
				Transport: transport,
				Scope:     scope,
				Enabled:   enabled,
			})
		}
	}

	if cwd != "" && spec.projConfigRel != "" {
		scanFile(filepath.Join(cwd, filepath.FromSlash(spec.projConfigRel)), "project")
	}
	if home != "" && spec.userConfigRel != "" {
		scanFile(filepath.Join(home, filepath.FromSlash(spec.userConfigRel)), "user")
	}

	slices.SortFunc(items, func(a, b McpInventoryEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	if items == nil {
		items = []McpInventoryEntry{}
	}
	return InventoryResult[McpInventoryEntry]{
		Kind:       InventoryOK,
		Items:      items,
		Cwd:        cwd,
		ObservedAt: now,
		View:       ViewDiscovered,
		Partial:    partial,
	}
}
