package note

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// DocSchemaVersion is the current structure/doc.json schema version.
	DocSchemaVersion uint32 = 1
	// DocFilePath is the canonical entry path for NoteTypeDoc.
	DocFilePath = "structure/doc.json"

	docTitleEchoLikeness      = 0.8
	defaultDocExcerptMaxChars = 220
	defaultDocOutlineMaxItems = 5
)

var (
	reTableBR           = regexp.MustCompile(`(?i)<br\s*/?>`)
	reInlineLink        = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	reSvgDangerousBlock = regexp.MustCompile(`(?is)<(script|foreignobject|iframe|object|embed)\b[^>]*>.*?</(?:script|foreignobject|iframe|object|embed)\s*>`)
	reSvgDangerousSelf  = regexp.MustCompile(`(?is)<(script|foreignobject|iframe|object|embed)\b[^>]*/?>`)
	reSvgEventAttr      = regexp.MustCompile(`(?is)\s+on[a-z0-9_-]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'=<>` + "`" + `]+)`)
	reSvgUnsafeHref     = regexp.MustCompile(`(?is)\s+(?:xlink:)?href\s*=\s*(?:"\s*(?:javascript|vbscript|data\s*:\s*text/html)[^"]*"|'\s*(?:javascript|vbscript|data\s*:\s*text/html)[^']*')`)
)

// DocDocument is the on-disk JSON shape of structure/doc.json.
type DocDocument struct {
	Version uint32              `json:"version"`
	Blocks  []protocol.DocBlock `json:"blocks"`
}

// DefaultDocDocument returns an empty DocDocument at DocSchemaVersion.
func DefaultDocDocument() DocDocument {
	return DocDocument{
		Version: DocSchemaVersion,
		Blocks:  []protocol.DocBlock{},
	}
}

// ParseDocDocument decodes structure/doc.json UTF-8 JSON into a DocDocument.
func ParseDocDocument(raw string) (DocDocument, error) {
	var doc DocDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return DocDocument{}, invalidInputErr("invalid doc.json", err)
	}
	if doc.Version == 0 {
		doc.Version = DocSchemaVersion
	}
	if doc.Blocks == nil {
		doc.Blocks = []protocol.DocBlock{}
	}
	return doc, nil
}

// SerializeDocDocument serializes a DocDocument to canonical pretty JSON with a trailing newline.
func SerializeDocDocument(doc *DocDocument) (string, error) {
	if doc == nil {
		return "", invalidInputErr("doc document is nil", nil)
	}
	cp := *doc
	if cp.Version == 0 {
		cp.Version = DocSchemaVersion
	}
	if cp.Blocks == nil {
		cp.Blocks = []protocol.DocBlock{}
	}
	b, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return "", internalErr("serialize doc.json failed", err)
	}
	return string(b) + "\n", nil
}

// DocFromMarkdown converts Markdown text into a DocDocument.
func DocFromMarkdown(md string) DocDocument {
	blocks := MarkdownToBlocks(md)
	if blocks == nil {
		blocks = []protocol.DocBlock{}
	}
	return DocDocument{
		Version: DocSchemaVersion,
		Blocks:  blocks,
	}
}

// DocToMarkdown renders a DocDocument into readable Markdown.
func DocToMarkdown(doc *DocDocument) string {
	if doc == nil {
		return ""
	}
	return BlocksToMarkdown(doc.Blocks)
}

// DocFromRaw decodes raw content as structure/doc.json if valid JSON, otherwise parses it as Markdown.
func DocFromRaw(raw string) DocDocument {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		if doc, err := ParseDocDocument(trimmed); err == nil {
			return doc
		}
	}
	return DocFromMarkdown(raw)
}

// SanitizeDocSvgMarkup strips executable tags, inline event handlers, and unsafe href schemes
// from raw SVG markup while preserving safe vector elements and styles.
func SanitizeDocSvgMarkup(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	out := reSvgDangerousBlock.ReplaceAllString(raw, "")
	out = reSvgDangerousSelf.ReplaceAllString(out, "")
	out = reSvgEventAttr.ReplaceAllString(out, "")
	out = reSvgUnsafeHref.ReplaceAllString(out, "")
	return out
}

// NormalizeDocBlocks deep-clones and normalizes a slice of DocBlocks:
// assigns missing or duplicate IDs, clamps heading levels to 1..6, sanitizes SVG artifacts,
// trims empty children pointers to nil, and normalizes nested children.
func NormalizeDocBlocks(blocks []protocol.DocBlock) []protocol.DocBlock {
	if len(blocks) == 0 {
		return []protocol.DocBlock{}
	}
	seen := make(map[string]struct{}, len(blocks))
	seq := 1
	return normalizeDocBlocksRec(blocks, seen, &seq)
}

func normalizeDocBlocksRec(blocks []protocol.DocBlock, seen map[string]struct{}, seq *int) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for _, b := range blocks {
		cp := deepCloneDocBlock(b)
		id := strings.TrimSpace(cp.ID)
		if id == "" {
			for {
				cand := fmt.Sprintf("b%d", *seq)
				*seq++
				if _, exists := seen[cand]; !exists {
					id = cand
					break
				}
			}
		} else if _, exists := seen[id]; exists {
			suffix := 2
			for {
				cand := fmt.Sprintf("%s_%d", id, suffix)
				if _, dup := seen[cand]; !dup {
					id = cand
					break
				}
				suffix++
			}
		}
		seen[id] = struct{}{}
		cp.ID = id

		normalizeBlockKind(&cp.Kind)

		if cp.Children != nil {
			if len(*cp.Children) == 0 {
				cp.Children = nil
			} else {
				normKids := normalizeDocBlocksRec(*cp.Children, seen, seq)
				cp.Children = &normKids
			}
		}
		out = append(out, cp)
	}
	return out
}

func normalizeBlockKind(k *protocol.BlockKind) {
	switch k.Type {
	case protocol.BlockKindTypeHeading:
		if k.Heading != nil {
			if k.Heading.Level < 1 {
				k.Heading.Level = 1
			} else if k.Heading.Level > 6 {
				k.Heading.Level = 6
			}
		}
	case protocol.BlockKindTypeToc:
		if k.Toc != nil && k.Toc.MaxLevel != nil {
			lvl := *k.Toc.MaxLevel
			if lvl < 1 {
				lvl = 1
			} else if lvl > 6 {
				lvl = 6
			}
			k.Toc.MaxLevel = &lvl
		}
	case protocol.BlockKindTypeSvgArtifact:
		if k.SvgArtifact != nil {
			k.SvgArtifact.SvgMarkup = SanitizeDocSvgMarkup(k.SvgArtifact.SvgMarkup)
		}
	case protocol.BlockKindTypeTable:
		if k.Table != nil {
			if k.Table.Headers == nil {
				k.Table.Headers = []string{}
			}
			if k.Table.Rows == nil {
				k.Table.Rows = [][]string{}
			}
			colCount := len(k.Table.Headers)
			if colCount > 0 {
				for i := range k.Table.Rows {
					row := k.Table.Rows[i]
					if len(row) < colCount {
						padded := make([]string, colCount)
						copy(padded, row)
						k.Table.Rows[i] = padded
					} else if len(row) > colCount {
						k.Table.Rows[i] = row[:colCount]
					}
				}
			}
		}
	case protocol.BlockKindTypeColumn:
		if k.Column != nil && k.Column.WidthRatio != nil {
			v := float64(*k.Column.WidthRatio)
			if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
				k.Column.WidthRatio = nil
			}
		}
	case protocol.BlockKindTypeKpi:
		if k.Kpi != nil && k.Kpi.Items == nil {
			k.Kpi.Items = []protocol.DocKpiItem{}
		}
	case protocol.BlockKindTypeChart:
		if k.Chart != nil {
			if k.Chart.Labels == nil {
				k.Chart.Labels = []string{}
			}
			if k.Chart.Series == nil {
				k.Chart.Series = []protocol.DocChartSeries{}
			}
		}
	}
}

// ValidateDocBlocks validates structural invariants across all 30 BlockKind variants and nested trees.
func ValidateDocBlocks(blocks []protocol.DocBlock) error {
	seen := make(map[string]struct{}, len(blocks))
	return validateDocBlocksRec(blocks, seen)
}

func validateDocBlocksRec(blocks []protocol.DocBlock, seen map[string]struct{}) error {
	for _, b := range blocks {
		id := strings.TrimSpace(b.ID)
		if id == "" {
			return invalidInputErr("doc block id cannot be empty", nil)
		}
		if _, dup := seen[id]; dup {
			return invalidInputErr(fmt.Sprintf("duplicate doc block id %q", id), nil)
		}
		seen[id] = struct{}{}

		if err := validateBlockKind(id, b.Kind); err != nil {
			return err
		}

		if b.Children != nil {
			if b.Kind.Type == protocol.BlockKindTypeColumns {
				for _, child := range *b.Children {
					if child.Kind.Type != protocol.BlockKindTypeColumn {
						return invalidInputErr(fmt.Sprintf("columns block %q contains non-column child %q (%s)", id, child.ID, child.Kind.Type), nil)
					}
				}
			}
			if err := validateDocBlocksRec(*b.Children, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateBlockKind(id string, k protocol.BlockKind) error {
	switch k.Type {
	case protocol.BlockKindTypeProse:
		if k.Prose == nil {
			return invalidInputErr(fmt.Sprintf("block %q (prose): missing payload", id), nil)
		}
	case protocol.BlockKindTypeHeading:
		if k.Heading == nil {
			return invalidInputErr(fmt.Sprintf("block %q (heading): missing payload", id), nil)
		}
		if k.Heading.Level < 1 || k.Heading.Level > 6 {
			return invalidInputErr(fmt.Sprintf("block %q (heading): level %d out of range 1..6", id, k.Heading.Level), nil)
		}
	case protocol.BlockKindTypeBulleted:
		if k.Bulleted == nil {
			return invalidInputErr(fmt.Sprintf("block %q (bulleted): missing payload", id), nil)
		}
	case protocol.BlockKindTypeNumbered:
		if k.Numbered == nil {
			return invalidInputErr(fmt.Sprintf("block %q (numbered): missing payload", id), nil)
		}
	case protocol.BlockKindTypeTodo:
		if k.Todo == nil {
			return invalidInputErr(fmt.Sprintf("block %q (todo): missing payload", id), nil)
		}
	case protocol.BlockKindTypeCallout:
		if k.Callout == nil {
			return invalidInputErr(fmt.Sprintf("block %q (callout): missing payload", id), nil)
		}
		if _, ok := protocol.ParseCalloutTone(string(k.Callout.Tone)); !ok {
			return invalidInputErr(fmt.Sprintf("block %q (callout): invalid tone %q", id, k.Callout.Tone), nil)
		}
	case protocol.BlockKindTypeCode:
		if k.Code == nil {
			return invalidInputErr(fmt.Sprintf("block %q (code): missing payload", id), nil)
		}
	case protocol.BlockKindTypeKpi:
		if k.Kpi == nil {
			return invalidInputErr(fmt.Sprintf("block %q (kpi): missing payload", id), nil)
		}
		for i, item := range k.Kpi.Items {
			if item.Tone != nil {
				if _, ok := protocol.ParseKpiTone(string(*item.Tone)); !ok {
					return invalidInputErr(fmt.Sprintf("block %q (kpi[%d]): invalid tone %q", id, i, *item.Tone), nil)
				}
			}
		}
	case protocol.BlockKindTypeChart:
		if k.Chart == nil {
			return invalidInputErr(fmt.Sprintf("block %q (chart): missing payload", id), nil)
		}
		if _, ok := protocol.ParseChartKind(string(k.Chart.Kind)); !ok {
			return invalidInputErr(fmt.Sprintf("block %q (chart): invalid kind %q", id, k.Chart.Kind), nil)
		}
	case protocol.BlockKindTypeDiagram:
		if k.Diagram == nil {
			return invalidInputErr(fmt.Sprintf("block %q (diagram): missing payload", id), nil)
		}
	case protocol.BlockKindTypeCompare:
		if k.Compare == nil {
			return invalidInputErr(fmt.Sprintf("block %q (compare): missing payload", id), nil)
		}
	case protocol.BlockKindTypeMedia:
		if k.Media == nil {
			return invalidInputErr(fmt.Sprintf("block %q (media): missing payload", id), nil)
		}
		if _, ok := protocol.ParseMediaKind(string(k.Media.MediaKind)); !ok {
			return invalidInputErr(fmt.Sprintf("block %q (media): invalid mediaKind %q", id, k.Media.MediaKind), nil)
		}
	case protocol.BlockKindTypePreview:
		if k.Preview == nil {
			return invalidInputErr(fmt.Sprintf("block %q (preview): missing payload", id), nil)
		}
	case protocol.BlockKindTypeBaseEmbed:
		if k.BaseEmbed == nil {
			return invalidInputErr(fmt.Sprintf("block %q (baseEmbed): missing payload", id), nil)
		}
	case protocol.BlockKindTypeIssueCard:
		if k.IssueCard == nil {
			return invalidInputErr(fmt.Sprintf("block %q (issueCard): missing payload", id), nil)
		}
	case protocol.BlockKindTypeIssueList:
		if k.IssueList != nil && k.IssueList.Status != nil {
			if _, ok := protocol.ParseIssueStatus(string(*k.IssueList.Status)); !ok {
				return invalidInputErr(fmt.Sprintf("block %q (issueList): invalid status %q", id, *k.IssueList.Status), nil)
			}
		}
	case protocol.BlockKindTypeColumns, protocol.BlockKindTypeDivider:
		// No required payload.
	case protocol.BlockKindTypeColumn:
		if k.Column != nil && k.Column.WidthRatio != nil {
			v := float64(*k.Column.WidthRatio)
			if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
				return invalidInputErr(fmt.Sprintf("block %q (column): widthRatio must be finite and positive", id), nil)
			}
		}
	case protocol.BlockKindTypePageBreak:
		// Optional payload.
	case protocol.BlockKindTypeQuote:
		if k.Quote == nil {
			return invalidInputErr(fmt.Sprintf("block %q (quote): missing payload", id), nil)
		}
	case protocol.BlockKindTypeToggle:
		if k.Toggle == nil {
			return invalidInputErr(fmt.Sprintf("block %q (toggle): missing payload", id), nil)
		}
	case protocol.BlockKindTypeTable:
		if k.Table == nil {
			return invalidInputErr(fmt.Sprintf("block %q (table): missing payload", id), nil)
		}
		if k.Table.Alignments != nil {
			for i, al := range *k.Table.Alignments {
				if _, ok := protocol.ParseColumnAlign(string(al)); !ok {
					return invalidInputErr(fmt.Sprintf("block %q (table): invalid alignment[%d] %q", id, i, al), nil)
				}
			}
		}
	case protocol.BlockKindTypeBookmark:
		if k.Bookmark == nil {
			return invalidInputErr(fmt.Sprintf("block %q (bookmark): missing payload", id), nil)
		}
	case protocol.BlockKindTypeToc:
		if k.Toc != nil && k.Toc.MaxLevel != nil {
			if *k.Toc.MaxLevel < 1 || *k.Toc.MaxLevel > 6 {
				return invalidInputErr(fmt.Sprintf("block %q (toc): maxLevel %d out of range 1..6", id, *k.Toc.MaxLevel), nil)
			}
		}
	case protocol.BlockKindTypeMath:
		if k.Math == nil {
			return invalidInputErr(fmt.Sprintf("block %q (math): missing payload", id), nil)
		}
	case protocol.BlockKindTypeSvgArtifact:
		if k.SvgArtifact == nil {
			return invalidInputErr(fmt.Sprintf("block %q (svgArtifact): missing payload", id), nil)
		}
	case protocol.BlockKindTypeEmbed:
		if k.Embed == nil {
			return invalidInputErr(fmt.Sprintf("block %q (embed): missing payload", id), nil)
		}
		if k.Embed.Mode != nil {
			if _, ok := protocol.ParseEmbedDisplayMode(string(*k.Embed.Mode)); !ok {
				return invalidInputErr(fmt.Sprintf("block %q (embed): invalid mode %q", id, *k.Embed.Mode), nil)
			}
		}
	case protocol.BlockKindTypeMotionScene:
		if k.MotionScene == nil {
			return invalidInputErr(fmt.Sprintf("block %q (motionScene): missing payload", id), nil)
		}
	case protocol.BlockKindTypeWidget:
		if k.Widget == nil {
			return invalidInputErr(fmt.Sprintf("block %q (widget): missing payload", id), nil)
		}
	default:
		return invalidInputErr(fmt.Sprintf("block %q: invalid block type %q", id, k.Type), nil)
	}
	return nil
}

// ListOrdinals returns the 1-based ordinal for each contiguous run of numbered items (0 for non-numbered).
func ListOrdinals(numbered []bool) []uint32 {
	out := make([]uint32, len(numbered))
	var run uint32
	for i, isNum := range numbered {
		if isNum {
			run++
		} else {
			run = 0
		}
		out[i] = run
	}
	return out
}

// BlockListOrdinals computes ListOrdinals for one sibling slice of DocBlocks.
func BlockListOrdinals(siblings []protocol.DocBlock) []uint32 {
	flags := make([]bool, len(siblings))
	for i, b := range siblings {
		flags[i] = b.Kind.Type == protocol.BlockKindTypeNumbered
	}
	return ListOrdinals(flags)
}

// VisitBlocks visits every DocBlock in pre-order, parents before their children.
func VisitBlocks(blocks []protocol.DocBlock, fn func(*protocol.DocBlock)) {
	for i := range blocks {
		fn(&blocks[i])
		if blocks[i].Children != nil {
			VisitBlocks(*blocks[i].Children, fn)
		}
	}
}

// AppendDocBlock appends block after afterBlockID when found, or at the end of doc.Blocks,
// deduplicating block.ID against existing IDs in the document.
func AppendDocBlock(doc *DocDocument, block protocol.DocBlock, afterBlockID *string) {
	if doc == nil {
		return
	}
	existing := make(map[string]struct{}, len(doc.Blocks))
	VisitBlocks(doc.Blocks, func(b *protocol.DocBlock) {
		existing[b.ID] = struct{}{}
	})
	trimmedID := strings.TrimSpace(block.ID)
	if trimmedID == "" {
		base := "b"
		seq := 2
		for {
			cand := fmt.Sprintf("%s_%d", base, seq)
			if _, ok := existing[cand]; !ok {
				block.ID = cand
				break
			}
			seq++
		}
	} else if _, dup := existing[block.ID]; dup {
		base := trimmedID
		seq := 2
		for {
			cand := fmt.Sprintf("%s_%d", base, seq)
			if _, ok := existing[cand]; !ok {
				block.ID = cand
				break
			}
			seq++
		}
	}
	if afterBlockID != nil && insertBlockRec(&doc.Blocks, block, *afterBlockID) {
		return
	}
	doc.Blocks = append(doc.Blocks, block)
}

func insertBlockRec(blocks *[]protocol.DocBlock, block protocol.DocBlock, afterID string) bool {
	s := *blocks
	for idx := 0; idx < len(s); idx++ {
		if s[idx].ID == afterID {
			next := make([]protocol.DocBlock, 0, len(s)+1)
			next = append(next, s[:idx+1]...)
			next = append(next, deepCloneDocBlock(block))
			next = append(next, s[idx+1:]...)
			*blocks = next
			return true
		}
		if s[idx].Children != nil && insertBlockRec(s[idx].Children, block, afterID) {
			return true
		}
	}
	return false
}

// DocLinks extracts deduplicated outgoing note/issue/channel/project links from structured doc blocks.
func DocLinks(blocks []protocol.DocBlock) []protocol.NoteLinkRef {
	var raw []protocol.NoteLinkRef
	VisitBlocks(blocks, func(b *protocol.DocBlock) {
		collectBlockLinks(b, &raw)
	})
	return DedupLinks(raw)
}

// ExtractDocLinks is an alias for DocLinks matching Rust's extract_doc_links.
func ExtractDocLinks(blocks []protocol.DocBlock) []protocol.NoteLinkRef {
	return DocLinks(blocks)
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
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Prose.Text)...)
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Heading.Text)...)
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Bulleted.Text)...)
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Numbered.Text)...)
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Todo.Text)...)
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Quote.Text)...)
		}
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Toggle.Title)...)
		}
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			if block.Kind.Callout.Title != nil {
				*out = append(*out, ExtractMarkdownLinks(*block.Kind.Callout.Title)...)
			}
			*out = append(*out, ExtractMarkdownLinks(block.Kind.Callout.Text)...)
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil {
			for _, h := range block.Kind.Table.Headers {
				*out = append(*out, ExtractMarkdownLinks(h)...)
			}
			for _, row := range block.Kind.Table.Rows {
				for _, cell := range row {
					*out = append(*out, ExtractMarkdownLinks(cell)...)
				}
			}
		}
	case protocol.BlockKindTypeMedia:
		if block.Kind.Media != nil && block.Kind.Media.Annotations != nil {
			*out = append(*out, ExtractAnnotationLinks(*block.Kind.Media.Annotations)...)
		}
	case protocol.BlockKindTypeCompare:
		if block.Kind.Compare != nil && block.Kind.Compare.Annotations != nil {
			*out = append(*out, ExtractAnnotationLinks(*block.Kind.Compare.Annotations)...)
		}
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil && block.Kind.SvgArtifact.Annotations != nil {
			for _, ann := range *block.Kind.SvgArtifact.Annotations {
				*out = append(*out, ExtractMarkdownLinks(ann.Detail)...)
				if ann.Link != nil {
					*out = append(*out, ExtractMarkdownLinks(*ann.Link)...)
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
		// No links extracted.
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
	VisitBlocks(blocks, func(b *protocol.DocBlock) {
		w, br := countSingleBlockWordsAndBreaks(b)
		words += w
		breaks += br
	})
	return words, breaks
}

// DocWordCount counts whitespace-separated words across all text-bearing blocks in the tree.
func DocWordCount(blocks []protocol.DocBlock) uint32 {
	words, _ := countDocWordsAndBreaks(blocks)
	return words
}

// DocSlideCount returns the number of presentation slides (1 + number of PageBreak blocks).
func DocSlideCount(blocks []protocol.DocBlock) uint32 {
	_, breaks := countDocWordsAndBreaks(blocks)
	return breaks + 1
}

// DocToView projects a DocDocument into a protocol.DocView.
func DocToView(noteID protocol.NoteId, title string, doc *DocDocument) protocol.DocView {
	var blocks []protocol.DocBlock
	if doc != nil && len(doc.Blocks) > 0 {
		blocks = deepCloneDocBlocks(doc.Blocks)
	} else {
		blocks = []protocol.DocBlock{}
	}
	wordCount, pageBreaks := countDocWordsAndBreaks(blocks)
	extractedLinks := DocLinks(blocks)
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
		AnnotationSummary: DocAnnotationSummary(blocks),
		TitleEchoBlockId:  DocTitleEchoBlockID(title, blocks),
	}
}

// ProjectDocView projects a note directory's structure/doc.json bytes into a protocol.DocView.
func ProjectDocView(noteID protocol.NoteId, title string, files map[string][]byte) protocol.DocView {
	var doc DocDocument
	if raw, ok := files[DocFilePath]; ok {
		if parsed, err := ParseDocDocument(string(raw)); err == nil {
			doc = parsed
		}
	}
	return DocToView(noteID, title, &doc)
}

// DocTitleEchoBlockID returns the first block's ID when it is an H1 that repeats title
// (LCS likeness >= 0.8 after stripping inline links and punctuation).
func DocTitleEchoBlockID(title string, blocks []protocol.DocBlock) *string {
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
	keep := maxChars - 1
	if keep < 0 {
		keep = 0
	}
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
func DocOutline(blocks []protocol.DocBlock) []protocol.NotePreviewOutlineItem {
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
func DocExtractExcerpt(blocks []protocol.DocBlock, maxChars int) string {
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

// ---------------------------------------------------------------------------
// Markdown <-> DocBlock conversion
// ---------------------------------------------------------------------------

// splitMarkdownLines mimics Rust's str::lines(): splits on \n or \r\n without emitting a trailing
// empty line when the input ends with a newline.
func splitMarkdownLines(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			end := i
			if end > start && s[end-1] == '\r' {
				end--
			}
			out = append(out, s[start:end])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, strings.TrimSuffix(s[start:], "\r"))
	}
	return out
}

func tableCellText(raw string) string {
	return reTableBR.ReplaceAllString(strings.TrimSpace(raw), "\n")
}

func formatTableCell(raw string) string {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	var out strings.Builder
	out.Grow(len(norm))
	var prev rune
	for _, ch := range norm {
		switch {
		case ch == '\n':
			out.WriteString("<br>")
		case ch == '|' && prev != '\\':
			out.WriteString(`\|`)
		default:
			out.WriteRune(ch)
		}
		prev = ch
	}
	return out.String()
}

func parsePipeRow(line string) ([]string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.ContainsRune(trimmed, '|') {
		return nil, false
	}
	inner := strings.TrimPrefix(trimmed, "|")
	if strings.HasSuffix(inner, "|") && !strings.HasSuffix(inner, `\|`) {
		inner = inner[:len(inner)-1]
	}
	runes := []rune(inner)
	var cells []string
	var cur strings.Builder
	inBackticks := false
	for i := 0; i < len(runes); {
		ch := runes[i]
		if ch == '\\' && i+1 < len(runes) && runes[i+1] == '|' {
			cur.WriteRune('|')
			i += 2
			continue
		}
		if ch == '`' {
			if inBackticks {
				inBackticks = false
			} else {
				hasClose := false
				for j := i + 1; j < len(runes); j++ {
					if runes[j] == '`' {
						hasClose = true
						break
					}
				}
				if hasClose {
					inBackticks = true
				}
			}
			cur.WriteRune(ch)
		} else if ch == '|' && !inBackticks {
			cells = append(cells, tableCellText(cur.String()))
			cur.Reset()
		} else {
			cur.WriteRune(ch)
		}
		i++
	}
	cells = append(cells, tableCellText(cur.String()))
	return cells, true
}

func parseTableSeparator(line string, colCount int) ([]*protocol.ColumnAlign, bool) {
	cells, ok := parsePipeRow(line)
	if !ok || len(cells) != colCount {
		return nil, false
	}
	aligns := make([]*protocol.ColumnAlign, 0, len(cells))
	for _, cell := range cells {
		c := strings.TrimSpace(cell)
		dashes := strings.TrimLeft(c, ":")
		dashes = strings.TrimRight(dashes, ":")
		if len(dashes) < 3 {
			return nil, false
		}
		for _, ch := range dashes {
			if ch != '-' {
				return nil, false
			}
		}
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		switch {
		case left && right:
			a := protocol.ColumnAlignCenter
			aligns = append(aligns, &a)
		case left:
			a := protocol.ColumnAlignLeft
			aligns = append(aligns, &a)
		case right:
			a := protocol.ColumnAlignRight
			aligns = append(aligns, &a)
		default:
			aligns = append(aligns, nil)
		}
	}
	return aligns, true
}

func extractImageDest(inner string) (string, bool) {
	trimmed := strings.TrimSpace(inner)
	if trimmed == "" {
		return "", false
	}
	if afterOpen, ok := strings.CutPrefix(trimmed, "<"); ok {
		closeIdx := strings.IndexByte(afterOpen, '>')
		if closeIdx < 0 {
			return "", false
		}
		dest := strings.TrimSpace(afterOpen[:closeIdx])
		return dest, dest != ""
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 || fields[0] == "" {
		return "", false
	}
	return fields[0], true
}

func parseStandaloneMarkdownImage(trimmed string) (protocol.MediaKind, string, *string, bool) {
	if !strings.HasPrefix(trimmed, "![") || strings.HasPrefix(trimmed, "![[") {
		return "", "", nil, false
	}
	altEnd := -1
	for idx := 2; idx < len(trimmed); {
		if trimmed[idx] == '\\' && idx+1 < len(trimmed) {
			idx += 2
			continue
		}
		if trimmed[idx] == '[' {
			return "", "", nil, false
		}
		if trimmed[idx] == ']' {
			altEnd = idx
			break
		}
		idx++
	}
	if altEnd < 0 || altEnd+1 >= len(trimmed) || trimmed[altEnd+1] != '(' {
		return "", "", nil, false
	}
	depth := 1
	var quote byte
	closeParen := -1
	for pos := altEnd + 2; pos < len(trimmed); {
		b := trimmed[pos]
		if b == '\\' && pos+1 < len(trimmed) {
			pos += 2
			continue
		}
		if quote != 0 {
			if b == quote {
				quote = 0
			}
			pos++
			continue
		}
		if b == '"' || b == '\'' {
			quote = b
			pos++
			continue
		}
		if b == '(' {
			depth++
		} else if b == ')' {
			depth--
			if depth == 0 {
				closeParen = pos
				break
			}
		}
		pos++
	}
	if closeParen < 0 || strings.TrimSpace(trimmed[closeParen+1:]) != "" {
		return "", "", nil, false
	}
	src, ok := extractImageDest(trimmed[altEnd+2 : closeParen])
	if !ok {
		return "", "", nil, false
	}
	rawAlt := strings.TrimSpace(trimmed[2:altEnd])
	var mediaKind protocol.MediaKind
	var captionRaw string
	if stem, ok := strings.CutSuffix(rawAlt, " (audio)"); ok {
		mediaKind = protocol.MediaKindAudio
		captionRaw = strings.TrimSpace(stem)
	} else if stem, ok := strings.CutSuffix(rawAlt, " (video)"); ok {
		mediaKind = protocol.MediaKindVideo
		captionRaw = strings.TrimSpace(stem)
	} else if stem, ok := strings.CutSuffix(rawAlt, " (image)"); ok {
		mediaKind = protocol.MediaKindImage
		captionRaw = strings.TrimSpace(stem)
	} else {
		mediaKind = protocol.MediaKindImage
		captionRaw = rawAlt
	}
	var caption *string
	if captionRaw != "" && !(mediaKind != protocol.MediaKindImage && captionRaw == "media") {
		c := captionRaw
		caption = &c
	}
	return mediaKind, src, caption, true
}

func compareImageSrc(img *protocol.CompareImage) string {
	if img == nil {
		return ""
	}
	if img.Url != nil {
		if u := strings.TrimSpace(*img.Url); u != "" {
			return u
		}
	}
	if img.Attachment != nil {
		if att := strings.TrimSpace(*img.Attachment); att != "" {
			return "/api/v1/attachment/" + att
		}
	}
	return ""
}

func compareSpecToBlockKind(spec protocol.CompareSpec) protocol.BlockKind {
	beforeLabel := "Before"
	if spec.Before != nil && spec.Before.Label != nil {
		if l := strings.TrimSpace(*spec.Before.Label); l != "" {
			beforeLabel = l
		}
	}
	afterLabel := "After"
	if spec.After != nil && spec.After.Label != nil {
		if l := strings.TrimSpace(*spec.After.Label); l != "" {
			afterLabel = l
		}
	}
	beforeAsset := compareImageSrc(spec.Before)
	afterImg := spec.After
	if afterImg == nil && spec.Before == nil {
		afterImg = spec.Image
	}
	afterAsset := compareImageSrc(afterImg)
	var title *string
	if spec.Title != nil && strings.TrimSpace(*spec.Title) != "" {
		t := *spec.Title
		title = &t
	}
	return protocol.BlockKind{
		Type: protocol.BlockKindTypeCompare,
		Compare: &protocol.BlockCompare{
			Title:       title,
			BeforeLabel: beforeLabel,
			AfterLabel:  afterLabel,
			BeforeAsset: beforeAsset,
			AfterAsset:  afterAsset,
		},
	}
}

func parseCompareComment(trimmed string) (protocol.BlockKind, bool) {
	rest, ok := strings.CutPrefix(trimmed, "<!-- compare:")
	if !ok {
		return protocol.BlockKind{}, false
	}
	inner, ok := strings.CutSuffix(rest, "-->")
	if !ok {
		return protocol.BlockKind{}, false
	}
	inner = strings.TrimSpace(inner)
	if strings.HasPrefix(inner, "{") {
		if spec, valid := protocol.ParseCompareSpec(inner); valid {
			return compareSpecToBlockKind(spec), true
		}
	}
	titleRaw := inner
	beforeLabel := "Before"
	afterLabel := "After"
	if idx := strings.LastIndexByte(inner, '('); idx >= 0 {
		rawTitle := inner[:idx]
		labels := inner[idx+1:]
		if labelsInner, ok := strings.CutSuffix(labels, ")"); ok {
			if beforeRaw, afterRaw, ok := strings.Cut(labelsInner, " vs "); ok {
				titleRaw = strings.TrimSpace(rawTitle)
				beforeLabel = strings.TrimSpace(beforeRaw)
				afterLabel = strings.TrimSpace(afterRaw)
			}
		}
	}
	var title *string
	if titleRaw != "" && titleRaw != "diff" {
		t := titleRaw
		title = &t
	}
	return protocol.BlockKind{
		Type: protocol.BlockKindTypeCompare,
		Compare: &protocol.BlockCompare{
			Title:       title,
			BeforeLabel: beforeLabel,
			AfterLabel:  afterLabel,
			BeforeAsset: "",
			AfterAsset:  "",
		},
	}, true
}

func parseColumnWidthRatio(header string) *protocol.JsNumber {
	rest, ok := strings.CutPrefix(strings.TrimSpace(header), "::: column")
	if !ok {
		return nil
	}
	cleaned := strings.TrimSpace(strings.TrimRight(strings.TrimLeft(strings.TrimSpace(rest), "{"), "}"))
	for _, token := range strings.Fields(cleaned) {
		if rawVal, ok := strings.CutPrefix(token, "width="); ok {
			unquoted := strings.Trim(rawVal, `"'`)
			if parsed, err := strconv.ParseFloat(unquoted, 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed > 0 {
				v := protocol.JsNumber(parsed)
				return &v
			}
		}
	}
	return nil
}

func formatColumnWidthRatio(ratio protocol.JsNumber) string {
	v := float64(ratio)
	if math.Abs(v-math.Round(v)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func takeFencedBody(lines []string, i int) ([]string, int) {
	var body []string
	inFence := false
	nestedDepth := 0
	for i < len(lines) {
		cur := lines[i]
		curTrimmed := strings.TrimSpace(cur)
		if strings.HasPrefix(curTrimmed, "```") {
			inFence = !inFence
		}
		if !inFence {
			if strings.HasPrefix(curTrimmed, "::: ") {
				nestedDepth++
			} else if curTrimmed == ":::" {
				if nestedDepth == 0 {
					return body, i + 1
				}
				nestedDepth--
			}
		}
		body = append(body, cur)
		i++
	}
	return body, i
}

func parseListLine(line string) (int, protocol.BlockKind, bool) {
	indent := 0
	for _, r := range line {
		if r == ' ' {
			indent++
		} else if r == '\t' {
			indent += 4
		} else {
			break
		}
	}
	trimmed := strings.TrimSpace(line)
	if rest, ok := strings.CutPrefix(trimmed, "- [x] "); ok {
		return indent, protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: strings.TrimSpace(rest)}}, true
	}
	if rest, ok := strings.CutPrefix(trimmed, "- [X] "); ok {
		return indent, protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: strings.TrimSpace(rest)}}, true
	}
	if rest, ok := strings.CutPrefix(trimmed, "- [ ] "); ok {
		return indent, protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: strings.TrimSpace(rest)}}, true
	}
	if rest, ok := strings.CutPrefix(trimmed, "- "); ok {
		return indent, protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: strings.TrimSpace(rest)}}, true
	}
	if rest, ok := strings.CutPrefix(trimmed, "* "); ok {
		return indent, protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: strings.TrimSpace(rest)}}, true
	}
	digits := 0
	for digits < len(trimmed) && trimmed[digits] >= '0' && trimmed[digits] <= '9' {
		digits++
	}
	if digits >= 1 && digits <= 9 {
		tail := trimmed[digits:]
		if rest, ok := strings.CutPrefix(tail, ". "); ok {
			return indent, protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: strings.TrimSpace(rest)}}, true
		}
		if rest, ok := strings.CutPrefix(tail, ") "); ok {
			return indent, protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: strings.TrimSpace(rest)}}, true
		}
	}
	return 0, protocol.BlockKind{}, false
}

type indentedBlock struct {
	indent int
	block  protocol.DocBlock
}

func nestListItems(items []indentedBlock) []protocol.DocBlock {
	type group struct {
		block  protocol.DocBlock
		nested []indentedBlock
	}
	var out []group
	hasBase := false
	base := 0
	for _, it := range items {
		if hasBase && len(out) > 0 && it.indent > base {
			out[len(out)-1].nested = append(out[len(out)-1].nested, it)
		} else {
			if !hasBase || it.indent < base {
				base = it.indent
				hasBase = true
			}
			out = append(out, group{block: it.block})
		}
	}
	res := make([]protocol.DocBlock, 0, len(out))
	for _, g := range out {
		b := g.block
		if len(g.nested) > 0 {
			kids := nestListItems(g.nested)
			b.Children = &kids
		}
		res = append(res, b)
	}
	return res
}

func isListItemKind(kind protocol.BlockKind) bool {
	return kind.Type == protocol.BlockKindTypeBulleted ||
		kind.Type == protocol.BlockKindTypeNumbered ||
		kind.Type == protocol.BlockKindTypeTodo
}

func splitFirstWhitespace(s string) (string, string) {
	for i, r := range s {
		if unicode.IsSpace(r) {
			return s[:i], strings.TrimSpace(s[i:])
		}
	}
	return s, ""
}

func parseFencedBlock(lang *string, code string) protocol.BlockKind {
	if lang != nil {
		rawLang := *lang
		head, rest := splitFirstWhitespace(rawLang)
		titlePtr := func() *string {
			if rest == "" {
				return nil
			}
			t := rest
			return &t
		}
		if strings.EqualFold(rawLang, "compare") {
			if spec, ok := protocol.ParseCompareSpec(code); ok {
				return compareSpecToBlockKind(spec)
			}
		}
		if strings.EqualFold(head, "svg-artifact") || strings.EqualFold(head, "svgartifact") {
			var parsed protocol.DocBlock
			if err := json.Unmarshal([]byte(code), &parsed); err == nil && parsed.Kind.Type == protocol.BlockKindTypeSvgArtifact {
				return parsed.Kind
			}
			return protocol.BlockKind{
				Type: protocol.BlockKindTypeSvgArtifact,
				SvgArtifact: &protocol.BlockSvgArtifact{
					Title:     titlePtr(),
					SvgMarkup: code,
				},
			}
		}
		if strings.EqualFold(head, "embed") {
			var parsed protocol.DocBlock
			if err := json.Unmarshal([]byte(code), &parsed); err == nil && parsed.Kind.Type == protocol.BlockKindTypeEmbed {
				return parsed.Kind
			}
			rawURL := ""
			for _, l := range splitMarkdownLines(code) {
				if t := strings.TrimSpace(l); t != "" {
					rawURL = t
					break
				}
			}
			var meta *protocol.EmbedMeta
			if m, err := ParseEmbedURL(rawURL); err == nil {
				meta = &m
			}
			return protocol.BlockKind{
				Type: protocol.BlockKindTypeEmbed,
				Embed: &protocol.BlockEmbed{
					Url:  rawURL,
					Meta: meta,
				},
			}
		}
		if strings.EqualFold(head, "dolly") || strings.EqualFold(head, "motion-scene") {
			return protocol.BlockKind{
				Type: protocol.BlockKindTypeMotionScene,
				MotionScene: &protocol.BlockMotionScene{
					Title:  titlePtr(),
					Source: code,
				},
			}
		}
		if strings.EqualFold(head, "widget") {
			var parsed protocol.DocBlock
			if err := json.Unmarshal([]byte(code), &parsed); err == nil && parsed.Kind.Type == protocol.BlockKindTypeWidget {
				return parsed.Kind
			}
		}
	}
	return protocol.BlockKind{
		Type: protocol.BlockKindTypeCode,
		Code: &protocol.BlockCode{
			Language: lang,
			Code:     code,
		},
	}
}

func startsBlockLine(lines []string, i int) bool {
	t := strings.TrimSpace(lines[i])
	if t == "" ||
		strings.HasPrefix(t, "#") ||
		strings.HasPrefix(t, "```") ||
		strings.HasPrefix(t, "$$") ||
		t == "::: columns" ||
		strings.HasPrefix(t, "::: columns ") ||
		strings.HasPrefix(t, "> ") ||
		t == ">" ||
		strings.HasPrefix(t, "<details") ||
		t == "---" ||
		t == "***" {
		return true
	}
	if _, _, ok := parseListLine(lines[i]); ok {
		return true
	}
	if _, _, _, ok := parseStandaloneMarkdownImage(t); ok {
		return true
	}
	if strings.HasPrefix(t, "<!-- compare:") {
		if _, ok := parseCompareComment(t); ok {
			return true
		}
	}
	if headers, ok := parsePipeRow(t); ok && i+1 < len(lines) {
		if _, sepOK := parseTableSeparator(lines[i+1], len(headers)); sepOK {
			return true
		}
	}
	return false
}

// MarkdownToBlocks converts Markdown text into a sequence of structured DocBlocks.
func MarkdownToBlocks(md string) []protocol.DocBlock {
	idx := 1
	lines := splitMarkdownLines(md)
	return parseMarkdownLines(lines, &idx)
}

func parseMarkdownLines(lines []string, idx *int) []protocol.DocBlock {
	blocks := make([]protocol.DocBlock, 0)
	nextID := func() string {
		id := fmt.Sprintf("b%d", *idx)
		*idx++
		return id
	}
	leaf := func(kind protocol.BlockKind) protocol.DocBlock {
		return protocol.DocBlock{
			ID:   nextID(),
			Kind: kind,
		}
	}

	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}
		if trimmed == "::: columns" || strings.HasPrefix(trimmed, "::: columns ") {
			i++
			columnsID := nextID()
			var columns []protocol.DocBlock
			for i < len(lines) {
				colLine := strings.TrimSpace(lines[i])
				if colLine == "" {
					i++
					continue
				}
				if colLine == ":::" {
					i++
					break
				}
				if colLine == "::: column" || strings.HasPrefix(colLine, "::: column ") || strings.HasPrefix(colLine, "::: column{") {
					widthRatio := parseColumnWidthRatio(colLine)
					columnID := nextID()
					i++
					colLines, next := takeFencedBody(lines, i)
					i = next
					colBlocks := parseMarkdownLines(colLines, idx)
					var children *[]protocol.DocBlock
					if len(colBlocks) > 0 {
						children = &colBlocks
					}
					columns = append(columns, protocol.DocBlock{
						ID: columnID,
						Kind: protocol.BlockKind{
							Type:   protocol.BlockKindTypeColumn,
							Column: &protocol.BlockColumn{WidthRatio: widthRatio},
						},
						Children: children,
					})
					continue
				}
				i++
			}
			if len(columns) > 0 {
				colsCopy := columns
				blocks = append(blocks, protocol.DocBlock{
					ID:       columnsID,
					Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeColumns},
					Children: &colsCopy,
				})
			}
			continue
		}
		if afterDetails, ok := strings.CutPrefix(trimmed, "<details"); ok {
			open := strings.HasPrefix(strings.TrimLeftFunc(afterDetails, unicode.IsSpace), "open")
			i++
			summary := ""
			var body []string
			depth := 0
			inFence := false
			for i < len(lines) {
				cur := lines[i]
				t := strings.TrimSpace(cur)
				i++
				if strings.HasPrefix(t, "```") {
					inFence = !inFence
				}
				if !inFence {
					if strings.HasPrefix(t, "<details") {
						depth++
					} else if t == "</details>" {
						if depth == 0 {
							break
						}
						depth--
					} else if depth == 0 && summary == "" && len(body) == 0 {
						if rest, ok := strings.CutPrefix(t, "<summary>"); ok {
							if inner, ok := strings.CutSuffix(rest, "</summary>"); ok {
								summary = strings.TrimSpace(inner)
								continue
							}
						}
					}
				}
				body = append(body, cur)
			}
			toggleID := nextID()
			kids := parseMarkdownLines(body, idx)
			var children *[]protocol.DocBlock
			if len(kids) > 0 {
				children = &kids
			}
			var collapsed *bool
			if !open {
				collapsed = boolPtr(true)
			}
			blocks = append(blocks, protocol.DocBlock{
				ID:        toggleID,
				Kind:      protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: summary}},
				Collapsed: collapsed,
				Children:  children,
			})
			continue
		}
		if trimmed == "---" || trimmed == "***" {
			blocks = append(blocks, leaf(protocol.BlockKind{Type: protocol.BlockKindTypeDivider}))
			i++
			continue
		}
		if restAfterOpen, ok := strings.CutPrefix(trimmed, "$$"); ok {
			var expression string
			if inline, hasClose := strings.CutSuffix(restAfterOpen, "$$"); hasClose && restAfterOpen != "" {
				i++
				expression = strings.TrimSpace(inline)
			} else {
				i++
				var exprLines []string
				for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "$$") {
					exprLines = append(exprLines, lines[i])
					i++
				}
				if i < len(lines) {
					i++
				}
				expression = strings.TrimSpace(strings.Join(exprLines, "\n"))
			}
			blocks = append(blocks, leaf(protocol.BlockKind{
				Type: protocol.BlockKindTypeMath,
				Math: &protocol.BlockMath{Expression: expression, Display: boolPtr(true)},
			}))
			continue
		}
		if fenceLang, ok := strings.CutPrefix(trimmed, "```"); ok {
			var lang *string
			if l := strings.TrimSpace(fenceLang); l != "" {
				lang = &l
			}
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimLeftFunc(lines[i], unicode.IsSpace), "```") {
				codeLines = append(codeLines, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			blocks = append(blocks, leaf(parseFencedBlock(lang, strings.Join(codeLines, "\n"))))
			continue
		}
		if strings.HasPrefix(trimmed, "<!-- compare:") {
			if compareKind, ok := parseCompareComment(trimmed); ok {
				blocks = append(blocks, leaf(compareKind))
				i++
				continue
			}
		}
		if mediaKind, src, caption, ok := parseStandaloneMarkdownImage(trimmed); ok {
			blocks = append(blocks, leaf(protocol.BlockKind{
				Type: protocol.BlockKindTypeMedia,
				Media: &protocol.BlockMedia{
					MediaKind: mediaKind,
					Src:       src,
					Caption:   caption,
				},
			}))
			i++
			continue
		}
		if headers, ok := parsePipeRow(trimmed); ok && i+1 < len(lines) {
			if aligns, sepOK := parseTableSeparator(lines[i+1], len(headers)); sepOK {
				i += 2
				rows := make([][]string, 0)
				for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
					row, rowOK := parsePipeRow(lines[i])
					if !rowOK {
						break
					}
					if len(row) < len(headers) {
						padded := make([]string, len(headers))
						copy(padded, row)
						row = padded
					} else if len(row) > len(headers) {
						row = row[:len(headers)]
					}
					rows = append(rows, row)
					i++
				}
				hasAlign := false
				for _, a := range aligns {
					if a != nil {
						hasAlign = true
						break
					}
				}
				var alignments *[]protocol.ColumnAlign
				if hasAlign {
					resolved := make([]protocol.ColumnAlign, len(aligns))
					for idxA, a := range aligns {
						if a != nil {
							resolved[idxA] = *a
						} else {
							resolved[idxA] = protocol.ColumnAlignLeft
						}
					}
					alignments = &resolved
				}
				blocks = append(blocks, leaf(protocol.BlockKind{
					Type: protocol.BlockKindTypeTable,
					Table: &protocol.BlockTable{
						Headers:    headers,
						Rows:       rows,
						Alignments: alignments,
					},
				}))
				continue
			}
		}
		if strings.HasPrefix(trimmed, "> ") || trimmed == ">" {
			var quoteLines []string
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				if rest, ok := strings.CutPrefix(t, "> "); ok {
					quoteLines = append(quoteLines, strings.TrimRightFunc(rest, unicode.IsSpace))
					i++
				} else if t == ">" {
					quoteLines = append(quoteLines, "")
					i++
				} else {
					break
				}
			}
			var attribution *string
			if len(quoteLines) > 0 {
				last := quoteLines[len(quoteLines)-1]
				if rest, ok := strings.CutPrefix(last, "— "); ok {
					if a := strings.TrimSpace(rest); a != "" {
						attribution = &a
					}
				} else if rest, ok := strings.CutPrefix(last, "-- "); ok {
					if a := strings.TrimSpace(rest); a != "" {
						attribution = &a
					}
				}
				if attribution != nil {
					quoteLines = quoteLines[:len(quoteLines)-1]
				}
			}
			blocks = append(blocks, leaf(protocol.BlockKind{
				Type: protocol.BlockKindTypeQuote,
				Quote: &protocol.BlockQuote{
					Text:        strings.Join(quoteLines, "\n"),
					Attribution: attribution,
				},
			}))
			continue
		}
		hashCount := 0
		for hashCount < len(trimmed) && trimmed[hashCount] == '#' {
			hashCount++
		}
		if hashCount >= 1 && hashCount <= 3 && hashCount < len(trimmed) && trimmed[hashCount] == ' ' {
			blocks = append(blocks, leaf(protocol.BlockKind{
				Type: protocol.BlockKindTypeHeading,
				Heading: &protocol.BlockHeading{
					Level: uint8(hashCount),
					Text:  strings.TrimSpace(trimmed[hashCount+1:]),
				},
			}))
			i++
			continue
		}
		if _, _, ok := parseListLine(line); ok {
			var items []indentedBlock
			for i < len(lines) {
				if indent, kind, ok := parseListLine(lines[i]); ok {
					items = append(items, indentedBlock{indent: indent, block: leaf(kind)})
					i++
					continue
				}
				if strings.TrimSpace(lines[i]) == "" {
					nextOff := -1
					for off := 0; i+off < len(lines); off++ {
						if strings.TrimSpace(lines[i+off]) != "" {
							nextOff = off
							break
						}
					}
					if nextOff > 0 {
						if _, _, nextIsList := parseListLine(lines[i+nextOff]); nextIsList {
							i += nextOff
							continue
						}
					}
				}
				break
			}
			blocks = append(blocks, nestListItems(items)...)
			continue
		}

		para := []string{strings.TrimRightFunc(line, unicode.IsSpace)}
		i++
		for i < len(lines) && !startsBlockLine(lines, i) {
			para = append(para, strings.TrimRightFunc(lines[i], unicode.IsSpace))
			i++
		}
		blocks = append(blocks, leaf(protocol.BlockKind{
			Type:  protocol.BlockKindTypeProse,
			Prose: &protocol.BlockText{Text: strings.Join(para, "\n")},
		}))
	}
	return blocks
}

func indentLines(text string, pad int) string {
	prefix := strings.Repeat(" ", pad)
	lines := splitMarkdownLines(text)
	out := make([]string, len(lines))
	for i, l := range lines {
		if l == "" {
			out[i] = ""
		} else {
			out[i] = prefix + l
		}
	}
	return strings.Join(out, "\n")
}

func listItemMarkdown(block *protocol.DocBlock, ordinal uint32) string {
	var marker, text string
	switch block.Kind.Type {
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted == nil {
			return ""
		}
		marker = "- "
		text = block.Kind.Bulleted.Text
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered == nil {
			return ""
		}
		n := ordinal
		if n < 1 {
			n = 1
		}
		marker = fmt.Sprintf("%d. ", n)
		text = block.Kind.Numbered.Text
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo == nil {
			return ""
		}
		if block.Kind.Todo.Checked {
			marker = "- [x] "
		} else {
			marker = "- [ ] "
		}
		text = block.Kind.Todo.Text
	default:
		return ""
	}
	out := marker + text
	if block.Children != nil && len(*block.Children) > 0 {
		pad := 2
		if block.Kind.Type == protocol.BlockKindTypeNumbered {
			pad = len(marker)
		}
		out += "\n" + indentLines(BlocksToMarkdown(*block.Children), pad)
	}
	return out
}

type markdownPart struct {
	listItem bool
	text     string
}

type compareMarkdownJSONImage struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

type compareMarkdownJSONSpec struct {
	Title  *string                  `json:"title"`
	Before compareMarkdownJSONImage `json:"before"`
	After  compareMarkdownJSONImage `json:"after"`
}

func pushBlockMarkdown(block *protocol.DocBlock, ordinal uint32, out *[]markdownPart) {
	if isListItemKind(block.Kind) {
		*out = append(*out, markdownPart{
			listItem: true,
			text:     listItemMarkdown(block, ordinal),
		})
		return
	}
	var parts []string
	childrenInline := false
	pushBlockBodyMarkdown(block, &parts, &childrenInline)
	for _, p := range parts {
		*out = append(*out, markdownPart{listItem: false, text: p})
	}
	if !childrenInline && block.Children != nil && len(*block.Children) > 0 {
		children := *block.Children
		ordinals := BlockListOrdinals(children)
		for i := range children {
			pushBlockMarkdown(&children[i], ordinals[i], out)
		}
	}
}

func pushBlockBodyMarkdown(block *protocol.DocBlock, out *[]string, childrenInline *bool) {
	var children []protocol.DocBlock
	if block.Children != nil {
		children = *block.Children
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil && strings.TrimSpace(block.Kind.Prose.Text) != "" {
			*out = append(*out, block.Kind.Prose.Text)
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			lvl := int(block.Kind.Heading.Level)
			if lvl < 1 {
				lvl = 1
			} else if lvl > 6 {
				lvl = 6
			}
			*out = append(*out, strings.Repeat("#", lvl)+" "+block.Kind.Heading.Text)
		}
	case protocol.BlockKindTypeBulleted, protocol.BlockKindTypeNumbered, protocol.BlockKindTypeTodo:
		// Handled by listItemMarkdown.
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			if block.Kind.Callout.Title != nil {
				*out = append(*out, fmt.Sprintf("> **%s**\n> %s", *block.Kind.Callout.Title, block.Kind.Callout.Text))
			} else {
				*out = append(*out, "> "+block.Kind.Callout.Text)
			}
		}
	case protocol.BlockKindTypeCode:
		if block.Kind.Code != nil {
			lang := ""
			if block.Kind.Code.Language != nil {
				lang = *block.Kind.Code.Language
			}
			*out = append(*out, fmt.Sprintf("```%s\n%s\n```", lang, block.Kind.Code.Code))
		}
	case protocol.BlockKindTypeDivider, protocol.BlockKindTypePageBreak:
		*out = append(*out, "---")
	case protocol.BlockKindTypeBaseEmbed:
		if block.Kind.BaseEmbed != nil {
			*out = append(*out, fmt.Sprintf("![[note:%s]]", block.Kind.BaseEmbed.NoteId))
		}
	case protocol.BlockKindTypeIssueCard:
		if block.Kind.IssueCard != nil {
			*out = append(*out, fmt.Sprintf("![[issue:%s]]", block.Kind.IssueCard.IssueId))
		}
	case protocol.BlockKindTypeIssueList:
		label := "all"
		if block.Kind.IssueList != nil && block.Kind.IssueList.Repo != nil {
			label = *block.Kind.IssueList.Repo
		}
		*out = append(*out, fmt.Sprintf("<!-- issue-list:%s -->", label))
	case protocol.BlockKindTypeKpi:
		if block.Kind.Kpi != nil {
			lines := make([]string, 0, len(block.Kind.Kpi.Items))
			for _, it := range block.Kind.Kpi.Items {
				lines = append(lines, fmt.Sprintf("- **%s**: %s", it.Label, it.Value))
			}
			*out = append(*out, strings.Join(lines, "\n"))
		}
	case protocol.BlockKindTypeDiagram:
		if block.Kind.Diagram != nil {
			*out = append(*out, fmt.Sprintf("```mermaid\n%s\n```", block.Kind.Diagram.Source))
		}
	case protocol.BlockKindTypeChart:
		title := "chart"
		if block.Kind.Chart != nil && block.Kind.Chart.Title != nil {
			title = *block.Kind.Chart.Title
		}
		*out = append(*out, fmt.Sprintf("<!-- chart:%s -->", title))
	case protocol.BlockKindTypeCompare:
		if block.Kind.Compare != nil {
			c := block.Kind.Compare
			if strings.TrimSpace(c.BeforeAsset) != "" || strings.TrimSpace(c.AfterAsset) != "" {
				spec := compareMarkdownJSONSpec{
					Title:  c.Title,
					Before: compareMarkdownJSONImage{URL: c.BeforeAsset, Label: c.BeforeLabel},
					After:  compareMarkdownJSONImage{URL: c.AfterAsset, Label: c.AfterLabel},
				}
				raw, _ := json.MarshalIndent(spec, "", "  ")
				*out = append(*out, fmt.Sprintf("```compare\n%s\n```", string(raw)))
			} else {
				title := "diff"
				if c.Title != nil {
					title = *c.Title
				}
				*out = append(*out, fmt.Sprintf("<!-- compare:%s (%s vs %s) -->", title, c.BeforeLabel, c.AfterLabel))
			}
		}
	case protocol.BlockKindTypeMedia:
		if block.Kind.Media != nil {
			m := block.Kind.Media
			var md strings.Builder
			if m.MediaKind == protocol.MediaKindImage {
				capStr := ""
				if m.Caption != nil {
					capStr = *m.Caption
				}
				fmt.Fprintf(&md, "![%s](%s)", capStr, m.Src)
			} else {
				capStr := "media"
				if m.Caption != nil {
					capStr = *m.Caption
				}
				fmt.Fprintf(&md, "![%s (%s)](%s)", capStr, m.MediaKind, m.Src)
			}
			if m.Annotations != nil && len(*m.Annotations) > 0 {
				for _, ann := range *m.Annotations {
					fmt.Fprintf(&md, "\n- [#%d %s · %s] %s", ann.Number, ann.Severity, ann.Status, ann.Title)
				}
			}
			*out = append(*out, md.String())
		}
	case protocol.BlockKindTypePreview:
		if block.Kind.Preview != nil {
			title := "preview"
			if block.Kind.Preview.Title != nil {
				title = *block.Kind.Preview.Title
			}
			*out = append(*out, fmt.Sprintf("<!-- preview:%s (%s) -->", title, block.Kind.Preview.Entry))
		}
	case protocol.BlockKindTypeColumns:
		*childrenInline = true
		lines := []string{"::: columns"}
		for i := range children {
			col := &children[i]
			var ratio *protocol.JsNumber
			if col.Kind.Type == protocol.BlockKindTypeColumn && col.Kind.Column != nil {
				ratio = col.Kind.Column.WidthRatio
			}
			if ratio != nil {
				lines = append(lines, "::: column width="+formatColumnWidthRatio(*ratio))
			} else {
				lines = append(lines, "::: column")
			}
			var inner string
			if col.Kind.Type == protocol.BlockKindTypeColumn {
				if col.Children != nil {
					inner = BlocksToMarkdown(*col.Children)
				}
			} else {
				inner = BlocksToMarkdown([]protocol.DocBlock{*col})
			}
			if inner != "" {
				lines = append(lines, inner)
			}
			lines = append(lines, ":::")
		}
		lines = append(lines, ":::")
		*out = append(*out, strings.Join(lines, "\n"))
	case protocol.BlockKindTypeColumn:
		// Handled by Columns container.
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			qLines := splitMarkdownLines(block.Kind.Quote.Text)
			lines := make([]string, 0, len(qLines)+1)
			for _, l := range qLines {
				lines = append(lines, "> "+l)
			}
			if len(lines) == 0 {
				lines = append(lines, ">")
			}
			if block.Kind.Quote.Attribution != nil {
				if attr := strings.TrimSpace(*block.Kind.Quote.Attribution); attr != "" {
					lines = append(lines, "> — "+attr)
				}
			}
			*out = append(*out, strings.Join(lines, "\n"))
		}
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			*childrenInline = true
			openTag := "<details open>"
			if block.Collapsed != nil && *block.Collapsed {
				openTag = "<details>"
			}
			body := BlocksToMarkdown(children)
			if body == "" {
				*out = append(*out, fmt.Sprintf("%s\n<summary>%s</summary>\n</details>", openTag, block.Kind.Toggle.Title))
			} else {
				*out = append(*out, fmt.Sprintf("%s\n<summary>%s</summary>\n\n%s\n</details>", openTag, block.Kind.Toggle.Title, body))
			}
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil && len(block.Kind.Table.Headers) > 0 {
			tbl := block.Kind.Table
			formatRow := func(row []string) string {
				cells := make([]string, len(tbl.Headers))
				for idx := range tbl.Headers {
					val := ""
					if idx < len(row) {
						val = row[idx]
					}
					cells[idx] = formatTableCell(val)
				}
				return "| " + strings.Join(cells, " | ") + " |"
			}
			tableLines := make([]string, 0, len(tbl.Rows)+2)
			tableLines = append(tableLines, formatRow(tbl.Headers))
			sep := make([]string, len(tbl.Headers))
			for idx := range tbl.Headers {
				s := "---"
				if tbl.Alignments != nil && idx < len(*tbl.Alignments) {
					switch (*tbl.Alignments)[idx] {
					case protocol.ColumnAlignLeft:
						s = ":---"
					case protocol.ColumnAlignCenter:
						s = ":---:"
					case protocol.ColumnAlignRight:
						s = "---:"
					}
				}
				sep[idx] = s
			}
			tableLines = append(tableLines, "| "+strings.Join(sep, " | ")+" |")
			for _, row := range tbl.Rows {
				tableLines = append(tableLines, formatRow(row))
			}
			*out = append(*out, strings.Join(tableLines, "\n"))
		}
	case protocol.BlockKindTypeBookmark:
		if block.Kind.Bookmark != nil {
			bm := block.Kind.Bookmark
			label := bm.Url
			if bm.Title != nil && *bm.Title != "" {
				label = *bm.Title
			}
			if bm.Description != nil && *bm.Description != "" {
				*out = append(*out, fmt.Sprintf("[%s](%s) — %s", label, bm.Url, *bm.Description))
			} else {
				*out = append(*out, fmt.Sprintf("[%s](%s)", label, bm.Url))
			}
		}
	case protocol.BlockKindTypeToc:
		*out = append(*out, "<!-- toc -->")
	case protocol.BlockKindTypeMath:
		if block.Kind.Math != nil {
			display := true
			if block.Kind.Math.Display != nil {
				display = *block.Kind.Math.Display
			}
			if display {
				*out = append(*out, fmt.Sprintf("$$\n%s\n$$", block.Kind.Math.Expression))
			} else {
				*out = append(*out, fmt.Sprintf("$%s$", block.Kind.Math.Expression))
			}
		}
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil {
			sa := block.Kind.SvgArtifact
			if sa.Steps != nil || sa.Annotations != nil || sa.WidgetSpec != nil {
				raw, err := json.MarshalIndent(block, "", "  ")
				if err != nil {
					*out = append(*out, fmt.Sprintf("```svg-artifact\n%s\n```", sa.SvgMarkup))
				} else {
					*out = append(*out, fmt.Sprintf("```svg-artifact\n%s\n```", string(raw)))
				}
			} else if sa.Title != nil && strings.TrimSpace(*sa.Title) != "" {
				*out = append(*out, fmt.Sprintf("```svg-artifact %s\n%s\n```", strings.TrimSpace(*sa.Title), sa.SvgMarkup))
			} else {
				*out = append(*out, fmt.Sprintf("```svg-artifact\n%s\n```", sa.SvgMarkup))
			}
		}
	case protocol.BlockKindTypeEmbed:
		raw, _ := json.MarshalIndent(block, "", "  ")
		*out = append(*out, fmt.Sprintf("```embed\n%s\n```", string(raw)))
	case protocol.BlockKindTypeMotionScene:
		if block.Kind.MotionScene != nil {
			ms := block.Kind.MotionScene
			if ms.Title != nil && strings.TrimSpace(*ms.Title) != "" {
				*out = append(*out, fmt.Sprintf("```dolly %s\n%s\n```", strings.TrimSpace(*ms.Title), ms.Source))
			} else {
				*out = append(*out, fmt.Sprintf("```dolly\n%s\n```", ms.Source))
			}
		}
	case protocol.BlockKindTypeWidget:
		raw, _ := json.MarshalIndent(block, "", "  ")
		*out = append(*out, fmt.Sprintf("```widget\n%s\n```", string(raw)))
	}
}

// BlocksToMarkdown renders structured DocBlocks into readable Markdown.
func BlocksToMarkdown(blocks []protocol.DocBlock) string {
	ordinals := BlockListOrdinals(blocks)
	var parts []markdownPart
	for i := range blocks {
		pushBlockMarkdown(&blocks[i], ordinals[i], &parts)
	}
	var out strings.Builder
	prevList := false
	for _, part := range parts {
		if part.text == "" {
			continue
		}
		if out.Len() > 0 {
			if prevList && part.listItem {
				out.WriteByte('\n')
			} else {
				out.WriteString("\n\n")
			}
		}
		out.WriteString(part.text)
		prevList = part.listItem
	}
	return out.String()
}
