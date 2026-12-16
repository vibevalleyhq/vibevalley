package design_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestPaperThemeIdentityAndPalettes(t *testing.T) {
	if design.ThemePaper != "paper" {
		t.Fatalf("ThemePaper = %q, want %q", design.ThemePaper, "paper")
	}
	if design.PaperLight.Name != design.ThemePaper || design.PaperLight.Dark {
		t.Fatalf("PaperLight = %+v, want Name=paper Dark=false", design.PaperLight.Name)
	}
	if design.PaperDark.Name != design.ThemePaper || !design.PaperDark.Dark {
		t.Fatalf("PaperDark = %+v, want Name=paper Dark=true", design.PaperDark.Name)
	}
	if design.PaperPalette(false).Name != design.ThemePaper || design.PaperPalette(true).Name != design.ThemePaper {
		t.Fatalf("PaperPalette returned unexpected theme name")
	}
	if design.PaletteForMode(false).Name != design.ThemePaper || design.PaletteForMode(true).Name != design.ThemePaper {
		t.Fatalf("PaletteForMode returned unexpected theme name")
	}
}

func TestPaperSegmentedTabsSwitchAndCheckbox(t *testing.T) {
	p := design.PaperLight
	segIdx := myui.NewSignal(0)
	tabIdx := myui.NewSignal(0)
	swOn := myui.NewSignal(false)
	cbChecked := myui.NewSignal(false)
	legacyTab := "board"
	legacySw := false

	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(520), style.Height(360)).Children(func() {
			design.Segmented(segIdx, []design.SegmentedOption{
				{ID: "a", Label: "Alpha"},
				{ID: "b", Label: "Beta", Count: 3},
				{ID: "c", Label: "Gamma"},
			}, false, p)

			design.SegmentedControl([]design.SegmentedOption{
				{ID: "board", Label: "Board"},
				{ID: "list", Label: "List"},
			}, legacyTab, func(id string) { legacyTab = id }, p)

			design.Tabs(tabIdx, []design.TabItem{
				{ID: "overview", Label: "Overview"},
				{ID: "diff", Label: "Diff", Count: 5},
			}, design.TabVariantUnderline, p)

			design.Switch(swOn, "Paper Switch", p)
			design.ToggleSwitch(legacySw, "Legacy Toggle", func() { legacySw = !legacySw }, p)
			design.Checkbox(cbChecked, "Accept terms", p)

			design.EllipsisText("Very long single line text that truncates cleanly with ellipsis when constrained", style.Width(160), style.TextColor(p.Ink))
			design.MiddlePathText("/Users/example/workspace/vibevalley/internal/desktop/views/projects_stream.go", style.Width(160), style.TextColor(p.Muted))
		})
	}, 520, 360)
	defer tester.Close()

	tester.Frame()

	// Segmented click + Right arrow navigation.
	if err := tester.Click("Beta"); err != nil {
		t.Fatalf("click Beta: %v", err)
	}
	if segIdx.Get() != 1 {
		t.Fatalf("segIdx after click Beta = %d, want 1", segIdx.Get())
	}
	tester.Key(0, myui.KeyRight)
	if segIdx.Get() != 2 {
		t.Fatalf("segIdx after KeyRight = %d, want 2", segIdx.Get())
	}

	// Legacy SegmentedControl callback (must not fire on mount, must fire on click).
	if legacyTab != "board" {
		t.Fatalf("legacyTab mutated on mount: %q", legacyTab)
	}
	if err := tester.Click("List"); err != nil {
		t.Fatalf("click List: %v", err)
	}
	if legacyTab != "list" {
		t.Fatalf("legacyTab after click List = %q, want list", legacyTab)
	}

	// Tabs click + Left arrow navigation.
	if err := tester.Click("Diff"); err != nil {
		t.Fatalf("click Diff tab: %v", err)
	}
	if tabIdx.Get() != 1 {
		t.Fatalf("tabIdx = %d, want 1", tabIdx.Get())
	}
	tester.Key(0, myui.KeyLeft)
	if tabIdx.Get() != 0 {
		t.Fatalf("tabIdx after KeyLeft = %d, want 0", tabIdx.Get())
	}

	// Switch, ToggleSwitch, and Checkbox toggles.
	if err := tester.Click("Paper Switch"); err != nil {
		t.Fatalf("click Paper Switch: %v", err)
	}
	if !swOn.Get() {
		t.Fatalf("expected Paper Switch on=true")
	}
	if err := tester.Click("Legacy Toggle"); err != nil {
		t.Fatalf("click Legacy Toggle: %v", err)
	}
	if !legacySw {
		t.Fatalf("expected Legacy Toggle=true")
	}
	if err := tester.Click("Accept terms"); err != nil {
		t.Fatalf("click Checkbox: %v", err)
	}
	if !cbChecked.Get() {
		t.Fatalf("expected Checkbox checked=true")
	}
}

func TestPaperDialogPopoverMenuComboboxAndDisclosure(t *testing.T) {
	p := design.PaperLight
	dialogOpen := myui.NewSignal(true)
	dialogClosedCount := 0

	popOpen := myui.NewSignal(false)
	menuOpen := myui.NewSignal(false)
	menuPicked := ""
	menuChecked := myui.NewSignal(false)

	comboQuery := myui.NewSignal("")
	comboPicked := ""

	collOpen := myui.NewSignal(false)
	accOpen1 := myui.NewSignal(true)
	accOpen2 := myui.NewSignal(false)

	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(640), style.Height(480)).Children(func() {
			anchor := design.ActionButton("Open Popover", design.ButtonSecondary, p).OnClick(func() {
				popOpen.Set(!popOpen.Get())
			})
			design.Tooltip(anchor, "Show details", "⌘D", p)
			design.Popover(anchor, popOpen, design.PopoverOptions{Width: 200}, func() {
				myui.Text("Popover Body")
			}, p)

			menu := design.Menu(menuOpen, p)
			menu.Trigger.Label("Open Menu").Style(style.Padding(4, 8)).Children(func() {
				myui.Text("Menu")
			})
			menu.Popup(180, func() {
				menu.Item("file", "Rename Item", "⌘R", false, func() { menuPicked = "rename" })
				menu.CheckItem(menuChecked, "Auto Save", nil)
				menu.Separator()
				menu.Item("delete", "Delete Item", "", true, func() { menuPicked = "delete" })
			})

			cb := design.Combobox(comboQuery, design.ComboboxOptions{
				Placeholder: "Choose runtime...",
				Label:       "Runtime Picker",
				Width:       220,
			}, p)
			cb.Popup(func() {
				cb.Item("claude", "Claude Code", "sparkle", func() { comboPicked = "claude" })
				cb.Item("codex", "Codex CLI", "terminal", func() { comboPicked = "codex" })
				cb.Empty()
			})

			design.Collapsible(collOpen, design.CollapsibleHeader{
				Title: "Advanced Options",
				Badge: "2",
			}, func() {
				myui.Text("Hidden Detail")
			}, p)

			design.Accordion([]design.AccordionSection{
				{
					Open:   accOpen1,
					Header: design.CollapsibleHeader{Title: "Section One"},
					Body:   func() { myui.Text("Body One") },
				},
				{
					Open:   accOpen2,
					Header: design.CollapsibleHeader{Title: "Section Two"},
					Body:   func() { myui.Text("Body Two") },
				},
			}, p)

			design.Dialog(dialogOpen, design.DialogOptions{
				ID:         "paper-test-dialog",
				Title:      "Confirm Action",
				CloseLabel: "Close Dialog",
				OnClose:    func() { dialogClosedCount++ },
				Body: func() {
					myui.Text("Are you sure?")
				},
			}, p)
		})
	}, 640, 480)
	defer tester.Close()

	tester.Frame()

	// Dialog starts open; Escape closes it and triggers OnClose.
	if !dialogOpen.Get() {
		t.Fatalf("expected dialog open initially")
	}
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	if dialogOpen.Get() {
		t.Fatalf("expected Escape to close paper Dialog")
	}
	if dialogClosedCount != 1 {
		t.Fatalf("expected OnClose called once, got %d", dialogClosedCount)
	}

	// Re-open dialog and close via close button.
	dialogOpen.Set(true)
	tester.Frame()
	if err := tester.Click("Close Dialog"); err != nil {
		t.Fatalf("click Close Dialog: %v", err)
	}
	tester.Frame()
	if dialogOpen.Get() || dialogClosedCount != 2 {
		t.Fatalf("expected close button to close dialog (open=%v count=%d)", dialogOpen.Get(), dialogClosedCount)
	}

	// Popover open and Escape dismiss.
	if err := tester.Click("Open Popover"); err != nil {
		t.Fatalf("click Open Popover: %v", err)
	}
	tester.Frame()
	if !popOpen.Get() {
		t.Fatalf("expected popover open=true")
	}
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	if popOpen.Get() {
		t.Fatalf("expected Escape to close popover")
	}

	// Menu open & select item.
	if err := tester.Click("Open Menu"); err != nil {
		t.Fatalf("click Open Menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Rename Item"); err != nil {
		t.Fatalf("click Rename Item: %v", err)
	}
	tester.Frame()
	if menuPicked != "rename" {
		t.Fatalf("menuPicked = %q, want rename", menuPicked)
	}

	// Collapsible & Accordion toggles.
	if err := tester.Click("Advanced Options"); err != nil {
		t.Fatalf("click Collapsible: %v", err)
	}
	tester.Frame()
	if !collOpen.Get() {
		t.Fatalf("expected Collapsible open=true")
	}
	if err := tester.Click("Section Two"); err != nil {
		t.Fatalf("click Accordion Section Two: %v", err)
	}
	tester.Frame()
	if !accOpen2.Get() {
		t.Fatalf("expected Accordion Section Two open=true")
	}

	// Ensure comboPicked variable is exercised cleanly.
	_ = comboPicked
}

func TestPaperSegmentedAndTabsZeroRebuildBudget(t *testing.T) {
	p := design.LightPalette
	segSel := myui.NewSignal(0)
	tabSel := myui.NewSignal(0)

	tester := myui.NewTester(func() {
		myui.Column().Style(style.Width(600), style.Height(300), style.Gap(12), style.Padding(12)).Children(func() {
			design.Segmented(segSel, []design.SegmentedOption{
				{ID: "a", Label: "Alpha", Count: 3},
				{ID: "b", Label: "Beta", Count: 5},
				{ID: "c", Label: "Gamma", Count: 7},
			}, false, p)
			design.Tabs(tabSel, []design.TabItem{
				{ID: "t1", Label: "Overview"},
				{ID: "t2", Label: "Timeline"},
				{ID: "t3", Label: "Activity"},
			}, design.TabVariantUnderline, p)
			design.Card(p, func() {
				design.SectionTitle(p, "Card Title", "Card Hint")
			}).Label("test-surface-card").Style(style.Padding(8))
		})
	}, 600, 300)
	defer tester.Close()
	tester.Frame()

	before := tester.Stats()
	if err := tester.Click("Beta"); err != nil {
		t.Fatalf("click Beta: %v", err)
	}
	if err := tester.Click("Timeline"); err != nil {
		t.Fatalf("click Timeline: %v", err)
	}
	after := tester.Stats()

	if segSel.Get() != 1 || tabSel.Get() != 1 {
		t.Fatalf("expected segSel=1 tabSel=1, got %d %d", segSel.Get(), tabSel.Get())
	}
	if deltaMade := after.Made - before.Made; deltaMade != 0 {
		t.Fatalf("expected 0 nodes recreated on Segmented/Tabs switch, got Made delta=%d", deltaMade)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
}
