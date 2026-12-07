//! Thin desktop telemetry adapter over `v-telemetry`.
//!
//! Connects GPUI / `Shell` / `HostedView` lifecycle events to:
//! - `v_telemetry::global_timeline()` (cross-thread Perfetto JSON flamegraph when `VIBEVALLEY_PERF_TRACE=1`),
//! - `v_telemetry::global_hitches()` (L0 always-on black-box ring buffer for >50ms stalls),
//! - `v_telemetry::global_metrics()` (L0 lock-free latency histograms & live-VM gauge),
//! - `v_telemetry::summarize_ms()` (p50 / p95 / p99 / max / 1% Low FPS / hitch ratio).

use std::collections::{BTreeMap, VecDeque};
use std::path::Path;
use std::sync::OnceLock;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Instant;

use serde::Serialize;
use serde_json::{Value, json};
use v_core::sync::Mutex;
use v_telemetry::{
    GaugeId, HistogramId, HitchRecord, MetricsSnapshot, SpanGuard, StatSummary, TimedSample, global_hitches, global_metrics, global_timeline, round2,
    summarize_ms,
};

const MAX_SAMPLES: usize = 128;
const MAX_ROUTE_SAMPLES: usize = 64;
const MAX_NSH_FPS_SAMPLES: usize = 32;
const BURST_GAP_CEIL_MS: f64 = 250.0;
const RESIZE_CORRELATION_WINDOW_MS: f64 = 2_000.0;
const CLICK_CORRELATION_WINDOW_MS: f64 = 2_000.0;
const HITCH_BUDGET_60HZ_MS: f64 = 25.0;
const HITCH_STALL_MS: f64 = 50.0;
const SEVERE_FREEZE_MS: f64 = 200.0;
const SLOW_HOST_OP_MS: f64 = 16.0;
const MAX_OFFENDERS: usize = 32;

/// One recorded responsiveness stall or slow main-thread dispatch with attribution.
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct HitchOffender {
    pub seq: u64,
    pub kind: String,
    pub label: String,
    pub ms: f64,
    pub route: String,
    pub at_ms: f64,
    pub severe: bool,
}

static PROCESS_START: OnceLock<Instant> = OnceLock::new();
static TRACE_ENABLED: OnceLock<bool> = OnceLock::new();
static LIVE_HOSTED_VIEWS: AtomicUsize = AtomicUsize::new(0);
static REGISTRY: OnceLock<Mutex<PerfState>> = OnceLock::new();

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RouteSwitchSample {
    pub seq: u64,
    pub route: String,
    pub surface: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub click_to_route_ms: Option<f64>,
    pub handler_ms: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub nav_to_commit_ms: Option<f64>,
    pub live_hosted_views: usize,
}

#[derive(Debug, Clone, Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct BootMilestones {
    pub build_profile: &'static str,
    pub bundle_source: Option<&'static str>,
    pub bundle_mode: Option<&'static str>,
    pub bundle_bytes: Option<usize>,
    pub bundle_load_ms: Option<f64>,
    pub window_open_ms: Option<f64>,
    pub first_shell_render_ms: Option<f64>,
    pub first_frame_painted_ms: Option<f64>,
    pub opening_art_ready_ms: Option<f64>,
    pub settings_loaded_ms: Option<f64>,
    pub settings_theme_flipped: bool,
    pub settings_route_redirected: bool,
    pub settings_saved_route: Option<String>,
    pub server_ready_ms: Option<f64>,
    pub workbench_ready_ms: Option<f64>,
    pub workbench_first_commit_ms: Option<f64>,
    pub workbench_has_content_ms: Option<f64>,
    pub opening_dismissed_ms: Option<f64>,
    pub had_content_at_dismiss: Option<bool>,
    pub boot_blank_gap_ms: Option<f64>,
    /// Granular durations (ms) of every synchronous startup stage so first-open stalls are never a black box.
    pub stage_durations_ms: BTreeMap<String, f64>,
    /// Cumulative timestamps (ms since `main()`) of each boot checkpoint.
    pub stage_marks_ms: BTreeMap<String, f64>,
}

#[derive(Default)]
struct PerfState {
    seq: u64,
    boot: BootMilestones,
    last_viewport: Option<(u32, u32)>,
    last_render_at: Option<Instant>,
    last_resize_at: Option<Instant>,
    last_resize_seq: u64,
    resize_commit_recorded_seq: u64,
    last_rail_click_at: Option<Instant>,
    active_route: String,
    last_input_kind: Option<String>,
    active_host_op: Option<&'static str>,
    last_host_op: Option<String>,
    resize_count: u64,
    hitch_count_50ms: u64,
    severe_freeze_count_200ms: u64,
    render_frames: VecDeque<TimedSample>,
    frame_gaps: VecDeque<TimedSample>,
    resize_frame_gaps: VecDeque<TimedSample>,
    resize_to_commit: VecDeque<TimedSample>,
    input_to_paint: VecDeque<TimedSample>,
    heartbeat_stalls: VecDeque<TimedSample>,
    slow_host_ops: VecDeque<TimedSample>,
    offenders: VecDeque<HitchOffender>,
    route_switches: VecDeque<RouteSwitchSample>,
    nsh_fps_lines: VecDeque<String>,
}

impl PerfState {
    fn next_seq(&mut self) -> u64 {
        self.seq = self.seq.saturating_add(1);
        self.seq
    }
}

fn registry() -> &'static Mutex<PerfState> {
    REGISTRY.get_or_init(|| {
        let _ = PROCESS_START.get_or_init(Instant::now);
        Mutex::new(PerfState {
            boot: BootMilestones {
                build_profile: if cfg!(debug_assertions) { "debug" } else { "release" },
                ..Default::default()
            },
            ..Default::default()
        })
    })
}

fn since_start_ms() -> f64 {
    let start = PROCESS_START.get_or_init(Instant::now);
    round2(start.elapsed().as_secs_f64() * 1_000.0)
}

fn push_capped<T>(ring: &mut VecDeque<T>, limit: usize, item: T) {
    if ring.len() >= limit {
        ring.pop_front();
    }
    ring.push_back(item);
}

fn summarize_ring(samples: &VecDeque<TimedSample>, hitch_budget_ms: Option<f64>) -> StatSummary {
    let vals: Vec<f64> = samples.iter().map(|s| s.ms).collect();
    summarize_ms(&vals, hitch_budget_ms)
}

/// Whether `VIBEVALLEY_PERF_TRACE=1` asks for verbose pipeline trace logging,
/// Perfetto timeline recording, and nsh engine commit/FPS monitors.
pub fn trace_enabled() -> bool {
    *TRACE_ENABLED.get_or_init(|| vibevalley_env::env::var("VIBEVALLEY_PERF_TRACE").is_some_and(|v| !matches!(v.trim(), "" | "0" | "false" | "FALSE")))
}

pub fn mark_process_start() {
    let _ = PROCESS_START.get_or_init(Instant::now);
    if trace_enabled() {
        global_timeline().set_enabled(true);
    }
    let _ = registry();
    global_timeline().mark("boot", "process_start", None);
}

/// Starts an RAII span on the global Perfetto timeline (zero cost when tracing is off).
#[inline]
pub fn span(cat: &'static str, name: &'static str) -> SpanGuard<'static> {
    global_timeline().span(cat, name)
}

/// Records a named synchronous boot stage duration & cumulative mark, plus L0 hitch capture when >150ms.
pub fn record_boot_stage(name: &str, duration_ms: f64) {
    let rounded = round2(duration_ms);
    let at_ms = since_start_ms();
    {
        let mut state = registry().lock();
        state.boot.stage_durations_ms.insert(name.to_string(), rounded);
        state.boot.stage_marks_ms.insert(name.to_string(), at_ms);
    }
    let duration_us = (duration_ms * 1_000.0) as u64;
    global_timeline().record_ended_span("boot", name, duration_us, None);
    global_hitches().record_if_slow("boot", name, rounded, 150.0, || Some(json!({ "atMs": at_ms })));
    if trace_enabled() {
        tracing::info!(target: "perf.chain", stage = name, duration_us, at_ms, "boot stage");
    }
}

/// Records an `nsh::fps` summary line captured from the tracing subscriber.
pub fn record_nsh_fps_line(line: String) {
    let mut state = registry().lock();
    push_capped(&mut state.nsh_fps_lines, MAX_NSH_FPS_SAMPLES, line);
}

pub fn live_hosted_views() -> usize {
    LIVE_HOSTED_VIEWS.load(Ordering::Relaxed)
}

pub fn hosted_view_started() {
    let next = LIVE_HOSTED_VIEWS.fetch_add(1, Ordering::Relaxed) + 1;
    global_metrics().set_gauge(GaugeId::UiLiveHostedViews, next as i64);
    global_timeline().counter("ui", "live_hosted_views", next as f64);
}

pub fn hosted_view_stopped() {
    let _ = LIVE_HOSTED_VIEWS.try_update(Ordering::Relaxed, Ordering::Relaxed, |cur| Some(cur.saturating_sub(1)));
    let cur = live_hosted_views();
    global_metrics().set_gauge(GaugeId::UiLiveHostedViews, cur as i64);
    global_timeline().counter("ui", "live_hosted_views", cur as f64);
}

pub fn record_workbench_bundle(source: &'static str, mode: &'static str, bytes: usize, load_ms: f64) {
    let mut state = registry().lock();
    if state.boot.bundle_load_ms.is_none() {
        state.boot.bundle_source = Some(source);
        state.boot.bundle_mode = Some(mode);
        state.boot.bundle_bytes = Some(bytes);
        state.boot.bundle_load_ms = Some(round2(load_ms));
    }
    global_timeline().record_ended_span(
        "boot",
        "bundle_load",
        (load_ms * 1_000.0) as u64,
        Some(json!({ "source": source, "mode": mode, "bytes": bytes })),
    );
    if trace_enabled() {
        tracing::info!(
            target: "perf.chain",
            stage = "bundle_load",
            source,
            mode,
            bytes,
            load_ms = round2(load_ms),
            "workbench bundle loaded"
        );
    }
}

pub fn mark_window_open() {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.window_open_ms.is_none() {
        state.boot.window_open_ms = Some(ms);
        global_timeline().mark("boot", "window_open", Some(json!({ "ms": ms })));
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "window_open", ms, "boot milestone");
        }
    }
}

pub fn mark_first_frame_painted() {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.first_frame_painted_ms.is_none() {
        state.boot.first_frame_painted_ms = Some(ms);
        global_timeline().mark("boot", "first_frame_painted", Some(json!({ "ms": ms })));
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "first_frame_painted", ms, "boot milestone");
        }
    }
}

pub fn mark_opening_art_ready() {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.opening_art_ready_ms.is_none() {
        state.boot.opening_art_ready_ms = Some(ms);
        global_timeline().mark("boot", "opening_art_ready", Some(json!({ "ms": ms })));
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "opening_art_ready", ms, "boot milestone");
        }
    }
}

pub fn mark_settings_loaded(theme_flipped: bool, route_redirected: bool, saved_route: Option<String>) {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.settings_loaded_ms.is_none() {
        state.boot.settings_loaded_ms = Some(ms);
        state.boot.settings_theme_flipped = theme_flipped;
        state.boot.settings_route_redirected = route_redirected;
        state.boot.settings_saved_route = saved_route.clone();
        global_timeline().mark(
            "boot",
            "settings_loaded",
            Some(json!({ "ms": ms, "themeFlipped": theme_flipped, "routeRedirected": route_redirected })),
        );
        if trace_enabled() {
            tracing::info!(
                target: "perf.chain",
                stage = "settings_loaded",
                ms,
                theme_flipped,
                route_redirected,
                saved_route = saved_route.as_deref().unwrap_or(""),
                "boot milestone"
            );
        }
    }
}

pub fn mark_server_ready() {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.server_ready_ms.is_none() {
        state.boot.server_ready_ms = Some(ms);
        global_timeline().mark("boot", "server_ready", Some(json!({ "ms": ms })));
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "server_ready", ms, "boot milestone");
        }
    }
}

pub fn mark_workbench_ready() {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.workbench_ready_ms.is_none() {
        state.boot.workbench_ready_ms = Some(ms);
        global_timeline().mark("boot", "workbench_ready", Some(json!({ "ms": ms })));
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "workbench_ready", ms, "boot milestone");
        }
    }
}

pub fn mark_workbench_commit(has_content: bool) {
    let now = Instant::now();
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.workbench_first_commit_ms.is_none() {
        state.boot.workbench_first_commit_ms = Some(ms);
        global_timeline().mark("boot", "workbench_first_commit", Some(json!({ "ms": ms })));
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "workbench_first_commit", ms, "boot milestone");
        }
    }
    if has_content && state.boot.workbench_has_content_ms.is_none() {
        state.boot.workbench_has_content_ms = Some(ms);
        if let Some(dismissed) = state.boot.opening_dismissed_ms
            && ms > dismissed
        {
            state.boot.boot_blank_gap_ms = Some(round2(ms - dismissed));
        } else if state.boot.opening_dismissed_ms.is_none()
            && let Some(ready) = state.boot.workbench_ready_ms
            && ms > ready
        {
            state.boot.boot_blank_gap_ms = Some(round2(ms - ready));
        }
        global_timeline().mark(
            "boot",
            "workbench_has_content",
            Some(json!({ "ms": ms, "blankGapMs": state.boot.boot_blank_gap_ms.unwrap_or(0.0) })),
        );
        if trace_enabled() {
            tracing::info!(
                target: "perf.chain",
                stage = "workbench_has_content",
                ms,
                blank_gap_ms = state.boot.boot_blank_gap_ms.unwrap_or(0.0),
                "boot milestone"
            );
        }
    }
    if let Some(resize_at) = state.last_resize_at
        && state.resize_commit_recorded_seq != state.last_resize_seq
    {
        let lag_ms = now.duration_since(resize_at).as_secs_f64() * 1_000.0;
        if lag_ms <= RESIZE_CORRELATION_WINDOW_MS {
            state.resize_commit_recorded_seq = state.last_resize_seq;
            let seq = state.next_seq();
            let rounded = round2(lag_ms);
            push_capped(
                &mut state.resize_to_commit,
                MAX_SAMPLES,
                TimedSample {
                    seq,
                    ms: rounded,
                    label: Some("workbench".into()),
                },
            );
            global_metrics().record_latency(HistogramId::UiResizeToCommit, (lag_ms * 1_000.0) as u64);
            global_timeline().record_ended_span("resize", "resize_to_wb_commit", (lag_ms * 1_000.0) as u64, None);
            if trace_enabled() {
                tracing::info!(target: "perf.chain", stage = "resize_to_commit", ms = rounded, "resize pipeline");
            }
        }
    }
}

pub fn mark_opening_dismissed(had_content: bool) {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.opening_dismissed_ms.is_none() {
        state.boot.opening_dismissed_ms = Some(ms);
        state.boot.had_content_at_dismiss = Some(had_content);
        if had_content {
            state.boot.boot_blank_gap_ms = Some(0.0);
        }
        global_timeline().mark("boot", "opening_dismissed", Some(json!({ "ms": ms, "hadContent": had_content })));
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "opening_dismissed", ms, had_content, "boot milestone");
        }
    }
}

pub fn mark_rail_click() {
    let mut state = registry().lock();
    state.last_rail_click_at = Some(Instant::now());
    state.last_input_kind = Some("rail_click".to_owned());
    global_timeline().mark("input", "rail_mouse_down", None);
}

/// Records click/key input-to-next-painted-frame latency measured on the GPUI main thread.
pub fn record_input_to_paint(kind: &str, ms: f64) {
    if !ms.is_finite() || ms < 0.0 {
        return;
    }
    let rounded = round2(ms);
    let at_ms = since_start_ms();
    let route = {
        let mut state = registry().lock();
        state.last_input_kind = Some(kind.to_owned());
        let seq = state.next_seq();
        push_capped(
            &mut state.input_to_paint,
            MAX_SAMPLES,
            TimedSample {
                seq,
                ms: rounded,
                label: Some(kind.to_owned()),
            },
        );
        let route = state.active_route.clone();
        if rounded >= HITCH_STALL_MS {
            state.hitch_count_50ms = state.hitch_count_50ms.saturating_add(1);
            let severe = rounded >= SEVERE_FREEZE_MS;
            if severe {
                state.severe_freeze_count_200ms = state.severe_freeze_count_200ms.saturating_add(1);
            }
            push_capped(
                &mut state.offenders,
                MAX_OFFENDERS,
                HitchOffender {
                    seq,
                    kind: "input_to_paint".to_owned(),
                    label: kind.to_owned(),
                    ms: rounded,
                    route: route.clone(),
                    at_ms,
                    severe,
                },
            );
        }
        route
    };
    global_metrics().record_latency(HistogramId::UiInputToPaint, (ms * 1_000.0) as u64);
    global_hitches().record_if_slow("input", kind, rounded, HITCH_STALL_MS, || Some(json!({ "route": route, "atMs": at_ms })));
    if rounded >= HITCH_STALL_MS {
        tracing::warn!(target: "perf.hitch", kind, input_to_paint_ms = rounded, route = %route, "slow click/input-to-paint latency");
    }
}

/// Records GPUI foreground event-loop heartbeat scheduling drift (`elapsed_ms - expected_ms`).
pub fn record_heartbeat_tick(elapsed_ms: f64, expected_ms: f64) {
    let drift = (elapsed_ms - expected_ms).max(0.0);
    if !drift.is_finite() || drift < HITCH_STALL_MS {
        return;
    }
    let rounded = round2(drift);
    let at_ms = since_start_ms();
    let (route, active_op, last_op, last_input) = {
        let mut state = registry().lock();
        let seq = state.next_seq();
        let route = state.active_route.clone();
        let active_op = state.active_host_op;
        let last_op = state.last_host_op.clone().unwrap_or_default();
        let last_input = state.last_input_kind.clone().unwrap_or_default();
        let label = if let Some(op) = active_op {
            format!("stall:{op}")
        } else if !last_input.is_empty() {
            format!("stall:{last_input}")
        } else {
            "main_thread_stall".to_owned()
        };
        push_capped(
            &mut state.heartbeat_stalls,
            MAX_SAMPLES,
            TimedSample {
                seq,
                ms: rounded,
                label: Some(label.clone()),
            },
        );
        state.hitch_count_50ms = state.hitch_count_50ms.saturating_add(1);
        let severe = rounded >= SEVERE_FREEZE_MS;
        if severe {
            state.severe_freeze_count_200ms = state.severe_freeze_count_200ms.saturating_add(1);
        }
        push_capped(
            &mut state.offenders,
            MAX_OFFENDERS,
            HitchOffender {
                seq,
                kind: "main_thread_heartbeat".to_owned(),
                label,
                ms: rounded,
                route: route.clone(),
                at_ms,
                severe,
            },
        );
        (route, active_op, last_op, last_input)
    };
    global_metrics().record_latency(HistogramId::UiMainThreadHeartbeatDrift, (drift * 1_000.0) as u64);
    global_hitches().record_if_slow("ui", "main_thread_heartbeat", rounded, HITCH_STALL_MS, || {
        Some(json!({ "route": route, "activeHostOp": active_op, "lastHostOp": last_op, "lastInput": last_input, "atMs": at_ms }))
    });
    tracing::warn!(
        target: "perf.hitch",
        drift_ms = rounded,
        route = %route,
        active_host_op = active_op.unwrap_or(""),
        last_host_op = %last_op,
        last_input = %last_input,
        "GPUI main-thread heartbeat stall detected"
    );
}

/// RAII guard measuring synchronous GPUI main-thread time spent inside `Shell::host_call`.
pub struct HostOpDispatchGuard {
    op: &'static str,
    started: Instant,
}

impl HostOpDispatchGuard {
    pub fn start(op: &'static str) -> Self {
        let mut state = registry().lock();
        state.active_host_op = Some(op);
        state.last_host_op = Some(op.to_owned());
        Self { op, started: Instant::now() }
    }
}

impl Drop for HostOpDispatchGuard {
    fn drop(&mut self) {
        {
            let mut state = registry().lock();
            if state.active_host_op == Some(self.op) {
                state.active_host_op = None;
            }
        }
        let ms = self.started.elapsed().as_secs_f64() * 1_000.0;
        record_host_op_dispatch(self.op, ms);
    }
}

/// Records synchronous `HostOp` dispatch duration; flags any handler spending >=16ms on the UI thread.
pub fn record_host_op_dispatch(op: &str, ms: f64) {
    if !ms.is_finite() || ms < SLOW_HOST_OP_MS {
        return;
    }
    let rounded = round2(ms);
    let at_ms = since_start_ms();
    let route = {
        let mut state = registry().lock();
        let seq = state.next_seq();
        let route = state.active_route.clone();
        push_capped(
            &mut state.slow_host_ops,
            MAX_SAMPLES,
            TimedSample {
                seq,
                ms: rounded,
                label: Some(op.to_owned()),
            },
        );
        if rounded >= HITCH_STALL_MS {
            state.hitch_count_50ms = state.hitch_count_50ms.saturating_add(1);
        }
        let severe = rounded >= SEVERE_FREEZE_MS;
        if severe {
            state.severe_freeze_count_200ms = state.severe_freeze_count_200ms.saturating_add(1);
        }
        push_capped(
            &mut state.offenders,
            MAX_OFFENDERS,
            HitchOffender {
                seq,
                kind: "sync_host_op".to_owned(),
                label: op.to_owned(),
                ms: rounded,
                route: route.clone(),
                at_ms,
                severe,
            },
        );
        route
    };
    global_metrics().record_latency(HistogramId::UiHostOpSync, (ms * 1_000.0) as u64);
    global_hitches().record_if_slow("host_op", op, rounded, SLOW_HOST_OP_MS, || Some(json!({ "route": route, "atMs": at_ms })));
    tracing::warn!(target: "perf.hitch", op, sync_ms = rounded, route = %route, "HostOp blocked GPUI main thread >=16ms");
}

pub fn record_shell_frame(viewport_w: f32, viewport_h: f32, render_ms: f64) -> bool {
    let now = Instant::now();
    let vp = (viewport_w.round().max(0.0) as u32, viewport_h.round().max(0.0) as u32);
    let mut state = registry().lock();
    let is_first_render = state.boot.first_shell_render_ms.is_none();
    if is_first_render {
        let ms = since_start_ms();
        state.boot.first_shell_render_ms = Some(ms);
        global_timeline().mark("boot", "first_shell_render", Some(json!({ "ms": ms })));
    }
    let resized = state.last_viewport.is_some_and(|prev| prev != vp);
    state.last_viewport = Some(vp);
    if resized {
        state.resize_count = state.resize_count.saturating_add(1);
        state.last_resize_seq = state.resize_count;
        state.last_resize_at = Some(now);
        global_timeline().mark("resize", "viewport_changed", Some(json!({ "w": vp.0, "h": vp.1 })));
    }
    let gap_ms = state
        .last_render_at
        .map(|prev| now.duration_since(prev).as_secs_f64() * 1_000.0)
        .filter(|&gap| gap <= BURST_GAP_CEIL_MS);
    state.last_render_at = Some(now);

    let seq = state.next_seq();
    let rounded_render = round2(render_ms);
    push_capped(
        &mut state.render_frames,
        MAX_SAMPLES,
        TimedSample {
            seq,
            ms: rounded_render,
            label: resized.then(|| format!("resize:{}x{}", vp.0, vp.1)),
        },
    );
    global_metrics().record_latency(HistogramId::UiShellRender, (render_ms * 1_000.0) as u64);
    global_hitches().record_if_slow("ui", "Shell::render", rounded_render, HITCH_STALL_MS, || {
        Some(json!({ "w": vp.0, "h": vp.1, "liveVms": live_hosted_views() }))
    });
    if let Some(gap) = gap_ms {
        let gap_seq = state.next_seq();
        let rounded = round2(gap);
        push_capped(
            &mut state.frame_gaps,
            MAX_SAMPLES,
            TimedSample {
                seq: gap_seq,
                ms: rounded,
                label: None,
            },
        );
        global_metrics().record_latency(HistogramId::UiFrameGap, (gap * 1_000.0) as u64);
        if state
            .last_resize_at
            .is_some_and(|at| now.duration_since(at).as_secs_f64() * 1_000.0 <= BURST_GAP_CEIL_MS)
        {
            push_capped(
                &mut state.resize_frame_gaps,
                MAX_SAMPLES,
                TimedSample {
                    seq: gap_seq,
                    ms: rounded,
                    label: Some(format!("{}x{}", vp.0, vp.1)),
                },
            );
        }
    }
    is_first_render
}

pub fn record_global_route(route: &str, surface: &str, handler_ms: f64) {
    let now = Instant::now();
    let mut state = registry().lock();
    state.active_route = route.to_owned();
    let click_to_route_ms = state
        .last_rail_click_at
        .take()
        .map(|at| now.duration_since(at).as_secs_f64() * 1_000.0)
        .filter(|&ms| ms <= CLICK_CORRELATION_WINDOW_MS)
        .map(round2);
    let seq = state.next_seq();
    let sample = RouteSwitchSample {
        seq,
        route: route.to_string(),
        surface: surface.to_string(),
        click_to_route_ms,
        handler_ms: round2(handler_ms),
        nav_to_commit_ms: None,
        live_hosted_views: live_hosted_views(),
    };
    if let Some(click_ms) = click_to_route_ms {
        global_metrics().record_latency(HistogramId::UiRailClickToRoute, (click_ms * 1_000.0) as u64);
    }
    global_timeline().record_ended_span(
        "route",
        "on_global_route",
        (handler_ms * 1_000.0) as u64,
        Some(json!({ "route": route, "surface": surface, "clickToRouteMs": click_to_route_ms })),
    );
    if trace_enabled() {
        tracing::info!(
            target: "perf.chain",
            stage = "global_route",
            route,
            surface,
            handler_ms = sample.handler_ms,
            click_to_route_ms = sample.click_to_route_ms.unwrap_or(-1.0),
            live_hosted_views = sample.live_hosted_views,
            "route switch"
        );
    }
    push_capped(&mut state.route_switches, MAX_ROUTE_SAMPLES, sample);
}

pub fn attach_route_commit_ms(route: &str, commit_ms: f64) {
    let rounded = round2(commit_ms);
    global_metrics().record_latency(HistogramId::UiRouteCommit, (commit_ms * 1_000.0) as u64);
    global_hitches().record_if_slow("route", route, rounded, HITCH_STALL_MS, || Some(json!({ "liveVms": live_hosted_views() })));
    global_timeline().record_ended_span("route", "view_commit", (commit_ms * 1_000.0) as u64, Some(json!({ "route": route })));
    let mut state = registry().lock();
    if let Some(last) = state.route_switches.iter_mut().rev().find(|s| s.route == route && s.nav_to_commit_ms.is_none()) {
        last.nav_to_commit_ms = Some(rounded);
    }
}

/// Flushes the recorded Perfetto JSON timeline if `VIBEVALLEY_PERF_OUT` is configured.
pub fn flush_perfetto_if_configured() {
    let Some(path) = vibevalley_env::env::var("VIBEVALLEY_PERF_OUT").filter(|p| !p.trim().is_empty()) else {
        return;
    };
    if let Err(err) = global_timeline().write_perfetto_file(Path::new(&path)) {
        tracing::warn!(path = %path, error = %err, "failed to write Perfetto trace JSON");
    }
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ResponsivenessSnapshot {
    pub status: &'static str,
    pub active_route: String,
    pub hitch_count_50ms: u64,
    pub severe_freeze_count_200ms: u64,
    pub input_to_paint: StatSummary,
    pub heartbeat_stalls: StatSummary,
    pub slow_host_ops: StatSummary,
    pub recent_offenders: Vec<HitchOffender>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RecentPerfSamples {
    pub render_frames: Vec<TimedSample>,
    pub resize_frame_gaps: Vec<TimedSample>,
    pub resize_to_commit: Vec<TimedSample>,
    pub resize_to_viewport_sync: Vec<TimedSample>,
    pub route_switches: Vec<RouteSwitchSample>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct PerfSnapshot {
    pub seq: u64,
    pub live_hosted_views: usize,
    pub boot: BootMilestones,
    pub resize_count: u64,
    pub active_fps: Option<f64>,
    pub resize_fps: Option<f64>,
    pub shell_render: StatSummary,
    pub frame_gap: StatSummary,
    pub resize_frame_gap: StatSummary,
    pub resize_to_commit: StatSummary,
    pub resize_to_viewport_sync: StatSummary,
    pub responsiveness: ResponsivenessSnapshot,
    pub nsh_fps: Vec<String>,
    pub hitches: Vec<HitchRecord>,
    pub metrics: MetricsSnapshot,
    pub timeline_events: usize,
    pub recent: RecentPerfSamples,
}

pub fn snapshot_typed() -> PerfSnapshot {
    // Copy raw rings under lock in microseconds so `Shell::render` is never stalled behind sorting or JSON assembly.
    let (
        seq,
        boot,
        resize_count,
        active_route,
        hitch_count_50ms,
        severe_freeze_count_200ms,
        render_frames,
        frame_gaps,
        resize_frame_gaps,
        resize_to_commit,
        input_to_paint,
        heartbeat_stalls,
        slow_host_ops,
        offenders,
        nsh_fps_lines,
        route_switches,
    ) = {
        let state = registry().lock();
        (
            state.seq,
            state.boot.clone(),
            state.resize_count,
            state.active_route.clone(),
            state.hitch_count_50ms,
            state.severe_freeze_count_200ms,
            state.render_frames.clone(),
            state.frame_gaps.clone(),
            state.resize_frame_gaps.clone(),
            state.resize_to_commit.clone(),
            state.input_to_paint.clone(),
            state.heartbeat_stalls.clone(),
            state.slow_host_ops.clone(),
            state.offenders.iter().cloned().collect::<Vec<_>>(),
            state.nsh_fps_lines.iter().cloned().collect::<Vec<_>>(),
            state.route_switches.iter().cloned().collect::<Vec<_>>(),
        )
    };
    let render_summary = summarize_ring(&render_frames, Some(HITCH_BUDGET_60HZ_MS));
    let gap_summary = summarize_ring(&frame_gaps, Some(HITCH_BUDGET_60HZ_MS));
    let resize_gap_summary = summarize_ring(&resize_frame_gaps, Some(HITCH_BUDGET_60HZ_MS));
    let resize_fps = if resize_gap_summary.mean_ms > 0.0 {
        Some(round2(1_000.0 / resize_gap_summary.mean_ms))
    } else {
        None
    };
    let active_fps = if gap_summary.mean_ms > 0.0 {
        Some(round2(1_000.0 / gap_summary.mean_ms))
    } else {
        None
    };
    let input_summary = summarize_ring(&input_to_paint, Some(HITCH_STALL_MS));
    let heartbeat_summary = summarize_ring(&heartbeat_stalls, Some(HITCH_STALL_MS));
    let host_op_summary = summarize_ring(&slow_host_ops, Some(SLOW_HOST_OP_MS));
    let responsiveness_status = if severe_freeze_count_200ms > 0 {
        "stalled"
    } else if hitch_count_50ms > 0 || !slow_host_ops.is_empty() {
        "degraded"
    } else {
        "healthy"
    };
    PerfSnapshot {
        seq,
        live_hosted_views: live_hosted_views(),
        boot,
        resize_count,
        active_fps,
        resize_fps,
        shell_render: render_summary,
        frame_gap: gap_summary,
        resize_frame_gap: resize_gap_summary,
        resize_to_commit: summarize_ring(&resize_to_commit, Some(HITCH_BUDGET_60HZ_MS)),
        resize_to_viewport_sync: summarize_ring(&VecDeque::new(), Some(HITCH_BUDGET_60HZ_MS)),
        responsiveness: ResponsivenessSnapshot {
            status: responsiveness_status,
            active_route,
            hitch_count_50ms,
            severe_freeze_count_200ms,
            input_to_paint: input_summary,
            heartbeat_stalls: heartbeat_summary,
            slow_host_ops: host_op_summary,
            recent_offenders: offenders,
        },
        nsh_fps: nsh_fps_lines,
        hitches: global_hitches().snapshot(),
        metrics: global_metrics().snapshot(),
        timeline_events: global_timeline().event_count(),
        recent: RecentPerfSamples {
            render_frames: render_frames.into_iter().collect(),
            resize_frame_gaps: resize_frame_gaps.into_iter().collect(),
            resize_to_commit: resize_to_commit.into_iter().collect(),
            resize_to_viewport_sync: Vec::new(),
            route_switches,
        },
    }
}

pub fn snapshot() -> Value {
    serde_json::to_value(snapshot_typed()).unwrap_or(Value::Null)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn responsiveness_detector_records_input_heartbeat_and_slow_host_op_offenders() {
        record_global_route("/video", "workbench", 2.0);
        record_input_to_paint("mouse_down", 8.5);
        record_input_to_paint("mouse_down", 74.2);
        record_host_op_dispatch("host.videoScan", 28.4);
        record_heartbeat_tick(340.0, 100.0);

        let snap = snapshot();
        let resp = &snap["responsiveness"];
        assert_eq!(resp["status"], "stalled");
        assert_eq!(resp["activeRoute"], "/video");
        assert!(resp["hitchCount50ms"].as_u64().unwrap_or(0) >= 2);
        assert!(resp["severeFreezeCount200ms"].as_u64().unwrap_or(0) >= 1);
        let offenders = resp["recentOffenders"].as_array().expect("recentOffenders array");
        assert!(offenders.iter().any(|o| o["kind"] == "input_to_paint" && o["label"] == "mouse_down"));
        assert!(offenders.iter().any(|o| o["kind"] == "sync_host_op" && o["label"] == "host.videoScan"));
        assert!(offenders.iter().any(|o| o["kind"] == "main_thread_heartbeat" && o["severe"] == true));
    }
}
