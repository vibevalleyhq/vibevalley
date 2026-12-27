package story_test

import (
	"fmt"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/pages/story"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
)

func TestAllStoriesContract(t *testing.T) {
	all := story.All()
	if len(all) < 65 {
		t.Fatalf("expected at least 65 registered stories, got %d", len(all))
	}

	seen := make(map[string]bool, len(all))
	groupCounts := make(map[story.Group]int, 8)
	for _, spec := range all {
		if spec.ID == "" {
			t.Fatalf("story has empty ID: %+v", spec)
		}
		if seen[spec.ID] {
			t.Fatalf("duplicate story ID %q", spec.ID)
		}
		seen[spec.ID] = true
		if spec.Title == "" || spec.GoPath == "" || spec.Render == nil {
			t.Fatalf("story %q missing Title, GoPath, or Render", spec.ID)
		}
		groupCounts[spec.Group]++
	}

	for _, gm := range story.AllGroups() {
		if groupCounts[gm.ID] == 0 {
			t.Fatalf("story group %s (%s) has 0 registered stories", gm.Code, gm.Title)
		}
	}

	datasets := []struct {
		name string
		ds   story.Dataset
	}{
		{"demo", story.DataDemo},
		{"worst", story.DataWorstCase},
	}
	palettes := []struct {
		name string
		p    design.Palette
	}{
		{"light", design.LightPalette},
		{"dark", design.DarkPalette},
	}

	for _, spec := range all {
		spec := spec
		t.Run(spec.ID, func(t *testing.T) {
			for _, pal := range palettes {
				for _, ds := range datasets {
					layers := design.NewLayerStack()
					knobs := story.NewKnobs(layers, nil)
					if spec.Knobs != nil {
						spec.Knobs(knobs)
					}

					tt := myui.NewTester(func() {
						spec.Render(pal.p, knobs, ds.ds)
						for _, v := range spec.Variants {
							if v.Render != nil {
								v.Render(pal.p, knobs, ds.ds)
							}
						}
					}, 960, 720)
					defer tt.Close()
					tt.Frame()

					if untracked := tt.Untracked(); len(untracked) > 0 {
						t.Fatalf("%s [%s/%s]: expected 0 Untracked signal reads, got %d: %+v",
							spec.ID, pal.name, ds.name, len(untracked), untracked)
					}
					if staticFx := tt.StaticEffects(); len(staticFx) > 0 {
						t.Fatalf("%s [%s/%s]: expected 0 StaticEffects, got %d: %+v",
							spec.ID, pal.name, ds.name, len(staticFx), staticFx)
					}
				}
			}
		})
	}
}

func TestStoryPageSidebarSearchThemeAndDataset(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := state.NewApp(b, false)
	sh.Navigate(string(state.RouteStory))

	pg := story.New()
	tt := myui.NewTester(func() {
		pg.Render(sh)
	}, 1440, 900)
	defer tt.Close()
	tt.Frame()

	// Verify 3-pane landmarks exist.
	for _, landmark := range []string{"story-sidebar", "story-stage", "story-inspector"} {
		if _, ok := tt.Find(landmark); !ok {
			t.Fatalf("expected landmark %q to be mounted", landmark)
		}
	}

	// Ring filter buttons.
	for _, tc := range []struct {
		btn  string
		want int
	}{
		{"story-ring-r0", 0},
		{"story-ring-r1", 1},
		{"story-ring-r2", 2},
		{"story-ring-all", -1},
	} {
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %s: %v", tc.btn, err)
		}
		if got := pg.RingFilter.Get(); got != tc.want {
			t.Fatalf("after %s: RingFilter=%d, want %d", tc.btn, got, tc.want)
		}
	}

	// Fuzzy + Pinyin search filter.
	if got := story.Filter("anniu", -1); len(got) == 0 {
		t.Fatalf("expected pinyin query 'anniu' to match button stories")
	}
	if got := story.Filter("按钮", -1); len(got) == 0 {
		t.Fatalf("expected Chinese query '按钮' to match button stories")
	}
	if got := story.Filter("sgm", -1); len(got) == 0 {
		t.Fatalf("expected fuzzy subsequence query 'sgm' to match segmented-control")
	}
	pg.SearchQuery.Set("button")
	tt.Frame()
	if err := tt.Click("story-item-button"); err != nil {
		t.Fatalf("click filtered story-item-button: %v", err)
	}
	if pg.SelectedID.Get() != "button" {
		t.Fatalf("expected SelectedID=button, got %q", pg.SelectedID.Get())
	}
	pg.SearchQuery.Set("")
	tt.Frame()

	// Theme mode switcher (Light / Dark / Dual).
	for _, tc := range []struct {
		btn  string
		want story.ThemeMode
	}{
		{"story-theme-dark", story.ThemeDark},
		{"story-theme-dual", story.ThemeDual},
		{"story-theme-light", story.ThemeLight},
	} {
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %s: %v", tc.btn, err)
		}
		if got := pg.ThemeMode.Get(); got != tc.want {
			t.Fatalf("after %s: ThemeMode=%v, want %v", tc.btn, got, tc.want)
		}
	}

	// Viewport width presets.
	for _, vw := range []int{360, 640, 768, 1280} {
		btn := fmt.Sprintf("story-vw-%d", vw)
		if err := tt.Click(btn); err != nil {
			t.Fatalf("click %s: %v", btn, err)
		}
		if got := pg.ViewportW.Get(); got != vw {
			t.Fatalf("after %s: ViewportW=%d, want %d", btn, got, vw)
		}
	}

	// Dataset toggle (Worst-Case vs Demo).
	if err := tt.Click("story-dataset-worst"); err != nil {
		t.Fatalf("click story-dataset-worst: %v", err)
	}
	if pg.Dataset.Get() != story.DataWorstCase {
		t.Fatalf("expected DataWorstCase")
	}
	if err := tt.Click("story-dataset-demo"); err != nil {
		t.Fatalf("click story-dataset-demo: %v", err)
	}
	if pg.Dataset.Get() != story.DataDemo {
		t.Fatalf("expected DataDemo")
	}

	// 4-Surface backdrop switcher.
	for _, tc := range []struct {
		btn  string
		want story.SurfaceKind
	}{
		{"story-surface-rail", story.SurfaceRail},
		{"story-surface-side", story.SurfaceSide},
		{"story-surface-elevated", story.SurfaceElevated},
		{"story-surface-page", story.SurfacePage},
	} {
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %s: %v", tc.btn, err)
		}
		if got := pg.Surface.Get(); got != tc.want {
			t.Fatalf("after %s: Surface=%v, want %v", tc.btn, got, tc.want)
		}
	}

	// Copy Go Snippet & Inspector collapse/expand.
	if err := tt.Click("story-copy-snippet"); err != nil {
		t.Fatalf("click story-copy-snippet: %v", err)
	}
	if !pg.CopiedNotice.Get() {
		t.Fatalf("expected CopiedNotice=true after clicking Copy Go Snippet")
	}
	if err := tt.Click("story-inspector-close"); err != nil {
		t.Fatalf("click story-inspector-close: %v", err)
	}
	if pg.InspectorOpen.Get() {
		t.Fatalf("expected InspectorOpen=false")
	}
	if err := tt.Click("story-inspector-toggle"); err != nil {
		t.Fatalf("click story-inspector-toggle: %v", err)
	}
	if !pg.InspectorOpen.Get() {
		t.Fatalf("expected InspectorOpen=true")
	}

	// Contract check on full 3-pane workbench.
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("expected 0 Untracked on full workbench, got %d: %+v", len(untracked), untracked)
	}
	if staticFx := tt.StaticEffects(); len(staticFx) > 0 {
		t.Fatalf("expected 0 StaticEffects on full workbench, got %d: %+v", len(staticFx), staticFx)
	}
}

func TestIntelligentUI5KStoryLiveTokenSimulator(t *testing.T) {
	spec, ok := story.ByID("intelligent-ui-5k")
	if !ok {
		t.Fatal("missing intelligent-ui-5k story")
	}
	layers := design.NewLayerStack()
	knobs := story.NewKnobs(layers, nil)
	if spec.Knobs != nil {
		spec.Knobs(knobs)
	}

	tt := myui.NewTester(func() {
		spec.Render(design.LightPalette, knobs, story.DataDemo)
	}, 720, 1080)
	defer tt.Close()
	tt.Frame()

	// Jump to Stage 1 ("① 先出卡片") and verify outer Card shell + skeletons render immediately.
	if err := tt.Click("story-5k-stage-card"); err != nil {
		t.Fatalf("click story-5k-stage-card: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("genui-card-shell"); !ok {
		t.Fatal("expected genui-card-shell at Stage 1 (Card-first)")
	}
	if _, ok := tt.Find("genui-skeleton-metrics"); !ok {
		t.Fatal("expected genui-skeleton-metrics at Stage 1")
	}

	// Click "⟳ 重新吐 Token" and advance virtual time until the full applet settles.
	if err := tt.Click("story-5k-replay"); err != nil {
		t.Fatalf("click story-5k-replay: %v", err)
	}
	tt.Frame()
	for range 140 {
		tt.Advance(45 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("流式完成") || !tt.HasText("心率 / 步频") {
		t.Fatalf("expected live token simulator to complete progressive stream, texts=%v", tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactive hygiene violation: untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
