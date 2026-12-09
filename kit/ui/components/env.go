package components

// Environment bundles per-window shared UI resources (active theme palette, dismissible layer stack,
// per-frame scratch arena, and retained text layout cache).
type Environment struct {
	Palette     Palette
	Layers      *LayerStack
	Arena       *FrameArena
	LayoutCache *LayoutCache
}

// NewEnvironment creates a default window Environment for light or dark mode.
func NewEnvironment(dark bool) *Environment {
	return &Environment{
		Palette:     PaletteForMode(dark),
		Layers:      NewLayerStack(),
		Arena:       NewFrameArena(),
		LayoutCache: NewLayoutCache(1024, 16*1024*1024),
	}
}

// BeginFrame applies the environment palette/animation policy and resets the per-frame arena.
func (e *Environment) BeginFrame() {
	if e.Arena != nil {
		e.Arena.Reset()
	}
	ApplyTheme(e.Palette)
}

// SetDark switches between VibeValley's LightPalette and DarkPalette.
func (e *Environment) SetDark(dark bool) {
	e.Palette = PaletteForMode(dark)
}
