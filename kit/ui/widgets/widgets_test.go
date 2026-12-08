package widgets_test

import (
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
