package memory

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestBuildDictFromGzipStreamingFirstWinsAndSorted(t *testing.T) {
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	input := "zeta 10\nAlpha 42\nalpha 99\n单 500\nignored 1.5\nbeta 20 n\n"
	if _, err := gw.Write([]byte(input)); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}

	d := buildDictFromGzip(gzBuf.Bytes())
	if len(d.entries) != 4 {
		t.Fatalf("expected 4 unique valid entries, got %d", len(d.entries))
	}
	got := make(map[string]float64, len(d.entries))
	for i, e := range d.entries {
		w := e.word(d.blob)
		if i > 0 && d.entries[i-1].word(d.blob) >= w {
			t.Fatalf("entries not strictly sorted: %q >= %q", d.entries[i-1].word(d.blob), w)
		}
		got[w] = e.freq
	}
	// First occurrence of "Alpha"/"alpha" (42) must win over second (99).
	if got["alpha"] != 42 {
		t.Fatalf("expected first-wins freq 42 for alpha, got %v", got["alpha"])
	}
	// Single-rune word clamped to 2.0.
	if got["单"] != 2.0 {
		t.Fatalf("expected single-rune freq 2.0, got %v", got["单"])
	}
	if got["beta"] != 20 || got["zeta"] != 10 {
		t.Fatalf("unexpected freqs: %+v", got)
	}
	if wantTotal := 42.0 + 20.0 + 10.0 + 2.0; d.total != wantTotal {
		t.Fatalf("expected total %v, got %v", wantTotal, d.total)
	}
}
