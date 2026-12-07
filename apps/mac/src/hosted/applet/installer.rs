//! Pure-Rust macOS `.app` bundle and `.icns` icon generator for note applets.

use std::ffi::OsStr;
use std::fmt;
use std::os::unix::fs::PermissionsExt as _;
use std::path::{Path, PathBuf};
use std::process::ExitStatus;

use image::{ImageEncoder as _, Rgba, RgbaImage};
use vibevalley_protocol::NoteType;

use super::{AppletInfo, AppletInstallRequest, AppletOpenResult, AppletRemoveResult, apps_dir};
use crate::platform::env::{PlistDict, xml_escape};
use crate::platform::host::HostFileError;

#[derive(Debug)]
pub enum AppletError {
    ShimNotFound,
    ShimMissing(PathBuf),
    EmptyNoteId,
    IconEncode(image::ImageError),
    IconSizeOverflow(&'static str),
    BundleOutsideRoot {
        root: PathBuf,
        path: PathBuf,
    },
    NonAppBundle(PathBuf),
    ForeignBundleIdentifier(String),
    Io(std::io::Error),
    PathIo {
        action: &'static str,
        path: PathBuf,
        source: std::io::Error,
    },
    LabeledIo {
        action: &'static str,
        source: std::io::Error,
    },
    CodesignFailed {
        path: PathBuf,
        status: ExitStatus,
    },
    NotInstalled(String),
    HostOpen(HostFileError),
    NoteRpc(String),
    EmptyNotePayload,
    DecodeNote(serde_json::Error),
    AttachCancelled,
}

impl fmt::Display for AppletError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::ShimNotFound => f.write_str("VibeValleyShim binary not found (checked VIBEVALLEY_SHIM_BIN, app bundle sibling, and apps/shim/.build)"),
            Self::ShimMissing(path) => write!(f, "VibeValleyShim binary missing: {}", path.display()),
            Self::EmptyNoteId => f.write_str("noteId cannot be empty"),
            Self::IconEncode(err) => write!(f, "encode applet icon png: {err}"),
            Self::IconSizeOverflow(what) => f.write_str(what),
            Self::BundleOutsideRoot { root, path } => write!(f, "refusing to delete bundle outside {}: {}", root.display(), path.display()),
            Self::NonAppBundle(path) => write!(f, "refusing to delete non-.app path: {}", path.display()),
            Self::ForeignBundleIdentifier(id) => write!(f, "refusing to uninstall bundle without {BUNDLE_ID_PREFIX} identifier: {id:?}"),
            Self::Io(err) => write!(f, "{err}"),
            Self::PathIo { action, path, source } => write!(f, "{action} {}: {source}", path.display()),
            Self::LabeledIo { action, source } => write!(f, "{action}: {source}"),
            Self::CodesignFailed { path, status } => write!(f, "codesign {} failed with {status}", path.display()),
            Self::NotInstalled(note_id) => write!(f, "applet for note {note_id} is not installed"),
            Self::HostOpen(err) => write!(f, "{err}"),
            Self::NoteRpc(msg) => f.write_str(msg),
            Self::EmptyNotePayload => f.write_str("note.get returned empty payload"),
            Self::DecodeNote(err) => write!(f, "decode note.get: {err}"),
            Self::AttachCancelled => f.write_str("attach cancelled"),
        }
    }
}

impl std::error::Error for AppletError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::IconEncode(err) => Some(err),
            Self::Io(err) | Self::PathIo { source: err, .. } | Self::LabeledIo { source: err, .. } => Some(err),
            Self::HostOpen(err) => Some(err),
            Self::DecodeNote(err) => Some(err),
            _ => None,
        }
    }
}

impl From<std::io::Error> for AppletError {
    fn from(err: std::io::Error) -> Self {
        Self::Io(err)
    }
}

impl From<serde_json::Error> for AppletError {
    fn from(err: serde_json::Error) -> Self {
        Self::DecodeNote(err)
    }
}

impl From<HostFileError> for AppletError {
    fn from(err: HostFileError) -> Self {
        Self::HostOpen(err)
    }
}

pub const BUNDLE_ID_PREFIX: &str = "dev.vibevalley.applet.";
const SHIM_EXECUTABLE_NAME: &str = "VibeValleyShim";
const ICON_FILE_NAME: &str = "AppIcon.icns";
const LSREGISTER_PATH: &str = "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/LaunchServices.framework/Versions/A/Support/lsregister";
const ICON_SIZE: u32 = 512;

pub fn bundle_id_for(note_id: &str) -> String {
    let mut sanitized = String::with_capacity(note_id.len());
    let mut prev_dash = false;
    for ch in note_id.chars() {
        if ch.is_ascii_alphanumeric() {
            sanitized.push(ch.to_ascii_lowercase());
            prev_dash = false;
        } else if !prev_dash && !sanitized.is_empty() {
            sanitized.push('-');
            prev_dash = true;
        }
    }
    while sanitized.ends_with('-') {
        sanitized.pop();
    }
    if sanitized.is_empty() {
        sanitized.push_str("applet");
    }
    format!("{BUNDLE_ID_PREFIX}{sanitized}")
}

pub fn sanitize_app_name(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len());
    for ch in raw.trim().chars() {
        if matches!(ch, '/' | '\\' | ':' | '\0') || ch.is_control() {
            out.push('-');
        } else {
            out.push(ch);
        }
    }
    let trimmed = out.trim().trim_start_matches('.').trim();
    if trimmed.is_empty() || trimmed == "." || trimmed == ".." {
        "VibeValley Applet".to_string()
    } else {
        trimmed.to_string()
    }
}

pub fn resolve_shim_binary() -> Result<PathBuf, AppletError> {
    let exe = std::env::current_exe().ok();
    resolve_shim_binary_from(
        vibevalley_env::env::var_os("VIBEVALLEY_SHIM_BIN").as_deref(),
        exe.as_deref(),
        Path::new(env!("CARGO_MANIFEST_DIR")),
    )
}

pub(crate) fn resolve_shim_binary_from(env_bin: Option<&OsStr>, current_exe: Option<&Path>, manifest_dir: &Path) -> Result<PathBuf, AppletError> {
    let apps_root = manifest_dir.parent();
    let candidates = [
        env_bin.filter(|v| !v.is_empty()).map(PathBuf::from),
        current_exe.and_then(Path::parent).map(|dir| dir.join(SHIM_EXECUTABLE_NAME)),
        apps_root.map(|apps| apps.join("shim/.build/release").join(SHIM_EXECUTABLE_NAME)),
        apps_root.map(|apps| apps.join("shim/.build/debug").join(SHIM_EXECUTABLE_NAME)),
    ];
    candidates.into_iter().flatten().find(|p| p.is_file()).ok_or(AppletError::ShimNotFound)
}

pub fn host_app_path() -> PathBuf {
    let Ok(exe) = std::env::current_exe() else {
        return PathBuf::new();
    };
    host_app_path_from(&exe)
}

pub(crate) fn host_app_path_from(exe: &Path) -> PathBuf {
    exe.to_str()
        .and_then(crate::platform::env::bundle_of)
        .map(PathBuf::from)
        .unwrap_or_else(|| exe.to_path_buf())
}

#[derive(Clone, Copy)]
struct TilePalette {
    top: [u8; 3],
    bottom: [u8; 3],
    emblem: [u8; 3],
}

fn palette_for(note_type: &str) -> TilePalette {
    match NoteType::parse(note_type) {
        Some(NoteType::Doc) => TilePalette {
            top: [76, 132, 232],
            bottom: [45, 92, 188],
            emblem: [255, 255, 255],
        },
        Some(NoteType::Base) => TilePalette {
            top: [54, 162, 86],
            bottom: [32, 118, 58],
            emblem: [255, 255, 255],
        },
        Some(NoteType::Canvas) => TilePalette {
            top: [234, 168, 52],
            bottom: [188, 122, 24],
            emblem: [255, 255, 255],
        },
        Some(NoteType::Media) => TilePalette {
            top: [168, 92, 224],
            bottom: [118, 52, 178],
            emblem: [255, 255, 255],
        },
        None => TilePalette {
            top: [92, 142, 98],
            bottom: [58, 102, 64],
            emblem: [255, 255, 255],
        },
    }
}

fn rounded_rect_sdf(px: f32, py: f32, half_extent: f32, radius: f32) -> f32 {
    let qx = px.abs() - (half_extent - radius);
    let qy = py.abs() - (half_extent - radius);
    let out_dist = (qx.max(0.0).powi(2) + qy.max(0.0).powi(2)).sqrt();
    let in_dist = qx.max(qy).min(0.0);
    out_dist + in_dist - radius
}

fn blend(dst: &mut [u8; 4], src: [u8; 3], alpha: f32) {
    let a = alpha.clamp(0.0, 1.0);
    if a <= 0.0 {
        return;
    }
    let inv = 1.0 - a;
    dst[0] = (dst[0] as f32 * inv + src[0] as f32 * a).round() as u8;
    dst[1] = (dst[1] as f32 * inv + src[1] as f32 * a).round() as u8;
    dst[2] = (dst[2] as f32 * inv + src[2] as f32 * a).round() as u8;
}

fn emblem_coverage(note_type: &str, nx: f32, ny: f32) -> f32 {
    let in_rect = |x0: f32, y0: f32, x1: f32, y1: f32, r: f32| -> bool {
        let cx = (x0 + x1) * 0.5;
        let cy = (y0 + y1) * 0.5;
        let hx = (x1 - x0) * 0.5;
        let hy = (y1 - y0) * 0.5;
        let qx = (nx - cx).abs() - (hx - r);
        let qy = (ny - cy).abs() - (hy - r);
        (qx.max(0.0).powi(2) + qy.max(0.0).powi(2)).sqrt() + qx.max(qy).min(0.0) - r <= 0.0
    };
    let in_circle = |cx: f32, cy: f32, r: f32| -> bool { ((nx - cx).powi(2) + (ny - cy).powi(2)).sqrt() <= r };

    let hit = match NoteType::parse(note_type) {
        Some(NoteType::Doc) => in_rect(-0.34, -0.34, 0.34, -0.22, 0.05) || in_rect(-0.34, -0.06, 0.34, 0.06, 0.05) || in_rect(-0.34, 0.22, 0.14, 0.34, 0.05),
        Some(NoteType::Base) => {
            in_rect(-0.36, -0.34, 0.36, -0.16, 0.04)
                || in_rect(-0.36, -0.08, -0.04, 0.10, 0.03)
                || in_rect(0.04, -0.08, 0.36, 0.10, 0.03)
                || in_rect(-0.36, 0.18, -0.04, 0.34, 0.03)
                || in_rect(0.04, 0.18, 0.36, 0.34, 0.03)
        }
        Some(NoteType::Canvas) => in_rect(-0.36, -0.32, 0.06, 0.06, 0.05) || in_rect(-0.04, -0.04, 0.36, 0.34, 0.05),
        Some(NoteType::Media) => (-0.24..=0.34).contains(&nx) && ny.abs() <= (0.34 - nx) * 0.62,
        None => in_circle(0.0, 0.0, 0.28),
    };
    if hit { 1.0 } else { 0.0 }
}

pub fn render_tile_rgba(note_type: &str) -> RgbaImage {
    let size = ICON_SIZE;
    let palette = palette_for(note_type);
    let mut img = RgbaImage::new(size, size);
    let half = size as f32 * 0.5;
    let tile_half = 224.0;
    let corner_radius = 96.0;
    let emblem_scale = 180.0;

    for y in 0..size {
        let py = y as f32 + 0.5 - half;
        let t = ((py + tile_half) / (2.0 * tile_half)).clamp(0.0, 1.0);
        let bg = [
            (palette.top[0] as f32 * (1.0 - t) + palette.bottom[0] as f32 * t).round() as u8,
            (palette.top[1] as f32 * (1.0 - t) + palette.bottom[1] as f32 * t).round() as u8,
            (palette.top[2] as f32 * (1.0 - t) + palette.bottom[2] as f32 * t).round() as u8,
        ];
        for x in 0..size {
            let px = x as f32 + 0.5 - half;
            let sdf = rounded_rect_sdf(px, py, tile_half, corner_radius);
            let coverage = (0.5 - sdf).clamp(0.0, 1.0);
            if coverage <= 0.0 {
                img.put_pixel(x, y, Rgba([0, 0, 0, 0]));
                continue;
            }
            let mut rgb = [bg[0], bg[1], bg[2], (coverage * 255.0).round() as u8];
            // Subtle inner top/edge sheen for macOS icon depth.
            if sdf > -4.0 {
                let rim = ((sdf + 4.0) / 4.0).clamp(0.0, 1.0);
                blend(&mut rgb, [255, 255, 255], rim * 0.22);
            }
            // 2x2 subpixel sample for crisp anti-aliased emblem.
            let mut cov = 0.0;
            for sy in [-0.25f32, 0.25] {
                for sx in [-0.25f32, 0.25] {
                    cov += emblem_coverage(note_type, (px + sx) / emblem_scale, (py + sy) / emblem_scale);
                }
            }
            cov *= 0.25;
            if cov > 0.0 {
                blend(&mut rgb, palette.emblem, cov * 0.96);
            }
            img.put_pixel(x, y, Rgba(rgb));
        }
    }
    img
}

pub fn encode_icns(image: &RgbaImage) -> Result<Vec<u8>, AppletError> {
    let mut png = Vec::new();
    let encoder = image::codecs::png::PngEncoder::new(&mut png);
    encoder
        .write_image(image.as_raw(), image.width(), image.height(), image::ExtendedColorType::Rgba8)
        .map_err(AppletError::IconEncode)?;

    let chunk_len = u32::try_from(8 + png.len()).map_err(|_| AppletError::IconSizeOverflow("icon PNG exceeds u32 chunk limit"))?;
    let total_len = u32::try_from(8 + 8 + png.len()).map_err(|_| AppletError::IconSizeOverflow("icon ICNS exceeds u32 total limit"))?;
    let mut out = Vec::with_capacity(total_len as usize);
    out.extend_from_slice(b"icns");
    out.extend_from_slice(&total_len.to_be_bytes());
    out.extend_from_slice(b"ic09");
    out.extend_from_slice(&chunk_len.to_be_bytes());
    out.extend_from_slice(&png);
    Ok(out)
}

pub fn build_icns(note_type: &str) -> Result<Vec<u8>, AppletError> {
    let img = render_tile_rgba(note_type);
    encode_icns(&img)
}

pub struct InfoPlistParams<'a> {
    pub bundle_id: &'a str,
    pub app_name: &'a str,
    pub note_id: &'a str,
    pub note_type: &'a str,
    pub server_home: &'a Path,
    pub channel: &'a str,
    pub host_app_path: &'a Path,
    pub always_on_top: bool,
}

pub fn build_info_plist(params: &InfoPlistParams<'_>) -> String {
    let bundle_id = xml_escape(params.bundle_id);
    let app_name = xml_escape(params.app_name);
    let note_id = xml_escape(params.note_id);
    let note_type = xml_escape(params.note_type);
    let server_home = xml_escape(&params.server_home.to_string_lossy());
    let channel = xml_escape(params.channel);
    let host_app_path = xml_escape(&params.host_app_path.to_string_lossy());
    let on_top_tag = if params.always_on_top { "<true/>" } else { "<false/>" };

    format!(
        r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key>
  <string>{bundle_id}</string>
  <key>CFBundleName</key>
  <string>{app_name}</string>
  <key>CFBundleDisplayName</key>
  <string>{app_name}</string>
  <key>CFBundleExecutable</key>
  <string>{SHIM_EXECUTABLE_NAME}</string>
  <key>CFBundleIconFile</key>
  <string>{ICON_FILE_NAME}</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>1.0</string>
  <key>CFBundleVersion</key>
  <string>1</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>VVNoteId</key>
  <string>{note_id}</string>
  <key>VVNoteType</key>
  <string>{note_type}</string>
  <key>VVServerHome</key>
  <string>{server_home}</string>
  <key>VVChannel</key>
  <string>{channel}</string>
  <key>VVHostAppPath</key>
  <string>{host_app_path}</string>
  <key>VVAlwaysOnTop</key>
  {on_top_tag}
</dict>
</plist>
"#
    )
}

fn read_bundle_info(bundle_path: &Path) -> Option<AppletInfo> {
    let plist_path = bundle_path.join("Contents/Info.plist");
    let raw = std::fs::read_to_string(&plist_path).ok()?;
    let fields = PlistDict::parse(&raw);
    let bundle_id = fields.string("CFBundleIdentifier")?.to_owned();
    if !bundle_id.starts_with(BUNDLE_ID_PREFIX) {
        return None;
    }
    let note_id = fields.string("VVNoteId")?.to_owned();
    let note_type = fields.string("VVNoteType").unwrap_or_default().to_owned();
    let app_name = fields
        .string("CFBundleDisplayName")
        .or_else(|| fields.string("CFBundleName"))
        .map(str::to_owned)
        .unwrap_or_else(|| bundle_path.file_stem().map(|s| s.to_string_lossy().into_owned()).unwrap_or_default());
    Some(AppletInfo {
        note_id,
        note_type,
        app_name,
        bundle_id,
        bundle_path: bundle_path.to_string_lossy().into_owned(),
        always_on_top: fields.bool("VVAlwaysOnTop"),
        installed: true,
    })
}

fn verify_safe_applet_bundle(apps_root: &Path, bundle_path: &Path) -> Result<(), AppletError> {
    if bundle_path.parent() != Some(apps_root) {
        return Err(AppletError::BundleOutsideRoot {
            root: apps_root.to_path_buf(),
            path: bundle_path.to_path_buf(),
        });
    }
    let is_app = bundle_path.extension().is_some_and(|ext| ext.eq_ignore_ascii_case("app"));
    if !is_app {
        return Err(AppletError::NonAppBundle(bundle_path.to_path_buf()));
    }
    let plist_path = bundle_path.join("Contents/Info.plist");
    let raw = std::fs::read_to_string(&plist_path).map_err(|source| AppletError::PathIo {
        action: "read",
        path: plist_path.clone(),
        source,
    })?;
    let fields = PlistDict::parse(&raw);
    let bundle_id = fields.string("CFBundleIdentifier").unwrap_or_default();
    if !bundle_id.starts_with(BUNDLE_ID_PREFIX) {
        return Err(AppletError::ForeignBundleIdentifier(bundle_id.to_owned()));
    }
    Ok(())
}

pub fn list_installed() -> Result<Vec<AppletInfo>, AppletError> {
    list_installed_in(&apps_dir())
}

pub(crate) fn list_installed_in(apps_root: &Path) -> Result<Vec<AppletInfo>, AppletError> {
    if !apps_root.exists() {
        return Ok(Vec::new());
    }
    let entries = std::fs::read_dir(apps_root).map_err(|source| AppletError::PathIo {
        action: "read",
        path: apps_root.to_path_buf(),
        source,
    })?;
    let mut out = Vec::new();
    for entry in entries.flatten() {
        let path = entry.path();
        if path.is_dir()
            && path.extension().is_some_and(|ext| ext.eq_ignore_ascii_case("app"))
            && let Some(info) = read_bundle_info(&path)
        {
            out.push(info);
        }
    }
    out.sort_by(|a, b| a.app_name.cmp(&b.app_name).then_with(|| a.note_id.cmp(&b.note_id)));
    Ok(out)
}

pub fn install(req: &AppletInstallRequest) -> Result<AppletInfo, AppletError> {
    let shim_bin = resolve_shim_binary()?;
    let apps_root = apps_dir();
    let server_home = crate::hosted::server_home();
    let channel = vibevalley_env::home::current_channel().as_str();
    let host_app = host_app_path();
    install_in(&apps_root, &shim_bin, &server_home, channel, &host_app, req, true)
}

pub(crate) fn install_in(
    apps_root: &Path,
    shim_bin: &Path,
    server_home: &Path,
    channel: &str,
    host_app: &Path,
    req: &AppletInstallRequest,
    register_launch_services: bool,
) -> Result<AppletInfo, AppletError> {
    if req.note_id.trim().is_empty() {
        return Err(AppletError::EmptyNoteId);
    }
    if !shim_bin.is_file() {
        return Err(AppletError::ShimMissing(shim_bin.to_path_buf()));
    }
    std::fs::create_dir_all(apps_root).map_err(|source| AppletError::PathIo {
        action: "create",
        path: apps_root.to_path_buf(),
        source,
    })?;

    let app_name = sanitize_app_name(&req.app_name);
    let bundle_id = bundle_id_for(&req.note_id);
    let bundle_path = apps_root.join(format!("{app_name}.app"));

    // Remove any previously installed bundle for the same note (e.g. after rename) once verified.
    for existing in list_installed_in(apps_root)? {
        if existing.note_id == req.note_id {
            let old_path = PathBuf::from(&existing.bundle_path);
            if old_path != bundle_path {
                verify_safe_applet_bundle(apps_root, &old_path)?;
                std::fs::remove_dir_all(&old_path).map_err(|source| AppletError::PathIo {
                    action: "remove old bundle",
                    path: old_path.clone(),
                    source,
                })?;
            }
        }
    }

    if bundle_path.exists() {
        // Never overwrite an unrelated .app bundle that happens to share the display name.
        verify_safe_applet_bundle(apps_root, &bundle_path)?;
        std::fs::remove_dir_all(&bundle_path).map_err(|source| AppletError::PathIo {
            action: "replace",
            path: bundle_path.clone(),
            source,
        })?;
    }

    let macos_dir = bundle_path.join("Contents/MacOS");
    let resources_dir = bundle_path.join("Contents/Resources");
    std::fs::create_dir_all(&macos_dir).map_err(|source| AppletError::PathIo {
        action: "create",
        path: macos_dir.clone(),
        source,
    })?;
    std::fs::create_dir_all(&resources_dir).map_err(|source| AppletError::PathIo {
        action: "create",
        path: resources_dir.clone(),
        source,
    })?;

    let dst_shim = macos_dir.join(SHIM_EXECUTABLE_NAME);
    std::fs::copy(shim_bin, &dst_shim).map_err(|source| AppletError::PathIo {
        action: "copy shim to",
        path: dst_shim.clone(),
        source,
    })?;
    let mut perms = std::fs::metadata(&dst_shim)?.permissions();
    perms.set_mode(0o755);
    std::fs::set_permissions(&dst_shim, perms).map_err(|source| AppletError::PathIo {
        action: "chmod",
        path: dst_shim.clone(),
        source,
    })?;

    let icns = build_icns(&req.note_type)?;
    std::fs::write(resources_dir.join(ICON_FILE_NAME), icns).map_err(|source| AppletError::LabeledIo { action: "write icon", source })?;

    let plist = build_info_plist(&InfoPlistParams {
        bundle_id: &bundle_id,
        app_name: &app_name,
        note_id: &req.note_id,
        note_type: &req.note_type,
        server_home,
        channel,
        host_app_path: host_app,
        always_on_top: req.always_on_top,
    });
    std::fs::write(bundle_path.join("Contents/Info.plist"), plist).map_err(|source| AppletError::LabeledIo {
        action: "write Info.plist",
        source,
    })?;

    let status = std::process::Command::new("codesign")
        .args(["--force", "--sign", "-"])
        .arg(&bundle_path)
        .status()
        .map_err(|source| AppletError::PathIo {
            action: "codesign",
            path: bundle_path.clone(),
            source,
        })?;
    if !status.success() {
        return Err(AppletError::CodesignFailed { path: bundle_path, status });
    }

    if register_launch_services && Path::new(LSREGISTER_PATH).is_file() {
        let _ = std::process::Command::new(LSREGISTER_PATH).arg("-f").arg(&bundle_path).output();
    }

    Ok(AppletInfo {
        note_id: req.note_id.clone(),
        note_type: req.note_type.clone(),
        app_name,
        bundle_id,
        bundle_path: bundle_path.to_string_lossy().into_owned(),
        always_on_top: req.always_on_top,
        installed: true,
    })
}

pub fn uninstall(note_id: &str) -> Result<AppletRemoveResult, AppletError> {
    uninstall_in(&apps_dir(), note_id)
}

pub(crate) fn uninstall_in(apps_root: &Path, note_id: &str) -> Result<AppletRemoveResult, AppletError> {
    if !apps_root.exists() {
        return Ok(AppletRemoveResult {
            removed: false,
            bundle_path: None,
        });
    }
    let entries = std::fs::read_dir(apps_root).map_err(|source| AppletError::PathIo {
        action: "read",
        path: apps_root.to_path_buf(),
        source,
    })?;
    let mut removed_path = None;
    for entry in entries.flatten() {
        let path = entry.path();
        if !path.is_dir() || !path.extension().is_some_and(|ext| ext.eq_ignore_ascii_case("app")) {
            continue;
        }
        let plist_path = path.join("Contents/Info.plist");
        let Ok(raw) = std::fs::read_to_string(&plist_path) else {
            continue;
        };
        let fields = PlistDict::parse(&raw);
        if fields.string("VVNoteId") == Some(note_id) {
            verify_safe_applet_bundle(apps_root, &path)?;
            std::fs::remove_dir_all(&path).map_err(|source| AppletError::PathIo {
                action: "remove",
                path: path.clone(),
                source,
            })?;
            removed_path = Some(path.to_string_lossy().into_owned());
        }
    }
    Ok(AppletRemoveResult {
        removed: removed_path.is_some(),
        bundle_path: removed_path,
    })
}

pub fn open_installed(note_id: &str) -> Result<AppletOpenResult, AppletError> {
    open_installed_in(&apps_dir(), note_id)
}

pub(crate) fn open_installed_in(apps_root: &Path, note_id: &str) -> Result<AppletOpenResult, AppletError> {
    let found = list_installed_in(apps_root)?
        .into_iter()
        .find(|info| info.note_id == note_id)
        .ok_or_else(|| AppletError::NotInstalled(note_id.to_owned()))?;
    crate::platform::host::open(Path::new(&found.bundle_path))?;
    Ok(AppletOpenResult {
        opened: true,
        bundle_path: found.bundle_path,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fake_shim_binary(dir: &Path) -> PathBuf {
        // Minimal valid Mach-O or shell script so `codesign --force --sign -` succeeds on macOS.
        let path = dir.join(SHIM_EXECUTABLE_NAME);
        std::fs::write(&path, b"#!/bin/sh\nexit 0\n").unwrap();
        let mut perms = std::fs::metadata(&path).unwrap().permissions();
        perms.set_mode(0o755);
        std::fs::set_permissions(&path, perms).unwrap();
        path
    }

    #[test]
    fn bundle_id_and_app_name_sanitize_cleanly() {
        assert_eq!(bundle_id_for("Art_123/Foo"), "dev.vibevalley.applet.art-123-foo");
        assert_eq!(bundle_id_for("..."), "dev.vibevalley.applet.applet");
        assert_eq!(sanitize_app_name("  ..Design / Spec: v2  "), "Design - Spec- v2");
        assert_eq!(sanitize_app_name("..."), "VibeValley Applet");
    }

    #[test]
    fn icns_encoder_produces_valid_ic09_container_for_every_note_type() {
        for kind in NoteType::ALL {
            let icns = build_icns(kind.as_str()).unwrap();
            assert_eq!(&icns[0..4], b"icns");
            let total_len = u32::from_be_bytes(icns[4..8].try_into().unwrap()) as usize;
            assert_eq!(total_len, icns.len());
            assert_eq!(&icns[8..12], b"ic09");
            let chunk_len = u32::from_be_bytes(icns[12..16].try_into().unwrap()) as usize;
            assert_eq!(chunk_len, icns.len() - 8);
            let decoded = image::load_from_memory_with_format(&icns[16..], image::ImageFormat::Png).unwrap();
            assert_eq!(decoded.width(), 512);
            assert_eq!(decoded.height(), 512);
        }
    }

    #[test]
    fn info_plist_escapes_xml_and_roundtrips_all_custom_keys() {
        let xml = build_info_plist(&InfoPlistParams {
            bundle_id: "dev.vibevalley.applet.art-1",
            app_name: "R&D <Spec> \"v1\"",
            note_id: "note-1",
            note_type: "doc",
            server_home: Path::new("/tmp/vv home/.vibevalley-dev"),
            channel: "dev",
            host_app_path: Path::new("/Applications/VibeValley.app"),
            always_on_top: true,
        });
        assert!(xml.contains("<string>R&amp;D &lt;Spec&gt; &quot;v1&quot;</string>"));
        let fields = PlistDict::parse(&xml);
        assert_eq!(fields.string("CFBundleIdentifier"), Some("dev.vibevalley.applet.art-1"));
        assert_eq!(fields.string("CFBundleDisplayName"), Some("R&D <Spec> \"v1\""));
        assert_eq!(fields.string("CFBundleExecutable"), Some("VibeValleyShim"));
        assert_eq!(fields.string("CFBundleIconFile"), Some("AppIcon.icns"));
        assert_eq!(fields.string("VVNoteId"), Some("note-1"));
        assert_eq!(fields.string("VVNoteType"), Some("doc"));
        assert_eq!(fields.string("VVServerHome"), Some("/tmp/vv home/.vibevalley-dev"));
        assert_eq!(fields.string("VVChannel"), Some("dev"));
        assert_eq!(fields.string("VVHostAppPath"), Some("/Applications/VibeValley.app"));
        assert!(fields.bool("VVAlwaysOnTop"));
    }

    #[test]
    fn resolve_shim_binary_respects_precedence() {
        let tmp = tempfile::tempdir().unwrap();
        let env_bin = tmp.path().join("env/VibeValleyShim");
        let sibling_dir = tmp.path().join("exe");
        let sibling_bin = sibling_dir.join("VibeValleyShim");
        let exe_path = sibling_dir.join("vibevalley-mac");
        let manifest_dir = tmp.path().join("repo/apps/mac");
        let release_bin = tmp.path().join("repo/apps/shim/.build/release/VibeValleyShim");
        let debug_bin = tmp.path().join("repo/apps/shim/.build/debug/VibeValleyShim");

        for p in [&env_bin, &sibling_bin, &release_bin, &debug_bin] {
            std::fs::create_dir_all(p.parent().unwrap()).unwrap();
            std::fs::write(p, b"shim").unwrap();
        }
        std::fs::create_dir_all(&manifest_dir).unwrap();

        assert_eq!(
            resolve_shim_binary_from(Some(env_bin.as_os_str()), Some(&exe_path), &manifest_dir).unwrap(),
            env_bin
        );
        assert_eq!(resolve_shim_binary_from(None, Some(&exe_path), &manifest_dir).unwrap(), sibling_bin);
        std::fs::remove_file(&sibling_bin).unwrap();
        assert_eq!(resolve_shim_binary_from(None, Some(&exe_path), &manifest_dir).unwrap(), release_bin);
        std::fs::remove_file(&release_bin).unwrap();
        assert_eq!(resolve_shim_binary_from(None, Some(&exe_path), &manifest_dir).unwrap(), debug_bin);
        std::fs::remove_file(&debug_bin).unwrap();
        assert!(resolve_shim_binary_from(None, Some(&exe_path), &manifest_dir).is_err());
    }

    #[test]
    fn install_list_rename_and_uninstall_work_in_temp_dir() {
        let tmp = tempfile::tempdir().unwrap();
        let shim_dir = tmp.path().join("shim");
        std::fs::create_dir_all(&shim_dir).unwrap();
        let shim_bin = fake_shim_binary(&shim_dir);
        let apps_root = tmp.path().join("apps");
        let server_home = tmp.path().join("home");
        let host_app = Path::new("/Applications/VibeValley.app");

        let first = install_in(
            &apps_root,
            &shim_bin,
            &server_home,
            "dev",
            host_app,
            &AppletInstallRequest {
                note_id: "art-42".into(),
                note_type: "canvas".into(),
                app_name: "System Canvas".into(),
                always_on_top: false,
            },
            false,
        )
        .unwrap();
        assert!(Path::new(&first.bundle_path).join("Contents/MacOS/VibeValleyShim").is_file());
        assert!(Path::new(&first.bundle_path).join("Contents/Resources/AppIcon.icns").is_file());
        assert_eq!(list_installed_in(&apps_root).unwrap(), vec![first.clone()]);

        // Reinstall with new display name removes old bundle.
        let renamed = install_in(
            &apps_root,
            &shim_bin,
            &server_home,
            "dev",
            host_app,
            &AppletInstallRequest {
                note_id: "art-42".into(),
                note_type: "canvas".into(),
                app_name: "Renamed Canvas".into(),
                always_on_top: true,
            },
            false,
        )
        .unwrap();
        assert!(!Path::new(&first.bundle_path).exists());
        assert!(Path::new(&renamed.bundle_path).exists());
        assert_eq!(list_installed_in(&apps_root).unwrap(), vec![renamed.clone()]);

        let removed = uninstall_in(&apps_root, "art-42").unwrap();
        assert!(removed.removed);
        assert_eq!(removed.bundle_path.as_deref(), Some(renamed.bundle_path.as_str()));
        assert!(list_installed_in(&apps_root).unwrap().is_empty());
    }

    #[test]
    fn uninstall_refuses_foreign_bundle_without_applet_prefix() {
        let tmp = tempfile::tempdir().unwrap();
        let apps_root = tmp.path().join("apps");
        let foreign_app = apps_root.join("Foreign.app");
        std::fs::create_dir_all(foreign_app.join("Contents")).unwrap();
        let foreign_plist = build_info_plist(&InfoPlistParams {
            bundle_id: "com.example.other",
            app_name: "Foreign",
            note_id: "art-foreign",
            note_type: "doc",
            server_home: tmp.path(),
            channel: "dev",
            host_app_path: Path::new("/Applications/VibeValley.app"),
            always_on_top: false,
        });
        std::fs::write(foreign_app.join("Contents/Info.plist"), foreign_plist).unwrap();

        let err = uninstall_in(&apps_root, "art-foreign").unwrap_err();
        assert!(err.to_string().contains("refusing to uninstall"), "unexpected error: {err}");
        assert!(foreign_app.exists(), "foreign app bundle must never be deleted");
    }
}
