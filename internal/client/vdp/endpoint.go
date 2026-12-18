package vdp

import (
	"encoding/json"
	"os"
	"path/filepath"

	"vibevalley.dev/vibevalley/internal/env"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
	"vibevalley.dev/vibevalley/pkg/core"
)

// DebugEndpointGuard removes debug.json on Close if it is still owned by this PID.
type DebugEndpointGuard struct {
	path string
	pid  uint32
}

func (g *DebugEndpointGuard) Path() string { return g.path }

func (g *DebugEndpointGuard) Close() error {
	if g == nil || g.path == "" {
		return nil
	}
	data, err := os.ReadFile(g.path)
	if err != nil {
		return nil
	}
	var info vdpproto.VdpEndpointInfo
	if err := json.Unmarshal(data, &info); err == nil && info.Pid == g.pid {
		_ = os.Remove(g.path)
	}
	return nil
}

// WriteDebugEndpoint atomically writes debug.json under home and returns a cleanup guard.
func WriteDebugEndpoint(home string, info vdpproto.VdpEndpointInfo) (*DebugEndpointGuard, error) {
	body, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return nil, err
	}
	body = append(body, '\n')
	path := env.DebugJSONPath(home)
	if err := core.WriteAtomicPrivate(path, body); err != nil {
		return nil, err
	}
	return &DebugEndpointGuard{path: path, pid: info.Pid}, nil
}

// ReadDebugEndpoint reads debug.json under home if present and owned by a live PID.
func ReadDebugEndpoint(home string) (*vdpproto.VdpEndpointInfo, bool) {
	data, err := os.ReadFile(env.DebugJSONPath(home))
	if err != nil {
		return nil, false
	}
	var info vdpproto.VdpEndpointInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, false
	}
	if !env.IsPIDAlive(info.Pid) {
		return nil, false
	}
	return &info, true
}

// DiscoverDebugEndpointsIn scans homes (deduplicated via symlink resolution) for live debug endpoints.
func DiscoverDebugEndpointsIn(homes []string) []vdpproto.VdpEndpointInfo {
	seen := make(map[string]struct{}, len(homes))
	var found []vdpproto.VdpEndpointInfo
	for _, h := range homes {
		key := h
		if resolved, err := filepath.EvalSymlinks(h); err == nil {
			key = resolved
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if info, ok := ReadDebugEndpoint(h); ok {
			found = append(found, *info)
		}
	}
	return found
}

// DiscoverLocalDebugEndpoints scans extraHomes, VIBEVALLEY_HOME, and all release channel homes.
func DiscoverLocalDebugEndpoints(extraHomes []string) []vdpproto.VdpEndpointInfo {
	candidates := make([]string, 0, len(extraHomes)+5)
	candidates = append(candidates, extraHomes...)
	if envHome, ok := env.VarPath("VIBEVALLEY_HOME"); ok {
		candidates = append(candidates, envHome)
	}
	for _, ch := range []env.ReleaseChannel{env.ReleaseChannelDev, env.ReleaseChannelAlpha, env.ReleaseChannelBeta, env.ReleaseChannelRelease} {
		candidates = append(candidates, env.HomeFor(ch))
	}
	return DiscoverDebugEndpointsIn(candidates)
}
