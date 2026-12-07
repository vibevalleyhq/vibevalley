package session

import (
	"sort"
	"sync"
	"testing"
)

func TestGenerationTableMonotonicAndGuarded(t *testing.T) {
	tbl := NewGenerationTable[uint32]()
	if tbl.Contains("s1") {
		t.Fatal("expected empty table")
	}
	if _, ok := tbl.Get("s1"); ok {
		t.Fatal("expected miss")
	}

	g1, _, hadPrev1 := tbl.Install("s1", 10)
	if g1 != 1 || hadPrev1 {
		t.Fatalf("unexpected first install: gen=%d prev=%v", g1, hadPrev1)
	}
	if !tbl.Contains("s1") || !tbl.IsCurrent("s1", g1) {
		t.Fatal("expected s1 at g1")
	}
	if v, ok := tbl.GetIfCurrent("s1", g1); !ok || v != 10 {
		t.Fatalf("GetIfCurrent mismatch: %d %v", v, ok)
	}

	g2, prev2, hadPrev2 := tbl.Install("s1", 20)
	if g2 != 2 || !hadPrev2 || prev2 != 10 {
		t.Fatalf("unexpected second install: gen=%d prev=%d/%v", g2, prev2, hadPrev2)
	}
	if tbl.IsCurrent("s1", g1) || !tbl.IsCurrent("s1", g2) {
		t.Fatal("generation swap mismatch")
	}
	if _, ok := tbl.RemoveIfCurrent("s1", g1); ok {
		t.Fatal("stale generation must not remove newer entry")
	}
	if v, ok := tbl.Get("s1"); !ok || v != 20 {
		t.Fatalf("expected 20, got %d/%v", v, ok)
	}

	if v, ok := tbl.RemoveIfCurrent("s1", g2); !ok || v != 20 {
		t.Fatalf("RemoveIfCurrent failed: %d/%v", v, ok)
	}
	if tbl.Contains("s1") {
		t.Fatal("expected s1 removed")
	}
}

func TestGenerationTableConcurrentAccounting(t *testing.T) {
	for iter := 0; iter < 50; iter++ {
		tbl := NewGenerationTable[uint32]()
		g0, _, _ := tbl.Install("s1", 10)

		var mu sync.Mutex
		var collected []uint32
		collect := func(v uint32, ok bool) {
			if ok {
				mu.Lock()
				collected = append(collected, v)
				mu.Unlock()
			}
		}

		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, prev, ok := tbl.Install("s1", 20)
			collect(prev, ok)
		}()
		go func() {
			defer wg.Done()
			_, prev, ok := tbl.Install("s1", 30)
			collect(prev, ok)
		}()
		go func() {
			defer wg.Done()
			v, ok := tbl.RemoveIfCurrent("s1", g0)
			if ok && v != 10 {
				t.Errorf("old pump evicted non-g0 handle: %d", v)
			}
			collect(v, ok)
		}()
		wg.Wait()

		for _, v := range tbl.DrainAll() {
			collect(v, true)
		}
		sort.Slice(collected, func(i, j int) bool { return collected[i] < collected[j] })
		if len(collected) != 3 || collected[0] != 10 || collected[1] != 20 || collected[2] != 30 {
			t.Fatalf("iter %d: handle leak or double-dispose: %v", iter, collected)
		}
	}
}
