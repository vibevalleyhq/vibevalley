use std::io::{self, Write};
use std::path::PathBuf;
use std::sync::OnceLock;

use tracing_subscriber::EnvFilter;
use tracing_subscriber::fmt::MakeWriter;
use tracing_subscriber::layer::SubscriberExt as _;
use tracing_subscriber::util::SubscriberInitExt as _;

use v_core::core::secret::global_redactor;

use super::rotate::{DEFAULT_MAX_LOG_AGE_DAYS, DEFAULT_MAX_LOG_BYTES, DEFAULT_MAX_LOG_FILES, RotatingFileLayer, RotatingLogConfig, install_global_sink};

/// Unified default log filter shared by standalone `vibevalley-server` and desktop `vibevalley-mac`.
pub const DEFAULT_LOG_FILTER: &str = "warn,vibevalley_mac=info,vibevalley_server=info,v_oar=info,v_agent=info,vibevalley_agent=info";

/// Extra filter directives appended when [`LogProfile::perf_trace`] is enabled so
/// desktop pipeline spans (`perf.chain`) and `nsh` engine commit/FPS monitors
/// (`nsh::fps`, `nsh::perf`) are not dropped by the default filter.
pub const PERF_TRACE_DIRECTIVES: &str = "perf.chain=info,nsh::fps=info,nsh::perf=info";

/// Process profile selecting the log file name under `<home>/logs/`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LogTarget {
    Server,
    Desktop,
}

impl LogTarget {
    pub const fn file_name(self) -> &'static str {
        match self {
            Self::Server => "server.log",
            Self::Desktop => "desktop.log",
        }
    }
}

/// Unified logging initialization profile shared by `vibevalley-server` and `vibevalley-mac`.
#[derive(Debug, Clone)]
pub struct LogProfile {
    pub target: LogTarget,
    pub home: PathBuf,
    pub verbose: bool,
    pub perf_trace: bool,
    pub max_bytes: u64,
    pub max_files: usize,
    pub max_age_days: u64,
}

impl LogProfile {
    pub fn server(home: PathBuf, verbose: bool) -> Self {
        Self {
            target: LogTarget::Server,
            home,
            verbose,
            perf_trace: false,
            max_bytes: DEFAULT_MAX_LOG_BYTES,
            max_files: DEFAULT_MAX_LOG_FILES,
            max_age_days: DEFAULT_MAX_LOG_AGE_DAYS,
        }
    }

    pub fn desktop(home: PathBuf, verbose: bool) -> Self {
        Self {
            target: LogTarget::Desktop,
            home,
            verbose,
            perf_trace: false,
            max_bytes: DEFAULT_MAX_LOG_BYTES,
            max_files: DEFAULT_MAX_LOG_FILES,
            max_age_days: DEFAULT_MAX_LOG_AGE_DAYS,
        }
    }

    pub fn with_perf_trace(mut self, enabled: bool) -> Self {
        self.perf_trace = enabled;
        self
    }

    pub fn log_path(&self) -> PathBuf {
        self.home.join("logs").join(self.target.file_name())
    }

    pub fn default_filter(&self) -> &'static str {
        if self.verbose { "info" } else { DEFAULT_LOG_FILTER }
    }
}

/// Error returned when parsing `VIBEVALLEY_LOG` / `RUST_LOG` fails.
#[derive(Debug, thiserror::Error)]
pub enum LogInitError {
    #[error("invalid log filter in {var}={value:?}: {reason}")]
    InvalidFilter { var: &'static str, value: String, reason: String },
}

static INSTALLED_TARGET: OnceLock<LogTarget> = OnceLock::new();

/// Returns which [`LogTarget`] installed the process-wide subscriber via [`init`] / [`init_with_layer`].
pub fn installed_target() -> Option<LogTarget> {
    INSTALLED_TARGET.get().copied()
}

/// Resolves and validates the [`EnvFilter`] from `VIBEVALLEY_LOG`, then `RUST_LOG`,
/// falling back to `profile.default_filter()` (plus [`PERF_TRACE_DIRECTIVES`] when
/// `profile.perf_trace` is enabled). Invalid filter syntax returns an error instead
/// of silently falling back.
pub fn resolve_filter(profile: &LogProfile, env_lookup: impl Fn(&str) -> Option<String>) -> Result<EnvFilter, LogInitError> {
    for var in ["VIBEVALLEY_LOG", "RUST_LOG"] {
        if let Some(raw) = env_lookup(var).filter(|s| !s.trim().is_empty()) {
            let effective = if profile.perf_trace {
                format!("{raw},{PERF_TRACE_DIRECTIVES}")
            } else {
                raw.clone()
            };
            return EnvFilter::try_new(&effective).map_err(|e| LogInitError::InvalidFilter {
                var,
                value: raw,
                reason: e.to_string(),
            });
        }
    }
    let base = profile.default_filter();
    if profile.perf_trace {
        Ok(EnvFilter::new(format!("{base},{PERF_TRACE_DIRECTIVES}")))
    } else {
        Ok(EnvFilter::new(base))
    }
}

/// Writer wrapper that scrubs secrets using [`global_redactor`] before forwarding bytes.
pub struct RedactingWriter<W: Write> {
    inner: W,
    buf: Vec<u8>,
}

impl<W: Write> RedactingWriter<W> {
    pub fn new(inner: W) -> Self {
        Self { inner, buf: Vec::new() }
    }

    fn flush_redacted(&mut self) -> io::Result<()> {
        if self.buf.is_empty() {
            return Ok(());
        }
        let redactor = global_redactor();
        let text = String::from_utf8_lossy(&self.buf);
        let mut count = 0u32;
        let clean = redactor.redact_cow(&text, &mut count);
        self.inner.write_all(clean.as_bytes())?;
        self.buf.clear();
        Ok(())
    }
}

impl<W: Write> Write for RedactingWriter<W> {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        self.buf.extend_from_slice(buf);
        if buf.contains(&b'\n') {
            self.flush_redacted()?;
        }
        Ok(buf.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        self.flush_redacted()?;
        self.inner.flush()
    }
}

impl<W: Write> Drop for RedactingWriter<W> {
    fn drop(&mut self) {
        let _ = self.flush_redacted();
    }
}

/// [`MakeWriter`] adapter that wraps every inner writer in [`RedactingWriter`].
#[derive(Clone, Copy, Default)]
pub struct RedactingMakeWriter<M = fn() -> io::Stderr> {
    inner: M,
}

impl RedactingMakeWriter<fn() -> io::Stderr> {
    pub fn stderr() -> Self {
        Self { inner: io::stderr }
    }
}

impl<M> RedactingMakeWriter<M> {
    pub fn new(inner: M) -> Self {
        Self { inner }
    }
}

impl<'a, M> MakeWriter<'a> for RedactingMakeWriter<M>
where
    M: MakeWriter<'a>,
{
    type Writer = RedactingWriter<M::Writer>;

    fn make_writer(&'a self) -> Self::Writer {
        RedactingWriter::new(self.inner.make_writer())
    }
}

use crate::timeline::TimelineLayer;

/// Unified subscriber initialization for standalone server and desktop app.
pub fn init_with_layer<L>(profile: LogProfile, extra_layer: Option<L>) -> Result<(), LogInitError>
where
    L: tracing_subscriber::Layer<
            tracing_subscriber::layer::Layered<
                TimelineLayer,
                tracing_subscriber::layer::Layered<
                    RotatingFileLayer,
                    tracing_subscriber::layer::Layered<
                        tracing_subscriber::fmt::Layer<
                            tracing_subscriber::layer::Layered<EnvFilter, tracing_subscriber::Registry>,
                            tracing_subscriber::fmt::format::DefaultFields,
                            tracing_subscriber::fmt::format::Format,
                            RedactingMakeWriter,
                        >,
                        tracing_subscriber::layer::Layered<EnvFilter, tracing_subscriber::Registry>,
                    >,
                >,
            >,
        > + Send
        + Sync
        + 'static,
{
    let filter = resolve_filter(&profile, |name| std::env::var(name).ok())?;
    let sink = install_global_sink(RotatingLogConfig {
        path: profile.log_path(),
        max_bytes: profile.max_bytes,
        max_files: profile.max_files,
        max_age_days: profile.max_age_days,
    });
    let _ = INSTALLED_TARGET.set(profile.target);
    let _ = tracing_subscriber::registry()
        .with(filter)
        .with(tracing_subscriber::fmt::layer().with_target(true).with_writer(RedactingMakeWriter::stderr()))
        .with(RotatingFileLayer::new(sink))
        .with(TimelineLayer::global())
        .with(extra_layer)
        .try_init();
    Ok(())
}

/// Initializes the unified global tracing subscriber without extra host layers.
pub fn init(profile: LogProfile) -> Result<(), LogInitError> {
    init_with_layer::<tracing_subscriber::layer::Identity>(profile, None)
}

#[cfg(test)]
mod tests {
    use std::sync::{Arc, Mutex};

    use super::*;

    #[derive(Clone, Default)]
    struct SharedBuf(Arc<Mutex<Vec<u8>>>);

    struct BufGuard(Arc<Mutex<Vec<u8>>>);

    impl Write for BufGuard {
        fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
            self.0.lock().unwrap().extend_from_slice(buf);
            Ok(buf.len())
        }

        fn flush(&mut self) -> io::Result<()> {
            Ok(())
        }
    }

    impl<'a> MakeWriter<'a> for SharedBuf {
        type Writer = BufGuard;

        fn make_writer(&'a self) -> Self::Writer {
            BufGuard(self.0.clone())
        }
    }

    #[test]
    fn redacting_writer_scrubs_tracing_events_before_output() {
        let buf = SharedBuf::default();
        let subscriber = tracing_subscriber::fmt()
            .with_ansi(false)
            .with_writer(RedactingMakeWriter::new(buf.clone()))
            .finish();
        tracing::subscriber::with_default(subscriber, || {
            tracing::info!(api_key = "sk-fake-trace-secret-1234", "token sk-fake-trace-secret-5678");
        });
        let rendered = String::from_utf8(buf.0.lock().unwrap().clone()).unwrap();
        assert!(rendered.contains("[REDACTED]"), "expected redaction in: {rendered}");
        assert!(!rendered.contains("sk-fake-trace-secret-1234"), "secret leaked: {rendered}");
        assert!(!rendered.contains("sk-fake-trace-secret-5678"), "secret leaked: {rendered}");
    }

    #[test]
    fn resolve_filter_supports_perf_trace_and_rejects_invalid_directive() {
        let server = LogProfile::server(PathBuf::from("/tmp/vv"), false);
        let desktop = LogProfile::desktop(PathBuf::from("/tmp/vv"), false).with_perf_trace(true);
        assert_eq!(server.default_filter(), desktop.default_filter());
        assert_eq!(server.log_path(), PathBuf::from("/tmp/vv/logs/server.log"));
        assert_eq!(desktop.log_path(), PathBuf::from("/tmp/vv/logs/desktop.log"));

        let perf_filter = resolve_filter(&desktop, |_| None).unwrap().to_string();
        assert!(perf_filter.contains("nsh::fps=info"), "filter={perf_filter}");
        assert!(perf_filter.contains("nsh::perf=info"), "filter={perf_filter}");
        assert!(perf_filter.contains("perf.chain=info"), "filter={perf_filter}");

        let err = resolve_filter(&server, |k| (k == "VIBEVALLEY_LOG").then(|| "vibevalley_server=[bad".into())).unwrap_err();
        assert!(err.to_string().contains("VIBEVALLEY_LOG"));
    }
}
