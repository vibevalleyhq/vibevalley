#![forbid(unsafe_code)]
//! Native Rust rich UI set (`"vibevalley/rich"`) for `apps/mac` on stock `nsh 0.7.1`.
//!
//! Mount alongside `nsh_base::registry()` via:
//! ```text
//! nsh_platform_gpui::set_ui_sets(vec![nsh_base::registry(), crate::registry()]);
//! ```
//!
//! Provides:
//! - Automatic `.setup(register_shiki_editor_highlighters)` installing pure-Rust `vibevalley-shiki`
//!   (`vibevalley-onig`) highlighters into `nsh_base::editor` (`<Editor>` and `<DiffView>`),
//!   working with `nsh-base/highlight` (`syntect`/`two-face`/`onig_sys`) disabled.
//! - Native `#[component]`s: [`VvMarkdown`], [`VvCodeBlock`], [`VvDiagram`], [`VvCanvas`],
//!   [`VvChart`] (backed by `vibevalley-chart`), [`VvGenUi`] (backed by `vibevalley-genui`),
//!   and [`VvIcon`] (static reicon vector registry).

pub mod base_grid;
pub mod canvas;
pub mod chart;
mod chart_hit;
pub mod code_block;
pub mod core_bridge;
pub mod diagram;
mod diagram_hit;
pub mod doc_table;
pub mod engine;
pub mod genui;
pub mod grammars;
pub mod highlight;
pub mod i18n;
pub mod icon;
pub mod image_diff;
pub mod inline_spans;
pub mod issue_chip;
pub mod markdown;
pub mod markdown_attachments;
mod markdown_base;
mod markdown_ext;
mod math;
#[cfg(feature = "ts-gen")]
pub mod metadata;
pub mod pinyin;
pub mod stream_doc;
pub mod stream_pacer;
pub mod svg_stage;
pub mod svg_stage_hit;
pub mod theme;
mod theme_palette;
pub mod timeline;
pub mod trajectory;
pub mod widget;
pub mod wire;

use nsh_core::element::Registry;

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
    ASYNC_CHART_BYTE_THRESHOLD, RenderedSvg, VvChart, VvChartElement, VvChartProps, cached_render_chart, chart_cache_stats, clear_chart_cache, render_chart,
    should_offload_chart, vv_chart, vv_chart_palette,
};
pub use chart_hit::{
    VvChartTableData, VvChartTableSeries, VvDiagramPreviewResult, VvMathCheckResult, VvRichExport, VvRichExportResult, rasterize_svg_to_png_data_url,
};
pub use code_block::{
    ASYNC_HIGHLIGHT_BYTE_THRESHOLD, ASYNC_HIGHLIGHT_LINE_THRESHOLD, CODE_LINE_HEIGHT, DEFAULT_FOLD_LINES, VvCodeBlock, VvCodeBlockElement, VvCodeBlockEvent,
    VvCodeBlockProps, VvCodeCopyEvent, count_code_lines, should_offload_highlight, vv_code_block,
};
pub use core_bridge::{
    VvCore, VvPaletteRanking, VvPreparedToolOutputCode, VvRepoDisambiguator, VvRepoNamePath, VvSidebarProjectInput, VvSidebarRepoNode, VvSidebarWorktreeGroup,
    VvSidebarWorktreeInput,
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
pub use engine::chart::{ChartColumnHit, ChartDatumHit, ChartHitMap, ChartHoverTarget, ChartPointHit, ChartSeriesMeta, NormRect};
pub use genui::{VvGenUi, VvGenUiActionEvent, VvGenUiElement, VvGenUiEvent, VvGenUiProps, vv_gen_ui};
pub use grammars::{BUNDLED_GRAMMARS, BundledGrammar, MERMAID_LANGUAGE};
pub use highlight::{
    CodeSpan, HighlightedCode, HighlightedLine, IncrementalCodeHighlighter, ScopedSpan, ShikiEditorHighlighter, cached_highlight_code,
    clear_code_highlight_cache, code_highlight_cache_stats, editor_token_from_scopes, highlight_code, loaded_languages, register_grammar_json,
    register_raw_grammar, register_raw_theme, register_shiki_editor_highlighters, register_theme_json, tokenize_scopes,
};
pub use i18n::{VvI18n, translate_json};
pub use icon::{DEFAULT_ICON_SIZE, ICON_NAMES, IconShape, VvIcon, VvIconElement, VvIconProps, icon_shapes, paint_icon, resolve_icon_color, vv_icon};
pub use image_diff::VvImageDiffMask;
pub use markdown::{
    CustomNodeKind, NativeMarkdownDoc, NativeMarkdownEvent, NativeMarkdownRoot, PATTERN_ISSUE, PATTERN_MENTION, VvIssuePressEvent, VvLinkPressEvent,
    VvMarkdown, VvMarkdownElement, VvMarkdownEvent, VvMarkdownProps, VvMarkdownSize, VvMentionPressEvent, VvTaskPressEvent, is_incremental_streaming_safe,
    native_markdown_root, parse_vv_markdown, vv_markdown, vv_markdown_extensions, vv_markdown_options,
};
pub use markdown_attachments::{VvMarkdownAttachmentImage, VvMarkdownSegment};
pub use markdown_base::CHANNEL_MARKDOWN_BLOCK_LANGUAGES;
pub use markdown_base::PATTERN_NOTE;
pub use pinyin::VvPinyin;
pub use stream_doc::{StreamDocEngine, StreamDocUpdate, TrailingOpenFence, repair_partial_json};
pub use stream_pacer::{AdaptiveStreamPacer, StreamPaceDecision, StreamPacePhase, StreamPacerConfig, adaptive_mermaid_throttle};
pub use svg_stage::{
    VvSvgNodeSelectEvent, VvSvgStage, VvSvgStageElement, VvSvgStageEvent, VvSvgStageProps, clear_svg_stage_cache, svg_stage_cache_stats, vv_svg_stage,
};
pub use svg_stage_hit::{PreparedSvgStage, SvgEdgeHit, SvgHitMap, SvgNodeHit, SvgNormRect, prepare_svg_stage};
pub use theme::{
    AdaptiveUi, CODE_FONT_MONO, DIAGRAM_FONT_SANS, SHIKI_DARK_THEME, SHIKI_LIGHT_THEME, UiPalette, vv_pele_palette, vv_shiki_dark_theme, vv_shiki_light_theme,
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
pub use v_core::cache::CacheStats;
pub use v_pele::{DiagramConnectivity, DiagramEdgeHit, DiagramHitMap, DiagramLinkTarget, DiagramNodeHit, StreamingMermaidPrefix, repair_streaming_prefix};
pub use widget::{
    VvWidget, VvWidgetActionEvent, VvWidgetActionPayload, VvWidgetElement, VvWidgetEvent, VvWidgetProps, VvWidgetStateEvent, WidgetAction, WidgetContextInfo,
    WidgetFault, WidgetFaultKind, WidgetLimits, WidgetNode, WidgetStateOp, WidgetStatePatch, vv_widget,
};
pub use wire::{JsonObject, Wire};

/// JS module specifier passed to `nativeModule("vibevalley/rich")` and `Registry::ui_set`.
pub const SPECIFIER: &str = "vibevalley/rich";

/// Builds the `vibevalley/rich` UI set registry for `nsh_platform_gpui::set_ui_sets`.
///
/// Registers pure-Rust Shiki editor highlighters in `.setup(...)` and exports all native
/// VibeValley rich-content components.
pub fn registry() -> Registry {
    let mut set = Registry::ui_set(SPECIFIER);
    set.setup(register_shiki_editor_highlighters);
    set.register::<VvBaseGrid>()
        .register::<VvDocTable>()
        .register::<VvTimeline>()
        .register::<VvTrajectory>()
        .register::<VvMarkdown>()
        .register::<VvCodeBlock>()
        .register::<VvDiagram>()
        .register::<VvCanvas>()
        .register::<VvChart>()
        .register::<VvGenUi>()
        .register::<VvIcon>()
        .register::<VvSvgStage>()
        .register::<VvWidget>()
        .module::<VvI18n>()
        .module::<VvPinyin>()
        .module::<VvCore>()
        .module::<VvRichExport>();
    set
}

/// Evicts every bounded rich-content LRU cache (canvas, chart, diagram, code highlight,
/// SVG stage, math formulas, and image-diff masks) to release memory
/// when leaving heavy views or under memory pressure.
pub fn clear_all_rich_caches() {
    clear_canvas_cache();
    clear_chart_cache();
    clear_diagram_cache();
    clear_code_highlight_cache();
    clear_svg_stage_cache();
    math::clear_math_cache();
    image_diff::clear_image_diff_cache();
}

#[cfg(test)]
mod rich_cache_tests {
    use super::*;

    #[test]
    fn clear_all_rich_caches_resets_live_entries() {
        let _ = render_diagram_with_max_width("graph TD\nA-->B", false, Some(600.0));
        assert!(diagram_cache_stats().entries >= 1);
        clear_all_rich_caches();
        assert_eq!(diagram_cache_stats().entries, 0);
        assert_eq!(code_highlight_cache_stats().entries, 0);
        assert_eq!(canvas_cache_stats().entries, 0);
        assert_eq!(chart_cache_stats().entries, 0);
        assert_eq!(svg_stage_cache_stats().entries, 0);
    }
}
