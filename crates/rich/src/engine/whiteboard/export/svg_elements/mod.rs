mod arrow;
mod container;
mod media;
mod shape;
mod text;

use std::collections::HashMap;
use std::fmt::Write as _;

use crate::engine::whiteboard::model::{ElementId, ElementKind, ElementRecord, Point2, Rect2};

use super::palette::SvgColors;

pub(in crate::engine::whiteboard::export) fn write_svg_element(
    out: &mut String,
    el: &ElementRecord,
    lookup: &HashMap<ElementId, Rect2>,
    colors: &SvgColors,
    dark: bool,
    arrow_label_pos: Option<Point2>,
) {
    let has_rot = el.rotation_deg.abs() > 1e-4 && !el.is_arrow();
    let has_alpha = el.opacity < 0.995;
    if has_rot || has_alpha {
        let c = el.bbox(lookup).center();
        out.push_str("<g");
        if has_alpha {
            let _ = write!(out, r#" opacity="{:.3}""#, el.opacity.clamp(0.05, 1.0));
        }
        if has_rot {
            let _ = write!(out, r#" transform="rotate({:.2} {:.2} {:.2})""#, el.rotation_deg, c.x, c.y);
        }
        out.push('>');
    }

    match &el.kind {
        ElementKind::Container { .. } => container::write_container(out, &el.kind, colors, dark),
        ElementKind::Claim { .. } => container::write_claim(out, &el.kind, colors, dark),
        ElementKind::Arrow { .. } => arrow::write_arrow(out, &el.kind, lookup, colors, arrow_label_pos),
        ElementKind::Timeline { .. } => arrow::write_timeline(out, &el.kind, colors),
        ElementKind::Shape { .. } => shape::write_shape(out, &el.kind, colors, dark),
        ElementKind::Table { .. } => shape::write_table(out, &el.kind, colors, dark),
        ElementKind::Image { .. } => media::write_image(out, &el.kind, colors),
        ElementKind::HtmlEmbed { .. } => media::write_html_embed(out, &el.kind, colors, dark),
        ElementKind::Text { .. } => text::write_text(out, &el.kind, colors, dark),
        ElementKind::Sticker { .. } => media::write_sticker(out, &el.kind),
        ElementKind::Svg { .. } => media::write_svg_embed(out, &el.kind),
        ElementKind::Path { .. } => media::write_path(out, &el.kind),
    }

    if has_rot || has_alpha {
        out.push_str("</g>");
    }
}
