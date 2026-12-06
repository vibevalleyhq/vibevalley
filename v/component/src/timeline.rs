//! Native Rust `VvTimeline` Gantt & schedule canvas component (#251 T3).
//!
//! Moves high-density multi-row schedule rendering, vertical row culling, horizontal
//! day-tick culling, today marker alignment, and bar geometry into `crates/rich`,
//! keeping filter controls, popovers, and route navigation in the thin TSX shell.
//!
//! Typed `JsObject` props cross the bridge directly without `JSON.stringify`.

use std::ops::Range;

use nsh_core::prelude::*;

use crate::theme::AdaptiveUi;

/// Header height for month & day ticks in logical points.
pub const TIMELINE_HEADER_HEIGHT: f32 = 40.0;
/// Default schedule lane height in logical points.
pub const TIMELINE_ROW_HEIGHT: f32 = 36.0;
/// Default left-side pinned label column width in logical points.
pub const TIMELINE_LABEL_COL_WIDTH: f32 = 220.0;
/// Minimum pinned label column width in logical points.
pub const TIMELINE_MIN_LABEL_WIDTH: f32 = 120.0;
/// Maximum pinned label column width in logical points.
pub const TIMELINE_MAX_LABEL_WIDTH: f32 = 420.0;
/// Minimum horizontal day column width in logical points.
pub const TIMELINE_MIN_DAY_WIDTH: f32 = 12.0;
/// Maximum horizontal day column width in logical points.
pub const TIMELINE_MAX_DAY_WIDTH: f32 = 96.0;
/// Default horizontal day column width in logical points.
pub const TIMELINE_DEFAULT_DAY_WIDTH: f32 = 28.0;
/// Gantt bar height inside a lane in logical points.
pub const TIMELINE_BAR_HEIGHT: f32 = 22.0;
/// Minimum bar pixel width that renders its title inside the bar rather than trailing to the right.
pub const TIMELINE_BAR_INSIDE_MIN: f32 = 120.0;
/// Minimum visual bar width so zero-duration milestones remain clickable.
pub const TIMELINE_MIN_BAR_WIDTH: f32 = 14.0;
/// Extra rows rendered above and below the scroll viewport.
pub const TIMELINE_OVERSCAN_ROWS: usize = 6;
/// Extra day columns rendered to the left and right of the horizontal viewport.
pub const TIMELINE_OVERSCAN_DAYS: usize = 8;

/// One day tick in the timeline header passed without JSON serialization.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvTimelineTick {
    pub day_index: i32,
    pub label: SharedString,
    pub month_label: Option<SharedString>,
    pub weekend: Option<bool>,
    pub today: Option<bool>,
}

/// One scheduled item/lane rendered in [`VvTimeline`].
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvTimelineItem {
    pub id: SharedString,
    pub title: SharedString,
    pub subtitle: Option<SharedString>,
    /// Offset in days from timeline origin `0.0`.
    pub start_day: f64,
    /// Span length in days (clamped to a clickable minimum).
    pub duration_days: f64,
    /// Optional semantic bar tone (`"leaf"`, `"wheat"`, `"berry"`, `"water"`, `"ok"`, `"warn"`, `"bad"`, `"info"`, `"muted"`).
    pub tone: Option<SharedString>,
    /// Tree nesting level for parent/sub-issue hierarchy.
    pub depth: Option<u32>,
    pub is_parent: Option<bool>,
    pub collapsed: Option<bool>,
    pub selected: Option<bool>,
    pub overdue: Option<bool>,
    /// Optional completion ratio in `0.0..=1.0`.
    pub progress: Option<f64>,
}

/// Props of [`VvTimeline`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvTimelineProps {
    /// Ordered timeline lanes to display inside the viewport-culled canvas.
    pub items: Prop<Vec<VvTimelineItem>>,
    /// Ordered day ticks covering `[0, ticks.len())`.
    pub ticks: Prop<Vec<VvTimelineTick>>,
    /// Horizontal width per day in logical points (default `28.0`).
    #[prop(default = TIMELINE_DEFAULT_DAY_WIDTH)]
    pub day_width: Prop<f32>,
    /// Lane height in logical points (default `36.0`).
    #[prop(default = TIMELINE_ROW_HEIGHT)]
    pub row_height: Prop<f32>,
    /// Pinned left label column width in logical points (default `220.0`).
    #[prop(default = TIMELINE_LABEL_COL_WIDTH)]
    pub label_width: Prop<f32>,
    /// Optional fractional day offset for the vertical today hairline marker.
    pub today_day: Prop<Option<f64>>,
    /// Disables interactive schedule shifts when `true`.
    #[prop(default)]
    pub read_only: Prop<bool>,
}

/// Payload emitted when a timeline item bar or label row is pressed.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvTimelineItemEvent {
    pub id: SharedString,
    pub row_index: u32,
    pub anchor_x: f64,
    pub anchor_y: f64,
    pub anchor_w: f64,
    pub anchor_h: f64,
}

/// Payload emitted when a parent row's disclosure control is toggled.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvTimelineToggleEvent {
    pub id: SharedString,
}

/// Payload emitted when an item is shifted by an integer number of days.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvTimelineShiftEvent {
    pub id: SharedString,
    pub delta_days: i32,
}

/// Narrow semantic events emitted by [`VvTimeline`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvTimelineEvent {
    /// Fired when a timeline row or Gantt bar is clicked.
    #[args(event)]
    SelectItem(VvTimelineItemEvent),
    /// Fired when a parent item's expand/collapse chevron is pressed.
    #[args(event)]
    ToggleCollapse(VvTimelineToggleEvent),
    /// Fired when an item's schedule is shifted by `delta_days`.
    #[args(event)]
    ShiftItem(VvTimelineShiftEvent),
}

/// Horizontal pixel geometry for a timeline bar inside the grid canvas.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct TimelineBarRect {
    pub x: f32,
    pub width: f32,
    pub title_inside: bool,
}

/// Clamps day column width to `[TIMELINE_MIN_DAY_WIDTH, TIMELINE_MAX_DAY_WIDTH]`.
pub fn clamp_day_width(day_width: f32) -> f32 {
    if !day_width.is_finite() {
        return TIMELINE_DEFAULT_DAY_WIDTH;
    }
    day_width.clamp(TIMELINE_MIN_DAY_WIDTH, TIMELINE_MAX_DAY_WIDTH)
}

/// Clamps left label column width to `[TIMELINE_MIN_LABEL_WIDTH, TIMELINE_MAX_LABEL_WIDTH]`.
pub fn clamp_label_width(label_width: f32) -> f32 {
    if !label_width.is_finite() {
        return TIMELINE_LABEL_COL_WIDTH;
    }
    label_width.clamp(TIMELINE_MIN_LABEL_WIDTH, TIMELINE_MAX_LABEL_WIDTH)
}

/// Returns whether a timeline bar intersects the horizontal visible window (plus overscan) so off-screen bars can be culled.
pub fn bar_intersects_horizontal_viewport(rect: TimelineBarRect, scroll_x: f32, grid_viewport_width: f32, day_width: f32, overscan_days: usize) -> bool {
    let margin = overscan_days as f32 * clamp_day_width(day_width);
    let min_x = (scroll_x - margin).max(0.0);
    let max_x = scroll_x + grid_viewport_width.max(240.0) + margin;
    let bar_end = rect.x + rect.width + if rect.title_inside { 0.0 } else { 180.0 };
    bar_end >= min_x && rect.x <= max_x
}

/// Computes the half-open row index range `[start, end)` visible inside the vertical scroll viewport.
pub fn visible_timeline_rows(scroll_y: f32, viewport_height: f32, row_height: f32, total_rows: usize, overscan: usize) -> Range<usize> {
    if total_rows == 0 {
        return 0..0;
    }
    let rh = if row_height.is_finite() && row_height > 1.0 {
        row_height
    } else {
        TIMELINE_ROW_HEIGHT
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

/// Computes the half-open day index range `[start, end)` visible inside the horizontal scroll viewport.
pub fn visible_day_range(scroll_x: f32, viewport_width: f32, day_width: f32, total_days: usize, overscan: usize) -> Range<usize> {
    if total_days == 0 {
        return 0..0;
    }
    let dw = clamp_day_width(day_width);
    let sx = if scroll_x.is_finite() && scroll_x > 0.0 { scroll_x } else { 0.0 };
    let vw = if viewport_width.is_finite() && viewport_width > 0.0 {
        viewport_width
    } else {
        dw * 32.0
    };
    let first = (sx / dw).floor().max(0.0) as usize;
    let visible_count = (vw / dw).ceil().max(1.0) as usize;
    let start = first.saturating_sub(overscan).min(total_days);
    let end = first.saturating_add(visible_count).saturating_add(overscan).min(total_days);
    start..end
}

/// Total pixel width of the timeline grid for `total_days`.
pub fn timeline_canvas_width(total_days: usize, day_width: f32) -> f32 {
    (total_days as f32 * clamp_day_width(day_width)).max(320.0)
}

/// Computes bar pixel `x`, clamped `width`, and whether the title fits inside the bar.
pub fn compute_bar_rect(start_day: f64, duration_days: f64, day_width: f32) -> TimelineBarRect {
    let dw = clamp_day_width(day_width);
    let start = if start_day.is_finite() { start_day.max(0.0) as f32 } else { 0.0 };
    let dur = if duration_days.is_finite() { duration_days.max(0.5) as f32 } else { 1.0 };
    let x = start * dw;
    let width = (dur * dw).max(TIMELINE_MIN_BAR_WIDTH);
    TimelineBarRect {
        x,
        width,
        title_inside: width >= TIMELINE_BAR_INSIDE_MIN,
    }
}

/// Computes the x pixel position of the vertical today hairline when it falls within `[0, total_days]`.
pub fn today_marker_x(today_day: Option<f64>, day_width: f32, total_days: usize) -> Option<f32> {
    let day = today_day?;
    if !day.is_finite() || day < 0.0 || day > total_days as f64 {
        return None;
    }
    Some(day as f32 * clamp_day_width(day_width))
}

/// Snaps a horizontal pointer drag delta in points to the nearest whole day count.
pub fn snap_pixel_delta_to_days(delta_px: f32, day_width: f32) -> i32 {
    if !delta_px.is_finite() {
        return 0;
    }
    (delta_px / clamp_day_width(day_width)).round() as i32
}

fn bar_fill_color(tone: Option<&str>, overdue: bool) -> AdaptiveColor {
    if overdue {
        return AdaptiveUi::BAD_SOFT;
    }
    match tone {
        Some("leaf" | "ok") => AdaptiveUi::OK_SOFT,
        Some("berry" | "bad") => AdaptiveUi::BAD_SOFT,
        Some("wheat" | "warn") => AdaptiveUi::HOVER,
        Some("water" | "info") => AdaptiveUi::SELECTED,
        _ => AdaptiveUi::SIDE,
    }
}

fn bar_accent_color(tone: Option<&str>, overdue: bool) -> AdaptiveColor {
    if overdue {
        return AdaptiveUi::BERRY;
    }
    match tone {
        Some("leaf" | "ok") => AdaptiveUi::LEAF,
        Some("berry" | "bad") => AdaptiveUi::BERRY,
        Some("wheat" | "warn") => AdaptiveUi::WHEAT,
        Some("water" | "info") => AdaptiveUi::WATER,
        _ => AdaptiveUi::ACCENT,
    }
}

fn bar_ink_color(tone: Option<&str>, overdue: bool) -> AdaptiveColor {
    if overdue {
        return AdaptiveUi::BERRY;
    }
    match tone {
        Some("leaf" | "ok") => AdaptiveUi::OK_INK,
        Some("berry" | "bad") => AdaptiveUi::BERRY,
        Some("wheat" | "warn") => AdaptiveUi::WARN_INK,
        Some("water" | "info") => AdaptiveUi::WATER,
        _ => AdaptiveUi::INK,
    }
}

/// Computes the top viewport offset for the pinned left label column so rendered rows stay vertically aligned with the scrolled timeline lanes.
pub fn left_label_viewport_offset(scroll_y: f32, range_start: usize, row_height: f32) -> f32 {
    let sy = if scroll_y.is_finite() && scroll_y > 0.0 { scroll_y } else { 0.0 };
    let rh = if row_height.is_finite() && row_height > 1.0 {
        row_height
    } else {
        TIMELINE_ROW_HEIGHT
    };
    (range_start as f32 * rh) - sy
}

/// Native viewport-culled 2D schedule / Gantt timeline for VibeValley issues and Bases.
#[component]
pub fn VvTimeline(props: VvTimelineProps, cx: Scope<VvTimelineEvent>) -> impl IntoElement {
    let scroll_x = signal(0.0f32);
    let scroll_y = signal(0.0f32);
    let viewport_w = signal(840.0f32);
    let viewport_h = signal(520.0f32);

    view()
        .test_id("vv-timeline")
        .flex_row()
        .min_h(px(0.0))
        .min_w(px(0.0))
        .flex_1()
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
            // Pinned left label column
            dynamic(move || {
                let lw = clamp_label_width(props.label_width.get());
                let rh = props.row_height.get().max(26.0);
                let items = props.items.get();
                let sy = scroll_y.get();
                let range = visible_timeline_rows(sy, viewport_h.get(), rh, items.len(), TIMELINE_OVERSCAN_ROWS);
                let label_top_offset = left_label_viewport_offset(sy, range.start, rh);

                let mut rows_out: Vec<AnyElement> = Vec::with_capacity(range.len());
                for row_idx in range {
                    let item = &items[row_idx];
                    let selected = item.selected.unwrap_or(false);
                    let depth = item.depth.unwrap_or(0).min(5);
                    let indent = 10.0 + (depth as f32) * 14.0;
                    let is_parent = item.is_parent.unwrap_or(false);
                    let collapsed = item.collapsed.unwrap_or(false);
                    let id_select = item.id.clone();
                    let id_toggle = item.id.clone();
                    let row_test_id = format!("vv-timeline-label-{}", item.id);
                    let y_pos = (TIMELINE_HEADER_HEIGHT + row_idx as f32 * rh) as f64;

                    let toggle_el: AnyElement = if is_parent {
                        let glyph = if collapsed { ">" } else { "v" };
                        view()
                            .role(AccessibilityRole::Button)
                            .w(px(16.0))
                            .h(px(16.0))
                            .flex_shrink_0()
                            .items_center()
                            .justify_center()
                            .rounded_sm()
                            .cursor_pointer()
                            .hover(|s| s.bg(AdaptiveUi::HOVER))
                            .on_press(move |_: &PressEvent| {
                                cx.emit(VvTimelineEvent::ToggleCollapse(VvTimelineToggleEvent { id: id_toggle.clone() }));
                            })
                            .child(text(glyph).text_size(px(10.0)).text_color(AdaptiveUi::MUTED))
                            .into_element()
                    } else {
                        view().w(px(8.0)).flex_shrink_0().into_element()
                    };

                    let mut label_row = view()
                        .test_id(&row_test_id)
                        .role(AccessibilityRole::Button)
                        .flex_row()
                        .items_center()
                        .gap(px(6.0))
                        .w(px(lw))
                        .h(px(rh))
                        .flex_shrink_0()
                        .pl(px(indent))
                        .pr(px(10.0))
                        .bg(if selected { AdaptiveUi::SELECTED } else { AdaptiveUi::PAGE })
                        .border_b_1()
                        .border_color(AdaptiveUi::LINE)
                        .cursor_pointer()
                        .hover(|s| s.bg(AdaptiveUi::HOVER))
                        .on_press(move |_: &PressEvent| {
                            cx.emit(VvTimelineEvent::SelectItem(VvTimelineItemEvent {
                                id: id_select.clone(),
                                row_index: row_idx as u32,
                                anchor_x: 0.0,
                                anchor_y: (y_pos - scroll_y.get() as f64).max(TIMELINE_HEADER_HEIGHT as f64),
                                anchor_w: lw as f64,
                                anchor_h: rh as f64,
                            }));
                        })
                        .child(toggle_el)
                        .child(
                            text(item.title.clone())
                                .min_w(px(0.0))
                                .flex_1()
                                .truncate()
                                .text_size(px(12.0))
                                .text_color(AdaptiveUi::INK),
                        );

                    if let Some(sub) = item.subtitle.as_ref().filter(|s| !s.is_empty()) {
                        label_row = label_row.child(text(sub.clone()).flex_shrink_0().text_size(px(10.5)).text_color(AdaptiveUi::FAINT));
                    }
                    rows_out.push(label_row.into_element());
                }

                view()
                    .test_id("vv-timeline-labels")
                    .flex_col()
                    .w(px(lw))
                    .flex_shrink_0()
                    .h_full()
                    .border_r_1()
                    .border_color(AdaptiveUi::LINE)
                    .child(
                        view()
                            .h(px(TIMELINE_HEADER_HEIGHT))
                            .flex_shrink_0()
                            .flex_row()
                            .items_center()
                            .px(px(12.0))
                            .bg(AdaptiveUi::SIDE)
                            .border_b_1()
                            .border_color(AdaptiveUi::LINE)
                            .child(
                                text(format!("Items ({})", items.len()))
                                    .text_size(px(11.5))
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(AdaptiveUi::MUTED),
                            ),
                    )
                    .child(
                        view().relative().flex_1().min_h(px(0.0)).overflow_hidden().child(
                            view()
                                .absolute()
                                .left(px(0.0))
                                .right(px(0.0))
                                .top(px(label_top_offset))
                                .flex_col()
                                .children(rows_out),
                        ),
                    )
            }),
        )
        .child(
            // Horizontally scrollable timeline grid
            scroll()
                .horizontal()
                .test_id("vv-timeline-hscroll")
                .flex_1()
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
                            // Viewport-culled day tick header
                            dynamic(move || {
                                let ticks = props.ticks.get();
                                let dw = clamp_day_width(props.day_width.get());
                                let lw = clamp_label_width(props.label_width.get());
                                let canvas_w = timeline_canvas_width(ticks.len(), dw);
                                let grid_vw = (viewport_w.get() - lw).max(240.0);
                                let day_range = visible_day_range(scroll_x.get(), grid_vw, dw, ticks.len(), TIMELINE_OVERSCAN_DAYS);

                                let left_spacer_w = day_range.start as f32 * dw;
                                let right_spacer_w = ticks.len().saturating_sub(day_range.end) as f32 * dw;
                                let mut cells: Vec<AnyElement> = Vec::with_capacity(day_range.len() + 2);
                                if left_spacer_w > 0.0 {
                                    cells.push(view().w(px(left_spacer_w)).h(px(TIMELINE_HEADER_HEIGHT)).flex_shrink_0().into_element());
                                }
                                for day_idx in day_range {
                                    let tick = &ticks[day_idx];
                                    let is_today = tick.today.unwrap_or(false);
                                    let is_weekend = tick.weekend.unwrap_or(false);
                                    let mut cell = view()
                                        .flex_col()
                                        .items_center()
                                        .justify_center()
                                        .w(px(dw))
                                        .h(px(TIMELINE_HEADER_HEIGHT))
                                        .flex_shrink_0()
                                        .border_r_1()
                                        .border_color(AdaptiveUi::LINE)
                                        .bg(if is_today {
                                            AdaptiveUi::SELECTED
                                        } else if is_weekend {
                                            AdaptiveUi::HOVER
                                        } else {
                                            AdaptiveUi::SIDE
                                        });
                                    if let Some(month) = tick.month_label.as_ref().filter(|m| !m.is_empty()) {
                                        cell = cell.child(
                                            text(month.clone())
                                                .text_size(px(9.5))
                                                .font_weight(FontWeight::MEDIUM)
                                                .text_color(AdaptiveUi::ACCENT),
                                        );
                                    }
                                    cell = cell.child(text(tick.label.clone()).text_size(px(10.5)).text_color(if is_today {
                                        AdaptiveUi::ACCENT
                                    } else {
                                        AdaptiveUi::MUTED
                                    }));
                                    cells.push(cell.into_element());
                                }
                                if right_spacer_w > 0.0 {
                                    cells.push(view().w(px(right_spacer_w)).h(px(TIMELINE_HEADER_HEIGHT)).flex_shrink_0().into_element());
                                }

                                view()
                                    .test_id("vv-timeline-header")
                                    .flex_row()
                                    .items_center()
                                    .min_w(px(canvas_w))
                                    .h(px(TIMELINE_HEADER_HEIGHT))
                                    .flex_shrink_0()
                                    .bg(AdaptiveUi::SIDE)
                                    .border_b_1()
                                    .border_color(AdaptiveUi::LINE)
                                    .children(cells)
                            }),
                        )
                        .child(
                            // Vertically scrollable viewport-culled timeline lanes
                            scroll()
                                .test_id("vv-timeline-body")
                                .flex_1()
                                .min_h(px(0.0))
                                .on_scroll(move |e: &ScrollEvent| {
                                    scroll_y.set(f32::from(e.offset.y).max(0.0));
                                })
                                .child(dynamic(move || {
                                    let items = props.items.get();
                                    let ticks = props.ticks.get();
                                    let dw = clamp_day_width(props.day_width.get());
                                    let lw = clamp_label_width(props.label_width.get());
                                    let rh = props.row_height.get().max(26.0);
                                    let read_only = props.read_only.get();
                                    let canvas_w = timeline_canvas_width(ticks.len(), dw);
                                    let grid_vw = (viewport_w.get() - lw).max(240.0);
                                    let today_x = today_marker_x(props.today_day.get(), dw, ticks.len());
                                    let row_range = visible_timeline_rows(scroll_y.get(), viewport_h.get(), rh, items.len(), TIMELINE_OVERSCAN_ROWS);

                                    let top_spacer_h = row_range.start as f32 * rh;
                                    let bottom_spacer_h = items.len().saturating_sub(row_range.end) as f32 * rh;

                                    let mut lanes: Vec<AnyElement> = Vec::with_capacity(row_range.len() + 2);
                                    if top_spacer_h > 0.0 {
                                        lanes.push(view().h(px(top_spacer_h)).flex_shrink_0().into_element());
                                    }

                                    for row_idx in row_range {
                                        let item = &items[row_idx];
                                        let rect = compute_bar_rect(item.start_day, item.duration_days, dw);
                                        let overdue = item.overdue.unwrap_or(false);
                                        let selected = item.selected.unwrap_or(false);
                                        let bar_visible = bar_intersects_horizontal_viewport(rect, scroll_x.get(), grid_vw, dw, TIMELINE_OVERSCAN_DAYS);
                                        let mut lane = view()
                                            .relative()
                                            .min_w(px(canvas_w))
                                            .h(px(rh))
                                            .flex_shrink_0()
                                            .bg(if selected { AdaptiveUi::SELECTED } else { AdaptiveUi::PAGE })
                                            .border_b_1()
                                            .border_color(AdaptiveUi::LINE);

                                        if bar_visible {
                                            let tone = item.tone.as_deref();
                                            let fill = bar_fill_color(tone, overdue);
                                            let accent = bar_accent_color(tone, overdue);
                                            let ink = bar_ink_color(tone, overdue);
                                            let bar_top = ((rh - TIMELINE_BAR_HEIGHT) * 0.5).max(2.0);
                                            let id_bar = item.id.clone();
                                            let bar_test_id = format!("vv-timeline-bar-{}", item.id);
                                            let row_y = (TIMELINE_HEADER_HEIGHT + row_idx as f32 * rh) as f64;

                                            let mut bar = view()
                                                .test_id(&bar_test_id)
                                                .role(AccessibilityRole::Button)
                                                .absolute()
                                                .left(px(rect.x))
                                                .top(px(bar_top))
                                                .w(px(rect.width))
                                                .h(px(TIMELINE_BAR_HEIGHT))
                                                .flex_row()
                                                .items_center()
                                                .overflow_hidden()
                                                .rounded_md()
                                                .bg(fill)
                                                .border_1()
                                                .border_color(if selected { AdaptiveUi::ACCENT } else { accent })
                                                .cursor_pointer()
                                                .on_press(move |_: &PressEvent| {
                                                    cx.emit(VvTimelineEvent::SelectItem(VvTimelineItemEvent {
                                                        id: id_bar.clone(),
                                                        row_index: row_idx as u32,
                                                        anchor_x: (rect.x - scroll_x.get()).max(0.0) as f64,
                                                        anchor_y: (row_y - scroll_y.get() as f64).max(TIMELINE_HEADER_HEIGHT as f64),
                                                        anchor_w: rect.width as f64,
                                                        anchor_h: TIMELINE_BAR_HEIGHT as f64,
                                                    }));
                                                });

                                            if let Some(progress) = item.progress.filter(|p| p.is_finite() && *p > 0.0) {
                                                let clamped = (progress as f32).clamp(0.0, 1.0);
                                                bar = bar.child(
                                                    view()
                                                        .absolute()
                                                        .left(px(0.0))
                                                        .bottom(px(0.0))
                                                        .h(px(3.0))
                                                        .w(px(rect.width * clamped))
                                                        .bg(accent),
                                                );
                                            }

                                            if !read_only && selected {
                                                let id_prev = item.id.clone();
                                                let id_next = item.id.clone();
                                                let prev_tid = format!("vv-timeline-shift-prev-{}", item.id);
                                                let next_tid = format!("vv-timeline-shift-next-{}", item.id);
                                                bar = bar.child(
                                                    view()
                                                        .test_id(&prev_tid)
                                                        .role(AccessibilityRole::Button)
                                                        .w(px(14.0))
                                                        .h_full()
                                                        .items_center()
                                                        .justify_center()
                                                        .cursor_pointer()
                                                        .on_press(move |_: &PressEvent| {
                                                            cx.emit(VvTimelineEvent::ShiftItem(VvTimelineShiftEvent {
                                                                id: id_prev.clone(),
                                                                delta_days: -1,
                                                            }));
                                                        })
                                                        .child(text("‹").text_size(px(11.0)).text_color(ink)),
                                                );
                                                if rect.title_inside {
                                                    bar = bar.child(
                                                        text(item.title.clone())
                                                            .px(px(4.0))
                                                            .min_w(px(0.0))
                                                            .flex_1()
                                                            .truncate()
                                                            .text_size(px(11.0))
                                                            .text_color(ink),
                                                    );
                                                }
                                                bar = bar.child(
                                                    view()
                                                        .test_id(&next_tid)
                                                        .role(AccessibilityRole::Button)
                                                        .w(px(14.0))
                                                        .h_full()
                                                        .items_center()
                                                        .justify_center()
                                                        .cursor_pointer()
                                                        .on_press(move |_: &PressEvent| {
                                                            cx.emit(VvTimelineEvent::ShiftItem(VvTimelineShiftEvent {
                                                                id: id_next.clone(),
                                                                delta_days: 1,
                                                            }));
                                                        })
                                                        .child(text("›").text_size(px(11.0)).text_color(ink)),
                                                );
                                            } else if rect.title_inside {
                                                bar = bar.child(
                                                    text(item.title.clone())
                                                        .px(px(8.0))
                                                        .min_w(px(0.0))
                                                        .flex_1()
                                                        .truncate()
                                                        .text_size(px(11.0))
                                                        .text_color(ink),
                                                );
                                            }

                                            lane = lane.child(bar);

                                            if !rect.title_inside {
                                                lane = lane.child(
                                                    view()
                                                        .absolute()
                                                        .left(px(rect.x + rect.width + 6.0))
                                                        .top(px(bar_top + 3.0))
                                                        .child(text(item.title.clone()).text_size(px(11.0)).text_color(AdaptiveUi::MUTED)),
                                                );
                                            }
                                        }

                                        if let Some(tx) = today_x {
                                            lane = lane.child(view().absolute().left(px(tx)).top(px(0.0)).w(px(1.5)).h(px(rh)).bg(AdaptiveUi::ACCENT));
                                        }

                                        lanes.push(lane.into_element());
                                    }

                                    if bottom_spacer_h > 0.0 {
                                        lanes.push(view().h(px(bottom_spacer_h)).flex_shrink_0().into_element());
                                    }

                                    view().flex_col().min_w(px(canvas_w)).children(lanes)
                                })),
                        ),
                ),
        )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn visible_timeline_rows_and_days_cull_with_overscan_and_handle_non_finite() {
        assert_eq!(visible_timeline_rows(0.0, 360.0, 36.0, 0, 6), 0..0);
        assert_eq!(visible_timeline_rows(0.0, 360.0, 36.0, 200, 6), 0..16);
        assert_eq!(visible_timeline_rows(3600.0, 360.0, 36.0, 200, 6), 94..116);
        assert_eq!(visible_timeline_rows(f32::NAN, f32::INFINITY, 0.0, 4, 2), 0..4);

        assert_eq!(visible_day_range(0.0, 560.0, 28.0, 0, 8), 0..0);
        assert_eq!(visible_day_range(0.0, 560.0, 28.0, 180, 8), 0..28);
        assert_eq!(visible_day_range(1400.0, 560.0, 28.0, 180, 8), 42..78);
        assert_eq!(visible_day_range(5000.0, 560.0, 28.0, 180, 8), 170..180);
    }

    #[test]
    fn bar_geometry_today_marker_and_pixel_snap_stay_bounded() {
        assert_eq!(clamp_day_width(2.0), TIMELINE_MIN_DAY_WIDTH);
        assert_eq!(clamp_day_width(200.0), TIMELINE_MAX_DAY_WIDTH);
        assert_eq!(clamp_day_width(f32::NAN), TIMELINE_DEFAULT_DAY_WIDTH);
        assert_eq!(clamp_label_width(40.0), TIMELINE_MIN_LABEL_WIDTH);
        assert_eq!(clamp_label_width(800.0), TIMELINE_MAX_LABEL_WIDTH);

        let wide = compute_bar_rect(3.0, 6.0, 28.0);
        assert_eq!(wide.x, 84.0);
        assert_eq!(wide.width, 168.0);
        assert!(wide.title_inside);

        let milestone = compute_bar_rect(-2.0, 0.0, 28.0);
        assert_eq!(milestone.x, 0.0);
        assert_eq!(milestone.width, TIMELINE_MIN_BAR_WIDTH);
        assert!(!milestone.title_inside);

        assert_eq!(today_marker_x(Some(10.0), 28.0, 90), Some(280.0));
        assert_eq!(today_marker_x(Some(-1.0), 28.0, 90), None);
        assert_eq!(today_marker_x(Some(95.0), 28.0, 90), None);
        assert_eq!(today_marker_x(Some(f64::NAN), 28.0, 90), None);

        assert_eq!(snap_pixel_delta_to_days(42.0, 28.0), 2);
        assert_eq!(snap_pixel_delta_to_days(-42.0, 28.0), -2);
        assert_eq!(snap_pixel_delta_to_days(f32::NAN, 28.0), 0);
    }

    #[test]
    fn regression_timeline_left_label_offset_tracks_scroll_y() {
        assert_eq!(left_label_viewport_offset(0.0, 0, 36.0), 0.0);
        assert_eq!(left_label_viewport_offset(3600.0, 94, 36.0), -216.0);
        assert_eq!(left_label_viewport_offset(f32::NAN, 0, 36.0), 0.0);
    }

    #[test]
    fn regression_timeline_horizontal_bar_culling() {
        let early = compute_bar_rect(0.0, 5.0, 28.0);
        let mid = compute_bar_rect(60.0, 4.0, 28.0);
        let late = compute_bar_rect(140.0, 3.0, 28.0);
        // Viewport scrolled around day 50..70 (x=1400..1960) with 8-day overscan (224px).
        assert!(!bar_intersects_horizontal_viewport(early, 1400.0, 560.0, 28.0, 8));
        assert!(bar_intersects_horizontal_viewport(mid, 1400.0, 560.0, 28.0, 8));
        assert!(!bar_intersects_horizontal_viewport(late, 1400.0, 560.0, 28.0, 8));
    }
}
