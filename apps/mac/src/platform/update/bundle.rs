#![forbid(unsafe_code)]

use std::path::{Path, PathBuf};
use std::time::Duration;

use super::releases;

pub use crate::platform::env::bundle_version;

pub(super) fn extract_login_path(output: &str) -> Option<&str> {
    let (_, rest) = output.split_once("__VV_PATH__")?;
    let (path, _) = rest.split_once("__VV_END__")?;
    (!path.is_empty()).then_some(path)
}

pub(super) fn merge_path_entries(existing: Option<&std::ffi::OsStr>, login: &std::ffi::OsStr) -> std::ffi::OsString {
    let login_paths: Vec<PathBuf> = std::env::split_paths(login).filter(|p| !p.as_os_str().is_empty()).collect();
    let existing_paths: Vec<PathBuf> = existing
        .into_iter()
        .flat_map(std::env::split_paths)
        .filter(|p| !p.as_os_str().is_empty())
        .collect();
    let mut merged = Vec::with_capacity(existing_paths.len() + login_paths.len());
    for entry in &existing_paths {
        if !login_paths.contains(entry) && !merged.contains(entry) {
            merged.push(entry.clone());
        }
    }
    for entry in login_paths {
        if !merged.contains(&entry) {
            merged.push(entry);
        }
    }
    for entry in existing_paths {
        if !merged.contains(&entry) {
            merged.push(entry);
        }
    }
    std::env::join_paths(merged).unwrap_or_else(|_| login.to_os_string())
}

fn read_command_output_with_timeout(program: &str, args: &[&str], timeout: Duration) -> Option<String> {
    use std::os::unix::process::CommandExt as _;

    #[allow(
        clippy::disallowed_methods,
        reason = "pre-Tokio macOS login shell PATH probe; reaped via read_child_stdout_with_timeout"
    )]
    let mut child = std::process::Command::new(program)
        .args(args)
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::piped())
        .stderr(std::process::Stdio::null())
        .process_group(0)
        .spawn()
        .ok()?;
    let bytes = crate::platform::objc_app::read_child_stdout_with_timeout(&mut child, timeout)?;
    Some(String::from_utf8_lossy(&bytes).into_owned())
}

fn resolve_login_shell_path(timeout: Duration) -> Option<String> {
    let shell = std::env::var("SHELL")
        .ok()
        .filter(|s| Path::new(s).is_file())
        .unwrap_or_else(|| "/bin/zsh".into());
    let text = read_command_output_with_timeout(&shell, &["-ilc", "printf '__VV_PATH__%s__VV_END__' \"$PATH\""], timeout)?;
    extract_login_path(&text).map(str::to_string)
}

pub fn enter_bundle() {
    let exe = std::env::current_exe().ok();
    let bundle = exe.as_deref().and_then(Path::to_str).and_then(releases::bundle_of);
    if (bundle.is_some() || std::env::var_os("SHLVL").is_none())
        && !vibevalley_env::env::is_set("VIBEVALLEY_SKIP_LOGIN_PATH")
        && let Some(login_path) = resolve_login_shell_path(Duration::from_secs(2))
    {
        let merged = merge_path_entries(std::env::var_os("PATH").as_deref(), std::ffi::OsStr::new(&login_path));
        crate::platform::objc_app::set_startup_env("PATH", merged);
    }
    let Some(bundle) = bundle else {
        return;
    };
    for (key, folder) in [("VIBEVALLEY_ASSETS", "assets"), ("VIBEVALLEY_UI_BUNDLE", "ui")] {
        let path = Path::new(bundle).join("Contents/Resources").join(folder);
        if std::env::var_os(key).is_none() && path.is_dir() {
            crate::platform::objc_app::set_startup_env(key, path);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn login_path_reader_extracts_output_and_times_out_cleanly() {
        let text = read_command_output_with_timeout(
            "/bin/sh",
            &["-c", "printf '__VV_PATH__/opt/homebrew/bin:/usr/bin__VV_END__'"],
            Duration::from_secs(2),
        )
        .expect("stdout captured");
        assert_eq!(extract_login_path(&text), Some("/opt/homebrew/bin:/usr/bin"));

        let timed_out = read_command_output_with_timeout("/bin/sh", &["-c", "sleep 5"], Duration::from_millis(50));
        assert!(timed_out.is_none(), "stalled child must abort after timeout");
    }
}
