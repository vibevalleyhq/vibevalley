use std::fmt::Write as _;

use crate::engine::whiteboard::layout::{locate_highlight_span, wrap_text};
use crate::engine::whiteboard::model::{ElementKind, TextAlign, TextVariant};
use crate::theme::DIAGRAM_FONT_SANS;

use super::super::palette::{SvgColors, fill_tone_hex};
use super::super::svg::esc_text;

pub(super) fn write_text(out: &mut String, kind: &ElementKind, colors: &SvgColors, dark: bool) {
    let ElementKind::Text {
        x,
        y,
        w,
        h,
        variant,
        label,
        highlight,
        align,
        font_size,
        fill,
        color,
        ..
    } = kind
    else {
        return;
    };
    if let Some(bg_fill) = fill {
        let (bf, bb, _) = fill_tone_hex(bg_fill, dark);
        let _ = writeln!(
            out,
            r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="{h:.1}" rx="8" fill="{bf}" stroke="{bb}" stroke-width="1"/>"#
        );
    }
    let ink = color.as_deref().unwrap_or(match variant {
        TextVariant::Subtitle => colors.muted,
        _ => colors.ink,
    });
    match variant {
        TextVariant::Title => {
            let fs = font_size.unwrap_or(30.0);
            let (tx, anchor) = match align {
                TextAlign::Left => (*x, "start"),
                TextAlign::Center => (x + w * 0.5, "middle"),
                TextAlign::Right => (x + w, "end"),
            };
            let _ = writeln!(
                out,
                r#"<text x="{tx:.1}" y="{:.1}" text-anchor="{anchor}" font-family="{DIAGRAM_FONT_SANS}" font-size="{fs:.1}" font-weight="600" fill="{ink}">{}</text>"#,
                y + f64::from(fs) * 0.92,
                esc_text(label)
            );
        }
        TextVariant::Subtitle => {
            let fs = font_size.unwrap_or(13.5);
            if let Some(hl) = highlight.as_deref()
                && let Some(span) = locate_highlight_span(label, hl, f64::from(fs), *w, *align)
            {
                let pill_x = x + span.box_offset_x;
                let _ = writeln!(
                    out,
                    r#"<rect x="{pill_x:.1}" y="{y:.1}" width="{:.1}" height="21" rx="4" fill="{}"/>"#,
                    span.box_width, colors.highlight_bg
                );
                let (tx, anchor) = match align {
                    TextAlign::Left => (*x, "start"),
                    TextAlign::Center => (x + w * 0.5, "middle"),
                    TextAlign::Right => (x + w, "end"),
                };
                let ty = y + 14.5;
                let _ = writeln!(
                    out,
                    r#"<text x="{tx:.1}" y="{ty:.1}" text-anchor="{anchor}" font-family="{DIAGRAM_FONT_SANS}" font-size="{fs:.1}" fill="{ink}"><tspan>{}</tspan><tspan fill="{}" font-weight="500">{}</tspan><tspan>{}</tspan></text>"#,
                    esc_text(&span.before),
                    colors.highlight_ink,
                    esc_text(&span.highlighted),
                    esc_text(&span.after)
                );
            } else {
                let _ = writeln!(
                    out,
                    r#"<text x="{x:.1}" y="{:.1}" font-family="{DIAGRAM_FONT_SANS}" font-size="{fs:.1}" fill="{ink}">{}</text>"#,
                    y + 14.5,
                    esc_text(label)
                );
            }
        }
        TextVariant::Callout => {
            let ix = x + 12.0;
            let iy = y + 15.0;
            let _ = writeln!(
                out,
                r##"<polygon points="{ix:.1},{:.1} {:.1},{:.1} {:.1},{:.1}" fill="#ffe380" stroke="{}" stroke-width="1.5" stroke-linejoin="round"/>"##,
                iy - 9.0,
                ix + 9.0,
                iy + 7.0,
                ix - 9.0,
                iy + 7.0,
                colors.ink
            );
            let _ = writeln!(
                out,
                r##"<text x="{ix:.1}" y="{:.1}" text-anchor="middle" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="10" font-weight="700" fill="#1c1917">!</text>"##,
                iy + 1.5
            );
            let lines = wrap_text(label, (w - 34.0).max(60.0), 12.0, false, 3);
            for (i, line) in lines.iter().enumerate() {
                let _ = writeln!(
                    out,
                    r#"<text x="{:.1}" y="{:.1}" font-family="{DIAGRAM_FONT_SANS}" font-size="12" font-weight="500" fill="{}">{}</text>"#,
                    x + 28.0,
                    y + 16.5 + i as f64 * 16.0,
                    colors.ink,
                    esc_text(line)
                );
            }
        }
        TextVariant::Body => {
            let fs = font_size.unwrap_or(13.0);
            let lines = wrap_text(label, (w - 16.0).max(48.0), f64::from(fs), false, 6);
            let (tx, anchor) = match align {
                TextAlign::Left => (x + 8.0, "start"),
                TextAlign::Center => (x + w * 0.5, "middle"),
                TextAlign::Right => (x + w - 8.0, "end"),
            };
            for (i, line) in lines.iter().enumerate() {
                let _ = writeln!(
                    out,
                    r#"<text x="{tx:.1}" y="{:.1}" text-anchor="{anchor}" font-family="{DIAGRAM_FONT_SANS}" font-size="{fs:.1}" fill="{ink}">{}</text>"#,
                    y + 16.0 + i as f64 * (f64::from(fs) + 5.0),
                    esc_text(line)
                );
            }
        }
    }
}
