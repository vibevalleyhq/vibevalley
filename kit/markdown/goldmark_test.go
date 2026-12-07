package markdown

import (
	"sync"
	"testing"
)

func TestGoldmarkGFMASTBridge(t *testing.T) {
	src := `# Main Title

Intro with **strong**, *emphasis*, ~~deleted~~, ` + "`inline()`" + `, [link](https://vibevalley.dev "VV"), https://autolink.dev, and ![diagram](https://vibevalley.dev/img.png "Pic").

> Quoted line
>
> Second quoted para

- [x] Done task
- [ ] Open task

1. First ordered
2. Second ordered

| Name | Score | Notes |
| :--- | :---: | ---: |
| Alpha | **99** | ` + "`fast`" + ` |
| Beta | 88 | ~~old~~ |

` + "```go title=\"demo.go\" linenos" + `
package main

func main() {}
` + "```" + `

---

$$
\int_0^1 x^2 \, dx = \frac{1}{3}
$$
`
	doc := Parse(src)
	if doc == nil {
		t.Fatalf("Parse returned nil")
	}

	// Verify block sequence.
	wantKinds := []BlockKind{
		BlockHeading,
		BlockParagraph,
		BlockBlockquote,
		BlockList, // task list
		BlockList, // ordered list
		BlockTable,
		BlockCodeBlock,
		BlockThematicBreak,
		BlockMath,
	}
	if len(doc.Blocks) != len(wantKinds) {
		var gotKinds []BlockKind
		for _, b := range doc.Blocks {
			gotKinds = append(gotKinds, b.Kind)
		}
		t.Fatalf("block count mismatch: got %v, want %v", gotKinds, wantKinds)
	}
	for i, wk := range wantKinds {
		if doc.Blocks[i].Kind != wk {
			t.Fatalf("block[%d] kind = %v, want %v", i, doc.Blocks[i].Kind, wk)
		}
	}

	// Heading.
	h := doc.Blocks[0]
	if h.Level != 1 || InlinesPlainText(h.Inlines) != "Main Title" {
		t.Fatalf("unexpected heading: %+v", h)
	}

	// Paragraph inline nodes (strong, em, del, code, link, autolink, image).
	para := doc.Blocks[1]
	seen := make(map[InlineKind]bool)
	for _, in := range para.Inlines {
		seen[in.Kind] = true
		if in.Kind == InlineImage {
			if in.URL != "https://vibevalley.dev/img.png" || in.Alt != "diagram" || in.Title != "Pic" {
				t.Fatalf("unexpected image inline: %+v", in)
			}
		}
	}
	for _, k := range []InlineKind{InlineStrong, InlineEmphasis, InlineStrikethrough, InlineCode, InlineLink, InlineImage} {
		if !seen[k] {
			t.Fatalf("paragraph missing inline kind %v; inlines=%+v", k, para.Inlines)
		}
	}

	// Blockquote.
	bq := doc.Blocks[2]
	if len(bq.Children) != 2 {
		t.Fatalf("expected 2 blockquote children, got %d", len(bq.Children))
	}

	// Task list.
	taskList := doc.Blocks[3]
	if taskList.Ordered || len(taskList.Items) != 2 {
		t.Fatalf("unexpected task list: %+v", taskList)
	}
	if !taskList.Items[0].Task || !taskList.Items[0].Checked || InlinesPlainText(taskList.Items[0].Blocks[0].Inlines) != "Done task" {
		t.Fatalf("unexpected checked task item: %+v", taskList.Items[0])
	}
	if !taskList.Items[1].Task || taskList.Items[1].Checked || InlinesPlainText(taskList.Items[1].Blocks[0].Inlines) != "Open task" {
		t.Fatalf("unexpected unchecked task item: %+v", taskList.Items[1])
	}

	// Ordered list.
	ordList := doc.Blocks[4]
	if !ordList.Ordered || ordList.Start != 1 || len(ordList.Items) != 2 {
		t.Fatalf("unexpected ordered list: %+v", ordList)
	}

	// GFM Table with alignments.
	tbl := doc.Blocks[5]
	if len(tbl.Alignments) != 3 || tbl.Alignments[0] != AlignLeft || tbl.Alignments[1] != AlignCenter || tbl.Alignments[2] != AlignRight {
		t.Fatalf("unexpected table alignments: %+v", tbl.Alignments)
	}
	if len(tbl.Header) != 3 || InlinesPlainText(tbl.Header[0].Inlines) != "Name" {
		t.Fatalf("unexpected table header: %+v", tbl.Header)
	}
	if len(tbl.Rows) != 2 || InlinesPlainText(tbl.Rows[0][1].Inlines) != "99" || tbl.Rows[0][2].Align != AlignRight {
		t.Fatalf("unexpected table rows: %+v", tbl.Rows)
	}

	// Fenced code block with lang + meta.
	cb := doc.Blocks[6]
	if !cb.Fenced || cb.Language != "go" || cb.Meta != `title="demo.go" linenos` || cb.Code != "package main\n\nfunc main() {}\n" {
		t.Fatalf("unexpected code block: %+v", cb)
	}

	// Display math block.
	mb := doc.Blocks[8]
	if mb.Math != `\int_0^1 x^2 \, dx = \frac{1}{3}` {
		t.Fatalf("unexpected math block: %q", mb.Math)
	}
}

func TestGoldmarkConcurrentParse(t *testing.T) {
	p := NewParser()
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				doc := p.Parse("## Heading\n\n- [x] item\n\n| A | B |\n|---|---|\n| 1 | 2 |\n")
				if len(doc.Blocks) != 3 {
					t.Errorf("unexpected block count: %d", len(doc.Blocks))
				}
			}
		}()
	}
	wg.Wait()
}
