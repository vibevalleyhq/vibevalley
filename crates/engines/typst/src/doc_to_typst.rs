//! Translates a VibeValley `Doc` note (`DocBlock[]`) into print-grade Typst markup + virtual assets.

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::path::Path;

use vibevalley_pele::{RenderOptions as PeleOptions, ThemeMode as PeleThemeMode, ThemePalette as PelePalette};
use vibevalley_protocol::{BlockKind, DocBlock, EmbedKind, EmbedMeta, NotePdfPreset, SvgNodeAnnotation};

use crate::DocPdfInput;
use crate::chart_svg::render_chart_svg;
use crate::code_hl::{escape_typst_content, escape_typst_string, latex_to_typst_math, markdown_inline_to_typst, render_code_to_typst};
use crate::svg::compile_typst_svg;

struct EmitCtx<'a> {
    note_dir: Option<&'a Path>,
    preset: NotePdfPreset,
    include_speaker_notes: bool,
    virtual_files: BTreeMap<String, Vec<u8>>,
    asset_seq: usize,
}

impl<'a> EmitCtx<'a> {
    fn next_virtual_svg(&mut self, prefix: &str, svg: String) -> String {
        self.asset_seq += 1;
        let vpath = format!("/__vv/{prefix}_{}.svg", self.asset_seq);
        self.virtual_files.insert(vpath.clone(), svg.into_bytes());
        vpath
    }
}

pub(crate) fn build_doc_typst(input: &DocPdfInput<'_>) -> (String, BTreeMap<String, Vec<u8>>) {
    let mut ctx = EmitCtx {
        note_dir: input.note_dir,
        preset: input.preset,
        include_speaker_notes: input.include_speaker_notes,
        virtual_files: BTreeMap::new(),
        asset_seq: 0,
    };

    let mut out = String::with_capacity(4096);
    emit_preamble(&mut out, input, &mut ctx);

    for block in input.blocks {
        emit_block(&mut out, block, &mut ctx);
    }

    out.push_str("\n#metadata(none) <__vv_end>\n");
    (out, ctx.virtual_files)
}

fn emit_preamble(out: &mut String, input: &DocPdfInput<'_>, ctx: &mut EmitCtx<'_>) {
    let escaped_title = escape_typst_string(input.title.trim());
    let _ = writeln!(out, "#set document(title: \"{escaped_title}\")");
    let _ = writeln!(
        out,
        "#set text(font: (\"PingFang SC\", \"Hiragino Sans GB\", \"STHeiti\", \"Songti SC\", \"SF Pro Text\", \"Helvetica Neue\", \"Arial\"), size: 10.5pt, fill: rgb(\"#1F1914\"))",
    );
    let _ = writeln!(out, "#show raw: set text(font: (\"Menlo\", \"SF Mono\", \"Courier New\"), size: 8.5pt)");
    let _ = writeln!(
        out,
        "#show math.equation: set text(font: (\"STIX Two Math\", \"New Computer Modern Math\", \"Apple Symbols\"))"
    );
    let _ = writeln!(out, "#show table.cell: set text(size: 9pt)");
    let _ = writeln!(out, "#show table.cell: set block(breakable: false)");

    match input.preset {
        NotePdfPreset::Doc => {
            let _ = writeln!(
                out,
                "#set page(paper: \"a4\", margin: (x: 20mm, y: 20mm), fill: white, numbering: \"1 / 1\", number-align: right, header: align(right)[#text(size: 8pt, fill: rgb(\"#7A7067\"))[{escaped_title}]])"
            );
            if let Some(cover_vpath) = load_cover_asset(input.cover_path, &mut ctx.virtual_files) {
                let _ = writeln!(
                    out,
                    "#block(width: 100%, clip: true, radius: 6pt)[#image(\"{cover_vpath}\", width: 100%, height: 46mm, fit: \"cover\")]\n#v(8pt)"
                );
            }
            let _ = writeln!(
                out,
                "#text(size: 21pt, weight: \"bold\", fill: rgb(\"#1F1914\"))[{}]\n#v(6pt)",
                escape_typst_content(input.title.trim())
            );
            if has_headings(input.blocks) {
                let _ = writeln!(
                    out,
                    "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 10pt, radius: 4pt)[#outline(title: [Contents], indent: auto)]\n#v(8pt)"
                );
            }
        }
        NotePdfPreset::Slides => {
            let _ = writeln!(
                out,
                "#set page(paper: \"presentation-16-9\", margin: (x: 18mm, y: 14mm), fill: white, numbering: \"1 / 1\", number-align: right)"
            );
            if let Some(cover_vpath) = load_cover_asset(input.cover_path, &mut ctx.virtual_files) {
                let _ = writeln!(
                    out,
                    "#block(width: 100%, clip: true, radius: 6pt)[#image(\"{cover_vpath}\", width: 100%, height: 34mm, fit: \"cover\")]\n#v(6pt)"
                );
            }
            let _ = writeln!(out, "= {}\n#v(4pt)", escape_typst_content(input.title.trim()));
        }
    }
}

fn load_cover_asset(cover_path: Option<&Path>, virtual_files: &mut BTreeMap<String, Vec<u8>>) -> Option<String> {
    let path = cover_path?;
    let bytes = std::fs::read(path).ok()?;
    if bytes.is_empty() {
        return None;
    }
    let ext = path
        .extension()
        .and_then(|e| e.to_str())
        .map(str::to_ascii_lowercase)
        .filter(|e| matches!(e.as_str(), "png" | "jpg" | "jpeg" | "webp" | "svg"))
        .unwrap_or_else(|| "png".to_owned());
    let vpath = format!("/__vv/cover.{ext}");
    virtual_files.insert(vpath.clone(), bytes);
    Some(vpath)
}

fn has_headings(blocks: &[DocBlock]) -> bool {
    blocks.iter().any(|b| {
        matches!(b.kind, BlockKind::Heading { .. })
            || b.children.as_deref().is_some_and(has_headings)
            || match &b.kind {
                BlockKind::Columns { columns } => columns.iter().any(|c| has_headings(&c.blocks)),
                _ => false,
            }
    })
}

fn emit_block(out: &mut String, block: &DocBlock, ctx: &mut EmitCtx<'_>) {
    match &block.kind {
        BlockKind::Prose { text } => {
            let rendered = markdown_inline_to_typst(text);
            if !rendered.is_empty() {
                let _ = writeln!(out, "{rendered}\n");
            }
        }
        BlockKind::Heading { level, text } => {
            let eqs = "=".repeat(usize::from((*level).clamp(1, 6)));
            let _ = writeln!(out, "{eqs} {}\n", markdown_inline_to_typst(text));
        }
        BlockKind::List { ordered, items } => {
            let marker = if *ordered { "+" } else { "-" };
            for item in items {
                let _ = writeln!(out, "{marker} {}", markdown_inline_to_typst(item));
            }
            out.push('\n');
        }
        BlockKind::Todo { checked, text } => {
            let box_mark = if *checked { "[x]" } else { "[ ]" };
            let _ = writeln!(
                out,
                "#box[#text(font: (\"Menlo\", \"Courier New\"), weight: \"bold\", fill: rgb(\"{}\"))[{box_mark}]] {}\n",
                if *checked { "#4D7A2A" } else { "#7A7067" },
                markdown_inline_to_typst(text),
            );
        }
        BlockKind::Callout { tone, title, text } => {
            let (bg, border, title_color) = callout_colors(tone);
            let title_part = title
                .as_deref()
                .map(str::trim)
                .filter(|t| !t.is_empty())
                .map(|t| format!("#text(weight: \"bold\", fill: rgb(\"{title_color}\"))[{}]\\ \n", markdown_inline_to_typst(t)))
                .unwrap_or_default();
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"{bg}\"), stroke: (left: 3pt + rgb(\"{border}\")), inset: 10pt, radius: 4pt, breakable: true)[{title_part}{}]\n",
                markdown_inline_to_typst(text),
            );
        }
        BlockKind::Quote { text, attribution } => {
            let attr = attribution
                .as_deref()
                .map(str::trim)
                .filter(|a| !a.is_empty())
                .map(|a| format!("\\ #text(size: 9pt, fill: rgb(\"#6E6257\"))[— {}]", escape_typst_content(a)))
                .unwrap_or_default();
            let _ = writeln!(
                out,
                "#block(width: 100%, inset: (left: 12pt, y: 6pt), stroke: (left: 2.5pt + rgb(\"#B8ADA0\")))[#emph[{}]{attr}]\n",
                markdown_inline_to_typst(text),
            );
        }
        BlockKind::Divider => {
            out.push_str("#v(4pt)\n#line(length: 100%, stroke: 0.6pt + rgb(\"#E5DDD0\"))\n#v(4pt)\n");
        }
        BlockKind::Toggle { title, text } => {
            let mut inner = format!("#text(weight: \"bold\")[▶ {}]", markdown_inline_to_typst(title));
            if !text.trim().is_empty() {
                let _ = write!(inner, "\\\n{}", markdown_inline_to_typst(text));
            }
            if let Some(children) = &block.children {
                for child in children {
                    inner.push('\n');
                    emit_block(&mut inner, child, ctx);
                }
            }
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF9F6\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 9pt, radius: 4pt, breakable: true)[{inner}]\n",
            );
            return;
        }
        BlockKind::Code { language, code } => {
            let _ = writeln!(out, "{}\n", render_code_to_typst(language.as_deref(), code));
        }
        BlockKind::Table {
            headers,
            rows,
            alignments,
            column_widths,
            ..
        } => emit_table(out, headers, rows, alignments.as_deref(), column_widths.as_deref()),
        BlockKind::Math { expression, display } => emit_math(out, expression, display.unwrap_or(true), ctx),
        BlockKind::Chart { title, kind, labels, series } => {
            let svg = render_chart_svg(title.as_deref(), kind, labels, series);
            let vpath = ctx.next_virtual_svg("chart", svg);
            let _ = writeln!(out, "#block(breakable: false)[#image(\"{vpath}\", width: 100%)]\n");
        }
        BlockKind::Diagram { title, source } => emit_diagram(out, title.as_deref(), source, ctx),
        BlockKind::Typst { source, title } => emit_typst_snippet(out, title.as_deref(), source, ctx),
        BlockKind::SvgArtifact {
            title,
            svg_markup,
            annotations,
            ..
        } => emit_svg_artifact(out, title.as_deref(), svg_markup, annotations.as_deref(), ctx),
        BlockKind::Embed { url, meta, caption, .. } => emit_embed_card(out, url, meta.as_ref(), caption.as_deref()),
        BlockKind::MotionScene {
            title,
            source,
            duration_secs,
            poster_time_secs,
            ..
        } => emit_motion_scene(out, title.as_deref(), source, duration_secs.map(|n| n.0), poster_time_secs.map(|n| n.0), ctx),
        BlockKind::Widget { widget_id, title, .. } => {
            let label = title.as_deref().unwrap_or(widget_id);
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#text(weight: \"semibold\")[Widget:] {} (#raw(\"{}\"))]\n",
                escape_typst_content(label),
                escape_typst_string(widget_id),
            );
        }
        BlockKind::Kpi { items } => emit_kpi(out, items),
        BlockKind::Compare {
            title,
            before_label,
            after_label,
            before_asset,
            after_asset,
            ..
        } => emit_compare(out, title.as_deref(), before_label, after_label, before_asset, after_asset, ctx),
        BlockKind::Media { media_kind, src, caption, .. } => emit_media(out, media_kind, src, caption.as_deref(), ctx),
        BlockKind::Preview { entry, title, .. } => {
            let label = title.as_deref().unwrap_or(entry);
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#text(weight: \"semibold\")[Preview:] {} (#raw(\"{}\"))]\n",
                escape_typst_content(label),
                escape_typst_string(entry),
            );
        }
        BlockKind::BaseEmbed { note_id, sheet_id, .. } => {
            let sheet = sheet_id.as_deref().unwrap_or("default");
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#text(weight: \"semibold\")[Base:] {} (sheet {})]\n",
                escape_typst_content(note_id),
                escape_typst_content(sheet),
            );
        }
        BlockKind::IssueCard { issue_id } => {
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#text(weight: \"semibold\", fill: rgb(\"#4D7A2A\"))[Issue] #raw(\"{}\")]\n",
                escape_typst_string(issue_id),
            );
        }
        BlockKind::IssueList { repo, status, tag, .. } => {
            let mut filters = Vec::new();
            if let Some(r) = repo.as_deref().filter(|s| !s.is_empty()) {
                filters.push(format!("repo: {r}"));
            }
            if let Some(s) = status.as_deref().filter(|s| !s.is_empty()) {
                filters.push(format!("status: {s}"));
            }
            if let Some(t) = tag.as_deref().filter(|s| !s.is_empty()) {
                filters.push(format!("tag: {t}"));
            }
            let summary = if filters.is_empty() { "all issues".to_owned() } else { filters.join(", ") };
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#text(weight: \"semibold\")[Issues:] {}]\n",
                escape_typst_content(&summary),
            );
        }
        BlockKind::Columns { columns } => {
            let col_count = columns.len().max(1);
            let cols_spec = vec!["1fr"; col_count].join(", ");
            let mut cells = Vec::with_capacity(col_count);
            for col in columns {
                let mut col_buf = String::new();
                for child in &col.blocks {
                    emit_block(&mut col_buf, child, ctx);
                }
                cells.push(format!("[{col_buf}]"));
            }
            let _ = writeln!(out, "#grid(columns: ({cols_spec}), gutter: 12pt, {})\n", cells.join(", "));
        }
        BlockKind::Bookmark { url, title, description } => {
            let label = title.as_deref().filter(|s| !s.trim().is_empty()).unwrap_or(url);
            let desc = description
                .as_deref()
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .map(|d| format!("\\ #text(size: 8.5pt, fill: rgb(\"#6E6257\"))[{}]", escape_typst_content(d)))
                .unwrap_or_default();
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 9pt, radius: 4pt)[#link(\"{}\")[#text(weight: \"semibold\", fill: rgb(\"#2C6AA3\"))[{}]]{desc}]\n",
                escape_typst_string(url),
                escape_typst_content(label),
            );
        }
        BlockKind::Toc { max_level } => {
            let depth = max_level.unwrap_or(3).clamp(1, 6);
            let _ = writeln!(out, "#outline(depth: {depth}, indent: auto)\n");
        }
        BlockKind::PageBreak { title, speaker_notes } => {
            out.push_str("#pagebreak()\n");
            if let Some(t) = title.as_deref().map(str::trim).filter(|t| !t.is_empty()) {
                let heading_eq = if ctx.preset == NotePdfPreset::Slides { "=" } else { "==" };
                let _ = writeln!(out, "{heading_eq} {}\n", escape_typst_content(t));
            }
            if ctx.include_speaker_notes
                && let Some(notes) = speaker_notes.as_deref().map(str::trim).filter(|n| !n.is_empty())
            {
                let _ = writeln!(
                    out,
                    "#block(width: 100%, fill: rgb(\"#FFF9EA\"), stroke: (left: 3pt + rgb(\"#E5A93C\")), inset: 8pt, radius: 4pt)[#text(size: 8.5pt, weight: \"bold\", fill: rgb(\"#94531F\"))[Speaker Notes:]\\ #text(size: 8.5pt)[{}]]\n",
                    markdown_inline_to_typst(notes),
                );
            }
        }
    }

    if let Some(children) = &block.children {
        for child in children {
            emit_block(out, child, ctx);
        }
    }
}

fn emit_table(out: &mut String, headers: &[String], rows: &[Vec<String>], alignments: Option<&[String]>, column_widths: Option<&[u32]>) {
    let col_count = headers.len().max(rows.iter().map(Vec::len).max().unwrap_or(1)).max(1);
    let cols_spec = match column_widths {
        Some(widths) if widths.len() == col_count && widths.iter().all(|&w| w > 0) => widths.iter().map(|&w| format!("{w}fr")).collect::<Vec<_>>().join(", "),
        _ => vec!["1fr"; col_count].join(", "),
    };
    let align_spec = (0..col_count)
        .map(|idx| match alignments.and_then(|a| a.get(idx)).map(String::as_str) {
            Some("center") => "center",
            Some("right") => "right",
            _ => "left",
        })
        .collect::<Vec<_>>()
        .join(", ");

    let _ = writeln!(
        out,
        "#table(\n  columns: ({cols_spec}),\n  align: ({align_spec}),\n  inset: 7pt,\n  stroke: 0.5pt + rgb(\"#DDD6CA\"),\n  fill: (x, y) => if y == 0 {{ rgb(\"#F4F1EA\") }} else if calc.odd(y) {{ rgb(\"#FAF9F6\") }} else {{ white }},"
    );
    out.push_str("  table.header(");
    for idx in 0..col_count {
        let h = headers.get(idx).map(String::as_str).unwrap_or("");
        let _ = write!(out, "[#text(weight: \"semibold\")[{}]], ", markdown_inline_to_typst(h));
    }
    out.push_str("),\n");
    for row in rows {
        for idx in 0..col_count {
            let cell = row.get(idx).map(String::as_str).unwrap_or("");
            let _ = writeln!(out, "  [{}],", markdown_inline_to_typst(cell));
        }
    }
    out.push_str(")\n\n");
}

fn emit_math(out: &mut String, expression: &str, display: bool, ctx: &mut EmitCtx<'_>) {
    let typst_math = latex_to_typst_math(expression);
    let snippet = if display { format!("$ {typst_math} $") } else { format!("${typst_math}$") };
    if compile_typst_svg(&snippet, ctx.note_dir, false, None).is_ok() {
        let _ = writeln!(out, "{snippet}\n");
    } else {
        let _ = writeln!(
            out,
            "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#raw(\"{}\")]\n",
            escape_typst_string(expression),
        );
    }
}

fn emit_diagram(out: &mut String, title: Option<&str>, source: &str, ctx: &mut EmitCtx<'_>) {
    let options = PeleOptions {
        theme_mode: PeleThemeMode::resolved(light_pele_palette()),
        ..PeleOptions::default()
    };
    match vibevalley_pele::render(source, &options) {
        Ok(rendered) => {
            let vpath = ctx.next_virtual_svg("diagram", rendered.svg);
            let title_prefix = title
                .map(str::trim)
                .filter(|t| !t.is_empty())
                .map(|t| {
                    format!(
                        "#text(size: 9pt, weight: \"semibold\", fill: rgb(\"#5E5247\"))[{}]\\ \n",
                        escape_typst_content(t)
                    )
                })
                .unwrap_or_default();
            let _ = writeln!(out, "#block(width: 100%, breakable: false)[{title_prefix}#image(\"{vpath}\", width: 100%)]\n");
        }
        Err(err) => {
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FDF2F0\"), stroke: 0.6pt + rgb(\"#E4B4AC\"), inset: 8pt, radius: 4pt)[#text(size: 8.5pt, weight: \"bold\", fill: rgb(\"#A83A2C\"))[Mermaid error: {}]\\ #raw(\"{}\")]\n",
                escape_typst_content(&err.to_string()),
                escape_typst_string(source),
            );
        }
    }
}

fn emit_typst_snippet(out: &mut String, title: Option<&str>, source: &str, ctx: &mut EmitCtx<'_>) {
    if let Some(t) = title.map(str::trim).filter(|t| !t.is_empty()) {
        let _ = writeln!(
            out,
            "#text(size: 9.5pt, weight: \"semibold\", fill: rgb(\"#5E5247\"))[{}]\n",
            escape_typst_content(t)
        );
    }
    match compile_typst_svg(source, ctx.note_dir, false, None) {
        Ok(rendered) => {
            if source.contains("#set page") {
                let vpath = ctx.next_virtual_svg("typst", rendered.svg);
                let _ = writeln!(out, "#block(width: 100%, breakable: false)[#image(\"{vpath}\", width: 100%)]\n");
            } else {
                let _ = writeln!(out, "#[\n{source}\n]\n");
            }
        }
        Err(diags) => {
            let msg = diags
                .first()
                .map(|d| format!("L{}:C{} {}", d.line, d.column, d.message))
                .unwrap_or_else(|| "Typst error".to_owned());
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FDF2F0\"), stroke: 0.6pt + rgb(\"#E4B4AC\"), inset: 8pt, radius: 4pt)[#text(size: 8.5pt, weight: \"bold\", fill: rgb(\"#A83A2C\"))[Typst diagnostic: {}]\\ #raw(\"{}\")]\n",
                escape_typst_content(&msg),
                escape_typst_string(source),
            );
        }
    }
}

fn emit_kpi(out: &mut String, items: &[vibevalley_protocol::DocKpiItem]) {
    if items.is_empty() {
        return;
    }
    let cols = vec!["1fr"; items.len().min(4)].join(", ");
    let mut cards = Vec::with_capacity(items.len());
    for item in items {
        let delta = item
            .delta
            .as_deref()
            .filter(|d| !d.trim().is_empty())
            .map(|d| format!(" #text(size: 8.5pt, fill: rgb(\"#4D7A2A\"))[{}]", escape_typst_content(d)))
            .unwrap_or_default();
        cards.push(format!(
            "[#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#text(size: 8pt, fill: rgb(\"#6E6257\"))[{}]\\ #text(size: 14pt, weight: \"bold\")[{}]{delta}]]",
            escape_typst_content(&item.label),
            escape_typst_content(&item.value),
        ));
    }
    let _ = writeln!(out, "#grid(columns: ({cols}), gutter: 8pt, {})\n", cards.join(", "));
}

fn emit_compare(out: &mut String, title: Option<&str>, before_label: &str, after_label: &str, before_asset: &str, after_asset: &str, ctx: &EmitCtx<'_>) {
    if let Some(t) = title.map(str::trim).filter(|t| !t.is_empty()) {
        let _ = writeln!(out, "#text(weight: \"semibold\")[{}]", escape_typst_content(t));
    }
    let left = render_note_asset_or_label(before_label, before_asset, ctx);
    let right = render_note_asset_or_label(after_label, after_asset, ctx);
    let _ = writeln!(out, "#grid(columns: (1fr, 1fr), gutter: 10pt, [{left}], [{right}])\n");
}

fn emit_svg_artifact(out: &mut String, title: Option<&str>, svg_markup: &str, annotations: Option<&[SvgNodeAnnotation]>, ctx: &mut EmitCtx<'_>) {
    if let Some(t) = title.map(str::trim).filter(|s| !s.is_empty()) {
        let _ = writeln!(out, "#text(size: 10pt, weight: \"semibold\")[{}]\n", escape_typst_content(t));
    }
    let themed_svg = inject_papertrails_light_svg_vars(svg_markup);
    let vpath = ctx.next_virtual_svg("svg-artifact", themed_svg);
    let _ = writeln!(out, "#block(breakable: false)[#image(\"{vpath}\", width: 100%)]\n");

    if let Some(annots) = annotations.filter(|list| !list.is_empty()) {
        let _ = writeln!(
            out,
            "#table(\n  columns: (auto, auto, 1fr, 2fr),\n  inset: 5pt,\n  stroke: 0.5pt + rgb(\"#DDD6CA\"),\n  fill: (x, y) => if y == 0 {{ rgb(\"#F4F1EA\") }} else {{ white }},\n  table.header([#text(size: 8pt, weight: \"semibold\")[Node]], [#text(size: 8pt, weight: \"semibold\")[Badge]], [#text(size: 8pt, weight: \"semibold\")[Title]], [#text(size: 8pt, weight: \"semibold\")[Detail]]),"
        );
        for ann in annots {
            let badge = ann.badge.as_deref().unwrap_or("—");
            let _ = writeln!(
                out,
                "  [#text(size: 8pt, font: (\"Menlo\", \"Courier New\"))[{}]], [#text(size: 8pt, fill: rgb(\"#4D7A2A\"))[{}]], [#text(size: 8.5pt, weight: \"semibold\")[{}]], [#text(size: 8.5pt)[{}]],",
                escape_typst_content(&ann.node_id),
                escape_typst_content(badge),
                escape_typst_content(&ann.title),
                escape_typst_content(&ann.detail),
            );
        }
        out.push_str(")\n\n");
    }
}

fn inject_papertrails_light_svg_vars(raw_svg: &str) -> String {
    const PAPERTRAILS_CSS: &str = "<style>:root,svg{color-scheme:light;--vv-page:#FCFCFB;--vv-side:#F6F5F3;--vv-surface:#FAF8F4;--vv-elevated:#FCFCFB;--vv-ink:#1F1914;--vv-muted:#5E5852;--vv-faint:#716A64;--vv-line:#D8D0C4;--vv-line-strong:#B8ADA0;--vv-accent:#4D7A2A;--vv-leaf:#74A046;--vv-wheat:#E5A93C;--vv-berry:#A83A2C;--vv-water:#2C6AA3;--vv-ok-soft:#E8F0DE;--vv-bad-soft:#F8E4E0;--vv-warn-soft:#FBF0D9;--vv-font-sans:\"PingFang SC\",\"SF Pro Text\",sans-serif;--vv-font-mono:Menlo,monospace;}</style>";
    const VAR_REPLACEMENTS: &[(&str, &str)] = &[
        ("var(--vv-page)", "#FCFCFB"),
        ("var(--vv-side)", "#F6F5F3"),
        ("var(--vv-surface)", "#FAF8F4"),
        ("var(--vv-elevated)", "#FCFCFB"),
        ("var(--vv-ink)", "#1F1914"),
        ("var(--vv-muted)", "#5E5852"),
        ("var(--vv-faint)", "#716A64"),
        ("var(--vv-line)", "#D8D0C4"),
        ("var(--vv-line-strong)", "#B8ADA0"),
        ("var(--vv-accent)", "#4D7A2A"),
        ("var(--vv-leaf)", "#74A046"),
        ("var(--vv-wheat)", "#E5A93C"),
        ("var(--vv-berry)", "#A83A2C"),
        ("var(--vv-water)", "#2C6AA3"),
        ("var(--vv-ok-soft)", "#E8F0DE"),
        ("var(--vv-bad-soft)", "#F8E4E0"),
        ("var(--vv-warn-soft)", "#FBF0D9"),
    ];

    let mut out = raw_svg.to_owned();
    for (var_expr, concrete) in VAR_REPLACEMENTS {
        out = out.replace(var_expr, concrete);
    }
    if let Some(svg_start) = out.find("<svg")
        && let Some(rel_close) = out[svg_start..].find('>')
    {
        let insert_at = svg_start + rel_close + 1;
        out.insert_str(insert_at, PAPERTRAILS_CSS);
    }
    out
}

fn emit_embed_card(out: &mut String, url: &str, meta: Option<&EmbedMeta>, caption: Option<&str>) {
    let provider = meta.map(|m| m.provider).unwrap_or(EmbedKind::Web);
    let link_url = meta.map(|m| m.canonical_url.as_str()).filter(|s| !s.trim().is_empty()).unwrap_or(url);
    let caption_part = caption
        .map(str::trim)
        .filter(|c| !c.is_empty())
        .map(|c| format!("\\ #text(size: 8.5pt, fill: rgb(\"#5E5852\"))[{}]", escape_typst_content(c)))
        .unwrap_or_default();

    match provider {
        EmbedKind::Twitter => {
            let author = meta
                .and_then(|m| m.author_name.as_deref())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .unwrap_or("X / Twitter");
            let handle = meta
                .and_then(|m| m.author_handle.as_deref())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .map(|h| {
                    let normalized = h.strip_prefix('@').unwrap_or(h);
                    format!(" #text(size: 8.5pt, fill: rgb(\"#6E6257\"))[@{}]", escape_typst_content(normalized))
                })
                .unwrap_or_default();
            let body = meta
                .and_then(|m| m.description.as_deref().or(m.title.as_deref()))
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .unwrap_or(link_url);
            let mut footer_parts = Vec::new();
            if let Some(pub_at) = meta.and_then(|m| m.published_at.as_deref()).map(str::trim).filter(|s| !s.is_empty()) {
                footer_parts.push(escape_typst_content(pub_at));
            }
            if let Some(stats) = meta.and_then(|m| m.stats_label.as_deref()).map(str::trim).filter(|s| !s.is_empty()) {
                footer_parts.push(escape_typst_content(stats));
            }
            let footer_meta = if footer_parts.is_empty() {
                String::new()
            } else {
                format!("{} · ", footer_parts.join(" · "))
            };
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: (left: 3pt + rgb(\"#2C6AA3\"), rest: 0.6pt + rgb(\"#E5DDD0\")), inset: 10pt, radius: 4pt)[\
                 #text(size: 9.5pt, weight: \"bold\")[{}]{handle} #h(1fr) #text(size: 8pt, fill: rgb(\"#2C6AA3\"), weight: \"semibold\")[X]\\ \
                 #v(3pt)#text(size: 9.5pt)[{}]\\ \
                 #v(4pt)#text(size: 8pt, fill: rgb(\"#6E6257\"))[{footer_meta}#link(\"{}\")[#raw(\"{}\")]]{caption_part}]\n",
                escape_typst_content(author),
                escape_typst_content(body),
                escape_typst_string(link_url),
                escape_typst_string(link_url),
            );
        }
        EmbedKind::Youtube | EmbedKind::Bilibili => {
            let badge = if provider == EmbedKind::Youtube { "YouTube" } else { "Bilibili" };
            let badge_color = if provider == EmbedKind::Youtube { "#A83A2C" } else { "#2C6AA3" };
            let title_text = meta
                .and_then(|m| m.title.as_deref())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .unwrap_or(link_url);
            let mut details = Vec::new();
            if let Some(author) = meta.and_then(|m| m.author_name.as_deref()).map(str::trim).filter(|s| !s.is_empty()) {
                details.push(escape_typst_content(author));
            }
            if let Some(bvid) = meta.and_then(|m| m.bvid.as_deref()).map(str::trim).filter(|s| !s.is_empty()) {
                details.push(escape_typst_content(bvid));
            }
            if let Some(dur) = meta.and_then(|m| m.duration_secs) {
                details.push(format_duration_hhmmss(dur));
            }
            let meta_line = if details.is_empty() {
                String::new()
            } else {
                format!("\\ #text(size: 8.5pt, fill: rgb(\"#5E5852\"))[{}]", details.join(" · "))
            };
            let desc_line = meta
                .and_then(|m| m.description.as_deref())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .map(|d| format!("\\ #text(size: 8.5pt, fill: rgb(\"#6E6257\"))[{}]", escape_typst_content(d)))
                .unwrap_or_default();
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 10pt, radius: 4pt)[\
                 #text(size: 8pt, weight: \"bold\", fill: rgb(\"{badge_color}\"))[{badge} Video]\\ \
                 #text(size: 10pt, weight: \"semibold\")[{}]{meta_line}{desc_line}\\ \
                 #text(size: 8pt, fill: rgb(\"#2C6AA3\"))[#link(\"{}\")[#raw(\"{}\")]]{caption_part}]\n",
                escape_typst_content(title_text),
                escape_typst_string(link_url),
                escape_typst_string(link_url),
            );
        }
        EmbedKind::Github | EmbedKind::Figma | EmbedKind::Web => {
            let badge = match provider {
                EmbedKind::Github => "GitHub",
                EmbedKind::Figma => "Figma",
                EmbedKind::Web => meta.and_then(|m| m.site_name.as_deref()).unwrap_or("Web"),
                _ => "Embed",
            };
            let title_text = meta
                .and_then(|m| m.title.as_deref())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .unwrap_or(link_url);
            let desc_line = meta
                .and_then(|m| m.description.as_deref())
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .map(|d| format!("\\ #text(size: 8.5pt, fill: rgb(\"#5E5852\"))[{}]", escape_typst_content(d)))
                .unwrap_or_default();
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 9pt, radius: 4pt)[\
                 #text(size: 8pt, weight: \"semibold\", fill: rgb(\"#4D7A2A\"))[{}]\\ \
                 #text(weight: \"semibold\")[{}]{desc_line}\\ \
                 #text(size: 8pt, fill: rgb(\"#2C6AA3\"))[#link(\"{}\")[#raw(\"{}\")]]{caption_part}]\n",
                escape_typst_content(badge),
                escape_typst_content(title_text),
                escape_typst_string(link_url),
                escape_typst_string(link_url),
            );
        }
    }
}

fn format_duration_hhmmss(secs: u32) -> String {
    let h = secs / 3600;
    let m = (secs % 3600) / 60;
    let s = secs % 60;
    if h > 0 { format!("{h}:{m:02}:{s:02}") } else { format!("{m:02}:{s:02}") }
}

fn emit_motion_scene(out: &mut String, title: Option<&str>, source: &str, duration_secs: Option<f64>, poster_time_secs: Option<f64>, ctx: &mut EmitCtx<'_>) {
    let clean_title = title.map(str::trim).filter(|s| !s.is_empty());
    if let Some(t) = clean_title {
        let _ = writeln!(out, "#text(size: 10pt, weight: \"semibold\")[{}]\n", escape_typst_content(t));
    }
    match vibevalley_core::note::dolly::render_dolly_poster_svg(source, poster_time_secs, false) {
        Ok(svg) => {
            let vpath = ctx.next_virtual_svg("dolly", svg);
            let dur = duration_secs.unwrap_or(3.0);
            let at = poster_time_secs.unwrap_or(0.0);
            let caption = match clean_title {
                Some(t) => format!("{t} · {dur:.1}s (frame {at:.1}s)"),
                None => format!("Dolly 2D Motion · {dur:.1}s (frame {at:.1}s)"),
            };
            let _ = writeln!(
                out,
                "#figure(image(\"{vpath}\", width: 100%), caption: [#text(size: 8pt, fill: rgb(\"#6E6257\"))[{}]])\n",
                escape_typst_content(&caption),
            );
        }
        Err(err) => {
            let label = clean_title.unwrap_or("Dolly 2D Motion");
            let _ = writeln!(
                out,
                "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[\
                 #text(weight: \"semibold\")[{}]\\ #text(size: 8.5pt, fill: rgb(\"#6E6257\"))[{}]]\n",
                escape_typst_content(label),
                escape_typst_content(&err),
            );
        }
    }
}

fn emit_media(out: &mut String, media_kind: &str, src: &str, caption: Option<&str>, ctx: &EmitCtx<'_>) {
    if let Some(rel) = resolve_note_asset_rel(src, ctx.note_dir) {
        let cap = caption
            .map(str::trim)
            .filter(|c| !c.is_empty())
            .map(|c| format!(", caption: [{}]", escape_typst_content(c)))
            .unwrap_or_default();
        let _ = writeln!(out, "#figure(image(\"{}\", width: 90%){cap})\n", escape_typst_string(&rel));
    } else {
        let cap = caption.unwrap_or(src);
        let _ = writeln!(
            out,
            "#block(width: 100%, fill: rgb(\"#FAF8F4\"), stroke: 0.6pt + rgb(\"#E5DDD0\"), inset: 8pt, radius: 4pt)[#text(weight: \"semibold\")[{}:] {}]\n",
            escape_typst_content(media_kind),
            escape_typst_content(cap),
        );
    }
}

fn render_note_asset_or_label(label: &str, asset: &str, ctx: &EmitCtx<'_>) -> String {
    if let Some(rel) = resolve_note_asset_rel(asset, ctx.note_dir) {
        format!(
            "#text(size: 8.5pt, weight: \"semibold\")[{}]\\ #image(\"{}\", width: 100%)",
            escape_typst_content(label),
            escape_typst_string(&rel),
        )
    } else {
        format!("#text(weight: \"semibold\")[{}]: {}", escape_typst_content(label), escape_typst_content(asset))
    }
}

fn resolve_note_asset_rel(raw: &str, note_dir: Option<&Path>) -> Option<String> {
    let dir = note_dir?;
    let trimmed = raw.trim().trim_start_matches("./");
    if !trimmed.starts_with("asset/") || trimmed.contains("..") {
        return None;
    }
    let full = dir.join(trimmed);
    full.is_file().then(|| trimmed.to_owned())
}

fn callout_colors(tone: &str) -> (&'static str, &'static str, &'static str) {
    match tone.trim().to_ascii_lowercase().as_str() {
        "warn" | "warning" => ("#FFF9EA", "#E5A93C", "#94531F"),
        "bad" | "danger" | "error" => ("#FDF2F0", "#A83A2C", "#A83A2C"),
        "ok" | "good" | "success" => ("#F2F8EB", "#4D7A2A", "#3B6125"),
        _ => ("#F3F7FB", "#2C6AA3", "#2C6AA3"),
    }
}

fn light_pele_palette() -> PelePalette {
    PelePalette {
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
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use vibevalley_protocol::{EmbedDisplayMode, JsNumber};

    #[test]
    fn svg_artifact_injects_light_vars_and_annotation_table() {
        let blocks = vec![DocBlock {
            id: "svg1".to_owned(),
            kind: BlockKind::SvgArtifact {
                title: Some("System Stage".to_owned()),
                svg_markup: r##"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 40"><rect fill="var(--vv-surface)" stroke="var(--vv-accent)" width="100" height="30"/></svg>"##.to_owned(),
                steps: None,
                annotations: Some(vec![SvgNodeAnnotation {
                    node_id: "gw".to_owned(),
                    title: "Gateway".to_owned(),
                    detail: "Decodes boundary types".to_owned(),
                    badge: Some("IPC".to_owned()),
                    link: None,
                    state_patch_json: None,
                }]),
                widget_spec: None,
            },
            collapsed: None,
            children: None,
        }];
        let input = DocPdfInput {
            title: "SVG Test",
            blocks: &blocks,
            note_dir: None,
            cover_path: None,
            cover_focal_y: None,
            preset: NotePdfPreset::Doc,
            include_speaker_notes: false,
        };
        let (typst_src, vfiles) = build_doc_typst(&input);
        assert!(typst_src.contains("Gateway"));
        assert!(typst_src.contains("Decodes boundary types"));
        let svg_bytes = vfiles.get("/__vv/svg-artifact_1.svg").expect("virtual svg");
        let svg_str = std::str::from_utf8(svg_bytes).expect("utf8 svg");
        assert!(svg_str.contains("--vv-accent:#4D7A2A"));
        assert!(svg_str.contains("fill=\"#FAF8F4\""));
    }

    #[test]
    fn embed_renders_twitter_quote_and_video_cards_and_motion_scene_poster() {
        let blocks = vec![
            DocBlock {
                id: "tw1".to_owned(),
                kind: BlockKind::Embed {
                    url: "https://x.com/vibevalley/status/1".to_owned(),
                    mode: Some(EmbedDisplayMode::Card),
                    meta: Some(EmbedMeta {
                        provider: EmbedKind::Twitter,
                        canonical_url: "https://x.com/vibevalley/status/1".to_owned(),
                        embed_url: None,
                        title: None,
                        description: Some("Pure Rust Typst PDF export shipped.".to_owned()),
                        author_name: Some("VibeValley".to_owned()),
                        author_handle: Some("vibevalley".to_owned()),
                        avatar_url: None,
                        site_name: Some("x.com".to_owned()),
                        thumbnail_url: None,
                        favicon_url: None,
                        published_at: Some("2026-11-28".to_owned()),
                        duration_secs: None,
                        start_secs: None,
                        page_num: None,
                        bvid: None,
                        stats_label: Some("128 likes".to_owned()),
                    }),
                    caption: None,
                },
                collapsed: None,
                children: None,
            },
            DocBlock {
                id: "vid1".to_owned(),
                kind: BlockKind::Embed {
                    url: "https://www.bilibili.com/video/BV1xx411c7mD".to_owned(),
                    mode: Some(EmbedDisplayMode::Player),
                    meta: Some(EmbedMeta {
                        provider: EmbedKind::Bilibili,
                        canonical_url: "https://www.bilibili.com/video/BV1xx411c7mD".to_owned(),
                        embed_url: None,
                        title: Some("Dolly 2D Demo".to_owned()),
                        description: None,
                        author_name: Some("Papertrails".to_owned()),
                        author_handle: None,
                        avatar_url: None,
                        site_name: Some("bilibili.com".to_owned()),
                        thumbnail_url: None,
                        favicon_url: None,
                        published_at: None,
                        duration_secs: Some(185),
                        start_secs: None,
                        page_num: None,
                        bvid: Some("BV1xx411c7mD".to_owned()),
                        stats_label: None,
                    }),
                    caption: None,
                },
                collapsed: None,
                children: None,
            },
            DocBlock {
                id: "ms1".to_owned(),
                kind: BlockKind::MotionScene {
                    title: Some("Flow Poster".to_owned()),
                    source: r##"{"width":320,"height":120,"root":{"kind":"rect","width":100,"height":40,"label":"Box"}}"##.to_owned(),
                    duration_secs: Some(JsNumber(2.5)),
                    poster_time_secs: Some(JsNumber(1.0)),
                    height: Some(200),
                    autoplay: None,
                    loop_playback: None,
                },
                collapsed: None,
                children: None,
            },
        ];
        let input = DocPdfInput {
            title: "Rich Cards",
            blocks: &blocks,
            note_dir: None,
            cover_path: None,
            cover_focal_y: None,
            preset: NotePdfPreset::Doc,
            include_speaker_notes: false,
        };
        let (typst_src, vfiles) = build_doc_typst(&input);
        assert!(typst_src.contains("@vibevalley"));
        assert!(typst_src.contains("Pure Rust Typst PDF export shipped."));
        assert!(typst_src.contains("2026-11-28"));
        assert!(typst_src.contains("Bilibili Video"));
        assert!(typst_src.contains("03:05"));
        assert!(typst_src.contains("Flow Poster"));
        assert!(vfiles.contains_key("/__vv/dolly_1.svg"));
    }
}
