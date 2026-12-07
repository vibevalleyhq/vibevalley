//! Authoritative whiteboard / spatial canvas IR ([`model::BoardDoc`]), canonical
//! codec ([`codec`]), anti-overlap layout ([`layout`]), curated 4-zone meeting
//! templates ([`template`]), meeting summary/CRDT projection ([`summary`]), and
//! live collaborator presence ([`presence`]).

mod layout;
mod summary;
mod template;

#[cfg(test)]
mod tests;

pub const BOARD_FILE_PATH: &str = "structure/board.json";
pub use v_whiteboard::engine::{CANVAS_SCHEMA_VERSION, codec, model, presence};

pub use codec::{
    CodecError, WhiteboardEntry, WhiteboardEntryKind, WhiteboardEntryOp, WhiteboardWriteInput, WirePresence, board_file_entries, decode_board_entries,
    decode_board_json, decode_element, decode_element_value, decode_meta, decode_presence, decode_presences_json, decode_presences_wire, encode_board_json,
    encode_board_meta_value, encode_element_delete, encode_element_json, encode_element_patch, encode_element_value, encode_element_write, encode_meta_write,
    encode_presence_write, grid_style_from_value, merge_live_presences, parse_board_json, viewport_from_value,
};
pub use layout::{AllocatedFrame, CanvasLayoutError, CanvasMutation, ElementPatch, add_sticky, allocate_frame, draw_flowchart, pin_image, rect_to_wire};
pub use model::{
    AnchorSide, ArrowCurve, ArrowEndpoint, ArrowHead, BoardDoc, BoardMeta, BoardViewport, ElementId, ElementKind, ElementRecord, ExtraFields, GridStyle,
    InkMode, MilestoneKind, Point2, Presence, PresenceColor, PresenceKind, PresenceViewport, Rect2, ShapeKind, StrokePoint, StrokeStyle, TextAlign,
    TextVariant, TimelineMilestone, Vec2, WbFill, anchor_point, rotate_point, rotated_bbox, unrotate_point,
};
pub use summary::{
    CanvasFlowEdgeSummary, CanvasFrameSummary, CanvasImageSummary, CanvasMeetingSummary, CanvasStickySummary, extract_deduped_todo_items,
    format_canvas_snapshot_for_voice, project_canvas_from_snapshot, render_meeting_minutes_markdown, summarize_canvas, sync_canvas_full_into_doc,
    sync_canvas_patches_into_doc,
};
pub use template::{AppliedTemplate, apply_meeting_template};
