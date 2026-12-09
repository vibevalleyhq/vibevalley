package design_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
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

func TestUnifiedControls(t *testing.T) {
	p := design.PaperLight
	btnClicks := 0
	closeClicks := 0
	linkClicks := 0
	groupPicked := "day"
	inputVal := myui.NewSignal("hello")
	textareaVal := myui.NewSignal("notes")
	numVal := myui.NewSignal(10.0)
	sliderVal := myui.NewSignal[float32](25)
	otpVal := myui.NewSignal("42")
	cbCard := myui.NewSignal(false)
	radioVal := myui.NewSignal("a")
	swCard := myui.NewSignal(false)
	selVal := myui.NewSignal("go")
	selOpen := myui.NewSignal(false)
	tagToggled := ""
	tagRemoved := ""

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(8), style.Width(720), style.Height(900)).Children(func() {
			design.Button("Save", design.ButtonOptions{
				Tone:        design.ButtonPrimary,
				Size:        design.ControlSizeMD,
				LeadingIcon: "check",
				Tooltip:     "Save changes",
			}, p).OnClick(func() { btnClicks++ })

			design.CloseButton("Close panel", p).OnClick(func() { closeClicks++ })
			design.LinkButton("Learn more", design.LinkButtonOptions{TrailingIcon: "next"}, p).OnClick(func() { linkClicks++ })

			design.ButtonGroup([]design.ButtonGroupItem{
				{ID: "day", Label: "Day"},
				{ID: "week", Label: "Week"},
			}, groupPicked, func(id string) { groupPicked = id }, p)

			design.Input(inputVal, design.InputOptions{
				Placeholder:  "Name",
				Label:        "bui-input",
				LeadingIcon:  "search",
				TrailingText: "px",
			}, p)
			design.Textarea(textareaVal, design.TextareaOptions{
				Placeholder: "Details",
				Label:       "bui-textarea",
				MinHeight:   48,
			}, p)
			design.NumberField(numVal, design.NumberFieldOptions{
				Min:   0,
				Max:   20,
				Step:  5,
				Unit:  "ms",
				Label: "latency",
			}, p)
			design.Slider(sliderVal, 0, 100, 5, p)
			design.InputOTP(otpVal, 4, p)

			design.CheckboxCard(cbCard, "Enable telemetry", "Send anonymized traces", p)
			design.Radio(radioVal, []design.RadioOption{
				{Value: "a", Label: "Option A"},
				{Value: "b", Label: "Option B", Desc: "Secondary"},
			}, p)
			design.RadioCard(radioVal, "c", "Option C", "Card option", p)
			design.SwitchCard(swCard, "Auto-save", "Persist edits automatically", p)
			design.Select(selVal, selOpen, []design.SelectOption{
				{Value: "go", Label: "Go"},
				{Value: "ts", Label: "TypeScript"},
			}, "Pick language", p)
			design.TagGroup([]design.TagGroupItem{
				{ID: "ui", Label: "UI", Selected: true},
				{ID: "core", Label: "Core", Tone: design.TagToneInfo},
			}, func(id string) { tagToggled = id }, func(id string) { tagRemoved = id }, "Empty", p)
			design.TagGroup(nil, nil, nil, "No tags yet", p)
		})
	}, 720, 900)

	tt.Frame()

	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save: %v", err)
	}
	if err := tt.Click("Close panel"); err != nil {
		t.Fatalf("click Close panel: %v", err)
	}
	if err := tt.Click("Learn more"); err != nil {
		t.Fatalf("click Learn more: %v", err)
	}
	if err := tt.Click("Week"); err != nil {
		t.Fatalf("click Week: %v", err)
	}
	if err := tt.Click("latency-inc"); err != nil {
		t.Fatalf("click latency-inc: %v", err)
	}
	if err := tt.Click("latency-dec"); err != nil {
		t.Fatalf("click latency-dec: %v", err)
	}
	if err := tt.Click("Enable telemetry"); err != nil {
		t.Fatalf("click CheckboxCard: %v", err)
	}
	if err := tt.Click("Option B"); err != nil {
		t.Fatalf("click Radio Option B: %v", err)
	}
	if err := tt.Click("Option C"); err != nil {
		t.Fatalf("click RadioCard Option C: %v", err)
	}
	if err := tt.Click("Auto-save"); err != nil {
		t.Fatalf("click SwitchCard: %v", err)
	}
	if err := tt.Click("tag-ui"); err != nil {
		t.Fatalf("click tag-ui: %v", err)
	}
	if err := tt.Click("tag-remove-core"); err != nil {
		t.Fatalf("click tag-remove-core: %v", err)
	}
	sliderVal.Set(75)
	tt.Frame()

	if btnClicks != 1 || closeClicks != 1 || linkClicks != 1 {
		t.Fatalf("clicks = (%d,%d,%d), want (1,1,1)", btnClicks, closeClicks, linkClicks)
	}
	if groupPicked != "week" {
		t.Fatalf("groupPicked = %q, want week", groupPicked)
	}
	if numVal.Get() != 10.0 {
		t.Fatalf("numVal = %v, want 10", numVal.Get())
	}
	if !cbCard.Get() || radioVal.Get() != "c" || !swCard.Get() {
		t.Fatalf("states = cb:%v radio:%q sw:%v", cbCard.Get(), radioVal.Get(), swCard.Get())
	}
	if tagToggled != "ui" || tagRemoved != "core" {
		t.Fatalf("tags = toggle:%q remove:%q", tagToggled, tagRemoved)
	}
	assertCleanBudget(t, tt)
}

func TestUnifiedDisplay(t *testing.T) {
	p := design.PaperDark
	design.SetMotionDisabled(true)
	t.Cleanup(design.ResetMotionOverride)

	crumbClicked := ""
	pagePicked := 0
	annAction := 0
	annDismiss := 0
	notifAction := 0
	notifDismiss := 0

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(640), style.Height(640)).Children(func() {
			myui.Row().Style(style.Gap(8)).Children(func() {
				design.Chip("Healthy", design.ChipOptions{Tone: design.TagToneOk, Icon: "ticked", Soft: true}, p)
				design.Chip("Alert", design.ChipOptions{Tone: design.TagToneBad}, p)
				design.Counter(42, true, p)
				design.Kbd("⌘K", p)
			})
			design.Breadcrumb([]design.BreadcrumbItem{
				{ID: "home", Label: "Home", OnClick: func() { crumbClicked = "home" }},
				{ID: "settings", Label: "Settings"},
			}, p)
			design.Pagination(2, 6, func(pg int) { pagePicked = pg }, p)
			design.Progress(0.65, false, p)
			design.Progress(0, true, p)
			design.Meter(72, 100, "Context window", design.TagToneWait, p)
			design.Announcement("New release", "Unified primitives are live.", "Explore",
				func() { annAction++ }, func() { annDismiss++ }, p)
			design.Notification(design.NotificationOptions{
				Title:       "Sync complete",
				Body:        "All workspaces updated cleanly.",
				ActionLabel: "View log",
				Tone:        design.TagToneOk,
				OnAction:    func() { notifAction++ },
				OnDismiss:   func() { notifDismiss++ },
			}, p)
		})
	}, 640, 640)

	tt.Frame()

	if err := tt.Click("breadcrumb-home"); err != nil {
		t.Fatalf("click breadcrumb-home: %v", err)
	}
	if err := tt.Click("pagination-next"); err != nil {
		t.Fatalf("click pagination-next: %v", err)
	}
	if err := tt.Click("Explore"); err != nil {
		t.Fatalf("click Explore: %v", err)
	}
	if err := tt.Click("Dismiss announcement"); err != nil {
		t.Fatalf("click Dismiss announcement: %v", err)
	}
	if err := tt.Click("View log"); err != nil {
		t.Fatalf("click View log: %v", err)
	}
	if err := tt.Click("Dismiss notification"); err != nil {
		t.Fatalf("click Dismiss notification: %v", err)
	}

	if crumbClicked != "home" || pagePicked != 3 {
		t.Fatalf("nav = crumb:%q page:%d", crumbClicked, pagePicked)
	}
	if annAction != 1 || annDismiss != 1 || notifAction != 1 || notifDismiss != 1 {
		t.Fatalf("callbacks = (%d,%d,%d,%d)", annAction, annDismiss, notifAction, notifDismiss)
	}
	assertCleanBudget(t, tt)
}

func TestProgressDial(t *testing.T) {
	p := design.PaperLight
	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Padding(8), style.Gap(8)).Children(func() {
			design.ProgressDial(0, 14, p.Accent)
			design.ProgressDial(0.42, 14, p.Accent)
			design.ProgressDial(1, 14, p.Accent)
			design.ProgressDial(7, 0, p.Accent)
		})
	}, 200, 60)
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads: %v", got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects: %v", got)
	}
}
