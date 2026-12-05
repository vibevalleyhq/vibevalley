use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::Value;

use super::super::model::{
    AnchorSide, ArrowCurve, ArrowEndpoint, ArrowHead, ElementId, Point2, PresenceViewport, Rect2, ShapeKind, StrokeStyle, TextAlign, TextVariant,
};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WhiteboardEntryKind {
    Text,
    Json,
    Asset,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WhiteboardEntryOp {
    Set,
    Patch,
    Delete,
    Copy,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WhiteboardEntry {
    #[serde(alias = "artifactId", alias = "artifact_id", default)]
    pub note_id: String,
    pub path: String,
    pub kind: WhiteboardEntryKind,
    pub mime: String,
    pub size: i64,
    pub rev: i64,
    pub updated_by: String,
    pub updated: i64,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub value: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub attachment_id: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WhiteboardWriteInput {
    pub op: WhiteboardEntryOp,
    pub path: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub kind: Option<WhiteboardEntryKind>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub value: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub from: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub mime: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub if_rev: Option<i64>,
}

#[derive(Debug, Clone, thiserror::Error)]
pub enum CodecError {
    #[error("json error: {0}")]
    Json(String),
    #[error("missing element id at path {0}")]
    MissingId(String),
}

#[derive(Debug, Clone, Deserialize, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub(super) struct WireMeta {
    pub(super) title: Option<String>,
    pub(super) grid: Option<GridWire>,
    pub(super) background: Option<String>,
    #[serde(flatten)]
    pub(super) extra: BTreeMap<String, Value>,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(untagged)]
pub(super) enum GridWire {
    Bool(bool),
    Name(String),
}

#[derive(Debug, Clone, Deserialize, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct WirePresence {
    pub id: Option<String>,
    pub name: Option<String>,
    pub color: Option<String>,
    pub kind: Option<String>,
    pub x: Option<f64>,
    pub y: Option<f64>,
    pub w: Option<f64>,
    pub h: Option<f64>,
    pub status: Option<String>,
    #[serde(default)]
    pub selected_ids: Vec<String>,
    pub viewport: Option<PresenceViewport>,
    pub updated_at: Option<i64>,
    #[serde(default)]
    pub hide_label: bool,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(untagged)]
pub(super) enum WireEndpoint {
    Bound { id: String, side: Option<String> },
    Free { x: f64, y: f64 },
    BoundId(String),
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct WireMilestone {
    pub(super) t: Option<f64>,
    pub(super) x: Option<f64>,
    pub(super) y: Option<f64>,
    #[serde(default)]
    pub(super) label: String,
    pub(super) kind: Option<String>,
    pub(super) tone: Option<String>,
    pub(super) caption: Option<String>,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
pub(super) struct WirePoint {
    pub(super) x: f64,
    pub(super) y: f64,
    pub(super) pressure: Option<f32>,
}

#[derive(Debug, Clone, Deserialize, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub(super) struct WireElement {
    pub(super) id: Option<String>,
    #[serde(rename = "type", default)]
    pub(super) kind_name: String,
    pub(super) shape: Option<String>,
    pub(super) variant: Option<String>,
    pub(super) x: Option<f64>,
    pub(super) y: Option<f64>,
    pub(super) w: Option<f64>,
    pub(super) h: Option<f64>,
    pub(super) z: Option<i32>,
    pub(super) locked: Option<bool>,
    pub(super) group_id: Option<String>,
    pub(super) parent_id: Option<String>,
    pub(super) rotation: Option<f64>,
    pub(super) opacity: Option<f32>,
    pub(super) label: Option<String>,
    pub(super) text: Option<String>,
    pub(super) title: Option<String>,
    pub(super) body: Option<String>,
    pub(super) subtitle: Option<String>,
    pub(super) highlight: Option<String>,
    pub(super) icon: Option<String>,
    pub(super) badge: Option<String>,
    pub(super) align: Option<String>,
    pub(super) font_size: Option<f32>,
    pub(super) fill: Option<String>,
    pub(super) color: Option<String>,
    pub(super) stroke: Option<String>,
    pub(super) stroke_width: Option<f32>,
    pub(super) corner_radius: Option<f32>,
    pub(super) sticker: Option<String>,
    pub(super) sticker_svg: Option<String>,
    pub(super) svg: Option<String>,
    pub(super) html: Option<String>,
    pub(super) attachment_id: Option<String>,
    pub(super) uri: Option<String>,
    pub(super) alt: Option<String>,
    pub(super) crop: Option<Rect2>,
    pub(super) collapsed: Option<bool>,
    pub(super) curve: Option<String>,
    pub(super) style: Option<String>,
    pub(super) head: Option<String>,
    pub(super) start_head: Option<String>,
    pub(super) end_head: Option<String>,
    pub(super) from: Option<WireEndpoint>,
    pub(super) to: Option<WireEndpoint>,
    pub(super) bends: Option<Vec<WirePoint>>,
    pub(super) points: Option<Vec<WirePoint>>,
    pub(super) milestones: Option<Vec<WireMilestone>>,
    pub(super) headers: Option<Vec<String>>,
    pub(super) rows: Option<Vec<Vec<String>>>,
    pub(super) mode: Option<String>,
    pub(super) agent_id: Option<String>,
    pub(super) status: Option<String>,
    #[serde(flatten)]
    pub(super) extra: BTreeMap<String, Value>,
}

pub(crate) fn compact_json(value: Value) -> Value {
    match value {
        Value::Object(map) => {
            let cleaned: serde_json::Map<String, Value> = map.into_iter().filter(|(_, v)| !v.is_null()).map(|(k, v)| (k, compact_json(v))).collect();
            Value::Object(cleaned)
        }
        Value::Array(arr) => Value::Array(arr.into_iter().map(compact_json).collect()),
        other => other,
    }
}

pub(super) fn json_merge_diff(before: &Value, after: &Value) -> Value {
    let (Value::Object(prev), Value::Object(next)) = (before, after) else {
        return after.clone();
    };
    let mut patch = serde_json::Map::new();
    for k in prev.keys() {
        if !next.contains_key(k) {
            patch.insert(k.clone(), Value::Null);
        }
    }
    for (k, next_v) in next {
        match prev.get(k) {
            Some(prev_v) if prev_v == next_v => {}
            Some(prev_v) if prev_v.is_object() && next_v.is_object() => {
                patch.insert(k.clone(), json_merge_diff(prev_v, next_v));
            }
            _ => {
                patch.insert(k.clone(), next_v.clone());
            }
        }
    }
    Value::Object(patch)
}

pub(super) fn decode_endpoint(ep: Option<WireEndpoint>) -> Option<ArrowEndpoint> {
    match ep? {
        WireEndpoint::Bound { id, side } => Some(ArrowEndpoint::Bound {
            id: ElementId::new(id),
            side: side.as_deref().and_then(AnchorSide::parse),
        }),
        WireEndpoint::Free { x, y } => Some(ArrowEndpoint::Free(Point2::new(x, y))),
        WireEndpoint::BoundId(id) if !id.trim().is_empty() => Some(ArrowEndpoint::Bound {
            id: ElementId::new(id.trim()),
            side: None,
        }),
        WireEndpoint::BoundId(_) => None,
    }
}

pub(super) fn encode_endpoint(ep: &ArrowEndpoint) -> WireEndpoint {
    match ep {
        ArrowEndpoint::Bound { id, side } => WireEndpoint::Bound {
            id: id.0.clone(),
            side: side.map(|s| s.as_str().to_owned()),
        },
        ArrowEndpoint::Free(pt) => WireEndpoint::Free { x: pt.x, y: pt.y },
    }
}

macro_rules! codec_enum {
    (
        $parse_fn:ident / $str_fn:ident : $ty:ty, default = $default:expr => {
            $( $variant:ident => $wire:literal $(| $alias:literal)* ),+ $(,)?
        }
    ) => {
        pub(crate) fn $parse_fn(raw: Option<&str>) -> $ty {
            match raw.map(str::trim).unwrap_or("").to_ascii_lowercase().as_str() {
                $( $wire $(| $alias)* => <$ty>::$variant, )+
                _ => $default,
            }
        }

        pub(crate) fn $str_fn(v: $ty) -> &'static str {
            match v {
                $( <$ty>::$variant => $wire, )+
            }
        }
    };
}

codec_enum!(parse_align / align_str : TextAlign, default = TextAlign::Center => {
    Left => "left",
    Center => "center",
    Right => "right",
});

codec_enum!(parse_text_variant / text_variant_str : TextVariant, default = TextVariant::Body => {
    Title => "title",
    Subtitle => "subtitle",
    Callout => "callout",
    Body => "body",
});

codec_enum!(parse_shape_kind_opt / shape_str : ShapeKind, default = ShapeKind::Card => {
    Card => "card",
    Sticky => "sticky",
    Rect => "rect",
    Rounded => "rounded",
    Diamond => "diamond",
    Ellipse => "ellipse" | "circle",
    Pill => "pill",
    Triangle => "triangle",
    Cylinder => "cylinder",
});

pub(crate) fn parse_shape_kind(raw: &str) -> ShapeKind {
    parse_shape_kind_opt(Some(raw))
}

codec_enum!(parse_stroke_style / stroke_style_str : StrokeStyle, default = StrokeStyle::Solid => {
    Solid => "solid",
    Dashed => "dashed",
    Dotted => "dotted",
});

codec_enum!(parse_arrow_curve / arrow_curve_str : ArrowCurve, default = ArrowCurve::Smooth => {
    Smooth => "smooth",
    Orthogonal => "orthogonal" | "ortho",
    Straight => "straight",
});

pub(super) fn parse_arrow_head(raw: Option<&str>, fallback: ArrowHead) -> ArrowHead {
    match raw.map(str::trim).map(str::to_ascii_lowercase).as_deref() {
        Some("none") => ArrowHead::None,
        Some("diamond") => ArrowHead::Diamond,
        Some("dot") => ArrowHead::Dot,
        Some("arrow") => ArrowHead::Arrow,
        _ => fallback,
    }
}

pub(super) fn head_str(h: ArrowHead) -> &'static str {
    match h {
        ArrowHead::Arrow => "arrow",
        ArrowHead::None => "none",
        ArrowHead::Diamond => "diamond",
        ArrowHead::Dot => "dot",
    }
}
