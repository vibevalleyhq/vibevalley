package note

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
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
	keep := maxChars - 1
	if keep < 0 {
		keep = 0
	}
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

func collectDocPreviewSummary(
	blocks []protocol.DocBlock,
	heading **string,
	excerptParts *[]string,
	outline *[]protocol.NotePreviewOutlineItem,
	blockCount *uint32,
	slideCount *uint32,
) {
	for _, block := range blocks {
		*blockCount++
		switch block.Kind.Type {
		case protocol.BlockKindTypeHeading:
			if block.Kind.Heading != nil {
				clean := collapseWS(block.Kind.Heading.Text)
				if *heading == nil && clean != "" {
					t := truncatePreviewChars(clean, 80)
					*heading = &t
				}
				if len(*outline) < outlineMaxItems && clean != "" {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: uint32(block.Kind.Heading.Level),
						Text:  truncatePreviewChars(clean, 80),
						Kind:  "heading",
					})
				}
			}
		case protocol.BlockKindTypeProse:
			if block.Kind.Prose != nil {
				if clean := collapseWS(block.Kind.Prose.Text); clean != "" && len(*excerptParts) < 4 {
					*excerptParts = append(*excerptParts, clean)
				}
			}
		case protocol.BlockKindTypeCallout:
			if block.Kind.Callout != nil {
				if clean := collapseWS(block.Kind.Callout.Text); clean != "" && len(*excerptParts) < 4 {
					*excerptParts = append(*excerptParts, clean)
				}
			}
		case protocol.BlockKindTypeQuote:
			if block.Kind.Quote != nil {
				if clean := collapseWS(block.Kind.Quote.Text); clean != "" && len(*excerptParts) < 4 {
					*excerptParts = append(*excerptParts, clean)
				}
			}
		case protocol.BlockKindTypeToggle:
			if block.Kind.Toggle != nil {
				if clean := collapseWS(block.Kind.Toggle.Title); clean != "" && len(*excerptParts) < 4 {
					*excerptParts = append(*excerptParts, clean)
				}
			}
		case protocol.BlockKindTypeBulleted:
			if block.Kind.Bulleted != nil {
				if clean := collapseWS(block.Kind.Bulleted.Text); clean != "" && len(*excerptParts) < 4 {
					*excerptParts = append(*excerptParts, clean)
				}
			}
		case protocol.BlockKindTypeNumbered:
			if block.Kind.Numbered != nil {
				if clean := collapseWS(block.Kind.Numbered.Text); clean != "" && len(*excerptParts) < 4 {
					*excerptParts = append(*excerptParts, clean)
				}
			}
		case protocol.BlockKindTypeTodo:
			if block.Kind.Todo != nil {
				clean := collapseWS(block.Kind.Todo.Text)
				if len(*outline) < outlineMaxItems && clean != "" {
					chk := block.Kind.Todo.Checked
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth:   1,
						Text:    truncatePreviewChars(clean, 80),
						Kind:    "todo",
						Checked: &chk,
					})
				}
				if clean != "" && len(*excerptParts) < 4 {
					*excerptParts = append(*excerptParts, clean)
				}
			}
		case protocol.BlockKindTypePageBreak:
			*slideCount++
		case protocol.BlockKindTypeKpi:
			if block.Kind.Kpi != nil {
				var kpiParts []string
				for i, item := range block.Kind.Kpi.Items {
					if i >= 2 {
						break
					}
					lbl := collapseWS(item.Label)
					val := collapseWS(item.Value)
					if lbl != "" && val != "" {
						kpiParts = append(kpiParts, lbl+" "+val)
					} else if val != "" {
						kpiParts = append(kpiParts, val)
					}
				}
				if summary := strings.Join(kpiParts, " · "); summary != "" {
					if len(*outline) < outlineMaxItems {
						*outline = append(*outline, protocol.NotePreviewOutlineItem{
							Depth: 0,
							Text:  truncatePreviewChars(summary, 80),
							Kind:  "kpi",
						})
					}
					if len(*excerptParts) < 4 {
						*excerptParts = append(*excerptParts, summary)
					}
				}
			}
		case protocol.BlockKindTypeChart:
			if block.Kind.Chart != nil {
				chosen := ""
				if block.Kind.Chart.Title != nil {
					chosen = collapseWS(*block.Kind.Chart.Title)
				}
				if chosen == "" {
					var parts []string
					for i, l := range block.Kind.Chart.Labels {
						if i >= 3 {
							break
						}
						if c := collapseWS(l); c != "" {
							parts = append(parts, c)
						}
					}
					chosen = strings.Join(parts, " · ")
				}
				if chosen != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(chosen, 80),
						Kind:  "chart",
					})
				}
			}
		case protocol.BlockKindTypeDiagram:
			if block.Kind.Diagram != nil {
				cleanTitle := ""
				if block.Kind.Diagram.Title != nil {
					cleanTitle = collapseWS(*block.Kind.Diagram.Title)
				}
				firstLine := ""
				for _, line := range strings.Split(block.Kind.Diagram.Source, "\n") {
					t := strings.TrimSpace(line)
					if t != "" && !strings.HasPrefix(t, "flowchart") && !strings.HasPrefix(t, "graph") && !strings.HasPrefix(t, "sequenceDiagram") {
						firstLine = collapseWS(t)
						break
					}
				}
				label := firstLine
				if label == "" {
					label = cleanTitle
				}
				if label != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(label, 80),
						Kind:  "diagram",
					})
				}
			}
		case protocol.BlockKindTypeTable:
			if block.Kind.Table != nil {
				var hdrs []string
				for i, h := range block.Kind.Table.Headers {
					if i >= 3 {
						break
					}
					if c := collapseWS(h); c != "" {
						hdrs = append(hdrs, c)
					}
				}
				if len(hdrs) > 0 && len(*outline) < outlineMaxItems {
					summary := fmt.Sprintf("%s (%d×%d)", strings.Join(hdrs, " · "), len(block.Kind.Table.Rows), len(block.Kind.Table.Headers))
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(summary, 80),
						Kind:  "table",
					})
				}
			}
		case protocol.BlockKindTypePreview:
			if block.Kind.Preview != nil {
				label := ""
				if block.Kind.Preview.Title != nil {
					label = collapseWS(*block.Kind.Preview.Title)
				}
				if label == "" {
					label = collapseWS(block.Kind.Preview.Entry)
				}
				if label != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(label, 80),
						Kind:  "preview",
					})
				}
			}
		case protocol.BlockKindTypeCode:
			if block.Kind.Code != nil {
				lang := "code"
				if block.Kind.Code.Language != nil && collapseWS(*block.Kind.Code.Language) != "" {
					lang = collapseWS(*block.Kind.Code.Language)
				}
				first := ""
				for _, line := range strings.Split(block.Kind.Code.Code, "\n") {
					if t := strings.TrimSpace(line); t != "" {
						first = t
						break
					}
				}
				summary := lang
				if first != "" {
					summary = lang + ": " + first
				}
				if summary != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(summary, 80),
						Kind:  "code",
					})
				}
			}
		case protocol.BlockKindTypeSvgArtifact:
			if block.Kind.SvgArtifact != nil {
				title := "Interactive SVG"
				if block.Kind.SvgArtifact.Title != nil {
					title = *block.Kind.SvgArtifact.Title
				}
				if summary := collapseWS(title); summary != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(summary, 80),
						Kind:  "svgArtifact",
					})
				}
			}
		case protocol.BlockKindTypeEmbed:
			if block.Kind.Embed != nil {
				summary := block.Kind.Embed.Url
				if block.Kind.Embed.Meta != nil && block.Kind.Embed.Meta.Title != nil {
					summary = *block.Kind.Embed.Meta.Title
				}
				if clean := collapseWS(summary); clean != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(clean, 80),
						Kind:  "embed",
					})
				}
			}
		case protocol.BlockKindTypeMotionScene:
			if block.Kind.MotionScene != nil {
				title := "Dolly 2D Motion"
				if block.Kind.MotionScene.Title != nil {
					title = *block.Kind.MotionScene.Title
				}
				if summary := collapseWS(title); summary != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(summary, 80),
						Kind:  "motionScene",
					})
				}
			}
		case protocol.BlockKindTypeWidget:
			if block.Kind.Widget != nil {
				title := block.Kind.Widget.WidgetId
				if block.Kind.Widget.Title != nil {
					title = *block.Kind.Widget.Title
				}
				if summary := collapseWS(title); summary != "" && len(*outline) < outlineMaxItems {
					*outline = append(*outline, protocol.NotePreviewOutlineItem{
						Depth: 0,
						Text:  truncatePreviewChars(summary, 80),
						Kind:  "widget",
					})
				}
			}
		}
		if block.Children != nil {
			collectDocPreviewSummary(*block.Children, heading, excerptParts, outline, blockCount, slideCount)
		}
	}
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
	colCount := len(sheet.Columns)
	if colCount > baseMaxCols {
		colCount = baseMaxCols
	}
	previewCols := sheet.Columns[:colCount]
	columns := make([]string, colCount)
	for i := range previewCols {
		columns[i] = previewCols[i].Name
	}

	rowLimit := len(sheet.Rows)
	if rowLimit > baseMaxRows {
		rowLimit = baseMaxRows
	}
	rows := make([][]string, 0, rowLimit)
	for i := 0; i < rowLimit; i++ {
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
	if !ok {
		return empty
	}
	var board struct {
		Theme    *string                    `json:"theme"`
		Elements map[string]json.RawMessage `json:"elements"`
	}
	if err := json.Unmarshal([]byte(raw), &board); err != nil {
		return empty
	}
	theme := cleanPreviewOpt(board.Theme, 32)
	keys := make([]string, 0, len(board.Elements))
	for k := range board.Elements {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	shapes := make([]protocol.NotePreviewMinimapShape, 0, min(len(keys), canvasMaxShapes))
	for _, k := range keys {
		if len(shapes) >= canvasMaxShapes {
			break
		}
		var el struct {
			X     float64 `json:"x"`
			Y     float64 `json:"y"`
			W     float64 `json:"w"`
			H     float64 `json:"h"`
			Type  string  `json:"type"`
			Label *string `json:"label"`
			Title *string `json:"title"`
			Text  *string `json:"text"`
		}
		if json.Unmarshal(board.Elements[k], &el) != nil {
			continue
		}
		w := el.W
		if w <= 0 {
			w = 40
		}
		h := el.H
		if h <= 0 {
			h = 24
		}
		kind := el.Type
		if kind == "" {
			kind = "rect"
		}
		var label *string
		for _, cand := range []*string{el.Label, el.Title, el.Text} {
			if l := cleanPreviewOpt(cand, 40); l != nil {
				label = l
				break
			}
		}
		shapes = append(shapes, protocol.NotePreviewMinimapShape{
			X:     round3JS(el.X),
			Y:     round3JS(el.Y),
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
