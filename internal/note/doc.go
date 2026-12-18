package note

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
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

func isListItemKind(kind protocol.BlockKind) bool {
	return kind.Type == protocol.BlockKindTypeBulleted ||
		kind.Type == protocol.BlockKindTypeNumbered ||
		kind.Type == protocol.BlockKindTypeTodo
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
	for idx := range s {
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

func collapseWhitespace(raw string) string { return core.CollapseWhitespace(raw) }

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

// BaseDateBounds describes parsed start/end bounds for a Base date cell value.
type BaseDateBounds struct {
	IsRange bool    `json:"isRange"`
	Start   *string `json:"start,omitempty"`
	End     *string `json:"end,omitempty"`
}

// BaseRatingRange describes min/max bounds for a Base rating column.
type BaseRatingRange struct {
	Min protocol.JsNumber `json:"min"`
	Max protocol.JsNumber `json:"max"`
}

// VerifyMethod classifies how an acceptance criterion row is verified.
type VerifyMethod string

const (
	VerifyMethodTest   VerifyMethod = "test"
	VerifyMethodVdp    VerifyMethod = "vdp"
	VerifyMethodManual VerifyMethod = "manual"
)

func ParseVerifyMethod(s string) (VerifyMethod, bool) {
	switch VerifyMethod(s) {
	case VerifyMethodTest, VerifyMethodVdp, VerifyMethodManual:
		return VerifyMethod(s), true
	default:
		return "", false
	}
}

func (m *VerifyMethod) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VerifyMethod", ParseVerifyMethod, m)
}

// AcceptanceCheck is a worker verdict written into an acceptance table row.
type AcceptanceCheck struct {
	Row     string                    `json:"row"`
	Result  protocol.AcceptanceResult `json:"result"`
	Proof   string                    `json:"proof"`
	Compare []protocol.ComparePair    `json:"compare,omitempty"`
}
