//! Exhaustive strongly-typed native whiteboard control IDs and read-only VDP inspection bridge.
//!
//! Tracks exact window-space bounds of every currently rendered native GPUI whiteboard button
//! and exports a complete read-only snapshot (`WhiteboardView::debug_state`) so VDP scenarios
//! can drive real mouse/keyboard interactions and measure control + state-transition coverage.

use std::cell::RefCell;
use std::collections::BTreeMap;
use std::rc::Rc;

use gpui::{Bounds, IntoElement, Pixels, Styled as _, canvas};
use serde_json::{Value, json};
use v_whiteboard::engine::ElementKind;

use super::WhiteboardView;

/// Exhaustive catalog of every native GPUI interactive control inside [`WhiteboardView`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum WbControlId {
    // Bottom dock tools
    ToolSelect,
    ToolHand,
    ToolText,
    ToolContainer,
    ToolCard,
    ToolSticky,
    ToolRect,
    ToolArrow,
    ToolTimeline,
    ToolTable,
    ToolPen,
    ToolHighlighter,
    ToolEraser,
    ToolSticker,
    AskOrchestrator,
    LiveAssistant,

    // Contextual style bar
    FillDefault,
    FillSun,
    FillPeach,
    FillLeaf,
    FillWater,
    FillLavender,
    FillBerry,
    FillSide,
    CurveSmooth,
    CurveOrthogonal,
    CurveStraight,
    StrokeSolid,
    StrokeDashed,
    AlignLeft,
    AlignCenter,
    DistributeH,
    TidyGrid,
    Duplicate,
    Lock,
    Delete,

    // History bar
    Undo,
    Redo,

    // Zoom & minimap cluster
    Minimap,
    ZoomOut,
    ZoomReset,
    ZoomIn,
    FitToContent,
    CycleGrid,
    ToggleSketch,
    ToggleMinimap,

    // Context menu items
    CtxDuplicate,
    CtxFront,
    CtxBack,
    CtxGroup,
    CtxUngroup,
    CtxWrap,
    CtxDelete,
    CtxFit,
    CtxSelectAll,

    // Active inline text editor surface
    InlineEditor,
}

impl WbControlId {
    pub const ALL: &'static [Self] = &[
        Self::ToolSelect,
        Self::ToolHand,
        Self::ToolText,
        Self::ToolContainer,
        Self::ToolCard,
        Self::ToolSticky,
        Self::ToolRect,
        Self::ToolArrow,
        Self::ToolTimeline,
        Self::ToolTable,
        Self::ToolPen,
        Self::ToolHighlighter,
        Self::ToolEraser,
        Self::ToolSticker,
        Self::AskOrchestrator,
        Self::LiveAssistant,
        Self::FillDefault,
        Self::FillSun,
        Self::FillPeach,
        Self::FillLeaf,
        Self::FillWater,
        Self::FillLavender,
        Self::FillBerry,
        Self::FillSide,
        Self::CurveSmooth,
        Self::CurveOrthogonal,
        Self::CurveStraight,
        Self::StrokeSolid,
        Self::StrokeDashed,
        Self::AlignLeft,
        Self::AlignCenter,
        Self::DistributeH,
        Self::TidyGrid,
        Self::Duplicate,
        Self::Lock,
        Self::Delete,
        Self::Undo,
        Self::Redo,
        Self::Minimap,
        Self::ZoomOut,
        Self::ZoomReset,
        Self::ZoomIn,
        Self::FitToContent,
        Self::CycleGrid,
        Self::ToggleSketch,
        Self::ToggleMinimap,
        Self::CtxDuplicate,
        Self::CtxFront,
        Self::CtxBack,
        Self::CtxGroup,
        Self::CtxUngroup,
        Self::CtxWrap,
        Self::CtxDelete,
        Self::CtxFit,
        Self::CtxSelectAll,
        Self::InlineEditor,
    ];

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::ToolSelect => "wb-m-t-sel",
            Self::ToolHand => "wb-m-t-hand",
            Self::ToolText => "wb-m-t-text",
            Self::ToolContainer => "wb-m-t-frame",
            Self::ToolCard => "wb-m-t-card",
            Self::ToolSticky => "wb-m-t-sticky",
            Self::ToolRect => "wb-m-t-rect",
            Self::ToolArrow => "wb-m-t-arrow",
            Self::ToolTimeline => "wb-m-t-tl",
            Self::ToolTable => "wb-m-t-tbl",
            Self::ToolPen => "wb-m-t-pen",
            Self::ToolHighlighter => "wb-m-t-hi",
            Self::ToolEraser => "wb-m-t-era",
            Self::ToolSticker => "wb-m-t-stk",
            Self::AskOrchestrator => "wb-m-ask",
            Self::LiveAssistant => "wb-m-live-assistant",
            Self::FillDefault => "wb-m-fill-def",
            Self::FillSun => "wb-m-fill-sun",
            Self::FillPeach => "wb-m-fill-peach",
            Self::FillLeaf => "wb-m-fill-leaf",
            Self::FillWater => "wb-m-fill-water",
            Self::FillLavender => "wb-m-fill-lav",
            Self::FillBerry => "wb-m-fill-berry",
            Self::FillSide => "wb-m-fill-side",
            Self::CurveSmooth => "wb-m-curve-s",
            Self::CurveOrthogonal => "wb-m-curve-o",
            Self::CurveStraight => "wb-m-curve-l",
            Self::StrokeSolid => "wb-m-st-solid",
            Self::StrokeDashed => "wb-m-st-dash",
            Self::AlignLeft => "wb-m-al",
            Self::AlignCenter => "wb-m-ac",
            Self::DistributeH => "wb-m-dh",
            Self::TidyGrid => "wb-m-tidy",
            Self::Duplicate => "wb-m-dup",
            Self::Lock => "wb-m-lock",
            Self::Delete => "wb-m-del",
            Self::Undo => "wb-m-undo",
            Self::Redo => "wb-m-redo",
            Self::Minimap => "wb-metal-minimap",
            Self::ZoomOut => "wb-m-zout",
            Self::ZoomReset => "wb-m-zrst",
            Self::ZoomIn => "wb-m-zin",
            Self::FitToContent => "wb-m-fit",
            Self::CycleGrid => "wb-m-grid",
            Self::ToggleSketch => "wb-m-sketch",
            Self::ToggleMinimap => "wb-m-mm",
            Self::CtxDuplicate => "wb-m-ctx-dup",
            Self::CtxFront => "wb-m-ctx-front",
            Self::CtxBack => "wb-m-ctx-back",
            Self::CtxGroup => "wb-m-ctx-grp",
            Self::CtxUngroup => "wb-m-ctx-ungrp",
            Self::CtxWrap => "wb-m-ctx-wrap",
            Self::CtxDelete => "wb-m-ctx-del",
            Self::CtxFit => "wb-m-ctx-fit",
            Self::CtxSelectAll => "wb-m-ctx-all",
            Self::InlineEditor => "wb-inline-surface",
        }
    }
}

pub(super) type ControlBoundsMap = Rc<RefCell<BTreeMap<WbControlId, Bounds<Pixels>>>>;

/// Zero-overhead prepaint tracker child that records its parent container's window bounds.
pub(super) fn bounds_probe(id: WbControlId, map: &ControlBoundsMap) -> impl IntoElement {
    let map = Rc::clone(map);
    canvas(
        move |bounds, _, _| {
            map.borrow_mut().insert(id, bounds);
        },
        |_, _, _, _| {},
    )
    .absolute()
    .inset_0()
}

fn bounds_json(b: Bounds<Pixels>) -> Value {
    let x = f32::from(b.origin.x);
    let y = f32::from(b.origin.y);
    let w = f32::from(b.size.width);
    let h = f32::from(b.size.height);
    json!({
        "x": x,
        "y": y,
        "w": w,
        "h": h,
        "cx": x + w * 0.5,
        "cy": y + h * 0.5,
    })
}

impl WhiteboardView {
    /// Returns a read-only VDP debug snapshot of the native whiteboard controller, live elements,
    /// camera, and exact window-space bounds of every currently rendered native control.
    pub fn debug_state(&self) -> Value {
        let stage = self.stage_bounds.get();
        let (stage_ox, stage_oy) = stage.map_or((0.0_f64, 0.0_f64), |b| (f64::from(f32::from(b.origin.x)), f64::from(f32::from(b.origin.y))));
        let cam = self.controller.camera;

        let elements: Vec<Value> = self
            .controller
            .doc
            .elements
            .iter()
            .map(|el| {
                let bbox = el.bbox(&self.controller.lookup);
                let screen_x = stage_ox + bbox.x * cam.zoom + cam.pan_x;
                let screen_y = stage_oy + bbox.y * cam.zoom + cam.pan_y;
                let screen_w = bbox.w * cam.zoom;
                let screen_h = bbox.h * cam.zoom;
                let (kind_name, title, body, fill) = match &el.kind {
                    ElementKind::Shape { shape, title, body, fill, .. } => (
                        format!("shape:{shape:?}").to_ascii_lowercase(),
                        title.as_str(),
                        body.as_str(),
                        Some(fill.as_str()),
                    ),
                    ElementKind::Container { title, fill, .. } => ("container".to_owned(), title.as_str(), "", Some(fill.as_str())),
                    ElementKind::Text { label, fill, .. } => ("text".to_owned(), label.as_str(), "", fill.as_ref().map(|f| f.as_str())),
                    ElementKind::Arrow { label, .. } => ("arrow".to_owned(), label.as_deref().unwrap_or(""), "", None),
                    ElementKind::Path { .. } => ("path".to_owned(), "", "", None),
                    ElementKind::Sticker { sticker, .. } => ("sticker".to_owned(), sticker.as_str(), "", None),
                    ElementKind::Image { alt, .. } => ("image".to_owned(), alt.as_deref().unwrap_or(""), "", None),
                    ElementKind::Timeline { fill, .. } => ("timeline".to_owned(), "", "", Some(fill.as_str())),
                    ElementKind::Table { fill, .. } => ("table".to_owned(), "", "", Some(fill.as_str())),
                    ElementKind::Svg { label, .. } => ("svg".to_owned(), label.as_deref().unwrap_or(""), "", None),
                    ElementKind::Claim { .. } => ("claim".to_owned(), "", "", None),
                    ElementKind::HtmlEmbed { title, .. } => ("html_embed".to_owned(), title.as_deref().unwrap_or(""), "", None),
                };
                json!({
                    "id": el.id.0,
                    "kind": kind_name,
                    "x": bbox.x,
                    "y": bbox.y,
                    "w": bbox.w,
                    "h": bbox.h,
                    "screenX": screen_x,
                    "screenY": screen_y,
                    "screenW": screen_w,
                    "screenH": screen_h,
                    "screenCx": screen_x + screen_w * 0.5,
                    "screenCy": screen_y + screen_h * 0.5,
                    "locked": el.locked,
                    "groupId": el.group_id,
                    "rotationDeg": el.rotation_deg,
                    "title": title,
                    "body": body,
                    "fill": fill,
                })
            })
            .collect();

        let controls: serde_json::Map<String, Value> = self
            .control_bounds
            .borrow()
            .iter()
            .map(|(id, bounds)| (id.as_str().to_owned(), bounds_json(*bounds)))
            .collect();

        let all_controls: Vec<&'static str> = WbControlId::ALL.iter().map(|c| c.as_str()).collect();

        json!({
            "noteId": self.note_id,
            "title": self.title,
            "readOnly": self.read_only,
            "tool": self.controller.tool.name(),
            "mode": self.controller.mode.name(),
            "selectedIds": self.controller.selection.iter().map(|id| id.0.as_str()).collect::<Vec<_>>(),
            "hoveredId": self.controller.hovered.as_ref().map(|id| id.0.as_str()),
            "minimapOpen": self.minimap_open,
            "contextMenuOpen": self.context_menu.is_some(),
            "editing": self.inline_edit.as_ref().map(|ed| json!({
                "id": ed.id.0,
                "title": ed.title,
                "body": ed.body,
                "editingBody": ed.editing_body,
                "milestoneIndex": ed.milestone_index,
            })),
            "camera": {
                "panX": cam.pan_x,
                "panY": cam.pan_y,
                "zoom": cam.zoom,
            },
            "stageBounds": stage.map(bounds_json),
            "undoDepth": self.controller.history.undo_len(),
            "redoDepth": self.controller.history.redo_len(),
            "elementCount": self.controller.doc.elements.len(),
            "frameGen": self.frame_gen,
            "elements": elements,
            "controls": controls,
            "allControlIds": all_controls,
        })
    }
}
