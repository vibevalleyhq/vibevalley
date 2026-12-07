//! Native Rust `VvTrajectory` execution trajectory & tool-waterfall component (#251 T5, #408).
//!
//! Renders viewport-culled agent turns, deduplicated turn group headers with vector icons,
//! semantic localized badges, structured expandable details (message / input / output),
//! copy/mark-wrong actions, and inline timing waterfall bars directly inside `crates/rich`.
//!
//! Typed `JsObject` props cross the bridge directly without `JSON.stringify`.

use std::ops::Range;

use nsh_core::prelude::*;

use crate::icon::vv_icon;
use crate::theme::{AdaptiveUi, CODE_FONT_MONO};

/// Default collapsed trajectory step row height in logical points (high-density single-line table).
pub const TRAJECTORY_ROW_HEIGHT: f32 = 28.0;
/// Minimum extra height reserved for an expanded step detail panel.
pub const TRAJECTORY_DETAIL_MIN_HEIGHT: f32 = 52.0;
/// Turn/run group header height in logical points.
pub const TRAJECTORY_GROUP_HEADER_HEIGHT: f32 = 28.0;
/// Width of the right-hand timing waterfall bar track in logical points.
pub const TRAJECTORY_WATERFALL_WIDTH: f32 = 88.0;
/// Extra steps rendered above and below the scroll viewport.
pub const TRAJECTORY_OVERSCAN_ROWS: usize = 8;
/// Maximum lines rendered per detail section to keep scroll height estimation exact.
const DETAIL_MAX_LINES_PER_SECTION: usize = 16;

/// One trajectory step or tool call passed to [`VvTrajectory`] without JSON serialization.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvTrajectoryStep {
    pub seq: u32,
    pub group_id: Option<SharedString>,
    /// Turn header primary label (e.g. `"第 5 轮"`). Rendered once per contiguous group.
    pub group_title: Option<SharedString>,
    /// Optional first-line prompt/ask preview displayed inside the turn group header.
    pub group_summary: Option<SharedString>,
    /// Compact metadata displayed on the right side of the turn group header (e.g. `"3 工具 · 2.4s · 1.2k/300"`).
    pub group_meta: Option<SharedString>,
    /// Whether this turn group is currently collapsed (controls chevron icon & hides body rows).
    pub group_collapsed: Option<bool>,
    /// Whether this turn group contains an error step.
    pub group_error: Option<bool>,
    /// Whether this turn group is currently running live.
    pub group_running: Option<bool>,
    /// Semantic step kind (`"turn"`, `"thought"`, `"tool"`, `"message"`, `"error"`, `"subagent"`, `"status"`).
    pub kind: SharedString,
    /// Localized badge label displayed instead of the internal `kind` identifier.
    pub kind_label: Option<SharedString>,
    /// Native `vv_icon` name rendered inside the semantic badge (e.g. `"terminal"`, `"chat"`, `"idea"`).
    pub kind_icon: Option<SharedString>,
    pub title: SharedString,
    pub subtitle: Option<SharedString>,
    /// Canonical short monospace tool name (e.g. `"read"`, `"edit"`, `"bash"`, `"grep"`).
    pub tool_name: Option<SharedString>,
    /// Compact 1-line parsed result summary rendered after `→` on the right side of the row.
    pub result_summary: Option<SharedString>,
    /// Primary message/body detail when expanded.
    pub detail: Option<SharedString>,
    /// Structured tool input detail when expanded.
    pub detail_input: Option<SharedString>,
    /// Structured tool output detail when expanded.
    pub detail_output: Option<SharedString>,
    /// Localized label for the structured input section (default `"Input"`).
    pub detail_input_label: Option<SharedString>,
    /// Localized label for the structured output section (default `"Output"`).
    pub detail_output_label: Option<SharedString>,
    /// Localized label for the copy action button in the expanded detail header.
    pub detail_copy_label: Option<SharedString>,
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
    /// Optional token summary label (e.g. `"1.4k/300"`).
    pub tokens_label: Option<SharedString>,
    /// Explicitly indicates this row can be expanded even while collapsed (detail omitted until opened).
    pub expandable: Option<bool>,
    pub expanded: Option<bool>,
    pub selected: Option<bool>,
    pub error: Option<bool>,
    pub running: Option<bool>,
    /// Whether the orchestrator eval "mark wrong" action is available on this step.
    pub markable: Option<bool>,
    /// Localized label for the mark-wrong action button.
    pub mark_label: Option<SharedString>,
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

/// Payload emitted when a step row, disclosure, copy, or mark-wrong control is pressed.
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
    /// Fired when the copy button in an expanded step detail panel is clicked.
    #[args(event)]
    CopyDetail(VvTrajectoryStepEvent),
    /// Fired when the mark-wrong eval button in an expanded step detail panel is clicked.
    #[args(event)]
    MarkWrong(VvTrajectoryStepEvent),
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
fn format_duration_ms(duration_ms: f64) -> String {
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

/// Truncates a detail section to at most [`DETAIL_MAX_LINES_PER_SECTION`] lines for stable layout.
fn clamp_detail_lines(raw: &str) -> (String, usize) {
    let mut lines = raw.lines();
    let mut kept = Vec::with_capacity(DETAIL_MAX_LINES_PER_SECTION);
    for _ in 0..DETAIL_MAX_LINES_PER_SECTION {
        if let Some(line) = lines.next() {
            kept.push(line);
        } else {
            break;
        }
    }
    let remaining = lines.count();
    let mut text = kept.join("\n");
    if remaining > 0 {
        text.push_str(&format!("\n… (+{remaining} lines)"));
    }
    let rendered_lines = kept.len() + usize::from(remaining > 0);
    (text, rendered_lines.max(1))
}

fn step_has_any_detail(step: &VvTrajectoryStep) -> bool {
    step.detail.as_deref().is_some_and(|d| !d.is_empty())
        || step.detail_input.as_deref().is_some_and(|d| !d.is_empty())
        || step.detail_output.as_deref().is_some_and(|d| !d.is_empty())
}

/// Returns whether the group header should be rendered for `steps[idx]` (deduplicated by `group_id`).
pub fn should_render_group_header(steps: &[VvTrajectoryStep], idx: usize) -> bool {
    let Some(step) = steps.get(idx) else {
        return false;
    };
    if !step.group_title.as_deref().is_some_and(|t| !t.is_empty()) {
        return false;
    }
    if idx == 0 {
        return true;
    }
    match (steps[idx - 1].group_id.as_deref(), step.group_id.as_deref()) {
        (Some(prev), Some(curr)) => prev != curr,
        _ => true,
    }
}

/// Estimates one step's height in logical points for scroll virtualization.
pub fn estimate_step_height(step: &VvTrajectoryStep, base_row_height: f32) -> f32 {
    estimate_step_height_with_header(step, base_row_height, step.group_title.as_deref().is_some_and(|t| !t.is_empty()))
}

fn estimate_step_height_with_header(step: &VvTrajectoryStep, base_row_height: f32, has_group_header: bool) -> f32 {
    let base = if base_row_height.is_finite() && base_row_height > 20.0 {
        base_row_height
    } else {
        TRAJECTORY_ROW_HEIGHT
    };
    let collapsed_turn_row = step.kind.as_ref() == "turn" && step.group_collapsed.unwrap_or(false);
    if collapsed_turn_row {
        return TRAJECTORY_GROUP_HEADER_HEIGHT;
    }
    let mut height = base;
    if has_group_header {
        height += TRAJECTORY_GROUP_HEADER_HEIGHT;
    }
    if step.expanded.unwrap_or(false) && step_has_any_detail(step) {
        let mut detail_h = 30.0f32; // action header + vertical padding
        for section in [&step.detail, &step.detail_input, &step.detail_output] {
            if let Some(raw) = section.as_deref().filter(|d| !d.is_empty()) {
                let lines = raw.lines().count().clamp(1, DETAIL_MAX_LINES_PER_SECTION + 1) as f32;
                detail_h += lines * 16.0 + 22.0;
            }
        }
        height += detail_h.max(TRAJECTORY_DETAIL_MIN_HEIGHT);
    }
    height
}

/// Computes the half-open step index range `[start, end)` and top/bottom spacer heights
/// for variable-height rows using O(log N) prefix-sum binary search (zero scroll drift).
pub fn visible_trajectory_range_for_heights(heights: &[f32], scroll_y: f32, viewport_height: f32, overscan: usize) -> (Range<usize>, f32, f32) {
    let n = heights.len();
    if n == 0 {
        return (0..0, 0.0, 0.0);
    }
    let mut prefix = Vec::with_capacity(n + 1);
    prefix.push(0.0f32);
    let mut acc = 0.0f32;
    for &h in heights {
        let clamped = if h.is_finite() && h > 0.0 { h } else { TRAJECTORY_ROW_HEIGHT };
        acc += clamped;
        prefix.push(acc);
    }
    let total_h = acc;
    let vh = if viewport_height.is_finite() && viewport_height > 0.0 {
        viewport_height
    } else {
        TRAJECTORY_ROW_HEIGHT * 20.0
    };
    if total_h <= vh {
        return (0..n, 0.0, 0.0);
    }
    let max_scroll_y = (total_h - vh).max(0.0);
    let sy = if scroll_y.is_finite() && scroll_y > 0.0 {
        scroll_y.min(max_scroll_y)
    } else {
        0.0
    };
    let end_y = sy + vh;

    // First row whose bottom edge (`prefix[i + 1]`) exceeds `sy`.
    let first = prefix[1..].partition_point(|&bottom| bottom <= sy).min(n.saturating_sub(1));
    // First row whose top edge (`prefix[i]`) is at or past `end_y`.
    let last_excl = prefix[..n].partition_point(|&top| top < end_y).max(first + 1).min(n);

    let start = first.saturating_sub(overscan);
    let end = last_excl.saturating_add(overscan).min(n);
    let top_spacer = prefix[start];
    let bottom_spacer = (total_h - prefix[end]).max(0.0);
    (start..end, top_spacer, bottom_spacer)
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
    match step.kind.as_ref() {
        "tool" => AdaptiveUi::WARN_INK,
        "thought" => AdaptiveUi::pair(rgba(0x6b4f_9eff).to_hsla(), rgba(0xb49c_e8ff).to_hsla()),
        "subagent" => AdaptiveUi::WARN_INK,
        "turn" => AdaptiveUi::ACCENT,
        "status" => AdaptiveUi::OK_INK,
        _ => match step.tone.as_deref() {
            Some("leaf" | "ok") => AdaptiveUi::OK_INK,
            Some("wheat" | "warn") => AdaptiveUi::WARN_INK,
            Some("berry" | "bad") => AdaptiveUi::BERRY,
            Some("water" | "info") => AdaptiveUi::WATER,
            Some("muted") => AdaptiveUi::MUTED,
            _ => AdaptiveUi::INK,
        },
    }
}

fn step_badge_bg(step: &VvTrajectoryStep) -> AdaptiveColor {
    if step.error.unwrap_or(false) || step.kind.as_ref() == "error" {
        return AdaptiveUi::BAD_SOFT;
    }
    match step.kind.as_ref() {
        "tool" | "subagent" => AdaptiveUi::pair(rgba(0xfef3_e2ff).to_hsla(), rgba(0x3a2a_15ff).to_hsla()),
        "thought" => AdaptiveUi::pair(rgba(0xf2ee_faff).to_hsla(), rgba(0x2a24_36ff).to_hsla()),
        "status" => AdaptiveUi::OK_SOFT,
        _ => match step.tone.as_deref() {
            Some("leaf" | "ok") => AdaptiveUi::OK_SOFT,
            Some("berry" | "bad") => AdaptiveUi::BAD_SOFT,
            Some("water" | "info") => AdaptiveUi::pair(rgba(0xe8f1_faff).to_hsla(), rgba(0x1b2c_3dff).to_hsla()),
            Some("wheat" | "warn") => AdaptiveUi::pair(rgba(0xfef3_e2ff).to_hsla(), rgba(0x3a2a_15ff).to_hsla()),
            _ => AdaptiveUi::SIDE,
        },
    }
}

fn result_summary_color(step: &VvTrajectoryStep, summary: &str) -> AdaptiveColor {
    if step.error.unwrap_or(false) || step.kind.as_ref() == "error" {
        return AdaptiveUi::BERRY;
    }
    if summary == "0 matches" || summary == "0 files" || summary == "empty" {
        return AdaptiveUi::FAINT;
    }
    if summary.starts_with("+0 ") {
        return AdaptiveUi::WARN_INK;
    }
    if summary.starts_with('+') || summary.starts_with("created") || summary.starts_with("test result: ok") || summary.starts_with("PASS ") {
        return AdaptiveUi::OK_INK;
    }
    AdaptiveUi::MUTED
}

fn detail_section(label: Option<SharedString>, raw: &str, is_code: bool) -> AnyElement {
    let (clamped, _) = clamp_detail_lines(raw);
    let mut section = view().flex_col().gap(px(4.0));
    if let Some(lbl) = label.filter(|s| !s.is_empty()) {
        section = section.child(text(lbl).text_size(px(10.5)).font_weight(FontWeight::SEMIBOLD).text_color(AdaptiveUi::FAINT));
    }
    let body_text = if is_code {
        text(clamped).font_family(CODE_FONT_MONO).text_size(px(11.0)).text_color(AdaptiveUi::INK)
    } else {
        text(clamped).text_size(px(11.5)).text_color(AdaptiveUi::INK)
    };
    let body = view()
        .rounded_md()
        .bg(if is_code { AdaptiveUi::PAGE } else { AdaptiveUi::SIDE })
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .px(px(10.0))
        .py(px(7.0))
        .child(body_text);
    section.child(body).into_element()
}

/// Native viewport-culled agent execution trajectory & waterfall viewer.
#[component]
pub fn VvTrajectory(props: VvTrajectoryProps, cx: Scope<VvTrajectoryEvent>) -> impl IntoElement {
    let scroll_y = signal(0.0f32);
    let viewport_h = signal(540.0f32);
    let scroll_ref = element_ref();
    let last_head = std::rc::Rc::new(std::cell::RefCell::new(None::<(u32, Option<SharedString>)>));
    let last_selected = std::rc::Rc::new(std::cell::Cell::new(None::<u32>));

    {
        let last_head = std::rc::Rc::clone(&last_head);
        let last_selected = std::rc::Rc::clone(&last_selected);
        effect(move || {
            let steps = props.steps.get();
            let compact = props.compact.get();
            let base_rh = if compact {
                (props.row_height.get() - 2.0).max(24.0)
            } else {
                props.row_height.get().max(26.0)
            };

            let next_head = steps.first().map(|s| (s.seq, s.group_id.clone()));
            let mut prev = last_head.borrow_mut();
            let head_changed = *prev != next_head;
            if head_changed {
                *prev = next_head;
                last_selected.set(None);
                if scroll_y.get_untracked() > 0.0 {
                    scroll_y.set(0.0);
                    scroll_ref.scroll_to_offset(px(0.0), false);
                }
            }

            let selected_idx = steps.iter().position(|s| s.selected.unwrap_or(false));
            let selected_seq = selected_idx.map(|i| steps[i].seq);
            if selected_seq != last_selected.get() {
                last_selected.set(selected_seq);
                if let Some(idx) = selected_idx {
                    let mut y = 0.0f32;
                    for i in 0..idx {
                        y += estimate_step_height_with_header(&steps[i], base_rh, should_render_group_header(&steps, i));
                    }
                    let row_h = estimate_step_height_with_header(&steps[idx], base_rh, should_render_group_header(&steps, idx));
                    let sy = scroll_y.get_untracked();
                    let vh = viewport_h.get_untracked().max(base_rh * 4.0);
                    if y < sy || y + row_h > sy + vh {
                        let target = (y - vh * 0.3).max(0.0);
                        scroll_y.set(target);
                        scroll_ref.scroll_to_offset(px(target), false);
                    }
                }
            }
        });
    }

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
                .element_ref(&scroll_ref)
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
                        (props.row_height.get() - 2.0).max(24.0)
                    } else {
                        props.row_height.get().max(26.0)
                    };
                    let total_span_ms = compute_total_span_ms(&steps, props.total_duration_ms.get());
                    let step_heights: Vec<f32> = (0..steps.len())
                        .map(|i| estimate_step_height_with_header(&steps[i], base_rh, should_render_group_header(&steps, i)))
                        .collect();
                    let (range, top_spacer_h, bottom_spacer_h) =
                        visible_trajectory_range_for_heights(&step_heights, scroll_y.get(), viewport_h.get(), TRAJECTORY_OVERSCAN_ROWS);

                    let mut out: Vec<AnyElement> = Vec::with_capacity(range.len() * 2 + 2);
                    if top_spacer_h > 0.0 {
                        out.push(view().h(px(top_spacer_h)).flex_shrink_0().into_element());
                    }

                    for idx in range {
                        let step = &steps[idx];
                        let collapsed_turn_row = step.kind.as_ref() == "turn" && step.group_collapsed.unwrap_or(false);

                        if should_render_group_header(&steps, idx) {
                            let group_title = step.group_title.clone().unwrap_or_default();
                            let gid = step.group_id.clone().unwrap_or_else(|| format!("g-{}", step.seq).into());
                            let group_test_id = format!("vv-trajectory-group-{gid}");
                            let is_collapsed = step.group_collapsed.unwrap_or(false);
                            let is_error = step.group_error.unwrap_or(false);
                            let is_running = step.group_running.unwrap_or(false);
                            let chevron_icon = if is_collapsed { "expand" } else { "choose" };

                            let mut header = view()
                                .test_id(&group_test_id)
                                .role(AccessibilityRole::Button)
                                .flex_row()
                                .items_center()
                                .gap(px(8.0))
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
                                .child(vv_icon().name(chevron_icon).size(11.0).tone("muted"))
                                .child(
                                    text(group_title)
                                        .flex_shrink_0()
                                        .text_size(px(11.5))
                                        .font_weight(FontWeight::SEMIBOLD)
                                        .text_color(if is_error { AdaptiveUi::BERRY } else { AdaptiveUi::INK }),
                                );

                            if is_error {
                                header = header.child(vv_icon().name("warn").size(11.0).tone("berry"));
                            } else if is_running {
                                header = header.child(view().w(px(6.0)).h(px(6.0)).rounded_full().flex_shrink_0().bg(AdaptiveUi::WATER));
                            }

                            if let Some(summary) = step.group_summary.as_ref().filter(|s| !s.is_empty()) {
                                header = header.child(
                                    text(summary.clone())
                                        .min_w(px(0.0))
                                        .flex_1()
                                        .truncate()
                                        .text_size(px(11.5))
                                        .text_color(AdaptiveUi::MUTED),
                                );
                            } else {
                                header = header.child(view().flex_1());
                            }

                            if let Some(meta) = step.group_meta.as_ref().filter(|s| !s.is_empty()) {
                                header = header.child(text(meta.clone()).flex_shrink_0().text_size(px(10.5)).text_color(AdaptiveUi::FAINT));
                            }

                            out.push(header.into_element());
                        }

                        if collapsed_turn_row {
                            continue;
                        }

                        let depth = step.depth.unwrap_or(0).min(6);
                        let indent = 10.0 + (depth as f32) * 14.0;
                        let expanded = step.expanded.unwrap_or(false);
                        let selected = step.selected.unwrap_or(false);
                        let is_error = step.error.unwrap_or(false) || step.kind.as_ref() == "error";
                        let has_detail = step_has_any_detail(step);
                        let is_expandable = step.expandable.unwrap_or(false) || has_detail;
                        let tone_color = step_tone_color(step);
                        let badge_bg = step_badge_bg(step);
                        let badge_label = step.kind_label.as_ref().filter(|s| !s.is_empty()).cloned().unwrap_or_else(|| step.kind.clone());
                        let row_test_id = format!("vv-trajectory-step-{}", step.seq);

                        let step_event_row = VvTrajectoryStepEvent {
                            seq: step.seq,
                            kind: step.kind.clone(),
                            group_id: step.group_id.clone(),
                        };
                        let step_event_toggle = step_event_row.clone();
                        let step_event_copy = step_event_row.clone();
                        let step_event_mark = step_event_row.clone();

                        let disclosure: AnyElement = if is_expandable {
                            let icon_name = if expanded { "choose" } else { "expand" };
                            view()
                                .role(AccessibilityRole::Button)
                                .w(px(14.0))
                                .h(px(16.0))
                                .flex_shrink_0()
                                .items_center()
                                .justify_center()
                                .rounded_sm()
                                .cursor_pointer()
                                .hover(|s| s.bg(AdaptiveUi::HOVER))
                                .on_press(move |_: &PressEvent| {
                                    cx.emit(VvTrajectoryEvent::ToggleExpand(step_event_toggle.clone()));
                                })
                                .child(vv_icon().name(icon_name).size(10.0).tone("muted"))
                                .into_element()
                        } else {
                            view()
                                .w(px(14.0))
                                .h(px(16.0))
                                .flex_shrink_0()
                                .items_center()
                                .justify_center()
                                .child(view().w(px(4.0)).h(px(4.0)).rounded_full().bg(tone_color))
                                .into_element()
                        };

                        let tool_name = step.tool_name.as_ref().filter(|s| !s.is_empty());
                        let result_summary = step.result_summary.as_ref().filter(|s| !s.is_empty());
                        let has_subtitle = step.subtitle.as_deref().is_some_and(|s| !s.is_empty());

                        let mut row = view()
                            .test_id(&row_test_id)
                            .role(AccessibilityRole::Button)
                            .relative()
                            .flex_row()
                            .items_center()
                            .gap(px(6.0))
                            .h(px(base_rh))
                            .flex_shrink_0()
                            .pl(px(indent))
                            .pr(px(10.0))
                            .bg(if selected { AdaptiveUi::SELECTED } else { AdaptiveUi::PAGE })
                            .border_b_1()
                            .border_color(AdaptiveUi::LINE)
                            .cursor_pointer()
                            .hover(move |s| s.bg(if selected { AdaptiveUi::SELECTED } else { AdaptiveUi::HOVER }))
                            .on_press(move |_: &PressEvent| {
                                cx.emit(VvTrajectoryEvent::SelectStep(step_event_row.clone()));
                            });

                        if is_error || selected {
                            row = row.child(
                                view()
                                    .absolute()
                                    .left(px(0.0))
                                    .top(px(0.0))
                                    .bottom(px(0.0))
                                    .w(px(2.0))
                                    .bg(if is_error { AdaptiveUi::BERRY } else { AdaptiveUi::ACCENT }),
                            );
                        }

                        row = row.child(disclosure).child(
                            view()
                                .w(px(52.0))
                                .flex_shrink_0()
                                .items_center()
                                .justify_center()
                                .rounded_sm()
                                .bg(badge_bg)
                                .px(px(5.0))
                                .py(px(1.5))
                                .child(
                                    text(badge_label)
                                        .truncate()
                                        .text_size(px(10.0))
                                        .font_weight(FontWeight::SEMIBOLD)
                                        .text_color(tone_color),
                                ),
                        );

                        if let Some(tname) = tool_name {
                            row = row.child(
                                text(tname.clone())
                                    .font_family(CODE_FONT_MONO)
                                    .flex_shrink_0()
                                    .max_w(px(124.0))
                                    .truncate()
                                    .text_size(px(11.5))
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .text_color(AdaptiveUi::INK),
                            );
                            if !step.title.is_empty() && step.title.as_ref() != tname.as_ref() {
                                row = row.child(
                                    text(step.title.clone())
                                        .font_family(CODE_FONT_MONO)
                                        .min_w(px(36.0))
                                        .flex_1()
                                        .truncate()
                                        .text_size(px(11.5))
                                        .text_color(AdaptiveUi::MUTED),
                                );
                            } else if has_subtitle {
                                row = row.child(
                                    text(step.subtitle.clone().unwrap_or_default())
                                        .font_family(CODE_FONT_MONO)
                                        .min_w(px(36.0))
                                        .flex_1()
                                        .truncate()
                                        .text_size(px(11.5))
                                        .text_color(AdaptiveUi::MUTED),
                                );
                            } else {
                                row = row.child(view().flex_1());
                            }
                        } else if has_subtitle {
                            row = row
                                .child(
                                    text(step.title.clone())
                                        .flex_shrink_0()
                                        .max_w(px(180.0))
                                        .truncate()
                                        .text_size(px(11.5))
                                        .font_weight(FontWeight::MEDIUM)
                                        .text_color(AdaptiveUi::INK),
                                )
                                .child(
                                    text(step.subtitle.clone().unwrap_or_default())
                                        .min_w(px(0.0))
                                        .flex_1()
                                        .truncate()
                                        .text_size(px(11.5))
                                        .text_color(AdaptiveUi::MUTED),
                                );
                        } else {
                            row = row.child(
                                text(step.title.clone())
                                    .min_w(px(0.0))
                                    .flex_1()
                                    .truncate()
                                    .text_size(px(11.5))
                                    .font_weight(if step.kind.as_ref() == "thought" {
                                        FontWeight::NORMAL
                                    } else {
                                        FontWeight::MEDIUM
                                    })
                                    .text_color(if step.kind.as_ref() == "thought" {
                                        AdaptiveUi::MUTED
                                    } else {
                                        AdaptiveUi::INK
                                    }),
                            );
                        }

                        if let Some(res) = result_summary {
                            let res_color = result_summary_color(step, res.as_ref());
                            row = row.child(
                                view()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(5.0))
                                    .flex_shrink(1.0)
                                    .min_w(px(0.0))
                                    .max_w(px(180.0))
                                    .child(text("→").flex_shrink_0().text_size(px(10.5)).text_color(AdaptiveUi::FAINT))
                                    .child(
                                        text(res.clone())
                                            .font_family(CODE_FONT_MONO)
                                            .min_w(px(0.0))
                                            .truncate()
                                            .text_size(px(11.0))
                                            .text_color(res_color),
                                    ),
                            );
                        }

                        if step.running.unwrap_or(false) {
                            row = row.child(view().w(px(6.0)).h(px(6.0)).rounded_full().flex_shrink_0().bg(AdaptiveUi::WATER));
                        }

                        if let Some(tok) = step.tokens_label.as_ref().filter(|s| !s.is_empty()) {
                            row = row.child(text(tok.clone()).flex_shrink_0().text_size(px(10.0)).text_color(AdaptiveUi::FAINT));
                        }

                        let duration_text = step
                            .duration_label
                            .as_ref()
                            .filter(|s| !s.is_empty())
                            .map(|s| s.to_string())
                            .or_else(|| step.duration_ms.filter(|d| d.is_finite() && *d >= 0.0).map(format_duration_ms));
                        if let Some(dur) = duration_text {
                            row = row.child(
                                view()
                                    .min_w(px(46.0))
                                    .flex_shrink_0()
                                    .flex_row()
                                    .justify_end()
                                    .child(text(dur).text_size(px(10.5)).text_color(AdaptiveUi::FAINT)),
                            );
                        }

                        if show_waterfall && let Some(bar) = compute_waterfall_bar(step.start_ms, step.duration_ms, total_span_ms) {
                            let left_px = bar.left_frac * TRAJECTORY_WATERFALL_WIDTH;
                            let width_px = (bar.width_frac * TRAJECTORY_WATERFALL_WIDTH).max(4.0);
                            row = row.child(
                                view()
                                    .relative()
                                    .w(px(TRAJECTORY_WATERFALL_WIDTH))
                                    .h(px(10.0))
                                    .flex_shrink_0()
                                    .rounded_full()
                                    .bg(AdaptiveUi::SIDE)
                                    .child(
                                        view()
                                            .absolute()
                                            .left(px(left_px))
                                            .top(px(2.0))
                                            .w(px(width_px))
                                            .h(px(6.0))
                                            .rounded_full()
                                            .bg(tone_color),
                                    ),
                            );
                        }

                        out.push(row.into_element());

                        if expanded && has_detail {
                            let detail_test_id = format!("vv-trajectory-detail-{}", step.seq);
                            let copy_label = step
                                .detail_copy_label
                                .as_ref()
                                .filter(|s| !s.is_empty())
                                .cloned()
                                .unwrap_or_else(|| SharedString::from("Copy"));

                            let mut action_bar = view().flex_row().items_center().justify_end().gap(px(8.0));
                            if step.markable.unwrap_or(false) {
                                let mark_label = step
                                    .mark_label
                                    .as_ref()
                                    .filter(|s| !s.is_empty())
                                    .cloned()
                                    .unwrap_or_else(|| SharedString::from("Mark wrong"));
                                let mark_test_id = format!("vv-trajectory-mark-{}", step.seq);
                                action_bar = action_bar.child(
                                    view()
                                        .test_id(&mark_test_id)
                                        .role(AccessibilityRole::Button)
                                        .flex_row()
                                        .items_center()
                                        .gap(px(4.0))
                                        .rounded_sm()
                                        .border_1()
                                        .border_color(AdaptiveUi::LINE)
                                        .px(px(6.0))
                                        .py(px(2.0))
                                        .bg(AdaptiveUi::PAGE)
                                        .cursor_pointer()
                                        .hover(|s| s.bg(AdaptiveUi::HOVER))
                                        .on_press(move |_: &PressEvent| {
                                            cx.emit(VvTrajectoryEvent::MarkWrong(step_event_mark.clone()));
                                        })
                                        .child(vv_icon().name("warn").size(10.5).tone("warn-ink"))
                                        .child(
                                            text(mark_label)
                                                .text_size(px(10.5))
                                                .font_weight(FontWeight::MEDIUM)
                                                .text_color(AdaptiveUi::WARN_INK),
                                        ),
                                );
                            }
                            let copy_test_id = format!("vv-trajectory-copy-{}", step.seq);
                            action_bar = action_bar.child(
                                view()
                                    .test_id(&copy_test_id)
                                    .role(AccessibilityRole::Button)
                                    .label(copy_label)
                                    .w(px(22.0))
                                    .h(px(20.0))
                                    .items_center()
                                    .justify_center()
                                    .rounded_sm()
                                    .border_1()
                                    .border_color(AdaptiveUi::LINE)
                                    .bg(AdaptiveUi::PAGE)
                                    .cursor_pointer()
                                    .hover(|s| s.bg(AdaptiveUi::HOVER))
                                    .on_press(move |_: &PressEvent| {
                                        cx.emit(VvTrajectoryEvent::CopyDetail(step_event_copy.clone()));
                                    })
                                    .child(vv_icon().name("copy").size(11.0).tone("muted")),
                            );

                            let mut detail_panel = view()
                                .test_id(&detail_test_id)
                                .flex_col()
                                .gap(px(8.0))
                                .pl(px(indent + 24.0))
                                .pr(px(14.0))
                                .py(px(8.0))
                                .bg(AdaptiveUi::CODE_SURFACE)
                                .border_b_1()
                                .border_color(AdaptiveUi::LINE)
                                .child(action_bar);

                            if let Some(primary) = step.detail.as_deref().filter(|d| !d.is_empty()) {
                                detail_panel = detail_panel.child(detail_section(None, primary, false));
                            }
                            if let Some(inp) = step.detail_input.as_deref().filter(|d| !d.is_empty()) {
                                let lbl = step
                                    .detail_input_label
                                    .clone()
                                    .filter(|s| !s.is_empty())
                                    .or_else(|| Some(SharedString::from("Input")));
                                detail_panel = detail_panel.child(detail_section(lbl, inp, true));
                            }
                            if let Some(out_text) = step.detail_output.as_deref().filter(|d| !d.is_empty()) {
                                let lbl = step
                                    .detail_output_label
                                    .clone()
                                    .filter(|s| !s.is_empty())
                                    .or_else(|| Some(SharedString::from("Output")));
                                detail_panel = detail_panel.child(detail_section(lbl, out_text, true));
                            }

                            out.push(detail_panel.into_element());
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
                group_summary: Some("Fix login race".into()),
                group_meta: Some("2 tools · 1.0s".into()),
                kind: "tool".into(),
                kind_label: Some("工具".into()),
                kind_icon: Some("terminal".into()),
                title: "read_file".into(),
                subtitle: Some("crates/rich/src/lib.rs".into()),
                detail: Some("line 1\nline 2\nline 3".into()),
                tone: Some("info".into()),
                depth: Some(0),
                start_ms: Some(0.0),
                duration_ms: Some(250.0),
                expandable: Some(true),
                expanded: Some(true),
                error: Some(false),
                running: Some(false),
                ..Default::default()
            },
            VvTrajectoryStep {
                seq: 2,
                group_id: Some("turn-1".into()),
                group_title: Some("Turn 1".into()),
                kind: "error".into(),
                kind_label: Some("出错".into()),
                title: "cargo test failed".into(),
                tone: Some("bad".into()),
                depth: Some(1),
                start_ms: Some(250.0),
                duration_ms: Some(750.0),
                tokens_label: Some("1.2k/200".into()),
                expandable: Some(true),
                expanded: Some(false),
                selected: Some(true),
                error: Some(true),
                running: Some(true),
                ..Default::default()
            },
        ]
    }

    #[test]
    fn group_headers_deduplicate_by_group_id_even_when_repeated_on_steps() {
        let steps = sample_steps();
        assert!(should_render_group_header(&steps, 0));
        assert!(!should_render_group_header(&steps, 1));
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

        let h0 = estimate_step_height_with_header(&steps[0], TRAJECTORY_ROW_HEIGHT, should_render_group_header(&steps, 0));
        let h1 = estimate_step_height_with_header(&steps[1], TRAJECTORY_ROW_HEIGHT, should_render_group_header(&steps, 1));
        assert!(h0 > TRAJECTORY_ROW_HEIGHT + TRAJECTORY_GROUP_HEADER_HEIGHT);
        assert_eq!(h1, TRAJECTORY_ROW_HEIGHT);

        assert_eq!(visible_trajectory_range(0.0, 340.0, 34.0, 0, 8), 0..0);
        assert_eq!(visible_trajectory_range(0.0, 340.0, 34.0, 1000, 8), 0..18);
        assert_eq!(visible_trajectory_range(3400.0, 340.0, 34.0, 1000, 8), 92..118);
        assert_eq!(visible_trajectory_range(f32::NAN, f32::INFINITY, 0.0, 5, 2), 0..5);
    }

    #[test]
    fn regression_variable_height_trajectory_virtualization_zero_drift() {
        // First 5 steps are expanded (300px each = 1500px); next 20 are compact (34px each = 680px).
        let mut heights = vec![300.0f32; 5];
        heights.extend(std::iter::repeat_n(34.0f32, 20));
        let total: f32 = heights.iter().sum();

        // Scroll right to the boundary of step 5 (scroll_y = 1500.0) with a 200px viewport.
        let (range, top, bottom) = visible_trajectory_range_for_heights(&heights, 1500.0, 200.0, 1);
        assert!(range.contains(&5), "step 5 must be visible at scroll_y=1500, got {range:?}");
        assert_eq!(range.start, 4);
        assert!((top - 1200.0).abs() < 1e-3, "top spacer must equal exact prefix sum of hidden rows");
        let visible_sum: f32 = heights[range.clone()].iter().sum();
        assert!(
            (top + visible_sum + bottom - total).abs() < 1e-2,
            "spacers + visible rows preserve exact total height"
        );
    }

    #[test]
    fn regression_scroll_y_past_end_never_produces_blank_viewport_void() {
        let heights = vec![TRAJECTORY_ROW_HEIGHT; 563];
        let total_h: f32 = heights.iter().sum();
        let vh = 600.0f32;
        // Stale scroll_y way beyond total_h must clamp to (total_h - vh) so visible rows fill the viewport.
        let (range, top_spacer, bottom_spacer) = visible_trajectory_range_for_heights(&heights, total_h + 10_000.0, vh, TRAJECTORY_OVERSCAN_ROWS);
        assert_eq!(bottom_spacer, 0.0);
        let rendered_h: f32 = heights[range.clone()].iter().sum();
        assert!(
            rendered_h >= vh,
            "rendered rows ({rendered_h}px) must fill viewport ({vh}px), not leave a blank void"
        );
        assert!((top_spacer + rendered_h - total_h).abs() < 0.01);

        // When all rows fit inside viewport, spacers must be zero even if scroll_y is stale.
        let short = vec![TRAJECTORY_ROW_HEIGHT; 5];
        let (short_range, short_top, short_bottom) = visible_trajectory_range_for_heights(&short, 5_000.0, vh, TRAJECTORY_OVERSCAN_ROWS);
        assert_eq!(short_range, 0..5);
        assert_eq!(short_top, 0.0);
        assert_eq!(short_bottom, 0.0);
    }
}
