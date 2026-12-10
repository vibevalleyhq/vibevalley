package markdown

import "strings"

// Preview is a compact plain-text summary extracted from a Markdown document.
type Preview struct {
	Heading    string
	Excerpt    string
	BlockCount int
}

// ExtractPreview parses md and extracts its first heading, a plain-text excerpt truncated
// to maxChars runes (when maxChars > 0), and its top-level/nested block count.
func ExtractPreview(md string, maxChars int) Preview {
	blocks := ParseBlocks(md)
	var heading string
	var excerptParts []string
	blockCount := 0
	collectPreviewBlocks(blocks, &heading, &excerptParts, &blockCount)
	excerpt := strings.Join(excerptParts, " ")
	if maxChars > 0 {
		excerpt = truncatePreviewRunes(excerpt, maxChars)
	}
	return Preview{
		Heading:    heading,
		Excerpt:    excerpt,
		BlockCount: blockCount,
	}
}

func collectPreviewBlocks(blocks []Block, heading *string, excerptParts *[]string, blockCount *int) {
	for _, b := range blocks {
		*blockCount++
		switch b.Kind {
		case BlockHeading:
			clean := collapsePreviewWS(InlinesPlainText(b.Inlines))
			if *heading == "" && clean != "" {
				*heading = truncatePreviewRunes(clean, 80)
			}
		case BlockParagraph:
			clean := collapsePreviewWS(InlinesPlainText(b.Inlines))
			if clean != "" && len(*excerptParts) < 4 {
				*excerptParts = append(*excerptParts, clean)
			}
		case BlockBlockquote:
			collectPreviewBlocks(b.Children, heading, excerptParts, blockCount)
		case BlockDetails:
			if clean := collapsePreviewWS(b.Summary); clean != "" && len(*excerptParts) < 4 {
				*excerptParts = append(*excerptParts, clean)
			}
			collectPreviewBlocks(b.Children, heading, excerptParts, blockCount)
		case BlockColumns:
			for _, col := range b.Columns {
				collectPreviewBlocks(col.Children, heading, excerptParts, blockCount)
			}
		case BlockList:
			for _, item := range b.Items {
				collectPreviewBlocks(item.Blocks, heading, excerptParts, blockCount)
			}
		case BlockMath:
			if clean := collapsePreviewWS(b.Math); clean != "" && len(*excerptParts) < 4 {
				*excerptParts = append(*excerptParts, clean)
			}
		}
	}
}

func collapsePreviewWS(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

func truncatePreviewRunes(raw string, maxChars int) string {
	trimmed := strings.TrimSpace(raw)
	runes := []rune(trimmed)
	if len(runes) <= maxChars {
		return trimmed
	}
	keep := max(maxChars-1, 0)
	out := string(runes[:keep])
	if lastSpace := strings.LastIndexByte(out, ' '); lastSpace > keep/2 {
		out = out[:lastSpace]
	}
	out = strings.TrimRight(out, " \t\n\r,;:-")
	return out + "…"
}
