//! Dolly 2D scene specification types and source validation.

use std::fmt;

use serde::{Deserialize, Serialize};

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

impl v_core::core::fault::Reportable for DollyError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        v_core::core::fault::ErrorClass::InvalidInput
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
    pub(super) fn resolve(&self) -> (f64, f64, f64, f64) {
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
    pub(super) fn xy(&self) -> (f64, f64) {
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

#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ShapePaint {
    #[serde(default)]
    pub fill: Option<DollyPaint>,
    #[serde(default)]
    pub stroke: Option<DollyPaint>,
    #[serde(default)]
    pub stroke_width: Option<AnimNumber>,
}

#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct StrokeStyle {
    #[serde(default)]
    pub stroke: Option<DollyPaint>,
    #[serde(default)]
    pub stroke_width: Option<AnimNumber>,
    #[serde(default)]
    pub start: Option<AnimNumber>,
    #[serde(default)]
    pub end: Option<AnimNumber>,
    #[serde(default)]
    pub line_dash: Option<Vec<f64>>,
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
        #[serde(flatten)]
        paint: ShapePaint,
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
        #[serde(flatten)]
        paint: ShapePaint,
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
        #[serde(flatten)]
        stroke_style: StrokeStyle,
    },
    Path {
        #[serde(flatten)]
        common: TransformCommon,
        d: String,
        #[serde(default)]
        fill: Option<DollyPaint>,
        #[serde(flatten)]
        stroke_style: StrokeStyle,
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
        #[serde(flatten)]
        stroke_style: StrokeStyle,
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

impl DollyNode {
    pub(super) fn common(&self) -> &TransformCommon {
        match self {
            Self::Node { common, .. }
            | Self::Layout { common, .. }
            | Self::Rect { common, .. }
            | Self::Circle { common, .. }
            | Self::Line { common, .. }
            | Self::Path { common, .. }
            | Self::CubicBezier { common, .. }
            | Self::Txt { common, .. }
            | Self::Img { common, .. }
            | Self::Svg { common, .. } => common,
        }
    }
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
