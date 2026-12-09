package design_test

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/design"
)

func TestDesignSystemTokensAndLayerStack(t *testing.T) {
	if design.LightPalette.Dark {
		t.Fatalf("expected LightPalette.Dark == false")
	}
	if !design.DarkPalette.Dark {
		t.Fatalf("expected DarkPalette.Dark == true")
	}
	if design.DefaultTypography.Sans == "" || design.DefaultTypography.Mono == "" {
		t.Fatalf("expected non-empty DefaultTypography Sans/Mono families")
	}

	env := design.NewEnvironment(false)
	if env == nil || env.Layers == nil {
		t.Fatalf("expected NewEnvironment to initialize LayerStack")
	}

	var order []string
	ls := design.NewLayerStack()
	ls.Push(design.LayerEntry{ID: "first", CloseOnEscape: true, OnDismiss: func() { order = append(order, "first") }})
	ls.Push(design.LayerEntry{ID: "second", CloseOnEscape: true, OnDismiss: func() { order = append(order, "second") }})
	if !ls.HandleEscape() || !ls.HandleEscape() {
		t.Fatalf("expected LIFO HandleEscape to dismiss both layers")
	}
	if ls.HandleEscape() {
		t.Fatalf("expected HandleEscape false on empty stack")
	}
	if len(order) != 2 || order[0] != "second" || order[1] != "first" {
		t.Fatalf("expected LIFO dismiss order [second first], got %v", order)
	}
}
