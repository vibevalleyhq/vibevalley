package memory

import "testing"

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
		tables := parseEmitFromGzipFast(hmmEmitGz)
		if len(tables[stateB]) == 0 {
			b.Fatal("empty emit table")
		}
	}
}
