package widgets

import (
	"fmt"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func buildLargeCodeAndDiff(n int) (string, string, []DiffLine) {
	var oldB, newB strings.Builder
	for i := range n {
		fmt.Fprintf(&oldB, "func line%04d() int { return %d }\n", i+1, i)
		if i%50 == 0 {
			fmt.Fprintf(&newB, "func line%04d() int { return %d + 1 }\n", i+1, i)
		} else {
			fmt.Fprintf(&newB, "func line%04d() int { return %d }\n", i+1, i)
		}
	}
	oldStr := oldB.String()
	newStr := newB.String()
	return oldStr, newStr, ComputeLineDiff(oldStr, newStr)
}

func TestCodeBlockAndDiffView2000LinesBoundedWindow(t *testing.T) {
	oldCode, _, diffLines := buildLargeCodeAndDiff(2000)

	// Verify CodeBlock mounts <60 rows for a 2,000-line file.
	codeWin := ComputeViewportWindow(2000, 0, defaultCodeViewportH, codeBlockEstRowH, codeViewportOverscan, false)
	if mounted := codeWin.End - codeWin.Start; mounted >= 60 {
		t.Fatalf("expected CodeBlock viewport window < 60 rows, got %d", mounted)
	}
	if codeWin.BottomSpacerPx <= 0 {
		t.Fatalf("expected non-zero bottom spacer for 2,000-line CodeBlock")
	}

	tester := myui.NewTester(func() {
		CodeBlock(components.LightPalette, CodeBlockOptions{
			Language:        "go",
			Code:            oldCode,
			ShowLineNumbers: true,
		})
	}, 720, 640)
	texts := tester.Texts()
	if !tester.HasText("func line0001() int { return 0 }") && !tester.HasText("line0001") {
		t.Fatalf("expected first line visible in top viewport window")
	}
	if tester.HasText("line1999") {
		t.Fatalf("expected line 1999 to be unmounted outside top viewport window")
	}
	if len(texts) > 600 {
		t.Fatalf("expected bounded mounted text nodes for 2,000-line CodeBlock, got %d", len(texts))
	}

	// Verify DiffView (unified & split) mounts <60 rows for a 2,000-line diff.
	diffWin := ComputeViewportWindow(len(diffLines), 0, defaultCodeViewportH, diffViewEstRowH, codeViewportOverscan, false)
	if mounted := diffWin.End - diffWin.Start; mounted >= 60 {
		t.Fatalf("expected DiffView viewport window < 60 rows, got %d", mounted)
	}
	unifiedTester := myui.NewTester(func() {
		DiffView(components.LightPalette, DiffViewOptions{
			Title: "large.go",
			Mode:  DiffUnified,
			Lines: diffLines,
		})
	}, 720, 640)
	if unifiedTester.HasText("func line1999() int { return 1998 }") {
		t.Fatalf("expected line 1999 unmounted in unified DiffView")
	}

	splitTester := myui.NewTester(func() {
		DiffView(components.LightPalette, DiffViewOptions{
			Title: "large.go",
			Mode:  DiffSplit,
			Lines: diffLines,
		})
	}, 960, 640)
	if splitTester.HasText("func line1999() int { return 1998 }") {
		t.Fatalf("expected line 1999 unmounted in split DiffView")
	}
}

func TestShikiHighlightAndComputeLineDiffLRUCaches(t *testing.T) {
	shikiLineCache.Clear()
	diffLineCache.Clear()

	code := "package main\nfunc main() { println(42) }\n"
	lines1 := ShikiHighlight("go", code, false)
	lines2 := ShikiHighlight("go", code, false)
	if len(lines1) == 0 || len(lines1) != len(lines2) {
		t.Fatalf("unexpected ShikiHighlight result len1=%d len2=%d", len(lines1), len(lines2))
	}
	st := shikiLineCache.Stats()
	if st.Hits < 1 {
		t.Fatalf("expected ShikiHighlight cache hit on second call, got stats=%+v", st)
	}

	d1 := ComputeLineDiff("a\nb\nc", "a\nx\nc")
	d2 := ComputeLineDiff("a\nb\nc", "a\nx\nc")
	if len(d1) == 0 || len(d1) != len(d2) {
		t.Fatalf("unexpected ComputeLineDiff result len1=%d len2=%d", len(d1), len(d2))
	}
	dst := diffLineCache.Stats()
	if dst.Hits < 1 {
		t.Fatalf("expected ComputeLineDiff cache hit on second call, got stats=%+v", dst)
	}

	// Verify codeBlockStateCache is bounded LRU (never clears entire table).
	for i := range codeBlockStateCacheCap + 32 {
		persistentCodeBlockState(CodeBlockOptions{
			Language: "go",
			Code:     fmt.Sprintf("var x = %d", i),
		}, false)
	}
	codeBlockStateMu.Lock()
	cLen := codeBlockStateCache.Len()
	cStats := codeBlockStateCache.Stats()
	codeBlockStateMu.Unlock()
	if cLen != codeBlockStateCacheCap {
		t.Fatalf("expected bounded LRU length %d, got %d", codeBlockStateCacheCap, cLen)
	}
	if cStats.Evictions < 32 {
		t.Fatalf("expected LRU evictions >= 32, got %d", cStats.Evictions)
	}
}

func TestCodeBlockInternalScrollUpdatesWindow(t *testing.T) {
	code, _, _ := buildLargeCodeAndDiff(150)
	opts := CodeBlockOptions{
		Language:        "go",
		Code:            code,
		ShowLineNumbers: true,
		FoldLines:       0,
	}
	tester := myui.NewTester(func() {
		CodeBlock(components.LightPalette, opts)
	}, 720, 640)
	tester.Frame()

	if !tester.HasText("line0001") {
		t.Fatalf("expected line0001 mounted on initial frame")
	}
	if tester.HasText("line0140") {
		t.Fatalf("expected line0140 unmounted on initial bounded frame")
	}

	_, _, sc := persistentCodeBlockState(opts, false)
	sc.ScrollTo(0, 1800)
	tester.Frame()

	if !tester.HasText("line0100") && !tester.HasText("line0110") {
		t.Fatalf("expected scrolled internal window to mount lines around line0100..line0110")
	}
}

func BenchmarkDiffView2000Lines(b *testing.B) {
	_, _, diffLines := buildLargeCodeAndDiff(2000)
	b.ResetTimer()
	for range b.N {
		t := myui.NewTester(func() {
			DiffView(components.LightPalette, DiffViewOptions{
				Title: "bench.go",
				Mode:  DiffUnified,
				Lines: diffLines,
			})
		}, 720, 640)
		_ = t
	}
}

func BenchmarkCodeBlockHashNoByteCopy(b *testing.B) {
	code := strings.Repeat("func hello() { println(\"world\") }\n", 2000)
	opts := CodeBlockOptions{Language: "go", Code: code, StartLine: 1, FoldLines: 16}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = hashCodeBlockOptions(opts)
	}
}
