package crdt

import (
	"encoding/base64"
	"encoding/binary"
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
