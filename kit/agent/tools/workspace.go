package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	kitcore "vibevalley.dev/vibevalley/kit/core"
)

const defaultBashTimeout = 120 * time.Second

// Workspace defines the working directory, environment overrides, bash timeout,
// and confinement policy shared by coding tools.
type Workspace struct {
	Cwd          string
	Env          map[string]string
	BashTimeout  time.Duration
	AllowOutside bool
}

// NewWorkspace constructs a confined Workspace rooted at cwd with a 120s bash timeout.
func NewWorkspace(cwd string) Workspace {
	return Workspace{
		Cwd:          cwd,
		Env:          nil,
		BashTimeout:  defaultBashTimeout,
		AllowOutside: false,
	}
}

// Resolve resolves path relative to w.Cwd without confinement checks.
func (w Workspace) Resolve(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(w.Cwd, path)
}

// ResolveConfined resolves path while confining file tools inside w.Cwd unless w.AllowOutside is true.
// Rejects ".." traversal, absolute paths outside w.Cwd, and symlinks resolving outside w.Cwd.
func (w Workspace) ResolveConfined(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == "." {
		if w.Cwd == "" {
			return "", NewToolInvalidInputError("workspace cwd is empty")
		}
		return filepath.Clean(w.Cwd), nil
	}
	if w.AllowOutside {
		return w.Resolve(trimmed), nil
	}

	rooted, err := kitcore.NewRootedPath(w.Cwd)
	if err != nil {
		return "", WrapToolError(ToolErrIO, fmt.Sprintf("invalid workspace root %q", w.Cwd), err)
	}
	absRoot := rooted.Root()
	canonRoot := canonicalizePath(absRoot)

	var candidate string
	if filepath.IsAbs(trimmed) {
		cleaned := filepath.Clean(trimmed)
		rel, ok := relativeInside(absRoot, cleaned)
		if !ok && canonRoot != absRoot {
			rel, ok = relativeInside(canonRoot, cleaned)
		}
		if !ok {
			return "", NewToolPermissionDeniedError(fmt.Sprintf("path '%s' is outside workspace '%s'", trimmed, w.Cwd))
		}
		if rel == "." || rel == "" {
			return absRoot, nil
		}
		joined, joinErr := rooted.Join(rel)
		if joinErr != nil {
			return "", NewToolPermissionDeniedError(fmt.Sprintf("path '%s' is outside workspace '%s'", trimmed, w.Cwd))
		}
		candidate = joined
	} else {
		joined, joinErr := rooted.Join(trimmed)
		if joinErr != nil {
			return "", NewToolPermissionDeniedError(fmt.Sprintf("path '%s' escapes workspace '%s'", trimmed, w.Cwd))
		}
		candidate = joined
	}

	if err := verifySymlinkConfinement(candidate, canonRoot, trimmed, w.Cwd); err != nil {
		return "", err
	}
	return candidate, nil
}

func relativeInside(root, target string) (string, bool) {
	if target == root {
		return ".", true
	}
	prefix := root + string(filepath.Separator)
	if !strings.HasPrefix(target, prefix) {
		return "", false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func canonicalizePath(p string) string {
	cleaned := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return filepath.Clean(resolved)
	}
	return cleaned
}

func verifySymlinkConfinement(candidate, canonRoot, rawPath, displayRoot string) error {
	// Walk upward until we reach the deepest existing path segment, keeping non-existent tail components.
	cur := candidate
	var tail []string
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			// If cur itself is a symlink (possibly dangling), inspect its target directly as well.
			if info.Mode()&os.ModeSymlink != 0 {
				if resolved, evalErr := filepath.EvalSymlinks(cur); evalErr == nil {
					finalPath := appendTail(filepath.Clean(resolved), tail)
					if _, ok := relativeInside(canonRoot, finalPath); !ok {
						return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s' via symlink", rawPath, displayRoot))
					}
					return nil
				}
				// Dangling symlink: resolve link target manually against symlink's canonical parent.
				target, readErr := os.Readlink(cur)
				if readErr != nil {
					return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s' via symlink", rawPath, displayRoot))
				}
				parentCanon := canonicalizePath(filepath.Dir(cur))
				var linked string
				if filepath.IsAbs(target) {
					linked = filepath.Clean(target)
				} else {
					linked = filepath.Clean(filepath.Join(parentCanon, target))
				}
				finalPath := appendTail(linked, tail)
				if _, ok := relativeInside(canonRoot, finalPath); !ok {
					return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s' via symlink", rawPath, displayRoot))
				}
				return nil
			}
			resolved, evalErr := filepath.EvalSymlinks(cur)
			if evalErr != nil {
				resolved = cur
			}
			finalPath := appendTail(filepath.Clean(resolved), tail)
			if _, ok := relativeInside(canonRoot, finalPath); !ok {
				return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s' via symlink", rawPath, displayRoot))
			}
			return nil
		}
		if !os.IsNotExist(err) {
			// Non-ENOENT errors (e.g. permission denied or invalid path) will be surfaced by the caller's IO op.
			return nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
	return nil
}

func appendTail(base string, reversedTail []string) string {
	out := base
	for _, r := range slices.Backward(reversedTail) {
		out = filepath.Join(out, r)
	}
	return filepath.Clean(out)
}
