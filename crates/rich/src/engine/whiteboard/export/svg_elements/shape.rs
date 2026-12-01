use std::fmt::Write as _;

use crate::engine::whiteboard::layout::{layout_card, layout_table, measure_text_span};
use crate::engine::whiteboard::model::{ElementKind, Rect2, ShapeKind, StrokeStyle, TextAlign, WbFill};
use crate::engine::whiteboard::stickers::resolve_sticker_svg;
use crate::theme::DIAGRAM_FONT_SANS;

use super::super::palette::{SvgColors, fill_tone_hex, shape_tone_hex};
use super::super::svg::{esc_text, write_nested_svg, write_svg_shape_geom};

pub(super) fn write_shape(out: &mut String, kind: &ElementKind, colors: &SvgColors, dark: bool) {
    let ElementKind::Shape {
        x,
        y,
        w,
        h,
        shape,
        title,
        body,
        fill,
        stroke,
        stroke_style,
        corner_radius,
        sticker,
        sticker_svg,
        badge,
        align,
    } = kind
    else {
        return;
    };
    let rect = Rect2::new(*x, *y, *w, *h);
    let (tone_fill, tone_border, tone_ink) = shape_tone_hex(*shape, fill, dark);
    let border = stroke.as_deref().unwrap_or(tone_border);
    let r = corner_radius.unwrap_or(match shape {
        ShapeKind::Card | ShapeKind::Sticky | ShapeKind::Rounded => 10.0,
        ShapeKind::Rect => 2.0,
        ShapeKind::Pill => (rect.h.min(rect.w) * 0.5) as f32,
        _ => 10.0,
    });
    let filter_attr = if matches!(shape, ShapeKind::Card | ShapeKind::Sticky) {
        r#" filter="url(#wb-shadow)""#
    } else {
        ""
    };
    let dash = match stroke_style {
        StrokeStyle::Solid => "",
        StrokeStyle::Dashed => r#" stroke-dasharray="6 4""#,
        StrokeStyle::Dotted => r#" stroke-dasharray="2 4""#,
    };
    write_svg_shape_geom(out, rect, *shape, (r, dash), (tone_fill, border, filter_attr));

    let has_sticker = resolve_sticker_svg(sticker.as_deref(), sticker_svg.as_deref());
    if let Some(svg_src) = has_sticker {
        let sw = 58.0;
        let sh = 58.0;
        write_nested_svg(out, x + (w - sw) * 0.5, y - 24.0, sw, sh, svg_src);
    }

    if let Some(b) = badge
        && !b.trim().is_empty()
    {
        let bw = (measure_text_span(b, 9.5, true) + 12.0).max(28.0);
        let (badge_bg, badge_ink) = if matches!(fill, WbFill::Berry) {
            (colors.pill_bg, colors.pill_ink)
        } else {
            (tone_border, tone_ink)
        };
        let _ = writeln!(
            out,
            r#"<rect x="{:.1}" y="{:.1}" width="{bw:.1}" height="18" rx="9" fill="{badge_bg}"/>"#,
            rect.right() - bw - 8.0,
            rect.y + 8.0,
        );
        let _ = writeln!(
            out,
            r#"<text x="{:.1}" y="{:.1}" text-anchor="middle" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="9.5" font-weight="600" fill="{badge_ink}">{}</text>"#,
            rect.right() - bw * 0.5 - 8.0,
            rect.y + 17.0,
            esc_text(b)
        );
    }

    if !title.trim().is_empty() || !body.trim().is_empty() {
        let layout = layout_card(rect, title, body, has_sticker.is_some());
        let (tx, anchor) = match align {
            TextAlign::Left => (rect.x + 12.0, "start"),
            TextAlign::Center => (rect.center().x, "middle"),
            TextAlign::Right => (rect.right() - 12.0, "end"),
        };
        let compact = rect.h <= 44.0;
        let (fs, fw) = if compact {
            ("12.5", "400")
        } else if body.trim().is_empty() {
            ("13", "500")
        } else {
            ("13", "600")
        };
        let baseline_off = if compact { 11.0 } else { 11.5 };
        for (i, line) in layout.title_lines.iter().enumerate() {
            let ly = layout.title_y + i as f64 * layout.line_height_title + baseline_off;
            let _ = writeln!(
                out,
                r#"<text x="{tx:.1}" y="{ly:.1}" text-anchor="{anchor}" font-family="{DIAGRAM_FONT_SANS}" font-size="{fs}" font-weight="{fw}" fill="{tone_ink}">{}</text>"#,
                esc_text(line)
            );
        }
        for (i, line) in layout.body_lines.iter().enumerate() {
            let ly = layout.body_y + i as f64 * layout.line_height_body + 10.5;
            let _ = writeln!(
                out,
                r#"<text x="{tx:.1}" y="{ly:.1}" text-anchor="{anchor}" font-family="{DIAGRAM_FONT_SANS}" font-size="11.5" fill="{tone_ink}" fill-opacity="0.84">{}</text>"#,
                esc_text(line)
            );
        }
    }
}

pub(super) fn write_table(out: &mut String, kind: &ElementKind, colors: &SvgColors, dark: bool) {
    let ElementKind::Table {
        x,
        y,
        w,
        h,
        headers,
        rows,
        fill,
    } = kind
    else {
        return;
    };
    let rect = Rect2::new(*x, *y, *w, *h);
    let (tone_fill, tone_border, _) = fill_tone_hex(fill, dark);
    let layout = layout_table(rect, headers, rows);
    let _ = writeln!(
        out,
        r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="{h:.1}" rx="8" fill="{tone_fill}" stroke="{tone_border}" stroke-width="1.2" filter="url(#wb-shadow)"/>"#
    );
    if layout.header_height > 0.0 {
        let _ = writeln!(
            out,
            r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="{:.1}" rx="8" fill="{}"/>"#,
            layout.header_height, colors.table_header_bg
        );
        let _ = writeln!(
            out,
            r#"<line x1="{x:.1}" y1="{:.1}" x2="{:.1}" y2="{:.1}" stroke="{tone_border}" stroke-width="1.1"/>"#,
            y + layout.header_height,
            rect.right(),
            y + layout.header_height
        );
    }
    for c in 1..layout.col_count {
        let cx = x + c as f64 * layout.col_width;
        let _ = writeln!(
            out,
            r#"<line x1="{cx:.1}" y1="{y:.1}" x2="{cx:.1}" y2="{:.1}" stroke="{}" stroke-width="1"/>"#,
            rect.bottom(),
            colors.line
        );
    }
    for r_idx in 1..rows.len() {
        let ry = y + layout.header_height + r_idx as f64 * layout.row_height;
        if ry < rect.bottom() {
            let _ = writeln!(
                out,
                r#"<line x1="{x:.1}" y1="{ry:.1}" x2="{:.1}" y2="{ry:.1}" stroke="{}" stroke-width="1"/>"#,
                rect.right(),
                colors.line
            );
        }
    }
    for (c, hdr) in headers.iter().take(layout.col_count).enumerate() {
        let _ = writeln!(
            out,
            r#"<text x="{:.1}" y="{:.1}" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="12" font-weight="600" fill="{}">{}</text>"#,
            x + c as f64 * layout.col_width + 10.0,
            y + layout.header_height * 0.5,
            colors.ink,
            esc_text(hdr)
        );
    }
    for (r_idx, row) in rows.iter().enumerate() {
        let cy = y + layout.header_height + (r_idx as f64 + 0.5) * layout.row_height;
        if cy > rect.bottom() - 4.0 {
            break;
        }
        for (c, cell) in row.iter().take(layout.col_count).enumerate() {
            let _ = writeln!(
                out,
                r#"<text x="{:.1}" y="{cy:.1}" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="11.5" fill="{}">{}</text>"#,
                x + c as f64 * layout.col_width + 10.0,
                colors.muted,
                esc_text(cell)
            );
        }
    }
}
