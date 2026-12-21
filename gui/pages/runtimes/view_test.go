package runtimes

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestRuntimeSidebarPreservesNameAndVersion(t *testing.T) {
	const label = "Desktop Runtime · 长名称与本地预览环境 – Engineering Preview"
	const version = "2026.12.10-preview+build.1234567890123456789"
	item := protocol.RuntimeInfo{Id: "codex", Preset: protocol.RuntimePreset{Label: label}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Version: new(version)})}
	for _, p := range []design.Palette{design.LightPalette, design.DarkPalette} {
		st := New()
		st.SeedRuntimes([]protocol.RuntimeInfo{item}, "")
		sh := state.NewApp(nil, p.Dark)
		t.Cleanup(sh.Close)
		tt := myui.NewTester(func() {
			myui.Column().Style(style.Width(256)).Children(func() {
				renderRuntimesSidebarList(sh, p, st, func() ([]protocol.RuntimeInfo, string, *protocol.RuntimeInfo, bool, bool) {
					return []protocol.RuntimeInfo{item}, st.SelectedID(), nil, true, false
				})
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

func TestVivianSettingsCardConvergesWithPrimaryChat(t *testing.T) {
	models := []protocol.ModelEntry{
		{Id: "custom/claude-opus-4-6", Name: "Relay Hub · claude-opus-4-6", IsDefault: true},
		{Id: "deepseek/deepseek-chat", Name: "DeepSeek · DeepSeek Chat"},
	}
	item := protocol.RuntimeInfo{
		Id:           protocol.OrchestratorRuntime,
		Preset:       protocol.RuntimePreset{Id: "vivian", Label: "Vivian"},
		Support:      protocol.RuntimeSupport{InProcess: true},
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaBundled, Command: "(built in)"}),
		Models:       &models,
		Settings:     protocol.RuntimeSettings{Enabled: true},
	}
	st := New()
	st.SeedRuntimes([]protocol.RuntimeInfo{item}, "vivian")
	sh := state.NewApp(nil, false)
	t.Cleanup(sh.Close)
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(760)).Children(func() {
			renderRuntimeSettingsCard(sh, design.LightPalette, st, item)
		})
	}, 760, 720)
	t.Cleanup(tt.Close)
	tt.Frame()

	if _, ok := tt.Find("Default Model Selector"); ok {
		t.Fatalf("Vivian should converge onto Primary Chat instead of rendering a duplicate Default Model Selector")
	}
	if _, ok := tt.Find("vivian-primary-model-tag"); !ok {
		t.Fatalf("expected vivian-primary-model-tag showing active Primary Chat model")
	}
	if !tt.HasText("Relay Hub · claude-opus-4-6") {
		t.Fatalf("expected Primary Chat model name on Vivian card, texts=%v", tt.Texts())
	}
	if err := tt.Click("vivian-open-models-settings"); err != nil {
		t.Fatalf("click vivian-open-models-settings: %v", err)
	}
	if sh.CurrentRoute() != state.RouteSettings || sh.CurrentSubRoute() != "/models" {
		t.Fatalf("expected navigation to /settings/models, got route=%q sub=%q", sh.CurrentRoute(), sh.CurrentSubRoute())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}
