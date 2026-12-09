// Package design is the Ring-0 Design System entry layer for VibeValley's gui/*
// hierarchy. It exposes semantic palettes, typography, motion, environment,
// layer stack, and icons with zero business or internal/* dependencies.
package design

import (
	"github.com/egoist/mygo/style"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type (
	Palette     = components.Palette
	Typography  = components.TypographyTokens
	Environment = components.Environment
	LayerStack  = components.LayerStack
	LayerEntry  = components.LayerEntry
)

var (
	LightPalette      = components.LightPalette
	DarkPalette       = components.DarkPalette
	DefaultTypography = components.DefaultTypography
)

func NewEnvironment(dark bool) *Environment {
	return components.NewEnvironment(dark)
}

func NewLayerStack() *LayerStack {
	return components.NewLayerStack()
}

func Icon(name string, size float32, color style.Color) {
	components.Icon(name, size, color)
}
