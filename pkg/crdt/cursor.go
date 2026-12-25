package crdt

import (
	"cmp"
	"encoding/base64"
	"encoding/binary"
	"slices"
	"strings"
)

// Side controls how a persistent Cursor attaches to its target character.
type intSide int8

const (
	sideLeft   intSide = -1
	sideMiddle intSide = 0
	sideRight  intSide = 1
)

// Cursor is a persistent, CRDT-anchored position inside a TextCRDT container.
type cursor struct {
	TextKey string
	HasID   bool
	ID      OpID
	Side    intSide
}

// Encode serializes a Cursor to compact binary bytes.
func (c cursor) Encode() []byte {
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
func decodeCursor(data []byte) (cursor, error) {
	if len(data) < 5 || data[0] != 'C' || data[1] != '1' {
		return cursor{}, newErr(errCursor, "invalid cursor header")
	}
	pos := 2
	klen, n := binary.Uvarint(data[pos:])
	if n <= 0 || pos+n+int(klen)+2 > len(data) {
		return cursor{}, newErr(errCursor, "truncated cursor key")
	}
	pos += n
	key := string(data[pos : pos+int(klen)])
	pos += int(klen)
	flags := data[pos]
	side := intSide(int8(data[pos+1]))
	pos += 2
	if side != sideLeft && side != sideMiddle && side != sideRight {
		return cursor{}, newErr(errCursor, "invalid cursor side %d", side)
	}
	cur := cursor{TextKey: key, HasID: flags&1 != 0, Side: side}
	if cur.HasID {
		peer, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return cursor{}, newErr(errCursor, "truncated cursor peer")
		}
		pos += n
		ctr, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return cursor{}, newErr(errCursor, "truncated cursor counter")
		}
		pos += n
		cur.ID = OpID{Peer: PeerID(peer), Counter: Counter(ctr)}
	}
	if pos != len(data) {
		return cursor{}, newErr(errCursor, "trailing bytes in cursor")
	}
	return cur, nil
}

// EncodeBase64 encodes Cursor as standard base64.
func (c cursor) EncodeBase64() string {
	return base64.StdEncoding.EncodeToString(c.Encode())
}

// DecodeCursorBase64 decodes a base64-encoded Cursor.
func decodeCursorBase64(encoded string) (cursor, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return cursor{}, newErr(errCursor, "decode cursor base64: %v", err)
	}
	return decodeCursor(raw)
}

// CursorPos is the resolved visible Unicode rune position of a Cursor.
type cursorPos struct {
	Pos    int
	Update *cursor
}

// SuggestionSpan represents a suggestion over a text container for coalescing.
type suggestionSpan struct {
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
func coalesceSuggestions(items []suggestionSpan) []suggestionSpan {
	if len(items) <= 1 {
		return append([]suggestionSpan(nil), items...)
	}
	type groupKey struct {
		origin  string
		textKey string
	}
	type indexedSpan struct {
		order int
		span  suggestionSpan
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
		slices.SortFunc(group, func(a, b indexedSpan) int {
			return cmp.Or(
				cmp.Compare(a.span.Start, b.span.Start),
				cmp.Compare(a.span.End, b.span.End),
				cmp.Compare(a.order, b.order),
			)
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
	slices.SortFunc(merged, func(a, b indexedSpan) int {
		return cmp.Compare(a.order, b.order)
	})
	out := make([]suggestionSpan, len(merged))
	for i, m := range merged {
		out[i] = m.span
	}
	return out
}

// GetCursor anchors a persistent Cursor at visible rune offset pos with side.
func (t *textCRDT) GetCursor(key string, pos int, side intSide) cursor {
	if pos < 0 {
		pos = 0
	}
	if pos >= t.visLen || t.visLen == 0 {
		if side == sideLeft && pos == 0 && t.visLen == 0 {
			return cursor{TextKey: key, HasID: false, Side: sideLeft}
		}
		return cursor{TextKey: key, HasID: false, Side: sideRight}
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
		return cursor{TextKey: key, HasID: false, Side: sideRight}
	}
	return cursor{TextKey: key, HasID: true, ID: target, Side: side}
}

// ResolveCursor resolves a persistent Cursor to its current visible rune index.
func (t *textCRDT) ResolveCursor(c cursor) (cursorPos, error) {
	if !c.HasID {
		if c.Side == sideLeft {
			return cursorPos{Pos: 0}, nil
		}
		return cursorPos{Pos: t.visLen}, nil
	}
	targetSpan, targetOff := t.lookupSpan(c.ID)
	if targetSpan == nil {
		return cursorPos{}, newErr(errCursor, "cursor target %s not found in text %q", c.ID.String(), c.TextKey)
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
		return cursorPos{}, newErr(errCursor, "cursor target %s unreachable in text %q", c.ID.String(), c.TextKey)
	}
	if !targetSpan.deleted {
		return cursorPos{Pos: visBefore, Update: nil}, nil
	}
	// Character was deleted: re-anchor cursor to current visible position.
	updated := t.GetCursor(c.TextKey, visBefore, c.Side)
	return cursorPos{Pos: visBefore, Update: &updated}, nil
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
