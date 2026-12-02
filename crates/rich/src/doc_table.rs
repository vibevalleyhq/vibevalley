//! Native Rust `VvDocTable` document table component (#251 T4).
//!
//! Moves multi-column document table rendering, horizontal scroll, vertical viewport row culling,
//! auto-numeric alignment, column-width clamping/expansion, and overflow-safe cell truncation into
//! `crates/rich`, keeping single-cell inline editing and column menus in the thin TSX shell.
//!
//! Typed `JsObject` props cross the bridge directly without `JSON.stringify`.

use std::ops::Range;

use nsh_core::prelude::*;

use crate::theme::AdaptiveUi;

/// Minimum column width in logical points.
pub const DOC_TABLE_MIN_COL_WIDTH: f32 = 72.0;
/// Maximum column width in logical points.
pub const DOC_TABLE_MAX_COL_WIDTH: f32 = 560.0;
/// Default column width in logical points when unspecified.
pub const DOC_TABLE_DEFAULT_COL_WIDTH: f32 = 160.0;
/// Header row height in logical points.
pub const DOC_TABLE_HEADER_HEIGHT: f32 = 34.0;
/// Default body row height in logical points.
pub const DOC_TABLE_ROW_HEIGHT: f32 = 34.0;
/// Minimum custom row height in logical points.
pub const DOC_TABLE_MIN_ROW_HEIGHT: f32 = 26.0;
/// Maximum custom row height in logical points.
pub const DOC_TABLE_MAX_ROW_HEIGHT: f32 = 320.0;
/// Extra rows rendered above and below the scroll viewport.
pub const DOC_TABLE_OVERSCAN_ROWS: usize = 6;

/// One column specification passed to [`VvDocTable`] without JSON serialization.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvDocTableColumn {
    pub header: SharedString,
    /// Optional explicit width in logical points.
    pub width: Option<f64>,
    /// Optional explicit text alignment (`"left"`, `"center"`, `"right"`).
    pub align: Option<SharedString>,
    /// Optional active sort indicator (`"asc"`, `"desc"`).
    pub sort_dir: Option<SharedString>,
}

/// One table row passed to [`VvDocTable`] without JSON serialization.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvDocTableRow {
    pub cells: Vec<SharedString>,
    /// Optional explicit row height in logical points.
    pub height: Option<f64>,
    pub selected: Option<bool>,
}

/// Props of [`VvDocTable`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvDocTableProps {
    /// Ordered column headers, widths, alignments, and sort indicators.
    pub columns: Prop<Vec<VvDocTableColumn>>,
    /// Ordered body rows to render inside the viewport-culled table.
    pub rows: Prop<Vec<VvDocTableRow>>,
    /// Default body row height in logical points (default `34.0`).
    #[prop(default = DOC_TABLE_ROW_HEIGHT)]
    pub row_height: Prop<f32>,
    /// Optional currently-selected body row index for active cell highlighting.
    pub selected_row: Prop<Option<u32>>,
    /// Optional currently-selected column index for active cell highlighting.
    pub selected_col: Prop<Option<u32>>,
    /// Renders the header row when `true` (default `true`).
    #[prop(default = true)]
    pub show_header: Prop<bool>,
    /// Alternates subtle row shading when `true`.
    #[prop(default)]
    pub striped: Prop<bool>,
    /// Disables interactive edit cues when `true`.
    #[prop(default)]
    pub read_only: Prop<bool>,
}

/// Payload emitted when a table cell or header cell is selected.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvDocTableCellEvent {
    pub row_index: u32,
    pub col_index: u32,
    pub is_header: bool,
    pub value: SharedString,
    pub anchor_x: f64,
    pub anchor_y: f64,
    pub anchor_w: f64,
    pub anchor_h: f64,
}

/// Payload emitted when a column header is pressed (sort / alignment menu).
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvDocTableColumnEvent {
    pub col_index: u32,
    pub sort_dir: Option<SharedString>,
}

/// Payload emitted when a column width is resized.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvDocTableResizeEvent {
    pub col_index: u32,
    pub width: f64,
}

/// Narrow semantic events emitted by [`VvDocTable`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvDocTableEvent {
    /// Fired when a table body cell is clicked so the TSX shell can anchor an inline editor.
    #[args(event)]
    SelectCell(VvDocTableCellEvent),
    /// Fired when a column header is clicked to trigger sorting or open column controls.
    #[args(event)]
    PressHeader(VvDocTableColumnEvent),
    /// Fired when a column width is updated.
    #[args(event)]
    ResizeColumn(VvDocTableResizeEvent),
}

/// Resolved horizontal alignment for a [`VvDocTable`] column.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DocTableAlign {
    Left,
    Center,
    Right,
}

/// Hit-test coordinate inside a [`VvDocTable`] grid.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct DocTableHit {
    pub row_index: Option<usize>,
    pub col_index: usize,
    pub is_header: bool,
}

/// Clamps a column width to `[DOC_TABLE_MIN_COL_WIDTH, DOC_TABLE_MAX_COL_WIDTH]`.
pub fn clamp_doc_table_col_width(width: f64) -> f32 {
    if !width.is_finite() {
        return DOC_TABLE_DEFAULT_COL_WIDTH;
    }
    (width as f32).clamp(DOC_TABLE_MIN_COL_WIDTH, DOC_TABLE_MAX_COL_WIDTH)
}

/// Clamps a custom row height to `[DOC_TABLE_MIN_ROW_HEIGHT, DOC_TABLE_MAX_ROW_HEIGHT]`.
pub fn clamp_doc_table_row_height(height: f64) -> f32 {
    if !height.is_finite() {
        return DOC_TABLE_ROW_HEIGHT;
    }
    (height as f32).clamp(DOC_TABLE_MIN_ROW_HEIGHT, DOC_TABLE_MAX_ROW_HEIGHT)
}

/// Returns `true` when every non-empty value in column `col_index` looks numeric (numbers, currency, `%`).
pub fn is_numeric_column(rows: &[VvDocTableRow], col_index: usize) -> bool {
    let mut non_empty = 0usize;
    for row in rows {
        let Some(raw) = row.cells.get(col_index) else {
            continue;
        };
        let trimmed = raw.trim();
        if trimmed.is_empty() || trimmed == "-" || trimmed == "—" {
            continue;
        }
        non_empty += 1;
        let stripped = trimmed
            .trim_start_matches(['+', '-', '$', '¥', '€', '£'])
            .trim_end_matches('%')
            .replace(',', "");
        if stripped.is_empty() || stripped.parse::<f64>().is_err() {
            return false;
        }
    }
    non_empty > 0
}

/// Resolves a column's horizontal alignment from an optional explicit string and numeric fallback.
pub fn parse_doc_table_align(raw: Option<&str>, numeric_column: bool) -> DocTableAlign {
    match raw.map(str::trim) {
        Some("center") => DocTableAlign::Center,
        Some("right") => DocTableAlign::Right,
        Some("left") => DocTableAlign::Left,
        _ if numeric_column => DocTableAlign::Right,
        _ => DocTableAlign::Left,
    }
}

/// Computes concrete pixel widths for all columns, expanding proportionally to fill `container_width`
/// when natural widths are narrower while preserving horizontal scroll when wider.
pub fn resolve_doc_table_col_widths(columns: &[VvDocTableColumn], container_width: f32) -> Vec<f32> {
    if columns.is_empty() {
        return Vec::new();
    }
    let mut widths: Vec<f32> = columns
        .iter()
        .map(|col| col.width.map(clamp_doc_table_col_width).unwrap_or(DOC_TABLE_DEFAULT_COL_WIDTH))
        .collect();
    let natural_total: f32 = widths.iter().sum();
    if container_width.is_finite() && container_width > natural_total && natural_total > 0.0 {
        let scale = container_width / natural_total;
        for w in &mut widths {
            *w = (*w * scale).min(DOC_TABLE_MAX_COL_WIDTH);
        }
    }
    widths
}

/// Total horizontal pixel width of all resolved columns.
pub fn doc_table_total_width(widths: &[f32]) -> f32 {
    widths.iter().copied().filter(|w| w.is_finite() && *w > 0.0).sum()
}

/// Computes the half-open row index range `[start, end)` visible inside the vertical scroll viewport.
pub fn visible_doc_table_rows(scroll_y: f32, viewport_height: f32, row_height: f32, total_rows: usize, overscan: usize) -> Range<usize> {
    if total_rows == 0 {
        return 0..0;
    }
    let rh = if row_height.is_finite() && row_height > 1.0 {
        row_height
    } else {
        DOC_TABLE_ROW_HEIGHT
    };
    let sy = if scroll_y.is_finite() && scroll_y > 0.0 { scroll_y } else { 0.0 };
    let vh = if viewport_height.is_finite() && viewport_height > 0.0 {
        viewport_height
    } else {
        rh * 18.0
    };
    let first = (sy / rh).floor().max(0.0) as usize;
    let visible_count = (vh / rh).ceil().max(1.0) as usize;
    let start = first.saturating_sub(overscan).min(total_rows);
    let end = first.saturating_add(visible_count).saturating_add(overscan).min(total_rows);
    start..end
}

/// Resolves a local table point `(x, y)` into the hit header or body cell coordinates.
pub fn hit_test_doc_table(x: f32, y: f32, col_widths: &[f32], row_heights: &[f32], show_header: bool) -> Option<DocTableHit> {
    if !x.is_finite() || !y.is_finite() || x < 0.0 || y < 0.0 || col_widths.is_empty() {
        return None;
    }
    let mut col_x = 0.0f32;
    let mut hit_col = None;
    for (idx, &w) in col_widths.iter().enumerate() {
        let next_x = col_x + w;
        if x < next_x {
            hit_col = Some(idx);
            break;
        }
        col_x = next_x;
    }
    let col_index = hit_col?;

    let mut row_y = 0.0f32;
    if show_header {
        if y < DOC_TABLE_HEADER_HEIGHT {
            return Some(DocTableHit {
                row_index: None,
                col_index,
                is_header: true,
            });
        }
        row_y = DOC_TABLE_HEADER_HEIGHT;
    }

    for (idx, &h) in row_heights.iter().enumerate() {
        let next_y = row_y + h;
        if y < next_y {
            return Some(DocTableHit {
                row_index: Some(idx),
                col_index,
                is_header: false,
            });
        }
        row_y = next_y;
    }
    None
}

fn next_sort_dir(current: Option<&str>) -> Option<SharedString> {
    match current.map(str::trim) {
        Some("asc") => Some("desc".into()),
        Some("desc") => None,
        _ => Some("asc".into()),
    }
}

/// Native viewport-culled document table with horizontal scroll, overflow-safe truncation,
/// auto-numeric alignment, and narrow cell/header events.
#[component]
pub fn VvDocTable(props: VvDocTableProps, cx: Scope<VvDocTableEvent>) -> impl IntoElement {
    let scroll_x = signal(0.0f32);
    let scroll_y = signal(0.0f32);
    let viewport_w = signal(640.0f32);
    let viewport_h = signal(420.0f32);

    view()
        .test_id("vv-doc-table")
        .flex_col()
        .min_h(px(0.0))
        .min_w(px(0.0))
        .flex_1()
        .w_full()
        .bg(AdaptiveUi::PAGE)
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .rounded_lg()
        .overflow_hidden()
        .on_layout(move |b: &Bounds<Points>| {
            let w = f32::from(b.size.width);
            let h = f32::from(b.size.height);
            if w.is_finite() && w > 80.0 {
                viewport_w.set(w);
            }
            if h.is_finite() && h > 40.0 {
                viewport_h.set(h);
            }
        })
        .child(
            scroll()
                .horizontal()
                .test_id("vv-doc-table-hscroll")
                .flex_1()
                .w_full()
                .min_h(px(0.0))
                .min_w(px(0.0))
                .on_scroll(move |e: &ScrollEvent| {
                    scroll_x.set(f32::from(e.offset.x).max(0.0));
                })
                .child(
                    view()
                        .flex_col()
                        .h_full()
                        .min_w(relative(1.0))
                        .child(
                            // Optional sticky header row
                            dynamic(move || {
                                if !props.show_header.get() {
                                    return view().into_element();
                                }
                                let cols = props.columns.get();
                                if cols.is_empty() {
                                    return view().into_element();
                                }
                                let rows = props.rows.get();
                                let widths = resolve_doc_table_col_widths(&cols, viewport_w.get());
                                let table_w = doc_table_total_width(&widths);
                                let selected_col = props.selected_col.get();
                                let mut header_cells: Vec<AnyElement> = Vec::with_capacity(cols.len());

                                for (col_idx, col) in cols.iter().enumerate() {
                                    let width = widths[col_idx];
                                    let align = parse_doc_table_align(col.align.as_deref(), is_numeric_column(&rows, col_idx));
                                    let sort_indicator = match col.sort_dir.as_deref() {
                                        Some("asc") => " ^",
                                        Some("desc") => " v",
                                        _ => "",
                                    };
                                    let label = if sort_indicator.is_empty() {
                                        col.header.clone()
                                    } else {
                                        format!("{}{sort_indicator}", col.header).into()
                                    };
                                    let next_dir = next_sort_dir(col.sort_dir.as_deref());
                                    let is_col_selected = selected_col == Some(col_idx as u32);
                                    let header_test_id = format!("vv-doc-table-header-{col_idx}");

                                    let mut cell = view()
                                        .test_id(&header_test_id)
                                        .role(AccessibilityRole::Button)
                                        .flex_row()
                                        .items_center()
                                        .w(px(width))
                                        .h(px(DOC_TABLE_HEADER_HEIGHT))
                                        .flex_shrink_0()
                                        .overflow_hidden()
                                        .px(px(10.0))
                                        .bg(if is_col_selected { AdaptiveUi::SELECTED } else { AdaptiveUi::SIDE })
                                        .border_r_1()
                                        .border_color(AdaptiveUi::LINE)
                                        .cursor_pointer()
                                        .hover(|s| s.bg(AdaptiveUi::HOVER))
                                        .on_press(move |_: &PressEvent| {
                                            cx.emit(VvDocTableEvent::PressHeader(VvDocTableColumnEvent {
                                                col_index: col_idx as u32,
                                                sort_dir: next_dir.clone(),
                                            }));
                                        });
                                    cell = match align {
                                        DocTableAlign::Left => cell.justify_start(),
                                        DocTableAlign::Center => cell.justify_center(),
                                        DocTableAlign::Right => cell.justify_end(),
                                    };
                                    cell = cell.child(
                                        text(label)
                                            .min_w(px(0.0))
                                            .truncate()
                                            .text_size(px(12.0))
                                            .font_weight(FontWeight::MEDIUM)
                                            .text_color(AdaptiveUi::MUTED),
                                    );
                                    header_cells.push(cell.into_element());
                                }

                                view()
                                    .test_id("vv-doc-table-header")
                                    .flex_row()
                                    .items_center()
                                    .min_w(px(table_w))
                                    .h(px(DOC_TABLE_HEADER_HEIGHT))
                                    .flex_shrink_0()
                                    .bg(AdaptiveUi::SIDE)
                                    .border_b_1()
                                    .border_color(AdaptiveUi::LINE)
                                    .children(header_cells)
                                    .into_element()
                            }),
                        )
                        .child(
                            // Vertically scrollable viewport-culled body
                            scroll()
                                .test_id("vv-doc-table-body")
                                .flex_1()
                                .min_h(px(0.0))
                                .on_scroll(move |e: &ScrollEvent| {
                                    scroll_y.set(f32::from(e.offset.y).max(0.0));
                                })
                                .child(dynamic(move || {
                                    let cols = props.columns.get();
                                    let rows = props.rows.get();
                                    if cols.is_empty() {
                                        return view().into_element();
                                    }
                                    let widths = resolve_doc_table_col_widths(&cols, viewport_w.get());
                                    let table_w = doc_table_total_width(&widths);
                                    let base_rh = clamp_doc_table_row_height(props.row_height.get() as f64);
                                    let show_header = props.show_header.get();
                                    let striped = props.striped.get();
                                    let selected_row = props.selected_row.get();
                                    let selected_col = props.selected_col.get();
                                    let aligns: Vec<DocTableAlign> = cols
                                        .iter()
                                        .enumerate()
                                        .map(|(idx, col)| parse_doc_table_align(col.align.as_deref(), is_numeric_column(&rows, idx)))
                                        .collect();

                                    let row_heights: Vec<f32> = rows.iter().map(|r| r.height.map(clamp_doc_table_row_height).unwrap_or(base_rh)).collect();
                                    let range = visible_doc_table_rows(scroll_y.get(), viewport_h.get(), base_rh, rows.len(), DOC_TABLE_OVERSCAN_ROWS);

                                    let top_spacer_h: f32 = row_heights[..range.start].iter().sum();
                                    let bottom_spacer_h: f32 = row_heights[range.end..].iter().sum();
                                    let header_offset = if show_header { DOC_TABLE_HEADER_HEIGHT } else { 0.0 };

                                    let mut out: Vec<AnyElement> = Vec::with_capacity(range.len() + 2);
                                    if top_spacer_h > 0.0 {
                                        out.push(view().h(px(top_spacer_h)).flex_shrink_0().into_element());
                                    }

                                    let mut current_y = header_offset + top_spacer_h;
                                    for row_idx in range {
                                        let row = &rows[row_idx];
                                        let rh = row_heights[row_idx];
                                        let row_selected = row.selected.unwrap_or(false) || selected_row == Some(row_idx as u32);
                                        let row_bg = if row_selected {
                                            AdaptiveUi::SELECTED
                                        } else if striped && row_idx % 2 == 1 {
                                            AdaptiveUi::SIDE
                                        } else {
                                            AdaptiveUi::PAGE
                                        };
                                        let row_test_id = format!("vv-doc-table-row-{row_idx}");

                                        let mut cells_out: Vec<AnyElement> = Vec::with_capacity(cols.len());
                                        let mut col_x = 0.0f64;
                                        for (col_idx, &width) in widths.iter().enumerate() {
                                            let value = row.cells.get(col_idx).cloned().unwrap_or_default();
                                            let value_emit = value.clone();
                                            let is_active_cell = selected_row == Some(row_idx as u32) && selected_col == Some(col_idx as u32);
                                            let cell_test_id = format!("vv-doc-table-cell-{row_idx}-{col_idx}");
                                            let anchor_x = col_x;
                                            let anchor_y = current_y as f64;
                                            let anchor_w = width as f64;
                                            let anchor_h = rh as f64;
                                            col_x += anchor_w;

                                            let mut cell = view()
                                                .test_id(&cell_test_id)
                                                .role(AccessibilityRole::Button)
                                                .flex_row()
                                                .items_center()
                                                .w(px(width))
                                                .h(px(rh))
                                                .flex_shrink_0()
                                                .overflow_hidden()
                                                .px(px(10.0))
                                                .bg(if is_active_cell { AdaptiveUi::SELECTED } else { row_bg })
                                                .border_r_1()
                                                .border_color(if is_active_cell { AdaptiveUi::ACCENT } else { AdaptiveUi::LINE })
                                                .cursor_pointer()
                                                .hover(|s| s.bg(AdaptiveUi::HOVER))
                                                .on_press(move |_: &PressEvent| {
                                                    cx.emit(VvDocTableEvent::SelectCell(VvDocTableCellEvent {
                                                        row_index: row_idx as u32,
                                                        col_index: col_idx as u32,
                                                        is_header: false,
                                                        value: value_emit.clone(),
                                                        anchor_x: (anchor_x - scroll_x.get() as f64).max(0.0),
                                                        anchor_y: (anchor_y - scroll_y.get() as f64).max(header_offset as f64),
                                                        anchor_w,
                                                        anchor_h,
                                                    }));
                                                });
                                            cell = match aligns[col_idx] {
                                                DocTableAlign::Left => cell.justify_start(),
                                                DocTableAlign::Center => cell.justify_center(),
                                                DocTableAlign::Right => cell.justify_end(),
                                            };
                                            cell = cell.child(text(value).min_w(px(0.0)).truncate().text_size(px(12.5)).text_color(AdaptiveUi::INK));
                                            cells_out.push(cell.into_element());
                                        }

                                        out.push(
                                            view()
                                                .test_id(&row_test_id)
                                                .flex_row()
                                                .items_center()
                                                .min_w(px(table_w))
                                                .h(px(rh))
                                                .flex_shrink_0()
                                                .bg(row_bg)
                                                .border_b_1()
                                                .border_color(AdaptiveUi::LINE)
                                                .children(cells_out)
                                                .into_element(),
                                        );
                                        current_y += rh;
                                    }

                                    if bottom_spacer_h > 0.0 {
                                        out.push(view().h(px(bottom_spacer_h)).flex_shrink_0().into_element());
                                    }
                                    view().flex_col().min_w(px(table_w)).children(out).into_element()
                                })),
                        ),
                ),
        )
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_columns() -> Vec<VvDocTableColumn> {
        vec![
            VvDocTableColumn {
                header: "Metric".into(),
                width: Some(180.0),
                align: Some("left".into()),
                sort_dir: None,
            },
            VvDocTableColumn {
                header: "Before".into(),
                width: Some(120.0),
                align: None,
                sort_dir: Some("asc".into()),
            },
            VvDocTableColumn {
                header: "After".into(),
                width: Some(120.0),
                align: None,
                sort_dir: None,
            },
        ]
    }

    fn sample_rows() -> Vec<VvDocTableRow> {
        vec![
            VvDocTableRow {
                cells: vec!["RSS".into(), "480".into(), "$120.5".into()],
                height: None,
                selected: None,
            },
            VvDocTableRow {
                cells: vec!["Peak".into(), "1,024".into(), "32%".into()],
                height: Some(40.0),
                selected: Some(true),
            },
        ]
    }

    #[test]
    fn column_width_clamping_expansion_and_numeric_alignment_work_cleanly() {
        assert_eq!(clamp_doc_table_col_width(10.0), DOC_TABLE_MIN_COL_WIDTH);
        assert_eq!(clamp_doc_table_col_width(999.0), DOC_TABLE_MAX_COL_WIDTH);
        assert_eq!(clamp_doc_table_col_width(f64::NAN), DOC_TABLE_DEFAULT_COL_WIDTH);

        let cols = sample_columns();
        // Narrower container preserves natural widths for horizontal scroll.
        let narrow = resolve_doc_table_col_widths(&cols, 300.0);
        assert_eq!(narrow, vec![180.0, 120.0, 120.0]);
        assert_eq!(doc_table_total_width(&narrow), 420.0);

        // Wider container expands columns proportionally to fill available space.
        let wide = resolve_doc_table_col_widths(&cols, 840.0);
        assert_eq!(wide, vec![360.0, 240.0, 240.0]);
        assert_eq!(doc_table_total_width(&wide), 840.0);

        let rows = sample_rows();
        assert!(!is_numeric_column(&rows, 0));
        assert!(is_numeric_column(&rows, 1));
        assert!(is_numeric_column(&rows, 2));
        assert_eq!(parse_doc_table_align(None, true), DocTableAlign::Right);
        assert_eq!(parse_doc_table_align(Some("center"), true), DocTableAlign::Center);
        assert_eq!(parse_doc_table_align(None, false), DocTableAlign::Left);
    }

    #[test]
    fn viewport_culling_and_cell_hit_testing_handle_headers_and_bounds() {
        assert_eq!(visible_doc_table_rows(0.0, 340.0, 34.0, 0, 6), 0..0);
        assert_eq!(visible_doc_table_rows(0.0, 340.0, 34.0, 300, 6), 0..16);
        assert_eq!(visible_doc_table_rows(3400.0, 340.0, 34.0, 300, 6), 94..116);
        assert_eq!(visible_doc_table_rows(f32::NAN, f32::INFINITY, 0.0, 3, 2), 0..3);

        let widths = [180.0, 120.0, 120.0];
        let heights = [34.0, 40.0];

        assert_eq!(
            hit_test_doc_table(200.0, 10.0, &widths, &heights, true),
            Some(DocTableHit {
                row_index: None,
                col_index: 1,
                is_header: true,
            })
        );
        assert_eq!(
            hit_test_doc_table(310.0, DOC_TABLE_HEADER_HEIGHT + 10.0, &widths, &heights, true),
            Some(DocTableHit {
                row_index: Some(0),
                col_index: 2,
                is_header: false,
            })
        );
        assert_eq!(
            hit_test_doc_table(50.0, DOC_TABLE_HEADER_HEIGHT + 50.0, &widths, &heights, true),
            Some(DocTableHit {
                row_index: Some(1),
                col_index: 0,
                is_header: false,
            })
        );
        assert_eq!(hit_test_doc_table(500.0, 10.0, &widths, &heights, true), None);
        assert_eq!(hit_test_doc_table(-1.0, 10.0, &widths, &heights, true), None);
    }
}
