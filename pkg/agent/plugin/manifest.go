// Package plugin implements the Vivian JS/TS plugin runtime and progressive
// 2-tool gateway powered by pkg/js (pure-Go moejs capability sandbox).
//
// Plugins are authored as zero-build TypeScript (.ts) or JavaScript (.js) ESM
// modules exporting a default setup function:
//
//	export default function (vivian) {
//	  vivian.registerTool({ ... });
//	  vivian.registerCommand({ ... });
//	  vivian.addSection({ key: "...", content: "..." });
//	  vivian.on("before_tool", (ev) => ({ action: "continue" }));
//	}
//
// Each plugin runs inside its own isolated moejs realm driven by a dedicated
// single-goroutine actor with preemptive timeout/memory limits and explicit
// capability-based host bindings (zero ambient I/O).
package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Capability identifies one explicit host capability a Vivian plugin may request.
type Capability string

const (
	CapTools           Capability = "tools"
	CapHooks           Capability = "hooks"
	CapCommands        Capability = "commands"
	CapSections        Capability = "sections"
	CapKV              Capability = "kv"
	CapUI              Capability = "ui"
	CapFSRead          Capability = "fs:read"
	CapFSWrite         Capability = "fs:write"
	CapBrowserRead     Capability = "browser:read"
	CapBrowserAct      Capability = "browser:act"
	CapComputerObserve Capability = "computer:observe"
	CapComputerAct     Capability = "computer:act"
)

// DefaultSafeCapabilities is the minimal capability set granted to single-file
// plugins without a plugin.json manifest (zero filesystem or network access).
var DefaultSafeCapabilities = []Capability{
	CapTools,
	CapHooks,
	CapCommands,
	CapSections,
	CapKV,
	CapUI,
}

// AllCapabilities lists every recognized Vivian plugin capability.
var AllCapabilities = []Capability{
	CapTools,
	CapHooks,
	CapCommands,
	CapSections,
	CapKV,
	CapUI,
	CapFSRead,
	CapFSWrite,
	CapBrowserRead,
	CapBrowserAct,
	CapComputerObserve,
	CapComputerAct,
}

// ParseCapability validates raw as a known Capability.
func ParseCapability(raw string) (Capability, bool) {
	c := Capability(strings.TrimSpace(strings.ToLower(raw)))
	if slices.Contains(AllCapabilities, c) {
		return c, true
	}
	return "", false
}

// Manifest declares a Vivian plugin's identity, entrypoint, resource budgets,
// and requested host capabilities (`plugin.json`).
type Manifest struct {
	Name         string       `json:"name"`
	Version      string       `json:"version,omitempty"`
	Description  string       `json:"description,omitempty"`
	Recall       string       `json:"recall,omitempty"`
	Entry        string       `json:"entry,omitempty"`
	Capabilities []Capability `json:"capabilities,omitempty"`
	TimeoutMS    int          `json:"timeoutMs,omitempty"`
	MaxMemoryMB  int          `json:"maxMemoryMb,omitempty"`
}

// LoadManifest reads plugin.json from dir when present, or derives a safe
// default manifest from index.ts / index.js when absent.
func LoadManifest(dir string) (Manifest, string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return Manifest{}, "", fmt.Errorf("vivianplugin: resolve dir: %w", err)
	}
	var m Manifest
	manifestPath := filepath.Join(absDir, "plugin.json")
	if raw, readErr := os.ReadFile(manifestPath); readErr == nil {
		if err := json.Unmarshal(raw, &m); err != nil {
			return Manifest{}, "", fmt.Errorf("vivianplugin: parse %s: %w", manifestPath, err)
		}
	} else if !os.IsNotExist(readErr) {
		return Manifest{}, "", fmt.Errorf("vivianplugin: read %s: %w", manifestPath, readErr)
	}

	if strings.TrimSpace(m.Name) == "" {
		m.Name = filepath.Base(absDir)
	}
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || m.Name == "." || m.Name == string(filepath.Separator) {
		return Manifest{}, "", fmt.Errorf("vivianplugin: invalid plugin name in %s", absDir)
	}

	if len(m.Capabilities) == 0 {
		m.Capabilities = append([]Capability(nil), DefaultSafeCapabilities...)
	} else {
		clean := make([]Capability, 0, len(m.Capabilities))
		for _, c := range m.Capabilities {
			parsed, ok := ParseCapability(string(c))
			if !ok {
				return Manifest{}, "", fmt.Errorf("vivianplugin %q: unknown capability %q", m.Name, c)
			}
			if !slices.Contains(clean, parsed) {
				clean = append(clean, parsed)
			}
		}
		m.Capabilities = clean
	}

	entry := strings.TrimSpace(m.Entry)
	if entry == "" {
		for _, cand := range []string{"index.ts", "index.js"} {
			if info, stErr := os.Stat(filepath.Join(absDir, cand)); stErr == nil && !info.IsDir() {
				entry = cand
				break
			}
		}
	}
	if entry == "" {
		return Manifest{}, "", fmt.Errorf("vivianplugin %q: no entry file (index.ts or index.js) found in %s", m.Name, absDir)
	}
	entryPath := filepath.Clean(filepath.Join(absDir, filepath.FromSlash(entry)))
	rootPrefix := absDir + string(filepath.Separator)
	if !strings.HasPrefix(entryPath, rootPrefix) {
		return Manifest{}, "", fmt.Errorf("vivianplugin %q: entry %q escapes plugin directory", m.Name, entry)
	}
	if info, stErr := os.Stat(entryPath); stErr != nil || info.IsDir() {
		return Manifest{}, "", fmt.Errorf("vivianplugin %q: entry %q not found", m.Name, entry)
	}
	m.Entry = filepath.ToSlash(entry)
	return m, absDir, nil
}
