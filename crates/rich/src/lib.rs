#![forbid(unsafe_code)]
//! Native Rust rich UI set (`"vibevalley/rich"`) for `apps/mac` on stock `nsh 0.8.1`.
//!
//! Composes the domain-agnostic GPUI component library (`v-component`) and Ring-0 headless
//! engines (`v-markdown`, `v-pele`, `v-chart`, `v-canvas`, `v-genui`, `v-shiki`) with
//! VibeValley product bindings (`VvMarkdown` entity pills/chips, `VvGenUi`, `VvWidget`
//! sandbox, `VvCore` JS bridge, `VvI18n`, `VvPinyin`).

pub mod core_bridge;
pub mod doc_ops_bridge;
pub mod engine;
pub mod feature_model_bridge;
pub mod file_link;
pub mod genui;
pub mod i18n;
pub mod inline_spans;
pub mod issue_chip;
pub mod markdown;
pub mod markdown_attachments;
mod markdown_base;
mod markdown_ext;
#[cfg(feature = "ts-gen")]
pub mod metadata;
pub mod pinyin;
pub mod stream_doc;
pub mod widget;

use nsh_core::element::Registry;

pub use core_bridge::{
    VvCore, VvPaletteRanking, VvPreparedToolOutputCode, VvRepoDisambiguator, VvRepoNamePath, VvSidebarProjectInput, VvSidebarRepoNode, VvSidebarWorktreeGroup,
    VvSidebarWorktreeInput,
};
pub use doc_ops_bridge::{
    VvDocBlocksWithFocus, VvDocFindRemoved, VvDocFocusTarget, VvDocMarkdownRule, VvDocReplaceMany, VvDocSlashTrigger, VvDocSlideIndex, VvDocStats,
    VvDocTableNavTarget, VvDocTocEntry,
};
pub use feature_model_bridge::{
    VvComposerTrigger, VvHandedReceiptGroup, VvIssueGroupBucket, VvIssueRowSortKey, VvLinkedChatMessage, VvMessageReceipts, VvMonthCell, VvMonthGrid,
    VvParentNumber, VvPickedMention, VvReactionReceipt, VvScheduleAxis, VvScheduleDragResult, VvScheduleMonthBand, VvScheduleTick, VvStopChannel,
    VvStopSession,
};
pub use file_link::{FileHoverSnapshot, FilePreviewKind, PATTERN_FILE_URL, ParsedFileUrl, inspect_file_preview, parse_file_url};
pub use genui::{VvGenUi, VvGenUiActionEvent, VvGenUiElement, VvGenUiEvent, VvGenUiProps, vv_gen_ui};
pub use i18n::{VvI18n, install_vv_component_strings, translate_json};
pub use markdown::{
    CustomNodeKind, NativeMarkdownDoc, NativeMarkdownEvent, NativeMarkdownRoot, PATTERN_ISSUE, PATTERN_MENTION, VvIssuePressEvent, VvLinkPressEvent,
    VvMarkdown, VvMarkdownElement, VvMarkdownEvent, VvMarkdownProps, VvMarkdownSize, VvMentionPressEvent, VvTaskPressEvent, is_incremental_streaming_safe,
    native_markdown_root, parse_vv_markdown, vv_markdown, vv_markdown_extensions, vv_markdown_options,
};
pub use markdown_attachments::{VvMarkdownAttachmentImage, VvMarkdownSegment};
pub use markdown_base::{CHANNEL_MARKDOWN_BLOCK_LANGUAGES, PATTERN_NOTE};
pub use pinyin::VvPinyin;
pub use stream_doc::{StreamDocEngine, StreamDocUpdate};
pub use v_cache::CacheStats;
pub use v_component::{
    ASYNC_CANVAS_BYTE_THRESHOLD, ASYNC_CHART_BYTE_THRESHOLD, ASYNC_HIGHLIGHT_BYTE_THRESHOLD, ASYNC_HIGHLIGHT_LINE_THRESHOLD, AdaptiveUi, BUNDLED_GRAMMARS,
    BundledGrammar, CODE_FONT_MONO, CODE_LINE_HEIGHT, CanvasRenderError, CodeSpan, DEFAULT_FOLD_LINES, DEFAULT_ICON_SIZE, DEFAULT_OVERSCAN_ROWS,
    DEFAULT_ROW_HEIGHT, DIAGRAM_FONT_SANS, DOC_TABLE_DEFAULT_COL_WIDTH, DOC_TABLE_HEADER_HEIGHT, DOC_TABLE_MAX_COL_WIDTH, DOC_TABLE_MAX_ROW_HEIGHT,
    DOC_TABLE_MIN_COL_WIDTH, DOC_TABLE_MIN_ROW_HEIGHT, DOC_TABLE_OVERSCAN_ROWS, DOC_TABLE_ROW_HEIGHT, DiagramError, DocTableAlign, DocTableHit, FOOTER_HEIGHT,
    GridNavDirection, HEADER_HEIGHT, HighlightedCode, HighlightedLine, ICON_NAMES, IconShape, IncrementalCodeHighlighter, JsonObject, MAX_COLUMN_WIDTH,
    MERMAID_LANGUAGE, MIN_COLUMN_WIDTH, PreparedSvgStage, ROW_INDEX_WIDTH, RenderedCanvas, RenderedDiagram, RenderedSvg, SHIKI_DARK_THEME, SHIKI_LIGHT_THEME,
    ScopedSpan, ShikiEditorHighlighter, SvgEdgeHit, SvgHitMap, SvgNodeHit, SvgNormRect, TIMELINE_BAR_HEIGHT, TIMELINE_BAR_INSIDE_MIN,
    TIMELINE_DEFAULT_DAY_WIDTH, TIMELINE_HEADER_HEIGHT, TIMELINE_LABEL_COL_WIDTH, TIMELINE_MAX_DAY_WIDTH, TIMELINE_MAX_LABEL_WIDTH, TIMELINE_MIN_BAR_WIDTH,
    TIMELINE_MIN_DAY_WIDTH, TIMELINE_MIN_LABEL_WIDTH, TIMELINE_OVERSCAN_DAYS, TIMELINE_OVERSCAN_ROWS, TIMELINE_ROW_HEIGHT, TRAJECTORY_DETAIL_MIN_HEIGHT,
    TRAJECTORY_GROUP_HEADER_HEIGHT, TRAJECTORY_OVERSCAN_ROWS, TRAJECTORY_ROW_HEIGHT, TRAJECTORY_WATERFALL_WIDTH, TimelineBarRect, TrajectorySummary, UiPalette,
    VvBaseGrid, VvBaseGridCell, VvBaseGridCellEvent, VvBaseGridColumn, VvBaseGridColumnEvent, VvBaseGridElement, VvBaseGridEvent, VvBaseGridProps,
    VvBaseGridResizeEvent, VvBaseGridRow, VvBaseGridRowEvent, VvCanvas, VvCanvasElement, VvCanvasProps, VvChart, VvChartElement, VvChartProps,
    VvChartTableData, VvChartTableSeries, VvCodeBlock, VvCodeBlockElement, VvCodeBlockEvent, VvCodeBlockProps, VvCodeCopyEvent, VvDiagram, VvDiagramElement,
    VvDiagramEvent, VvDiagramNodePressEvent, VvDiagramPressEvent, VvDiagramPreviewResult, VvDiagramProps, VvDocTable, VvDocTableCellEvent, VvDocTableColumn,
    VvDocTableColumnEvent, VvDocTableElement, VvDocTableEvent, VvDocTableProps, VvDocTableResizeEvent, VvDocTableRow, VvIcon, VvIconElement, VvIconProps,
    VvImageDiffMask, VvMathCheckResult, VvMotionInspectResult, VvMotionStage, VvMotionStageElement, VvMotionStageProps, VvRichExport, VvRichExportResult,
    VvSvgNodeSelectEvent, VvSvgStage, VvSvgStageElement, VvSvgStageEvent, VvSvgStageProps, VvTimeline, VvTimelineElement, VvTimelineEvent, VvTimelineItem,
    VvTimelineItemEvent, VvTimelineProps, VvTimelineShiftEvent, VvTimelineTick, VvTimelineToggleEvent, VvTrajectory, VvTrajectoryElement, VvTrajectoryEvent,
    VvTrajectoryGroupEvent, VvTrajectoryProps, VvTrajectoryStep, VvTrajectoryStepEvent, WaterfallBar, Wire, base_grid, cached_highlight_code,
    cached_render_chart, cached_render_diagram_with_max_width, canvas, canvas_cache_stats, chart, chart_cache_stats, clamp_column_width, clamp_day_width,
    clamp_doc_table_col_width, clamp_doc_table_row_height, clamp_label_width, clear_all_component_caches, clear_canvas_cache, clear_chart_cache,
    clear_code_highlight_cache, clear_diagram_cache, clear_motion_stage_cache, clear_svg_stage_cache, code_block, code_highlight_cache_stats, compute_bar_rect,
    compute_total_span_ms, compute_waterfall_bar, count_code_lines, diagram, diagram_cache_stats, doc_table, doc_table_total_width, editor_token_from_scopes,
    estimate_step_height, frozen_width, grammars, highlight, highlight_code, hit_test_doc_table, icon, icon_shapes, image_diff, is_numeric_column,
    loaded_languages, move_focus_cell, paint_icon, parse_doc_table_align, prepare_svg_stage, rasterize_svg_to_png_data_url, register_grammar_json,
    register_raw_grammar, register_raw_theme, register_shiki_editor_highlighters, register_theme_json, render_canvas, render_chart, render_diagram,
    render_diagram_with_max_width, resolve_doc_table_col_widths, resolve_icon_color, should_offload_canvas, should_offload_chart, should_offload_highlight,
    snap_pixel_delta_to_days, summarize_trajectory, svg_stage, svg_stage_cache_stats, svg_stage_hit, theme, timeline, timeline_canvas_width, today_marker_x,
    tokenize_scopes, total_content_width, trajectory, visible_day_range, visible_doc_table_rows, visible_row_range, visible_timeline_rows,
    visible_trajectory_range, vv_base_grid, vv_canvas, vv_canvas_palette, vv_chart, vv_chart_palette, vv_code_block, vv_diagram, vv_doc_table, vv_icon,
    vv_motion_stage, vv_pele_palette, vv_shiki_dark_theme, vv_shiki_light_theme, vv_svg_stage, vv_timeline, vv_trajectory, wire,
};
pub use v_pele::{DiagramConnectivity, DiagramEdgeHit, DiagramHitMap, DiagramLinkTarget, DiagramNodeHit, StreamingMermaidPrefix, repair_streaming_prefix};
pub use widget::{
    VvWidget, VvWidgetActionEvent, VvWidgetActionPayload, VvWidgetElement, VvWidgetEvent, VvWidgetProps, VvWidgetStateEvent, WidgetAction, WidgetContextInfo,
    WidgetFault, WidgetFaultKind, WidgetLimits, WidgetNode, WidgetStateOp, WidgetStatePatch, vv_widget,
};

/// JS module specifier passed to `nativeModule("vibevalley/rich")` and `Registry::ui_set`.
pub const SPECIFIER: &str = "vibevalley/rich";

/// Builds the `vibevalley/rich` UI set registry for `nsh_platform_gpui::set_ui_sets`.
///
/// Installs VibeValley's i18n string resolver into `v-component`, registers pure-Rust Shiki
/// editor highlighters in `.setup(...)`, and exports all native VibeValley rich-content components.
pub fn registry() -> Registry {
    install_vv_component_strings();
    let mut set = Registry::ui_set(SPECIFIER);
    set.setup(|| {
        install_vv_component_strings();
        register_shiki_editor_highlighters();
    });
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
        .register::<VvMotionStage>()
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
    clear_all_component_caches();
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
