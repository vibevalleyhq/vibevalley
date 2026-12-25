package agent

import (
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
)

// ExtensionRegistry maintains an ordered, deduplicated list of registered extensions.
type extensionRegistry struct {
	extensions []Extension
}

// NewExtensionRegistry creates an empty ExtensionRegistry.
func newExtensionRegistry() *extensionRegistry {
	return &extensionRegistry{}
}

// Register adds ext, replacing any existing extension with the same Name().
func (r *extensionRegistry) Register(ext Extension) {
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

// Extensions returns a snapshot copy of the registered extensions.
func (r *extensionRegistry) Extensions() []Extension {
	out := make([]Extension, len(r.extensions))
	copy(out, r.extensions)
	return out
}

// Runner creates a snapshot ExtensionRunner over the currently registered extensions.
func (r *extensionRegistry) Runner() *ExtensionRunner {
	return newExtensionRunner(r.extensions)
}

// Tools collects all tools exposed by registered extensions.
func (r *extensionRegistry) Tools() []tools.Tool {
	var out []tools.Tool
	for _, ext := range r.extensions {
		out = append(out, ext.Tools()...)
	}
	return out
}

// ToolSpecs collects the ToolSpec of every registered extension tool.
func (r *extensionRegistry) ToolSpecs() []ai.ToolSpec {
	tools := r.Tools()
	out := make([]ai.ToolSpec, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Spec())
	}
	return out
}

// Sections collects all prompt sections exposed by registered extensions.
func (r *extensionRegistry) Sections() []PromptSection {
	var out []PromptSection
	for _, ext := range r.extensions {
		out = append(out, ext.Sections()...)
	}
	return out
}

// Commands collects all slash commands exposed by registered extensions.
func (r *extensionRegistry) Commands() []SlashCommand {
	var out []SlashCommand
	for _, ext := range r.extensions {
		out = append(out, ext.Commands()...)
	}
	return out
}
