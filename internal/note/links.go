package note

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ExtractMarkdownLinks extracts `[[note:<id>]]`, `[[issue:<id>]]`, `![[...]]`, and standalone `#<num>`
// references from Markdown / plain text outside fenced and inline code.
func ExtractMarkdownLinks(text string) []protocol.NoteLinkRef {
	var raw []protocol.NoteLinkRef
	trimCodeAndExtract(text, &raw)
	return DedupLinks(raw)
}

func trimCodeAndExtract(text string, out *[]protocol.NoteLinkRef) {
	inFence := false
	for rawLine := range strings.SplitSeq(text, "\n") {
		rawLine = strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimLeft(rawLine, " \t")
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		cleaned := stripInlineCode(rawLine)
		extractLineLinks(cleaned, out)
	}
}

func stripInlineCode(line string) string {
	var b strings.Builder
	b.Grow(len(line))
	inCode := false
	for _, r := range line {
		if r == '`' {
			inCode = !inCode
			b.WriteByte(' ')
			continue
		}
		if !inCode {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func extractLineLinks(line string, out *[]protocol.NoteLinkRef) {
	i := 0
	for i < len(line) {
		isEmbed := false
		bracketStart := -1
		if strings.HasPrefix(line[i:], "![[") {
			isEmbed = true
			bracketStart = i + 3
		} else if strings.HasPrefix(line[i:], "[[") {
			bracketStart = i + 2
		}

		if bracketStart >= 0 {
			if relEnd := strings.Index(line[bracketStart:], "]]"); relEnd >= 0 {
				inner := line[bracketStart : bracketStart+relEnd]
				rel := protocol.RelationKindLink
				if isEmbed {
					rel = protocol.RelationKindEmbed
				}
				if link, ok := parseWikilinkInner(inner, rel); ok {
					*out = append(*out, link)
				}
				i = bracketStart + relEnd + 2
				continue
			}
		}

		if line[i] == '#' {
			prevOK := i == 0
			if !prevOK {
				switch line[i-1] {
				case ' ', '\t', '(', '[', ',', ':', ';':
					prevOK = true
				}
			}
			if prevOK {
				j := i + 1
				for j < len(line) && line[j] >= '0' && line[j] <= '9' {
					j++
				}
				nextOK := j == len(line) || !isASCIIAlnum(line[j])
				if j > i+1 && nextOK {
					digits := line[i+1 : j]
					*out = append(*out, protocol.NoteLinkRef{
						Kind:     protocol.EntityKindIssue,
						ID:       digits,
						Relation: protocol.RelationKindLink,
					})
					i = j
					continue
				}
			}
		}

		_, size := utf8.DecodeRuneInString(line[i:])
		if size <= 0 {
			size = 1
		}
		i += size
	}
}

func isASCIIAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func parseWikilinkInner(inner string, relation protocol.RelationKind) (protocol.NoteLinkRef, bool) {
	targetRaw := strings.TrimSpace(inner)
	var alias *string
	if left, right, ok := strings.Cut(inner, "|"); ok {
		targetRaw = strings.TrimSpace(left)
		if t := strings.TrimSpace(right); t != "" {
			alias = &t
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "note:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{Kind: protocol.EntityKindNote, ID: id, Relation: relation, Title: alias}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "issue:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			id = strings.TrimLeft(id, "#")
			return protocol.NoteLinkRef{Kind: protocol.EntityKindIssue, ID: id, Relation: relation, Title: alias}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "channel:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{Kind: protocol.EntityKindChannel, ID: id, Relation: relation, Title: alias}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "project:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{Kind: protocol.EntityKindProject, ID: id, Relation: relation, Title: alias}, true
		}
	}
	return protocol.NoteLinkRef{}, false
}

// DedupLinks deduplicates extracted links while promoting Link to Embed if the same (kind, id) appears as both.
func DedupLinks(items []protocol.NoteLinkRef) []protocol.NoteLinkRef {
	type linkKey struct {
		kind protocol.EntityKind
		id   string
	}
	idxByKey := make(map[linkKey]int, len(items))
	out := make([]protocol.NoteLinkRef, 0, len(items))
	for _, item := range items {
		k := linkKey{kind: item.Kind, id: item.ID}
		if idx, exists := idxByKey[k]; exists {
			if item.Relation == protocol.RelationKindEmbed {
				out[idx].Relation = protocol.RelationKindEmbed
			}
			if out[idx].Title == nil && item.Title != nil {
				out[idx].Title = item.Title
			}
		} else {
			idxByKey[k] = len(out)
			out = append(out, item)
		}
	}
	return out
}

// WikilinkSegments cuts text at its wikilinks (`[[target|alias]]` and `![[...]]`), preserving
// fenced and inline code untouched so joining Text/Raw returns the original text verbatim.
func WikilinkSegments(text string) []protocol.WikiSegment {
	var out []protocol.WikiSegment
	var plain strings.Builder
	inFence := false

	// Split inclusive of '\n'
	pos := 0
	for pos < len(text) {
		var line string
		if nl := strings.IndexByte(text[pos:], '\n'); nl >= 0 {
			line = text[pos : pos+nl+1]
			pos += nl + 1
		} else {
			line = text[pos:]
			pos = len(text)
		}

		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			plain.WriteString(line)
			continue
		}
		if inFence || !strings.Contains(line, "[[") {
			plain.WriteString(line)
			continue
		}

		rest := line
		for len(rest) > 0 {
			codeIdx := strings.IndexByte(rest, '`')
			wikiIdx := strings.Index(rest, "[[")
			if codeIdx >= 0 && (wikiIdx < 0 || codeIdx < wikiIdx) {
				after := rest[codeIdx+1:]
				end := len(rest)
				if closeTick := strings.IndexByte(after, '`'); closeTick >= 0 {
					end = codeIdx + 1 + closeTick + 1
				}
				plain.WriteString(rest[:end])
				rest = rest[end:]
				continue
			}
			if wikiIdx >= 0 {
				embed := wikiIdx > 0 && rest[wikiIdx-1] == '!'
				start := wikiIdx
				if embed {
					start = wikiIdx - 1
				}
				closeIdx := strings.Index(rest[wikiIdx+2:], "]]")
				if closeIdx < 0 {
					plain.WriteString(rest)
					break
				}
				inner := rest[wikiIdx+2 : wikiIdx+2+closeIdx]
				if strings.ContainsRune(inner, '\n') || strings.Contains(inner, "[[") {
					plain.WriteString(rest[:wikiIdx+2])
					rest = rest[wikiIdx+2:]
					continue
				}
				plain.WriteString(rest[:start])
				if plain.Len() > 0 {
					out = append(out, protocol.WikiSegment{
						Kind: protocol.WikiSegmentKindText,
						Text: plain.String(),
					})
					plain.Reset()
				}
				target := strings.TrimSpace(inner)
				var alias *string
				if left, right, ok := strings.Cut(inner, "|"); ok {
					target = strings.TrimSpace(left)
					if t := strings.TrimSpace(right); t != "" {
						alias = &t
					}
				}
				rel := protocol.RelationKindLink
				if embed {
					rel = protocol.RelationKindEmbed
				}
				var linkPtr *protocol.NoteLinkRef
				if l, ok := parseWikilinkInner(inner, rel); ok {
					linkPtr = &l
				}
				end := wikiIdx + 2 + closeIdx + 2
				out = append(out, protocol.WikiSegment{
					Kind: protocol.WikiSegmentKindWiki,
					Wiki: &protocol.WikiSegmentWiki{
						Raw:    rest[start:end],
						Target: target,
						Alias:  alias,
						Embed:  embed,
						Link:   linkPtr,
					},
				})
				rest = rest[end:]
				continue
			}
			plain.WriteString(rest)
			break
		}
	}
	if plain.Len() > 0 {
		out = append(out, protocol.WikiSegment{
			Kind: protocol.WikiSegmentKindText,
			Text: plain.String(),
		})
	}
	return out
}

// CanonicalLink enforces subject-object direction locks, self-link rejection, agent governance,
// and symmetric canonicalization (`min(A, B) -> max(A, B)`).
type CanonicalLink struct {
	Source    protocol.EntityRef
	Kind      protocol.RelationKind
	Target    protocol.EntityRef
	Origin    protocol.LinkOrigin
	Reason    *string
	CreatedBy string
	CreatedAt int64
}

// NormalizeEntityPair returns (a, b) ordered lexicographically by (Kind, ID).
func NormalizeEntityPair(a, b protocol.EntityRef) (protocol.EntityRef, protocol.EntityRef) {
	if a.Kind < b.Kind || (a.Kind == b.Kind && a.ID <= b.ID) {
		return a, b
	}
	return b, a
}

// RejectHardBlockerRelationName rejects agent-inferred hard blocker relation names.
func RejectHardBlockerRelationName(rawKind string) error {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(rawKind)), "-", "_")
	switch norm {
	case "blocked_by", "blockedby", "blocks", "blocker", "parent", "child":
		return invalidInputErr(fmt.Sprintf("agent discovery cannot infer hard blocker relation %q", strings.TrimSpace(rawKind)), nil)
	default:
		return nil
	}
}

func cleanEntityRef(ref protocol.EntityRef, side string) (protocol.EntityRef, error) {
	trimmed := strings.TrimSpace(ref.ID)
	if trimmed == "" {
		return protocol.EntityRef{}, invalidInputErr(fmt.Sprintf("%s %s id must not be empty", side, ref.Kind), nil)
	}
	return protocol.EntityRef{Kind: ref.Kind, ID: trimmed}, nil
}

func validateLinkDirection(source protocol.EntityKind, kind protocol.RelationKind, target protocol.EntityKind) error {
	ok := false
	switch kind {
	case protocol.RelationKindPrimaryThread:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindChannel
	case protocol.RelationKindDiscusses:
		ok = source == protocol.EntityKindChannel && target == protocol.EntityKindIssue
	case protocol.RelationKindMentions:
		ok = source == protocol.EntityKindMessage
	case protocol.RelationKindPrimaryProject, protocol.RelationKindInProject:
		ok = (source == protocol.EntityKindIssue || source == protocol.EntityKindChannel || source == protocol.EntityKindNote) &&
			target == protocol.EntityKindProject
	case protocol.RelationKindDuplicate:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindIssue
	case protocol.RelationKindRelated:
		ok = true
	case protocol.RelationKindLink, protocol.RelationKindEmbed:
		ok = source == protocol.EntityKindNote || source == protocol.EntityKindIssue ||
			source == protocol.EntityKindChannel || source == protocol.EntityKindMessage
	}
	if !ok {
		return invalidInputErr(fmt.Sprintf("invalid relation direction %s --[%s]--> %s", source, kind, target), nil)
	}
	return nil
}

// NewCanonicalLink validates direction, self-links, agent governance, and symmetric ordering.
func NewCanonicalLink(
	source protocol.EntityRef,
	kind protocol.RelationKind,
	target protocol.EntityRef,
	origin protocol.LinkOrigin,
	reason *string,
	createdBy string,
	createdAt int64,
) (CanonicalLink, error) {
	src, err := cleanEntityRef(source, "source")
	if err != nil {
		return CanonicalLink{}, err
	}
	dst, err := cleanEntityRef(target, "target")
	if err != nil {
		return CanonicalLink{}, err
	}
	if src == dst {
		return CanonicalLink{}, invalidInputErr(fmt.Sprintf("entity cannot link to itself (%s:%s)", src.Kind, src.ID), nil)
	}
	if err := validateLinkDirection(src.Kind, kind, dst.Kind); err != nil {
		return CanonicalLink{}, err
	}
	var cleanReason *string
	if reason != nil {
		if t := strings.TrimSpace(*reason); t != "" {
			cleanReason = &t
		}
	}
	if origin == protocol.LinkOriginAgent {
		if kind.IsSystemSlot() {
			return CanonicalLink{}, invalidInputErr(fmt.Sprintf("agent discovery cannot bind internal slot relation %s", kind), nil)
		}
		if cleanReason == nil {
			return CanonicalLink{}, invalidInputErr(fmt.Sprintf("agent-discovered %s link requires a non-empty reason", kind), nil)
		}
	}
	if kind.IsSymmetric() {
		src, dst = NormalizeEntityPair(src, dst)
	}
	return CanonicalLink{
		Source:    src,
		Kind:      kind,
		Target:    dst,
		Origin:    origin,
		Reason:    cleanReason,
		CreatedBy: createdBy,
		CreatedAt: createdAt,
	}, nil
}
