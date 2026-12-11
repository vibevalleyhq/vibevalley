package vivianplugin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/agent/harness"
)

// LoadError records one non-fatal plugin load failure encountered during Reload.
type LoadError struct {
	Dir string
	Err error
}

// ReloadReport summarizes the outcome of Manager.Reload.
type ReloadReport struct {
	Loaded  []string
	Removed []string
	Errors  []LoadError
}

// Manager discovers, loads, hot-reloads, and tears down Vivian JS/TS plugins
// across ordered plugin directories (later directories override earlier ones
// on matching plugin names, e.g. workspace plugins override global plugins).
type Manager struct {
	mu      sync.Mutex
	dirs    []string
	host    HostConfig
	harness *harness.Harness
	active  map[string]*Plugin
}

// NewManager creates a Vivian plugin Manager bound to h (may be nil for standalone inspection).
func NewManager(h *harness.Harness, dirs []string, host HostConfig) *Manager {
	if host.KV == nil {
		host.KV = NewMemoryKVStore()
	}
	cleanDirs := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if t := strings.TrimSpace(d); t != "" {
			cleanDirs = append(cleanDirs, t)
		}
	}
	return &Manager{
		dirs:    cleanDirs,
		host:    host,
		harness: h,
		active:  make(map[string]*Plugin),
	}
}

// Reload scans all configured directories, loads every valid plugin, replaces
// changed plugins on the Harness, unregisters removed plugins, and closes old
// plugin actor goroutines cleanly.
func (m *Manager) Reload(ctx context.Context) ReloadReport {
	m.mu.Lock()
	defer m.mu.Unlock()

	var report ReloadReport
	discovered := make(map[string]string) // plugin manifest name -> plugin dir
	for _, root := range m.dirs {
		entries, err := os.ReadDir(root)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			report.Errors = append(report.Errors, LoadError{Dir: root, Err: err})
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			subDir := filepath.Join(root, ent.Name())
			manifest, _, err := LoadManifest(subDir)
			if err != nil {
				report.Errors = append(report.Errors, LoadError{Dir: subDir, Err: err})
				continue
			}
			discovered[manifest.Name] = subDir
		}
	}

	nextActive := make(map[string]*Plugin, len(discovered))
	names := make([]string, 0, len(discovered))
	for name := range discovered {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		dir := discovered[name]
		p, err := LoadDir(ctx, dir, m.host)
		if err != nil {
			report.Errors = append(report.Errors, LoadError{Dir: dir, Err: err})
			if prev, ok := m.active[name]; ok {
				nextActive[name] = prev
			}
			continue
		}
		if prev, ok := m.active[name]; ok {
			prev.Close()
		}
		if m.harness != nil {
			m.harness.RegisterExtension(p)
		}
		nextActive[name] = p
		report.Loaded = append(report.Loaded, name)
	}

	for name, prev := range m.active {
		if _, kept := nextActive[name]; kept {
			continue
		}
		if m.harness != nil {
			m.harness.UnregisterExtension(prev.Name())
		}
		prev.Close()
		report.Removed = append(report.Removed, name)
	}
	sort.Strings(report.Removed)
	m.active = nextActive
	return report
}

// Plugins returns a sorted snapshot of currently active plugins.
func (m *Manager) Plugins() []*Plugin {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := make([]string, 0, len(m.active))
	for k := range m.active {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]*Plugin, 0, len(names))
	for _, k := range names {
		out = append(out, m.active[k])
	}
	return out
}

// Get returns the active plugin with the given manifest name, if loaded.
func (m *Manager) Get(name string) (*Plugin, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.active[name]
	return p, ok
}

// Close unregisters and shuts down all active plugins.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, p := range m.active {
		if m.harness != nil {
			m.harness.UnregisterExtension(p.Name())
		}
		p.Close()
		delete(m.active, name)
	}
}

// FormatSummary formats a compact human-readable status summary of active plugins.
func (m *Manager) FormatSummary() string {
	plugins := m.Plugins()
	if len(plugins) == 0 {
		return "no Vivian plugins loaded"
	}
	parts := make([]string, 0, len(plugins))
	for _, p := range plugins {
		parts = append(parts, fmt.Sprintf("%s (tools=%d commands=%d)", p.manifest.Name, len(p.tools), len(p.commands)))
	}
	return strings.Join(parts, ", ")
}
