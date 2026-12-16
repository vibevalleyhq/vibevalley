package widgets_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func assertCleanBudget(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects (%d): %v", len(got), got)
	}
}

func TestDrawerLayerStackEscape(t *testing.T) {
	p := design.PaperLight
	stack := design.NewLayerStack()
	open := myui.NewSignal(true)
	closed := 0

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Box().Style(style.Width(640), style.Height(480)).Children(func() {
			widgets.Drawer(p, stack, open, widgets.DrawerOptions{
				ID:      "inspector-drawer",
				Title:   "Inspector",
				Side:    widgets.DrawerRight,
				OnClose: func() { closed++ },
				Body: func() {
					myui.Text("Drawer body")
				},
				Footer: func() {
					design.Button("Done", design.ButtonOptions{Tone: design.ButtonPrimary}, p)
				},
			})
		})
	}, 640, 480)
	defer tt.Close()

	tt.Frame()
	if !stack.Contains("inspector-drawer") {
		t.Fatalf("expected inspector-drawer registered in LayerStack")
	}
	if !stack.HandleEscape() {
		t.Fatalf("expected HandleEscape to consume top drawer layer")
	}
	tt.Frame()
	if open.Get() {
		t.Fatalf("expected drawer open=false after Escape")
	}
	if closed != 1 {
		t.Fatalf("closed callback count = %d, want 1", closed)
	}
	assertCleanBudget(t, tt)
}

func TestDateColorAndFileUpload(t *testing.T) {
	p := design.PaperLight
	dateVal := myui.NewSignal("2026-03-15")
	pickerOpen := myui.NewSignal(false)
	hexVal := myui.NewSignal("#4D7A2A")
	picked := 0
	removed := -1

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Padding(12), style.Gap(12), style.Width(900), style.Height(560)).Children(func() {
			myui.Column().Style(style.Gap(10)).Children(func() {
				widgets.DateCalendar(dateVal, p)
				widgets.DatePicker(dateVal, pickerOpen, "Select date", p)
			})
			widgets.ColorPicker(hexVal, nil, p)
			myui.Box().Style(style.Width(260)).Children(func() {
				widgets.FileUpload(widgets.FileUploadOptions{
					Title: "Attach specs",
					Hint:  "Markdown or PDF",
					Files: []widgets.FileUploadItem{
						{Name: "design.md", SizeLabel: "14 KB"},
					},
					OnPick:   func() { picked++ },
					OnRemove: func(idx int) { removed = idx },
				}, p)
			})
		})
	}, 900, 560)
	defer tt.Close()

	tt.Frame()

	if err := tt.Click("calendar-next"); err != nil {
		t.Fatalf("click calendar-next: %v", err)
	}
	if err := tt.Click("calendar-cell-10"); err != nil {
		t.Fatalf("click calendar-cell-10: %v", err)
	}
	if dateVal.Get() == "2026-03-15" {
		t.Fatalf("expected dateVal to update after clicking next month cell")
	}

	if err := tt.Click("color-swatch-2"); err != nil {
		t.Fatalf("click color-swatch-2: %v", err)
	}
	if hexVal.Get() != "#2C6AA3" {
		t.Fatalf("hexVal = %q, want #2C6AA3", hexVal.Get())
	}

	if err := tt.Click("file-upload-pick"); err != nil {
		t.Fatalf("click file-upload-pick: %v", err)
	}
	if err := tt.Click("file-upload-remove-0"); err != nil {
		t.Fatalf("click file-upload-remove-0: %v", err)
	}
	if picked != 1 || removed != 0 {
		t.Fatalf("file upload callbacks = picked:%d removed:%d", picked, removed)
	}
	assertCleanBudget(t, tt)
}
