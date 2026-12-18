package rich

import (
	"fmt"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

func buildBenchmarkConversation() ([]string, []string) {
	completed := make([]string, 29)
	for i := range completed {
		completed[i] = fmt.Sprintf(
			"## Turn %d Summary\n\nImplemented step %d with `StreamDocEngine` incremental freezing.\n\n```go\nfunc step%d(x int) int {\n\treturn x + %d\n}\n```\n\n- Verified invariant %d\n- Added benchmark coverage\n",
			i+1, i+1, i+1, i+1, i+1,
		)
	}
	var sb strings.Builder
	sb.WriteString("## Active Streaming Turn\n\n")
	deltas := make([]string, 0, 500)
	for tok := range 500 {
		if tok > 0 && tok%25 == 0 {
			sb.WriteString("\n\nParagraph ")
			sb.WriteString(fmt.Sprintf("%d: ", tok/25))
		}
		sb.WriteString("token")
		sb.WriteString(fmt.Sprintf("_%d ", tok))
		deltas = append(deltas, sb.String())
	}
	return completed, deltas
}

func TestStreamDocEngineCacheLRUAndReuse(t *testing.T) {
	cache := NewStreamDocEngineCache(3)
	e1 := cache.Get("k1", true, true)
	e2 := cache.Get("k2", true, true)
	_ = cache.Get("k3", true, true)
	if cache.Len() != 3 {
		t.Fatalf("expected cache len 3, got %d", cache.Len())
	}
	// Touch k1 so k2 becomes LRU.
	if got := cache.Get("k1", true, true); got != e1 {
		t.Fatalf("expected same engine instance for k1")
	}
	// Adding k4 should evict k2.
	_ = cache.Get("k4", true, true)
	if cache.Len() != 3 {
		t.Fatalf("expected bounded len 3, got %d", cache.Len())
	}
	if got := cache.Get("k2", true, true); got == e2 {
		t.Fatalf("expected k2 to have been evicted and recreated")
	}

	// Verify incremental parse parses far fewer bytes than full re-parse on 30 turns x 500 deltas.
	completed, deltas := buildBenchmarkConversation()
	bigCache := NewStreamDocEngineCache(64)
	var incBytes, fullBytes int
	for tick, cur := range deltas {
		for i, doc := range completed {
			key := fmt.Sprintf("turn:%d", i)
			u := bigCache.Get(key, true, true).Update(doc, false, false)
			incBytes += u.BytesParsed
			if tick == 0 || tick == len(deltas)-1 {
				fu := NewStreamDocEngine(true, true).Update(doc, false, false)
				fullBytes += fu.BytesParsed
			}
		}
		u := bigCache.Get("turn:active", true, true).Update(cur, true, true)
		incBytes += u.BytesParsed
	}
	// Full bytes across all 500 ticks would be (fullBytes/2) * 500 + active full ticks.
	estFullCompleted := (fullBytes / 2) * len(deltas)
	if incBytes >= estFullCompleted/5 {
		t.Fatalf("expected incremental bytes (%d) << full re-parse bytes (%d)", incBytes, estFullCompleted)
	}
}

func BenchmarkStreamDocIncremental30Turns500Tokens(b *testing.B) {
	completed, deltas := buildBenchmarkConversation()
	b.ResetTimer()
	for range b.N {
		cache := NewStreamDocEngineCache(64)
		for _, cur := range deltas {
			for i, doc := range completed {
				cache.Get(fmt.Sprintf("turn:%d", i), true, true).Update(doc, false, false)
			}
			cache.Get("turn:active", true, true).Update(cur, true, true)
		}
	}
}

func BenchmarkStreamDocFullReparse30Turns500Tokens(b *testing.B) {
	completed, deltas := buildBenchmarkConversation()
	b.ResetTimer()
	for range b.N {
		for _, cur := range deltas {
			for _, doc := range completed {
				NewStreamDocEngine(true, true).Update(doc, false, false)
			}
			NewStreamDocEngine(true, true).Update(cur, true, true)
		}
	}
}

func buildProgressiveGoCode280Lines() []string {
	var sb strings.Builder
	sb.WriteString("package bench\n\nimport \"fmt\"\n\n")
	deltas := make([]string, 0, 280)
	for i := range 280 {
		fmt.Fprintf(&sb, "func computeStage%03d(x int) string { return fmt.Sprintf(\"stage-%%d:%%d\", %d, x*2) }\n", i, i)
		deltas = append(deltas, sb.String())
	}
	return deltas
}

func BenchmarkStreamingCodeHighlight280Lines(b *testing.B) {
	deltas := buildProgressiveGoCode280Lines()

	b.Run("FullShikiPerDelta", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, prefix := range deltas {
				lines := syntax.ShikiHighlight("go", prefix, true)
				if len(lines) == 0 {
					b.Fatal("empty highlight")
				}
			}
		}
	})

	b.Run("StreamHighlighterIncremental", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sh := shiki.NewStreamHighlighterForMode("go", true)
			for _, prefix := range deltas {
				res := sh.Update(prefix)
				if res == nil || len(res.Lines) == 0 {
					b.Fatal("empty stream highlight")
				}
			}
		}
	})
}

func BenchmarkVvMarkdownStreamWithFrozenBlocks(b *testing.B) {
	var frozen strings.Builder
	for i := range 8 {
		fmt.Fprintf(&frozen, "## Section %d\n\nCompleted explanation paragraph %d with `inline_code` and **emphasis**.\n\n```go\nfunc block%d(v int) int {\n\treturn v + %d\n}\n```\n\n| Metric | Value |\n|---|---|\n| Stage | %d |\n\n", i+1, i+1, i+1, i+1, i+1)
	}
	prefix := frozen.String() + "## Active Streaming Block\n\n"
	deltas := make([]string, 50)
	var tail strings.Builder
	for i := range 50 {
		fmt.Fprintf(&tail, "token_%d ", i)
		deltas[i] = prefix + tail.String()
	}

	b.Run("FullRebuild", func(b *testing.B) {
		eng := NewStreamDocEngine(true, true)
		srcSig := myui.NewSignal(deltas[0])
		tester := myui.NewTester(func() {
			myui.Dynamic(func() {
				VvMarkdown(design.DarkPalette, VvMarkdownProps{
					Source:       srcSig.Get(),
					Streaming:    true,
					Width:        900,
					Highlight:    syntax.ShikiHighlight,
					StreamEngine: eng,
				})
			})
		}, 960, 720)
		defer tester.Close()
		tester.Frame()

		b.ResetTimer()
		b.ReportAllocs()
		for b.Loop() {
			for _, d := range deltas {
				srcSig.Set(d)
				tester.Frame()
			}
		}
	})

	b.Run("RetainedStreaming", func(b *testing.B) {
		eng := NewStreamDocEngine(true, true)
		srcSig := myui.NewSignal(deltas[0])
		tester := myui.NewTester(func() {
			VvStreamingMarkdown(design.DarkPalette, srcSig, VvMarkdownProps{
				Streaming:    true,
				Width:        900,
				Highlight:    syntax.ShikiHighlight,
				StreamEngine: eng,
			})
		}, 960, 720)
		defer tester.Close()
		tester.Frame()

		b.ResetTimer()
		b.ReportAllocs()
		for b.Loop() {
			for _, d := range deltas {
				srcSig.Set(d)
				tester.Frame()
			}
		}
	})
}
