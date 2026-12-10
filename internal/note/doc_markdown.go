package note

import (
	"encoding/json"
	"fmt"
	"math"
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

func convertASTBlocksToDoc(astBlocks []markdown.Block, idx *int) []protocol.DocBlock {
	blocks := make([]protocol.DocBlock, 0, len(astBlocks))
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

	for _, b := range astBlocks {
		switch b.Kind {
		case markdown.BlockHeading:
			lvl := b.Level
			if lvl < 1 {
				lvl = 1
			} else if lvl > 6 {
				lvl = 6
			}
			blocks = append(blocks, leaf(protocol.BlockKind{
				Type: protocol.BlockKindTypeHeading,
				Heading: &protocol.BlockHeading{
					Level: uint8(lvl),
					Text:  strings.TrimSpace(markdown.InlinesToMarkdown(b.Inlines)),
				},
			}))

		case markdown.BlockParagraph:
			if len(b.Inlines) == 1 && b.Inlines[0].Kind == markdown.InlineImage {
				blocks = append(blocks, leaf(imageInlineToMediaKind(b.Inlines[0])))
				continue
			}
			text := strings.TrimSpace(markdown.InlinesToMarkdown(b.Inlines))
			if text != "" {
				blocks = append(blocks, leaf(protocol.BlockKind{
					Type:  protocol.BlockKindTypeProse,
					Prose: &protocol.BlockText{Text: text},
				}))
			}

		case markdown.BlockCodeBlock:
			var lang *string
			if info := strings.TrimSpace(b.Info); info != "" {
				lang = &info
			}
			code := strings.TrimSuffix(b.Code, "\n")
			blocks = append(blocks, leaf(parseFencedBlock(lang, code)))

		case markdown.BlockMath:
			blocks = append(blocks, leaf(protocol.BlockKind{
				Type: protocol.BlockKindTypeMath,
				Math: &protocol.BlockMath{Expression: b.Math, Display: new(true)},
			}))

		case markdown.BlockThematicBreak:
			blocks = append(blocks, leaf(protocol.BlockKind{Type: protocol.BlockKindTypeDivider}))

		case markdown.BlockBlockquote:
			if alertKind, bodyBlocks, ok := markdown.ExtractAlert(b.Children); ok {
				tone := mapAlertToCalloutTone(alertKind)
				bodyText := astBlocksToPlainMarkdown(bodyBlocks)
				blocks = append(blocks, leaf(protocol.BlockKind{
					Type: protocol.BlockKindTypeCallout,
					Callout: &protocol.BlockCallout{
						Tone: tone,
						Text: bodyText,
					},
				}))
				continue
			}
			qText := astBlocksToPlainMarkdown(b.Children)
			qLines := splitMarkdownLines(qText)
			var attribution *string
			if len(qLines) > 0 {
				last := strings.TrimSpace(qLines[len(qLines)-1])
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
					qLines = qLines[:len(qLines)-1]
				}
			}
			blocks = append(blocks, leaf(protocol.BlockKind{
				Type: protocol.BlockKindTypeQuote,
				Quote: &protocol.BlockQuote{
					Text:        strings.Join(qLines, "\n"),
					Attribution: attribution,
				},
			}))

		case markdown.BlockList:
			for _, item := range b.Items {
				blocks = append(blocks, convertListItemToDoc(item, b.Ordered, idx))
			}

		case markdown.BlockTable:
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
			var alignments *[]protocol.ColumnAlign
			hasAlign := false
			for _, a := range b.Alignments {
				if a != markdown.AlignNone {
					hasAlign = true
					break
				}
			}
			if hasAlign {
				resolved := make([]protocol.ColumnAlign, len(headers))
				for i := range headers {
					resolved[i] = protocol.ColumnAlignLeft
					if i < len(b.Alignments) {
						switch b.Alignments[i] {
						case markdown.AlignCenter:
							resolved[i] = protocol.ColumnAlignCenter
						case markdown.AlignRight:
							resolved[i] = protocol.ColumnAlignRight
						}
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

		case markdown.BlockDetails:
			toggleID := nextID()
			kids := convertASTBlocksToDoc(b.Children, idx)
			var children *[]protocol.DocBlock
			if len(kids) > 0 {
				children = &kids
			}
			var collapsed *bool
			if !b.Open {
				collapsed = new(true)
			}
			blocks = append(blocks, protocol.DocBlock{
				ID:        toggleID,
				Kind:      protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: b.Summary}},
				Collapsed: collapsed,
				Children:  children,
			})

		case markdown.BlockColumns:
			columnsID := nextID()
			var columns []protocol.DocBlock
			for _, col := range b.Columns {
				colID := nextID()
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
			if len(columns) > 0 {
				colsCopy := columns
				blocks = append(blocks, protocol.DocBlock{
					ID:       columnsID,
					Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeColumns},
					Children: &colsCopy,
				})
			}

		case markdown.BlockHTML:
			trimmed := strings.TrimSpace(b.Raw)
			if strings.HasPrefix(trimmed, "<!-- compare:") {
				if compareKind, ok := parseCompareComment(trimmed); ok {
					blocks = append(blocks, leaf(compareKind))
					continue
				}
			}
			if trimmed != "" {
				blocks = append(blocks, leaf(protocol.BlockKind{
					Type:  protocol.BlockKindTypeProse,
					Prose: &protocol.BlockText{Text: trimmed},
				}))
			}
		}
	}
	return blocks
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
