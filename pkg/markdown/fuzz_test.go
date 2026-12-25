package markdown

import "testing"

func markdownFuzzSeeds() []string {
	return []string{
		"# Hello\n\nParagraph with **bold**, *italic*, ~~strike~~, `code`, and [link](https://example.com).",
		"```go\nfunc main() { println(\"hi\") }\n```",
		"| Col A | Col B |\n|:---|---:|\n| 1 | 2\\|3 |",
		"![alt](/api/v1/attachment/att_123)\n<img src=\"/api/v1/attachment/att_456\" alt=\"pic\"/>",
		"> [!WARNING]\n> Alert body with [[note:abc|Alias]] and #42\n> - [x] done\n> - [ ] todo",
		"$$\nx^2 + y^2 = z^2\n$$\n\nInline math $a_1 + b_2$ and $$c_3$$.",
		"~~~md\n![ignored](/api/v1/attachment/nope)\n~~~",
		"```callout\n{\"tone\":\"warning\",\"title\":\"Heads up\",\"text\":\"Check bounds\"}\n```",
		"```kpi\n[{\"label\":\"Latency\",\"value\":\"12ms\",\"delta\":\"-4%\"}]\n```",
		"<details open>\n<summary>Expand me</summary>\n\nNested **markdown** inside HTML details.\n</details>",
		"[ref]: https://example.com \"title\"\nUse [ref] and [^fn].\n\n[^fn]: Footnote text",
		// Malformed LLM outputs: unclosed code fences, deeply nested brackets/quotes, partial JSON, invalid UTF-8, huge numbers, control chars, empty
		"",
		"   \n\t\r\n ",
		"``````typescript\nfunction unclosed() {\n  const s = `nested ``` fence`;\n",
		"~~~~python\ndef unclosed_tilde():\n    return 999999999999999999999999999999999999999999999\n~~",
		"> > > > > > > > > > > > [[[[[[[[[[unclosed link](((((https://example.com/(a(b(c)",
		"***~~~`**unclosed inline spans $x + $$y ![img](/api/v1/attachment/id%20with%ZZ) [[note:unclosed",
		"{\"tool\":\"edit\",\"args\":{\"lines\":[1,2,99999999999999999999999999999999999,-1e309],\"nested\":{\"a\":{\"b\":\"unclosed\\\"",
		"\x00\x01\x02\x07\x08\x1b[31mANSI\x7f\r\n# Heading\x00WithNull",
		"\xff\xfe\xfdInvalidUTF8\x80\x81\xc3\x28\n```json\n{\"bad\":\"\xff\xfe",
		"123456789012345678901234567890. value\n- - - * * * _ _ _\n| a | b\n| ---",
	}
}

func FuzzParseAndSplitPrefixImages(f *testing.F) {
	for _, s := range markdownFuzzSeeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 16_384 {
			return
		}
		doc := Parse(input)
		if doc == nil {
			t.Fatalf("Parse returned nil")
		}
		_ = SplitPrefixImages(input, "/api/v1/attachment/")
	})
}

func FuzzParseMarkdown(f *testing.F) {
	for _, s := range markdownFuzzSeeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 8192 {
			return
		}

		doc := Parse(input)
		if doc == nil {
			t.Fatalf("Parse returned nil")
		}
		if docBytes := parseBytes([]byte(input)); docBytes == nil {
			t.Fatalf("ParseBytes returned nil")
		}

		splitBlocks := SplitStandaloneImages(doc.Blocks)
		fuzzWalkMarkdownBlocks(splitBlocks, 0)

		spans := ParseInlineSpans(input)
		_ = spansPlainText(spans)
		_ = spansToMarkdown(spans)

		stable, unstable, _ := splitStable(input)
		if stable+unstable != input {
			t.Fatalf("SplitStable corrupted input: len(%d)+len(%d) != len(%d)", len(stable), len(unstable), len(input))
		}

		scanner := newStreamScanner()
		c1 := len(input) / 3
		c2 := (2 * len(input)) / 3
		for _, cut := range []int{c1, c2, len(input)} {
			prefix := input[:cut]
			sp := scanner.Update(prefix)
			if sp.Stable+sp.Unstable != prefix {
				t.Fatalf("StreamScanner.Update corrupted prefix at %d", cut)
			}
		}
		fin := scanner.Finalize(input)
		if fin.Stable != input || fin.Unstable != "" {
			t.Fatalf("StreamScanner.Finalize mismatch")
		}

		_ = ExtractPreview(input, 96)
		_, _ = healPartialJSON(input)
		_ = SplitPrefixImages(input, "/api/v1/attachment/")
		_ = ContainsDeferredRefDef(input)
	})
}

func fuzzWalkMarkdownBlocks(blocks []Block, depth int) {
	if depth > 16 {
		return
	}
	for i := range blocks {
		b := &blocks[i]
		_ = b.Kind.String()
		if len(b.Inlines) > 0 {
			_ = InlinesPlainText(b.Inlines)
			_ = InlinesToMarkdown(b.Inlines)
			_ = tableCellToMarkdown(b.Inlines)
		}
		switch b.Kind {
		case BlockBlockquote:
			_, rest, _ := ExtractAlert(b.Children)
			fuzzWalkMarkdownBlocks(rest, depth+1)
		case BlockCodeBlock:
			_, _ = ParseCalloutFence(b.Code)
			_, _ = ParseKpiFence(b.Code)
		case BlockList:
			for j := range b.Items {
				fuzzWalkMarkdownBlocks(b.Items[j].Blocks, depth+1)
			}
		case BlockTable:
			for j := range b.Header {
				_ = tableCellToMarkdown(b.Header[j].Inlines)
			}
			for r := range b.Rows {
				for c := range b.Rows[r] {
					_ = tableCellToMarkdown(b.Rows[r][c].Inlines)
				}
			}
		case BlockDetails:
			fuzzWalkMarkdownBlocks(b.Children, depth+1)
		case BlockColumns:
			for j := range b.Columns {
				fuzzWalkMarkdownBlocks(b.Columns[j].Children, depth+1)
			}
		}
	}
}
