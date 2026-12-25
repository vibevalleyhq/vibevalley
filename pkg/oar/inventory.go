package oar

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"
)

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
	desc, ok := lookupRuntimeDescriptor(runtimeID)
	if !ok || !desc.HasSkillCatalog {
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
	for _, r := range desc.ProjectSkillDirs {
		add(cwd, r, "project")
	}
	for _, r := range desc.UserSkillDirs {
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

func runtimeCommandDirs(runtimeID, cwd, home string) ([]scopedDir, bool) {
	desc, ok := lookupRuntimeDescriptor(runtimeID)
	if !ok || !desc.HasCommandCatalog {
		return nil, false
	}
	var dirs []scopedDir
	for _, r := range desc.ProjectCommandDirs {
		if cwd != "" {
			dirs = append(dirs, scopedDir{path: filepath.Join(cwd, filepath.FromSlash(r)), scope: "project"})
		}
	}
	for _, r := range desc.UserCommandDirs {
		if home != "" {
			dirs = append(dirs, scopedDir{path: filepath.Join(home, filepath.FromSlash(r)), scope: "user"})
		}
	}
	return dirs, true
}
