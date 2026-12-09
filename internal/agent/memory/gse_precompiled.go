package memory

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"unsafe"
)

//go:embed data/gse_precompiled.bin
var gsePrecompiledBin []byte

const (
	gseBinMagic      = "VVG1"
	gseBinHeaderSize = 48
	gseBinEntrySize  = 16
	gseBinEmitSize   = 12
)

// precompiledGSE provides zero-parse, zero-allocation in-place lookups over the embedded
// little-endian binary dictionary and HMM emission tables.
type precompiledGSE struct {
	raw        []byte
	blob       string
	dictOff    int
	dictCount  int
	totalFreq  float64
	emitOff    [4]int
	emitCounts [4]int
}

func openPrecompiledGSE(raw []byte) *precompiledGSE {
	if len(raw) < gseBinHeaderSize || string(raw[:4]) != gseBinMagic {
		return nil
	}
	dictCount := int(binary.LittleEndian.Uint32(raw[4:8]))
	blobLen := int(binary.LittleEndian.Uint32(raw[8:12]))
	totalFreq := math.Float64frombits(binary.LittleEndian.Uint64(raw[12:20]))
	var emitCounts [4]int
	for s := range 4 {
		emitCounts[s] = int(binary.LittleEndian.Uint32(raw[20+s*4 : 24+s*4]))
	}
	dictOff := gseBinHeaderSize
	blobOff := dictOff + dictCount*gseBinEntrySize
	if blobOff < dictOff || blobOff+blobLen > len(raw) {
		return nil
	}
	var emitOff [4]int
	cur := blobOff + blobLen
	for s := range 4 {
		emitOff[s] = cur
		cur += emitCounts[s] * gseBinEmitSize
		if cur > len(raw) {
			return nil
		}
	}
	var blobStr string
	if blobLen > 0 {
		blobStr = unsafe.String(&raw[blobOff], blobLen)
	}
	return &precompiledGSE{
		raw:        raw,
		blob:       blobStr,
		dictOff:    dictOff,
		dictCount:  dictCount,
		totalFreq:  totalFreq,
		emitOff:    emitOff,
		emitCounts: emitCounts,
	}
}

func (p *precompiledGSE) entryWord(i int) string {
	base := p.dictOff + i*gseBinEntrySize
	off := int(binary.LittleEndian.Uint32(p.raw[base : base+4]))
	ln := int(binary.LittleEndian.Uint16(p.raw[base+4 : base+6]))
	return p.blob[off : off+ln]
}

func (p *precompiledGSE) entryFreq(i int) float64 {
	base := p.dictOff + i*gseBinEntrySize
	return math.Float64frombits(binary.LittleEndian.Uint64(p.raw[base+8 : base+16]))
}

func (p *precompiledGSE) findWord(word string) (float64, bool) {
	at := sort.Search(p.dictCount, func(i int) bool {
		return p.entryWord(i) >= word
	})
	if at >= p.dictCount {
		return 0, false
	}
	cand := p.entryWord(at)
	if cand == word {
		return p.entryFreq(at), true
	}
	if strings.HasPrefix(cand, word) {
		return 0, true
	}
	return 0, false
}

func (p *precompiledGSE) emitProb(s hmmState, r rune) (float64, bool) {
	count := p.emitCounts[s]
	baseOff := p.emitOff[s]
	target := int32(r)
	lo, hi := 0, count
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		pos := baseOff + mid*gseBinEmitSize
		cur := int32(binary.LittleEndian.Uint32(p.raw[pos : pos+4]))
		if cur < target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < count {
		pos := baseOff + lo*gseBinEmitSize
		if int32(binary.LittleEndian.Uint32(p.raw[pos:pos+4])) == target {
			return math.Float64frombits(binary.LittleEndian.Uint64(p.raw[pos+4 : pos+12])), true
		}
	}
	return minFloat, false
}

// buildPrecompiledGSEBytes compiles the gzip dictionary and HMM emission tables into
// the little-endian VVG1 binary image embedded in data/gse_precompiled.bin.
func buildPrecompiledGSEBytes(dictGz, emitGz []byte) []byte {
	d := buildDictFromGzipFast(dictGz)
	em := parseEmitFromGzipFast(emitGz)

	type emitKV struct {
		r int32
		p float64
	}
	var sortedEmit [4][]emitKV
	totalEmit := 0
	for s := range 4 {
		items := make([]emitKV, 0, len(em[s]))
		for r, p := range em[s] {
			items = append(items, emitKV{r: int32(r), p: p})
		}
		slices.SortFunc(items, func(a, b emitKV) int {
			if a.r < b.r {
				return -1
			}
			if a.r > b.r {
				return 1
			}
			return 0
		})
		sortedEmit[s] = items
		totalEmit += len(items)
	}

	totalBytes := gseBinHeaderSize +
		len(d.entries)*gseBinEntrySize +
		len(d.blob) +
		totalEmit*gseBinEmitSize

	var buf bytes.Buffer
	buf.Grow(totalBytes)

	var hdr [gseBinHeaderSize]byte
	copy(hdr[0:4], gseBinMagic)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(d.entries)))
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(len(d.blob)))
	binary.LittleEndian.PutUint64(hdr[12:20], math.Float64bits(d.total))
	for s := range 4 {
		binary.LittleEndian.PutUint32(hdr[20+s*4:24+s*4], uint32(len(sortedEmit[s])))
	}
	buf.Write(hdr[:])

	var ent [gseBinEntrySize]byte
	for _, e := range d.entries {
		binary.LittleEndian.PutUint32(ent[0:4], e.offset)
		binary.LittleEndian.PutUint16(ent[4:6], e.length)
		binary.LittleEndian.PutUint16(ent[6:8], 0)
		binary.LittleEndian.PutUint64(ent[8:16], math.Float64bits(e.freq))
		buf.Write(ent[:])
	}
	buf.WriteString(d.blob)

	var emRec [gseBinEmitSize]byte
	for s := range 4 {
		for _, kv := range sortedEmit[s] {
			binary.LittleEndian.PutUint32(emRec[0:4], uint32(kv.r))
			binary.LittleEndian.PutUint64(emRec[4:12], math.Float64bits(kv.p))
			buf.Write(emRec[:])
		}
	}
	return buf.Bytes()
}

var (
	precompiledOnce sync.Once
	precompiledInst *precompiledGSE
)

func loadPrecompiledGSE() *precompiledGSE {
	precompiledOnce.Do(func() {
		precompiledInst = openPrecompiledGSE(gsePrecompiledBin)
	})
	return precompiledInst
}
