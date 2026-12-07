//! Dynamic loader for `libDollyEngine.dylib` C ABI migrated from `dolly-core-rs/src/ffi.rs`.

use std::{
    env,
    ffi::{CStr, CString, c_char, c_int, c_void},
    path::{Path, PathBuf},
    sync::OnceLock,
};

use crate::error::DollyError;

const RTLD_NOW: c_int = 0x2;
const RTLD_LOCAL: c_int = 0x4;

unsafe extern "C" {
    fn dlopen(filename: *const c_char, flag: c_int) -> *mut c_void;
    fn dlsym(handle: *mut c_void, symbol: *const c_char) -> *mut c_void;
    fn dlerror() -> *const c_char;
}

pub type DollyFrameCallback = unsafe extern "C" fn(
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
);

pub type FnEngineCreate = unsafe extern "C" fn(workspace_utf8: *const c_char, out_error: *mut *mut c_char) -> *mut c_void;
pub type FnEngineDestroy = unsafe extern "C" fn(engine: *mut c_void);

pub type FnEnginePreviewFrame = unsafe extern "C" fn(
    engine: *mut c_void,
    req_json_utf8: *const c_char,
    user_data: *mut c_void,
    on_frame_cb: DollyFrameCallback,
    out_error: *mut *mut c_char,
) -> bool;

pub type FnEnginePreviewInfo =
    unsafe extern "C" fn(engine: *mut c_void, req_json_utf8: *const c_char, out_json: *mut *mut c_char, out_error: *mut *mut c_char) -> bool;

pub type FnEnginePreviewAudio =
    unsafe extern "C" fn(engine: *mut c_void, req_json_utf8: *const c_char, out_json: *mut *mut c_char, out_error: *mut *mut c_char) -> bool;

pub type FnEnginePreviewActivity = unsafe extern "C" fn(engine: *mut c_void, out_json: *mut *mut c_char, out_error: *mut *mut c_char) -> bool;

pub type FnEngineCallTool = unsafe extern "C" fn(
    engine: *mut c_void,
    name_utf8: *const c_char,
    args_json_utf8: *const c_char,
    out_json: *mut *mut c_char,
    out_error: *mut *mut c_char,
) -> bool;

pub type FnStringFree = unsafe extern "C" fn(ptr: *mut c_char);

pub struct DollyEngineApi {
    pub dylib_path: PathBuf,
    pub create: FnEngineCreate,
    pub destroy: FnEngineDestroy,
    pub preview_frame: FnEnginePreviewFrame,
    pub preview_info: FnEnginePreviewInfo,
    pub preview_audio: FnEnginePreviewAudio,
    pub preview_activity: FnEnginePreviewActivity,
    pub call_tool: FnEngineCallTool,
    pub string_free: FnStringFree,
}

// SAFETY: All function pointers live in a permanently resident RTLD_LOCAL dylib and point into
// thread-safe Swift `@unchecked Sendable` entrypoints.
unsafe impl Send for DollyEngineApi {}
unsafe impl Sync for DollyEngineApi {}

static ENGINE_API: OnceLock<Result<DollyEngineApi, DollyError>> = OnceLock::new();

pub fn dylib_candidates(exe_path: Option<&Path>, repo_root: Option<&Path>) -> Vec<PathBuf> {
    let mut candidates = Vec::new();
    if let Some(exe_dir) = exe_path.and_then(Path::parent) {
        candidates.push(exe_dir.join("libDollyEngine.dylib"));
        candidates.push(exe_dir.join("../Frameworks/libDollyEngine.dylib"));
    }
    if let Some(root) = repo_root {
        candidates.push(root.join(".build/libDollyEngine.dylib"));
        candidates.push(root.join(".build/out/Products/Release/libDollyEngine.dylib"));
        candidates.push(root.join(".build/release/libDollyEngine.dylib"));
        candidates.push(root.join(".build/debug/libDollyEngine.dylib"));
        candidates.push(root.join(".build/arm64-apple-macosx/release/libDollyEngine.dylib"));
        candidates.push(root.join(".build/arm64-apple-macosx/debug/libDollyEngine.dylib"));
    }
    candidates
}

pub fn find_dylib_path(repo_root: Option<&Path>) -> Result<PathBuf, DollyError> {
    if let Ok(env_path) = env::var("DOLLY_ENGINE_DYLIB")
        && !env_path.is_empty()
    {
        let p = PathBuf::from(&env_path);
        if p.is_file() {
            return Ok(p);
        }
        return Err(DollyError::DylibLoad(format!("DOLLY_ENGINE_DYLIB points to missing file: {}", p.display())));
    }

    let exe = env::current_exe().ok();
    let candidates = dylib_candidates(exe.as_deref(), repo_root);
    for candidate in &candidates {
        if candidate.is_file() {
            return Ok(candidate.clone());
        }
    }

    let searched: Vec<String> = candidates.iter().map(|p| p.display().to_string()).collect();
    Err(DollyError::DylibLoad(format!(
        "could not locate libDollyEngine.dylib (checked: {})",
        searched.join(", ")
    )))
}

unsafe fn load_symbol<T>(handle: *mut c_void, name: &str) -> Result<T, DollyError> {
    let cname = CString::new(name).map_err(|e| DollyError::nul(format!("invalid symbol name {name}"), e))?;
    unsafe {
        let _ = dlerror();
        let sym = dlsym(handle, cname.as_ptr());
        if sym.is_null() {
            let err = last_dlerror().unwrap_or_else(|| "symbol not found".to_owned());
            return Err(DollyError::DylibLoad(format!("dlsym({name}): {err}")));
        }
        Ok(std::mem::transmute_copy(&sym))
    }
}

unsafe fn last_dlerror() -> Option<String> {
    unsafe {
        let ptr = dlerror();
        if ptr.is_null() {
            None
        } else {
            Some(CStr::from_ptr(ptr).to_string_lossy().into_owned())
        }
    }
}

impl DollyEngineApi {
    /// Loads `libDollyEngine.dylib` once via `dlopen(..., RTLD_NOW | RTLD_LOCAL)` and keeps it resident.
    pub fn load(repo_root: Option<&Path>) -> Result<&'static DollyEngineApi, DollyError> {
        let res = ENGINE_API.get_or_init(|| Self::load_uncached(repo_root));
        match res {
            Ok(api) => Ok(api),
            Err(err) => Err(err.clone()),
        }
    }

    fn load_uncached(repo_root: Option<&Path>) -> Result<Self, DollyError> {
        let dylib_path = find_dylib_path(repo_root)?;
        let c_path =
            CString::new(dylib_path.to_string_lossy().as_bytes()).map_err(|e| DollyError::nul(format!("invalid dylib path {}", dylib_path.display()), e))?;

        // Keep the Swift dylib permanently loaded (no dlclose) because Swift/ObjC metadata cannot be unloaded.
        let handle = unsafe {
            let _ = dlerror();
            dlopen(c_path.as_ptr(), RTLD_NOW | RTLD_LOCAL)
        };
        if handle.is_null() {
            let err = unsafe { last_dlerror() }.unwrap_or_else(|| "unknown dlopen failure".to_owned());
            return Err(DollyError::DylibLoad(format!("dlopen({}): {err}", dylib_path.display())));
        }

        unsafe {
            Ok(Self {
                dylib_path,
                create: load_symbol(handle, "dolly_engine_create")?,
                destroy: load_symbol(handle, "dolly_engine_destroy")?,
                preview_frame: load_symbol(handle, "dolly_engine_preview_frame")?,
                preview_info: load_symbol(handle, "dolly_engine_preview_info")?,
                preview_audio: load_symbol(handle, "dolly_engine_preview_audio")?,
                preview_activity: load_symbol(handle, "dolly_engine_preview_activity")?,
                call_tool: load_symbol(handle, "dolly_engine_call_tool")?,
                string_free: load_symbol(handle, "dolly_string_free")?,
            })
        }
    }

    /// Reads an engine-allocated UTF-8 C string and frees it via `dolly_string_free`.
    ///
    /// # Safety
    /// `ptr` must be null or allocated by `libDollyEngine.dylib` for `dolly_string_free`.
    pub unsafe fn take_c_string(&self, ptr: *mut c_char) -> Option<String> {
        if ptr.is_null() {
            return None;
        }
        let text = unsafe { CStr::from_ptr(ptr) }.to_string_lossy().into_owned();
        unsafe { (self.string_free)(ptr) };
        Some(text)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dylib_candidates_follow_expected_search_order() {
        let exe = Path::new("/Applications/VibeValley.app/Contents/MacOS/vibevalley-mac");
        let root = Path::new("/tmp/dolly");
        let list = dylib_candidates(Some(exe), Some(root));
        assert_eq!(list[0], PathBuf::from("/Applications/VibeValley.app/Contents/MacOS/libDollyEngine.dylib"));
        assert_eq!(
            list[1],
            PathBuf::from("/Applications/VibeValley.app/Contents/MacOS/../Frameworks/libDollyEngine.dylib")
        );
        assert_eq!(list[2], PathBuf::from("/tmp/dolly/.build/libDollyEngine.dylib"));
    }
}
