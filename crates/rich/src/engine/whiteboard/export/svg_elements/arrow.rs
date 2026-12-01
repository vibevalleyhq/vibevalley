use std::collections::HashMap;
use std::fmt::Write as _;

use crate::engine::whiteboard::geometry::{CubicSegment, arrowhead_geometry, catmull_rom_cubics, cubics_to_svg_path, route_arrow, sample_polyline};
use crate::engine::whiteboard::layout::measure_text_span;
use crate::engine::whiteboard::model::{ElementId, ElementKind, MilestoneKind, Point2, Rect2, StrokeStyle, Vec2};
use crate::theme::DIAGRAM_FONT_SANS;

use super::super::palette::SvgColors;
use super::super::svg::{esc_text, route_shape_svg_d, write_svg_head};

pub(super) fn write_arrow(out: &mut String, kind: &ElementKind, lookup: &HashMap<ElementId, Rect2>, colors: &SvgColors, arrow_label_pos: Option<Point2>) {
    let ElementKind::Arrow {
        from,
        to,
        bends,
        curve,
        style,
        start_head,
        end_head,
        stroke,
        stroke_width,
        label,
    } = kind
    else {
        return;
    };
    let Some(mut geom) = route_arrow(from, to, bends, *curve, lookup) else {
        return;
    };
    if let Some(pos) = arrow_label_pos {
        geom.label_pos = pos;
    }
    let color = stroke.as_deref().unwrap_or(colors.arrow_default);
    let dash = match style {
        StrokeStyle::Solid => "",
        StrokeStyle::Dashed => r#" stroke-dasharray="7 5""#,
        StrokeStyle::Dotted => r#" stroke-dasharray="2 5""#,
    };
    let d = route_shape_svg_d(&geom.shape);
    let _ = writeln!(
        out,
        r#"<path d="{d}" fill="none" stroke="{color}" stroke-width="{stroke_width:.2}" stroke-linecap="round" stroke-linejoin="round"{dash}/>"#
    );
    let scale = (f64::from(*stroke_width) / 1.75).clamp(0.85, 1.45);
    if let Some(hs) = arrowhead_geometry(geom.start, Vec2::new(-geom.start_dir.x, -geom.start_dir.y), *start_head, scale) {
        write_svg_head(out, hs, color);
    }
    if let Some(hs) = arrowhead_geometry(geom.end, geom.end_dir, *end_head, scale) {
        write_svg_head(out, hs, color);
    }
    if let Some(txt) = label
        && !txt.trim().is_empty()
    {
        let lw = measure_text_span(txt, 11.5, true) + 16.0;
        let _ = writeln!(
            out,
            r#"<rect x="{:.1}" y="{:.1}" width="{lw:.1}" height="22" rx="6" fill="{}" stroke="{}" stroke-width="1"/>"#,
            geom.label_pos.x - lw * 0.5,
            geom.label_pos.y - 11.0,
            colors.arrow_label_bg,
            colors.line
        );
        let _ = writeln!(
            out,
            r#"<text x="{:.1}" y="{:.1}" text-anchor="middle" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="11" font-weight="600" fill="{}">{}</text>"#,
            geom.label_pos.x,
            geom.label_pos.y,
            colors.ink,
            esc_text(txt)
        );
    }
}

pub(super) fn write_timeline(out: &mut String, kind: &ElementKind, colors: &SvgColors) {
    let ElementKind::Timeline {
        x,
        y,
        w,
        h,
        points,
        milestones,
        ..
    } = kind
    else {
        return;
    };
    let ribbon_pts: Vec<Point2> = if points.len() >= 2 {
        points.clone()
    } else {
        vec![
            Point2::new(*x, y + h * 0.5 + 10.0),
            Point2::new(x + w * 0.5, y + h * 0.5 - 4.0),
            Point2::new(x + w, y + h * 0.5 - 16.0),
        ]
    };
    let segs: Vec<CubicSegment> = catmull_rom_cubics(&ribbon_pts, 0.55);
    let d = cubics_to_svg_path(&segs);
    let halo_color = colors.page;
    let _ = writeln!(
        out,
        r#"<path d="{d}" fill="none" stroke="{halo_color}" stroke-opacity="0.78" stroke-width="16" stroke-linecap="round" stroke-linejoin="round"/>"#
    );
    let _ = writeln!(
        out,
        r#"<path d="{d}" fill="none" stroke="url(#wb-tl-grad)" stroke-width="11.5" stroke-linecap="round" stroke-linejoin="round"/>"#
    );
    let total = milestones.len().max(1);
    for (idx, m) in milestones.iter().enumerate() {
        let pt = m
            .pos
            .unwrap_or_else(|| sample_polyline(&ribbon_pts, m.t.unwrap_or((idx + 1) as f64 / (total + 1) as f64)));
        match m.kind {
            MilestoneKind::Minor => {
                let _ = writeln!(
                    out,
                    r#"<circle cx="{:.1}" cy="{:.1}" r="10.5" fill="{}" stroke="{}" stroke-width="1.6"/>"#,
                    pt.x, pt.y, colors.minor_bg, colors.minor_border
                );
                if !m.label.is_empty() {
                    let _ = writeln!(
                        out,
                        r#"<text x="{:.1}" y="{:.1}" text-anchor="middle" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="10.5" font-weight="600" fill="{}">{}</text>"#,
                        pt.x,
                        pt.y,
                        colors.muted,
                        esc_text(&m.label)
                    );
                }
            }
            MilestoneKind::Major => {
                let pw = (measure_text_span(&m.label, 12.0, true) + 22.0).max(52.0);
                let ph = 26.0;
                let fill = m.tone.as_deref().unwrap_or(colors.pill_bg);
                let _ = writeln!(
                    out,
                    r#"<rect x="{:.1}" y="{:.1}" width="{pw:.1}" height="{ph:.1}" rx="13" fill="{fill}" filter="url(#wb-shadow)"/>"#,
                    pt.x - pw * 0.5,
                    pt.y - ph * 0.5
                );
                if !m.label.is_empty() {
                    let _ = writeln!(
                        out,
                        r#"<text x="{:.1}" y="{:.1}" text-anchor="middle" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="12" font-weight="600" fill="{}">{}</text>"#,
                        pt.x,
                        pt.y,
                        colors.pill_ink,
                        esc_text(&m.label)
                    );
                }
            }
        }
        if let Some(cap) = &m.caption
            && !cap.trim().is_empty()
        {
            let _ = writeln!(
                out,
                r#"<text x="{:.1}" y="{:.1}" text-anchor="middle" font-family="{DIAGRAM_FONT_SANS}" font-size="12" font-weight="600" fill="{}">{}</text>"#,
                pt.x,
                pt.y + 28.0,
                colors.ink,
                esc_text(cap)
            );
        }
    }
}
