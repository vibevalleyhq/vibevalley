package widgets_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

func TestVirtualListTableAndTree(t *testing.T) {
	p := components.DarkPalette
	type item struct {
		ID   string
		Name string
		Kind string
	}
	items := []item{
		{ID: "1", Name: "file.go", Kind: "Go"},
		{ID: "2", Name: "main.go", Kind: "Go"},
	}
	selectedTree := myui.NewSignal("")
	clickedTree := ""

	cols := []myui.TableColumn{
		{Title: "Name", Sortable: true},
		{Title: "Kind", Width: 80},
	}
	roots := []widgets.TreeItemNode{
		{
			ID:    "root",
			Label: "kit",
			Children: []widgets.TreeItemNode{
				{ID: "ui", Label: "ui"},
				{ID: "term", Label: "term"},
			},
		},
	}

	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Row().Style(style.Width(600), style.Height(300), style.Gap(8), style.Padding(8)).Children(func() {
			widgets.VirtualList(p, widgets.VirtualListOptions[item, string]{
				Items: items,
				Key:   func(it item) string { return it.ID },
				RenderRow: func(it item, _ myui.ListRow) {
					myui.Text(it.Name).Style(style.TextColor(p.Ink))
				},
			})
			widgets.DataTable(p, widgets.DataTableOptions[item, string]{
				Items:   items,
				Key:     func(it item) string { return it.ID },
				Columns: cols,
				RenderCell: func(it item, col int) {
					if col == 0 {
						myui.Text(it.Name)
					} else {
						myui.Text(it.Kind)
					}
				},
			})
			widgets.TreeView(p, roots, selectedTree, func(id string) {
				clickedTree = id
			})
		})
	}, 600, 300)

	tester.Frame()
	if err := tester.Click("kit"); err != nil {
		t.Fatalf("click tree node 'kit': %v", err)
	}
	if clickedTree != "root" {
		t.Fatalf("expected clickedTree='root', got %q", clickedTree)
	}
	tester.Frame()
	if err := tester.Click("ui"); err != nil {
		t.Fatalf("click expanded child node 'ui': %v", err)
	}
	if clickedTree != "ui" {
		t.Fatalf("expected clickedTree='ui', got %q", clickedTree)
	}
}

func TestBlockEditorIME_Split_UndoRedo(t *testing.T) {
	p := components.LightPalette
	state := widgets.NewBlockEditorState([]widgets.EditorBlock{
		{ID: "b1", Kind: widgets.BlockParagraph, Text: "Hello "},
	}, nil)
	state.SelStart = 6
	state.SelEnd = 6

	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Box().Style(style.Padding(8)).Children(func() {
			widgets.BlockEditor(p, state, 400)
		})
	}, 440, 240)

	tester.Frame()
	if err := tester.Click("block-editor"); err != nil {
		t.Fatalf("focus block-editor: %v", err)
	}

	tester.Compose("shijie", 6)
	if !state.HasMark || state.Active().Text != "Hello shijie" {
		t.Fatalf("unexpected marked state: hasMark=%v text=%q", state.HasMark, state.Active().Text)
	}
	tester.Type("世界")
	if state.HasMark || state.Active().Text != "Hello 世界" {
		t.Fatalf("unexpected committed text: hasMark=%v text=%q", state.HasMark, state.Active().Text)
	}

	state.SplitBlock()
	if len(state.Blocks) != 2 || state.ActiveBlock != 1 {
		t.Fatalf("expected 2 blocks after split, got %d (active=%d)", len(state.Blocks), state.ActiveBlock)
	}

	state.Backspace()
	if len(state.Blocks) != 1 || state.Active().Text != "Hello 世界" {
		t.Fatalf("expected merged single block, got len=%d text=%q", len(state.Blocks), state.Active().Text)
	}

	if !state.Undo() || len(state.Blocks) != 2 {
		t.Fatalf("expected 2 blocks after Undo")
	}
	if !state.Redo() || len(state.Blocks) != 1 {
		t.Fatalf("expected 1 block after Redo")
	}
}

func TestCodeBlockAndDiffView(t *testing.T) {
	p := components.DarkPalette
	diffLines := widgets.ComputeLineDiff("line1\nold\nline3", "line1\nnew\nline3")
	if len(diffLines) != 4 {
		t.Fatalf("expected 4 diff lines, got %d: %+v", len(diffLines), diffLines)
	}
	copied := ""

	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Column().Style(style.Padding(8), style.Gap(8), style.Width(560), style.Height(500)).Children(func() {
			widgets.CodeBlock(p, widgets.CodeBlockOptions{
				Language: "go",
				Code:     "fmt.Println(1)",
				OnCopy:   func(code string) { copied = code },
			})
			widgets.DiffView(p, widgets.DiffViewOptions{
				Title: "demo.go",
				Lines: diffLines,
			})
		})
	}, 580, 520)

	tester.Frame()
	if err := tester.Click("Copy code"); err != nil {
		t.Fatalf("click Copy code: %v", err)
	}
	if copied != "fmt.Println(1)" {
		t.Fatalf("unexpected copied code: %q", copied)
	}

	// Large (>500 lines) multi-hunk file preserves middle context via Patience anchors
	// and folds unchanged lines cleanly so true hunks appear immediately with a single line-number column.
	var oldB, newB strings.Builder
	for i := 1; i <= 800; i++ {
		line := fmt.Sprintf("func helper%03d() int { return %d }\n", i, i)
		switch i {
		case 42:
			oldB.WriteString("func helper042() int { return 42 }\n")
			newB.WriteString("func helper042() int { return 4200 }\n")
		case 720:
			oldB.WriteString("func helper720() int { return 720 }\n")
			newB.WriteString("func helper720() int { return 7200 }\n")
		default:
			oldB.WriteString(line)
			newB.WriteString(line)
		}
	}
	largeDiff := widgets.ComputeLineDiff(strings.TrimSuffix(oldB.String(), "\n"), strings.TrimSuffix(newB.String(), "\n"))
	addedCount, removedCount := 0, 0
	for _, dl := range largeDiff {
		if dl.Kind == widgets.DiffAdded {
			addedCount++
		} else if dl.Kind == widgets.DiffRemoved {
			removedCount++
		}
	}
	if addedCount != 2 || removedCount != 2 {
		t.Fatalf("expected Patience anchor diff to report +2/-2 on 800-line file, got +%d/-%d", addedCount, removedCount)
	}
	collapsed := widgets.CollapseDiffContext(largeDiff, 3)
	if len(collapsed) >= 30 {
		t.Fatalf("expected collapsed 800-line diff < 30 rows, got %d", len(collapsed))
	}
}

func TestToastModalAndCommandPalette(t *testing.T) {
	p := components.LightPalette
	stack := components.NewLayerStack()
	toasts := widgets.NewToastStack()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	toasts.Push(now, "Saved", "All changes persisted", components.TagToneOk, 3*time.Second)
	if len(toasts.Items()) != 1 {
		t.Fatalf("expected 1 toast")
	}
	if pruned := toasts.Prune(now.Add(4 * time.Second)); pruned != 1 {
		t.Fatalf("expected 1 pruned toast, got %d", pruned)
	}

	items := []widgets.CommandItem{
		{ID: "open-settings", Title: "Open Settings", Category: "App", Shortcut: "Cmd+,"},
		{ID: "new-note", Title: "Create New Note", Category: "Notes", Shortcut: "Cmd+N"},
		{ID: "toggle-term", Title: "Toggle Terminal", Category: "View", Shortcut: "Cmd+`"},
	}
	filtered := widgets.FilterCommands(items, "term")
	if len(filtered) != 1 || filtered[0].ID != "toggle-term" {
		t.Fatalf("unexpected filtered commands: %+v", filtered)
	}

	modalOpen := myui.NewSignal(true)
	palState := widgets.NewCommandPaletteState()
	palState.Open.Set(true)

	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Box().Style(style.Width(640), style.Height(480)).Children(func() {
			widgets.ModalDialog(p, stack, modalOpen, widgets.ModalOptions{
				ID:             "confirm-modal",
				Title:          "Confirm",
				CloseOnEscape:  true,
				CloseOnOutside: true,
				Body: func() {
					myui.Text("Proceed?")
				},
			})
			widgets.CommandPalette(p, stack, palState, items)
			toasts.Render(p)
		})
	}, 640, 480)

	tester.Frame()
	if stack.Len() != 2 || !stack.IsTop("command-palette") {
		t.Fatalf("expected 2 layers with command-palette on top, len=%d", stack.Len())
	}
	if !stack.HandleEscape() {
		t.Fatalf("expected first Escape consumed")
	}
	if palState.Open.Get() || !modalOpen.Get() || stack.Len() != 1 {
		t.Fatalf("expected palette closed and modal still open: pal=%v modal=%v len=%d", palState.Open.Get(), modalOpen.Get(), stack.Len())
	}
	if !stack.HandleEscape() || modalOpen.Get() || stack.Len() != 0 {
		t.Fatalf("expected modal dismissed on second Escape")
	}
}

func TestBlockEditorPointerSelectionNavigationAndClipboard(t *testing.T) {
	state := widgets.NewBlockEditorState([]widgets.EditorBlock{
		{ID: "b0", Kind: widgets.BlockParagraph, Text: "Hello world"},
		{ID: "b1", Kind: widgets.BlockParagraph, Text: "Second line"},
	}, nil)

	var clip string
	state.ClipboardRead = func() string { return clip }
	state.ClipboardWrite = func(s string) { clip = s }

	// Render once to ensure layouts are shaped.
	p := components.LightPalette
	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		widgets.BlockEditor(p, state, 480)
	}, 520, 240)
	tester.Frame()

	// Pointer press & drag on block 1 selects a range via IndexForPoint.
	state.HandleBlockPointer(1, myui.Point{X: 0, Y: 4}, myui.PointerEvent{Kind: myui.PointerPress, Button: 0})
	if state.ActiveBlock != 1 || state.SelStart != 0 || state.SelEnd != 0 {
		t.Fatalf("after click block 1: active=%d sel=%d..%d", state.ActiveBlock, state.SelStart, state.SelEnd)
	}
	state.HandleBlockPointer(1, myui.Point{X: 400, Y: 4}, myui.PointerEvent{Kind: myui.PointerMove, Button: 0})
	state.HandleBlockPointer(1, myui.Point{X: 400, Y: 4}, myui.PointerEvent{Kind: myui.PointerRelease, Button: 0})
	if state.SelectedText() != "Second line" {
		t.Fatalf("drag selected %q, want %q", state.SelectedText(), "Second line")
	}

	// Home / End + Shift+Arrow selection.
	if !state.HandleKey(myui.KeyEvent{Key: myui.KeyHome}) {
		t.Fatal("KeyHome not handled")
	}
	if state.SelStart != 0 || state.SelEnd != 0 {
		t.Fatalf("after Home: sel=%d..%d", state.SelStart, state.SelEnd)
	}
	for range 6 {
		state.HandleKey(myui.KeyEvent{Key: myui.KeyRight, Mods: myui.Shift})
	}
	if got := state.SelectedText(); got != "Second" {
		t.Fatalf("Shift+Right x6 selected %q, want %q", got, "Second")
	}

	// Cmd+C / Cmd+X / Cmd+V / Cmd+A.
	if !state.HandleKey(myui.KeyEvent{Key: myui.KeyC, Mods: myui.Cmd}) || clip != "Second" {
		t.Fatalf("Cmd+C clip=%q, want %q", clip, "Second")
	}
	if !state.HandleKey(myui.KeyEvent{Key: myui.KeyX, Mods: myui.Cmd}) {
		t.Fatal("Cmd+X not handled")
	}
	if state.Active().Text != " line" {
		t.Fatalf("after Cmd+X text=%q, want %q", state.Active().Text, " line")
	}
	// DeleteForward removes leading space.
	if !state.HandleKey(myui.KeyEvent{Key: myui.KeyDelete}) {
		t.Fatal("KeyDelete not handled")
	}
	if state.Active().Text != "line" {
		t.Fatalf("after Delete text=%q, want %q", state.Active().Text, "line")
	}
	// KeyUp moves to block 0; KeyEnd jumps to end; Cmd+V pastes "Second".
	if !state.HandleKey(myui.KeyEvent{Key: myui.KeyUp}) || state.ActiveBlock != 0 {
		t.Fatalf("KeyUp active=%d, want 0", state.ActiveBlock)
	}
	state.HandleKey(myui.KeyEvent{Key: myui.KeyEnd})
	if !state.HandleKey(myui.KeyEvent{Key: myui.KeyV, Mods: myui.Cmd}) {
		t.Fatal("Cmd+V not handled")
	}
	if state.Blocks[0].Text != "Hello worldSecond" {
		t.Fatalf("after Cmd+V block 0 = %q, want %q", state.Blocks[0].Text, "Hello worldSecond")
	}
	// Cmd+A selects whole block 0; KeyDown moves back to block 1.
	state.HandleKey(myui.KeyEvent{Key: myui.KeyA, Mods: myui.Cmd})
	if state.SelectedText() != "Hello worldSecond" {
		t.Fatalf("Cmd+A selected %q", state.SelectedText())
	}
	if !state.HandleKey(myui.KeyEvent{Key: myui.KeyDown}) || state.ActiveBlock != 1 {
		t.Fatalf("KeyDown active=%d, want 1", state.ActiveBlock)
	}
}
