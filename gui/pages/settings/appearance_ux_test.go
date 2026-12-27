package settings

import (
	"fmt"
	"math"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Find returns window coordinates in DIPs, including the actual MyGo zoom.
// Exercise the on-screen selector and measure content outside the specimen.
func TestAppearanceWindowZoom(t *testing.T) {
	for _, locale := range []protocol.Locale{protocol.LocaleZh, protocol.LocaleEn} {
		for _, theme := range []string{"light", "dark"} {
			for _, size := range []myui.Size{{Width: 1440, Height: 900}, {Width: 860, Height: 580}, {Width: 1099, Height: 720}, {Width: 1100, Height: 720}} {
				t.Run(fmt.Sprintf("%s/%s/%.0f", locale, theme, size.Width), func(t *testing.T) {
					_, sh, _ := newTestSettingsHarness(t)
					previous := sh.Locale
					t.Cleanup(func() { sh.SetLocale(previous) })
					sh.SetLocale(locale)
					sh.SetTheme(theme)
					sh.Navigate("/settings/appearance")
					tt := myui.NewTester(sh.View, size.Width, size.Height)
					t.Cleanup(tt.Close)
					tt.Frame()
					if sh.Env.Palette.Dark != (theme == "dark") {
						t.Fatal("wrong theme")
					}

					get := func(id string) myui.Rect {
						t.Helper()
						r, ok := tt.Find(id)
						if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.X+r.W > size.Width {
							t.Fatalf("%q missing or clipped horizontally: %v", id, r)
						}
						return r
					}
					keyboardTarget := func(id string) {
						t.Helper()
						r := get(id)
						if !tt.Focused(id) || r.Y < 0 || r.Y+r.H > size.Height {
							t.Fatalf("keyboard focus not visible on %q: %v, focused %t", id, r, tt.Focused(id))
						}
					}
					body := locales.SettingsUiScale()
					targets := []string{body, "settings-search-input", "settings-scale-125", "mono-font-trigger"}
					before := make(map[string]float32)
					for _, id := range targets {
						before[id] = get(id).H
					}
					if err := tt.Click("settings-scale-125"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					for _, id := range targets {
						after := get(id).H
						if math.Abs(float64(after-1.25*before[id])) > 0.5 {
							t.Fatalf("%s height %.2f -> %.2f, expected 125%%", id, before[id], after)
						}
					}
					if err := tt.Focus("settings-scale-125"); err != nil {
						t.Fatal(err)
					}
					keyboardTarget("settings-scale-125")
					for _, id := range []string{"settings-motion-system", "mono-font-trigger", "settings-terminal-size-13"} {
						tt.Key(0, myui.KeyTab)
						tt.Frame()
						keyboardTarget(id)
					}
					panel := get("settings-appearance-panel")
					last := get("settings-terminal-size-20")
					if last.X+last.W > panel.X+panel.W || last.W < 44 {
						t.Fatalf("clipped terminal size control %v in %v", last, panel)
					}
					sampleHeight := get("specimen-code-comment").H
					if err := tt.Click("settings-terminal-size-20"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if get("specimen-code-comment").H <= sampleHeight {
						t.Fatal("larger font did not reach code preview")
					}
					assertNoReactiveIssues(t, tt)
				})
			}
		}
	}
}

func TestAppearanceSystemMotion(t *testing.T) {
	t.Setenv("VIBEVALLEY_NO_ANIMATION", "")
	design.ResetMotionOverride()
	t.Cleanup(design.ResetMotionOverride)
	t.Cleanup(func() { design.SetSystemReduceMotion(false) })
	_, sh, _ := newTestSettingsHarness(t)
	sh.Navigate("/settings/appearance")
	tt := myui.NewTester(sh.View, 1440, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	check := func(want bool) {
		t.Helper()
		tt.Frame()
		if design.MotionDisabled() != want {
			t.Fatalf("MotionDisabled() = %t, want %t", design.MotionDisabled(), want)
		}
	}
	tt.SetReduceMotion(true)
	check(true)
	if err := tt.Click("settings-motion-off"); err != nil {
		t.Fatal(err)
	}
	tt.SetReduceMotion(false)
	check(true)
	if err := tt.Click("settings-motion-system"); err != nil {
		t.Fatal(err)
	}
	check(false)
	tt.SetReduceMotion(true)
	check(true)
	assertNoReactiveIssues(t, tt)
}
