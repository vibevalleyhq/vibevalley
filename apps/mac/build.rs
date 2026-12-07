//! Bundles the hosted views (`ui/`) with the `nsh` CLI into `$OUT_DIR/ui`
//! (`App.tsx`) and `$OUT_DIR/ui-shell` (`ShellApp.tsx`), which release builds
//! embed as stripped QuickJS bytecode. The CLI is found through `NSH_BIN`, the
//! repo's `.tools/bin/nsh` (`just nsh-install`), or `PATH`.
//! Without it debug builds still succeed, with a bundle that reports the
//! missing UI at run time.

use std::path::{Path, PathBuf};
use std::process::Command;

fn main() {
    build_audio();
    build_webview_capture();
    build_video_encoder();
    let manifest = PathBuf::from(std::env::var("CARGO_MANIFEST_DIR").unwrap());
    let repo = manifest.join("../..").canonicalize().unwrap();
    let ui = manifest.join("ui");
    let out_root = PathBuf::from(std::env::var("OUT_DIR").unwrap());
    println!("cargo::rustc-check-cfg=cfg(vv_embed_ui)");
    println!("cargo:rerun-if-changed=build.rs");
    println!("cargo:rerun-if-env-changed=NSH_BIN");
    println!("cargo:rerun-if-env-changed=VIBEVALLEY_EMBED_UI");

    let embed_ui_env = std::env::var_os("VIBEVALLEY_EMBED_UI").is_some_and(|v| !v.is_empty() && v != "0");
    if embed_ui_env {
        println!("cargo:rustc-cfg=vv_embed_ui");
    }
    let release = std::env::var_os("CARGO_CFG_DEBUG_ASSERTIONS").is_none() || embed_ui_env;
    if release {
        watch(&ui);
    }

    let (ui_out, shell_out) = (out_root.join("ui"), out_root.join("ui-shell"));
    let (dev_ui, dev_shell) = (ui.join("build"), ui.join("build-shell"));
    std::thread::scope(|s| {
        s.spawn(|| build_entry(&repo, &ui, "App.tsx", &dev_ui, &ui_out, release));
        s.spawn(|| build_entry(&repo, &ui, "ShellApp.tsx", &dev_shell, &shell_out, release));
    });
}

fn build_entry(repo: &Path, ui: &Path, entry: &str, dev_dir: &Path, out: &Path, release: bool) {
    std::fs::create_dir_all(out).unwrap();

    // In debug builds, `hosted::bundle_for()` loads `ui/build/` and `ui/build-shell/`
    // straight from disk so editing TSX files never recompiles or relinks `vibevalley-mac`.
    if !release && dev_dir.join("bundle.js").is_file() && dev_dir.join("capabilities.json").is_file() {
        let _ = std::fs::copy(dev_dir.join("capabilities.json"), out.join("capabilities.json"));
        return;
    }

    let target_dir = if release { out } else { dev_dir };
    let _ = std::fs::create_dir_all(target_dir);
    let built = find_nsh(repo).and_then(|nsh| {
        let mut cmd = Command::new(&nsh);
        cmd.arg("build");
        if release {
            cmd.arg("--release");
        }
        let result = cmd.arg(ui.join(entry)).arg("-o").arg(target_dir).output();
        match result {
            Ok(o) if o.status.success() => {
                if release {
                    let has_bytecode = out.join("bundle.nshc").metadata().is_ok_and(|meta| meta.is_file() && meta.len() > 0);
                    if has_bytecode {
                        // Embed only stripped QuickJS bytecode in release binaries so `bundle.js` is not duplicated.
                        std::fs::write(out.join("bundle.js"), "").unwrap();
                    } else {
                        // Sentinel so release `include_bytes!` always succeeds and falls back to `bundle.js`.
                        std::fs::write(out.join("bundle.nshc"), []).unwrap();
                    }
                } else {
                    let _ = std::fs::copy(target_dir.join("capabilities.json"), out.join("capabilities.json"));
                }
                Some(())
            }
            Ok(o) => {
                for line in String::from_utf8_lossy(&o.stderr).lines().chain(String::from_utf8_lossy(&o.stdout).lines()) {
                    println!("cargo:warning=nsh build ({entry}): {line}");
                }
                None
            }
            Err(e) => {
                println!("cargo:warning=could not run {}: {e}", nsh.display());
                None
            }
        }
    });
    if built.is_none() {
        assert!(!release, "release builds require a working nsh UI bundle ({entry}); install nsh and rebuild");
        println!("cargo:warning=hosted views ({entry}) not bundled; install the nsh CLI (see build.rs)");
        std::fs::write(
            out.join("bundle.js"),
            "throw new Error('VibeValley was built without its UI bundle: install the nsh CLI and rebuild.');\n",
        )
        .unwrap();
        std::fs::write(out.join("capabilities.json"), "{\"host\":[\"action\"]}").unwrap();
    }
}

fn find_nsh(repo: &Path) -> Option<PathBuf> {
    let candidates = std::env::var_os("NSH_BIN")
        .map(PathBuf::from)
        .into_iter()
        .chain(std::iter::once(repo.join(".tools/bin/nsh")))
        .chain(
            std::env::var_os("PATH")
                .into_iter()
                .flat_map(|p| std::env::split_paths(&p).map(|d| d.join("nsh")).collect::<Vec<_>>()),
        );
    for c in candidates {
        if !c.is_file() {
            continue;
        }
        // Another program named `nsh` (a shell) may be on PATH.
        let is_native_shell = Command::new(&c)
            .arg("--version")
            .output()
            .is_ok_and(|o| String::from_utf8_lossy(&o.stdout).starts_with("nsh 0."));
        if is_native_shell {
            return Some(c);
        }
    }
    None
}

fn watch(dir: &Path) {
    println!("cargo:rerun-if-changed={}", dir.display());
    let Ok(entries) = std::fs::read_dir(dir) else { return };
    for entry in entries.flatten() {
        let path = entry.path();
        let name = entry.file_name();
        let name = name.to_string_lossy();
        if name.starts_with('.') || name == "build" || name == "build-shell" || name == "node_modules" {
            continue;
        }
        if path.is_dir() {
            watch(&path);
        } else {
            println!("cargo:rerun-if-changed={}", path.display());
        }
    }
}

fn build_audio() {
    let out = PathBuf::from(std::env::var("OUT_DIR").unwrap());
    let object = out.join("audio.o");
    let archive = out.join("libvibevalley_audio.a");
    println!("cargo:rerun-if-changed=src/platform/objc/audio.m");
    let arch = match std::env::var("CARGO_CFG_TARGET_ARCH").as_deref() {
        Ok("aarch64") => "arm64",
        Ok("x86_64") => "x86_64",
        other => panic!("unsupported macOS architecture: {other:?}"),
    };
    let status = Command::new("/usr/bin/clang")
        .args(["-arch", arch])
        .args([
            "-fobjc-arc",
            "-fblocks",
            "-Wall",
            "-Wextra",
            "-Werror",
            "-Wno-unused-parameter",
            "-c",
            "src/platform/objc/audio.m",
            "-o",
        ])
        .arg(&object)
        .status()
        .expect("compile the AVFoundation audio adapter");
    assert!(status.success(), "the AVFoundation audio adapter did not compile");
    let status = Command::new("/usr/bin/ar")
        .arg("rcs")
        .arg(&archive)
        .arg(&object)
        .status()
        .expect("archive the audio adapter");
    assert!(status.success(), "the audio adapter was not archived");
    println!("cargo:rustc-link-search=native={}", out.display());
    println!("cargo:rustc-link-lib=static=vibevalley_audio");
    println!("cargo:rustc-link-lib=framework=AVFoundation");
    println!("cargo:rustc-link-lib=framework=Foundation");
}

fn build_webview_capture() {
    let out = PathBuf::from(std::env::var("OUT_DIR").unwrap());
    let object = out.join("webview_capture.o");
    let archive = out.join("libvibevalley_webview_capture.a");
    println!("cargo:rerun-if-changed=src/platform/objc/webview_capture.m");
    let arch = match std::env::var("CARGO_CFG_TARGET_ARCH").as_deref() {
        Ok("aarch64") => "arm64",
        Ok("x86_64") => "x86_64",
        other => panic!("unsupported macOS architecture: {other:?}"),
    };
    let status = Command::new("/usr/bin/clang")
        .args(["-arch", arch])
        .args([
            "-fobjc-arc",
            "-fblocks",
            "-Wall",
            "-Wextra",
            "-Werror",
            "-Wno-unused-parameter",
            "-c",
            "src/platform/objc/webview_capture.m",
            "-o",
        ])
        .arg(&object)
        .status()
        .expect("compile the WebKit capture adapter");
    assert!(status.success(), "the WebKit capture adapter did not compile");
    let status = Command::new("/usr/bin/ar")
        .arg("rcs")
        .arg(&archive)
        .arg(&object)
        .status()
        .expect("archive the WebKit capture adapter");
    assert!(status.success(), "the WebKit capture adapter was not archived");
    println!("cargo:rustc-link-search=native={}", out.display());
    println!("cargo:rustc-link-lib=static=vibevalley_webview_capture");
    println!("cargo:rustc-link-lib=framework=WebKit");
    println!("cargo:rustc-link-lib=framework=AppKit");
    println!("cargo:rustc-link-lib=framework=CoreGraphics");
    println!("cargo:rustc-link-lib=framework=Foundation");
}

fn build_video_encoder() {
    let out = PathBuf::from(std::env::var("OUT_DIR").unwrap());
    let object = out.join("video_encoder.o");
    let archive = out.join("libvibevalley_video_encoder.a");
    println!("cargo:rerun-if-changed=src/platform/objc/video_encoder.m");
    let arch = match std::env::var("CARGO_CFG_TARGET_ARCH").as_deref() {
        Ok("aarch64") => "arm64",
        Ok("x86_64") => "x86_64",
        other => panic!("unsupported macOS architecture: {other:?}"),
    };
    let status = Command::new("/usr/bin/clang")
        .args(["-arch", arch])
        .args([
            "-fobjc-arc",
            "-fblocks",
            "-Wall",
            "-Wextra",
            "-Werror",
            "-Wno-unused-parameter",
            "-c",
            "src/platform/objc/video_encoder.m",
            "-o",
        ])
        .arg(&object)
        .status()
        .expect("compile the AVAssetWriter MP4 encoder adapter");
    assert!(status.success(), "the AVAssetWriter MP4 encoder adapter did not compile");
    let status = Command::new("/usr/bin/ar")
        .arg("rcs")
        .arg(&archive)
        .arg(&object)
        .status()
        .expect("archive the MP4 encoder adapter");
    assert!(status.success(), "the MP4 encoder adapter was not archived");
    println!("cargo:rustc-link-search=native={}", out.display());
    println!("cargo:rustc-link-lib=static=vibevalley_video_encoder");
    println!("cargo:rustc-link-lib=framework=AVFoundation");
    println!("cargo:rustc-link-lib=framework=CoreMedia");
    println!("cargo:rustc-link-lib=framework=CoreVideo");
    println!("cargo:rustc-link-lib=framework=Foundation");
}
