package pty

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/kit/pty/hooks"
)

const (
	EnvTermHistoryFile = hooks.EnvTermHistoryFile
	EnvOrigZdotdir     = hooks.EnvOrigZdotdir
	EnvShimZdotdir     = hooks.EnvShimZdotdir
)

const zshenvShim = `# Managed by VibeValley; transparently forwards to the user's real .zshenv.
typeset -g _vv_prev_zdotdir="${VV_ORIG_ZDOTDIR:-}"
if [[ -n "$_vv_prev_zdotdir" ]]; then
  export ZDOTDIR="$_vv_prev_zdotdir"
else
  unset ZDOTDIR
fi
unset _vv_prev_zdotdir
if [[ -r "${ZDOTDIR:-$HOME}/.zshenv" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zshenv"
fi
if [[ -n "${ZDOTDIR:-}" && "$ZDOTDIR" != "${VV_SHIM_ZDOTDIR:-}" ]]; then
  export VV_ORIG_ZDOTDIR="$ZDOTDIR"
fi
if [[ -n "${VV_SHIM_ZDOTDIR:-}" ]]; then
  export ZDOTDIR="$VV_SHIM_ZDOTDIR"
fi
`

const zprofileShim = `# Managed by VibeValley; transparently forwards to the user's real .zprofile.
if [[ -n "${VV_ORIG_ZDOTDIR:-}" ]]; then
  export ZDOTDIR="$VV_ORIG_ZDOTDIR"
else
  unset ZDOTDIR
fi
if [[ -r "${ZDOTDIR:-$HOME}/.zprofile" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zprofile"
fi
if [[ -n "${ZDOTDIR:-}" && "$ZDOTDIR" != "${VV_SHIM_ZDOTDIR:-}" ]]; then
  export VV_ORIG_ZDOTDIR="$ZDOTDIR"
fi
if [[ -n "${VV_SHIM_ZDOTDIR:-}" ]]; then
  export ZDOTDIR="$VV_SHIM_ZDOTDIR"
fi
`

const zshrcShim = `# Managed by VibeValley; forwards to user .zshrc and persists per-tab history.
if [[ -n "${VV_ORIG_ZDOTDIR:-}" ]]; then
  export ZDOTDIR="$VV_ORIG_ZDOTDIR"
else
  unset ZDOTDIR
fi
# /etc/zshrc on macOS defaults HISTFILE to ${ZDOTDIR:-$HOME}/.zsh_history before .zshrc runs.
if [[ -n "${VV_SHIM_ZDOTDIR:-}" && "${HISTFILE:-}" == "$VV_SHIM_ZDOTDIR/.zsh_history" ]]; then
  HISTFILE="${ZDOTDIR:-$HOME}/.zsh_history"
fi
if [[ -r "${ZDOTDIR:-$HOME}/.zshrc" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zshrc"
fi
if [[ -n "${VV_TERM_HISTORY_FILE:-}" ]]; then
  (( ${HISTSIZE:-0} < 1000 )) && HISTSIZE=10000
  (( ${SAVEHIST:-0} < 1000 )) && SAVEHIST=10000
  builtin setopt INC_APPEND_HISTORY
  builtin zmodload -F zsh/datetime p:EPOCHSECONDS 2>/dev/null || true

  _vv_load_tab_history() {
    builtin emulate -L zsh
    # Runs in the first precmd so fc -R appends after zsh loads global $HISTFILE.
    if [[ -n "${VV_TERM_HISTORY_FILE:-}" && -r "$VV_TERM_HISTORY_FILE" ]]; then
      builtin fc -R "$VV_TERM_HISTORY_FILE"
    fi
    precmd_functions=( ${precmd_functions:#_vv_load_tab_history} )
    builtin unfunction _vv_load_tab_history 2>/dev/null || true
  }

  _vv_append_tab_history() {
    builtin emulate -L zsh
    [[ -n "${VV_TERM_HISTORY_FILE:-}" ]] || return 0
    local line="${1%$'\n'}"
    [[ -z "${line//[[:space:]]/}" ]] && return 0
    [[ -o HIST_IGNORE_SPACE && "$line" == [[:space:]]* ]] && return 0
    local escaped="${line//$'\n'/\\$'\n'}"
    local ts="${EPOCHSECONDS:-$(command date +%s 2>/dev/null || printf 0)}"
    local dir="${VV_TERM_HISTORY_FILE:h}"
    [[ -d "$dir" ]] || command mkdir -p -- "$dir" 2>/dev/null || return 0
    builtin print -r -- ": ${ts}:0;${escaped}" >>| "$VV_TERM_HISTORY_FILE" 2>/dev/null || true
    return 0
  }

  builtin typeset -ga precmd_functions zshaddhistory_functions
  precmd_functions+=(_vv_load_tab_history)
  zshaddhistory_functions+=(_vv_append_tab_history)
fi
if [[ -n "${VV_TERM_HOOK_ZSH:-}" && -r "$VV_TERM_HOOK_ZSH" ]]; then
  builtin source "$VV_TERM_HOOK_ZSH"
fi
`

const zloginShim = `# Managed by VibeValley; forwards to user .zlogin (for non-interactive login shells).
if [[ -n "${VV_ORIG_ZDOTDIR:-}" ]]; then
  export ZDOTDIR="$VV_ORIG_ZDOTDIR"
else
  unset ZDOTDIR
fi
if [[ -r "${ZDOTDIR:-$HOME}/.zlogin" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zlogin"
fi
if [[ ! -o interactive && -n "${VV_SHIM_ZDOTDIR:-}" ]]; then
  export ZDOTDIR="$VV_SHIM_ZDOTDIR"
fi
`

const zlogoutShim = `# Managed by VibeValley; forwards to user .zlogout.
if [[ -r "${VV_ORIG_ZDOTDIR:-$HOME}/.zlogout" ]]; then
  builtin source "${VV_ORIG_ZDOTDIR:-$HOME}/.zlogout"
fi
`

type shimFile struct {
	name     string
	contents string
}

var zdotdirShimFiles = []shimFile{
	{name: ".zshenv", contents: zshenvShim},
	{name: ".zprofile", contents: zprofileShim},
	{name: ".zshrc", contents: zshrcShim},
	{name: ".zlogin", contents: zloginShim},
	{name: ".zlogout", contents: zlogoutShim},
}

var (
	shimWriteMu sync.Mutex
	tmpSeq      atomic.Uint64
)

// HistoryDirFor returns the directory holding per-tab history files and the shared zdotdir shim.
func HistoryDirFor(dataDir string) string {
	return filepath.Join(dataDir, "terminal-history")
}

// ShimDirFor returns the shared ZDOTDIR shim directory under dataDir.
func ShimDirFor(dataDir string) string {
	return filepath.Join(HistoryDirFor(dataDir), "zdotdir")
}

// HistoryFileFor returns the sanitized per-tab zsh history file path inside historyDir.
func HistoryFileFor(historyDir, terminalID string) string {
	var b strings.Builder
	b.Grow(len(terminalID))
	for _, r := range terminalID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		name = "default"
	}
	return filepath.Join(historyDir, name+".zsh_history")
}

// ConfigureHistoryEnv appends ZDOTDIR shim parameters to a terminal spawn environment slice.
func ConfigureHistoryEnv(env *[]EnvVar, shimDir, historyFile string) {
	*env = slices.DeleteFunc(*env, func(v EnvVar) bool {
		return v.Key == EnvShimZdotdir || v.Key == EnvTermHistoryFile
	})
	*env = append(*env,
		EnvVar{Key: EnvShimZdotdir, Value: shimDir},
		EnvVar{Key: EnvTermHistoryFile, Value: historyFile},
	)
}

// EnsureZdotdir ensures the isolated ZDOTDIR shim files exist and match the current scripts.
func EnsureZdotdir(shimDir string) error {
	shimWriteMu.Lock()
	defer shimWriteMu.Unlock()
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		return err
	}
	for _, f := range zdotdirShimFiles {
		if err := writeIfChanged(filepath.Join(shimDir, f.name), f.contents); err != nil {
			return err
		}
	}
	return nil
}

// RemoveHistoryFile deletes a closed tab's history file, ignoring missing files.
func RemoveHistoryFile(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeIfChanged(path, contents string) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == contents {
		return nil
	}
	seq := tmpSeq.Add(1)
	base := filepath.Base(path)
	if base == "" || base == "." {
		base = "shim"
	}
	tmp := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.tmp.%d.%d", base, os.Getpid(), seq))
	if err := os.WriteFile(tmp, []byte(contents), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func applyPtyHistoryEnv(cmd *CommandBuilder, env []EnvVar) bool {
	var shimDir string
	for _, kv := range env {
		cmd.Env(kv.Key, kv.Value)
		if kv.Key == EnvShimZdotdir {
			shimDir = kv.Value
		}
	}
	if shimDir == "" {
		return false
	}
	if err := EnsureZdotdir(shimDir); err != nil {
		return false
	}
	ApplyZdotdirForwarding(cmd, env, shimDir)
	return true
}

// ApplyZdotdirForwarding preserves the user's original ZDOTDIR in VV_ORIG_ZDOTDIR
// and points ZDOTDIR and VV_SHIM_ZDOTDIR at shimDir.
func ApplyZdotdirForwarding(target hooks.EnvTarget, env []EnvVar, shimDir string) {
	var explicitOrig, explicitZdot string
	for i := len(env) - 1; i >= 0; i-- {
		if explicitOrig == "" && env[i].Key == EnvOrigZdotdir {
			explicitOrig = env[i].Value
		}
		if explicitZdot == "" && env[i].Key == "ZDOTDIR" {
			explicitZdot = env[i].Value
		}
	}

	orig := ""
	switch {
	case explicitOrig != "" && explicitOrig != shimDir:
		orig = explicitOrig
	case explicitZdot != "" && explicitZdot != shimDir:
		orig = explicitZdot
	default:
		if v, ok := os.LookupEnv("ZDOTDIR"); ok && v != "" && v != shimDir {
			orig = v
		}
	}

	if orig != "" {
		target.SetEnv(EnvOrigZdotdir, orig)
	} else {
		target.UnsetEnv(EnvOrigZdotdir)
	}
	target.SetEnv(EnvShimZdotdir, shimDir)
	target.SetEnv("ZDOTDIR", shimDir)
}

// ApplyPtyHooks is a convenience wrapper around hooks.ApplyHooks using kit/pty's
// built-in ZDOTDIR shim manager.
func ApplyPtyHooks(cmd *CommandBuilder, env []EnvVar, resolved ResolvedTerminalHooks, historyActive bool) (*HookRuntime, error) {
	return hooks.ApplyHooks(cmd, env, resolved, historyActive, EnsureZdotdir, ApplyZdotdirForwarding)
}
