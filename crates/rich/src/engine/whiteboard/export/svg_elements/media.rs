use std::fmt::Write as _;

use crate::engine::whiteboard::ink::build_ink_outline;
use crate::engine::whiteboard::model::{ElementKind, InkMode, WbFill};
use crate::engine::whiteboard::stickers::resolve_sticker_svg;
use crate::theme::DIAGRAM_FONT_SANS;

use super::super::palette::{SvgColors, fill_tone_hex};
use super::super::svg::{esc_attr, esc_text, write_nested_svg};

pub(super) fn write_image(out: &mut String, kind: &ElementKind, colors: &SvgColors) {
    let ElementKind::Image { x, y, w, h, alt, uri, .. } = kind else {
        return;
    };
    let _ = writeln!(
        out,
        r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="{h:.1}" rx="10" fill="{}" stroke="{}" stroke-width="1.25"/>"#,
        colors.side, colors.container_border
    );
    let cx = x + w * 0.5;
    let cy = y + h * 0.5 - 6.0;
    let _ = writeln!(
        out,
        r#"<polygon points="{:.1},{:.1} {:.1},{:.1} {:.1},{:.1} {:.1},{:.1} {:.1},{:.1}" fill="{}"/>"#,
        cx - 22.0,
        cy + 14.0,
        cx - 7.0,
        cy - 6.0,
        cx + 6.0,
        cy + 8.0,
        cx + 14.0,
        cy - 1.0,
        cx + 24.0,
        cy + 14.0,
        colors.faint
    );
    let caption = alt.as_deref().filter(|s| !s.is_empty()).unwrap_or(uri);
    if !caption.is_empty() {
        let _ = writeln!(
            out,
            r#"<text x="{cx:.1}" y="{:.1}" text-anchor="middle" font-family="{DIAGRAM_FONT_SANS}" font-size="11" fill="{}">{}</text>"#,
            y + h - 10.0,
            colors.muted,
            esc_text(caption)
        );
    }
}

pub(super) fn write_html_embed(out: &mut String, kind: &ElementKind, colors: &SvgColors, dark: bool) {
    let ElementKind::HtmlEmbed { x, y, w, h, title, .. } = kind else {
        return;
    };
    let _ = writeln!(
        out,
        r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="{h:.1}" rx="10" fill="{}" stroke="{}" stroke-width="1.25"/>"#,
        fill_tone_hex(&WbFill::Default, dark).0,
        colors.container_border
    );
    let _ = writeln!(
        out,
        r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="26" rx="10" fill="{}"/>"#,
        colors.container_header_bg
    );
    let _ = writeln!(
        out,
        r#"<text x="{:.1}" y="{:.1}" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="11" font-weight="600" fill="{}">{}</text>"#,
        x + 10.0,
        y + 13.0,
        colors.ink,
        esc_text(title.as_deref().unwrap_or("Embed"))
    );
}

pub(super) fn write_sticker(out: &mut String, kind: &ElementKind) {
    let ElementKind::Sticker { x, y, w, h, sticker, svg, .. } = kind else {
        return;
    };
    if let Some(svg_src) = resolve_sticker_svg(Some(sticker.as_str()), svg.as_deref()) {
        write_nested_svg(out, *x, *y, *w, *h, svg_src);
    }
}

pub(super) fn write_svg_embed(out: &mut String, kind: &ElementKind) {
    let ElementKind::Svg { x, y, w, h, svg, .. } = kind else {
        return;
    };
    write_nested_svg(out, *x, *y, *w, *h, svg);
}

pub(super) fn write_path(out: &mut String, kind: &ElementKind) {
    let ElementKind::Path {
        points,
        stroke,
        stroke_width,
        mode,
    } = kind
    else {
        return;
    };
    let outline = build_ink_outline(points, *stroke_width, *mode);
    if !outline.is_empty() {
        let op = if *mode == InkMode::Highlighter { "0.34" } else { "0.95" };
        let mut d = String::with_capacity(outline.len() * 16);
        for (i, pt) in outline.iter().enumerate() {
            if i == 0 {
                let _ = write!(d, "M {:.2} {:.2}", pt.x, pt.y);
            } else {
                let _ = write!(d, " L {:.2} {:.2}", pt.x, pt.y);
            }
        }
        d.push_str(" Z");
        let _ = writeln!(out, r#"<path d="{d}" fill="{}" fill-opacity="{op}"/>"#, esc_attr(stroke));
    }
}
