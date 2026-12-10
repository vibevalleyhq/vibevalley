package design_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestTypographyRolesAndRowSkeletons(t *testing.T) {
	p := design.PaperPalette(false)
	active := myui.NewSignal("models")
	clicked := ""

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(420), style.Padding(12), style.Gap(10)).Children(func() {
			design.Text("Page Title", design.RolePageTitle, p)
			design.Text("Panel Title", design.RoleTitle, p)
			design.Text("Card Heading", design.RoleHeading, p)
			design.Text("Regular body text", design.RoleBody, p)
			design.Text("Muted helper text", design.RoleMuted, p)
			design.Text("Caption meta", design.RoleCaption, p)
			design.Text("pkg/design/typography.go", design.RoleCode, p)
			design.Text("42", design.RoleMetric, p)
			design.Ellipsis("Very long single line text that truncates", design.RoleBody, p)

			design.SectionGroup("Models", "3 configured", p, func() {
				design.SettingRow("Primary model", "Used by orchestrator", false, p, func() {
					design.Tag("Ready", design.TagToneOk, p)
				})
				design.SettingRow("Fallback", "", true, p, func() {
					design.CountPill("2", false, p)
				})
			})

			design.NavRow(design.NavRowProps{
				Label:  "nav-providers",
				Icon:   "key",
				Text:   "Providers",
				Active: false,
				OnClick: func() {
					clicked = "providers"
					active.Set("providers")
				},
			}, p)
			design.NavRow(design.NavRowProps{
				Label:    "nav-models",
				Icon:     "generate",
				Text:     "Models",
				Subtext:  "Scene bindings",
				ActiveFn: func() bool { return active.Get() == "models" },
				Trailing: func() { design.CountPill("3", true, p) },
				OnClick:  func() { clicked = "models" },
			}, p)
		})
	}, 460, 640)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("nav-providers"); err != nil {
		t.Fatalf("click nav-providers: %v", err)
	}
	tt.Frame()
	if clicked != "providers" || active.Peek() != "providers" {
		t.Fatalf("expected providers selected, got clicked=%q active=%q", clicked, active.Peek())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
