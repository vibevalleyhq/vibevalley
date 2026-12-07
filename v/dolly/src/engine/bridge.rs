//! In-process `DollyEngine` C ABI bridge migrated from `dolly-core-rs/src/bridge.rs`.
//!
//! Renders full TypeScript/TSX Dolly motion projects (2D, 3D, custom Metal MSL shaders,
//! CoreText typography, Web Audio DSP, and hardware HEVC/H.264 + AAC export) directly inside
//! `v-dolly` without spawning external CLI processes.

use std::{
    collections::HashMap,
    ffi::{CStr, CString, c_char, c_void},
    path::PathBuf,
    ptr,
    sync::{Arc, RwLock},
};

use serde_json::{Value, json};

use crate::core::clock::{SceneBand, TimeEventCue};
use crate::error::DollyError;

use super::ffi::DollyEngineApi;

/// Raw BGRA8 pixel frame delivered directly from `dolly_engine_preview_frame`.
#[derive(Debug, Clone, PartialEq)]
pub struct RawBgraFrame {
    pub bgra: Vec<u8>,
    pub width: u32,
    pub height: u32,
    pub frame: i64,
    pub t: f64,
    pub draw_ms: f64,
    pub total_frames: i64,
    pub fps: i64,
    pub kind: String,
}

/// Booted project timeline and file dependency metadata returned by `dolly_engine_preview_info`.
#[derive(Debug, Clone, PartialEq)]
pub struct ProjectInfo {
    pub project: String,
    pub seconds: f64,
    pub frames: i64,
    pub fps: i64,
    pub width: u32,
    pub height: u32,
    pub kind: String,
    pub files: Vec<PathBuf>,
    pub scenes: Vec<SceneBand>,
    pub time_events: Vec<TimeEventCue>,
}

/// Mixed audio WAV path and per-layer peak waveforms returned by `dolly_engine_preview_audio`.
#[derive(Debug, Clone, PartialEq)]
pub struct AudioPreview {
    pub has_sound: bool,
    pub wav: Option<String>,
    pub duration: f64,
    pub waves: HashMap<String, Vec<f32>>,
}

#[derive(Clone, Copy)]
struct EnginePtr(*mut c_void);

// SAFETY: `DollyEngineHandle` in Swift is `@unchecked Sendable` with internal serial queues/locks.
unsafe impl Send for EnginePtr {}
unsafe impl Sync for EnginePtr {}

/// In-process Dolly engine loaded from `libDollyEngine.dylib` via C ABI.
pub struct DollyEngine {
    pub repo_root: PathBuf,
    api: &'static DollyEngineApi,
    engine: Arc<RwLock<Option<EnginePtr>>>,
}

struct FrameReceiver {
    result: Result<RawBgraFrame, DollyError>,
}

/// Packs stride-padded BGRA8 rows (`bytes_per_row >= width * 4`) into a tightly packed `Vec<u8>`.
pub fn pack_bgra_rows(src: &[u8], bytes_per_row: usize, width: usize, height: usize) -> Result<Vec<u8>, DollyError> {
    let row_bytes = width
        .checked_mul(4)
        .ok_or_else(|| DollyError::Engine(format!("frame width {width} overflows row byte count")))?;
    if bytes_per_row < row_bytes {
        return Err(DollyError::Engine(format!("invalid pixel buffer stride {bytes_per_row} for width {width}")));
    }
    let out_len = row_bytes
        .checked_mul(height)
        .ok_or_else(|| DollyError::Engine(format!("frame dimensions {width}x{height} overflow output buffer")))?;
    let required_src = if height == 0 {
        0
    } else {
        (height - 1)
            .checked_mul(bytes_per_row)
            .and_then(|off| off.checked_add(row_bytes))
            .ok_or_else(|| DollyError::Engine(format!("frame stride {bytes_per_row}x{height} overflows input buffer")))?
    };
    if src.len() < required_src {
        return Err(DollyError::Engine(format!(
            "pixel buffer too short: need {required_src} bytes, got {}",
            src.len()
        )));
    }
    if bytes_per_row == row_bytes {
        return Ok(Vec::from(&src[..out_len]));
    }
    let mut packed = Vec::with_capacity(out_len);
    for y in 0..height {
        let start = y * bytes_per_row;
        packed.extend_from_slice(&src[start..start + row_bytes]);
    }
    Ok(packed)
}

/// Converts premultiplied BGRA8 pixel buffer in-place to straight RGBA8 for `nsh_core::ImageSrc::rgba`.
pub fn bgra_premul_to_straight_rgba(mut buf: Vec<u8>) -> Vec<u8> {
    for px in buf.as_chunks_mut::<4>().0 {
        let b = px[0];
        let g = px[1];
        let r = px[2];
        let a = px[3];
        if a == 255 {
            px[0] = r;
            px[1] = g;
            px[2] = b;
        } else if a == 0 {
            *px = [0, 0, 0, 0];
        } else {
            let a32 = u32::from(a);
            let half = a32 >> 1;
            px[0] = ((u32::from(r) * 255 + half) / a32).min(255) as u8;
            px[1] = ((u32::from(g) * 255 + half) / a32).min(255) as u8;
            px[2] = ((u32::from(b) * 255 + half) / a32).min(255) as u8;
        }
    }
    buf
}

unsafe extern "C" fn on_frame_cb(
    user_data: *mut c_void,
    base_ptr: *const u8,
    bytes_per_row: u32,
    width: u32,
    height: u32,
    frame: i64,
    t: f64,
    draw_ms: f64,
    total_frames: i64,
    fps: i64,
    kind_utf8: *const c_char,
) {
    let receiver = unsafe { &mut *(user_data as *mut FrameReceiver) };
    if base_ptr.is_null() {
        receiver.result = Err(DollyError::Engine("null pixel buffer pointer from DollyEngine".to_owned()));
        return;
    }
    let w = width as usize;
    let h = height as usize;
    let stride = bytes_per_row as usize;
    let src_len = if h == 0 {
        0
    } else {
        match stride.checked_mul(h) {
            Some(total) => total,
            None => {
                receiver.result = Err(DollyError::Engine(format!("pixel buffer stride {stride}x{h} overflow")));
                return;
            }
        }
    };
    let src = unsafe { std::slice::from_raw_parts(base_ptr, src_len) };
    let kind = if kind_utf8.is_null() {
        "scenes".to_owned()
    } else {
        unsafe { CStr::from_ptr(kind_utf8) }.to_string_lossy().into_owned()
    };
    receiver.result = pack_bgra_rows(src, stride, w, h).map(|bgra| RawBgraFrame {
        bgra,
        width,
        height,
        frame,
        t,
        draw_ms,
        total_frames,
        fps,
        kind,
    });
}

impl DollyEngine {
    /// Loads `libDollyEngine.dylib` in-process and creates a Dolly engine bound to `repo_root`.
    pub fn start(repo_root: PathBuf) -> Result<Self, DollyError> {
        let api = DollyEngineApi::load(Some(&repo_root))?;
        let workspace_cstr =
            CString::new(repo_root.to_string_lossy().as_bytes()).map_err(|e| DollyError::nul(format!("invalid workspace path {}", repo_root.display()), e))?;
        let mut err_ptr: *mut c_char = ptr::null_mut();
        let ptr = unsafe { (api.create)(workspace_cstr.as_ptr(), &mut err_ptr) };
        let err_msg = unsafe { api.take_c_string(err_ptr) };
        if ptr.is_null() {
            return Err(DollyError::Engine(err_msg.unwrap_or_else(|| "dolly_engine_create failed".to_owned())));
        }
        Ok(Self {
            repo_root,
            api,
            engine: Arc::new(RwLock::new(Some(EnginePtr(ptr)))),
        })
    }

    fn with_engine<T>(&self, op: impl FnOnce(*mut c_void) -> Result<T, DollyError>) -> Result<T, DollyError> {
        let guard = self.engine.read().map_err(|_| DollyError::Engine("DollyEngine lock poisoned".to_owned()))?;
        let ptr = guard.as_ref().ok_or_else(|| DollyError::Engine("DollyEngine is shut down".to_owned()))?.0;
        op(ptr)
    }

    fn call_json_endpoint(&self, label: &str, call: impl FnOnce(*mut c_void, *mut *mut c_char, *mut *mut c_char) -> bool) -> Result<Value, DollyError> {
        self.with_engine(|ptr| {
            let mut out_json: *mut c_char = ptr::null_mut();
            let mut out_err: *mut c_char = ptr::null_mut();
            let ok = call(ptr, &mut out_json, &mut out_err);
            let json_str = unsafe { self.api.take_c_string(out_json) };
            let err_str = unsafe { self.api.take_c_string(out_err) };
            if !ok {
                return Err(DollyError::Engine(err_str.unwrap_or_else(|| format!("{label} failed"))));
            }
            let raw = json_str.ok_or_else(|| DollyError::Engine(format!("{label} returned null JSON")))?;
            serde_json::from_str(&raw).map_err(|e| DollyError::json(format!("parse JSON from {label}"), e))
        })
    }

    /// Draws one frame in-process via Metal and copies locked BGRA8 pixel rows into `RawBgraFrame`.
    pub fn preview_frame(
        &self,
        project: &str,
        frame: Option<i64>,
        at: Option<f64>,
        width: Option<u32>,
        overrides: &[String],
    ) -> Result<RawBgraFrame, DollyError> {
        self.preview_frame_with_opts(project, frame, at, width, None, &[], overrides)
    }

    /// Draws one frame in-process with optional `fps` and `params` overrides.
    #[allow(clippy::too_many_arguments)]
    pub fn preview_frame_with_opts(
        &self,
        project: &str,
        frame: Option<i64>,
        at: Option<f64>,
        width: Option<u32>,
        fps: Option<u32>,
        params: &[String],
        overrides: &[String],
    ) -> Result<RawBgraFrame, DollyError> {
        self.preview_frame_with_opts_prefetch(project, frame, at, width, fps, params, overrides, false)
    }

    /// Draws one frame in-process; when `prefetch` is true, routes to Dolly's background prefetch worker pool.
    #[allow(clippy::too_many_arguments)]
    pub fn preview_frame_with_opts_prefetch(
        &self,
        project: &str,
        frame: Option<i64>,
        at: Option<f64>,
        width: Option<u32>,
        fps: Option<u32>,
        params: &[String],
        overrides: &[String],
        prefetch: bool,
    ) -> Result<RawBgraFrame, DollyError> {
        let mut req = serde_json::Map::new();
        req.insert("project".into(), json!(project));
        if let Some(f) = frame {
            req.insert("frame".into(), json!(f));
        }
        if let Some(t) = at {
            req.insert("at".into(), json!(t));
        }
        if let Some(w) = width {
            req.insert("width".into(), json!(w));
        }
        if let Some(fps_val) = fps {
            req.insert("fps".into(), json!(fps_val));
        }
        if !params.is_empty() {
            req.insert("params".into(), json!(params));
        }
        if !overrides.is_empty() {
            req.insert("set".into(), json!(overrides));
        }
        if prefetch {
            req.insert("prefetch".into(), json!(true));
        }
        let req_text = serde_json::to_string(&Value::Object(req)).map_err(|e| DollyError::json("encode preview_frame request", e))?;
        let req_cstr = CString::new(req_text).map_err(|e| DollyError::nul("preview_frame request contains NUL", e))?;

        self.with_engine(|ptr| {
            let mut receiver = FrameReceiver {
                result: Err(DollyError::Engine("on_frame_cb was not invoked".to_owned())),
            };
            let mut out_err: *mut c_char = ptr::null_mut();
            let ok = unsafe {
                (self.api.preview_frame)(
                    ptr,
                    req_cstr.as_ptr(),
                    (&mut receiver as *mut FrameReceiver).cast::<c_void>(),
                    on_frame_cb,
                    &mut out_err,
                )
            };
            let err_str = unsafe { self.api.take_c_string(out_err) };
            if !ok {
                return Err(DollyError::Engine(err_str.unwrap_or_else(|| "dolly_engine_preview_frame failed".to_owned())));
            }
            receiver.result
        })
    }

    /// Returns timeline, scenes, time events, and watched files in-process.
    pub fn preview_info(&self, project: &str, width: Option<u32>) -> Result<ProjectInfo, DollyError> {
        self.preview_info_with_opts(project, width, None, &[])
    }

    /// Returns timeline, scenes, time events, and watched files with optional `fps` and `params`.
    pub fn preview_info_with_opts(&self, project: &str, width: Option<u32>, fps: Option<u32>, params: &[String]) -> Result<ProjectInfo, DollyError> {
        let mut req = serde_json::Map::new();
        req.insert("project".into(), json!(project));
        if let Some(w) = width {
            req.insert("width".into(), json!(w));
        }
        if let Some(fps_val) = fps {
            req.insert("fps".into(), json!(fps_val));
        }
        if !params.is_empty() {
            req.insert("params".into(), json!(params));
        }
        let req_text = serde_json::to_string(&Value::Object(req)).map_err(|e| DollyError::json("encode preview_info request", e))?;
        let req_cstr = CString::new(req_text).map_err(|e| DollyError::nul("preview_info request contains NUL", e))?;
        let val = self.call_json_endpoint("preview_info", |ptr, out_json, out_err| unsafe {
            (self.api.preview_info)(ptr, req_cstr.as_ptr(), out_json, out_err)
        })?;
        parse_project_info(&val, project)
    }

    /// Retrieves Dolly Studio's recent look activity, render jobs, and diagnostics in-process.
    pub fn preview_activity(&self) -> Result<Value, DollyError> {
        self.call_json_endpoint("preview_activity", |ptr, out_json, out_err| unsafe {
            (self.api.preview_activity)(ptr, out_json, out_err)
        })
    }

    /// Lists all Dolly projects known to the engine.
    pub fn list_projects(&self) -> Result<Value, DollyError> {
        self.call_tool("dolly_list_projects", json!({}))
    }

    /// Returns the interactive scene tree & properties outline for `project` at `frame` or `at`.
    pub fn outline(&self, project: &str, frame: Option<i64>, at: Option<f64>, overrides: &[String]) -> Result<Value, DollyError> {
        let mut args = serde_json::Map::new();
        args.insert("project".into(), json!(project));
        if let Some(f) = frame {
            args.insert("frame".into(), json!(f));
        } else if let Some(t) = at {
            args.insert("at".into(), json!(t));
        }
        if !overrides.is_empty() {
            args.insert("set".into(), json!(overrides));
        }
        self.call_tool("dolly_outline", Value::Object(args))
    }

    /// Mixes and retrieves WAV path + per-layer waveform peaks in-process.
    pub fn preview_audio(&self, project: &str, duration: Option<f64>) -> Result<AudioPreview, DollyError> {
        let mut req = serde_json::Map::new();
        req.insert("project".into(), json!(project));
        if let Some(d) = duration {
            req.insert("duration".into(), json!(d));
        }
        let req_text = serde_json::to_string(&Value::Object(req)).map_err(|e| DollyError::json("encode preview_audio request", e))?;
        let req_cstr = CString::new(req_text).map_err(|e| DollyError::nul("preview_audio request contains NUL", e))?;
        let val = self.call_json_endpoint("preview_audio", |ptr, out_json, out_err| unsafe {
            (self.api.preview_audio)(ptr, req_cstr.as_ptr(), out_json, out_err)
        })?;
        parse_audio_preview(&val)
    }

    /// Invokes a Dolly tool directly in-process via `dolly_engine_call_tool`.
    pub fn call_tool(&self, name: &str, arguments: Value) -> Result<Value, DollyError> {
        let name_cstr = CString::new(name).map_err(|e| DollyError::nul(format!("tool name '{name}' contains NUL"), e))?;
        let args_text = serde_json::to_string(&arguments).map_err(|e| DollyError::json(format!("encode {name} arguments"), e))?;
        let args_cstr = CString::new(args_text).map_err(|e| DollyError::nul(format!("{name} arguments contain NUL"), e))?;
        self.call_json_endpoint(name, |ptr, out_json, out_err| unsafe {
            (self.api.call_tool)(ptr, name_cstr.as_ptr(), args_cstr.as_ptr(), out_json, out_err)
        })
    }

    /// Starts an asynchronous hardware-encoded `.mp4` render (with AAC AudioMux when full timeline).
    #[allow(clippy::too_many_arguments)]
    pub fn start_render(
        &self,
        project: &str,
        out: &str,
        width: Option<u32>,
        fps: Option<u32>,
        start: Option<i64>,
        frames: Option<i64>,
        codec: Option<&str>,
    ) -> Result<Value, DollyError> {
        let mut args = serde_json::Map::new();
        args.insert("project".into(), json!(project));
        args.insert("out".into(), json!(out));
        if let Some(w) = width {
            args.insert("width".into(), json!(w));
        }
        if let Some(f) = fps {
            args.insert("fps".into(), json!(f));
        }
        if let Some(s) = start {
            args.insert("start".into(), json!(s));
        }
        if let Some(n) = frames {
            args.insert("frames".into(), json!(n));
        }
        if let Some(c) = codec {
            args.insert("codec".into(), json!(c));
        }
        self.call_tool("dolly_render", Value::Object(args))
    }

    pub fn render_status(&self, job: i64) -> Result<Value, DollyError> {
        self.call_tool("dolly_render_status", json!({ "job": job }))
    }

    pub fn cancel_render(&self, job: i64) -> Result<Value, DollyError> {
        self.call_tool("dolly_render_cancel", json!({ "job": job }))
    }

    pub fn shutdown(&self) {
        if let Ok(mut guard) = self.engine.write()
            && let Some(handle) = guard.take()
        {
            unsafe { (self.api.destroy)(handle.0) };
        }
    }
}

impl Drop for DollyEngine {
    fn drop(&mut self) {
        self.shutdown();
    }
}

fn parse_project_info(val: &Value, fallback_project: &str) -> Result<ProjectInfo, DollyError> {
    let project = val.get("project").and_then(Value::as_str).unwrap_or(fallback_project).to_owned();
    let seconds = val.get("seconds").and_then(Value::as_f64).unwrap_or(0.0);
    let frames = val.get("frames").and_then(Value::as_i64).unwrap_or(1);
    let fps = val.get("fps").and_then(Value::as_i64).unwrap_or(60);
    let width = val.get("width").and_then(Value::as_u64).unwrap_or(1920) as u32;
    let height = val.get("height").and_then(Value::as_u64).unwrap_or(1080) as u32;
    let kind = val.get("kind").and_then(Value::as_str).unwrap_or("scenes").to_owned();

    let files = val
        .get("files")
        .and_then(Value::as_array)
        .map(|arr| arr.iter().filter_map(Value::as_str).map(PathBuf::from).collect())
        .unwrap_or_default();

    let mut scenes = Vec::new();
    let mut fallback_events = Vec::new();
    if let Some(arr) = val.get("scenes").and_then(Value::as_array) {
        for item in arr {
            let name = item.get("name").and_then(Value::as_str).unwrap_or("").to_owned();
            let start = item.get("start").and_then(Value::as_f64).unwrap_or(0.0);
            let duration = if let Some(d) = item.get("duration").and_then(Value::as_f64) {
                d
            } else if let Some(end) = item.get("end").and_then(Value::as_f64) {
                (end - start).max(0.0)
            } else {
                0.0
            };
            if let Some(events) = item.get("events").and_then(Value::as_array) {
                for ev in events {
                    if let (Some(ev_name), Some(ev_t)) = (
                        ev.get("name").and_then(Value::as_str),
                        ev.get("at").or_else(|| ev.get("t")).and_then(Value::as_f64),
                    ) {
                        let full = if name.is_empty() { ev_name.to_owned() } else { format!("{name}.{ev_name}") };
                        fallback_events.push(TimeEventCue { name: full, t: ev_t });
                    }
                }
            }
            scenes.push(SceneBand { name, start, duration });
        }
    }

    let mut time_events = Vec::new();
    if let Some(raw_events) = val.get("timeEvents").or_else(|| val.get("time_events")) {
        if let Some(arr) = raw_events.as_array() {
            for ev in arr {
                if let (Some(name), Some(t)) = (
                    ev.get("name").and_then(Value::as_str),
                    ev.get("t").or_else(|| ev.get("at")).and_then(Value::as_f64),
                ) {
                    time_events.push(TimeEventCue { name: name.to_owned(), t });
                }
            }
        } else if let Some(map) = raw_events.as_object() {
            for (name, t_val) in map {
                if let Some(t) = t_val.as_f64() {
                    time_events.push(TimeEventCue { name: name.clone(), t });
                }
            }
        }
    }
    if time_events.is_empty() {
        time_events = fallback_events;
    }
    time_events.sort_by(|a, b| a.t.total_cmp(&b.t).then_with(|| a.name.cmp(&b.name)));

    Ok(ProjectInfo {
        project,
        seconds,
        frames,
        fps,
        width,
        height,
        kind,
        files,
        scenes,
        time_events,
    })
}

fn parse_audio_preview(val: &Value) -> Result<AudioPreview, DollyError> {
    let wav = val
        .get("wav")
        .or_else(|| val.get("master"))
        .and_then(Value::as_str)
        .filter(|s| !s.is_empty())
        .map(str::to_owned);
    let has_sound = val
        .get("hasSound")
        .or_else(|| val.get("has_sound"))
        .and_then(Value::as_bool)
        .unwrap_or_else(|| wav.is_some());
    let duration = val.get("duration").and_then(Value::as_f64).unwrap_or(0.0);

    let mut waves = HashMap::new();
    if let Some(obj) = val.get("waves").and_then(Value::as_object) {
        for (layer, arr) in obj {
            if let Some(items) = arr.as_array() {
                let peaks: Vec<f32> = items.iter().filter_map(Value::as_f64).map(|v| v as f32).collect();
                waves.insert(layer.clone(), peaks);
            }
        }
    }

    Ok(AudioPreview {
        has_sound,
        wav,
        duration,
        waves,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn pack_bgra_rows_and_straight_rgba_conversion_are_exact() {
        let padded = vec![
            10, 20, 30, 255, 40, 50, 60, 255, 99, 99, 99, 99, // row 0 + padding
            50, 100, 25, 128, 0, 0, 0, 0, 88, 88, 88, 88, // row 1 + padding
        ];
        let packed = pack_bgra_rows(&padded, 12, 2, 2).unwrap();
        let rgba = bgra_premul_to_straight_rgba(packed);
        assert_eq!(rgba, vec![30, 20, 10, 255, 60, 50, 40, 255, 50, 199, 100, 128, 0, 0, 0, 0]);
    }
}
