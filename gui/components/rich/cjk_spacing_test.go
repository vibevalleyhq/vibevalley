package rich

import (
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestSplitCJKAutospace(t *testing.T) {
	cases := []struct {
		name string
		text string
		prev rune
		want []cjkRun
	}{
		{
			name: "pure ascii fast path",
			text: "Hello world 123!",
			want: []cjkRun{{Text: "Hello world 123!", PadStart: false}},
		},
		{
			name: "pure cjk fast path",
			text: "中文字体排版测试。",
			want: []cjkRun{{Text: "中文字体排版测试。", PadStart: false}},
		},
		{
			name: "cjk latin cjk",
			text: "修复了bug真快",
			want: []cjkRun{
				{Text: "修复了", PadStart: false},
				{Text: "bug", PadStart: true},
				{Text: "真快", PadStart: true},
			},
		},
		{
			name: "numbers and percent",
			text: "提升20%性能",
			want: []cjkRun{
				{Text: "提升", PadStart: false},
				{Text: "20%", PadStart: true},
				{Text: "性能", PadStart: true},
			},
		},
		{
			name: "existing spaces do not double pad",
			text: "修复了 bug 真快",
			want: []cjkRun{{Text: "修复了 bug 真快", PadStart: false}},
		},
		{
			name: "fullwidth punctuation does not add extra gap",
			text: "你好，Go语言！",
			want: []cjkRun{
				{Text: "你好，Go", PadStart: false},
				{Text: "语言！", PadStart: true},
			},
		},
		{
			name: "cross-node previous cjk rune pads start",
			text: "bug",
			prev: '了',
			want: []cjkRun{{Text: "bug", PadStart: true}},
		},
		{
			name: "newline resets previous rune",
			text: "修复了\nGo",
			want: []cjkRun{{Text: "修复了\nGo", PadStart: false}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := splitCJKAutospace(tc.text, tc.prev)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("splitCJKAutospace(%q, %q) = %+v, want %+v", tc.text, tc.prev, got, tc.want)
			}
		})
	}
}

func TestVvMarkdownCJKAutospacePreservesPlainTextAndRhythm(t *testing.T) {
	for _, sz := range []VvMarkdownSize{MarkdownSizeSm, MarkdownSizeBase, MarkdownSizeDoc} {
		ratio := sz.LineHeightPt() / sz.BodyPt()
		if ratio < 1.60 || ratio > 1.85 {
			t.Fatalf("size=%v body line-height ratio=%.2f outside CJK+Latin comfort band [1.60, 1.85]", sz, ratio)
		}
		if sz.BodyLetterSpacingPt() <= 0 {
			t.Fatalf("size=%v expected positive body letter spacing, got %v", sz, sz.BodyLetterSpacingPt())
		}
	}

	src := "修复了**sidebar.go**里的20%性能问题，详见`renderRichInlines`函数。"
	tester := myui.NewTester(func() {
		VvMarkdown(design.LightPalette, VvMarkdownProps{
			Source:     src,
			Size:       MarkdownSizeBase,
			Selectable: true,
		})
	}, 680, 320)
	defer tester.Close()
	tester.Frame()

	joined := strings.Join(tester.Texts(), "")
	if strings.ContainsAny(joined, "\u2006\u2009\u200a") {
		t.Fatalf("autospace must stay purely visual without injecting Unicode spaces: %q", joined)
	}
	if !tester.HasText("sidebar.go") || !tester.HasText("renderRichInlines") || !tester.HasText("20%") {
		t.Fatalf("expected CJK+Latin+code markdown rendered intact, got texts=%v", tester.Texts())
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
