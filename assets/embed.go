// Package assets embeds VibeValley server prompts, built-in agent templates,
// note type skills, orchestrator prompts, tool descriptions, and voice prompts
// directly into Go binaries via go:embed.
package assets

import (
	"embed"
	"encoding/json"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed all:server
var serverFS embed.FS

// ServerFS returns the embedded filesystem rooted at `crates/server/assets/` (paths like "agent/presets.json").
func ServerFS() fs.FS {
	sub, err := fs.Sub(serverFS, "server")
	if err != nil {
		return serverFS
	}
	return sub
}

// ReadServerFile reads a relative asset path under server/ (e.g. "orchestrator/prompts.json").
func ReadServerFile(relPath string) ([]byte, error) {
	clean := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	return fs.ReadFile(ServerFS(), clean)
}

// ReadServerText reads a UTF-8 text asset under server/.
func ReadServerText(relPath string) (string, error) {
	b, err := ReadServerFile(relPath)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// MustReadServerFile reads a relative asset path under server/ and panics if missing from go:embed.
func MustReadServerFile(relPath string) []byte {
	b, err := ReadServerFile(relPath)
	if err != nil {
		panic("assets: missing embedded file " + relPath + ": " + err.Error())
	}
	return b
}

// MustReadServerText reads a UTF-8 text asset under server/ and panics if missing from go:embed.
func MustReadServerText(relPath string) string {
	return string(MustReadServerFile(relPath))
}

// ReadServerJSON reads and unmarshals a JSON asset under server/ into T.
func ReadServerJSON[T any](relPath string) (T, error) {
	var out T
	b, err := ReadServerFile(relPath)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ListServerFiles returns all embedded relative file paths under server/ in sorted order.
func ListServerFiles() ([]string, error) {
	var files []string
	err := fs.WalkDir(ServerFS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	return files, nil
}

// EmbeddedSkill represents one embedded SKILL.md entry under agent/skills/, note/types/, or orchestrator/skills/.
type EmbeddedSkill struct {
	Path    string
	Content string
}

// ListSkills returns all embedded markdown skill documents under prefix (e.g. "agent/skills", "note/types", "orchestrator/skills").
func ListSkills(prefix string) ([]EmbeddedSkill, error) {
	clean := strings.TrimPrefix(path.Clean("/"+prefix), "/")
	var skills []EmbeddedSkill
	err := fs.WalkDir(ServerFS(), clean, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		b, err := fs.ReadFile(ServerFS(), p)
		if err != nil {
			return err
		}
		skills = append(skills, EmbeddedSkill{Path: p, Content: string(b)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(skills, func(a, b EmbeddedSkill) int { return strings.Compare(a.Path, b.Path) })
	return skills, nil
}
