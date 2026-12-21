package runtimes

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	shell "vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestRuntimeSidebarPreservesNameAndVersion(t *testing.T) {
	const label = "Desktop Runtime · 长名称与本地预览环境 – Engineering Preview"
	const version = "2026.12.10-preview+build.1234567890123456789"
	item := protocol.RuntimeInfo{Id: "codex", Preset: protocol.RuntimePreset{Label: label}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Version: new(version)})}
	for _, p := range []design.Palette{design.LightPalette, design.DarkPalette} {
		st := New()
		sh := shell.NewShell(nil, nil, p.Dark)
		t.Cleanup(sh.Close)
		tt := myui.NewTester(func() {
			myui.Column().Style(style.Width(256)).Children(func() {
				renderRuntimesSidebarList(sh, p, st, []protocol.RuntimeInfo{item}, "")
			})
		}, 256, 400)
		t.Cleanup(tt.Close)
		tt.Frame()
		name, okName := tt.Find(label)
		ver, okVer := tt.Find(version)
		if !okName || !okVer || name.Y+name.H > ver.Y || name.W < 120 || ver.X+ver.W > 256 || name.X+name.W > 256 {
			t.Fatalf("name or version missing, overlapping, or clipped: name=%v version=%v", name, ver)
		}
		if err := tt.Click("Runtime " + label); err != nil || st.SelectedID() != "codex" {
			t.Fatalf("select long runtime: %v, id=%q", err, st.SelectedID())
		}
		if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
			t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
		}
	}
}

func TestRuntimeOarLifecycleAndInventorySections(t *testing.T) {
	item := protocol.RuntimeInfo{
		Id:           "kimi",
		Preset:       protocol.RuntimePreset{Id: "kimi", Label: "Kimi Code"},
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Command: "/usr/local/bin/kimi", Version: new("2.7.5")}),
		Settings:     protocol.RuntimeSettings{Enabled: true},
	}
	st := New()
	st.SeedRuntimes([]protocol.RuntimeInfo{item}, "kimi")
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(760)).Children(func() {
			renderRuntimeOarSections(nil, design.LightPalette, st, item)
		})
	}, 760, 720)
	t.Cleanup(tt.Close)
	tt.Frame()

	if _, ok := tt.Find("oar-lifecycle-card-kimi"); !ok {
		t.Fatalf("expected oar-lifecycle-card-kimi to mount")
	}
	if _, ok := tt.Find("oar-inventory-card-kimi"); !ok {
		t.Fatalf("expected oar-inventory-card-kimi to mount")
	}
	if err := tt.Click("oar-inventory-tab-kimi-mcp"); err != nil {
		t.Fatalf("switch inventory tab to mcp: %v", err)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestRuntimeFirstScreenShowsUpdateAndInstallActions(t *testing.T) {
	installed := protocol.RuntimeInfo{
		Id:           "claude",
		Preset:       protocol.RuntimePreset{Id: "claude", Label: "Claude Code"},
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Command: "/usr/local/bin/claude", Version: new("1.0.0"), Via: protocol.ViaExecutable}),
		Settings:     protocol.RuntimeSettings{Enabled: true},
	}
	missing := protocol.RuntimeInfo{
		Id:           "codex",
		Preset:       protocol.RuntimePreset{Id: "codex", Label: "Codex"},
		Installation: protocol.NewInstallationNotFound(),
	}
	bundled := protocol.RuntimeInfo{
		Id:           "vivian",
		Preset:       protocol.RuntimePreset{Id: "vivian", Label: "Vivian"},
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Command: "(built in)", Version: new("1.0.0")}),
		Settings:     protocol.RuntimeSettings{Enabled: true},
	}

	st := New()
	st.SeedRuntimes([]protocol.RuntimeInfo{installed, missing, bundled}, "claude")
	sh := shell.NewShell(nil, nil, false)
	t.Cleanup(sh.Close)

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(800)).Children(func() {
			renderRuntimesSidebarHeader(sh, design.LightPalette, st, []protocol.RuntimeInfo{installed, missing, bundled})
			renderRuntimesDetailTopBar(sh, design.LightPalette, st, &installed, true, false)
			renderRuntimeSetup(sh, design.LightPalette, st, installed)
			renderRuntimeSetup(sh, design.LightPalette, st, missing)
			renderRuntimeSetup(sh, design.LightPalette, st, bundled)
		})
	}, 800, 600)
	t.Cleanup(tt.Close)
	tt.Frame()

	for _, want := range []string{
		"runtimes-upgrade-all",
		"runtime-topbar-upgrade-claude",
		"runtime-upgrade-claude",
		"runtime-install-codex",
	} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q to be mounted on first screen", want)
		}
	}
	if _, ok := tt.Find("runtime-upgrade-vivian"); ok {
		t.Fatalf("bundled vivian runtime must not render CLI upgrade button")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestVivianSettingsCardConvergesWithPrimaryChat(t *testing.T) {
	models := []protocol.ModelEntry{
		{Id: "custom/claude-opus-4-6", Name: "Relay Hub · claude-opus-4-6", IsDefault: true},
		{Id: "deepseek/deepseek-chat", Name: "DeepSeek · DeepSeek Chat"},
	}
	vivian := protocol.RuntimeInfo{
		Id:           protocol.OrchestratorRuntime,
		Preset:       protocol.RuntimePreset{Id: protocol.OrchestratorRuntime, Label: "Vivian"},
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Command: "(built in)", Version: new("1.0.0")}),
		Settings:     protocol.RuntimeSettings{Enabled: true},
		Models:       &models,
	}

	st := New()
	st.SeedRuntimes([]protocol.RuntimeInfo{vivian}, protocol.OrchestratorRuntime)
	sh := shell.NewShell(nil, nil, false)
	t.Cleanup(sh.Close)

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(800)).Children(func() {
			renderRuntimeSettingsCard(sh, design.LightPalette, st, vivian, false)
		})
	}, 800, 600)
	t.Cleanup(tt.Close)
	tt.Frame()

	if _, ok := tt.Find("Default Model Selector"); ok {
		t.Fatal("Vivian must not show duplicate Default Model Selector dropdown")
	}
	if _, ok := tt.Find("vivian-primary-model-tag"); !ok {
		t.Fatal("expected vivian-primary-model-tag showing active Primary Chat model")
	}
	if !tt.HasText("Relay Hub · claude-opus-4-6") {
		t.Fatalf("expected Primary Chat display name in Vivian settings card, got %v", tt.Texts())
	}
	if err := tt.Click("vivian-open-models-settings"); err != nil {
		t.Fatalf("click vivian-open-models-settings: %v", err)
	}
	tt.Frame()
	if sh.Route != shell.RouteSettings || sh.SubRoute != "/models" {
		t.Fatalf("expected navigation to /settings/models, got route=%s sub=%s", sh.Route, sh.SubRoute)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}
