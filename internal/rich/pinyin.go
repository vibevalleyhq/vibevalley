package rich

import (
	"slices"
	"strings"
	"unicode"
)

const (
	// CJKStart is the first Unicode CJK Unified Ideograph code point covered by the O(1) direct table.
	CJKStart rune = pinyinCJKStart
	// CJKEnd is the last Unicode CJK Unified Ideograph code point covered by the O(1) direct table.
	CJKEnd rune = pinyinCJKEnd

	stackQueryLimit = 64
)

type readingsKind uint8

const (
	readingsEmpty readingsKind = iota
	readingsSingle
	readingsPoly
)

// Readings is a zero-allocation collection of tone-stripped ASCII Hanyu Pinyin readings
// for a single character. Primary reading comes first for polyphones (e.g. '重' -> ["zhong", "chong"]).
type Readings struct {
	kind   readingsKind
	single uint16
	poly   []uint16
}

// IsEmpty reports whether the character has no mapped pinyin readings.
func (r Readings) IsEmpty() bool {
	return r.kind == readingsEmpty
}

// Len returns the number of distinct tone-stripped ASCII readings for the character.
func (r Readings) Len() int {
	switch r.kind {
	case readingsSingle:
		return 1
	case readingsPoly:
		return len(r.poly)
	default:
		return 0
	}
}

// First returns the primary reading for the character, if any.
func (r Readings) First() (string, bool) {
	return r.Get(0)
}

// Get returns the reading at index, if within bounds.
func (r Readings) Get(index int) (string, bool) {
	if index < 0 {
		return "", false
	}
	switch r.kind {
	case readingsSingle:
		if index == 0 {
			return pinyinSyllables[r.single], true
		}
		return "", false
	case readingsPoly:
		if index < len(r.poly) {
			return pinyinSyllables[r.poly[index]], true
		}
		return "", false
	default:
		return "", false
	}
}

// Contains reports whether syllable matches any reading (exact lowercase ASCII).
func (r Readings) Contains(syllable string) bool {
	switch r.kind {
	case readingsSingle:
		return pinyinSyllables[r.single] == syllable
	case readingsPoly:
		for _, id := range r.poly {
			if pinyinSyllables[id] == syllable {
				return true
			}
		}
	}
	return false
}

// Slice returns all readings in primary-first order.
func (r Readings) Slice() []string {
	n := r.Len()
	if n == 0 {
		return nil
	}
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i], _ = r.Get(i)
	}
	return out
}

func decodePinyinCode(code uint16) Readings {
	if code == 0 {
		return Readings{kind: readingsEmpty}
	}
	idx := int(code - 1)
	if idx < pinyinSyllableCount {
		return Readings{kind: readingsSingle, single: uint16(idx)}
	}
	setIdx := idx - pinyinSyllableCount
	start := int(pinyinPolyOffsets[setIdx])
	end := int(pinyinPolyOffsets[setIdx+1])
	return Readings{kind: readingsPoly, poly: pinyinPolyPool[start:end]}
}

// LookupReadings returns all tone-stripped ASCII Hanyu Pinyin readings for ch.
// Syllables containing 'ü' are stored with 'v' ("lv", "lve", "nv", "nve") and 'ê' as 'e'.
// Non-CJK characters return an empty Readings.
func LookupReadings(ch rune) Readings {
	if ch >= CJKStart && ch <= CJKEnd {
		return decodePinyinCode(pinyinCJKIndex[ch-CJKStart])
	}
	if ch <= 0x7F {
		return Readings{kind: readingsEmpty}
	}
	pos, found := slices.BinarySearchFunc(pinyinExtraCJK[:], ch, func(e pinyinExtraEntry, target rune) int {
		if e.cp < target {
			return -1
		}
		if e.cp > target {
			return 1
		}
		return 0
	})
	if found {
		return decodePinyinCode(pinyinExtraCJK[pos].code)
	}
	return Readings{kind: readingsEmpty}
}

// HasPinyin reports whether ch has at least one mapped Hanyu Pinyin reading.
func HasPinyin(ch rune) bool {
	return !LookupReadings(ch).IsEmpty()
}

// NormalizeQuery lowercases query, removes whitespace, and normalizes tone-marked
// Latin vowels and 'ü' -> 'v' to tone-stripped ASCII while preserving CJK runes.
func NormalizeQuery(query string) string {
	if query == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(query))
	for _, r := range strings.ToLower(query) {
		if unicode.IsSpace(r) {
			continue
		}
		if asc, ok := pinyinASCIIByte(r); ok {
			b.WriteByte(asc)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Initials returns the lowercase pinyin initials string for text.
// Each mapped CJK character contributes the first letter of its primary reading;
// non-whitespace non-CJK characters are preserved lowercased; whitespace is skipped.
func Initials(text string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range strings.ToLower(text) {
		if unicode.IsSpace(r) {
			continue
		}
		if rd := LookupReadings(r); !rd.IsEmpty() {
			if py, ok := rd.First(); ok && len(py) > 0 {
				b.WriteByte(py[0])
			}
			continue
		}
		if asc, ok := pinyinASCIIByte(r); ok {
			b.WriteByte(asc)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FullPinyin returns the lowercase full tone-stripped primary pinyin string for text.
// Mapped CJK characters expand to their primary reading; non-whitespace non-CJK characters
// are preserved lowercased; whitespace is skipped.
func FullPinyin(text string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(text) * 2)
	for _, r := range strings.ToLower(text) {
		if unicode.IsSpace(r) {
			continue
		}
		if rd := LookupReadings(r); !rd.IsEmpty() {
			if py, ok := rd.First(); ok {
				b.WriteString(py)
			}
			continue
		}
		if asc, ok := pinyinASCIIByte(r); ok {
			b.WriteByte(asc)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MatchPinyin reports whether query continuously matches text by case-insensitive
// substring or Hanyu Pinyin (initials, full syllables, final-character prefixes,
// polyphones, mixed Hanzi/ASCII, and tone-stripped Latin vowels with 'ü' -> 'v').
func MatchPinyin(text, query string) bool {
	if query == "" {
		return true
	}
	if text == "" {
		return false
	}
	if containsIgnoreCase(text, query) {
		return true
	}

	hasCJKOrSpace := false
	for _, r := range text {
		if unicode.IsSpace(r) || HasPinyin(r) {
			hasCJKOrSpace = true
			break
		}
	}
	if !hasCJKOrSpace {
		hasQuerySpace := false
		for _, r := range query {
			if unicode.IsSpace(r) {
				hasQuerySpace = true
				break
			}
		}
		if !hasQuerySpace {
			return false
		}
	}

	var stackRaw [stackQueryLimit]rune
	var stackPy [stackQueryLimit]uint8 // 0 means None; ASCII 'a'..'z' are non-zero
	qLen := 0
	var heapRaw []rune
	var heapPy []uint8

	for _, r := range strings.ToLower(query) {
		if unicode.IsSpace(r) {
			continue
		}
		var py uint8
		if b, ok := pinyinASCIIByte(r); ok {
			py = b
		}
		if len(heapRaw) == 0 && qLen < stackQueryLimit {
			stackRaw[qLen] = r
			stackPy[qLen] = py
			qLen++
		} else {
			if len(heapRaw) == 0 {
				heapRaw = make([]rune, qLen, qLen+16)
				heapPy = make([]uint8, qLen, qLen+16)
				copy(heapRaw, stackRaw[:qLen])
				copy(heapPy, stackPy[:qLen])
			}
			heapRaw = append(heapRaw, r)
			heapPy = append(heapPy, py)
		}
	}

	if len(heapRaw) == 0 {
		if qLen == 0 {
			return false
		}
		var pre [stackQueryLimit + 1]bool
		var cur [stackQueryLimit + 1]bool
		return matchPinyinDP(text, stackRaw[:qLen], stackPy[:qLen], pre[:qLen+1], cur[:qLen+1])
	}

	m := len(heapRaw)
	pre := make([]bool, m+1)
	cur := make([]bool, m+1)
	return matchPinyinDP(text, heapRaw, heapPy, pre, cur)
}

func matchPinyinDP(text string, qRaw []rune, qPy []uint8, pre, cur []bool) bool {
	m := len(qRaw)
	pre[0] = true

	for _, ch := range strings.ToLower(text) {
		if unicode.IsSpace(ch) {
			continue
		}

		clear(cur)
		cur[0] = true

		charReadings := LookupReadings(ch)
		numReadings := charReadings.Len()

		for k := 0; k < m; k++ {
			if !pre[k] {
				continue
			}

			if ch == qRaw[k] {
				if k+1 == m {
					return true
				}
				cur[k+1] = true
			}

			firstB := qPy[k]
			if numReadings > 0 && firstB != 0 {
				rem := qPy[k:m]
				remLen := len(rem)
				for ri := 0; ri < numReadings; ri++ {
					py, _ := charReadings.Get(ri)
					if py[0] != firstB {
						continue
					}
					if k+1 == m {
						return true
					}
					cur[k+1] = true

					if remLen <= len(py) {
						matched := true
						for i := 0; i < remLen; i++ {
							if rem[i] != py[i] {
								matched = false
								break
							}
						}
						if matched {
							return true
						}
					} else if len(py) > 1 {
						matched := true
						for i := 0; i < len(py); i++ {
							if rem[i] != py[i] {
								matched = false
								break
							}
						}
						if matched {
							cur[k+len(py)] = true
						}
					}
				}
			}
		}

		pre, cur = cur, pre
	}

	return false
}

func containsIgnoreCase(text, query string) bool {
	if isASCII(query) {
		qLen := len(query)
		if qLen > len(text) {
			return false
		}
		for i := 0; i <= len(text)-qLen; i++ {
			if equalFoldASCII(text[i:i+qLen], query) {
				return true
			}
		}
		return false
	}
	if strings.Contains(text, query) {
		return true
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func pinyinASCIIByte(r rune) (uint8, bool) {
	if r >= 'a' && r <= 'z' {
		return uint8(r), true
	}
	switch r {
	case 'ü', 'ǖ', 'ǘ', 'ǚ', 'ǜ':
		return 'v', true
	case 'ā', 'á', 'ǎ', 'à':
		return 'a', true
	case 'ō', 'ó', 'ǒ', 'ò':
		return 'o', true
	case 'ē', 'é', 'ě', 'è', 'ê', 'ế', 'ề':
		return 'e', true
	case 'ī', 'í', 'ǐ', 'ì':
		return 'i', true
	case 'ū', 'ú', 'ǔ', 'ù':
		return 'u', true
	case 'ń', 'ň', 'ǹ':
		return 'n', true
	case 'ḿ':
		return 'm', true
	default:
		return 0, false
	}
}

// PinyinMatcher provides reusable Hanyu Pinyin matching and normalization methods.
type PinyinMatcher struct{}

// NewPinyinMatcher creates a new PinyinMatcher.
func NewPinyinMatcher() PinyinMatcher { return PinyinMatcher{} }

// Match reports whether query continuously matches text.
func (PinyinMatcher) Match(text, query string) bool { return MatchPinyin(text, query) }

// MatchAny reports whether query matches any candidate in texts.
func (PinyinMatcher) MatchAny(texts []string, query string) bool {
	if query == "" {
		return true
	}
	for _, t := range texts {
		if MatchPinyin(t, query) {
			return true
		}
	}
	return false
}

// Initials returns the primary pinyin initials for text.
func (PinyinMatcher) Initials(text string) string { return Initials(text) }

// FullPinyin returns the full tone-stripped primary pinyin for text.
func (PinyinMatcher) FullPinyin(text string) string { return FullPinyin(text) }

// NormalizeQuery returns the normalized search query.
func (PinyinMatcher) NormalizeQuery(query string) string { return NormalizeQuery(query) }
