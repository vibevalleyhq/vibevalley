//! Process-wide panic hook writing redacted crash reports to `<home>/crash/crash-<ts>.txt`.

use std::backtrace::Backtrace;
use std::fs::OpenOptions;
use std::io::Write as _;
use std::path::{Path, PathBuf};
use std::sync::OnceLock;

use crate::core::secret::global_redactor;

static HOOK_INSTALLED: OnceLock<PathBuf> = OnceLock::new();

/// Directory storing crash reports under `home`: `<home>/crash`.
pub fn crash_dir(home: &Path) -> PathBuf {
    home.join("crash")
}

/// Returns whether [`install_panic_hook`] has been installed in this process.
pub fn panic_hook_installed() -> bool {
    HOOK_INSTALLED.get().is_some()
}

/// Formats and writes a redacted crash report into `<home>/crash/crash-<ts_ms>.txt`.
pub fn write_crash_report(home: &Path, app: &str, version: &str, thread: &str, location: &str, message: &str, backtrace: &str) -> std::io::Result<PathBuf> {
    let dir = crash_dir(home);
    std::fs::create_dir_all(&dir)?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt as _;
        let _ = std::fs::set_permissions(&dir, std::fs::Permissions::from_mode(0o700));
    }
    let ts_ms = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_millis())
        .unwrap_or(0);
    let path = dir.join(format!("crash-{ts_ms}.txt"));

    let raw = format!(
        "VibeValley Crash Report\n\
         =======================\n\
         App: {app}\n\
         Version: {version}\n\
         OS / Arch: {} / {}\n\
         Timestamp (ms): {ts_ms}\n\
         Thread: {thread}\n\
         Location: {location}\n\
         Message: {message}\n\n\
         Backtrace:\n\
         {backtrace}\n",
        std::env::consts::OS,
        std::env::consts::ARCH,
    );
    let mut count = 0u32;
    let redacted = global_redactor().redact_str(&raw, &mut count);

    let mut opts = OpenOptions::new();
    opts.create(true).write(true).truncate(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt as _;
        opts.mode(0o600);
    }
    let mut file = opts.open(&path)?;
    file.write_all(redacted.as_bytes())?;
    let _ = file.sync_all();
    Ok(path)
}

/// Returns the most recent crash report file under `<home>/crash/`, if any.
pub fn latest_crash_report(home: &Path) -> Option<PathBuf> {
    let mut entries: Vec<PathBuf> = list_crash_reports(home);
    entries.pop()
}

/// Returns crash report files under `<home>/crash/` sorted oldest-to-newest by filename.
pub fn list_crash_reports(home: &Path) -> Vec<PathBuf> {
    let dir = crash_dir(home);
    let Ok(read) = std::fs::read_dir(&dir) else {
        return Vec::new();
    };
    let mut files: Vec<PathBuf> = read
        .flatten()
        .map(|e| e.path())
        .filter(|p| p.is_file() && p.extension().and_then(|s| s.to_str()) == Some("txt"))
        .collect();
    files.sort();
    files
}

/// Installs the process-wide panic hook writing redacted crash reports to `<home>/crash/`.
/// Safe to call once per process; chains the previously installed hook.
pub fn install_panic_hook(home: PathBuf, app: &'static str, version: &'static str) {
    if HOOK_INSTALLED.set(home.clone()).is_err() {
        return;
    }
    let prev = std::panic::take_hook();
    std::panic::set_hook(Box::new(move |info| {
        let thread = std::thread::current().name().unwrap_or("unnamed").to_owned();
        let location = info
            .location()
            .map(|l| format!("{}:{}:{}", l.file(), l.line(), l.column()))
            .unwrap_or_else(|| "<unknown>".to_owned());
        let message = if let Some(s) = info.payload().downcast_ref::<&str>() {
            (*s).to_owned()
        } else if let Some(s) = info.payload().downcast_ref::<String>() {
            s.clone()
        } else {
            "<non-string panic payload>".to_owned()
        };
        let bt = Backtrace::force_capture().to_string();
        match write_crash_report(&home, app, version, &thread, &location, &message, &bt) {
            Ok(path) => {
                tracing::error!(path = %path.display(), location = %location, "panic captured; crash report written");
            }
            Err(err) => {
                tracing::error!(error = %err, location = %location, "panic captured; failed to write crash report");
            }
        }
        prev(info);
    }));
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn write_crash_report_creates_redacted_file_under_home_crash() {
        let dir = tempfile::tempdir().unwrap();
        let path = write_crash_report(
            dir.path(),
            "vibevalley-server",
            "0.1.0-test",
            "worker-1",
            "crates/server/src/app.rs:42:1",
            "failed with sk-crash-secret-99999",
            "0: vibevalley::test_frame",
        )
        .unwrap();
        assert!(path.starts_with(crash_dir(dir.path())));
        let body = std::fs::read_to_string(&path).unwrap();
        assert!(body.contains("App: vibevalley-server"));
        assert!(body.contains("[REDACTED]"));
        assert!(!body.contains("sk-crash-secret-99999"));
        assert_eq!(latest_crash_report(dir.path()), Some(path));
    }
}
