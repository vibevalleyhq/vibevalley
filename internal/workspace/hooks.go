// Package workspace implements UI-independent workbench state:
//   - Session-first 2-pane Layout (left Chat + right companion tab group)
//   - Persistent SQLite state.db Store (projects, layouts, terminals, settings) via solo kit/db
//   - Live terminal registry (Workspace[T], OpenProject[T], SaveJob[T], bounded shutdown)
//   - Local/remote workspace file-tree and Git status/diff projection
package workspace

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	EnvActiveHooks        = "VV_ACTIVE_HOOKS"
	EnvHookIdegraph       = "VV_HOOK_IDEGRAPH"
	EnvIdegraphHook       = "IDEGRAPH_HOOK"
	EnvIdegraphScoped     = "IDEGRAPH_SCOPED"
	EnvIdegraphWorkspace  = "IDEGRAPH_WORKSPACE"
	TerminalHooksSettings = "terminal.hooks"
)

// PathShimSpec describes an executable wrapper script inside a tab's isolated bin/ directory.
type PathShimSpec struct {
	Name   string `json:"name"`
	Script string `json:"script"`
}

// TerminalHookTemplate is a declarative scoped terminal hook (built-in preset or custom).
type TerminalHookTemplate struct {
	ID              string            `json:"id"`
	Label           string            `json:"label"`
	Description     string            `json:"description,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	PrependPathDirs []string          `json:"prepend_path_dirs,omitempty"`
	Shims           []PathShimSpec    `json:"shims,omitempty"`
	ZshScript       string            `json:"zsh_script,omitempty"`
}

// WorkspaceHookConfig stores per-workspace opt-in hook IDs (empty = all OFF by default).
type WorkspaceHookConfig struct {
	EnabledHooks []string `json:"enabled_hooks,omitempty"`
}

// TerminalHooksConfig is the persisted hook registry and per-workspace opt-in map.
type TerminalHooksConfig struct {
	CustomHooks []TerminalHookTemplate         `json:"custom_hooks,omitempty"`
	Workspaces  map[string]WorkspaceHookConfig `json:"workspaces,omitempty"`
}

// TabHookOverrides holds per-tab enable/disable overrides relative to workspace defaults.
type TabHookOverrides struct {
	Enable  []string `json:"enable,omitempty"`
	Disable []string `json:"disable,omitempty"`
}

// IsEmpty reports whether no per-tab hook overrides are set.
func (o TabHookOverrides) IsEmpty() bool {
	return len(o.Enable) == 0 && len(o.Disable) == 0
}

// Equal compares two TabHookOverrides values deterministically.
func (o TabHookOverrides) Equal(other TabHookOverrides) bool {
	return slices.Equal(o.Enable, other.Enable) && slices.Equal(o.Disable, other.Disable)
}

// NormalizeHookID sanitizes a hook identifier to lowercase [a-z0-9_-].
func NormalizeHookID(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// NormalizeWorkspaceKey canonicalizes a workspace root path for map keys.
func NormalizeWorkspaceKey(path string) string {
	cleaned := filepath.Clean(path)
	if cleaned == "" {
		return path
	}
	return cleaned
}

// SetEnabled updates the per-tab override for hookID against workspaceDefault.
// When enabled == workspaceDefault, the override is cleared.
func (o *TabHookOverrides) SetEnabled(hookID string, workspaceDefault, enabled bool) {
	id := NormalizeHookID(hookID)
	if id == "" {
		return
	}
	o.Enable = removeSortedString(o.Enable, id)
	o.Disable = removeSortedString(o.Disable, id)
	if enabled != workspaceDefault {
		if enabled {
			o.Enable = insertSortedUnique(o.Enable, id)
		} else {
			o.Disable = insertSortedUnique(o.Disable, id)
		}
	}
}

// IsWorkspaceHookEnabled reports whether hookID is enabled for workspaceRoot.
func (c TerminalHooksConfig) IsWorkspaceHookEnabled(workspaceRoot, hookID string) bool {
	if workspaceRoot == "" {
		return false
	}
	id := NormalizeHookID(hookID)
	if id == "" {
		return false
	}
	ws, ok := c.Workspaces[NormalizeWorkspaceKey(workspaceRoot)]
	if !ok {
		return false
	}
	return slices.Contains(ws.EnabledHooks, id)
}

// SetWorkspaceHookEnabled toggles hookID for workspaceRoot.
func (c *TerminalHooksConfig) SetWorkspaceHookEnabled(workspaceRoot, hookID string, enabled bool) {
	id := NormalizeHookID(hookID)
	if id == "" || workspaceRoot == "" {
		return
	}
	key := NormalizeWorkspaceKey(workspaceRoot)
	if c.Workspaces == nil {
		c.Workspaces = make(map[string]WorkspaceHookConfig)
	}
	entry := c.Workspaces[key]
	if enabled {
		entry.EnabledHooks = insertSortedUnique(entry.EnabledHooks, id)
		c.Workspaces[key] = entry
	} else {
		entry.EnabledHooks = removeSortedString(entry.EnabledHooks, id)
		if len(entry.EnabledHooks) == 0 {
			delete(c.Workspaces, key)
		} else {
			c.Workspaces[key] = entry
		}
	}
}

func insertSortedUnique(list []string, val string) []string {
	idx, found := slices.BinarySearch(list, val)
	if found {
		return list
	}
	return slices.Insert(list, idx, val)
}

func removeSortedString(list []string, val string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s != val {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
