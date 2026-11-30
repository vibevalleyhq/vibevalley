use nsh_core::prelude::*;

/// Camera viewport rectangle of a live whiteboard collaborator.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvWhiteboardPresenceViewport {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    pub zoom: Option<f64>,
}

/// One live collaborator presence passed directly into [`super::VvWhiteboard`] without JSON encoding.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvWhiteboardPresence {
    pub id: SharedString,
    pub name: SharedString,
    pub color: Option<SharedString>,
    pub kind: Option<SharedString>,
    pub x: Option<f64>,
    pub y: Option<f64>,
    pub w: Option<f64>,
    pub h: Option<f64>,
    pub status: Option<SharedString>,
    pub selected_ids: Option<Vec<SharedString>>,
    pub viewport: Option<VvWhiteboardPresenceViewport>,
    pub updated_at: Option<i64>,
    pub hide_label: Option<bool>,
}

/// Props of [`super::VvWhiteboard`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvWhiteboardProps {
    /// Raw text of the note's `structure/board.json`, decoded here once; empty reads as an empty board.
    pub board_json: Prop<SharedString>,
    /// Optional live collaborator presences (e.g. remote peers and working agents).
    #[prop(default)]
    pub presences: Prop<Vec<VvWhiteboardPresence>>,
    /// Optional base64-encoded Loro CRDT update or snapshot bytes for incremental replica sync.
    #[prop(default)]
    pub collab_update_b64: Prop<SharedString>,
    /// Monotonic artifact store sequence number reported by the server.
    #[prop(default)]
    pub seq: Prop<i64>,
    /// Board title used in default export filenames and accessibility labels.
    #[prop(default)]
    pub title: Prop<SharedString>,
    /// Disables local element mutations when `true` while preserving navigation, inspect, and export.
    #[prop(default)]
    pub read_only: Prop<bool>,
    /// UI locale code (`"zh"` or `"en"`) driving labels and template starter copy.
    #[prop(default)]
    pub locale: Prop<SharedString>,
}

/// One typed whiteboard directory write operation emitted in [`VvWhiteboardBatchEvent`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvWhiteboardWrite {
    /// Directory write operation (`"set"`, `"patch"`, `"delete"`, or `"copy"`).
    pub op: SharedString,
    /// Relative note file path (e.g. `"structure/board.json"`).
    pub path: SharedString,
    /// Optional file kind (`"text"`, `"json"`, or `"asset"`).
    pub kind: Option<SharedString>,
    /// Optional serialized file contents.
    pub value: Option<SharedString>,
    /// Optional source path for `"copy"` operations.
    pub from: Option<SharedString>,
    /// Optional MIME type for asset writes.
    pub mime: Option<SharedString>,
    /// Optional optimistic concurrency revision.
    pub if_rev: Option<u32>,
}

/// Payload emitted when local whiteboard edits need persistence via `artifact.file.write` or `artifact.collab.import`.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvWhiteboardBatchEvent {
    /// Typed list of whiteboard write operations for directory persistence.
    pub writes: Vec<VvWhiteboardWrite>,
    /// Base64-encoded incremental Loro CRDT update exported from the in-process replica.
    pub collab_update_b64: SharedString,
    /// Base64-encoded Loro `VersionVector` after the local replica commit.
    pub version_vector_b64: SharedString,
}

/// Payload emitted when the whiteboard selection changes.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvWhiteboardSelectionEvent {
    /// Selected element ID strings.
    pub ids: Vec<SharedString>,
    /// Number of currently selected elements.
    pub count: u32,
}

/// Payload emitted when the user asks the orchestrator about the current selection.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvWhiteboardChatEvent {
    /// Selected element IDs passed as view context.
    pub selected_ids: Vec<SharedString>,
}

/// Payload emitted when the user exports the whiteboard (`svg`, `png`, `json`, or `json-canvas`).
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvWhiteboardExportEvent {
    /// Export format identifier (`"svg"`, `"png"`, `"json"`, or `"json-canvas"`).
    pub format: SharedString,
    /// Suggested file name including extension.
    pub filename: SharedString,
    /// MIME type of `content` (`"image/svg+xml"`, `"image/png"`, `"application/json"`).
    pub mime: SharedString,
    /// Exported payload text (UTF-8 for SVG/JSON, base64-encoded binary for PNG).
    pub content: SharedString,
}

/// Payload emitted (throttled) when the local pointer moves in whiteboard world coordinates.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvWhiteboardCursorEvent {
    /// Local pointer X coordinate in world space.
    pub x: f64,
    /// Local pointer Y coordinate in world space.
    pub y: f64,
    /// Visible world viewport left X coordinate.
    pub viewport_x: f64,
    /// Visible world viewport top Y coordinate.
    pub viewport_y: f64,
    /// Visible world viewport width.
    pub viewport_w: f64,
    /// Visible world viewport height.
    pub viewport_h: f64,
    /// Current camera zoom factor (`1.0` = 100%).
    pub zoom: f64,
}

/// Payload emitted (throttled) when the local whiteboard camera viewport changes.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvWhiteboardViewportEvent {
    /// Visible world viewport left X coordinate.
    pub x: f64,
    /// Visible world viewport top Y coordinate.
    pub y: f64,
    /// Visible world viewport width.
    pub w: f64,
    /// Visible world viewport height.
    pub h: f64,
    /// Current camera zoom factor (`1.0` = 100%).
    pub zoom: f64,
}

/// Events emitted by [`super::VvWhiteboard`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvWhiteboardEvent {
    /// Local edits produced store writes and an incremental Loro replica delta for persistence.
    #[args(event)]
    Batch(VvWhiteboardBatchEvent),
    /// Active selection changed on the board.
    #[args(event)]
    SelectionChange(VvWhiteboardSelectionEvent),
    /// User clicked the native chat CTA to discuss or co-edit the board with the orchestrator.
    #[args(event)]
    OpenChat(VvWhiteboardChatEvent),
    /// User triggered SVG, 2x retina PNG, structured JSON, or JSON Canvas export.
    #[args(event)]
    Export(VvWhiteboardExportEvent),
    /// Local pointer moved over the canvas (throttled for live presence reporting).
    #[args(event)]
    CursorMove(VvWhiteboardCursorEvent),
    /// Local whiteboard camera viewport changed (throttled during pan/zoom, immediate on settle).
    #[args(event)]
    ViewportChange(VvWhiteboardViewportEvent),
}
