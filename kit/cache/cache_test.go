package cache

import (
	"fmt"
	"sync"
	"testing"
)

func TestLRUEvictionAndStats(t *testing.T) {
	c := NewLRU[string, int](2)
	c.Insert("alpha", 1)
	c.Insert("beta", 2)
	if v, ok := c.Get("alpha"); !ok || v != 1 {
		t.Fatalf("expected alpha=1, got %v %v", v, ok)
	}
	c.Insert("gamma", 3)
	if _, ok := c.Get("beta"); ok {
		t.Fatalf("expected beta to be evicted")
	}
	if v, ok := c.Get("alpha"); !ok || v != 1 {
		t.Fatalf("expected alpha=1, got %v %v", v, ok)
	}
	if v, ok := c.Get("gamma"); !ok || v != 3 {
		t.Fatalf("expected gamma=3, got %v %v", v, ok)
	}
	if v, ok := c.Remove("alpha"); !ok || v != 1 {
		t.Fatalf("expected remove alpha=1")
	}
	if c.Len() != 1 {
		t.Fatalf("expected len 1, got %d", c.Len())
	}
	st := c.Stats()
	if st.Evictions != 1 || st.Hits != 3 || st.Misses != 1 {
		t.Fatalf("unexpected stats: %+v", st)
	}

	c.Insert("delta", 4)
	c.Retain(func(_ string, v int) bool { return v%2 == 0 })
	if c.Len() != 1 {
		t.Fatalf("expected retain len 1, got %d", c.Len())
	}
	if v, ok := c.Peek("delta"); !ok || v != 4 {
		t.Fatalf("expected delta=4")
	}
}

func TestShardedLRUConcurrent(t *testing.T) {
	c := NewShardedLRU[string, int](16, 4)
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 64 {
				k := fmt.Sprintf("g%d-k%d", id, i)
				c.Insert(k, i)
				c.Get(k)
			}
		}(g)
	}
	wg.Wait()
	st := c.Stats()
	if st.Capacity != 16 || st.Entries > 16 || st.Evictions == 0 {
		t.Fatalf("unexpected sharded stats: %+v", st)
	}
}

func TestByteWeightedLRU(t *testing.T) {
	c := NewByteWeightedLRU[string, int](64, 1000)
	if !c.Insert("a", 1, 450) || !c.Insert("b", 2, 450) {
		t.Fatalf("insert failed")
	}
	if c.CurrentBytes() != 900 {
		t.Fatalf("expected 900 bytes, got %d", c.CurrentBytes())
	}
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("expected a=1")
	}
	if !c.Insert("c", 3, 400) {
		t.Fatalf("insert c failed")
	}
	if _, ok := c.Get("b"); ok {
		t.Fatalf("b should have been evicted")
	}
	if c.CurrentBytes() != 850 {
		t.Fatalf("expected 850 bytes, got %d", c.CurrentBytes())
	}
	st := c.ByteStats()
	if st.Entries != 2 || st.Evictions != 1 || st.PeakBytes != 900 {
		t.Fatalf("unexpected byte stats: %+v", st)
	}

	// Oversized entry rejected without evicting warm set.
	if c.Insert("giant", 99, 2048) {
		t.Fatalf("oversized entry must be rejected")
	}
	if c.ByteStats().RejectedOversized != 1 || c.CurrentBytes() != 850 {
		t.Fatalf("oversized rejection corrupted cache: %+v", c.ByteStats())
	}

	// Update growth evicts older entries.
	if !c.Insert("c", 33, 800) {
		t.Fatalf("update growth failed")
	}
	if _, ok := c.Get("a"); ok {
		t.Fatalf("a should have been evicted after c grew to 800B")
	}
	if c.CurrentBytes() != 800 {
		t.Fatalf("expected 800 bytes, got %d", c.CurrentBytes())
	}

	// DigestKey uniqueness.
	k1 := MakeDigestKey("alpha")
	k2 := MakeDigestKey("beta")
	if k1 == k2 || DigestHash(k1.Len, k1.Digest) == DigestHash(k2.Len, k2.Digest) {
		t.Fatalf("digest keys should differ")
	}

	// FNV-1a HashStr determinism.
	if HashStr("vibevalley") == 0 || HashStr("vibevalley") == HashStr("other") {
		t.Fatalf("unexpected HashStr")
	}

	c.Clear()
	if !c.IsEmpty() || c.CurrentBytes() != 0 || c.ByteStats().PeakBytes != 0 {
		t.Fatalf("clear did not reset state: %+v", c.ByteStats())
	}
}

func TestWeakCache(t *testing.T) {
	wc := NewWeakCache[string, string]()
	val := new(string)
	*val = "hello-weak"
	wc.Put("k1", val)
	got, ok := wc.Get("k1")
	if !ok || *got != "hello-weak" {
		t.Fatalf("expected weak cache hit, got %v %v", got, ok)
	}
	wc.Remove("k1")
	if _, ok := wc.Get("k1"); ok {
		t.Fatalf("expected removed key to miss")
	}
}
