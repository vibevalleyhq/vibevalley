//! Pure 2D + SVG deterministic Dolly scene subset evaluator and poster frame SVG renderer.

use std::fmt::{self, Write as _};

use serde::{Deserialize, Serialize};

const DEFAULT_WIDTH: f64 = 640.0;
const DEFAULT_HEIGHT: f64 = 240.0;
const SYSTEM_FONT_STACK: &str = "PingFang SC, SF Pro Text, sans-serif";

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DollyError {
    EmptySource,
    Unsupported3dOrMetal(String),
    InvalidSpec(String),
    InvalidSvg(String),
}

impl fmt::Display for DollyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptySource => f.write_str("dolly scene source is empty"),
            Self::Unsupported3dOrMetal(tok) => {
                write!(f, "only 2D + SVG subset is supported; 3D/Metal construct `{tok}` is blocked")
            }
            Self::InvalidSpec(msg) => write!(f, "invalid dolly 2D scene spec: {msg}"),
            Self::InvalidSvg(msg) => write!(f, "invalid embedded SVG in dolly scene: {msg}"),
        }
    }
}

impl std::error::Error for DollyError {}

impl vibevalley_kit::core::fault::Reportable for DollyError {
    fn error_class(&self) -> vibevalley_kit::core::fault::ErrorClass {
        vibevalley_kit::core::fault::ErrorClass::InvalidInput
    }
}

impl From<DollyError> for vibevalley_protocol::ApiError {
    fn from(err: DollyError) -> Self {
        Self::new(vibevalley_protocol::BizCode::InvalidInput, err.to_string())
    }
}

#[derive(Debug, Clone, PartialEq)]
pub enum DollySourceKind {
    Json(Box<DollySceneSpec>),
    Script2d { source: String },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum EaseKind {
    #[default]
    Linear,
    EaseInOutCubic,
    EaseOutBack,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Keyframe {
    pub t: f64,
    pub value: f64,
    #[serde(default)]
    pub ease: EaseKind,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct SpringConfig {
    #[serde(default = "default_mass")]
    pub mass: f64,
    #[serde(default = "default_stiffness")]
    pub stiffness: f64,
    #[serde(default = "default_damping")]
    pub damping: f64,
    pub from: f64,
    pub to: f64,
    #[serde(default)]
    pub delay: Option<f64>,
}

fn default_mass() -> f64 {
    1.0
}
fn default_stiffness() -> f64 {
    180.0
}
fn default_damping() -> f64 {
    18.0
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(untagged)]
pub enum AnimNumber {
    Static(f64),
    SpringWrapper { spring: SpringConfig },
    KeyframesWrapper { keyframes: Vec<Keyframe> },
    Timeline(Vec<Keyframe>),
}

impl From<f64> for AnimNumber {
    fn from(v: f64) -> Self {
        Self::Static(v)
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyTrack {
    pub target: String,
    pub property: String,
    #[serde(default)]
    pub keyframes: Option<Vec<Keyframe>>,
    #[serde(default)]
    pub spring: Option<SpringConfig>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyGradientStop {
    pub offset: f64,
    pub color: String,
    #[serde(default)]
    pub opacity: Option<f64>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum DollyGradient {
    LinearGradient {
        id: String,
        #[serde(default)]
        x1: Option<f64>,
        #[serde(default)]
        y1: Option<f64>,
        #[serde(default)]
        x2: Option<f64>,
        #[serde(default)]
        y2: Option<f64>,
        #[serde(default)]
        stops: Vec<DollyGradientStop>,
    },
    RadialGradient {
        id: String,
        #[serde(default)]
        cx: Option<f64>,
        #[serde(default)]
        cy: Option<f64>,
        #[serde(default)]
        r: Option<f64>,
        #[serde(default)]
        fx: Option<f64>,
        #[serde(default)]
        fy: Option<f64>,
        #[serde(default)]
        stops: Vec<DollyGradientStop>,
    },
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(untagged)]
pub enum DollyPaint {
    Color(String),
    Gradient(Box<DollyGradient>),
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyShadow {
    #[serde(default)]
    pub dx: f64,
    #[serde(default = "default_shadow_dy")]
    pub dy: f64,
    #[serde(default = "default_shadow_blur")]
    pub blur: f64,
    #[serde(default = "default_shadow_color")]
    pub color: String,
    #[serde(default)]
    pub opacity: Option<f64>,
}

fn default_shadow_dy() -> f64 {
    4.0
}
fn default_shadow_blur() -> f64 {
    8.0
}
fn default_shadow_color() -> String {
    "rgba(28, 25, 23, 0.16)".to_owned()
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyMask {
    pub id: String,
    #[serde(default)]
    pub children: Vec<DollyNode>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(untagged)]
pub enum DollyClip {
    Flag(bool),
    Rect {
        #[serde(default)]
        x: f64,
        #[serde(default)]
        y: f64,
        width: f64,
        height: f64,
        #[serde(default)]
        radius: Option<f64>,
    },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum FlexDirection {
    #[default]
    Row,
    Column,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum FlexAlign {
    #[default]
    Start,
    Center,
    End,
    Stretch,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum FlexJustify {
    #[default]
    Start,
    Center,
    End,
    #[serde(alias = "space-between")]
    SpaceBetween,
    #[serde(alias = "space-around")]
    SpaceAround,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(untagged)]
pub enum DollyPadding {
    Uniform(f64),
    Pair([f64; 2]),
    Quad([f64; 4]),
    Sides {
        #[serde(default)]
        top: f64,
        #[serde(default)]
        right: f64,
        #[serde(default)]
        bottom: f64,
        #[serde(default)]
        left: f64,
    },
}

impl DollyPadding {
    fn resolve(&self) -> (f64, f64, f64, f64) {
        match self {
            Self::Uniform(v) => (*v, *v, *v, *v),
            Self::Pair([v, h]) => (*v, *h, *v, *h),
            Self::Quad([t, r, b, l]) => (*t, *r, *b, *l),
            Self::Sides { top, right, bottom, left } => (*top, *right, *bottom, *left),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(untagged)]
pub enum Point2D {
    Tuple([f64; 2]),
    XY { x: f64, y: f64 },
}

impl Point2D {
    fn xy(&self) -> (f64, f64) {
        match self {
            Self::Tuple([x, y]) => (*x, *y),
            Self::XY { x, y } => (*x, *y),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TransformCommon {
    #[serde(default)]
    pub id: Option<String>,
    #[serde(default)]
    pub x: Option<AnimNumber>,
    #[serde(default)]
    pub y: Option<AnimNumber>,
    #[serde(default)]
    pub scale: Option<AnimNumber>,
    #[serde(default)]
    pub scale_x: Option<AnimNumber>,
    #[serde(default)]
    pub scale_y: Option<AnimNumber>,
    #[serde(default)]
    pub rotation: Option<AnimNumber>,
    #[serde(default)]
    pub opacity: Option<AnimNumber>,
    #[serde(default)]
    pub clip: Option<DollyClip>,
    #[serde(default)]
    pub mask: Option<String>,
    #[serde(default)]
    pub shadows: Option<Vec<DollyShadow>>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum DollyNode {
    Node {
        #[serde(flatten)]
        common: TransformCommon,
        #[serde(default)]
        width: Option<f64>,
        #[serde(default)]
        height: Option<f64>,
        #[serde(default)]
        children: Vec<DollyNode>,
    },
    Layout {
        #[serde(flatten)]
        common: TransformCommon,
        #[serde(default)]
        width: Option<f64>,
        #[serde(default)]
        height: Option<f64>,
        #[serde(default)]
        direction: FlexDirection,
        #[serde(default)]
        gap: Option<f64>,
        #[serde(default)]
        padding: Option<DollyPadding>,
        #[serde(default)]
        align: FlexAlign,
        #[serde(default)]
        justify: FlexJustify,
        #[serde(default)]
        children: Vec<DollyNode>,
    },
    Rect {
        #[serde(flatten)]
        common: TransformCommon,
        #[serde(default = "default_rect_w")]
        width: f64,
        #[serde(default = "default_rect_h")]
        height: f64,
        #[serde(default, alias = "rx")]
        radius: Option<AnimNumber>,
        #[serde(default)]
        fill: Option<DollyPaint>,
        #[serde(default)]
        stroke: Option<DollyPaint>,
        #[serde(default)]
        stroke_width: Option<AnimNumber>,
        #[serde(default)]
        label: Option<String>,
    },
    Circle {
        #[serde(flatten)]
        common: TransformCommon,
        #[serde(default)]
        cx: Option<AnimNumber>,
        #[serde(default)]
        cy: Option<AnimNumber>,
        #[serde(default = "default_radius", alias = "r")]
        radius: AnimNumber,
        #[serde(default)]
        fill: Option<DollyPaint>,
        #[serde(default)]
        stroke: Option<DollyPaint>,
        #[serde(default)]
        stroke_width: Option<AnimNumber>,
    },
    Line {
        #[serde(flatten)]
        common: TransformCommon,
        #[serde(default)]
        x1: AnimNumberDefZero,
        #[serde(default)]
        y1: AnimNumberDefZero,
        #[serde(default)]
        x2: AnimNumberDefLineX2,
        #[serde(default)]
        y2: AnimNumberDefZero,
        #[serde(default)]
        stroke: Option<DollyPaint>,
        #[serde(default)]
        stroke_width: Option<AnimNumber>,
        #[serde(default)]
        start: Option<AnimNumber>,
        #[serde(default)]
        end: Option<AnimNumber>,
        #[serde(default)]
        line_dash: Option<Vec<f64>>,
    },
    Path {
        #[serde(flatten)]
        common: TransformCommon,
        d: String,
        #[serde(default)]
        fill: Option<DollyPaint>,
        #[serde(default)]
        stroke: Option<DollyPaint>,
        #[serde(default)]
        stroke_width: Option<AnimNumber>,
        #[serde(default)]
        start: Option<AnimNumber>,
        #[serde(default)]
        end: Option<AnimNumber>,
        #[serde(default)]
        line_dash: Option<Vec<f64>>,
    },
    CubicBezier {
        #[serde(flatten)]
        common: TransformCommon,
        p0: Point2D,
        p1: Point2D,
        p2: Point2D,
        p3: Point2D,
        #[serde(default)]
        fill: Option<DollyPaint>,
        #[serde(default)]
        stroke: Option<DollyPaint>,
        #[serde(default)]
        stroke_width: Option<AnimNumber>,
        #[serde(default)]
        start: Option<AnimNumber>,
        #[serde(default)]
        end: Option<AnimNumber>,
        #[serde(default)]
        line_dash: Option<Vec<f64>>,
    },
    Txt {
        #[serde(flatten)]
        common: TransformCommon,
        text: String,
        #[serde(default)]
        font_size: Option<AnimNumber>,
        #[serde(default)]
        font_weight: Option<String>,
        #[serde(default)]
        fill: Option<DollyPaint>,
        #[serde(default)]
        align: Option<String>,
    },
    Img {
        #[serde(flatten)]
        common: TransformCommon,
        src: String,
        #[serde(default = "default_rect_w")]
        width: f64,
        #[serde(default = "default_rect_h")]
        height: f64,
        #[serde(default)]
        radius: Option<f64>,
        #[serde(default)]
        fit: Option<String>,
    },
    Svg {
        #[serde(flatten)]
        common: TransformCommon,
        #[serde(alias = "svg", alias = "src")]
        markup: String,
        #[serde(default)]
        width: Option<f64>,
        #[serde(default)]
        height: Option<f64>,
        #[serde(default)]
        start: Option<AnimNumber>,
        #[serde(default)]
        end: Option<AnimNumber>,
    },
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(transparent)]
pub struct AnimNumberDefZero(pub AnimNumber);

impl Default for AnimNumberDefZero {
    fn default() -> Self {
        Self(AnimNumber::Static(0.0))
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(transparent)]
pub struct AnimNumberDefLineX2(pub AnimNumber);

impl Default for AnimNumberDefLineX2 {
    fn default() -> Self {
        Self(AnimNumber::Static(120.0))
    }
}

fn default_rect_w() -> f64 {
    120.0
}
fn default_rect_h() -> f64 {
    64.0
}
fn default_radius() -> AnimNumber {
    AnimNumber::Static(24.0)
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollySceneSpec {
    #[serde(default)]
    pub version: Option<u32>,
    #[serde(default)]
    pub width: Option<f64>,
    #[serde(default)]
    pub height: Option<f64>,
    #[serde(default)]
    pub duration: Option<f64>,
    #[serde(default)]
    pub background: Option<String>,
    #[serde(default)]
    pub gradients: Option<Vec<DollyGradient>>,
    #[serde(default)]
    pub masks: Option<Vec<DollyMask>>,
    #[serde(default)]
    pub tracks: Option<Vec<DollyTrack>>,
    pub root: DollyNode,
}

/// Pure deterministic evaluation of `t` clamping negative/non-finite inputs to `0.0`.
pub fn use_time(t_secs: f64) -> f64 {
    if t_secs.is_finite() { t_secs.max(0.0) } else { 0.0 }
}

/// Evaluates an easing curve at normalized progress `u` in `[0.0, 1.0]`.
pub fn eval_easing(ease: EaseKind, u: f64) -> f64 {
    let u = if u.is_finite() { u.clamp(0.0, 1.0) } else { 0.0 };
    match ease {
        EaseKind::Linear => u,
        EaseKind::EaseInOutCubic => {
            if u < 0.5 {
                4.0 * u * u * u
            } else {
                1.0 - (-2.0 * u + 2.0).powi(3) / 2.0
            }
        }
        EaseKind::EaseOutBack => {
            let c1 = 1.70158;
            let c3 = c1 + 1.0;
            1.0 + c3 * (u - 1.0).powi(3) + c1 * (u - 1.0).powi(2)
        }
    }
}

/// Analytical damped harmonic spring curve evaluated purely as a function of time `t`.
pub fn eval_spring(spring: &SpringConfig, t_secs: f64) -> f64 {
    let from = if spring.from.is_finite() { spring.from } else { 0.0 };
    let to = if spring.to.is_finite() { spring.to } else { from };
    let t = use_time(t_secs);
    let delay = spring.delay.filter(|d| d.is_finite()).unwrap_or(0.0).max(0.0);
    if t <= delay {
        return from;
    }
    let dt = t - delay;
    let m = if spring.mass.is_finite() { spring.mass.max(0.001) } else { 1.0 };
    let k = if spring.stiffness.is_finite() { spring.stiffness.max(0.001) } else { 180.0 };
    let c = if spring.damping.is_finite() { spring.damping.max(0.0) } else { 18.0 };
    let x0 = from - to;
    if x0.abs() <= 1e-12 {
        return to;
    }
    let omega0 = (k / m).sqrt();
    let zeta = (c / (2.0 * (k * m).sqrt())).min(1e6);
    let displacement = if zeta < 1.0 - 1e-6 {
        let omega_d = omega0 * (1.0 - zeta * zeta).sqrt();
        (-zeta * omega0 * dt).exp() * x0 * ((omega_d * dt).cos() + (zeta * omega0 / omega_d) * (omega_d * dt).sin())
    } else if (zeta - 1.0).abs() <= 1e-6 {
        (-omega0 * dt).exp() * x0 * (1.0 + omega0 * dt)
    } else {
        let s = omega0 * (zeta * zeta - 1.0).sqrt();
        let r1 = -omega0 * zeta + s;
        let r2 = -omega0 * zeta - s;
        let denom = r2 - r1;
        if denom.abs() <= 1e-12 {
            0.0
        } else {
            let c1 = (r2 * x0) / denom;
            let c2 = (-r1 * x0) / denom;
            c1 * (r1 * dt).exp() + c2 * (r2 * dt).exp()
        }
    };
    let out = to + displacement;
    if out.is_finite() { out } else { to }
}

/// Evaluates a keyframe list deterministically at `t_secs`.
pub fn eval_keyframes(keyframes: &[Keyframe], t_secs: f64) -> f64 {
    let mut sorted: Vec<Keyframe> = keyframes.iter().filter(|k| k.t.is_finite() && k.value.is_finite()).cloned().collect();
    if sorted.is_empty() {
        return 0.0;
    }
    sorted.sort_by(|a, b| a.t.total_cmp(&b.t));
    let t = use_time(t_secs);
    if t <= sorted[0].t {
        return sorted[0].value;
    }
    if t >= sorted[sorted.len() - 1].t {
        return sorted[sorted.len() - 1].value;
    }
    for pair in sorted.windows(2) {
        let a = &pair[0];
        let b = &pair[1];
        if t >= a.t && t <= b.t {
            let span = b.t - a.t;
            if span <= 1e-12 {
                return b.value;
            }
            let u = eval_easing(a.ease, (t - a.t) / span);
            return a.value + (b.value - a.value) * u;
        }
    }
    sorted[sorted.len() - 1].value
}

fn eval_anim_number(val: &AnimNumber, t_secs: f64) -> f64 {
    match val {
        AnimNumber::Static(v) => *v,
        AnimNumber::SpringWrapper { spring } => eval_spring(spring, t_secs),
        AnimNumber::KeyframesWrapper { keyframes } => eval_keyframes(keyframes, t_secs),
        AnimNumber::Timeline(keyframes) => eval_keyframes(keyframes, t_secs),
    }
}

/// Detects forbidden 3D or Metal constructs in raw source or JSON specifications.
pub fn detect_unsupported_3d_or_metal(source: &str) -> Option<String> {
    const SUBSTRINGS: &[&str] = &[
        "node3d",
        "camera3d",
        "dolly3d",
        "dolly-3d",
        "dolly-raster",
        "metalshader",
        "metal_shader",
        "postprocess",
        "post_process",
        "videotoolbox",
        "video_toolbox",
        ".metal",
    ];
    let lower = source.to_ascii_lowercase();
    for pat in SUBSTRINGS {
        if lower.contains(pat) {
            return Some((*pat).to_owned());
        }
    }
    for word in ["mesh", "metal", "3d"] {
        if contains_ascii_word(&lower, word) {
            return Some(word.to_owned());
        }
    }
    None
}

fn contains_ascii_word(haystack: &str, word: &str) -> bool {
    let bytes = haystack.as_bytes();
    let wbytes = word.as_bytes();
    if wbytes.is_empty() || bytes.len() < wbytes.len() {
        return false;
    }
    let mut start = 0;
    while let Some(pos) = haystack[start..].find(word) {
        let abs = start + pos;
        let prev_ok = abs == 0 || (!bytes[abs - 1].is_ascii_alphanumeric() && bytes[abs - 1] != b'_');
        let prev_not_hex = !(word == "3d" && abs > 0 && bytes[abs - 1] == b'#');
        let end = abs + wbytes.len();
        let next_ok = end == bytes.len() || (!bytes[end].is_ascii_alphanumeric() && bytes[end] != b'_');
        if prev_ok && prev_not_hex && next_ok {
            return true;
        }
        start = abs + 1;
    }
    false
}

fn check_json_value_3d_or_metal(value: &serde_json::Value) -> Option<String> {
    match value {
        serde_json::Value::Object(map) => {
            for (k, v) in map {
                if let Some(tok) = detect_unsupported_3d_or_metal(k) {
                    return Some(tok);
                }
                if matches!(k.as_str(), "kind" | "type" | "renderer" | "mode" | "engine")
                    && let Some(s) = v.as_str()
                    && let Some(tok) = detect_unsupported_3d_or_metal(s)
                {
                    return Some(tok);
                }
                if let Some(found) = check_json_value_3d_or_metal(v) {
                    return Some(found);
                }
            }
            None
        }
        serde_json::Value::Array(arr) => arr.iter().find_map(check_json_value_3d_or_metal),
        _ => None,
    }
}

/// Validates a Dolly scene source (either JSON `DollySceneSpec` or `@dolly/2d` script), rejecting 3D and Metal.
pub fn validate_dolly_source(source: &str) -> Result<DollySourceKind, DollyError> {
    let trimmed = source.trim();
    if trimmed.is_empty() {
        return Err(DollyError::EmptySource);
    }
    if trimmed.starts_with('{') {
        let raw_json: serde_json::Value = serde_json::from_str(trimmed).map_err(|e| DollyError::InvalidSpec(e.to_string()))?;
        if let Some(tok) = check_json_value_3d_or_metal(&raw_json) {
            return Err(DollyError::Unsupported3dOrMetal(tok));
        }
        let spec: DollySceneSpec = serde_json::from_value(raw_json).map_err(|e| DollyError::InvalidSpec(e.to_string()))?;
        validate_node_svgs(&spec.root)?;
        return Ok(DollySourceKind::Json(Box::new(spec)));
    }
    if let Some(tok) = detect_unsupported_3d_or_metal(trimmed) {
        return Err(DollyError::Unsupported3dOrMetal(tok));
    }
    let looks_like_script = [
        "scene(",
        "useTime",
        "Layout",
        "Rect",
        "Circle",
        "Line",
        "Path",
        "CubicBezier",
        "Txt",
        "svg(",
        "spring(",
        "=>",
        "function",
    ]
    .iter()
    .any(|kw| trimmed.contains(kw));
    if !looks_like_script {
        return Err(DollyError::InvalidSpec("expected a JSON DollySceneSpec or @dolly/2d scene script".to_owned()));
    }
    Ok(DollySourceKind::Script2d { source: trimmed.to_owned() })
}

fn validate_node_svgs(node: &DollyNode) -> Result<(), DollyError> {
    match node {
        DollyNode::Node { children, .. } | DollyNode::Layout { children, .. } => {
            for child in children {
                validate_node_svgs(child)?;
            }
        }
        DollyNode::Svg { markup, .. } => {
            roxmltree::Document::parse(markup).map_err(|e| DollyError::InvalidSvg(e.to_string()))?;
        }
        _ => {}
    }
    Ok(())
}

struct ThemeColors {
    dark: bool,
    bg: &'static str,
    ink: &'static str,
    surface: &'static str,
    line: &'static str,
    accent: &'static str,
}

impl ThemeColors {
    fn new(dark: bool) -> Self {
        if dark {
            Self {
                dark: true,
                bg: "#191816",
                ink: "#ECEBE8",
                surface: "#22201D",
                line: "#3E3A35",
                accent: "#7FAE4F",
            }
        } else {
            Self {
                dark: false,
                bg: "#FCFCFB",
                ink: "#1F1914",
                surface: "#FAF4E6",
                line: "#7C6447",
                accent: "#4D7A2A",
            }
        }
    }

    fn resolve_css_var(&self, raw: &str) -> String {
        if !raw.contains("var(--vv-") {
            return raw.to_owned();
        }
        let vars: &[(&str, &str)] = if self.dark {
            &[
                ("var(--vv-page)", "#191816"),
                ("var(--vv-side)", "#151412"),
                ("var(--vv-surface)", "#22201D"),
                ("var(--vv-ink)", "#ECEBE8"),
                ("var(--vv-line)", "#675E54"),
                ("var(--vv-accent)", "#7FAE4F"),
                ("var(--vv-leaf)", "#8DBB5C"),
                ("var(--vv-wheat)", "#E5A93C"),
                ("var(--vv-berry)", "#E88272"),
                ("var(--vv-water)", "#6AA6DC"),
                ("var(--vv-ok-soft)", "#253819"),
                ("var(--vv-warn-soft)", "#382B16"),
                ("var(--vv-bad-soft)", "#3D211C"),
            ]
        } else {
            &[
                ("var(--vv-page)", "#FCFCFB"),
                ("var(--vv-side)", "#F6F5F3"),
                ("var(--vv-surface)", "#FAF4E6"),
                ("var(--vv-ink)", "#1F1914"),
                ("var(--vv-line)", "#7C6447"),
                ("var(--vv-accent)", "#4D7A2A"),
                ("var(--vv-leaf)", "#74A046"),
                ("var(--vv-wheat)", "#E5A93C"),
                ("var(--vv-berry)", "#A83A2C"),
                ("var(--vv-water)", "#2C6AA3"),
                ("var(--vv-ok-soft)", "#E8F0DE"),
                ("var(--vv-warn-soft)", "#FBF0D9"),
                ("var(--vv-bad-soft)", "#F8E4E0"),
            ]
        };
        let mut out = raw.to_owned();
        for (pat, concrete) in vars {
            out = out.replace(pat, concrete);
        }
        out
    }
}

struct EvalCtx<'a> {
    t: f64,
    theme: ThemeColors,
    tracks: &'a [DollyTrack],
    defs_out: String,
    def_seq: usize,
    sub_seq: usize,
}

impl<'a> EvalCtx<'a> {
    fn resolve_prop(&self, id: Option<&str>, prop: &str, inline: Option<&AnimNumber>, default_val: f64) -> f64 {
        if let Some(target_id) = id
            && let Some(track) = self.tracks.iter().find(|tr| tr.target == target_id && tr.property == prop)
        {
            if let Some(spring) = &track.spring {
                return eval_spring(spring, self.t);
            }
            if let Some(kfs) = &track.keyframes {
                return eval_keyframes(kfs, self.t);
            }
        }
        inline.map_or(default_val, |v| eval_anim_number(v, self.t))
    }

    fn resolve_paint(&mut self, paint: Option<&DollyPaint>, fallback: &str) -> String {
        match paint {
            None => fallback.to_owned(),
            Some(DollyPaint::Color(c)) => self.theme.resolve_css_var(c),
            Some(DollyPaint::Gradient(grad)) => {
                let id = self.emit_gradient(grad);
                format!("url(#{id})")
            }
        }
    }

    fn emit_gradient(&mut self, grad: &DollyGradient) -> String {
        match grad {
            DollyGradient::LinearGradient { id, x1, y1, x2, y2, stops } => {
                let gid = sanitize_id(id);
                let _ = write!(
                    self.defs_out,
                    "<linearGradient id=\"{gid}\" x1=\"{}\" y1=\"{}\" x2=\"{}\" y2=\"{}\">",
                    pct_attr(x1.unwrap_or(0.0)),
                    pct_attr(y1.unwrap_or(0.0)),
                    pct_attr(x2.unwrap_or(1.0)),
                    pct_attr(y2.unwrap_or(0.0)),
                );
                for stop in stops {
                    let op = stop.opacity.map(|o| format!(" stop-opacity=\"{o:.3}\"")).unwrap_or_default();
                    let _ = write!(
                        self.defs_out,
                        "<stop offset=\"{}\" stop-color=\"{}\"{op}/>",
                        pct_attr(stop.offset),
                        escape_xml_attr(&stop.color),
                    );
                }
                self.defs_out.push_str("</linearGradient>");
                gid
            }
            DollyGradient::RadialGradient { id, cx, cy, r, fx, fy, stops } => {
                let gid = sanitize_id(id);
                let fx_attr = fx.map(|v| format!(" fx=\"{}\"", pct_attr(v))).unwrap_or_default();
                let fy_attr = fy.map(|v| format!(" fy=\"{}\"", pct_attr(v))).unwrap_or_default();
                let _ = write!(
                    self.defs_out,
                    "<radialGradient id=\"{gid}\" cx=\"{}\" cy=\"{}\" r=\"{}\"{fx_attr}{fy_attr}>",
                    pct_attr(cx.unwrap_or(0.5)),
                    pct_attr(cy.unwrap_or(0.5)),
                    pct_attr(r.unwrap_or(0.5)),
                );
                for stop in stops {
                    let op = stop.opacity.map(|o| format!(" stop-opacity=\"{o:.3}\"")).unwrap_or_default();
                    let _ = write!(
                        self.defs_out,
                        "<stop offset=\"{}\" stop-color=\"{}\"{op}/>",
                        pct_attr(stop.offset),
                        escape_xml_attr(&stop.color),
                    );
                }
                self.defs_out.push_str("</radialGradient>");
                gid
            }
        }
    }

    fn emit_shadow_filter(&mut self, shadows: &[DollyShadow]) -> String {
        self.def_seq += 1;
        let fid = format!("dolly_shadow_{}", self.def_seq);
        let _ = write!(self.defs_out, "<filter id=\"{fid}\" x=\"-35%\" y=\"-35%\" width=\"170%\" height=\"170%\">",);
        for (i, s) in shadows.iter().enumerate() {
            let blur_name = format!("b_{i}");
            let off_name = format!("o_{i}");
            let flood_name = format!("f_{i}");
            let comp_name = format!("c_{i}");
            let std_dev = (s.blur * 0.5).max(0.0);
            let op = s.opacity.unwrap_or(1.0).clamp(0.0, 1.0);
            let _ = write!(
                self.defs_out,
                "<feGaussianBlur in=\"SourceAlpha\" stdDeviation=\"{std_dev:.2}\" result=\"{blur_name}\"/>\
                 <feOffset in=\"{blur_name}\" dx=\"{:.2}\" dy=\"{:.2}\" result=\"{off_name}\"/>\
                 <feFlood flood-color=\"{}\" flood-opacity=\"{op:.3}\" result=\"{flood_name}\"/>\
                 <feComposite in=\"{flood_name}\" in2=\"{off_name}\" operator=\"in\" result=\"{comp_name}\"/>",
                s.dx,
                s.dy,
                escape_xml_attr(&s.color),
            );
        }
        self.defs_out.push_str("<feMerge>");
        for i in 0..shadows.len() {
            let _ = write!(self.defs_out, "<feMergeNode in=\"c_{i}\"/>");
        }
        self.defs_out.push_str("<feMergeNode in=\"SourceGraphic\"/></feMerge></filter>");
        fid
    }

    fn emit_clip_rect(&mut self, x: f64, y: f64, w: f64, h: f64, radius: f64) -> String {
        self.def_seq += 1;
        let cid = format!("dolly_clip_{}", self.def_seq);
        let rx_attr = if radius > 0.0 { format!(" rx=\"{radius:.2}\"") } else { String::new() };
        let _ = write!(
            self.defs_out,
            "<clipPath id=\"{cid}\"><rect x=\"{x:.2}\" y=\"{y:.2}\" width=\"{w:.2}\" height=\"{h:.2}\"{rx_attr}/></clipPath>"
        );
        cid
    }
}

fn pct_attr(v: f64) -> String {
    if (0.0..=1.0).contains(&v) {
        format!("{:.1}%", v * 100.0)
    } else {
        format!("{v:.2}")
    }
}

/// Evaluates a `DollySceneSpec` at `t_secs` deterministically and renders an SVG frame string.
pub fn evaluate_dolly_frame(spec: &DollySceneSpec, t_secs: f64, dark: bool) -> Result<String, DollyError> {
    let t = use_time(t_secs);
    let width = spec.width.unwrap_or(DEFAULT_WIDTH).max(1.0);
    let height = spec.height.unwrap_or(DEFAULT_HEIGHT).max(1.0);
    let theme = ThemeColors::new(dark);
    let bg = spec.background.as_deref().unwrap_or(theme.bg).to_owned();
    let tracks = spec.tracks.as_deref().unwrap_or(&[]);

    let mut ctx = EvalCtx {
        t,
        theme,
        tracks,
        defs_out: String::new(),
        def_seq: 0,
        sub_seq: 0,
    };

    if let Some(gradients) = &spec.gradients {
        for grad in gradients {
            ctx.emit_gradient(grad);
        }
    }
    if let Some(masks) = &spec.masks {
        for mask in masks {
            let mid = sanitize_id(&mask.id);
            let mut inner = String::new();
            for child in &mask.children {
                render_node(child, &mut ctx, (width, height), (0.0, 0.0), None, &mut inner)?;
            }
            let _ = write!(ctx.defs_out, "<mask id=\"{mid}\">{inner}</mask>");
        }
    }

    let mut body = String::new();
    render_node(&spec.root, &mut ctx, (width, height), (0.0, 0.0), None, &mut body)?;

    let defs_block = if ctx.defs_out.is_empty() {
        String::new()
    } else {
        format!("<defs>{}</defs>", ctx.defs_out)
    };

    Ok(format!(
        "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"{width:.0}\" height=\"{height:.0}\" viewBox=\"0 0 {width:.2} {height:.2}\">\
         {defs_block}\
         <rect x=\"0\" y=\"0\" width=\"{width:.2}\" height=\"{height:.2}\" fill=\"{}\"/>\
         {body}\
         </svg>",
        escape_xml_attr(&bg),
    ))
}

fn measure_node(node: &DollyNode, ctx: &EvalCtx<'_>) -> (f64, f64) {
    match node {
        DollyNode::Rect { width, height, .. } | DollyNode::Img { width, height, .. } => (*width, *height),
        DollyNode::Circle { radius, .. } => {
            let r = eval_anim_number(radius, ctx.t).max(0.0);
            (r * 2.0, r * 2.0)
        }
        DollyNode::Line { x1, y1, x2, y2, .. } => {
            let vx1 = eval_anim_number(&x1.0, ctx.t);
            let vy1 = eval_anim_number(&y1.0, ctx.t);
            let vx2 = eval_anim_number(&x2.0, ctx.t);
            let vy2 = eval_anim_number(&y2.0, ctx.t);
            ((vx2 - vx1).abs().max(1.0), (vy2 - vy1).abs().max(1.0))
        }
        DollyNode::CubicBezier { p0, p1, p2, p3, .. } => {
            let pts = [p0.xy(), p1.xy(), p2.xy(), p3.xy()];
            let min_x = pts.iter().map(|p| p.0).fold(f64::INFINITY, f64::min);
            let max_x = pts.iter().map(|p| p.0).fold(f64::NEG_INFINITY, f64::max);
            let min_y = pts.iter().map(|p| p.1).fold(f64::INFINITY, f64::min);
            let max_y = pts.iter().map(|p| p.1).fold(f64::NEG_INFINITY, f64::max);
            ((max_x - min_x).max(1.0), (max_y - min_y).max(1.0))
        }
        DollyNode::Path { .. } => (120.0, 64.0),
        DollyNode::Txt { text, font_size, common, .. } => {
            let fs = ctx.resolve_prop(common.id.as_deref(), "fontSize", font_size.as_ref(), 14.0);
            let w = (text.chars().count() as f64 * fs * 0.62).max(fs);
            (w, fs * 1.35)
        }
        DollyNode::Svg { markup, width, height, .. } => {
            if let (Some(w), Some(h)) = (*width, *height) {
                return (w, h);
            }
            let vb = roxmltree::Document::parse(markup)
                .ok()
                .and_then(|doc| parse_svg_viewbox_or_size(doc.root_element()));
            let (vw, vh) = vb.map_or((160.0, 100.0), |(_, _, w, h)| (w, h));
            (width.unwrap_or(vw), height.unwrap_or(vh))
        }
        DollyNode::Node { width, height, children, .. } => {
            if let (Some(w), Some(h)) = (*width, *height) {
                return (w, h);
            }
            let mut max_w = 0.0_f64;
            let mut max_h = 0.0_f64;
            for c in children {
                let (cw, ch) = measure_node(c, ctx);
                max_w = max_w.max(cw);
                max_h = max_h.max(ch);
            }
            (width.unwrap_or(max_w), height.unwrap_or(max_h))
        }
        DollyNode::Layout {
            width,
            height,
            direction,
            gap,
            padding,
            children,
            ..
        } => {
            let (pt, pr, pb, pl) = padding.as_ref().map_or((0.0, 0.0, 0.0, 0.0), DollyPadding::resolve);
            let gap_val = gap.unwrap_or(0.0);
            let mut sum_main = 0.0;
            let mut max_cross = 0.0_f64;
            for (idx, child) in children.iter().enumerate() {
                let (cw, ch) = measure_node(child, ctx);
                let (main, cross) = match direction {
                    FlexDirection::Row => (cw, ch),
                    FlexDirection::Column => (ch, cw),
                };
                sum_main += main;
                if idx > 0 {
                    sum_main += gap_val;
                }
                max_cross = max_cross.max(cross);
            }
            match direction {
                FlexDirection::Row => (width.unwrap_or(sum_main + pl + pr), height.unwrap_or(max_cross + pt + pb)),
                FlexDirection::Column => (width.unwrap_or(max_cross + pl + pr), height.unwrap_or(sum_main + pt + pb)),
            }
        }
    }
}

#[derive(Clone, Copy)]
struct ComputedBox {
    x: f64,
    y: f64,
    w: f64,
    h: f64,
}

struct FlexLayoutInput<'a> {
    container_w: f64,
    container_h: f64,
    direction: FlexDirection,
    gap: f64,
    padding: (f64, f64, f64, f64),
    align: FlexAlign,
    justify: FlexJustify,
    children: &'a [DollyNode],
}

fn compute_flex_children(input: &FlexLayoutInput<'_>, ctx: &EvalCtx<'_>) -> Vec<ComputedBox> {
    let &FlexLayoutInput {
        container_w,
        container_h,
        direction,
        gap,
        padding,
        align,
        justify,
        children,
    } = input;
    let (pt, pr, pb, pl) = padding;
    let inner_w = (container_w - pl - pr).max(0.0);
    let inner_h = (container_h - pt - pb).max(0.0);
    let n = children.len();
    if n == 0 {
        return Vec::new();
    }

    let sizes: Vec<(f64, f64)> = children.iter().map(|c| measure_node(c, ctx)).collect();
    let main_avail = match direction {
        FlexDirection::Row => inner_w,
        FlexDirection::Column => inner_h,
    };
    let cross_avail = match direction {
        FlexDirection::Row => inner_h,
        FlexDirection::Column => inner_w,
    };

    let content_main: f64 = sizes
        .iter()
        .map(|&(w, h)| match direction {
            FlexDirection::Row => w,
            FlexDirection::Column => h,
        })
        .sum::<f64>()
        + gap * (n.saturating_sub(1) as f64);

    let extra_main = (main_avail - content_main).max(0.0);
    let (mut cursor, step_extra) = match justify {
        FlexJustify::Start => (0.0, gap),
        FlexJustify::Center => (extra_main * 0.5, gap),
        FlexJustify::End => (extra_main, gap),
        FlexJustify::SpaceBetween => {
            if n > 1 {
                (0.0, gap + extra_main / ((n - 1) as f64))
            } else {
                (0.0, gap)
            }
        }
        FlexJustify::SpaceAround => {
            let slot = extra_main / (n as f64);
            (slot * 0.5, gap + slot)
        }
    };

    let mut out = Vec::with_capacity(n);
    for &(cw, ch) in &sizes {
        let (main_sz, cross_sz) = match direction {
            FlexDirection::Row => (cw, ch),
            FlexDirection::Column => (ch, cw),
        };
        let final_cross = match align {
            FlexAlign::Stretch => cross_avail.max(cross_sz),
            _ => cross_sz,
        };
        let cross_pos = match align {
            FlexAlign::Start | FlexAlign::Stretch => 0.0,
            FlexAlign::Center => (cross_avail - final_cross) * 0.5,
            FlexAlign::End => cross_avail - final_cross,
        };
        let box_item = match direction {
            FlexDirection::Row => ComputedBox {
                x: pl + cursor,
                y: pt + cross_pos,
                w: main_sz,
                h: final_cross,
            },
            FlexDirection::Column => ComputedBox {
                x: pl + cross_pos,
                y: pt + cursor,
                w: final_cross,
                h: main_sz,
            },
        };
        out.push(box_item);
        cursor += main_sz + step_extra;
    }
    out
}

fn node_common(node: &DollyNode) -> &TransformCommon {
    match node {
        DollyNode::Node { common, .. }
        | DollyNode::Layout { common, .. }
        | DollyNode::Rect { common, .. }
        | DollyNode::Circle { common, .. }
        | DollyNode::Line { common, .. }
        | DollyNode::Path { common, .. }
        | DollyNode::CubicBezier { common, .. }
        | DollyNode::Txt { common, .. }
        | DollyNode::Img { common, .. }
        | DollyNode::Svg { common, .. } => common,
    }
}

fn build_group_attrs(common: &TransformCommon, ctx: &mut EvalCtx<'_>, pos_override: Option<(f64, f64)>, box_size: (f64, f64)) -> String {
    let id = common.id.as_deref();
    let tx = pos_override.map_or_else(
        || ctx.resolve_prop(id, "x", common.x.as_ref(), 0.0),
        |(px, _)| px + ctx.resolve_prop(id, "x", common.x.as_ref(), 0.0),
    );
    let ty = pos_override.map_or_else(
        || ctx.resolve_prop(id, "y", common.y.as_ref(), 0.0),
        |(_, py)| py + ctx.resolve_prop(id, "y", common.y.as_ref(), 0.0),
    );
    let s = ctx.resolve_prop(id, "scale", common.scale.as_ref(), 1.0);
    let sx = ctx.resolve_prop(id, "scaleX", common.scale_x.as_ref(), s);
    let sy = ctx.resolve_prop(id, "scaleY", common.scale_y.as_ref(), s);
    let rot = ctx.resolve_prop(id, "rotation", common.rotation.as_ref(), 0.0);
    let opacity = ctx.resolve_prop(id, "opacity", common.opacity.as_ref(), 1.0).clamp(0.0, 1.0);

    let mut transforms = Vec::new();
    if tx.abs() > 1e-6 || ty.abs() > 1e-6 {
        transforms.push(format!("translate({tx:.2}, {ty:.2})"));
    }
    if rot.abs() > 1e-6 {
        let cx = box_size.0 * 0.5;
        let cy = box_size.1 * 0.5;
        transforms.push(format!("rotate({rot:.2}, {cx:.2}, {cy:.2})"));
    }
    if (sx - 1.0).abs() > 1e-6 || (sy - 1.0).abs() > 1e-6 {
        transforms.push(format!("scale({sx:.4}, {sy:.4})"));
    }

    let mut attrs = String::new();
    if let Some(nid) = id {
        let _ = write!(attrs, " data-dolly-id=\"{}\"", escape_xml_attr(nid));
    }
    if !transforms.is_empty() {
        let _ = write!(attrs, " transform=\"{}\"", transforms.join(" "));
    }
    if (opacity - 1.0).abs() > 1e-6 {
        let _ = write!(attrs, " opacity=\"{opacity:.3}\"");
    }
    if let Some(shadows) = &common.shadows
        && !shadows.is_empty()
    {
        let fid = ctx.emit_shadow_filter(shadows);
        let _ = write!(attrs, " filter=\"url(#{fid})\"");
    }
    if let Some(mask_id) = &common.mask {
        let _ = write!(attrs, " mask=\"url(#{})\"", sanitize_id(mask_id));
    }
    match &common.clip {
        Some(DollyClip::Flag(true)) => {
            let cid = ctx.emit_clip_rect(0.0, 0.0, box_size.0, box_size.1, 0.0);
            let _ = write!(attrs, " clip-path=\"url(#{cid})\"");
        }
        Some(DollyClip::Rect { x, y, width, height, radius }) => {
            let cid = ctx.emit_clip_rect(*x, *y, *width, *height, radius.unwrap_or(0.0));
            let _ = write!(attrs, " clip-path=\"url(#{cid})\"");
        }
        _ => {}
    }
    attrs
}

fn stroke_progress_attrs(start: f64, end: f64, line_dash: Option<&[f64]>) -> String {
    let s = start.clamp(0.0, 1.0);
    let e = end.clamp(s, 1.0);
    if (s - 0.0).abs() <= 1e-6 && (e - 1.0).abs() <= 1e-6 {
        if let Some(dash) = line_dash
            && !dash.is_empty()
        {
            let parts: Vec<String> = dash.iter().map(|d| format!("{d:.2}")).collect();
            return format!(" stroke-dasharray=\"{}\"", parts.join(" "));
        }
        return String::new();
    }
    let len = ((e - s) * 1000.0).max(0.0);
    if s <= 1e-6 {
        let offset = (1.0 - e) * 1000.0;
        format!(" pathLength=\"1000\" stroke-dasharray=\"1000 1000\" stroke-dashoffset=\"{offset:.2}\"")
    } else {
        let offset = -s * 1000.0;
        format!(" pathLength=\"1000\" stroke-dasharray=\"{len:.2} 1000\" stroke-dashoffset=\"{offset:.2}\"")
    }
}

fn render_node(
    node: &DollyNode,
    ctx: &mut EvalCtx<'_>,
    avail: (f64, f64),
    pos_override: (f64, f64),
    size_override: Option<(f64, f64)>,
    out: &mut String,
) -> Result<(), DollyError> {
    let common = node_common(node);
    let measured = size_override.unwrap_or_else(|| measure_node(node, ctx));
    let pos_opt = if pos_override.0.abs() > 1e-6 || pos_override.1.abs() > 1e-6 {
        Some(pos_override)
    } else {
        None
    };
    let g_attrs = build_group_attrs(common, ctx, pos_opt, measured);
    let id = common.id.as_deref();

    match node {
        DollyNode::Node { children, .. } => {
            let _ = write!(out, "<g{g_attrs}>");
            for child in children {
                render_node(child, ctx, measured, (0.0, 0.0), None, out)?;
            }
            out.push_str("</g>");
        }
        DollyNode::Layout {
            width,
            height,
            direction,
            gap,
            padding,
            align,
            justify,
            children,
            ..
        } => {
            let cw = width.unwrap_or(avail.0);
            let ch = height.unwrap_or(avail.1);
            let pad = padding.as_ref().map_or((0.0, 0.0, 0.0, 0.0), DollyPadding::resolve);
            let boxes = compute_flex_children(
                &FlexLayoutInput {
                    container_w: cw,
                    container_h: ch,
                    direction: *direction,
                    gap: gap.unwrap_or(0.0),
                    padding: pad,
                    align: *align,
                    justify: *justify,
                    children,
                },
                ctx,
            );
            let _ = write!(out, "<g{g_attrs}>");
            for (child, b) in children.iter().zip(boxes.iter()) {
                render_node(child, ctx, (b.w, b.h), (b.x, b.y), Some((b.w, b.h)), out)?;
            }
            out.push_str("</g>");
        }
        DollyNode::Rect {
            width,
            height,
            radius,
            fill,
            stroke,
            stroke_width,
            label,
            ..
        } => {
            let w = size_override.map_or(*width, |(sw, _)| sw);
            let h = size_override.map_or(*height, |(_, sh)| sh);
            let rx = ctx.resolve_prop(id, "radius", radius.as_ref(), 0.0).max(0.0);
            let fill_str = ctx.resolve_paint(fill.as_ref(), ctx.theme.surface);
            let stroke_str = ctx.resolve_paint(stroke.as_ref(), ctx.theme.line);
            let sw = ctx.resolve_prop(id, "strokeWidth", stroke_width.as_ref(), 1.5);
            let _ = write!(
                out,
                "<g{g_attrs}><rect x=\"0\" y=\"0\" width=\"{w:.2}\" height=\"{h:.2}\" rx=\"{rx:.2}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\"/>",
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
            if let Some(lbl) = label.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                let ink = ctx.theme.ink;
                let _ = write!(
                    out,
                    "<text x=\"{:.2}\" y=\"{:.2}\" text-anchor=\"middle\" dominant-baseline=\"central\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"13\" font-weight=\"600\" fill=\"{ink}\">{}</text>",
                    w * 0.5,
                    h * 0.5,
                    escape_xml_text(lbl),
                );
            }
            out.push_str("</g>");
        }
        DollyNode::Circle {
            cx,
            cy,
            radius,
            fill,
            stroke,
            stroke_width,
            ..
        } => {
            let r = ctx.resolve_prop(id, "radius", Some(radius), 24.0).max(0.0);
            let center_x = ctx.resolve_prop(id, "cx", cx.as_ref(), r);
            let center_y = ctx.resolve_prop(id, "cy", cy.as_ref(), r);
            let fill_str = ctx.resolve_paint(fill.as_ref(), ctx.theme.surface);
            let stroke_str = ctx.resolve_paint(stroke.as_ref(), ctx.theme.line);
            let sw = ctx.resolve_prop(id, "strokeWidth", stroke_width.as_ref(), 1.5);
            let _ = write!(
                out,
                "<g{g_attrs}><circle cx=\"{center_x:.2}\" cy=\"{center_y:.2}\" r=\"{r:.2}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\"/></g>",
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::Line {
            x1,
            y1,
            x2,
            y2,
            stroke,
            stroke_width,
            start,
            end,
            line_dash,
            ..
        } => {
            let vx1 = ctx.resolve_prop(id, "x1", Some(&x1.0), 0.0);
            let vy1 = ctx.resolve_prop(id, "y1", Some(&y1.0), 0.0);
            let vx2 = ctx.resolve_prop(id, "x2", Some(&x2.0), 120.0);
            let vy2 = ctx.resolve_prop(id, "y2", Some(&y2.0), 0.0);
            let stroke_str = ctx.resolve_paint(stroke.as_ref(), ctx.theme.accent);
            let sw = ctx.resolve_prop(id, "strokeWidth", stroke_width.as_ref(), 2.0);
            let s = ctx.resolve_prop(id, "start", start.as_ref(), 0.0);
            let e = ctx.resolve_prop(id, "end", end.as_ref(), 1.0);
            let prog = stroke_progress_attrs(s, e, line_dash.as_deref());
            let _ = write!(
                out,
                "<g{g_attrs}><line x1=\"{vx1:.2}\" y1=\"{vy1:.2}\" x2=\"{vx2:.2}\" y2=\"{vy2:.2}\" stroke=\"{}\" stroke-width=\"{sw:.2}\" stroke-linecap=\"round\"{prog}/></g>",
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::Path {
            d,
            fill,
            stroke,
            stroke_width,
            start,
            end,
            line_dash,
            ..
        } => {
            let fill_str = ctx.resolve_paint(fill.as_ref(), "none");
            let stroke_str = ctx.resolve_paint(stroke.as_ref(), ctx.theme.accent);
            let sw = ctx.resolve_prop(id, "strokeWidth", stroke_width.as_ref(), 2.0);
            let s = ctx.resolve_prop(id, "start", start.as_ref(), 0.0);
            let e = ctx.resolve_prop(id, "end", end.as_ref(), 1.0);
            let prog = stroke_progress_attrs(s, e, line_dash.as_deref());
            let _ = write!(
                out,
                "<g{g_attrs}><path d=\"{}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\" stroke-linecap=\"round\" stroke-linejoin=\"round\"{prog}/></g>",
                escape_xml_attr(d),
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::CubicBezier {
            p0,
            p1,
            p2,
            p3,
            fill,
            stroke,
            stroke_width,
            start,
            end,
            line_dash,
            ..
        } => {
            let (x0, y0) = p0.xy();
            let (x1, y1) = p1.xy();
            let (x2, y2) = p2.xy();
            let (x3, y3) = p3.xy();
            let d = format!("M {x0:.2} {y0:.2} C {x1:.2} {y1:.2}, {x2:.2} {y2:.2}, {x3:.2} {y3:.2}");
            let fill_str = ctx.resolve_paint(fill.as_ref(), "none");
            let stroke_str = ctx.resolve_paint(stroke.as_ref(), ctx.theme.accent);
            let sw = ctx.resolve_prop(id, "strokeWidth", stroke_width.as_ref(), 2.0);
            let s = ctx.resolve_prop(id, "start", start.as_ref(), 0.0);
            let e = ctx.resolve_prop(id, "end", end.as_ref(), 1.0);
            let prog = stroke_progress_attrs(s, e, line_dash.as_deref());
            let _ = write!(
                out,
                "<g{g_attrs}><path d=\"{d}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\" stroke-linecap=\"round\"{prog}/></g>",
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::Txt {
            text,
            font_size,
            font_weight,
            fill,
            align,
            ..
        } => {
            let fs = ctx.resolve_prop(id, "fontSize", font_size.as_ref(), 14.0);
            let fw = font_weight.as_deref().unwrap_or("500");
            let fill_str = ctx.resolve_paint(fill.as_ref(), ctx.theme.ink);
            let anchor = match align.as_deref().unwrap_or("start") {
                "center" | "middle" => "middle",
                "right" | "end" => "end",
                _ => "start",
            };
            let _ = write!(
                out,
                "<g{g_attrs}><text x=\"0\" y=\"{fs:.2}\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"{fs:.2}\" font-weight=\"{}\" text-anchor=\"{anchor}\" fill=\"{}\">{}</text></g>",
                escape_xml_attr(fw),
                escape_xml_attr(&fill_str),
                escape_xml_text(text),
            );
        }
        DollyNode::Img {
            src,
            width,
            height,
            radius,
            fit,
            ..
        } => {
            let w = size_override.map_or(*width, |(sw, _)| sw);
            let h = size_override.map_or(*height, |(_, sh)| sh);
            let par = match fit.as_deref().unwrap_or("contain") {
                "cover" => "xMidYMid slice",
                "fill" => "none",
                _ => "xMidYMid meet",
            };
            let clip_attr = if let Some(r) = radius.filter(|&r| r > 0.0) {
                let cid = ctx.emit_clip_rect(0.0, 0.0, w, h, r);
                format!(" clip-path=\"url(#{cid})\"")
            } else {
                String::new()
            };
            let _ = write!(
                out,
                "<g{g_attrs}><image href=\"{}\" x=\"0\" y=\"0\" width=\"{w:.2}\" height=\"{h:.2}\" preserveAspectRatio=\"{par}\"{clip_attr}/></g>",
                escape_xml_attr(src),
            );
        }
        DollyNode::Svg {
            markup,
            width,
            height,
            start,
            end,
            ..
        } => {
            let doc = roxmltree::Document::parse(markup).map_err(|e| DollyError::InvalidSvg(e.to_string()))?;
            let root_el = doc.root_element();
            let (vb_x, vb_y, vb_w, vb_h) = parse_svg_viewbox_or_size(root_el).unwrap_or((0.0, 0.0, 160.0, 100.0));
            let target_w = width.unwrap_or(vb_w).max(1.0);
            let target_h = height.unwrap_or(vb_h).max(1.0);
            let sx = target_w / vb_w.max(1.0);
            let sy = target_h / vb_h.max(1.0);
            let default_start = ctx.resolve_prop(id, "start", start.as_ref(), 0.0);
            let default_end = ctx.resolve_prop(id, "end", end.as_ref(), 1.0);

            let mut decomposed = String::new();
            decompose_svg_element(root_el, ctx, default_start, default_end, &mut decomposed);

            let scale_attr = if (sx - 1.0).abs() > 1e-4 || (sy - 1.0).abs() > 1e-4 || vb_x.abs() > 1e-4 || vb_y.abs() > 1e-4 {
                format!(" transform=\"scale({sx:.4}, {sy:.4}) translate({:.2}, {:.2})\"", -vb_x, -vb_y)
            } else {
                String::new()
            };
            let _ = write!(out, "<g{g_attrs}><g{scale_attr}>{decomposed}</g></g>");
        }
    }
    Ok(())
}

fn decompose_svg_element(el: roxmltree::Node<'_, '_>, ctx: &mut EvalCtx<'_>, default_start: f64, default_end: f64, out: &mut String) {
    if !el.is_element() {
        return;
    }
    let tag = el.tag_name().name();
    let sub_id = el.attribute("id").or_else(|| el.attribute("data-node")).map(str::to_owned).unwrap_or_else(|| {
        ctx.sub_seq += 1;
        format!("sub_{}", ctx.sub_seq)
    });

    if matches!(tag, "svg" | "g") {
        let tf = el
            .attribute("transform")
            .map(|t| format!(" transform=\"{}\"", escape_xml_attr(t)))
            .unwrap_or_default();
        if tag == "g" && !tf.is_empty() {
            let _ = write!(out, "<g data-dolly-sub=\"{}\"{tf}>", escape_xml_attr(&sub_id));
        }
        for child in el.children() {
            decompose_svg_element(child, ctx, default_start, default_end, out);
        }
        if tag == "g" && !tf.is_empty() {
            out.push_str("</g>");
        }
        return;
    }

    if !matches!(tag, "path" | "rect" | "circle" | "line") {
        return;
    }

    let sub_start = ctx.resolve_prop(Some(&sub_id), "start", None, default_start);
    let sub_end = ctx.resolve_prop(Some(&sub_id), "end", None, default_end);
    let sub_opacity = ctx.resolve_prop(Some(&sub_id), "opacity", None, 1.0).clamp(0.0, 1.0);
    let prog = stroke_progress_attrs(sub_start, sub_end, None);

    let _ = write!(out, "<{tag} data-dolly-sub=\"{}\"", escape_xml_attr(&sub_id));
    for attr in el.attributes() {
        let name = attr.name();
        if matches!(name, "data-dolly-sub" | "pathLength" | "stroke-dasharray" | "stroke-dashoffset") && !prog.is_empty() {
            continue;
        }
        if name == "opacity" && (sub_opacity - 1.0).abs() > 1e-6 {
            continue;
        }
        let _ = write!(out, " {name}=\"{}\"", escape_xml_attr(attr.value()));
    }
    if (sub_opacity - 1.0).abs() > 1e-6 {
        let _ = write!(out, " opacity=\"{sub_opacity:.3}\"");
    }
    out.push_str(&prog);
    out.push_str("/>");
}

fn parse_svg_viewbox_or_size(el: roxmltree::Node<'_, '_>) -> Option<(f64, f64, f64, f64)> {
    if let Some(vb) = el.attribute("viewBox") {
        let nums: Vec<f64> = vb
            .split(|c: char| c.is_ascii_whitespace() || c == ',')
            .filter(|s| !s.is_empty())
            .filter_map(|s| s.parse::<f64>().ok())
            .collect();
        if nums.len() == 4 {
            return Some((nums[0], nums[1], nums[2], nums[3]));
        }
    }
    let w = el.attribute("width").and_then(|s| s.trim_end_matches("px").parse::<f64>().ok())?;
    let h = el.attribute("height").and_then(|s| s.trim_end_matches("px").parse::<f64>().ok())?;
    Some((0.0, 0.0, w, h))
}

/// Renders a single deterministic SVG poster frame for a Dolly 2D scene spec or `@dolly/2d` script.
pub fn render_dolly_poster_svg(source: &str, poster_time_secs: Option<f64>, dark: bool) -> Result<String, String> {
    let kind = validate_dolly_source(source).map_err(|e| e.to_string())?;
    let t = poster_time_secs.unwrap_or(0.0);
    match kind {
        DollySourceKind::Json(spec) => evaluate_dolly_frame(&spec, t, dark).map_err(|e| e.to_string()),
        DollySourceKind::Script2d { source: script } => Ok(render_script_poster_svg(&script, t, dark)),
    }
}

fn render_script_poster_svg(script: &str, t_secs: f64, dark: bool) -> String {
    let theme = ThemeColors::new(dark);
    let mut labels = Vec::new();
    for needle in ["label:", "text:"] {
        let mut idx = 0;
        while let Some(pos) = script[idx..].find(needle) {
            let after = &script[idx + pos + needle.len()..];
            if let Some(q) = extract_quoted_string(after) {
                labels.push(q);
            }
            idx += pos + needle.len();
            if labels.len() >= 4 {
                break;
            }
        }
    }
    let summary = if labels.is_empty() {
        format!("@dolly/2d Scene · {:.1}s", use_time(t_secs))
    } else {
        labels.join(" → ")
    };
    format!(
        "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"640\" height=\"220\" viewBox=\"0 0 640 220\">\
         <rect x=\"1\" y=\"1\" width=\"638\" height=\"218\" rx=\"10\" fill=\"{}\" stroke=\"{}\" stroke-width=\"1.5\"/>\
         <rect x=\"24\" y=\"24\" width=\"112\" height=\"26\" rx=\"13\" fill=\"{}\" opacity=\"0.16\"/>\
         <text x=\"80\" y=\"41\" text-anchor=\"middle\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"11\" font-weight=\"600\" fill=\"{}\">DOLLY 2D</text>\
         <text x=\"320\" y=\"118\" text-anchor=\"middle\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"15\" font-weight=\"600\" fill=\"{}\">{}</text>\
         <text x=\"320\" y=\"146\" text-anchor=\"middle\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"11\" fill=\"{}\">Poster frame at t = {:.2}s</text>\
         </svg>",
        theme.surface,
        theme.line,
        theme.accent,
        theme.accent,
        theme.ink,
        escape_xml_text(&summary),
        theme.line,
        use_time(t_secs),
    )
}

fn extract_quoted_string(s: &str) -> Option<String> {
    let trimmed = s.trim_start();
    let quote = trimmed.chars().next()?;
    if quote != '"' && quote != '\'' {
        return None;
    }
    let rest = &trimmed[1..];
    let end = rest.find(quote)?;
    let inner = rest[..end].trim();
    (!inner.is_empty()).then(|| inner.to_owned())
}

fn sanitize_id(raw: &str) -> String {
    let cleaned: String = raw
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || c == '_' || c == '-' { c } else { '_' })
        .collect();
    if cleaned.is_empty() { "id".to_owned() } else { cleaned }
}

fn escape_xml_attr(raw: &str) -> String {
    raw.replace('&', "&amp;").replace('"', "&quot;").replace('<', "&lt;").replace('>', "&gt;")
}

fn escape_xml_text(raw: &str) -> String {
    raw.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rejects_3d_and_metal_constructs() {
        for bad in [
            r#"{"root":{"kind":"node3d","children":[]}}"#,
            r#"{"root":{"kind":"camera3d"}}"#,
            r#"{"root":{"kind":"mesh","children":[]}}"#,
            r#"{"metalShader":"blur.metal","root":{"kind":"node","children":[]}}"#,
            r#"{"postProcess":true,"root":{"kind":"node","children":[]}}"#,
            r#"{"videoToolbox":true,"root":{"kind":"node","children":[]}}"#,
            "scene(({ node3d }) => node3d())",
            "scene(({ Rect }) => Rect({ renderer: 'metal', shader: 'foo.metal' }))",
            "scene(({ camera3d }) => camera3d())",
        ] {
            let err = validate_dolly_source(bad).expect_err(&format!("expected 3D/Metal rejection for: {bad}"));
            assert!(matches!(err, DollyError::Unsupported3dOrMetal(_)), "unexpected error: {err:?}");
        }

        // Valid 2D scenes containing '2d' or '#3d5a2a' hex colors must NOT be rejected.
        let valid_2d = r##"{"root":{"kind":"rect","width":120,"height":40,"fill":"#3d5a2a","label":"Dolly 2D"}}"##;
        assert!(matches!(validate_dolly_source(valid_2d), Ok(DollySourceKind::Json(_))));
    }

    #[test]
    fn computes_row_and_column_flex_layout_coordinates() {
        let spec_json = r##"{
            "width": 500,
            "height": 200,
            "root": {
                "kind": "layout",
                "direction": "row",
                "gap": 20,
                "padding": 10,
                "align": "center",
                "justify": "start",
                "children": [
                    { "id": "a", "kind": "rect", "width": 100, "height": 40 },
                    {
                        "id": "col",
                        "kind": "layout",
                        "direction": "column",
                        "gap": 8,
                        "children": [
                            { "id": "b1", "kind": "rect", "width": 80, "height": 20 },
                            { "id": "b2", "kind": "rect", "width": 80, "height": 20 }
                        ]
                    }
                ]
            }
        }"##;
        let DollySourceKind::Json(spec) = validate_dolly_source(spec_json).expect("valid flex spec") else {
            panic!("expected json");
        };
        let svg = evaluate_dolly_frame(&spec, 0.0, false).expect("render flex frame");
        // Row inner height = 200 - 20 = 180; 'a' (h=40) centered at y = 10 + (180-40)/2 = 80, x = 10
        assert!(svg.contains("data-dolly-id=\"a\" transform=\"translate(10.00, 80.00)\""), "svg: {svg}");
        // Column starts at x = 10 + 100 + 20 = 130, total col height = 20+8+20=48, y = 10 + (180-48)/2 = 76
        assert!(svg.contains("data-dolly-id=\"col\" transform=\"translate(130.00, 76.00)\""), "svg: {svg}");
        // Second item in column is at y = 20 + 8 = 28
        assert!(svg.contains("data-dolly-id=\"b2\" transform=\"translate(0.00, 28.00)\""), "svg: {svg}");
    }

    #[test]
    fn use_time_is_order_independent_and_spring_converges() {
        let spec_json = r##"{
            "width": 400,
            "height": 120,
            "duration": 3,
            "root": {
                "kind": "node",
                "children": [
                    {
                        "id": "box",
                        "kind": "rect",
                        "x": { "spring": { "mass": 1.0, "stiffness": 180.0, "damping": 18.0, "from": 0.0, "to": 200.0, "delay": 0.2 } },
                        "y": { "keyframes": [
                            { "t": 0.0, "value": 10.0, "ease": "easeInOutCubic" },
                            { "t": 2.0, "value": 50.0, "ease": "linear" }
                        ] },
                        "width": 40,
                        "height": 40
                    }
                ]
            }
        }"##;
        let DollySourceKind::Json(spec) = validate_dolly_source(spec_json).expect("valid spec") else {
            panic!("expected json");
        };

        let first_15 = evaluate_dolly_frame(&spec, 1.5, false).unwrap();
        let _jump_02 = evaluate_dolly_frame(&spec, 0.2, false).unwrap();
        let _jump_30 = evaluate_dolly_frame(&spec, 3.0, false).unwrap();
        let second_15 = evaluate_dolly_frame(&spec, 1.5, false).unwrap();
        assert_eq!(first_15, second_15, "useTime(t) must be strictly order-independent");

        let spring = SpringConfig {
            mass: 1.0,
            stiffness: 180.0,
            damping: 18.0,
            from: 0.0,
            to: 200.0,
            delay: Some(0.2),
        };
        assert!((eval_spring(&spring, 0.1) - 0.0).abs() < 1e-6);
        assert!((eval_spring(&spring, 0.2) - 0.0).abs() < 1e-6);
        assert!((eval_spring(&spring, 3.0) - 200.0).abs() < 1e-3);
        assert!((eval_easing(EaseKind::EaseOutBack, 1.0) - 1.0).abs() < 1e-6);
    }

    #[test]
    fn decomposes_svg_elements_and_renders_stroke_growth() {
        let spec_json = r##"{
            "width": 320,
            "height": 180,
            "root": {
                "kind": "node",
                "children": [
                    {
                        "id": "arch",
                        "kind": "svg",
                        "width": 200,
                        "height": 100,
                        "start": 0.0,
                        "end": { "keyframes": [ { "t": 0.0, "value": 0.0 }, { "t": 1.0, "value": 1.0 } ] },
                        "markup": "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 200 100\"><g><rect id=\"box1\" x=\"10\" y=\"10\" width=\"50\" height=\"30\"/><circle id=\"dot1\" cx=\"100\" cy=\"25\" r=\"10\"/><line id=\"wire1\" x1=\"60\" y1=\"25\" x2=\"90\" y2=\"25\"/><path id=\"arc1\" d=\"M 110 25 Q 140 5 170 25\"/></g></svg>"
                    },
                    {
                        "id": "curve",
                        "kind": "cubicBezier",
                        "p0": [10, 120],
                        "p1": [80, 90],
                        "p2": [140, 150],
                        "p3": [220, 120],
                        "start": 0.25,
                        "end": 0.75
                    }
                ]
            }
        }"##;
        let DollySourceKind::Json(spec) = validate_dolly_source(spec_json).expect("valid svg spec") else {
            panic!("expected json");
        };
        let frame_half = evaluate_dolly_frame(&spec, 0.5, false).expect("render half");
        for sub_id in ["box1", "dot1", "wire1", "arc1"] {
            assert!(frame_half.contains(&format!("data-dolly-sub=\"{sub_id}\"")), "missing {sub_id}");
        }
        assert!(frame_half.contains("pathLength=\"1000\""));
        assert!(frame_half.contains("stroke-dashoffset=\"500.00\""));
        assert!(frame_half.contains("stroke-dasharray=\"500.00 1000\" stroke-dashoffset=\"-250.00\""));
    }

    #[test]
    fn renders_gradients_masks_shadows_and_zero_external_fonts() {
        let spec_json = r##"{
            "width": 320,
            "height": 160,
            "masks": [
                { "id": "m1", "children": [ { "kind": "circle", "cx": 80, "cy": 60, "r": 50, "fill": "#FFFFFF" } ] }
            ],
            "root": {
                "kind": "node",
                "children": [
                    {
                        "kind": "rect",
                        "x": 20,
                        "y": 20,
                        "width": 140,
                        "height": 80,
                        "radius": 12,
                        "mask": "m1",
                        "shadows": [ { "dx": 0, "dy": 4, "blur": 10, "color": "#1F1914", "opacity": 0.2 } ],
                        "fill": {
                            "kind": "linearGradient",
                            "id": "g1",
                            "stops": [
                                { "offset": 0.0, "color": "#FAF4E6" },
                                { "offset": 1.0, "color": "#E3ECE1" }
                            ]
                        },
                        "label": "Masked Card"
                    },
                    {
                        "kind": "txt",
                        "x": 20,
                        "y": 130,
                        "text": "Hello",
                        "fill": {
                            "kind": "radialGradient",
                            "id": "rg1",
                            "stops": [ { "offset": 0.0, "color": "#4D7A2A" }, { "offset": 1.0, "color": "#1F1914" } ]
                        }
                    }
                ]
            }
        }"##;
        let svg = render_dolly_poster_svg(spec_json, Some(0.5), false).expect("render gradients/masks/shadows");
        assert!(svg.contains("<linearGradient id=\"g1\""));
        assert!(svg.contains("<radialGradient id=\"rg1\""));
        assert!(svg.contains("<mask id=\"m1\""));
        assert!(svg.contains("<filter id=\"dolly_shadow_"));
        assert!(svg.contains("font-family=\"PingFang SC, SF Pro Text, sans-serif\""));
        assert!(!svg.contains("@font-face"));
        assert!(!svg.contains("https://"));
    }

    #[test]
    fn spring_easing_and_keyframes_stay_finite_on_degenerate_inputs() {
        assert_eq!(eval_easing(EaseKind::Linear, f64::NAN), 0.0);
        let extreme = SpringConfig {
            mass: 1.0,
            stiffness: 1.0,
            damping: 1e200,
            from: 0.0,
            to: 100.0,
            delay: None,
        };
        assert!(eval_spring(&extreme, 1.0).is_finite());
        let inf_k = SpringConfig {
            stiffness: f64::INFINITY,
            ..extreme
        };
        assert!(eval_spring(&inf_k, 1.0).is_finite());

        let kfs = [
            Keyframe {
                t: 0.0,
                value: 10.0,
                ease: EaseKind::Linear,
            },
            Keyframe {
                t: f64::NAN,
                value: 999.0,
                ease: EaseKind::Linear,
            },
            Keyframe {
                t: 1.0,
                value: 20.0,
                ease: EaseKind::Linear,
            },
        ];
        assert!((eval_keyframes(&kfs, 0.5) - 15.0).abs() < 1e-6);
    }
}
