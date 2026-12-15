package oar

import (
	"vibevalley.dev/vibevalley/pkg/oar/acp"
	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

// Registry holds registered coding-agent Runtime implementations and MCP host helpers.
type Registry struct {
	runtimes []core.Runtime
}

func NewRegistry() *Registry {
	return &Registry{}
}

func (r *Registry) Register(runtime core.Runtime) {
	for i, existing := range r.runtimes {
		if existing.ID() == runtime.ID() {
			r.runtimes[i] = runtime
			return
		}
	}
	r.runtimes = append(r.runtimes, runtime)
}

func (r *Registry) List() []core.Runtime {
	return r.runtimes
}

func (r *Registry) Get(id string) core.Runtime {
	return core.FindRuntime(r.runtimes, id)
}

func (r *Registry) Require(id string) (core.Runtime, error) {
	if rt := r.Get(id); rt != nil {
		return rt, nil
	}
	return nil, core.UnknownRuntimeError(id)
}

func (r *Registry) ListMcpHosts(desired *mcp.McpServerConfig) []McpHostReport {
	return ListMcpHosts(desired)
}

func (r *Registry) McpStatus(host McpHostId, desired *mcp.McpServerConfig) McpHostReport {
	return McpStatus(host, desired)
}

func (r *Registry) InstallMcpHost(host McpHostId, cfg *mcp.McpServerConfig) (McpHostReport, error) {
	return InstallMcpHost(host, cfg)
}

func (r *Registry) UninstallMcpHost(host McpHostId, serverName string) (McpHostReport, error) {
	return UninstallMcpHost(host, serverName)
}

func (r *Registry) ListHostMcpServers(host McpHostId) ([]HostMcpServer, error) {
	return ListHostMcpServers(host)
}

func (r *Registry) UpsertHostMcpServer(host McpHostId, previousName *string, cfg *mcp.McpServerConfig, enabled bool) (HostMcpServer, error) {
	return UpsertHostMcpServer(host, previousName, cfg, enabled)
}

func (r *Registry) SetHostMcpServerEnabled(host McpHostId, serverName string, enabled bool) (HostMcpServer, error) {
	return SetHostMcpServerEnabled(host, serverName, enabled)
}

func (r *Registry) RemoveHostMcpServer(host McpHostId, serverName string) error {
	return RemoveHostMcpServer(host, serverName)
}

// DefaultRuntimes returns a Registry populated with every built-in runtime:
// antigravity (#1), pi (#2), claude, codex, remaining acp:* runtimes, qwen, qoder, and scripted.
func DefaultRuntimes() *Registry {
	reg := NewRegistry()
	for _, spec := range acp.BuiltinAgents() {
		if spec.ID == "antigravity" {
			reg.Register(acp.NewAcpRuntime(spec))
		}
	}
	reg.Register(NewPiRuntime())
	reg.Register(NewClaudeRuntime())
	reg.Register(NewCodexRuntime())
	for _, spec := range acp.BuiltinAgents() {
		if spec.ID != "antigravity" {
			reg.Register(acp.NewAcpRuntime(spec))
		}
	}
	reg.Register(NewKimiRuntime())
	reg.Register(NewMiniMaxCodeRuntime())
	reg.Register(SdkQwen)
	reg.Register(SdkQoder)
	reg.Register(DemoScriptedRuntime())
	return reg
}
