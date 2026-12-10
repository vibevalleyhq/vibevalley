package note

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"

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
