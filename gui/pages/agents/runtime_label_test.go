package agents

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestWorkerRowShowsCompleteRuntimeName(t *testing.T) {
	p := design.PaperPalette(false)
	runtimeName := "DeepSeek Harness"
	rt := protocol.RuntimeInfo{Id: "dsh", Preset: protocol.RuntimePreset{Label: runtimeName}}
	ag := protocol.Agent{Id: "sample", Runtime: rt.Id, Name: "Helper", Duty: "Review changes", Enabled: true}
	pg := New()
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Fill)).Children(func() {
			renderSidebarAgentRow(nil, p, pg, ag, rt, true, false)
			myui.Row().Children(func() {
				design.Text(runtimeName, design.RoleCaption, p, style.SingleLine(true)).Label("full-name")
			})
		})
	}, 320, 200)
	defer tt.Close()
	for _, width := range []float32{360, 308} {
		tt.Resize(width, 200)
		tt.Frame()
		label, found := tt.Find(runtimeName)
		full, measured := tt.Find("full-name")
		toggle, visible := tt.Find("Toggle Agent sample")
		if !found || !measured || !visible || label.W < full.W || label.X+label.W > toggle.X || toggle.X+toggle.W > width {
			t.Fatalf("runtime label should fit before toggle: label=%v full=%v toggle=%v", label, full, toggle)
		}
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("unexpected bindings: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
