package hooks

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	EnvActiveHooks       = "VV_ACTIVE_HOOKS"
	EnvTermHookZsh       = "VV_TERM_HOOK_ZSH"
	EnvTermHookBash      = "VV_TERM_HOOK_BASH"
	EnvTermHookFish      = "VV_TERM_HOOK_FISH"
	EnvTermHookPwsh      = "VV_TERM_HOOK_PWSH"
	EnvIdegraphHook      = "IDEGRAPH_HOOK"
	EnvIdegraphScoped    = "IDEGRAPH_SCOPED"
	EnvIdegraphWorkspace = "IDEGRAPH_WORKSPACE"
	EnvHookIdegraph      = "VV_HOOK_IDEGRAPH"
	EnvHookIdegraphZsh   = "VV_HOOK_IDEGRAPH_ZSH"

	// History shim environment variable names (reserved from custom hook overrides).
	EnvTermHistoryFile = "VV_TERM_HISTORY_FILE"
	EnvOrigZdotdir     = "VV_ORIG_ZDOTDIR"
	EnvShimZdotdir     = "VV_SHIM_ZDOTDIR"
)

const idegraphShimScript = `#!/bin/sh
# Scoped idegraph wrapper managed by VibeValley (tab-local; global PATH untouched).
_vv_self_dir="${0%/*}"
_vv_rest_path=""
_vv_old_ifs="$IFS"
IFS=":"
for _vv_entry in $PATH; do
  [ "$_vv_entry" = "$_vv_self_dir" ] && continue
  if [ -n "$_vv_rest_path" ]; then
    _vv_rest_path="${_vv_rest_path}:${_vv_entry}"
  else
    _vv_rest_path="$_vv_entry"
  fi
done
IFS="$_vv_old_ifs"
PATH="$_vv_rest_path"
export PATH
_vv_real="$(command -v idegraph 2>/dev/null || true)"
if [ -n "$_vv_real" ]; then
  exec "$_vv_real" "$@"
fi
printf '%s\n' "idegraph: binary not found in PATH (VibeValley scoped hook is active)" >&2
exit 127
`

const idegraphZshScript = `# Scoped idegraph zsh integration (isolated ZDOTDIR; ~/.zshrc untouched).
export VV_HOOK_IDEGRAPH=1
export VV_HOOK_IDEGRAPH_ZSH=1
`

// EnvVar represents a single environment variable key-value pair.
type EnvVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// BuiltinHookPreset enumerates built-in terminal hook presets (all OFF by default).
type BuiltinHookPreset string

const (
	PresetIdegraph BuiltinHookPreset = "idegraph"
)

// AllBuiltinPresets lists all built-in terminal hook presets.
var AllBuiltinPresets = []BuiltinHookPreset{PresetIdegraph}

// ID returns the canonical identifier of the preset.
func (p BuiltinHookPreset) ID() string {
	switch p {
	case PresetIdegraph:
		return "idegraph"
	default:
		return string(p)
	}
}

// Label returns the human-readable label of the preset.
func (p BuiltinHookPreset) Label() string {
	switch p {
	case PresetIdegraph:
		return "idegraph"
	default:
		return string(p)
	}
}

// Description returns the short description of the preset.
func (p BuiltinHookPreset) Description() string {
	switch p {
	case PresetIdegraph:
		return "Scoped idegraph environment, PATH shim, and isolated zsh hook"
	default:
		return ""
	}
}

// BuiltinPresetFromID resolves a built-in preset by identifier.
func BuiltinPresetFromID(id string) (BuiltinHookPreset, bool) {
	switch strings.TrimSpace(id) {
	case "idegraph":
		return PresetIdegraph, true
	default:
		return "", false
	}
}

// Template returns the declarative hook template for the preset.
func (p BuiltinHookPreset) Template() TerminalHookTemplate {
	switch p {
	case PresetIdegraph:
		return TerminalHookTemplate{
			ID:          p.ID(),
			Label:       p.Label(),
			Description: p.Description(),
			Env: map[string]string{
				EnvHookIdegraph:   "1",
				EnvIdegraphHook:   "1",
				EnvIdegraphScoped: "1",
			},
			Shims: []PathShimSpec{
				{
					Name:   "idegraph",
					Script: idegraphShimScript,
				},
			},
			ZshScript: idegraphZshScript,
		}
	default:
		return TerminalHookTemplate{}
	}
}

// PathShimSpec describes an executable wrapper script materialized in a tab's
// isolated temporary bin/ directory.
type PathShimSpec struct {
	Name   string `json:"name"`
	Script string `json:"script"`
}

// TerminalHookTemplate is a declarative template for a scoped terminal hook.
type TerminalHookTemplate struct {
	ID              string            `json:"id"`
	Label           string            `json:"label"`
	Description     string            `json:"description,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	PrependPathDirs []string          `json:"prepend_path_dirs,omitempty"`
	Shims           []PathShimSpec    `json:"shims,omitempty"`
	ZshScript       string            `json:"zsh_script,omitempty"`
	BashScript      string            `json:"bash_script,omitempty"`
	FishScript      string            `json:"fish_script,omitempty"`
	PwshScript      string            `json:"pwsh_script,omitempty"`
}

// Clone returns a deep copy of the template.
func (t TerminalHookTemplate) Clone() TerminalHookTemplate {
	out := t
	if len(t.Env) > 0 {
		out.Env = make(map[string]string, len(t.Env))
		for k, v := range t.Env {
			out.Env[k] = v
		}
	} else {
		out.Env = nil
	}
	if len(t.PrependPathDirs) > 0 {
		out.PrependPathDirs = slices.Clone(t.PrependPathDirs)
	} else {
		out.PrependPathDirs = nil
	}
	if len(t.Shims) > 0 {
		out.Shims = slices.Clone(t.Shims)
	} else {
		out.Shims = nil
	}
	return out
}

// Equal reports whether two templates are structurally equal.
func (t TerminalHookTemplate) Equal(other TerminalHookTemplate) bool {
	if t.ID != other.ID || t.Label != other.Label || t.Description != other.Description ||
		t.ZshScript != other.ZshScript || t.BashScript != other.BashScript ||
		t.FishScript != other.FishScript || t.PwshScript != other.PwshScript {
		return false
	}
	if len(t.Env) != len(other.Env) {
		return false
	}
	for k, v := range t.Env {
		if ov, ok := other.Env[k]; !ok || ov != v {
			return false
		}
	}
	if !slices.Equal(t.PrependPathDirs, other.PrependPathDirs) {
		return false
	}
	return slices.Equal(t.Shims, other.Shims)
}

// WorkspaceHookConfig stores the per-workspace opt-in hook IDs (empty = all OFF).
type WorkspaceHookConfig struct {
	EnabledHooks []string `json:"enabled_hooks,omitempty"`
}

// TerminalHooksConfig stores custom hook templates and per-workspace opt-in toggles.
type TerminalHooksConfig struct {
	CustomHooks []TerminalHookTemplate         `json:"custom_hooks,omitempty"`
	Workspaces  map[string]WorkspaceHookConfig `json:"workspaces,omitempty"`
}

// TabHookOverrides holds per-tab enable/disable overrides relative to workspace defaults.
type TabHookOverrides struct {
	Enable  []string `json:"enable,omitempty"`
	Disable []string `json:"disable,omitempty"`
}

// IsEmpty reports whether no per-tab overrides are set.
func (o *TabHookOverrides) IsEmpty() bool {
	return len(o.Enable) == 0 && len(o.Disable) == 0
}

// SetEnabled updates the per-tab override for hookID against workspaceDefault.
// When enabled matches workspaceDefault, the override is cleared.
func (o *TabHookOverrides) SetEnabled(hookID string, workspaceDefault, enabled bool) {
	id, ok := NormalizeHookID(hookID)
	if !ok {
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

// HookSource indicates whether an active hook came from workspace defaults or a tab override.
type HookSource uint8

const (
	HookSourceWorkspace HookSource = iota
	HookSourceTab
)

// ActiveHookInfo summarizes an active hook for UI badges and status reporting.
type ActiveHookInfo struct {
	ID     string
	Label  string
	Source HookSource
}

// ResolvedTerminalHooks holds the fully resolved hooks for a single PTY spawn.
type ResolvedTerminalHooks struct {
	Active        []ActiveHookInfo
	Templates     []TerminalHookTemplate
	WorkspaceRoot string
}

// IsEmpty reports whether no hooks are active.
func (r ResolvedTerminalHooks) IsEmpty() bool {
	return len(r.Templates) == 0
}

// ActiveIDs returns the ordered list of active hook identifiers.
func (r ResolvedTerminalHooks) ActiveIDs() []string {
	out := make([]string, len(r.Active))
	for i, h := range r.Active {
		out[i] = h.ID
	}
	return out
}

// ScopedEnvVars computes the deterministic sorted list of scoped environment variables
// to inject for this resolved hook set.
func (r ResolvedTerminalHooks) ScopedEnvVars() []EnvVar {
	if r.IsEmpty() {
		return nil
	}
	vars := make(map[string]string)
	hasIdegraph := false
	for _, tmpl := range r.Templates {
		if tmpl.ID == PresetIdegraph.ID() {
			hasIdegraph = true
		}
		for k, v := range tmpl.Env {
			if !IsReservedEnvKey(k) {
				vars[k] = v
			}
		}
	}
	if hasIdegraph && r.WorkspaceRoot != "" {
		if _, exists := vars[EnvIdegraphWorkspace]; !exists {
			vars[EnvIdegraphWorkspace] = r.WorkspaceRoot
		}
	}
	if len(r.Active) > 0 {
		ids := r.ActiveIDs()
		vars[EnvActiveHooks] = strings.Join(ids, ",")
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]EnvVar, 0, len(keys))
	for _, k := range keys {
		out = append(out, EnvVar{Key: k, Value: vars[k]})
	}
	return out
}

// ApplyToSpawnEnv appends scoped hook environment variables to env when non-empty.
func (r ResolvedTerminalHooks) ApplyToSpawnEnv(env *[]EnvVar) {
	scoped := r.ScopedEnvVars()
	if len(scoped) == 0 {
		return
	}
	for _, kv := range scoped {
		*env = slices.DeleteFunc(*env, func(existing EnvVar) bool {
			return existing.Key == kv.Key
		})
		*env = append(*env, kv)
	}
}

// NormalizeHookID sanitizes a raw hook identifier to lowercase ASCII [a-z0-9_-].
func NormalizeHookID(raw string) (string, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "", false
	}
	return res, true
}

// NormalizeWorkspaceKey canonicalizes a workspace path key without filesystem IO.
func NormalizeWorkspaceKey(path string) string {
	if path == "" {
		return ""
	}
	cleaned := filepath.Clean(path)
	if cleaned == "" {
		return path
	}
	return cleaned
}

// IsValidShimName reports whether name is a safe single path component for a shim binary.
func IsValidShimName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "/\\\x00")
}

// IsReservedEnvKey reports whether key is managed by VibeValley and cannot be
// overwritten by a hook template's Env map.
func IsReservedEnvKey(key string) bool {
	switch key {
	case "PATH",
		"ZDOTDIR",
		"HOME",
		"TERM",
		"TERM_PROGRAM",
		"COLORTERM",
		EnvShimZdotdir,
		EnvOrigZdotdir,
		EnvTermHistoryFile,
		EnvTermHookZsh,
		EnvTermHookBash,
		EnvTermHookFish,
		EnvTermHookPwsh,
		EnvActiveHooks:
		return true
	default:
		return false
	}
}

// Catalog returns all available hook templates (built-in presets + custom hooks).
func (c *TerminalHooksConfig) Catalog() []TerminalHookTemplate {
	out := make([]TerminalHookTemplate, 0, len(AllBuiltinPresets)+len(c.CustomHooks))
	for _, preset := range AllBuiltinPresets {
		out = append(out, preset.Template())
	}
	for _, custom := range c.CustomHooks {
		id, ok := NormalizeHookID(custom.ID)
		if !ok {
			continue
		}
		norm := custom.Clone()
		norm.ID = id
		if strings.TrimSpace(norm.Label) == "" {
			norm.Label = id
		}
		replaced := false
		for i := range out {
			if out[i].ID == id {
				out[i] = norm
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, norm)
		}
	}
	return out
}

// FindTemplate locates a hook template by ID in the catalog.
func (c *TerminalHooksConfig) FindTemplate(id string) (TerminalHookTemplate, bool) {
	norm, ok := NormalizeHookID(id)
	if !ok {
		return TerminalHookTemplate{}, false
	}
	for _, t := range c.Catalog() {
		if t.ID == norm {
			return t, true
		}
	}
	return TerminalHookTemplate{}, false
}

// WorkspaceEnabledHooks returns the sorted set of enabled hook IDs for workspaceRoot.
func (c *TerminalHooksConfig) WorkspaceEnabledHooks(workspaceRoot string) []string {
	if workspaceRoot == "" || len(c.Workspaces) == 0 {
		return nil
	}
	key := NormalizeWorkspaceKey(workspaceRoot)
	ws, ok := c.Workspaces[key]
	if !ok || len(ws.EnabledHooks) == 0 {
		return nil
	}
	out := slices.Clone(ws.EnabledHooks)
	slices.Sort(out)
	return slices.Compact(out)
}

// IsWorkspaceHookEnabled reports whether hookID is enabled by default for workspaceRoot.
func (c *TerminalHooksConfig) IsWorkspaceHookEnabled(workspaceRoot, hookID string) bool {
	id, ok := NormalizeHookID(hookID)
	if !ok {
		return false
	}
	return slices.Contains(c.WorkspaceEnabledHooks(workspaceRoot), id)
}

// SetWorkspaceHookEnabled toggles a workspace default hook.
func (c *TerminalHooksConfig) SetWorkspaceHookEnabled(workspaceRoot, hookID string, enabled bool) {
	id, ok := NormalizeHookID(hookID)
	if !ok {
		return
	}
	key := NormalizeWorkspaceKey(workspaceRoot)
	if enabled {
		if c.Workspaces == nil {
			c.Workspaces = make(map[string]WorkspaceHookConfig)
		}
		entry := c.Workspaces[key]
		entry.EnabledHooks = insertSortedUnique(entry.EnabledHooks, id)
		c.Workspaces[key] = entry
	} else if entry, exists := c.Workspaces[key]; exists {
		entry.EnabledHooks = removeSortedString(entry.EnabledHooks, id)
		if len(entry.EnabledHooks) == 0 {
			delete(c.Workspaces, key)
		} else {
			c.Workspaces[key] = entry
		}
	}
}

// UpsertCustomHook inserts or updates a custom hook template.
func (c *TerminalHooksConfig) UpsertCustomHook(template TerminalHookTemplate) (string, bool) {
	id, ok := NormalizeHookID(template.ID)
	if !ok {
		return "", false
	}
	norm := template.Clone()
	norm.ID = id
	if strings.TrimSpace(norm.Label) == "" {
		norm.Label = id
	}
	for i := range c.CustomHooks {
		if existingID, ok := NormalizeHookID(c.CustomHooks[i].ID); ok && existingID == id {
			c.CustomHooks[i] = norm
			return id, true
		}
	}
	c.CustomHooks = append(c.CustomHooks, norm)
	return id, true
}

// RemoveCustomHook removes a custom hook and cleans up any workspace references.
func (c *TerminalHooksConfig) RemoveCustomHook(hookID string) bool {
	id, ok := NormalizeHookID(hookID)
	if !ok {
		return false
	}
	before := len(c.CustomHooks)
	c.CustomHooks = slices.DeleteFunc(c.CustomHooks, func(t TerminalHookTemplate) bool {
		existingID, ok := NormalizeHookID(t.ID)
		return ok && existingID == id
	})
	for key, ws := range c.Workspaces {
		ws.EnabledHooks = removeSortedString(ws.EnabledHooks, id)
		if len(ws.EnabledHooks) == 0 {
			delete(c.Workspaces, key)
		} else {
			c.Workspaces[key] = ws
		}
	}
	return len(c.CustomHooks) != before
}

// ResolveForTab resolves the effective hooks for a terminal tab by combining
// workspace defaults with per-tab overrides.
func (c *TerminalHooksConfig) ResolveForTab(workspaceRoot string, overrides TabHookOverrides) ResolvedTerminalHooks {
	wsEnabled := c.WorkspaceEnabledHooks(workspaceRoot)
	effective := make(map[string]HookSource)
	for _, id := range wsEnabled {
		if norm, ok := NormalizeHookID(id); ok {
			effective[norm] = HookSourceWorkspace
		}
	}
	for _, id := range overrides.Disable {
		if norm, ok := NormalizeHookID(id); ok {
			delete(effective, norm)
		}
	}
	for _, id := range overrides.Enable {
		if norm, ok := NormalizeHookID(id); ok {
			src := HookSourceTab
			if slices.Contains(wsEnabled, norm) {
				src = HookSourceWorkspace
			}
			effective[norm] = src
		}
	}
	if len(effective) == 0 {
		return ResolvedTerminalHooks{
			WorkspaceRoot: workspaceRoot,
		}
	}

	keys := make([]string, 0, len(effective))
	for id := range effective {
		keys = append(keys, id)
	}
	slices.Sort(keys)

	catalog := c.Catalog()
	active := make([]ActiveHookInfo, 0, len(keys))
	templates := make([]TerminalHookTemplate, 0, len(keys))
	for _, id := range keys {
		for _, tmpl := range catalog {
			if tmpl.ID == id {
				active = append(active, ActiveHookInfo{
					ID:     tmpl.ID,
					Label:  tmpl.Label,
					Source: effective[id],
				})
				templates = append(templates, tmpl)
				break
			}
		}
	}
	return ResolvedTerminalHooks{
		Active:        active,
		Templates:     templates,
		WorkspaceRoot: workspaceRoot,
	}
}

func insertSortedUnique(list []string, item string) []string {
	if slices.Contains(list, item) {
		return list
	}
	list = append(list, item)
	slices.Sort(list)
	return list
}

func removeSortedString(list []string, item string) []string {
	return slices.DeleteFunc(list, func(s string) bool {
		return s == item
	})
}
