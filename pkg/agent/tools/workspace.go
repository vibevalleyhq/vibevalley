package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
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

	root, rel, displayPath, err := w.openConfined(trimmed)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	if err := verifyRootConfinement(root, rel, trimmed, w.Cwd); err != nil {
		return "", err
	}
	return displayPath, nil
}

// openConfined opens an os.Root anchored at canonical w.Cwd and maps path to a
// clean relative path beneath that root. Callers MUST close the returned *os.Root.
func (w Workspace) openConfined(path string) (*os.Root, string, string, error) {
	if strings.TrimSpace(w.Cwd) == "" {
		return nil, "", "", NewToolInvalidInputError("workspace cwd is empty")
	}
	absRoot, err := filepath.Abs(w.Cwd)
	if err != nil {
		return nil, "", "", WrapToolError(ToolErrIO, fmt.Sprintf("invalid workspace root %q", w.Cwd), err)
	}
	absRoot = filepath.Clean(absRoot)
	canonRoot := canonicalizePath(absRoot)

	root, err := os.OpenRoot(canonRoot)
	if err != nil {
		return nil, "", "", WrapToolError(ToolErrIO, fmt.Sprintf("invalid workspace root %q", w.Cwd), err)
	}

	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == "." {
		return root, ".", absRoot, nil
	}

	var rel string
	if filepath.IsAbs(trimmed) {
		cleaned := filepath.Clean(trimmed)
		var ok bool
		rel, ok = relativeInside(absRoot, cleaned)
		if !ok && canonRoot != absRoot {
			rel, ok = relativeInside(canonRoot, cleaned)
		}
		if !ok {
			canonCandidate := canonicalizeExistingPrefix(cleaned)
			rel, ok = relativeInside(canonRoot, canonCandidate)
		}
		if !ok {
			_ = root.Close()
			return nil, "", "", NewToolPermissionDeniedError(fmt.Sprintf("path '%s' is outside workspace '%s'", trimmed, w.Cwd))
		}
		if rel == "." || rel == "" {
			return root, ".", absRoot, nil
		}
		return root, rel, filepath.Join(absRoot, rel), nil
	}

	cleaned := filepath.Clean(trimmed)
	if cleaned == "." {
		return root, ".", absRoot, nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) {
		_ = root.Close()
		return nil, "", "", NewToolPermissionDeniedError(fmt.Sprintf("path '%s' escapes workspace '%s'", trimmed, w.Cwd))
	}
	return root, cleaned, filepath.Join(absRoot, cleaned), nil
}

func (w Workspace) rootIOError(displayPath, rawPath string, err error) *ToolError {
	if isRootEscapeError(err) {
		return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s'", rawPath, w.Cwd))
	}
	return pathIOError(displayPath, err)
}

func isRootEscapeError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "escapes from parent")
}

func verifyRootConfinement(root *os.Root, rel, rawPath, displayRoot string) error {
	if _, err := root.Stat(rel); err != nil && !errors.Is(err, os.ErrNotExist) {
		if isRootEscapeError(err) {
			return NewToolPermissionDeniedError(fmt.Sprintf("path '%s' resolves outside workspace '%s'", rawPath, displayRoot))
		}
	}
	return nil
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

func canonicalizeExistingPrefix(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			out := filepath.Clean(resolved)
			for _, seg := range slices.Backward(tail) {
				out = filepath.Join(out, seg)
			}
			return filepath.Clean(out)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
