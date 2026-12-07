#![forbid(unsafe_code)]
//! Domain-agnostic GPUI / `nsh` rich UI component library (`v-component`).
//!
//! Zero VibeValley product dependencies. Composes the Ring-0 pure-Rust engines (`v-shiki`,
//! `v-pele`, `v-chart`, `v-canvas`, `v-markdown`, `v-core`) into reusable native components,
//! virtualized data views, vector icons, math rendering, and Shiki editor highlighters.

pub mod base_grid;
pub mod canvas;
pub mod chart;
pub mod chart_hit;
pub mod code_block;
pub mod diagram;
pub mod diagram_hit;
pub mod doc_table;
pub mod grammars;
pub mod highlight;
pub mod icon;
pub mod image_diff;
pub mod math;
pub mod motion_stage;
pub mod strings;
pub mod svg_stage;
pub mod svg_stage_hit;
pub mod theme;
mod theme_palette;
pub mod timeline;
pub mod trajectory;
pub mod wire;

pub use base_grid::{
    DEFAULT_OVERSCAN_ROWS, DEFAULT_ROW_HEIGHT, FOOTER_HEIGHT, GridNavDirection, HEADER_HEIGHT, MAX_COLUMN_WIDTH, MIN_COLUMN_WIDTH, ROW_INDEX_WIDTH, VvBaseGrid,
    VvBaseGridCell, VvBaseGridCellEvent, VvBaseGridColumn, VvBaseGridColumnEvent, VvBaseGridElement, VvBaseGridEvent, VvBaseGridProps, VvBaseGridResizeEvent,
    VvBaseGridRow, VvBaseGridRowEvent, clamp_column_width, frozen_width, move_focus_cell, total_content_width, visible_row_range, vv_base_grid,
};
pub use canvas::{
    ASYNC_CANVAS_BYTE_THRESHOLD, CanvasRenderError, RenderedCanvas, VvCanvas, VvCanvasElement, VvCanvasProps, canvas_cache_stats, clear_canvas_cache,
    render_canvas, should_offload_canvas, vv_canvas, vv_canvas_palette,
};
pub use chart::{
    ASYNC_CHART_BYTE_THRESHOLD, ChartRenderError, RenderedSvg, VvChart, VvChartElement, VvChartProps, cached_render_chart, chart_cache_stats,
    clear_chart_cache, render_chart, should_offload_chart, vv_chart, vv_chart_palette,
};
pub use chart_hit::{
    SvgRasterError, VvChartTableData, VvChartTableSeries, VvDiagramPreviewResult, VvMathCheckResult, VvRichExport, VvRichExportResult,
    rasterize_svg_to_png_data_url,
};
pub use code_block::{
    ASYNC_HIGHLIGHT_BYTE_THRESHOLD, ASYNC_HIGHLIGHT_LINE_THRESHOLD, CODE_LINE_HEIGHT, DEFAULT_FOLD_LINES, VvCodeBlock, VvCodeBlockElement, VvCodeBlockEvent,
    VvCodeBlockProps, VvCodeCopyEvent, count_code_lines, should_offload_highlight, vv_code_block,
};
pub use diagram::{
    DiagramError, RenderedDiagram, VvDiagram, VvDiagramElement, VvDiagramEvent, VvDiagramNodePressEvent, VvDiagramPressEvent, VvDiagramProps,
    cached_render_diagram_with_max_width, clear_diagram_cache, diagram_cache_stats, render_diagram, render_diagram_with_max_width, vv_diagram,
};
pub use doc_table::{
    DOC_TABLE_DEFAULT_COL_WIDTH, DOC_TABLE_HEADER_HEIGHT, DOC_TABLE_MAX_COL_WIDTH, DOC_TABLE_MAX_ROW_HEIGHT, DOC_TABLE_MIN_COL_WIDTH, DOC_TABLE_MIN_ROW_HEIGHT,
    DOC_TABLE_OVERSCAN_ROWS, DOC_TABLE_ROW_HEIGHT, DocTableAlign, DocTableHit, VvDocTable, VvDocTableCellEvent, VvDocTableColumn, VvDocTableColumnEvent,
    VvDocTableElement, VvDocTableEvent, VvDocTableProps, VvDocTableResizeEvent, VvDocTableRow, clamp_doc_table_col_width, clamp_doc_table_row_height,
    doc_table_total_width, hit_test_doc_table, is_numeric_column, parse_doc_table_align, resolve_doc_table_col_widths, visible_doc_table_rows, vv_doc_table,
};
pub use grammars::{BUNDLED_GRAMMARS, BundledGrammar, MERMAID_LANGUAGE};
pub use highlight::{
    CodeSpan, HighlightedCode, HighlightedLine, IncrementalCodeHighlighter, ScopedSpan, ShikiEditorHighlighter, cached_highlight_code,
    clear_code_highlight_cache, code_highlight_cache_stats, editor_token_from_scopes, highlight_code, loaded_languages, register_grammar_json,
    register_raw_grammar, register_raw_theme, register_shiki_editor_highlighters, register_theme_json, run_offloaded, tokenize_scopes,
};
pub use icon::{DEFAULT_ICON_SIZE, ICON_NAMES, IconShape, VvIcon, VvIconElement, VvIconProps, icon_shapes, paint_icon, resolve_icon_color, vv_icon};
pub use image_diff::{VvImageDiffMask, clear_image_diff_cache, image_diff_mask};
pub use math::{MathRenderError, clear_math_cache, math_render_error, render_math_element};
pub use motion_stage::{
    MotionStageError, RenderedMotionStage, VvMotionInspectResult, VvMotionStage, VvMotionStageElement, VvMotionStageProps, cached_render_motion_stage,
    clear_motion_stage_cache, inspect_motion_stage, motion_stage_cache_stats, render_motion_stage, vv_motion_stage,
};
pub use strings::{ComponentString, StringResolver, set_string_resolver};
pub use svg_stage::{
    VvSvgNodeSelectEvent, VvSvgStage, VvSvgStageElement, VvSvgStageEvent, VvSvgStageProps, clear_svg_stage_cache, svg_stage_cache_stats, vv_svg_stage,
};
pub use svg_stage_hit::{PreparedSvgStage, SvgEdgeHit, SvgHitMap, SvgNodeHit, SvgNormRect, SvgStageError, prepare_svg_stage};
pub use theme::{
    AdaptiveUi, CODE_FONT_MONO, DIAGRAM_FONT_SANS, SHIKI_DARK_THEME, SHIKI_LIGHT_THEME, UiPalette, shiki_rgba_to_hsla, vv_pele_palette, vv_shiki_dark_theme,
    vv_shiki_light_theme,
};
pub use timeline::{
    TIMELINE_BAR_HEIGHT, TIMELINE_BAR_INSIDE_MIN, TIMELINE_DEFAULT_DAY_WIDTH, TIMELINE_HEADER_HEIGHT, TIMELINE_LABEL_COL_WIDTH, TIMELINE_MAX_DAY_WIDTH,
    TIMELINE_MAX_LABEL_WIDTH, TIMELINE_MIN_BAR_WIDTH, TIMELINE_MIN_DAY_WIDTH, TIMELINE_MIN_LABEL_WIDTH, TIMELINE_OVERSCAN_DAYS, TIMELINE_OVERSCAN_ROWS,
    TIMELINE_ROW_HEIGHT, TimelineBarRect, VvTimeline, VvTimelineElement, VvTimelineEvent, VvTimelineItem, VvTimelineItemEvent, VvTimelineProps,
    VvTimelineShiftEvent, VvTimelineTick, VvTimelineToggleEvent, clamp_day_width, clamp_label_width, compute_bar_rect, snap_pixel_delta_to_days,
    timeline_canvas_width, today_marker_x, visible_day_range, visible_timeline_rows, vv_timeline,
};
pub use trajectory::{
    TRAJECTORY_DETAIL_MIN_HEIGHT, TRAJECTORY_GROUP_HEADER_HEIGHT, TRAJECTORY_OVERSCAN_ROWS, TRAJECTORY_ROW_HEIGHT, TRAJECTORY_WATERFALL_WIDTH,
    TrajectorySummary, VvTrajectory, VvTrajectoryElement, VvTrajectoryEvent, VvTrajectoryGroupEvent, VvTrajectoryProps, VvTrajectoryStep,
    VvTrajectoryStepEvent, WaterfallBar, compute_total_span_ms, compute_waterfall_bar, estimate_step_height, summarize_trajectory, visible_trajectory_range,
    vv_trajectory,
};
pub use wire::{JsonObject, Wire};

/// Evicts every bounded component LRU cache (canvas, chart, diagram, code highlight,
/// SVG stage, math formulas, and image-diff masks).
pub fn clear_all_component_caches() {
    clear_canvas_cache();
    clear_chart_cache();
    clear_diagram_cache();
    clear_code_highlight_cache();
    clear_motion_stage_cache();
    clear_svg_stage_cache();
    clear_math_cache();
    clear_image_diff_cache();
}
