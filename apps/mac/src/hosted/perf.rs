//! End-to-end desktop performance & baseline telemetry.
//!
//! Captures structured timestamps and bounded ring buffers across the full
//! GPUI ↔ NSH ↔ TSX pipeline:
//! - Cold-boot milestone timeline (process start → window → first render →
//!   splash art → settings → server → workbench ready/first-commit/content →
//!   opening dismissed) + blank-gap detection.
//! - Window resize cadence, `Shell::render` cost, `resize → workbench commit`
//!   latency, and `resize → TSX viewport sync` cyclic ping-pong lag.
//! - Route switch breakdown (`rail click → global_route`, `on_global_route`
//!   main-thread time, `navigate → AppView commit`, live QuickJS VM count).
//!
//! Always lightweight (~O(1) per milestone/sample); verbose `perf.chain`
//! tracing and `nsh` engine commit/FPS tracing activate only when
//! `VIBEVALLEY_PERF_TRACE=1` (or `NSH_FPS=1` for FPS stats).

use std::collections::VecDeque;
use std::sync::OnceLock;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Instant;

use serde::Serialize;
use serde_json::{Value, json};
use v_core::sync::Mutex;

const MAX_SAMPLES: usize = 128;
const MAX_ROUTE_SAMPLES: usize = 64;
const BURST_GAP_CEIL_MS: f64 = 250.0;
const RESIZE_CORRELATION_WINDOW_MS: f64 = 2_000.0;
const CLICK_CORRELATION_WINDOW_MS: f64 = 2_000.0;

static PROCESS_START: OnceLock<Instant> = OnceLock::new();
static TRACE_ENABLED: OnceLock<bool> = OnceLock::new();
static LIVE_HOSTED_VIEWS: AtomicUsize = AtomicUsize::new(0);
static REGISTRY: OnceLock<Mutex<PerfState>> = OnceLock::new();

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct TimedSample {
    pub seq: u64,
    pub ms: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub label: Option<String>,
}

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
pub struct StatSummary {
    pub count: usize,
    pub mean_ms: f64,
    pub p50_ms: f64,
    pub p95_ms: f64,
    pub max_ms: f64,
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
    resize_sync_recorded_seq: u64,
    last_rail_click_at: Option<Instant>,
    resize_count: u64,
    render_frames: VecDeque<TimedSample>,
    frame_gaps: VecDeque<TimedSample>,
    resize_frame_gaps: VecDeque<TimedSample>,
    resize_to_commit: VecDeque<TimedSample>,
    resize_to_viewport_sync: VecDeque<TimedSample>,
    route_switches: VecDeque<RouteSwitchSample>,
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

fn round2(v: f64) -> f64 {
    (v * 100.0).round() / 100.0
}

fn push_capped<T>(ring: &mut VecDeque<T>, limit: usize, item: T) {
    if ring.len() >= limit {
        ring.pop_front();
    }
    ring.push_back(item);
}

fn summarize(samples: &VecDeque<TimedSample>) -> StatSummary {
    if samples.is_empty() {
        return StatSummary::default();
    }
    let mut vals: Vec<f64> = samples.iter().map(|s| s.ms).collect();
    vals.sort_by(f64::total_cmp);
    let n = vals.len();
    let mean = vals.iter().sum::<f64>() / n as f64;
    let p50 = vals[n / 2];
    let p95 = vals[((n * 95) / 100).min(n - 1)];
    let max = vals[n - 1];
    StatSummary {
        count: n,
        mean_ms: round2(mean),
        p50_ms: round2(p50),
        p95_ms: round2(p95),
        max_ms: round2(max),
    }
}

/// Whether `VIBEVALLEY_PERF_TRACE=1` asks for verbose pipeline trace logging and
/// nsh engine commit/FPS monitors.
pub fn trace_enabled() -> bool {
    *TRACE_ENABLED.get_or_init(|| vibevalley_env::env::var("VIBEVALLEY_PERF_TRACE").is_some_and(|v| !matches!(v.trim(), "" | "0" | "false" | "FALSE")))
}

pub fn mark_process_start() {
    let _ = PROCESS_START.get_or_init(Instant::now);
    let _ = registry();
}

pub fn live_hosted_views() -> usize {
    LIVE_HOSTED_VIEWS.load(Ordering::Relaxed)
}

pub fn hosted_view_started() {
    LIVE_HOSTED_VIEWS.fetch_add(1, Ordering::Relaxed);
}

pub fn hosted_view_stopped() {
    let _ = LIVE_HOSTED_VIEWS.try_update(Ordering::Relaxed, Ordering::Relaxed, |cur| Some(cur.saturating_sub(1)));
}

pub fn record_workbench_bundle(source: &'static str, mode: &'static str, bytes: usize, load_ms: f64) {
    let mut state = registry().lock();
    if state.boot.bundle_load_ms.is_none() {
        state.boot.bundle_source = Some(source);
        state.boot.bundle_mode = Some(mode);
        state.boot.bundle_bytes = Some(bytes);
        state.boot.bundle_load_ms = Some(round2(load_ms));
    }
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
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "window_open", ms, "boot milestone");
        }
    }
}

pub fn mark_opening_art_ready() {
    let ms = since_start_ms();
    let mut state = registry().lock();
    if state.boot.opening_art_ready_ms.is_none() {
        state.boot.opening_art_ready_ms = Some(ms);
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
            // When no launch overlay exists (e.g. reduced motion / VDP), `boot_placeholder`
            // hides on `workbench_ready`, leaving a blank gap until `has_content`.
            state.boot.boot_blank_gap_ms = Some(round2(ms - ready));
        }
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
        if trace_enabled() {
            tracing::info!(target: "perf.chain", stage = "opening_dismissed", ms, had_content, "boot milestone");
        }
    }
}

pub fn mark_rail_click() {
    registry().lock().last_rail_click_at = Some(Instant::now());
}

pub fn record_shell_frame(viewport_w: f32, viewport_h: f32, render_ms: f64) {
    let now = Instant::now();
    let vp = (viewport_w.round().max(0.0) as u32, viewport_h.round().max(0.0) as u32);
    let mut state = registry().lock();
    if state.boot.first_shell_render_ms.is_none() {
        state.boot.first_shell_render_ms = Some(since_start_ms());
    }
    let resized = state.last_viewport.is_some_and(|prev| prev != vp);
    state.last_viewport = Some(vp);
    if resized {
        state.resize_count = state.resize_count.saturating_add(1);
        state.last_resize_seq = state.resize_count;
        state.last_resize_at = Some(now);
    }
    let gap_ms = state
        .last_render_at
        .map(|prev| now.duration_since(prev).as_secs_f64() * 1_000.0)
        .filter(|&gap| gap <= BURST_GAP_CEIL_MS);
    state.last_render_at = Some(now);

    let seq = state.next_seq();
    push_capped(
        &mut state.render_frames,
        MAX_SAMPLES,
        TimedSample {
            seq,
            ms: round2(render_ms),
            label: resized.then(|| format!("resize:{}x{}", vp.0, vp.1)),
        },
    );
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
}

pub fn record_viewport_sync(kind: &str) {
    let now = Instant::now();
    let mut state = registry().lock();
    let Some(resize_at) = state.last_resize_at else {
        return;
    };
    if state.resize_sync_recorded_seq == state.last_resize_seq {
        return;
    }
    let lag_ms = now.duration_since(resize_at).as_secs_f64() * 1_000.0;
    if lag_ms > RESIZE_CORRELATION_WINDOW_MS {
        return;
    }
    state.resize_sync_recorded_seq = state.last_resize_seq;
    let seq = state.next_seq();
    let rounded = round2(lag_ms);
    push_capped(
        &mut state.resize_to_viewport_sync,
        MAX_SAMPLES,
        TimedSample {
            seq,
            ms: rounded,
            label: Some(kind.to_string()),
        },
    );
    if trace_enabled() {
        tracing::info!(target: "perf.chain", stage = "resize_to_viewport_sync", kind, ms = rounded, "resize ping-pong");
    }
}

pub fn record_global_route(route: &str, surface: &str, handler_ms: f64) {
    let now = Instant::now();
    let mut state = registry().lock();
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
    let mut state = registry().lock();
    if let Some(last) = state.route_switches.iter_mut().rev().find(|s| s.route == route && s.nav_to_commit_ms.is_none()) {
        last.nav_to_commit_ms = Some(round2(commit_ms));
    }
}

pub fn snapshot() -> Value {
    let state = registry().lock();
    let render_summary = summarize(&state.render_frames);
    let gap_summary = summarize(&state.frame_gaps);
    let resize_gap_summary = summarize(&state.resize_frame_gaps);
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
    json!({
        "seq": state.seq,
        "liveHostedViews": live_hosted_views(),
        "boot": state.boot,
        "resizeCount": state.resize_count,
        "activeFps": active_fps,
        "resizeFps": resize_fps,
        "shellRender": render_summary,
        "frameGap": gap_summary,
        "resizeFrameGap": resize_gap_summary,
        "resizeToCommit": summarize(&state.resize_to_commit),
        "resizeToViewportSync": summarize(&state.resize_to_viewport_sync),
        "recent": {
            "renderFrames": state.render_frames.iter().cloned().collect::<Vec<_>>(),
            "resizeFrameGaps": state.resize_frame_gaps.iter().cloned().collect::<Vec<_>>(),
            "resizeToCommit": state.resize_to_commit.iter().cloned().collect::<Vec<_>>(),
            "resizeToViewportSync": state.resize_to_viewport_sync.iter().cloned().collect::<Vec<_>>(),
            "routeSwitches": state.route_switches.iter().cloned().collect::<Vec<_>>(),
        },
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn summarize_computes_percentiles_and_mean() {
        let mut q = VecDeque::new();
        for (i, v) in [10.0, 20.0, 30.0, 40.0, 100.0].into_iter().enumerate() {
            q.push_back(TimedSample {
                seq: i as u64 + 1,
                ms: v,
                label: None,
            });
        }
        let s = summarize(&q);
        assert_eq!(s.count, 5);
        assert_eq!(s.mean_ms, 40.0);
        assert_eq!(s.p50_ms, 30.0);
        assert_eq!(s.p95_ms, 100.0);
        assert_eq!(s.max_ms, 100.0);
    }
}
