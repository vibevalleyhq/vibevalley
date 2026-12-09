package memory

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrecompiledBinaryMatchesGzipExactly(t *testing.T) {
	if os.Getenv("GENERATE_GSE_BIN") == "1" {
		raw := buildPrecompiledGSEBytes(zhDictGz, hmmEmitGz)
		dst := filepath.Join("data", "gse_precompiled.bin")
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
		t.Logf("wrote %s (%d bytes)", dst, len(raw))
		return
	}

	p := openPrecompiledGSE(gsePrecompiledBin)
	if p == nil {
		t.Fatal("embedded gse_precompiled.bin failed to open")
	}

	d := buildDictFromGzipFast(zhDictGz)
	if p.dictCount != len(d.entries) {
		t.Fatalf("dictCount mismatch: precompiled=%d gzip=%d", p.dictCount, len(d.entries))
	}
	if p.totalFreq != d.total {
		t.Fatalf("totalFreq mismatch: precompiled=%v gzip=%v", p.totalFreq, d.total)
	}
	for _, probe := range []string{"中国", "人工智能", "工作台", "性能优化", "数据库", "不存在的词条xyz"} {
		pf, pok := p.findWord(probe)
		// Direct check against gzip dict
		var gf float64
		var gok bool
		for i := range d.entries {
			w := d.entries[i].word(d.blob)
			if w == probe {
				gf, gok = d.entries[i].freq, true
				break
			}
			if w > probe {
				if len(w) > len(probe) && w[:len(probe)] == probe {
					gf, gok = 0, true
				}
				break
			}
		}
		if pf != gf || pok != gok {
			t.Fatalf("findWord(%q) mismatch: precompiled=(%v,%v) gzip=(%v,%v)", probe, pf, pok, gf, gok)
		}
	}

	em := parseEmitFromGzipFast(hmmEmitGz)
	for s := range 4 {
		if p.emitCounts[s] != len(em[s]) {
			t.Fatalf("emitCounts[%d] mismatch: precompiled=%d gzip=%d", s, p.emitCounts[s], len(em[s]))
		}
		checked := 0
		for r, want := range em[s] {
			got, ok := p.emitProb(hmmState(s), r)
			if !ok || got != want {
				t.Fatalf("emitProb(state=%d, rune=%q) mismatch: got=(%v,%v) want=%v", s, r, got, ok, want)
			}
			checked++
			if checked >= 200 {
				break
			}
		}
	}
}

func BenchmarkColdLoadGSEPrecompiled(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		p := openPrecompiledGSE(gsePrecompiledBin)
		if p == nil || p.dictCount == 0 {
			b.Fatal("failed to open precompiled GSE")
		}
	}
}
