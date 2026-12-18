// Package harness provides the Layer 4 runtime harness: extension registration,
// crash stand-in recovery, and worker pools.
package harness

import (
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
)

// extensionRegistry maintains an ordered, deduplicated list of registered extensions.
type extensionRegistry struct {
	extensions []core.Extension
}

func newExtensionRegistry() *extensionRegistry {
	return &extensionRegistry{}
}

func (r *extensionRegistry) Register(ext core.Extension) {
	if ext == nil {
		return
	}
	name := ext.Name()
	filtered := r.extensions[:0]
	for _, existing := range r.extensions {
		if existing.Name() != name {
			filtered = append(filtered, existing)
		}
	}
	r.extensions = append(filtered, ext)
}

func (r *extensionRegistry) Unregister(name string) bool {
	filtered := r.extensions[:0]
	removed := false
	for _, existing := range r.extensions {
		if existing.Name() == name {
			removed = true
			continue
		}
		filtered = append(filtered, existing)
	}
	r.extensions = filtered
	return removed
}

func (r *extensionRegistry) Extensions() []core.Extension {
	out := make([]core.Extension, len(r.extensions))
	copy(out, r.extensions)
	return out
}

func (r *extensionRegistry) Runner() *core.ExtensionRunner {
	return core.NewExtensionRunner(r.extensions)
}

func (r *extensionRegistry) Tools() []core.Tool {
	var out []core.Tool
	for _, ext := range r.extensions {
		out = append(out, ext.Tools()...)
	}
	return out
}

func (r *extensionRegistry) ToolSpecs() []ai.ToolSpec {
	tools := r.Tools()
	out := make([]ai.ToolSpec, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Spec())
	}
	return out
}

func (r *extensionRegistry) Sections() []core.PromptSection {
	var out []core.PromptSection
	for _, ext := range r.extensions {
		out = append(out, ext.Sections()...)
	}
	return out
}

func (r *extensionRegistry) Commands() []core.SlashCommand {
	var out []core.SlashCommand
	for _, ext := range r.extensions {
		out = append(out, ext.Commands()...)
	}
	return out
}
