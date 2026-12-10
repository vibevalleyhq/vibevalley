package crdt

import (
	"encoding/base64"
	"encoding/binary"
	"slices"
	"sort"
	"strings"
)

// Side controls how a persistent Cursor attaches to its target character.
type Side int8

const (
	SideLeft   Side = -1
	SideMiddle Side = 0
	SideRight  Side = 1
)

// Cursor is a persistent, CRDT-anchored position inside a TextCRDT container.
type Cursor struct {
	TextKey string
	HasID   bool
	ID      OpID
	Side    Side
}

// Encode serializes a Cursor to compact binary bytes.
func (c Cursor) Encode() []byte {
	keyBytes := []byte(c.TextKey)
	out := make([]byte, 0, 4+len(keyBytes)+16)
	out = append(out, 'C', '1')
	out = binary.AppendUvarint(out, uint64(len(keyBytes)))
	out = append(out, keyBytes...)
	var flags byte
	if c.HasID {
		flags |= 1
	}
	out = append(out, flags, byte(c.Side))
	if c.HasID {
		out = binary.AppendUvarint(out, uint64(c.ID.Peer))
		out = binary.AppendUvarint(out, uint64(c.ID.Counter))
	}
	return out
}

// DecodeCursor decodes bytes produced by Cursor.Encode.
func DecodeCursor(data []byte) (Cursor, error) {
	if len(data) < 5 || data[0] != 'C' || data[1] != '1' {
		return Cursor{}, newErr(ErrCursor, "invalid cursor header")
	}
	pos := 2
	klen, n := binary.Uvarint(data[pos:])
	if n <= 0 || pos+n+int(klen)+2 > len(data) {
		return Cursor{}, newErr(ErrCursor, "truncated cursor key")
	}
	pos += n
	key := string(data[pos : pos+int(klen)])
	pos += int(klen)
	flags := data[pos]
	side := Side(int8(data[pos+1]))
	pos += 2
	if side != SideLeft && side != SideMiddle && side != SideRight {
		return Cursor{}, newErr(ErrCursor, "invalid cursor side %d", side)
	}
	cur := Cursor{TextKey: key, HasID: flags&1 != 0, Side: side}
	if cur.HasID {
		peer, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return Cursor{}, newErr(ErrCursor, "truncated cursor peer")
		}
		pos += n
		ctr, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return Cursor{}, newErr(ErrCursor, "truncated cursor counter")
		}
		pos += n
		cur.ID = OpID{Peer: PeerID(peer), Counter: Counter(ctr)}
	}
	if pos != len(data) {
		return Cursor{}, newErr(ErrCursor, "trailing bytes in cursor")
	}
	return cur, nil
}

// EncodeBase64 encodes Cursor as standard base64.
func (c Cursor) EncodeBase64() string {
	return base64.StdEncoding.EncodeToString(c.Encode())
}

// DecodeCursorBase64 decodes a base64-encoded Cursor.
func DecodeCursorBase64(encoded string) (Cursor, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return Cursor{}, newErr(ErrCursor, "decode cursor base64: %v", err)
	}
	return DecodeCursor(raw)
}

// CursorPos is the resolved visible Unicode rune position of a Cursor.
type CursorPos struct {
	Pos    int
	Update *Cursor
}

// TextRangeAnchor holds base64-encoded persistent start/end Cursors on a text key.
type TextRangeAnchor struct {
	TextKey     string `json:"textKey"`
	StartCursor string `json:"startCursor"`
	EndCursor   string `json:"endCursor"`
}

// ResolvedRange holds resolved Unicode rune offsets [Start, End) and refreshed cursors.
type ResolvedRange struct {
	Start       int    `json:"start"`
	End         int    `json:"end"`
	StartCursor string `json:"startCursor"`
	EndCursor   string `json:"endCursor"`
}

// SuggestionSpan represents a suggestion over a text container for coalescing.
type SuggestionSpan struct {
	ID          string  `json:"id"`
	Origin      string  `json:"origin"`
	TextKey     string  `json:"textKey"`
	Start       int     `json:"start"`
	End         int     `json:"end"`
	Replacement string  `json:"replacement"`
	CursorStart *string `json:"cursorStart,omitempty"`
	CursorEnd   *string `json:"cursorEnd,omitempty"`
}

// CoalesceSuggestions folds adjacent or overlapping suggestions from the same
// (Origin, TextKey) into a single suggestion while leaving disjoint ranges and
// other origins intact, preserving original appearance order.
func CoalesceSuggestions(items []SuggestionSpan) []SuggestionSpan {
	if len(items) <= 1 {
		return append([]SuggestionSpan(nil), items...)
	}
	type groupKey struct {
		origin  string
		textKey string
	}
	type indexedSpan struct {
		order int
		span  SuggestionSpan
	}
	groups := make(map[groupKey][]indexedSpan)
	groupKeys := make([]groupKey, 0)
	for i, item := range items {
		k := groupKey{origin: item.Origin, textKey: item.TextKey}
		if _, ok := groups[k]; !ok {
			groupKeys = append(groupKeys, k)
		}
		groups[k] = append(groups[k], indexedSpan{order: i, span: item})
	}
	var merged []indexedSpan
	for _, k := range groupKeys {
		group := groups[k]
		sort.Slice(group, func(i, j int) bool {
			if group[i].span.Start != group[j].span.Start {
				return group[i].span.Start < group[j].span.Start
			}
			if group[i].span.End != group[j].span.End {
				return group[i].span.End < group[j].span.End
			}
			return group[i].order < group[j].order
		})
		cur := group[0]
		for _, next := range group[1:] {
			if next.span.Start <= cur.span.End {
				if next.order < cur.order {
					cur.order = next.order
				}
				if next.span.End >= cur.span.End {
					cur.span.End = next.span.End
					if next.span.CursorEnd != nil {
						v := *next.span.CursorEnd
						cur.span.CursorEnd = &v
					}
				}
				if next.span.Replacement != "" {
					cur.span.Replacement += next.span.Replacement
				}
			} else {
				merged = append(merged, cur)
				cur = next
			}
		}
		merged = append(merged, cur)
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].order < merged[j].order
	})
	out := make([]SuggestionSpan, len(merged))
	for i, m := range merged {
		out[i] = m.span
	}
	return out
}

type childSide uint8

const (
	childSideLeft  childSide = 0
	childSideRight childSide = 1
)

// textSpan is an RLE node in the FugueMax tree representing contiguous characters
// [id.Counter .. id.Counter+len(runes)-1] from id.Peer.
type textSpan struct {
	id          OpID
	runes       []rune
	deleted     bool
	parent      OpID
	hasParent   bool // false => parent is virtual ROOT
	side        childSide
	rightOrigin OpID
	hasRightOrg bool // false => rightOrigin is virtual END

	parentSpan    *textSpan // nil => virtual ROOT
	leftChildren  []*textSpan
	rightChildren []*textSpan
}

func (s *textSpan) endCounter() Counter {
	return s.id.Counter + Counter(len(s.runes))
}

// TextInsertOp is the wire/oplog representation of a FugueMax text insert.
type TextInsertOp struct {
	Key         string
	ID          OpID
	Runes       []rune
	Parent      OpID
	HasParent   bool
	Side        childSide
	RightOrigin OpID
	HasRightOrg bool
}

// TextDeleteOp is the wire/oplog representation of a text range deletion
// targeting exact OpID spans.
type TextDeleteOp struct {
	Key    string
	Target OpID
	Len    uint32
}

// TextCRDT implements the FugueMax non-interleaving sequence CRDT with RLE spans.
type TextCRDT struct {
	root   *textSpan
	byPeer map[PeerID][]*textSpan // sorted ascending by id.Counter
	visLen int
}

// NewTextCRDT constructs an empty FugueMax text container.
func NewTextCRDT() *TextCRDT {
	return &TextCRDT{
		root:   &textSpan{},
		byPeer: make(map[PeerID][]*textSpan),
	}
}

// LenUnicode returns the number of visible Unicode code points.
func (t *TextCRDT) LenUnicode() int {
	return t.visLen
}

// String materializes the visible text content.
func (t *TextCRDT) String() string {
	if t.visLen == 0 {
		return ""
	}
	out := make([]rune, 0, t.visLen)
	t.walkSpans(t.root, func(s *textSpan) bool {
		if !s.deleted {
			out = append(out, s.runes...)
		}
		return true
	})
	return string(out)
}

func (t *TextCRDT) walkSpans(node *textSpan, fn func(*textSpan) bool) bool {
	for _, c := range node.leftChildren {
		if !t.walkSpans(c, fn) {
			return false
		}
	}
	if node != t.root {
		if !fn(node) {
			return false
		}
	}
	for _, c := range node.rightChildren {
		if !t.walkSpans(c, fn) {
			return false
		}
	}
	return true
}

// lookupSpan finds the span containing opID and its rune offset inside that span.
func (t *TextCRDT) lookupSpan(id OpID) (*textSpan, int) {
	spans := t.byPeer[id.Peer]
	if len(spans) == 0 {
		return nil, -1
	}
	// Binary search for the rightmost span with span.id.Counter <= id.Counter.
	lo, hi := 0, len(spans)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if spans[mid].id.Counter <= id.Counter {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	idx := lo - 1
	if idx < 0 {
		return nil, -1
	}
	s := spans[idx]
	if id.Counter < s.endCounter() {
		return s, int(id.Counter - s.id.Counter)
	}
	return nil, -1
}

func (t *TextCRDT) indexSpan(s *textSpan) {
	spans := t.byPeer[s.id.Peer]
	idx, _ := slices.BinarySearchFunc(spans, s.id.Counter, func(elem *textSpan, target Counter) int {
		if elem.id.Counter < target {
			return -1
		}
		if elem.id.Counter > target {
			return 1
		}
		return 0
	})
	spans = slices.Insert(spans, idx, s)
	t.byPeer[s.id.Peer] = spans
}

// splitSpan splits s at rune offset k (0 < k < len(s.runes)), returning (left, right).
// The split is 100% isomorphic to 1-rune-per-node FugueMax.
func (t *TextCRDT) splitSpan(s *textSpan, k int) (*textSpan, *textSpan) {
	if k <= 0 || k >= len(s.runes) {
		return s, nil
	}
	rightRunes := make([]rune, len(s.runes)-k)
	copy(rightRunes, s.runes[k:])
	leftRunes := make([]rune, k)
	copy(leftRunes, s.runes[:k])

	right := &textSpan{
		id:            OpID{Peer: s.id.Peer, Counter: s.id.Counter + Counter(k)},
		runes:         rightRunes,
		deleted:       s.deleted,
		parent:        OpID{Peer: s.id.Peer, Counter: s.id.Counter + Counter(k-1)},
		hasParent:     true,
		side:          childSideRight,
		rightOrigin:   s.rightOrigin,
		hasRightOrg:   s.hasRightOrg,
		parentSpan:    s,
		rightChildren: s.rightChildren,
	}
	for _, rc := range right.rightChildren {
		rc.parentSpan = right
	}
	s.runes = leftRunes
	s.rightChildren = []*textSpan{right}
	t.indexSpan(right)
	return s, right
}

// PrepareInsert computes the FugueMax (parent, side, rightOrigin) metadata for
// inserting text at visible rune index pos.
func (t *TextCRDT) PrepareInsert(key string, id OpID, pos int, text string) (TextInsertOp, bool) {
	runes := []rune(text)
	if len(runes) == 0 {
		return TextInsertOp{}, false
	}
	if pos < 0 {
		pos = 0
	}
	if pos > t.visLen {
		pos = t.visLen
	}

	// Find visible left neighbor (at pos-1) and visible right neighbor (at pos).
	var leftSpan *textSpan
	leftOff := -1
	var rightOp OpID
	hasRightOp := false

	seen := 0
	t.walkSpans(t.root, func(s *textSpan) bool {
		if s.deleted {
			return true
		}
		n := len(s.runes)
		if pos > 0 && leftSpan == nil && seen+n >= pos {
			leftSpan = s
			leftOff = pos - 1 - seen
		}
		if pos < t.visLen && !hasRightOp && seen+n > pos {
			off := pos - seen
			rightOp = OpID{Peer: s.id.Peer, Counter: s.id.Counter + Counter(off)}
			hasRightOp = true
			return false
		}
		seen += n
		if leftSpan != nil && pos == t.visLen {
			return false
		}
		return true
	})

	op := TextInsertOp{
		Key:   key,
		ID:    id,
		Runes: runes,
	}

	if leftSpan == nil {
		// Inserting at index 0 (left is virtual ROOT).
		if len(t.root.rightChildren) == 0 {
			op.HasParent = false
			op.Side = childSideRight
			op.RightOrigin = rightOp
			op.HasRightOrg = hasRightOp
		} else {
			// Leftmost descendant of root.rightChildren has no leftChildren.
			u := leftmostDescendant(t.root.rightChildren[0])
			op.HasParent = true
			op.Parent = u.id
			op.Side = childSideLeft
			op.RightOrigin = u.id
			op.HasRightOrg = true
		}
		return op, true
	}

	// leftSpan is non-nil; the left rune is at leftOff inside leftSpan.
	if leftOff < len(leftSpan.runes)-1 {
		// In the 1-rune FugueMax tree, the immediately following rune (leftOff+1)
		// is ALREADY the sole rightChild of leftOff, and has no leftChildren.
		nextID := OpID{Peer: leftSpan.id.Peer, Counter: leftSpan.id.Counter + Counter(leftOff+1)}
		op.HasParent = true
		op.Parent = nextID
		op.Side = childSideLeft
		op.RightOrigin = nextID
		op.HasRightOrg = true
		return op, true
	}

	// leftOff is the last rune of leftSpan.
	if len(leftSpan.rightChildren) == 0 {
		op.HasParent = true
		op.Parent = OpID{Peer: leftSpan.id.Peer, Counter: leftSpan.id.Counter + Counter(leftOff)}
		op.Side = childSideRight
		op.RightOrigin = rightOp
		op.HasRightOrg = hasRightOp
	} else {
		u := leftmostDescendant(leftSpan.rightChildren[0])
		op.HasParent = true
		op.Parent = u.id
		op.Side = childSideLeft
		op.RightOrigin = u.id
		op.HasRightOrg = true
	}
	return op, true
}

func leftmostDescendant(s *textSpan) *textSpan {
	for len(s.leftChildren) > 0 {
		s = s.leftChildren[0]
	}
	return s
}

// ApplyInsert integrates a FugueMax TextInsertOp idempotently into the tree.
func (t *TextCRDT) ApplyInsert(op TextInsertOp) {
	if len(op.Runes) == 0 {
		return
	}
	// Idempotence check: if start OpID already exists, skip.
	if existing, _ := t.lookupSpan(op.ID); existing != nil {
		return
	}

	var parentSpan *textSpan
	if !op.HasParent {
		parentSpan = t.root
	} else {
		pSpan, off := t.lookupSpan(op.Parent)
		if pSpan == nil {
			// Fallback to root if somehow parent is absent (should never happen under causal delivery).
			parentSpan = t.root
		} else {
			if op.Side == childSideLeft {
				if off > 0 {
					_, pSpan = t.splitSpan(pSpan, off)
				}
				parentSpan = pSpan
			} else {
				if off < len(pSpan.runes)-1 {
					pSpan, _ = t.splitSpan(pSpan, off+1)
				}
				parentSpan = pSpan
			}
		}
	}

	// Ensure sideLeft records rightOrigin = parent so RLE splits inside this span
	// preserve exact 1-rune FugueMax rightOrigin semantics.
	rightOrg := op.RightOrigin
	hasRightOrg := op.HasRightOrg
	if op.Side == childSideLeft && op.HasParent {
		rightOrg = op.Parent
		hasRightOrg = true
	}

	runesCopy := make([]rune, len(op.Runes))
	copy(runesCopy, op.Runes)

	span := &textSpan{
		id:          op.ID,
		runes:       runesCopy,
		parent:      op.Parent,
		hasParent:   op.HasParent,
		side:        op.Side,
		rightOrigin: rightOrg,
		hasRightOrg: hasRightOrg,
		parentSpan:  parentSpan,
	}

	if op.Side == childSideLeft {
		parentSpan.leftChildren = t.insertLeftChild(parentSpan.leftChildren, span)
	} else {
		parentSpan.rightChildren = t.insertRightChild(parentSpan.rightChildren, span)
	}

	t.indexSpan(span)
	t.visLen += len(runesCopy)
}

func (t *TextCRDT) insertLeftChild(children []*textSpan, span *textSpan) []*textSpan {
	idx, _ := slices.BinarySearchFunc(children, span, func(a, b *textSpan) int {
		return a.id.Compare(b.id)
	})
	return slices.Insert(children, idx, span)
}

func (t *TextCRDT) insertRightChild(children []*textSpan, span *textSpan) []*textSpan {
	// FugueMax sibling order for rightChildren:
	// 1. Descending order of rightOrigin in the tree (END > any real node).
	// 2. Ascending OpID tie-breaker.
	idx := 0
	for idx < len(children) {
		if t.compareRightSiblings(children[idx], span) < 0 {
			idx++
		} else {
			break
		}
	}
	return slices.Insert(children, idx, span)
}

func (t *TextCRDT) compareRightSiblings(a, b *textSpan) int {
	if a == b {
		return 0
	}
	// Compare rightOrigins descending (END is greatest, so END comes FIRST!).
	cmpRO := t.compareRightOrigin(a.hasRightOrg, a.rightOrigin, b.hasRightOrg, b.rightOrigin)
	if cmpRO != 0 {
		// Descending: larger rightOrigin comes earlier (-cmpRO).
		return -cmpRO
	}
	return a.id.Compare(b.id)
}

// compareRightOrigin returns -1 if A is strictly left of B, +1 if strictly right, 0 if equal.
// END (has == false) is strictly greater than any real node.
func (t *TextCRDT) compareRightOrigin(hasA bool, idA OpID, hasB bool, idB OpID) int {
	if !hasA && !hasB {
		return 0
	}
	if !hasA {
		return 1 // END > any real node
	}
	if !hasB {
		return -1
	}
	if idA == idB {
		return 0
	}
	return t.compareOpPos(idA, idB)
}

// compareOpPos compares the full-tree in-order position of two existing OpIDs.
func (t *TextCRDT) compareOpPos(idA, idB OpID) int {
	spanA, offA := t.lookupSpan(idA)
	spanB, offB := t.lookupSpan(idB)
	if spanA == nil && spanB == nil {
		return idA.Compare(idB)
	}
	if spanA == nil {
		return -1
	}
	if spanB == nil {
		return 1
	}
	if spanA == spanB {
		if offA < offB {
			return -1
		}
		if offA > offB {
			return 1
		}
		return 0
	}
	return t.compareSpans(spanA, spanB)
}

func spanAncestors(s *textSpan) []*textSpan {
	var path []*textSpan
	for cur := s; cur != nil; cur = cur.parentSpan {
		path = append(path, cur)
	}
	slices.Reverse(path) // root first, s last
	return path
}

func (t *TextCRDT) compareSpans(a, b *textSpan) int {
	if a == b {
		return 0
	}
	pathA := spanAncestors(a)
	pathB := spanAncestors(b)
	common := 0
	for common < len(pathA) && common < len(pathB) && pathA[common] == pathB[common] {
		common++
	}
	// One is ancestor of the other.
	if common == len(pathA) {
		childB := pathB[common]
		if childB.side == childSideLeft {
			return 1 // B is in A's left subtree => B < A
		}
		return -1 // B is in A's right subtree => A < B
	}
	if common == len(pathB) {
		childA := pathA[common]
		if childA.side == childSideLeft {
			return -1 // A is in B's left subtree => A < B
		}
		return 1 // A is in B's right subtree => B < A
	}
	// Diverging children under LCA.
	childA := pathA[common]
	childB := pathB[common]
	if childA.side != childB.side {
		if childA.side == childSideLeft {
			return -1
		}
		return 1
	}
	if childA.side == childSideLeft {
		return childA.id.Compare(childB.id)
	}
	return t.compareRightSiblings(childA, childB)
}

// PrepareDelete computes the exact OpID spans covering visible range [pos, pos+delLen).
func (t *TextCRDT) PrepareDelete(key string, pos, delLen int) []TextDeleteOp {
	if pos < 0 {
		pos = 0
	}
	if delLen <= 0 || pos >= t.visLen {
		return nil
	}
	if pos+delLen > t.visLen {
		delLen = t.visLen - pos
	}

	var ops []TextDeleteOp
	seen := 0
	rem := delLen
	t.walkSpans(t.root, func(s *textSpan) bool {
		if s.deleted {
			return true
		}
		n := len(s.runes)
		if seen+n <= pos {
			seen += n
			return true
		}
		startOff := 0
		if pos > seen {
			startOff = pos - seen
		}
		take := min(n-startOff, rem)
		target := OpID{Peer: s.id.Peer, Counter: s.id.Counter + Counter(startOff)}
		// Coalesce contiguous OpID deletes from the same peer.
		if len(ops) > 0 {
			last := &ops[len(ops)-1]
			if last.Target.Peer == target.Peer && last.Target.Counter+Counter(last.Len) == target.Counter {
				last.Len += uint32(take)
			} else {
				ops = append(ops, TextDeleteOp{Key: key, Target: target, Len: uint32(take)})
			}
		} else {
			ops = append(ops, TextDeleteOp{Key: key, Target: target, Len: uint32(take)})
		}
		seen += n
		rem -= take
		return rem > 0
	})
	return ops
}

// ApplyDelete marks the OpID range [op.Target, op.Target+op.Len) as tombstones,
// splitting spans as needed. Idempotent.
func (t *TextCRDT) ApplyDelete(op TextDeleteOp) {
	if op.Len == 0 {
		return
	}
	cur := op.Target
	rem := op.Len
	for rem > 0 {
		s, off := t.lookupSpan(cur)
		if s == nil {
			// Advance to next known span for this peer if any.
			spans := t.byPeer[cur.Peer]
			advanced := false
			for _, candidate := range spans {
				if candidate.id.Counter > cur.Counter && candidate.id.Counter < cur.Counter+Counter(rem) {
					skip := uint32(candidate.id.Counter - cur.Counter)
					cur.Counter += Counter(skip)
					rem -= skip
					advanced = true
					break
				}
			}
			if !advanced {
				break
			}
			continue
		}
		avail := uint32(len(s.runes) - off)
		take := min(rem, avail)
		if !s.deleted {
			targetSpan := s
			if off > 0 {
				_, targetSpan = t.splitSpan(targetSpan, off)
			}
			if int(take) < len(targetSpan.runes) {
				targetSpan, _ = t.splitSpan(targetSpan, int(take))
			}
			targetSpan.deleted = true
			t.visLen -= len(targetSpan.runes)
		}
		cur.Counter += Counter(take)
		rem -= take
	}
}

// GetCursor anchors a persistent Cursor at visible rune offset pos with side.
func (t *TextCRDT) GetCursor(key string, pos int, side Side) Cursor {
	if pos < 0 {
		pos = 0
	}
	if pos >= t.visLen || t.visLen == 0 {
		if side == SideLeft && pos == 0 && t.visLen == 0 {
			return Cursor{TextKey: key, HasID: false, Side: SideLeft}
		}
		return Cursor{TextKey: key, HasID: false, Side: SideRight}
	}
	var target OpID
	found := false
	seen := 0
	t.walkSpans(t.root, func(s *textSpan) bool {
		if s.deleted {
			return true
		}
		n := len(s.runes)
		if seen+n > pos {
			target = OpID{Peer: s.id.Peer, Counter: s.id.Counter + Counter(pos-seen)}
			found = true
			return false
		}
		seen += n
		return true
	})
	if !found {
		return Cursor{TextKey: key, HasID: false, Side: SideRight}
	}
	return Cursor{TextKey: key, HasID: true, ID: target, Side: side}
}

// ResolveCursor resolves a persistent Cursor to its current visible rune index.
func (t *TextCRDT) ResolveCursor(c Cursor) (CursorPos, error) {
	if !c.HasID {
		if c.Side == SideLeft {
			return CursorPos{Pos: 0}, nil
		}
		return CursorPos{Pos: t.visLen}, nil
	}
	targetSpan, targetOff := t.lookupSpan(c.ID)
	if targetSpan == nil {
		return CursorPos{}, newErr(ErrCursor, "cursor target %s not found in text %q", c.ID.String(), c.TextKey)
	}

	visBefore := 0
	found := false
	t.walkSpans(t.root, func(s *textSpan) bool {
		if s == targetSpan {
			if !s.deleted {
				visBefore += targetOff
			}
			found = true
			return false
		}
		if !s.deleted {
			visBefore += len(s.runes)
		}
		return true
	})
	if !found {
		return CursorPos{}, newErr(ErrCursor, "cursor target %s unreachable in text %q", c.ID.String(), c.TextKey)
	}
	if !targetSpan.deleted {
		return CursorPos{Pos: visBefore, Update: nil}, nil
	}
	// Character was deleted: re-anchor cursor to current visible position.
	updated := t.GetCursor(c.TextKey, visBefore, c.Side)
	return CursorPos{Pos: visBefore, Update: &updated}, nil
}

// LiveOpRanges returns all currently alive sub-ranges within [startID, startID+length).
func (t *TextCRDT) LiveOpRanges(startID OpID, length uint32) []TextDeleteOp {
	var out []TextDeleteOp
	cur := startID
	rem := length
	for rem > 0 {
		s, off := t.lookupSpan(cur)
		if s == nil {
			break
		}
		avail := uint32(len(s.runes) - off)
		take := min(rem, avail)
		if !s.deleted {
			out = append(out, TextDeleteOp{Target: cur, Len: take})
		}
		cur.Counter += Counter(take)
		rem -= take
	}
	return out
}

// DeletedRunesAt resolves the original runes and current visible position of a
// deleted OpID range [startID, startID+length) (only including runes that are
// still tombstones).
func (t *TextCRDT) DeletedRunesAt(startID OpID, length uint32) (visPos int, runes []rune, ok bool) {
	firstSpan, firstOff := t.lookupSpan(startID)
	if firstSpan == nil {
		return 0, nil, false
	}
	cur := startID
	rem := length
	for rem > 0 {
		s, off := t.lookupSpan(cur)
		if s == nil {
			break
		}
		avail := uint32(len(s.runes) - off)
		take := min(rem, avail)
		if s.deleted {
			runes = append(runes, s.runes[off:off+int(take)]...)
		}
		cur.Counter += Counter(take)
		rem -= take
	}
	if len(runes) == 0 {
		return 0, nil, false
	}
	// Compute visible position right before startID.
	vis := 0
	t.walkSpans(t.root, func(s *textSpan) bool {
		if s == firstSpan {
			if !s.deleted {
				vis += firstOff
			}
			return false
		}
		if !s.deleted {
			vis += len(s.runes)
		}
		return true
	})
	return vis, runes, true
}

// shallowTextSpan captures one FugueMax span for shallow snapshot serialization.
type shallowTextSpan struct {
	id          OpID
	runes       []rune
	deleted     bool
	parent      OpID
	hasParent   bool
	side        childSide
	rightOrigin OpID
	hasRightOrg bool
}

// exportShallowSpans exports spans in topological (parent & rightOrigin before
// dependent) order so they can be re-integrated directly into a fresh TextCRDT
// with exact FugueMax sibling order & IDs.
func (t *TextCRDT) exportShallowSpans() []shallowTextSpan {
	var out []shallowTextSpan
	queue := make([]*textSpan, 0, len(t.root.leftChildren)+len(t.root.rightChildren))
	queue = append(queue, t.root.leftChildren...)
	queue = append(queue, t.root.rightChildren...)
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		out = append(out, shallowTextSpan{
			id:          s.id,
			runes:       append([]rune(nil), s.runes...),
			deleted:     s.deleted,
			parent:      s.parent,
			hasParent:   s.hasParent,
			side:        s.side,
			rightOrigin: s.rightOrigin,
			hasRightOrg: s.hasRightOrg,
		})
		queue = append(queue, s.leftChildren...)
		queue = append(queue, s.rightChildren...)
	}
	return topoSortShallowSpans(out)
}

// topoSortShallowSpans orders spans so that every span's parent AND rightOrigin
// (when present in spans) appear before it. In FugueMax both parent and
// rightOrigin strictly predate span creation, so the dependency graph is a DAG.
func topoSortShallowSpans(spans []shallowTextSpan) []shallowTextSpan {
	n := len(spans)
	if n <= 1 {
		return spans
	}

	type peerEntry struct {
		start Counter
		end   Counter
		idx   int
	}
	byPeer := make(map[PeerID][]peerEntry)
	for i, sp := range spans {
		byPeer[sp.id.Peer] = append(byPeer[sp.id.Peer], peerEntry{
			start: sp.id.Counter,
			end:   sp.id.Counter + Counter(len(sp.runes)),
			idx:   i,
		})
	}
	for p := range byPeer {
		slices.SortFunc(byPeer[p], func(a, b peerEntry) int {
			if a.start < b.start {
				return -1
			}
			if a.start > b.start {
				return 1
			}
			return 0
		})
	}

	findSpan := func(id OpID) int {
		entries := byPeer[id.Peer]
		if len(entries) == 0 {
			return -1
		}
		lo, hi := 0, len(entries)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if entries[mid].start <= id.Counter {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		k := lo - 1
		if k < 0 {
			return -1
		}
		if id.Counter < entries[k].end {
			return entries[k].idx
		}
		return -1
	}

	inDeg := make([]int, n)
	dependents := make([][]int, n)
	for i, sp := range spans {
		pIdx := -1
		if sp.hasParent {
			pIdx = findSpan(sp.parent)
			if pIdx >= 0 && pIdx != i {
				inDeg[i]++
				dependents[pIdx] = append(dependents[pIdx], i)
			}
		}
		if sp.hasRightOrg {
			rIdx := findSpan(sp.rightOrigin)
			if rIdx >= 0 && rIdx != i && rIdx != pIdx {
				inDeg[i]++
				dependents[rIdx] = append(dependents[rIdx], i)
			}
		}
	}

	ready := make([]int, 0, n)
	for i := range n {
		if inDeg[i] == 0 {
			ready = append(ready, i)
		}
	}

	ordered := make([]shallowTextSpan, 0, n)
	emitted := make([]bool, n)
	for head := 0; head < len(ready); head++ {
		u := ready[head]
		emitted[u] = true
		ordered = append(ordered, spans[u])
		for _, v := range dependents[u] {
			inDeg[v]--
			if inDeg[v] == 0 {
				ready = append(ready, v)
			}
		}
	}
	if len(ordered) < n {
		for i := range n {
			if !emitted[i] {
				ordered = append(ordered, spans[i])
			}
		}
	}
	return ordered
}

func (t *TextCRDT) importShallowSpans(spans []shallowTextSpan) {
	ordered := topoSortShallowSpans(spans)
	for _, sp := range ordered {
		t.ApplyInsert(TextInsertOp{
			ID:          sp.id,
			Runes:       sp.runes,
			Parent:      sp.parent,
			HasParent:   sp.hasParent,
			Side:        sp.side,
			RightOrigin: sp.rightOrigin,
			HasRightOrg: sp.hasRightOrg,
		})
		if sp.deleted {
			t.ApplyDelete(TextDeleteOp{Target: sp.id, Len: uint32(len(sp.runes))})
		}
	}
}

// computeMinimalRuneDiff computes a compact splice (start, delLen, insert)
// transforming oldText into newText using common prefix/suffix trimming.
func computeMinimalRuneDiff(oldText, newText string) (start, delLen int, insert string) {
	a := []rune(oldText)
	b := []rune(newText)
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	delLen = len(a) - prefix - suffix
	insRunes := b[prefix : len(b)-suffix]
	return prefix, delLen, string(insRunes)
}
