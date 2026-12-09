package blockeditor_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestDiagramViewStateAndPeleEvaluation(t *testing.T) {
	st := blockeditor.NewViewState("flowchart LR\n  A[UI] --> B[Biz]\n  B --> C[Pages]")
	if !st.Evaluate(false, 480) {
		t.Fatalf("expected valid flowchart to render via kit/pele, err=%q", st.ErrMsg)
	}
	if st.SVG == "" || st.Width <= 0 || st.Height <= 0 {
		t.Fatalf("expected non-empty SVG and dimensions, got w=%v h=%v", st.Width, st.Height)
	}
	if st.ZoomIn() != 1.25 || st.ZoomOut() != 1.0 || st.ResetZoom() != 1.0 {
		t.Fatalf("unexpected zoom transitions: %v", st.Zoom)
	}
}

func TestDiagramPreviewToggleSourceAndZoom(t *testing.T) {
	copied := ""
	src := "flowchart TD\n  Start --> Done"
	tester := myui.NewTester(func() {
		blockeditor.Preview(design.LightPalette, blockeditor.PreviewProps{
			Source:   src,
			MaxWidth: 480,
			OnCopy:   func(s string) { copied = s },
		})
	}, 600, 400)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("pele-svg-view"); !ok {
		t.Fatalf("expected pele-svg-view rendered initially")
	}
	if err := tester.Click("pele-zoom-in"); err != nil {
		t.Fatalf("click pele-zoom-in: %v", err)
	}
	tester.Frame()
	if !tester.HasText("125%") {
		t.Fatalf("expected 125%% zoom label after ZoomIn")
	}
	if err := tester.Click("pele-toggle-source"); err != nil {
		t.Fatalf("click pele-toggle-source: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("pele-source-view"); !ok {
		t.Fatalf("expected pele-source-view after toggling source")
	}
	if err := tester.Click("pele-copy-source"); err != nil {
		t.Fatalf("click pele-copy-source: %v", err)
	}
	if copied != src {
		t.Fatalf("expected OnCopy called with source")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
