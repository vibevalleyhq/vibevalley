package desktop

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

func TestSettingsShortcutsRowAndBoardModalLayerStack(t *testing.T) {
	wb, s, _ := newSeededWorkbench(t)
	s.Navigate(string(shell.RouteBoard))
	wb.Board.SetHelpOpen(false)

	// Clicking Settings ? row opens the global shortcuts modal in LayerStack.
	s.OpenShortcutsModal()
	if !s.Env.Layers.Contains("global-shortcuts-modal") {
		t.Fatal("expected global-shortcuts-modal in LayerStack after OpenShortcutsModal")
	}
	s.Env.Layers.HandleEscape()
	if s.Env.Layers.Contains("global-shortcuts-modal") {
		t.Fatal("expected HandleEscape to dismiss global-shortcuts-modal")
	}
}
