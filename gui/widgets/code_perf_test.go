package widgets

import (
	"fmt"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vibevalley.dev/vibevalley/gui/design"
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

func accessContains(tester *myui.Tester, substr string) bool {
	for _, info := range tester.AccessAll() {
		if strings.Contains(info.Value, substr) || strings.Contains(info.Name, substr) {
			return true
		}
	}
	return false
}

func TestCodeBlockAndDiffView2000LinesBoundedWindow(t *testing.T) {
	oldCode, _, diffLines := buildLargeCodeAndDiff(2000)

	opts := CodeBlockOptions{
		Language:        "go",
		Code:            oldCode,
		ShowLineNumbers: true,
	}
	tester := myui.NewTester(func() {
		CodeBlock(design.LightPalette, opts)
	}, 720, 640)
	defer tester.Close()
	tester.Frame()

	edState := persistentCodeBlockState(opts, false).edState
	first, last := edState.VisibleLines()
	if mounted := last - first + 1; mounted <= 0 || mounted >= 60 {
		t.Fatalf("expected CodeBlock editor visible lines in (0, 60), got [%d..%d] (%d)", first, last, mounted)
	}
	if !accessContains(tester, "line0001") {
		t.Fatalf("expected first line exposed via AccessAll")
	}
	if texts := tester.Texts(); len(texts) > 60 {
		t.Fatalf("expected bounded text nodes for 2,000-line editor CodeBlock, got %d", len(texts))
	}

	// Verify DiffView (unified & split) renders synchronously with bounded text nodes for a 2,000-line diff.
	unifiedTester := myui.NewTester(func() {
		DiffView(design.LightPalette, DiffViewOptions{
			Title: "large.go",
			Mode:  DiffUnified,
			Lines: diffLines,
		})
	}, 720, 640)
	defer unifiedTester.Close()
	unifiedTester.Frame()
	if len(unifiedTester.Texts()) > 60 {
		t.Fatalf("expected bounded text nodes in unified editor.DiffView, got %d", len(unifiedTester.Texts()))
	}
	if !accessContains(unifiedTester, "line0001") {
		t.Fatalf("expected unified DiffView content exposed via AccessAll on frame 1")
	}

	splitTester := myui.NewTester(func() {
		DiffView(design.LightPalette, DiffViewOptions{
			Title: "large.go",
			Mode:  DiffSplit,
			Lines: diffLines,
		})
	}, 960, 640)
	defer splitTester.Close()
	splitTester.Frame()
	if len(splitTester.Texts()) > 60 {
		t.Fatalf("expected bounded text nodes in split editor.DiffView, got %d", len(splitTester.Texts()))
	}
	if !accessContains(splitTester, "line0001") {
		t.Fatalf("expected split DiffView content exposed via AccessAll on frame 1")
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
		CodeBlock(design.LightPalette, opts)
	}, 720, 640)
	defer tester.Close()
	tester.Frame()

	edState := persistentCodeBlockState(opts, false).edState
	first0, last0 := edState.VisibleLines()
	if first0 != 0 || last0 >= 140 {
		t.Fatalf("expected initial visible lines near top [0..<140], got [%d..%d]", first0, last0)
	}

	edState.SetScrollY(1800)
	tester.Frame()

	first1, last1 := edState.VisibleLines()
	if first1 < 80 || last1 < 100 {
		t.Fatalf("expected scrolled editor visible lines around 90..130, got [%d..%d]", first1, last1)
	}
}

func BenchmarkDiffView2000Lines(b *testing.B) {
	_, _, diffLines := buildLargeCodeAndDiff(2000)
	b.ResetTimer()
	for range b.N {
		t := myui.NewTester(func() {
			DiffView(design.LightPalette, DiffViewOptions{
				Title: "bench.go",
				Mode:  DiffUnified,
				Lines: diffLines,
			})
		}, 720, 640)
		defer t.Close()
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

func TestDiffViewSplitWrapKeepsFollowingLinesAligned(t *testing.T) {
	tail := strings.Repeat("next()\n", 40)
	opts := DiffViewOptions{
		Title: "http.go", StateKey: t.Name(), Mode: DiffSplit, Wrap: true, Flush: true,
		Lines: ComputeLineDiff("func Serve() string { return \"ok\" }\n"+tail, "func Serve() string { return \"v2-streaming\" }\n"+tail),
	}
	tt := myui.NewTester(func() {
		DiffView(design.LightPalette, opts)
	}, 440, 240)
	defer tt.Close()
	tt.Frame()
	ds := persistentDiffViewState(opts, opts.Lines)
	check := func() {
		t.Helper()
		a, b := ds.LineTop(editor.DiffOld, 1), ds.LineTop(editor.DiffNew, 1)
		row := ds.LineTop(editor.DiffNew, 2) - b
		if a != b || row <= 0 || b-ds.LineTop(editor.DiffNew, 0) < 2*row {
			t.Fatalf("split wrap misaligned: old=%v new=%v line height=%v", a, b, row)
		}
	}
	check()
	ds.SetScrollY(90)
	tt.Frame()
	if ds.ScrollY() <= 0 {
		t.Fatal("wrapped diff should scroll")
	}
	check()
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
