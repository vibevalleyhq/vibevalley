package exporthtml

import (
	"encoding/base64"
	"fmt"
	"html"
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
	fmt.Fprintf(&body, `<h1 class="title">%s</h1>`, html.EscapeString(strings.TrimSpace(input.Title)))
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
		html.EscapeString(strings.TrimSpace(input.Title)),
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
		caption = fmt.Sprintf("<figcaption>%s</figcaption>", html.EscapeString(t))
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
			html.EscapeString(a.NodeId), html.EscapeString(badge), html.EscapeString(a.Title), html.EscapeString(a.Detail),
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

	fmt.Fprintf(out, `<div class="box card"><span class="badge">%s</span><span class="title">%s</span>`, html.EscapeString(badge), html.EscapeString(title))
	if len(details) > 0 {
		fmt.Fprintf(out, `<span class="meta">%s</span>`, html.EscapeString(strings.Join(details, " · ")))
	}
	if hasBody {
		fmt.Fprintf(out, `<span class="desc">%s</span>`, html.EscapeString(body))
	}
	fmt.Fprintf(out, `<a class="url" href="%s">%s</a>`, html.EscapeString(link), html.EscapeString(link))
	if c, ok := nonEmptyStr(caption); ok {
		fmt.Fprintf(out, `<span class="desc">%s</span>`, html.EscapeString(c))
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
		return fmt.Sprintf(`<figure><img src="%s" alt=""><figcaption>%s</figcaption></figure>`, data, html.EscapeString(label))
	}
	return fmt.Sprintf(`<div class="box"><strong>%s:</strong> %s</div>`, html.EscapeString(label), html.EscapeString(asset))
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
func WriteExportHTMLAtomic(targetPath string, content string) (protocol.NoteExportHtmlResult, error) {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return protocol.NoteExportHtmlResult{}, internalErr("create export directory failed", err)
	}
	tmp, err := os.CreateTemp(dir, ".vv-export-*.tmp")
	if err != nil {
		return protocol.NoteExportHtmlResult{}, internalErr("create temp export file failed", err)
	}
	tmpPath := tmp.Name()
	data := []byte(content)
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
