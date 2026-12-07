package vfs

import (
	"cmp"
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode"

	"vibevalley.dev/vibevalley/kit/core"
)

const (
	fileNameBonus     uint32 = 64
	parallelThreshold        = 16_384
)

type indexItem struct {
	path   string
	nameAt int // byte offset of filename inside path
	runes  []rune
	lower  []rune
}

func newIndexItem(path string) indexItem {
	nameAt := 0
	if idx := strings.LastIndexByte(path, '/'); idx >= 0 {
		nameAt = idx + 1
	}
	rs := []rune(path)
	lw := make([]rune, len(rs))
	for i, r := range rs {
		lw[i] = unicode.ToLower(r)
	}
	return indexItem{
		path:   path,
		nameAt: nameAt,
		runes:  rs,
		lower:  lw,
	}
}

// FileIndex indexes all non-ignored files under a root for fast fuzzy "go to file".
type FileIndex struct {
	items []indexItem
}

// BuildFileIndex walks root in parallel honoring .gitignore and builds a FileIndex.
func BuildFileIndex(root string) (*FileIndex, error) {
	var (
		mu    sync.Mutex
		paths []string
	)
	err := Walk(root, WalkOptions{}, func(entry WalkEntry) bool {
		if entry.Kind == EntryDir {
			return true
		}
		mu.Lock()
		paths = append(paths, entry.RelPath)
		mu.Unlock()
		return true
	})
	if err != nil {
		return nil, err
	}
	return FileIndexFromPaths(paths), nil
}

// FileIndexFromPaths builds a FileIndex over pre-collected relative '/'-separated paths.
func FileIndexFromPaths(paths []string) *FileIndex {
	cp := slices.Clone(paths)
	slices.Sort(cp)
	cp = slices.Compact(cp)
	items := make([]indexItem, len(cp))
	for i, p := range cp {
		items[i] = newIndexItem(p)
	}
	return &FileIndex{items: items}
}

// Len returns the number of indexed files.
func (idx *FileIndex) Len() int { return len(idx.items) }

// IsEmpty reports whether the index contains zero files.
func (idx *FileIndex) IsEmpty() bool { return len(idx.items) == 0 }

type parsedTerm struct {
	runes         []rune
	caseSensitive bool
}

type parsedQuery struct {
	terms   []parsedTerm
	tryName bool
}

func parseFuzzyQuery(query string) parsedQuery {
	fields := strings.Fields(query)
	terms := make([]parsedTerm, 0, len(fields))
	for _, f := range fields {
		rs := []rune(f)
		cs := false
		for _, r := range rs {
			if unicode.IsUpper(r) {
				cs = true
				break
			}
		}
		if !cs {
			for i, r := range rs {
				rs[i] = unicode.ToLower(r)
			}
		}
		terms = append(terms, parsedTerm{runes: rs, caseSensitive: cs})
	}
	return parsedQuery{
		terms:   terms,
		tryName: !strings.Contains(query, "/"),
	}
}

type scoredEntry struct {
	score uint32
	index uint32
}

// Query returns up to limit best fuzzy matches, highest score first.
// Empty query returns the first limit files in lexicographic order.
func (idx *FileIndex) Query(query string, limit int) []FuzzyMatch {
	query = strings.TrimSpace(query)
	if limit <= 0 {
		return nil
	}
	if query == "" {
		n := min(limit, len(idx.items))
		out := make([]FuzzyMatch, n)
		for i := range n {
			out[i] = FuzzyMatch{Path: idx.items[i].path}
		}
		return out
	}

	pq := parseFuzzyQuery(query)
	if len(pq.terms) == 0 {
		return nil
	}

	threads := min(max(runtime.NumCPU(), 1), 8)
	var scored []scoredEntry
	if len(idx.items) < parallelThreshold || threads == 1 {
		scored = scoreSlice(&pq, idx.items, 0)
	} else {
		chunk := (len(idx.items) + threads - 1) / threads
		results := make([][]scoredEntry, threads)
		tasks := core.NewTaskGroup(context.Background())
		var wg sync.WaitGroup
		for w := range threads {
			start := w * chunk
			if start >= len(idx.items) {
				break
			}
			end := min(start+chunk, len(idx.items))
			slot, s, e := w, start, end
			wg.Add(1)
			tasks.Go("vfs-fuzzy-score", func(context.Context) {
				defer wg.Done()
				results[slot] = scoreSlice(&pq, idx.items[s:e], s)
			})
		}
		wg.Wait()
		total := 0
		for _, r := range results {
			total += len(r)
		}
		scored = make([]scoredEntry, 0, total)
		for _, r := range results {
			scored = append(scored, r...)
		}
	}

	slices.SortFunc(scored, func(a, b scoredEntry) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		ia := &idx.items[a.index]
		ib := &idx.items[b.index]
		nameLenA := len(ia.path) - ia.nameAt
		nameLenB := len(ib.path) - ib.nameAt
		if c := cmp.Compare(nameLenA, nameLenB); c != 0 {
			return c
		}
		if c := cmp.Compare(len(ia.path), len(ib.path)); c != 0 {
			return c
		}
		return cmp.Compare(a.index, b.index)
	})

	if len(scored) > limit {
		scored = scored[:limit]
	}

	out := make([]FuzzyMatch, len(scored))
	for i, s := range scored {
		item := &idx.items[s.index]
		out[i] = FuzzyMatch{
			Path:    item.path,
			Score:   s.score,
			Indices: computeMatchIndices(&pq, item),
		}
	}
	return out
}

func scoreSlice(pq *parsedQuery, items []indexItem, base int) []scoredEntry {
	var out []scoredEntry
	for i := range items {
		if score, ok := scoreItem(pq, &items[i]); ok {
			out = append(out, scoredEntry{score: score, index: uint32(base + i)})
		}
	}
	return out
}

func nameRuneOffset(item *indexItem) int {
	if item.nameAt == 0 {
		return 0
	}
	// Count runes before byte offset nameAt.
	count := 0
	for range item.path[:item.nameAt] {
		count++
	}
	return count
}

func scoreItem(pq *parsedQuery, item *indexItem) (uint32, bool) {
	fullScore, ok := scoreTerms(pq.terms, item.runes, item.lower, false)
	if !ok {
		return 0, false
	}
	if pq.tryName {
		off := nameRuneOffset(item)
		if nameScore, ok := scoreTerms(pq.terms, item.runes[off:], item.lower[off:], false); ok {
			return nameScore + fileNameBonus, true
		}
	}
	return fullScore, true
}

func computeMatchIndices(pq *parsedQuery, item *indexItem) []uint32 {
	if pq.tryName {
		off := nameRuneOffset(item)
		if idxs, ok := indicesForTerms(pq.terms, item.runes[off:], item.lower[off:]); ok {
			for i := range idxs {
				idxs[i] += uint32(off)
			}
			slices.Sort(idxs)
			return slices.Compact(idxs)
		}
	}
	idxs, _ := indicesForTerms(pq.terms, item.runes, item.lower)
	slices.Sort(idxs)
	return slices.Compact(idxs)
}

func scoreTerms(terms []parsedTerm, orig, lower []rune, _ bool) (uint32, bool) {
	var total uint32
	for i := range terms {
		hay := lower
		if terms[i].caseSensitive {
			hay = orig
		}
		sc, ok := fuzzyScore(terms[i].runes, hay, orig)
		if !ok {
			return 0, false
		}
		total += sc
	}
	return total, true
}

func indicesForTerms(terms []parsedTerm, orig, lower []rune) ([]uint32, bool) {
	var all []uint32
	for i := range terms {
		hay := lower
		if terms[i].caseSensitive {
			hay = orig
		}
		_, idxs, ok := fuzzyMatchDP(terms[i].runes, hay, orig)
		if !ok {
			return nil, false
		}
		all = append(all, idxs...)
	}
	return all, true
}

// Fast subsequence precheck + DP scorer.
func fuzzyScore(needle, hay, orig []rune) (uint32, bool) {
	if len(needle) == 0 {
		return 0, true
	}
	if len(needle) > len(hay) {
		return 0, false
	}
	// Quick linear subsequence filter (rejects 95%+ of non-matches in nanoseconds).
	ni := 0
	for hi := 0; hi < len(hay) && ni < len(needle); hi++ {
		if hay[hi] == needle[ni] {
			ni++
		}
	}
	if ni < len(needle) {
		return 0, false
	}
	score, _, ok := fuzzyMatchDP(needle, hay, orig)
	return score, ok
}

const (
	scoreMatch            int32 = 16
	bonusBoundary         int32 = 8
	bonusBoundarySlash    int32 = 10
	bonusCamel            int32 = 7
	bonusConsecutive      int32 = 12
	bonusFirstCharMult    int32 = 2
	penaltyGapStart       int32 = -3
	penaltyGapExtend      int32 = -1
	negInf                int32 = -1 << 28
)

func charBoundaryBonus(orig []rune, idx int) int32 {
	if idx == 0 {
		return bonusBoundarySlash
	}
	prev := orig[idx-1]
	cur := orig[idx]
	switch prev {
	case '/', '\\':
		return bonusBoundarySlash
	case '_', '-', '.', ' ':
		return bonusBoundary
	}
	if unicode.IsLower(prev) && unicode.IsUpper(cur) {
		return bonusCamel
	}
	return 0
}

// fuzzyMatchDP computes the optimal alignment score and matched rune indices.
func fuzzyMatchDP(needle, hay, orig []rune) (uint32, []uint32, bool) {
	m := len(needle)
	n := len(hay)
	if m == 0 {
		return 0, nil, true
	}
	if m > n {
		return 0, nil, false
	}

	// Find tight matching window [firstStart .. lastEnd] to bound DP table size.
	firstPos := make([]int, m)
	hi := 0
	for i := range m {
		for hi < n && hay[hi] != needle[i] {
			hi++
		}
		if hi == n {
			return 0, nil, false
		}
		firstPos[i] = hi
		hi++
	}
	lastPos := make([]int, m)
	hi = n - 1
	for i := m - 1; i >= 0; i-- {
		for hi >= firstPos[i] && hay[hi] != needle[i] {
			hi--
		}
		lastPos[i] = hi
		hi--
	}

	winStart := firstPos[0]
	winEnd := lastPos[m-1] + 1
	wLen := winEnd - winStart

	// Fall back to greedy left-most indices if pathological huge path.
	if m*wLen > 65536 {
		idxs := make([]uint32, m)
		for i, p := range firstPos {
			idxs[i] = uint32(p)
		}
		return uint32(max(scoreMatch*int32(m), 1)), idxs, true
	}

	// DP tables:
	// matchScore[i*wLen + j] = best score matching needle[0..i] ending at hay[winStart+j]
	// prevIdx[i*wLen + j]    = previous matched j for backtracking
	matchScore := make([]int32, m*wLen)
	prevIdx := make([]int32, m*wLen)
	for k := range matchScore {
		matchScore[k] = negInf
		prevIdx[k] = -1
	}

	bonuses := make([]int32, wLen)
	for j := range wLen {
		bonuses[j] = charBoundaryBonus(orig, winStart+j)
	}

	// Row 0
	for j := 0; j < wLen; j++ {
		if hay[winStart+j] == needle[0] {
			matchScore[j] = scoreMatch + bonuses[j]*bonusFirstCharMult
		}
	}

	// Rows 1..m-1
	for i := 1; i < m; i++ {
		rowOff := i * wLen
		prevOff := (i - 1) * wLen
		bestGapScore := negInf
		bestGapJ := int32(-1)
		for j := 0; j < wLen; j++ {
			if bestGapScore > negInf/2 {
				bestGapScore += penaltyGapExtend
			}
			if j > 0 {
				prevM := matchScore[prevOff+j-1]
				if prevM > negInf/2 {
					candGap := prevM + penaltyGapStart
					if candGap > bestGapScore {
						bestGapScore = candGap
						bestGapJ = int32(j - 1)
					}
				}
			}

			if hay[winStart+j] != needle[i] {
				continue
			}

			best := negInf
			bestPrev := int32(-1)

			// Option 1: consecutive match from j-1
			if j > 0 && matchScore[prevOff+j-1] > negInf/2 {
				cand := matchScore[prevOff+j-1] + scoreMatch + max(bonuses[j], bonusConsecutive)
				if cand > best {
					best = cand
					bestPrev = int32(j - 1)
				}
			}
			// Option 2: gap match from bestGapJ (< j-1)
			if bestGapJ >= 0 && bestGapScore > negInf/2 {
				cand := bestGapScore + scoreMatch + bonuses[j]
				if cand > best {
					best = cand
					bestPrev = bestGapJ
				}
			}

			matchScore[rowOff+j] = best
			prevIdx[rowOff+j] = bestPrev
		}
	}

	lastRow := (m - 1) * wLen
	bestScore := negInf
	bestJ := -1
	for j := 0; j < wLen; j++ {
		if matchScore[lastRow+j] > bestScore {
			bestScore = matchScore[lastRow+j]
			bestJ = j
		}
	}
	if bestJ < 0 || bestScore <= negInf/2 {
		return 0, nil, false
	}

	idxs := make([]uint32, m)
	curJ := bestJ
	for i := m - 1; i >= 0; i-- {
		idxs[i] = uint32(winStart + curJ)
		curJ = int(prevIdx[i*wLen+curJ])
	}
	if bestScore < 1 {
		bestScore = 1
	}
	return uint32(bestScore), idxs, true
}
