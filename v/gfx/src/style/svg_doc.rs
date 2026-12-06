//! Parsed SVG document tree, CSS cascade, gradients, clip paths, and geometry/bounds.
//!
//! Floating-point arithmetic avoids `.mul_add()` so geometry and bounding boxes remain bit-exact.

use std::collections::{BTreeMap, HashMap};
use std::rc::Rc;

use crate::style::css::{Color, read_color, trim_swift_whitespaces};
use crate::style::svg::{PATH_VERB_CLOSE, PATH_VERB_CUBIC, PATH_VERB_LINE, PATH_VERB_MOVE, PATH_VERB_QUAD, numbers, parse_path_data};
use crate::style::svg_source::{CssRule, RawSvgNode, SVG_PRESENTATION_PROPERTIES, parse_svg_xml, parse_transform};

pub const MAX_DIMENSION: f64 = 16384.0;
const IDENTITY_TRANSFORM: [f64; 6] = [1.0, 0.0, 0.0, 1.0, 0.0, 0.0];
/// CoreGraphics bezier handle ratio `4 * (sqrt(2) - 1) / 3` rounded to 10 digits.
const CG_KAPPA: f64 = 0.5522847498;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum LineCap {
    Butt = 0,
    Round = 1,
    Square = 2,
}

impl LineCap {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Butt => "butt",
            Self::Round => "round",
            Self::Square => "square",
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum LineJoin {
    Miter = 0,
    Round = 1,
    Bevel = 2,
}

impl LineJoin {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Miter => "miter",
            Self::Round => "round",
            Self::Bevel => "bevel",
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum GradientKind {
    Linear = 0,
    Radial = 1,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum GradientSpread {
    Pad = 0,
    Reflect = 1,
    Repeat = 2,
}

#[derive(Clone, Debug, PartialEq)]
pub struct GradientStop {
    pub offset: f64,
    pub color: Color,
}

#[derive(Clone, Debug, PartialEq)]
pub struct SvgGradient {
    pub kind: GradientKind,
    pub id: String,
    pub bounding_box: bool,
    pub transform: [f64; 6],
    pub spread: GradientSpread,
    pub stops: Vec<GradientStop>,
    pub x1: f64,
    pub y1: f64,
    pub x2: f64,
    pub y2: f64,
    pub cx: f64,
    pub cy: f64,
    pub r: f64,
    pub fx: Option<f64>,
    pub fy: Option<f64>,
}

impl SvgGradient {
    fn new(kind: GradientKind, id: String) -> Self {
        Self {
            kind,
            id,
            bounding_box: true,
            transform: IDENTITY_TRANSFORM,
            spread: GradientSpread::Pad,
            stops: Vec::new(),
            x1: 0.0,
            y1: 0.0,
            x2: 1.0,
            y2: 0.0,
            cx: 0.5,
            cy: 0.5,
            r: 0.5,
            fx: None,
            fy: None,
        }
    }
}

#[derive(Clone, Debug, PartialEq)]
pub enum SvgPaint {
    None,
    Color(Color),
    Gradient(Rc<SvgGradient>),
}

#[derive(Clone, Debug, PartialEq)]
pub struct SvgStyle {
    pub fill: SvgPaint,
    pub fill_opacity: f64,
    pub even_odd: bool,
    pub stroke: SvgPaint,
    pub stroke_opacity: f64,
    pub stroke_width: f64,
    pub line_cap: LineCap,
    pub line_join: LineJoin,
    pub miter_limit: f64,
    pub dashes: Vec<f64>,
    pub dash_offset: f64,
    pub color: Color,
    pub font_size: f64,
    pub font_family: String,
    pub font_weight: i32,
    pub text_anchor: String,
    pub visible: bool,
    pub opacity: f64,
    pub display: bool,
    pub fill_text: Option<String>,
    pub stroke_text: Option<String>,
}

impl Default for SvgStyle {
    fn default() -> Self {
        Self {
            fill: SvgPaint::Color(Color::BLACK),
            fill_opacity: 1.0,
            even_odd: false,
            stroke: SvgPaint::None,
            stroke_opacity: 1.0,
            stroke_width: 1.0,
            line_cap: LineCap::Butt,
            line_join: LineJoin::Miter,
            miter_limit: 4.0,
            dashes: Vec::new(),
            dash_offset: 0.0,
            color: Color::BLACK,
            font_size: 16.0,
            font_family: "serif".to_string(),
            font_weight: 400,
            text_anchor: "start".to_string(),
            visible: true,
            opacity: 1.0,
            display: true,
            fill_text: Some("#000000".to_string()),
            stroke_text: None,
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ElementKind {
    Group = 0,
    Path = 1,
    Rect = 2,
    Circle = 3,
    Ellipse = 4,
    Line = 5,
    Polyline = 6,
    Polygon = 7,
    Text = 8,
}

impl ElementKind {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Group => "group",
            Self::Path => "path",
            Self::Rect => "rect",
            Self::Circle => "circle",
            Self::Ellipse => "ellipse",
            Self::Line => "line",
            Self::Polyline => "polyline",
            Self::Polygon => "polygon",
            Self::Text => "text",
        }
    }

    fn from_tag(tag: &str) -> Option<Self> {
        match tag {
            "path" => Some(Self::Path),
            "rect" => Some(Self::Rect),
            "circle" => Some(Self::Circle),
            "ellipse" => Some(Self::Ellipse),
            "line" => Some(Self::Line),
            "polyline" => Some(Self::Polyline),
            "polygon" => Some(Self::Polygon),
            _ => None,
        }
    }
}

#[derive(Clone, Debug, PartialEq)]
pub struct SvgClip {
    pub path_ops: Vec<f64>,
    pub even_odd: bool,
}

#[derive(Clone, Debug, PartialEq)]
pub struct SvgElement {
    pub kind: ElementKind,
    pub tag: String,
    pub id: String,
    pub attributes: BTreeMap<String, String>,
    pub style: SvgStyle,
    pub transform: [f64; 6],
    pub ctm: [f64; 6],
    /// Outline in the element's own coordinates (`None` for groups and empty text).
    pub geometry_ops: Option<Vec<f64>>,
    pub children: Vec<SvgElement>,
    /// Clip path in the document's user space, and its fill rule.
    pub clip: Option<SvgClip>,
    pub text: String,
    pub bounds: Option<[f64; 4]>,
}

impl SvgElement {
    /// Outline in the document's user space (`geometry_ops` transformed by `ctm`).
    pub fn outline_ops(&self) -> Option<Vec<f64>> {
        self.geometry_ops.as_ref().map(|ops| transform_ops(ops, self.ctm))
    }

    fn compute_bounds(&self) -> Option<[f64; 4]> {
        if let Some(outline) = self.outline_ops() {
            return path_bounds(&outline);
        }
        let mut union_rect: Option<[f64; 4]> = None;
        for ch in &self.children {
            if let Some(cb) = ch.bounds {
                union_rect = Some(match union_rect {
                    None => cb,
                    Some(u) => rect_union(u, cb),
                });
            }
        }
        union_rect
    }
}

#[derive(Clone, Debug)]
pub struct SvgDocument {
    pub width: f64,
    pub height: f64,
    pub view_box: [f64; 4],
    pub view_transform: [f64; 6],
    pub root: SvgElement,
    pub warnings: Vec<String>,
}

/// Request passed to the `<text>` CoreText glyph outline callback.
pub struct TextOutlineRequest<'a> {
    pub text: &'a str,
    pub font_family: &'a str,
    pub font_size: f64,
    pub font_weight: i32,
    pub text_anchor: &'a str,
    pub x: f64,
    pub y: f64,
}

struct ParserState<'a> {
    view_box: [f64; 4],
    by_id: HashMap<String, &'a RawSvgNode>,
    gradients: HashMap<String, Rc<SvgGradient>>,
    rules: Vec<CssRule>,
    warnings: Vec<String>,
    text_outline: &'a mut dyn FnMut(TextOutlineRequest<'_>) -> Option<Vec<f64>>,
}

const SKIPPED_TAGS: &[&str] = &[
    "defs",
    "clipPath",
    "mask",
    "symbol",
    "style",
    "title",
    "desc",
    "metadata",
    "linearGradient",
    "radialGradient",
    "pattern",
    "filter",
    "marker",
];

impl SvgDocument {
    /// Parses raw SVG XML bytes into an `SvgDocument`.
    /// `text_outline` is called only for non-empty `<text>` elements to obtain glyph path ops.
    pub fn parse<F>(data: &[u8], mut text_outline: F) -> Result<Self, String>
    where
        F: FnMut(TextOutlineRequest<'_>) -> Option<Vec<f64>>,
    {
        let top = parse_svg_xml(data)?;
        if top.name != "svg" {
            return Err(format!("svg: the document's root is <{}>, not <svg>", top.name));
        }

        let vb_nums = attr_of(&top, "viewBox").map(numbers).unwrap_or_default();
        let box_opt = if vb_nums.len() == 4 {
            Some([vb_nums[0], vb_nums[1], vb_nums[2], vb_nums[3]])
        } else {
            None
        };

        let px = |s: Option<&str>| -> Option<f64> {
            let s = s?;
            if s.ends_with('%') {
                return None;
            }
            let cleaned = s.replace("px", "");
            trim_swift_whitespaces(&cleaned).parse::<f64>().ok()
        };

        let mut w = px(attr_of(&top, "width")).or_else(|| box_opt.map(|b| b[2])).unwrap_or(300.0);
        let mut h = px(attr_of(&top, "height")).or_else(|| box_opt.map(|b| b[3])).unwrap_or(150.0);
        if !w.is_finite() || !h.is_finite() || w <= 0.0 || h <= 0.0 || w > MAX_DIMENSION || h > MAX_DIMENSION {
            w = 300.0;
            h = 150.0;
        }
        let view_box = box_opt.unwrap_or([0.0, 0.0, w, h]);
        let par = attr_of(&top, "preserveAspectRatio").unwrap_or("xMidYMid meet");
        let view_transform = fit(view_box, w, h, par);

        let mut by_id = HashMap::new();
        let mut sheets = Vec::new();
        scan_raw(&top, &mut by_id, &mut sheets);
        let rules: Vec<CssRule> = sheets.iter().flat_map(|s| CssRule::parse(s)).collect();

        let mut state = ParserState {
            view_box,
            by_id,
            gradients: HashMap::new(),
            rules,
            warnings: Vec::new(),
            text_outline: &mut text_outline,
        };

        let root_style = state.compute_style(&top, &SvgStyle::default());
        let children = state.build_children(&top.children, &root_style, IDENTITY_TRANSFORM, 0);
        let mut root = SvgElement {
            kind: ElementKind::Group,
            tag: "svg".to_string(),
            id: attr_of(&top, "id").unwrap_or("").to_string(),
            attributes: attrs_map(&top),
            style: root_style,
            transform: IDENTITY_TRANSFORM,
            ctm: IDENTITY_TRANSFORM,
            geometry_ops: None,
            children,
            clip: None,
            text: String::new(),
            bounds: None,
        };
        root.bounds = root.compute_bounds();

        Ok(Self {
            width: w,
            height: h,
            view_box,
            view_transform,
            root,
            warnings: state.warnings,
        })
    }
}

fn fit(vb: [f64; 4], w: f64, h: f64, par: &str) -> [f64; 6] {
    if !(vb[0].is_finite() && vb[1].is_finite() && vb[2].is_finite() && vb[3].is_finite() && vb[2] > 0.0 && vb[3] > 0.0) {
        return IDENTITY_TRANSFORM;
    }
    let parts: Vec<&str> = par.split(' ').filter(|s| !s.is_empty()).collect();
    let align = parts.first().copied().unwrap_or("xMidYMid");
    let mut sx = w / vb[2];
    let mut sy = h / vb[3];
    if align != "none" {
        let s = if parts.contains(&"slice") { sx.max(sy) } else { sx.min(sy) };
        sx = s;
        sy = s;
    }
    let mut tx = -vb[0] * sx;
    let mut ty = -vb[1] * sy;
    if align != "none" {
        let fx = if align.contains("xMid") {
            0.5
        } else if align.contains("xMax") {
            1.0
        } else {
            0.0
        };
        let fy = if align.contains("YMid") {
            0.5
        } else if align.contains("YMax") {
            1.0
        } else {
            0.0
        };
        tx += (w - vb[2] * sx) * fx;
        ty += (h - vb[3] * sy) * fy;
    }
    [sx, 0.0, 0.0, sy, tx, ty]
}

fn scan_raw<'a>(n: &'a RawSvgNode, by_id: &mut HashMap<String, &'a RawSvgNode>, sheets: &mut Vec<String>) {
    if let Some(id) = attr_of(n, "id") {
        by_id.insert(id.to_string(), n);
    }
    if n.name == "style" {
        sheets.push(n.text.clone());
    }
    for ch in &n.children {
        scan_raw(ch, by_id, sheets);
    }
}

fn attr_of<'a>(n: &'a RawSvgNode, key: &str) -> Option<&'a str> {
    n.attributes.iter().find(|(k, _)| k == key).map(|(_, v)| v.as_str())
}

fn attrs_map(n: &RawSvgNode) -> BTreeMap<String, String> {
    let mut m = BTreeMap::new();
    for (k, v) in &n.attributes {
        m.insert(k.clone(), v.clone());
    }
    m
}

fn all_text(n: &RawSvgNode) -> String {
    let mut out = n.text.clone();
    for ch in &n.children {
        out.push_str(&all_text(ch));
    }
    out
}

impl<'a> ParserState<'a> {
    fn build_children(&mut self, children: &[RawSvgNode], parent: &SvgStyle, ctm: [f64; 6], depth: usize) -> Vec<SvgElement> {
        children.iter().filter_map(|c| self.build_node(c, parent, ctm, depth)).collect()
    }

    fn build_node(&mut self, n: &RawSvgNode, parent: &SvgStyle, ctm: [f64; 6], depth: usize) -> Option<SvgElement> {
        if SKIPPED_TAGS.contains(&n.name.as_str()) {
            return None;
        }
        if depth >= 64 {
            self.warnings
                .push("svg: elements nested deeper than 64 (a <use> that refers to itself?) are left out".to_string());
            return None;
        }
        let style = self.compute_style(n, parent);
        let mut local = parse_transform(attr_of(n, "transform").unwrap_or(""));
        let id = attr_of(n, "id").unwrap_or("").to_string();
        let id_suffix = if id.is_empty() { String::new() } else { format!(" id=\"{id}\"") };

        match n.name.as_str() {
            "g" | "a" | "switch" | "svg" => {
                if n.name == "svg" {
                    local = concat_affine(local, self.nested_viewport(n));
                }
                let m = concat_affine(local, ctm);
                let children = self.build_children(&n.children, &style, m, depth + 1);
                let clip = self.clip(n, m, depth + 1);
                let mut e = SvgElement {
                    kind: ElementKind::Group,
                    tag: n.name.clone(),
                    id,
                    attributes: attrs_map(n),
                    style,
                    transform: local,
                    ctm: m,
                    geometry_ops: None,
                    children,
                    clip,
                    text: String::new(),
                    bounds: None,
                };
                e.bounds = e.compute_bounds();
                Some(e)
            }
            "use" => {
                let raw_ref = attr_of(n, "href").or_else(|| attr_of(n, "xlink:href")).unwrap_or("");
                let ref_str = trim_swift_whitespaces(raw_ref);
                let Some(target_id) = ref_str.strip_prefix('#') else {
                    self.warnings
                        .push(format!("svg: <use{id_suffix}> refers to {ref_str}, which the document lacks"));
                    return None;
                };
                let Some(&target) = self.by_id.get(target_id) else {
                    self.warnings
                        .push(format!("svg: <use{id_suffix}> refers to {ref_str}, which the document lacks"));
                    return None;
                };
                let at = [1.0, 0.0, 0.0, 1.0, self.length(n, "x", 0.0), self.length(n, "y", 0.0)];
                let own_transform = concat_affine(at, local);
                let m = concat_affine(own_transform, ctm);
                let children = if target.name == "symbol" {
                    self.build_children(&target.children, &style, m, depth + 1)
                } else {
                    self.build_node(target, &style, m, depth + 1).into_iter().collect()
                };
                let clip = self.clip(n, m, depth + 1);
                let mut e = SvgElement {
                    kind: ElementKind::Group,
                    tag: "use".to_string(),
                    id,
                    attributes: attrs_map(n),
                    style,
                    transform: own_transform,
                    ctm: m,
                    geometry_ops: None,
                    children,
                    clip,
                    text: String::new(),
                    bounds: None,
                };
                e.bounds = e.compute_bounds();
                Some(e)
            }
            "path" | "rect" | "circle" | "ellipse" | "line" | "polyline" | "polygon" => {
                let m = concat_affine(local, ctm);
                let geom = self.geometry(n);
                let clip = self.clip(n, m, depth + 1);
                let mut e = SvgElement {
                    kind: ElementKind::from_tag(&n.name).unwrap(),
                    tag: n.name.clone(),
                    id,
                    attributes: attrs_map(n),
                    style,
                    transform: local,
                    ctm: m,
                    geometry_ops: Some(geom),
                    children: Vec::new(),
                    clip,
                    text: String::new(),
                    bounds: None,
                };
                e.bounds = e.compute_bounds();
                Some(e)
            }
            "text" => {
                let m = concat_affine(local, ctm);
                let text = trim_swift_whitespaces(&all_text(n)).to_string();
                if n.children.iter().any(|c| c.name == "tspan" || c.name == "textPath") {
                    self.warnings.push(format!("svg: <text{id_suffix}>'s tspans are drawn as one run of its text"));
                }
                let text_ops = if text.is_empty() {
                    None
                } else {
                    let x = attr_of(n, "x").and_then(|s| numbers(s).into_iter().next()).unwrap_or(0.0);
                    let y = attr_of(n, "y").and_then(|s| numbers(s).into_iter().next()).unwrap_or(0.0);
                    (self.text_outline)(TextOutlineRequest {
                        text: &text,
                        font_family: &style.font_family,
                        font_size: style.font_size,
                        font_weight: style.font_weight,
                        text_anchor: &style.text_anchor,
                        x,
                        y,
                    })
                };
                let mut e = SvgElement {
                    kind: ElementKind::Text,
                    tag: "text".to_string(),
                    id,
                    attributes: attrs_map(n),
                    style,
                    transform: local,
                    ctm: m,
                    geometry_ops: text_ops,
                    children: Vec::new(),
                    clip: None,
                    text,
                    bounds: None,
                };
                e.bounds = e.compute_bounds();
                Some(e)
            }
            other => {
                self.warnings.push(format!("svg: <{other}{id_suffix}> is not drawn"));
                None
            }
        }
    }

    fn nested_viewport(&self, n: &RawSvgNode) -> [f64; 6] {
        let at = [1.0, 0.0, 0.0, 1.0, self.length(n, "x", 0.0), self.length(n, "y", 0.0)];
        let vb = attr_of(n, "viewBox").map(numbers).unwrap_or_default();
        let Ok(w) = attr_of(n, "width").unwrap_or("").parse::<f64>() else {
            return at;
        };
        let Ok(h) = attr_of(n, "height").unwrap_or("").parse::<f64>() else {
            return at;
        };
        if vb.len() != 4 {
            return at;
        }
        let fitted = fit([vb[0], vb[1], vb[2], vb[3]], w, h, attr_of(n, "preserveAspectRatio").unwrap_or(""));
        concat_affine(fitted, at)
    }

    fn length(&self, n: &RawSvgNode, name: &str, fallback: f64) -> f64 {
        let Some(raw) = attr_of(n, name) else {
            return fallback;
        };
        let s = trim_swift_whitespaces(raw);
        if s.is_empty() {
            return fallback;
        }
        if let Some(prefix) = s.strip_suffix('%') {
            let v = prefix.parse::<f64>().unwrap_or(0.0);
            let base = if matches!(name, "x" | "width" | "cx" | "x1" | "x2" | "rx") {
                self.view_box[2]
            } else if matches!(name, "y" | "height" | "cy" | "y1" | "y2" | "ry") {
                self.view_box[3]
            } else {
                ((self.view_box[2] * self.view_box[2] + self.view_box[3] * self.view_box[3]) / 2.0).sqrt()
            };
            return v / 100.0 * base;
        }
        for unit in ["px", "pt", "em"] {
            if let Some(prefix) = s.strip_suffix(unit) {
                let v = prefix.parse::<f64>().unwrap_or(fallback);
                return match unit {
                    "pt" => v * 4.0 / 3.0,
                    "em" => v * 16.0,
                    _ => v,
                };
            }
        }
        s.parse::<f64>().unwrap_or(fallback)
    }

    fn geometry(&self, n: &RawSvgNode) -> Vec<f64> {
        let mut ops = Vec::new();
        match n.name.as_str() {
            "path" => {
                return parse_path_data(attr_of(n, "d").unwrap_or(""));
            }
            "rect" => {
                let x = self.length(n, "x", 0.0);
                let y = self.length(n, "y", 0.0);
                let w = self.length(n, "width", 0.0);
                let h = self.length(n, "height", 0.0);
                if w > 0.0 && h > 0.0 {
                    let mut rx = if attr_of(n, "rx").is_some() { self.length(n, "rx", 0.0) } else { -1.0 };
                    let mut ry = if attr_of(n, "ry").is_some() { self.length(n, "ry", 0.0) } else { -1.0 };
                    if rx < 0.0 {
                        rx = ry.max(0.0);
                    }
                    if ry < 0.0 {
                        ry = rx;
                    }
                    rx = rx.min(w / 2.0);
                    ry = ry.min(h / 2.0);
                    if rx > 0.0 && ry > 0.0 {
                        emit_rounded_rect(&mut ops, x, y, w, h, rx, ry);
                    } else {
                        emit_rect(&mut ops, x, y, w, h);
                    }
                }
            }
            "circle" => {
                let r = self.length(n, "r", 0.0);
                if r > 0.0 {
                    let cx = self.length(n, "cx", 0.0);
                    let cy = self.length(n, "cy", 0.0);
                    emit_ellipse(&mut ops, cx, cy, r, r);
                }
            }
            "ellipse" => {
                let rx = self.length(n, "rx", 0.0);
                let ry = self.length(n, "ry", 0.0);
                if rx > 0.0 && ry > 0.0 {
                    let cx = self.length(n, "cx", 0.0);
                    let cy = self.length(n, "cy", 0.0);
                    emit_ellipse(&mut ops, cx, cy, rx, ry);
                }
            }
            "line" => {
                let x1 = self.length(n, "x1", 0.0);
                let y1 = self.length(n, "y1", 0.0);
                let x2 = self.length(n, "x2", 0.0);
                let y2 = self.length(n, "y2", 0.0);
                ops.extend_from_slice(&[PATH_VERB_MOVE, x1, y1, PATH_VERB_LINE, x2, y2]);
            }
            "polyline" | "polygon" => {
                let v = numbers(attr_of(n, "points").unwrap_or(""));
                let mut i = 0;
                while i + 1 < v.len() {
                    let verb = if i == 0 { PATH_VERB_MOVE } else { PATH_VERB_LINE };
                    ops.extend_from_slice(&[verb, v[i], v[i + 1]]);
                    i += 2;
                }
                if n.name == "polygon" && v.len() >= 4 {
                    ops.push(PATH_VERB_CLOSE);
                }
            }
            _ => {}
        }
        ops
    }

    fn clip(&mut self, n: &RawSvgNode, ctm: [f64; 6], depth: usize) -> Option<SvgClip> {
        let decl = self.declared(n);
        let ref_id = url_ref(decl.get("clip-path").map(String::as_str))?;
        let Some(&c) = self.by_id.get(&ref_id) else {
            self.warnings.push(format!("svg: clip-path url(#{ref_id}) names no <clipPath>"));
            return None;
        };
        if c.name != "clipPath" {
            self.warnings.push(format!("svg: clip-path url(#{ref_id}) names no <clipPath>"));
            return None;
        }
        let units = attr_of(c, "clipPathUnits").unwrap_or("userSpaceOnUse");
        let own = parse_transform(attr_of(c, "transform").unwrap_or(""));
        let mut out_ops = Vec::new();
        let mut even_odd = false;
        let default_style = SvgStyle::default();
        for child in &c.children {
            let Some(e) = self.build_node(child, &default_style, IDENTITY_TRANSFORM, depth) else {
                continue;
            };
            let Some(g) = e.outline_ops() else {
                continue;
            };
            if self.declared(child).get("clip-rule").map(String::as_str) == Some("evenodd") {
                even_odd = true;
            }
            out_ops.extend_from_slice(&g);
        }
        let m = concat_affine(own, ctm);
        if units == "objectBoundingBox" {
            self.warnings
                .push(format!("svg: clipPath #{ref_id} in objectBoundingBox units is taken as userSpaceOnUse"));
        }
        Some(SvgClip {
            path_ops: transform_ops(&out_ops, m),
            even_odd,
        })
    }

    fn declared(&self, n: &RawSvgNode) -> HashMap<String, String> {
        let mut d = HashMap::new();
        for (k, v) in &n.attributes {
            if SVG_PRESENTATION_PROPERTIES.contains(&k.as_str()) {
                d.insert(k.clone(), v.clone());
            }
        }
        let node_id = attr_of(n, "id");
        let node_class = attr_of(n, "class");
        let mut matched: Vec<&CssRule> = self.rules.iter().filter(|r| r.matches(&n.name, node_id, node_class)).collect();
        matched.sort_by_key(|r| r.specificity);
        for rule in matched {
            for (k, v) in &rule.declarations {
                d.insert(k.clone(), v.clone());
            }
        }
        if let Some(s) = attr_of(n, "style") {
            for (k, v) in CssRule::declarations(s) {
                d.insert(k, v);
            }
        }
        d
    }

    fn compute_style(&mut self, n: &RawSvgNode, parent: &SvgStyle) -> SvgStyle {
        let mut s = parent.clone();
        s.opacity = 1.0;
        s.display = true;
        let d = self.declared(n);

        if let Some(v) = d.get("color")
            && v != "inherit"
            && let Ok(c) = read_color(v)
        {
            s.color = c;
        }
        if let Some(v) = d.get("fill")
            && v != "inherit"
        {
            s.fill = self.paint(v, s.color, "fill");
            s.fill_text = if v == "none" { None } else { Some(v.clone()) };
        }
        if let Some(v) = d.get("stroke")
            && v != "inherit"
        {
            s.stroke = self.paint(v, s.color, "stroke");
            s.stroke_text = if v == "none" { None } else { Some(v.clone()) };
        }
        if let Some(v) = d.get("fill-opacity").and_then(|s| fraction(s)) {
            s.fill_opacity = v;
        }
        if let Some(v) = d.get("stroke-opacity").and_then(|s| fraction(s)) {
            s.stroke_opacity = v;
        }
        if let Some(v) = d.get("opacity").and_then(|s| fraction(s)) {
            s.opacity = v;
        }
        if let Some(v) = d.get("fill-rule") {
            s.even_odd = v == "evenodd";
        }
        if let Some(v) = d.get("stroke-width").and_then(|s| px_number(s)) {
            s.stroke_width = v.max(0.0);
        }
        if let Some(v) = d.get("stroke-linecap") {
            s.line_cap = match v.as_str() {
                "round" => LineCap::Round,
                "square" => LineCap::Square,
                _ => LineCap::Butt,
            };
        }
        if let Some(v) = d.get("stroke-linejoin") {
            s.line_join = match v.as_str() {
                "round" => LineJoin::Round,
                "bevel" => LineJoin::Bevel,
                _ => LineJoin::Miter,
            };
        }
        if let Some(v) = d.get("stroke-miterlimit").and_then(|s| s.parse::<f64>().ok()) {
            s.miter_limit = v;
        }
        if let Some(v) = d.get("stroke-dasharray") {
            let mut a = if v == "none" { Vec::new() } else { numbers(v) };
            if a.len() % 2 == 1 {
                let copy = a.clone();
                a.extend(copy);
            }
            s.dashes = a;
        }
        if let Some(v) = d.get("stroke-dashoffset").and_then(|s| px_number(s)) {
            s.dash_offset = v;
        }
        if let Some(v) = d.get("font-size").and_then(|s| px_number(s)) {
            s.font_size = v;
        }
        if let Some(v) = d.get("font-family") {
            s.font_family = v.clone();
        }
        if let Some(v) = d.get("font-weight") {
            s.font_weight = match v.as_str() {
                "bold" => 700,
                "normal" => 400,
                other => other.parse::<i32>().unwrap_or(s.font_weight),
            };
        }
        if let Some(v) = d.get("text-anchor") {
            s.text_anchor = v.clone();
        }
        if let Some(v) = d.get("visibility") {
            s.visible = v == "visible";
        }
        if d.get("display").map(String::as_str) == Some("none") {
            s.display = false;
        }
        s
    }

    fn paint(&mut self, v: &str, current: Color, what: &str) -> SvgPaint {
        let t = trim_swift_whitespaces(v);
        if t == "none" || t == "transparent" {
            return SvgPaint::None;
        }
        if t == "currentColor" {
            return SvgPaint::Color(current);
        }
        if let Some(ref_id) = url_ref(Some(t)) {
            if let Some(g) = self.gradient(&ref_id, 0) {
                return SvgPaint::Gradient(g);
            }
            self.warnings.push(format!("svg: {what} url(#{ref_id}) is no gradient Dolly draws"));
            if let Some(close) = t.find(')')
                && let Ok(c) = read_color(&t[close + 1..])
            {
                return SvgPaint::Color(c);
            }
            return SvgPaint::None;
        }
        if let Ok(c) = read_color(t) {
            return SvgPaint::Color(c);
        }
        self.warnings.push(format!("svg: {what} {t} is no colour"));
        SvgPaint::None
    }

    fn gradient(&mut self, id: &str, depth: usize) -> Option<Rc<SvgGradient>> {
        if let Some(g) = self.gradients.get(id) {
            return Some(Rc::clone(g));
        }
        if depth >= 16 {
            return None;
        }
        let &n = self.by_id.get(id)?;
        if n.name != "linearGradient" && n.name != "radialGradient" {
            return None;
        }
        let kind = if n.name == "linearGradient" {
            GradientKind::Linear
        } else {
            GradientKind::Radial
        };
        let mut g = SvgGradient::new(kind, id.to_string());
        if let Some(href) = attr_of(n, "href").or_else(|| attr_of(n, "xlink:href"))
            && let Some(target_id) = href.strip_prefix('#')
            && let Some(r) = self.gradient(target_id, depth + 1)
        {
            g.bounding_box = r.bounding_box;
            g.transform = r.transform;
            g.spread = r.spread;
            g.stops = r.stops.clone();
            g.x1 = r.x1;
            g.y1 = r.y1;
            g.x2 = r.x2;
            g.y2 = r.y2;
            g.cx = r.cx;
            g.cy = r.cy;
            g.r = r.r;
            g.fx = r.fx;
            g.fy = r.fy;
        }
        if let Some(u) = attr_of(n, "gradientUnits") {
            g.bounding_box = u != "userSpaceOnUse";
        }
        if let Some(t) = attr_of(n, "gradientTransform") {
            g.transform = parse_transform(t);
        }
        if let Some(s) = attr_of(n, "spreadMethod") {
            g.spread = match s {
                "reflect" => GradientSpread::Reflect,
                "repeat" => GradientSpread::Repeat,
                _ => GradientSpread::Pad,
            };
        }
        let coord = |name: &str| -> Option<f64> {
            let s = trim_swift_whitespaces(attr_of(n, name)?);
            if let Some(prefix) = s.strip_suffix('%') {
                return Some(prefix.parse::<f64>().unwrap_or(0.0) / 100.0);
            }
            s.replace("px", "").parse::<f64>().ok()
        };
        if let Some(v) = coord("x1") {
            g.x1 = v;
        }
        if let Some(v) = coord("y1") {
            g.y1 = v;
        }
        if let Some(v) = coord("x2") {
            g.x2 = v;
        }
        if let Some(v) = coord("y2") {
            g.y2 = v;
        }
        if let Some(v) = coord("cx") {
            g.cx = v;
        }
        if let Some(v) = coord("cy") {
            g.cy = v;
        }
        if let Some(v) = coord("r") {
            g.r = v;
        }
        if let Some(v) = coord("fx") {
            g.fx = Some(v);
        }
        if let Some(v) = coord("fy") {
            g.fy = Some(v);
        }

        let stops: Vec<&RawSvgNode> = n.children.iter().filter(|c| c.name == "stop").collect();
        if !stops.is_empty() {
            let mut last = 0.0_f64;
            g.stops = stops
                .into_iter()
                .map(|s| {
                    let d = self.declared(s);
                    let mut off = d
                        .get("offset")
                        .and_then(|v| {
                            let t = trim_swift_whitespaces(v);
                            if let Some(prefix) = t.strip_suffix('%') {
                                prefix.parse::<f64>().ok().map(|x| x / 100.0)
                            } else {
                                t.parse::<f64>().ok()
                            }
                        })
                        .unwrap_or(0.0);
                    off = last.max(off.clamp(0.0, 1.0));
                    last = off;
                    let c = d.get("stop-color").and_then(|v| read_color(v).ok()).unwrap_or(Color::BLACK);
                    let o = d.get("stop-opacity").and_then(|v| fraction(v)).unwrap_or(1.0);
                    GradientStop {
                        offset: off,
                        color: c.with_alpha(o),
                    }
                })
                .collect();
        }
        let rc = Rc::new(g);
        self.gradients.insert(id.to_string(), Rc::clone(&rc));
        Some(rc)
    }
}

fn fraction(v: &str) -> Option<f64> {
    let t = trim_swift_whitespaces(v);
    if let Some(prefix) = t.strip_suffix('%') {
        prefix.parse::<f64>().ok().map(|x| (x / 100.0).clamp(0.0, 1.0))
    } else {
        t.parse::<f64>().ok().map(|x| x.clamp(0.0, 1.0))
    }
}

fn px_number(v: &str) -> Option<f64> {
    let cleaned = trim_swift_whitespaces(v).replace("px", "");
    cleaned.parse::<f64>().ok()
}

fn url_ref(v: Option<&str>) -> Option<String> {
    let t = trim_swift_whitespaces(v?);
    let after = t.strip_prefix("url(")?;
    let close = after.find(')')?;
    let mut inner = after[..close].trim_matches([' ', '\'', '"']);
    if let Some(rest) = inner.strip_prefix('#') {
        inner = rest;
    }
    Some(inner.to_string())
}

// ---- affine & path math (explicit non-FMA arithmetic) ----

#[inline]
pub fn concat_affine(lhs: [f64; 6], rhs: [f64; 6]) -> [f64; 6] {
    [
        lhs[0] * rhs[0] + lhs[1] * rhs[2],
        lhs[0] * rhs[1] + lhs[1] * rhs[3],
        lhs[2] * rhs[0] + lhs[3] * rhs[2],
        lhs[2] * rhs[1] + lhs[3] * rhs[3],
        lhs[4] * rhs[0] + lhs[5] * rhs[2] + rhs[4],
        lhs[4] * rhs[1] + lhs[5] * rhs[3] + rhs[5],
    ]
}

#[inline]
pub fn invert_affine(m: [f64; 6]) -> [f64; 6] {
    let det = m[0] * m[3] - m[1] * m[2];
    if det == 0.0 || !det.is_finite() {
        return m;
    }
    [
        m[3] / det,
        -m[1] / det,
        -m[2] / det,
        m[0] / det,
        (m[2] * m[5] - m[3] * m[4]) / det,
        (m[1] * m[4] - m[0] * m[5]) / det,
    ]
}

#[inline]
fn apply_affine(x: f64, y: f64, m: [f64; 6]) -> (f64, f64) {
    (m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5])
}

/// Applies `m` to every coordinate in a `PATH_VERB_*` op list.
pub fn transform_ops(ops: &[f64], m: [f64; 6]) -> Vec<f64> {
    if m == IDENTITY_TRANSFORM {
        return ops.to_vec();
    }
    let mut out = Vec::with_capacity(ops.len());
    let mut i = 0;
    while i < ops.len() {
        let verb = ops[i];
        if (verb == PATH_VERB_MOVE || verb == PATH_VERB_LINE) && i + 2 < ops.len() {
            let (x, y) = apply_affine(ops[i + 1], ops[i + 2], m);
            out.extend_from_slice(&[verb, x, y]);
            i += 3;
        } else if verb == PATH_VERB_QUAD && i + 4 < ops.len() {
            let (cx, cy) = apply_affine(ops[i + 1], ops[i + 2], m);
            let (x, y) = apply_affine(ops[i + 3], ops[i + 4], m);
            out.extend_from_slice(&[verb, cx, cy, x, y]);
            i += 5;
        } else if verb == PATH_VERB_CUBIC && i + 6 < ops.len() {
            let (c1x, c1y) = apply_affine(ops[i + 1], ops[i + 2], m);
            let (c2x, c2y) = apply_affine(ops[i + 3], ops[i + 4], m);
            let (x, y) = apply_affine(ops[i + 5], ops[i + 6], m);
            out.extend_from_slice(&[verb, c1x, c1y, c2x, c2y, x, y]);
            i += 7;
        } else if verb == PATH_VERB_CLOSE {
            out.push(PATH_VERB_CLOSE);
            i += 1;
        } else {
            break;
        }
    }
    out
}

fn emit_rect(ops: &mut Vec<f64>, x: f64, y: f64, w: f64, h: f64) {
    ops.extend_from_slice(&[
        PATH_VERB_MOVE,
        x,
        y,
        PATH_VERB_LINE,
        x + w,
        y,
        PATH_VERB_LINE,
        x + w,
        y + h,
        PATH_VERB_LINE,
        x,
        y + h,
        PATH_VERB_CLOSE,
    ]);
}

fn emit_rounded_rect(ops: &mut Vec<f64>, x: f64, y: f64, w: f64, h: f64, rx: f64, ry: f64) {
    let kx = rx * CG_KAPPA;
    let ky = ry * CG_KAPPA;
    let x1 = x + w;
    let y1 = y + h;
    ops.extend_from_slice(&[
        PATH_VERB_MOVE,
        x1,
        y + h * 0.5,
        PATH_VERB_LINE,
        x1,
        y1 - ry,
        PATH_VERB_CUBIC,
        x1,
        y1 - ry + ky,
        x1 - rx + kx,
        y1,
        x1 - rx,
        y1,
        PATH_VERB_LINE,
        x + rx,
        y1,
        PATH_VERB_CUBIC,
        x + rx - kx,
        y1,
        x,
        y1 - ry + ky,
        x,
        y1 - ry,
        PATH_VERB_LINE,
        x,
        y + ry,
        PATH_VERB_CUBIC,
        x,
        y + ry - ky,
        x + rx - kx,
        y,
        x + rx,
        y,
        PATH_VERB_LINE,
        x1 - rx,
        y,
        PATH_VERB_CUBIC,
        x1 - rx + kx,
        y,
        x1,
        y + ry - ky,
        x1,
        y + ry,
        PATH_VERB_CLOSE,
    ]);
}

fn emit_ellipse(ops: &mut Vec<f64>, cx: f64, cy: f64, rx: f64, ry: f64) {
    let kx = rx * CG_KAPPA;
    let ky = ry * CG_KAPPA;
    ops.extend_from_slice(&[
        PATH_VERB_MOVE,
        cx + rx,
        cy,
        PATH_VERB_CUBIC,
        cx + rx,
        cy + ky,
        cx + kx,
        cy + ry,
        cx,
        cy + ry,
        PATH_VERB_CUBIC,
        cx - kx,
        cy + ry,
        cx - rx,
        cy + ky,
        cx - rx,
        cy,
        PATH_VERB_CUBIC,
        cx - rx,
        cy - ky,
        cx - kx,
        cy - ry,
        cx,
        cy - ry,
        PATH_VERB_CUBIC,
        cx + kx,
        cy - ry,
        cx + rx,
        cy - ky,
        cx + rx,
        cy,
        PATH_VERB_CLOSE,
    ]);
}

/// Tight bounding box `[min_x, min_y, width, height]` of a `PATH_VERB_*` op list, matching
/// CoreGraphics `CGPath.boundingBoxOfPath` (`None` when empty).
pub fn path_bounds(ops: &[f64]) -> Option<[f64; 4]> {
    let mut min_x = f64::INFINITY;
    let mut min_y = f64::INFINITY;
    let mut max_x = f64::NEG_INFINITY;
    let mut max_y = f64::NEG_INFINITY;
    let mut include = |x: f64, y: f64| {
        if x.is_finite() && y.is_finite() {
            if x < min_x {
                min_x = x;
            }
            if y < min_y {
                min_y = y;
            }
            if x > max_x {
                max_x = x;
            }
            if y > max_y {
                max_y = y;
            }
        }
    };

    let mut cur = (0.0, 0.0);
    let mut start = (0.0, 0.0);
    let mut i = 0;
    while i < ops.len() {
        let verb = ops[i];
        if verb == PATH_VERB_MOVE && i + 2 < ops.len() {
            cur = (ops[i + 1], ops[i + 2]);
            start = cur;
            include(cur.0, cur.1);
            i += 3;
        } else if verb == PATH_VERB_LINE && i + 2 < ops.len() {
            include(cur.0, cur.1);
            cur = (ops[i + 1], ops[i + 2]);
            include(cur.0, cur.1);
            i += 3;
        } else if verb == PATH_VERB_QUAD && i + 4 < ops.len() {
            let (cx, cy, x, y) = (ops[i + 1], ops[i + 2], ops[i + 3], ops[i + 4]);
            include(cur.0, cur.1);
            include(x, y);
            quad_extrema(cur.0, cx, x, &mut |v| include(v, cur.1));
            quad_extrema(cur.1, cy, y, &mut |v| include(cur.0, v));
            cur = (x, y);
            i += 5;
        } else if verb == PATH_VERB_CUBIC && i + 6 < ops.len() {
            let (c1x, c1y, c2x, c2y, x, y) = (ops[i + 1], ops[i + 2], ops[i + 3], ops[i + 4], ops[i + 5], ops[i + 6]);
            include(cur.0, cur.1);
            include(x, y);
            cubic_extrema(cur.0, c1x, c2x, x, &mut |v| include(v, cur.1));
            cubic_extrema(cur.1, c1y, c2y, y, &mut |v| include(cur.0, v));
            cur = (x, y);
            i += 7;
        } else if verb == PATH_VERB_CLOSE {
            cur = start;
            i += 1;
        } else {
            break;
        }
    }

    if min_x.is_finite() && min_y.is_finite() && max_x.is_finite() && max_y.is_finite() {
        Some([min_x, min_y, max_x - min_x, max_y - min_y])
    } else {
        None
    }
}

fn quad_extrema(p0: f64, p1: f64, p2: f64, emit: &mut dyn FnMut(f64)) {
    let denom = p0 - 2.0 * p1 + p2;
    if denom.abs() > 1e-15 {
        let t = (p0 - p1) / denom;
        if t > 0.0 && t < 1.0 {
            let u = 1.0 - t;
            emit(u * u * p0 + 2.0 * u * t * p1 + t * t * p2);
        }
    }
}

fn cubic_extrema(p0: f64, p1: f64, p2: f64, p3: f64, emit: &mut dyn FnMut(f64)) {
    let a = -p0 + 3.0 * p1 - 3.0 * p2 + p3;
    let b = 2.0 * (p0 - 2.0 * p1 + p2);
    let c = p1 - p0;
    let eval = |t: f64| -> f64 {
        let u = 1.0 - t;
        u * u * u * p0 + 3.0 * u * u * t * p1 + 3.0 * u * t * t * p2 + t * t * t * p3
    };
    if a.abs() < 1e-12 {
        if b.abs() > 1e-12 {
            let t = -c / b;
            if t > 0.0 && t < 1.0 {
                emit(eval(t));
            }
        }
        return;
    }
    let disc = b * b - 4.0 * a * c;
    if disc < 0.0 {
        return;
    }
    let sq = disc.sqrt();
    for t in [(-b - sq) / (2.0 * a), (-b + sq) / (2.0 * a)] {
        if t > 0.0 && t < 1.0 {
            emit(eval(t));
        }
    }
}

fn rect_union(a: [f64; 4], b: [f64; 4]) -> [f64; 4] {
    let min_x = a[0].min(b[0]);
    let min_y = a[1].min(b[1]);
    let max_x = (a[0] + a[2]).max(b[0] + b[2]);
    let max_y = (a[1] + a[3]).max(b[1] + b[3]);
    [min_x, min_y, max_x - min_x, max_y - min_y]
}

#[cfg(test)]
mod tests {
    use super::*;

    fn doc(body: &str, root: &str) -> SvgDocument {
        let xml = format!("<svg xmlns=\"http://www.w3.org/2000/svg\" {root}>{body}</svg>");
        SvgDocument::parse(xml.as_bytes(), |_| None).unwrap()
    }

    fn near(a: [f64; 4], b: [f64; 4], eps: f64) -> bool {
        (a[0] - b[0]).abs() < eps && (a[1] - b[1]).abs() < eps && (a[2] - b[2]).abs() < eps && (a[3] - b[3]).abs() < eps
    }

    #[test]
    fn size_and_preserve_aspect_ratio() {
        let a = doc("", "width=\"200\" height=\"80px\" viewBox=\"0 0 100 40\"");
        assert_eq!((a.width, a.height), (200.0, 80.0));
        assert_eq!(a.view_transform, [2.0, 0.0, 0.0, 2.0, 0.0, 0.0]);

        let b = doc("", "width=\"100%\" height=\"100%\" viewBox=\"10 20 300 150\"");
        assert_eq!((b.width, b.height), (300.0, 150.0));
        assert_eq!(b.view_transform, [1.0, 0.0, 0.0, 1.0, -10.0, -20.0]);

        let c = doc("", "width=\"200\" height=\"100\" viewBox=\"0 0 100 100\"");
        assert_eq!(c.view_transform, [1.0, 0.0, 0.0, 1.0, 50.0, 0.0]);

        let bad = SvgDocument::parse(
            b"<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"NaN\" height=\"1e30\"><rect width=\"10\" height=\"10\"/></svg>",
            |_| None,
        )
        .unwrap();
        assert_eq!((bad.width, bad.height), (300.0, 150.0));
    }

    #[test]
    fn nested_transforms_and_bounds() {
        let d = doc(
            "<g transform=\"translate(50 50)\"><g transform=\"rotate(90) scale(2 1)\"><rect x=\"0\" y=\"0\" width=\"10\" height=\"5\"/></g></g>",
            "viewBox=\"0 0 100 100\"",
        );
        let rect = &d.root.children[0].children[0].children[0];
        assert!(near(rect.bounds.unwrap(), [45.0, 50.0, 5.0, 20.0], 1e-6));
    }

    #[test]
    fn style_precedence_and_inheritance() {
        let d = doc(
            "<style>.a { fill: #ff0000 } rect.b { fill: #00ff00 } #c { fill: #0000ff }
             @media (prefers-color-scheme: dark) { .a { fill: #ffffff } }</style>
             <rect fill=\"#111111\" width=\"1\" height=\"1\"/>
             <rect class=\"a\" fill=\"#111111\" width=\"1\" height=\"1\"/>
             <rect class=\"a b\" width=\"1\" height=\"1\"/>
             <rect id=\"c\" class=\"a b\" width=\"1\" height=\"1\"/>
             <rect id=\"c\" class=\"a\" style=\"fill: #123456\" width=\"1\" height=\"1\"/>",
            "viewBox=\"0 0 100 100\"",
        );
        let fills: Vec<_> = d
            .root
            .children
            .iter()
            .map(|e| match &e.style.fill {
                SvgPaint::Color(c) => *c,
                _ => panic!("expected color"),
            })
            .collect();
        assert_eq!(fills[0], read_color("#111111").unwrap());
        assert_eq!(fills[1], read_color("#ff0000").unwrap());
        assert_eq!(fills[2], read_color("#00ff00").unwrap());
        assert_eq!(fills[3], read_color("#0000ff").unwrap());
        assert_eq!(fills[4], read_color("#123456").unwrap());

        let inh = doc(
            "<g fill=\"#ff0000\" stroke=\"#0000ff\" stroke-width=\"3\" opacity=\"0.5\"><circle r=\"1\"/><circle r=\"1\" fill=\"none\"/></g>",
            "viewBox=\"0 0 100 100\"",
        );
        let g = &inh.root.children[0];
        assert_eq!(g.style.opacity, 0.5);
        assert_eq!(g.children[0].style.opacity, 1.0);
        assert_eq!(g.children[0].style.stroke_width, 3.0);
        assert_eq!(g.children[1].style.fill, SvgPaint::None);
    }

    #[test]
    fn use_gradient_href_and_cyclic_clip_warning() {
        let d = doc(
            "<defs><path id=\"s\" d=\"M0 0h4v4h-4z\"/>
             <linearGradient id=\"g1\"><stop offset=\"0\" stop-color=\"#000\"/><stop offset=\"1\" stop-color=\"#fff\"/></linearGradient>
             <linearGradient id=\"g2\" href=\"#g1\" x2=\"0\" y2=\"1\"/></defs>
             <use href=\"#s\" x=\"10\" y=\"20\" fill=\"url(#g2)\"/>",
            "viewBox=\"0 0 100 100\"",
        );
        let u = &d.root.children[0];
        assert!(near(u.bounds.unwrap(), [10.0, 20.0, 4.0, 4.0], 1e-6));
        match &u.children[0].style.fill {
            SvgPaint::Gradient(g) => {
                assert_eq!(g.stops.len(), 2);
                assert_eq!((g.x2, g.y2), (0.0, 1.0));
            }
            _ => panic!("expected gradient"),
        }

        let cyclic = SvgDocument::parse(
            br#"<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64">
              <defs>
                <clipPath id="a"><rect width="10" height="10" clip-path="url(#b)"/></clipPath>
                <clipPath id="b"><rect width="10" height="10" clip-path="url(#a)"/></clipPath>
              </defs>
              <rect width="64" height="64" clip-path="url(#a)"/>
            </svg>"#,
            |_| None,
        )
        .unwrap();
        assert!(!cyclic.warnings.is_empty());
    }

    #[test]
    fn ellipse_and_rounded_rect_bounds_are_tight() {
        let d = doc(
            "<ellipse cx=\"300\" cy=\"310\" rx=\"40\" ry=\"55\"/><rect x=\"-30\" y=\"-30\" width=\"60\" height=\"60\" rx=\"10\"/>",
            "viewBox=\"0 0 400 400\"",
        );
        assert!(near(d.root.children[0].bounds.unwrap(), [260.0, 255.0, 80.0, 110.0], 1e-9));
        assert!(near(d.root.children[1].bounds.unwrap(), [-30.0, -30.0, 60.0, 60.0], 1e-9));
    }
}
