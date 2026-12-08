package core

import (
	"encoding/json"
	"regexp"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

var compareFenceOpenRe = regexp.MustCompile("^[ \t]{0,3}(`{3,}|~{3,})([^\n]*)$")

// ParseCompareSpec parses and validates raw JSON from a fenced `compare` block.
func ParseCompareSpec(raw string) (protocol.CompareSpec, bool) {
	return protocol.ParseCompareSpec(raw)
}

func isCompareClosingFence(line string, markerChar byte, minLen int) bool {
	i := 0
	for leading := 0; i < len(line) && leading < 3 && (line[i] == ' ' || line[i] == '\t'); leading++ {
		i++
	}
	trimmed := strings.TrimRight(line[i:], " \t")
	if len(trimmed) < minLen {
		return false
	}
	for j := 0; j < len(trimmed); j++ {
		if trimmed[j] != markerChar {
			return false
		}
	}
	return true
}

func isSpacesOrTabs(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' {
			return false
		}
	}
	return true
}

func stripOuterBlankLines(text string) string {
	s := text
	for {
		nl := strings.IndexByte(s, '\n')
		if nl < 0 || !isSpacesOrTabs(s[:nl]) {
			break
		}
		s = s[nl+1:]
	}
	for {
		nl := strings.LastIndexByte(s, '\n')
		if nl < 0 || !isSpacesOrTabs(s[nl+1:]) {
			break
		}
		s = s[:nl]
	}
	return s
}

func appendCompareMarkdown(out *[]protocol.CompareMarkdownSegment, text string) {
	normalized := stripOuterBlankLines(text)
	if strings.TrimSpace(normalized) == "" {
		return
	}
	if n := len(*out); n > 0 && (*out)[n-1].Kind == protocol.CompareMarkdownSegmentKindMarkdown {
		(*out)[n-1].Text += "\n" + normalized
	} else {
		*out = append(*out, protocol.CompareMarkdownSegment{
			Kind: protocol.CompareMarkdownSegmentKindMarkdown,
			Text: normalized,
		})
	}
}

// ParseCompareMarkdown splits Markdown text around valid fenced ```compare blocks.
// Unclosed blocks (e.g. while streaming) and malformed JSON blocks remain plain Markdown code fences.
func ParseCompareMarkdown(text string) []protocol.CompareMarkdownSegment {
	if text == "" {
		return []protocol.CompareMarkdownSegment{}
	}
	if !strings.Contains(text, "compare") {
		return []protocol.CompareMarkdownSegment{{
			Kind: protocol.CompareMarkdownSegmentKindMarkdown,
			Text: text,
		}}
	}

	rawLines := strings.Split(text, "\n")
	lines := make([]string, len(rawLines))
	for i, l := range rawLines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}

	var segments []protocol.CompareMarkdownSegment
	var mdLines []string

	var fenceChar byte
	fenceLen := 0
	fenceIsCompare := false
	var compareRawLines []string
	var compareBodyLines []string

	flushMarkdown := func() {
		if len(mdLines) == 0 {
			return
		}
		appendCompareMarkdown(&segments, strings.Join(mdLines, "\n"))
		mdLines = mdLines[:0]
	}

	for _, line := range lines {
		if fenceChar != 0 {
			if isCompareClosingFence(line, fenceChar, fenceLen) {
				if fenceIsCompare {
					body := strings.Join(compareBodyLines, "\n")
					if spec, ok := protocol.ParseCompareSpec(body); ok {
						flushMarkdown()
						s := spec
						segments = append(segments, protocol.CompareMarkdownSegment{
							Kind: protocol.CompareMarkdownSegmentKindCompare,
							Raw:  body,
							Spec: &s,
						})
					} else {
						mdLines = append(mdLines, compareRawLines...)
						mdLines = append(mdLines, line)
					}
					compareRawLines = compareRawLines[:0]
					compareBodyLines = compareBodyLines[:0]
				} else {
					mdLines = append(mdLines, line)
				}
				fenceChar = 0
				fenceLen = 0
				fenceIsCompare = false
				continue
			}

			if fenceIsCompare {
				compareRawLines = append(compareRawLines, line)
				compareBodyLines = append(compareBodyLines, line)
			} else {
				mdLines = append(mdLines, line)
			}
			continue
		}

		if cap := compareFenceOpenRe.FindStringSubmatch(line); cap != nil {
			marker := cap[1]
			info := strings.TrimSpace(cap[2])
			fenceChar = marker[0]
			fenceLen = len(marker)
			if info == "compare" {
				fenceIsCompare = true
				compareRawLines = append(compareRawLines[:0], line)
				compareBodyLines = compareBodyLines[:0]
				continue
			}
			fenceIsCompare = false
			mdLines = append(mdLines, line)
			continue
		}

		mdLines = append(mdLines, line)
	}

	if fenceIsCompare && len(compareRawLines) > 0 {
		mdLines = append(mdLines, compareRawLines...)
	}
	flushMarkdown()
	if segments == nil {
		return []protocol.CompareMarkdownSegment{}
	}
	return segments
}

// SplitMarkdownCompareBlocks is an alias for ParseCompareMarkdown matching Rust naming.
func SplitMarkdownCompareBlocks(text string) []protocol.CompareMarkdownSegment {
	return ParseCompareMarkdown(text)
}

func cleanCompareImage(image *protocol.CompareImage) *protocol.CompareImage {
	if image == nil {
		return nil
	}
	var label *string
	if image.Label != nil {
		if trimmed := strings.TrimSpace(*image.Label); trimmed != "" {
			label = &trimmed
		}
	}
	return &protocol.CompareImage{
		Attachment: image.Attachment,
		Url:        image.Url,
		Label:      label,
	}
}

type formattedCompareSpec struct {
	Title       *string                      `json:"title,omitempty"`
	Before      *protocol.CompareImage       `json:"before,omitempty"`
	After       *protocol.CompareImage       `json:"after,omitempty"`
	Image       *protocol.CompareImage       `json:"image,omitempty"`
	Annotations []protocol.CompareAnnotation `json:"annotations,omitempty"`
}

// FormatCompareBlock serializes a validated CompareSpec into a fenced ```compare Markdown block.
func FormatCompareBlock(spec protocol.CompareSpec) string {
	var title *string
	if spec.Title != nil {
		if trimmed := strings.TrimSpace(*spec.Title); trimmed != "" {
			title = &trimmed
		}
	}
	var annotations []protocol.CompareAnnotation
	if spec.Annotations != nil && len(*spec.Annotations) > 0 {
		annotations = *spec.Annotations
	}
	normalized := formattedCompareSpec{
		Title:       title,
		Before:      cleanCompareImage(spec.Before),
		After:       cleanCompareImage(spec.After),
		Image:       cleanCompareImage(spec.Image),
		Annotations: annotations,
	}
	body, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return "```compare\n{}\n```"
	}
	return "```compare\n" + string(body) + "\n```"
}

// IsDualCompare reports whether spec has both Before and After images for dual comparison.
func IsDualCompare(spec protocol.CompareSpec) bool {
	return spec.Before != nil && spec.After != nil
}

// CardPreview returns the first previewable image for a board card: prefers a valid
// ```compare block image, then the first image/* attachment.
func CardPreview(description string, attachments []protocol.Attachment) *protocol.BoardCardPreview {
	if strings.Contains(description, "compare") {
		for _, seg := range ParseCompareMarkdown(description) {
			if seg.Kind != protocol.CompareMarkdownSegmentKindCompare || seg.Spec == nil {
				continue
			}
			picked := seg.Spec.After
			if picked == nil {
				picked = seg.Spec.Before
			}
			if picked == nil {
				picked = seg.Spec.Image
			}
			if picked == nil {
				continue
			}
			if picked.Attachment != nil && *picked.Attachment != "" {
				id := *picked.Attachment
				return &protocol.BoardCardPreview{
					AttachmentId: &id,
					IsCompare:    true,
				}
			}
			if picked.Url != nil && *picked.Url != "" {
				u := *picked.Url
				return &protocol.BoardCardPreview{
					Url:       &u,
					IsCompare: true,
				}
			}
		}
	}
	for _, att := range attachments {
		if strings.HasPrefix(att.Type, "image/") {
			id := att.Id
			return &protocol.BoardCardPreview{
				AttachmentId: &id,
				IsCompare:    false,
			}
		}
	}
	return nil
}

// CardPreviewOf returns the first previewable image for issue.
func CardPreviewOf(issue protocol.Issue) *protocol.BoardCardPreview {
	return CardPreview(issue.Description, issue.Attachments)
}
