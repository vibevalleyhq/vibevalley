package note

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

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
func ExtractNotePreview(noteType protocol.NoteType, files map[string][]byte) protocol.NotePreview {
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
func PreviewFrameAsset(preview protocol.NotePreview) (string, bool) {
	if preview.Tag == protocol.NotePreviewTagMedia && preview.Media != nil && preview.Media.FrameAsset != nil {
		return *preview.Media.FrameAsset, true
	}
	return "", false
}

// SetPreviewFramePath attaches a resolved absolute local framePath onto visual preview variants.
func SetPreviewFramePath(preview *protocol.NotePreview, path *string) {
	if preview != nil && preview.Tag == protocol.NotePreviewTagMedia && preview.Media != nil {
		preview.Media.FramePath = path
	}
}

// SummaryFromNotePreview derives a lightweight single-string summary from a cached NotePreview.
func SummaryFromNotePreview(preview protocol.NotePreview) string {
	switch preview.Tag {
	case protocol.NotePreviewTagDoc:
		if preview.Doc == nil {
			return ""
		}
		h := ""
		if preview.Doc.Heading != nil {
			h = strings.TrimSpace(*preview.Doc.Heading)
		}
		e := strings.TrimSpace(preview.Doc.Excerpt)
		if h != "" && e != "" {
			return h + "\n" + e
		}
		if h != "" {
			return h
		}
		return preview.Doc.Excerpt
	case protocol.NotePreviewTagBase:
		if preview.Base != nil && preview.Base.SheetName != nil {
			return *preview.Base.SheetName
		}
		return ""
	case protocol.NotePreviewTagCanvas:
		if preview.Canvas == nil {
			return ""
		}
		var labels []string
		for _, s := range preview.Canvas.Shapes {
			if s.Label != nil {
				if l := strings.TrimSpace(*s.Label); l != "" {
					labels = append(labels, l)
				}
			}
		}
		return strings.Join(labels, " · ")
	case protocol.NotePreviewTagMedia:
		if preview.Media != nil && preview.Media.Caption != nil {
			return *preview.Media.Caption
		}
		return ""
	default:
		return ""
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
	zone, err := ValidateNotePath(path)
	if err != nil || zone != NotePathZoneAsset {
		return false
	}
	switch InferMIME(path) {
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

type docPreviewCollector struct {
	heading      *string
	excerptParts []string
	outline      []protocol.NotePreviewOutlineItem
	blockCount   uint32
	slideCount   uint32
}

func (c *docPreviewCollector) addExcerpt(raw string) {
	if len(c.excerptParts) >= 4 {
		return
	}
	if clean := collapseWS(raw); clean != "" {
		c.excerptParts = append(c.excerptParts, clean)
	}
}

func (c *docPreviewCollector) addOutline(depth uint32, kind, raw string, checked *bool) {
	if len(c.outline) >= outlineMaxItems {
		return
	}
	if clean := collapseWS(raw); clean != "" {
		c.outline = append(c.outline, protocol.NotePreviewOutlineItem{
			Depth:   depth,
			Text:    truncatePreviewChars(clean, 80),
			Kind:    kind,
			Checked: checked,
		})
	}
}

func (c *docPreviewCollector) collectBlocks(blocks []protocol.DocBlock) {
	for _, block := range blocks {
		c.blockCount++
		c.collectBlock(block.Kind)
		if block.Children != nil {
			c.collectBlocks(*block.Children)
		}
	}
}

func (c *docPreviewCollector) collectBlock(k protocol.BlockKind) {
	switch k.Type {
	case protocol.BlockKindTypeHeading:
		if k.Heading != nil {
			if clean := collapseWS(k.Heading.Text); clean != "" {
				if c.heading == nil {
					t := truncatePreviewChars(clean, 80)
					c.heading = &t
				}
				c.addOutline(uint32(k.Heading.Level), "heading", clean, nil)
			}
		}
	case protocol.BlockKindTypeTodo:
		if k.Todo != nil {
			chk := k.Todo.Checked
			c.addOutline(1, "todo", k.Todo.Text, &chk)
			c.addExcerpt(k.Todo.Text)
		}
	case protocol.BlockKindTypePageBreak:
		c.slideCount++
	case protocol.BlockKindTypeKpi:
		if summary := summarizeKPIBlock(k.Kpi); summary != "" {
			c.addOutline(0, "kpi", summary, nil)
			c.addExcerpt(summary)
		}
	default:
		if text, ok := docBlockExcerptText(k); ok {
			c.addExcerpt(text)
			return
		}
		if kind, label := docRichBlockOutline(k); label != "" {
			c.addOutline(0, kind, label, nil)
		}
	}
}

func docBlockExcerptText(k protocol.BlockKind) (string, bool) {
	switch k.Type {
	case protocol.BlockKindTypeProse:
		if k.Prose != nil {
			return k.Prose.Text, true
		}
	case protocol.BlockKindTypeCallout:
		if k.Callout != nil {
			return k.Callout.Text, true
		}
	case protocol.BlockKindTypeQuote:
		if k.Quote != nil {
			return k.Quote.Text, true
		}
	case protocol.BlockKindTypeToggle:
		if k.Toggle != nil {
			return k.Toggle.Title, true
		}
	case protocol.BlockKindTypeBulleted:
		if k.Bulleted != nil {
			return k.Bulleted.Text, true
		}
	case protocol.BlockKindTypeNumbered:
		if k.Numbered != nil {
			return k.Numbered.Text, true
		}
	}
	return "", false
}

func summarizeKPIBlock(kpi *protocol.BlockKpi) string {
	if kpi == nil {
		return ""
	}
	var parts []string
	for i, item := range kpi.Items {
		if i >= 2 {
			break
		}
		lbl, val := collapseWS(item.Label), collapseWS(item.Value)
		if lbl != "" && val != "" {
			parts = append(parts, lbl+" "+val)
		} else if val != "" {
			parts = append(parts, val)
		}
	}
	return strings.Join(parts, " · ")
}

func docRichBlockOutline(k protocol.BlockKind) (kind, label string) {
	switch k.Type {
	case protocol.BlockKindTypeChart:
		if k.Chart != nil {
			return "chart", summarizeChartBlock(k.Chart)
		}
	case protocol.BlockKindTypeDiagram:
		if k.Diagram != nil {
			return "diagram", summarizeDiagramBlock(k.Diagram)
		}
	case protocol.BlockKindTypeTable:
		if k.Table != nil {
			return "table", summarizeTableBlock(k.Table)
		}
	case protocol.BlockKindTypePreview:
		if k.Preview != nil {
			if k.Preview.Title != nil && collapseWS(*k.Preview.Title) != "" {
				return "preview", *k.Preview.Title
			}
			return "preview", k.Preview.Entry
		}
	case protocol.BlockKindTypeCode:
		if k.Code != nil {
			return "code", summarizeCodeBlock(k.Code)
		}
	case protocol.BlockKindTypeSvgArtifact:
		if k.SvgArtifact != nil {
			return "svgArtifact", optionalTitleOr(k.SvgArtifact.Title, "Interactive SVG")
		}
	case protocol.BlockKindTypeEmbed:
		if k.Embed != nil {
			if k.Embed.Meta != nil && k.Embed.Meta.Title != nil {
				return "embed", *k.Embed.Meta.Title
			}
			return "embed", k.Embed.Url
		}
	case protocol.BlockKindTypeMotionScene:
		if k.MotionScene != nil {
			return "motionScene", optionalTitleOr(k.MotionScene.Title, "Motion Scene")
		}
	case protocol.BlockKindTypeWidget:
		if k.Widget != nil {
			return "widget", optionalTitleOr(k.Widget.Title, k.Widget.WidgetId)
		}
	}
	return "", ""
}

func optionalTitleOr(title *string, fallback string) string {
	if title != nil {
		return *title
	}
	return fallback
}

func summarizeChartBlock(ch *protocol.BlockChart) string {
	if ch.Title != nil {
		if t := collapseWS(*ch.Title); t != "" {
			return t
		}
	}
	var parts []string
	for i, l := range ch.Labels {
		if i >= 3 {
			break
		}
		if c := collapseWS(l); c != "" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, " · ")
}

func summarizeDiagramBlock(d *protocol.BlockDiagram) string {
	for line := range strings.SplitSeq(d.Source, "\n") {
		t := strings.TrimSpace(line)
		if t != "" && !strings.HasPrefix(t, "flowchart") && !strings.HasPrefix(t, "graph") && !strings.HasPrefix(t, "sequenceDiagram") {
			return t
		}
	}
	if d.Title != nil {
		return *d.Title
	}
	return ""
}

func summarizeTableBlock(tb *protocol.BlockTable) string {
	var hdrs []string
	for i, h := range tb.Headers {
		if i >= 3 {
			break
		}
		if c := collapseWS(h); c != "" {
			hdrs = append(hdrs, c)
		}
	}
	if len(hdrs) == 0 {
		return ""
	}
	return fmt.Sprintf("%s (%d×%d)", strings.Join(hdrs, " · "), len(tb.Rows), len(tb.Headers))
}

func summarizeCodeBlock(cb *protocol.BlockCode) string {
	lang := "code"
	if cb.Language != nil && collapseWS(*cb.Language) != "" {
		lang = collapseWS(*cb.Language)
	}
	for line := range strings.SplitSeq(cb.Code, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return lang + ": " + t
		}
	}
	return lang
}

func extractDocPreview(files map[string][]byte) protocol.NotePreview {
	var blocks []protocol.DocBlock
	if rawJSON, ok := readPreviewText(files, "structure/doc.json"); ok {
		if doc, err := ParseDocDocument(rawJSON); err == nil {
			blocks = withoutEmbedSections(doc.Blocks)
		}
	}
	col := docPreviewCollector{
		outline:    make([]protocol.NotePreviewOutlineItem, 0, outlineMaxItems),
		slideCount: 1,
	}
	col.collectBlocks(blocks)
	excerpt := truncatePreviewChars(strings.Join(col.excerptParts, " "), docExcerptMaxChars)
	return protocol.NotePreview{
		Tag: protocol.NotePreviewTagDoc,
		Doc: &protocol.NotePreviewDoc{
			Heading:    col.heading,
			Excerpt:    excerpt,
			BlockCount: col.blockCount,
			SlideCount: col.slideCount,
			Outline:    col.outline,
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
	sort.Slice(elems, func(i, j int) bool { return elems[i].ID < elems[j].ID })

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

	if raw, ok := readPreviewText(files, MediaFilePath); ok {
		if doc, err := ParseMediaDocument(raw); err == nil {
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
