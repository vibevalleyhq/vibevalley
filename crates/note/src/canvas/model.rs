use std::collections::{BTreeMap, HashMap};
use std::fmt;

use serde::{Deserialize, Serialize};
use serde_json::Value;

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(transparent)]
pub struct ElementId(pub String);

impl ElementId {
    pub fn new(id: impl Into<String>) -> Self {
        Self(id.into())
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for ElementId {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl From<&str> for ElementId {
    fn from(value: &str) -> Self {
        Self(value.to_owned())
    }
}

impl From<String> for ElementId {
    fn from(value: String) -> Self {
        Self(value)
    }
}

pub use v_core::geom::{Point2, Rect2, Vec2, rotate_point, rotated_bbox, unrotate_point};

/// Preserves unrecognized wire fields across codec round-trips without exposing JSON inside the engine.
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
#[serde(transparent)]
pub struct ExtraFields(pub BTreeMap<String, Value>);

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum GridStyle {
    #[default]
    Architectural,
    Dots,
    None,
}

#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
pub struct BoardMeta {
    pub title: String,
    pub grid: GridStyle,
    pub background: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum TextVariant {
    Title,
    Subtitle,
    Callout,
    #[default]
    Body,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum TextAlign {
    Left,
    #[default]
    Center,
    Right,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ShapeKind {
    #[default]
    Card,
    Sticky,
    Rect,
    Rounded,
    Diamond,
    Ellipse,
    Pill,
    Triangle,
    Cylinder,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum StrokeStyle {
    #[default]
    Solid,
    Dashed,
    Dotted,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum AnchorSide {
    N,
    #[default]
    E,
    S,
    W,
}

impl AnchorSide {
    pub const ALL: [AnchorSide; 4] = [AnchorSide::N, AnchorSide::E, AnchorSide::S, AnchorSide::W];

    pub fn as_str(self) -> &'static str {
        match self {
            Self::N => "n",
            Self::E => "e",
            Self::S => "s",
            Self::W => "w",
        }
    }

    pub fn parse(raw: &str) -> Option<Self> {
        match raw.trim().to_ascii_lowercase().as_str() {
            "n" | "top" => Some(Self::N),
            "e" | "right" => Some(Self::E),
            "s" | "bottom" => Some(Self::S),
            "w" | "left" => Some(Self::W),
            _ => None,
        }
    }

    pub fn normal(self) -> Vec2 {
        match self {
            Self::N => Vec2::new(0.0, -1.0),
            Self::E => Vec2::new(1.0, 0.0),
            Self::S => Vec2::new(0.0, 1.0),
            Self::W => Vec2::new(-1.0, 0.0),
        }
    }
}

pub fn anchor_point(rect: Rect2, side: AnchorSide) -> Point2 {
    match side {
        AnchorSide::N => Point2::new(rect.x + rect.w * 0.5, rect.y),
        AnchorSide::E => Point2::new(rect.x + rect.w, rect.y + rect.h * 0.5),
        AnchorSide::S => Point2::new(rect.x + rect.w * 0.5, rect.y + rect.h),
        AnchorSide::W => Point2::new(rect.x, rect.y + rect.h * 0.5),
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub enum WbFill {
    #[default]
    Default,
    Sun,
    Peach,
    Leaf,
    Water,
    Lavender,
    Berry,
    Side,
    Custom(String),
}

impl WbFill {
    pub const PRESETS: [WbFill; 8] = [
        WbFill::Default,
        WbFill::Sun,
        WbFill::Peach,
        WbFill::Leaf,
        WbFill::Water,
        WbFill::Lavender,
        WbFill::Berry,
        WbFill::Side,
    ];

    pub fn as_str(&self) -> &str {
        match self {
            Self::Default => "default",
            Self::Sun => "sun",
            Self::Peach => "peach",
            Self::Leaf => "leaf",
            Self::Water => "water",
            Self::Lavender => "lavender",
            Self::Berry => "berry",
            Self::Side => "side",
            Self::Custom(s) => s.as_str(),
        }
    }

    pub fn from_wire(raw: &str) -> Self {
        match raw.trim().to_ascii_lowercase().as_str() {
            "" | "default" | "page" | "white" => Self::Default,
            "sun" | "wheat" | "amber" | "yellow" => Self::Sun,
            "peach" | "orange" => Self::Peach,
            "leaf" | "green" | "ok" => Self::Leaf,
            "water" | "blue" => Self::Water,
            "lavender" | "purple" => Self::Lavender,
            "berry" | "red" | "bad" => Self::Berry,
            "side" | "muted" | "neutral" => Self::Side,
            _ => Self::Custom(raw.trim().to_owned()),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub enum ArrowEndpoint {
    Bound { id: ElementId, side: Option<AnchorSide> },
    Free(Point2),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ArrowCurve {
    #[default]
    Smooth,
    Orthogonal,
    Straight,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ArrowHead {
    #[default]
    Arrow,
    None,
    Diamond,
    Dot,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum MilestoneKind {
    #[default]
    Major,
    Minor,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct TimelineMilestone {
    pub t: Option<f64>,
    pub pos: Option<Point2>,
    pub label: String,
    pub kind: MilestoneKind,
    pub tone: Option<String>,
    pub caption: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
pub struct StrokePoint {
    pub x: f64,
    pub y: f64,
    pub pressure: f32,
}

impl StrokePoint {
    pub const fn new(x: f64, y: f64, pressure: f32) -> Self {
        Self { x, y, pressure }
    }

    pub const fn point2(self) -> Point2 {
        Point2::new(self.x, self.y)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum InkMode {
    #[default]
    Pen,
    Highlighter,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub enum ElementKind {
    Text {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        variant: TextVariant,
        label: String,
        highlight: Option<String>,
        icon: Option<String>,
        align: TextAlign,
        font_size: Option<f32>,
        fill: Option<WbFill>,
        color: Option<String>,
    },
    Shape {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        shape: ShapeKind,
        title: String,
        body: String,
        fill: WbFill,
        stroke: Option<String>,
        stroke_style: StrokeStyle,
        corner_radius: Option<f32>,
        sticker: Option<String>,
        sticker_svg: Option<String>,
        badge: Option<String>,
        align: TextAlign,
    },
    Container {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        title: String,
        fill: WbFill,
        stroke: Option<String>,
        collapsed: bool,
    },
    Timeline {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        fill: WbFill,
        points: Vec<Point2>,
        milestones: Vec<TimelineMilestone>,
    },
    Arrow {
        from: ArrowEndpoint,
        to: ArrowEndpoint,
        bends: Vec<Point2>,
        curve: ArrowCurve,
        style: StrokeStyle,
        start_head: ArrowHead,
        end_head: ArrowHead,
        stroke: Option<String>,
        stroke_width: f32,
        label: Option<String>,
    },
    Path {
        points: Vec<StrokePoint>,
        stroke: String,
        stroke_width: f32,
        mode: InkMode,
    },
    Sticker {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        sticker: String,
        svg: Option<String>,
        label: Option<String>,
    },
    Svg {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        svg: String,
        label: Option<String>,
    },
    Image {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        attachment_id: Option<String>,
        uri: String,
        alt: Option<String>,
        crop: Option<Rect2>,
    },
    Table {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        headers: Vec<String>,
        rows: Vec<Vec<String>>,
        fill: WbFill,
    },
    Claim {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        label: String,
        agent_id: Option<String>,
        status: Option<String>,
    },
    HtmlEmbed {
        x: f64,
        y: f64,
        w: f64,
        h: f64,
        html: String,
        title: Option<String>,
    },
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ElementRecord {
    pub id: ElementId,
    pub rev: i64,
    pub z: i32,
    pub locked: bool,
    pub group_id: Option<String>,
    pub parent_id: Option<ElementId>,
    pub rotation_deg: f64,
    pub opacity: f32,
    pub kind: ElementKind,
    pub extra: ExtraFields,
}

impl ElementRecord {
    pub fn new(id: impl Into<ElementId>, kind: ElementKind) -> Self {
        Self {
            id: id.into(),
            rev: 0,
            z: 0,
            locked: false,
            group_id: None,
            parent_id: None,
            rotation_deg: 0.0,
            opacity: 1.0,
            kind,
            extra: ExtraFields::default(),
        }
    }

    pub fn is_container(&self) -> bool {
        matches!(self.kind, ElementKind::Container { .. })
    }

    pub fn is_arrow(&self) -> bool {
        matches!(self.kind, ElementKind::Arrow { .. })
    }

    pub fn primary_label(&self) -> &str {
        match &self.kind {
            ElementKind::Text { label, .. } => label.as_str(),
            ElementKind::Shape { title, body, .. } => {
                if !title.is_empty() {
                    title.as_str()
                } else {
                    body.as_str()
                }
            }
            ElementKind::Container { title, .. } => title.as_str(),
            ElementKind::Timeline { milestones, .. } => milestones.first().map_or("Timeline", |m| m.label.as_str()),
            ElementKind::Arrow { label, .. } => label.as_deref().unwrap_or(""),
            ElementKind::Path { .. } => "Ink stroke",
            ElementKind::Sticker { label, sticker, .. } => label.as_deref().unwrap_or(sticker.as_str()),
            ElementKind::Svg { label, .. } => label.as_deref().unwrap_or("SVG"),
            ElementKind::Image { alt, uri, .. } => alt.as_deref().unwrap_or(uri.as_str()),
            ElementKind::Table { headers, .. } => headers.first().map_or("Table", String::as_str),
            ElementKind::Claim { label, .. } => label.as_str(),
            ElementKind::HtmlEmbed { title, .. } => title.as_deref().unwrap_or("Embed"),
        }
    }

    pub fn bbox(&self, lookup: &HashMap<ElementId, Rect2>) -> Rect2 {
        match &self.kind {
            ElementKind::Text { x, y, w, h, .. }
            | ElementKind::Shape { x, y, w, h, .. }
            | ElementKind::Container { x, y, w, h, .. }
            | ElementKind::Sticker { x, y, w, h, .. }
            | ElementKind::Svg { x, y, w, h, .. }
            | ElementKind::Image { x, y, w, h, .. }
            | ElementKind::Table { x, y, w, h, .. }
            | ElementKind::Claim { x, y, w, h, .. }
            | ElementKind::HtmlEmbed { x, y, w, h, .. } => Rect2::new(*x, *y, (*w).max(12.0), (*h).max(12.0)),
            ElementKind::Timeline { x, y, w, h, points, .. } => {
                if points.len() >= 2 {
                    let mut min_x = f64::INFINITY;
                    let mut min_y = f64::INFINITY;
                    let mut max_x = f64::NEG_INFINITY;
                    let mut max_y = f64::NEG_INFINITY;
                    for p in points {
                        min_x = min_x.min(p.x - 36.0);
                        min_y = min_y.min(p.y - 24.0);
                        max_x = max_x.max(p.x + 36.0);
                        max_y = max_y.max(p.y + 44.0);
                    }
                    Rect2::new(min_x, min_y, (max_x - min_x).max(40.0), (max_y - min_y).max(32.0))
                } else {
                    Rect2::new(*x, *y, (*w).max(80.0), (*h).max(32.0))
                }
            }
            ElementKind::Path { points, stroke_width, .. } => {
                if points.is_empty() {
                    return Rect2::ZERO;
                }
                let pad = f64::from((*stroke_width).max(2.0));
                let mut min_x = f64::INFINITY;
                let mut min_y = f64::INFINITY;
                let mut max_x = f64::NEG_INFINITY;
                let mut max_y = f64::NEG_INFINITY;
                for p in points {
                    min_x = min_x.min(p.x);
                    min_y = min_y.min(p.y);
                    max_x = max_x.max(p.x);
                    max_y = max_y.max(p.y);
                }
                Rect2::new(min_x - pad, min_y - pad, (max_x - min_x) + pad * 2.0, (max_y - min_y) + pad * 2.0)
            }
            ElementKind::Arrow { from, to, bends, .. } => {
                let mut pts = Vec::with_capacity(bends.len() + 2);
                if let Some(p) = resolve_endpoint_point(from, lookup) {
                    pts.push(p);
                }
                pts.extend(bends.iter().copied());
                if let Some(p) = resolve_endpoint_point(to, lookup) {
                    pts.push(p);
                }
                if pts.is_empty() {
                    return Rect2::ZERO;
                }
                let mut min_x = f64::INFINITY;
                let mut min_y = f64::INFINITY;
                let mut max_x = f64::NEG_INFINITY;
                let mut max_y = f64::NEG_INFINITY;
                for p in pts {
                    min_x = min_x.min(p.x);
                    min_y = min_y.min(p.y);
                    max_x = max_x.max(p.x);
                    max_y = max_y.max(p.y);
                }
                Rect2::new(min_x - 16.0, min_y - 16.0, (max_x - min_x).max(1.0) + 32.0, (max_y - min_y).max(1.0) + 32.0)
            }
        }
    }

    pub fn visual_bbox(&self, lookup: &HashMap<ElementId, Rect2>) -> Rect2 {
        let base = self.bbox(lookup);
        let mut rect = match &self.kind {
            ElementKind::Shape { sticker, sticker_svg, .. } if sticker.is_some() || sticker_svg.is_some() => {
                Rect2::new(base.x, base.y - 32.0, base.w, base.h + 32.0)
            }
            _ => base,
        };
        if self.rotation_deg.abs() > 1e-4 && !self.is_arrow() {
            rect = rotated_bbox(rect, self.rotation_deg);
        }
        rect
    }

    pub fn set_bounds(&mut self, rect: Rect2) -> bool {
        let w = rect.w.max(12.0);
        let h = rect.h.max(12.0);
        match &mut self.kind {
            ElementKind::Text { x, y, w: ew, h: eh, .. }
            | ElementKind::Shape { x, y, w: ew, h: eh, .. }
            | ElementKind::Container { x, y, w: ew, h: eh, .. }
            | ElementKind::Sticker { x, y, w: ew, h: eh, .. }
            | ElementKind::Svg { x, y, w: ew, h: eh, .. }
            | ElementKind::Image { x, y, w: ew, h: eh, .. }
            | ElementKind::Table { x, y, w: ew, h: eh, .. }
            | ElementKind::Claim { x, y, w: ew, h: eh, .. }
            | ElementKind::HtmlEmbed { x, y, w: ew, h: eh, .. } => {
                *x = rect.x;
                *y = rect.y;
                *ew = w;
                *eh = h;
                true
            }
            ElementKind::Timeline {
                x, y, w: ew, h: eh, points, ..
            } => {
                let old = if points.len() >= 2 {
                    let mut min_x = f64::INFINITY;
                    let mut min_y = f64::INFINITY;
                    let mut max_x = f64::NEG_INFINITY;
                    let mut max_y = f64::NEG_INFINITY;
                    for p in points.iter() {
                        min_x = min_x.min(p.x);
                        min_y = min_y.min(p.y);
                        max_x = max_x.max(p.x);
                        max_y = max_y.max(p.y);
                    }
                    Rect2::new(min_x, min_y, (max_x - min_x).max(1.0), (max_y - min_y).max(1.0))
                } else {
                    Rect2::new(*x, *y, (*ew).max(1.0), (*eh).max(1.0))
                };
                for p in points.iter_mut() {
                    p.x = rect.x + ((p.x - old.x) / old.w) * w;
                    p.y = rect.y + ((p.y - old.y) / old.h) * h;
                }
                *x = rect.x;
                *y = rect.y;
                *ew = w;
                *eh = h;
                true
            }
            ElementKind::Path { points, .. } => {
                if points.is_empty() {
                    return false;
                }
                let mut min_x = f64::INFINITY;
                let mut min_y = f64::INFINITY;
                let mut max_x = f64::NEG_INFINITY;
                let mut max_y = f64::NEG_INFINITY;
                for p in points.iter() {
                    min_x = min_x.min(p.x);
                    min_y = min_y.min(p.y);
                    max_x = max_x.max(p.x);
                    max_y = max_y.max(p.y);
                }
                let ow = (max_x - min_x).max(1.0);
                let oh = (max_y - min_y).max(1.0);
                for p in points.iter_mut() {
                    p.x = rect.x + ((p.x - min_x) / ow) * w;
                    p.y = rect.y + ((p.y - min_y) / oh) * h;
                }
                true
            }
            ElementKind::Arrow { .. } => false,
        }
    }

    pub fn translate(&mut self, dx: f64, dy: f64) {
        match &mut self.kind {
            ElementKind::Text { x, y, .. }
            | ElementKind::Shape { x, y, .. }
            | ElementKind::Container { x, y, .. }
            | ElementKind::Sticker { x, y, .. }
            | ElementKind::Svg { x, y, .. }
            | ElementKind::Image { x, y, .. }
            | ElementKind::Table { x, y, .. }
            | ElementKind::Claim { x, y, .. }
            | ElementKind::HtmlEmbed { x, y, .. } => {
                *x += dx;
                *y += dy;
            }
            ElementKind::Timeline { x, y, points, milestones, .. } => {
                *x += dx;
                *y += dy;
                for p in points {
                    p.x += dx;
                    p.y += dy;
                }
                for m in milestones {
                    if let Some(pos) = &mut m.pos {
                        pos.x += dx;
                        pos.y += dy;
                    }
                }
            }
            ElementKind::Path { points, .. } => {
                for p in points {
                    p.x += dx;
                    p.y += dy;
                }
            }
            ElementKind::Arrow { from, to, bends, .. } => {
                if let ArrowEndpoint::Free(p) = from {
                    p.x += dx;
                    p.y += dy;
                }
                if let ArrowEndpoint::Free(p) = to {
                    p.x += dx;
                    p.y += dy;
                }
                for p in bends {
                    p.x += dx;
                    p.y += dy;
                }
            }
        }
    }
    pub fn rect(&self) -> Option<Rect2> {
        let (x, y, w, h) = match &self.kind {
            ElementKind::Text { x, y, w, h, .. }
            | ElementKind::Shape { x, y, w, h, .. }
            | ElementKind::Container { x, y, w, h, .. }
            | ElementKind::Timeline { x, y, w, h, .. }
            | ElementKind::Sticker { x, y, w, h, .. }
            | ElementKind::Svg { x, y, w, h, .. }
            | ElementKind::Image { x, y, w, h, .. }
            | ElementKind::Table { x, y, w, h, .. }
            | ElementKind::Claim { x, y, w, h, .. }
            | ElementKind::HtmlEmbed { x, y, w, h, .. } => (*x, *y, (*w).max(12.0), (*h).max(12.0)),
            ElementKind::Arrow { .. } | ElementKind::Path { .. } => return None,
        };
        (x.is_finite() && y.is_finite() && w.is_finite() && h.is_finite()).then(|| Rect2::new(x, y, w, h))
    }

    pub fn display_title(&self) -> String {
        let candidate = match &self.kind {
            ElementKind::Container { title, .. } => title.as_str(),
            ElementKind::Shape { title, .. } => title.as_str(),
            ElementKind::Text { label, .. } => label.as_str(),
            ElementKind::Arrow { label, .. } => label.as_deref().unwrap_or(""),
            ElementKind::Image { alt, .. } => alt.as_deref().unwrap_or(""),
            ElementKind::Sticker { label, .. } | ElementKind::Svg { label, .. } => label.as_deref().unwrap_or(""),
            ElementKind::Claim { label, .. } => label.as_str(),
            ElementKind::HtmlEmbed { title, .. } => title.as_deref().unwrap_or(""),
            ElementKind::Timeline { milestones, .. } => milestones.first().map_or("", |m| m.label.as_str()),
            ElementKind::Table { headers, .. } => headers.first().map_or("", String::as_str),
            ElementKind::Path { .. } => "",
        };
        let trimmed = candidate.trim();
        if !trimmed.is_empty() {
            return trimmed.to_owned();
        }
        self.id.0.trim().to_owned()
    }
}

fn resolve_endpoint_point(ep: &ArrowEndpoint, lookup: &HashMap<ElementId, Rect2>) -> Option<Point2> {
    match ep {
        ArrowEndpoint::Free(pt) => Some(*pt),
        ArrowEndpoint::Bound { id, side } => lookup.get(id).map(|rect| {
            let s = side.unwrap_or(AnchorSide::E);
            anchor_point(*rect, s)
        }),
    }
}

pub use super::presence::{Presence, PresenceColor, PresenceKind, PresenceViewport};

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
pub struct BoardViewport {
    pub x: f64,
    pub y: f64,
    pub zoom: f64,
}

impl Default for BoardViewport {
    fn default() -> Self {
        Self { x: 0.0, y: 0.0, zoom: 1.0 }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub struct BoardDoc {
    pub version: i64,
    pub theme: Option<String>,
    pub viewport: BoardViewport,
    pub meta: BoardMeta,
    pub elements: Vec<ElementRecord>,
    pub presences: Vec<Presence>,
    pub seq: i64,
    pub extra: ExtraFields,
}

impl Default for BoardDoc {
    fn default() -> Self {
        Self {
            version: super::CANVAS_SCHEMA_VERSION,
            theme: Some("warm".to_owned()),
            viewport: BoardViewport::default(),
            meta: BoardMeta::default(),
            elements: Vec::new(),
            presences: Vec::new(),
            seq: 0,
            extra: ExtraFields::default(),
        }
    }
}

impl BoardDoc {
    pub fn new(title: impl Into<String>) -> Self {
        Self {
            meta: BoardMeta {
                title: title.into(),
                grid: GridStyle::Architectural,
                background: None,
            },
            ..Self::default()
        }
    }

    pub fn rect_lookup(&self) -> HashMap<ElementId, Rect2> {
        let mut map = HashMap::with_capacity(self.elements.len());
        // Pass 1 collects non-arrow rects so arrows referencing elements resolve accurately.
        for el in &self.elements {
            if !el.is_arrow() {
                map.insert(el.id.clone(), el.bbox(&map));
            }
        }
        map
    }

    pub fn element(&self, id: &ElementId) -> Option<&ElementRecord> {
        self.elements.iter().find(|e| &e.id == id)
    }

    pub fn element_mut(&mut self, id: &ElementId) -> Option<&mut ElementRecord> {
        self.elements.iter_mut().find(|e| &e.id == id)
    }

    pub fn element_str(&self, id: &str) -> Option<&ElementRecord> {
        self.elements.iter().find(|e| e.id.0 == id)
    }

    pub fn element_str_mut(&mut self, id: &str) -> Option<&mut ElementRecord> {
        self.elements.iter_mut().find(|e| e.id.0 == id)
    }

    pub fn contains_id(&self, id: &str) -> bool {
        self.elements.iter().any(|e| e.id.0 == id)
    }

    pub fn upsert_element(&mut self, el: ElementRecord) {
        if let Some(existing) = self.elements.iter_mut().find(|e| e.id == el.id) {
            *existing = el;
        } else {
            self.elements.push(el);
        }
    }

    pub fn remove_element(&mut self, id: &str) -> Option<ElementRecord> {
        let idx = self.elements.iter().position(|e| e.id.0 == id)?;
        Some(self.elements.remove(idx))
    }

    pub fn element_rect(&self, id: &str) -> Option<Rect2> {
        self.element_str(id).and_then(ElementRecord::rect)
    }

    pub fn top_level_rects(&self) -> Vec<(String, bool, Rect2)> {
        self.elements
            .iter()
            .filter_map(|el| {
                let is_container = el.is_container();
                if el.parent_id.is_some() && !is_container {
                    return None;
                }
                Some((el.id.0.clone(), is_container, el.rect()?))
            })
            .collect()
    }

    pub fn child_rects(&self, frame_id: &str) -> Vec<Rect2> {
        self.elements
            .iter()
            .filter_map(|el| (el.parent_id.as_ref().map(ElementId::as_str) == Some(frame_id)).then(|| el.rect())?)
            .collect()
    }

    pub fn container_count(&self) -> usize {
        self.elements.iter().filter(|el| el.is_container()).count()
    }

    pub fn match_element_ids(&self, query: &str) -> Vec<String> {
        let needle = query.trim().to_ascii_lowercase();
        if needle.is_empty() {
            return Vec::new();
        }
        self.elements
            .iter()
            .filter(|el| {
                if el.id.0.to_ascii_lowercase().contains(&needle) || el.display_title().to_ascii_lowercase().contains(&needle) {
                    return true;
                }
                let extra_hit = match &el.kind {
                    ElementKind::Shape { body, .. } => body.to_ascii_lowercase().contains(&needle),
                    ElementKind::Image { uri, .. } => uri.to_ascii_lowercase().contains(&needle),
                    ElementKind::Sticker { sticker, .. } => sticker.to_ascii_lowercase().contains(&needle),
                    _ => false,
                };
                extra_hit
                    || el
                        .extra
                        .0
                        .get("name")
                        .and_then(Value::as_str)
                        .is_some_and(|s| s.to_ascii_lowercase().contains(&needle))
            })
            .map(|el| el.id.0.clone())
            .collect()
    }

    pub fn sort_by_z(&mut self) {
        self.elements.sort_by_key(|e| (e.z, e.id.0.clone()));
    }

    pub fn next_z(&self) -> i32 {
        self.elements.iter().map(|e| e.z).max().unwrap_or(0) + 1
    }

    pub fn content_bounds(&self) -> Option<Rect2> {
        if self.elements.is_empty() {
            return None;
        }
        let lookup = self.rect_lookup();
        let mut iter = self.elements.iter().map(|e| e.visual_bbox(&lookup)).filter(|r| r.w > 0.0 || r.h > 0.0);
        let mut acc = iter.next()?;
        for rect in iter {
            acc = acc.union(rect);
        }
        Some(acc)
    }
}
