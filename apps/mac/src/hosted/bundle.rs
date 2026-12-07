use std::sync::OnceLock;

use nsh_platform_gpui::Bundle;
use serde_json::{Value, json};

use crate::platform::env::{server_home, work_root};

/// The bundle's capabilities with the folders the views show files from
/// added to `fs.read`: VibeValley's assets and the farm (attachments).
/// Added here because they are only known at run time.
pub(super) fn capabilities_from(raw: &str) -> String {
    let mut caps: Value = serde_json::from_str(raw).unwrap_or_else(|_| json!({}));
    let assets = crate::platform::assets::assets_dir();
    let home = server_home();
    let work_root = work_root();
    let _ = std::fs::create_dir_all(&home);
    let roots = [assets, home, work_root];
    if !caps["fs"].is_object() {
        caps["fs"] = json!({ "read": [], "write": [] });
    }
    if !caps["fs"]["read"].is_array() {
        caps["fs"]["read"] = json!([]);
    }
    if let Some(read) = caps["fs"]["read"].as_array_mut() {
        // nsh checks local file:// media lexically against declared roots before canonicalizing,
        // so include both the existing raw root (e.g. `/var/folders/...`, `/tmp/...` symlinks on
        // macOS) and its canonical path (e.g. `/private/var/folders/...`).
        for r in &roots {
            if let Ok(canon) = std::fs::canonicalize(r) {
                if r.is_absolute() && r != &canon {
                    read.push(json!(r));
                }
                read.push(json!(canon));
            }
        }
    }
    caps.to_string()
}

#[cfg(any(not(debug_assertions), vv_embed_ui))]
const BUNDLE_JS: &str = include_str!(concat!(env!("OUT_DIR"), "/ui/bundle.js"));
#[cfg(any(not(debug_assertions), vv_embed_ui))]
const BUNDLE_NSHC: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/ui/bundle.nshc"));
#[cfg(all(debug_assertions, not(vv_embed_ui)))]
const BUNDLE_JS: &str = "throw new Error('VibeValley UI bundle missing on disk: run just mac-build-app.');\n";
#[cfg(all(debug_assertions, not(vv_embed_ui)))]
const BUNDLE_NSHC: &[u8] = &[];
const CAPABILITIES: &str = include_str!(concat!(env!("OUT_DIR"), "/ui/capabilities.json"));

#[cfg(any(not(debug_assertions), vv_embed_ui))]
const SHELL_BUNDLE_JS: &str = include_str!(concat!(env!("OUT_DIR"), "/ui-shell/bundle.js"));
#[cfg(any(not(debug_assertions), vv_embed_ui))]
const SHELL_BUNDLE_NSHC: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/ui-shell/bundle.nshc"));
#[cfg(all(debug_assertions, not(vv_embed_ui)))]
const SHELL_BUNDLE_JS: &str = "throw new Error('VibeValley shell UI bundle missing on disk: run just mac-build-shell.');\n";
#[cfg(all(debug_assertions, not(vv_embed_ui)))]
const SHELL_BUNDLE_NSHC: &[u8] = &[];
const SHELL_CAPABILITIES: &str = include_str!(concat!(env!("OUT_DIR"), "/ui-shell/capabilities.json"));

static WORKBENCH_BUNDLE_MODE: OnceLock<&'static str> = OnceLock::new();

pub fn workbench_bundle_mode() -> &'static str {
    WORKBENCH_BUNDLE_MODE
        .get()
        .copied()
        .unwrap_or(if !BUNDLE_NSHC.is_empty() { "nshc" } else { "js" })
}

pub(super) fn is_workbench_view(view: &str) -> bool {
    matches!(view, "vv" | "vibevalley")
}

fn dir_has_bundle(dir: &std::path::Path) -> bool {
    dir.join("bundle.nshc").is_file() || dir.join("bundle.js").is_file()
}

pub(super) fn resolve_bundle_dir_from(override_dir: Option<&std::path::Path>, ui_root: &std::path::Path, workbench: bool) -> Option<std::path::PathBuf> {
    if let Some(dir) = override_dir {
        if !workbench {
            let nested = dir.join("build-shell");
            if dir_has_bundle(&nested) {
                return Some(nested);
            }
            if dir.file_name().is_some_and(|n| n == "build") {
                let sibling = dir.with_file_name("build-shell");
                if dir_has_bundle(&sibling) {
                    return Some(sibling);
                }
            }
        }
        return Some(dir.to_path_buf());
    }
    if cfg!(all(debug_assertions, not(vv_embed_ui))) {
        if !workbench {
            let shell = ui_root.join("build-shell");
            if dir_has_bundle(&shell) {
                return Some(shell);
            }
        }
        let full = ui_root.join("build");
        if dir_has_bundle(&full) {
            return Some(full);
        }
    }
    None
}

pub(super) fn build_embedded_bundle(bytecode: &[u8], js: &str, caps_json: &str) -> (Bundle, &'static str) {
    if !bytecode.is_empty() {
        // SAFETY: bytecode emitted by `nsh build` in `build.rs` during this build.
        let b = unsafe { Bundle::bytecode(bytecode.to_vec()) };
        if let Ok(b) = b.with_app_id(Some("dev.vibevalley.ui")).with_capabilities_json(Some(caps_json)) {
            return (b, "nshc");
        }
    }
    let b = Bundle::source(js.to_string())
        .with_app_id(Some("dev.vibevalley.ui"))
        .with_capabilities_json(Some(caps_json))
        .expect("capabilities.json written by nsh build");
    (b, "js")
}

/// One bundle's on-disk `nsh build` output and its capabilities, resolved once per process.
struct DiskBundle {
    dir: std::path::PathBuf,
    caps_json: String,
}

fn resolve_disk_bundle(workbench: bool, fallback_caps: &str) -> Option<DiskBundle> {
    let override_dir = vibevalley_env::env::var_os("VIBEVALLEY_UI_BUNDLE").map(std::path::PathBuf::from);
    let ui_root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("ui");
    let dir = resolve_bundle_dir_from(override_dir.as_deref(), &ui_root, workbench)?;
    let raw_caps = std::fs::read_to_string(dir.join("capabilities.json")).unwrap_or_else(|_| fallback_caps.to_string());
    Some(DiskBundle {
        caps_json: capabilities_from(&raw_caps),
        dir,
    })
}

fn read_disk_bundle(disk: &DiskBundle) -> Option<(Bundle, &'static str, usize)> {
    let nshc = disk.dir.join("bundle.nshc");
    if nshc.is_file()
        && let Ok(bytes) = std::fs::read(&nshc)
        && !bytes.is_empty()
    {
        let len = bytes.len();
        // SAFETY: local `nsh build` output under the workspace's own `ui/build*`.
        let b = unsafe { Bundle::bytecode(bytes) };
        if let Ok(b) = b.with_app_id(Some("dev.vibevalley.ui")).with_capabilities_json(Some(&disk.caps_json)) {
            return Some((b, "nshc", len));
        }
    }
    match std::fs::read_to_string(disk.dir.join("bundle.js")) {
        Ok(source) if !source.is_empty() => {
            let len = source.len();
            Bundle::source(source)
                .with_app_id(Some("dev.vibevalley.ui"))
                .with_capabilities_json(Some(&disk.caps_json))
                .ok()
                .map(|b| (b, "js", len))
        }
        Ok(_) => None,
        Err(e) => {
            tracing::warn!(dir = %disk.dir.display(), error = %e, "failed to read disk ui bundle; using embedded bundle");
            None
        }
    }
}

fn load_bundle(disk: Option<&DiskBundle>, bytecode: &[u8], js: &str, embedded_caps: &str) -> (Bundle, &'static str, &'static str, usize) {
    if let Some((bundle, mode, len)) = disk.and_then(read_disk_bundle) {
        return (bundle, "disk", mode, len);
    }
    let (bundle, mode) = build_embedded_bundle(bytecode, js, embedded_caps);
    let len = if mode == "nshc" { bytecode.len() } else { js.len() };
    (bundle, "embedded", mode, len)
}

/// Full workbench bundle for `"vv"`/`"vibevalley"`, lightweight shell bundle for all other
/// hosted surfaces (including `"devtools"` and diorama overlays `"farm-form"` / `"farm-phone"`).
///
/// Built anew for every view and moved into its engine: nsh owns the code as a `Vec<u8>`/`String`
/// (`Bundle::clone` deep-copies it) and frees it once the VM has evaluated it, so a process-wide
/// cached `Bundle` would pin a second copy of every bundle for the life of the app.
pub(super) fn bundle_for(view: &str) -> Bundle {
    if is_workbench_view(view) {
        static DISK: OnceLock<Option<DiskBundle>> = OnceLock::new();
        static EMBEDDED_CAPS: OnceLock<String> = OnceLock::new();
        let started = std::time::Instant::now();
        let disk = DISK.get_or_init(|| resolve_disk_bundle(true, CAPABILITIES));
        let caps = if disk.is_none() {
            EMBEDDED_CAPS.get_or_init(|| capabilities_from(CAPABILITIES)).as_str()
        } else {
            ""
        };
        let (bundle, source, mode, bytes) = load_bundle(disk.as_ref(), BUNDLE_NSHC, BUNDLE_JS, caps);
        let _ = WORKBENCH_BUNDLE_MODE.set(mode);
        crate::platform::perf::record_workbench_bundle(source, mode, bytes, started.elapsed().as_secs_f64() * 1_000.0);
        bundle
    } else {
        static DISK: OnceLock<Option<DiskBundle>> = OnceLock::new();
        static EMBEDDED_CAPS: OnceLock<String> = OnceLock::new();
        let disk = DISK.get_or_init(|| resolve_disk_bundle(false, SHELL_CAPABILITIES));
        let caps = if disk.is_none() {
            EMBEDDED_CAPS.get_or_init(|| capabilities_from(SHELL_CAPABILITIES)).as_str()
        } else {
            ""
        };
        load_bundle(disk.as_ref(), SHELL_BUNDLE_NSHC, SHELL_BUNDLE_JS, caps).0
    }
}
