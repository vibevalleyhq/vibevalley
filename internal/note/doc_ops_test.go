package note

import (
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestDocOpsTreeIndentOutdentSplitMerge(t *testing.T) {
	blocks := []protocol.DocBlock{testProse("b1", "Alpha"), testProse("b2", "Beta")}
	indented, ok := IndentBlock(blocks, "b2")
	if !ok || len(indented) != 1 || indented[0].Children == nil || (*indented[0].Children)[0].ID != "b2" {
		t.Fatalf("IndentBlock failed: ok=%v blocks=%+v", ok, indented)
	}

	outdented, ok := OutdentBlock(indented, "b2")
	if !ok || len(outdented) != 2 || outdented[1].ID != "b2" {
		t.Fatalf("OutdentBlock failed: ok=%v blocks=%+v", ok, outdented)
	}

	split, ok := SplitBlockAtSelection(outdented, "b1", 2, 2, new("b3"))
	if !ok || len(split.Blocks) != 3 {
		t.Fatalf("SplitBlockAtSelection failed: ok=%v", ok)
	}
	if extractBlockText(&split.Blocks[0]) != "Al" || extractBlockText(&split.Blocks[1]) != "pha" {
		t.Fatalf("unexpected split texts: %q / %q", extractBlockText(&split.Blocks[0]), extractBlockText(&split.Blocks[1]))
	}
	if split.Focus.BlockID != "b3" {
		t.Fatalf("unexpected split focus: %+v", split.Focus)
	}

	merged, ok := MergeBlockBackward(split.Blocks, "b3")
	if !ok || len(merged.Blocks) != 2 || extractBlockText(&merged.Blocks[0]) != "Alpha" {
		t.Fatalf("MergeBlockBackward failed: ok=%v blocks=%+v", ok, merged)
	}
	if merged.Focus.BlockID != "b1" || merged.Focus.Caret == nil || merged.Focus.Caret.Offset != 2 {
		t.Fatalf("unexpected merge focus: %+v", merged.Focus)
	}

	// List split, nested empty outdent, and top-level empty leave list
	listTree := []protocol.DocBlock{
		testBlk("l1", protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "parent"}},
			testBlk("l2", protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: ""}}),
		),
	}
	outdentRes, ok := SplitListItem(listTree, "l2", "", "", nil)
	if !ok || len(outdentRes.Blocks) != 2 || outdentRes.Blocks[1].ID != "l2" {
		t.Fatalf("nested empty list enter should outdent: %+v", outdentRes)
	}
	leaveRes, ok := SplitListItem(outdentRes.Blocks, "l2", "", "", nil)
	if !ok || leaveRes.Blocks[1].Kind.Type != protocol.BlockKindTypeProse {
		t.Fatalf("top-level empty list enter should convert to prose: %+v", leaveRes)
	}
	splitListRes, ok := SplitListItem(listTree, "l1", "par", "ent", new("l3"))
	if !ok || len(splitListRes.Blocks) != 2 || extractBlockText(&splitListRes.Blocks[1]) != "ent" {
		t.Fatalf("non-empty list enter should split: %+v", splitListRes)
	}
}

func TestDocOpsColumnsAndDropTarget(t *testing.T) {
	blocks := []protocol.DocBlock{testProse("a", "Left"), testProse("b", "Right")}
	cols := MoveBlockToDropTarget(blocks, "a", BlockDropTarget{Kind: BlockDropTargetColumnLeft, TargetID: "b"})
	if len(cols) != 1 || cols[0].Kind.Type != protocol.BlockKindTypeColumns || cols[0].Children == nil || len(*cols[0].Children) != 2 {
		t.Fatalf("expected 2-column synthesis, got %+v", cols)
	}

	expanded := setColumnsCount(&cols[0], 3)
	if expanded.Children == nil || len(*expanded.Children) != 3 {
		t.Fatalf("SetColumnsCount(3) failed: %+v", expanded)
	}
	preset := setColumnsRatioPreset(&expanded, []float64{1, 2, 1})
	if (*preset.Children)[1].Kind.Column == nil || float64(*(*preset.Children)[1].Kind.Column.WidthRatio) != 2.0 {
		t.Fatalf("SetColumnsRatioPreset failed")
	}
	reset := resetColumnsRatio(&preset)
	if (*reset.Children)[1].Kind.Column.WidthRatio != nil {
		t.Fatalf("ResetColumnsRatio failed")
	}

	dissolved := removeColumnAt(cols, cols[0].ID, 0)
	if len(dissolved) != 2 || dissolved[0].ID != "a" || dissolved[1].ID != "b" {
		t.Fatalf("RemoveColumnAt dissolve failed: %+v", dissolved)
	}
}

func TestDocOpsInputRulesAndSlashUTF16(t *testing.T) {
	res, ok := MatchMarkdownInputRule("## 标题", "b1", false)
	if !ok || res.Block == nil || res.Block.Kind.Heading == nil || res.Block.Kind.Heading.Level != 2 || res.Block.Kind.Heading.Text != "标题" {
		t.Fatalf("H2 input rule mismatch: %+v ok=%v", res, ok)
	}
	resTodo, ok := MatchMarkdownInputRule("- [x] Ship", "b2", false)
	if !ok || resTodo.Block == nil || resTodo.Block.Kind.Todo == nil || !resTodo.Block.Kind.Todo.Checked || resTodo.Block.Kind.Todo.Text != "Ship" {
		t.Fatalf("checked todo rule mismatch: %+v", resTodo)
	}
	resMotion, ok := MatchMarkdownInputRule("```motion", "b3", true)
	if !ok || resMotion.SpecialDefaultType != "motionScene" {
		t.Fatalf("motion special rule mismatch: %+v", resMotion)
	}
	resMermaid, ok := MatchMarkdownInputRule("```mermaid ", "b4", false)
	if !ok || resMermaid.Block == nil || resMermaid.Block.Kind.Type != protocol.BlockKindTypeDiagram {
		t.Fatalf("mermaid rule mismatch: %+v", resMermaid)
	}

	trig, ok := DetectSlashTrigger("你好 /biaoti", nil)
	if !ok || trig.Query != "biaoti" || trig.TriggerIndex != 3 {
		t.Fatalf("DetectSlashTrigger mismatch: %+v ok=%v", trig, ok)
	}
	end := 10
	stripped := stripSlashTrigger("你好 /biaoti 世界", 3, &end)
	if stripped != "你好 世界" {
		t.Fatalf("StripSlashTrigger=%q want %q", stripped, "你好 世界")
	}

	// Surrogate pair emoji UTF-16 conversion
	emoji := "😀ab"
	if off := UTF16ToByte(emoji, 2); off != 4 {
		t.Fatalf("UTF16ToByte emoji=%d want 4", off)
	}
	if u16 := ByteToUTF16(emoji, 4); u16 != 2 {
		t.Fatalf("ByteToUTF16 emoji=%d want 2", u16)
	}
}

func TestDocOpsMutationsRoundtrip(t *testing.T) {
	prev := []protocol.DocBlock{testProse("a", "Hello world"), testProse("b", "Keep")}
	next := []protocol.DocBlock{testProse("b", "Keep"), testProse("a", "Hello Go 世界 world"), testProse("c", "New")}

	ops := ComputeDocMutationOps(prev, next)
	hasTextDiff := false
	for _, op := range ops {
		if op.Op == protocol.DocMutationOpTextDiff && op.TextDiff != nil && op.TextDiff.BlockId == "a" {
			hasTextDiff = true
		}
	}
	if !hasTextDiff {
		t.Fatalf("expected TextDiff op for block a, got %+v", ops)
	}

	applied := ApplyDocMutationOps(prev, ops)
	if len(applied) != len(next) {
		t.Fatalf("applied len=%d want %d", len(applied), len(next))
	}
	for i := range next {
		if !docBlocksEqualJSON(applied[i], next[i]) {
			t.Fatalf("applied[%d] != next[%d]: got %+v want %+v", i, i, applied[i], next[i])
		}
	}

	undoOps := ComputeDocMutationOps(next, prev)
	undone := ApplyDocMutationOps(next, undoOps)
	if len(undone) != len(prev) {
		t.Fatalf("undone len=%d want %d", len(undone), len(prev))
	}
	for i := range prev {
		if !docBlocksEqualJSON(undone[i], prev[i]) {
			t.Fatalf("undone[%d] != prev[%d]", i, i)
		}
	}

	indices := filterSlashCommandIndices([][]string{{"Heading", "标题"}, {"Code", "代码"}, {"Table"}}, "daima", func(field, q string) bool {
		return strings.Contains(strings.ToLower(field), q) || (field == "代码" && q == "daima")
	})
	if len(indices) != 1 || indices[0] != 1 {
		t.Fatalf("FilterSlashCommandIndices=%v want [1]", indices)
	}
}

func TestDocOpsEditHelpersAndTurnBlockInto(t *testing.T) {
	p := testProse("p1", "Title line\nBody line")
	tog, ok := TurnBlockInto(&p, "toggle", nil)
	if !ok || tog.Kind.Toggle == nil || tog.Kind.Toggle.Title != "Title line" || tog.Children == nil || len(*tog.Children) != 1 {
		t.Fatalf("TurnBlockInto toggle failed: %+v", tog)
	}
	if _, ok := TurnBlockInto(&p, "table", nil); ok {
		t.Fatalf("TurnBlockInto table should return false")
	}

	blocks := []protocol.DocBlock{
		testH1("h1", "Intro"),
		testProse("p1", "one two"),
		testBlk("pb", protocol.BlockKind{Type: protocol.BlockKindTypePageBreak, PageBreak: &protocol.BlockPageBreak{}}),
		testBlk("h2", protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: "Details"}}),
	}
	toc := ExtractTocEntries(blocks, 2)
	if len(toc) != 2 || toc[0].BlockID != "h1" || toc[1].BlockID != "h2" {
		t.Fatalf("ExtractTocEntries mismatch: %+v", toc)
	}
	stats := computeDocStats(blocks)
	if stats.BlockCount != 4 || stats.SlideCount != 2 || stats.WordCount != 4 {
		t.Fatalf("ComputeDocStats mismatch: %+v", stats)
	}
	slides := ComputeSlideIndices(blocks)
	if len(slides) != 1 || slides[0].BlockID != "pb" || slides[0].SlideIndex != 2 {
		t.Fatalf("ComputeSlideIndices mismatch: %+v", slides)
	}
	if prevID, ok := NeighborBlockID(blocks, "p1", true); !ok || prevID != "h1" {
		t.Fatalf("NeighborBlockID prev mismatch: %q %v", prevID, ok)
	}
	rep := replaceBlockWithMany(blocks, "p1", []protocol.DocBlock{testProse("ins1", "mid")}, "before", "after")
	if len(rep.Blocks) != 6 || rep.FocusBlockID == nil {
		t.Fatalf("ReplaceBlockWithMany mismatch: len=%d", len(rep.Blocks))
	}
}

func TestDocOpsTableSortingWidthsAndMutations(t *testing.T) {
	rows := [][]string{
		{"Task B", "$12k"},
		{"Task A", "$900"},
		{"Task C", ""},
	}
	if IsNumericTableColumn(rows, 0) {
		t.Fatalf("col 0 should not be numeric")
	}
	if !IsNumericTableColumn(rows, 1) {
		t.Fatalf("col 1 should be numeric")
	}
	col1 := 1
	asc := ResolveTableRowOrder(rows, 2, &col1, false)
	if asc[0] != 1 || asc[1] != 0 || asc[2] != 2 {
		t.Fatalf("asc order=%v want [1 0 2]", asc)
	}
	desc := ResolveTableRowOrder(rows, 2, &col1, true)
	if desc[0] != 0 || desc[1] != 1 || desc[2] != 2 {
		t.Fatalf("desc order=%v want [0 1 2]", desc)
	}

	widths := ComputeTableColumnWidths(3, nil, 600, 96, 180, []float64{4, 20, 10})
	sum := int32(0)
	for _, w := range widths {
		if w < 96 {
			t.Fatalf("width %d < min 96", w)
		}
		sum += w
	}
	if sum != 600 {
		t.Fatalf("width sum=%d want 600", sum)
	}

	nav, ok := nextTableCellTarget(2, 2, 1, 1, "next")
	if !ok || !nav.AddRow || nav.Row != 2 || nav.Col != 0 {
		t.Fatalf("NextTableCellTarget wrap mismatch: %+v", nav)
	}

	tblBlk := testBlk("t1", protocol.BlockKind{
		Type: protocol.BlockKindTypeTable,
		Table: &protocol.BlockTable{
			Headers: []string{"Name", "Val"},
			Rows:    [][]string{{"A", "1"}, {"B", "2"}},
		},
	})
	tblBlk = MutateTableBlock(&tblBlk, "addRow", 0, 0, nil)
	tblBlk = MutateTableBlock(&tblBlk, "addColumn", 0, 0, nil)
	tblBlk = MutateTableBlock(&tblBlk, "updateCell", 2, 2, new("99"))
	tblBlk = MutateTableBlock(&tblBlk, "cycleAlignment", 1, 0, nil)
	tblBlk = MutateTableBlock(&tblBlk, "moveRow", 2, 0, nil)
	if len(tblBlk.Kind.Table.Headers) != 3 || len(tblBlk.Kind.Table.Rows) != 3 {
		t.Fatalf("table mutations wrong shape: %+v", tblBlk.Kind.Table)
	}
	if tblBlk.Kind.Table.Rows[0][2] != "99" {
		t.Fatalf("expected moved row[0][2]==99, got %q", tblBlk.Kind.Table.Rows[0][2])
	}
	if (*tblBlk.Kind.Table.Alignments)[1] != protocol.ColumnAlignCenter {
		t.Fatalf("expected col 1 center aligned, got %v", (*tblBlk.Kind.Table.Alignments)[1])
	}
}

func TestByteToUTF16Bounds(t *testing.T) {
	const s = "中🙂"
	for pos, want := range map[int]int{-1: 0, 0: 0, 1: 0, 3: 1, 5: 1, len(s): 3, len(s) + 1: 3} {
		if got := ByteToUTF16(s, pos); got != want {
			t.Fatalf("offset %d: got %d, want %d", pos, got, want)
		}
	}
}
