use std::collections::HashMap;

use crate::diagram::RenderContext;
use crate::layout::compound::{CEdge, CNode, CompoundResult, Dir, cnode, shift_layout};
use crate::svg::builder::{esc, esc_text};
use crate::svg::cluster::{Crossings, mark_crossings};
use crate::svg::edges::Fill;
use crate::svg::ink::{extract_css_prop, paints};
use crate::svg::theme::{ResolvedStyle, class_names, resolve_style};
use crate::svg::title::{title_label, title_svg};
use crate::text::entities::decode_entities;
use crate::text::label::Label;
use crate::util::url::{linked, linked_internal};
use crate::{LinkInfo, RenderOptions};

#[inline]
pub fn sign_zero(v: f64) -> f64 {
    if v > 0.0 {
        1.0
    } else if v < 0.0 {
        -1.0
    } else {
        0.0
    }
}

pub fn clamp_positive_opt(value: Option<f64>, fallback: f64) -> f64 {
    match value {
        Some(v) if v > 0.0 => v.min(2000.0),
        _ => fallback,
    }
}

/// Replaces hollow marker background fills with the container's explicit CSS `fill`, if any.
pub fn hollow_on(markers: &str, fill_shape: &str, bg: &str) -> String {
    match extract_css_prop(fill_shape, "fill").map(str::trim).filter(|s| !s.is_empty()) {
        Some(color) => markers.replace(&format!(r#" fill="{bg}""#), &format!(r#" fill="{color}""#)),
        None => markers.to_string(),
    }
}

pub fn group_cnode(dir: Option<Dir>, pad_x: f64, pad_top: f64, pad_bottom: f64, min_w: f64) -> CNode {
    let mut c = cnode(0.0, 0.0, -1);
    c.is_group = true;
    c.dir = dir;
    c.pad_x = pad_x;
    c.pad_top = pad_top;
    c.pad_bottom = pad_bottom;
    c.min_w = min_w;
    c
}

/// Resolves the effective layout direction for node `i` by walking its enclosing group chain.
pub fn flow_dir_of(cnodes: &[CNode], i: usize, root_dir: Dir) -> Dir {
    let mut dir: Option<Dir> = None;
    let mut p = cnodes[i].parent;
    let mut hops = 0;
    while p >= 0 && dir.is_none() && hops < 10_000 {
        dir = cnodes[p as usize].dir;
        p = cnodes[p as usize].parent;
        hops += 1;
    }
    dir.unwrap_or(root_dir)
}

#[inline]
pub fn flows_sideways(cnodes: &[CNode], i: usize, root_dir: Dir) -> bool {
    !flow_dir_of(cnodes, i, root_dir).is_vertical()
}

pub fn expand_self_loop(c: &mut CNode, sideways: bool, loop_pad: f64, label: &Label) {
    if sideways {
        c.h += 2.0 * (loop_pad + if label.height > 0.0 { label.height + 8.0 } else { 0.0 });
    } else {
        c.w += 2.0 * (loop_pad + if label.width > 0.0 { label.width + 12.0 } else { 0.0 });
    }
}

pub struct FramedLayout {
    pub width: f64,
    pub height: f64,
    pub pad: f64,
    pub title: Label,
}

impl FramedLayout {
    pub fn title_svg(&self, ctx: &RenderContext<'_>) -> String {
        title_svg(&self.title, self.width / 2.0, self.pad + self.title.height / 2.0, ctx.theme, ctx.icons)
    }
}

pub fn frame_compound_layout(
    cnodes: &mut [CNode],
    cedges: &mut [CEdge],
    layout: &CompoundResult,
    title_text: Option<&str>,
    size: f64,
    max_title_w: f64,
    ctx: &RenderContext<'_>,
) -> FramedLayout {
    let pad = ctx.options.padding.unwrap_or(8.0);
    let title = title_label(title_text, ctx.measurer, size, max_title_w);
    let title_height = if title.height > 0.0 { title.height + 12.0 } else { 0.0 };
    let inner = layout.width.max(title.width);
    let ox = pad + (inner - layout.width) / 2.0;
    let oy = pad + title_height;
    shift_layout(cnodes, cedges, ox, oy);
    FramedLayout {
        width: (inner + 2.0 * pad).ceil(),
        height: (layout.height + title_height + 2.0 * pad).ceil(),
        pad,
        title,
    }
}

pub fn collect_crossings(cnodes: &[CNode], cedges: &[CEdge]) -> Crossings {
    let mut crossings: Crossings = HashMap::new();
    if cnodes.iter().any(|c| c.is_group) {
        for e in cedges {
            mark_crossings(&mut crossings, &e.route);
        }
    }
    crossings
}

pub fn push_cluster_fill(fills: &mut Vec<Fill>, c: &CNode, shape_style: &str) {
    if paints(shape_style) {
        fills.push(Fill {
            bounds: [c.x - c.w / 2.0, c.y - c.h / 2.0, c.x + c.w / 2.0, c.y + c.h / 2.0],
            shape: shape_style.to_string(),
        });
    }
}

pub fn strip_default_classes(css_classes: &str) -> String {
    let trimmed = css_classes
        .strip_prefix("default ")
        .or_else(|| css_classes.strip_prefix("default"))
        .unwrap_or(css_classes);
    class_names(trimmed)
}

pub fn filter_flow_edge_classes(classes: &str) -> String {
    let filtered: String = classes
        .split_ascii_whitespace()
        .filter(|c| !matches!(*c, "edge-thickness-normal" | "edge-pattern-solid" | "flowchart-link"))
        .collect::<Vec<_>>()
        .join(" ");
    class_names(&filtered)
}

pub fn resolve_edge_style(compiled: &[String], inline: &[String]) -> Option<ResolvedStyle> {
    if inline.is_empty() && compiled.is_empty() {
        return None;
    }
    let mut combined = compiled.to_vec();
    combined.extend(inline.iter().cloned());
    Some(resolve_style(&combined))
}

pub struct NodeInteraction<'a> {
    pub id: &'a str,
    pub label: Option<&'a str>,
    pub classes: &'a str,
    pub tooltip: Option<&'a str>,
    pub link: Option<&'a str>,
    pub link_target: Option<&'a str>,
}

/// Applies internal-link text wrapping, `<title>` tooltip, and outer `<a>` link wrapping to a node.
pub fn wrap_node_interactive(inner: &str, mut text: String, info: NodeInteraction<'_>, links: &mut Vec<LinkInfo>, options: &RenderOptions<'_>) -> String {
    let is_internal = info.classes.split_ascii_whitespace().any(|c| c == "internal-link");
    if is_internal
        && let Some(lbl) = info.label
        && !lbl.is_empty()
        && options.links
    {
        let name = decode_entities(lbl);
        text = linked_internal(&text, &name, info.id, links, options);
    }
    let mut body = format!("{inner}{text}");
    if let Some(tip) = info.tooltip
        && !tip.is_empty()
    {
        body = format!("<title>{}</title>{body}", esc_text(tip));
    }
    if let Some(url) = info.link
        && !url.is_empty()
    {
        let target_attr = info.link_target.map_or_else(String::new, |t| format!(r#" target="{}""#, esc(t)));
        body = linked(&body, url, info.id, links, options, &target_attr);
    }
    body
}
