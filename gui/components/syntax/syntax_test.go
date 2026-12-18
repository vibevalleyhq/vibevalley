package syntax

import "testing"

func TestShikiHighlightCache(t *testing.T) {
	shikiCacheMu.Lock()
	clear(shikiLineCache)
	shikiCacheHits = 0
	shikiCacheMiss = 0
	shikiCacheMu.Unlock()

	code := "package main\nfunc main() { println(42) }\n"
	lines1 := ShikiHighlight("go", code, false)
	lines2 := ShikiHighlight("go", code, false)
	if len(lines1) < 2 || len(lines2) != len(lines1) {
		t.Fatalf("unexpected ShikiHighlight result len1=%d len2=%d", len(lines1), len(lines2))
	}
	shikiCacheMu.RLock()
	hits := shikiCacheHits
	shikiCacheMu.RUnlock()
	if hits == 0 {
		t.Fatalf("expected ShikiHighlight cache hit on second call, got hits=%d", hits)
	}
}
