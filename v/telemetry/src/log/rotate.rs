//! Live size- and day-rotating log file writer with N-file retention,
//! bounded in-memory recent-line ring, and unified secret redaction.

use std::collections::VecDeque;
use std::fmt::Write as _;
use std::fs::{File, OpenOptions};
use std::io::Write as _;
use std::path::{Path, PathBuf};
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use parking_lot::Mutex;
use tracing_subscriber::Layer;

use v_core::core::secret::{REDACTED, global_redactor, is_sensitive_key};

pub const DEFAULT_MAX_LOG_BYTES: u64 = 5 * 1024 * 1024;
pub const DEFAULT_MAX_LOG_FILES: usize = 5;
pub const DEFAULT_MAX_LOG_AGE_DAYS: u64 = 7;
pub const MAX_RECENT_LOG_LINES: usize = 400;

/// Configuration for [`RotatingLogSink`].
#[derive(Debug, Clone)]
pub struct RotatingLogConfig {
    pub path: PathBuf,
    pub max_bytes: u64,
    pub max_files: usize,
    pub max_age_days: u64,
}

impl RotatingLogConfig {
    pub fn new(path: PathBuf) -> Self {
        Self {
            path,
            max_bytes: DEFAULT_MAX_LOG_BYTES,
            max_files: DEFAULT_MAX_LOG_FILES,
            max_age_days: DEFAULT_MAX_LOG_AGE_DAYS,
        }
    }
}

/// Thread-safe rotating file sink + in-memory recent-line ring.
pub struct RotatingLogSink {
    config: RotatingLogConfig,
    file: Option<File>,
    current_bytes: u64,
    current_day: (i16, i8, i8),
    lines: VecDeque<String>,
}

fn current_local_day() -> (i16, i8, i8) {
    let now = jiff::ZonedDateTime::now();
    (now.year(), now.month(), now.day())
}

fn rotated_path(base: &Path, index: usize) -> PathBuf {
    let stem = base.file_stem().and_then(|s| s.to_str()).unwrap_or("app");
    let ext = base.extension().and_then(|s| s.to_str()).unwrap_or("log");
    base.with_file_name(format!("{stem}.{index}.{ext}"))
}

impl RotatingLogSink {
    pub fn open(config: RotatingLogConfig) -> Self {
        Self::open_for_day(config, current_local_day())
    }

    pub(crate) fn open_for_day(config: RotatingLogConfig, day: (i16, i8, i8)) -> Self {
        let mut sink = Self {
            config,
            file: None,
            current_bytes: 0,
            current_day: day,
            lines: VecDeque::with_capacity(MAX_RECENT_LOG_LINES),
        };
        sink.prune_expired_rotated_files();
        sink.open_active_file();
        sink
    }

    pub fn path(&self) -> &Path {
        &self.config.path
    }

    pub fn recent_lines(&self) -> Vec<String> {
        self.lines.iter().cloned().collect()
    }

    fn open_active_file(&mut self) {
        if let Some(parent) = self.config.path.parent()
            && std::fs::create_dir_all(parent).is_err()
        {
            self.file = None;
            return;
        }
        if let Ok(meta) = std::fs::metadata(&self.config.path)
            && meta.len() >= self.config.max_bytes
        {
            self.rotate_files_on_disk();
        }
        match OpenOptions::new().create(true).append(true).open(&self.config.path) {
            Ok(file) => {
                self.current_bytes = file.metadata().map(|m| m.len()).unwrap_or(0);
                self.file = Some(file);
            }
            Err(_) => {
                self.file = None;
                self.current_bytes = 0;
            }
        }
    }

    fn rotate_files_on_disk(&mut self) {
        self.file = None;
        let max_files = self.config.max_files.max(1);
        let oldest = rotated_path(&self.config.path, max_files);
        let _ = std::fs::remove_file(&oldest);
        for idx in (1..max_files).rev() {
            let from = rotated_path(&self.config.path, idx);
            let to = rotated_path(&self.config.path, idx + 1);
            if from.exists() {
                let _ = std::fs::rename(&from, &to);
            }
        }
        if self.config.path.exists() {
            let first = rotated_path(&self.config.path, 1);
            let _ = std::fs::rename(&self.config.path, &first);
        }
        self.prune_expired_rotated_files();
    }

    fn prune_expired_rotated_files(&self) {
        if self.config.max_age_days == 0 {
            return;
        }
        let max_age = Duration::from_secs(self.config.max_age_days.saturating_mul(86_400));
        let now = std::time::UNIX_EPOCH + Duration::from_millis(v_core::time::now_ms().max(0) as u64);
        for idx in 1..=self.config.max_files.saturating_add(4) {
            let candidate = rotated_path(&self.config.path, idx);
            if let Ok(meta) = std::fs::metadata(&candidate)
                && let Ok(modified) = meta.modified()
                && let Ok(age) = now.duration_since(modified)
                && age > max_age
            {
                let _ = std::fs::remove_file(&candidate);
            }
        }
    }

    pub fn push_line(&mut self, line: String) {
        self.push_line_on_day(line, current_local_day());
    }

    pub(crate) fn push_line_on_day(&mut self, line: String, day: (i16, i8, i8)) {
        let added_bytes = (line.len() + 1) as u64;
        let day_changed = day != self.current_day;
        let size_exceeded = self.current_bytes > 0 && self.current_bytes.saturating_add(added_bytes) > self.config.max_bytes;
        if day_changed || size_exceeded {
            self.current_day = day;
            self.rotate_files_on_disk();
            self.open_active_file();
        }
        if let Some(file) = self.file.as_mut()
            && writeln!(file, "{line}").is_ok()
        {
            let _ = file.flush();
            self.current_bytes = self.current_bytes.saturating_add(added_bytes);
        }
        if self.lines.len() >= MAX_RECENT_LOG_LINES {
            self.lines.pop_front();
        }
        self.lines.push_back(line);
    }
}

static GLOBAL_SINK: OnceLock<Arc<Mutex<RotatingLogSink>>> = OnceLock::new();

pub(crate) fn install_global_sink(config: RotatingLogConfig) -> Arc<Mutex<RotatingLogSink>> {
    GLOBAL_SINK.get_or_init(|| Arc::new(Mutex::new(RotatingLogSink::open(config)))).clone()
}

/// Returns the active log file path if [`crate::log::init`] has been called.
pub fn log_file_path() -> Option<PathBuf> {
    GLOBAL_SINK.get().map(|s| s.lock().path().to_path_buf())
}

/// Returns up to [`MAX_RECENT_LOG_LINES`] recent redacted log lines from the active sink.
pub fn recent_lines() -> Vec<String> {
    GLOBAL_SINK.get().map(|s| s.lock().recent_lines()).unwrap_or_default()
}

struct RedactedLineVisitor {
    message: String,
    fields: String,
}

impl RedactedLineVisitor {
    fn new() -> Self {
        Self {
            message: String::new(),
            fields: String::new(),
        }
    }

    fn format_line(self, level: &tracing::Level, target: &str) -> String {
        let now = jiff::ZonedDateTime::now();
        let ts = format!("{:02}:{:02}:{:02}.{:03}", now.hour(), now.minute(), now.second(), now.millisecond());
        let mut out = format!("[{ts}] {level:<5} {target}");
        if !self.message.is_empty() {
            out.push_str(": ");
            out.push_str(&self.message);
        }
        if !self.fields.is_empty() {
            out.push(' ');
            out.push_str(&self.fields);
        }
        out
    }
}

impl tracing::field::Visit for RedactedLineVisitor {
    fn record_debug(&mut self, field: &tracing::field::Field, value: &dyn std::fmt::Debug) {
        if field.name() == "message" {
            let _ = write!(self.message, "{value:?}");
        } else {
            if !self.fields.is_empty() {
                self.fields.push(' ');
            }
            if is_sensitive_key(field.name()) {
                let _ = write!(self.fields, "{}={REDACTED}", field.name());
            } else {
                let _ = write!(self.fields, "{}={value:?}", field.name());
            }
        }
    }

    fn record_str(&mut self, field: &tracing::field::Field, value: &str) {
        if field.name() == "message" {
            self.message.push_str(value);
        } else {
            if !self.fields.is_empty() {
                self.fields.push(' ');
            }
            if is_sensitive_key(field.name()) {
                let _ = write!(self.fields, "{}={REDACTED}", field.name());
            } else {
                let _ = write!(self.fields, "{}={value}", field.name());
            }
        }
    }
}

/// Tracing layer writing redacted events into a [`RotatingLogSink`].
pub struct RotatingFileLayer {
    sink: Arc<Mutex<RotatingLogSink>>,
}

impl RotatingFileLayer {
    pub fn new(sink: Arc<Mutex<RotatingLogSink>>) -> Self {
        Self { sink }
    }
}

impl<S: tracing::Subscriber> Layer<S> for RotatingFileLayer {
    fn on_event(&self, event: &tracing::Event<'_>, _ctx: tracing_subscriber::layer::Context<'_, S>) {
        let meta = event.metadata();
        let mut visitor = RedactedLineVisitor::new();
        event.record(&mut visitor);
        let redactor = global_redactor();
        let mut count = 0u32;
        visitor.message = redactor.redact_owned(visitor.message, &mut count);
        visitor.fields = redactor.redact_owned(visitor.fields, &mut count);
        let line = visitor.format_line(meta.level(), meta.target());
        self.sink.lock().push_line(line);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rotates_mid_run_by_size_and_enforces_max_files() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("logs/server.log");
        let mut sink = RotatingLogSink::open_for_day(
            RotatingLogConfig {
                path: path.clone(),
                max_bytes: 32,
                max_files: 2,
                max_age_days: 7,
            },
            (2026, 12, 2),
        );

        for i in 0..6 {
            sink.push_line_on_day(format!("entry-{i:02}-padding-0123456789"), (2026, 12, 2));
        }

        assert!(path.is_file(), "active log must exist");
        assert!(rotated_path(&path, 1).is_file(), ".1.log must exist");
        assert!(rotated_path(&path, 2).is_file(), ".2.log must exist");
        assert!(!rotated_path(&path, 3).exists(), ".3.log must be pruned beyond max_files=2");

        let active = std::fs::read_to_string(&path).unwrap();
        assert!(active.contains("entry-05"), "latest entry must be in active file: {active}");
    }

    #[test]
    fn rotates_when_calendar_day_advances() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("logs/desktop.log");
        let mut sink = RotatingLogSink::open_for_day(
            RotatingLogConfig {
                path: path.clone(),
                max_bytes: 1024 * 1024,
                max_files: 3,
                max_age_days: 7,
            },
            (2026, 12, 2),
        );

        sink.push_line_on_day("day-one-line".into(), (2026, 12, 2));
        sink.push_line_on_day("day-two-line".into(), (2026, 12, 3));

        let prev = std::fs::read_to_string(rotated_path(&path, 1)).unwrap();
        let active = std::fs::read_to_string(&path).unwrap();
        assert_eq!(prev, "day-one-line\n");
        assert_eq!(active, "day-two-line\n");
    }

    #[test]
    fn ring_buffer_caps_at_max_recent_lines() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("logs/desktop.log");
        let mut sink = RotatingLogSink::open(RotatingLogConfig::new(path));
        for i in 0..(MAX_RECENT_LOG_LINES + 25) {
            sink.push_line(format!("line-{i}"));
        }
        let recent = sink.recent_lines();
        assert_eq!(recent.len(), MAX_RECENT_LOG_LINES);
        assert_eq!(recent.first().map(String::as_str), Some("line-25"));
        assert_eq!(recent.last().map(String::as_str), Some("line-424"));
    }
}
