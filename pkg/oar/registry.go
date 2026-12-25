package oar

import (
	"vibevalley.dev/vibevalley/pkg/oar/acp"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func newRegistryImpl() *Registry {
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

// DefaultRuntimes returns a Registry populated with every built-in runtime:
// antigravity (#1), pi (#2), claude, codex, remaining acp:* runtimes, qwen, qoder, and scripted.
func defaultRuntimesImpl() *Registry {
	reg := NewRegistry()
	for _, spec := range acp.BuiltinAgents() {
		if spec.ID == "antigravity" {
			reg.Register(acp.NewAcpRuntime(spec))
		}
	}
	reg.Register(newPiRuntime())
	reg.Register(newClaudeRuntime())
	reg.Register(newCodexRuntime())
	for _, spec := range acp.BuiltinAgents() {
		if spec.ID != "antigravity" {
			reg.Register(acp.NewAcpRuntime(spec))
		}
	}
	reg.Register(newKimiRuntime())
	reg.Register(newMiniMaxCodeRuntime())
	reg.Register(sdkQwen)
	reg.Register(sdkQoder)
	reg.Register(DemoScriptedRuntime())
	return reg
}
