package settings_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/pages/settings"
)

func TestSettingsSidebarExactOneToOneTabSelection(t *testing.T) {
	activeTab := myui.NewSignal("general")
	shortcutsOpened := false
	groups := settings.DefaultNavGroups()

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			settings.Sidebar(design.LightPalette, settings.SidebarProps{
				ActiveTab: activeTab.Get(),
				Groups:    groups,
				OnSelectTab: func(id string) {
					activeTab.Set(id)
				},
				OnOpenShortcuts: func() {
					shortcutsOpened = true
				},
			})
		})
	}, 260, 720)
	defer tester.Close()
	tester.Frame()

	wantOrder := []struct {
		label string
		id    string
	}{
		{"settings-appearance", "appearance"},
		{"settings-island-nav", "island"},
		{"Providers (13)", "providers"},
		{"settings-mcp", "mcp"},
		{"settings-github", "github"},
		{"settings-chat", "connectors"},
		{"Remote Pairing", "remote"},
		{"Updates", "updates"},
		{"General", "general"},
	}

	for _, tc := range wantOrder {
		if err := tester.Click(tc.label); err != nil {
			t.Fatalf("click sidebar item %q: %v", tc.label, err)
		}
		tester.Frame()
		if got := activeTab.Peek(); got != tc.id {
			t.Fatalf("clicking %q selected tab %q, want %q", tc.label, got, tc.id)
		}
	}

	if err := tester.Click("settings-shortcuts-btn"); err != nil {
		t.Fatalf("click settings-shortcuts-btn: %v", err)
	}
	if !shortcutsOpened {
		t.Fatalf("expected OnOpenShortcuts called")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestSettingsGeneralAndAppearanceControlsAreReactive(t *testing.T) {
	var pickedLocale, pickedStartup, pickedTrigger, pickedStyle, pickedTheme string
	islandEnabled := myui.NewSignal(true)
	islandHidePaths := myui.NewSignal(false)

	tester := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.AppearancePanel(design.LightPalette, settings.AppearancePanelProps{
				ThemeChoice:   "light",
				OnSelectTheme: func(id string) { pickedTheme = id },
			})
			settings.GeneralPanel(design.LightPalette, settings.GeneralPanelProps{
				Locale:          "zh",
				StartupLanding:  "workbench",
				OnSelectLocale:  func(id string) { pickedLocale = id },
				OnSelectStartup: func(id string) { pickedStartup = id },
			})
			settings.IslandPanel(design.LightPalette, settings.IslandPanelProps{
				IslandEnabled:        islandEnabled,
				IslandTriggerMode:    "active",
				IslandCompactStyle:   "full",
				IslandHidePaths:      islandHidePaths,
				OnSelectTriggerMode:  func(id string) { pickedTrigger = id },
				OnSelectCompactStyle: func(id string) { pickedStyle = id },
			})
		})
	}, 760, 960)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"Dark",
		"English",
		"settings-startup-farm",
		"settings-island-enabled",
		"settings-island-trigger-alerts",
		"settings-island-style-minimal",
		"settings-island-hide-paths",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	tester.Frame()

	if pickedTheme != "dark" || pickedLocale != "en" || pickedStartup != "farm" || pickedTrigger != "alerts" || pickedStyle != "minimal" {
		t.Fatalf("unexpected callbacks: theme=%q locale=%q startup=%q trigger=%q style=%q",
			pickedTheme, pickedLocale, pickedStartup, pickedTrigger, pickedStyle)
	}
	if islandEnabled.Peek() != false || islandHidePaths.Peek() != true {
		t.Fatalf("expected switches toggled: enabled=%v hidePaths=%v", islandEnabled.Peek(), islandHidePaths.Peek())
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
