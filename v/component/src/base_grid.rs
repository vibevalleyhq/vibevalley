//! Native Rust `VvBaseGrid` data grid component for VibeValley Base tables (#251 T1).
//!
//! Moves high-density `R × C` table rendering, viewport row culling, frozen-column layout,
//! and keyboard cell focus geometry into `crates/rich`, keeping low-frequency popovers,
//! formula/schema editors, and row drawers in the thin TSX shell.
//!
//! Typed `JsObject` props cross the bridge directly without `JSON.stringify`.

use std::collections::HashMap;
use std::ops::Range;

use nsh_core::prelude::*;

use crate::theme::AdaptiveUi;

/// Minimum resizable column width in logical points.
pub const MIN_COLUMN_WIDTH: f32 = 80.0;
/// Maximum resizable column width in logical points.
pub const MAX_COLUMN_WIDTH: f32 = 640.0;
/// Default table row height in logical points.
pub const DEFAULT_ROW_HEIGHT: f32 = 34.0;
/// Leading row-index / checkbox gutter width in logical points.
pub const ROW_INDEX_WIDTH: f32 = 40.0;
/// Header row height in logical points.
pub const HEADER_HEIGHT: f32 = 32.0;
/// Summary footer row height in logical points.
pub const FOOTER_HEIGHT: f32 = 30.0;
/// Extra rows rendered above and below the visible viewport to prevent blank flashes during fast scrolls.
pub const DEFAULT_OVERSCAN_ROWS: usize = 6;

/// One column definition passed to [`VvBaseGrid`] without JSON serialization.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvBaseGridColumn {
    pub id: SharedString,
    pub name: SharedString,
    pub kind: SharedString,
    pub width: f64,
    pub frozen: Option<bool>,
    pub summary: Option<SharedString>,
}

/// One pre-formatted cell display payload passed to [`VvBaseGrid`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvBaseGridCell {
    pub col_id: SharedString,
    pub text: SharedString,
    /// Optional semantic tone (`"ok"`, `"warn"`, `"bad"`, `"info"`, `"muted"`).
    pub tone: Option<SharedString>,
    pub checked: Option<bool>,
    pub badge: Option<bool>,
}

/// One table row passed to [`VvBaseGrid`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvBaseGridRow {
    pub id: SharedString,
    pub index: u32,
    pub cells: Vec<VvBaseGridCell>,
    pub selected: Option<bool>,
}

/// Props of [`VvBaseGrid`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvBaseGridProps {
    /// Ordered column definitions with clamped widths, freeze markers, and optional footer summaries.
    pub columns: Prop<Vec<VvBaseGridColumn>>,
    /// Pre-formatted rows to display inside the viewport-culled grid.
    pub rows: Prop<Vec<VvBaseGridRow>>,
    /// Row height in logical points (default `34.0`).
    #[prop(default = DEFAULT_ROW_HEIGHT)]
    pub row_height: Prop<f32>,
    /// Number of leading columns visually pinned with a freeze boundary (default `1`).
    #[prop(default = 1)]
    pub frozen_count: Prop<u32>,
    /// Disables interactive edits when `true`.
    #[prop(default)]
    pub read_only: Prop<bool>,
}

/// Payload emitted when a cell is pressed so the TSX shell can open a popover or inline editor.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvBaseGridCellEvent {
    pub row_id: SharedString,
    pub col_id: SharedString,
    pub row_index: u32,
    pub col_index: u32,
    pub anchor_x: f64,
    pub anchor_y: f64,
    pub anchor_w: f64,
    pub anchor_h: f64,
}

/// Payload emitted when a row gutter or row opener is pressed.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvBaseGridRowEvent {
    pub row_id: SharedString,
}

/// Payload emitted when a column header is pressed (sort/filter menu).
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvBaseGridColumnEvent {
    pub col_id: SharedString,
    pub anchor_x: f64,
    pub anchor_w: f64,
}

/// Payload emitted when a column width is adjusted.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvBaseGridResizeEvent {
    pub col_id: SharedString,
    pub width: f64,
}

/// Payload emitted when the horizontal or vertical scroll offset changes.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvBaseGridScrollEvent {
    pub scroll_x: f64,
    pub scroll_y: f64,
}

/// Narrow semantic events emitted by [`VvBaseGrid`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvBaseGridEvent {
    /// Fired when a cell is pressed so the TSX shell can anchor a popover or inline editor.
    #[args(event)]
    PressCell(VvBaseGridCellEvent),
    /// Fired when a row's leading index gutter is pressed to toggle row selection.
    #[args(event)]
    ToggleRowSelect(VvBaseGridRowEvent),
    /// Fired when a row is opened for detailed inspection in the side drawer.
    #[args(event)]
    OpenRow(VvBaseGridRowEvent),
    /// Fired when a column header is pressed to open sort/filter actions.
    #[args(event)]
    PressHeader(VvBaseGridColumnEvent),
    /// Fired when a column width is resized.
    #[args(event)]
    ResizeColumn(VvBaseGridResizeEvent),
    /// Fired when the grid viewport scrolls horizontally or vertically so overlays stay aligned.
    #[args(event)]
    Scroll(VvBaseGridScrollEvent),
}

/// Keyboard navigation direction for [`move_focus_cell`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum GridNavDirection {
    Up,
    Down,
    Left,
    Right,
    NextTab,
    PrevTab,
}

/// Clamps a column width to `[MIN_COLUMN_WIDTH, MAX_COLUMN_WIDTH]`, falling back to `160.0` on non-finite input.
pub fn clamp_column_width(width: f64) -> f32 {
    if !width.is_finite() {
        return 160.0;
    }
    (width as f32).clamp(MIN_COLUMN_WIDTH, MAX_COLUMN_WIDTH)
}

/// Computes the half-open row index range `[start, end)` visible inside a scroll viewport, including `overscan`.
pub fn visible_row_range(scroll_y: f32, viewport_height: f32, row_height: f32, total_rows: usize, overscan: usize) -> Range<usize> {
    if total_rows == 0 {
        return 0..0;
    }
    let rh = if row_height.is_finite() && row_height > 1.0 {
        row_height
    } else {
        DEFAULT_ROW_HEIGHT
    };
    let sy = if scroll_y.is_finite() && scroll_y > 0.0 { scroll_y } else { 0.0 };
    let vh = if viewport_height.is_finite() && viewport_height > 0.0 {
        viewport_height
    } else {
        rh * 20.0
    };
    let first = (sy / rh).floor().max(0.0) as usize;
    let visible_count = (vh / rh).ceil().max(1.0) as usize;
    let start = first.saturating_sub(overscan).min(total_rows);
    let end = first.saturating_add(visible_count).saturating_add(overscan).min(total_rows);
    start..end
}

/// Total pixel width of the leading row gutter plus all columns.
pub fn total_content_width(columns: &[VvBaseGridColumn]) -> f32 {
    ROW_INDEX_WIDTH + columns.iter().map(|c| clamp_column_width(c.width)).sum::<f32>()
}

/// Width of the leading row gutter plus the first `frozen_count` columns.
pub fn frozen_width(columns: &[VvBaseGridColumn], frozen_count: usize) -> f32 {
    let take = frozen_count.min(columns.len());
    ROW_INDEX_WIDTH + columns[..take].iter().map(|c| clamp_column_width(c.width)).sum::<f32>()
}

/// Computes the next `(row, col)` cell coordinate after a keyboard navigation step.
pub fn move_focus_cell(row: usize, col: usize, total_rows: usize, total_cols: usize, dir: GridNavDirection) -> Option<(usize, usize)> {
    if total_rows == 0 || total_cols == 0 {
        return None;
    }
    let r = row.min(total_rows - 1);
    let c = col.min(total_cols - 1);
    let next = match dir {
        GridNavDirection::Up => (r.saturating_sub(1), c),
        GridNavDirection::Down => ((r + 1).min(total_rows - 1), c),
        GridNavDirection::Left => (r, c.saturating_sub(1)),
        GridNavDirection::Right => (r, (c + 1).min(total_cols - 1)),
        GridNavDirection::NextTab => {
            if c + 1 < total_cols {
                (r, c + 1)
            } else if r + 1 < total_rows {
                (r + 1, 0)
            } else {
                (r, c)
            }
        }
        GridNavDirection::PrevTab => {
            if c > 0 {
                (r, c - 1)
            } else if r > 0 {
                (r - 1, total_cols - 1)
            } else {
                (r, c)
            }
        }
    };
    Some(next)
}

fn cell_tone_color(tone: Option<&str>) -> AdaptiveColor {
    match tone {
        Some("ok") => AdaptiveUi::OK_INK,
        Some("warn") => AdaptiveUi::WARN_INK,
        Some("bad") => AdaptiveUi::BERRY,
        Some("info") => AdaptiveUi::WATER,
        Some("muted") => AdaptiveUi::MUTED,
        _ => AdaptiveUi::INK,
    }
}

fn cell_badge_bg(tone: Option<&str>) -> AdaptiveColor {
    match tone {
        Some("ok") => AdaptiveUi::OK_SOFT,
        Some("bad") => AdaptiveUi::BAD_SOFT,
        _ => AdaptiveUi::HOVER,
    }
}

/// Native viewport-culled 2D data grid for VibeValley Base tables.
///
/// Renders sticky column headers, row-index selection gutters, viewport-culled rows,
/// and an optional summary footer in Rust, emitting narrow cell/row/column events back
/// to the thin TSX shell.
#[component]
pub fn VvBaseGrid(props: VvBaseGridProps, cx: Scope<VvBaseGridEvent>) -> impl IntoElement {
    let scroll_x = signal(0.0f32);
    let scroll_y = signal(0.0f32);
    let viewport_h = signal(600.0f32);

    view()
        .test_id("vv-base-grid")
        .flex_col()
        .min_h(px(0.0))
        .min_w(px(0.0))
        .flex_1()
        .bg(AdaptiveUi::PAGE)
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .rounded_lg()
        .overflow_hidden()
        .on_layout(move |b: &Bounds<Points>| {
            let h = f32::from(b.size.height);
            if h.is_finite() && h > 40.0 {
                viewport_h.set(h);
            }
        })
        .child(
            scroll()
                .horizontal()
                .test_id("vv-base-grid-hscroll")
                .flex_1()
                .min_h(px(0.0))
                .min_w(px(0.0))
                .on_scroll(move |e: &ScrollEvent| {
                    let sx = f32::from(e.offset.x).max(0.0);
                    scroll_x.set(sx);
                    cx.emit(VvBaseGridEvent::Scroll(VvBaseGridScrollEvent {
                        scroll_x: sx as f64,
                        scroll_y: scroll_y.get() as f64,
                    }));
                })
                .child(
                    view()
                        .flex_col()
                        .h_full()
                        .min_w(relative(1.0))
                        .child(
                            // Sticky header row
                            dynamic(move || {
                                let cols = props.columns.get();
                                let grid_w = total_content_width(&cols);
                                let frozen = (props.frozen_count.get() as usize).min(cols.len());
                                let mut header_cells: Vec<AnyElement> = Vec::with_capacity(cols.len() + 1);
                                header_cells.push(
                                    view()
                                        .w(px(ROW_INDEX_WIDTH))
                                        .h(px(HEADER_HEIGHT))
                                        .flex_shrink_0()
                                        .items_center()
                                        .justify_center()
                                        .border_r_1()
                                        .border_color(AdaptiveUi::LINE)
                                        .child(text("#").text_size(px(11.0)).text_color(AdaptiveUi::FAINT))
                                        .into_element(),
                                );
                                let mut col_x = ROW_INDEX_WIDTH as f64;
                                for (idx, col) in cols.into_iter().enumerate() {
                                    let width = clamp_column_width(col.width);
                                    let col_id = col.id.clone();
                                    let anchor_x = col_x;
                                    let anchor_w = width as f64;
                                    col_x += anchor_w;
                                    let test_id = format!("vv-base-grid-col-{}", col.id);
                                    let is_frozen_edge = frozen > 0 && idx + 1 == frozen;
                                    header_cells.push(
                                        view()
                                            .test_id(&test_id)
                                            .role(AccessibilityRole::Button)
                                            .flex_row()
                                            .items_center()
                                            .w(px(width))
                                            .h(px(HEADER_HEIGHT))
                                            .flex_shrink_0()
                                            .overflow_hidden()
                                            .px(px(10.0))
                                            .border_r_1()
                                            .border_color(if is_frozen_edge { AdaptiveUi::ACCENT } else { AdaptiveUi::LINE })
                                            .cursor_pointer()
                                            .hover(|s| s.bg(AdaptiveUi::HOVER))
                                            .on_press(move |_: &PressEvent| {
                                                cx.emit(VvBaseGridEvent::PressHeader(VvBaseGridColumnEvent {
                                                    col_id: col_id.clone(),
                                                    anchor_x: (anchor_x - scroll_x.get() as f64).max(0.0),
                                                    anchor_w,
                                                }));
                                            })
                                            .child(
                                                text(col.name)
                                                    .min_w(px(0.0))
                                                    .flex_1()
                                                    .truncate()
                                                    .text_size(px(12.0))
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(AdaptiveUi::MUTED),
                                            )
                                            .into_element(),
                                    );
                                }
                                view()
                                    .test_id("vv-base-grid-header")
                                    .flex_row()
                                    .items_center()
                                    .min_w(px(grid_w))
                                    .h(px(HEADER_HEIGHT))
                                    .flex_shrink_0()
                                    .bg(AdaptiveUi::SIDE)
                                    .border_b_1()
                                    .border_color(AdaptiveUi::LINE)
                                    .children(header_cells)
                            }),
                        )
                        .child(
                            // Scrollable viewport-culled rows container
                            scroll()
                                .test_id("vv-base-grid-body")
                                .flex_1()
                                .min_h(px(0.0))
                                .on_scroll(move |e: &ScrollEvent| {
                                    let sy = f32::from(e.offset.y).max(0.0);
                                    scroll_y.set(sy);
                                    cx.emit(VvBaseGridEvent::Scroll(VvBaseGridScrollEvent {
                                        scroll_x: scroll_x.get() as f64,
                                        scroll_y: sy as f64,
                                    }));
                                })
                                .child(dynamic(move || {
                                    let cols = props.columns.get();
                                    let rows = props.rows.get();
                                    let grid_w = total_content_width(&cols);
                                    let rh = props.row_height.get().max(24.0);
                                    let frozen = (props.frozen_count.get() as usize).min(cols.len());
                                    let range = visible_row_range(scroll_y.get(), viewport_h.get(), rh, rows.len(), DEFAULT_OVERSCAN_ROWS);

                                    let top_spacer_h = range.start as f32 * rh;
                                    let bottom_spacer_h = rows.len().saturating_sub(range.end) as f32 * rh;

                                    let mut out: Vec<AnyElement> = Vec::with_capacity(range.len() + 2);
                                    if top_spacer_h > 0.0 {
                                        out.push(view().h(px(top_spacer_h)).flex_shrink_0().into_element());
                                    }

                                    for row_offset in range {
                                        let row = &rows[row_offset];
                                        let row_selected = row.selected.unwrap_or(false);
                                        let row_id_select = row.id.clone();
                                        let row_index = row.index;
                                        let gutter_test_id = format!("vv-base-grid-gutter-{}", row.id);
                                        let row_test_id = format!("vv-base-grid-row-{}", row.id);

                                        let cell_map: HashMap<&str, &VvBaseGridCell> = row.cells.iter().map(|c| (c.col_id.as_str(), c)).collect();

                                        let mut row_children: Vec<AnyElement> = Vec::with_capacity(cols.len() + 1);
                                        row_children.push(
                                            view()
                                                .test_id(&gutter_test_id)
                                                .role(AccessibilityRole::Button)
                                                .w(px(ROW_INDEX_WIDTH))
                                                .h(px(rh))
                                                .flex_shrink_0()
                                                .items_center()
                                                .justify_center()
                                                .border_r_1()
                                                .border_color(AdaptiveUi::LINE)
                                                .cursor_pointer()
                                                .hover(|s| s.bg(AdaptiveUi::HOVER))
                                                .on_press(move |_: &PressEvent| {
                                                    cx.emit(VvBaseGridEvent::ToggleRowSelect(VvBaseGridRowEvent { row_id: row_id_select.clone() }));
                                                })
                                                .child(text(format!("{}", row.index + 1)).text_size(px(11.0)).text_color(if row_selected {
                                                    AdaptiveUi::INK
                                                } else {
                                                    AdaptiveUi::FAINT
                                                }))
                                                .into_element(),
                                        );

                                        let mut col_x = ROW_INDEX_WIDTH as f64;
                                        for (col_idx, col) in cols.iter().enumerate() {
                                            let width = clamp_column_width(col.width);
                                            let cell = cell_map.get(col.id.as_str()).copied();
                                            let cell_text = cell.map(|c| c.text.clone()).unwrap_or_default();
                                            let tone = cell.and_then(|c| c.tone.as_deref());
                                            let is_badge = cell.and_then(|c| c.badge).unwrap_or(false) && !cell_text.is_empty();
                                            let is_frozen_edge = frozen > 0 && col_idx + 1 == frozen;
                                            let cell_test_id = format!("vv-base-grid-cell-{}-{}", row.id, col.id);

                                            let row_id_cell = row.id.clone();
                                            let col_id_cell = col.id.clone();
                                            let anchor_x = col_x;
                                            let anchor_y = (HEADER_HEIGHT + row_offset as f32 * rh) as f64;
                                            let anchor_w = width as f64;
                                            let anchor_h = rh as f64;
                                            col_x += anchor_w;

                                            let content: AnyElement = if is_badge {
                                                view()
                                                    .max_w(relative(1.0))
                                                    .overflow_hidden()
                                                    .rounded_sm()
                                                    .bg(cell_badge_bg(tone))
                                                    .px(px(6.0))
                                                    .py(px(2.0))
                                                    .child(text(cell_text).truncate().text_size(px(11.5)).text_color(cell_tone_color(tone)))
                                                    .into_element()
                                            } else {
                                                text(cell_text)
                                                    .min_w(px(0.0))
                                                    .flex_1()
                                                    .truncate()
                                                    .text_size(px(12.5))
                                                    .text_color(cell_tone_color(tone))
                                                    .into_element()
                                            };

                                            row_children.push(
                                                view()
                                                    .test_id(&cell_test_id)
                                                    .role(AccessibilityRole::Button)
                                                    .flex_row()
                                                    .items_center()
                                                    .w(px(width))
                                                    .h(px(rh))
                                                    .flex_shrink_0()
                                                    .overflow_hidden()
                                                    .px(px(10.0))
                                                    .border_r_1()
                                                    .border_color(if is_frozen_edge { AdaptiveUi::ACCENT } else { AdaptiveUi::LINE })
                                                    .cursor_pointer()
                                                    .hover(|s| s.bg(AdaptiveUi::HOVER))
                                                    .on_press(move |_: &PressEvent| {
                                                        cx.emit(VvBaseGridEvent::PressCell(VvBaseGridCellEvent {
                                                            row_id: row_id_cell.clone(),
                                                            col_id: col_id_cell.clone(),
                                                            row_index,
                                                            col_index: col_idx as u32,
                                                            anchor_x: (anchor_x - scroll_x.get() as f64).max(0.0),
                                                            anchor_y: (anchor_y - scroll_y.get() as f64).max(HEADER_HEIGHT as f64),
                                                            anchor_w,
                                                            anchor_h,
                                                        }));
                                                    })
                                                    .child(content)
                                                    .into_element(),
                                            );
                                        }

                                        out.push(
                                            view()
                                                .test_id(&row_test_id)
                                                .flex_row()
                                                .items_center()
                                                .min_w(px(grid_w))
                                                .h(px(rh))
                                                .flex_shrink_0()
                                                .bg(if row_selected { AdaptiveUi::SELECTED } else { AdaptiveUi::PAGE })
                                                .border_b_1()
                                                .border_color(AdaptiveUi::LINE)
                                                .children(row_children)
                                                .into_element(),
                                        );
                                    }

                                    if bottom_spacer_h > 0.0 {
                                        out.push(view().h(px(bottom_spacer_h)).flex_shrink_0().into_element());
                                    }
                                    view().flex_col().min_w(px(grid_w)).children(out)
                                })),
                        )
                        .child(
                            // Optional summary footer row (shown when at least one column carries a summary value)
                            dynamic(move || {
                                let cols = props.columns.get();
                                if !cols.iter().any(|c| c.summary.as_deref().is_some_and(|s| !s.is_empty())) {
                                    return view().into_element();
                                }
                                let grid_w = total_content_width(&cols);
                                let mut cells: Vec<AnyElement> = Vec::with_capacity(cols.len() + 1);
                                cells.push(
                                    view()
                                        .w(px(ROW_INDEX_WIDTH))
                                        .h(px(FOOTER_HEIGHT))
                                        .flex_shrink_0()
                                        .border_r_1()
                                        .border_color(AdaptiveUi::LINE)
                                        .into_element(),
                                );
                                for col in cols {
                                    let width = clamp_column_width(col.width);
                                    let label = col.summary.unwrap_or_default();
                                    cells.push(
                                        view()
                                            .flex_row()
                                            .items_center()
                                            .w(px(width))
                                            .h(px(FOOTER_HEIGHT))
                                            .flex_shrink_0()
                                            .overflow_hidden()
                                            .px(px(10.0))
                                            .border_r_1()
                                            .border_color(AdaptiveUi::LINE)
                                            .child(text(label).min_w(px(0.0)).flex_1().truncate().text_size(px(11.0)).text_color(AdaptiveUi::MUTED))
                                            .into_element(),
                                    );
                                }
                                view()
                                    .test_id("vv-base-grid-footer")
                                    .flex_row()
                                    .items_center()
                                    .min_w(px(grid_w))
                                    .h(px(FOOTER_HEIGHT))
                                    .flex_shrink_0()
                                    .bg(AdaptiveUi::SIDE)
                                    .border_t_1()
                                    .border_color(AdaptiveUi::LINE)
                                    .children(cells)
                                    .into_element()
                            }),
                        ),
                ),
        )
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_cols() -> Vec<VvBaseGridColumn> {
        vec![
            VvBaseGridColumn {
                id: "title".into(),
                name: "Title".into(),
                kind: "text".into(),
                width: 220.0,
                frozen: Some(true),
                summary: None,
            },
            VvBaseGridColumn {
                id: "status".into(),
                name: "Status".into(),
                kind: "select".into(),
                width: 140.0,
                frozen: None,
                summary: None,
            },
            VvBaseGridColumn {
                id: "points".into(),
                name: "Points".into(),
                kind: "number".into(),
                width: 110.0,
                frozen: None,
                summary: Some("42".into()),
            },
        ]
    }

    #[test]
    fn visible_row_range_culls_large_tables_with_overscan_and_clamps_bounds() {
        assert_eq!(visible_row_range(0.0, 340.0, 34.0, 0, 6), 0..0);
        // 10 visible rows at scroll=0 + 6 overscan below = 0..16 out of 500
        assert_eq!(visible_row_range(0.0, 340.0, 34.0, 500, 6), 0..16);
        // Mid-table scroll: row 100..110 visible -> 94..116 with overscan 6
        assert_eq!(visible_row_range(3400.0, 340.0, 34.0, 500, 6), 94..116);
        // Near bottom: clamps to total_rows
        assert_eq!(visible_row_range(16_830.0, 340.0, 34.0, 500, 6), 489..500);
        // Non-finite inputs degrade safely without panicking
        assert_eq!(visible_row_range(f32::NAN, f32::INFINITY, 0.0, 5, 2), 0..5);
    }

    #[test]
    fn column_width_clamping_and_frozen_totals_stay_within_bounds() {
        assert_eq!(clamp_column_width(10.0), MIN_COLUMN_WIDTH);
        assert_eq!(clamp_column_width(999.0), MAX_COLUMN_WIDTH);
        assert_eq!(clamp_column_width(f64::NAN), 160.0);

        let cols = sample_cols();
        assert_eq!(total_content_width(&cols), ROW_INDEX_WIDTH + 220.0 + 140.0 + 110.0);
        assert_eq!(frozen_width(&cols, 1), ROW_INDEX_WIDTH + 220.0);
        assert_eq!(frozen_width(&cols, 10), total_content_width(&cols));
    }

    #[test]
    fn move_focus_cell_wraps_on_tab_and_clamps_on_arrows() {
        assert_eq!(move_focus_cell(0, 0, 0, 3, GridNavDirection::Down), None);
        assert_eq!(move_focus_cell(0, 0, 3, 3, GridNavDirection::Up), Some((0, 0)));
        assert_eq!(move_focus_cell(0, 0, 3, 3, GridNavDirection::Down), Some((1, 0)));
        assert_eq!(move_focus_cell(0, 2, 3, 3, GridNavDirection::NextTab), Some((1, 0)));
        assert_eq!(move_focus_cell(2, 2, 3, 3, GridNavDirection::NextTab), Some((2, 2)));
        assert_eq!(move_focus_cell(1, 0, 3, 3, GridNavDirection::PrevTab), Some((0, 2)));
        assert_eq!(move_focus_cell(0, 0, 3, 3, GridNavDirection::PrevTab), Some((0, 0)));
    }
}
