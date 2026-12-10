package exporthtml

import (
	"fmt"
	"html"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func listTagOf(kind protocol.BlockKind) string {
	switch kind.Type {
	case protocol.BlockKindTypeBulleted:
		return "ul"
	case protocol.BlockKindTypeNumbered:
		return "ol"
	default:
		return ""
	}
}

func renderBlocksHTML(out *strings.Builder, blocks []protocol.DocBlock, ctx *exportHTMLCtx) {
	i := 0
	for i < len(blocks) {
		tag := listTagOf(blocks[i].Kind)
		if tag == "" {
			renderBlockHTML(out, &blocks[i], ctx)
			i++
			continue
		}
		fmt.Fprintf(out, "<%s>", tag)
		for i < len(blocks) && listTagOf(blocks[i].Kind) == tag {
			item := &blocks[i]
			var text string
			if item.Kind.Type == protocol.BlockKindTypeBulleted && item.Kind.Bulleted != nil {
				text = item.Kind.Bulleted.Text
			} else if item.Kind.Type == protocol.BlockKindTypeNumbered && item.Kind.Numbered != nil {
				text = item.Kind.Numbered.Text
			} else {
				break
			}
			fmt.Fprintf(out, "<li>%s", renderInlineHTML(text))
			if item.Children != nil {
				renderBlocksHTML(out, *item.Children, ctx)
			}
			out.WriteString("</li>")
			i++
		}
		fmt.Fprintf(out, "</%s>", tag)
	}
}

func nonEmptyStr(p *string) (string, bool) {
	if p == nil {
		return "", false
	}
	t := strings.TrimSpace(*p)
	return t, t != ""
}

func renderBlockHTML(out *strings.Builder, block *protocol.DocBlock, ctx *exportHTMLCtx) {
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil && strings.TrimSpace(block.Kind.Prose.Text) != "" {
			fmt.Fprintf(out, "<p>%s</p>", renderInlineHTML(block.Kind.Prose.Text))
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			lvl := block.Kind.Heading.Level
			if lvl < 1 {
				lvl = 1
			} else if lvl > 6 {
				lvl = 6
			}
			idx := ctx.nextHeading
			ctx.nextHeading++
			fmt.Fprintf(out, `<h%d id="h-%d">%s</h%d>`, lvl, idx, renderInlineHTML(block.Kind.Heading.Text), lvl)
		}
	case protocol.BlockKindTypeBulleted, protocol.BlockKindTypeNumbered:
		renderBlocksHTML(out, []protocol.DocBlock{*block}, ctx)
		return
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			class, mark := "todo", ""
			if block.Kind.Todo.Checked {
				class, mark = "todo done", " checked"
			}
			fmt.Fprintf(out, `<div class="%s"><input type="checkbox" disabled%s><span>%s</span></div>`, class, mark, renderInlineHTML(block.Kind.Todo.Text))
		}
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			bg, border, titleColor := calloutExportColors(block.Kind.Callout.Tone)
			fmt.Fprintf(out, `<div class="callout" style="background:%s;border-color:%s">`, bg, border)
			if t, ok := nonEmptyStr(block.Kind.Callout.Title); ok {
				fmt.Fprintf(out, `<span class="label" style="color:%s">%s</span>`, titleColor, renderInlineHTML(t))
			}
			fmt.Fprintf(out, "%s</div>", renderInlineHTML(block.Kind.Callout.Text))
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			fmt.Fprintf(out, "<blockquote>%s", renderInlineHTML(block.Kind.Quote.Text))
			if by, ok := nonEmptyStr(block.Kind.Quote.Attribution); ok {
				fmt.Fprintf(out, `<span class="by">— %s</span>`, html.EscapeString(by))
			}
			out.WriteString("</blockquote>")
		}
	case protocol.BlockKindTypeDivider:
		out.WriteString("<hr>")
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			fmt.Fprintf(out, "<details open><summary>%s</summary>", renderInlineHTML(block.Kind.Toggle.Title))
			if block.Children != nil {
				renderBlocksHTML(out, *block.Children, ctx)
			}
			out.WriteString("</details>")
			return
		}
	case protocol.BlockKindTypeCode:
		if block.Kind.Code != nil {
			out.WriteString(RenderCodeHTML(block.Kind.Code.Language, block.Kind.Code.Code))
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil {
			renderTableHTML(out, block.Kind.Table)
		}
	case protocol.BlockKindTypeMath:
		if block.Kind.Math != nil {
			display := true
			if block.Kind.Math.Display != nil {
				display = *block.Kind.Math.Display
			}
			if rendered, ok := RenderMathHTML(block.Kind.Math.Expression, display); ok {
				if display {
					fmt.Fprintf(out, `<div class="math-block">%s</div>`, rendered)
				} else {
					fmt.Fprintf(out, `<p><span>%s</span></p>`, rendered)
				}
			} else {
				fmt.Fprintf(out, `<div class="box math-source">%s</div>`, html.EscapeString(block.Kind.Math.Expression))
			}
		}
	case protocol.BlockKindTypeChart:
		if block.Kind.Chart != nil {
			c := block.Kind.Chart
			fmt.Fprintf(out, "<figure>%s</figure>", RenderChartSVG(c.Title, c.Kind, c.Labels, c.Series))
		}
	case protocol.BlockKindTypeDiagram:
		if block.Kind.Diagram != nil {
			d := block.Kind.Diagram
			if ctx.input.DiagramRenderer != nil {
				svg, err := ctx.input.DiagramRenderer(d.Source)
				if err == nil && strings.TrimSpace(svg) != "" {
					caption := ""
					if t, ok := nonEmptyStr(d.Title); ok {
						caption = fmt.Sprintf("<figcaption>%s</figcaption>", html.EscapeString(t))
					}
					fmt.Fprintf(out, "<figure>%s%s</figure>", note.SanitizeDocSvgMarkup(svg), caption)
				} else {
					errMsg := "diagram render unavailable"
					if err != nil {
						errMsg = err.Error()
					}
					fmt.Fprintf(out,
						`<div class="box error"><span class="label">Mermaid: %s</span><pre class="code">%s</pre></div>`,
						html.EscapeString(errMsg), html.EscapeString(d.Source),
					)
				}
			} else {
				if t, ok := nonEmptyStr(d.Title); ok {
					fmt.Fprintf(out, "<p><strong>%s</strong></p>", html.EscapeString(t))
				}
				lang := "mermaid"
				out.WriteString(RenderCodeHTML(&lang, d.Source))
			}
		}
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil {
			sa := block.Kind.SvgArtifact
			var anns []protocol.SvgNodeAnnotation
			if sa.Annotations != nil {
				anns = *sa.Annotations
			}
			renderSvgArtifactHTML(out, sa.Title, sa.SvgMarkup, anns)
		}
	case protocol.BlockKindTypeEmbed:
		if block.Kind.Embed != nil {
			e := block.Kind.Embed
			renderEmbedHTML(out, e.Url, e.Meta, e.Caption)
		}
	case protocol.BlockKindTypeMotionScene:
		if block.Kind.MotionScene != nil {
			ms := block.Kind.MotionScene
			at := 0.0
			if ms.PosterTimeSecs != nil {
				at = float64(*ms.PosterTimeSecs)
			}
			dur := 3.0
			if ms.DurationSecs != nil {
				dur = float64(*ms.DurationSecs)
			}
			label := "Dolly 2D Motion"
			if t, ok := nonEmptyStr(ms.Title); ok {
				label = t
			}
			if ctx.input.MotionPosterRenderer != nil {
				svg, err := ctx.input.MotionPosterRenderer(ms.Source, at)
				if err == nil && strings.TrimSpace(svg) != "" {
					fmt.Fprintf(out, "<figure>%s<figcaption>%s · %.1fs (frame %.1fs)</figcaption></figure>", note.SanitizeDocSvgMarkup(svg), html.EscapeString(label), dur, at)
				} else {
					errMsg := "motion scene render failed"
					if err != nil {
						errMsg = err.Error()
					}
					fmt.Fprintf(out, `<div class="box"><strong>%s</strong><br>%s</div>`, html.EscapeString(label), html.EscapeString(errMsg))
				}
			} else {
				fmt.Fprintf(out, `<div class="box"><strong>%s</strong> · %.1fs (frame %.1fs)</div>`, html.EscapeString(label), dur, at)
			}
		}
	case protocol.BlockKindTypeWidget:
		if block.Kind.Widget != nil {
			w := block.Kind.Widget
			label := w.WidgetId
			if w.Title != nil && *w.Title != "" {
				label = *w.Title
			}
			fmt.Fprintf(out, `<div class="box"><strong>Widget:</strong> %s (<code>%s</code>)</div>`, html.EscapeString(label), html.EscapeString(w.WidgetId))
		}
	case protocol.BlockKindTypeKpi:
		if block.Kind.Kpi != nil {
			renderKpiHTML(out, block.Kind.Kpi.Items)
		}
	case protocol.BlockKindTypeCompare:
		if block.Kind.Compare != nil {
			c := block.Kind.Compare
			if t, ok := nonEmptyStr(c.Title); ok {
				fmt.Fprintf(out, "<p><strong>%s</strong></p>", html.EscapeString(t))
			}
			fmt.Fprintf(out,
				`<div class="grid" style="grid-template-columns:1fr 1fr">%s%s</div>`,
				renderAssetFigure(c.BeforeLabel, c.BeforeAsset, ctx),
				renderAssetFigure(c.AfterLabel, c.AfterAsset, ctx),
			)
		}
	case protocol.BlockKindTypeMedia:
		if block.Kind.Media != nil {
			m := block.Kind.Media
			if m.MediaKind == protocol.MediaKindImage {
				if data, ok := NoteAssetDataURI(m.Src, ctx.input.Assets); ok {
					caption := ""
					if c, ok := nonEmptyStr(m.Caption); ok {
						caption = fmt.Sprintf("<figcaption>%s</figcaption>", html.EscapeString(c))
					}
					fmt.Fprintf(out, `<figure><img src="%s" alt="">%s</figure>`, data, caption)
					break
				}
			}
			fallback := m.Src
			if m.Caption != nil && *m.Caption != "" {
				fallback = *m.Caption
			}
			fmt.Fprintf(out, `<div class="box"><strong>%s:</strong> %s</div>`, string(m.MediaKind), html.EscapeString(fallback))
		}
	case protocol.BlockKindTypePreview:
		if block.Kind.Preview != nil {
			p := block.Kind.Preview
			label := p.Entry
			if p.Title != nil && *p.Title != "" {
				label = *p.Title
			}
			fmt.Fprintf(out, `<div class="box"><strong>Preview:</strong> %s (<code>%s</code>)</div>`, html.EscapeString(label), html.EscapeString(p.Entry))
		}
	case protocol.BlockKindTypeBaseEmbed:
		if block.Kind.BaseEmbed != nil {
			be := block.Kind.BaseEmbed
			sheet := "default"
			if be.SheetId != nil && *be.SheetId != "" {
				sheet = *be.SheetId
			}
			fmt.Fprintf(out, `<div class="box"><strong>Base:</strong> %s (sheet %s)</div>`, html.EscapeString(string(be.NoteId)), html.EscapeString(sheet))
		}
	case protocol.BlockKindTypeIssueCard:
		if block.Kind.IssueCard != nil {
			fmt.Fprintf(out, `<div class="box"><strong>Issue</strong> <code>%s</code></div>`, html.EscapeString(string(block.Kind.IssueCard.IssueId)))
		}
	case protocol.BlockKindTypeIssueList:
		var filters []string
		if block.Kind.IssueList != nil {
			il := block.Kind.IssueList
			if v, ok := nonEmptyStr(il.Repo); ok {
				filters = append(filters, "repo: "+v)
			}
			if il.Status != nil {
				st := string(*il.Status)
				if strings.TrimSpace(st) != "" {
					filters = append(filters, "status: "+strings.TrimSpace(st))
				}
			}
			if v, ok := nonEmptyStr(il.Tag); ok {
				filters = append(filters, "tag: "+v)
			}
		}
		summary := "all issues"
		if len(filters) > 0 {
			summary = strings.Join(filters, ", ")
		}
		fmt.Fprintf(out, `<div class="box"><strong>Issues:</strong> %s</div>`, html.EscapeString(summary))
	case protocol.BlockKindTypeColumns:
		var cols []protocol.DocBlock
		if block.Children != nil {
			cols = *block.Children
		}
		template := make([]string, len(cols))
		for i, c := range cols {
			ratio := 1.0
			if c.Kind.Type == protocol.BlockKindTypeColumn && c.Kind.Column != nil && c.Kind.Column.WidthRatio != nil {
				v := float64(*c.Kind.Column.WidthRatio)
				if !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0 {
					ratio = v
				}
			}
			template[i] = fmt.Sprintf("%gfr", ratio)
		}
		fmt.Fprintf(out, `<div class="grid" style="grid-template-columns:%s">`, strings.Join(template, " "))
		renderBlocksHTML(out, cols, ctx)
		out.WriteString("</div>")
		return
	case protocol.BlockKindTypeColumn:
		out.WriteString("<div>")
		if block.Children != nil {
			renderBlocksHTML(out, *block.Children, ctx)
		}
		out.WriteString("</div>")
		return
	case protocol.BlockKindTypeBookmark:
		if block.Kind.Bookmark != nil {
			bm := block.Kind.Bookmark
			label := bm.Url
			if t, ok := nonEmptyStr(bm.Title); ok {
				label = t
			}
			fmt.Fprintf(out, `<div class="box card"><a class="title" href="%s">%s</a>`, html.EscapeString(bm.Url), html.EscapeString(label))
			if d, ok := nonEmptyStr(bm.Description); ok {
				fmt.Fprintf(out, `<span class="desc">%s</span>`, html.EscapeString(d))
			}
			out.WriteString("</div>")
		}
	case protocol.BlockKindTypeToc:
		var maxLevel uint8 = 3
		if block.Kind.Toc != nil && block.Kind.Toc.MaxLevel != nil {
			maxLevel = *block.Kind.Toc.MaxLevel
		}
		if maxLevel < 1 {
			maxLevel = 1
		} else if maxLevel > 6 {
			maxLevel = 6
		}
		out.WriteString(renderTocHTML(ctx.headings, maxLevel))
	case protocol.BlockKindTypePageBreak:
		if ctx.input.Preset == protocol.NoteExportPresetSlides {
			out.WriteString(`</section><section class="slide">`)
		} else {
			out.WriteString(`<div class="page-break"></div>`)
		}
		if block.Kind.PageBreak != nil {
			if t, ok := nonEmptyStr(block.Kind.PageBreak.Title); ok {
				fmt.Fprintf(out, "<h2>%s</h2>", html.EscapeString(t))
			}
			if ctx.input.IncludeSpeakerNotes {
				if notes, ok := nonEmptyStr(block.Kind.PageBreak.SpeakerNotes); ok {
					fmt.Fprintf(out, `<div class="notes"><span class="label">Speaker notes:</span> %s</div>`, renderInlineHTML(notes))
				}
			}
		}
	}

	if block.Children != nil && len(*block.Children) > 0 {
		out.WriteString(`<div class="children">`)
		renderBlocksHTML(out, *block.Children, ctx)
		out.WriteString(`</div>`)
	}
}

func calloutExportColors(tone protocol.CalloutTone) (bg, border, titleColor string) {
	switch tone {
	case protocol.CalloutToneWarn:
		return "#FFF9EA", "#E5A93C", "#94531F"
	case protocol.CalloutToneDanger:
		return "#FDF2F0", "#A83A2C", "#A83A2C"
	case protocol.CalloutToneTip:
		return "#F2F8EB", "#4D7A2A", "#3B6125"
	case protocol.CalloutToneNote:
		return "#F7F4EE", "#B8AC9A", "#6E6257"
	default:
		return "#F3F7FB", "#2C6AA3", "#2C6AA3"
	}
}

func renderTableHTML(out *strings.Builder, tbl *protocol.BlockTable) {
	columns := len(tbl.Headers)
	for _, r := range tbl.Rows {
		if len(r) > columns {
			columns = len(r)
		}
	}
	if columns < 1 {
		columns = 1
	}
	alignAt := func(idx int) string {
		if tbl.Alignments != nil && idx < len(*tbl.Alignments) {
			return string((*tbl.Alignments)[idx])
		}
		return string(protocol.ColumnAlignLeft)
	}
	out.WriteString("<table>")
	if tbl.ColumnWidths != nil && len(*tbl.ColumnWidths) == columns {
		widths := *tbl.ColumnWidths
		allPos := true
		var total uint32
		for _, w := range widths {
			if w == 0 {
				allPos = false
				break
			}
			total += w
		}
		if allPos && total > 0 {
			out.WriteString("<colgroup>")
			for _, w := range widths {
				fmt.Fprintf(out, `<col style="width:%.1f%%">`, float64(w)*100.0/float64(total))
			}
			out.WriteString("</colgroup>")
		}
	}
	if len(tbl.Headers) > 0 {
		out.WriteString("<thead><tr>")
		for idx := 0; idx < columns; idx++ {
			val := ""
			if idx < len(tbl.Headers) {
				val = tbl.Headers[idx]
			}
			fmt.Fprintf(out, `<th style="text-align:%s">%s</th>`, alignAt(idx), renderInlineHTML(val))
		}
		out.WriteString("</tr></thead>")
	}
	out.WriteString("<tbody>")
	for _, row := range tbl.Rows {
		out.WriteString("<tr>")
		for idx := 0; idx < columns; idx++ {
			val := ""
			if idx < len(row) {
				val = row[idx]
			}
			fmt.Fprintf(out, `<td style="text-align:%s">%s</td>`, alignAt(idx), renderInlineHTML(val))
		}
		out.WriteString("</tr>")
	}
	out.WriteString("</tbody></table>")
}

func renderKpiHTML(out *strings.Builder, items []protocol.DocKpiItem) {
	if len(items) == 0 {
		return
	}
	cols := min(len(items), 4)
	fmt.Fprintf(out, `<div class="grid" style="grid-template-columns:repeat(%d, 1fr)">`, cols)
	for _, item := range items {
		fmt.Fprintf(out, `<div class="kpi"><div class="label">%s</div><div class="value">%s</div>`, html.EscapeString(item.Label), html.EscapeString(item.Value))
		if delta, ok := nonEmptyStr(item.Delta); ok {
			fmt.Fprintf(out, `<div class="delta">%s</div>`, html.EscapeString(delta))
		}
		out.WriteString("</div>")
	}
	out.WriteString("</div>")
}

func runesStartWith(slice, prefix []rune) bool {
	if len(slice) < len(prefix) {
		return false
	}
	for i := range prefix {
		if slice[i] != prefix[i] {
			return false
		}
	}
	return true
}

func findClosingRunes(chars []rune, from int, marker []rune) (int, bool) {
	limit := len(chars) - len(marker)
	for j := from + 1; j <= limit; j++ {
		if runesStartWith(chars[j:], marker) {
			return j, true
		}
	}
	return 0, false
}

func parseInlineMdLink(chars []rune, start int) (label, rawURL string, next int, ok bool) {
	closeIdx := -1
	for i := start + 1; i < len(chars); i++ {
		if chars[i] == ']' {
			closeIdx = i
			break
		}
	}
	if closeIdx < 0 || closeIdx+1 >= len(chars) || chars[closeIdx+1] != '(' {
		return "", "", 0, false
	}
	parenIdx := -1
	for i := closeIdx + 2; i < len(chars); i++ {
		if chars[i] == ')' {
			parenIdx = i
			break
		}
	}
	if parenIdx < 0 {
		return "", "", 0, false
	}
	u := string(chars[closeIdx+2 : parenIdx])
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", "", 0, false
	}
	return string(chars[start+1 : closeIdx]), u, parenIdx + 1, true
}

// renderInlineHTML renders inline Markdown (`code`, **bold**, *italic*, ~~strike~~, [label](http…),
// $math$, and line breaks) with everything else HTML-escaped.
func renderInlineHTML(input string) string {
	chars := []rune(input)
	var out strings.Builder
	out.Grow(len(input) + 16)
	var plain strings.Builder

	flush := func() {
		if plain.Len() > 0 {
			out.WriteString(html.EscapeString(plain.String()))
			plain.Reset()
		}
	}

	type inlinePair struct {
		marker []rune
		tag    string
	}
	pairs := []inlinePair{
		{marker: []rune{'*', '*'}, tag: "strong"},
		{marker: []rune{'~', '~'}, tag: "del"},
		{marker: []rune{'*'}, tag: "em"},
		{marker: []rune{'_'}, tag: "em"},
	}

	i := 0
	for i < len(chars) {
		c := chars[i]
		if c == '\\' && i+1 < len(chars) {
			plain.WriteRune(chars[i+1])
			i += 2
			continue
		}
		if c == '\n' {
			flush()
			out.WriteString("<br>")
			i++
			continue
		}
		if c == '`' {
			if end, ok := findClosingRunes(chars, i+1, []rune{'`'}); ok {
				flush()
				fmt.Fprintf(&out, "<code>%s</code>", html.EscapeString(string(chars[i+1:end])))
				i = end + 1
				continue
			}
		}
		if c == '$' {
			if end, ok := findClosingRunes(chars, i+1, []rune{'$'}); ok {
				tex := string(chars[i+1 : end])
				if mathML, ok := RenderMathHTML(tex, false); ok {
					flush()
					fmt.Fprintf(&out, "<span>%s</span>", mathML)
					i = end + 1
					continue
				}
			}
		}

		matchedPair := false
		for _, pair := range pairs {
			if runesStartWith(chars[i:], pair.marker) {
				if end, ok := findClosingRunes(chars, i+len(pair.marker), pair.marker); ok {
					flush()
					inner := string(chars[i+len(pair.marker) : end])
					fmt.Fprintf(&out, "<%s>%s</%s>", pair.tag, renderInlineHTML(inner), pair.tag)
					i = end + len(pair.marker)
					matchedPair = true
					break
				}
			}
		}
		if matchedPair {
			continue
		}

		if c == '[' {
			if label, rawURL, nextIdx, ok := parseInlineMdLink(chars, i); ok {
				flush()
				fmt.Fprintf(&out, `<a href="%s">%s</a>`, html.EscapeString(rawURL), renderInlineHTML(label))
				i = nextIdx
				continue
			}
		}

		plain.WriteRune(c)
		i++
	}
	flush()
	return out.String()
}
