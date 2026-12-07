#![allow(dead_code, clippy::all, reason = "ported Dolly Studio playback engine")]

use std::{
    fs,
    path::{Path, PathBuf},
    process::{Command, Stdio},
    sync::{
        Arc,
        atomic::{AtomicBool, AtomicU64, Ordering},
    },
    time::{Duration, Instant},
};
use tokio::sync::Notify;
use v_core::sync::Mutex;

use super::{DollySurfaceError, PreviewAudioPlayer};
use gpui::RenderImage;
use image::RgbaImage;
use nsh_engine::HostChannel;
use serde::Serialize;
use serde_json::{Value, json};
use v_dolly::core::clock::{LoopRange, PlaybackClock, TimeEventCue};
use v_dolly::core::prefetch::{PrefetchBuffer, PrefetchPolicy};
use v_dolly::engine::{DollyEngine as DollyBackend, ProjectInfo};

use super::{
    media::{MiniWaveStore, load_poster_image, load_strip_tiles},
    timeline::{TimelineData, combine_wave_peaks},
    viewport::{OutlineNode, ViewportState, bgra_to_render_image},
};

const AUDIO_DRIFT_SYNC_INTERVAL: Duration = Duration::from_millis(250);
const FRAME_TICK_THROTTLE: Duration = Duration::from_millis(33);

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct FrameTickPayload {
    frame: i64,
    t: f64,
    draw_ms: f64,
    playing: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    prefetch_hits: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    prefetch_misses: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    cached_count: Option<usize>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct AudioReadyPayload {
    project: String,
    has_sound: bool,
    duration: f64,
    wave_count: usize,
    wave_layers: Vec<String>,
    error: Option<String>,
}

enum DollyHostEvent {
    FrameTick(FrameTickPayload),
    AudioReady(AudioReadyPayload),
    ProjectReloaded(Value),
}

impl DollyHostEvent {
    const fn wire_name(&self) -> &'static str {
        match self {
            Self::FrameTick(_) => "frame.tick",
            Self::AudioReady(_) => "audio.ready",
            Self::ProjectReloaded(_) => "project.reloaded",
        }
    }

    fn emit(self, host: &HostChannel) {
        let name = self.wire_name();
        let payload = match self {
            Self::FrameTick(p) => serde_json::to_value(p).unwrap_or(Value::Null),
            Self::AudioReady(p) => serde_json::to_value(p).unwrap_or(Value::Null),
            Self::ProjectReloaded(val) => val,
        };
        let _ = host.send(name, payload);
    }
}

struct EngineState {
    running: bool,
    project: Option<String>,
    width: u32,
    project_width: u32,
    fps_override: Option<u32>,
    params: Vec<String>,
    overrides: Vec<String>,
    scrubbing: bool,
    clock: PlaybackClock,
    prefetch: PrefetchBuffer<Arc<RenderImage>>,
    last_frame_size: (u32, u32),
    last_kind: String,
    audio_has_sound: bool,
    audio_duration: f64,
    open_seq: u64,
}

struct EngineInner {
    state: Mutex<EngineState>,
    prefetch_notify: Notify,
    pacer_notify: Notify,
    reload_in_flight: AtomicBool,
    seek_seq: AtomicU64,
    audio: Arc<dyn PreviewAudioPlayer>,
    backend: Arc<DollyBackend>,
    viewport: Arc<Mutex<ViewportState>>,
    timeline: Arc<Mutex<TimelineData>>,
    mini_waves: Arc<Mutex<MiniWaveStore>>,
    host: HostChannel,
}

/// Coordinates playback transport, lookahead BGRA prefetching, AVFoundation audio sync,
/// file watching, strip/poster loading, and Metal viewport/timeline/waveform updates.
pub struct PlaybackEngine {
    inner: Arc<EngineInner>,
}

impl PlaybackEngine {
    pub fn new(
        backend: Arc<DollyBackend>,
        viewport: Arc<Mutex<ViewportState>>,
        timeline: Arc<Mutex<TimelineData>>,
        mini_waves: Arc<Mutex<MiniWaveStore>>,
        audio: Arc<dyn PreviewAudioPlayer>,
        host: HostChannel,
    ) -> Self {
        let inner = Arc::new(EngineInner {
            state: Mutex::new(EngineState {
                running: true,
                project: None,
                width: 1920,
                project_width: 1920,
                fps_override: None,
                params: Vec::new(),
                overrides: Vec::new(),
                scrubbing: false,
                clock: PlaybackClock::new(60, 60),
                prefetch: PrefetchBuffer::new(),
                last_frame_size: (0, 0),
                last_kind: "scenes".into(),
                audio_has_sound: false,
                audio_duration: 0.0,
                open_seq: 0,
            }),
            prefetch_notify: Notify::new(),
            pacer_notify: Notify::new(),
            reload_in_flight: AtomicBool::new(false),
            seek_seq: AtomicU64::new(0),
            audio,
            backend,
            viewport,
            timeline,
            mini_waves,
            host,
        });

        let rt = v_core::rt::current_or_global_handle();
        for _ in 0..2 {
            let prefetch_inner = Arc::clone(&inner);
            rt.spawn(async move {
                prefetch_worker(prefetch_inner).await;
            });
        }

        let pacer_inner = Arc::clone(&inner);
        rt.spawn(async move {
            pacer_worker(pacer_inner).await;
        });

        Self { inner }
    }

    pub fn open_project_with_opts(
        &self,
        project: String,
        width: u32,
        at: Option<Value>,
        fps: Option<u32>,
        params: Vec<String>,
    ) -> Result<Value, DollySurfaceError> {
        open_project_impl(&self.inner, project, width, at, fps, params, false)
    }

    pub fn seek(&self, frame: i64, fetch_outline: bool) -> Result<Value, DollySurfaceError> {
        seek_impl(&self.inner, frame, fetch_outline)
    }

    pub fn seek_seconds(&self, at: f64, fetch_outline: bool) -> Result<Value, DollySurfaceError> {
        let frame = {
            let g = self.inner.state.lock();
            let max_f = (g.clock.total_frames - 1).max(0);
            ((at * (g.clock.fps.max(1) as f64)).round() as i64).clamp(0, max_f)
        };
        seek_impl(&self.inner, frame, fetch_outline)
    }

    pub fn set_width_and_seek(&self, width: u32, frame: Option<i64>, fetch_outline: bool) -> Result<Value, DollySurfaceError> {
        let target_frame = {
            let mut g = self.inner.state.lock();
            let clamped_w = width.clamp(160, 3840);
            if g.width != clamped_w {
                g.width = clamped_w;
                g.prefetch.invalidate();
            }
            frame.unwrap_or(g.clock.frame)
        };
        self.inner.prefetch_notify.notify_waiters();
        seek_impl(&self.inner, target_frame, fetch_outline)
    }

    pub fn play(&self) -> Result<Value, DollySurfaceError> {
        let (frame, t, has_sound, hits, misses, cached) = {
            let mut g = self.inner.state.lock();
            if g.project.is_none() {
                return Err(DollySurfaceError::Playback("no project open".to_owned()));
            }
            g.scrubbing = false;
            g.clock.play();
            let frame = g.clock.frame;
            let t = g.clock.frame_time(frame);
            (frame, t, g.audio_has_sound, g.prefetch.hits, g.prefetch.misses, g.prefetch.len())
        };

        if has_sound {
            self.inner.audio.play(t);
        }
        self.inner.pacer_notify.notify_waiters();
        self.inner.prefetch_notify.notify_waiters();

        DollyHostEvent::FrameTick(FrameTickPayload {
            frame,
            t,
            draw_ms: 0.0,
            playing: true,
            prefetch_hits: Some(hits),
            prefetch_misses: Some(misses),
            cached_count: Some(cached),
        })
        .emit(&self.inner.host);

        Ok(json!({
            "playing": true,
            "frame": frame,
            "t": t,
            "prefetchHits": hits,
            "prefetchMisses": misses,
            "cachedCount": cached,
        }))
    }

    pub fn pause(&self) -> Result<Value, DollySurfaceError> {
        let (project, frame, t, overrides, fps, total_frames) = {
            let mut g = self.inner.state.lock();
            g.clock.pause();
            let frame = g.clock.frame;
            let t = g.clock.frame_time(frame);
            (g.project.clone(), frame, t, g.overrides.clone(), g.clock.fps, g.clock.total_frames)
        };
        self.inner.audio.pause();
        self.inner.pacer_notify.notify_waiters();
        self.inner.prefetch_notify.notify_waiters();

        let mut outline = json!({});
        if let Some(proj) = project
            && let Ok(out) = self.inner.backend.outline(&proj, Some(frame), None, &overrides)
        {
            let fallback_page = {
                let g = self.inner.viewport.lock();
                g.page_size
            };
            let (page_size, nodes) = parse_outline(&out, fallback_page);
            {
                let mut g = self.inner.viewport.lock();
                g.set_outline(page_size, nodes);
            }
            ViewportState::redraw_all(&self.inner.viewport);
            outline = out;
        }

        DollyHostEvent::FrameTick(FrameTickPayload {
            frame,
            t,
            draw_ms: 0.0,
            playing: false,
            prefetch_hits: None,
            prefetch_misses: None,
            cached_count: None,
        })
        .emit(&self.inner.host);

        Ok(json!({
            "playing": false,
            "frame": frame,
            "t": t,
            "fps": fps,
            "totalFrames": total_frames,
            "outline": outline,
        }))
    }

    pub fn scrub_start(&self) -> Result<Value, DollySurfaceError> {
        let (was_playing, frame) = {
            let mut g = self.inner.state.lock();
            let was = g.clock.playing;
            g.scrubbing = true;
            g.clock.pause();
            (was, g.clock.frame)
        };
        self.inner.audio.pause();
        self.inner.pacer_notify.notify_waiters();
        Ok(json!({ "scrubbing": true, "wasPlaying": was_playing, "frame": frame }))
    }

    pub fn scrub_end(&self, frame: Option<i64>) -> Result<Value, DollySurfaceError> {
        let target = {
            let mut g = self.inner.state.lock();
            g.scrubbing = false;
            frame.unwrap_or(g.clock.frame)
        };
        self.inner.prefetch_notify.notify_waiters();
        seek_impl(&self.inner, target, true)
    }

    pub fn set_loop(&self, enabled: bool, start: Option<i64>, end: Option<i64>, clear_range: bool) -> Result<Value, DollySurfaceError> {
        let (loop_enabled, loop_start, loop_end) = {
            let mut g = self.inner.state.lock();
            let max_f = (g.clock.total_frames - 1).max(0);
            let range = if clear_range {
                None
            } else if start.is_some() || end.is_some() {
                let cur_start = g.clock.loop_range.map(|r| r.start).unwrap_or(0);
                let cur_end = g.clock.loop_range.map(|r| r.end).unwrap_or(max_f);
                let s = start.unwrap_or(cur_start).clamp(0, max_f);
                let e = end.unwrap_or(cur_end).clamp(0, max_f);
                Some(LoopRange {
                    start: s.min(e),
                    end: s.max(e),
                })
            } else {
                g.clock.loop_range
            };
            g.clock.set_loop(enabled, range);
            g.prefetch.invalidate();
            (g.clock.loop_enabled, g.clock.loop_range.map(|r| r.start), g.clock.loop_range.map(|r| r.end))
        };
        self.inner.prefetch_notify.notify_waiters();
        Ok(json!({
            "loopEnabled": loop_enabled,
            "loopStart": loop_start,
            "loopEnd": loop_end,
        }))
    }

    pub fn set_muted(&self, muted: bool) -> Value {
        self.inner.audio.set_muted(muted);
        json!({ "muted": self.inner.audio.is_muted() })
    }

    pub fn set_overrides(&self, overrides: Vec<String>) -> Result<Value, DollySurfaceError> {
        let frame = {
            let mut g = self.inner.state.lock();
            if g.project.is_none() {
                return Err(DollySurfaceError::Playback("no project open".to_owned()));
            }
            g.overrides = overrides;
            g.prefetch.invalidate();
            g.clock.frame
        };
        self.inner.prefetch_notify.notify_waiters();
        seek_impl(&self.inner, frame, true)
    }

    pub fn outline(&self, frame: Option<i64>) -> Result<Value, DollySurfaceError> {
        let (project, target_frame, overrides, cur_frame) = {
            let g = self.inner.state.lock();
            let proj = g.project.clone().ok_or_else(|| DollySurfaceError::Playback("no project open".to_owned()))?;
            let f = frame.unwrap_or(g.clock.frame);
            (proj, f, g.overrides.clone(), g.clock.frame)
        };

        let out = self.inner.backend.outline(&project, Some(target_frame), None, &overrides)?;
        if target_frame == cur_frame {
            let fallback_page = {
                let g = self.inner.viewport.lock();
                g.page_size
            };
            let (page_size, nodes) = parse_outline(&out, fallback_page);
            {
                let mut g = self.inner.viewport.lock();
                g.set_outline(page_size, nodes);
            }
            ViewportState::redraw_all(&self.inner.viewport);
        }
        Ok(out)
    }

    pub fn save_frame_png(&self) -> Result<Value, DollySurfaceError> {
        let (project, frame, width, fps_override, params, overrides) = {
            let g = self.inner.state.lock();
            let proj = g.project.clone().ok_or_else(|| DollySurfaceError::Playback("no project open".to_owned()))?;
            (
                proj,
                g.clock.frame,
                g.project_width.max(g.width).clamp(160, 3840),
                g.fps_override,
                g.params.clone(),
                g.overrides.clone(),
            )
        };

        let raw = self
            .inner
            .backend
            .preview_frame_with_opts(&project, Some(frame), None, Some(width), fps_override, &params, &overrides)?;
        let mut rgba = raw.bgra;
        let (chunks, _) = rgba.as_chunks_mut::<4>();
        for px in chunks {
            px.swap(0, 2);
        }
        let img =
            RgbaImage::from_raw(raw.width, raw.height, rgba).ok_or_else(|| DollySurfaceError::Frame("invalid frame dimensions for PNG save".to_owned()))?;

        let home = std::env::var("HOME").map_err(|_| DollySurfaceError::Playback("HOME directory unavailable".to_owned()))?;
        let downloads = PathBuf::from(home).join("Downloads");
        let _ = fs::create_dir_all(&downloads);

        let slug = project_slug(&project);
        let mut out_path = downloads.join(format!("dolly-{slug}-f{frame}.png"));
        let mut suffix = 2_u32;
        while out_path.exists() {
            out_path = downloads.join(format!("dolly-{slug}-f{frame}-{suffix}.png"));
            suffix += 1;
        }
        img.save(&out_path)
            .map_err(|e| DollySurfaceError::image(format!("save PNG to {}", out_path.display()), e))?;

        // Copy PNG image to macOS clipboard alongside saving to Downloads
        copy_png_file_to_clipboard(&out_path);

        Ok(json!({
            "ok": true,
            "path": out_path.display().to_string(),
            "frame": frame,
            "width": raw.width,
            "height": raw.height,
        }))
    }

    pub fn copy_frame_png(&self) -> Result<Value, DollySurfaceError> {
        let cap = self.render_current_frame_rgba()?;
        let img =
            RgbaImage::from_raw(cap.width, cap.height, cap.rgba).ok_or_else(|| DollySurfaceError::Frame("invalid frame dimensions for PNG copy".to_owned()))?;
        let tmp_path = std::env::temp_dir().join(format!("dolly-studio-clip-{}-{}.png", std::process::id(), cap.frame));
        img.save(&tmp_path)
            .map_err(|e| DollySurfaceError::image(format!("write temp PNG {}", tmp_path.display()), e))?;
        copy_png_file_to_clipboard(&tmp_path);
        let _ = fs::remove_file(&tmp_path);
        Ok(json!({
            "ok": true,
            "frame": cap.frame,
            "width": cap.width,
            "height": cap.height,
        }))
    }

    pub fn copy_ai_context(&self, text: &str) -> Result<Value, DollySurfaceError> {
        let project = {
            let g = self.inner.state.lock();
            g.project.clone().ok_or_else(|| DollySurfaceError::Playback("no project open".to_owned()))?
        };
        let cap = self.render_current_frame_rgba()?;
        let img = RgbaImage::from_raw(cap.width, cap.height, cap.rgba)
            .ok_or_else(|| DollySurfaceError::Frame("invalid frame dimensions for AI context PNG".to_owned()))?;

        let inspect_dir = self.inner.backend.repo_root.join("out/inspect");
        let _ = fs::create_dir_all(&inspect_dir);
        let stamp = v_core::time::now_ms();
        let slug = project_slug(&project);
        let frame_path = inspect_dir.join(format!("{slug}-f{}-{stamp}.png", cap.frame));
        img.save(&frame_path)
            .map_err(|e| DollySurfaceError::image(format!("save inspect PNG {}", frame_path.display()), e))?;

        let full_text = format!("{text}\nframe_png: {}", frame_path.display());
        copy_text_and_png_to_clipboard(&full_text, &frame_path)?;

        Ok(json!({
            "ok": true,
            "framePath": frame_path.display().to_string(),
            "frame": cap.frame,
            "width": cap.width,
            "height": cap.height,
        }))
    }

    fn render_current_frame_rgba(&self) -> Result<CapturedRgbaFrame, DollySurfaceError> {
        let (project, frame, width, fps_override, params, overrides) = {
            let g = self.inner.state.lock();
            let proj = g.project.clone().ok_or_else(|| DollySurfaceError::Playback("no project open".to_owned()))?;
            (
                proj,
                g.clock.frame,
                g.project_width.max(g.width).clamp(160, 3840),
                g.fps_override,
                g.params.clone(),
                g.overrides.clone(),
            )
        };
        let raw = self
            .inner
            .backend
            .preview_frame_with_opts(&project, Some(frame), None, Some(width), fps_override, &params, &overrides)?;
        let mut rgba = raw.bgra;
        let (chunks, _) = rgba.as_chunks_mut::<4>();
        for px in chunks {
            px.swap(0, 2);
        }
        Ok(CapturedRgbaFrame {
            rgba,
            width: raw.width,
            height: raw.height,
            frame,
        })
    }

    pub fn reload(&self) -> Result<Value, DollySurfaceError> {
        reload_inner(&self.inner)
    }

    pub fn current_project_info(&self) -> (Option<String>, u32) {
        let g = self.inner.state.lock();
        (g.project.clone(), g.clock.fps)
    }

    pub fn shutdown(&self) {
        {
            let mut g = self.inner.state.lock();
            g.running = false;
            g.clock.pause();
            g.prefetch.invalidate();
        }
        self.inner.audio.stop();
        self.inner.prefetch_notify.notify_waiters();
        self.inner.pacer_notify.notify_waiters();
    }
}

impl Drop for PlaybackEngine {
    fn drop(&mut self) {
        self.shutdown();
    }
}

struct CapturedRgbaFrame {
    rgba: Vec<u8>,
    width: u32,
    height: u32,
    frame: i64,
}

fn copy_png_file_to_clipboard(path: &Path) {
    let escaped = path.display().to_string().replace('"', "\\\"");
    let script = format!("set the clipboard to (read (POSIX file \"{escaped}\") as «class PNGf»)");
    let _ = Command::new("osascript")
        .arg("-e")
        .arg(script)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status();
}

fn copy_text_and_png_to_clipboard(text: &str, png_path: &Path) -> Result<(), DollySurfaceError> {
    use std::io::Write;
    let text_json = serde_json::to_string(text).unwrap_or_else(|_| "\"\"".into());
    let path_json = serde_json::to_string(&png_path.display().to_string()).unwrap_or_else(|_| "\"\"".into());
    let jxa = format!(
        "ObjC.import('AppKit');\n\
         const pb = $.NSPasteboard.generalPasteboard;\n\
         pb.clearContents;\n\
         const item = $.NSPasteboardItem.alloc.init;\n\
         item.setStringForType({text_json}, $.NSPasteboardTypeString);\n\
         const data = $.NSData.dataWithContentsOfFile({path_json});\n\
         if (data && !data.isNil()) {{ item.setDataForType(data, $.NSPasteboardTypePNG); }}\n\
         pb.writeObjects($.NSArray.arrayWithObject(item));"
    );
    let ok = Command::new("osascript")
        .arg("-l")
        .arg("JavaScript")
        .arg("-e")
        .arg(jxa)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .is_ok_and(|s| s.success());
    if ok {
        return Ok(());
    }
    // Fallback to plain text via pbcopy if JXA fails
    let mut child = Command::new("pbcopy")
        .stdin(Stdio::piped())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .map_err(|e| DollySurfaceError::io("spawn pbcopy", e))?;
    if let Some(mut stdin) = child.stdin.take() {
        let _ = stdin.write_all(text.as_bytes());
    }
    let _ = child.wait();
    Ok(())
}

fn project_slug(project: &str) -> String {
    let trimmed = project.trim_end_matches('/');
    let p = Path::new(trimmed);
    let candidate = if p.extension().is_some_and(|e| e == "tsx" || e == "ts") {
        p.parent().and_then(|parent| parent.file_name()).or_else(|| p.file_stem())
    } else {
        p.file_name()
    };
    candidate.and_then(|s| s.to_str()).filter(|s| !s.is_empty()).unwrap_or("project").to_owned()
}

fn resolve_project_dir_and_stem(repo_root: &Path, project: &str) -> (PathBuf, String) {
    let raw = PathBuf::from(project);
    let abs = if raw.is_absolute() { raw } else { repo_root.join(raw) };
    if abs.is_file() {
        let dir = abs.parent().unwrap_or(repo_root).to_path_buf();
        let stem = abs.file_stem().and_then(|s| s.to_str()).unwrap_or("project").to_owned();
        return (dir, stem);
    }
    let dir = abs;
    if let Ok(rd) = fs::read_dir(&dir) {
        for entry in rd.flatten() {
            let path = entry.path();
            if path.extension().is_some_and(|e| e == "meta")
                && let Some(stem) = path.file_stem().and_then(|s| s.to_str())
            {
                return (dir, stem.to_owned());
            }
        }
    }
    let fallback_stem = dir.file_name().and_then(|s| s.to_str()).unwrap_or("project").to_owned();
    (dir, fallback_stem)
}

fn find_poster_path(project_dir: &Path, stem: &str) -> Option<PathBuf> {
    let dolly_dir = project_dir.join(".dolly");
    for name in [format!("{stem}.poster.jpg"), "project.poster.jpg".to_owned(), "poster.jpg".to_owned()] {
        let p = dolly_dir.join(name);
        if p.is_file() {
            return Some(p);
        }
    }
    None
}

pub fn parse_outline(outline_json: &Value, fallback_page: (f32, f32)) -> ((f32, f32), Vec<OutlineNode>) {
    let pw = outline_json
        .get("page")
        .and_then(|p| p.get("width"))
        .and_then(Value::as_f64)
        .map(|v| v as f32)
        .filter(|&v| v > 0.0)
        .unwrap_or(fallback_page.0.max(1.0));
    let ph = outline_json
        .get("page")
        .and_then(|p| p.get("height"))
        .and_then(Value::as_f64)
        .map(|v| v as f32)
        .filter(|&v| v > 0.0)
        .unwrap_or(fallback_page.1.max(1.0));
    let nodes = outline_json
        .get("nodes")
        .and_then(Value::as_array)
        .map(|arr| arr.iter().filter_map(|v| serde_json::from_value::<OutlineNode>(v.clone()).ok()).collect())
        .unwrap_or_default();
    ((pw, ph), nodes)
}

pub fn upcoming_window(current: i64, total_frames: i64, loop_enabled: bool, loop_range: Option<LoopRange>, cap: usize) -> Vec<i64> {
    let total = total_frames.max(1);
    let max_frame = total - 1;
    let clamped_cur = current.clamp(0, max_frame);
    let mut out = Vec::with_capacity(cap);
    if cap == 0 || total <= 1 {
        return out;
    }

    if loop_enabled && let Some(range) = loop_range {
        let a = range.start.clamp(0, max_frame);
        let b = range.end.clamp(0, max_frame);
        let (lo, hi) = (a.min(b), a.max(b));
        let span = (hi - lo + 1).max(1) as usize;
        let limit = cap.min(span);
        let mut cursor = clamped_cur;
        for _ in 0..limit {
            let next = if cursor < lo || cursor >= hi { lo } else { cursor + 1 };
            out.push(next);
            cursor = next;
        }
        return out;
    }

    if loop_enabled {
        let limit = cap.min(total as usize);
        for step in 1..=limit {
            let next = (clamped_cur + step as i64) % total;
            out.push(next);
        }
        return out;
    }

    for step in 1..=cap {
        let next = clamped_cur + step as i64;
        if next >= total {
            break;
        }
        out.push(next);
    }
    out
}

fn reload_inner(inner: &Arc<EngineInner>) -> Result<Value, DollySurfaceError> {
    let (project, width, at, fps_override, params) = {
        let g = inner.state.lock();
        let proj = g.project.clone().ok_or_else(|| DollySurfaceError::Playback("no project open".to_owned()))?;
        let at = g.clock.frame_time(g.clock.frame);
        (proj, g.width, at, g.fps_override, g.params.clone())
    };
    let res = open_project_impl(inner, project, width, Some(Value::from(at)), fps_override, params, true)?;
    DollyHostEvent::ProjectReloaded(res.clone()).emit(&inner.host);
    Ok(res)
}

fn resolve_initial_seconds(at: Option<Value>, info: &ProjectInfo) -> Result<Option<f64>, DollySurfaceError> {
    let Some(val) = at else {
        return Ok(None);
    };
    if let Some(secs) = val.as_f64() {
        if !secs.is_finite() || secs < 0.0 || secs > info.seconds {
            return Err(DollySurfaceError::Playback(format!(
                "--at {secs}: the project runs from 0 to {:.2} s",
                info.seconds
            )));
        }
        return Ok(Some(secs));
    }
    let Some(raw) = val.as_str() else {
        return Err(DollySurfaceError::Playback("at must be seconds or a time event name".to_owned()));
    };
    if let Ok(secs) = raw.parse::<f64>() {
        if !secs.is_finite() || secs < 0.0 || secs > info.seconds {
            return Err(DollySurfaceError::Playback(format!(
                "--at {raw}: the project runs from 0 to {:.2} s",
                info.seconds
            )));
        }
        return Ok(Some(secs));
    }
    if let Some(ev) = info.time_events.iter().find(|e| e.name == raw) {
        return Ok(Some(ev.t));
    }
    let matches: Vec<&TimeEventCue> = info.time_events.iter().filter(|e| e.name.ends_with(&format!(".{raw}"))).collect();
    match matches.len() {
        1 => Ok(Some(matches[0].t)),
        n if n > 1 => {
            let names: Vec<&str> = matches.iter().map(|e| e.name.as_str()).collect();
            Err(DollySurfaceError::Playback(format!(
                "--at {raw}: more than one scene has it; name one: {}",
                names.join(", ")
            )))
        }
        _ => Err(DollySurfaceError::Playback(format!("--at {raw}: unknown time event"))),
    }
}

fn open_project_impl(
    inner: &Arc<EngineInner>,
    project: String,
    width: u32,
    at: Option<Value>,
    fps_override: Option<u32>,
    params: Vec<String>,
    preserve_session_opts: bool,
) -> Result<Value, DollySurfaceError> {
    let my_seq = inner.seek_seq.fetch_add(1, Ordering::AcqRel) + 1;
    let clamped_w = width.clamp(160, 3840);
    let (project_dir, project_stem) = resolve_project_dir_and_stem(&inner.backend.repo_root, &project);

    let (my_open_seq, overrides, active_fps_override, active_params, prev_loop_enabled, prev_loop_range) = {
        let mut g = inner.state.lock();
        g.clock.pause();
        g.scrubbing = false;
        g.prefetch.invalidate();
        g.open_seq = g.open_seq.wrapping_add(1);
        g.project = Some(project.clone());
        g.width = clamped_w;
        g.audio_has_sound = false;
        if !preserve_session_opts {
            g.overrides.clear();
            g.fps_override = fps_override;
            g.params = params;
        }
        let loop_enabled = if preserve_session_opts { g.clock.loop_enabled } else { false };
        let loop_range = if preserve_session_opts { g.clock.loop_range } else { None };
        (g.open_seq, g.overrides.clone(), g.fps_override, g.params.clone(), loop_enabled, loop_range)
    };

    inner.audio.stop();

    // Show cached poster immediately while opening (matching native Studio)
    let poster_img = find_poster_path(&project_dir, &project_stem).and_then(|p| load_poster_image(&p).ok());
    {
        let mut vp = inner.viewport.lock();
        vp.clear_outline();
        vp.set_poster(poster_img);
        vp.set_opening(!preserve_session_opts);
    }
    ViewportState::redraw_all(&inner.viewport);
    MiniWaveStore::clear(&inner.mini_waves);
    {
        let mut t = inner.timeline.lock();
        t.waves.clear();
        t.waves_by_layer.clear();
        t.strip_tiles.clear();
        t.sound_mixing = true;
    }
    TimelineData::redraw_all(&inner.timeline);
    inner.pacer_notify.notify_waiters();
    inner.prefetch_notify.notify_waiters();

    let info: ProjectInfo = inner
        .backend
        .preview_info_with_opts(&project, Some(clamped_w), active_fps_override, &active_params)?;
    let total_frames = info.frames.max(1);
    let fps = info.fps.max(1) as u32;
    let resolved_at = resolve_initial_seconds(at, &info)?;
    let initial_frame = match resolved_at {
        Some(secs) => ((secs * (fps as f64)).round() as i64).clamp(0, total_frames - 1),
        None => {
            let default_secs = if info.seconds > 1.2 { 1.0 } else { (info.seconds * 0.25).max(0.0) };
            ((default_secs * (fps as f64)).round() as i64).clamp(0, total_frames - 1)
        }
    };

    let aspect_ratio = (info.width.max(1) as f32) / (info.height.max(1) as f32);
    {
        let mut t = inner.timeline.lock();
        t.scenes = info.scenes.clone();
        t.time_events = info.time_events.clone();
        t.aspect_ratio = aspect_ratio;
        if !preserve_session_opts {
            t.ai_markers.clear();
            t.looks.clear();
            t.problems.clear();
        }
    }
    TimelineData::redraw_all(&inner.timeline);

    // Load timeline filmstrip tiles off-thread so first frame isn't blocked
    {
        let strip_inner = Arc::clone(inner);
        let dir = project_dir.clone();
        let stem = project_stem.clone();
        v_core::rt::current_or_global_handle().spawn_blocking(move || {
            let tiles = load_strip_tiles(&dir, &stem);
            if tiles.is_empty() {
                return;
            }
            let still_open = {
                let g = strip_inner.state.lock();
                g.running && g.open_seq == my_open_seq
            };
            if !still_open {
                return;
            }
            {
                let mut t = strip_inner.timeline.lock();
                t.strip_tiles = tiles;
            }
            TimelineData::redraw_all(&strip_inner.timeline);
        });
    }

    {
        let mut g = inner.state.lock();
        if g.open_seq != my_open_seq {
            return Err(DollySurfaceError::Playback("project open superseded".to_owned()));
        }
        let mut clock = PlaybackClock::new(fps, total_frames);
        clock.set_loop(prev_loop_enabled, prev_loop_range);
        clock.seek(initial_frame);
        g.clock = clock;
        g.project_width = info.width.max(1);
        g.last_kind = info.kind.clone();
        g.audio_duration = info.seconds;
    }

    let raw = inner.backend.preview_frame_with_opts(
        &project,
        Some(initial_frame),
        None,
        Some(clamped_w),
        active_fps_override,
        &active_params,
        &overrides,
    )?;

    {
        let g = inner.state.lock();
        if g.open_seq != my_open_seq || inner.seek_seq.load(Ordering::Acquire) != my_seq {
            return Err(DollySurfaceError::Playback("project open superseded".to_owned()));
        }
    }

    let img = bgra_to_render_image(raw.bgra, raw.width, raw.height)?;
    let outline_json = inner
        .backend
        .outline(&project, Some(raw.frame), None, &overrides)
        .unwrap_or_else(|_| json!({ "kind": info.kind, "nodes": [] }));
    let (page_size, nodes) = parse_outline(&outline_json, (info.width.max(1) as f32, info.height.max(1) as f32));

    let (hits, misses, cached_count) = {
        let mut g = inner.state.lock();
        g.last_frame_size = (raw.width, raw.height);
        g.last_kind = raw.kind.clone();
        (g.prefetch.hits, g.prefetch.misses, g.prefetch.len())
    };

    let hud = format!("f{}  ({:.2}s)  {}x{}  {:.1} ms", raw.frame, raw.t, raw.width, raw.height, raw.draw_ms);
    {
        let mut vp = inner.viewport.lock();
        vp.set_frame(img, (raw.width, raw.height), hud);
        vp.set_outline(page_size, nodes);
    }
    ViewportState::redraw_all(&inner.viewport);

    spawn_audio_prepare(Arc::clone(inner), project.clone(), info.seconds, my_open_seq);
    inner.prefetch_notify.notify_waiters();

    Ok(json!({
        "project": info.project,
        "seconds": info.seconds,
        "frames": total_frames,
        "fps": fps,
        "width": info.width,
        "height": info.height,
        "kind": raw.kind,
        "frame": raw.frame,
        "t": raw.t,
        "drawMs": raw.draw_ms,
        "scenes": info.scenes,
        "timeEvents": info.time_events,
        "prefetchHits": hits,
        "prefetchMisses": misses,
        "cachedCount": cached_count,
        "outline": outline_json,
    }))
}

fn spawn_audio_prepare(inner: Arc<EngineInner>, project: String, duration: f64, expected_open_seq: u64) {
    v_core::rt::current_or_global_handle().spawn_blocking(move || {
        let dur_arg = if duration.is_finite() && duration > 0.0 { Some(duration) } else { None };
        let preview = match inner.backend.preview_audio(&project, dur_arg) {
            Ok(a) => a,
            Err(err) => {
                let still_open = {
                    let g = inner.state.lock();
                    g.running && g.open_seq == expected_open_seq
                };
                if still_open {
                    {
                        let mut t = inner.timeline.lock();
                        t.sound_mixing = false;
                    }
                    TimelineData::redraw_all(&inner.timeline);
                    DollyHostEvent::AudioReady(AudioReadyPayload {
                        project,
                        has_sound: false,
                        duration,
                        wave_count: 0,
                        wave_layers: Vec::new(),
                        error: Some(err.to_string()),
                    })
                    .emit(&inner.host);
                }
                return;
            }
        };

        let waves = combine_wave_peaks(&preview.waves);
        let mut wave_layers: Vec<String> = preview.waves.iter().filter(|(_, peaks)| !peaks.is_empty()).map(|(k, _)| k.clone()).collect();
        wave_layers.sort();
        let mut audio_error: Option<String> = None;

        {
            let g = inner.state.lock();
            if !g.running || g.open_seq != expected_open_seq {
                return;
            }
        }

        if preview.has_sound
            && let Some(ref wav_raw) = preview.wav
        {
            let wav_path = {
                let p = PathBuf::from(wav_raw);
                if p.is_absolute() { p } else { inner.backend.repo_root.join(p) }
            };
            if let Err(err) = inner.audio.prepare(&wav_path) {
                audio_error = Some(err.to_string());
            }
        }

        let (should_play, cur_time) = {
            let mut g = inner.state.lock();
            if !g.running || g.open_seq != expected_open_seq {
                return;
            }
            g.audio_has_sound = preview.has_sound && audio_error.is_none();
            g.audio_duration = preview.duration;
            (g.clock.playing && g.audio_has_sound, g.clock.frame_time(g.clock.frame))
        };

        if should_play {
            inner.audio.play(cur_time);
        }

        {
            let mut t = inner.timeline.lock();
            t.waves = waves.clone();
            t.waves_by_layer = preview.waves.clone();
            t.sound_mixing = false;
        }
        TimelineData::redraw_all(&inner.timeline);
        MiniWaveStore::set_waves(&inner.mini_waves, preview.waves);

        DollyHostEvent::AudioReady(AudioReadyPayload {
            project,
            has_sound: preview.has_sound,
            duration: preview.duration,
            wave_count: waves.len(),
            wave_layers,
            error: audio_error,
        })
        .emit(&inner.host);
    });
}

fn seek_impl(inner: &Arc<EngineInner>, frame: i64, fetch_outline: bool) -> Result<Value, DollySurfaceError> {
    let my_seq = inner.seek_seq.fetch_add(1, Ordering::AcqRel) + 1;

    let (
        project,
        resolved,
        frame_t,
        width,
        fps_override,
        params,
        overrides,
        fps,
        total_frames,
        kind,
        cached,
        hits,
        misses,
        cached_count,
        cached_dims,
        playing_with_audio,
    ) = {
        let mut g = inner.state.lock();
        let project = g.project.clone().ok_or_else(|| DollySurfaceError::Playback("no project open".to_owned()))?;
        g.clock.seek(frame);
        let resolved = g.clock.frame;
        let frame_t = g.clock.frame_time(resolved);
        let cached = g.prefetch.take(resolved);
        (
            project,
            resolved,
            frame_t,
            g.width,
            g.fps_override,
            g.params.clone(),
            g.overrides.clone(),
            g.clock.fps,
            g.clock.total_frames,
            g.last_kind.clone(),
            cached,
            g.prefetch.hits,
            g.prefetch.misses,
            g.prefetch.len(),
            g.last_frame_size,
            g.clock.playing && g.audio_has_sound,
        )
    };

    if playing_with_audio {
        inner.audio.play(frame_t);
    }
    inner.prefetch_notify.notify_waiters();

    if let Some(img) = cached {
        let hud = format!("f{}  ({:.2}s)  {}x{}  0.0 ms [hit]", resolved, frame_t, cached_dims.0, cached_dims.1);
        {
            let mut vp = inner.viewport.lock();
            vp.set_frame(img, cached_dims, hud);
        }
        ViewportState::redraw_all(&inner.viewport);

        let outline_json = if fetch_outline {
            let out = inner
                .backend
                .outline(&project, Some(resolved), None, &overrides)
                .unwrap_or_else(|_| json!({ "kind": kind, "nodes": [] }));
            if inner.seek_seq.load(Ordering::Acquire) == my_seq {
                let fallback_page = {
                    let vp = inner.viewport.lock();
                    vp.page_size
                };
                let (page_size, nodes) = parse_outline(&out, fallback_page);
                let mut vp = inner.viewport.lock();
                vp.set_outline(page_size, nodes);
            }
            ViewportState::redraw_all(&inner.viewport);
            Some(out)
        } else {
            None
        };

        return Ok(json!({
            "frame": resolved,
            "t": frame_t,
            "drawMs": 0.0,
            "width": cached_dims.0,
            "height": cached_dims.1,
            "totalFrames": total_frames,
            "fps": fps,
            "kind": kind,
            "prefetchHit": true,
            "prefetchHits": hits,
            "prefetchMisses": misses,
            "cachedCount": cached_count,
            "outline": outline_json,
        }));
    }

    let raw = inner
        .backend
        .preview_frame_with_opts(&project, Some(resolved), None, Some(width), fps_override, &params, &overrides)?;
    if inner.seek_seq.load(Ordering::Acquire) != my_seq {
        return Ok(json!({
            "frame": raw.frame,
            "t": raw.t,
            "drawMs": raw.draw_ms,
            "width": raw.width,
            "height": raw.height,
            "stale": true,
        }));
    }

    let img = bgra_to_render_image(raw.bgra, raw.width, raw.height)?;
    {
        let mut g = inner.state.lock();
        g.last_frame_size = (raw.width, raw.height);
        g.last_kind = raw.kind.clone();
    }

    let hud = format!("f{}  ({:.2}s)  {}x{}  {:.1} ms", raw.frame, raw.t, raw.width, raw.height, raw.draw_ms);
    {
        let mut vp = inner.viewport.lock();
        vp.set_frame(img, (raw.width, raw.height), hud);
    }
    ViewportState::redraw_all(&inner.viewport);

    let outline_json = if fetch_outline {
        let out = inner
            .backend
            .outline(&project, Some(raw.frame), None, &overrides)
            .unwrap_or_else(|_| json!({ "kind": raw.kind, "nodes": [] }));
        if inner.seek_seq.load(Ordering::Acquire) == my_seq {
            let fallback_page = {
                let vp = inner.viewport.lock();
                vp.page_size
            };
            let (page_size, nodes) = parse_outline(&out, fallback_page);
            let mut vp = inner.viewport.lock();
            vp.set_outline(page_size, nodes);
        }
        ViewportState::redraw_all(&inner.viewport);
        Some(out)
    } else {
        None
    };

    Ok(json!({
        "frame": raw.frame,
        "t": raw.t,
        "drawMs": raw.draw_ms,
        "width": raw.width,
        "height": raw.height,
        "totalFrames": raw.total_frames,
        "fps": raw.fps,
        "kind": raw.kind,
        "prefetchHit": false,
        "prefetchHits": hits,
        "prefetchMisses": misses,
        "cachedCount": cached_count,
        "outline": outline_json,
    }))
}

async fn prefetch_worker(inner: Arc<EngineInner>) {
    loop {
        let next_job = {
            let mut g = inner.state.lock();
            if !g.running {
                return;
            }
            if g.project.is_none() || g.scrubbing {
                None
            } else {
                let est_w = if g.last_frame_size.0 > 0 { g.last_frame_size.0 } else { g.width };
                let est_h = if g.last_frame_size.1 > 0 {
                    g.last_frame_size.1
                } else {
                    (g.width * 9 / 16).max(1)
                };
                let cap = PrefetchPolicy::capacity(est_w, est_h, g.clock.playing);
                let allowed = upcoming_window(g.clock.frame, g.clock.total_frames, g.clock.loop_enabled, g.clock.loop_range, cap);
                g.prefetch.trim(&allowed);
                g.prefetch.claim_next(&allowed).map(|(next_frame, expected_gen)| {
                    (
                        g.project.clone().unwrap_or_default(),
                        g.width,
                        g.fps_override,
                        g.params.clone(),
                        g.overrides.clone(),
                        next_frame,
                        expected_gen,
                        allowed,
                    )
                })
            }
        };

        let Some((project, width, fps_override, params, overrides, target_frame, expected_gen, allowed)) = next_job else {
            inner.prefetch_notify.notified().await;
            continue;
        };

        let backend = Arc::clone(&inner.backend);
        let project_bg = project.clone();
        let rendered = v_core::rt::current_or_global_handle()
            .spawn_blocking(move || {
                let raw =
                    backend.preview_frame_with_opts_prefetch(&project_bg, Some(target_frame), None, Some(width), fps_override, &params, &overrides, true)?;
                let img = bgra_to_render_image(raw.bgra, raw.width, raw.height)?;
                Ok::<(Arc<RenderImage>, u32, u32), DollySurfaceError>((img, raw.width, raw.height))
            })
            .await;

        let Ok(Ok((img, w, h))) = rendered else {
            inner.state.lock().prefetch.unclaim(target_frame, expected_gen);
            v_core::task::sleep(Duration::from_millis(50)).await;
            continue;
        };

        let mut g = inner.state.lock();
        if !g.running || g.scrubbing || g.project.as_deref() != Some(project.as_str()) {
            g.prefetch.unclaim(target_frame, expected_gen);
            continue;
        }
        if g.last_frame_size == (0, 0) {
            g.last_frame_size = (w, h);
        }
        let est_w = g.last_frame_size.0.max(1);
        let est_h = g.last_frame_size.1.max(1);
        let cap = PrefetchPolicy::capacity(est_w, est_h, g.clock.playing);
        let live_allowed = upcoming_window(g.clock.frame, g.clock.total_frames, g.clock.loop_enabled, g.clock.loop_range, cap);
        let active_window = if live_allowed.is_empty() { allowed } else { live_allowed };
        let _ = g.prefetch.store(img, target_frame, expected_gen, &active_window);
    }
}

async fn pacer_worker(inner: Arc<EngineInner>) {
    let mut last_audio_sync = Instant::now();
    let mut last_tick_sent = Instant::now() - FRAME_TICK_THROTTLE;
    let mut prev_frame: Option<i64> = None;

    loop {
        enum PacerAction {
            WaitNotify,
            Sleep(Duration),
            Step {
                project: String,
                frame: i64,
                t: f64,
                width: u32,
                fps_override: Option<u32>,
                params: Vec<String>,
                overrides: Vec<String>,
                playing_after: bool,
                cached: Option<Arc<RenderImage>>,
                cached_dims: (u32, u32),
                hits: u64,
                misses: u64,
                cached_count: usize,
                seek_seq: u64,
            },
        }

        let action = {
            let mut g = inner.state.lock();
            if !g.running {
                return;
            }
            if !g.clock.playing || g.project.is_none() {
                prev_frame = None;
                PacerAction::WaitNotify
            } else {
                let now = Instant::now();
                if g.audio_has_sound
                    && last_audio_sync.elapsed() >= AUDIO_DRIFT_SYNC_INTERVAL
                    && let Some(audio_pos) = inner.audio.position()
                {
                    g.clock.sync_audio_drift(audio_pos, now);
                    last_audio_sync = now;
                }
                if let Some(next_frame) = g.clock.step(now) {
                    let playing_after = g.clock.playing;
                    let frame_t = g.clock.frame_time(next_frame);
                    let wrapped = prev_frame.is_some_and(|p| next_frame < p);
                    prev_frame = Some(next_frame);

                    if !playing_after {
                        inner.audio.pause();
                    } else if wrapped && g.audio_has_sound {
                        inner.audio.play(frame_t);
                    }

                    let cached = g.prefetch.take(next_frame);
                    PacerAction::Step {
                        project: g.project.clone().unwrap_or_default(),
                        frame: next_frame,
                        t: frame_t,
                        width: g.width,
                        fps_override: g.fps_override,
                        params: g.params.clone(),
                        overrides: g.overrides.clone(),
                        playing_after,
                        cached,
                        cached_dims: g.last_frame_size,
                        hits: g.prefetch.hits,
                        misses: g.prefetch.misses,
                        cached_count: g.prefetch.len(),
                        seek_seq: inner.seek_seq.load(Ordering::Acquire),
                    }
                } else {
                    let frame_ms = (1000 / g.clock.fps.max(1)).max(2) as u64;
                    PacerAction::Sleep(Duration::from_millis((frame_ms / 2).clamp(2, 6)))
                }
            }
        };

        match action {
            PacerAction::WaitNotify => {
                inner.pacer_notify.notified().await;
            }
            PacerAction::Sleep(dur) => {
                v_core::task::sleep(dur).await;
            }
            PacerAction::Step {
                project,
                frame,
                t,
                width,
                fps_override,
                params,
                overrides,
                playing_after,
                cached,
                cached_dims,
                hits,
                misses,
                cached_count,
                seek_seq,
            } => {
                inner.prefetch_notify.notify_one();

                let (img, dims, draw_ms) = if let Some(img) = cached {
                    (img, cached_dims, 0.0)
                } else {
                    let backend = Arc::clone(&inner.backend);
                    let rendered = v_core::rt::current_or_global_handle()
                        .spawn_blocking(move || {
                            let raw = backend.preview_frame_with_opts(&project, Some(frame), None, Some(width), fps_override, &params, &overrides)?;
                            let img = bgra_to_render_image(raw.bgra, raw.width, raw.height)?;
                            Ok::<(Arc<RenderImage>, u32, u32, f64), DollySurfaceError>((img, raw.width, raw.height, raw.draw_ms))
                        })
                        .await;
                    let Ok(Ok((img, w, h, dms))) = rendered else {
                        continue;
                    };
                    if inner.seek_seq.load(Ordering::Acquire) != seek_seq {
                        continue;
                    }
                    inner.state.lock().last_frame_size = (w, h);
                    (img, (w, h), dms)
                };

                if inner.seek_seq.load(Ordering::Acquire) != seek_seq {
                    continue;
                }

                let hud = format!("f{frame}  ({t:.2}s)  {}x{}  {draw_ms:.1} ms", dims.0, dims.1);
                inner.viewport.lock().set_frame(img, dims, hud);
                ViewportState::redraw_all(&inner.viewport);

                if !playing_after || last_tick_sent.elapsed() >= FRAME_TICK_THROTTLE {
                    last_tick_sent = Instant::now();
                    DollyHostEvent::FrameTick(FrameTickPayload {
                        frame,
                        t,
                        draw_ms,
                        playing: playing_after,
                        prefetch_hits: Some(hits),
                        prefetch_misses: Some(misses),
                        cached_count: Some(cached_count),
                    })
                    .emit(&inner.host);
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn upcoming_window_respects_bounds_and_loop_wrap() {
        assert_eq!(upcoming_window(8, 10, false, None, 4), vec![9]);
        assert_eq!(upcoming_window(8, 10, true, None, 4), vec![9, 0, 1, 2]);
        assert_eq!(upcoming_window(19, 100, true, Some(LoopRange { start: 15, end: 20 }), 4), vec![20, 15, 16, 17]);
    }

    #[test]
    fn project_slug_extracts_folder_from_dir_or_entry_file() {
        assert_eq!(project_slug("src/projects/P008-raven-promo-v3"), "P008-raven-promo-v3");
        assert_eq!(project_slug("src/projects/P008-raven-promo-v3/project.tsx"), "P008-raven-promo-v3");
    }
}
