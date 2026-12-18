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
	if handledChildren := renderBlockBodyHTML(out, block, ctx); handledChildren {
		return
	}
	if block.Children != nil && len(*block.Children) > 0 {
		out.WriteString(`<div class="children">`)
		renderBlocksHTML(out, *block.Children, ctx)
		out.WriteString(`</div>`)
	}
}

func renderBlockBodyHTML(out *strings.Builder, block *protocol.DocBlock, ctx *exportHTMLCtx) bool {
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse,
		protocol.BlockKindTypeHeading,
		protocol.BlockKindTypeBulleted,
		protocol.BlockKindTypeNumbered,
		protocol.BlockKindTypeTodo,
		protocol.BlockKindTypeCallout,
		protocol.BlockKindTypeQuote,
		protocol.BlockKindTypeDivider,
		protocol.BlockKindTypeToggle,
		protocol.BlockKindTypeCode,
		protocol.BlockKindTypeTable:
		return renderTextBlockHTML(out, block, ctx)
	case protocol.BlockKindTypeMath,
		protocol.BlockKindTypeChart,
		protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypeSvgArtifact,
		protocol.BlockKindTypeEmbed,
		protocol.BlockKindTypeMotionScene,
		protocol.BlockKindTypeKpi,
		protocol.BlockKindTypeCompare,
		protocol.BlockKindTypeMedia:
		renderVisualBlockHTML(out, block.Kind, ctx)
		return false
	default:
		return renderMetaAndLayoutBlockHTML(out, block, ctx)
	}
}

func renderTextBlockHTML(out *strings.Builder, block *protocol.DocBlock, ctx *exportHTMLCtx) bool {
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil && strings.TrimSpace(block.Kind.Prose.Text) != "" {
			fmt.Fprintf(out, "<p>%s</p>", renderInlineHTML(block.Kind.Prose.Text))
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			lvl := max(1, min(block.Kind.Heading.Level, 6))
			idx := ctx.nextHeading
			ctx.nextHeading++
			fmt.Fprintf(out, `<h%d id="h-%d">%s</h%d>`, lvl, idx, renderInlineHTML(block.Kind.Heading.Text), lvl)
		}
	case protocol.BlockKindTypeBulleted, protocol.BlockKindTypeNumbered:
		renderBlocksHTML(out, []protocol.DocBlock{*block}, ctx)
		return true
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
			return true
		}
	case protocol.BlockKindTypeCode:
		if block.Kind.Code != nil {
			out.WriteString(RenderCodeHTML(block.Kind.Code.Language, block.Kind.Code.Code))
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil {
			renderTableHTML(out, block.Kind.Table)
		}
	}
	return false
}

func renderVisualBlockHTML(out *strings.Builder, k protocol.BlockKind, ctx *exportHTMLCtx) {
	switch k.Type {
	case protocol.BlockKindTypeMath:
		renderMathBlockHTML(out, k.Math)
	case protocol.BlockKindTypeChart:
		if k.Chart != nil {
			fmt.Fprintf(out, "<figure>%s</figure>", RenderChartSVG(k.Chart.Title, k.Chart.Kind, k.Chart.Labels, k.Chart.Series))
		}
	case protocol.BlockKindTypeDiagram:
		renderDiagramBlockHTML(out, k.Diagram, ctx)
	case protocol.BlockKindTypeSvgArtifact:
		if k.SvgArtifact != nil {
			var anns []protocol.SvgNodeAnnotation
			if k.SvgArtifact.Annotations != nil {
				anns = *k.SvgArtifact.Annotations
			}
			renderSvgArtifactHTML(out, k.SvgArtifact.Title, k.SvgArtifact.SvgMarkup, anns)
		}
	case protocol.BlockKindTypeEmbed:
		if k.Embed != nil {
			renderEmbedHTML(out, k.Embed.Url, k.Embed.Meta, k.Embed.Caption)
		}
	case protocol.BlockKindTypeMotionScene:
		renderMotionSceneBlockHTML(out, k.MotionScene, ctx)
	case protocol.BlockKindTypeKpi:
		if k.Kpi != nil {
			renderKpiHTML(out, k.Kpi.Items)
		}
	case protocol.BlockKindTypeCompare:
		if k.Compare != nil {
			if t, ok := nonEmptyStr(k.Compare.Title); ok {
				fmt.Fprintf(out, "<p><strong>%s</strong></p>", html.EscapeString(t))
			}
			fmt.Fprintf(out, `<div class="grid" style="grid-template-columns:1fr 1fr">%s%s</div>`,
				renderAssetFigure(k.Compare.BeforeLabel, k.Compare.BeforeAsset, ctx),
				renderAssetFigure(k.Compare.AfterLabel, k.Compare.AfterAsset, ctx),
			)
		}
	case protocol.BlockKindTypeMedia:
		renderMediaBlockHTML(out, k.Media, ctx)
	}
}

func renderMathBlockHTML(out *strings.Builder, m *protocol.BlockMath) {
	if m == nil {
		return
	}
	display := m.Display == nil || *m.Display
	if rendered, ok := RenderMathHTML(m.Expression, display); ok {
		if display {
			fmt.Fprintf(out, `<div class="math-block">%s</div>`, rendered)
		} else {
			fmt.Fprintf(out, `<p><span>%s</span></p>`, rendered)
		}
		return
	}
	fmt.Fprintf(out, `<div class="box math-source">%s</div>`, html.EscapeString(m.Expression))
}

func renderDiagramBlockHTML(out *strings.Builder, d *protocol.BlockDiagram, ctx *exportHTMLCtx) {
	if d == nil {
		return
	}
	if ctx.input.DiagramRenderer == nil {
		if t, ok := nonEmptyStr(d.Title); ok {
			fmt.Fprintf(out, "<p><strong>%s</strong></p>", html.EscapeString(t))
		}
		lang := "mermaid"
		out.WriteString(RenderCodeHTML(&lang, d.Source))
		return
	}
	svg, err := ctx.input.DiagramRenderer(d.Source)
	if err == nil && strings.TrimSpace(svg) != "" {
		caption := ""
		if t, ok := nonEmptyStr(d.Title); ok {
			caption = fmt.Sprintf("<figcaption>%s</figcaption>", html.EscapeString(t))
		}
		fmt.Fprintf(out, "<figure>%s%s</figure>", note.SanitizeDocSvgMarkup(svg), caption)
		return
	}
	errMsg := "diagram render unavailable"
	if err != nil {
		errMsg = err.Error()
	}
	fmt.Fprintf(out, `<div class="box error"><span class="label">Mermaid: %s</span><pre class="code">%s</pre></div>`,
		html.EscapeString(errMsg), html.EscapeString(d.Source))
}

func renderMotionSceneBlockHTML(out *strings.Builder, ms *protocol.BlockMotionScene, ctx *exportHTMLCtx) {
	if ms == nil {
		return
	}
	at, dur := 0.0, 3.0
	if ms.PosterTimeSecs != nil {
		at = float64(*ms.PosterTimeSecs)
	}
	if ms.DurationSecs != nil {
		dur = float64(*ms.DurationSecs)
	}
	label := "Dolly 2D Motion"
	if t, ok := nonEmptyStr(ms.Title); ok {
		label = t
	}
	if ctx.input.MotionPosterRenderer == nil {
		fmt.Fprintf(out, `<div class="box"><strong>%s</strong> · %.1fs (frame %.1fs)</div>`, html.EscapeString(label), dur, at)
		return
	}
	svg, err := ctx.input.MotionPosterRenderer(ms.Source, at)
	if err == nil && strings.TrimSpace(svg) != "" {
		fmt.Fprintf(out, "<figure>%s<figcaption>%s · %.1fs (frame %.1fs)</figcaption></figure>", note.SanitizeDocSvgMarkup(svg), html.EscapeString(label), dur, at)
		return
	}
	errMsg := "motion scene render failed"
	if err != nil {
		errMsg = err.Error()
	}
	fmt.Fprintf(out, `<div class="box"><strong>%s</strong><br>%s</div>`, html.EscapeString(label), html.EscapeString(errMsg))
}

func renderMediaBlockHTML(out *strings.Builder, m *protocol.BlockMedia, ctx *exportHTMLCtx) {
	if m == nil {
		return
	}
	if m.MediaKind == protocol.MediaKindImage {
		if data, ok := NoteAssetDataURI(m.Src, ctx.input.Assets); ok {
			caption := ""
			if c, ok := nonEmptyStr(m.Caption); ok {
				caption = fmt.Sprintf("<figcaption>%s</figcaption>", html.EscapeString(c))
			}
			fmt.Fprintf(out, `<figure><img src="%s" alt="">%s</figure>`, data, caption)
			return
		}
	}
	fallback := m.Src
	if m.Caption != nil && *m.Caption != "" {
		fallback = *m.Caption
	}
	fmt.Fprintf(out, `<div class="box"><strong>%s:</strong> %s</div>`, string(m.MediaKind), html.EscapeString(fallback))
}

func renderMetaAndLayoutBlockHTML(out *strings.Builder, block *protocol.DocBlock, ctx *exportHTMLCtx) bool {
	switch block.Kind.Type {
	case protocol.BlockKindTypeWidget:
		if w := block.Kind.Widget; w != nil {
			label := w.WidgetId
			if w.Title != nil && *w.Title != "" {
				label = *w.Title
			}
			fmt.Fprintf(out, `<div class="box"><strong>Widget:</strong> %s (<code>%s</code>)</div>`, html.EscapeString(label), html.EscapeString(w.WidgetId))
		}
	case protocol.BlockKindTypePreview:
		if p := block.Kind.Preview; p != nil {
			label := p.Entry
			if p.Title != nil && *p.Title != "" {
				label = *p.Title
			}
			fmt.Fprintf(out, `<div class="box"><strong>Preview:</strong> %s (<code>%s</code>)</div>`, html.EscapeString(label), html.EscapeString(p.Entry))
		}
	case protocol.BlockKindTypeBaseEmbed:
		if be := block.Kind.BaseEmbed; be != nil {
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
		renderIssueListBlockHTML(out, block.Kind.IssueList)
	case protocol.BlockKindTypeColumns:
		renderColumnsBlockHTML(out, block.Children, ctx)
		return true
	case protocol.BlockKindTypeColumn:
		out.WriteString("<div>")
		if block.Children != nil {
			renderBlocksHTML(out, *block.Children, ctx)
		}
		out.WriteString("</div>")
		return true
	case protocol.BlockKindTypeBookmark:
		if bm := block.Kind.Bookmark; bm != nil {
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
		out.WriteString(renderTocHTML(ctx.headings, max(1, min(maxLevel, 6))))
	case protocol.BlockKindTypePageBreak:
		renderPageBreakBlockHTML(out, block.Kind.PageBreak, ctx)
	}
	return false
}

func renderIssueListBlockHTML(out *strings.Builder, il *protocol.BlockIssueList) {
	var filters []string
	if il != nil {
		if v, ok := nonEmptyStr(il.Repo); ok {
			filters = append(filters, "repo: "+v)
		}
		if il.Status != nil {
			if st := strings.TrimSpace(string(*il.Status)); st != "" {
				filters = append(filters, "status: "+st)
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
}

func renderColumnsBlockHTML(out *strings.Builder, children *[]protocol.DocBlock, ctx *exportHTMLCtx) {
	var cols []protocol.DocBlock
	if children != nil {
		cols = *children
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
}

func renderPageBreakBlockHTML(out *strings.Builder, pb *protocol.BlockPageBreak, ctx *exportHTMLCtx) {
	if ctx.input.Preset == protocol.NoteExportPresetSlides {
		out.WriteString(`</section><section class="slide">`)
	} else {
		out.WriteString(`<div class="page-break"></div>`)
	}
	if pb == nil {
		return
	}
	if t, ok := nonEmptyStr(pb.Title); ok {
		fmt.Fprintf(out, "<h2>%s</h2>", html.EscapeString(t))
	}
	if ctx.input.IncludeSpeakerNotes {
		if notes, ok := nonEmptyStr(pb.SpeakerNotes); ok {
			fmt.Fprintf(out, `<div class="notes"><span class="label">Speaker notes:</span> %s</div>`, renderInlineHTML(notes))
		}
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
