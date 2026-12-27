package blockeditor_test

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func strPtr(s string) *string               { return &s }
func u8Ptr(v uint8) *uint8                  { return &v }
func u32Ptr(v uint32) *uint32               { return &v }
func boolPtr(v bool) *bool                  { return &v }
func jsNumPtr(v float64) *protocol.JsNumber { n := protocol.JsNumber(v); return &n }

func assertCleanTester(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func buildAll30BlocksFixture() ([]protocol.DocBlock, []string) {
	okTone := protocol.KpiToneOk
	embedMode := protocol.EmbedDisplayModeCard
	statusTodo := protocol.IssueStatusTodo

	toggleChildren := []protocol.DocBlock{
		{ID: "toggle-child-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Nested toggle child"}}},
	}
	col1Children := []protocol.DocBlock{
		{ID: "col1-p1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Left column prose"}}},
	}
	col2Children := []protocol.DocBlock{
		{ID: "col2-p1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Right column prose"}}},
	}
	colsChildren := []protocol.DocBlock{
		{ID: "k-column", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeColumn, Column: &protocol.BlockColumn{WidthRatio: jsNumPtr(0.5)}}, Children: &col1Children},
		{ID: "k-column-2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeColumn, Column: &protocol.BlockColumn{WidthRatio: jsNumPtr(0.5)}}, Children: &col2Children},
	}

	blocks := []protocol.DocBlock{
		{ID: "k-prose", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Hello **bold** `code` [[note:n1|Architecture]] #42"}}},
		{ID: "k-heading", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: "Section Heading"}}},
		{ID: "k-bulleted", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "Bullet item"}}},
		{ID: "k-numbered", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: "Numbered item"}}},
		{ID: "k-todo", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: "Completed task"}}},
		{ID: "k-callout", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneInfo, Title: strPtr("Note"), Text: "Callout body"}}},
		{ID: "k-quote", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: "Simplicity is prerequisite for reliability.", Attribution: strPtr("Dijkstra")}}},
		{ID: "k-code", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: strPtr("go"), Code: "package main\nfunc main() {}"}}},
		{ID: "k-divider", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeDivider}},
		{ID: "k-toggle", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "Expandable section"}}, Children: &toggleChildren},
		{ID: "k-columns", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeColumns}, Children: &colsChildren},
		{ID: "k-table", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &protocol.BlockTable{
			Headers: []string{"Name", "Score"},
			Rows:    [][]string{{"Alpha", "90"}, {"Beta", "75"}},
		}}},
		{ID: "k-bookmark", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBookmark, Bookmark: &protocol.BlockBookmark{Url: "https://vibevalley.dev", Title: strPtr("VibeValley"), Description: strPtr("Native agent workbench")}}},
		{ID: "k-toc", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeToc, Toc: &protocol.BlockToc{MaxLevel: u8Ptr(3)}}},
		{ID: "k-pageBreak", Kind: protocol.BlockKind{Type: protocol.BlockKindTypePageBreak, PageBreak: &protocol.BlockPageBreak{Title: strPtr("Slide 2"), SpeakerNotes: strPtr("Discuss roadmap")}}},
		{ID: "k-chart", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeChart, Chart: &protocol.BlockChart{
			Title:  strPtr("Quarterly"),
			Kind:   protocol.ChartKindBar,
			Labels: []string{"Q1", "Q2"},
			Series: []protocol.DocChartSeries{{Name: "Rev", Data: []protocol.JsNumber{10, 20}}},
		}}},
		{ID: "k-diagram", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeDiagram, Diagram: &protocol.BlockDiagram{Title: strPtr("Flow"), Source: "flowchart LR\n  A --> B"}}},
		{ID: "k-math", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeMath, Math: &protocol.BlockMath{Expression: `E = mc^2 \to \infty`, Display: boolPtr(true)}}},
		{ID: "k-kpi", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeKpi, Kpi: &protocol.BlockKpi{
			Items: []protocol.DocKpiItem{{Label: "Velocity", Value: "42", Delta: strPtr("+15%"), Tone: &okTone}},
		}}},
		{ID: "k-compare", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCompare, Compare: &protocol.BlockCompare{
			Title: strPtr("UI Diff"), BeforeLabel: "Before", AfterLabel: "After", BeforeAsset: "a.png", AfterAsset: "b.png",
		}}},
		{ID: "k-svgArtifact", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeSvgArtifact, SvgArtifact: &protocol.BlockSvgArtifact{
			Title:     strPtr("Badge"),
			SvgMarkup: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 40"><rect width="80" height="40" fill="#4f46e5"/></svg>`,
		}}},
		{ID: "k-motionScene", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeMotionScene, MotionScene: &protocol.BlockMotionScene{
			Title: strPtr("Intro"), Source: `{"fps":30,"duration":2,"width":320,"height":180}`, DurationSecs: jsNumPtr(2.0),
		}}},
		{ID: "k-widget", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeWidget, Widget: &protocol.BlockWidget{
			WidgetId: "w1",
			Title:    strPtr("Counter"),
			Source:   strPtr(`export default function Counter() { const [n, setN] = useState(42); return <Card><Metric label="WidgetVal" value={String(n)} /><Button label="IncWidget" onPress={() => setN(n + 1)} /></Card>; }`),
		}}},
		{ID: "k-preview", Kind: protocol.BlockKind{Type: protocol.BlockKindTypePreview, Preview: &protocol.BlockPreview{
			Entry: "dist/index.html", Title: strPtr("App Preview"), Height: u32Ptr(240),
		}}},
		{ID: "k-embed", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeEmbed, Embed: &protocol.BlockEmbed{
			Url: "https://github.com/vibevalley", Mode: &embedMode, Meta: &protocol.EmbedMeta{Provider: protocol.EmbedKindGithub, CanonicalUrl: "https://github.com/vibevalley", Title: strPtr("GitHub Repo")},
		}}},
		{ID: "k-media", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeMedia, Media: &protocol.BlockMedia{
			MediaKind: protocol.MediaKindImage, Src: "assets/demo.png", Caption: strPtr("Screenshot"),
		}}},
		{ID: "k-baseEmbed", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{
			NoteId: "base-1",
		}}},
		{ID: "k-issueCard", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeIssueCard, IssueCard: &protocol.BlockIssueCard{
			IssueId: "iss-42",
		}}},
		{ID: "k-issueList", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeIssueList, IssueList: &protocol.BlockIssueList{
			Status: &statusTodo, Limit: u32Ptr(5),
		}}},
	}

	expectedLabels := []string{
		"block-prose-k-prose",
		"block-heading-k-heading",
		"block-bulleted-k-bulleted",
		"block-numbered-k-numbered",
		"block-todo-k-todo",
		"block-callout-k-callout",
		"block-quote-k-quote",
		"block-code-k-code",
		"block-divider-k-divider",
		"block-toggle-k-toggle",
		"block-columns-k-columns",
		"block-column-k-column",
		"block-table-k-table",
		"block-bookmark-k-bookmark",
		"block-toc-k-toc",
		"block-pageBreak-k-pageBreak",
		"block-chart-k-chart",
		"block-diagram-k-diagram",
		"block-math-k-math",
		"block-kpi-k-kpi",
		"block-compare-k-compare",
		"block-svgArtifact-k-svgArtifact",
		"block-motionScene-k-motionScene",
		"block-widget-k-widget",
		"block-preview-k-preview",
		"block-embed-k-embed",
		"block-media-k-media",
		"block-baseEmbed-k-baseEmbed",
		"block-issueCard-k-issueCard",
		"block-issueList-k-issueList",
	}
	return blocks, expectedLabels
}

func TestRenderAll30BlockKindsZeroFallback(t *testing.T) {
	blocks, expectedLabels := buildAll30BlocksFixture()
	if len(expectedLabels) != 30 {
		t.Fatalf("expected 30 block kinds in fixture, got %d", len(expectedLabels))
	}
	baseHookCalled := false
	ctx := &blockeditor.DocContext{
		NoteID:   "note-all-30",
		DocTitle: "All 30 Blocks",
		Blocks:   blocks,
		Issues: []protocol.Issue{
			{Id: "iss-42", Number: 42, Title: "Ship Block Editor", Status: protocol.IssueStatusTodo, Tags: []string{"ui"}},
		},
		Presences: []blockeditor.BlockPresence{
			{BlockID: "k-prose", ActorID: "agent-1", Name: "Claude", IsAgent: true, ColorHex: "#4f46e5"},
		},
		MediaPins: map[string][]blockeditor.MediaPin{
			"k-media": {{ID: "p1", Number: 1, X: 0.25, Y: 0.4, Title: "Align", Comment: "Shift 4px"}},
		},
		RenderBaseEmbed: func(noteID, blockID string) bool {
			baseHookCalled = noteID == "base-1" && blockID == "k-baseEmbed"
			return false
		},
	}

	tt := myui.NewTester(func() {
		blockeditor.RenderBlockTree(design.LightPalette, ctx)
	}, 1024, 3600)
	defer tt.Close()
	tt.Frame()

	if !baseHookCalled {
		t.Fatalf("expected RenderBaseEmbed hook to be invoked for baseEmbed block")
	}
	for _, lbl := range expectedLabels {
		if _, ok := tt.Find(lbl); !ok {
			t.Fatalf("missing rendered block element for %q (possible fallback or omission)", lbl)
		}
	}
	if _, ok := tt.Find("block-presence-k-prose"); !ok {
		t.Fatalf("expected collaborator presence overlay on k-prose")
	}
	if _, ok := tt.Find("media-pins-k-media"); !ok {
		t.Fatalf("expected media annotation overlay on k-media")
	}
	if !tt.HasExactText("42") {
		t.Fatalf("expected BlockWidget to render initial TSX state 42 via pkg/genui")
	}
	if err := tt.Click("IncWidget"); err != nil {
		t.Fatalf("click IncWidget inside BlockWidget: %v", err)
	}
	tt.Frame()
	if !tt.HasExactText("43") {
		t.Fatalf("expected BlockWidget click to update TSX state to 43 via pkg/genui")
	}
	assertCleanTester(t, tt)
}

func TestToggleCollapseAndRecursiveListIndent(t *testing.T) {
	children := []protocol.DocBlock{
		{ID: "c1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Inside toggle"}}},
	}
	blocks := []protocol.DocBlock{
		{ID: "t1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "Details"}}, Children: &children},
		{ID: "l1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "Parent"}}},
		{ID: "l2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "Child"}}},
	}

	var updated *protocol.DocBlock
	ctx := &blockeditor.DocContext{
		Blocks: blocks,
		OnUpdateBlock: func(b protocol.DocBlock) {
			cp := b
			updated = &cp
		},
	}
	tt := myui.NewTester(func() {
		blockeditor.RenderBlockTree(design.LightPalette, ctx)
	}, 900, 400)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find("toggle-children-t1"); !ok {
		t.Fatalf("expected toggle children visible initially")
	}
	if err := tt.Click("toggle-chevron-t1"); err != nil {
		t.Fatalf("click toggle-chevron-t1: %v", err)
	}
	if updated == nil || updated.Collapsed == nil || !*updated.Collapsed {
		t.Fatalf("expected OnUpdateBlock with Collapsed=true, got %+v", updated)
	}
	assertCleanTester(t, tt)

	// Pure IndentBlock / OutdentBlock / SplitListItem roundtrip
	indented, ok := blockeditor.IndentBlock(blocks, "l2")
	if !ok || len(indented) != 2 || indented[1].Children == nil || len(*indented[1].Children) != 1 {
		t.Fatalf("expected l2 indented under l1, ok=%v blocks=%+v", ok, indented)
	}
	outdented, ok := blockeditor.OutdentBlock(indented, "l2")
	if !ok || len(outdented) != 3 {
		t.Fatalf("expected l2 outdented back to root, ok=%v len=%d", ok, len(outdented))
	}
	splitRes, ok := blockeditor.SplitListItem(outdented, "l2", "Ch", "ild", strPtr("l3"))
	if !ok || splitRes == nil || splitRes.Focus.BlockID != "l3" {
		t.Fatalf("expected SplitListItem to create l3, ok=%v res=%+v", ok, splitRes)
	}
}

func TestColumnWrapMoveAndPrune(t *testing.T) {
	blocks := []protocol.DocBlock{
		{ID: "a", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Alpha"}}},
		{ID: "b", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Beta"}}},
		{ID: "c", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Gamma"}}},
	}

	wrapped := blockeditor.WrapBlocksInColumns(blocks, "b", "a", false)
	if len(wrapped) != 2 || wrapped[0].Kind.Type != protocol.BlockKindTypeColumns {
		t.Fatalf("expected a+b wrapped in columns, got %+v", wrapped)
	}
	col0ID := (*wrapped[0].Children)[0].ID
	moved := blockeditor.MoveBlockIntoColumns(wrapped, "c", col0ID)
	if len(moved) != 1 || len(*(*moved[0].Children)[0].Children) != 2 {
		t.Fatalf("expected c moved into first column, got %+v", moved)
	}

	// Empty columns container gets pruned
	emptyCols := []protocol.DocBlock{
		{ID: "cols-empty", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeColumns}, Children: &[]protocol.DocBlock{}},
		blocks[0],
	}
	pruned := blockeditor.PruneEmptyColumnsContainers(emptyCols)
	if len(pruned) != 1 || pruned[0].ID != "a" {
		t.Fatalf("expected empty columns pruned, got %+v", pruned)
	}
}

func TestTableSortAndRowColMutations(t *testing.T) {
	tbl := protocol.DocBlock{
		ID: "tbl1",
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeTable,
			Table: &protocol.BlockTable{
				Headers: []string{"Item", "Count"},
				Rows:    [][]string{{"Zebra", "2"}, {"Apple", "10"}},
			},
		},
	}
	var ops []string
	ctx := &blockeditor.DocContext{
		Blocks: []protocol.DocBlock{tbl},
		OnTableMutate: func(blockID, op string, a, b int32, text *string) {
			ops = append(ops, blockID+":"+op)
		},
	}
	tt := myui.NewTester(func() {
		blockeditor.RenderBlockTree(design.LightPalette, ctx)
	}, 900, 400)
	defer tt.Close()
	tt.Frame()

	// Sort asc then desc
	if err := tt.Click("table-sort-tbl1-0"); err != nil {
		t.Fatalf("click sort col 0: %v", err)
	}
	if err := tt.Click("table-sort-tbl1-0"); err != nil {
		t.Fatalf("click sort col 0 second time: %v", err)
	}
	if err := tt.Click("block-handle-tbl1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("table-add-row-tbl1"); err != nil {
		t.Fatalf("click add row: %v", err)
	}
	if err := tt.Click("block-handle-tbl1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("table-add-col-tbl1"); err != nil {
		t.Fatalf("click add col: %v", err)
	}
	if len(ops) != 2 || ops[0] != "tbl1:addRow" || ops[1] != "tbl1:addCol" {
		t.Fatalf("expected addRow & addCol mutations, got %v", ops)
	}
	assertCleanTester(t, tt)
}

func TestSlashMenuPinyinFilterAndWikilinkMenu(t *testing.T) {
	all := blockeditor.DefaultSlashCommands()
	if len(all) < 28 {
		t.Fatalf("expected >= 28 slash commands, got %d", len(all))
	}
	if got := blockeditor.FilterSlashCommands(all, "daima"); len(got) == 0 || got[0].Kind != protocol.BlockKindTypeCode {
		t.Fatalf("expected pinyin 'daima' to match code block, got %+v", got)
	}
	if got := blockeditor.FilterSlashCommands(all, "tubiao"); len(got) == 0 || got[0].Kind != protocol.BlockKindTypeChart {
		t.Fatalf("expected pinyin 'tubiao' to match chart block, got %+v", got)
	}

	var pickedText string
	tt := myui.NewTester(func() {
		blockeditor.WikilinkMenu(design.LightPalette, blockeditor.WikilinkMenuProps{
			Notes:  []blockeditor.LinkCandidate{{ID: "n-arch", Title: "架构设计", Subtitle: "doc"}},
			Issues: []protocol.Issue{{Id: "i-7", Number: 7, Title: "Fix parser", Status: protocol.IssueStatusTodo}},
			OnSelect: func(_ blockeditor.LinkCandidate, linkText string) {
				pickedText = linkText
			},
		})
	}, 700, 320)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("wikilink-item-note-n-arch"); err != nil {
		t.Fatalf("click wikilink note: %v", err)
	}
	if pickedText != "[[note:n-arch|架构设计]]" {
		t.Fatalf("unexpected wikilink text %q", pickedText)
	}
	assertCleanTester(t, tt)
}

func TestMultiSelectBatchBarLightboxAndInlineEditor(t *testing.T) {
	// 1. BatchBar actions
	var actions []string
	tt := myui.NewTester(func() {
		blockeditor.BatchBar(design.LightPalette, blockeditor.BatchBarProps{
			SelectedCount:  3,
			OnTurnInto:     func(k protocol.BlockKindType) { actions = append(actions, "turn:"+string(k)) },
			OnCopyMarkdown: func() { actions = append(actions, "copy") },
			OnIndent:       func() { actions = append(actions, "indent") },
			OnOutdent:      func() { actions = append(actions, "outdent") },
			OnDelete:       func() { actions = append(actions, "delete") },
			OnClear:        func() { actions = append(actions, "clear") },
		})
	}, 900, 100)
	tt.Frame()
	for _, id := range []string{"batch-turn-bulleted", "batch-copy-md", "batch-indent", "batch-outdent", "batch-delete", "batch-clear"} {
		if err := tt.Click(id); err != nil {
			t.Fatalf("click %s: %v", id, err)
		}
	}
	if strings.Join(actions, ",") != "turn:bulleted,copy,indent,outdent,delete,clear" {
		t.Fatalf("unexpected batch actions: %v", actions)
	}
	assertCleanTester(t, tt)
	tt.Close()

	// 2. VisualReviewLightbox
	pinAdded := false
	tt2 := myui.NewTester(func() {
		blockeditor.VisualReviewLightbox(design.LightPalette, blockeditor.LightboxProps{
			BlockID:  "m1",
			Src:      "demo.png",
			Caption:  "Review",
			OnAddPin: func(x, y float64, _ string) { pinAdded = x >= 0 && y >= 0 },
		})
	}, 700, 360)
	tt2.Frame()
	if err := tt2.Click("lightbox-add-pin"); err != nil {
		t.Fatalf("click lightbox-add-pin: %v", err)
	}
	if !pinAdded {
		t.Fatalf("expected OnAddPin callback to fire")
	}
	assertCleanTester(t, tt2)
	tt2.Close()

	// 3. Isomorphic InlineEditor (no permanent toolbar while caret is collapsed;
	// selection reveals floating bubble bar, bold wraps selected text, Enter commits) + TitleEchoBlockID suppression.
	draft := myui.NewSignal("Hello")
	var committed string
	blocks := []protocol.DocBlock{
		{ID: "h1-echo", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: "My Doc"}}},
		{ID: "p1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "Hello"}}},
	}
	if echo := blockeditor.TitleEchoBlockID("My Doc", blocks); echo != "h1-echo" {
		t.Fatalf("expected TitleEchoBlockID=h1-echo, got %q", echo)
	}
	ctx := &blockeditor.DocContext{
		DocTitle:       "My Doc",
		Blocks:         blocks,
		EditingBlockID: "p1",
		EditDraft:      draft,
		OnCommitEdit:   func(_, text string) { committed = text },
	}
	tt3 := myui.NewTester(func() {
		blockeditor.RenderBlockTree(design.LightPalette, ctx)
	}, 900, 260)
	tt3.Frame()
	if _, ok := tt3.Find("block-heading-h1-echo"); ok {
		t.Fatalf("expected leading H1 echoing DocTitle to be suppressed")
	}
	if _, ok := tt3.Find("block-format-bar-p1"); ok {
		t.Fatalf("expected floating format bar to stay hidden when no text is selected")
	}
	if rect, ok := tt3.Find("block-textarea-p1"); !ok || rect.W <= 0 || rect.H <= 0 {
		t.Fatalf("expected non-zero block-textarea-p1 rect, got ok=%v rect=%+v", ok, rect)
	}
	if err := tt3.Focus("block-textarea-p1"); err != nil {
		t.Fatalf("focus block-textarea-p1: %v", err)
	}
	before, _ := tt3.Find("block-textarea-p1")
	tt3.Key(myui.Cmd, myui.KeyA)
	tt3.Frame()
	if after, _ := tt3.Find("block-textarea-p1"); after != before {
		t.Fatalf("selection shifted editor: %v -> %v", before, after)
	}
	if _, ok := tt3.Find("block-format-bar-p1"); !ok {
		t.Fatalf("expected floating format bar to appear when text is selected")
	}
	if err := tt3.Click("fmt-bold-p1"); err != nil {
		t.Fatalf("click fmt-bold-p1: %v", err)
	}
	if err := tt3.Focus("block-textarea-p1"); err != nil {
		t.Fatalf("refocus block-textarea-p1: %v", err)
	}
	tt3.Key(0, myui.KeyEnter)
	tt3.Frame()
	if committed != "**Hello**" {
		t.Fatalf("expected committed '**Hello**', got %q", committed)
	}
	assertCleanTester(t, tt3)
	tt3.Close()
}

func TestRichTextMarkdownRoundTripPreservesRefs(t *testing.T) {
	src := "See **bold** and `path/file.go` plus [[note:n1|Spec Doc]] and [[issue:42|#42]]"
	tx := blockeditor.MarkdownToRichText(src, nil)
	got := blockeditor.RichTextToMarkdown(tx)
	if got != src {
		t.Fatalf("round-trip mismatch:\nwant: %q\ngot:  %q", src, got)
	}
}

func TestInlineEditorMatchesReadHeightWithoutExtraWhitespace(t *testing.T) {
	longItem := "当前 `crates/media/src/moss/` 内部存在两套未合拢的 MOSS 客户端（生产在用的 `live.rs + session.rs`，以及 0 生产调用的 `delegation_protocol.rs + bridge.rs`），应先合拢为单一 `moss::Session`（#388）。"
	blocks := []protocol.DocBlock{
		{ID: "li-1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: longItem}}},
		{ID: "li-2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "Next sibling item"}}},
	}
	editing := myui.NewSignal("")
	draft := myui.NewSignal(longItem)
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			ctx := &blockeditor.DocContext{
				NoteID:         "n-iso",
				Blocks:         blocks,
				EditingBlockID: editing.Get(),
				EditDraft:      draft,
				OnStartEdit: func(blockID, initial string) {
					draft.Set(initial)
					editing.Set(blockID)
				},
			}
			blockeditor.RenderBlockTree(design.LightPalette, ctx)
		})
	}, 900, 500)
	defer tt.Close()
	tt.Frame()

	readRect, ok := tt.Find("block-read-li-1")
	if !ok || readRect.H <= 0 {
		t.Fatalf("expected block-read-li-1 rect, got ok=%v rect=%+v", ok, readRect)
	}
	nextBefore, ok := tt.Find("block-read-li-2")
	if !ok {
		t.Fatalf("expected block-read-li-2 rect before edit")
	}

	if err := tt.Click("block-read-li-1"); err != nil {
		t.Fatalf("click block-read-li-1: %v", err)
	}
	tt.Frame()
	tt.Frame()

	editRect, ok := tt.Find("block-textarea-li-1")
	if !ok || editRect.H <= 0 {
		t.Fatalf("expected block-textarea-li-1 rect, got ok=%v rect=%+v", ok, editRect)
	}
	nextAfter, ok := tt.Find("block-read-li-2")
	if !ok {
		t.Fatalf("expected block-read-li-2 rect during edit")
	}

	// Edit height must stay tightly matched to read height (no ~45px overestimated blank tail).
	diffH := editRect.H - readRect.H
	if diffH < 0 {
		diffH = -diffH
	}
	if diffH > 12 {
		t.Fatalf("inline editor height drifted from read height: read=%.1f edit=%.1f (diff=%.1f)", readRect.H, editRect.H, diffH)
	}
	shiftY := nextAfter.Y - nextBefore.Y
	if shiftY < 0 {
		shiftY = -shiftY
	}
	if shiftY > 12 {
		t.Fatalf("sibling block shifted vertically on enter-edit: beforeY=%.1f afterY=%.1f (shift=%.1f)", nextBefore.Y, nextAfter.Y, shiftY)
	}
	assertCleanTester(t, tt)
}

func TestEmbeddedNestedBlocksAndFormattedInlineIsomorphism(t *testing.T) {
	nested := []protocol.DocBlock{
		{ID: "c-code", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "定位：`Composer.tsx`（`testID=\"stop\"` 与 `testID=\"send\"`）。"}}},
	}
	blocks := []protocol.DocBlock{
		{ID: "h2", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: "Chat 工作台"}}},
		{ID: "q1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: "Quoted insight"}}},
		{ID: "t1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: "Completed task"}}, Children: &nested},
	}
	editing := myui.NewSignal("")
	draft := myui.NewSignal("")
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			ctx := &blockeditor.DocContext{
				NoteID:         "n-emb",
				Blocks:         blocks,
				Embedded:       true,
				KeepTitleBlock: true,
				EditingBlockID: editing.Get(),
				EditDraft:      draft,
				OnStartEdit: func(blockID, initial string) {
					draft.Set(initial)
					editing.Set(blockID)
				},
				OnCancelEdit: func(_ string) {
					editing.Set("")
				},
			}
			blockeditor.RenderBlockTree(design.LightPalette, ctx)
		})
	}, 720, 500)
	defer tt.Close()
	tt.Frame()

	treeRect, ok := tt.Find("blockeditor-tree")
	if !ok {
		t.Fatalf("expected blockeditor-tree")
	}
	for _, id := range []string{"h2", "q1", "t1", "c-code"} {
		readRect, ok := tt.Find("block-read-" + id)
		if !ok {
			t.Fatalf("expected block-read-%s", id)
		}
		if id == "h2" && (readRect.X-treeRect.X > 0.5 || readRect.X-treeRect.X < -0.5) {
			t.Fatalf("expected embedded h2 flush with tree left edge: tree.X=%.1f h2.X=%.1f", treeRect.X, readRect.X)
		}
		if err := tt.Click("block-read-" + id); err != nil {
			t.Fatalf("click block-read-%s: %v", id, err)
		}
		tt.Frame()
		tt.Frame()
		editRect, ok := tt.Find("block-textarea-" + id)
		if !ok {
			t.Fatalf("expected block-textarea-%s after click", id)
		}
		if dx := editRect.X - readRect.X; dx < -0.5 || dx > 0.5 {
			t.Fatalf("block %s X shifted on edit: read.X=%.1f edit.X=%.1f", id, readRect.X, editRect.X)
		}
		if dw := editRect.W - readRect.W; dw < -1.5 || dw > 1.5 {
			t.Fatalf("block %s W shifted on edit: read.W=%.1f edit.W=%.1f", id, readRect.W, editRect.W)
		}
		tt.Key(0, myui.KeyEscape)
		tt.Frame()
	}
	assertCleanTester(t, tt)
}
