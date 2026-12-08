// Package ui is VibeValley's zero-business-dependency 3-tier native GPU UI library built on
// github.com/egoist/mygo/ui (v1.0.0-beta.6: retained fine-grained signals, headless *Base primitives,
// Metal/D3D11/OpenGL, CGO_ENABLED=0) styled with the canonical `paper` design system theme.
package ui

import (
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// Environment bundles per-window shared UI resources (active theme palette, dismissible layer stack,
// per-frame scratch arena, and retained text layout cache).
type Environment struct {
	Palette     components.Palette
	Layers      *components.LayerStack
	Arena       *components.FrameArena
	LayoutCache *components.LayoutCache
}

// NewEnvironment creates a default window Environment for light or dark mode.
func NewEnvironment(dark bool) *Environment {
	return &Environment{
		Palette:     components.PaletteForMode(dark),
		Layers:      components.NewLayerStack(),
		Arena:       components.NewFrameArena(),
		LayoutCache: components.NewLayoutCache(1024, 16*1024*1024),
	}
}

// BeginFrame applies the environment palette/animation policy and resets the per-frame arena.
func (e *Environment) BeginFrame() {
	if e.Arena != nil {
		e.Arena.Reset()
	}
	components.ApplyTheme(e.Palette)
}

// SetDark switches between VibeValley's LightPalette and DarkPalette.
func (e *Environment) SetDark(dark bool) {
	e.Palette = components.PaletteForMode(dark)
}
