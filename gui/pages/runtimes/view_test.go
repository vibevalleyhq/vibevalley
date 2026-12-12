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
