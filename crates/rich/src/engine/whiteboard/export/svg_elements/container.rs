use std::fmt::Write as _;

use crate::engine::whiteboard::layout::measure_text_span;
use crate::engine::whiteboard::model::{ElementKind, PresenceColor, WbFill};
use crate::theme::DIAGRAM_FONT_SANS;

use super::super::palette::{SvgColors, fill_tone_hex, presence_hex};
use super::super::svg::esc_text;

pub(super) fn write_container(out: &mut String, kind: &ElementKind, colors: &SvgColors, dark: bool) {
    let ElementKind::Container {
        x,
        y,
        w,
        h,
        title,
        fill,
        stroke,
        collapsed,
    } = kind
    else {
        return;
    };
    let (tone_fill, _, _) = fill_tone_hex(fill, dark);
    let bg = if matches!(fill, WbFill::Side | WbFill::Default) {
        colors.container_bg
    } else {
        tone_fill
    };
    let bg_op = if matches!(fill, WbFill::Side | WbFill::Default) {
        if dark { "0.80" } else { "0.72" }
    } else {
        "0.22"
    };
    let border = stroke.as_deref().unwrap_or(colors.container_border);
    let draw_h = if *collapsed { 36.0 } else { *h };
    let dash = if *collapsed { r#" stroke-dasharray="5 4""# } else { "" };
    let _ = writeln!(
        out,
        r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="{draw_h:.1}" rx="12" fill="{bg}" fill-opacity="{bg_op}" stroke="{border}" stroke-width="1.2"{dash}/>"#,
    );
    if !title.trim().is_empty() {
        let _ = writeln!(
            out,
            r#"<text x="{:.1}" y="{:.1}" font-family="{DIAGRAM_FONT_SANS}" font-size="12.5" font-weight="500" fill="{}">{}</text>"#,
            x + 2.0,
            y - 9.0,
            colors.muted,
            esc_text(title)
        );
    }
}

pub(super) fn write_claim(out: &mut String, kind: &ElementKind, colors: &SvgColors, dark: bool) {
    let ElementKind::Claim {
        x,
        y,
        w,
        h,
        label,
        agent_id,
        status,
    } = kind
    else {
        return;
    };
    let accent = presence_hex(PresenceColor::Coral, dark);
    let _ = writeln!(
        out,
        r#"<rect x="{x:.1}" y="{y:.1}" width="{w:.1}" height="{h:.1}" rx="12" fill="{accent}" fill-opacity="0.08" stroke="{accent}" stroke-width="1.6" stroke-dasharray="6 4"/>"#,
    );
    let badge_text = match (agent_id.as_deref(), status.as_deref()) {
        (Some(a), Some(s)) => format!("{a} · {s} · {label}"),
        (Some(a), None) => format!("{a} · {label}"),
        (None, _) => label.clone(),
    };
    let bw = (measure_text_span(&badge_text, 11.0, true) + 18.0).min(w.max(80.0));
    let _ = writeln!(
        out,
        r#"<rect x="{:.1}" y="{:.1}" width="{bw:.1}" height="22" rx="11" fill="{accent}"/>"#,
        x + 10.0,
        y - 11.0
    );
    let _ = writeln!(
        out,
        r#"<text x="{:.1}" y="{y:.1}" dominant-baseline="central" font-family="{DIAGRAM_FONT_SANS}" font-size="10.5" font-weight="600" fill="{}">{}</text>"#,
        x + 19.0,
        colors.pill_ink,
        esc_text(&badge_text)
    );
}
