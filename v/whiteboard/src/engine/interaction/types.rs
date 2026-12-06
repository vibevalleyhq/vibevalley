use crate::engine::codec::WhiteboardWriteInput;
use crate::engine::hit::ResizeHandle8;
use crate::engine::model::{
    AnchorSide, ArrowCurve, ArrowEndpoint, ElementId, GridStyle, InkMode, Point2, Presence, PresenceKind, PresenceViewport, Rect2, ShapeKind, StrokePoint,
    StrokeStyle, WbFill,
};
use crate::engine::ops::ZOrderDir;
use crate::engine::snap::{AlignOp, DistributeAxis};
use crate::engine::templates::TemplateKind;

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub enum Tool {
    #[default]
    Select,
    Hand,
    Text,
    Callout,
    Container,
    Card,
    Sticky,
    Shape(ShapeKind),
    Pen,
    Highlighter,
    Eraser,
    Sticker(String),
    Arrow,
    Timeline,
    Table,
}

impl Tool {
    /// Stable lowercase identifier for VDP inspection and transition coverage reports.
    pub fn name(&self) -> &'static str {
        match self {
            Self::Select => "select",
            Self::Hand => "hand",
            Self::Text => "text",
            Self::Callout => "callout",
            Self::Container => "container",
            Self::Card => "card",
            Self::Sticky => "sticky",
            Self::Shape(ShapeKind::Rect) => "shape:rect",
            Self::Shape(ShapeKind::Rounded) => "shape:rounded",
            Self::Shape(ShapeKind::Pill) => "shape:pill",
            Self::Shape(ShapeKind::Diamond) => "shape:diamond",
            Self::Shape(ShapeKind::Ellipse) => "shape:ellipse",
            Self::Shape(ShapeKind::Triangle) => "shape:triangle",
            Self::Shape(ShapeKind::Cylinder) => "shape:cylinder",
            Self::Shape(ShapeKind::Sticky) => "shape:sticky",
            Self::Shape(ShapeKind::Card) => "shape:card",
            Self::Pen => "pen",
            Self::Highlighter => "highlighter",
            Self::Eraser => "eraser",
            Self::Sticker(_) => "sticker",
            Self::Arrow => "arrow",
            Self::Timeline => "timeline",
            Self::Table => "table",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct Modifiers {
    pub shift: bool,
    pub alt: bool,
    pub accel: bool,
    pub space: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum PointerButton {
    Primary,
    Secondary,
    Middle,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct PointerInput {
    pub screen_pos: Point2,
    pub clicks: u32,
    pub button: PointerButton,
    pub modifiers: Modifiers,
    pub pressure: f32,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ExportFormat {
    Svg,
    Png,
    Json,
    JsonCanvas,
}

#[derive(Debug, Clone, PartialEq)]
pub struct InlineEditTarget {
    pub id: ElementId,
    pub screen_rect: Rect2,
    pub title: String,
    pub body: String,
    pub milestone_index: Option<usize>,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct AnimatedPresencePose {
    pub x: f64,
    pub y: f64,
    pub w: Option<f64>,
    pub h: Option<f64>,
    pub viewport: Option<PresenceViewport>,
}

impl AnimatedPresencePose {
    pub fn from_presence(p: &Presence) -> Self {
        Self {
            x: p.x,
            y: p.y,
            w: p.w,
            h: p.h,
            viewport: p.viewport,
        }
    }

    pub fn region_rect(self, kind: PresenceKind) -> Option<Rect2> {
        let w = self.w.filter(|v| v.is_finite() && *v > 1.0)?;
        let h = self.h.filter(|v| v.is_finite() && *v > 1.0)?;
        if !self.x.is_finite() || !self.y.is_finite() || kind == PresenceKind::Viewport {
            return None;
        }
        Some(Rect2::new(self.x, self.y, w, h))
    }
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct AnimationStepResult {
    pub presence_moved: bool,
    pub camera_moved: bool,
    pub still_animating: bool,
}

/// Active entrance animation state for a newly appearing whiteboard element.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct ElementAppearState {
    /// Remaining stagger delay in seconds before entrance begins (`>= 0.0`).
    pub delay_secs: f32,
    /// Normalized animation progress in `[0.0, 1.0]` once `delay_secs` reaches `0.0`.
    pub progress: f32,
    /// Total duration of the entrance animation in seconds.
    pub duration_secs: f32,
}

impl ElementAppearState {
    pub fn new(delay_secs: f32, duration_secs: f32) -> Self {
        Self {
            delay_secs: delay_secs.max(0.0),
            progress: 0.0,
            duration_secs: duration_secs.max(0.01),
        }
    }

    pub fn is_finished(self) -> bool {
        self.delay_secs <= 0.0 && self.progress >= 0.999
    }

    /// Advances the animation by `dt_secs` and returns `true` when visible `progress` changed.
    pub fn advance(&mut self, dt_secs: f32) -> bool {
        let mut remaining = dt_secs.max(0.0);
        if self.delay_secs > 0.0 {
            if remaining <= self.delay_secs {
                self.delay_secs -= remaining;
                return false;
            }
            remaining -= self.delay_secs;
            self.delay_secs = 0.0;
        }
        let prev = self.progress;
        self.progress = (self.progress + remaining / self.duration_secs).min(1.0);
        (self.progress - prev).abs() > 1e-6 || self.is_finished()
    }
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub(super) struct PresenceGlide {
    pub(super) from: AnimatedPresencePose,
    pub(super) to: AnimatedPresencePose,
    pub(super) elapsed: f64,
    pub(super) duration: f64,
}

#[derive(Debug, Clone, PartialEq)]
pub enum ControllerEffect {
    FlushBatch(Vec<WhiteboardWriteInput>),
    SelectionChanged(Vec<ElementId>),
    ToolChanged(Tool),
    ViewportChanged {
        zoom: f64,
    },
    FollowChanged(Option<String>),
    OpenInlineEditor(InlineEditTarget),
    OpenContextMenu {
        screen_pos: Point2,
        world_pos: Point2,
        target_id: Option<ElementId>,
    },
    OpenChatWithSelection(Vec<ElementId>),
    RequestExport(ExportFormat),
    GridChanged(GridStyle),
    SketchModeChanged(bool),
    HistoryChanged {
        can_undo: bool,
        can_redo: bool,
    },
}

#[derive(Debug, Clone, PartialEq)]
pub enum BoardAction {
    Undo,
    Redo,
    DeleteSelection,
    DuplicateSelection,
    CopySelection,
    CutSelection,
    Paste,
    SelectAll,
    Align(AlignOp),
    Distribute(DistributeAxis),
    TidyGrid,
    Reorder(ZOrderDir),
    GroupSelection,
    UngroupSelection,
    ToggleLockSelection,
    WrapInContainer(String),
    FitToContent,
    ZoomToSelection,
    ResetZoom,
    ZoomBy(f64),
    SetGrid(GridStyle),
    SetSketchMode(bool),
    SetFillSelection(WbFill),
    SetShapeSelection(ShapeKind),
    SetArrowCurveSelection(ArrowCurve),
    SetStrokeStyleSelection(StrokeStyle),
    SetStickerSelection(Option<String>),
    ApplyTemplate(TemplateKind, bool),
    FollowActor(Option<String>),
    AskOrchestrator,
    Export(ExportFormat),
}

#[derive(Debug, Clone, PartialEq)]
pub enum InteractionMode {
    Idle,
    Panning {
        last_screen: Point2,
    },
    Marquee {
        start_world: Point2,
        cur_world: Point2,
    },
    Dragging {
        start_world: Point2,
        prev_world: Point2,
        anchor_rect: Rect2,
        ids: Vec<ElementId>,
        moved_any: bool,
        op_key: String,
    },
    Resizing {
        id: ElementId,
        handle: ResizeHandle8,
        start_rect: Rect2,
        start_world: Point2,
        changed: bool,
        op_key: String,
    },
    Rotating {
        id: ElementId,
        center: Point2,
        start_angle_deg: f64,
        initial_rotation_deg: f64,
        changed: bool,
        op_key: String,
    },
    DrawingBox {
        start_world: Point2,
        cur_world: Point2,
    },
    DrawingInk {
        points: Vec<StrokePoint>,
        mode: InkMode,
    },
    Erasing {
        points: Vec<Point2>,
        erased_ids: Vec<ElementId>,
    },
    ConnectingArrow {
        from: ArrowEndpoint,
        cur_world: Point2,
        snap_target: Option<(ElementId, AnchorSide, Point2)>,
    },
    DraggingArrowEndpoint {
        id: ElementId,
        is_start: bool,
        snap_target: Option<(ElementId, AnchorSide, Point2)>,
        op_key: String,
    },
    DraggingTimelineControl {
        id: ElementId,
        index: usize,
        op_key: String,
    },
    DraggingTimelineMilestone {
        id: ElementId,
        index: usize,
        op_key: String,
    },
}

impl InteractionMode {
    pub const ALL_NAMES: &'static [&'static str] = &[
        "idle",
        "panning",
        "marquee",
        "dragging",
        "resizing",
        "rotating",
        "drawing_box",
        "drawing_ink",
        "erasing",
        "connecting_arrow",
        "dragging_arrow_endpoint",
        "dragging_timeline_control",
        "dragging_timeline_milestone",
    ];

    /// Stable variant name for VDP state inspection and transition coverage tracking.
    pub fn name(&self) -> &'static str {
        match self {
            Self::Idle => "idle",
            Self::Panning { .. } => "panning",
            Self::Marquee { .. } => "marquee",
            Self::Dragging { .. } => "dragging",
            Self::Resizing { .. } => "resizing",
            Self::Rotating { .. } => "rotating",
            Self::DrawingBox { .. } => "drawing_box",
            Self::DrawingInk { .. } => "drawing_ink",
            Self::Erasing { .. } => "erasing",
            Self::ConnectingArrow { .. } => "connecting_arrow",
            Self::DraggingArrowEndpoint { .. } => "dragging_arrow_endpoint",
            Self::DraggingTimelineControl { .. } => "dragging_timeline_control",
            Self::DraggingTimelineMilestone { .. } => "dragging_timeline_milestone",
        }
    }
}
