package note

import (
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
