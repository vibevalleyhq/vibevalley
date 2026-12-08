package markdown

import "testing"

func FuzzParseAndSplitPrefixImages(f *testing.F) {
	seeds := []string{
		"# Hello\n\nParagraph with **bold**, *italic*, `code`, and [link](https://example.com).",
		"```go\nfunc main() { println(\"hi\") }\n```",
		"| Col A | Col B |\n|---|---|\n| 1 | 2 |",
		"![alt](/api/v1/attachment/att_123)\n<img src=\"/api/v1/attachment/att_456\" alt=\"pic\"/>",
		"> blockquote\n> - item 1\n> - [x] done",
		"$$\nx^2 + y^2 = z^2\n$$",
		"~~~md\n![ignored](/api/v1/attachment/nope)\n~~~",
		"",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		doc := Parse(input)
		if doc == nil {
			t.Fatalf("Parse returned nil")
		}
		_ = SplitPrefixImages(input, "/api/v1/attachment/")
	})
}
