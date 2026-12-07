#![allow(dead_code, clippy::all, reason = "ported Dolly Studio native GPUI timeline")]

use std::{
    cell::{Cell, RefCell},
    collections::HashMap,
    fmt,
    rc::Rc,
    sync::Arc,
};
use v_core::sync::Mutex;

use nsh_platform_gpui::{
    ComponentContext, NativeComponent,
    gpui::{
        self, AnyElement, BorderStyle, Bounds, BoxShadow, ContentMask, Corners, DecorationRun, Font, FontWeight, Hsla, InteractiveElement, IntoElement,
        MouseButton, MouseDownEvent, MouseMoveEvent, MouseUpEvent, ParentElement, PathBuilder, Pixels, ScrollEvent, StatefulInteractiveElement, Styled,
        TextAlign, TextRun, Window, canvas, div, fill, linear_color_stop, linear_gradient, point, px, quad, rgb, size, transparent_black,
    },
};
use serde_json::{Value, json};
use v_dolly::core::clock::{SceneBand, TimeEventCue};

// Exact StudioTimeline.swift geometry constants
pub const GUTTER_LEFT: f32 = 48.0;
pub const MARGIN_RIGHT: f32 = 20.0;
const LABEL_Y: f32 = 11.0;
const TICK_Y: f32 = 22.0;
const RULER_BASE_Y: f32 = 28.5;
const MARKS_Y: f32 = 32.0;
const PROBLEMS_Y: f32 = 40.0;
const PICTURE_Y: f32 = 52.0;
const PICTURE_H: f32 = 44.0;
const SCENES_Y: f32 = 104.0;
const SCENES_H: f32 = 20.0;
const EMPTY_LANE_H: f32 = 4.0;
const ROW_GAP: f32 = 6.0;
const SNAP_THRESHOLD_PT: f64 = 6.0;
const MIN_ZOOM: f64 = 1.0;
const MAX_ZOOM: f64 = 64.0;

/// Theme-aware palette matching VibeValley's warm Papertrails Light (default) and Dark tokens.
#[derive(Clone, Copy)]
struct TimelinePalette {
    window: u32,
    floating: u32,
    text: u32,
    secondary: u32,
    tertiary: u32,
    accent: u32,
    danger: u32,
    voice: u32,
    music: u32,
    effects: u32,
    dark: bool,
}

impl TimelinePalette {
    const fn for_theme(dark: bool) -> Self {
        if dark {
            Self {
                window: 0x191816,
                floating: 0x252320,
                text: 0xecebe8,
                secondary: 0xb0aba4,
                tertiary: 0x928c85,
                accent: 0x7fae4f,
                danger: 0xe88272,
                voice: 0x6aa6dc,
                music: 0x8dbb5c,
                effects: 0xe5a93c,
                dark: true,
            }
        } else {
            Self {
                window: 0xfcfcfb,
                floating: 0xffffff,
                text: 0x1c1917,
                secondary: 0x5e5852,
                tertiary: 0x716a64,
                accent: 0x4d7a2a,
                danger: 0xa83a2c,
                voice: 0x2c6aa3,
                music: 0x4d7a2a,
                effects: 0xc47b2b,
                dark: false,
            }
        }
    }

    fn sound_lanes(self) -> [(&'static str, &'static str, u32); 3] {
        [
            ("voice", "Voice", self.voice),
            ("music", "Music", self.music),
            ("effects", "Effects", self.effects),
        ]
    }

    fn ink(self, alpha: f32) -> Hsla {
        if self.dark { white(alpha) } else { hsla_rgb(0x1c1917, alpha) }
    }

    fn shadow(self, alpha: f32) -> Hsla {
        if self.dark { black(alpha) } else { hsla_rgb(0x1c1917, alpha * 0.35) }
    }
}

fn hsla_rgb(hex: u32, alpha: f32) -> Hsla {
    Hsla::from(rgb(hex)).opacity(alpha)
}

fn white(alpha: f32) -> Hsla {
    hsla_rgb(0xffffff, alpha)
}

fn black(alpha: f32) -> Hsla {
    hsla_rgb(0x000000, alpha)
}

fn ui_font(weight: FontWeight) -> Font {
    Font { weight, ..Font::default() }
}

#[derive(Debug, Clone)]
pub struct TimelineLook {
    pub id: i64,
    pub tool: String,
    pub at: f64,
    pub to: Option<f64>,
    pub failed: bool,
}

#[derive(Debug, Clone)]
pub struct TimelineProblem {
    pub seq: i64,
    pub at: f64,
    pub is_error: bool,
}

pub struct TimelineData {
    pub scenes: Vec<SceneBand>,
    pub time_events: Vec<TimeEventCue>,
    pub waves: Vec<f32>,
    pub waves_by_layer: HashMap<String, Vec<f32>>,
    pub strip_tiles: Vec<super::media::StripTile>,
    pub looks: Vec<TimelineLook>,
    pub ai_markers: Vec<i64>,
    pub problems: Vec<TimelineProblem>,
    pub sound_mixing: bool,
    pub aspect_ratio: f32,
    pub redraw_handles: Vec<ComponentContext>,
}

impl fmt::Debug for TimelineData {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("TimelineData")
            .field("scenes", &self.scenes.len())
            .field("time_events", &self.time_events.len())
            .field("waves", &self.waves.len())
            .field("waves_by_layer", &self.waves_by_layer.keys().collect::<Vec<_>>())
            .field("strip_tiles", &self.strip_tiles.len())
            .field("looks", &self.looks.len())
            .field("ai_markers", &self.ai_markers.len())
            .field("problems", &self.problems.len())
            .field("sound_mixing", &self.sound_mixing)
            .field("aspect_ratio", &self.aspect_ratio)
            .finish()
    }
}

impl Default for TimelineData {
    fn default() -> Self {
        Self {
            scenes: Vec::new(),
            time_events: Vec::new(),
            waves: Vec::new(),
            waves_by_layer: HashMap::new(),
            strip_tiles: Vec::new(),
            looks: Vec::new(),
            ai_markers: Vec::new(),
            problems: Vec::new(),
            sound_mixing: false,
            aspect_ratio: 16.0 / 9.0,
            redraw_handles: Vec::new(),
        }
    }
}

impl TimelineData {
    pub fn register_redraw(&mut self, cx: ComponentContext) {
        self.redraw_handles.push(cx);
    }

    pub fn redraw_all(shared: &Arc<Mutex<Self>>) {
        let handles = {
            let guard = shared.lock();
            guard.redraw_handles.clone()
        };
        for cx in handles {
            cx.redraw();
        }
    }
}

/// Extracts normalized `0..=1` waveform peak bars from `/preview/audio` wave layers,
/// preferring `"master"` when present or combining all layers by element-wise peak.
pub fn combine_wave_peaks(waves: &HashMap<String, Vec<f32>>) -> Vec<f32> {
    let raw: Vec<f32> = if let Some(master) = waves.get("master")
        && !master.is_empty()
    {
        master.clone()
    } else {
        let max_len = waves.values().map(Vec::len).max().unwrap_or(0);
        if max_len == 0 {
            return Vec::new();
        }
        let mut combined = vec![0.0_f32; max_len];
        for layer in waves.values() {
            for (i, &v) in layer.iter().enumerate() {
                if v.is_finite() {
                    combined[i] = combined[i].max(v.abs());
                }
            }
        }
        combined
    };

    if raw.is_empty() {
        return raw;
    }

    let max_peak = raw.iter().copied().filter(|v| v.is_finite()).fold(0.0_f32, f32::max);
    let scale = if max_peak > 1.0 { 1.0 / max_peak } else { 1.0 };

    raw.into_iter()
        .map(|v| if v.is_finite() { (v.abs() * scale).clamp(0.0, 1.0) } else { 0.0 })
        .collect()
}

/// Exact row geometry matching `StudioTimeline.swift`'s `TimelineView.Layout`.
#[derive(Debug, Clone, Copy)]
pub struct TimelineLayout {
    pub events_y: f32,
    pub events_h: f32,
    pub sounds: [(f32, f32); 3],
    pub bottom: f32,
}

impl TimelineLayout {
    pub fn compute(has_events: bool, has_sounds: [bool; 3]) -> Self {
        let mut y = SCENES_Y + SCENES_H + ROW_GAP;
        let events_y = y;
        let events_h = if has_events { 16.0 } else { EMPTY_LANE_H };
        y += events_h + ROW_GAP;
        let mut sounds = [(0.0_f32, EMPTY_LANE_H); 3];
        for (i, has) in has_sounds.iter().enumerate() {
            let h = if *has { 40.0 } else { EMPTY_LANE_H };
            sounds[i] = (y, h);
            y += h + ROW_GAP;
        }
        Self {
            events_y,
            events_h,
            sounds,
            bottom: y - ROW_GAP,
        }
    }

    #[allow(dead_code)]
    pub fn total_height(&self) -> f32 {
        self.bottom + 8.0
    }
}

/// Returns the visible gutter lane name and vertical center (relative to timeline top)
/// for a pointer at `local_y` inside the sticky left gutter.
fn gutter_lane_at(layout: &TimelineLayout, local_y: f32) -> Option<(&'static str, f32)> {
    let lanes: [(&str, f32, f32); 6] = [
        ("Picture", PICTURE_Y, PICTURE_H),
        ("Scenes", SCENES_Y, SCENES_H),
        ("Time events", layout.events_y, layout.events_h),
        ("Voice", layout.sounds[0].0, layout.sounds[0].1),
        ("Music", layout.sounds[1].0, layout.sounds[1].1),
        ("Effects", layout.sounds[2].0, layout.sounds[2].1),
    ];
    lanes
        .into_iter()
        .find(|(_, top, h)| *h > EMPTY_LANE_H && local_y >= *top && local_y <= *top + *h)
        .map(|(name, top, h)| (name, top + h * 0.5))
}

/// Converts a linear amplitude peak into a perceptual loudness fraction (`-48 dB`..`0 dB`).
pub fn db_level(peak: f32) -> f32 {
    let clamped = peak.abs().max(1e-6) as f64;
    ((20.0 * clamped.log10() + 48.0) / 48.0).clamp(0.0, 1.0) as f32
}

/// Packs overlapping scenes into minimal rows matching `StudioTimeline.swift`'s `sceneRows`.
pub fn scene_rows(scenes: &[SceneBand]) -> (Vec<usize>, usize) {
    let mut row_ends: Vec<f64> = Vec::new();
    let mut rows = Vec::with_capacity(scenes.len());
    for scene in scenes {
        if let Some(i) = row_ends.iter().position(|&end| end <= scene.start + 1e-9) {
            row_ends[i] = scene.end();
            rows.push(i);
        } else {
            row_ends.push(scene.end());
            rows.push(row_ends.len() - 1);
        }
    }
    let n_rows = row_ends.len().max(1);
    (rows, n_rows)
}

fn scene_at<'a>(scenes: &'a [SceneBand], rows: &[usize], n_rows: usize, time: f64, local_y: f32) -> Option<&'a SceneBand> {
    if scenes.is_empty() {
        return None;
    }
    let h = SCENES_H / (n_rows.max(1) as f32);
    let row = if n_rows <= 1 {
        0
    } else {
        (((local_y - SCENES_Y) / h).floor() as isize).clamp(0, (n_rows - 1) as isize) as usize
    };
    if let Some((_, hit)) = scenes.iter().enumerate().find(|(k, s)| rows[*k] == row && time >= s.start && time < s.end()) {
        return Some(hit);
    }
    scenes.iter().rev().find(|s| time >= s.start && time < s.end()).or_else(|| scenes.last())
}

/// Exact `TimeRuler.step` from `Sources/DollyStudio/Inspect/TimeRuler.swift`.
pub fn ruler_step(duration: f64, span_px: f64, spacing_px: f64) -> f64 {
    const STEPS: [f64; 10] = [0.25, 0.5, 1.0, 2.0, 5.0, 10.0, 15.0, 30.0, 60.0, 120.0];
    if duration <= 0.0 || span_px <= 1.0 {
        return 1.0;
    }
    STEPS.iter().copied().find(|&step| span_px / (duration / step) >= spacing_px).unwrap_or(120.0)
}

/// Exact `Theme.minutes` (`m:ss`).
pub fn format_minutes(secs: f64) -> String {
    let whole = secs.round().max(0.0) as i64;
    format!("{}:{:02}", whole / 60, whole % 60)
}

/// Exact `Theme.clock` (`MM:SS.cc`).
pub fn format_clock(secs: f64) -> String {
    let t = secs.max(0.0);
    let m = (t as i64) / 60;
    let rem = t - (m * 60) as f64;
    format!("{m:02}:{rem:05.2}")
}

/// Exact `TimeRuler.label`.
pub fn format_ruler_label(t: f64, step: f64) -> String {
    if step < 1.0 { format!("{t:.2}s") } else { format_minutes(t) }
}

/// Collects magnetic snap target times (scene starts/ends, time events, AI look moments/ends).
pub fn collect_snap_targets(scenes: &[SceneBand], events: &[TimeEventCue], looks: &[TimelineLook], duration: f64) -> Vec<f64> {
    let mut times = Vec::with_capacity(scenes.len() * 2 + events.len() + looks.len() * 2);
    for s in scenes {
        times.push(s.start);
        times.push(s.end());
    }
    for e in events {
        times.push(e.t);
    }
    for l in looks {
        times.push(l.at);
        if let Some(to) = l.to {
            times.push(to);
        }
    }
    times.retain(|&t| t.is_finite() && t >= 0.0 && t <= duration);
    times
}

/// Pure 6pt magnetic snap calculation matching `TimelineSnap.snap` in `TimelineModel.swift`.
pub fn snap_time_pt(raw_time: f64, targets: &[f64], duration: f64, track_span_px: f64, threshold_pt: f64, bypass: bool) -> Option<f64> {
    if bypass || duration <= 0.0 || track_span_px <= 0.0 {
        return None;
    }
    let raw_x = (raw_time / duration) * track_span_px;
    let mut best_time: Option<f64> = None;
    let mut best_dist = threshold_pt;
    for &target in targets {
        let dist = ((target / duration) * track_span_px - raw_x).abs();
        if dist <= best_dist {
            best_dist = dist;
            best_time = Some(target);
        }
    }
    best_time
}

fn effective_looks(looks: &[TimelineLook], ai_markers: &[i64], fps: i64) -> Vec<TimelineLook> {
    if !looks.is_empty() {
        return looks.to_vec();
    }
    let fps_f = fps.max(1) as f64;
    ai_markers
        .iter()
        .enumerate()
        .map(|(i, &f)| TimelineLook {
            id: (i as i64) + 1,
            tool: "look".into(),
            at: (f as f64) / fps_f,
            to: None,
            failed: false,
        })
        .collect()
}

fn measure_text(window: &mut Window, text: &str, font_size: f32, weight: FontWeight) -> f32 {
    if text.is_empty() {
        return 0.0;
    }
    let run = TextRun {
        len: text.len(),
        font: ui_font(weight),
        color: white(1.0),
        background_color: None,
        underline: None,
        strikethrough: None,
    };
    let line = window.text_system().layout_line(text, px(font_size), &[run], None);
    f32::from(line.width)
}

fn paint_text(window: &mut Window, cx: &mut gpui::App, text: &str, pos: gpui::Point<Pixels>, font_size: f32, weight: FontWeight, color: Hsla) {
    if text.is_empty() {
        return;
    }
    let run = TextRun {
        len: text.len(),
        font: ui_font(weight),
        color,
        background_color: None,
        underline: None,
        strikethrough: None,
    };
    let line = window.text_system().layout_line(text, px(font_size), &[run], None);
    let decoration = [DecorationRun {
        len: text.len() as u32,
        color,
        background_color: None,
        underline: None,
        strikethrough: None,
    }];
    let _ = line.paint(pos, px(font_size + 2.0), TextAlign::Left, None, &decoration, window, cx);
}

#[derive(Clone, Copy)]
enum GutterGlyph {
    Film,
    Clapperboard,
    Flag,
    Microphone,
    MusicNote,
    Flash,
}

/// Paints crisp 14x14 vector lane icons in the sticky gutter, modeled on Studio's 24x24 reicon SVGs.
fn paint_gutter_glyph(window: &mut Window, glyph: GutterGlyph, cx_px: f32, cy_px: f32, color: Hsla) {
    let icon_size = 14.0_f32;
    let ox = cx_px - icon_size * 0.5;
    let oy = cy_px - icon_size * 0.5;
    let s = icon_size / 24.0;
    let pt = |x: f32, y: f32| point(px(ox + x * s), px(oy + y * s));
    let stroke_w = px(1.25);

    match glyph {
        GutterGlyph::Film => {
            // Rounded frame + left/right sprocket columns + dividers
            window.paint_quad(quad(
                Bounds::new(pt(2.0, 2.0), size(px(20.0 * s), px(20.0 * s))),
                Corners::all(px(3.0 * s)),
                transparent_black(),
                px(1.2),
                color,
                BorderStyle::Solid,
            ));
            let mut pb = PathBuilder::stroke(px(1.1));
            pb.move_to(pt(7.5, 2.5));
            pb.line_to(pt(7.5, 21.5));
            pb.move_to(pt(16.5, 2.5));
            pb.line_to(pt(16.5, 21.5));
            pb.move_to(pt(7.5, 12.0));
            pb.line_to(pt(16.5, 12.0));
            for y in [7.0, 12.0, 17.0] {
                pb.move_to(pt(2.5, y));
                pb.line_to(pt(7.5, y));
                pb.move_to(pt(16.5, y));
                pb.line_to(pt(21.5, y));
            }
            if let Ok(path) = pb.build() {
                window.paint_path(path, color);
            }
        }
        GutterGlyph::Clapperboard => {
            window.paint_quad(quad(
                Bounds::new(pt(2.0, 2.0), size(px(20.0 * s), px(20.0 * s))),
                Corners::all(px(3.5 * s)),
                transparent_black(),
                px(1.2),
                color,
                BorderStyle::Solid,
            ));
            let mut pb = PathBuilder::stroke(px(1.1));
            pb.move_to(pt(2.5, 8.2));
            pb.line_to(pt(21.5, 8.2));
            pb.move_to(pt(9.5, 2.5));
            pb.line_to(pt(6.8, 8.2));
            pb.move_to(pt(15.5, 2.5));
            pb.line_to(pt(12.8, 8.2));
            if let Ok(path) = pb.build() {
                window.paint_path(path, color);
            }
        }
        GutterGlyph::Flag => {
            let mut pb = PathBuilder::stroke(stroke_w);
            pb.move_to(pt(5.0, 2.5));
            pb.line_to(pt(5.0, 21.5));
            pb.move_to(pt(5.0, 4.5));
            pb.curve_to(pt(12.0, 4.5), pt(8.5, 2.5));
            pb.curve_to(pt(19.0, 5.0), pt(15.5, 6.5));
            pb.line_to(pt(19.0, 13.5));
            pb.curve_to(pt(12.0, 13.5), pt(15.5, 15.2));
            pb.curve_to(pt(5.0, 14.0), pt(8.5, 11.8));
            if let Ok(path) = pb.build() {
                window.paint_path(path, color);
            }
        }
        GutterGlyph::Microphone => {
            window.paint_quad(quad(
                Bounds::new(pt(8.0, 2.5), size(px(8.0 * s), px(12.0 * s))),
                Corners::all(px(4.0 * s)),
                transparent_black(),
                px(1.2),
                color,
                BorderStyle::Solid,
            ));
            let mut pb = PathBuilder::stroke(stroke_w);
            pb.move_to(pt(4.2, 11.0));
            pb.curve_to(pt(12.0, 18.8), pt(4.2, 18.8));
            pb.curve_to(pt(19.8, 11.0), pt(19.8, 18.8));
            pb.move_to(pt(12.0, 18.8));
            pb.line_to(pt(12.0, 21.6));
            if let Ok(path) = pb.build() {
                window.paint_path(path, color);
            }
        }
        GutterGlyph::MusicNote => {
            // Two open circles for note heads + stems + angled double beam
            window.paint_quad(quad(
                Bounds::new(pt(3.0, 16.0), size(px(6.0 * s), px(6.0 * s))),
                Corners::all(px(3.0 * s)),
                transparent_black(),
                px(1.2),
                color,
                BorderStyle::Solid,
            ));
            window.paint_quad(quad(
                Bounds::new(pt(14.5, 14.0), size(px(6.0 * s), px(6.0 * s))),
                Corners::all(px(3.0 * s)),
                transparent_black(),
                px(1.2),
                color,
                BorderStyle::Solid,
            ));
            let mut pb = PathBuilder::stroke(stroke_w);
            pb.move_to(pt(9.0, 18.5));
            pb.line_to(pt(9.0, 6.2));
            pb.line_to(pt(20.5, 3.2));
            pb.line_to(pt(20.5, 16.5));
            pb.move_to(pt(9.0, 10.2));
            pb.line_to(pt(20.5, 7.2));
            if let Ok(path) = pb.build() {
                window.paint_path(path, color);
            }
        }
        GutterGlyph::Flash => {
            let mut pb = PathBuilder::stroke(stroke_w);
            pb.move_to(pt(16.8, 3.0));
            pb.line_to(pt(9.0, 12.6));
            pb.line_to(pt(13.2, 12.6));
            pb.line_to(pt(13.2, 21.0));
            pb.line_to(pt(21.0, 11.4));
            pb.line_to(pt(16.8, 11.4));
            pb.close();
            pb.move_to(pt(2.0, 5.0));
            pb.line_to(pt(7.5, 5.0));
            pb.move_to(pt(2.0, 12.0));
            pb.line_to(pt(5.0, 12.0));
            pb.move_to(pt(2.0, 19.0));
            pb.line_to(pt(6.8, 19.0));
            if let Ok(path) = pb.build() {
                window.paint_path(path, color);
            }
        }
    }
}

/// Builds a mirrored dB-scaled waveform path over the visible horizontal slice of `lane_rect`.
fn build_waveform_path(peaks: &[f32], lane_x0: f32, lane_span: f32, vis_x0: f32, vis_x1: f32, top_y: f32, height: f32) -> Option<(gpui::Path, gpui::Path)> {
    if peaks.is_empty() || lane_span <= 1.0 || vis_x1 <= vis_x0 || height <= 1.0 {
        return None;
    }
    let x0 = vis_x0.max(lane_x0);
    let x1 = vis_x1.min(lane_x0 + lane_span);
    if x1 <= x0 + 0.5 {
        return None;
    }
    let vis_w = x1 - x0;
    let columns = ((vis_w / 1.5).floor() as usize).max(1);
    let col_w = vis_w / (columns as f32);
    let from = ((x0 - lane_x0) / lane_span).clamp(0.0, 1.0) as f64;
    let to = ((x1 - lane_x0) / lane_span).clamp(0.0, 1.0) as f64;

    let mut tops = Vec::with_capacity(columns);
    let n = peaks.len();
    for c in 0..columns {
        let f0 = from + (to - from) * (c as f64) / (columns as f64);
        let f1 = from + (to - from) * ((c + 1) as f64) / (columns as f64);
        let a = ((f0 * n as f64) as usize).min(n - 1);
        let b = ((f1 * n as f64) as usize).max(a + 1).min(n);
        let mut max_p = 0.0_f32;
        for &p in &peaks[a..b] {
            if p.is_finite() {
                max_p = max_p.max(p.abs());
            }
        }
        tops.push(db_level(max_p));
    }

    let half = height * 0.5;
    let base = top_y + half;

    let mut fill_pb = PathBuilder::fill();
    fill_pb.move_to(point(px(x0), px(base)));
    for (c, &v) in tops.iter().enumerate() {
        fill_pb.line_to(point(px(x0 + (c as f32) * col_w), px(base - v * half)));
    }
    fill_pb.line_to(point(px(x1), px(base)));
    for (c, &v) in tops.iter().enumerate().rev() {
        fill_pb.line_to(point(px(x0 + (c as f32) * col_w), px(base + v * half)));
    }
    fill_pb.close();

    let mut stroke_pb = PathBuilder::stroke(px(0.75));
    stroke_pb.move_to(point(px(x0), px(base)));
    for (c, &v) in tops.iter().enumerate() {
        stroke_pb.line_to(point(px(x0 + (c as f32) * col_w), px(base - v * half)));
    }
    stroke_pb.line_to(point(px(x1), px(base)));
    for (c, &v) in tops.iter().enumerate().rev() {
        stroke_pb.line_to(point(px(x0 + (c as f32) * col_w), px(base + v * half)));
    }
    stroke_pb.close();

    Some((fill_pb.build().ok()?, stroke_pb.build().ok()?))
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum DragMode {
    Scrub,
    LoopIn,
    LoopOut,
}

/// Native multi-lane GPUI Metal NLE timeline (`"dolly.timeline"`).
/// Faithfully reproduces `Sources/DollyStudio/Window/StudioTimeline.swift`:
/// sticky 48px icon gutter, adaptive ruler with major/minor ticks, AI looks row, problems row,
/// scene-tiled filmstrip, multi-row scene blocks (double-click to loop), time events, 3 color-coded
/// dB-scaled mirrored sound lanes, work-area loop handles, 6pt magnetic snap, tapered amber
/// playhead, hover ghost line + tooltip, horizontal scroll + ⌘/⌥ zoom, and Fit pill.
pub struct DollyTimeline {
    cx: ComponentContext,
    data: Arc<Mutex<TimelineData>>,
    frame: i64,
    total_frames: i64,
    fps: i64,
    playing: bool,
    muted: bool,
    loop_enabled: bool,
    loop_start: Option<i64>,
    loop_end: Option<i64>,
    sound_mixing: bool,
    dark: bool,
    zoom: Rc<Cell<f64>>,
    scroll_offset: Rc<Cell<f32>>,
    last_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    last_emitted_frame: Rc<RefCell<Option<i64>>>,
    drag_mode: Rc<Cell<Option<DragMode>>>,
    loop_drag_range: Rc<Cell<Option<(i64, i64)>>>,
    snap_guide: Rc<Cell<Option<f64>>>,
    hover_pos: Rc<Cell<Option<(f32, f32)>>>,
}

impl DollyTimeline {
    pub fn new(cx: ComponentContext, data: Arc<Mutex<TimelineData>>) -> Self {
        {
            let mut guard = data.lock();
            guard.register_redraw(cx.clone());
        }
        Self {
            cx,
            data,
            frame: 0,
            total_frames: 60,
            fps: 60,
            playing: false,
            muted: false,
            loop_enabled: false,
            loop_start: None,
            loop_end: None,
            sound_mixing: false,
            dark: false,
            zoom: Rc::new(Cell::new(1.0)),
            scroll_offset: Rc::new(Cell::new(0.0)),
            last_bounds: Rc::new(Cell::new(None)),
            last_emitted_frame: Rc::new(RefCell::new(None)),
            drag_mode: Rc::new(Cell::new(None)),
            loop_drag_range: Rc::new(Cell::new(None)),
            snap_guide: Rc::new(Cell::new(None)),
            hover_pos: Rc::new(Cell::new(None)),
        }
    }

    fn track_metrics(bounds: Bounds<Pixels>, zoom: f64) -> (f32, f32, f32, f32) {
        let bx = f32::from(bounds.origin.x);
        let bw = f32::from(bounds.size.width).max(GUTTER_LEFT + MARGIN_RIGHT + 1.0);
        let shown = (bw - GUTTER_LEFT - MARGIN_RIGHT).max(1.0);
        let span = shown * (zoom.clamp(MIN_ZOOM, MAX_ZOOM) as f32);
        let max_scroll = (span - shown).max(0.0);
        (bx, shown, span, max_scroll)
    }

    fn x_to_time(x_px: f32, bounds: Bounds<Pixels>, zoom: f64, scroll_offset: f32, duration: f64) -> f64 {
        let (bx, _, span, max_scroll) = Self::track_metrics(bounds, zoom);
        let scroll = scroll_offset.clamp(0.0, max_scroll);
        let ratio = ((x_px - bx - GUTTER_LEFT + scroll) / span.max(1.0)).clamp(0.0, 1.0) as f64;
        ratio * duration.max(0.0)
    }

    fn time_to_x(t: f64, bounds: Bounds<Pixels>, zoom: f64, scroll_offset: f32, duration: f64) -> f32 {
        let (bx, _, span, max_scroll) = Self::track_metrics(bounds, zoom);
        let scroll = scroll_offset.clamp(0.0, max_scroll);
        let ratio = if duration > 0.0 { (t / duration).clamp(0.0, 1.0) as f32 } else { 0.0 };
        bx + GUTTER_LEFT + ratio * span - scroll
    }
}

impl NativeComponent for DollyTimeline {
    fn render(&mut self, _window: &mut Window, _cx: &mut gpui::App) -> Option<AnyElement> {
        let total = self.total_frames.max(1);
        let max_idx = (total - 1).max(0);
        let current = self.frame.clamp(0, max_idx);
        let fps = self.fps.max(1);
        let duration = (total as f64) / (fps as f64);
        let current_time = (current as f64) / (fps as f64);
        let playing = self.playing;
        let muted = self.muted;
        let loop_enabled = self.loop_enabled;
        let pal = TimelinePalette::for_theme(self.dark);

        let active_loop_range: Option<(i64, i64)> = if let Some(r) = self.loop_drag_range.get() {
            Some(r)
        } else if self.loop_start.is_some() || self.loop_end.is_some() {
            let ls = self.loop_start.unwrap_or(0).clamp(0, max_idx);
            let le = self.loop_end.unwrap_or(max_idx).clamp(0, max_idx);
            Some((ls.min(le), ls.max(le)))
        } else {
            None
        };

        let zoom_val = self.zoom.get().clamp(MIN_ZOOM, MAX_ZOOM);

        // Auto-follow playhead while playing and zoomed in
        if playing
            && zoom_val > 1.001
            && duration > 0.0
            && let Some(bounds) = self.last_bounds.get()
        {
            let (_, shown, span, max_scroll) = Self::track_metrics(bounds, zoom_val);
            let mut scroll = self.scroll_offset.get().clamp(0.0, max_scroll);
            let play_track_x = ((current_time / duration) as f32) * span;
            if play_track_x > scroll + shown || play_track_x < scroll {
                scroll = (play_track_x - shown * 0.1).clamp(0.0, max_scroll);
                self.scroll_offset.set(scroll);
            }
        }

        let (scenes, mut time_events, waves_by_layer, strip_tiles, looks, problems, sound_mixing, aspect_ratio) = {
            let g = self.data.lock();
            (
                g.scenes.clone(),
                g.time_events.clone(),
                g.waves_by_layer.clone(),
                g.strip_tiles.clone(),
                effective_looks(&g.looks, &g.ai_markers, fps),
                g.problems.clone(),
                self.sound_mixing || g.sound_mixing,
                if g.aspect_ratio.is_finite() && g.aspect_ratio > 0.1 {
                    g.aspect_ratio
                } else {
                    16.0 / 9.0
                },
            )
        };
        time_events.sort_by(|a, b| a.t.total_cmp(&b.t));

        let has_events = !time_events.is_empty();
        let has_sounds = [
            waves_by_layer.get("voice").is_some_and(|v| !v.is_empty()) || sound_mixing,
            waves_by_layer.get("music").is_some_and(|v| !v.is_empty()) || sound_mixing,
            waves_by_layer.get("effects").is_some_and(|v| !v.is_empty()) || sound_mixing,
        ];
        let layout = TimelineLayout::compute(has_events, has_sounds);

        let bounds_prepaint = self.last_bounds.clone();
        let bounds_down = self.last_bounds.clone();
        let bounds_move = self.last_bounds.clone();
        let bounds_scroll = self.last_bounds.clone();

        let zoom_down = self.zoom.clone();
        let zoom_move = self.zoom.clone();
        let zoom_scroll = self.zoom.clone();
        let zoom_fit = self.zoom.clone();

        let scroll_down = self.scroll_offset.clone();
        let scroll_move = self.scroll_offset.clone();
        let scroll_wheel = self.scroll_offset.clone();
        let scroll_fit = self.scroll_offset.clone();
        let scroll_paint = self.scroll_offset.clone();

        let last_down = self.last_emitted_frame.clone();
        let last_move = self.last_emitted_frame.clone();
        let last_up = self.last_emitted_frame.clone();
        let last_up_out = self.last_emitted_frame.clone();

        let drag_down = self.drag_mode.clone();
        let drag_move = self.drag_mode.clone();
        let drag_up = self.drag_mode.clone();
        let drag_up_out = self.drag_mode.clone();

        let loop_drag_down = self.loop_drag_range.clone();
        let loop_drag_move = self.loop_drag_range.clone();
        let loop_drag_up = self.loop_drag_range.clone();
        let loop_drag_up_out = self.loop_drag_range.clone();

        let snap_down = self.snap_guide.clone();
        let snap_move = self.snap_guide.clone();
        let snap_up = self.snap_guide.clone();
        let snap_up_out = self.snap_guide.clone();
        let snap_paint = self.snap_guide.clone();

        let hover_move = self.hover_pos.clone();
        let hover_leave = self.hover_pos.clone();
        let hover_paint = self.hover_pos.clone();

        let data_down = self.data.clone();
        let data_move = self.data.clone();

        let cx_down = self.cx.clone();
        let cx_move = self.cx.clone();
        let cx_up = self.cx.clone();
        let cx_up_out = self.cx.clone();
        let cx_scroll = self.cx.clone();
        let cx_fit = self.cx.clone();

        let show_fit_pill = zoom_val > 1.01;
        let fit_label = format!("{zoom_val:.1}×");

        Some(
            div()
                .id("dolly-timeline")
                .size_full()
                .relative()
                .overflow_hidden()
                .cursor_pointer()
                .on_hover(move |hovered: &bool, window, _cx| {
                    if !*hovered && hover_leave.get().is_some() {
                        hover_leave.set(None);
                        window.refresh();
                    }
                })
                .on_mouse_down(MouseButton::Left, move |ev: &MouseDownEvent, window, _cx| {
                    let Some(bounds) = bounds_down.get() else {
                        return;
                    };
                    if duration <= 0.0 {
                        return;
                    }
                    let mx = f32::from(ev.position.x);
                    let my = f32::from(ev.position.y);
                    let bx = f32::from(bounds.origin.x);
                    let by = f32::from(bounds.origin.y);
                    let local_y = my - by;
                    let z = zoom_down.get().clamp(MIN_ZOOM, MAX_ZOOM);
                    let scroll = scroll_down.get();

                    // Click inside sticky gutter does not scrub
                    if mx < bx + GUTTER_LEFT {
                        return;
                    }

                    // Double-click on a scene block loops that scene and seeks to its start
                    if ev.click_count >= 2 && (SCENES_Y..=SCENES_Y + SCENES_H).contains(&local_y) {
                        let g = data_down.lock();
                        let (rows, n_rows) = scene_rows(&g.scenes);
                        let click_t = Self::x_to_time(mx, bounds, z, scroll, duration);
                        if let Some(scene) = scene_at(&g.scenes, &rows, n_rows, click_t, local_y) {
                            let start_f = ((scene.start * (fps as f64)).round() as i64).clamp(0, max_idx);
                            let end_f = (((scene.end() * (fps as f64)).round() as i64) - 1).clamp(start_f, max_idx);
                            *last_down.borrow_mut() = Some(start_f);
                            loop_drag_down.set(Some((start_f, end_f)));
                            cx_down.emit("seek", json!({ "frame": start_f }));
                            cx_down.emit("setLoopRange", json!({ "start": start_f, "end": end_f, "enabled": true }));
                            window.refresh();
                            return;
                        }
                    }

                    // Check problem marker hit (y around PROBLEMS_Y)
                    if (PROBLEMS_Y - 4.0..=PROBLEMS_Y + 10.0).contains(&local_y) {
                        let hit_problem = {
                            let g = data_down.lock();
                            g.problems
                                .iter()
                                .map(|p| {
                                    let px_p = Self::time_to_x(p.at, bounds, z, scroll, duration);
                                    ((px_p - mx).abs(), p.clone())
                                })
                                .min_by(|a, b| a.0.total_cmp(&b.0))
                                .filter(|(dist, _)| *dist < 8.0)
                                .map(|(_, p)| p)
                        };
                        if let Some(problem) = hit_problem {
                            snap_down.set(None);
                            let target_f = ((problem.at * (fps as f64)).round() as i64).clamp(0, max_idx);
                            cx_down.emit("selectProblem", json!({ "seq": problem.seq, "at": problem.at }));
                            cx_down.emit("seek", json!({ "frame": target_f }));
                            window.refresh();
                            return;
                        }
                    }

                    // Check In/Out loop handles when clicking in ruler band (above filmstrip)
                    let mode = if local_y < PICTURE_Y
                        && let Some((ls, le)) = active_loop_range
                    {
                        let in_t = (ls as f64) / (fps as f64);
                        let out_t = (((le + 1) as f64) / (fps as f64)).min(duration);
                        let in_x = Self::time_to_x(in_t, bounds, z, scroll, duration);
                        let out_x = Self::time_to_x(out_t, bounds, z, scroll, duration);
                        let in_dist = (mx - in_x).abs();
                        let out_dist = (mx - out_x).abs();
                        if in_dist.min(out_dist) <= 10.0 {
                            loop_drag_down.set(Some((ls, le)));
                            if in_dist <= out_dist { DragMode::LoopIn } else { DragMode::LoopOut }
                        } else {
                            DragMode::Scrub
                        }
                    } else {
                        DragMode::Scrub
                    };
                    drag_down.set(Some(mode));

                    let (_, _, span, _) = Self::track_metrics(bounds, z);
                    let raw_t = Self::x_to_time(mx, bounds, z, scroll, duration);
                    let snapped = {
                        let g = data_down.lock();
                        let eff_looks = effective_looks(&g.looks, &g.ai_markers, fps);
                        let targets = collect_snap_targets(&g.scenes, &g.time_events, &eff_looks, duration);
                        snap_time_pt(raw_t, &targets, duration, span as f64, SNAP_THRESHOLD_PT, ev.modifiers.platform)
                    };
                    snap_down.set(snapped);
                    let resolved_t = snapped.unwrap_or(raw_t);
                    let resolved_f = ((resolved_t * (fps as f64)).round() as i64).clamp(0, max_idx);

                    match mode {
                        DragMode::Scrub => {
                            *last_down.borrow_mut() = Some(resolved_f);
                            cx_down.emit("scrubStart", json!({}));
                            cx_down.emit("seek", json!({ "frame": resolved_f }));
                        }
                        DragMode::LoopIn => {
                            if let Some((_, cur_e)) = loop_drag_down.get() {
                                let ns = resolved_f.min(cur_e);
                                loop_drag_down.set(Some((ns, cur_e)));
                                cx_down.emit(
                                    "setLoopRange",
                                    json!({
                                        "start": ns,
                                        "end": cur_e,
                                        "enabled": loop_enabled
                                    }),
                                );
                            }
                        }
                        DragMode::LoopOut => {
                            if let Some((cur_s, _)) = loop_drag_down.get() {
                                let ne = resolved_f.max(cur_s);
                                loop_drag_down.set(Some((cur_s, ne)));
                                cx_down.emit(
                                    "setLoopRange",
                                    json!({
                                        "start": cur_s,
                                        "end": ne,
                                        "enabled": loop_enabled
                                    }),
                                );
                            }
                        }
                    }
                    window.refresh();
                })
                .on_mouse_move(move |ev: &MouseMoveEvent, window, _cx| {
                    let mx = f32::from(ev.position.x);
                    let my = f32::from(ev.position.y);
                    hover_move.set(Some((mx, my)));

                    let Some(bounds) = bounds_move.get() else {
                        return;
                    };

                    if !matches!(ev.pressed_button, Some(MouseButton::Left)) {
                        window.refresh();
                        return;
                    }
                    let Some(mode) = drag_move.get() else {
                        window.refresh();
                        return;
                    };
                    if duration <= 0.0 {
                        return;
                    }

                    let z = zoom_move.get().clamp(MIN_ZOOM, MAX_ZOOM);
                    let scroll = scroll_move.get();
                    let (_, _, span, _) = Self::track_metrics(bounds, z);
                    let raw_t = Self::x_to_time(mx, bounds, z, scroll, duration);
                    let snapped = {
                        let g = data_move.lock();
                        let eff_looks = effective_looks(&g.looks, &g.ai_markers, fps);
                        let targets = collect_snap_targets(&g.scenes, &g.time_events, &eff_looks, duration);
                        snap_time_pt(raw_t, &targets, duration, span as f64, SNAP_THRESHOLD_PT, ev.modifiers.platform)
                    };
                    snap_move.set(snapped);
                    let resolved_t = snapped.unwrap_or(raw_t);
                    let resolved_f = ((resolved_t * (fps as f64)).round() as i64).clamp(0, max_idx);

                    match mode {
                        DragMode::Scrub => {
                            if *last_move.borrow() != Some(resolved_f) {
                                *last_move.borrow_mut() = Some(resolved_f);
                                cx_move.emit("seek", json!({ "frame": resolved_f }));
                            }
                        }
                        DragMode::LoopIn => {
                            if let Some((cur_s, cur_e)) = loop_drag_move.get() {
                                let ns = resolved_f.min(cur_e);
                                if ns != cur_s {
                                    loop_drag_move.set(Some((ns, cur_e)));
                                    cx_move.emit(
                                        "setLoopRange",
                                        json!({
                                            "start": ns,
                                            "end": cur_e,
                                            "enabled": loop_enabled
                                        }),
                                    );
                                }
                            }
                        }
                        DragMode::LoopOut => {
                            if let Some((cur_s, cur_e)) = loop_drag_move.get() {
                                let ne = resolved_f.max(cur_s);
                                if ne != cur_e {
                                    loop_drag_move.set(Some((cur_s, ne)));
                                    cx_move.emit(
                                        "setLoopRange",
                                        json!({
                                            "start": cur_s,
                                            "end": ne,
                                            "enabled": loop_enabled
                                        }),
                                    );
                                }
                            }
                        }
                    }
                    window.refresh();
                })
                .on_mouse_up(MouseButton::Left, move |_ev: &MouseUpEvent, window, _cx| {
                    let prev_mode = drag_up.replace(None);
                    snap_up.set(None);
                    if prev_mode == Some(DragMode::Scrub) {
                        loop_drag_up.set(None);
                        let last_f = *last_up.borrow();
                        if let Some(f) = last_f {
                            cx_up.emit("scrubEnd", json!({ "frame": f }));
                        } else {
                            cx_up.emit("scrubEnd", json!({}));
                        }
                    } else if matches!(prev_mode, Some(DragMode::LoopIn | DragMode::LoopOut)) && loop_drag_up.get() == active_loop_range {
                        loop_drag_up.set(None);
                    }
                    if prev_mode.is_some() {
                        window.refresh();
                    }
                })
                .on_mouse_up_out(MouseButton::Left, move |_ev: &MouseUpEvent, window, _cx| {
                    let prev_mode = drag_up_out.replace(None);
                    snap_up_out.set(None);
                    if prev_mode == Some(DragMode::Scrub) {
                        loop_drag_up_out.set(None);
                        let last_f = *last_up_out.borrow();
                        if let Some(f) = last_f {
                            cx_up_out.emit("scrubEnd", json!({ "frame": f }));
                        } else {
                            cx_up_out.emit("scrubEnd", json!({}));
                        }
                    } else if matches!(prev_mode, Some(DragMode::LoopIn | DragMode::LoopOut)) && loop_drag_up_out.get() == active_loop_range {
                        loop_drag_up_out.set(None);
                    }
                    if prev_mode.is_some() {
                        window.refresh();
                    }
                })
                .on_scroll(move |ev: &ScrollEvent, window, cx| {
                    let Some(bounds) = bounds_scroll.get() else {
                        return;
                    };
                    let delta = ev.delta.pixel_delta(px(24.0));
                    let dx = f32::from(delta.x);
                    let dy = f32::from(delta.y);
                    let cur_zoom = zoom_scroll.get().clamp(MIN_ZOOM, MAX_ZOOM);

                    if ev.modifiers.platform || ev.modifiers.alt {
                        if dy.abs() < 0.05 || duration <= 0.0 {
                            return;
                        }
                        cx.stop_propagation();
                        let (bx, shown, _, _) = Self::track_metrics(bounds, cur_zoom);
                        let cur_scroll = scroll_wheel.get();
                        let mx = f32::from(ev.position.x);
                        let anchor_t = Self::x_to_time(mx, bounds, cur_zoom, cur_scroll, duration);
                        let factor = ((dy as f64) * 0.008).exp().clamp(0.5, 2.0);
                        let next_zoom = (cur_zoom * factor).clamp(MIN_ZOOM, MAX_ZOOM);
                        let next_span = shown * (next_zoom as f32);
                        let next_max_scroll = (next_span - shown).max(0.0);
                        let cursor_in_track = (mx - bx - GUTTER_LEFT).clamp(0.0, shown);
                        let next_scroll = if next_zoom <= 1.001 {
                            0.0
                        } else {
                            (((anchor_t / duration) as f32) * next_span - cursor_in_track).clamp(0.0, next_max_scroll)
                        };
                        zoom_scroll.set(next_zoom);
                        scroll_wheel.set(next_scroll);
                        cx_scroll.emit("zoomChange", json!({ "zoom": next_zoom }));
                        window.refresh();
                    } else {
                        let (_, _, _, max_scroll) = Self::track_metrics(bounds, cur_zoom);
                        if max_scroll <= 0.0 {
                            return;
                        }
                        let pan_delta = if ev.modifiers.shift && dx.abs() < 0.01 { -dy } else { -dx };
                        if pan_delta.abs() < 0.05 {
                            return;
                        }
                        cx.stop_propagation();
                        let next = (scroll_wheel.get() + pan_delta).clamp(0.0, max_scroll);
                        scroll_wheel.set(next);
                        window.refresh();
                    }
                })
                .child(
                    canvas(
                        move |bounds, _window, _cx| {
                            bounds_prepaint.set(Some(bounds));
                            bounds
                        },
                        move |bounds, _, window, cx| {
                            let bx = f32::from(bounds.origin.x);
                            let by = f32::from(bounds.origin.y);
                            let bw = f32::from(bounds.size.width).max(1.0);
                            let bh = f32::from(bounds.size.height).max(1.0);

                            // Theme window background + 1px top hairline
                            window.paint_quad(fill(bounds, rgb(pal.window)));
                            window.paint_quad(fill(Bounds::new(point(px(bx), px(by)), size(px(bw), px(1.0))), pal.ink(0.08)));

                            let (_, _, span, max_scroll) = Self::track_metrics(bounds, zoom_val);
                            let scroll = scroll_paint.get().clamp(0.0, max_scroll);
                            let track_x0 = bx + GUTTER_LEFT - scroll;
                            let track_x1 = track_x0 + span;
                            let vis_left = bx + GUTTER_LEFT;
                            let vis_right = bx + bw;

                            let x_of = |t: f64| -> f32 {
                                if duration > 0.0 {
                                    track_x0 + ((t / duration).clamp(0.0, 1.0) as f32) * span
                                } else {
                                    track_x0
                                }
                            };
                            let play_x = x_of(current_time);

                            let (rows, n_rows) = scene_rows(&scenes);

                            let track_mask = Bounds::new(point(px(vis_left), px(by)), size(px((bw - GUTTER_LEFT).max(1.0)), px(bh)));

                            window.with_content_mask(Some(ContentMask { bounds: track_mask }), |window| {
                                if duration <= 0.0 {
                                    window.paint_quad(quad(
                                        Bounds::new(point(px(track_x0), px(by + PICTURE_Y)), size(px(span), px(PICTURE_H))),
                                        Corners::all(px(7.0)),
                                        pal.ink(0.035),
                                        px(0.0),
                                        transparent_black(),
                                        BorderStyle::Solid,
                                    ));
                                    return;
                                }

                                // 1. Ruler: baseline at 28.5, adaptive step ~100px, major 6.5px + 4 minor 3.25px
                                let ruler_base = by + RULER_BASE_Y;
                                window.paint_quad(fill(Bounds::new(point(px(track_x0), px(ruler_base)), size(px(span), px(0.75))), pal.ink(0.10)));

                                let step = ruler_step(duration, span as f64, 100.0);
                                let mut t = 0.0_f64;
                                while t <= duration + 1e-9 {
                                    let tx = x_of(t);
                                    if tx >= vis_left - 80.0 && tx <= vis_right + 80.0 {
                                        let label = format_ruler_label(t, step);
                                        let lw = measure_text(window, &label, 10.0, FontWeight::MEDIUM);
                                        let lx = if t <= 1e-9 {
                                            tx
                                        } else if tx > track_x1 - 24.0 {
                                            tx - lw
                                        } else {
                                            tx - lw * 0.5
                                        };
                                        paint_text(
                                            window,
                                            cx,
                                            &label,
                                            point(px(lx), px(by + LABEL_Y - 6.0)),
                                            10.0,
                                            FontWeight::MEDIUM,
                                            hsla_rgb(pal.tertiary, 1.0),
                                        );
                                    }
                                    for k in 0..5 {
                                        let at = t + step * (k as f64) / 5.0;
                                        if at > duration + 1e-9 {
                                            break;
                                        }
                                        let ax = x_of(at);
                                        if ax < vis_left - 4.0 || ax > vis_right + 4.0 {
                                            continue;
                                        }
                                        let h = if k == 0 { 6.5 } else { 3.25 };
                                        window.paint_quad(fill(
                                            Bounds::new(point(px(ax - 0.5), px(ruler_base - h)), size(px(1.0), px(h))),
                                            pal.ink(if k == 0 { 0.34 } else { 0.14 }),
                                        ));
                                    }
                                    t += step;
                                }

                                // 2. AI looks row (marks = 32.0)
                                let followed_id = looks.iter().rev().find(|l| !l.failed).map(|l| l.id);
                                for look in &looks {
                                    let latest = Some(look.id) == followed_id;
                                    let ax = x_of(look.at);
                                    if let Some(to) = look.to {
                                        let bx_to = x_of(to);
                                        let w = (bx_to - ax).max(2.0);
                                        window.paint_quad(quad(
                                            Bounds::new(point(px(ax), px(by + MARKS_Y - 1.0)), size(px(w), px(2.0))),
                                            Corners::all(px(1.0)),
                                            if latest { hsla_rgb(pal.accent, 0.60) } else { pal.ink(0.18) },
                                            px(0.0),
                                            transparent_black(),
                                            BorderStyle::Solid,
                                        ));
                                    }
                                    let r = if latest { 3.5 } else { 2.5 };
                                    let dot_color = if look.failed {
                                        hsla_rgb(pal.danger, 1.0)
                                    } else if latest {
                                        hsla_rgb(pal.accent, 1.0)
                                    } else {
                                        hsla_rgb(pal.secondary, 1.0)
                                    };
                                    window.paint_quad(quad(
                                        Bounds::new(point(px(ax - r), px(by + MARKS_Y - r)), size(px(2.0 * r), px(2.0 * r))),
                                        Corners::all(px(r)),
                                        dot_color,
                                        px(0.0),
                                        transparent_black(),
                                        BorderStyle::Solid,
                                    ));
                                }

                                // 3. Problems row (problems = 40.0): 6x6 rounded squares
                                for prob in &problems {
                                    let px_p = x_of(prob.at);
                                    if px_p < vis_left - 8.0 || px_p > vis_right + 8.0 {
                                        continue;
                                    }
                                    let p_color = if prob.is_error {
                                        hsla_rgb(pal.danger, 1.0)
                                    } else {
                                        hsla_rgb(pal.accent, 1.0)
                                    };
                                    window.paint_quad(quad(
                                        Bounds::new(point(px(px_p - 3.0), px(by + PROBLEMS_Y)), size(px(6.0), px(6.0))),
                                        Corners::all(px(1.0)),
                                        p_color,
                                        px(0.0),
                                        transparent_black(),
                                        BorderStyle::Solid,
                                    ));
                                }

                                // 4. Picture filmstrip (picture = 52.0, height = 44.0)
                                let pic_bounds = Bounds::new(point(px(track_x0), px(by + PICTURE_Y)), size(px(span), px(PICTURE_H)));
                                window.paint_quad(quad(
                                    pic_bounds,
                                    Corners::all(px(7.0)),
                                    pal.ink(0.04),
                                    px(0.0),
                                    transparent_black(),
                                    BorderStyle::Solid,
                                ));
                                if !strip_tiles.is_empty() {
                                    let tile_w = (PICTURE_H * aspect_ratio).max(12.0);
                                    let spans: Vec<(f64, f64)> = if scenes.is_empty() {
                                        vec![(0.0, duration)]
                                    } else {
                                        scenes.iter().map(|s| (s.start, s.end())).collect()
                                    };
                                    let pic_clip = track_mask.intersect(&pic_bounds);
                                    window.with_content_mask(Some(ContentMask { bounds: pic_clip }), |window| {
                                        for (k, (s_start, s_end)) in spans.iter().enumerate() {
                                            let a = x_of(*s_start);
                                            let b = x_of(*s_end);
                                            if b <= a || b < vis_left - tile_w || a > vis_right + tile_w {
                                                continue;
                                            }
                                            let scene_clip = pic_clip.intersect(&Bounds::new(point(px(a), px(by + PICTURE_Y)), size(px(b - a), px(PICTURE_H))));
                                            window.with_content_mask(Some(ContentMask { bounds: scene_clip }), |window| {
                                                let mut edge = a;
                                                while edge < b {
                                                    let next_edge = edge + tile_w;
                                                    if next_edge >= vis_left && edge <= vis_right {
                                                        let mid_x = (edge + next_edge.min(b)) * 0.5;
                                                        let middle = s_start + (((mid_x - a) / (b - a).max(1.0)) as f64) * (s_end - s_start);
                                                        let tile_rect = Bounds::new(point(px(edge), px(by + PICTURE_Y)), size(px(tile_w), px(PICTURE_H)));
                                                        if let Some(best) = strip_tiles
                                                            .iter()
                                                            .min_by(|t1, t2| (t1.time - middle).abs().total_cmp(&(t2.time - middle).abs()))
                                                        {
                                                            let tl = if (edge - track_x0).abs() < 1.0 { px(7.0) } else { px(0.0) };
                                                            let tr = if next_edge >= track_x1 - 1.0 { px(7.0) } else { px(0.0) };
                                                            let _ = window.paint_image(
                                                                tile_rect,
                                                                tile_rect,
                                                                Corners {
                                                                    top_left: tl,
                                                                    bottom_left: tl,
                                                                    top_right: tr,
                                                                    bottom_right: tr,
                                                                },
                                                                best.image.clone(),
                                                                0,
                                                                false,
                                                            );
                                                        }
                                                    }
                                                    edge = next_edge;
                                                }
                                            });
                                            if k > 0 {
                                                window.paint_quad(fill(
                                                    Bounds::new(point(px(a - 1.0), px(by + PICTURE_Y)), size(px(2.0), px(PICTURE_H))),
                                                    rgb(pal.window),
                                                ));
                                            }
                                        }
                                        // Dim unplayed portion right of playhead
                                        let dim_x0 = play_x.max(track_x0);
                                        if dim_x0 < track_x1 {
                                            window.paint_quad(fill(
                                                Bounds::new(point(px(dim_x0), px(by + PICTURE_Y)), size(px(track_x1 - dim_x0), px(PICTURE_H))),
                                                if pal.dark { black(0.45) } else { hsla_rgb(0xfcfcfb, 0.42) },
                                            ));
                                        }
                                    });
                                }
                                window.paint_quad(quad(
                                    pic_bounds,
                                    Corners::all(px(7.0)),
                                    transparent_black(),
                                    px(1.0),
                                    pal.ink(0.10),
                                    BorderStyle::Solid,
                                ));

                                // 5. Scenes lane (scenes = 104.0, height = 20.0)
                                for (k, scene) in scenes.iter().enumerate() {
                                    let a = x_of(scene.start);
                                    let b = x_of(scene.end());
                                    if b < vis_left - 4.0 || a > vis_right + 4.0 {
                                        continue;
                                    }
                                    let (bx_s, by_s, bw_s, bh_s) = if n_rows == 1 {
                                        let inset_l = if k == 0 { 0.0 } else { 1.0 };
                                        let inset_total = if k == 0 { 1.0 } else { 2.0 };
                                        (a + inset_l, by + SCENES_Y, (b - a - inset_total).max(1.0), SCENES_H)
                                    } else {
                                        let h = SCENES_H / (n_rows as f32);
                                        (a + 1.0, by + SCENES_Y + (rows[k] as f32) * h, (b - a - 2.0).max(1.0), (h - 1.0).max(1.0))
                                    };
                                    let shown_scene = current_time >= scene.start && (current_time < scene.end() || k == scenes.len() - 1);
                                    let radius = if n_rows == 1 { 5.0 } else { 3.0 };
                                    let block = Bounds::new(point(px(bx_s), px(by_s)), size(px(bw_s), px(bh_s)));
                                    window.paint_quad(quad(
                                        block,
                                        Corners::all(px(radius)),
                                        if shown_scene {
                                            hsla_rgb(pal.accent, if pal.dark { 0.18 } else { 0.12 })
                                        } else {
                                            pal.ink(0.045)
                                        },
                                        px(1.0),
                                        if shown_scene { hsla_rgb(pal.accent, 0.45) } else { pal.ink(0.10) },
                                        BorderStyle::Solid,
                                    ));
                                    if bw_s >= 6.0 {
                                        window.paint_quad(quad(
                                            Bounds::new(point(px(bx_s), px(by_s)), size(px(2.5), px(bh_s))),
                                            Corners {
                                                top_left: px(radius),
                                                bottom_left: px(radius),
                                                top_right: px(0.0),
                                                bottom_right: px(0.0),
                                            },
                                            if shown_scene { hsla_rgb(pal.accent, 1.0) } else { pal.ink(0.22) },
                                            px(0.0),
                                            transparent_black(),
                                            BorderStyle::Solid,
                                        ));
                                        if bw_s >= 28.0 && !scene.name.is_empty() {
                                            let label_clip =
                                                track_mask.intersect(&Bounds::new(point(px(bx_s + 7.0), px(by_s)), size(px((bw_s - 12.0).max(0.0)), px(bh_s))));
                                            let font_sz = if n_rows == 1 { 10.5 } else { 8.0 };
                                            let text_y = by_s + (bh_s - font_sz - 2.0) * 0.5;
                                            window.with_content_mask(Some(ContentMask { bounds: label_clip }), |window| {
                                                paint_text(
                                                    window,
                                                    cx,
                                                    &scene.name,
                                                    point(px(bx_s + 7.0), px(text_y)),
                                                    font_sz,
                                                    FontWeight::MEDIUM,
                                                    hsla_rgb(if shown_scene { pal.text } else { pal.secondary }, 1.0),
                                                );
                                            });
                                        }
                                    }
                                }

                                // 6. Time events lane (events = 130.0, height = 16.0 or 4.0)
                                let ev_lane = Bounds::new(point(px(track_x0), px(by + layout.events_y)), size(px(span), px(layout.events_h)));
                                window.paint_quad(quad(
                                    ev_lane,
                                    Corners::all(px(5.0)),
                                    pal.ink(0.025),
                                    px(0.0),
                                    transparent_black(),
                                    BorderStyle::Solid,
                                ));
                                if has_events {
                                    for (i, ev) in time_events.iter().enumerate() {
                                        let ex = x_of(ev.t);
                                        if ex < vis_left - 120.0 || ex > vis_right + 16.0 {
                                            continue;
                                        }
                                        let passed = ev.t <= current_time;
                                        let ev_col = hsla_rgb(if passed { pal.secondary } else { pal.tertiary }, 1.0);
                                        window.paint_quad(quad(
                                            Bounds::new(
                                                point(px(ex - 1.0), px(by + layout.events_y + 3.0)),
                                                size(px(2.0), px((layout.events_h - 6.0).max(2.0))),
                                            ),
                                            Corners::all(px(1.0)),
                                            ev_col,
                                            px(0.0),
                                            transparent_black(),
                                            BorderStyle::Solid,
                                        ));
                                        let next_x = if i + 1 < time_events.len() { x_of(time_events[i + 1].t) } else { track_x1 };
                                        let tw = measure_text(window, &ev.name, 10.0, FontWeight::NORMAL);
                                        if ex + 5.0 + tw + 6.0 <= next_x {
                                            paint_text(
                                                window,
                                                cx,
                                                &ev.name,
                                                point(px(ex + 5.0), px(by + layout.events_y + 2.0)),
                                                10.0,
                                                FontWeight::NORMAL,
                                                ev_col,
                                            );
                                        }
                                    }
                                }

                                // 7. Three sound lanes (voice, music, effects)
                                for (k, (key, _name, hex_color)) in pal.sound_lanes().iter().enumerate() {
                                    let (lane_top_rel, lane_h) = layout.sounds[k];
                                    let lane_y = by + lane_top_rel;
                                    let lane_bounds = Bounds::new(point(px(track_x0), px(lane_y)), size(px(span), px(lane_h)));
                                    window.paint_quad(quad(
                                        lane_bounds,
                                        Corners::all(px(6.0)),
                                        pal.ink(0.03),
                                        px(0.0),
                                        transparent_black(),
                                        BorderStyle::Solid,
                                    ));

                                    let peaks = waves_by_layer.get(*key).filter(|v| !v.is_empty());

                                    let Some(peaks) = peaks else {
                                        if sound_mixing && lane_h > EMPTY_LANE_H {
                                            window.paint_quad(quad(
                                                lane_bounds,
                                                Corners::all(px(6.0)),
                                                transparent_black(),
                                                px(0.75),
                                                pal.ink(0.10),
                                                BorderStyle::Solid,
                                            ));
                                            window.paint_quad(fill(
                                                Bounds::new(
                                                    point(px(track_x0 + 1.0), px(lane_y + lane_h * 0.5 - 0.25)),
                                                    size(px((span - 2.0).max(0.0)), px(0.5)),
                                                ),
                                                pal.ink(0.08),
                                            ));
                                            let vis_start = (track_x0 + 3.0).max(vis_left - 12.0);
                                            let vis_end = (track_x1 - 3.0).min(vis_right + 12.0);
                                            let step_px = 5.0_f32;
                                            let max_half = (lane_h - 10.0) * 0.5;
                                            let start_i = ((vis_start - (track_x0 + 3.0)) / step_px).floor().max(0.0);
                                            let mut bx_bar = track_x0 + 3.0 + start_i * step_px;
                                            while bx_bar < vis_end {
                                                let norm = (bx_bar - track_x0) / span.max(1.0);
                                                let seed = norm * 37.0 + (k as f32) * 2.3;
                                                let amp = 0.24 + 0.52 * (0.5 + 0.5 * seed.sin() * (seed * 0.43 + 1.1).cos());
                                                let h = (amp * max_half * 2.0).max(3.0);
                                                window.paint_quad(quad(
                                                    Bounds::new(point(px(bx_bar), px(lane_y + (lane_h - h) * 0.5)), size(px(2.0), px(h))),
                                                    Corners::all(px(1.0)),
                                                    pal.ink(0.09),
                                                    px(0.0),
                                                    transparent_black(),
                                                    BorderStyle::Solid,
                                                ));
                                                bx_bar += step_px;
                                            }
                                        }
                                        continue;
                                    };

                                    window.paint_quad(quad(
                                        lane_bounds,
                                        Corners::all(px(6.0)),
                                        transparent_black(),
                                        px(0.75),
                                        pal.ink(0.10),
                                        BorderStyle::Solid,
                                    ));
                                    window.paint_quad(fill(
                                        Bounds::new(
                                            point(px(track_x0 + 1.0), px(lane_y + lane_h * 0.5 - 0.25)),
                                            size(px((span - 2.0).max(0.0)), px(0.5)),
                                        ),
                                        pal.ink(if muted { 0.05 } else { 0.10 }),
                                    ));

                                    let vis_x0 = track_x0.max(vis_left);
                                    let vis_x1 = track_x1.min(vis_right);
                                    if let Some((wave_fill, wave_stroke)) =
                                        build_waveform_path(peaks, track_x0, span, vis_x0, vis_x1, lane_y + 4.0, (lane_h - 8.0).max(2.0))
                                    {
                                        let played_w = (play_x - vis_x0).max(0.0);
                                        if played_w > 0.5 {
                                            let played_clip = track_mask.intersect(&Bounds::new(point(px(vis_x0), px(lane_y)), size(px(played_w), px(lane_h))));
                                            window.with_content_mask(Some(ContentMask { bounds: played_clip }), |window| {
                                                window.paint_path(wave_fill.clone(), hsla_rgb(*hex_color, if muted { 0.32 } else { 0.82 }));
                                                window.paint_path(wave_stroke, hsla_rgb(*hex_color, if muted { 0.42 } else { 0.95 }));
                                            });
                                        }
                                        let ahead_x0 = play_x.max(vis_x0);
                                        let ahead_w = (vis_x1 - ahead_x0).max(0.0);
                                        if ahead_w > 0.5 {
                                            let ahead_clip = track_mask.intersect(&Bounds::new(point(px(ahead_x0), px(lane_y)), size(px(ahead_w), px(lane_h))));
                                            window.with_content_mask(Some(ContentMask { bounds: ahead_clip }), |window| {
                                                window.paint_path(wave_fill, pal.ink(if muted { 0.08 } else { 0.18 }));
                                            });
                                        }
                                    }
                                }

                                // 8. Work-area loop range: translucent wash + ruler bracket + 6x13.5 In/Out handles
                                if let Some((ls, le)) = active_loop_range {
                                    let in_t = (ls as f64) / (fps as f64);
                                    let out_t = (((le + 1) as f64) / (fps as f64)).min(duration);
                                    let in_x = x_of(in_t);
                                    let out_x = x_of(out_t);
                                    let span_w = (out_x - in_x).max(2.0);
                                    let tint_hex = if loop_enabled { pal.accent } else { pal.secondary };
                                    window.paint_quad(fill(
                                        Bounds::new(point(px(in_x), px(by + PICTURE_Y)), size(px(span_w), px((layout.bottom - PICTURE_Y).max(0.0)))),
                                        hsla_rgb(tint_hex, if loop_enabled { 0.075 } else { 0.03 }),
                                    ));
                                    window.paint_quad(quad(
                                        Bounds::new(point(px(in_x), px(by + TICK_Y - 3.0)), size(px(span_w), px(9.5))),
                                        Corners::all(px(3.0)),
                                        hsla_rgb(tint_hex, if loop_enabled { 0.22 } else { 0.12 }),
                                        px(1.0),
                                        hsla_rgb(tint_hex, if loop_enabled { 0.72 } else { 0.38 }),
                                        BorderStyle::Solid,
                                    ));
                                    if span_w > 4.0 {
                                        window.paint_quad(fill(
                                            Bounds::new(point(px(in_x + 2.0), px(by + TICK_Y - 3.0)), size(px(span_w - 4.0), px(2.0))),
                                            hsla_rgb(tint_hex, if loop_enabled { 0.92 } else { 0.45 }),
                                        ));
                                    }
                                    for hx in [in_x, out_x] {
                                        window.paint_quad(quad(
                                            Bounds::new(point(px(hx - 3.0), px(by + TICK_Y - 5.0)), size(px(6.0), px(13.5))),
                                            Corners::all(px(2.5)),
                                            hsla_rgb(tint_hex, if loop_enabled { 0.95 } else { 0.55 }),
                                            px(0.75),
                                            pal.shadow(0.35),
                                            BorderStyle::Solid,
                                        ));
                                        window.paint_quad(fill(
                                            Bounds::new(point(px(hx - 0.5), px(by + TICK_Y - 2.0)), size(px(1.0), px(7.5))),
                                            pal.shadow(0.45),
                                        ));
                                    }
                                }

                                // 9. Magnetic snap guide line
                                if let Some(snapped_t) = snap_paint.get() {
                                    let sx = x_of(snapped_t);
                                    let guide_h = (layout.bottom - TICK_Y).max(0.0);
                                    window.paint_quad(fill(
                                        Bounds::new(point(px(sx - 2.0), px(by + TICK_Y)), size(px(4.0), px(guide_h))),
                                        hsla_rgb(pal.accent, 0.24),
                                    ));
                                    window.paint_quad(fill(
                                        Bounds::new(point(px(sx - 0.5), px(by + TICK_Y)), size(px(1.0), px(guide_h))),
                                        hsla_rgb(pal.text, 0.92),
                                    ));
                                }

                                // 10. Hover ghost vertical line (only over the track, never inside the gutter)
                                if let Some((hx, _)) = hover_paint.get()
                                    && hx >= vis_left
                                    && hx <= vis_right - MARGIN_RIGHT + 4.0
                                {
                                    window.paint_quad(fill(
                                        Bounds::new(point(px(hx - 0.5), px(by + TICK_Y)), size(px(1.0), px((layout.bottom - TICK_Y).max(0.0)))),
                                        pal.ink(0.28),
                                    ));
                                }
                            });

                            // 11. Sticky left gutter (x = bx .. bx + 48) + vertical hairline + fade
                            window.paint_quad(fill(
                                Bounds::new(point(px(bx), px(by + 1.0)), size(px(GUTTER_LEFT), px((bh - 1.0).max(0.0)))),
                                rgb(pal.window),
                            ));
                            window.paint_quad(fill(
                                Bounds::new(point(px(bx + GUTTER_LEFT - 1.0), px(by + 1.0)), size(px(1.0), px((bh - 1.0).max(0.0)))),
                                pal.ink(0.09),
                            ));
                            window.paint_quad(fill(
                                Bounds::new(point(px(bx + GUTTER_LEFT), px(by + 1.0)), size(px(10.0), px((bh - 1.0).max(0.0)))),
                                linear_gradient(
                                    90.0,
                                    linear_color_stop(hsla_rgb(pal.window, 0.65), 0.0),
                                    linear_color_stop(hsla_rgb(pal.window, 0.0), 1.0),
                                ),
                            ));

                            let gutter_rows: [(GutterGlyph, &str, f32, f32, Hsla); 6] = [
                                (
                                    GutterGlyph::Film,
                                    "Picture",
                                    PICTURE_Y,
                                    PICTURE_H,
                                    hsla_rgb(if !strip_tiles.is_empty() { pal.secondary } else { pal.tertiary }, 1.0),
                                ),
                                (
                                    GutterGlyph::Clapperboard,
                                    "Scenes",
                                    SCENES_Y,
                                    SCENES_H,
                                    hsla_rgb(if !scenes.is_empty() { pal.secondary } else { pal.tertiary }, 1.0),
                                ),
                                (
                                    GutterGlyph::Flag,
                                    "Time events",
                                    layout.events_y,
                                    layout.events_h,
                                    hsla_rgb(if has_events { pal.secondary } else { pal.tertiary }, 1.0),
                                ),
                                (
                                    GutterGlyph::Microphone,
                                    "Voice",
                                    layout.sounds[0].0,
                                    layout.sounds[0].1,
                                    if waves_by_layer.get("voice").is_some_and(|v| !v.is_empty()) {
                                        hsla_rgb(pal.voice, if muted { 0.32 } else { 0.85 })
                                    } else {
                                        hsla_rgb(pal.tertiary, 1.0)
                                    },
                                ),
                                (
                                    GutterGlyph::MusicNote,
                                    "Music",
                                    layout.sounds[1].0,
                                    layout.sounds[1].1,
                                    if waves_by_layer.get("music").is_some_and(|v| !v.is_empty()) {
                                        hsla_rgb(pal.music, if muted { 0.32 } else { 0.85 })
                                    } else {
                                        hsla_rgb(pal.tertiary, 1.0)
                                    },
                                ),
                                (
                                    GutterGlyph::Flash,
                                    "Effects",
                                    layout.sounds[2].0,
                                    layout.sounds[2].1,
                                    if waves_by_layer.get("effects").is_some_and(|v| !v.is_empty()) {
                                        hsla_rgb(pal.effects, if muted { 0.32 } else { 0.85 })
                                    } else {
                                        hsla_rgb(pal.tertiary, 1.0)
                                    },
                                ),
                            ];

                            for (glyph, _name, top_rel, h, color) in &gutter_rows {
                                if *h > EMPTY_LANE_H {
                                    paint_gutter_glyph(window, *glyph, bx + (GUTTER_LEFT - 2.0) * 0.5, by + *top_rel + *h * 0.5, *color);
                                }
                            }

                            // 12. Tapered accent playhead scrubber cap + 1.5px needle
                            if duration > 0.0 && play_x >= vis_left - 1.0 && play_x <= vis_right + 6.0 {
                                let needle_h = (layout.bottom - TICK_Y - 2.0).max(0.0);
                                let halo_h = (layout.bottom - TICK_Y - 4.0).max(0.0);
                                window.paint_quad(fill(
                                    Bounds::new(point(px(play_x - 1.5), px(by + TICK_Y + 4.0)), size(px(3.0), px(halo_h))),
                                    pal.shadow(0.35),
                                ));
                                window.paint_quad(fill(
                                    Bounds::new(point(px(play_x - 0.75), px(by + TICK_Y + 2.0)), size(px(1.5), px(needle_h))),
                                    hsla_rgb(pal.accent, 1.0),
                                ));

                                let cap_top = by + TICK_Y - 6.0;
                                let cap_mid = by + TICK_Y + 2.5;
                                let cap_tip = by + TICK_Y + 7.5;
                                let mut cap = PathBuilder::fill();
                                cap.move_to(point(px(play_x - 5.0), px(cap_top + 2.0)));
                                cap.curve_to(point(px(play_x - 3.0), px(cap_top)), point(px(play_x - 5.0), px(cap_top)));
                                cap.line_to(point(px(play_x + 3.0), px(cap_top)));
                                cap.curve_to(point(px(play_x + 5.0), px(cap_top + 2.0)), point(px(play_x + 5.0), px(cap_top)));
                                cap.line_to(point(px(play_x + 5.0), px(cap_mid)));
                                cap.line_to(point(px(play_x), px(cap_tip)));
                                cap.line_to(point(px(play_x - 5.0), px(cap_mid)));
                                cap.close();
                                if let Ok(path) = cap.build() {
                                    window.paint_path(path, hsla_rgb(pal.accent, 1.0));
                                }

                                let mut cap_stroke = PathBuilder::stroke(px(0.75));
                                cap_stroke.move_to(point(px(play_x - 5.0), px(cap_top + 2.0)));
                                cap_stroke.curve_to(point(px(play_x - 3.0), px(cap_top)), point(px(play_x - 5.0), px(cap_top)));
                                cap_stroke.line_to(point(px(play_x + 3.0), px(cap_top)));
                                cap_stroke.curve_to(point(px(play_x + 5.0), px(cap_top + 2.0)), point(px(play_x + 5.0), px(cap_top)));
                                cap_stroke.line_to(point(px(play_x + 5.0), px(cap_mid)));
                                cap_stroke.line_to(point(px(play_x), px(cap_tip)));
                                cap_stroke.line_to(point(px(play_x - 5.0), px(cap_mid)));
                                cap_stroke.close();
                                if let Ok(path) = cap_stroke.build() {
                                    window.paint_path(path, pal.shadow(0.35));
                                }
                            }

                            // 13. Floating hover tooltip pill (gutter lane name or track time/item)
                            if let Some((hx, hy)) = hover_paint.get() {
                                let local_y = hy - by;
                                let tooltip_spec: Option<(String, f32, f32, bool)> = if hx >= bx && hx < vis_left {
                                    gutter_lane_at(&layout, local_y).map(|(name, mid_y)| (name.to_owned(), vis_left + 6.0, by + mid_y, true))
                                } else if duration > 0.0 && hx >= vis_left && hx <= vis_right - MARGIN_RIGHT + 4.0 {
                                    let ht = Self::x_to_time(hx, bounds, zoom_val, scroll, duration);
                                    let hframe = ((ht * (fps as f64)).round() as i64).clamp(0, max_idx);
                                    let mut what = format!("{} · f{}", format_clock(ht), hframe);
                                    if local_y < PICTURE_Y
                                        && let Some(near) = looks
                                            .iter()
                                            .min_by(|a, b| (x_of(a.at) - hx).abs().total_cmp(&(x_of(b.at) - hx).abs()))
                                            .filter(|l| (x_of(l.at) - hx).abs() < 6.0)
                                    {
                                        let tool = if near.tool.is_empty() { "look" } else { near.tool.as_str() };
                                        if let Some(to) = near.to {
                                            what = format!("{tool}  {} – {}", format_clock(near.at), format_clock(to));
                                        } else {
                                            what = format!("{tool}  {}", format_clock(near.at));
                                        }
                                    } else if has_events
                                        && local_y >= layout.events_y - 3.0
                                        && local_y <= layout.events_y + layout.events_h + 3.0
                                        && let Some(near) = time_events
                                            .iter()
                                            .min_by(|a, b| (x_of(a.t) - hx).abs().total_cmp(&(x_of(b.t) - hx).abs()))
                                            .filter(|e| (x_of(e.t) - hx).abs() < 6.0)
                                    {
                                        what = format!("{}  {}", near.name, format_clock(near.t));
                                    } else if (SCENES_Y..=SCENES_Y + SCENES_H).contains(&local_y)
                                        && let Some(scene) = scene_at(&scenes, &rows, n_rows, ht, local_y)
                                    {
                                        what = format!("{}  {} – {}", scene.name, format_clock(scene.start), format_clock(scene.end()));
                                    }
                                    Some((what, hx, by + LABEL_Y, false))
                                } else {
                                    None
                                };

                                if let Some((text, anchor_x, cy_tip, left_aligned)) = tooltip_spec {
                                    let tw = measure_text(window, &text, 10.5, FontWeight::MEDIUM);
                                    let pill_w = tw + 16.0;
                                    let pill_h = 19.0;
                                    let min_x = vis_left + 4.0;
                                    let max_x = (vis_right - 4.0 - pill_w).max(min_x);
                                    let raw_x = if left_aligned { anchor_x } else { anchor_x - pill_w * 0.5 };
                                    let px_pill = raw_x.clamp(min_x, max_x);
                                    let max_y = (by + bh - pill_h - 1.5).max(by + 1.5);
                                    let py_pill = (cy_tip - pill_h * 0.5).clamp(by + 1.5, max_y);
                                    let box_bounds = Bounds::new(point(px(px_pill), px(py_pill)), size(px(pill_w), px(pill_h)));
                                    window.paint_drop_shadows(
                                        box_bounds,
                                        Corners::all(px(5.0)),
                                        &[BoxShadow::new(px(0.0), px(2.0), pal.shadow(0.35)).blur_radius(px(6.0))],
                                    );
                                    window.paint_quad(quad(
                                        box_bounds,
                                        Corners::all(px(5.0)),
                                        rgb(pal.floating),
                                        px(1.0),
                                        pal.ink(0.14),
                                        BorderStyle::Solid,
                                    ));
                                    paint_text(
                                        window,
                                        cx,
                                        &text,
                                        point(px(px_pill + 8.0), px(py_pill + 3.0)),
                                        10.5,
                                        FontWeight::MEDIUM,
                                        hsla_rgb(pal.text, 1.0),
                                    );
                                }
                            }
                        },
                    )
                    .size_full(),
                )
                .children(show_fit_pill.then(move || {
                    div()
                        .id("dolly-timeline-zoom-fit")
                        .absolute()
                        .right(px(10.0))
                        .bottom(px(8.0))
                        .cursor_pointer()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(5.0))
                        .px(px(8.0))
                        .py(px(3.0))
                        .rounded(px(999.0))
                        .bg(rgb(pal.floating))
                        .border_1()
                        .border_color(pal.ink(0.14))
                        .shadow(vec![BoxShadow::new(px(0.0), px(2.0), pal.shadow(0.35)).blur_radius(px(6.0))])
                        .on_mouse_down(MouseButton::Left, move |_ev: &MouseDownEvent, window, cx| {
                            cx.stop_propagation();
                            zoom_fit.set(1.0);
                            scroll_fit.set(0.0);
                            cx_fit.emit("zoomChange", json!({ "zoom": 1.0 }));
                            window.refresh();
                        })
                        .child(
                            div()
                                .text_size(px(10.5))
                                .font_weight(FontWeight::SEMIBOLD)
                                .text_color(rgb(pal.text))
                                .child(fit_label),
                        )
                        .child(
                            div()
                                .text_size(px(10.5))
                                .font_weight(FontWeight::MEDIUM)
                                .text_color(rgb(pal.accent))
                                .child("Fit"),
                        )
                }))
                .into_any_element(),
        )
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, window: &mut Window, _cx: &mut gpui::App) {
        let mut changed = false;
        match name {
            "frame" => {
                let next = value.and_then(Value::as_i64).unwrap_or(0);
                if self.frame != next {
                    self.frame = next;
                    changed = true;
                }
            }
            "totalFrames" => {
                let next = value.and_then(Value::as_i64).unwrap_or(60);
                if self.total_frames != next {
                    self.total_frames = next;
                    if self.drag_mode.get().is_none() {
                        self.loop_drag_range.set(None);
                    }
                    changed = true;
                }
            }
            "fps" => {
                let next = value.and_then(Value::as_i64).unwrap_or(60);
                if self.fps != next {
                    self.fps = next;
                    changed = true;
                }
            }
            "playing" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.playing != next {
                    self.playing = next;
                    changed = true;
                }
            }
            "muted" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.muted != next {
                    self.muted = next;
                    changed = true;
                }
            }
            "loopEnabled" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.loop_enabled != next {
                    self.loop_enabled = next;
                    changed = true;
                }
            }
            "loopStart" => {
                let next = value.and_then(Value::as_i64);
                if self.loop_start != next {
                    self.loop_start = next;
                    if self.drag_mode.get().is_none() {
                        self.loop_drag_range.set(None);
                    }
                    changed = true;
                }
            }
            "loopEnd" => {
                let next = value.and_then(Value::as_i64);
                if self.loop_end != next {
                    self.loop_end = next;
                    if self.drag_mode.get().is_none() {
                        self.loop_drag_range.set(None);
                    }
                    changed = true;
                }
            }
            "soundMixing" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.sound_mixing != next {
                    self.sound_mixing = next;
                    changed = true;
                }
            }
            "dark" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.dark != next {
                    self.dark = next;
                    changed = true;
                }
            }
            "zoom" => {
                let next = value.and_then(Value::as_f64).filter(|v| v.is_finite()).unwrap_or(1.0).clamp(MIN_ZOOM, MAX_ZOOM);
                if (self.zoom.get() - next).abs() > 1e-6 {
                    self.zoom.set(next);
                    if next <= 1.001 {
                        self.scroll_offset.set(0.0);
                    } else if let Some(bounds) = self.last_bounds.get() {
                        let (_, _, _, max_scroll) = Self::track_metrics(bounds, next);
                        self.scroll_offset.set(self.scroll_offset.get().clamp(0.0, max_scroll));
                    }
                    changed = true;
                }
            }
            _ => {}
        }
        if changed {
            window.refresh();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn combine_wave_peaks_prefers_master_and_normalizes_layers() {
        let mut map = HashMap::new();
        map.insert("sfx".into(), vec![0.2, 1.5, 0.5]);
        map.insert("music".into(), vec![0.8, 0.4, 0.1]);
        let combined = combine_wave_peaks(&map);
        assert_eq!(combined.len(), 3);
        assert!((combined[0] - (0.8 / 1.5)).abs() < 1e-5);
        assert!((combined[1] - 1.0).abs() < 1e-5);

        map.insert("master".into(), vec![0.1, 0.9, 0.3]);
        let master = combine_wave_peaks(&map);
        assert_eq!(master, vec![0.1, 0.9, 0.3]);
    }

    #[test]
    fn db_level_maps_silence_to_zero_and_unity_to_one() {
        assert!((db_level(0.0) - 0.0).abs() < 1e-5);
        assert!((db_level(0.001) - 0.0).abs() < 1e-5);
        assert!((db_level(1.0) - 1.0).abs() < 1e-5);
        let mid = db_level(0.1); // -20 dB => 28/48 ≈ 0.5833
        assert!((mid - (28.0 / 48.0)).abs() < 1e-3);
    }

    #[test]
    fn timeline_layout_collapses_empty_lanes_to_4px_hairlines() {
        let empty = TimelineLayout::compute(false, [false, false, false]);
        assert_eq!(empty.events_y, 130.0);
        assert_eq!(empty.events_h, 4.0);
        assert_eq!(empty.sounds[0].1, 4.0);
        assert_eq!(empty.sounds[1].1, 4.0);
        assert_eq!(empty.sounds[2].1, 4.0);

        let full = TimelineLayout::compute(true, [true, false, true]);
        assert_eq!(full.events_h, 16.0);
        assert_eq!(full.sounds[0], (152.0, 40.0));
        assert_eq!(full.sounds[1], (198.0, 4.0));
        assert_eq!(full.sounds[2], (208.0, 40.0));
        assert_eq!(full.bottom, 248.0);
        assert_eq!(full.total_height(), 256.0);
    }

    #[test]
    fn scene_rows_packs_non_overlapping_into_one_row_and_overlapping_into_multiple() {
        let sequential = vec![
            SceneBand {
                name: "a".into(),
                start: 0.0,
                duration: 2.0,
            },
            SceneBand {
                name: "b".into(),
                start: 2.0,
                duration: 3.0,
            },
        ];
        assert_eq!(scene_rows(&sequential), (vec![0, 0], 1));

        let overlapping = vec![
            SceneBand {
                name: "a".into(),
                start: 0.0,
                duration: 3.0,
            },
            SceneBand {
                name: "b".into(),
                start: 1.0,
                duration: 2.0,
            },
            SceneBand {
                name: "c".into(),
                start: 3.0,
                duration: 2.0,
            },
        ];
        assert_eq!(scene_rows(&overlapping), (vec![0, 1, 0], 2));
    }

    #[test]
    fn snap_time_pt_snaps_within_6pt_and_respects_command_bypass() {
        let scenes = vec![SceneBand {
            name: "intro".into(),
            start: 0.0,
            duration: 2.0,
        }];
        let events = vec![TimeEventCue { name: "beat".into(), t: 3.5 }];
        let looks = vec![TimelineLook {
            id: 1,
            tool: "still".into(),
            at: 5.0,
            to: Some(6.0),
            failed: false,
        }];
        let targets = collect_snap_targets(&scenes, &events, &looks, 10.0);
        // 10s over 1000px => 100px/sec => 6pt = 0.06s
        assert_eq!(snap_time_pt(2.04, &targets, 10.0, 1000.0, 6.0, false), Some(2.0));
        assert_eq!(snap_time_pt(3.55, &targets, 10.0, 1000.0, 6.0, false), Some(3.5));
        assert_eq!(snap_time_pt(5.98, &targets, 10.0, 1000.0, 6.0, false), Some(6.0));
        // Outside 6pt threshold
        assert_eq!(snap_time_pt(2.10, &targets, 10.0, 1000.0, 6.0, false), None);
        // Bypassed when Command held
        assert_eq!(snap_time_pt(2.04, &targets, 10.0, 1000.0, 6.0, true), None);
    }

    #[test]
    fn ruler_step_and_clock_formatting_match_studio() {
        assert_eq!(ruler_step(10.0, 1000.0, 100.0), 1.0);
        assert_eq!(ruler_step(60.0, 1000.0, 100.0), 10.0);
        assert_eq!(ruler_step(2.0, 1000.0, 100.0), 0.25);
        assert_eq!(format_ruler_label(0.5, 0.25), "0.50s");
        assert_eq!(format_ruler_label(65.0, 5.0), "1:05");
        assert_eq!(format_clock(4.2), "00:04.20");
        assert_eq!(format_clock(125.05), "02:05.05");
    }

    #[test]
    fn gutter_lane_at_identifies_visible_lanes_and_skips_collapsed_hairlines() {
        let layout = TimelineLayout::compute(true, [true, false, true]);
        assert_eq!(gutter_lane_at(&layout, 60.0).map(|(n, _)| n), Some("Picture"));
        assert_eq!(gutter_lane_at(&layout, 110.0).map(|(n, _)| n), Some("Scenes"));
        assert_eq!(gutter_lane_at(&layout, 136.0).map(|(n, _)| n), Some("Time events"));
        assert_eq!(gutter_lane_at(&layout, 170.0).map(|(n, _)| n), Some("Voice"));
        // Music lane is collapsed to a 4px hairline at y=198..202 -> no icon/tooltip
        assert_eq!(gutter_lane_at(&layout, 200.0), None);
        assert_eq!(gutter_lane_at(&layout, 225.0).map(|(n, _)| n), Some("Effects"));
        // Ruler area has no gutter lane icon
        assert_eq!(gutter_lane_at(&layout, 20.0), None);
    }

    #[test]
    fn zoomed_time_x_round_trip_and_scroll_clamping() {
        let bounds = Bounds::new(point(px(0.0), px(0.0)), size(px(1068.0), px(256.0)));
        // shown = 1068 - 48 - 20 = 1000px; at zoom=4.0 span = 4000px, max_scroll = 3000px
        let (_, shown, span, max_scroll) = DollyTimeline::track_metrics(bounds, 4.0);
        assert!((shown - 1000.0).abs() < 0.01);
        assert!((span - 4000.0).abs() < 0.01);
        assert!((max_scroll - 3000.0).abs() < 0.01);

        let x = DollyTimeline::time_to_x(5.0, bounds, 4.0, 1500.0, 10.0);
        // 5/10 * 4000 = 2000 track px -> 48 + 2000 - 1500 = 548px
        assert!((x - 548.0).abs() < 0.01);
        let t = DollyTimeline::x_to_time(x, bounds, 4.0, 1500.0, 10.0);
        assert!((t - 5.0).abs() < 1e-4);
    }
}
