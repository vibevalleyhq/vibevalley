package note

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"cmp"
	"slices"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/canvas"
)

const (
	docExcerptMaxChars = 220
	outlineMaxItems    = 5
	baseMaxCols        = 3
	baseMaxRows        = 3
	canvasMaxShapes    = 24
)

// ExtractNotePreview extracts a compact, typed NotePreview from a note's relative file map (`path -> bytes`).
func extractNotePreview(noteType protocol.NoteType, files map[string][]byte) protocol.NotePreview {
	switch noteType {
	case protocol.NoteTypeDoc:
		return extractDocPreview(files)
	case protocol.NoteTypeBase:
		return extractBasePreview(files)
	case protocol.NoteTypeCanvas:
		return extractCanvasPreview(files)
	case protocol.NoteTypeMedia:
		return extractMediaPreview(files)
	default:
		return extractDocPreview(files)
	}
}

// PreviewFrameAsset returns the relative `asset/...` path referenced by preview, if any.
func previewFrameAsset(preview protocol.NotePreview) (string, bool) {
	if preview.Tag == protocol.NotePreviewTagMedia && preview.Media != nil && preview.Media.FrameAsset != nil {
		return *preview.Media.FrameAsset, true
	}
	return "", false
}

// SetPreviewFramePath attaches a resolved absolute local framePath onto visual preview variants.
func setPreviewFramePath(preview *protocol.NotePreview, path *string) {
	if preview != nil && preview.Tag == protocol.NotePreviewTagMedia && preview.Media != nil {
		preview.Media.FramePath = path
	}
}

func readPreviewText(files map[string][]byte, path string) (string, bool) {
	if files == nil {
		return "", false
	}
	b, ok := files[path]
	if !ok || !utf8.Valid(b) {
		return "", false
	}
	return string(b), true
}

func truncatePreviewChars(raw string, maxChars int) string {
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

func collapseWS(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

func cleanPreviewOpt(raw *string, maxChars int) *string {
	if raw == nil {
		return nil
	}
	s := collapseWS(*raw)
	if s == "" {
		return nil
	}
	t := truncatePreviewChars(s, maxChars)
	return &t
}

func isRasterImageAsset(path string) bool {
	zone, err := validateNotePath(path)
	if err != nil || zone != notePathZoneAsset {
		return false
	}
	switch inferMIME(path) {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func firstImageAsset(files map[string][]byte, preferredPrefixes ...string) *string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, pref := range preferredPrefixes {
		for _, p := range keys {
			if strings.HasPrefix(p, pref) && isRasterImageAsset(p) {
				v := p
				return &v
			}
		}
	}
	for _, p := range keys {
		if isRasterImageAsset(p) {
			v := p
			return &v
		}
	}
	return nil
}

func validReferencedImage(files map[string][]byte, candidate string) *string {
	trimmed := strings.TrimPrefix(strings.TrimSpace(candidate), "./")
	if _, exists := files[trimmed]; exists && isRasterImageAsset(trimmed) {
		return &trimmed
	}
	return nil
}

func round3JS(v float64) protocol.JsNumber {
	return protocol.JsNumber(math.Round(v*1000.0) / 1000.0)
}

func withoutEmbedSections(blocks []protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for _, b := range blocks {
		if b.Kind.Type == protocol.BlockKindTypeBaseEmbed {
			if len(out) > 0 && out[len(out)-1].Kind.Type == protocol.BlockKindTypeHeading {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, b)
	}
	return out
}

func collectDocPreviewSummary(
	blocks []protocol.DocBlock,
	heading **string,
	excerptParts *[]string,
	outline *[]protocol.NotePreviewOutlineItem,
	blockCount *uint32,
	slideCount *uint32,
) {
	for i := range blocks {
		block := &blocks[i]
		*blockCount++
		if block.Kind.Type == protocol.BlockKindTypePageBreak {
			*slideCount++
		} else {
			recordPreviewHeadingAndExcerpt(block, heading, excerptParts)
			if len(*outline) < outlineMaxItems {
				if item, ok := previewOutlineItem(block); ok {
					*outline = append(*outline, item)
				}
			}
		}
		if block.Children != nil {
			collectDocPreviewSummary(*block.Children, heading, excerptParts, outline, blockCount, slideCount)
		}
	}
}

func recordPreviewHeadingAndExcerpt(block *protocol.DocBlock, heading **string, excerptParts *[]string) {
	var raw string
	switch block.Kind.Type {
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil && *heading == nil {
			if clean := collapseWS(block.Kind.Heading.Text); clean != "" {
				t := truncatePreviewChars(clean, 80)
				*heading = &t
			}
		}
		return
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			raw = block.Kind.Prose.Text
		}
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			raw = block.Kind.Callout.Text
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			raw = block.Kind.Quote.Text
		}
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			raw = block.Kind.Toggle.Title
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			raw = block.Kind.Bulleted.Text
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			raw = block.Kind.Numbered.Text
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			raw = block.Kind.Todo.Text
		}
	case protocol.BlockKindTypeKpi:
		if item, ok := outlineItemKPI(block.Kind.Kpi); ok && len(*excerptParts) < 4 {
			*excerptParts = append(*excerptParts, item.Text)
		}
		return
	}
	if len(*excerptParts) >= 4 {
		return
	}
	if clean := collapseWS(raw); clean != "" {
		*excerptParts = append(*excerptParts, clean)
	}
}

func previewOutlineItem(block *protocol.DocBlock) (protocol.NotePreviewOutlineItem, bool) {
	if block.Kind.Type == protocol.BlockKindTypeMotionScene {
		if block.Kind.MotionScene == nil {
			return protocol.NotePreviewOutlineItem{}, false
		}
		summary := optionalCollapsed(block.Kind.MotionScene.Title, "Motion Scene")
		return protocol.NotePreviewOutlineItem{Depth: 0, Text: truncatePreviewChars(summary, 80), Kind: "motionScene"}, true
	}
	item, ok := outlineItemForDocBlock(block)
	if !ok {
		return protocol.NotePreviewOutlineItem{}, false
	}
	item.Text = truncatePreviewChars(item.Text, 80)
	return item, true
}

func extractDocPreview(files map[string][]byte) protocol.NotePreview {
	var blocks []protocol.DocBlock
	if rawJSON, ok := readPreviewText(files, "structure/doc.json"); ok {
		if doc, err := ParseDocDocument(rawJSON); err == nil {
			blocks = withoutEmbedSections(doc.Blocks)
		}
	}
	var heading *string
	var excerptParts []string
	outline := make([]protocol.NotePreviewOutlineItem, 0, outlineMaxItems)
	var blockCount uint32
	slideCount := uint32(1)
	collectDocPreviewSummary(blocks, &heading, &excerptParts, &outline, &blockCount, &slideCount)
	excerpt := truncatePreviewChars(strings.Join(excerptParts, " "), docExcerptMaxChars)
	return protocol.NotePreview{
		Tag: protocol.NotePreviewTagDoc,
		Doc: &protocol.NotePreviewDoc{
			Heading:    heading,
			Excerpt:    excerpt,
			BlockCount: blockCount,
			SlideCount: slideCount,
			Outline:    outline,
		},
	}
}

func resolveOptionLabel(col *protocol.BaseColumn, raw string) string {
	if col.Options != nil {
		for _, opt := range *col.Options {
			if opt.Value == raw && opt.Label != nil {
				if t := strings.TrimSpace(*opt.Label); t != "" {
					return t
				}
			}
		}
	}
	return raw
}

func previewCellText(col *protocol.BaseColumn, cell protocol.BaseCellValue) string {
	switch cell.Tag {
	case protocol.BaseCellValueTagText:
		return resolveOptionLabel(col, cell.Text)
	case protocol.BaseCellValueTagStrings:
		out := make([]string, len(cell.Strings))
		for i, item := range cell.Strings {
			out[i] = resolveOptionLabel(col, item)
		}
		return strings.Join(out, ", ")
	case protocol.BaseCellValueTagBool:
		if cell.Bool {
			return "✓"
		}
		return "—"
	default:
		return CellAsText(cell)
	}
}

func extractBasePreview(files map[string][]byte) protocol.NotePreview {
	empty := protocol.NotePreview{
		Tag: protocol.NotePreviewTagBase,
		Base: &protocol.NotePreviewBase{
			Columns: []string{},
			Rows:    [][]string{},
		},
	}
	raw, ok := readPreviewText(files, "structure/base.json")
	if !ok {
		return empty
	}
	doc, err := ParseBaseDocument(raw)
	if err != nil || len(doc.Sheets) == 0 {
		return empty
	}
	sheet := &doc.Sheets[0]
	colCount := min(len(sheet.Columns), baseMaxCols)
	previewCols := sheet.Columns[:colCount]
	columns := make([]string, colCount)
	for i := range previewCols {
		columns[i] = previewCols[i].Name
	}

	rowLimit := min(len(sheet.Rows), baseMaxRows)
	rows := make([][]string, 0, rowLimit)
	for i := range rowLimit {
		evaluated := EvaluateRowFormulas(sheet.Columns, sheet.Rows[i])
		vals := make([]string, colCount)
		for ci := range previewCols {
			if cell, exists := evaluated.Cells[previewCols[ci].ID]; exists {
				vals[ci] = previewCellText(&previewCols[ci], cell)
			}
		}
		rows = append(rows, vals)
	}
	sheetName := sheet.Name
	return protocol.NotePreview{
		Tag: protocol.NotePreviewTagBase,
		Base: &protocol.NotePreviewBase{
			SheetName: cleanPreviewOpt(&sheetName, 64),
			Columns:   columns,
			Rows:      rows,
			TotalRows: uint32(len(sheet.Rows)),
			TotalCols: uint32(len(sheet.Columns)),
		},
	}
}

func extractCanvasPreview(files map[string][]byte) protocol.NotePreview {
	empty := protocol.NotePreview{
		Tag:    protocol.NotePreviewTagCanvas,
		Canvas: &protocol.NotePreviewCanvas{Shapes: []protocol.NotePreviewMinimapShape{}},
	}
	raw, ok := readPreviewText(files, "structure/board.json")
	if !ok || strings.TrimSpace(raw) == "" {
		return empty
	}
	board, err := canvas.ParseBoardJSON(raw)
	if err != nil {
		return empty
	}
	theme := cleanPreviewOpt(board.Theme, 32)
	elems := append([]canvas.ElementRecord(nil), board.Elements...)
	slices.SortFunc(elems, func(a, b canvas.ElementRecord) int { return cmp.Compare(a.ID, b.ID) })

	shapes := make([]protocol.NotePreviewMinimapShape, 0, min(len(elems), canvasMaxShapes))
	for i := range elems {
		if len(shapes) >= canvasMaxShapes {
			break
		}
		el := &elems[i]
		rect, _ := el.Rect()
		w := rect.W
		if w <= 0 {
			w = 40
		}
		h := rect.H
		if h <= 0 {
			h = 24
		}
		kind := "rect"
		if el.Kind != nil && el.Kind.KindName() != "" {
			kind = el.Kind.KindName()
		}
		var label *string
		if title := strings.TrimSpace(el.DisplayTitle()); title != "" {
			label = cleanPreviewOpt(&title, 40)
		}
		shapes = append(shapes, protocol.NotePreviewMinimapShape{
			X:     round3JS(rect.X),
			Y:     round3JS(rect.Y),
			W:     round3JS(w),
			H:     round3JS(h),
			Kind:  kind,
			Label: label,
		})
	}

	return protocol.NotePreview{
		Tag: protocol.NotePreviewTagCanvas,
		Canvas: &protocol.NotePreviewCanvas{
			Shapes:    shapes,
			NodeCount: uint32(len(board.Elements)),
			Theme:     theme,
		},
	}
}

func extractMediaPreview(files map[string][]byte) protocol.NotePreview {
	mediaKind := "audio"
	var caption *string
	var durationSec *protocol.JsNumber
	var frameAsset *string

	if raw, ok := readPreviewText(files, mediaFilePath); ok {
		if doc, err := parseMediaDocument(raw); err == nil {
			mediaKind = doc.MediaKind
			c := doc.Caption
			caption = cleanPreviewOpt(&c, 160)
			if doc.DurationSec != nil {
				d := round3JS(*doc.DurationSec)
				durationSec = &d
			}
			if doc.PosterAsset != nil {
				frameAsset = validReferencedImage(files, *doc.PosterAsset)
			}
		}
	}
	if frameAsset == nil {
		frameAsset = firstImageAsset(files, "asset/image/", "asset/frames/")
	}

	return protocol.NotePreview{
		Tag: protocol.NotePreviewTagMedia,
		Media: &protocol.NotePreviewMedia{
			MediaKind:   mediaKind,
			Caption:     caption,
			DurationSec: durationSec,
			FrameAsset:  frameAsset,
		},
	}
}
