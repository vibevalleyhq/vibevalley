//! XML instrumentation, Papertrails CSS-var theme injection, state binding,
//! step dimming, `usvg` bounding-box extraction, and interactive hover overlay for `VvSvgStage`.

use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::fmt::{self, Write as _};
use std::sync::{Arc, LazyLock};

use nsh_core::prelude::*;
use serde::{Deserialize, Serialize};

use crate::theme::{AdaptiveUi, DIAGRAM_FONT_SANS, UiPalette};

/// Normalized `[0.0, 1.0]` bounding box inside an SVG stage viewport.
#[derive(Debug, Clone, Copy, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct SvgNormRect {
    pub x: f64,
    pub y: f64,
    pub width: f64,
    pub height: f64,
}

impl SvgNormRect {
    pub fn contains(&self, nx: f64, ny: f64) -> bool {
        nx >= self.x && nx <= self.x + self.width && ny >= self.y && ny <= self.y + self.height
    }

    pub fn area(&self) -> f64 {
        self.width.max(0.0) * self.height.max(0.0)
    }
}

/// Interactive node hit entry extracted from `data-node` / `data-node-id`.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct SvgNodeHit {
    pub id: String,
    pub svg_id: String,
    pub group: Option<String>,
    pub steps: Vec<u32>,
    pub any_step: bool,
    pub bounds: SvgNormRect,
}

/// Edge hit entry extracted from `data-edge-from` / `data-edge-to`.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct SvgEdgeHit {
    pub id: String,
    pub from: String,
    pub to: String,
    pub steps: Vec<u32>,
    pub any_step: bool,
    pub bounds: SvgNormRect,
}

/// Normalized hit-testing geometry and walkthrough metadata for a prepared SVG stage.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct SvgHitMap {
    pub width: f64,
    pub height: f64,
    pub nodes: Vec<SvgNodeHit>,
    pub edges: Vec<SvgEdgeHit>,
    pub steps: Vec<u32>,
    pub groups: Vec<String>,
}

impl SvgHitMap {
    /// Finds the best matching visible node at normalized coordinates `(nx, ny)` in `[0.0, 1.0]`.
    pub fn hit_test_node(&self, nx: f64, ny: f64) -> Option<usize> {
        if !(0.0..=1.0).contains(&nx) || !(0.0..=1.0).contains(&ny) {
            return None;
        }
        let mut best: Option<(usize, f64)> = None;
        for (idx, node) in self.nodes.iter().enumerate() {
            if node.bounds.width <= 0.0 || node.bounds.height <= 0.0 {
                continue;
            }
            if node.bounds.contains(nx, ny) {
                let area = node.bounds.area();
                if best.is_none_or(|(_, best_area)| area <= best_area) {
                    best = Some((idx, area));
                }
            }
        }
        best.map(|(idx, _)| idx)
    }
}

/// Prepared Papertrails-themed SVG output with intrinsic dimensions and normalized hit map.
#[derive(Debug, Clone, PartialEq)]
pub struct PreparedSvgStage {
    pub svg: String,
    pub width: f32,
    pub height: f32,
    pub hit_map: SvgHitMap,
}

#[derive(Debug, Clone, Copy)]
struct StagePalette {
    bg: &'static str,
    surface: &'static str,
    ink: &'static str,
    muted: &'static str,
    line: &'static str,
    accent: &'static str,
    accent_soft: &'static str,
    ok: &'static str,
    warn: &'static str,
    water: &'static str,
    berry: &'static str,
}

impl StagePalette {
    const LIGHT: Self = Self {
        bg: "#fcfcfb",
        surface: "#f6f5f3",
        ink: "#1c1917",
        muted: "#5e5852",
        line: "#8a837b",
        accent: "#4d7a2a",
        accent_soft: "#e8f0de",
        ok: "#3b6125",
        warn: "#e5a93c",
        water: "#2c6aa3",
        berry: "#a83a2c",
    };

    const DARK: Self = Self {
        bg: "#151413",
        surface: "#1b1a18",
        ink: "#ecebe8",
        muted: "#a9a49e",
        line: "#5c5750",
        accent: "#7fae4f",
        accent_soft: "#253819",
        ok: "#8dbb5c",
        warn: "#e5a93c",
        water: "#6aa6dc",
        berry: "#e47d6d",
    };

    const fn for_mode(dark: bool) -> Self {
        if dark { Self::DARK } else { Self::LIGHT }
    }

    fn css_style_block(&self) -> String {
        format!(
            "<style type=\"text/css\">svg {{ font-family: {DIAGRAM_FONT_SANS}; --vv-bg: {}; --vv-surface: {}; --vv-ink: {}; --vv-muted: {}; --vv-line: {}; --vv-accent: {}; --vv-accent-soft: {}; --vv-ok: {}; --vv-warn: {}; --vv-water: {}; }}</style>",
            self.bg, self.surface, self.ink, self.muted, self.line, self.accent, self.accent_soft, self.ok, self.warn, self.water
        )
    }

    fn resolve_vars(&self, input: &str) -> String {
        if !input.contains("--vv-") {
            return input.to_owned();
        }
        input
            .replace("var(--vv-accent-soft)", self.accent_soft)
            .replace("var(--vv-surface)", self.surface)
            .replace("var(--vv-accent)", self.accent)
            .replace("var(--vv-muted)", self.muted)
            .replace("var(--vv-water)", self.water)
            .replace("var(--vv-line)", self.line)
            .replace("var(--vv-warn)", self.warn)
            .replace("var(--vv-ink)", self.ink)
            .replace("var(--vv-bg)", self.bg)
            .replace("var(--vv-ok)", self.ok)
    }

    fn resolve_tone<'a>(&self, tone: &'a str) -> Option<&'a str> {
        let trimmed = tone.trim();
        if trimmed.is_empty() {
            return None;
        }
        if trimmed.starts_with('#') || trimmed.starts_with("rgb(") || trimmed.starts_with("hsl(") {
            return Some(trimmed);
        }
        match trimmed.to_ascii_lowercase().as_str() {
            "accent" => Some(self.accent),
            "accent-soft" | "accent_soft" => Some(self.accent_soft),
            "ok" | "good" | "leaf" | "positive" => Some(self.ok),
            "warn" | "warning" | "wheat" => Some(self.warn),
            "bad" | "danger" | "error" | "berry" => Some(self.berry),
            "water" | "info" => Some(self.water),
            "line" | "neutral" => Some(self.line),
            "muted" => Some(self.muted),
            "ink" => Some(self.ink),
            "surface" => Some(self.surface),
            "bg" => Some(self.bg),
            _ => None,
        }
    }
}

struct SvgFontEnv {
    db: Arc<usvg::fontdb::Database>,
    default_family: String,
}

static SVG_FONT_ENV: LazyLock<SvgFontEnv> = LazyLock::new(|| {
    let mut db = usvg::fontdb::Database::new();
    // Load only the first available CJK font plus Helvetica Neue to avoid mapping multiple 20-53 MB `.ttc` packs simultaneously.
    for path in [
        "/System/Library/Fonts/PingFang.ttc",
        "/System/Library/Fonts/Hiragino Sans GB.ttc",
        "/System/Library/Fonts/STHeiti Medium.ttc",
    ] {
        if db.load_font_file(path).is_ok() && !db.is_empty() {
            break;
        }
    }
    let _ = db.load_font_file("/System/Library/Fonts/HelveticaNeue.ttc");
    if db.is_empty() {
        db.load_system_fonts();
    }
    let default_family = ["PingFang SC", "Hiragino Sans GB", "Helvetica Neue", "STHeiti"]
        .into_iter()
        .find(|name| db.faces().any(|f| f.families.iter().any(|(fam, _)| fam == name)))
        .or_else(|| db.faces().next().and_then(|f| f.families.first().map(|(fam, _)| fam.as_str())))
        .unwrap_or("Helvetica Neue")
        .to_owned();
    db.set_sans_serif_family(&default_family);
    SvgFontEnv {
        db: Arc::new(db),
        default_family,
    }
});

struct RawNodeSpec {
    id: String,
    svg_id: String,
    group: Option<String>,
    steps: Vec<u32>,
    any_step: bool,
    visible: bool,
}

struct RawEdgeSpec {
    svg_id: String,
    from: String,
    to: String,
    steps: Vec<u32>,
    any_step: bool,
    visible: bool,
}

struct RewriteCtx {
    palette: StagePalette,
    state: BTreeMap<String, serde_json::Value>,
    active_step: u32,
    seq: usize,
    nodes: Vec<RawNodeSpec>,
    edges: Vec<RawEdgeSpec>,
    steps_seen: BTreeSet<u32>,
    groups_seen: BTreeSet<String>,
}

impl RewriteCtx {
    fn next_svg_id(&mut self, prefix: &str) -> String {
        let id = format!("vv-stage-{prefix}-{}", self.seq);
        self.seq += 1;
        id
    }
}

/// Errors returned when parsing or preparing an interactive SVG stage.
#[derive(Debug, Clone)]
pub enum SvgStageError {
    /// Input SVG markup was empty or whitespace-only.
    EmptyMarkup,
    /// Input SVG XML failed to parse with `roxmltree`.
    InvalidXml(Arc<roxmltree::Error>),
    /// Root XML element was not `<svg>`.
    InvalidRootElement,
    /// Rewritten SVG failed to parse with `usvg`.
    UsvgParse(Arc<usvg::Error>),
}

impl fmt::Display for SvgStageError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptyMarkup => f.write_str("SVG markup is empty"),
            Self::InvalidXml(err) => write!(f, "invalid SVG XML: {err}"),
            Self::InvalidRootElement => f.write_str("root element must be <svg>"),
            Self::UsvgParse(err) => write!(f, "usvg parse error: {err}"),
        }
    }
}

impl std::error::Error for SvgStageError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::InvalidXml(err) => Some(err.as_ref()),
            Self::UsvgParse(err) => Some(err.as_ref()),
            Self::EmptyMarkup | Self::InvalidRootElement => None,
        }
    }
}

impl From<roxmltree::Error> for SvgStageError {
    fn from(err: roxmltree::Error) -> Self {
        Self::InvalidXml(Arc::new(err))
    }
}

impl From<usvg::Error> for SvgStageError {
    fn from(err: usvg::Error) -> Self {
        Self::UsvgParse(Arc::new(err))
    }
}

/// Instruments an SVG document with Papertrails Light/Dark theme tokens, dynamic `state_json`
/// bindings, step dimming (`opacity="0.24"`), and `usvg`-derived normalized hit boxes.
pub fn prepare_svg_stage(svg_markup: &str, state_json: Option<&str>, active_step: Option<u32>, dark: bool) -> Result<PreparedSvgStage, SvgStageError> {
    let state = parse_state_map(state_json);
    prepare_svg_stage_with_state(svg_markup, &state, active_step, dark)
}

/// Instruments an SVG document with Papertrails Light/Dark theme tokens, dynamic `state`
/// bindings, step dimming (`opacity="0.24"`), and `usvg`-derived normalized hit boxes.
pub fn prepare_svg_stage_with_state(
    svg_markup: &str,
    state: &BTreeMap<String, serde_json::Value>,
    active_step: Option<u32>,
    dark: bool,
) -> Result<PreparedSvgStage, SvgStageError> {
    let trimmed = svg_markup.trim();
    if trimmed.is_empty() {
        return Err(SvgStageError::EmptyMarkup);
    }

    let doc = roxmltree::Document::parse(trimmed)?;
    let root = doc.root_element();
    if !root.tag_name().name().eq_ignore_ascii_case("svg") {
        return Err(SvgStageError::InvalidRootElement);
    }

    let mut ctx = RewriteCtx {
        palette: StagePalette::for_mode(dark),
        state: state.clone(),
        active_step: active_step.unwrap_or(0),
        seq: 0,
        nodes: Vec::new(),
        edges: Vec::new(),
        steps_seen: BTreeSet::new(),
        groups_seen: BTreeSet::new(),
    };

    let mut out = String::with_capacity(trimmed.len() + 512);
    write_xml_node(root, &mut ctx, true, &mut out);

    let mut opts = usvg::Options {
        fontdb: SVG_FONT_ENV.db.clone(),
        ..usvg::Options::default()
    };
    opts.font_family = SVG_FONT_ENV.default_family.clone();
    let tree = usvg::Tree::from_str(&out, &opts)?;
    let sz = tree.size();
    let width = sz.width().max(1.0);
    let height = sz.height().max(1.0);

    let mut boxes: HashMap<String, SvgNormRect> = HashMap::new();
    collect_usvg_boxes(tree.root(), f64::from(width), f64::from(height), &mut boxes);

    let nodes = ctx
        .nodes
        .into_iter()
        .filter(|n| n.visible)
        .map(|n| SvgNodeHit {
            bounds: boxes.get(&n.svg_id).copied().unwrap_or_default(),
            id: n.id,
            svg_id: n.svg_id,
            group: n.group,
            steps: n.steps,
            any_step: n.any_step,
        })
        .collect();

    let edges = ctx
        .edges
        .into_iter()
        .filter(|e| e.visible)
        .map(|e| SvgEdgeHit {
            bounds: boxes.get(&e.svg_id).copied().unwrap_or_default(),
            id: e.svg_id,
            from: e.from,
            to: e.to,
            steps: e.steps,
            any_step: e.any_step,
        })
        .collect();

    Ok(PreparedSvgStage {
        svg: out,
        width,
        height,
        hit_map: SvgHitMap {
            width: f64::from(width),
            height: f64::from(height),
            nodes,
            edges,
            steps: ctx.steps_seen.into_iter().collect(),
            groups: ctx.groups_seen.into_iter().collect(),
        },
    })
}

fn parse_state_map(raw: Option<&str>) -> BTreeMap<String, serde_json::Value> {
    let Some(s) = raw.map(str::trim).filter(|s| !s.is_empty()) else {
        return BTreeMap::new();
    };
    serde_json::from_str::<BTreeMap<String, serde_json::Value>>(s).unwrap_or_default()
}

fn collect_usvg_boxes(group: &usvg::Group, stage_w: f64, stage_h: f64, out: &mut HashMap<String, SvgNormRect>) {
    for child in group.children() {
        let id = child.id();
        if !id.is_empty() {
            let stroke_bb = child.abs_stroke_bounding_box();
            let raw_bb = if stroke_bb.width() > 0.0 || stroke_bb.height() > 0.0 {
                stroke_bb
            } else {
                child.abs_bounding_box()
            };
            let norm = normalize_rect(raw_bb, stage_w, stage_h);
            out.entry(id.to_owned()).or_insert(norm);
        }
        if let usvg::Node::Group(sub) = child {
            collect_usvg_boxes(sub, stage_w, stage_h, out);
        }
    }
}

fn normalize_rect(rect: usvg::Rect, stage_w: f64, stage_h: f64) -> SvgNormRect {
    let x0 = (f64::from(rect.left()) / stage_w).clamp(0.0, 1.0);
    let y0 = (f64::from(rect.top()) / stage_h).clamp(0.0, 1.0);
    let x1 = (f64::from(rect.right()) / stage_w).clamp(0.0, 1.0);
    let y1 = (f64::from(rect.bottom()) / stage_h).clamp(0.0, 1.0);
    SvgNormRect {
        x: x0,
        y: y0,
        width: (x1 - x0).max(0.0),
        height: (y1 - y0).max(0.0),
    }
}

fn write_xml_node(node: roxmltree::Node<'_, '_>, ctx: &mut RewriteCtx, is_root: bool, out: &mut String) {
    match node.node_type() {
        roxmltree::NodeType::Element => write_element(node, ctx, is_root, out),
        roxmltree::NodeType::Text => {
            if let Some(txt) = node.text() {
                let substituted = interpolate_template(txt, &ctx.state, false);
                let resolved = ctx.palette.resolve_vars(&substituted);
                write_escaped_text(&resolved, out);
            }
        }
        roxmltree::NodeType::Root | roxmltree::NodeType::Comment | roxmltree::NodeType::PI => {}
    }
}

fn write_element(el: roxmltree::Node<'_, '_>, ctx: &mut RewriteCtx, is_root: bool, out: &mut String) {
    let tag = el.tag_name().name();
    let node_id = attr_non_empty(el, "data-node").or_else(|| attr_non_empty(el, "data-node-id"));
    let edge_from = attr_non_empty(el, "data-edge-from");
    let edge_to = attr_non_empty(el, "data-edge-to");
    let group = attr_non_empty(el, "data-group");
    let raw_step = attr_non_empty(el, "data-step");
    let bind_text = el.attribute("data-bind-text");
    let bind_visible = attr_non_empty(el, "data-bind-visible");
    let bind_stroke = attr_non_empty(el, "data-bind-stroke");

    let (steps, any_step) = parse_step_attr(raw_step);
    for &s in &steps {
        ctx.steps_seen.insert(s);
    }
    if let Some(g) = group {
        ctx.groups_seen.insert(g.to_owned());
    }

    let visible = bind_visible.is_none_or(|expr| eval_visible_binding(expr, &ctx.state));
    let dimmed = ctx.active_step > 0 && raw_step.is_some() && !any_step && !steps.contains(&ctx.active_step);

    let bound_stroke = bind_stroke
        .and_then(|key| ctx.state.get(key))
        .and_then(|v| v.as_str())
        .and_then(|tone| ctx.palette.resolve_tone(tone))
        .map(str::to_owned);

    let needs_id = node_id.is_some() || (edge_from.is_some() && edge_to.is_some());
    let existing_id = attr_non_empty(el, "id");
    let svg_id = if let Some(id) = existing_id {
        id.to_owned()
    } else if needs_id {
        let prefix = if node_id.is_some() { "n" } else { "e" };
        ctx.next_svg_id(prefix)
    } else {
        String::new()
    };

    if let Some(nid) = node_id {
        ctx.nodes.push(RawNodeSpec {
            id: nid.to_owned(),
            svg_id: svg_id.clone(),
            group: group.map(str::to_owned),
            steps: steps.clone(),
            any_step,
            visible,
        });
    }
    if let (Some(from), Some(to)) = (edge_from, edge_to) {
        ctx.edges.push(RawEdgeSpec {
            svg_id: svg_id.clone(),
            from: from.to_owned(),
            to: to.to_owned(),
            steps,
            any_step,
            visible,
        });
    }

    out.push('<');
    out.push_str(tag);

    let mut has_xmlns = false;
    let mut has_font_family = false;
    let mut emitted_id = false;
    let mut emitted_display = false;
    let mut emitted_opacity = false;
    let mut emitted_stroke = false;

    for attr in el.attributes() {
        let name = attr.name();
        if name == "xmlns" {
            has_xmlns = true;
        }
        if name == "font-family" {
            has_font_family = true;
        }
        if name == "id" {
            emitted_id = true;
        }
        if name == "display" && !visible {
            emitted_display = true;
            write_attr("display", "none", out);
            continue;
        }
        if name == "opacity" && dimmed {
            emitted_opacity = true;
            write_attr("opacity", "0.24", out);
            continue;
        }
        if name == "stroke"
            && let Some(stroke_val) = &bound_stroke
        {
            emitted_stroke = true;
            write_attr("stroke", stroke_val, out);
            continue;
        }

        let resolved_val = ctx.palette.resolve_vars(attr.value());
        if attr.namespace() == Some("http://www.w3.org/1999/xlink") {
            let qname = format!("xlink:{name}");
            write_attr(&qname, &resolved_val, out);
        } else {
            write_attr(name, &resolved_val, out);
        }
    }

    if is_root && !has_xmlns {
        write_attr("xmlns", "http://www.w3.org/2000/svg", out);
    }
    if is_root && !has_font_family {
        write_attr("font-family", DIAGRAM_FONT_SANS, out);
    }
    if !svg_id.is_empty() && !emitted_id {
        write_attr("id", &svg_id, out);
    }
    if !visible && !emitted_display {
        write_attr("display", "none", out);
    }
    if dimmed && !emitted_opacity {
        write_attr("opacity", "0.24", out);
    }
    if let Some(stroke_val) = &bound_stroke
        && !emitted_stroke
    {
        write_attr("stroke", stroke_val, out);
    }

    if is_root {
        out.push('>');
        out.push_str(&ctx.palette.css_style_block());
        for child in el.children() {
            write_xml_node(child, ctx, false, out);
        }
        let _ = write!(out, "</{tag}>");
        return;
    }

    if tag.eq_ignore_ascii_case("style") {
        out.push('>');
        for child in el.children() {
            if let Some(raw) = child.text() {
                let sanitized = ctx.palette.resolve_vars(raw).replace(":root", "svg");
                out.push_str(&sanitized);
            }
        }
        let _ = write!(out, "</{tag}>");
        return;
    }

    if let Some(tpl) = bind_text {
        let substituted = interpolate_template(tpl, &ctx.state, true);
        out.push('>');
        write_escaped_text(&substituted, out);
        let _ = write!(out, "</{tag}>");
        return;
    }

    if el.first_child().is_none() {
        out.push_str("/>");
    } else {
        out.push('>');
        for child in el.children() {
            write_xml_node(child, ctx, false, out);
        }
        let _ = write!(out, "</{tag}>");
    }
}

fn attr_non_empty<'a>(el: roxmltree::Node<'a, '_>, name: &str) -> Option<&'a str> {
    el.attribute(name).map(str::trim).filter(|v| !v.is_empty())
}

fn parse_step_attr(raw: Option<&str>) -> (Vec<u32>, bool) {
    let Some(s) = raw else {
        return (Vec::new(), true);
    };
    let mut out = Vec::new();
    let mut any = false;
    for part in s.split(',') {
        let p = part.trim();
        if p == "*" {
            any = true;
        } else if let Ok(num) = p.parse::<u32>()
            && !out.contains(&num)
        {
            out.push(num);
        }
    }
    (out, any)
}

fn eval_visible_binding(expr: &str, state: &BTreeMap<String, serde_json::Value>) -> bool {
    let (negated, key) = match expr.trim().strip_prefix('!') {
        Some(rest) => (true, rest.trim()),
        None => (false, expr.trim()),
    };
    let truthy = match state.get(key) {
        Some(serde_json::Value::Null) | None => false,
        Some(serde_json::Value::Bool(b)) => *b,
        Some(serde_json::Value::Number(n)) => n.as_f64().is_some_and(|v| v != 0.0 && v.is_finite()),
        Some(serde_json::Value::String(s)) => !s.is_empty(),
        Some(serde_json::Value::Array(a)) => !a.is_empty(),
        Some(serde_json::Value::Object(o)) => !o.is_empty(),
    };
    if negated { !truthy } else { truthy }
}

fn interpolate_template(input: &str, state: &BTreeMap<String, serde_json::Value>, replace_missing: bool) -> String {
    if !input.contains("{{") {
        return input.to_owned();
    }
    let mut out = String::with_capacity(input.len());
    let mut rest = input;
    while let Some(start) = rest.find("{{") {
        out.push_str(&rest[..start]);
        let after_open = &rest[start + 2..];
        if let Some(end) = after_open.find("}}") {
            let key = after_open[..end].trim();
            if let Some(val) = state.get(key) {
                out.push_str(&format_json_scalar(val));
            } else if !replace_missing {
                out.push_str("{{");
                out.push_str(key);
                out.push_str("}}");
            }
            rest = &after_open[end + 2..];
        } else {
            out.push_str(&rest[start..]);
            rest = "";
        }
    }
    out.push_str(rest);
    out
}

fn format_json_scalar(val: &serde_json::Value) -> String {
    match val {
        serde_json::Value::Null => String::new(),
        serde_json::Value::Bool(b) => b.to_string(),
        serde_json::Value::Number(n) => n.to_string(),
        serde_json::Value::String(s) => s.clone(),
        serde_json::Value::Array(arr) => format!("[{}]", arr.len()),
        serde_json::Value::Object(map) => format!("{{{}}}", map.len()),
    }
}

fn write_attr(name: &str, value: &str, out: &mut String) {
    out.push(' ');
    out.push_str(name);
    out.push_str("=\"");
    for ch in value.chars() {
        match ch {
            '&' => out.push_str("&amp;"),
            '"' => out.push_str("&quot;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            _ => out.push(ch),
        }
    }
    out.push('"');
}

fn write_escaped_text(text: &str, out: &mut String) {
    for ch in text.chars() {
        match ch {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            _ => out.push(ch),
        }
    }
}

/// Renders hover & selection highlight boxes over the SVG stage (`PointerEvents::None`).
pub(crate) fn render_svg_stage_overlay(
    hit_map: &SvgHitMap,
    hovered_idx: Option<usize>,
    selected_idx: Option<usize>,
    layout_w: f32,
    layout_h: f32,
) -> AnyElement {
    let w = layout_w.max(1.0);
    let h = layout_h.max(1.0);
    let palette = UiPalette::for_mode(dark());

    let mut overlay = view()
        .test_id("svg-stage-overlay")
        .pointer_events(PointerEvents::None)
        .absolute()
        .inset_0()
        .overflow_hidden();

    if let Some(sel) = selected_idx.and_then(|i| hit_map.nodes.get(i)) {
        overlay = overlay.child(render_node_box(sel, w, h, palette.accent, 0.14, "svg-stage-selected-node"));
    }
    if let Some(hov_idx) = hovered_idx
        && selected_idx != Some(hov_idx)
        && let Some(hov) = hit_map.nodes.get(hov_idx)
    {
        overlay = overlay.child(render_node_box(hov, w, h, palette.water, 0.12, "svg-stage-hover-node"));
    }

    if let Some(active) = hovered_idx.or(selected_idx).and_then(|i| hit_map.nodes.get(i)) {
        let badge_w = 180.0_f32.min((w - 8.0).max(96.0));
        let badge_h = 26.0_f32;
        let cx = ((active.bounds.x + active.bounds.width * 0.5) as f32) * w;
        let top = (active.bounds.y as f32) * h;
        let bottom = ((active.bounds.y + active.bounds.height) as f32) * h;
        let bx = (cx - badge_w * 0.5).clamp(4.0, (w - badge_w - 4.0).max(4.0));
        let by = if top - badge_h - 6.0 >= 4.0 {
            top - badge_h - 6.0
        } else {
            (bottom + 6.0).clamp(4.0, (h - badge_h - 4.0).max(4.0))
        };
        let label = match &active.group {
            Some(g) => format!("{} ({g})", active.id),
            None => active.id.clone(),
        };
        overlay = overlay.child(
            view()
                .test_id("svg-stage-tooltip")
                .absolute()
                .left(px(bx))
                .top(px(by))
                .max_w(px(badge_w))
                .overflow_hidden()
                .rounded_sm()
                .border_1()
                .border_color(AdaptiveUi::LINE)
                .bg(AdaptiveUi::PAGE)
                .px(px(7.0))
                .py(px(3.0))
                .child(
                    text(label)
                        .font_family(DIAGRAM_FONT_SANS)
                        .font_weight(FontWeight::MEDIUM)
                        .text_size(px(11.0))
                        .text_color(AdaptiveUi::INK)
                        .min_w(px(0.0))
                        .truncate(),
                ),
        );
    }

    overlay.into_element()
}

fn render_node_box(node: &SvgNodeHit, w: f32, h: f32, color: Hsla, bg_opacity: f32, tid: &'static str) -> AnyElement {
    let x = ((node.bounds.x as f32) * w - 2.0).clamp(0.0, w);
    let y = ((node.bounds.y as f32) * h - 2.0).clamp(0.0, h);
    let nw = ((node.bounds.width as f32) * w + 4.0).clamp(8.0, (w - x).max(8.0));
    let nh = ((node.bounds.height as f32) * h + 4.0).clamp(8.0, (h - y).max(8.0));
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
