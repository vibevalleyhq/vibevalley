package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// ContextFile pairs a discovered AGENTS.md / CLAUDE.md path with its contents.
type contextFile struct {
	Path    string
	Content string
}

// DiscoverContextFiles walks from cwd up to the nearest .git root collecting AGENTS.md or CLAUDE.md
// files, returned in root-to-cwd order.
func discoverContextFiles(cwd string) []contextFile {
	if strings.TrimSpace(cwd) == "" {
		return nil
	}
	var discovered []contextFile
	dir := filepath.Clean(cwd)
	for {
		for _, filename := range []string{"AGENTS.md", "CLAUDE.md"} {
			candidate := filepath.Join(dir, filename)
			info, err := os.Stat(candidate)
			if err == nil && !info.IsDir() {
				if raw, readErr := os.ReadFile(candidate); readErr == nil && strings.TrimSpace(string(raw)) != "" {
					discovered = append(discovered, contextFile{
						Path:    candidate,
						Content: string(raw),
					})
					break
				}
			}
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	// Reverse to root-to-cwd order.
	for i, j := 0, len(discovered)-1; i < j; i, j = i+1, j-1 {
		discovered[i], discovered[j] = discovered[j], discovered[i]
	}
	return discovered
}

// AssembleSystemPrompt concatenates base prompt and non-empty PromptSections.
func assembleSystemPrompt(base string, sections []PromptSection) string {
	var parts []string
	if trimmed := strings.TrimSpace(base); trimmed != "" {
		parts = append(parts, trimmed)
	}
	for _, section := range sections {
		body := strings.TrimSpace(section.Content)
		if body == "" {
			continue
		}
		key := strings.TrimSpace(section.Key)
		if key == "" || strings.HasPrefix(body, "#") {
			parts = append(parts, body)
		} else {
			parts = append(parts, "## "+key+"\n"+body)
		}
	}
	return strings.Join(parts, "\n\n")
}
