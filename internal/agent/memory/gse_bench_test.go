package memory

import (
	"encoding/json"
	"testing"
)

func BenchmarkColdLoadGSEDict(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		d := buildDictFromGzip(zhDictGz)
		if len(d.entries) == 0 {
			b.Fatal("empty dictionary")
		}
	}
}

func BenchmarkColdLoadHMMEmit(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		text := gunzipText(hmmEmitGz)
		var raw map[string]map[string]float64
		if err := json.Unmarshal([]byte(text), &raw); err != nil {
			b.Fatalf("json.Unmarshal: %v", err)
		}
		if len(raw) == 0 {
			b.Fatal("empty emit table")
		}
	}
}
