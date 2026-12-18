package note

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

// splitMarkdownLines mimics Rust's str::lines(): splits on \n or \r\n without emitting a trailing
// empty line when the input ends with a newline.
func splitMarkdownLines(s string) []string {
	if s == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(s, "\n")
	trimmed = strings.TrimSuffix(trimmed, "\r")
	raw := strings.Split(trimmed, "\n")
	for i := range raw {
		raw[i] = strings.TrimSuffix(raw[i], "\r")
	}
	return raw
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

// MarkdownToBlocks converts Markdown text into a sequence of structured DocBlocks via pkg/markdown.
func MarkdownToBlocks(md string) []protocol.DocBlock {
	astBlocks := markdown.SplitStandaloneImages(markdown.ParseBlocks(md))
	idx := 1
	return convertASTBlocksToDoc(astBlocks, &idx)
}

func nextDocBlockID(idx *int) string {
	id := fmt.Sprintf("b%d", *idx)
	*idx++
	return id
}

func newLeafDocBlock(idx *int, kind protocol.BlockKind) protocol.DocBlock {
	return protocol.DocBlock{
		ID:   nextDocBlockID(idx),
		Kind: kind,
	}
}

func convertASTBlocksToDoc(astBlocks []markdown.Block, idx *int) []protocol.DocBlock {
	blocks := make([]protocol.DocBlock, 0, len(astBlocks))
	for _, b := range astBlocks {
		blocks = append(blocks, convertASTBlockToDoc(b, idx)...)
	}
	return blocks
}

func convertASTBlockToDoc(b markdown.Block, idx *int) []protocol.DocBlock {
	switch b.Kind {
	case markdown.BlockHeading:
		lvl := min(max(b.Level, 1), 6)
		return []protocol.DocBlock{newLeafDocBlock(idx, protocol.BlockKind{
			Type: protocol.BlockKindTypeHeading,
			Heading: &protocol.BlockHeading{
				Level: uint8(lvl),
				Text:  strings.TrimSpace(markdown.InlinesToMarkdown(b.Inlines)),
			},
		})}
	case markdown.BlockParagraph:
		return convertASTParagraphToDoc(b, idx)
	case markdown.BlockCodeBlock:
		var lang *string
		if info := strings.TrimSpace(b.Info); info != "" {
			lang = &info
		}
		return []protocol.DocBlock{newLeafDocBlock(idx, parseFencedBlock(lang, strings.TrimSuffix(b.Code, "\n")))}
	case markdown.BlockMath:
		return []protocol.DocBlock{newLeafDocBlock(idx, protocol.BlockKind{
			Type: protocol.BlockKindTypeMath,
			Math: &protocol.BlockMath{Expression: b.Math, Display: new(true)},
		})}
	case markdown.BlockThematicBreak:
		return []protocol.DocBlock{newLeafDocBlock(idx, protocol.BlockKind{Type: protocol.BlockKindTypeDivider})}
	case markdown.BlockBlockquote:
		return []protocol.DocBlock{convertASTBlockquoteToDoc(b, idx)}
	case markdown.BlockList:
		out := make([]protocol.DocBlock, 0, len(b.Items))
		for _, item := range b.Items {
			out = append(out, convertListItemToDoc(item, b.Ordered, idx))
		}
		return out
	case markdown.BlockTable:
		return []protocol.DocBlock{convertASTTableToDoc(b, idx)}
	case markdown.BlockDetails:
		return []protocol.DocBlock{convertASTDetailsToDoc(b, idx)}
	case markdown.BlockColumns:
		return convertASTColumnsToDoc(b, idx)
	case markdown.BlockHTML:
		return convertASTHTMLToDoc(b, idx)
	default:
		return nil
	}
}

func convertASTParagraphToDoc(b markdown.Block, idx *int) []protocol.DocBlock {
	if len(b.Inlines) == 1 && b.Inlines[0].Kind == markdown.InlineImage {
		return []protocol.DocBlock{newLeafDocBlock(idx, imageInlineToMediaKind(b.Inlines[0]))}
	}
	text := strings.TrimSpace(markdown.InlinesToMarkdown(b.Inlines))
	if text == "" {
		return nil
	}
	return []protocol.DocBlock{newLeafDocBlock(idx, protocol.BlockKind{
		Type:  protocol.BlockKindTypeProse,
		Prose: &protocol.BlockText{Text: text},
	})}
}

func convertASTBlockquoteToDoc(b markdown.Block, idx *int) protocol.DocBlock {
	if alertKind, bodyBlocks, ok := markdown.ExtractAlert(b.Children); ok {
		return newLeafDocBlock(idx, protocol.BlockKind{
			Type: protocol.BlockKindTypeCallout,
			Callout: &protocol.BlockCallout{
				Tone: mapAlertToCalloutTone(alertKind),
				Text: astBlocksToPlainMarkdown(bodyBlocks),
			},
		})
	}
	qLines := splitMarkdownLines(astBlocksToPlainMarkdown(b.Children))
	qLines, attribution := extractQuoteAttribution(qLines)
	return newLeafDocBlock(idx, protocol.BlockKind{
		Type: protocol.BlockKindTypeQuote,
		Quote: &protocol.BlockQuote{
			Text:        strings.Join(qLines, "\n"),
			Attribution: attribution,
		},
	})
}

func extractQuoteAttribution(qLines []string) ([]string, *string) {
	if len(qLines) == 0 {
		return qLines, nil
	}
	last := strings.TrimSpace(qLines[len(qLines)-1])
	rest, ok := strings.CutPrefix(last, "— ")
	if !ok {
		rest, ok = strings.CutPrefix(last, "-- ")
	}
	if !ok {
		return qLines, nil
	}
	a := strings.TrimSpace(rest)
	if a == "" {
		return qLines, nil
	}
	return qLines[:len(qLines)-1], &a
}

func convertASTTableToDoc(b markdown.Block, idx *int) protocol.DocBlock {
	headers := make([]string, len(b.Header))
	for i, cell := range b.Header {
		headers[i] = strings.TrimSpace(markdown.InlinesToMarkdown(cell.Inlines))
	}
	rows := make([][]string, 0, len(b.Rows))
	for _, r := range b.Rows {
		row := make([]string, len(headers))
		for i := range headers {
			if i < len(r) {
				row[i] = strings.TrimSpace(markdown.InlinesToMarkdown(r[i].Inlines))
			}
		}
		rows = append(rows, row)
	}
	alignments := convertASTTableAlignments(b.Alignments, len(headers))
	return newLeafDocBlock(idx, protocol.BlockKind{
		Type: protocol.BlockKindTypeTable,
		Table: &protocol.BlockTable{
			Headers:    headers,
			Rows:       rows,
			Alignments: alignments,
		},
	})
}

func convertASTTableAlignments(astAligns []markdown.TableAlign, colCount int) *[]protocol.ColumnAlign {
	hasAlign := false
	for _, a := range astAligns {
		if a != markdown.AlignNone {
			hasAlign = true
			break
		}
	}
	if !hasAlign {
		return nil
	}
	resolved := make([]protocol.ColumnAlign, colCount)
	for i := range colCount {
		resolved[i] = protocol.ColumnAlignLeft
		if i < len(astAligns) {
			switch astAligns[i] {
			case markdown.AlignCenter:
				resolved[i] = protocol.ColumnAlignCenter
			case markdown.AlignRight:
				resolved[i] = protocol.ColumnAlignRight
			}
		}
	}
	return &resolved
}

func convertASTDetailsToDoc(b markdown.Block, idx *int) protocol.DocBlock {
	toggleID := nextDocBlockID(idx)
	kids := convertASTBlocksToDoc(b.Children, idx)
	var children *[]protocol.DocBlock
	if len(kids) > 0 {
		children = &kids
	}
	var collapsed *bool
	if !b.Open {
		collapsed = new(true)
	}
	return protocol.DocBlock{
		ID:        toggleID,
		Kind:      protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: b.Summary}},
		Collapsed: collapsed,
		Children:  children,
	}
}

func convertASTColumnsToDoc(b markdown.Block, idx *int) []protocol.DocBlock {
	columnsID := nextDocBlockID(idx)
	var columns []protocol.DocBlock
	for _, col := range b.Columns {
		colID := nextDocBlockID(idx)
		var widthRatio *protocol.JsNumber
		if col.Width > 0 && !math.IsNaN(col.Width) && !math.IsInf(col.Width, 0) {
			v := protocol.JsNumber(col.Width)
			widthRatio = &v
		}
		colKids := convertASTBlocksToDoc(col.Children, idx)
		var children *[]protocol.DocBlock
		if len(colKids) > 0 {
			children = &colKids
		}
		columns = append(columns, protocol.DocBlock{
			ID: colID,
			Kind: protocol.BlockKind{
				Type:   protocol.BlockKindTypeColumn,
				Column: &protocol.BlockColumn{WidthRatio: widthRatio},
			},
			Children: children,
		})
	}
	if len(columns) == 0 {
		return nil
	}
	colsCopy := columns
	return []protocol.DocBlock{{
		ID:       columnsID,
		Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeColumns},
		Children: &colsCopy,
	}}
}

func convertASTHTMLToDoc(b markdown.Block, idx *int) []protocol.DocBlock {
	trimmed := strings.TrimSpace(b.Raw)
	if strings.HasPrefix(trimmed, "<!-- compare:") {
		if compareKind, ok := parseCompareComment(trimmed); ok {
			return []protocol.DocBlock{newLeafDocBlock(idx, compareKind)}
		}
	}
	if trimmed == "" {
		return nil
	}
	return []protocol.DocBlock{newLeafDocBlock(idx, protocol.BlockKind{
		Type:  protocol.BlockKindTypeProse,
		Prose: &protocol.BlockText{Text: trimmed},
	})}
}

func convertListItemToDoc(item markdown.ListItem, ordered bool, idx *int) protocol.DocBlock {
	id := fmt.Sprintf("b%d", *idx)
	*idx++
	text := ""
	var childBlocks []markdown.Block
	if len(item.Blocks) > 0 {
		if item.Blocks[0].Kind == markdown.BlockParagraph {
			text = strings.TrimSpace(markdown.InlinesToMarkdown(item.Blocks[0].Inlines))
			childBlocks = item.Blocks[1:]
		} else {
			childBlocks = item.Blocks
		}
	}
	var kind protocol.BlockKind
	switch {
	case item.Task:
		kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeTodo,
			Todo: &protocol.BlockTodo{Checked: item.Checked, Text: text},
		}
	case ordered:
		kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeNumbered,
			Numbered: &protocol.BlockText{Text: text},
		}
	default:
		kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeBulleted,
			Bulleted: &protocol.BlockText{Text: text},
		}
	}
	var children *[]protocol.DocBlock
	if len(childBlocks) > 0 {
		kids := convertASTBlocksToDoc(childBlocks, idx)
		if len(kids) > 0 {
			children = &kids
		}
	}
	return protocol.DocBlock{
		ID:       id,
		Kind:     kind,
		Children: children,
	}
}

func imageInlineToMediaKind(img markdown.Inline) protocol.BlockKind {
	rawAlt := strings.TrimSpace(img.Alt)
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
	return protocol.BlockKind{
		Type: protocol.BlockKindTypeMedia,
		Media: &protocol.BlockMedia{
			MediaKind: mediaKind,
			Src:       img.URL,
			Caption:   caption,
		},
	}
}

func mapAlertToCalloutTone(kind markdown.AlertKind) protocol.CalloutTone {
	switch kind {
	case markdown.AlertNote:
		return protocol.CalloutToneNote
	case markdown.AlertTip:
		return protocol.CalloutToneTip
	case markdown.AlertWarning:
		return protocol.CalloutToneWarn
	case markdown.AlertCaution:
		return protocol.CalloutToneDanger
	case markdown.AlertImportant:
		return protocol.CalloutToneInfo
	default:
		return protocol.CalloutToneInfo
	}
}

func astBlocksToPlainMarkdown(blocks []markdown.Block) string {
	var parts []string
	for _, b := range blocks {
		switch b.Kind {
		case markdown.BlockParagraph, markdown.BlockHeading:
			parts = append(parts, strings.TrimSpace(markdown.InlinesToMarkdown(b.Inlines)))
		case markdown.BlockBlockquote:
			parts = append(parts, astBlocksToPlainMarkdown(b.Children))
		case markdown.BlockCodeBlock:
			parts = append(parts, strings.TrimSuffix(b.Code, "\n"))
		case markdown.BlockMath:
			parts = append(parts, b.Math)
		}
	}
	return strings.Join(parts, "\n")
}

func formatTableCell(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\n", "<br>")
	var out strings.Builder
	for i := 0; i < len(normalized); i++ {
		if normalized[i] == '|' {
			out.WriteString(`\|`)
		} else {
			out.WriteByte(normalized[i])
		}
	}
	return out.String()
}

func formatColumnWidthRatio(ratio protocol.JsNumber) string {
	v := float64(ratio)
	if math.Abs(v-math.Round(v)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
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
		n := max(ordinal, 1)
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
	if pushTextBlockMarkdown(block, out) {
		return
	}
	if pushVisualBlockMarkdown(block, out) {
		return
	}
	pushLayoutAndRefBlockMarkdown(block, children, out, childrenInline)
}

func pushTextBlockMarkdown(block *protocol.DocBlock, out *[]string) bool {
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil && strings.TrimSpace(block.Kind.Prose.Text) != "" {
			*out = append(*out, block.Kind.Prose.Text)
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			lvl := min(max(int(block.Kind.Heading.Level), 1), 6)
			*out = append(*out, strings.Repeat("#", lvl)+" "+block.Kind.Heading.Text)
		}
	case protocol.BlockKindTypeBulleted, protocol.BlockKindTypeNumbered, protocol.BlockKindTypeTodo:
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
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			*out = append(*out, formatQuoteMarkdown(block.Kind.Quote))
		}
	case protocol.BlockKindTypeBookmark:
		if block.Kind.Bookmark != nil {
			*out = append(*out, formatBookmarkMarkdown(block.Kind.Bookmark))
		}
	case protocol.BlockKindTypeMath:
		if block.Kind.Math != nil {
			display := block.Kind.Math.Display == nil || *block.Kind.Math.Display
			if display {
				*out = append(*out, fmt.Sprintf("$$\n%s\n$$", block.Kind.Math.Expression))
			} else {
				*out = append(*out, fmt.Sprintf("$%s$", block.Kind.Math.Expression))
			}
		}
	default:
		return false
	}
	return true
}

func pushVisualBlockMarkdown(block *protocol.DocBlock, out *[]string) bool {
	switch block.Kind.Type {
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
			*out = append(*out, formatCompareMarkdown(block.Kind.Compare))
		}
	case protocol.BlockKindTypeMedia:
		if block.Kind.Media != nil {
			*out = append(*out, formatMediaMarkdown(block.Kind.Media))
		}
	case protocol.BlockKindTypePreview:
		if block.Kind.Preview != nil {
			title := "preview"
			if block.Kind.Preview.Title != nil {
				title = *block.Kind.Preview.Title
			}
			*out = append(*out, fmt.Sprintf("<!-- preview:%s (%s) -->", title, block.Kind.Preview.Entry))
		}
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil {
			*out = append(*out, formatSvgArtifactMarkdown(block, block.Kind.SvgArtifact))
		}
	case protocol.BlockKindTypeMotionScene:
		if block.Kind.MotionScene != nil {
			ms := block.Kind.MotionScene
			if ms.Title != nil && strings.TrimSpace(*ms.Title) != "" {
				*out = append(*out, fmt.Sprintf("```dolly %s\n%s\n```", strings.TrimSpace(*ms.Title), ms.Source))
			} else {
				*out = append(*out, fmt.Sprintf("```dolly\n%s\n```", ms.Source))
			}
		}
	case protocol.BlockKindTypeEmbed:
		raw, _ := json.MarshalIndent(block, "", "  ")
		*out = append(*out, fmt.Sprintf("```embed\n%s\n```", string(raw)))
	case protocol.BlockKindTypeWidget:
		raw, _ := json.MarshalIndent(block, "", "  ")
		*out = append(*out, fmt.Sprintf("```widget\n%s\n```", string(raw)))
	default:
		return false
	}
	return true
}

func pushLayoutAndRefBlockMarkdown(block *protocol.DocBlock, children []protocol.DocBlock, out *[]string, childrenInline *bool) {
	switch block.Kind.Type {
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
	case protocol.BlockKindTypeToc:
		*out = append(*out, "<!-- toc -->")
	case protocol.BlockKindTypeColumns:
		*childrenInline = true
		*out = append(*out, formatColumnsMarkdown(children))
	case protocol.BlockKindTypeColumn:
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
			*out = append(*out, formatTableMarkdown(block.Kind.Table))
		}
	}
}

func formatQuoteMarkdown(q *protocol.BlockQuote) string {
	qLines := splitMarkdownLines(q.Text)
	lines := make([]string, 0, len(qLines)+1)
	for _, l := range qLines {
		lines = append(lines, "> "+l)
	}
	if len(lines) == 0 {
		lines = append(lines, ">")
	}
	if q.Attribution != nil {
		if attr := strings.TrimSpace(*q.Attribution); attr != "" {
			lines = append(lines, "> — "+attr)
		}
	}
	return strings.Join(lines, "\n")
}

func formatBookmarkMarkdown(bm *protocol.BlockBookmark) string {
	label := bm.Url
	if bm.Title != nil && *bm.Title != "" {
		label = *bm.Title
	}
	if bm.Description != nil && *bm.Description != "" {
		return fmt.Sprintf("[%s](%s) — %s", label, bm.Url, *bm.Description)
	}
	return fmt.Sprintf("[%s](%s)", label, bm.Url)
}

func formatCompareMarkdown(c *protocol.BlockCompare) string {
	if strings.TrimSpace(c.BeforeAsset) != "" || strings.TrimSpace(c.AfterAsset) != "" {
		spec := compareMarkdownJSONSpec{
			Title:  c.Title,
			Before: compareMarkdownJSONImage{URL: c.BeforeAsset, Label: c.BeforeLabel},
			After:  compareMarkdownJSONImage{URL: c.AfterAsset, Label: c.AfterLabel},
		}
		raw, _ := json.MarshalIndent(spec, "", "  ")
		return fmt.Sprintf("```compare\n%s\n```", string(raw))
	}
	title := "diff"
	if c.Title != nil {
		title = *c.Title
	}
	return fmt.Sprintf("<!-- compare:%s (%s vs %s) -->", title, c.BeforeLabel, c.AfterLabel)
}

func formatMediaMarkdown(m *protocol.BlockMedia) string {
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
	if m.Annotations != nil {
		for _, ann := range *m.Annotations {
			fmt.Fprintf(&md, "\n- [#%d %s · %s] %s", ann.Number, ann.Severity, ann.Status, ann.Title)
		}
	}
	return md.String()
}

func formatColumnsMarkdown(children []protocol.DocBlock) string {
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
	return strings.Join(lines, "\n")
}

func formatTableMarkdown(tbl *protocol.BlockTable) string {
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
	return strings.Join(tableLines, "\n")
}

func formatSvgArtifactMarkdown(block *protocol.DocBlock, sa *protocol.BlockSvgArtifact) string {
	if sa.Steps != nil || sa.Annotations != nil || sa.WidgetSpec != nil {
		if raw, err := json.MarshalIndent(block, "", "  "); err == nil {
			return fmt.Sprintf("```svg-artifact\n%s\n```", string(raw))
		}
		return fmt.Sprintf("```svg-artifact\n%s\n```", sa.SvgMarkup)
	}
	if sa.Title != nil && strings.TrimSpace(*sa.Title) != "" {
		return fmt.Sprintf("```svg-artifact %s\n%s\n```", strings.TrimSpace(*sa.Title), sa.SvgMarkup)
	}
	return fmt.Sprintf("```svg-artifact\n%s\n```", sa.SvgMarkup)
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
