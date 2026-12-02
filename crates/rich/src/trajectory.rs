//! Native Rust `VvTrajectory` execution trajectory & tool-waterfall component (#251 T5).
//!
//! Renders viewport-culled agent turns, tool-call waterfall bars, nested subagent steps,
//! and expandable step details directly inside `crates/rich`, eliminating the QuickJS
//! node-tree explosion on long session trajectories.
//!
//! Typed `JsObject` props cross the bridge directly without `JSON.stringify`.

use std::ops::Range;

use nsh_core::prelude::*;

use crate::theme::AdaptiveUi;

/// Default collapsed trajectory step row height in logical points.
pub const TRAJECTORY_ROW_HEIGHT: f32 = 34.0;
/// Minimum extra height reserved for an expanded step detail panel.
pub const TRAJECTORY_DETAIL_MIN_HEIGHT: f32 = 52.0;
/// Turn/run group header height in logical points.
pub const TRAJECTORY_GROUP_HEADER_HEIGHT: f32 = 28.0;
/// Width of the right-hand timing waterfall bar track in logical points.
pub const TRAJECTORY_WATERFALL_WIDTH: f32 = 120.0;
/// Extra steps rendered above and below the scroll viewport.
pub const TRAJECTORY_OVERSCAN_ROWS: usize = 8;

/// One trajectory step or tool call passed to [`VvTrajectory`] without JSON serialization.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvTrajectoryStep {
    pub seq: u32,
    pub group_id: Option<SharedString>,
    pub group_title: Option<SharedString>,
    /// Semantic step kind (`"turn"`, `"thought"`, `"tool"`, `"message"`, `"error"`, `"subagent"`, `"status"`).
    pub kind: SharedString,
    pub title: SharedString,
    pub subtitle: Option<SharedString>,
    pub detail: Option<SharedString>,
    /// Optional semantic tone (`"ok"`, `"warn"`, `"bad"`, `"info"`, `"muted"`, `"leaf"`, `"wheat"`, `"berry"`, `"water"`).
    pub tone: Option<SharedString>,
    /// Nesting level for subagent / child tool steps.
    pub depth: Option<u32>,
    /// Relative start offset in milliseconds from trajectory start for waterfall placement.
    pub start_ms: Option<f64>,
    /// Step duration in milliseconds.
    pub duration_ms: Option<f64>,
    /// Optional pre-formatted duration label; auto-formatted from `duration_ms` when absent.
    pub duration_label: Option<SharedString>,
    /// Optional token summary label (e.g. `"1.4k tok"`).
    pub tokens_label: Option<SharedString>,
    pub expanded: Option<bool>,
    pub selected: Option<bool>,
    pub error: Option<bool>,
    pub running: Option<bool>,
}

/// Props of [`VvTrajectory`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvTrajectoryProps {
    /// Ordered trajectory steps to display inside the viewport-culled container.
    pub steps: Prop<Vec<VvTrajectoryStep>>,
    /// Total duration span in ms used to normalize waterfall bars (derived from steps when omitted).
    pub total_duration_ms: Prop<Option<f64>>,
    /// Base row height in logical points (default `34.0`).
    #[prop(default = TRAJECTORY_ROW_HEIGHT)]
    pub row_height: Prop<f32>,
    /// Shows proportional waterfall bars on the right side of each step (default `true`).
    #[prop(default = true)]
    pub show_waterfall: Prop<bool>,
    /// Uses denser padding for sidebar/embedded trajectory logs.
    #[prop(default)]
    pub compact: Prop<bool>,
    /// Optional empty-state placeholder message.
    pub empty_label: Prop<Option<SharedString>>,
}

/// Payload emitted when a step row or its expand disclosure is pressed.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvTrajectoryStepEvent {
    pub seq: u32,
    pub kind: SharedString,
    pub group_id: Option<SharedString>,
}

/// Payload emitted when a turn/run group header is pressed.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvTrajectoryGroupEvent {
    pub group_id: SharedString,
}

/// Narrow semantic events emitted by [`VvTrajectory`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvTrajectoryEvent {
    /// Fired when a step row is selected.
    #[args(event)]
    SelectStep(VvTrajectoryStepEvent),
    /// Fired when a step's expand/collapse disclosure is toggled.
    #[args(event)]
    ToggleExpand(VvTrajectoryStepEvent),
    /// Fired when a turn/run group header is clicked.
    #[args(event)]
    ToggleGroup(VvTrajectoryGroupEvent),
}

/// Normalized horizontal waterfall bar placement inside `[0.0, 1.0]`.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct WaterfallBar {
    pub left_frac: f32,
    pub width_frac: f32,
}

/// Aggregate step counts derived from a trajectory slice.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct TrajectorySummary {
    pub total_steps: usize,
    pub error_steps: usize,
    pub running_steps: usize,
}

/// Summarizes total, error, and currently-running steps in `steps`.
pub fn summarize_trajectory(steps: &[VvTrajectoryStep]) -> TrajectorySummary {
    let mut error_steps = 0usize;
    let mut running_steps = 0usize;
    for step in steps {
        if step.error.unwrap_or(false) || step.kind.as_ref() == "error" {
            error_steps += 1;
        }
        if step.running.unwrap_or(false) {
            running_steps += 1;
        }
    }
    TrajectorySummary {
        total_steps: steps.len(),
        error_steps,
        running_steps,
    }
}

/// Computes the total trajectory duration span in ms for waterfall normalization.
pub fn compute_total_span_ms(steps: &[VvTrajectoryStep], explicit_total_ms: Option<f64>) -> f64 {
    if let Some(total) = explicit_total_ms.filter(|v| v.is_finite() && *v > 0.0) {
        return total;
    }
    let mut max_end = 0.0f64;
    for step in steps {
        let start = step.start_ms.filter(|v| v.is_finite() && *v >= 0.0).unwrap_or(0.0);
        let dur = step.duration_ms.filter(|v| v.is_finite() && *v >= 0.0).unwrap_or(0.0);
        max_end = max_end.max(start + dur);
    }
    max_end
}

/// Computes normalized waterfall bar bounds inside `[0.0, 1.0]` for one step.
pub fn compute_waterfall_bar(start_ms: Option<f64>, duration_ms: Option<f64>, total_span_ms: f64) -> Option<WaterfallBar> {
    if !total_span_ms.is_finite() || total_span_ms <= 0.0 {
        return None;
    }
    let dur = duration_ms.filter(|v| v.is_finite() && *v > 0.0)?;
    let start = start_ms.filter(|v| v.is_finite() && *v >= 0.0).unwrap_or(0.0);
    let left_frac = ((start / total_span_ms) as f32).clamp(0.0, 0.96);
    let raw_w = ((dur / total_span_ms) as f32).clamp(0.03, 1.0);
    let width_frac = raw_w.min((1.0 - left_frac).max(0.03));
    Some(WaterfallBar { left_frac, width_frac })
}

/// Formats a step duration in milliseconds into a compact human-readable label.
pub fn format_duration_ms(duration_ms: f64) -> String {
    if !duration_ms.is_finite() || duration_ms < 0.0 {
        return "0ms".to_string();
    }
    if duration_ms < 1000.0 {
        return format!("{}ms", duration_ms.round() as u64);
    }
    let secs = duration_ms / 1000.0;
    if secs < 60.0 {
        return format!("{secs:.1}s");
    }
    let total_secs = secs.round() as u64;
    let mins = total_secs / 60;
    let rem = total_secs % 60;
    format!("{mins}m {rem}s")
}

/// Estimates one step's height in logical points for scroll virtualization.
pub fn estimate_step_height(step: &VvTrajectoryStep, base_row_height: f32) -> f32 {
    let base = if base_row_height.is_finite() && base_row_height > 20.0 {
        base_row_height
    } else {
        TRAJECTORY_ROW_HEIGHT
    };
    let mut height = base;
    if step.group_title.as_deref().is_some_and(|t| !t.is_empty()) {
        height += TRAJECTORY_GROUP_HEADER_HEIGHT;
    }
    if step.expanded.unwrap_or(false)
        && let Some(detail) = step.detail.as_deref().filter(|d| !d.is_empty())
    {
        let lines = detail.lines().count().clamp(1, 14) as f32;
        height += (lines * 16.0 + 16.0).max(TRAJECTORY_DETAIL_MIN_HEIGHT);
    }
    height
}

/// Computes the half-open step index range `[start, end)` visible inside the scroll viewport.
pub fn visible_trajectory_range(scroll_y: f32, viewport_height: f32, row_height: f32, total_steps: usize, overscan: usize) -> Range<usize> {
    if total_steps == 0 {
        return 0..0;
    }
    let rh = if row_height.is_finite() && row_height > 1.0 {
        row_height
    } else {
        TRAJECTORY_ROW_HEIGHT
    };
    let sy = if scroll_y.is_finite() && scroll_y > 0.0 { scroll_y } else { 0.0 };
    let vh = if viewport_height.is_finite() && viewport_height > 0.0 {
        viewport_height
    } else {
        rh * 20.0
    };
    let first = (sy / rh).floor().max(0.0) as usize;
    let visible_count = (vh / rh).ceil().max(1.0) as usize;
    let start = first.saturating_sub(overscan).min(total_steps);
    let end = first.saturating_add(visible_count).saturating_add(overscan).min(total_steps);
    start..end
}

fn step_tone_color(step: &VvTrajectoryStep) -> AdaptiveColor {
    if step.error.unwrap_or(false) || step.kind.as_ref() == "error" {
        return AdaptiveUi::BERRY;
    }
    match step.tone.as_deref() {
        Some("leaf" | "ok") => AdaptiveUi::OK_INK,
        Some("wheat" | "warn") => AdaptiveUi::WARN_INK,
        Some("berry" | "bad") => AdaptiveUi::BERRY,
        Some("water" | "info") => AdaptiveUi::WATER,
        Some("muted") => AdaptiveUi::MUTED,
        _ => match step.kind.as_ref() {
            "tool" => AdaptiveUi::WATER,
            "thought" => AdaptiveUi::MUTED,
            "subagent" => AdaptiveUi::WHEAT,
            "turn" => AdaptiveUi::ACCENT,
            _ => AdaptiveUi::INK,
        },
    }
}

fn step_badge_bg(step: &VvTrajectoryStep) -> AdaptiveColor {
    if step.error.unwrap_or(false) || step.kind.as_ref() == "error" {
        return AdaptiveUi::BAD_SOFT;
    }
    match step.tone.as_deref() {
        Some("leaf" | "ok") => AdaptiveUi::OK_SOFT,
        Some("berry" | "bad") => AdaptiveUi::BAD_SOFT,
        _ => AdaptiveUi::HOVER,
    }
}

/// Native viewport-culled agent execution trajectory & waterfall viewer.
#[component]
pub fn VvTrajectory(props: VvTrajectoryProps, cx: Scope<VvTrajectoryEvent>) -> impl IntoElement {
    let scroll_y = signal(0.0f32);
    let viewport_h = signal(540.0f32);

    view()
        .test_id("vv-trajectory")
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
                .test_id("vv-trajectory-body")
                .flex_1()
                .min_h(px(0.0))
                .on_scroll(move |e: &ScrollEvent| {
                    scroll_y.set(f32::from(e.offset.y).max(0.0));
                })
                .child(dynamic(move || {
                    let steps = props.steps.get();
                    if steps.is_empty() {
                        let empty = props
                            .empty_label
                            .get()
                            .filter(|s| !s.is_empty())
                            .unwrap_or_else(|| "No trajectory steps".into());
                        return view()
                            .test_id("vv-trajectory-empty")
                            .p(px(16.0))
                            .items_center()
                            .justify_center()
                            .child(text(empty).text_size(px(12.0)).text_color(AdaptiveUi::MUTED));
                    }

                    let compact = props.compact.get();
                    let show_waterfall = props.show_waterfall.get();
                    let base_rh = if compact {
                        (props.row_height.get() - 4.0).max(26.0)
                    } else {
                        props.row_height.get().max(28.0)
                    };
                    let total_span_ms = compute_total_span_ms(&steps, props.total_duration_ms.get());
                    let range = visible_trajectory_range(scroll_y.get(), viewport_h.get(), base_rh, steps.len(), TRAJECTORY_OVERSCAN_ROWS);

                    let top_spacer_h: f32 = steps[..range.start].iter().map(|s| estimate_step_height(s, base_rh)).sum();
                    let bottom_spacer_h: f32 = steps[range.end..].iter().map(|s| estimate_step_height(s, base_rh)).sum();

                    let mut out: Vec<AnyElement> = Vec::with_capacity(range.len() * 2 + 2);
                    if top_spacer_h > 0.0 {
                        out.push(view().h(px(top_spacer_h)).flex_shrink_0().into_element());
                    }

                    for idx in range {
                        let step = &steps[idx];
                        if let Some(group_title) = step.group_title.as_ref().filter(|t| !t.is_empty()) {
                            let gid = step.group_id.clone().unwrap_or_else(|| format!("g-{}", step.seq).into());
                            let group_test_id = format!("vv-trajectory-group-{gid}");
                            out.push(
                                view()
                                    .test_id(&group_test_id)
                                    .role(AccessibilityRole::Button)
                                    .flex_row()
                                    .items_center()
                                    .h(px(TRAJECTORY_GROUP_HEADER_HEIGHT))
                                    .flex_shrink_0()
                                    .px(px(12.0))
                                    .bg(AdaptiveUi::SIDE)
                                    .border_b_1()
                                    .border_color(AdaptiveUi::LINE)
                                    .cursor_pointer()
                                    .hover(|s| s.bg(AdaptiveUi::HOVER))
                                    .on_press(move |_: &PressEvent| {
                                        cx.emit(VvTrajectoryEvent::ToggleGroup(VvTrajectoryGroupEvent { group_id: gid.clone() }));
                                    })
                                    .child(
                                        text(group_title.clone())
                                            .min_w(px(0.0))
                                            .flex_1()
                                            .truncate()
                                            .text_size(px(11.0))
                                            .font_weight(FontWeight::MEDIUM)
                                            .text_color(AdaptiveUi::MUTED),
                                    )
                                    .into_element(),
                            );
                        }

                        let depth = step.depth.unwrap_or(0).min(6);
                        let indent = 10.0 + (depth as f32) * 14.0;
                        let expanded = step.expanded.unwrap_or(false);
                        let selected = step.selected.unwrap_or(false);
                        let has_detail = step.detail.as_deref().is_some_and(|d| !d.is_empty());
                        let tone_color = step_tone_color(step);
                        let badge_bg = step_badge_bg(step);
                        let row_test_id = format!("vv-trajectory-step-{}", step.seq);

                        let step_event_select = VvTrajectoryStepEvent {
                            seq: step.seq,
                            kind: step.kind.clone(),
                            group_id: step.group_id.clone(),
                        };
                        let step_event_toggle = step_event_select.clone();

                        let disclosure: AnyElement = if has_detail {
                            let glyph = if expanded { "v" } else { ">" };
                            view()
                                .role(AccessibilityRole::Button)
                                .w(px(18.0))
                                .h(px(18.0))
                                .flex_shrink_0()
                                .items_center()
                                .justify_center()
                                .rounded_sm()
                                .cursor_pointer()
                                .hover(|s| s.bg(AdaptiveUi::HOVER))
                                .on_press(move |_: &PressEvent| {
                                    cx.emit(VvTrajectoryEvent::ToggleExpand(step_event_toggle.clone()));
                                })
                                .child(text(glyph).text_size(px(10.0)).text_color(AdaptiveUi::MUTED))
                                .into_element()
                        } else {
                            view()
                                .w(px(18.0))
                                .h(px(18.0))
                                .flex_shrink_0()
                                .items_center()
                                .justify_center()
                                .child(view().w(px(6.0)).h(px(6.0)).rounded_full().bg(tone_color))
                                .into_element()
                        };

                        let mut row = view()
                            .test_id(&row_test_id)
                            .role(AccessibilityRole::Button)
                            .flex_row()
                            .items_center()
                            .gap(px(8.0))
                            .min_h(px(base_rh))
                            .flex_shrink_0()
                            .pl(px(indent))
                            .pr(px(12.0))
                            .bg(if selected { AdaptiveUi::SELECTED } else { AdaptiveUi::PAGE })
                            .border_b_1()
                            .border_color(AdaptiveUi::LINE)
                            .cursor_pointer()
                            .hover(|s| s.bg(AdaptiveUi::HOVER))
                            .on_press(move |_: &PressEvent| {
                                cx.emit(VvTrajectoryEvent::SelectStep(step_event_select.clone()));
                            })
                            .child(disclosure)
                            .child(
                                view()
                                    .flex_shrink_0()
                                    .rounded_sm()
                                    .bg(badge_bg)
                                    .px(px(6.0))
                                    .py(px(1.5))
                                    .child(text(step.kind.clone()).text_size(px(10.5)).text_color(tone_color)),
                            )
                            .child(
                                text(step.title.clone())
                                    .min_w(px(0.0))
                                    .flex_1()
                                    .truncate()
                                    .text_size(px(12.0))
                                    .text_color(AdaptiveUi::INK),
                            );

                        if let Some(sub) = step.subtitle.as_ref().filter(|s| !s.is_empty()) {
                            row = row.child(text(sub.clone()).max_w(px(200.0)).truncate().text_size(px(11.0)).text_color(AdaptiveUi::MUTED));
                        }

                        if let Some(tok) = step.tokens_label.as_ref().filter(|s| !s.is_empty()) {
                            row = row.child(text(tok.clone()).flex_shrink_0().text_size(px(10.5)).text_color(AdaptiveUi::FAINT));
                        }

                        let duration_text = step
                            .duration_label
                            .as_ref()
                            .filter(|s| !s.is_empty())
                            .map(|s| s.to_string())
                            .or_else(|| step.duration_ms.filter(|d| d.is_finite() && *d >= 0.0).map(format_duration_ms));
                        if let Some(dur) = duration_text {
                            row = row.child(text(dur).flex_shrink_0().text_size(px(10.5)).text_color(AdaptiveUi::MUTED));
                        }

                        if show_waterfall && let Some(bar) = compute_waterfall_bar(step.start_ms, step.duration_ms, total_span_ms) {
                            let left_px = bar.left_frac * TRAJECTORY_WATERFALL_WIDTH;
                            let width_px = (bar.width_frac * TRAJECTORY_WATERFALL_WIDTH).max(4.0);
                            row = row.child(
                                view()
                                    .relative()
                                    .w(px(TRAJECTORY_WATERFALL_WIDTH))
                                    .h(px(12.0))
                                    .flex_shrink_0()
                                    .rounded_sm()
                                    .bg(AdaptiveUi::SIDE)
                                    .child(
                                        view()
                                            .absolute()
                                            .left(px(left_px))
                                            .top(px(2.0))
                                            .w(px(width_px))
                                            .h(px(8.0))
                                            .rounded_sm()
                                            .bg(tone_color),
                                    ),
                            );
                        }

                        out.push(row.into_element());

                        if expanded && let Some(detail) = step.detail.as_ref().filter(|d| !d.is_empty()) {
                            let detail_test_id = format!("vv-trajectory-detail-{}", step.seq);
                            out.push(
                                view()
                                    .test_id(&detail_test_id)
                                    .flex_col()
                                    .pl(px(indent + 24.0))
                                    .pr(px(14.0))
                                    .py(px(8.0))
                                    .bg(AdaptiveUi::CODE_SURFACE)
                                    .border_b_1()
                                    .border_color(AdaptiveUi::LINE)
                                    .child(text(detail.clone()).text_size(px(11.5)).text_color(AdaptiveUi::MUTED))
                                    .into_element(),
                            );
                        }
                    }

                    if bottom_spacer_h > 0.0 {
                        out.push(view().h(px(bottom_spacer_h)).flex_shrink_0().into_element());
                    }

                    view().flex_col().children(out)
                })),
        )
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_steps() -> Vec<VvTrajectoryStep> {
        vec![
            VvTrajectoryStep {
                seq: 1,
                group_id: Some("turn-1".into()),
                group_title: Some("Turn 1".into()),
                kind: "tool".into(),
                title: "read_file".into(),
                subtitle: Some("crates/rich/src/lib.rs".into()),
                detail: Some("line 1\nline 2\nline 3".into()),
                tone: Some("info".into()),
                depth: Some(0),
                start_ms: Some(0.0),
                duration_ms: Some(250.0),
                duration_label: None,
                tokens_label: None,
                expanded: Some(true),
                selected: None,
                error: Some(false),
                running: Some(false),
            },
            VvTrajectoryStep {
                seq: 2,
                group_id: Some("turn-1".into()),
                group_title: None,
                kind: "error".into(),
                title: "cargo test failed".into(),
                subtitle: None,
                detail: None,
                tone: Some("bad".into()),
                depth: Some(1),
                start_ms: Some(250.0),
                duration_ms: Some(750.0),
                duration_label: None,
                tokens_label: Some("1.2k tok".into()),
                expanded: Some(false),
                selected: Some(true),
                error: Some(true),
                running: Some(true),
            },
        ]
    }

    #[test]
    fn waterfall_span_bar_and_duration_formatting_handle_edge_cases() {
        let steps = sample_steps();
        assert_eq!(compute_total_span_ms(&steps, None), 1000.0);
        assert_eq!(compute_total_span_ms(&steps, Some(2000.0)), 2000.0);
        assert_eq!(compute_total_span_ms(&steps, Some(f64::NAN)), 1000.0);

        let bar = compute_waterfall_bar(Some(250.0), Some(750.0), 1000.0).expect("valid bar");
        assert!((bar.left_frac - 0.25).abs() < 1e-5);
        assert!((bar.width_frac - 0.75).abs() < 1e-5);

        assert_eq!(compute_waterfall_bar(Some(0.0), Some(0.0), 1000.0), None);
        assert_eq!(compute_waterfall_bar(Some(0.0), Some(100.0), 0.0), None);

        assert_eq!(format_duration_ms(420.0), "420ms");
        assert_eq!(format_duration_ms(2450.0), "2.5s");
        assert_eq!(format_duration_ms(72_000.0), "1m 12s");
        assert_eq!(format_duration_ms(f64::NAN), "0ms");
    }

    #[test]
    fn trajectory_culling_heights_and_summary_stay_accurate() {
        let steps = sample_steps();
        let summary = summarize_trajectory(&steps);
        assert_eq!(summary.total_steps, 2);
        assert_eq!(summary.error_steps, 1);
        assert_eq!(summary.running_steps, 1);

        let h0 = estimate_step_height(&steps[0], TRAJECTORY_ROW_HEIGHT);
        let h1 = estimate_step_height(&steps[1], TRAJECTORY_ROW_HEIGHT);
        assert!(h0 > TRAJECTORY_ROW_HEIGHT + TRAJECTORY_GROUP_HEADER_HEIGHT);
        assert_eq!(h1, TRAJECTORY_ROW_HEIGHT);

        assert_eq!(visible_trajectory_range(0.0, 340.0, 34.0, 0, 8), 0..0);
        assert_eq!(visible_trajectory_range(0.0, 340.0, 34.0, 1000, 8), 0..18);
        assert_eq!(visible_trajectory_range(3400.0, 340.0, 34.0, 1000, 8), 92..118);
        assert_eq!(visible_trajectory_range(f32::NAN, f32::INFINITY, 0.0, 5, 2), 0..5);
    }
}
