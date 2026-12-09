package memory

import (
	"bytes"
	"compress/gzip"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// parseFloatBytes matches ^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$ without regexp.
func parseFloatBytes(b []byte) (float64, bool) {
	n := len(b)
	if n == 0 {
		return 0, false
	}
	// Fast path: plain non-negative integer (99.9% of GSE dict frequencies).
	i := 0
	var intVal uint64
	allDigits := true
	for i < n {
		c := b[i]
		if c < '0' || c > '9' {
			allDigits = false
			break
		}
		if intVal < (1<<53)/10 {
			intVal = intVal*10 + uint64(c-'0')
		} else {
			allDigits = false
			break
		}
		i++
	}
	if allDigits {
		return float64(intVal), true
	}

	// General grammar validation matching goFloatRe without regexp allocation.
	pos := 0
	if b[pos] == '+' || b[pos] == '-' {
		pos++
		if pos >= n {
			return 0, false
		}
	}
	intDigits := 0
	for pos < n && b[pos] >= '0' && b[pos] <= '9' {
		intDigits++
		pos++
	}
	fracDigits := 0
	if pos < n && b[pos] == '.' {
		pos++
		for pos < n && b[pos] >= '0' && b[pos] <= '9' {
			fracDigits++
			pos++
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return 0, false
	}
	if pos < n && (b[pos] == 'e' || b[pos] == 'E') {
		pos++
		if pos < n && (b[pos] == '+' || b[pos] == '-') {
			pos++
		}
		expDigits := 0
		for pos < n && b[pos] >= '0' && b[pos] <= '9' {
			expDigits++
			pos++
		}
		if expDigits == 0 {
			return 0, false
		}
	}
	if pos != n {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func trimSpaceBytes(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}

// appendKeyOfBytes appends keyOf(word) to dst with zero allocations for CJK and ASCII words.
func appendKeyOfBytes(dst, word []byte) []byte {
	hasUpperOrLatin := false
	for _, c := range word {
		if c >= 'A' && c <= 'Z' {
			hasUpperOrLatin = true
			break
		}
		if c >= 0x80 {
			// Check if any rune is in [0xaa, 0x7ff] (2-byte UTF-8 starts with 0xC2..0xDF).
			if c >= 0xC2 && c <= 0xDF {
				hasUpperOrLatin = true
				break
			}
		}
	}
	if !hasUpperOrLatin {
		return append(dst, word...)
	}
	for len(word) > 0 {
		if word[0] < 0x80 {
			c := word[0]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			dst = append(dst, c)
			word = word[1:]
			continue
		}
		r, sz := utf8.DecodeRune(word)
		word = word[sz:]
		if r < 0x800 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if r == 'İ' {
				dst = append(dst, 'i')
			} else {
				dst = utf8.AppendRune(dst, unicode.ToLower(r))
			}
		} else {
			dst = utf8.AppendRune(dst, r)
		}
	}
	return dst
}

func prefix64Of(b []byte) uint64 {
	var v uint64
	n := min(len(b), 8)
	for i := range n {
		v |= uint64(b[i]) << uint(56-8*i)
	}
	return v
}

type sortDictEntry struct {
	entry    dictEntry
	prefix64 uint64
}

func buildDictFromGzipFast(gzData []byte) *dictionary {
	gr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		panic("memory: invalid gzip data: " + err.Error())
	}
	raw, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		panic("memory: gzip read failed: " + err.Error())
	}

	blob := make([]byte, 0, len(raw)/2+64)
	sortEntries := make([]sortDictEntry, 0, min(360000, len(raw)/10+16))

	rest := raw
	for len(rest) > 0 {
		nl := bytes.IndexByte(rest, '\n')
		var line []byte
		if nl < 0 {
			line = rest
			rest = nil
		} else {
			line = rest[:nl]
			rest = rest[nl+1:]
		}
		sp := bytes.IndexByte(line, ' ')
		if sp < 0 {
			continue
		}
		word := trimSpaceBytes(line[:sp])
		after := line[sp+1:]
		if sp2 := bytes.IndexByte(after, ' '); sp2 >= 0 {
			after = after[:sp2]
		}
		freqBytes := trimSpaceBytes(after)
		f, ok := parseFloatBytes(freqBytes)
		if !ok || f < 2.0 {
			continue
		}
		// Fast single-rune check: UTF-8 rune count < 2 iff len == 0 or first rune covers all bytes.
		if len(word) > 0 {
			_, sz := utf8.DecodeRune(word)
			if sz == len(word) {
				f = 2.0
			}
		} else {
			f = 2.0
		}
		startOff := len(blob)
		blob = appendKeyOfBytes(blob, word)
		keyLen := len(blob) - startOff
		if keyLen <= math.MaxUint16 && startOff <= math.MaxUint32 {
			sortEntries = append(sortEntries, sortDictEntry{
				entry: dictEntry{
					offset: uint32(startOff),
					length: uint16(keyLen),
					freq:   f,
				},
				prefix64: prefix64Of(blob[startOff : startOff+keyLen]),
			})
		}
	}

	blobStr := string(blob)
	slices.SortStableFunc(sortEntries, func(a, b sortDictEntry) int {
		if a.prefix64 < b.prefix64 {
			return -1
		}
		if a.prefix64 > b.prefix64 {
			return 1
		}
		return strings.Compare(a.entry.word(blobStr), b.entry.word(blobStr))
	})

	entries := make([]dictEntry, 0, len(sortEntries))
	total := 0.0
	for i := range sortEntries {
		e := sortEntries[i].entry
		if len(entries) > 0 && sortEntries[i].prefix64 == sortEntries[i-1].prefix64 && e.word(blobStr) == entries[len(entries)-1].word(blobStr) {
			continue
		}
		entries = append(entries, e)
		total += e.freq
	}

	return &dictionary{
		blob:    blobStr,
		entries: entries,
		total:   total,
	}
}

func parseEmitFromGzipFast(gzData []byte) [4]map[rune]float64 {
	gr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		panic("memory: invalid gzip data: " + err.Error())
	}
	raw, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		panic("memory: gzip read failed: " + err.Error())
	}
	var tables [4]map[rune]float64
	for i := range tables {
		tables[i] = make(map[rune]float64, 8192)
	}
	pos := 0
	n := len(raw)
	skipWS := func() {
		for pos < n && (raw[pos] == ' ' || raw[pos] == '\t' || raw[pos] == '\r' || raw[pos] == '\n') {
			pos++
		}
	}
	readQuoted := func() ([]byte, bool) {
		skipWS()
		if pos >= n || raw[pos] != '"' {
			return nil, false
		}
		pos++
		start := pos
		for pos < n && raw[pos] != '"' {
			if raw[pos] == '\\' && pos+1 < n {
				pos += 2
				continue
			}
			pos++
		}
		if pos >= n {
			return nil, false
		}
		out := raw[start:pos]
		pos++
		return out, true
	}
	skipWS()
	if pos < n && raw[pos] == '{' {
		pos++
	}
	for pos < n {
		skipWS()
		if pos >= n || raw[pos] == '}' {
			break
		}
		if raw[pos] == ',' {
			pos++
			continue
		}
		stateKey, ok := readQuoted()
		if !ok {
			break
		}
		var target map[rune]float64
		if len(stateKey) == 1 {
			switch stateKey[0] {
			case 'B':
				target = tables[stateB]
			case 'E':
				target = tables[stateE]
			case 'M':
				target = tables[stateM]
			case 'S':
				target = tables[stateS]
			}
		}
		skipWS()
		if pos < n && raw[pos] == ':' {
			pos++
		}
		skipWS()
		if pos >= n || raw[pos] != '{' {
			break
		}
		pos++
		for pos < n {
			skipWS()
			if pos >= n || raw[pos] == '}' {
				pos++
				break
			}
			if raw[pos] == ',' {
				pos++
				continue
			}
			chBytes, ok := readQuoted()
			if !ok {
				break
			}
			skipWS()
			if pos < n && raw[pos] == ':' {
				pos++
			}
			skipWS()
			numStart := pos
			for pos < n && raw[pos] != ',' && raw[pos] != '}' && raw[pos] != ' ' && raw[pos] != '\n' && raw[pos] != '\r' && raw[pos] != '\t' {
				pos++
			}
			if target != nil {
				r, sz := utf8.DecodeRune(chBytes)
				if sz == len(chBytes) && r != utf8.RuneError {
					if prob, ok := parseFloatBytes(raw[numStart:pos]); ok {
						target[r] = prob
					}
				}
			}
		}
	}
	return tables
}
