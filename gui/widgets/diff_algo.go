package widgets

import (
	"fmt"
	"hash/maphash"
	"sort"
	"strings"
)

// ComputeLineDiff computes a line-level unified diff between oldText and newText.
// Results are memoized in a bounded byte-weighted LRU cache so render frames never
// re-run diffing on unchanged inputs.
func ComputeLineDiff(oldText, newText string) []DiffLine {
	key := diffCacheKey{
		oldH1:  maphash.String(codeHashSeedA, oldText),
		oldH2:  maphash.String(codeHashSeedB, oldText),
		newH1:  maphash.String(codeHashSeedA, newText),
		newH2:  maphash.String(codeHashSeedB, newText),
		oldLen: len(oldText),
		newLen: len(newText),
	}
	if cached, ok := diffLineCache.Get(key); ok {
		return cached
	}
	out := computeLineDiffUncached(oldText, newText)
	diffLineCache.Insert(key, out, estimateDiffLinesBytes(out))
	return out
}

func splitLinesKeepNonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// computeLineDiffUncached uses common prefix/suffix trimming plus Patience unique-line
// anchors so multi-hunk edits in large files (>500 lines) preserve unchanged middle
// stretches as DiffContext rather than collapsing into a single giant replace block.
func computeLineDiffUncached(oldText, newText string) []DiffLine {
	a := splitLinesKeepNonEmpty(oldText)
	b := splitLinesKeepNonEmpty(newText)
	out := make([]DiffLine, 0, len(a)+len(b))
	diffSliceAnchored(a, 0, b, 0, &out)
	return out
}

func diffSliceAnchored(a []string, baseA int, b []string, baseB int, out *[]DiffLine) {
	m, n := len(a), len(b)
	commonHead := 0
	for commonHead < m && commonHead < n && a[commonHead] == b[commonHead] {
		*out = append(*out, DiffLine{
			Kind:    DiffContext,
			OldLine: baseA + commonHead + 1,
			NewLine: baseB + commonHead + 1,
			Text:    a[commonHead],
		})
		commonHead++
	}
	if commonHead == m && commonHead == n {
		return
	}

	commonTail := 0
	for commonTail < m-commonHead && commonTail < n-commonHead && a[m-1-commonTail] == b[n-1-commonTail] {
		commonTail++
	}

	midA := a[commonHead : m-commonTail]
	midB := b[commonHead : n-commonTail]
	midBaseA := baseA + commonHead
	midBaseB := baseB + commonHead

	switch {
	case len(midA) == 0:
		for j, line := range midB {
			*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: midBaseB + j + 1, Text: line})
		}
	case len(midB) == 0:
		for i, line := range midA {
			*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: midBaseA + i + 1, Text: line})
		}
	case len(midA)*len(midB) <= 250_000:
		diffSliceExactDP(midA, midBaseA, midB, midBaseB, out)
	default:
		anchors := patienceUniqueAnchors(midA, midB)
		if len(anchors) == 0 {
			for i, line := range midA {
				*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: midBaseA + i + 1, Text: line})
			}
			for j, line := range midB {
				*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: midBaseB + j + 1, Text: line})
			}
		} else {
			prevA, prevB := 0, 0
			for _, anc := range anchors {
				diffSliceAnchored(midA[prevA:anc[0]], midBaseA+prevA, midB[prevB:anc[1]], midBaseB+prevB, out)
				*out = append(*out, DiffLine{
					Kind:    DiffContext,
					OldLine: midBaseA + anc[0] + 1,
					NewLine: midBaseB + anc[1] + 1,
					Text:    midA[anc[0]],
				})
				prevA = anc[0] + 1
				prevB = anc[1] + 1
			}
			diffSliceAnchored(midA[prevA:], midBaseA+prevA, midB[prevB:], midBaseB+prevB, out)
		}
	}

	for k := 0; k < commonTail; k++ {
		oi := m - commonTail + k
		ni := n - commonTail + k
		*out = append(*out, DiffLine{
			Kind:    DiffContext,
			OldLine: baseA + oi + 1,
			NewLine: baseB + ni + 1,
			Text:    a[oi],
		})
	}
}

func diffSliceExactDP(a []string, baseA int, b []string, baseB int, out *[]DiffLine) {
	m, n := len(a), len(b)
	dp := make([]int, (m+1)*(n+1))
	stride := n + 1
	for i := m - 1; i >= 0; i-- {
		row := i * stride
		nextRow := (i + 1) * stride
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[row+j] = dp[nextRow+j+1] + 1
			} else if dp[nextRow+j] >= dp[row+j+1] {
				dp[row+j] = dp[nextRow+j]
			} else {
				dp[row+j] = dp[row+j+1]
			}
		}
	}
	i, j := 0, 0
	for i < m && j < n {
		if a[i] == b[j] {
			*out = append(*out, DiffLine{Kind: DiffContext, OldLine: baseA + i + 1, NewLine: baseB + j + 1, Text: a[i]})
			i++
			j++
		} else if dp[(i+1)*stride+j] >= dp[i*stride+j+1] {
			*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: baseA + i + 1, Text: a[i]})
			i++
		} else {
			*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: baseB + j + 1, Text: b[j]})
			j++
		}
	}
	for ; i < m; i++ {
		*out = append(*out, DiffLine{Kind: DiffRemoved, OldLine: baseA + i + 1, Text: a[i]})
	}
	for ; j < n; j++ {
		*out = append(*out, DiffLine{Kind: DiffAdded, NewLine: baseB + j + 1, Text: b[j]})
	}
}

// patienceUniqueAnchors finds the longest increasing subsequence of non-blank lines
// that appear exactly once in a and once in b.
func patienceUniqueAnchors(a, b []string) [][2]int {
	countA := make(map[string]int, len(a))
	posA := make(map[string]int, len(a))
	for i, s := range a {
		if strings.TrimSpace(s) == "" {
			continue
		}
		countA[s]++
		posA[s] = i
	}
	countB := make(map[string]int, len(b))
	posB := make(map[string]int, len(b))
	for j, s := range b {
		if countA[s] != 1 {
			continue
		}
		countB[s]++
		posB[s] = j
	}

	var pairs [][2]int
	for i, s := range a {
		if countA[s] == 1 && countB[s] == 1 {
			pairs = append(pairs, [2]int{i, posB[s]})
		}
	}
	if len(pairs) == 0 {
		return nil
	}

	// Longest Increasing Subsequence on pairs[*][1] (since pairs[*][0] is strictly increasing).
	tails := make([]int, 0, len(pairs))
	prev := make([]int, len(pairs))
	for k := range prev {
		prev[k] = -1
	}
	for k, p := range pairs {
		idx := sort.Search(len(tails), func(t int) bool {
			return pairs[tails[t]][1] >= p[1]
		})
		if idx > 0 {
			prev[k] = tails[idx-1]
		}
		if idx == len(tails) {
			tails = append(tails, k)
		} else {
			tails[idx] = k
		}
	}
	res := make([][2]int, len(tails))
	cur := tails[len(tails)-1]
	for t := len(tails) - 1; t >= 0; t-- {
		res[t] = pairs[cur]
		cur = prev[cur]
	}
	return res
}

// CollapseDiffContext folds unchanged context stretches longer than 2*radius+2 lines
// into compact hunk-separator lines so large file diffs stay scannable.
func CollapseDiffContext(lines []DiffLine, radius int) []DiffLine {
	if radius <= 0 || len(lines) <= radius*2+4 {
		return lines
	}
	hasChange := false
	keep := make([]bool, len(lines))
	for i, l := range lines {
		if l.Kind != DiffContext {
			hasChange = true
			lo := max(0, i-radius)
			hi := min(len(lines)-1, i+radius)
			for k := lo; k <= hi; k++ {
				keep[k] = true
			}
		}
	}
	if !hasChange {
		return lines
	}
	out := make([]DiffLine, 0, len(lines))
	hidden := 0
	flushHidden := func() {
		if hidden > 0 {
			out = append(out, DiffLine{Kind: DiffHunkHeader, Text: fmt.Sprintf("··· %d unchanged lines ···", hidden)})
			hidden = 0
		}
	}
	for i, l := range lines {
		if keep[i] {
			flushHidden()
			out = append(out, l)
		} else {
			hidden++
		}
	}
	flushHidden()
	return out
}
