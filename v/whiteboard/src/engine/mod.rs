//! Pure-Rust collaborative infinite whiteboard engine (`v-whiteboard`).

pub mod codec;
#[cfg(feature = "paint")]
pub mod export;
#[cfg(feature = "paint")]
pub mod geometry;
#[cfg(feature = "paint")]
pub mod hit;
#[cfg(feature = "paint")]
pub mod ink;
#[cfg(feature = "paint")]
pub mod interaction;
#[cfg(feature = "paint")]
pub mod layout;
pub mod model;
#[cfg(feature = "paint")]
pub mod ops;
#[cfg(feature = "paint")]
pub mod paint;
pub mod presence;
#[cfg(feature = "paint")]
pub mod snap;
#[cfg(feature = "paint")]
pub mod spatial;
#[cfg(feature = "paint")]
pub mod stickers;
#[cfg(feature = "paint")]
pub mod templates;

/// Current canonical schema version persisted in whiteboard `structure/board.json` files.
pub const CANVAS_SCHEMA_VERSION: i64 = 1;

#[cfg(feature = "paint")]
pub use codec::import_json_canvas;
pub use codec::{
    BoardCodecError, CodecError, WhiteboardEntry, WhiteboardEntryKind, WhiteboardEntryOp, WhiteboardWriteInput, WirePresence, board_file_entries,
    decode_board_entries, decode_board_json, decode_element, decode_element_value, decode_meta, decode_presence, decode_presences_json, decode_presences_wire,
    encode_board_json, encode_board_meta_value, encode_element_delete, encode_element_json, encode_element_patch, encode_element_value, encode_element_write,
    encode_meta_write, encode_presence_write, grid_style_from_value, grid_style_str, merge_live_presences, parse_board_json, viewport_from_value,
};
#[cfg(feature = "paint")]
pub use export::{build_export_painter, export_json, export_json_canvas, export_svg};
#[cfg(feature = "paint")]
pub use geometry::{
    ArrowGeometry, Camera, CubicSegment, HeadShape, MAX_ZOOM, MIN_ZOOM, RouteShape, anchor_point, arrowhead_geometry, auto_anchor_sides, catmull_rom_cubics,
    cubics_to_svg_path, dist_sq_point_segment, distance_to_polyline, project_point_to_polyline, resolve_arrow_endpoints, rotate_point, rotated_bbox,
    route_arrow, sample_polyline, trim_polyline, trim_route_shape, trim_stroke_points, unrotate_point,
};
#[cfg(feature = "paint")]
pub use hit::{
    HitConfig, HitTarget, MarqueeMode, ResizeHandle8, anchor_port_pos, can_host_anchor_port, container_at_point, container_header_rect, expand_with_children,
    hit_test, marquee_select, point_near_polyline_segment, rotate_handle_pos, snap_anchor_endpoint,
};
#[cfg(feature = "paint")]
pub use ink::{build_ink_outline, simplify_stroke_points, strokes_hit_by_eraser};
#[cfg(feature = "paint")]
pub use interaction::{
    AnimatedPresencePose, AnimationStepResult, BoardAction, ControllerEffect, ElementAppearState, ExportFormat, InlineEditTarget, InteractionMode, Modifiers,
    PointerButton, PointerInput, Tool, WhiteboardController, ease_out_cubic, ease_out_spring, live_anchor_point,
};
#[cfg(feature = "paint")]
pub use layout::{
    CardTextLayout, HighlightSpan, TableLayout, layout_card, layout_table, locate_highlight_span, measure_text_span, resolve_arrow_label_positions, wrap_text,
};
pub use model::{
    AnchorSide, ArrowCurve, ArrowEndpoint, ArrowHead, BoardDoc, BoardMeta, BoardViewport, ElementId, ElementKind, ElementRecord, ExtraFields, GridStyle,
    InkMode, MilestoneKind, Point2, Presence, PresenceColor, PresenceKind, PresenceViewport, Rect2, ShapeKind, StrokePoint, StrokeStyle, TextAlign,
    TextVariant, TimelineMilestone, Vec2, WbFill,
};
#[cfg(feature = "paint")]
pub use ops::{
    ApplyResult, BoardCommand, DEFAULT_HISTORY_LIMIT, ElementDelta, HistoryEntry, UndoHistory, ZOrderDir, apply_command, apply_history_step,
    apply_remote_entries, make_sticky_or_shape,
};
#[cfg(feature = "paint")]
pub use paint::{
    DrawingReplayBuffers, FillTone, FramePaintInput, LayerPaintInput, MINIMAP_DEFAULT_HEIGHT, MINIMAP_DEFAULT_WIDTH, MinimapTransform, RoughArrowPaths,
    RoughOptions, RoughRng, ScreenRect, TextRun, TextRunAlign, TextRunMetrics, TextSplit, WhiteboardPalette, double_line, paint_board_frame,
    paint_board_frame_painter, paint_board_into_painter, paint_board_into_painter_ex, paint_grid, paint_minimap, paint_minimap_painter, paint_overlay_layer,
    paint_overlay_layer_painter, paint_overlay_layer_painter_filtered, paint_presences_into_painter, paint_static_layer, paint_static_layer_painter,
    replay_drawing_into_scene, rough_arrow, rough_diamond, rough_ellipse, rough_hachure_fill, rough_polyline, rough_rect, rough_rounded_rect, seed_from_id,
    split_text_runs, trim_cubic_chain, visible_pieces,
};
#[cfg(feature = "paint")]
pub use snap::{
    AlignOp, DistributeAxis, SnapAxis, SnapConfig, SnapGuide, compute_align_deltas, compute_distribute_deltas, compute_move_snap, compute_resize_snap,
    compute_tidy_grid_deltas, nudge_step, round_point, snap_scalar,
};
#[cfg(feature = "paint")]
pub use spatial::SpatialIndex;
#[cfg(feature = "paint")]
pub use stickers::{
    STICKERS, StickerCategory, StickerSpec, cached_svg_drawing, clear_sticker_cache, resolve_sticker_svg, sticker_cache_stats, sticker_drawing, sticker_svg,
};
#[cfg(feature = "paint")]
pub use templates::{TemplateCopy, TemplateKind, build_template_doc, build_template_writes};
