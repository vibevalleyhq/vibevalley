//! Pure-Rust local directory Dolly video project scanner, scaffolder, and safe file I/O.
//!
//! Mirrors `/code`'s local-folder workflow: every Dolly video project is a plain directory on disk
//! (`dolly.json` manifest + `scenes/*.js|*.json` + `audio/` + `assets/`), Git-friendly and directly
//! editable by both humans and coding agents.

use std::fs;
use std::path::{Component, Path, PathBuf};
use std::time::UNIX_EPOCH;

use serde::{Deserialize, Serialize};

use crate::error::DollyError;

const MAX_TEXT_FILE_BYTES: u64 = 2 * 1024 * 1024;
const MAX_SCAN_DEPTH: usize = 4;
const MAX_SCAN_FILES: usize = 512;

/// Runtime backend used to evaluate and render a local Dolly video project.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum DollyProjectEngineKind {
    /// Lightweight standalone `dolly.json` + JS/JSON poster/motion scenes (`rquickjs` + `resvg`).
    #[default]
    Standalone,
    /// Full Dolly TypeScript/TSX motion project (`project.tsx` + Metal GPU + 3D + Web Audio via `libDollyEngine.dylib`).
    DollyTsx,
}

/// Classification of a file inside a local Dolly project directory.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum DollyProjectFileKind {
    Manifest,
    Script,
    Spec,
    Audio,
    Asset,
    Other,
}

/// One scene segment in `dolly.json`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollySceneEntry {
    pub id: String,
    pub label: String,
    pub file: String,
    #[serde(default)]
    pub start_secs: f64,
    #[serde(default = "default_scene_duration")]
    pub duration_secs: f64,
}

/// One audio track entry in `dolly.json`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyAudioTrackEntry {
    pub id: String,
    pub label: String,
    pub file: String,
    #[serde(default)]
    pub start_secs: f64,
    #[serde(default = "default_audio_gain")]
    pub gain: f64,
}

fn default_version() -> u32 {
    1
}
fn default_width() -> u32 {
    1280
}
fn default_height() -> u32 {
    720
}
fn default_fps() -> f64 {
    30.0
}
fn default_scene_duration() -> f64 {
    3.0
}
fn default_audio_gain() -> f64 {
    1.0
}

/// Project manifest stored in `<root>/dolly.json`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyProjectManifest {
    #[serde(default = "default_version")]
    pub version: u32,
    pub name: String,
    #[serde(default = "default_width")]
    pub width: u32,
    #[serde(default = "default_height")]
    pub height: u32,
    #[serde(default = "default_fps")]
    pub fps: f64,
    #[serde(default = "default_scene_duration")]
    pub duration_secs: f64,
    #[serde(default)]
    pub entry: String,
    #[serde(default)]
    pub scenes: Vec<DollySceneEntry>,
    #[serde(default)]
    pub audio_tracks: Vec<DollyAudioTrackEntry>,
}

/// Metadata for a discovered file inside a local Dolly project directory.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyProjectFile {
    pub path: String,
    pub name: String,
    pub kind: DollyProjectFileKind,
    pub bytes: u64,
    pub modified_ms: u64,
}

/// Summary of one local Dolly video project inside a workspace videos folder.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyProjectSummary {
    pub root: String,
    pub name: String,
    pub has_manifest: bool,
    pub modified_ms: u64,
}

/// Complete scanned snapshot of a local Dolly video project directory.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyProjectSnapshot {
    pub root: String,
    pub name: String,
    pub has_manifest: bool,
    #[serde(default)]
    pub engine_kind: DollyProjectEngineKind,
    pub manifest: DollyProjectManifest,
    pub files: Vec<DollyProjectFile>,
    pub active_entry: Option<String>,
    #[serde(default)]
    pub audio_wav: Option<String>,
}

fn classify_file(rel: &str) -> DollyProjectFileKind {
    if rel == "dolly.json" || rel == "project.meta" {
        return DollyProjectFileKind::Manifest;
    }
    let ext = Path::new(rel)
        .extension()
        .and_then(|s| s.to_str())
        .map(str::to_ascii_lowercase)
        .unwrap_or_default();
    match ext.as_str() {
        "meta" => DollyProjectFileKind::Manifest,
        "js" | "mjs" | "cjs" | "ts" | "tsx" => DollyProjectFileKind::Script,
        "json" => DollyProjectFileKind::Spec,
        "wav" | "mp3" | "m4a" | "ogg" | "flac" => DollyProjectFileKind::Audio,
        "png" | "jpg" | "jpeg" | "webp" | "svg" | "mp4" | "mov" | "ttf" | "otf" | "metal" => DollyProjectFileKind::Asset,
        _ => DollyProjectFileKind::Other,
    }
}

fn should_skip_dir(name: &str) -> bool {
    name.starts_with('.') || matches!(name, "node_modules" | "target" | "dist" | "build")
}

fn walk_dir(root: &Path, current: &Path, depth: usize, out: &mut Vec<DollyProjectFile>) -> Result<(), DollyError> {
    if depth > MAX_SCAN_DEPTH || out.len() >= MAX_SCAN_FILES {
        return Ok(());
    }
    let rd = fs::read_dir(current).map_err(|e| DollyError::io(format!("failed to read directory {}", current.display()), e))?;
    let mut entries: Vec<_> = rd.filter_map(Result::ok).collect();
    entries.sort_by_key(|e| e.file_name());

    for entry in entries {
        if out.len() >= MAX_SCAN_FILES {
            break;
        }
        let path = entry.path();
        let file_name = entry.file_name().to_string_lossy().into_owned();
        if file_name == ".DS_Store" {
            continue;
        }
        let Ok(meta) = entry.metadata() else {
            continue;
        };
        if meta.is_dir() {
            if should_skip_dir(&file_name) {
                continue;
            }
            walk_dir(root, &path, depth + 1, out)?;
        } else if meta.is_file() {
            let Ok(rel_path) = path.strip_prefix(root) else {
                continue;
            };
            let rel = rel_path.to_string_lossy().replace('\\', "/");
            let modified_ms = meta
                .modified()
                .ok()
                .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
                .map_or(0, |d| d.as_millis() as u64);
            out.push(DollyProjectFile {
                kind: classify_file(&rel),
                name: file_name,
                path: rel,
                bytes: meta.len(),
                modified_ms,
            });
        }
    }
    Ok(())
}

/// Validates and resolves `rel_path` strictly inside `root` (prevents `..` or symlink escape).
pub fn resolve_confined_path(root: &Path, rel_path: &str, must_exist: bool) -> Result<PathBuf, DollyError> {
    let trimmed = rel_path.trim().trim_start_matches("./");
    if trimmed.is_empty() {
        return Err(DollyError::Project("project relative path must not be empty".to_owned()));
    }
    let rel = Path::new(trimmed);
    if rel.is_absolute() {
        return Err(DollyError::Project("project file path must be relative to project root".to_owned()));
    }
    for comp in rel.components() {
        match comp {
            Component::Normal(_) => {}
            _ => return Err(DollyError::Project(format!("invalid path component in `{trimmed}`"))),
        }
    }
    let canon_root = fs::canonicalize(root).map_err(|e| DollyError::io(format!("invalid project root {}", root.display()), e))?;
    let joined = canon_root.join(rel);
    if must_exist {
        let canon = fs::canonicalize(&joined).map_err(|e| DollyError::io(format!("project file `{trimmed}` not found"), e))?;
        if !canon.starts_with(&canon_root) {
            return Err(DollyError::Project(format!("path `{trimmed}` escapes project root")));
        }
        Ok(canon)
    } else {
        if let Some(parent) = joined.parent()
            && parent.exists()
        {
            let canon_parent = fs::canonicalize(parent).map_err(|e| DollyError::io("invalid parent directory", e))?;
            if !canon_parent.starts_with(&canon_root) {
                return Err(DollyError::Project(format!("path `{trimmed}` escapes project root")));
            }
        }
        Ok(joined)
    }
}

/// Scans a local folder into a [`DollyProjectSnapshot`].
pub fn scan_project_dir(root: &Path) -> Result<DollyProjectSnapshot, DollyError> {
    if !root.exists() || !root.is_dir() {
        return Err(DollyError::Project(format!("project directory does not exist: {}", root.display())));
    }
    let canon_root = fs::canonicalize(root).map_err(|e| DollyError::io(format!("failed to canonicalize {}", root.display()), e))?;
    let folder_name = canon_root
        .file_name()
        .and_then(|s| s.to_str())
        .filter(|s| !s.trim().is_empty())
        .unwrap_or("Dolly Project")
        .to_owned();

    let mut files = Vec::new();
    walk_dir(&canon_root, &canon_root, 0, &mut files)?;
    files.sort_by(|a, b| a.kind.cmp(&b.kind).then_with(|| a.path.cmp(&b.path)));

    let manifest_path = canon_root.join("dolly.json");
    let tsx_entry = if canon_root.join("project.tsx").is_file() {
        Some("project.tsx")
    } else if canon_root.join("project.ts").is_file() {
        Some("project.ts")
    } else {
        None
    };

    if let Some(entry_file) = tsx_entry {
        return scan_dolly_tsx_project(&canon_root, &folder_name, entry_file, files);
    }

    let (has_manifest, manifest) = if manifest_path.is_file() {
        let raw = fs::read_to_string(&manifest_path).map_err(|e| DollyError::io("failed to read dolly.json", e))?;
        let parsed: DollyProjectManifest = serde_json::from_str(&raw).map_err(|e| DollyError::json("invalid dolly.json", e))?;
        (true, parsed)
    } else {
        let mut scenes = Vec::new();
        let mut cursor = 0.0;
        for f in files
            .iter()
            .filter(|f| matches!(f.kind, DollyProjectFileKind::Script | DollyProjectFileKind::Spec))
        {
            let stem = Path::new(&f.name).file_stem().and_then(|s| s.to_str()).unwrap_or(&f.name).to_owned();
            scenes.push(DollySceneEntry {
                id: stem.clone(),
                label: stem,
                file: f.path.clone(),
                start_secs: cursor,
                duration_secs: 3.0,
            });
            cursor += 3.0;
        }
        let entry = scenes.first().map(|s| s.file.clone()).unwrap_or_default();
        let total = if cursor > 0.0 { cursor } else { 3.0 };
        let audio_tracks = files
            .iter()
            .filter(|f| f.kind == DollyProjectFileKind::Audio)
            .enumerate()
            .map(|(i, f)| DollyAudioTrackEntry {
                id: format!("audio-{}", i + 1),
                label: f.name.clone(),
                file: f.path.clone(),
                start_secs: 0.0,
                gain: 1.0,
            })
            .collect();
        (
            false,
            DollyProjectManifest {
                version: 1,
                name: folder_name.clone(),
                width: 1280,
                height: 720,
                fps: 30.0,
                duration_secs: total,
                entry,
                scenes,
                audio_tracks,
            },
        )
    };

    let active_entry = if !manifest.entry.is_empty() && files.iter().any(|f| f.path == manifest.entry) {
        Some(manifest.entry.clone())
    } else if let Some(first_scene) = manifest.scenes.first().filter(|s| files.iter().any(|f| f.path == s.file)) {
        Some(first_scene.file.clone())
    } else {
        files
            .iter()
            .find(|f| matches!(f.kind, DollyProjectFileKind::Script | DollyProjectFileKind::Spec))
            .map(|f| f.path.clone())
    };

    Ok(DollyProjectSnapshot {
        root: canon_root.display().to_string(),
        name: if manifest.name.trim().is_empty() {
            folder_name
        } else {
            manifest.name.clone()
        },
        has_manifest,
        engine_kind: DollyProjectEngineKind::Standalone,
        manifest,
        files,
        active_entry,
        audio_wav: None,
    })
}

fn match_scene_source_file(scene_name: &str, files: &[DollyProjectFile], fallback: &str) -> String {
    let lower = scene_name.to_ascii_lowercase();
    for f in files.iter().filter(|f| f.kind == DollyProjectFileKind::Script) {
        let stem = Path::new(&f.name).file_stem().and_then(|s| s.to_str()).unwrap_or_default().to_ascii_lowercase();
        if stem == lower || f.path.eq_ignore_ascii_case(&format!("scenes/{scene_name}.tsx")) || f.path.eq_ignore_ascii_case(&format!("scenes/{scene_name}.ts"))
        {
            return f.path.clone();
        }
    }
    fallback.to_owned()
}

fn scan_dolly_tsx_project(canon_root: &Path, folder_name: &str, entry_file: &str, files: Vec<DollyProjectFile>) -> Result<DollyProjectSnapshot, DollyError> {
    let root_str = canon_root.display().to_string();
    let audio_tracks: Vec<DollyAudioTrackEntry> = files
        .iter()
        .filter(|f| f.kind == DollyProjectFileKind::Audio)
        .enumerate()
        .map(|(i, f)| DollyAudioTrackEntry {
            id: format!("audio-{}", i + 1),
            label: f.name.clone(),
            file: f.path.clone(),
            start_secs: 0.0,
            gain: 1.0,
        })
        .collect();

    let mut width = 1920u32;
    let mut height = 1080u32;
    let mut fps = 60.0f64;
    let mut duration_secs = 10.0f64;
    let mut scenes: Vec<DollySceneEntry> = Vec::new();
    let mut audio_wav: Option<String> = None;

    if let Ok(engine) = crate::engine::shared_dolly_engine(Some(canon_root)) {
        if let Ok(info) = engine.preview_info(&root_str, Some(960)) {
            if info.width > 0 {
                width = info.width;
            }
            if info.height > 0 {
                height = info.height;
            }
            if info.fps > 0 {
                fps = info.fps as f64;
            }
            if info.seconds > 0.0 {
                duration_secs = info.seconds;
            }
            for (idx, band) in info.scenes.into_iter().enumerate() {
                let id = if band.name.trim().is_empty() {
                    format!("scene-{}", idx + 1)
                } else {
                    band.name.clone()
                };
                let file = match_scene_source_file(&id, &files, entry_file);
                scenes.push(DollySceneEntry {
                    id: id.clone(),
                    label: id,
                    file,
                    start_secs: band.start,
                    duration_secs: band.duration,
                });
            }
        }
        if let Ok(audio) = engine.preview_audio(&root_str, None)
            && audio.has_sound
        {
            audio_wav = audio.wav;
        }
    }

    if scenes.is_empty() {
        let mut cursor = 0.0;
        for f in files.iter().filter(|f| f.kind == DollyProjectFileKind::Script && f.path.starts_with("scenes/")) {
            let stem = Path::new(&f.name).file_stem().and_then(|s| s.to_str()).unwrap_or(&f.name).to_owned();
            scenes.push(DollySceneEntry {
                id: stem.clone(),
                label: stem,
                file: f.path.clone(),
                start_secs: cursor,
                duration_secs: 3.0,
            });
            cursor += 3.0;
        }
        if cursor > 0.0 {
            duration_secs = cursor;
        }
    }

    let active_entry = scenes.first().map(|s| s.file.clone()).or_else(|| Some(entry_file.to_owned()));

    Ok(DollyProjectSnapshot {
        root: root_str,
        name: folder_name.to_owned(),
        has_manifest: true,
        engine_kind: DollyProjectEngineKind::DollyTsx,
        manifest: DollyProjectManifest {
            version: 1,
            name: folder_name.to_owned(),
            width,
            height,
            fps,
            duration_secs,
            entry: entry_file.to_owned(),
            scenes,
            audio_tracks,
        },
        files,
        active_entry,
        audio_wav,
    })
}

/// Scaffolds a ready-to-play local Dolly video project folder if `dolly.json` does not yet exist.
pub fn init_project_dir(root: &Path, name: Option<&str>) -> Result<DollyProjectSnapshot, DollyError> {
    fs::create_dir_all(root).map_err(|e| DollyError::io(format!("failed to create project directory {}", root.display()), e))?;
    let manifest_path = root.join("dolly.json");
    if manifest_path.is_file() {
        return scan_project_dir(root);
    }

    let project_name = name
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToOwned::to_owned)
        .or_else(|| root.file_name().and_then(|s| s.to_str()).map(ToOwned::to_owned))
        .unwrap_or_else(|| "Dolly Video".to_owned());

    fs::create_dir_all(root.join("scenes")).map_err(|e| DollyError::io("failed to create scenes/", e))?;
    fs::create_dir_all(root.join("assets")).map_err(|e| DollyError::io("failed to create assets/", e))?;

    let manifest = DollyProjectManifest {
        version: 1,
        name: project_name.clone(),
        width: 960,
        height: 540,
        fps: 30.0,
        duration_secs: 6.0,
        entry: "scenes/intro.js".to_owned(),
        scenes: vec![
            DollySceneEntry {
                id: "intro".to_owned(),
                label: "Intro Card".to_owned(),
                file: "scenes/intro.js".to_owned(),
                start_secs: 0.0,
                duration_secs: 3.0,
            },
            DollySceneEntry {
                id: "spring".to_owned(),
                label: "Spring Trio".to_owned(),
                file: "scenes/spring.js".to_owned(),
                start_secs: 3.0,
                duration_secs: 3.0,
            },
        ],
        audio_tracks: Vec::new(),
    };

    let manifest_json = serde_json::to_string_pretty(&manifest)?;
    fs::write(&manifest_path, manifest_json).map_err(|e| DollyError::io("failed to write dolly.json", e))?;

    let intro_js = format!(
        r##"function scene(t) {{
  const p = dolly.ease("cubicOut", Math.min(1, t / 2.2));
  const bounce = dolly.ease("outBack", Math.min(1, Math.max(0, (t - 0.2) / 1.4)));
  return {{
    width: 960,
    height: 540,
    duration: 3.0,
    background: "var(--vv-page)",
    gradients: [
      {{
        kind: "linearGradient",
        id: "heroGrad",
        x1: 0,
        y1: 0,
        x2: 1,
        y2: 1,
        stops: [
          {{ offset: 0, color: "#c96442" }},
          {{ offset: 1, color: "#d97757" }}
        ]
      }}
    ],
    root: {{
      kind: "node",
      children: [
        {{
          kind: "rect",
          id: "frame",
          x: 40,
          y: 40,
          width: 880,
          height: 460,
          radius: 20,
          fill: "var(--vv-surface)",
          stroke: "var(--vv-line)",
          strokeWidth: 1.5
        }},
        {{
          kind: "txt",
          id: "tag",
          x: 84,
          y: 96,
          text: "V-DOLLY STUDIO · PURE RUST ENGINE",
          fontSize: 13,
          fontWeight: "600",
          fill: "var(--vv-accent)"
        }},
        {{
          kind: "rect",
          id: "hero-card",
          x: 84 + p * 340,
          y: 164,
          width: 320,
          height: 148,
          radius: 18,
          scale: 0.9 + 0.1 * bounce,
          fill: "url(#heroGrad)",
          stroke: "#b25233",
          strokeWidth: 1.5,
          label: "{title}"
        }},
        {{
          kind: "line",
          id: "bar-bg",
          x1: 84,
          y1: 420,
          x2: 876,
          y2: 420,
          stroke: "var(--vv-line)",
          strokeWidth: 6
        }},
        {{
          kind: "line",
          id: "bar-fill",
          x1: 84,
          y1: 420,
          x2: 876,
          y2: 420,
          stroke: "var(--vv-accent)",
          strokeWidth: 6,
          start: 0,
          end: Math.max(0.02, p)
        }}
      ]
    }}
  }};
}}
"##,
        title = project_name.replace('"', "")
    );
    fs::write(root.join("scenes/intro.js"), intro_js).map_err(|e| DollyError::io("failed to write scenes/intro.js", e))?;

    let spring_js = r#"scene(({ Layout, Rect, useTime, spring }) => {
  const t = useTime();
  const s1 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.05 }, t);
  const s2 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.25 }, t);
  const s3 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.45 }, t);
  return Layout({
    direction: "row",
    gap: 24,
    padding: 40,
    align: "center",
    justify: "center",
    children: [
      Rect({ id: "card-a", width: 170, height: 96, radius: 14, scale: s1, fill: "var(--vv-surface)", stroke: "var(--vv-line)", label: "Scene A" }),
      Rect({ id: "card-b", width: 170, height: 96, radius: 14, scale: s2, fill: "var(--vv-warn-soft)", stroke: "var(--vv-wheat)", label: "Scene B" }),
      Rect({ id: "card-c", width: 170, height: 96, radius: 14, scale: s3, fill: "var(--vv-ok-soft)", stroke: "var(--vv-accent)", label: "Scene C" }),
    ],
  });
});
"#;
    fs::write(root.join("scenes/spring.js"), spring_js).map_err(|e| DollyError::io("failed to write scenes/spring.js", e))?;

    scan_project_dir(root)
}

/// Reads a UTF-8 file confined inside `root`.
pub fn read_project_file(root: &Path, rel_path: &str) -> Result<String, DollyError> {
    let target = resolve_confined_path(root, rel_path, true)?;
    let meta = fs::metadata(&target).map_err(|e| DollyError::io(format!("failed to stat `{rel_path}`"), e))?;
    if !meta.is_file() {
        return Err(DollyError::Project(format!("`{rel_path}` is not a regular file")));
    }
    if meta.len() > MAX_TEXT_FILE_BYTES {
        return Err(DollyError::Project(format!("`{rel_path}` exceeds {} byte limit", MAX_TEXT_FILE_BYTES)));
    }
    fs::read_to_string(&target).map_err(|e| DollyError::io(format!("failed to read `{rel_path}` as UTF-8"), e))
}

/// Writes UTF-8 `content` to `rel_path` confined inside `root`, returning `(bytes, sha256)`.
pub fn write_project_file(root: &Path, rel_path: &str, content: &str) -> Result<(usize, String), DollyError> {
    let target = resolve_confined_path(root, rel_path, false)?;
    if let Some(parent) = target.parent() {
        fs::create_dir_all(parent).map_err(|e| DollyError::io("failed to create parent directory", e))?;
    }
    fs::write(&target, content.as_bytes()).map_err(|e| DollyError::io(format!("failed to write `{rel_path}`"), e))?;
    let sha = v_gfx::raster::image_io::sha256_hex(content.as_bytes());
    Ok((content.len(), sha))
}

/// Converts a human project name into a safe single-segment directory name (preserving Unicode).
pub fn slugify_project_name(name: &str) -> String {
    let mut out = String::new();
    let mut prev_dash = false;
    for ch in name.trim().chars() {
        let keep = ch.is_alphanumeric() || ch == '_';
        if keep {
            for lower in ch.to_lowercase() {
                out.push(lower);
            }
            prev_dash = false;
        } else if !prev_dash && !out.is_empty() {
            out.push('-');
            prev_dash = true;
        }
    }
    let trimmed = out.trim_matches(|c| c == '-' || c == '.');
    if trimmed.is_empty() || trimmed == "." || trimmed == ".." {
        "untitled-video".to_owned()
    } else {
        trimmed.chars().take(64).collect()
    }
}

/// Picks a non-colliding directory under `videos_root` for a newly created project named `name`.
pub fn resolve_default_project_dir(videos_root: &Path, name: &str) -> Result<PathBuf, DollyError> {
    let slug = slugify_project_name(name);
    let candidate = videos_root.join(&slug);
    if !candidate.exists() {
        return Ok(candidate);
    }
    for n in 2..=999 {
        let next = videos_root.join(format!("{slug}-{n}"));
        if !next.exists() {
            return Ok(next);
        }
    }
    Err(DollyError::Project(format!(
        "too many existing projects matching `{slug}` in {}",
        videos_root.display()
    )))
}

/// Lists local Dolly video project folders directly under `videos_root`, newest modified first.
pub fn list_projects_in_dir(videos_root: &Path) -> Vec<DollyProjectSummary> {
    let Ok(rd) = fs::read_dir(videos_root) else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for entry in rd.filter_map(Result::ok) {
        let file_name = entry.file_name().to_string_lossy().into_owned();
        if should_skip_dir(&file_name) {
            continue;
        }
        let Ok(meta) = entry.metadata() else {
            continue;
        };
        if !meta.is_dir() {
            continue;
        }
        let path = entry.path();
        let canon = fs::canonicalize(&path).unwrap_or(path);
        let manifest_path = canon.join("dolly.json");
        let (has_manifest, name, modified_ms) = if manifest_path.is_file() {
            let parsed_name = fs::read_to_string(&manifest_path)
                .ok()
                .and_then(|raw| serde_json::from_str::<DollyProjectManifest>(&raw).ok())
                .map(|m| m.name)
                .filter(|n| !n.trim().is_empty())
                .unwrap_or_else(|| file_name.clone());
            let mtime = fs::metadata(&manifest_path)
                .ok()
                .and_then(|m| m.modified().ok())
                .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
                .map_or(0, |d| d.as_millis() as u64);
            (true, parsed_name, mtime)
        } else {
            let mtime = meta
                .modified()
                .ok()
                .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
                .map_or(0, |d| d.as_millis() as u64);
            (false, file_name, mtime)
        };
        out.push(DollyProjectSummary {
            root: canon.display().to_string(),
            name,
            has_manifest,
            modified_ms,
        });
    }
    out.sort_by(|a, b| b.modified_ms.cmp(&a.modified_ms).then_with(|| a.name.cmp(&b.name)));
    out
}

/// Evaluates `entry` inside `root` at `time_secs` and writes a deterministic SVG frame to `out_path`.
pub fn export_project_frame_svg(root: &Path, entry: &str, time_secs: f64, dark: bool, out_path: &Path) -> Result<(usize, String), DollyError> {
    let source = read_project_file(root, entry)?;
    let svg = crate::render_dolly_poster_svg(&source, Some(time_secs), dark)?;
    if let Some(parent) = out_path.parent()
        && !parent.as_os_str().is_empty()
    {
        fs::create_dir_all(parent).map_err(|e| DollyError::io("failed to create export dir", e))?;
    }
    fs::write(out_path, svg.as_bytes()).map_err(|e| DollyError::io(format!("failed to write {}", out_path.display()), e))?;
    let sha = v_gfx::raster::image_io::sha256_hex(svg.as_bytes());
    Ok((svg.len(), sha))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn init_scan_read_write_and_export_project_dir_end_to_end() {
        let base = std::env::temp_dir().join(format!("v-dolly-proj-{}", std::process::id()));
        let _ = fs::remove_dir_all(&base);
        let snap = init_project_dir(&base, Some("Launch Demo")).expect("init project");
        assert!(snap.has_manifest);
        assert_eq!(snap.name, "Launch Demo");
        assert_eq!(snap.active_entry.as_deref(), Some("scenes/intro.js"));
        assert!(snap.files.iter().any(|f| f.path == "dolly.json"));
        assert!(snap.files.iter().any(|f| f.path == "scenes/intro.js"));
        assert!(snap.files.iter().any(|f| f.path == "scenes/spring.js"));

        // Path traversal must be rejected.
        assert!(read_project_file(&base, "../etc/passwd").is_err());
        assert!(write_project_file(&base, "/tmp/escape.js", "bad").is_err());

        // Safe write & export.
        let (bytes, sha) = write_project_file(
            &base,
            "scenes/custom.json",
            r##"{"width":320,"height":180,"duration":2.0,"root":{"kind":"rect","id":"r","width":80,"height":40,"fill":"#c96442"}}"##,
        )
        .expect("write custom scene");
        assert!(bytes > 20 && sha.len() == 64);

        let out_svg = base.join("out/frame.svg");
        let (svg_bytes, svg_sha) = export_project_frame_svg(&base, "scenes/intro.js", 1.0, false, &out_svg).expect("export svg");
        assert!(svg_bytes > 100 && svg_sha.len() == 64);
        let exported = fs::read_to_string(&out_svg).expect("read exported svg");
        assert!(exported.contains("<svg") && exported.contains("Launch Demo"));

        let _ = fs::remove_dir_all(&base);
    }

    #[test]
    fn slugify_resolve_default_and_list_projects_work_with_unicode_and_collisions() {
        assert_eq!(slugify_project_name("Demo Launch 2026!"), "demo-launch-2026");
        assert_eq!(slugify_project_name("产品发布宣传片"), "产品发布宣传片");
        assert_eq!(slugify_project_name("../../etc/passwd"), "etc-passwd");
        assert_eq!(slugify_project_name("   ///   "), "untitled-video");

        let root = std::env::temp_dir().join(format!("v-dolly-videos-root-{}", std::process::id()));
        let _ = fs::remove_dir_all(&root);
        fs::create_dir_all(&root).unwrap();

        let p1 = resolve_default_project_dir(&root, "Product Reel").unwrap();
        assert_eq!(p1, root.join("product-reel"));
        init_project_dir(&p1, Some("Product Reel")).unwrap();

        let p2 = resolve_default_project_dir(&root, "Product Reel").unwrap();
        assert_eq!(p2, root.join("product-reel-2"));
        init_project_dir(&p2, Some("Product Reel 2")).unwrap();

        let listed = list_projects_in_dir(&root);
        assert_eq!(listed.len(), 2);
        assert!(listed.iter().all(|p| p.has_manifest));
        assert!(listed.iter().any(|p| p.name == "Product Reel"));
        assert!(listed.iter().any(|p| p.name == "Product Reel 2"));

        let _ = fs::remove_dir_all(&root);
    }

    #[test]
    fn scan_project_dir_detects_real_dolly_tsx_p932_asset_code() {
        let Some(repo_root) = crate::engine::find_dolly_repo_root(None) else {
            return;
        };
        let p932 = repo_root.join("src/projects/P932-asset-code");
        if !p932.join("project.tsx").is_file() {
            return;
        }
        let snap = scan_project_dir(&p932).expect("scan P932-asset-code");
        assert_eq!(snap.engine_kind, DollyProjectEngineKind::DollyTsx);
        assert!(snap.has_manifest);
        assert!(snap.manifest.scenes.len() >= 12);
        assert!(snap.manifest.duration_secs > 10.0);
        assert!(snap.audio_wav.is_some());
        assert!(snap.files.iter().any(|f| f.path == "project.tsx"));
    }
}
