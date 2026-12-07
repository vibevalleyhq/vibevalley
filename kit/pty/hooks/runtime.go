package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

var hookTmpCounter atomic.Uint64

// EnvTarget abstracts setting/unsetting environment variables on a command builder.
type EnvTarget interface {
	SetEnv(key, value string)
	UnsetEnv(key string)
}

// HookRuntime is the cleanup handle for per-tab isolated temp shims and
// shell integration scripts. Calling Close removes the isolated directory.
type HookRuntime struct {
	dir    string
	mu     sync.Mutex
	closed bool
}

// Dir returns the isolated runtime directory path.
func (r *HookRuntime) Dir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// Close removes the isolated runtime directory idempotently.
func (r *HookRuntime) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.dir == "" {
		return nil
	}
	r.closed = true
	err := os.RemoveAll(r.dir)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func createIsolatedTempDir() (string, error) {
	seq := hookTmpCounter.Add(1)
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("v-term-hooks-%d-%d", os.Getpid(), seq))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func prependPathValue(basePath string, hasBase bool, prefixDirs []string) (string, bool) {
	if len(prefixDirs) == 0 {
		return "", false
	}
	entries := make([]string, 0, len(prefixDirs)+8)
	for _, p := range prefixDirs {
		if p != "" && !slices.Contains(entries, p) {
			entries = append(entries, p)
		}
	}
	if hasBase && basePath != "" {
		for _, p := range filepath.SplitList(basePath) {
			if p != "" && !slices.Contains(entries, p) {
				entries = append(entries, p)
			}
		}
	}
	if len(entries) == 0 {
		return "", false
	}
	return strings.Join(entries, string(os.PathListSeparator)), true
}

// ApplyHooks applies scoped hooks to target for a single PTY spawn.
//
// When hooks.IsEmpty(), this is a zero-overhead no-op: zero env vars added,
// zero PATH modifications, zero temp directories created, and zero hook files written.
func ApplyHooks(
	target EnvTarget,
	env []EnvVar,
	resolved ResolvedTerminalHooks,
	historyZdotdirActive bool,
	ensureZdotdir func(shimDir string) error,
	forwardZdotdir func(target EnvTarget, env []EnvVar, shimDir string),
) (*HookRuntime, error) {
	if resolved.IsEmpty() {
		return nil, nil
	}

	for _, kv := range resolved.ScopedEnvVars() {
		target.SetEnv(kv.Key, kv.Value)
	}

	var shims []PathShimSpec
	var prependDirs []string
	var zshChunks, bashChunks, fishChunks, pwshChunks []string

	for _, tmpl := range resolved.Templates {
		for _, shim := range tmpl.Shims {
			if IsValidShimName(shim.Name) && shim.Script != "" {
				shims = append(shims, shim)
			}
		}
		for _, dir := range tmpl.PrependPathDirs {
			if dir != "" && !slices.Contains(prependDirs, dir) {
				prependDirs = append(prependDirs, dir)
			}
		}
		if s := strings.TrimSpace(tmpl.ZshScript); s != "" {
			zshChunks = append(zshChunks, fmt.Sprintf("# hook: %s\n%s\n", tmpl.ID, s))
		}
		if s := strings.TrimSpace(tmpl.BashScript); s != "" {
			bashChunks = append(bashChunks, fmt.Sprintf("# hook: %s\n%s\n", tmpl.ID, s))
		}
		if s := strings.TrimSpace(tmpl.FishScript); s != "" {
			fishChunks = append(fishChunks, fmt.Sprintf("# hook: %s\n%s\n", tmpl.ID, s))
		}
		if s := strings.TrimSpace(tmpl.PwshScript); s != "" {
			pwshChunks = append(pwshChunks, fmt.Sprintf("# hook: %s\n%s\n", tmpl.ID, s))
		}
	}

	needsRuntimeDir := len(shims) > 0 || len(zshChunks) > 0 || len(bashChunks) > 0 || len(fishChunks) > 0 || len(pwshChunks) > 0
	var rt *HookRuntime
	if needsRuntimeDir {
		dir, err := createIsolatedTempDir()
		if err != nil {
			return nil, err
		}
		rt = &HookRuntime{dir: dir}
	}

	cleanupOnErr := func(err error) (*HookRuntime, error) {
		if rt != nil {
			_ = rt.Close()
		}
		return nil, err
	}

	if rt != nil {
		if len(shims) > 0 {
			binDir := filepath.Join(rt.dir, "bin")
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				return cleanupOnErr(err)
			}
			for _, shim := range shims {
				path := filepath.Join(binDir, shim.Name)
				if err := os.WriteFile(path, []byte(shim.Script), 0o755); err != nil {
					return cleanupOnErr(err)
				}
				if runtime.GOOS != "windows" {
					if err := os.Chmod(path, 0o755); err != nil {
						return cleanupOnErr(err)
					}
				}
			}
			prependDirs = append([]string{binDir}, prependDirs...)
		}

		if len(zshChunks) > 0 {
			hookZsh := filepath.Join(rt.dir, "hook.zsh")
			if err := os.WriteFile(hookZsh, []byte(strings.Join(zshChunks, "\n")), 0o600); err != nil {
				return cleanupOnErr(err)
			}
			target.SetEnv(EnvTermHookZsh, hookZsh)
			if !historyZdotdirActive && ensureZdotdir != nil && forwardZdotdir != nil {
				zdotdir := filepath.Join(rt.dir, "zdotdir")
				if err := ensureZdotdir(zdotdir); err != nil {
					return cleanupOnErr(err)
				}
				forwardZdotdir(target, env, zdotdir)
			}
		}

		if len(bashChunks) > 0 {
			hookBash := filepath.Join(rt.dir, "hook.bash")
			if err := os.WriteFile(hookBash, []byte(strings.Join(bashChunks, "\n")), 0o600); err != nil {
				return cleanupOnErr(err)
			}
			target.SetEnv(EnvTermHookBash, hookBash)
		}

		if len(fishChunks) > 0 {
			hookFish := filepath.Join(rt.dir, "hook.fish")
			if err := os.WriteFile(hookFish, []byte(strings.Join(fishChunks, "\n")), 0o600); err != nil {
				return cleanupOnErr(err)
			}
			target.SetEnv(EnvTermHookFish, hookFish)
		}

		if len(pwshChunks) > 0 {
			hookPwsh := filepath.Join(rt.dir, "hook.ps1")
			if err := os.WriteFile(hookPwsh, []byte(strings.Join(pwshChunks, "\n")), 0o600); err != nil {
				return cleanupOnErr(err)
			}
			target.SetEnv(EnvTermHookPwsh, hookPwsh)
		}
	}

	if len(prependDirs) > 0 {
		basePath := ""
		hasBase := false
		for i := len(env) - 1; i >= 0; i-- {
			if env[i].Key == "PATH" {
				basePath = env[i].Value
				hasBase = true
				break
			}
		}
		if !hasBase {
			basePath, hasBase = os.LookupEnv("PATH")
		}
		if joined, ok := prependPathValue(basePath, hasBase, prependDirs); ok {
			target.SetEnv("PATH", joined)
		}
	}

	return rt, nil
}
