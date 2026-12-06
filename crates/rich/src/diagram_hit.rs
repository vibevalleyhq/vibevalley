//! Interactive node/edge upstream-downstream highlighting & link extraction overlay for `VvDiagram`.

use std::collections::HashSet;

use nsh_core::prelude::*;
use v_pele::{DiagramHitMap, DiagramLinkTarget, DiagramNodeHit};

use crate::theme::{AdaptiveUi, CODE_FONT_MONO, DIAGRAM_FONT_SANS, UiPalette};

/// Extracts `(link_kind, link_target)` from an optional [`DiagramLinkTarget`].
pub(crate) fn extract_node_link_parts(node: &DiagramNodeHit) -> (SharedString, SharedString) {
    match &node.link_target {
        Some(DiagramLinkTarget::Issue(n)) => (SharedString::from("issue"), SharedString::from(n.to_string())),
        Some(DiagramLinkTarget::Note { id, .. }) => (SharedString::from("note"), SharedString::from(id.clone())),
        Some(DiagramLinkTarget::Url(url)) => (SharedString::from("url"), SharedString::from(url.clone())),
        None => (SharedString::default(), SharedString::default()),
    }
}

/// Formats an optional node link target as a short badge label (`#188`, `[[note:...]]`, or URL).
fn format_link_badge(node: &DiagramNodeHit) -> Option<String> {
    match &node.link_target {
        Some(DiagramLinkTarget::Issue(n)) => Some(format!("#{n}")),
        Some(DiagramLinkTarget::Note { id, alias }) => Some(match alias {
            Some(label) if !label.trim().is_empty() => format!("[[{label}]]"),
            _ => format!("[[note:{id}]]"),
        }),
        Some(DiagramLinkTarget::Url(url)) => Some(url.clone()),
        None => None,
    }
}

/// Renders non-intrusive hover highlights for the active node plus transitive upstream/downstream nodes & edges.
pub(crate) fn render_diagram_hover_overlay(
    hit_map: &DiagramHitMap,
    hovered_idx: usize,
    layout_w: f32,
    layout_h: f32,
    visible_max_h: Option<f32>,
) -> AnyElement {
    let Some(active) = hit_map.nodes.get(hovered_idx) else {
        return view().into_element();
    };
    let w = layout_w.max(1.0);
    let h = layout_h.max(1.0);
    let is_dark = dark();
    let palette = UiPalette::for_mode(is_dark);
    let conn = hit_map.transitive_connected(&active.id);
    let up_set: HashSet<usize> = conn.upstream_nodes.iter().copied().collect();
    let down_set: HashSet<usize> = conn.downstream_nodes.iter().copied().collect();

    let mut overlay = view()
        .test_id("diagram-overlay")
        .pointer_events(PointerEvents::None)
        .absolute()
        .inset_0()
        .overflow_hidden();

    for &ni in &conn.upstream_nodes {
        if ni == hovered_idx {
            continue;
        }
        if let Some(node) = hit_map.nodes.get(ni) {
            overlay = overlay.child(render_node_highlight(node, w, h, palette.water, 0.14, "diagram-upstream-node"));
        }
    }

    for &ni in &conn.downstream_nodes {
        if ni == hovered_idx || up_set.contains(&ni) {
            continue;
        }
        if let Some(node) = hit_map.nodes.get(ni) {
            overlay = overlay.child(render_node_highlight(node, w, h, palette.leaf, 0.14, "diagram-downstream-node"));
        }
    }

    // Highlight edge waypoints for upstream and downstream paths without mounting ViewKind::Canvas.
    for &ei in &conn.upstream_edges {
        if let Some(edge) = hit_map.edges.get(ei) {
            overlay = render_edge_waypoints(overlay, &edge.points, w, h, palette.water);
        }
    }
    for &ei in &conn.downstream_edges {
        if let Some(edge) = hit_map.edges.get(ei) {
            overlay = render_edge_waypoints(overlay, &edge.points, w, h, palette.leaf);
        }
    }
    let _ = down_set;

    // Active hovered node outline on top.
    overlay = overlay.child(render_node_highlight(active, w, h, palette.accent, 0.18, "diagram-hover-node"));

    // Floating node badge clamped within visible preview bounds.
    let badge_w = 240.0_f32.min((w - 8.0).max(120.0));
    let has_link = active.link_target.is_some();
    let badge_h = if has_link { 46.0 } else { 28.0 };
    let clamp_h = visible_max_h.map_or(h, |cap| h.min(cap.max(badge_h + 8.0)));
    let node_cx = ((active.x + active.w * 0.5) as f32) * w;
    let node_top = (active.y as f32) * h;
    let node_bottom = ((active.y + active.h) as f32) * h;
    let max_x = (w - badge_w - 4.0).max(4.0);
    let max_y = (clamp_h - badge_h - 4.0).max(4.0);
    let badge_x = (node_cx - badge_w * 0.5).clamp(4.0, max_x);
    let badge_y = if node_top - badge_h - 6.0 >= 4.0 {
        (node_top - badge_h - 6.0).min(max_y)
    } else {
        (node_bottom + 6.0).clamp(4.0, max_y)
    };

    let stats = format!("↑{} ↓{}", conn.upstream_nodes.len(), conn.downstream_nodes.len());
    let mut badge = view()
        .test_id("diagram-hover-tooltip")
        .absolute()
        .left(px(badge_x))
        .top(px(badge_y))
        .w(px(badge_w))
        .overflow_hidden()
        .flex_col()
        .gap(px(2.0))
        .rounded_md()
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::PAGE)
        .px(px(8.0))
        .py(px(5.0))
        .child(
            view()
                .flex_row()
                .items_center()
                .justify_between()
                .gap(px(6.0))
                .min_w(px(0.0))
                .child(
                    text(active.label.clone())
                        .font_family(DIAGRAM_FONT_SANS)
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_size(px(11.0))
                        .text_color(AdaptiveUi::INK)
                        .min_w(px(0.0))
                        .flex_1()
                        .truncate(),
                )
                .child(
                    text(stats)
                        .font_family(CODE_FONT_MONO)
                        .text_size(px(10.0))
                        .text_color(AdaptiveUi::MUTED)
                        .flex_shrink_0()
                        .tabular_nums(),
                ),
        );

    if let Some(link_badge) = format_link_badge(active) {
        badge = badge.child(
            text(link_badge)
                .test_id("diagram-hover-link")
                .font_family(CODE_FONT_MONO)
                .text_size(px(10.0))
                .text_color(AdaptiveUi::WATER)
                .truncate(),
        );
    }

    overlay.child(badge).into_element()
}

fn render_node_highlight(node: &DiagramNodeHit, w: f32, h: f32, color: Hsla, bg_opacity: f32, tid: &'static str) -> AnyElement {
    let x = ((node.x as f32) * w - 2.0).clamp(0.0, w);
    let y = ((node.y as f32) * h - 2.0).clamp(0.0, h);
    let nw = ((node.w as f32) * w + 4.0).clamp(6.0, (w - x).max(6.0));
    let nh = ((node.h as f32) * h + 4.0).clamp(6.0, (h - y).max(6.0));
    view()
        .test_id(tid)
        .absolute()
        .left(px(x))
        .top(px(y))
        .w(px(nw))
        .h(px(nh))
        .rounded_md()
        .border_2()
        .border_color(color)
        .bg(color.opacity(bg_opacity))
        .into_element()
}

fn render_edge_waypoints(mut overlay: View, points: &[(f64, f64)], w: f32, h: f32, color: Hsla) -> View {
    if points.is_empty() {
        return overlay;
    }
    let step = (points.len() / 5).max(1);
    for (idx, &(nx, ny)) in points.iter().enumerate() {
        if idx % step != 0 && idx + 1 != points.len() {
            continue;
        }
        let px_x = ((nx as f32) * w).clamp(2.0, (w - 2.0).max(2.0));
        let px_y = ((ny as f32) * h).clamp(2.0, (h - 2.0).max(2.0));
        overlay = overlay.child(
            view()
                .absolute()
                .left(px(px_x - 3.0))
                .top(px(px_y - 3.0))
                .w(px(6.0))
                .h(px(6.0))
                .rounded_full()
                .bg(color.opacity(0.85)),
        );
    }
    overlay
}
