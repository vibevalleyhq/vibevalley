package note

import (
	"fmt"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// DocLinks extracts deduplicated outgoing note/issue/channel/project links from structured doc blocks.
func docLinks(blocks []protocol.DocBlock) []protocol.NoteLinkRef {
	var raw []protocol.NoteLinkRef
	visitBlocks(blocks, func(b *protocol.DocBlock) {
		collectBlockLinks(b, &raw)
	})
	return dedupLinks(raw)
}

// ExtractDocLinks is an alias for DocLinks matching Rust's extract_doc_links.
func extractDocLinks(blocks []protocol.DocBlock) []protocol.NoteLinkRef {
	return docLinks(blocks)
}

func collectBlockLinks(block *protocol.DocBlock, out *[]protocol.NoteLinkRef) {
	switch block.Kind.Type {
	case protocol.BlockKindTypeBaseEmbed:
		if block.Kind.BaseEmbed != nil {
			*out = append(*out, protocol.NoteLinkRef{
				Kind:     protocol.EntityKindNote,
				ID:       string(block.Kind.BaseEmbed.NoteId),
				Relation: protocol.RelationKindEmbed,
			})
		}
	case protocol.BlockKindTypeIssueCard:
		if block.Kind.IssueCard != nil {
			*out = append(*out, protocol.NoteLinkRef{
				Kind:     protocol.EntityKindIssue,
				ID:       string(block.Kind.IssueCard.IssueId),
				Relation: protocol.RelationKindEmbed,
			})
		}
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			*out = append(*out, extractMarkdownLinks(block.Kind.Prose.Text)...)
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			*out = append(*out, extractMarkdownLinks(block.Kind.Heading.Text)...)
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			*out = append(*out, extractMarkdownLinks(block.Kind.Bulleted.Text)...)
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			*out = append(*out, extractMarkdownLinks(block.Kind.Numbered.Text)...)
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			*out = append(*out, extractMarkdownLinks(block.Kind.Todo.Text)...)
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			*out = append(*out, extractMarkdownLinks(block.Kind.Quote.Text)...)
		}
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			*out = append(*out, extractMarkdownLinks(block.Kind.Toggle.Title)...)
		}
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			if block.Kind.Callout.Title != nil {
				*out = append(*out, extractMarkdownLinks(*block.Kind.Callout.Title)...)
			}
			*out = append(*out, extractMarkdownLinks(block.Kind.Callout.Text)...)
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil {
			for _, h := range block.Kind.Table.Headers {
				*out = append(*out, extractMarkdownLinks(h)...)
			}
			for _, row := range block.Kind.Table.Rows {
				for _, cell := range row {
					*out = append(*out, extractMarkdownLinks(cell)...)
				}
			}
		}
	case protocol.BlockKindTypeMedia:
		if block.Kind.Media != nil && block.Kind.Media.Annotations != nil {
			*out = append(*out, extractAnnotationLinks(*block.Kind.Media.Annotations)...)
		}
	case protocol.BlockKindTypeCompare:
		if block.Kind.Compare != nil && block.Kind.Compare.Annotations != nil {
			*out = append(*out, extractAnnotationLinks(*block.Kind.Compare.Annotations)...)
		}
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil && block.Kind.SvgArtifact.Annotations != nil {
			for _, ann := range *block.Kind.SvgArtifact.Annotations {
				*out = append(*out, extractMarkdownLinks(ann.Detail)...)
				if ann.Link != nil {
					*out = append(*out, extractMarkdownLinks(*ann.Link)...)
				}
			}
		}
	case protocol.BlockKindTypeColumns,
		protocol.BlockKindTypeColumn,
		protocol.BlockKindTypeCode,
		protocol.BlockKindTypeKpi,
		protocol.BlockKindTypeChart,
		protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypePreview,
		protocol.BlockKindTypeIssueList,
		protocol.BlockKindTypePageBreak,
		protocol.BlockKindTypeBookmark,
		protocol.BlockKindTypeEmbed,
		protocol.BlockKindTypeToc,
		protocol.BlockKindTypeMath,
		protocol.BlockKindTypeMotionScene,
		protocol.BlockKindTypeWidget,
		protocol.BlockKindTypeDivider:
	}
}

func countSingleBlockWordsAndBreaks(block *protocol.DocBlock) (uint32, uint32) {
	wc := func(s string) uint32 {
		return uint32(len(strings.Fields(s)))
	}
	optWC := func(s *string) uint32 {
		if s == nil {
			return 0
		}
		return wc(*s)
	}
	var words, breaks uint32
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			words += wc(block.Kind.Prose.Text)
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			words += wc(block.Kind.Heading.Text)
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			words += wc(block.Kind.Bulleted.Text)
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			words += wc(block.Kind.Numbered.Text)
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			words += wc(block.Kind.Todo.Text)
		}
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			words += wc(block.Kind.Toggle.Title)
		}
	case protocol.BlockKindTypeMath:
		if block.Kind.Math != nil {
			words += wc(block.Kind.Math.Expression)
		}
	case protocol.BlockKindTypeCode:
		if block.Kind.Code != nil {
			words += wc(block.Kind.Code.Code)
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			words += wc(block.Kind.Quote.Text) + optWC(block.Kind.Quote.Attribution)
		}
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			words += wc(block.Kind.Callout.Text) + optWC(block.Kind.Callout.Title)
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil {
			for _, h := range block.Kind.Table.Headers {
				words += wc(h)
			}
			for _, row := range block.Kind.Table.Rows {
				for _, cell := range row {
					words += wc(cell)
				}
			}
		}
	case protocol.BlockKindTypeBookmark:
		if block.Kind.Bookmark != nil {
			words += optWC(block.Kind.Bookmark.Title) + optWC(block.Kind.Bookmark.Description)
		}
	case protocol.BlockKindTypePageBreak:
		breaks++
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil {
			words += optWC(block.Kind.SvgArtifact.Title)
			if block.Kind.SvgArtifact.Annotations != nil {
				for _, a := range *block.Kind.SvgArtifact.Annotations {
					words += wc(a.Title) + wc(a.Detail)
				}
			}
		}
	case protocol.BlockKindTypeEmbed:
		if block.Kind.Embed != nil {
			if block.Kind.Embed.Meta != nil {
				words += optWC(block.Kind.Embed.Meta.Title) + optWC(block.Kind.Embed.Meta.Description)
			}
			words += optWC(block.Kind.Embed.Caption)
		}
	case protocol.BlockKindTypeMotionScene:
		if block.Kind.MotionScene != nil {
			words += optWC(block.Kind.MotionScene.Title)
		}
	case protocol.BlockKindTypeWidget:
		if block.Kind.Widget != nil {
			words += optWC(block.Kind.Widget.Title)
		}
	case protocol.BlockKindTypeColumns,
		protocol.BlockKindTypeColumn,
		protocol.BlockKindTypeKpi,
		protocol.BlockKindTypeChart,
		protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypeCompare,
		protocol.BlockKindTypeMedia,
		protocol.BlockKindTypePreview,
		protocol.BlockKindTypeBaseEmbed,
		protocol.BlockKindTypeIssueCard,
		protocol.BlockKindTypeIssueList,
		protocol.BlockKindTypeToc,
		protocol.BlockKindTypeDivider:
	}
	return words, breaks
}

func countDocWordsAndBreaks(blocks []protocol.DocBlock) (uint32, uint32) {
	var words, breaks uint32
	visitBlocks(blocks, func(b *protocol.DocBlock) {
		w, br := countSingleBlockWordsAndBreaks(b)
		words += w
		breaks += br
	})
	return words, breaks
}

// DocWordCount counts whitespace-separated words across all text-bearing blocks in the tree.
func docWordCount(blocks []protocol.DocBlock) uint32 {
	words, _ := countDocWordsAndBreaks(blocks)
	return words
}

// DocSlideCount returns the number of presentation slides (1 + number of PageBreak blocks).
func docSlideCount(blocks []protocol.DocBlock) uint32 {
	_, breaks := countDocWordsAndBreaks(blocks)
	return breaks + 1
}

// DocToView projects a DocDocument into a protocol.DocView.
func docToView(noteID protocol.NoteId, title string, doc *DocDocument) protocol.DocView {
	var blocks []protocol.DocBlock
	if doc != nil && len(doc.Blocks) > 0 {
		blocks = deepCloneDocBlocks(doc.Blocks)
	} else {
		blocks = []protocol.DocBlock{}
	}
	wordCount, pageBreaks := countDocWordsAndBreaks(blocks)
	extractedLinks := docLinks(blocks)
	if extractedLinks == nil {
		extractedLinks = []protocol.NoteLinkRef{}
	}
	return protocol.DocView{
		NoteId:            noteID,
		Title:             title,
		Blocks:            blocks,
		SlideCount:        pageBreaks + 1,
		WordCount:         wordCount,
		ExtractedLinks:    extractedLinks,
		AnnotationSummary: docAnnotationSummary(blocks),
		TitleEchoBlockId:  DocTitleEchoBlockID(title, blocks),
	}
}

// ProjectDocView projects a note directory's structure/doc.json bytes into a protocol.DocView.
func projectDocView(noteID protocol.NoteId, title string, files map[string][]byte) protocol.DocView {
	var doc DocDocument
	if raw, ok := files[DocFilePath]; ok {
		if parsed, err := ParseDocDocument(string(raw)); err == nil {
			doc = parsed
		}
	}
	return docToView(noteID, title, &doc)
}

// DocTitleEchoBlockID returns the first block's ID when it is an H1 that repeats title
// (LCS likeness >= 0.8 after stripping inline links and punctuation).
func docTitleEchoBlockIDImpl(title string, blocks []protocol.DocBlock) *string {
	if len(blocks) == 0 {
		return nil
	}
	first := blocks[0]
	if first.Kind.Type != protocol.BlockKindTypeHeading || first.Kind.Heading == nil || first.Kind.Heading.Level != 1 {
		return nil
	}
	squash := func(s string) []rune {
		var out []rune
		for _, r := range s {
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				out = append(out, unicode.ToLower(r))
			}
		}
		return out
	}
	unlinked := reInlineLink.ReplaceAllString(first.Kind.Heading.Text, "$1")
	a := squash(title)
	b := squash(unlinked)
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	likeness := 2.0 * float64(commonSubsequenceLen(a, b)) / float64(len(a)+len(b))
	if likeness >= docTitleEchoLikeness {
		id := first.ID
		return &id
	}
	return nil
}

func commonSubsequenceLen(a, b []rune) int {
	row := make([]int, len(b)+1)
	for _, ca := range a {
		diag := 0
		for j, cb := range b {
			above := row[j+1]
			if ca == cb {
				row[j+1] = diag + 1
			} else if above >= row[j] {
				row[j+1] = above
			} else {
				row[j+1] = row[j]
			}
			diag = above
		}
	}
	return row[len(b)]
}

func collapseWhitespace(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

func truncateRunesEllipsis(raw string, maxChars int) string {
	trimmed := strings.TrimSpace(raw)
	runes := []rune(trimmed)
	if maxChars <= 0 || len(runes) <= maxChars {
		return trimmed
	}
	keep := max(maxChars-1, 0)
	out := string(runes[:keep])
	if lastSpace := strings.LastIndexByte(out, ' '); lastSpace > len(out)/2 {
		out = out[:lastSpace]
	}
	out = strings.TrimRightFunc(out, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == ';' || r == ':' || r == '-'
	})
	return out + "…"
}

// DocOutline extracts up to 5 compact preview outline items from a doc block tree.
func docOutline(blocks []protocol.DocBlock) []protocol.NotePreviewOutlineItem {
	outline := make([]protocol.NotePreviewOutlineItem, 0, defaultDocOutlineMaxItems)
	collectDocOutlineRec(blocks, &outline)
	return outline
}

func collectDocOutlineRec(blocks []protocol.DocBlock, outline *[]protocol.NotePreviewOutlineItem) {
	for i := range blocks {
		if len(*outline) >= defaultDocOutlineMaxItems {
			return
		}
		block := &blocks[i]
		switch block.Kind.Type {
		case protocol.BlockKindTypeHeading:
			if block.Kind.Heading != nil {
				clean := collapseWhitespace(block.Kind.Heading.Text)
				if clean != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: uint32(block.Kind.Heading.Level),
						Text:  truncateRunesEllipsis(clean, 80),
						Kind:  "heading",
					})
				}
			}
		case protocol.BlockKindTypeTodo:
			if block.Kind.Todo != nil {
				clean := collapseWhitespace(block.Kind.Todo.Text)
				if clean != "" {
					checked := block.Kind.Todo.Checked
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth:   1,
						Text:    truncateRunesEllipsis(clean, 80),
						Kind:    "todo",
						Checked: &checked,
					})
				}
			}
		case protocol.BlockKindTypeKpi:
			if block.Kind.Kpi != nil {
				var parts []string
				for idx, item := range block.Kind.Kpi.Items {
					if idx >= 2 {
						break
					}
					lbl := collapseWhitespace(item.Label)
					val := collapseWhitespace(item.Value)
					if lbl != "" && val != "" {
						parts = append(parts, lbl+" "+val)
					} else if val != "" {
						parts = append(parts, val)
					}
				}
				if summary := strings.Join(parts, " · "); summary != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(summary, 80),
						Kind:  "kpi",
					})
				}
			}
		case protocol.BlockKindTypeChart:
			if block.Kind.Chart != nil {
				chosen := ""
				if block.Kind.Chart.Title != nil {
					chosen = collapseWhitespace(*block.Kind.Chart.Title)
				}
				if chosen == "" {
					var fb []string
					for idx, l := range block.Kind.Chart.Labels {
						if idx >= 3 {
							break
						}
						if c := collapseWhitespace(l); c != "" {
							fb = append(fb, c)
						}
					}
					chosen = strings.Join(fb, " · ")
				}
				if chosen != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(chosen, 80),
						Kind:  "chart",
					})
				}
			}
		case protocol.BlockKindTypeDiagram:
			if block.Kind.Diagram != nil {
				cleanTitle := ""
				if block.Kind.Diagram.Title != nil {
					cleanTitle = collapseWhitespace(*block.Kind.Diagram.Title)
				}
				firstLine := ""
				for _, l := range splitMarkdownLines(block.Kind.Diagram.Source) {
					t := strings.TrimSpace(l)
					if t != "" && !strings.HasPrefix(t, "flowchart") && !strings.HasPrefix(t, "graph") && !strings.HasPrefix(t, "sequenceDiagram") {
						firstLine = collapseWhitespace(t)
						break
					}
				}
				label := firstLine
				if label == "" {
					label = cleanTitle
				}
				if label != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(label, 80),
						Kind:  "diagram",
					})
				}
			}
		case protocol.BlockKindTypeTable:
			if block.Kind.Table != nil {
				var hdrs []string
				for idx, h := range block.Kind.Table.Headers {
					if idx >= 3 {
						break
					}
					if c := collapseWhitespace(h); c != "" {
						hdrs = append(hdrs, c)
					}
				}
				if hdr := strings.Join(hdrs, " · "); hdr != "" {
					summary := fmt.Sprintf("%s (%d×%d)", hdr, len(block.Kind.Table.Rows), len(block.Kind.Table.Headers))
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(summary, 80),
						Kind:  "table",
					})
				}
			}
		case protocol.BlockKindTypePreview:
			if block.Kind.Preview != nil {
				label := ""
				if block.Kind.Preview.Title != nil {
					label = collapseWhitespace(*block.Kind.Preview.Title)
				}
				if label == "" {
					label = collapseWhitespace(block.Kind.Preview.Entry)
				}
				if label != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(label, 80),
						Kind:  "preview",
					})
				}
			}
		case protocol.BlockKindTypeCode:
			if block.Kind.Code != nil {
				lang := "code"
				if block.Kind.Code.Language != nil {
					if c := collapseWhitespace(*block.Kind.Code.Language); c != "" {
						lang = c
					}
				}
				first := ""
				for _, l := range splitMarkdownLines(block.Kind.Code.Code) {
					if t := strings.TrimSpace(l); t != "" {
						first = t
						break
					}
				}
				summary := lang
				if first != "" {
					summary = lang + ": " + first
				}
				if summary != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(summary, 80),
						Kind:  "code",
					})
				}
			}
		case protocol.BlockKindTypeSvgArtifact:
			if block.Kind.SvgArtifact != nil {
				summary := "Interactive SVG"
				if block.Kind.SvgArtifact.Title != nil {
					if c := collapseWhitespace(*block.Kind.SvgArtifact.Title); c != "" {
						summary = c
					}
				}
				*outline = append(*outline, protocol.NotePreviewOutlineItem{
					Depth: 0,
					Text:  truncateRunesEllipsis(summary, 80),
					Kind:  "svgArtifact",
				})
			}
		case protocol.BlockKindTypeEmbed:
			if block.Kind.Embed != nil {
				summary := block.Kind.Embed.Url
				if block.Kind.Embed.Meta != nil && block.Kind.Embed.Meta.Title != nil && strings.TrimSpace(*block.Kind.Embed.Meta.Title) != "" {
					summary = *block.Kind.Embed.Meta.Title
				}
				if clean := collapseWhitespace(summary); clean != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(clean, 80),
						Kind:  "embed",
					})
				}
			}
		case protocol.BlockKindTypeMotionScene:
			if block.Kind.MotionScene != nil {
				summary := "Dolly 2D Motion"
				if block.Kind.MotionScene.Title != nil {
					if c := collapseWhitespace(*block.Kind.MotionScene.Title); c != "" {
						summary = c
					}
				}
				*outline = append(*outline, protocol.NotePreviewOutlineItem{
					Depth: 0,
					Text:  truncateRunesEllipsis(summary, 80),
					Kind:  "motionScene",
				})
			}
		case protocol.BlockKindTypeWidget:
			if block.Kind.Widget != nil {
				summary := block.Kind.Widget.WidgetId
				if block.Kind.Widget.Title != nil && strings.TrimSpace(*block.Kind.Widget.Title) != "" {
					summary = *block.Kind.Widget.Title
				}
				if clean := collapseWhitespace(summary); clean != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncateRunesEllipsis(clean, 80),
						Kind:  "widget",
					})
				}
			}
		}
		if block.Children != nil && len(*outline) < defaultDocOutlineMaxItems {
			collectDocOutlineRec(*block.Children, outline)
		}
	}
}

// DocExtractExcerpt extracts a clean single-paragraph excerpt from doc blocks,
// truncated to maxChars runes (defaults to 220 when maxChars <= 0).
func docExtractExcerpt(blocks []protocol.DocBlock, maxChars int) string {
	if maxChars <= 0 {
		maxChars = defaultDocExcerptMaxChars
	}
	var parts []string
	collectDocExcerptRec(blocks, &parts)
	return truncateRunesEllipsis(strings.Join(parts, " "), maxChars)
}

func collectDocExcerptRec(blocks []protocol.DocBlock, parts *[]string) {
	for i := range blocks {
		if len(*parts) >= 4 {
			return
		}
		block := &blocks[i]
		push := func(text string) {
			if clean := collapseWhitespace(text); clean != "" && len(*parts) < 4 {
				*parts = append(*parts, clean)
			}
		}
		switch block.Kind.Type {
		case protocol.BlockKindTypeProse:
			if block.Kind.Prose != nil {
				push(block.Kind.Prose.Text)
			}
		case protocol.BlockKindTypeCallout:
			if block.Kind.Callout != nil {
				push(block.Kind.Callout.Text)
			}
		case protocol.BlockKindTypeQuote:
			if block.Kind.Quote != nil {
				push(block.Kind.Quote.Text)
			}
		case protocol.BlockKindTypeToggle:
			if block.Kind.Toggle != nil {
				push(block.Kind.Toggle.Title)
			}
		case protocol.BlockKindTypeBulleted:
			if block.Kind.Bulleted != nil {
				push(block.Kind.Bulleted.Text)
			}
		case protocol.BlockKindTypeNumbered:
			if block.Kind.Numbered != nil {
				push(block.Kind.Numbered.Text)
			}
		case protocol.BlockKindTypeTodo:
			if block.Kind.Todo != nil {
				push(block.Kind.Todo.Text)
			}
		case protocol.BlockKindTypeKpi:
			if block.Kind.Kpi != nil {
				var kpiParts []string
				for idx, item := range block.Kind.Kpi.Items {
					if idx >= 2 {
						break
					}
					lbl := collapseWhitespace(item.Label)
					val := collapseWhitespace(item.Value)
					if lbl != "" && val != "" {
						kpiParts = append(kpiParts, lbl+" "+val)
					} else if val != "" {
						kpiParts = append(kpiParts, val)
					}
				}
				if s := strings.Join(kpiParts, " · "); s != "" {
					push(s)
				}
			}
		}
		if block.Children != nil && len(*parts) < 4 {
			collectDocExcerptRec(*block.Children, parts)
		}
	}
}
