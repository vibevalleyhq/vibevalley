package vivianplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	"vibevalley.dev/vibevalley/pkg/js"
)

const (
	defaultMaxFSReadBytes  = 512 << 10 // 512 KiB per read
	defaultMaxFSWriteBytes = 512 << 10 // 512 KiB per write
	defaultMaxFSListItems  = 512
)

// KVStore provides plugin-scoped key-value persistence.
type KVStore interface {
	Get(plugin, key string) (string, bool)
	Set(plugin, key, value string) error
	Delete(plugin, key string) error
	Keys(plugin string) []string
}

// MemoryKVStore is a thread-safe in-memory KVStore scoped by plugin name.
type MemoryKVStore struct {
	mu   sync.RWMutex
	data map[string]map[string]string
}

// NewMemoryKVStore creates an empty MemoryKVStore.
func NewMemoryKVStore() *MemoryKVStore {
	return &MemoryKVStore{data: make(map[string]map[string]string)}
}

func (s *MemoryKVStore) Get(plugin, key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[plugin][key]
	return v, ok
}

func (s *MemoryKVStore) Set(plugin, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data[plugin] == nil {
		s.data[plugin] = make(map[string]string)
	}
	s.data[plugin][key] = value
	return nil
}

func (s *MemoryKVStore) Delete(plugin, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data[plugin], key)
	return nil
}

func (s *MemoryKVStore) Keys(plugin string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.data[plugin]
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// HostConfig defines the capability envelope and host bindings available to a Vivian plugin.
type HostConfig struct {
	// WorkspaceRoot jails vivian.fs operations. Empty disables filesystem access even if requested.
	WorkspaceRoot string
	// AllowedCapabilities caps which manifest capabilities the host grants.
	// Nil defaults to DefaultSafeCapabilities (no fs:read / fs:write unless explicitly allowed).
	AllowedCapabilities []Capability
	// UI handles declarative notifications, confirmations, and status badges.
	UI *core.PluginUI
	// KV stores plugin-scoped key/value state. Nil creates a per-plugin MemoryKVStore.
	KV KVStore
	// Limits configures CPU/wall-clock timeout, memory, and output quotas for the moejs sandbox.
	Limits js.Limits
	// Logger receives plugin log lines. Nil falls back to slog.Default().
	Logger *slog.Logger
	// Browser optionally supplies the pure-Go CDP Browser Use engine for vivian.browser bindings.
	Browser *browser.Engine
	// Computer optionally supplies the pure-Go desktop Computer Use engine for vivian.computer bindings.
	Computer *computer.Engine
}

func (c HostConfig) effectiveCaps(requested []Capability) map[Capability]bool {
	allowed := c.AllowedCapabilities
	if allowed == nil {
		allowed = DefaultSafeCapabilities
	}
	granted := make(map[Capability]bool, len(requested))
	for _, capName := range requested {
		if slices.Contains(allowed, capName) {
			granted[capName] = true
		}
	}
	if strings.TrimSpace(c.WorkspaceRoot) == "" {
		delete(granted, CapFSRead)
		delete(granted, CapFSWrite)
	}
	return granted
}

// resolveJailedWorkspacePath resolves rel inside root, rejecting traversal and symlink escapes.
func resolveJailedWorkspacePath(root, rel string, allowMissingLeaf bool) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("workspace root is not configured")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = realRoot
	}
	cleaned := strings.TrimSpace(rel)
	if cleaned == "" || cleaned == "." {
		return absRoot, nil
	}
	if filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("absolute path %q is disallowed; use workspace-relative paths", rel)
	}
	candidate := filepath.Clean(filepath.Join(absRoot, filepath.FromSlash(cleaned)))
	if !isWithinDir(absRoot, candidate) {
		return "", fmt.Errorf("path %q escapes workspace root", rel)
	}
	if realTarget, err := filepath.EvalSymlinks(candidate); err == nil {
		if !isWithinDir(absRoot, realTarget) {
			return "", fmt.Errorf("symlink %q escapes workspace root", rel)
		}
		return realTarget, nil
	} else if !allowMissingLeaf || !os.IsNotExist(err) {
		return "", err
	}
	parent := filepath.Dir(candidate)
	if realParent, err := filepath.EvalSymlinks(parent); err == nil {
		if !isWithinDir(absRoot, realParent) {
			return "", fmt.Errorf("parent symlink for %q escapes workspace root", rel)
		}
		return filepath.Join(realParent, filepath.Base(candidate)), nil
	}
	return candidate, nil
}

func isWithinDir(root, target string) bool {
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+string(filepath.Separator))
}

func buildFSObject(sb *js.Sandbox, workspaceRoot string, canRead, canWrite bool) *js.ObjectBuilder {
	fsObj := sb.NewObject()
	fsObj.SetFunc("read", func(relPath string) (string, error) {
		if !canRead {
			return "", fmt.Errorf("capability %q not granted", CapFSRead)
		}
		target, err := resolveJailedWorkspacePath(workspaceRoot, relPath, false)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(target)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", fmt.Errorf("%q is a directory", relPath)
		}
		if info.Size() > defaultMaxFSReadBytes {
			return "", fmt.Errorf("file %q exceeds max read size (%d bytes)", relPath, defaultMaxFSReadBytes)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return "", err
		}
		return string(data), nil
	})
	fsObj.SetFunc("exists", func(relPath string) (bool, error) {
		if !canRead {
			return false, fmt.Errorf("capability %q not granted", CapFSRead)
		}
		target, err := resolveJailedWorkspacePath(workspaceRoot, relPath, true)
		if err != nil {
			return false, err
		}
		_, stErr := os.Stat(target)
		return stErr == nil, nil
	})
	fsObj.SetTool("list", func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if !canRead {
			return nil, fmt.Errorf("capability %q not granted", CapFSRead)
		}
		var relPath string
		if len(raw) > 0 && string(raw) != "null" {
			_ = json.Unmarshal(raw, &relPath)
		}
		target, err := resolveJailedWorkspacePath(workspaceRoot, relPath, false)
		if err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return nil, err
		}
		type dirEntryDTO struct {
			Name  string `json:"name"`
			IsDir bool   `json:"isDir"`
		}
		limit := min(len(entries), defaultMaxFSListItems)
		out := make([]dirEntryDTO, 0, limit)
		for i := range limit {
			out = append(out, dirEntryDTO{
				Name:  entries[i].Name(),
				IsDir: entries[i].IsDir(),
			})
		}
		return json.Marshal(out)
	})
	fsObj.SetFunc("write", func(relPath, content string) error {
		if !canWrite {
			return fmt.Errorf("capability %q not granted", CapFSWrite)
		}
		if len(content) > defaultMaxFSWriteBytes {
			return fmt.Errorf("write to %q exceeds max size (%d bytes)", relPath, defaultMaxFSWriteBytes)
		}
		target, err := resolveJailedWorkspacePath(workspaceRoot, relPath, true)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, []byte(content), 0o644)
	})
	return fsObj.Freeze()
}

func buildKVObject(sb *js.Sandbox, pluginName string, kv KVStore, enabled bool) *js.ObjectBuilder {
	kvObj := sb.NewObject()
	kvObj.SetFunc("get", func(key string) (any, error) {
		if !enabled {
			return nil, fmt.Errorf("capability %q not granted", CapKV)
		}
		v, ok := kv.Get(pluginName, key)
		if !ok {
			return nil, nil
		}
		return v, nil
	})
	kvObj.SetFunc("set", func(key, value string) error {
		if !enabled {
			return fmt.Errorf("capability %q not granted", CapKV)
		}
		return kv.Set(pluginName, key, value)
	})
	kvObj.SetFunc("delete", func(key string) error {
		if !enabled {
			return fmt.Errorf("capability %q not granted", CapKV)
		}
		return kv.Delete(pluginName, key)
	})
	kvObj.SetTool("keys", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
		if !enabled {
			return nil, fmt.Errorf("capability %q not granted", CapKV)
		}
		return json.Marshal(kv.Keys(pluginName))
	})
	return kvObj.Freeze()
}

func buildUIObject(sb *js.Sandbox, ui *core.PluginUI, enabled bool) *js.ObjectBuilder {
	uiObj := sb.NewObject()
	uiObj.SetFunc("notify", func(level, message string) error {
		if !enabled {
			return fmt.Errorf("capability %q not granted", CapUI)
		}
		if ui != nil && ui.Notify != nil {
			ui.Notify(level, message)
		}
		return nil
	})
	uiObj.SetFunc("setStatus", func(key, text string) error {
		if !enabled {
			return fmt.Errorf("capability %q not granted", CapUI)
		}
		if ui != nil && ui.SetStatus != nil {
			ui.SetStatus(key, text)
		}
		return nil
	})
	uiObj.SetTool("confirm", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if !enabled {
			return nil, fmt.Errorf("capability %q not granted", CapUI)
		}
		var req struct {
			Title   string `json:"title"`
			Message string `json:"message"`
		}
		if len(raw) > 0 && string(raw) != "null" {
			_ = json.Unmarshal(raw, &req)
		}
		if ui == nil || ui.Confirm == nil {
			return json.Marshal(false)
		}
		ok, err := ui.Confirm(ctx, req.Title, req.Message)
		if err != nil {
			return nil, err
		}
		return json.Marshal(ok)
	})
	return uiObj.Freeze()
}

func buildLogObject(sb *js.Sandbox, pluginName string, logger *slog.Logger) *js.ObjectBuilder {
	if logger == nil {
		logger = slog.Default()
	}
	logObj := sb.NewObject()
	logObj.SetFunc("info", func(msg string) {
		logger.Info(msg, slog.String("vivian_plugin", pluginName))
	})
	logObj.SetFunc("warn", func(msg string) {
		logger.Warn(msg, slog.String("vivian_plugin", pluginName))
	})
	logObj.SetFunc("error", func(msg string) {
		logger.Error(msg, slog.String("vivian_plugin", pluginName))
	})
	return logObj.Freeze()
}
