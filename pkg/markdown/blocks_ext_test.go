package markdown

import "testing"

func TestTableCodeSpanPipeEscaping(t *testing.T) {
	src := "| Expr | Meaning |\n| --- | --- |\n| `a | b` | union |\n| line1<br>line2 | multi |\n"
	blocks := ParseBlocks(src)
	if len(blocks) != 1 || blocks[0].Kind != BlockTable {
		t.Fatalf("expected 1 table block, got %+v", blocks)
	}
	tbl := blocks[0]
	if len(tbl.Rows) != 2 || len(tbl.Rows[0]) != 2 {
		t.Fatalf("expected 2x2 table rows, got %+v", tbl.Rows)
	}
	cell0 := tbl.Rows[0][0].Inlines
	if len(cell0) != 1 || cell0[0].Kind != InlineCode || cell0[0].Text != "a | b" {
		t.Fatalf("expected InlineCode 'a | b', got %+v", cell0)
	}
	if got := TableCellToMarkdown(cell0); got != "`a \\| b`" {
		t.Fatalf("TableCellToMarkdown = %q, want %q", got, "`a \\| b`")
	}
	cell1 := tbl.Rows[1][0].Inlines
	if got := InlinesPlainText(cell1); got != "line1\nline2" {
		t.Fatalf("cell with <br> PlainText = %q, want %q", got, "line1\nline2")
	}
	if got := TableCellToMarkdown(cell1); got != "line1<br>line2" {
		t.Fatalf("TableCellToMarkdown(<br>) = %q, want %q", got, "line1<br>line2")
	}
}

func TestInlineAndDisplayMath(t *testing.T) {
	src := "Formula $x_1 + x_2$ costs $5 and $10.\n$$\n\\alpha\n\n\\beta\n$$\nAfter."
	blocks := ParseBlocks(src)
	if len(blocks) != 3 {
		t.Fatalf("expected 3 blocks (para, math, para), got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Kind != BlockParagraph {
		t.Fatalf("block 0 kind = %v, want paragraph", blocks[0].Kind)
	}
	foundMath := false
	for _, in := range blocks[0].Inlines {
		if in.Kind == InlineEmphasis {
			t.Fatalf("underscore inside inline math turned into emphasis: %+v", blocks[0].Inlines)
		}
		if in.Kind == InlineMath && in.Text == "x_1 + x_2" {
			foundMath = true
		}
	}
	if !foundMath {
		t.Fatalf("missing InlineMath 'x_1 + x_2' in %+v", blocks[0].Inlines)
	}
	if got := InlinesToMarkdown(blocks[0].Inlines); got != "Formula $x_1 + x_2$ costs $5 and $10." {
		t.Fatalf("InlinesToMarkdown = %q", got)
	}
	if blocks[1].Kind != BlockMathBlock || blocks[1].Math != "\\alpha\n\n\\beta" {
		t.Fatalf("unexpected math block: %+v", blocks[1])
	}
	if blocks[2].Kind != BlockParagraph || InlinesPlainText(blocks[2].Inlines) != "After." {
		t.Fatalf("unexpected trailing block: %+v", blocks[2])
	}
}

func TestDetailsAndColumnsContainers(t *testing.T) {
	src := `<details open>
<summary>Toggle Title</summary>

First para

Second para
</details>

::: columns
::: column width=0.4
Left col

` + "```text\n:::\n```" + `
:::
::: column width=0.6
Right col
:::
:::
`
	blocks := ParseBlocks(src)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d: %+v", len(blocks), blocks)
	}
	det := blocks[0]
	if det.Kind != BlockDetails || !det.Open || det.Summary != "Toggle Title" || len(det.Children) != 2 {
		t.Fatalf("unexpected details block: %+v", det)
	}
	cols := blocks[1]
	if cols.Kind != BlockColumns || len(cols.Columns) != 2 {
		t.Fatalf("unexpected columns block: %+v", cols)
	}
	if cols.Columns[0].Width != 0.4 || len(cols.Columns[0].Children) != 2 {
		t.Fatalf("unexpected left column: %+v", cols.Columns[0])
	}
	if cols.Columns[1].Width != 0.6 || len(cols.Columns[1].Children) != 1 {
		t.Fatalf("unexpected right column: %+v", cols.Columns[1])
	}
}

func TestAutoLinkAndSplitStandaloneImages(t *testing.T) {
	src := "See https://vibevalley.dev now\n![pic](asset/a.png)\n![[note:n_embed]]\nAfter"
	blocks := SplitStandaloneImages(ParseBlocks(src))
	if len(blocks) != 3 {
		t.Fatalf("expected 3 blocks after SplitStandaloneImages, got %d: %+v", len(blocks), blocks)
	}
	if got := InlinesToMarkdown(blocks[0].Inlines); got != "See https://vibevalley.dev now" {
		t.Fatalf("autolink roundtrip = %q", got)
	}
	if len(blocks[1].Inlines) != 1 || blocks[1].Inlines[0].Kind != InlineImage || blocks[1].Inlines[0].URL != "asset/a.png" {
		t.Fatalf("expected standalone image block, got %+v", blocks[1])
	}
	if got := InlinesPlainText(blocks[2].Inlines); got != "![[note:n_embed]] After" {
		t.Fatalf("wikilink embed should remain prose, got %q", got)
	}
}

func TestExtractAlertParseKpiAndPreview(t *testing.T) {
	blocks := ParseBlocks("> [!IMPORTANT]\n> **Must** check this.")
	if len(blocks) != 1 || blocks[0].Kind != BlockBlockquote {
		t.Fatalf("expected blockquote, got %+v", blocks)
	}
	kind, body, ok := ExtractAlert(blocks[0].Children)
	if !ok || kind != AlertImportant || len(body) != 1 || InlinesPlainText(body[0].Inlines) != "Must check this." {
		t.Fatalf("unexpected alert: ok=%v kind=%v body=%+v", ok, kind, body)
	}

	items, ok := ParseKpiFence("Latency: 12ms\nUptime：99.9%")
	if !ok || len(items) != 2 || items[0].Label != "Latency" || items[1].Value != "99.9%" {
		t.Fatalf("unexpected kpi items: ok=%v items=%+v", ok, items)
	}

	prev := ExtractPreview("# Hello World\n\nFirst **bold** paragraph.\n\nSecond paragraph.", 30)
	if prev.Heading != "Hello World" || prev.BlockCount != 3 || prev.Excerpt == "" {
		t.Fatalf("unexpected preview: %+v", prev)
	}
}
