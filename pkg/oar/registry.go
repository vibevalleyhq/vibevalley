package oar

import (
	"vibevalley.dev/vibevalley/pkg/oar/acp"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// Registry holds registered coding-agent Runtime implementations.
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
