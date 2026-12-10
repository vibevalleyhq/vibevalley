package workspace

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/core"
)

// TreeEntry is one file or directory node in a projected workspace file tree.
type TreeEntry struct {
	Path      string         `json:"path"`
	Name      string         `json:"name"`
	IsDir     bool           `json:"isDir"`
	Size      int64          `json:"size,omitempty"`
	GitStatus core.GitChange `json:"gitStatus,omitempty"`
	Children  []TreeEntry    `json:"children,omitempty"`
}

// ProjectTree is a projected snapshot of a workspace directory tree plus Git status.
type ProjectTree struct {
	Root       string         `json:"root"`
	Branch     string         `json:"branch,omitempty"`
	Head       string         `json:"head,omitempty"`
	Entries    []TreeEntry    `json:"entries"`
	TotalFiles int            `json:"totalFiles"`
	Truncated  bool           `json:"truncated,omitempty"`
	Git        core.GitStatus `json:"git"`
}

// TreeOptions configures BuildLocalTree traversal limits.
type TreeOptions struct {
	MaxDepth int
	MaxFiles int
	Ignore   []string
}

// WatchEvent represents a coalesced workspace filesystem change notification.
type WatchEvent struct {
	Root  string
	Paths []string
}

// FileWatcher is the narrow interface decoupling workspace projections from concrete OS watchers (e.g. kit/vfs).
type FileWatcher interface {
	Watch(ctx context.Context, root string, onEvent func(WatchEvent)) error
}

// BuildLocalTree walks root up to opts.MaxDepth/MaxFiles, merging Git status indicators per path.
func BuildLocalTree(ctx context.Context, root string, opts TreeOptions) (ProjectTree, error) {
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = 6
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = 4000
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return ProjectTree{}, err
	}

	ignoreSet := map[string]struct{}{
		".git":         {},
		"node_modules": {},
		"target":       {},
		".ward":        {},
		".nsh":         {},
	}
	for _, name := range opts.Ignore {
		ignoreSet[name] = struct{}{}
	}

	gitStatus, gitErr := core.NewGitRepo(absRoot).Status(ctx)
	statusByPath := make(map[string]core.GitChange)
	var untrackedDirPrefixes []string
	if gitErr == nil {
		for _, e := range gitStatus.Entries {
			ch := e.Worktree
			if ch == "" || ch == core.GitUnmodified {
				ch = e.Index
			}
			slash := filepath.ToSlash(e.Path)
			statusByPath[slash] = ch
			if ch == core.GitUntracked && strings.HasSuffix(slash, "/") {
				untrackedDirPrefixes = append(untrackedDirPrefixes, slash)
			}
		}
	}
	resolveGitStatus := func(relSlash string) core.GitChange {
		if ch, ok := statusByPath[relSlash]; ok {
			return ch
		}
		for _, pref := range untrackedDirPrefixes {
			if strings.HasPrefix(relSlash, pref) {
				return core.GitUntracked
			}
		}
		return ""
	}

	tree := ProjectTree{
		Root:   absRoot,
		Branch: gitStatus.Branch,
		Head:   gitStatus.Head,
		Git:    gitStatus,
	}

	var count int
	var buildDir func(dir string, depth int) ([]TreeEntry, error)
	buildDir = func(dir string, depth int) ([]TreeEntry, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dirEntries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		var nodes []TreeEntry
		for _, de := range dirEntries {
			name := de.Name()
			if _, skip := ignoreSet[name]; skip {
				continue
			}
			if count >= opts.MaxFiles {
				tree.Truncated = true
				break
			}
			full := filepath.Join(dir, name)
			rel, _ := filepath.Rel(absRoot, full)
			relSlash := filepath.ToSlash(rel)

			if de.IsDir() {
				node := TreeEntry{
					Path:  relSlash,
					Name:  name,
					IsDir: true,
				}
				if depth < opts.MaxDepth {
					children, err := buildDir(full, depth+1)
					if err != nil && !os.IsPermission(err) {
						return nil, err
					}
					node.Children = children
				}
				nodes = append(nodes, node)
			} else {
				var size int64
				if info, err := de.Info(); err == nil {
					size = info.Size()
				}
				count++
				nodes = append(nodes, TreeEntry{
					Path:      relSlash,
					Name:      name,
					IsDir:     false,
					Size:      size,
					GitStatus: resolveGitStatus(relSlash),
				})
			}
		}
		slices.SortFunc(nodes, func(a, b TreeEntry) int {
			if a.IsDir != b.IsDir {
				if a.IsDir {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		return nodes, nil
	}

	entries, err := buildDir(absRoot, 1)
	if err != nil && !os.IsNotExist(err) {
		var pathErr *fs.PathError
		if err != nil && pathErr == nil {
			return ProjectTree{}, err
		}
	}
	tree.Entries = entries
	tree.TotalFiles = count
	return tree, nil
}

// DiffSnapshot returns the unified diff for spec in repoDir.
func DiffSnapshot(ctx context.Context, repoDir string, spec DiffSpec, filePath string) (string, error) {
	repo := core.NewGitRepo(repoDir)
	var paths []string
	if strings.TrimSpace(filePath) != "" {
		paths = []string{filePath}
	}
	switch spec.Type {
	case DiffStaged:
		return repo.Diff(ctx, true, paths...)
	case DiffUnstaged, "":
		return repo.Diff(ctx, false, paths...)
	case DiffUncommitted:
		args := []string{"diff", "HEAD"}
		if len(paths) > 0 {
			args = append(args, "--")
			args = append(args, paths...)
		}
		return core.Command("git", args...).Dir(repoDir).Env("GIT_TERMINAL_PROMPT", "0").Stdout(ctx)
	case DiffCommit:
		args := []string{"show", "--format=", spec.ID}
		if len(paths) > 0 {
			args = append(args, "--")
			args = append(args, paths...)
		}
		return core.Command("git", args...).Dir(repoDir).Env("GIT_TERMINAL_PROMPT", "0").Stdout(ctx)
	case DiffRange:
		args := []string{"diff", spec.From + ".." + spec.To}
		if len(paths) > 0 {
			args = append(args, "--")
			args = append(args, paths...)
		}
		return core.Command("git", args...).Dir(repoDir).Env("GIT_TERMINAL_PROMPT", "0").Stdout(ctx)
	default:
		return repo.Diff(ctx, false, paths...)
	}
}
