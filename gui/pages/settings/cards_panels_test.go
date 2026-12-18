package settings_test

import (
	"fmt"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/pages/settings"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func bounds(tt *myui.Tester, label string) (myui.Rect, error) {
	r, ok := tt.Find(label)
	if !ok {
		return r, fmt.Errorf("label %q not found", label)
	}
	return r, nil
}

func assertClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func clickAll(t *testing.T, tt *myui.Tester, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if err := tt.Click(l); err != nil {
			t.Fatalf("click %q: %v", l, err)
		}
		tt.Frame()
	}
}

func TestSettingsSidebarThirteenItemsAndLabels(t *testing.T) {
	groups := settings.NavGroupsForLocale(true)
	if len(groups) != 5 {
		t.Fatalf("nav domains = %d, want 5", len(groups))
	}
	n := 0
	ids, labels := map[string]bool{}, map[string]bool{}
	for _, g := range groups {
		if len([]rune(g.Title)) > 5 {
			t.Fatalf("domain title %q exceeds 5 characters", g.Title)
		}
		for _, it := range g.Items {
			n++
			if ids[it.ID] || labels[it.Label] {
				t.Fatalf("duplicate nav id/label: %+v", it)
			}
			ids[it.ID], labels[it.Label] = true, true
		}
	}
	if n != 15 {
		t.Fatalf("nav items = %d, want 15", n)
	}

	active := myui.NewSignal("general")
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			settings.Sidebar(design.LightPalette, settings.SidebarProps{
				ActiveTab:   active.Get(),
				Groups:      groups,
				OnSelectTab: func(id string) { active.Set(id) },
			})
		})
	}, 260, 760)
	defer tt.Close()
	tt.Frame()
	for _, g := range groups {
		for _, it := range g.Items {
			if err := tt.Click(it.Label); err != nil {
				t.Fatalf("click %q: %v", it.Label, err)
			}
			tt.Frame()
			if got := active.Peek(); got != it.ID {
				t.Fatalf("clicking %q selected %q, want %q", it.Label, got, it.ID)
			}
		}
	}
	// Active and inactive sibling rows must align on the exact same left text edge (no inline indicator bar shifting active text right).
	if err := tt.Click("Updates"); err != nil {
		t.Fatalf("click Updates: %v", err)
	}
	tt.Frame()
	updRect, err := bounds(tt, "版本更新")
	if err != nil {
		t.Fatal(err)
	}
	stoRect, err := bounds(tt, "本地存储")
	if err != nil {
		t.Fatal(err)
	}
	if updRect.X != stoRect.X {
		t.Fatalf("expected active sibling text left-aligned with inactive sibling: Updates.X=%.1f Storage.X=%.1f", updRect.X, stoRect.X)
	}
	assertClean(t, tt)
}

func TestAppearancePanelFullControls(t *testing.T) {
	open := myui.NewSignal(false)
	query := myui.NewSignal("")
	preview := myui.NewSignal("")
	var theme, motion, font string
	var scale, term int
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.AppearancePanel(design.LightPalette, settings.AppearancePanelProps{
				ThemeChoice:              "light",
				OnSelectTheme:            func(id string) { theme = id },
				MotionChoice:             "system",
				OnSelectMotion:           func(id string) { motion = id },
				UIScale:                  100,
				OnSelectUIScale:          func(v int) { scale = v },
				MonoFont:                 "Menlo",
				InstalledFonts:           []string{"Menlo", "Fira Code", "Zed Mono"},
				FontPickerOpen:           open,
				FontQuery:                query,
				PreviewFont:              preview,
				OnSelectMonoFont:         func(f string) { font = f },
				TerminalFontSize:         13,
				OnSelectTerminalFontSize: func(v int) { term = v },
			})
		})
	}, 800, 1300)
	defer tt.Close()
	tt.Frame()

	for _, l := range []string{"appearance-specimen", "specimen-ui-text", "specimen-code-line", "specimen-code-meta"} {
		if _, err := bounds(tt, l); err != nil {
			t.Fatalf("expected %s rendered: %v", l, err)
		}
	}
	if !tt.HasText("0O1lI") {
		t.Fatalf("specimen must contain the 0O1lI confusables line")
	}

	clickAll(t, tt, "Dark", "settings-motion-off", "settings-scale-110", "settings-terminal-size-16")
	if theme != "dark" || motion != "off" || scale != 110 || term != 16 {
		t.Fatalf("callbacks theme=%q motion=%q scale=%d term=%d", theme, motion, scale, term)
	}

	clickAll(t, tt, "mono-font-trigger")
	if !open.Peek() {
		t.Fatalf("trigger should open the picker")
	}
	if err := tt.Focus("mono-font-option-Fira Code"); err != nil {
		t.Fatalf("focus option: %v", err)
	}
	tt.Frame()
	if preview.Peek() != "Fira Code" {
		t.Fatalf("focus should preview Fira Code, got %q", preview.Peek())
	}
	if !tt.HasText("Fira Code · 13 pt × 100% = 13 pt") {
		t.Fatalf("specimen meta should follow focus preview")
	}
	query.Set("zed")
	tt.Frame()
	if _, err := bounds(tt, "mono-font-option-Zed Mono"); err != nil {
		t.Fatalf("search should keep Zed Mono: %v", err)
	}
	if _, err := bounds(tt, "mono-font-option-Fira Code"); err == nil {
		t.Fatalf("search should hide Fira Code")
	}
	clickAll(t, tt, "mono-font-option-Zed Mono")
	if font != "Zed Mono" || open.Peek() || preview.Peek() != "" {
		t.Fatalf("select font=%q open=%v preview=%q", font, open.Peek(), preview.Peek())
	}
	assertClean(t, tt)
}

func TestMonoFontOptionsOrdering(t *testing.T) {
	opts := settings.BuildMonoFontOptions([]string{"Zed Mono", "Menlo", "Fira Code", "Menlo"}, "Custom X")
	var got []string
	for _, o := range opts {
		got = append(got, o.Value)
	}
	// installed curated order first, then alphabetical, then current fallback, then remaining presets.
	if strings.Join(got[:3], ",") != "Menlo,Fira Code,Zed Mono" || !opts[0].Installed || opts[3].Value != "Custom X" || opts[3].Installed {
		t.Fatalf("unexpected order: %v", got)
	}
	presetsOnly := settings.BuildMonoFontOptions(nil, "")
	if len(presetsOnly) != len(settings.DefaultMonoFonts) {
		t.Fatalf("expected presets only, got %d", len(presetsOnly))
	}
	if f := settings.FilterMonoFonts(opts, "firacode"); len(f) != 1 {
		t.Fatalf("filter ignores spaces/case, got %v", f)
	}
}

func TestGeneralPanelIslandPolicyTable(t *testing.T) {
	enabled := myui.NewSignal(true)
	hide := myui.NewSignal(false)
	var vis, ring, badge string
	agents := []settings.IslandAgent{{ID: "a1", Name: "Shen", Code: "SK", Role: "backend"}, {ID: "a2", Name: "Lin", Code: "LH", Role: "frontend"}}
	policies := map[string]settings.IslandAgentPolicy{
		"a1": {Visibility: "pinned", RingTone: "leaf", ShowRuntimeBadge: true},
		"a2": {Visibility: "muted", RingTone: "berry"},
	}
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.IslandPanel(design.LightPalette, settings.IslandPanelProps{
				IslandEnabled: enabled, IslandHidePaths: hide,
				IslandTriggerMode: "active", IslandCompactStyle: "full",
				Agents: agents, AgentPolicies: policies,
				OnAgentVis:      func(id, v string) { vis = id + ":" + v },
				OnAgentRingTone: func(id, tone string) { ring = id + ":" + tone },
				OnAgentBadge:    func(id string, show bool) { badge = id + ":" + map[bool]string{true: "on", false: "off"}[show] },
			})
		})
	}, 820, 1400)
	defer tt.Close()
	tt.Frame()
	for _, l := range []string{"settings-island-preview", "settings-island-agents", "settings-island-agent-a1", "settings-island-agent-a2"} {
		if _, err := bounds(tt, l); err != nil {
			t.Fatalf("expected %s: %v", l, err)
		}
	}
	if pb, err := bounds(tt, "settings-island-preview"); err != nil || pb.X < 120 || pb.H > 50 {
		t.Fatalf("island preview must sit in right slot without crushing row title: bounds=%+v err=%v", pb, err)
	}
	clickAll(t, tt,
		"settings-island-agent-vis-a2-alertsOnly",
		"settings-island-agent-ring-a1-water",
		"settings-island-agent-badge-a1",
	)
	if vis != "a2:alertsOnly" || ring != "a1:water" || badge != "a1:off" {
		t.Fatalf("policy callbacks vis=%q ring=%q badge=%q", vis, ring, badge)
	}
	for _, tone := range settings.RingTones {
		if _, err := bounds(tt, "settings-island-agent-ring-a2-"+tone); err != nil {
			t.Fatalf("missing swatch %s: %v", tone, err)
		}
	}
	clickAll(t, tt, "settings-island-hide-paths", "settings-island-enabled")
	if !hide.Peek() || enabled.Peek() {
		t.Fatalf("switches not toggled")
	}
	assertClean(t, tt)
}

func TestIslandPreviewStripThreeStyles(t *testing.T) {
	for _, st := range []string{"full", "compact", "minimal"} {
		tt := myui.NewTester(func() {
			settings.IslandPreviewStrip(design.DarkPalette, settings.IslandPreviewStripProps{
				Enabled: true, Style: st, HidePaths: st == "minimal",
				Agents:   []settings.IslandAgent{{ID: "a", Name: "A", Role: "backend"}},
				Policies: map[string]settings.IslandAgentPolicy{"a": {RingTone: "wheat"}},
			})
		}, 400, 60)
		tt.Frame()
		if _, err := bounds(tt, "settings-island-preview"); err != nil {
			t.Fatalf("%s: %v", st, err)
		}
		assertClean(t, tt)
		tt.Close()
	}
}

func TestProfilePanelPreviewAndAvatarGrid(t *testing.T) {
	name := myui.NewSignal("")
	tag := myui.NewSignal("")
	var preset string
	var cleared, uploaded, saved, undone bool
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.ProfilePanel(design.LightPalette, settings.ProfilePanelProps{
				DisplayName: name, Tagline: tag,
				AvatarPreset: "user", AvatarAttachmentID: "att1", CanUpload: true, Dirty: true,
				OnSelectPreset: func(p string) { preset = p },
				OnUpload:       func() { uploaded = true },
				OnClearCustom:  func() { cleared = true },
				OnSave:         func() { saved = true },
				OnUndo:         func() { undone = true },
			})
		})
	}, 820, 1200)
	defer tt.Close()
	tt.Frame()
	if len(settings.AvatarPresets) < 15 {
		t.Fatalf("want >=15 presets, got %d", len(settings.AvatarPresets))
	}
	for _, p := range settings.AvatarPresets {
		if _, err := bounds(tt, "profile-preset-"+p); err != nil {
			t.Fatalf("missing preset %s: %v", p, err)
		}
	}
	if err := tt.Focus("profile-display-name"); err != nil {
		t.Fatalf("focus: %v", err)
	}
	tt.Type("Ada")
	tt.Frame()
	if name.Peek() != "Ada" || !tt.HasText("Ada") {
		t.Fatalf("live preview should follow the draft name, got %q", name.Peek())
	}
	clickAll(t, tt, "profile-preset-monogram", "profile-preset-tester", "profile-avatar-upload", "profile-avatar-clear", "profile-undo", "profile-save")
	if preset != "tester" || !uploaded || !cleared || !saved || !undone {
		t.Fatalf("callbacks preset=%q up=%v clear=%v save=%v undo=%v", preset, uploaded, cleared, saved, undone)
	}
	if settings.Monogram("  ada") != "A" || settings.Monogram("") != "U" {
		t.Fatalf("monogram helper")
	}
	assertClean(t, tt)
}

func TestDataAboutExtrasCLIAndPaths(t *testing.T) {
	var copied, revealed string
	var calls []string
	render := func(cli settings.CommandLineState) *myui.Tester {
		return myui.NewTester(func() {
			myui.Column().Children(func() {
				settings.AboutDiagnostics(design.LightPalette, settings.AboutDiagnosticsProps{
					Version: "1.2.3", CLI: cli, StorageBackend: "s3",
					OnCLIInstall: func() { calls = append(calls, "install") },
					OnCLIRemove:  func() { calls = append(calls, "remove") },
					OnCLIReplace: func() { calls = append(calls, "replace") },
					Paths: []settings.DataPath{
						{Key: "home", Label: "Home", Path: "/Users/a/.vibevalley"},
						{Key: "settings", Label: "Settings", Path: "/Users/a/.vibevalley/settings.json"},
					},
					OnCopy:   func(p string) { copied = p },
					OnReveal: func(p string) { revealed = p },
				})
			})
		}, 820, 900)
	}
	tt := render(settings.CommandLineState{Supported: true})
	tt.Frame()
	if !tt.HasText("1.2.3") {
		t.Fatalf("version missing")
	}
	clickAll(t, tt, "about-cli-install", "data-path-copy-settings", "data-path-reveal-home")
	assertClean(t, tt)
	tt.Close()
	tt = render(settings.CommandLineState{Supported: true, Installed: true, Outdated: true, Path: "/usr/local/bin/vibevalley"})
	tt.Frame()
	clickAll(t, tt, "about-cli-replace", "about-cli-remove")
	assertClean(t, tt)
	tt.Close()
	if strings.Join(calls, ",") != "install,replace,remove" || copied != "/Users/a/.vibevalley/settings.json" || revealed != "/Users/a/.vibevalley" {
		t.Fatalf("calls=%v copied=%q revealed=%q", calls, copied, revealed)
	}
}

func TestSharedFormPrimitives(t *testing.T) {
	draft := myui.NewSignal("")
	open := myui.NewSignal(true)
	var saved, undone, removing bool
	var fixTab string
	var dialog string
	src := protocol.KeySourceSettings
	hint := "…abcd"
	miss := protocol.MissingBinding
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.SaveBar(design.LightPalette, settings.SaveBarProps{
				Dirty: true, OnSave: func() { saved = true }, OnUndo: func() { undone = true },
			})
			settings.KeyRow(design.LightPalette, settings.KeyRowProps{
				Title: "Key", Status: protocol.KeyStatus{Source: &src, Hint: &hint}, Draft: draft, TestID: "k1",
				OnRemove: func(r bool) { removing = r },
			})
			settings.ReadinessCard(design.LightPalette, settings.ReadinessCardProps{
				Features: []protocol.Feature{protocol.FeatureOrchestrator, protocol.FeatureSpeech, protocol.FeatureImage},
				All: map[protocol.Feature]protocol.Readiness{
					protocol.FeatureOrchestrator: protocol.ReadinessReady(),
					protocol.FeatureSpeech:       protocol.ReadinessNotReady(miss),
					protocol.FeatureImage:        protocol.ReadinessNotReady(miss),
				},
				CollapseSameReason: true,
				OnFix:              func(tab string, _ protocol.Missing) { fixTab = tab },
			})
			settings.UnsavedSwitchDialog(design.LightPalette, settings.UnsavedSwitchDialogProps{
				Open: open, TargetLabel: "Models",
				OnSave:    func() { dialog = "save" },
				OnDiscard: func() { dialog = "discard" },
				OnStay:    func() { dialog = "stay" },
			})
		})
	}, 700, 900)
	defer tt.Close()
	tt.Frame()
	if _, err := bounds(tt, "readiness-row-ready"); err != nil {
		t.Fatalf("ready row: %v", err)
	}
	if _, err := bounds(tt, "readiness-row-lacking"); err != nil {
		t.Fatalf("lacking row: %v", err)
	}
	clickAll(t, tt, "settings-unsaved-discard")
	if dialog != "discard" || open.Peek() {
		t.Fatalf("dialog=%q open=%v", dialog, open.Peek())
	}
	clickAll(t, tt, "readiness-fix", "k1-remove", "settings-undo", "settings-save")
	if fixTab != "models" || !removing || !saved || !undone {
		t.Fatalf("fix=%q removing=%v saved=%v undone=%v", fixTab, removing, saved, undone)
	}
	assertClean(t, tt)
}
