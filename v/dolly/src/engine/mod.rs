//! Native Dolly Metal/QuickJS-NG C ABI engine discovery and shared in-process runtime.

pub mod bridge;
pub mod catalog;
pub mod ffi;

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, OnceLock};

pub use bridge::{AudioPreview, DollyEngine, ProjectInfo, RawBgraFrame, bgra_premul_to_straight_rgba, pack_bgra_rows};
pub use ffi::DollyEngineApi;

use crate::error::DollyError;

fn is_dolly_repo_root(dir: &Path) -> bool {
    dir.join(".build/libDollyEngine.dylib").is_file() || (dir.join("Package.swift").is_file() && dir.join("apps/devkit/bin.mjs").is_file())
}

/// Locates the Dolly engine checkout containing `.build/libDollyEngine.dylib` and `@dolly/*` SDK.
pub fn find_dolly_repo_root(hint_project: Option<&Path>) -> Option<PathBuf> {
    let mut candidates = Vec::new();
    if let Ok(env_root) = std::env::var("DOLLY_REPO_ROOT")
        && !env_root.is_empty()
    {
        candidates.push(PathBuf::from(env_root));
    }
    if let Some(proj) = hint_project {
        for anc in proj.ancestors() {
            if is_dolly_repo_root(anc) {
                return Some(anc.to_path_buf());
            }
        }
    }
    if let Ok(cwd) = std::env::current_dir() {
        for anc in cwd.ancestors() {
            candidates.push(anc.to_path_buf());
            candidates.push(anc.join("dolly"));
        }
    }
    if let Ok(exe) = std::env::current_exe() {
        for anc in exe.ancestors() {
            candidates.push(anc.to_path_buf());
        }
    }
    if let Ok(home) = std::env::var("HOME") {
        let home_dir = PathBuf::from(home);
        candidates.push(home_dir.join("Workspace/Projects/project-hai-ai-studio/dolly"));
        candidates.push(home_dir.join("vibevalley-dev/dolly"));
    }

    for candidate in candidates {
        if is_dolly_repo_root(&candidate) {
            return Some(std::fs::canonicalize(&candidate).unwrap_or(candidate));
        }
    }
    None
}

static SHARED_ENGINES: OnceLock<Mutex<HashMap<PathBuf, Arc<DollyEngine>>>> = OnceLock::new();

/// Returns a warm process-wide [`DollyEngine`] for `hint_project` (or default Dolly checkout).
pub fn shared_dolly_engine(hint_project: Option<&Path>) -> Result<Arc<DollyEngine>, DollyError> {
    let repo_root = find_dolly_repo_root(hint_project).ok_or_else(|| {
        DollyError::EngineNotFound("Dolly native engine not found (set DOLLY_REPO_ROOT or DOLLY_ENGINE_DYLIB to a built Dolly checkout)".to_owned())
    })?;
    let map = SHARED_ENGINES.get_or_init(|| Mutex::new(HashMap::new()));
    let mut guard = map.lock().unwrap_or_else(|p| p.into_inner());
    if let Some(existing) = guard.get(&repo_root) {
        return Ok(Arc::clone(existing));
    }
    let engine = Arc::new(DollyEngine::start(repo_root.clone())?);
    guard.insert(repo_root, Arc::clone(&engine));
    Ok(engine)
}

/// Discovers real Dolly TSX projects (such as `P932-asset-code`) inside the active Dolly checkout's `src/projects/`.
pub fn discover_repo_projects() -> Vec<PathBuf> {
    let Some(repo_root) = find_dolly_repo_root(None) else {
        return Vec::new();
    };
    let projects_dir = repo_root.join("src/projects");
    let Ok(rd) = std::fs::read_dir(&projects_dir) else {
        return Vec::new();
    };
    let mut dirs: Vec<PathBuf> = rd
        .filter_map(Result::ok)
        .map(|e| e.path())
        .filter(|p| p.is_dir() && (p.join("project.tsx").is_file() || p.join("project.ts").is_file()))
        .collect();
    dirs.sort();
    // Surface `P932-asset-code` first so it is immediately accessible in `/video`.
    if let Some(pos) = dirs.iter().position(|p| p.file_name().and_then(|s| s.to_str()) == Some("P932-asset-code")) {
        let p932 = dirs.remove(pos);
        dirs.insert(0, p932);
    }
    dirs
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn p932_asset_code_boots_and_renders_metal_frame_when_engine_is_present() {
        let Some(repo_root) = find_dolly_repo_root(None) else {
            return;
        };
        let p932 = repo_root.join("src/projects/P932-asset-code");
        if !p932.join("project.tsx").is_file() {
            return;
        }
        let engine = shared_dolly_engine(Some(&p932)).expect("load libDollyEngine.dylib");
        let p932_str = p932.display().to_string();

        let info = engine.preview_info(&p932_str, Some(640)).expect("preview_info for P932-asset-code");
        assert!(info.seconds > 10.0, "expected real film duration, got {}", info.seconds);
        assert!(info.scenes.len() >= 12, "expected 13 P932 scenes, got {}", info.scenes.len());

        let frame = engine
            .preview_frame(&p932_str, None, Some(5.0), Some(640), &[])
            .expect("Metal preview_frame for P932-asset-code");
        assert_eq!(frame.width, 640);
        assert_eq!(frame.height, 360);
        assert_eq!(frame.bgra.len(), (640 * 360 * 4) as usize);
        assert!(frame.bgra.iter().any(|&b| b != 0), "Metal frame must contain non-zero pixels");

        let audio = engine.preview_audio(&p932_str, None).expect("preview_audio for P932-asset-code");
        assert!(audio.has_sound, "P932-asset-code must expose voiceover audio");
        assert!(audio.wav.as_deref().is_some_and(|p| Path::new(p).is_file()));
    }
}
