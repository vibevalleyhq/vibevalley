package core

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func trimCodeAndExtractLinks(text string, out *[]protocol.NoteLinkRef) {
	inFence := false
	for _, rawLine := range strings.Split(text, "\n") {
		rawLine = strings.TrimSuffix(rawLine, "\r")
		if strings.HasPrefix(strings.TrimLeftFunc(rawLine, unicode.IsSpace), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		cleaned := stripInlineCodeLinks(rawLine)
		extractLineLinks(cleaned, out)
	}
}

func stripInlineCodeLinks(line string) string {
	var out strings.Builder
	out.Grow(len(line))
	inCode := false
	for _, r := range line {
		if r == '`' {
			inCode = !inCode
			out.WriteByte(' ')
			continue
		}
		if !inCode {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isHashPrefixDelimiter(b byte) bool {
	switch b {
	case ' ', '\t', '(', '[', ',', ':', ';':
		return true
	default:
		return false
	}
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

		// Check standalone `#<digits>` issue numbers at word boundary.
		if line[i] == '#' {
			prevOK := i == 0 || isHashPrefixDelimiter(line[i-1])
			if prevOK {
				j := i + 1
				for j < len(line) && line[j] >= '0' && line[j] <= '9' {
					j++
				}
				nextOK := j == len(line) || !isASCIIAlphaNum(line[j])
				if j > i+1 && nextOK {
					*out = append(*out, protocol.NoteLinkRef{
						Kind:     protocol.EntityKindIssue,
						ID:       line[i+1 : j],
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

func parseWikilinkInner(inner string, relation protocol.RelationKind) (protocol.NoteLinkRef, bool) {
	targetRaw := strings.TrimSpace(inner)
	var alias *string
	if left, right, ok := strings.Cut(inner, "|"); ok {
		targetRaw = strings.TrimSpace(left)
		if r := strings.TrimSpace(right); r != "" {
			alias = &r
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "note:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{
				Kind:     protocol.EntityKindNote,
				ID:       id,
				Relation: relation,
				Title:    alias,
			}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "issue:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{
				Kind:     protocol.EntityKindIssue,
				ID:       strings.TrimLeft(id, "#"),
				Relation: relation,
				Title:    alias,
			}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "channel:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{
				Kind:     protocol.EntityKindChannel,
				ID:       id,
				Relation: relation,
				Title:    alias,
			}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "project:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{
				Kind:     protocol.EntityKindProject,
				ID:       id,
				Relation: relation,
				Title:    alias,
			}, true
		}
	}
	return protocol.NoteLinkRef{}, false
}

type linkDedupKey struct {
	kind protocol.EntityKind
	id   string
}

// DedupLinks deduplicates extracted links while promoting Link to Embed if the same
// (kind, id) appears as both.
func DedupLinks(items []protocol.NoteLinkRef) []protocol.NoteLinkRef {
	indexByKey := make(map[linkDedupKey]int, len(items))
	out := make([]protocol.NoteLinkRef, 0, len(items))
	for _, item := range items {
		key := linkDedupKey{kind: item.Kind, id: item.ID}
		if idx, exists := indexByKey[key]; !exists {
			indexByKey[key] = len(out)
			out = append(out, item)
		} else {
			if item.Relation == protocol.RelationKindEmbed {
				out[idx].Relation = protocol.RelationKindEmbed
			}
			if out[idx].Title == nil && item.Title != nil {
				out[idx].Title = item.Title
			}
		}
	}
	return out
}

// ExtractMarkdownLinks extracts `[[note:<id>]]`, `[[issue:<id>]]`, `![[...]]`, and
// standalone `#<num>` references from Markdown / plain text outside fenced and inline code.
func ExtractMarkdownLinks(text string) []protocol.NoteLinkRef {
	var raw []protocol.NoteLinkRef
	trimCodeAndExtractLinks(text, &raw)
	return DedupLinks(raw)
}

func linksSplitInclusiveNewline(text string) []string {
	if text == "" {
		return nil
	}
	var lines []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			lines = append(lines, text[start:i+1])
			start = i + 1
		}
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// WikilinkSegments cuts text at its wikilinks: `[[target|alias]]` and `![[...]]` become
// WikiSegmentKindWiki, everything else (fenced and inline code included) stays text, so
// joining the segments' Text/Raw gives text back.
func WikilinkSegments(text string) []protocol.WikiSegment {
	var out []protocol.WikiSegment
	var plain strings.Builder
	inFence := false
	for _, line := range linksSplitInclusiveNewline(text) {
		trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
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
		for rest != "" {
			code := strings.IndexByte(rest, '`')
			wiki := strings.Index(rest, "[[")
			if code >= 0 && (wiki < 0 || code < wiki) {
				after := rest[code+1:]
				end := len(rest)
				if e := strings.IndexByte(after, '`'); e >= 0 {
					end = code + 1 + e + 1
				}
				plain.WriteString(rest[:end])
				rest = rest[end:]
				continue
			}
			if wiki >= 0 {
				embed := wiki > 0 && rest[wiki-1] == '!'
				start := wiki
				if embed {
					start = wiki - 1
				}
				closeIdx := strings.Index(rest[wiki+2:], "]]")
				if closeIdx < 0 {
					plain.WriteString(rest)
					break
				}
				inner := rest[wiki+2 : wiki+2+closeIdx]
				if strings.ContainsRune(inner, '\n') || strings.Contains(inner, "[[") {
					plain.WriteString(rest[:wiki+2])
					rest = rest[wiki+2:]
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
					if r := strings.TrimSpace(right); r != "" {
						alias = &r
					}
				}
				end := wiki + 2 + closeIdx + 2
				rel := protocol.RelationKindLink
				if embed {
					rel = protocol.RelationKindEmbed
				}
				var linkPtr *protocol.NoteLinkRef
				if parsed, ok := parseWikilinkInner(inner, rel); ok {
					linkPtr = &parsed
				}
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
	if out == nil {
		return []protocol.WikiSegment{}
	}
	return out
}
