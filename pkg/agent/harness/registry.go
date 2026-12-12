// Package harness provides the Layer 4 runtime harness: extension registration,
// crash stand-in recovery, and worker pools.
package harness

import (
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
)

// ExtensionRegistry maintains an ordered, deduplicated list of registered extensions.
type ExtensionRegistry struct {
	extensions []core.Extension
}

// NewExtensionRegistry creates an empty ExtensionRegistry.
func NewExtensionRegistry() *ExtensionRegistry {
	return &ExtensionRegistry{}
}

// Register adds ext, replacing any existing extension with the same Name().
func (r *ExtensionRegistry) Register(ext core.Extension) {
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

// Unregister removes any registered extension with the given name and reports whether one existed.
func (r *ExtensionRegistry) Unregister(name string) bool {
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

// Extensions returns a snapshot copy of the registered extensions.
func (r *ExtensionRegistry) Extensions() []core.Extension {
	out := make([]core.Extension, len(r.extensions))
	copy(out, r.extensions)
	return out
}

// Runner creates a snapshot ExtensionRunner over the currently registered extensions.
func (r *ExtensionRegistry) Runner() *core.ExtensionRunner {
	return core.NewExtensionRunner(r.extensions)
}

// Tools collects all tools exposed by registered extensions.
func (r *ExtensionRegistry) Tools() []core.Tool {
	var out []core.Tool
	for _, ext := range r.extensions {
		out = append(out, ext.Tools()...)
	}
	return out
}

// ToolSpecs collects the ToolSpec of every registered extension tool.
func (r *ExtensionRegistry) ToolSpecs() []ai.ToolSpec {
	tools := r.Tools()
	out := make([]ai.ToolSpec, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Spec())
	}
	return out
}

// Sections collects all prompt sections exposed by registered extensions.
func (r *ExtensionRegistry) Sections() []core.PromptSection {
	var out []core.PromptSection
	for _, ext := range r.extensions {
		out = append(out, ext.Sections()...)
	}
	return out
}

// Commands collects all slash commands exposed by registered extensions.
func (r *ExtensionRegistry) Commands() []core.SlashCommand {
	var out []core.SlashCommand
	for _, ext := range r.extensions {
		out = append(out, ext.Commands()...)
	}
	return out
}
