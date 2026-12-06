//! Native macOS H.264 `.mp4` video exporter for local Dolly projects.
//!
//! Renders each frame deterministically through `v-dolly` -> `usvg`/`resvg` (with cached macOS
//! system fonts for crisp CJK/Latin typography) into an even-dimension BGRA surface, and streams
//! frames directly into Apple's `AVAssetWriter` (`video_encoder.m`, hardware H.264 via VideoToolbox)
//! with zero external `ffmpeg` dependency.

use std::ffi::{CStr, CString, c_char, c_void};
use std::fs;
use std::path::Path;
use std::sync::{Arc, LazyLock};

use resvg::tiny_skia::{Color, Pixmap, Transform};

const ERROR_BUF_LEN: usize = 512;
const MAX_EXPORT_FRAMES: u32 = 30 * 300; // cap at 5 minutes @ 30fps

unsafe extern "C" {
    fn vv_mp4_writer_create(out_path: *const c_char, width: u32, height: u32, fps: i32, error: *mut c_char, capacity: usize) -> *mut c_void;
    fn vv_mp4_writer_append_bgra(
        handle: *mut c_void,
        bgra: *const u8,
        width: u32,
        height: u32,
        frame_index: i64,
        fps: i32,
        error: *mut c_char,
        capacity: usize,
    ) -> bool;
    fn vv_mp4_writer_finish(handle: *mut c_void, error: *mut c_char, capacity: usize) -> bool;
    fn vv_mp4_writer_abort(handle: *mut c_void);
}

struct FontEnv {
    db: Arc<usvg::fontdb::Database>,
    default_family: String,
}

static VIDEO_FONT_ENV: LazyLock<FontEnv> = LazyLock::new(|| {
    let mut db = usvg::fontdb::Database::new();
    for path in [
        "/System/Library/Fonts/PingFang.ttc",
        "/System/Library/Fonts/Hiragino Sans GB.ttc",
        "/System/Library/Fonts/STHeiti Medium.ttc",
    ] {
        if db.load_font_file(path).is_ok() && !db.is_empty() {
            break;
        }
    }
    let _ = db.load_font_file("/System/Library/Fonts/HelveticaNeue.ttc");
    if db.is_empty() {
        db.load_system_fonts();
    }
    let default_family = ["PingFang SC", "Hiragino Sans GB", "Helvetica Neue", "STHeiti"]
        .into_iter()
        .find(|name| db.faces().any(|f| f.families.iter().any(|(fam, _)| fam == name)))
        .or_else(|| db.faces().next().and_then(|f| f.families.first().map(|(fam, _)| fam.as_str())))
        .unwrap_or("Helvetica Neue")
        .to_owned();
    db.set_sans_serif_family(&default_family);
    FontEnv {
        db: Arc::new(db),
        default_family,
    }
});

struct Mp4Writer {
    handle: *mut c_void,
    width: u32,
    height: u32,
    fps: i32,
}

fn read_err(buf: &[c_char]) -> String {
    // SAFETY: `vv_mp4_writer_*` always NUL-terminates `buf` via `snprintf` when writing an error.
    let cstr = unsafe { CStr::from_ptr(buf.as_ptr()) };
    let msg = cstr.to_string_lossy().trim().to_owned();
    if msg.is_empty() { "MP4 encoder failed".to_owned() } else { msg }
}

impl Mp4Writer {
    fn create(out_path: &Path, width: u32, height: u32, fps: i32) -> Result<Self, String> {
        let path_str = out_path.to_str().ok_or_else(|| "export path must be valid UTF-8".to_owned())?;
        let c_path = CString::new(path_str).map_err(|_| "export path contains NUL byte".to_owned())?;
        let mut err = [0 as c_char; ERROR_BUF_LEN];
        // SAFETY: `c_path` is NUL-terminated and `err` is valid for `ERROR_BUF_LEN` bytes.
        let handle = unsafe { vv_mp4_writer_create(c_path.as_ptr(), width, height, fps, err.as_mut_ptr(), err.len()) };
        if handle.is_null() {
            return Err(read_err(&err));
        }
        Ok(Self { handle, width, height, fps })
    }

    fn append_bgra(&mut self, bgra: &[u8], frame_index: i64) -> Result<(), String> {
        let expected = (self.width as usize) * (self.height as usize) * 4;
        if bgra.len() < expected {
            return Err("BGRA pixel buffer smaller than frame size".to_owned());
        }
        let mut err = [0 as c_char; ERROR_BUF_LEN];
        // SAFETY: `self.handle` is live and `bgra` has at least `width * height * 4` bytes.
        let ok = unsafe {
            vv_mp4_writer_append_bgra(
                self.handle,
                bgra.as_ptr(),
                self.width,
                self.height,
                frame_index,
                self.fps,
                err.as_mut_ptr(),
                err.len(),
            )
        };
        if !ok {
            return Err(read_err(&err));
        }
        Ok(())
    }

    fn finish(mut self) -> Result<(), String> {
        let handle = std::mem::replace(&mut self.handle, std::ptr::null_mut());
        if handle.is_null() {
            return Err("MP4 writer already finished".to_owned());
        }
        let mut err = [0 as c_char; ERROR_BUF_LEN];
        // SAFETY: `handle` ownership transfers into `vv_mp4_writer_finish` which releases it.
        let ok = unsafe { vv_mp4_writer_finish(handle, err.as_mut_ptr(), err.len()) };
        if !ok {
            return Err(read_err(&err));
        }
        Ok(())
    }
}

impl Drop for Mp4Writer {
    fn drop(&mut self) {
        if !self.handle.is_null() {
            let handle = std::mem::replace(&mut self.handle, std::ptr::null_mut());
            // SAFETY: `handle` was retained by `vv_mp4_writer_create` and has not been finished.
            unsafe { vv_mp4_writer_abort(handle) };
        }
    }
}

/// Export options for [`export_project_mp4`].
pub struct VideoMp4ExportOptions {
    pub entry: Option<String>,
    pub fps: Option<f64>,
    pub width: Option<u32>,
    pub height: Option<u32>,
    pub dark: bool,
}

/// Verified receipt for an exported H.264 `.mp4` file.
pub struct VideoMp4ExportReceipt {
    pub bytes: usize,
    pub sha256: String,
    pub frames: u32,
    pub duration_secs: f64,
}

struct ExportSegment {
    source: String,
    duration_secs: f64,
}

fn ensure_even_dimension(raw: u32, fallback: u32) -> u32 {
    let clamped = if raw == 0 { fallback } else { raw }.clamp(64, 3840);
    let even = clamped & !1;
    even.max(64)
}

fn collect_segments(root: &Path, snap: &v_dolly::DollyProjectSnapshot, entry: Option<&str>, dark: bool) -> Result<Vec<ExportSegment>, String> {
    if let Some(rel) = entry.map(str::trim).filter(|s| !s.is_empty()) {
        let source = v_dolly::read_project_file(root, rel)?;
        let inspected = v_dolly::inspect_dolly_source(&source, Some(0.0), dark)?;
        let duration = snap
            .manifest
            .scenes
            .iter()
            .find(|s| s.file == rel && s.duration_secs > 0.0)
            .map(|s| s.duration_secs)
            .unwrap_or(inspected.duration_secs)
            .clamp(0.1, 300.0);
        return Ok(vec![ExportSegment {
            source,
            duration_secs: duration,
        }]);
    }

    if !snap.manifest.scenes.is_empty() {
        let mut segments = Vec::with_capacity(snap.manifest.scenes.len());
        for scene in &snap.manifest.scenes {
            let source = v_dolly::read_project_file(root, &scene.file)?;
            let inspected = v_dolly::inspect_dolly_source(&source, Some(0.0), dark)?;
            let duration = if scene.duration_secs > 0.0 {
                scene.duration_secs
            } else {
                inspected.duration_secs
            }
            .clamp(0.1, 300.0);
            segments.push(ExportSegment {
                source,
                duration_secs: duration,
            });
        }
        return Ok(segments);
    }

    let fallback = snap
        .active_entry
        .as_deref()
        .ok_or_else(|| "no playable Dolly scene found in project".to_owned())?;
    let source = v_dolly::read_project_file(root, fallback)?;
    let inspected = v_dolly::inspect_dolly_source(&source, Some(0.0), dark)?;
    Ok(vec![ExportSegment {
        source,
        duration_secs: inspected.duration_secs.clamp(0.1, 300.0),
    }])
}

/// Renders a local Dolly project (full timeline or a single scene) into a native H.264 `.mp4`.
pub fn export_project_mp4(root: &Path, opts: VideoMp4ExportOptions, out_path: &Path) -> Result<VideoMp4ExportReceipt, String> {
    let snap = v_dolly::scan_project_dir(root)?;
    let segments = collect_segments(root, &snap, opts.entry.as_deref(), opts.dark)?;

    let width = ensure_even_dimension(opts.width.unwrap_or(snap.manifest.width), 960);
    let height = ensure_even_dimension(opts.height.unwrap_or(snap.manifest.height), 540);
    let fps_f = opts.fps.unwrap_or(snap.manifest.fps);
    let fps = (if fps_f.is_finite() && fps_f >= 1.0 { fps_f.round() as i32 } else { 30 }).clamp(1, 60);

    if let Some(parent) = out_path.parent()
        && !parent.as_os_str().is_empty()
    {
        fs::create_dir_all(parent).map_err(|e| format!("failed to create export directory: {e}"))?;
    }

    let total_duration: f64 = segments.iter().map(|s| s.duration_secs).sum();
    let estimated_frames = (total_duration * f64::from(fps)).ceil().max(1.0) as u32;
    if estimated_frames > MAX_EXPORT_FRAMES {
        return Err(format!("video export exceeds maximum {MAX_EXPORT_FRAMES} frames"));
    }

    let font_env = &*VIDEO_FONT_ENV;
    let mut usvg_opts = usvg::Options {
        fontdb: font_env.db.clone(),
        ..usvg::Options::default()
    };
    usvg_opts.font_family = font_env.default_family.clone();

    let bg = if opts.dark {
        Color::from_rgba8(27, 26, 24, 255)
    } else {
        Color::from_rgba8(249, 247, 242, 255)
    };

    let mut writer = Mp4Writer::create(out_path, width, height, fps)?;
    let mut pixmap = Pixmap::new(width, height).ok_or_else(|| "failed to allocate frame raster pixmap".to_owned())?;
    let mut bgra = vec![0u8; (width as usize) * (height as usize) * 4];
    let mut global_frame: i64 = 0;

    for segment in &segments {
        let seg_frames = (segment.duration_secs * f64::from(fps)).round().max(1.0) as u32;
        for local_idx in 0..seg_frames {
            let t = f64::from(local_idx) / f64::from(fps);
            let svg = v_dolly::render_dolly_poster_svg(&segment.source, Some(t), opts.dark)?;
            let tree = usvg::Tree::from_str(&svg, &usvg_opts).map_err(|e| format!("failed to parse Dolly SVG frame: {e}"))?;
            let tree_size = tree.size();
            let sx = if tree_size.width() > 0.0 { width as f32 / tree_size.width() } else { 1.0 };
            let sy = if tree_size.height() > 0.0 { height as f32 / tree_size.height() } else { 1.0 };
            pixmap.fill(bg);
            resvg::render(&tree, Transform::from_scale(sx, sy), &mut pixmap.as_mut());

            // Convert tiny-skia premultiplied RGBA -> CoreVideo 32BGRA.
            for (dst, src) in bgra.as_chunks_mut::<4>().0.iter_mut().zip(pixmap.data().as_chunks::<4>().0.iter()) {
                dst[0] = src[2];
                dst[1] = src[1];
                dst[2] = src[0];
                dst[3] = src[3];
            }
            writer.append_bgra(&bgra, global_frame)?;
            global_frame += 1;
        }
    }

    writer.finish()?;

    let encoded = fs::read(out_path).map_err(|e| format!("failed to read finished MP4 {}: {e}", out_path.display()))?;
    let sha256 = v_dolly::gfx::raster::image_io::sha256_hex(&encoded);
    Ok(VideoMp4ExportReceipt {
        bytes: encoded.len(),
        sha256,
        frames: global_frame as u32,
        duration_secs: f64::from(global_frame as u32) / f64::from(fps),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn export_project_mp4_writes_valid_h264_mp4() {
        let dir = tempfile::tempdir().expect("tempdir");
        let project_root = dir.path().join("demo-video");
        v_dolly::init_project_dir(&project_root, Some("MP4 Smoke Test")).expect("init project");

        let out_mp4 = dir.path().join("out/demo.mp4");
        let receipt = export_project_mp4(
            &project_root,
            VideoMp4ExportOptions {
                entry: Some("scenes/intro.js".to_owned()),
                fps: Some(10.0),
                width: Some(320),
                height: Some(180),
                dark: false,
            },
            &out_mp4,
        )
        .expect("export mp4 via AVAssetWriter");

        assert_eq!(receipt.frames, 30);
        assert!(receipt.bytes > 1024, "expected non-trivial MP4 size, got {}", receipt.bytes);
        assert_eq!(receipt.sha256.len(), 64);

        let raw = fs::read(&out_mp4).expect("read exported mp4");
        assert!(raw.len() > 16 && &raw[4..8] == b"ftyp", "exported file must have ISO BMFF ftyp header");
    }
}
