package trajectory

import (
	"fmt"
	"slices"
	"strings"
)

type patchLine struct {
	mark byte
	text string
}

type diffHunk struct {
	oldStart int
	newStart int
	lines    []patchLine
}

func textLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

type editOpTag uint8

const (
	editEqual editOpTag = iota
	editDelete
	editInsert
)

type editSpan struct {
	tag      editOpTag
	oldStart int
	oldEnd   int
	newStart int
	newEnd   int
}

// myersLineDiff computes a shortest edit script between oldLines and newLines using Myers' O(ND) algorithm,
// returning merged spans (Equal, Delete, Insert) with Deletes always ordered before Inserts in a change block.
func myersLineDiff(oldLines, newLines []string) []editSpan {
	n, m := len(oldLines), len(newLines)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 {
		return []editSpan{{tag: editInsert, newEnd: m}}
	}
	if m == 0 {
		return []editSpan{{tag: editDelete, oldEnd: n}}
	}

	// Trim common prefix and suffix to keep the Myers grid minimal.
	prefix := 0
	for prefix < n && prefix < m && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	if prefix == n && prefix == m {
		return []editSpan{{tag: editEqual, oldEnd: n, newEnd: m}}
	}
	suffix := 0
	for suffix < n-prefix && suffix < m-prefix && oldLines[n-1-suffix] == newLines[m-1-suffix] {
		suffix++
	}

	midOld := oldLines[prefix : n-suffix]
	midNew := newLines[prefix : m-suffix]

	var midOps []editSpan
	switch {
	case len(midOld) == 0:
		midOps = []editSpan{{tag: editInsert, oldStart: prefix, oldEnd: prefix, newStart: prefix, newEnd: m - suffix}}
	case len(midNew) == 0:
		midOps = []editSpan{{tag: editDelete, oldStart: prefix, oldEnd: n - suffix, newStart: prefix, newEnd: prefix}}
	default:
		midOps = myersCore(midOld, midNew, prefix, prefix)
	}

	ops := make([]editSpan, 0, len(midOps)+2)
	if prefix > 0 {
		ops = append(ops, editSpan{tag: editEqual, oldEnd: prefix, newEnd: prefix})
	}
	ops = append(ops, midOps...)
	if suffix > 0 {
		ops = append(ops, editSpan{tag: editEqual, oldStart: n - suffix, oldEnd: n, newStart: m - suffix, newEnd: m})
	}
	return normalizeEditSpans(ops)
}

func myersCore(a, b []string, oldOff, newOff int) []editSpan {
	n, m := len(a), len(b)
	maxD := n + m
	// Bound memory for pathological huge edits (> 4096 edits): fall back to full replace.
	const maxTrackedD = 4096
	fallback := func() []editSpan {
		return []editSpan{
			{tag: editDelete, oldStart: oldOff, oldEnd: oldOff + n, newStart: newOff, newEnd: newOff},
			{tag: editInsert, oldStart: oldOff + n, oldEnd: oldOff + n, newStart: newOff, newEnd: newOff + m},
		}
	}
	if maxD > maxTrackedD {
		return fallback()
	}

	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, min(maxD+1, 64))

	foundD := -1
	for d := 0; d <= maxD; d++ {
		snap := make([]int, 2*d+1)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[k-1+offset] < v[k+1+offset]) {
				x = v[k+1+offset] // insert (move down)
			} else {
				x = v[k-1+offset] + 1 // delete (move right)
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[k+offset] = x
			snap[k+d] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		trace = append(trace, snap)
		if foundD >= 0 {
			break
		}
	}
	if foundD < 0 {
		return fallback()
	}

	// Backtrack from (n, m) to (0, 0).
	var rev []editSpan
	x, y := n, m
	for d := foundD; d > 0; d-- {
		prev := trace[d-1]
		k := x - y
		var prevK int
		if k == -d || (k != d && prev[k-1+(d-1)] < prev[k+1+(d-1)]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[prevK+(d-1)]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			rev = append(rev, editSpan{
				tag:      editEqual,
				oldStart: oldOff + x - 1,
				oldEnd:   oldOff + x,
				newStart: newOff + y - 1,
				newEnd:   newOff + y,
			})
			x--
			y--
		}
		if x > prevX {
			rev = append(rev, editSpan{
				tag:      editDelete,
				oldStart: oldOff + prevX,
				oldEnd:   oldOff + x,
				newStart: newOff + prevY,
				newEnd:   newOff + prevY,
			})
		} else {
			rev = append(rev, editSpan{
				tag:      editInsert,
				oldStart: oldOff + prevX,
				oldEnd:   oldOff + prevX,
				newStart: newOff + prevY,
				newEnd:   newOff + y,
			})
		}
		x, y = prevX, prevY
	}
	if x > 0 && y > 0 {
		rev = append(rev, editSpan{
			tag:      editEqual,
			oldStart: oldOff,
			oldEnd:   oldOff + x,
			newStart: newOff,
			newEnd:   newOff + y,
		})
	}
	slices.Reverse(rev)
	return rev
}

// normalizeEditSpans merges contiguous spans of the same tag and orders Deletes before Inserts
// within each non-Equal run (matching similar::TextDiff unified diff output).
func normalizeEditSpans(ops []editSpan) []editSpan {
	if len(ops) == 0 {
		return nil
	}
	var out []editSpan
	for i := 0; i < len(ops); i++ {
		if ops[i].tag == editEqual {
			startOld, endOld := ops[i].oldStart, ops[i].oldEnd
			startNew, endNew := ops[i].newStart, ops[i].newEnd
			for i+1 < len(ops) && ops[i+1].tag == editEqual {
				i++
				endOld = ops[i].oldEnd
				endNew = ops[i].newEnd
			}
			if endOld > startOld {
				out = append(out, editSpan{tag: editEqual, oldStart: startOld, oldEnd: endOld, newStart: startNew, newEnd: endNew})
			}
			continue
		}
		delStartOld, delEndOld := ops[i].oldStart, ops[i].oldEnd
		insStartNew, insEndNew := ops[i].newStart, ops[i].newEnd
		for i+1 < len(ops) && ops[i+1].tag != editEqual {
			i++
			delEndOld = max(delEndOld, ops[i].oldEnd)
			insEndNew = max(insEndNew, ops[i].newEnd)
		}
		if delEndOld > delStartOld {
			out = append(out, editSpan{tag: editDelete, oldStart: delStartOld, oldEnd: delEndOld, newStart: insStartNew, newEnd: insStartNew})
		}
		if insEndNew > insStartNew {
			out = append(out, editSpan{tag: editInsert, oldStart: delEndOld, oldEnd: delEndOld, newStart: insStartNew, newEnd: insEndNew})
		}
	}
	return out
}

func groupEditSpans(ops []editSpan, radius int) [][]editSpan {
	if len(ops) == 0 || (len(ops) == 1 && ops[0].tag == editEqual) {
		return nil
	}
	trimmed := slices.Clone(ops)
	if trimmed[0].tag == editEqual {
		if length := trimmed[0].oldEnd - trimmed[0].oldStart; length > radius {
			shift := length - radius
			trimmed[0].oldStart += shift
			trimmed[0].newStart += shift
		}
	}
	lastIdx := len(trimmed) - 1
	if trimmed[lastIdx].tag == editEqual {
		if length := trimmed[lastIdx].oldEnd - trimmed[lastIdx].oldStart; length > radius {
			trimmed[lastIdx].oldEnd = trimmed[lastIdx].oldStart + radius
			trimmed[lastIdx].newEnd = trimmed[lastIdx].newStart + radius
		}
	}

	var groups [][]editSpan
	var cur []editSpan
	for _, op := range trimmed {
		if op.tag == editEqual && (op.oldEnd-op.oldStart) > 2*radius {
			cur = append(cur, editSpan{
				tag:      editEqual,
				oldStart: op.oldStart,
				oldEnd:   op.oldStart + radius,
				newStart: op.newStart,
				newEnd:   op.newStart + radius,
			})
			groups = append(groups, cur)
			cur = []editSpan{{
				tag:      editEqual,
				oldStart: op.oldEnd - radius,
				oldEnd:   op.oldEnd,
				newStart: op.newEnd - radius,
				newEnd:   op.newEnd,
			}}
		} else {
			cur = append(cur, op)
		}
	}
	if len(cur) > 0 && !(len(cur) == 1 && cur[0].tag == editEqual) {
		groups = append(groups, cur)
	}
	return groups
}

// diffHunks produces the hunks turning old into new, numbered from oldBase / newBase (1-based).
func diffHunks(oldText, newText string, oldBase, newBase int) []diffHunk {
	oldLines := textLines(oldText)
	newLines := textLines(newText)
	groups := groupEditSpans(myersLineDiff(oldLines, newLines), 3)
	if len(groups) == 0 {
		return nil
	}
	hunks := make([]diffHunk, 0, len(groups))
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		var lines []patchLine
		for _, op := range group {
			switch op.tag {
			case editEqual:
				for i := op.oldStart; i < op.oldEnd; i++ {
					lines = append(lines, patchLine{mark: ' ', text: oldLines[i]})
				}
			case editDelete:
				for i := op.oldStart; i < op.oldEnd; i++ {
					lines = append(lines, patchLine{mark: '-', text: oldLines[i]})
				}
			case editInsert:
				for i := op.newStart; i < op.newEnd; i++ {
					lines = append(lines, patchLine{mark: '+', text: newLines[i]})
				}
			}
		}
		hunks = append(hunks, diffHunk{
			oldStart: oldBase + group[0].oldStart,
			newStart: newBase + group[0].newStart,
			lines:    lines,
		})
	}
	return hunks
}

func renderPatch(path string, hunks []diffHunk, created bool) (patch string, added, removed, rows int64) {
	var out strings.Builder
	if created {
		out.WriteString("--- /dev/null\n")
	} else {
		out.WriteString("--- a/")
		out.WriteString(path)
		out.WriteByte('\n')
	}
	out.WriteString("+++ b/")
	out.WriteString(path)
	out.WriteByte('\n')
	for _, hunk := range hunks {
		var oldLen, newLen int
		for _, l := range hunk.lines {
			if l.mark != '+' {
				oldLen++
			}
			if l.mark != '-' {
				newLen++
			}
		}
		oldStart := hunk.oldStart
		if oldLen == 0 && oldStart > 0 {
			oldStart--
		}
		newStart := hunk.newStart
		if newLen == 0 && newStart > 0 {
			newStart--
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldStart, oldLen, newStart, newLen)
		for _, l := range hunk.lines {
			out.WriteByte(l.mark)
			out.WriteString(l.text)
			out.WriteByte('\n')
			switch l.mark {
			case '+':
				added++
			case '-':
				removed++
			}
		}
		rows += int64(max(newLen, oldLen)) + 1
	}
	return out.String(), added, removed, rows
}

type editPairVal struct {
	old string
	new string
}

func editPreviewOf(path string, pairs []editPairVal) *ToolPreview {
	var hunks []diffHunk
	oldBase, newBase := 1, 1
	for _, pair := range pairs {
		hunks = append(hunks, diffHunks(pair.old, pair.new, oldBase, newBase)...)
		oldBase += len(textLines(pair.old)) + 1
		newBase += len(textLines(pair.new)) + 1
	}
	if len(hunks) == 0 {
		return nil
	}
	patch, added, removed, rows := renderPatch(path, hunks, false)
	return &ToolPreview{
		Kind: ToolPreviewKindEdit,
		Edit: &ToolPreviewEdit{
			Path:    path,
			Patch:   patch,
			Added:   added,
			Removed: removed,
			Rows:    rows,
		},
	}
}

func editPair(obj jsonObject) (editPairVal, bool) {
	oldStr, ok := obj.string("old_string", "old_str", "Target", "TargetContent", "old_text", "oldText")
	if !ok {
		return editPairVal{}, false
	}
	newStr, _ := obj.string("new_string", "new_str", "Replacement", "ReplacementContent", "new_text", "newText")
	return editPairVal{old: oldStr, new: newStr}, true
}

func editPath(obj jsonObject) (string, bool) {
	p, ok := obj.string(
		"file_path", "path", "Path", "filePath",
		"TargetFile", "targetFile", "AbsolutePath", "absolutePath", "notebook_path",
	)
	if !ok || strings.TrimSpace(p) == "" {
		return "", false
	}
	return p, true
}

func editPreview(obj jsonObject) *ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	pair, ok := editPair(obj)
	if !ok {
		return nil
	}
	return editPreviewOf(path, []editPairVal{pair})
}

func multiEditPreview(obj jsonObject) *ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	arr, ok := obj.array("edits", "Edits", "ReplacementChunks")
	if !ok {
		return nil
	}
	pairs := make([]editPairVal, 0, len(arr))
	for _, elem := range arr {
		if sub, isObj := parseJSONObject(string(elem)); isObj {
			if pair, hasPair := editPair(sub); hasPair {
				pairs = append(pairs, pair)
			}
		}
	}
	return editPreviewOf(path, pairs)
}

func addedFilePreview(path, content string, created bool) *ToolPreview {
	lines := textLines(content)
	shownCount := min(len(lines), writePreviewLines)
	shown := make([]patchLine, shownCount)
	for i := range shownCount {
		shown[i] = patchLine{mark: '+', text: lines[i]}
	}
	patch, _, removed, rows := renderPatch(path, []diffHunk{{oldStart: 1, newStart: 1, lines: shown}}, true)
	return &ToolPreview{
		Kind: ToolPreviewKindEdit,
		Edit: &ToolPreviewEdit{
			Path:    path,
			Patch:   patch,
			Added:   int64(len(lines)),
			Removed: removed,
			Rows:    rows,
			Created: created,
		},
	}
}

func writePreview(obj jsonObject) *ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	content, _ := obj.string("content", "Content", "CodeContent")
	kind, _ := obj.string("kind")
	appendFlag := obj.bool("Append") || kind == "append"
	return addedFilePreview(path, content, !appendFlag)
}

func notebookPreview(obj jsonObject) *ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	if mode, ok := obj.string("edit_mode"); ok && mode == "delete" {
		return nil
	}
	source, ok := obj.string("new_source")
	if !ok {
		return nil
	}
	return addedFilePreview(path, source, false)
}
