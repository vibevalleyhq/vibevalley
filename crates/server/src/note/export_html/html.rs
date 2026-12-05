// `DocBlock[]` to one self-contained, print-ready HTML page.

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::path::Path;

use base64::Engine as _;
use vibevalley_protocol::{BlockKind, CalloutTone, ColumnAlign, DocBlock, DocKpiItem, EmbedKind, EmbedMeta, MediaKind, NoteExportPreset, SvgNodeAnnotation};

use v_pele::{RenderOptions as PeleOptions, ThemeMode as PeleThemeMode, ThemePalette as PelePalette};

use crate::note::export_html::chart_svg::render_chart_svg;
use crate::note::export_html::highlight::code_html;
use crate::note::export_html::math::math_svg;

/// Body text size in pt; inline formulas are typeset at this size.
const BODY_PT: f32 = 10.5;

pub struct DocHtmlInput<'a> {
    pub title: &'a str,
    pub blocks: &'a [DocBlock],
    /// Preloaded `asset/<file>` -> `data:image/...;base64,...` map for inlined note images.
    pub assets: &'a BTreeMap<String, String>,
    pub cover_data_uri: Option<&'a str>,
    pub cover_focal_y: Option<f64>,
    pub preset: NoteExportPreset,
    pub include_speaker_notes: bool,
    /// Opens the print dialog once the page loads.
    pub print: bool,
}

struct Heading {
    level: u8,
    text: String,
}

struct Ctx<'a> {
    input: &'a DocHtmlInput<'a>,
    headings: Vec<Heading>,
    next_heading: usize,
}

/// Renders the note as one HTML document that needs nothing else to display or print.
pub fn render_doc_html(input: &DocHtmlInput<'_>) -> String {
    let mut headings = Vec::new();
    collect_headings(input.blocks, &mut headings);
    let mut ctx = Ctx {
        input,
        headings,
        next_heading: 0,
    };

    let mut body = String::with_capacity(8192);
    if let Some(src) = input.cover_data_uri {
        let focal = input.cover_focal_y.map(|y| (y.clamp(0.0, 1.0) * 100.0).round()).unwrap_or(50.0);
        let _ = write!(body, r#"<img class="cover" src="{src}" alt="" style="object-position: 50% {focal}%">"#);
    }
    let _ = write!(body, r#"<h1 class="title">{}</h1>"#, esc(input.title.trim()));
    if input.preset == NoteExportPreset::Doc && !ctx.headings.is_empty() {
        body.push_str(&toc_html(&ctx.headings, 3));
    }

    match input.preset {
        NoteExportPreset::Doc => {
            body.push_str("<main>");
            blocks_html(&mut body, input.blocks, &mut ctx);
            body.push_str("</main>");
        }
        NoteExportPreset::Slides => {
            body.push_str(r#"<section class="slide">"#);
            blocks_html(&mut body, input.blocks, &mut ctx);
            body.push_str("</section>");
        }
    }

    let print_script = if input.print {
        "<script>addEventListener('load',()=>setTimeout(()=>print(),300));</script>"
    } else {
        ""
    };
    format!(
        "<!doctype html>\n<html lang=\"zh\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>{title}</title>\n<style>{css}</style>\n</head>\n<body class=\"{preset}\">\n{body}\n{print_script}\n</body>\n</html>\n",
        title = esc(input.title.trim()),
        css = stylesheet(input.preset),
        preset = input.preset.as_str(),
    )
}

fn stylesheet(preset: NoteExportPreset) -> String {
    let page = match preset {
        NoteExportPreset::Doc => "@page { size: A4; margin: 20mm; }",
        NoteExportPreset::Slides => "@page { size: 297mm 167mm; margin: 14mm 18mm; }",
    };
    format!("{page}\n{BASE_CSS}")
}

const BASE_CSS: &str = r#"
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
"#;

fn collect_headings(blocks: &[DocBlock], out: &mut Vec<Heading>) {
    for block in blocks {
        if let BlockKind::Heading { level, text } = &block.kind {
            out.push(Heading {
                level: (*level).clamp(1, 6),
                text: text.clone(),
            });
        }
        if let Some(children) = &block.children {
            collect_headings(children, out);
        }
    }
}

fn toc_html(headings: &[Heading], max_level: u8) -> String {
    let mut out = String::from(r#"<nav class="toc"><ol>"#);
    for (index, heading) in headings.iter().enumerate().filter(|(_, h)| h.level <= max_level) {
        let _ = write!(
            out,
            r##"<li class="l{}"><a href="#h-{index}">{}</a></li>"##,
            heading.level,
            inline_html(&heading.text)
        );
    }
    out.push_str("</ol></nav>");
    out
}

/// Renders sibling blocks; adjacent bulleted or numbered items share one `<ul>` or `<ol>`, each item holding its own
/// children.
fn blocks_html(out: &mut String, blocks: &[DocBlock], ctx: &mut Ctx<'_>) {
    let list_tag = |kind: &BlockKind| match kind {
        BlockKind::Bulleted { .. } => Some("ul"),
        BlockKind::Numbered { .. } => Some("ol"),
        _ => None,
    };
    let mut i = 0;
    while i < blocks.len() {
        let Some(tag) = list_tag(&blocks[i].kind) else {
            block_html(out, &blocks[i], ctx);
            i += 1;
            continue;
        };
        let _ = write!(out, "<{tag}>");
        while let Some(item) = blocks.get(i).filter(|b| list_tag(&b.kind) == Some(tag)) {
            let (BlockKind::Bulleted { text } | BlockKind::Numbered { text }) = &item.kind else {
                break;
            };
            let _ = write!(out, "<li>{}", inline_html(text));
            blocks_html(out, item.children.as_deref().unwrap_or(&[]), ctx);
            out.push_str("</li>");
            i += 1;
        }
        let _ = write!(out, "</{tag}>");
    }
}

fn block_html(out: &mut String, block: &DocBlock, ctx: &mut Ctx<'_>) {
    match &block.kind {
        BlockKind::Prose { text } => {
            if !text.trim().is_empty() {
                let _ = write!(out, "<p>{}</p>", inline_html(text));
            }
        }
        BlockKind::Heading { level, text } => {
            let level = (*level).clamp(1, 6);
            let index = ctx.next_heading;
            ctx.next_heading += 1;
            let _ = write!(out, r#"<h{level} id="h-{index}">{}</h{level}>"#, inline_html(text));
        }
        BlockKind::Bulleted { .. } | BlockKind::Numbered { .. } => {
            blocks_html(out, std::slice::from_ref(block), ctx);
            return;
        }
        BlockKind::Todo { checked, text } => {
            let (class, mark) = if *checked { ("todo done", " checked") } else { ("todo", "") };
            let _ = write!(
                out,
                r#"<div class="{class}"><input type="checkbox" disabled{mark}><span>{}</span></div>"#,
                inline_html(text)
            );
        }
        BlockKind::Callout { tone, title, text } => {
            let (bg, border, title_color) = callout_colors(*tone);
            let _ = write!(out, r#"<div class="callout" style="background:{bg};border-color:{border}">"#);
            if let Some(t) = non_empty(title.as_deref()) {
                let _ = write!(out, r#"<span class="label" style="color:{title_color}">{}</span>"#, inline_html(t));
            }
            let _ = write!(out, "{}</div>", inline_html(text));
        }
        BlockKind::Quote { text, attribution } => {
            let _ = write!(out, "<blockquote>{}", inline_html(text));
            if let Some(by) = non_empty(attribution.as_deref()) {
                let _ = write!(out, r#"<span class="by">— {}</span>"#, esc(by));
            }
            out.push_str("</blockquote>");
        }
        BlockKind::Divider => out.push_str("<hr>"),
        BlockKind::Toggle { title } => {
            let _ = write!(out, "<details open><summary>{}</summary>", inline_html(title));
            blocks_html(out, block.children.as_deref().unwrap_or(&[]), ctx);
            out.push_str("</details>");
            return;
        }
        BlockKind::Code { language, code } => out.push_str(&code_html(language.as_deref(), code)),
        BlockKind::Table {
            headers,
            rows,
            alignments,
            column_widths,
            ..
        } => table_html(out, headers, rows, alignments.as_deref(), column_widths.as_deref()),
        BlockKind::Math { expression, display } => {
            let display = display.unwrap_or(true);
            match math_svg(expression, display, BODY_PT) {
                Some((svg, _)) if display => {
                    let _ = write!(out, r#"<div class="math-block">{svg}</div>"#);
                }
                Some((svg, baseline)) => {
                    let _ = write!(out, r#"<p><span style="vertical-align:{baseline:.2}pt">{svg}</span></p>"#);
                }
                None => {
                    let _ = write!(out, r#"<div class="box math-source">{}</div>"#, esc(expression));
                }
            }
        }
        BlockKind::Chart { title, kind, labels, series } => {
            let _ = write!(out, "<figure>{}</figure>", render_chart_svg(title.as_deref(), *kind, labels, series));
        }
        BlockKind::Diagram { title, source } => match v_pele::render(source, &print_diagram_options()) {
            Ok(rendered) => {
                let caption = non_empty(title.as_deref())
                    .map(|t| format!("<figcaption>{}</figcaption>", esc(t)))
                    .unwrap_or_default();
                let _ = write!(out, "<figure>{}{caption}</figure>", rendered.svg);
            }
            Err(err) => {
                let _ = write!(
                    out,
                    r#"<div class="box error"><span class="label">Mermaid: {}</span><pre class="code">{}</pre></div>"#,
                    esc(&err.to_string()),
                    esc(source)
                );
            }
        },
        BlockKind::SvgArtifact {
            title,
            svg_markup,
            annotations,
            ..
        } => svg_artifact_html(out, title.as_deref(), svg_markup, annotations.as_deref()),
        BlockKind::Embed { url, meta, caption, .. } => embed_html(out, url, meta.as_ref(), caption.as_deref()),
        BlockKind::MotionScene {
            title,
            source,
            duration_secs,
            poster_time_secs,
            ..
        } => {
            let at = poster_time_secs.map(|n| n.0);
            let label = non_empty(title.as_deref()).unwrap_or("Dolly 2D Motion");
            match v_gfx::motion::dolly::render_dolly_poster_svg(source, at, false) {
                Ok(svg) => {
                    let _ = write!(
                        out,
                        "<figure>{svg}<figcaption>{} · {:.1}s (frame {:.1}s)</figcaption></figure>",
                        esc(label),
                        duration_secs.map(|n| n.0).unwrap_or(3.0),
                        at.unwrap_or(0.0)
                    );
                }
                Err(err) => {
                    let _ = write!(out, r#"<div class="box"><strong>{}</strong><br>{}</div>"#, esc(label), esc(&err));
                }
            }
        }
        BlockKind::Widget { widget_id, title, .. } => {
            let label = title.as_deref().unwrap_or(widget_id);
            let _ = write!(
                out,
                r#"<div class="box"><strong>Widget:</strong> {} (<code>{}</code>)</div>"#,
                esc(label),
                esc(widget_id)
            );
        }
        BlockKind::Kpi { items } => kpi_html(out, items),
        BlockKind::Compare {
            title,
            before_label,
            after_label,
            before_asset,
            after_asset,
            ..
        } => {
            if let Some(t) = non_empty(title.as_deref()) {
                let _ = write!(out, "<p><strong>{}</strong></p>", esc(t));
            }
            let _ = write!(
                out,
                r#"<div class="grid" style="grid-template-columns:1fr 1fr">{}{}</div>"#,
                asset_figure(before_label, before_asset, ctx),
                asset_figure(after_label, after_asset, ctx)
            );
        }
        BlockKind::Media { media_kind, src, caption, .. } => match note_asset_data_uri(src, ctx.input.assets).filter(|_| *media_kind == MediaKind::Image) {
            Some(data) => {
                let caption = non_empty(caption.as_deref())
                    .map(|c| format!("<figcaption>{}</figcaption>", esc(c)))
                    .unwrap_or_default();
                let _ = write!(out, r#"<figure><img src="{data}" alt="">{caption}</figure>"#);
            }
            None => {
                let _ = write!(
                    out,
                    r#"<div class="box"><strong>{}:</strong> {}</div>"#,
                    media_kind.as_str(),
                    esc(caption.as_deref().unwrap_or(src))
                );
            }
        },
        BlockKind::Preview { entry, title, .. } => {
            let label = title.as_deref().unwrap_or(entry);
            let _ = write!(
                out,
                r#"<div class="box"><strong>Preview:</strong> {} (<code>{}</code>)</div>"#,
                esc(label),
                esc(entry)
            );
        }
        BlockKind::BaseEmbed { note_id, sheet_id, .. } => {
            let _ = write!(
                out,
                r#"<div class="box"><strong>Base:</strong> {} (sheet {})</div>"#,
                esc(note_id),
                esc(sheet_id.as_deref().unwrap_or("default"))
            );
        }
        BlockKind::IssueCard { issue_id } => {
            let _ = write!(out, r#"<div class="box"><strong>Issue</strong> <code>{}</code></div>"#, esc(issue_id));
        }
        BlockKind::IssueList { repo, status, tag, .. } => {
            let status = status.map(|s| s.as_str().to_owned());
            let filters: Vec<String> = [("repo", repo), ("status", &status), ("tag", tag)]
                .into_iter()
                .filter_map(|(k, v)| non_empty(v.as_deref()).map(|v| format!("{k}: {v}")))
                .collect();
            let summary = if filters.is_empty() { "all issues".to_owned() } else { filters.join(", ") };
            let _ = write!(out, r#"<div class="box"><strong>Issues:</strong> {}</div>"#, esc(&summary));
        }
        BlockKind::Columns => {
            let columns = block.children.as_deref().unwrap_or(&[]);
            let template: Vec<String> = columns
                .iter()
                .map(|c| {
                    let ratio = match c.kind {
                        BlockKind::Column { width_ratio } => width_ratio.map(|n| n.0).filter(|r| r.is_finite() && *r > 0.0),
                        _ => None,
                    };
                    format!("{}fr", ratio.unwrap_or(1.0))
                })
                .collect();
            let _ = write!(out, r#"<div class="grid" style="grid-template-columns:{}">"#, template.join(" "));
            blocks_html(out, columns, ctx);
            out.push_str("</div>");
            return;
        }
        BlockKind::Column { .. } => {
            out.push_str("<div>");
            blocks_html(out, block.children.as_deref().unwrap_or(&[]), ctx);
            out.push_str("</div>");
            return;
        }
        BlockKind::Bookmark { url, title, description } => {
            let label = non_empty(title.as_deref()).unwrap_or(url);
            let _ = write!(out, r#"<div class="box card"><a class="title" href="{}">{}</a>"#, esc(url), esc(label));
            if let Some(d) = non_empty(description.as_deref()) {
                let _ = write!(out, r#"<span class="desc">{}</span>"#, esc(d));
            }
            out.push_str("</div>");
        }
        BlockKind::Toc { max_level } => out.push_str(&toc_html(&ctx.headings, max_level.unwrap_or(3).clamp(1, 6))),
        BlockKind::PageBreak { title, speaker_notes } => {
            match ctx.input.preset {
                NoteExportPreset::Slides => out.push_str(r#"</section><section class="slide">"#),
                NoteExportPreset::Doc => out.push_str(r#"<div class="page-break"></div>"#),
            }
            if let Some(t) = non_empty(title.as_deref()) {
                let _ = write!(out, "<h2>{}</h2>", esc(t));
            }
            if ctx.input.include_speaker_notes
                && let Some(notes) = non_empty(speaker_notes.as_deref())
            {
                let _ = write!(
                    out,
                    r#"<div class="notes"><span class="label">Speaker notes:</span> {}</div>"#,
                    inline_html(notes)
                );
            }
        }
    }

    if let Some(children) = block.children.as_deref().filter(|c| !c.is_empty()) {
        out.push_str(r#"<div class="children">"#);
        blocks_html(out, children, ctx);
        out.push_str("</div>");
    }
}

/// Mermaid diagrams in the light Papertrails colors a printed page uses.
fn print_diagram_options() -> PeleOptions<'static> {
    let palette = PelePalette {
        bg: "#FFFFFF".to_owned(),
        fg: "#1F1914".to_owned(),
        muted: "#5E5852".to_owned(),
        line: "#5E5852".to_owned(),
        surface: "#F6F5F3".to_owned(),
        surface_alt: "#EFEEEB".to_owned(),
        border: "#8A837B".to_owned(),
        accent: "#4D7A2A".to_owned(),
        critical: "#A83A2C".to_owned(),
        fg_on_light: "#1F1914".to_owned(),
        fg_on_dark: "#FFFAF0".to_owned(),
        series: ["#2C6AA3", "#B8682A", "#4D7A2A", "#A83A2C", "#3B8A82", "#9B7550", "#7C52A8", "#74A046"].map(str::to_owned),
        radius: 6.0,
        font_family: "PingFang SC, Helvetica Neue, sans-serif".to_owned(),
        font_family_mono: "Menlo, Courier New, monospace".to_owned(),
        title_weight: "600".to_owned(),
        heading_weight: "600".to_owned(),
        bold_weight: "600".to_owned(),
    };
    PeleOptions {
        theme_mode: PeleThemeMode::resolved(palette),
        ..PeleOptions::default()
    }
}

fn non_empty(s: Option<&str>) -> Option<&str> {
    s.map(str::trim).filter(|s| !s.is_empty())
}

fn callout_colors(tone: CalloutTone) -> (&'static str, &'static str, &'static str) {
    match tone {
        CalloutTone::Warn => ("#FFF9EA", "#E5A93C", "#94531F"),
        CalloutTone::Danger => ("#FDF2F0", "#A83A2C", "#A83A2C"),
        CalloutTone::Tip => ("#F2F8EB", "#4D7A2A", "#3B6125"),
        CalloutTone::Note => ("#F7F4EE", "#B8AC9A", "#6E6257"),
        CalloutTone::Info => ("#F3F7FB", "#2C6AA3", "#2C6AA3"),
    }
}

fn table_html(out: &mut String, headers: &[String], rows: &[Vec<String>], alignments: Option<&[ColumnAlign]>, column_widths: Option<&[u32]>) {
    let columns = headers.len().max(rows.iter().map(Vec::len).max().unwrap_or(0)).max(1);
    let align = |index: usize| alignments.and_then(|a| a.get(index)).copied().unwrap_or(ColumnAlign::Left).as_str();
    out.push_str("<table>");
    if let Some(widths) = column_widths.filter(|w| w.len() == columns && w.iter().all(|&w| w > 0)) {
        let total: u32 = widths.iter().sum();
        out.push_str("<colgroup>");
        for w in widths {
            let _ = write!(out, r#"<col style="width:{:.1}%">"#, f64::from(*w) * 100.0 / f64::from(total));
        }
        out.push_str("</colgroup>");
    }
    if !headers.is_empty() {
        out.push_str("<thead><tr>");
        for index in 0..columns {
            let _ = write!(
                out,
                r#"<th style="text-align:{}">{}</th>"#,
                align(index),
                inline_html(headers.get(index).map(String::as_str).unwrap_or(""))
            );
        }
        out.push_str("</tr></thead>");
    }
    out.push_str("<tbody>");
    for row in rows {
        out.push_str("<tr>");
        for index in 0..columns {
            let _ = write!(
                out,
                r#"<td style="text-align:{}">{}</td>"#,
                align(index),
                inline_html(row.get(index).map(String::as_str).unwrap_or(""))
            );
        }
        out.push_str("</tr>");
    }
    out.push_str("</tbody></table>");
}

fn kpi_html(out: &mut String, items: &[DocKpiItem]) {
    if items.is_empty() {
        return;
    }
    let _ = write!(out, r#"<div class="grid" style="grid-template-columns:repeat({}, 1fr)">"#, items.len().min(4));
    for item in items {
        let _ = write!(
            out,
            r#"<div class="kpi"><div class="label">{}</div><div class="value">{}</div>"#,
            esc(&item.label),
            esc(&item.value)
        );
        if let Some(delta) = non_empty(item.delta.as_deref()) {
            let _ = write!(out, r#"<div class="delta">{}</div>"#, esc(delta));
        }
        out.push_str("</div>");
    }
    out.push_str("</div>");
}

fn svg_artifact_html(out: &mut String, title: Option<&str>, svg_markup: &str, annotations: Option<&[SvgNodeAnnotation]>) {
    let caption = non_empty(title).map(|t| format!("<figcaption>{}</figcaption>", esc(t))).unwrap_or_default();
    let _ = write!(out, "<figure>{}{caption}</figure>", light_svg(svg_markup));
    let Some(annotations) = annotations.filter(|a| !a.is_empty()) else {
        return;
    };
    out.push_str("<table><thead><tr><th>Node</th><th>Badge</th><th>Title</th><th>Detail</th></tr></thead><tbody>");
    for a in annotations {
        let _ = write!(
            out,
            "<tr><td><code>{}</code></td><td>{}</td><td><strong>{}</strong></td><td>{}</td></tr>",
            esc(&a.node_id),
            esc(a.badge.as_deref().unwrap_or("—")),
            esc(&a.title),
            esc(&a.detail)
        );
    }
    out.push_str("</tbody></table>");
}

/// An SVG artifact paints with the app's `--vv-*` theme variables; a printed page has no app theme, so it gets
/// the light Papertrails values.
fn light_svg(raw_svg: &str) -> String {
    const LIGHT: &str = "<style>svg{color-scheme:light;--vv-page:#FCFCFB;--vv-side:#F6F5F3;--vv-surface:#FAF8F4;--vv-elevated:#FCFCFB;--vv-ink:#1F1914;--vv-muted:#5E5852;--vv-faint:#716A64;--vv-line:#D8D0C4;--vv-line-strong:#B8ADA0;--vv-accent:#4D7A2A;--vv-leaf:#74A046;--vv-wheat:#E5A93C;--vv-berry:#A83A2C;--vv-water:#2C6AA3;--vv-ok-soft:#E8F0DE;--vv-bad-soft:#F8E4E0;--vv-warn-soft:#FBF0D9;--vv-font-sans:\"PingFang SC\",\"SF Pro Text\",sans-serif;--vv-font-mono:Menlo,monospace;}</style>";
    let mut out = raw_svg.to_owned();
    if let Some(start) = out.find("<svg")
        && let Some(close) = out[start..].find('>')
    {
        out.insert_str(start + close + 1, LIGHT);
    }
    out
}

fn embed_html(out: &mut String, url: &str, meta: Option<&EmbedMeta>, caption: Option<&str>) {
    let provider = meta.map(|m| m.provider).unwrap_or(EmbedKind::Web);
    let link = meta.map(|m| m.canonical_url.as_str()).and_then(|u| non_empty(Some(u))).unwrap_or(url);
    let field = |f: fn(&EmbedMeta) -> Option<&str>| meta.and_then(f).and_then(|s| non_empty(Some(s)));
    let badge = match provider {
        EmbedKind::Twitter => "X",
        EmbedKind::Youtube => "YouTube",
        EmbedKind::Bilibili => "Bilibili",
        EmbedKind::Github => "GitHub",
        EmbedKind::Figma => "Figma",
        EmbedKind::Web => field(|m| m.site_name.as_deref()).unwrap_or("Web"),
    };
    let title = match provider {
        EmbedKind::Twitter => field(|m| m.author_name.as_deref()).unwrap_or("X / Twitter"),
        _ => field(|m| m.title.as_deref()).unwrap_or(link),
    };
    let body = match provider {
        EmbedKind::Twitter => field(|m| m.description.as_deref().or(m.title.as_deref())),
        _ => field(|m| m.description.as_deref()),
    };
    let mut details: Vec<String> = Vec::new();
    match provider {
        EmbedKind::Twitter => {
            if let Some(handle) = field(|m| m.author_handle.as_deref()) {
                details.push(format!("@{}", handle.trim_start_matches('@')));
            }
            details.extend(field(|m| m.published_at.as_deref()).map(str::to_owned));
            details.extend(field(|m| m.stats_label.as_deref()).map(str::to_owned));
        }
        EmbedKind::Youtube | EmbedKind::Bilibili => {
            details.extend(field(|m| m.author_name.as_deref()).map(str::to_owned));
            details.extend(field(|m| m.bvid.as_deref()).map(str::to_owned));
            details.extend(meta.and_then(|m| m.duration_secs).map(hh_mm_ss));
        }
        EmbedKind::Github | EmbedKind::Figma | EmbedKind::Web => {}
    }
    let _ = write!(
        out,
        r#"<div class="box card"><span class="badge">{}</span><span class="title">{}</span>"#,
        esc(badge),
        esc(title)
    );
    if !details.is_empty() {
        let _ = write!(out, r#"<span class="meta">{}</span>"#, esc(&details.join(" · ")));
    }
    if let Some(body) = body {
        let _ = write!(out, r#"<span class="desc">{}</span>"#, esc(body));
    }
    let _ = write!(out, r#"<a class="url" href="{}">{}</a>"#, esc(link), esc(link));
    if let Some(c) = non_empty(caption) {
        let _ = write!(out, r#"<span class="desc">{}</span>"#, esc(c));
    }
    out.push_str("</div>");
}

fn hh_mm_ss(secs: u32) -> String {
    let (h, m, s) = (secs / 3600, (secs % 3600) / 60, secs % 60);
    if h > 0 { format!("{h}:{m:02}:{s:02}") } else { format!("{m:02}:{s:02}") }
}

fn asset_figure(label: &str, asset: &str, ctx: &Ctx<'_>) -> String {
    match note_asset_data_uri(asset, ctx.input.assets) {
        Some(data) => format!(r#"<figure><img src="{data}" alt=""><figcaption>{}</figcaption></figure>"#, esc(label)),
        None => format!(r#"<div class="box"><strong>{}:</strong> {}</div>"#, esc(label), esc(asset)),
    }
}

fn sanitize_note_asset_rel(raw: &str) -> Option<&str> {
    let rel = raw.trim().trim_start_matches("./");
    if !rel.starts_with("asset/") || rel.split('/').any(|part| part == "..") {
        return None;
    }
    Some(rel)
}

/// A note asset (`asset/...`, never outside the note) as a data URI, or `None` when it is not a readable image.
fn note_asset_data_uri<'a>(raw: &str, assets: &'a BTreeMap<String, String>) -> Option<&'a str> {
    let rel = sanitize_note_asset_rel(raw)?;
    assets.get(rel).map(String::as_str)
}

fn image_mime(path: &Path) -> Option<&'static str> {
    match path.extension()?.to_str()?.to_ascii_lowercase().as_str() {
        "png" => Some("image/png"),
        "jpg" | "jpeg" => Some("image/jpeg"),
        "webp" => Some("image/webp"),
        "gif" => Some("image/gif"),
        "svg" => Some("image/svg+xml"),
        _ => None,
    }
}

async fn read_image_data_uri(path: &Path) -> Option<String> {
    let mime = image_mime(path)?;
    let bytes = tokio::fs::read(path).await.ok().filter(|b| !b.is_empty())?;
    Some(format!("data:{mime};base64,{}", base64::engine::general_purpose::STANDARD.encode(bytes)))
}

/// Asynchronously loads all image assets under `<note_dir>/asset/` and the optional cover image as data URIs.
pub async fn load_note_assets(note_dir: Option<&Path>, cover_path: Option<&Path>) -> (BTreeMap<String, String>, Option<String>) {
    let mut assets = BTreeMap::new();
    if let Some(dir) = note_dir
        && let Ok(mut entries) = tokio::fs::read_dir(dir.join("asset")).await
    {
        while let Ok(Some(entry)) = entries.next_entry().await {
            let path = entry.path();
            let Ok(ft) = entry.file_type().await else { continue };
            if !ft.is_file() {
                continue;
            }
            if let Some(name) = path.file_name().and_then(|n| n.to_str())
                && let Some(uri) = read_image_data_uri(&path).await
            {
                assets.insert(format!("asset/{name}"), uri);
            }
        }
    }
    let cover = match cover_path {
        Some(p) => read_image_data_uri(p).await,
        None => None,
    };
    (assets, cover)
}

pub(crate) fn esc(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '"' => out.push_str("&quot;"),
            '\'' => out.push_str("&#39;"),
            c => out.push(c),
        }
    }
    out
}

/// Inline Markdown a block's text carries: `code`, **bold**, *italic*, ~~strike~~, [label](http…), $math$ and line
/// breaks. Everything else is escaped text.
fn inline_html(input: &str) -> String {
    let chars: Vec<char> = input.chars().collect();
    let mut out = String::with_capacity(input.len() + 16);
    let mut plain = String::new();
    let mut i = 0;
    let flush = |plain: &mut String, out: &mut String| {
        out.push_str(&esc(plain));
        plain.clear();
    };
    let closing = |from: usize, marker: &[char]| -> Option<usize> {
        (from..chars.len().saturating_sub(marker.len() - 1)).find(|&j| chars[j..j + marker.len()] == *marker && j > from)
    };
    while i < chars.len() {
        let c = chars[i];
        if c == '\\' && i + 1 < chars.len() {
            plain.push(chars[i + 1]);
            i += 2;
            continue;
        }
        if c == '\n' {
            flush(&mut plain, &mut out);
            out.push_str("<br>");
            i += 1;
            continue;
        }
        if c == '`'
            && let Some(end) = closing(i + 1, &['`'])
        {
            flush(&mut plain, &mut out);
            let code: String = chars[i + 1..end].iter().collect();
            let _ = write!(out, "<code>{}</code>", esc(&code));
            i = end + 1;
            continue;
        }
        if c == '$'
            && let Some(end) = closing(i + 1, &['$'])
        {
            let tex: String = chars[i + 1..end].iter().collect();
            if let Some((svg, baseline)) = math_svg(&tex, false, BODY_PT) {
                flush(&mut plain, &mut out);
                let _ = write!(out, r#"<span style="vertical-align:{baseline:.2}pt">{svg}</span>"#);
                i = end + 1;
                continue;
            }
        }
        let pairs: [(&[char], &str); 4] = [(&['*', '*'], "strong"), (&['~', '~'], "del"), (&['*'], "em"), (&['_'], "em")];
        if let Some((marker, tag, end)) = pairs.iter().find_map(|(marker, tag)| {
            (chars[i..].starts_with(marker))
                .then(|| closing(i + marker.len(), marker))
                .flatten()
                .map(|end| (*marker, *tag, end))
        }) {
            flush(&mut plain, &mut out);
            let inner: String = chars[i + marker.len()..end].iter().collect();
            let _ = write!(out, "<{tag}>{}</{tag}>", inline_html(&inner));
            i = end + marker.len();
            continue;
        }
        if c == '['
            && let Some((label, url, next)) = md_link(&chars, i)
        {
            flush(&mut plain, &mut out);
            let _ = write!(out, r#"<a href="{}">{}</a>"#, esc(&url), inline_html(&label));
            i = next;
            continue;
        }
        plain.push(c);
        i += 1;
    }
    flush(&mut plain, &mut out);
    out
}

fn md_link(chars: &[char], start: usize) -> Option<(String, String, usize)> {
    let close = chars[start + 1..].iter().position(|&c| c == ']')? + start + 1;
    if chars.get(close + 1) != Some(&'(') {
        return None;
    }
    let paren = chars[close + 2..].iter().position(|&c| c == ')')? + close + 2;
    let url: String = chars[close + 2..paren].iter().collect();
    (url.starts_with("http://") || url.starts_with("https://")).then(|| (chars[start + 1..close].iter().collect(), url, paren + 1))
}

#[cfg(test)]
mod tests {
    use super::*;
    use vibevalley_protocol::JsNumber;

    fn block(id: &str, kind: BlockKind) -> DocBlock {
        DocBlock {
            id: id.to_owned(),
            kind,
            collapsed: None,
            children: None,
        }
    }

    fn empty_assets() -> &'static BTreeMap<String, String> {
        static EMPTY: std::sync::OnceLock<BTreeMap<String, String>> = std::sync::OnceLock::new();
        EMPTY.get_or_init(BTreeMap::new)
    }

    fn input<'a>(blocks: &'a [DocBlock], preset: NoteExportPreset, print: bool) -> DocHtmlInput<'a> {
        DocHtmlInput {
            title: "Gateway <Notes>",
            blocks,
            assets: empty_assets(),
            cover_data_uri: None,
            cover_focal_y: None,
            preset,
            include_speaker_notes: true,
            print,
        }
    }

    #[test]
    fn a_doc_page_escapes_text_and_links_its_contents_to_each_heading() {
        let blocks = [
            block(
                "h",
                BlockKind::Heading {
                    level: 2,
                    text: "Plan & **scope**".into(),
                },
            ),
            block(
                "p",
                BlockKind::Prose {
                    text: "a <b> `x<y` [site](https://e.x) *it*".into(),
                },
            ),
        ];
        let html = render_doc_html(&input(&blocks, NoteExportPreset::Doc, false));
        assert!(html.contains("<title>Gateway &lt;Notes&gt;</title>"));
        assert!(html.contains("@page { size: A4;"));
        assert!(html.contains(r##"<a href="#h-0">Plan &amp; <strong>scope</strong></a>"##));
        assert!(html.contains(r#"<h2 id="h-0">"#));
        assert!(html.contains("a &lt;b&gt; <code>x&lt;y</code> <a href=\"https://e.x\">site</a> <em>it</em>"));
        assert!(!html.contains("print()"));
    }

    #[test]
    fn slides_cut_a_page_at_each_break_and_keep_speaker_notes() {
        let blocks = [
            block("a", BlockKind::Prose { text: "one".into() }),
            block(
                "b",
                BlockKind::PageBreak {
                    title: Some("Two".into()),
                    speaker_notes: Some("say **this**".into()),
                },
            ),
            block("c", BlockKind::Prose { text: "two".into() }),
        ];
        let html = render_doc_html(&input(&blocks, NoteExportPreset::Slides, true));
        assert_eq!(html.matches(r#"<section class="slide">"#).count(), 2);
        assert!(html.contains("@page { size: 297mm 167mm;"));
        assert!(html.contains("<h2>Two</h2>"));
        assert!(html.contains("say <strong>this</strong>"));
        assert!(html.contains("print()"));
    }

    #[test]
    fn formulas_charts_and_code_are_drawn_inline_as_svg_and_spans() {
        let blocks = [
            block(
                "m",
                BlockKind::Math {
                    expression: r"\frac{a}{b}".into(),
                    display: Some(true),
                },
            ),
            block(
                "c",
                BlockKind::Chart {
                    title: Some("Load".into()),
                    kind: vibevalley_protocol::ChartKind::Bar,
                    labels: vec!["a".into(), "b".into()],
                    series: vec![vibevalley_protocol::DocChartSeries {
                        name: "s".into(),
                        data: vec![JsNumber(1.0), JsNumber(2.0)],
                    }],
                },
            ),
            block(
                "k",
                BlockKind::Code {
                    language: Some("rust".into()),
                    code: "fn main() {}".into(),
                },
            ),
            block(
                "bad",
                BlockKind::Math {
                    expression: r"\frac{1}{".into(),
                    display: Some(true),
                },
            ),
        ];
        let html = render_doc_html(&input(&blocks, NoteExportPreset::Doc, false));
        assert!(html.contains(r#"<div class="math-block"><svg"#));
        assert!(html.matches("<svg").count() >= 2, "formula and chart are SVG");
        assert!(
            html.contains(r#"<pre class="code"><span class="lang">rust</span><code><span style="color:"#),
            "rust is colored"
        );
        assert!(html.contains(r#"<div class="box math-source">\frac{1}{</div>"#));
    }

    #[tokio::test]
    async fn assets_outside_the_note_are_never_read() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::create_dir_all(dir.path().join("asset")).unwrap();
        std::fs::write(dir.path().join("asset/a.png"), [1u8, 2, 3]).unwrap();
        let (assets, _) = load_note_assets(Some(dir.path()), None).await;
        assert!(note_asset_data_uri("asset/a.png", &assets).is_some_and(|u| u.starts_with("data:image/png;base64,")));
        assert_eq!(note_asset_data_uri("asset/../../etc/passwd.png", &assets), None);
        assert_eq!(note_asset_data_uri("/etc/a.png", &assets), None);
    }

    #[test]
    fn regression_adjacent_list_items_share_one_list_and_nest_their_children() {
        let mut parent = block("a", BlockKind::Bulleted { text: "a".into() });
        parent.children = Some(vec![
            block("a1", BlockKind::Numbered { text: "a1".into() }),
            block("a2", BlockKind::Numbered { text: "a2".into() }),
        ]);
        let mut todo = block(
            "t",
            BlockKind::Todo {
                checked: false,
                text: "t".into(),
            },
        );
        todo.children = Some(vec![block(
            "t1",
            BlockKind::Todo {
                checked: true,
                text: "sub".into(),
            },
        )]);
        let blocks = [parent, block("b", BlockKind::Bulleted { text: "b".into() }), todo];
        let html = render_doc_html(&input(&blocks, NoteExportPreset::Doc, false));
        assert!(html.contains("<ul><li>a<ol><li>a1</li><li>a2</li></ol></li><li>b</li></ul>"), "{html}");
        assert!(html.contains(r#"<div class="children"><div class="todo done">"#), "{html}");
    }
}
