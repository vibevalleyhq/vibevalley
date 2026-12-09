package exporthtml

import (
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func internalErr(msg string, cause error) error {
	return &note.DomainError{
		Class:   note.ErrorClassInternal,
		BizCode: protocol.BizCodeInternalError,
		Message: msg,
		Cause:   cause,
	}
}

// DocHTMLInput configures self-contained standalone HTML export for a Block Doc.
type DocHTMLInput struct {
	Title               string
	Blocks              []protocol.DocBlock
	Assets              map[string]string
	CoverDataURI        *string
	CoverFocalY         *float64
	Preset              protocol.NoteExportPreset
	IncludeSpeakerNotes bool
	Print               bool
	// DiagramRenderer optionally renders Mermaid diagram source into standalone SVG.
	// When nil, diagram blocks render cleanly as syntax-highlighted mermaid code blocks.
	DiagramRenderer func(source string) (string, error)
	// MotionPosterRenderer optionally renders a Dolly 2D motion scene at posterTimeSecs into standalone SVG.
	// When nil, motionScene blocks render a clean summary box.
	MotionPosterRenderer func(source string, atSecs float64) (string, error)
}

type exportHeading struct {
	level uint8
	text  string
}

type exportHTMLCtx struct {
	input       *DocHTMLInput
	headings    []exportHeading
	nextHeading int
}

const exportBaseCSS = `
:root { color-scheme: light; --ink: #1F1914; --muted: #5E5852; --faint: #7A7067; --line: #E5DDD0; --surface: #FAF8F4; --accent: #4D7A2A; --link: #2C6AA3; }
* { box-sizing: border-box; }
html { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
body { margin: 0 auto; max-width: 820px; padding: 32px 24px; background: #fff; color: var(--ink); font: 10.5pt/1.6 "PingFang SC", "Hiragino Sans GB", "SF Pro Text", "Helvetica Neue", Arial, sans-serif; }
body.slides { max-width: 1040px; }
@media print { body { max-width: none; padding: 0; } }
h1, h2, h3, h4, h5, h6 { line-height: 1.3; margin: 1.2em 0 0.5em; break-after: avoid; }
h1.title { font-size: 21pt; margin-top: 0; }
a { color: var(--link); text-decoration: none; }
p { margin: 0.5em 0; }
code { font: 0.9em Menlo, "SF Mono", monospace; background: #F3EFE8; padding: 0 4px; border-radius: 3px; }
pre.code { font: 8.5pt/1.5 Menlo, "SF Mono", monospace; background: var(--surface); border: 0.6pt solid var(--line); border-radius: 4px; padding: 10px 12px; white-space: pre-wrap; word-break: break-word; }
pre.code code { background: none; padding: 0; font: inherit; }
pre.code .lang { float: right; font-size: 7.5pt; color: var(--faint); }
img.cover { display: block; width: 100%; height: 46mm; object-fit: cover; border-radius: 6px; margin-bottom: 12px; }
figure { margin: 0.8em 0; break-inside: avoid; text-align: center; }
figure img, figure svg { max-width: 100%; height: auto; }
figcaption { font-size: 8.5pt; color: var(--faint); margin-top: 4px; }
.box { background: var(--surface); border: 0.6pt solid var(--line); border-radius: 4px; padding: 8px 10px; margin: 0.6em 0; break-inside: avoid; }
.callout { border-left: 3px solid; border-radius: 4px; padding: 10px 12px; margin: 0.6em 0; }
.callout .label { font-weight: 700; display: block; }
blockquote { margin: 0.6em 0; padding: 4px 12px; border-left: 2.5px solid #B8ADA0; font-style: italic; }
blockquote .by { display: block; font-style: normal; font-size: 9pt; color: #6E6257; }
hr { border: 0; border-top: 0.6pt solid var(--line); margin: 1em 0; }
.todo { display: flex; gap: 6px; align-items: baseline; margin: 0.3em 0; }
.todo.done { color: var(--faint); text-decoration: line-through; }
details { background: #FAF9F6; border: 0.6pt solid var(--line); border-radius: 4px; padding: 8px 10px; margin: 0.6em 0; }
summary { font-weight: 600; }
table { width: 100%; border-collapse: collapse; margin: 0.8em 0; font-size: 9pt; }
th, td { border: 0.5pt solid #DDD6CA; padding: 6px 7px; vertical-align: top; }
th { background: #F4F1EA; font-weight: 600; }
tr:nth-child(even) td { background: #FAF9F6; }
tr { break-inside: avoid; }
.grid { display: grid; gap: 12px; margin: 0.6em 0; }
.kpi { background: var(--surface); border: 0.6pt solid var(--line); border-radius: 4px; padding: 8px 10px; }
.kpi .label { font-size: 8pt; color: #6E6257; }
.kpi .value { font-size: 14pt; font-weight: 700; }
.kpi .delta { font-size: 8.5pt; color: var(--accent); }
.math-block { text-align: center; margin: 0.8em 0; overflow-x: auto; }
.math-source { font: 9pt Menlo, monospace; }
.toc { background: var(--surface); border: 0.6pt solid var(--line); border-radius: 4px; padding: 10px 14px; margin: 0.8em 0; }
.toc ol { margin: 0; padding-left: 1.2em; }
.toc .l2 { padding-left: 1em; } .toc .l3 { padding-left: 2em; } .toc .l4, .toc .l5, .toc .l6 { padding-left: 3em; }
.card .badge { font-size: 8pt; font-weight: 600; color: var(--accent); }
.card .title { font-weight: 600; display: block; }
.card .desc, .card .meta { font-size: 8.5pt; color: var(--muted); display: block; }
.card .url { font: 8pt Menlo, monospace; color: var(--link); word-break: break-all; }
.error { background: #FDF2F0; border: 0.6pt solid #E4B4AC; }
.error .label { color: #A83A2C; font-weight: 700; font-size: 8.5pt; }
.notes { background: #FFF9EA; border-left: 3px solid #E5A93C; border-radius: 4px; padding: 8px 10px; margin: 0.6em 0; font-size: 8.5pt; }
.notes .label { font-weight: 700; color: #94531F; }
.children { margin-left: 1.2em; }
.page-break { break-before: page; }
section.slide + section.slide { break-before: page; }
@media screen { section.slide { border: 0.6pt solid var(--line); border-radius: 6px; padding: 24px 32px; margin: 0 0 24px; aspect-ratio: 16 / 9; overflow: hidden; } }
`

// RenderDocHTML renders a Block Doc as one self-contained, print-ready HTML page.
func RenderDocHTML(input DocHTMLInput) string {
	preset := input.Preset
	if preset != protocol.NoteExportPresetSlides {
		preset = protocol.NoteExportPresetDoc
	}
	input.Preset = preset

	var headings []exportHeading
	collectExportHeadings(input.Blocks, &headings)
	ctx := &exportHTMLCtx{
		input:       &input,
		headings:    headings,
		nextHeading: 0,
	}

	var body strings.Builder
	body.Grow(8192)
	if input.CoverDataURI != nil && strings.TrimSpace(*input.CoverDataURI) != "" {
		focal := 50.0
		if input.CoverFocalY != nil && !math.IsNaN(*input.CoverFocalY) && !math.IsInf(*input.CoverFocalY, 0) {
			y := *input.CoverFocalY
			if y < 0 {
				y = 0
			} else if y > 1 {
				y = 1
			}
			focal = math.Round(y * 100.0)
		}
		fmt.Fprintf(&body, `<img class="cover" src="%s" alt="" style="object-position: 50%% %.0f%%">`, *input.CoverDataURI, focal)
	}
	fmt.Fprintf(&body, `<h1 class="title">%s</h1>`, escapeHTML(strings.TrimSpace(input.Title)))
	if preset == protocol.NoteExportPresetDoc && len(ctx.headings) > 0 {
		body.WriteString(renderTocHTML(ctx.headings, 3))
	}

	switch preset {
	case protocol.NoteExportPresetSlides:
		body.WriteString(`<section class="slide">`)
		renderBlocksHTML(&body, input.Blocks, ctx)
		body.WriteString(`</section>`)
	default:
		body.WriteString(`<main>`)
		renderBlocksHTML(&body, input.Blocks, ctx)
		body.WriteString(`</main>`)
	}

	printScript := ""
	if input.Print {
		printScript = "<script>addEventListener('load',()=>setTimeout(()=>print(),300));</script>"
	}

	return fmt.Sprintf(
		"<!doctype html>\n<html lang=\"zh\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>%s</title>\n<style>%s</style>\n</head>\n<body class=\"%s\">\n%s\n%s\n</body>\n</html>\n",
		escapeHTML(strings.TrimSpace(input.Title)),
		exportStylesheet(preset),
		string(preset),
		body.String(),
		printScript,
	)
}

func exportStylesheet(preset protocol.NoteExportPreset) string {
	page := "@page { size: A4; margin: 20mm; }"
	if preset == protocol.NoteExportPresetSlides {
		page = "@page { size: 297mm 167mm; margin: 14mm 18mm; }"
	}
	return page + "\n" + exportBaseCSS
}

func collectExportHeadings(blocks []protocol.DocBlock, out *[]exportHeading) {
	for i := range blocks {
		b := &blocks[i]
		if b.Kind.Type == protocol.BlockKindTypeHeading && b.Kind.Heading != nil {
			lvl := b.Kind.Heading.Level
			if lvl < 1 {
				lvl = 1
			} else if lvl > 6 {
				lvl = 6
			}
			*out = append(*out, exportHeading{level: lvl, text: b.Kind.Heading.Text})
		}
		if b.Children != nil {
			collectExportHeadings(*b.Children, out)
		}
	}
}

func renderTocHTML(headings []exportHeading, maxLevel uint8) string {
	var out strings.Builder
	out.WriteString(`<nav class="toc"><ol>`)
	for idx, h := range headings {
		if h.level > maxLevel {
			continue
		}
		fmt.Fprintf(&out, `<li class="l%d"><a href="#h-%d">%s</a></li>`, h.level, idx, renderInlineHTML(h.text))
	}
	out.WriteString(`</ol></nav>`)
	return out.String()
}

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
				fmt.Fprintf(out, `<span class="by">— %s</span>`, escapeHTML(by))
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
				fmt.Fprintf(out, `<div class="box math-source">%s</div>`, escapeHTML(block.Kind.Math.Expression))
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
						caption = fmt.Sprintf("<figcaption>%s</figcaption>", escapeHTML(t))
					}
					fmt.Fprintf(out, "<figure>%s%s</figure>", note.SanitizeDocSvgMarkup(svg), caption)
				} else {
					errMsg := "diagram render unavailable"
					if err != nil {
						errMsg = err.Error()
					}
					fmt.Fprintf(out,
						`<div class="box error"><span class="label">Mermaid: %s</span><pre class="code">%s</pre></div>`,
						escapeHTML(errMsg), escapeHTML(d.Source),
					)
				}
			} else {
				if t, ok := nonEmptyStr(d.Title); ok {
					fmt.Fprintf(out, "<p><strong>%s</strong></p>", escapeHTML(t))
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
					fmt.Fprintf(out, "<figure>%s<figcaption>%s · %.1fs (frame %.1fs)</figcaption></figure>", note.SanitizeDocSvgMarkup(svg), escapeHTML(label), dur, at)
				} else {
					errMsg := "motion scene render failed"
					if err != nil {
						errMsg = err.Error()
					}
					fmt.Fprintf(out, `<div class="box"><strong>%s</strong><br>%s</div>`, escapeHTML(label), escapeHTML(errMsg))
				}
			} else {
				fmt.Fprintf(out, `<div class="box"><strong>%s</strong> · %.1fs (frame %.1fs)</div>`, escapeHTML(label), dur, at)
			}
		}
	case protocol.BlockKindTypeWidget:
		if block.Kind.Widget != nil {
			w := block.Kind.Widget
			label := w.WidgetId
			if w.Title != nil && *w.Title != "" {
				label = *w.Title
			}
			fmt.Fprintf(out, `<div class="box"><strong>Widget:</strong> %s (<code>%s</code>)</div>`, escapeHTML(label), escapeHTML(w.WidgetId))
		}
	case protocol.BlockKindTypeKpi:
		if block.Kind.Kpi != nil {
			renderKpiHTML(out, block.Kind.Kpi.Items)
		}
	case protocol.BlockKindTypeCompare:
		if block.Kind.Compare != nil {
			c := block.Kind.Compare
			if t, ok := nonEmptyStr(c.Title); ok {
				fmt.Fprintf(out, "<p><strong>%s</strong></p>", escapeHTML(t))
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
						caption = fmt.Sprintf("<figcaption>%s</figcaption>", escapeHTML(c))
					}
					fmt.Fprintf(out, `<figure><img src="%s" alt="">%s</figure>`, data, caption)
					break
				}
			}
			fallback := m.Src
			if m.Caption != nil && *m.Caption != "" {
				fallback = *m.Caption
			}
			fmt.Fprintf(out, `<div class="box"><strong>%s:</strong> %s</div>`, string(m.MediaKind), escapeHTML(fallback))
		}
	case protocol.BlockKindTypePreview:
		if block.Kind.Preview != nil {
			p := block.Kind.Preview
			label := p.Entry
			if p.Title != nil && *p.Title != "" {
				label = *p.Title
			}
			fmt.Fprintf(out, `<div class="box"><strong>Preview:</strong> %s (<code>%s</code>)</div>`, escapeHTML(label), escapeHTML(p.Entry))
		}
	case protocol.BlockKindTypeBaseEmbed:
		if block.Kind.BaseEmbed != nil {
			be := block.Kind.BaseEmbed
			sheet := "default"
			if be.SheetId != nil && *be.SheetId != "" {
				sheet = *be.SheetId
			}
			fmt.Fprintf(out, `<div class="box"><strong>Base:</strong> %s (sheet %s)</div>`, escapeHTML(string(be.NoteId)), escapeHTML(sheet))
		}
	case protocol.BlockKindTypeIssueCard:
		if block.Kind.IssueCard != nil {
			fmt.Fprintf(out, `<div class="box"><strong>Issue</strong> <code>%s</code></div>`, escapeHTML(string(block.Kind.IssueCard.IssueId)))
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
		fmt.Fprintf(out, `<div class="box"><strong>Issues:</strong> %s</div>`, escapeHTML(summary))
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
			fmt.Fprintf(out, `<div class="box card"><a class="title" href="%s">%s</a>`, escapeHTML(bm.Url), escapeHTML(label))
			if d, ok := nonEmptyStr(bm.Description); ok {
				fmt.Fprintf(out, `<span class="desc">%s</span>`, escapeHTML(d))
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
				fmt.Fprintf(out, "<h2>%s</h2>", escapeHTML(t))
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
		fmt.Fprintf(out, `<div class="kpi"><div class="label">%s</div><div class="value">%s</div>`, escapeHTML(item.Label), escapeHTML(item.Value))
		if delta, ok := nonEmptyStr(item.Delta); ok {
			fmt.Fprintf(out, `<div class="delta">%s</div>`, escapeHTML(delta))
		}
		out.WriteString("</div>")
	}
	out.WriteString("</div>")
}

const lightSvgStyleTag = `<style>svg{color-scheme:light;--vv-page:#FCFCFB;--vv-side:#F6F5F3;--vv-surface:#FAF8F4;--vv-elevated:#FCFCFB;--vv-ink:#1F1914;--vv-muted:#5E5852;--vv-faint:#716A64;--vv-line:#D8D0C4;--vv-line-strong:#B8ADA0;--vv-accent:#4D7A2A;--vv-leaf:#74A046;--vv-wheat:#E5A93C;--vv-berry:#A83A2C;--vv-water:#2C6AA3;--vv-ok-soft:#E8F0DE;--vv-bad-soft:#F8E4E0;--vv-warn-soft:#FBF0D9;--vv-font-sans:"PingFang SC","SF Pro Text",sans-serif;--vv-font-mono:Menlo,monospace;}</style>`

func injectLightSvgStyle(rawSvg string) string {
	sanitized := note.SanitizeDocSvgMarkup(rawSvg)
	start := strings.Index(sanitized, "<svg")
	if start >= 0 {
		if relClose := strings.IndexByte(sanitized[start:], '>'); relClose >= 0 {
			pos := start + relClose + 1
			return sanitized[:pos] + lightSvgStyleTag + sanitized[pos:]
		}
	}
	return sanitized
}

func renderSvgArtifactHTML(out *strings.Builder, title *string, svgMarkup string, annotations []protocol.SvgNodeAnnotation) {
	caption := ""
	if t, ok := nonEmptyStr(title); ok {
		caption = fmt.Sprintf("<figcaption>%s</figcaption>", escapeHTML(t))
	}
	fmt.Fprintf(out, "<figure>%s%s</figure>", injectLightSvgStyle(svgMarkup), caption)
	if len(annotations) == 0 {
		return
	}
	out.WriteString("<table><thead><tr><th>Node</th><th>Badge</th><th>Title</th><th>Detail</th></tr></thead><tbody>")
	for _, a := range annotations {
		badge := "—"
		if a.Badge != nil {
			badge = *a.Badge
		}
		fmt.Fprintf(out,
			"<tr><td><code>%s</code></td><td>%s</td><td><strong>%s</strong></td><td>%s</td></tr>",
			escapeHTML(a.NodeId), escapeHTML(badge), escapeHTML(a.Title), escapeHTML(a.Detail),
		)
	}
	out.WriteString("</tbody></table>")
}

func renderEmbedHTML(out *strings.Builder, rawURL string, meta *protocol.EmbedMeta, caption *string) {
	provider := protocol.EmbedKindWeb
	if meta != nil {
		provider = meta.Provider
	}
	link := rawURL
	if meta != nil && strings.TrimSpace(meta.CanonicalUrl) != "" {
		link = strings.TrimSpace(meta.CanonicalUrl)
	}
	field := func(get func(*protocol.EmbedMeta) *string) (string, bool) {
		if meta == nil {
			return "", false
		}
		return nonEmptyStr(get(meta))
	}

	var badge string
	switch provider {
	case protocol.EmbedKindTwitter:
		badge = "X"
	case protocol.EmbedKindYoutube:
		badge = "YouTube"
	case protocol.EmbedKindBilibili:
		badge = "Bilibili"
	case protocol.EmbedKindGithub:
		badge = "GitHub"
	case protocol.EmbedKindFigma:
		badge = "Figma"
	default:
		if s, ok := field(func(m *protocol.EmbedMeta) *string { return m.SiteName }); ok {
			badge = s
		} else {
			badge = "Web"
		}
	}

	var title string
	if provider == protocol.EmbedKindTwitter {
		if a, ok := field(func(m *protocol.EmbedMeta) *string { return m.AuthorName }); ok {
			title = a
		} else {
			title = "X / Twitter"
		}
	} else {
		if t, ok := field(func(m *protocol.EmbedMeta) *string { return m.Title }); ok {
			title = t
		} else {
			title = link
		}
	}

	body, hasBody := field(func(m *protocol.EmbedMeta) *string { return m.Description })
	if !hasBody && provider == protocol.EmbedKindTwitter {
		body, hasBody = field(func(m *protocol.EmbedMeta) *string { return m.Title })
	}

	var details []string
	switch provider {
	case protocol.EmbedKindTwitter:
		if h, ok := field(func(m *protocol.EmbedMeta) *string { return m.AuthorHandle }); ok {
			details = append(details, "@"+strings.TrimLeft(h, "@"))
		}
		if p, ok := field(func(m *protocol.EmbedMeta) *string { return m.PublishedAt }); ok {
			details = append(details, p)
		}
		if s, ok := field(func(m *protocol.EmbedMeta) *string { return m.StatsLabel }); ok {
			details = append(details, s)
		}
	case protocol.EmbedKindYoutube, protocol.EmbedKindBilibili:
		if a, ok := field(func(m *protocol.EmbedMeta) *string { return m.AuthorName }); ok {
			details = append(details, a)
		}
		if b, ok := field(func(m *protocol.EmbedMeta) *string { return m.Bvid }); ok {
			details = append(details, b)
		}
		if meta != nil && meta.DurationSecs != nil {
			details = append(details, formatHHMMSS(*meta.DurationSecs))
		}
	}

	fmt.Fprintf(out, `<div class="box card"><span class="badge">%s</span><span class="title">%s</span>`, escapeHTML(badge), escapeHTML(title))
	if len(details) > 0 {
		fmt.Fprintf(out, `<span class="meta">%s</span>`, escapeHTML(strings.Join(details, " · ")))
	}
	if hasBody {
		fmt.Fprintf(out, `<span class="desc">%s</span>`, escapeHTML(body))
	}
	fmt.Fprintf(out, `<a class="url" href="%s">%s</a>`, escapeHTML(link), escapeHTML(link))
	if c, ok := nonEmptyStr(caption); ok {
		fmt.Fprintf(out, `<span class="desc">%s</span>`, escapeHTML(c))
	}
	out.WriteString("</div>")
}

func formatHHMMSS(secs uint32) string {
	h := secs / 3600
	m := (secs % 3600) / 60
	s := secs % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func renderAssetFigure(label, asset string, ctx *exportHTMLCtx) string {
	if data, ok := NoteAssetDataURI(asset, ctx.input.Assets); ok {
		return fmt.Sprintf(`<figure><img src="%s" alt=""><figcaption>%s</figcaption></figure>`, data, escapeHTML(label))
	}
	return fmt.Sprintf(`<div class="box"><strong>%s:</strong> %s</div>`, escapeHTML(label), escapeHTML(asset))
}

func sanitizeNoteAssetRel(raw string) (string, bool) {
	rel := strings.TrimPrefix(strings.TrimSpace(raw), "./")
	if !strings.HasPrefix(rel, "asset/") {
		return "", false
	}
	if slices.Contains(strings.Split(rel, "/"), "..") {
		return "", false
	}
	return rel, true
}

// NoteAssetDataURI resolves an in-note relative asset path (`asset/...`) against preloaded data URIs,
// rejecting paths outside `asset/` or containing `..`.
func NoteAssetDataURI(raw string, assets map[string]string) (string, bool) {
	if len(assets) == 0 {
		return "", false
	}
	rel, ok := sanitizeNoteAssetRel(raw)
	if !ok {
		return "", false
	}
	uri, exists := assets[rel]
	return uri, exists
}

func exportImageMIME(path string) (string, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	case ".svg":
		return "image/svg+xml", true
	default:
		return "", false
	}
}

func readImageDataURI(path string) (string, bool) {
	mime, ok := exportImageMIME(path)
	if !ok {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return "", false
	}
	return fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(data)), true
}

// LoadNoteAssets reads all image assets under <noteDir>/asset/ and the optional coverPath as data URIs.
func LoadNoteAssets(noteDir string, coverPath string) (map[string]string, *string) {
	assets := make(map[string]string)
	if strings.TrimSpace(noteDir) != "" {
		assetDir := filepath.Join(noteDir, "asset")
		if entries, err := os.ReadDir(assetDir); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				name := entry.Name()
				if uri, ok := readImageDataURI(filepath.Join(assetDir, name)); ok {
					assets["asset/"+name] = uri
				}
			}
		}
	}
	var cover *string
	if strings.TrimSpace(coverPath) != "" {
		if uri, ok := readImageDataURI(coverPath); ok {
			cover = &uri
		}
	}
	return assets, cover
}

// SanitizeExportStem sanitizes a note ID into a filesystem-safe export filename stem.
func SanitizeExportStem(id string) string {
	var b strings.Builder
	b.Grow(len(id))
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "note"
	}
	return b.String()
}

// ExportHTMLFilename returns the canonical export filename `<sanitized_id>_<preset>.html`.
func ExportHTMLFilename(noteID protocol.NoteId, preset protocol.NoteExportPreset) string {
	if preset != protocol.NoteExportPresetSlides {
		preset = protocol.NoteExportPresetDoc
	}
	return fmt.Sprintf("%s_%s.html", SanitizeExportStem(string(noteID)), string(preset))
}

// ExportHTMLURL returns the canonical API URL for a note HTML export.
func ExportHTMLURL(noteID protocol.NoteId, preset protocol.NoteExportPreset) string {
	if preset != protocol.NoteExportPresetSlides {
		preset = protocol.NoteExportPresetDoc
	}
	return fmt.Sprintf("/api/v1/note/%s/export.html?preset=%s", string(noteID), string(preset))
}

// WriteExportHTMLAtomic atomically writes rendered HTML to targetPath (creating parent dirs as needed).
func WriteExportHTMLAtomic(targetPath string, html string) (protocol.NoteExportHtmlResult, error) {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return protocol.NoteExportHtmlResult{}, internalErr("create export directory failed", err)
	}
	tmp, err := os.CreateTemp(dir, ".vv-export-*.tmp")
	if err != nil {
		return protocol.NoteExportHtmlResult{}, internalErr("create temp export file failed", err)
	}
	tmpPath := tmp.Name()
	data := []byte(html)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return protocol.NoteExportHtmlResult{}, internalErr("write temp export file failed", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return protocol.NoteExportHtmlResult{}, internalErr("close temp export file failed", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return protocol.NoteExportHtmlResult{}, internalErr("rename export file failed", err)
	}
	canonical := targetPath
	if resolved, err := filepath.EvalSymlinks(targetPath); err == nil {
		canonical = resolved
	} else if abs, err := filepath.Abs(targetPath); err == nil {
		canonical = abs
	}
	return protocol.NoteExportHtmlResult{
		Path:     canonical,
		Filename: filepath.Base(targetPath),
		Bytes:    uint64(len(data)),
	}, nil
}

func escapeHTML(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for _, c := range s {
		switch c {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		case '\'':
			out.WriteString("&#39;")
		default:
			out.WriteRune(c)
		}
	}
	return out.String()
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
			out.WriteString(escapeHTML(plain.String()))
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
				fmt.Fprintf(&out, "<code>%s</code>", escapeHTML(string(chars[i+1:end])))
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
				fmt.Fprintf(&out, `<a href="%s">%s</a>`, escapeHTML(rawURL), renderInlineHTML(label))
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
