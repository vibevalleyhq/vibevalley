//! Desktop tracing initialization (via unified `v_telemetry::init_with_layer`),
//! VDP log forwarding layer, and redacted diagnostic report formatting.

use std::fmt::Write as _;
use std::path::{Path, PathBuf};

use v_core::core::secret::{REDACTED, global_redactor, is_sensitive_key};
use v_telemetry::{LogProfile, init_with_layer};

use crate::platform::env::StartupFailure;

pub fn profile() -> LogProfile {
    LogProfile::desktop(crate::platform::env::server_home(), crate::platform::env::devtools_enabled()).with_perf_trace(crate::platform::perf::trace_enabled())
}

pub fn log_file_path() -> PathBuf {
    v_telemetry::log_file_path().unwrap_or_else(|| profile().log_path())
}

pub fn recent_lines() -> Vec<String> {
    v_telemetry::recent_lines()
}

struct VdpLineVisitor {
    message: String,
    fields: serde_json::Map<String, serde_json::Value>,
    log_target: Option<String>,
}

impl VdpLineVisitor {
    fn new() -> Self {
        Self {
            message: String::new(),
            fields: serde_json::Map::new(),
            log_target: None,
        }
    }

    fn insert_redacted(&mut self, name: &str, raw: String) {
        let value = if is_sensitive_key(name) {
            REDACTED.to_string()
        } else {
            let mut count = 0u32;
            global_redactor().redact_owned(raw, &mut count)
        };
        self.fields.insert(name.to_string(), serde_json::Value::String(value));
    }
}

impl tracing::field::Visit for VdpLineVisitor {
    fn record_i64(&mut self, field: &tracing::field::Field, value: i64) {
        if is_sensitive_key(field.name()) {
            self.fields.insert(field.name().to_string(), serde_json::Value::String(REDACTED.to_string()));
        } else {
            self.fields.insert(field.name().to_string(), serde_json::Value::from(value));
        }
    }

    fn record_u64(&mut self, field: &tracing::field::Field, value: u64) {
        if is_sensitive_key(field.name()) {
            self.fields.insert(field.name().to_string(), serde_json::Value::String(REDACTED.to_string()));
        } else {
            self.fields.insert(field.name().to_string(), serde_json::Value::from(value));
        }
    }

    fn record_bool(&mut self, field: &tracing::field::Field, value: bool) {
        if is_sensitive_key(field.name()) {
            self.fields.insert(field.name().to_string(), serde_json::Value::String(REDACTED.to_string()));
        } else {
            self.fields.insert(field.name().to_string(), serde_json::Value::from(value));
        }
    }

    fn record_f64(&mut self, field: &tracing::field::Field, value: f64) {
        if is_sensitive_key(field.name()) {
            self.fields.insert(field.name().to_string(), serde_json::Value::String(REDACTED.to_string()));
        } else {
            self.fields.insert(field.name().to_string(), serde_json::Value::from(value));
        }
    }

    fn record_debug(&mut self, field: &tracing::field::Field, value: &dyn std::fmt::Debug) {
        if field.name() == "message" {
            let _ = write!(self.message, "{value:?}");
        } else if field.name() == "log.target" {
            self.log_target = Some(format!("{value:?}").trim_matches('"').to_string());
        } else {
            self.insert_redacted(field.name(), format!("{value:?}"));
        }
    }

    fn record_str(&mut self, field: &tracing::field::Field, value: &str) {
        if field.name() == "message" {
            self.message.push_str(value);
        } else if field.name() == "log.target" {
            self.log_target = Some(value.to_string());
        } else {
            self.insert_redacted(field.name(), value.to_string());
        }
    }
}

struct VdpLogLayer;

impl<S: tracing::Subscriber> tracing_subscriber::Layer<S> for VdpLogLayer {
    fn on_event(&self, event: &tracing::Event<'_>, _ctx: tracing_subscriber::layer::Context<'_, S>) {
        let meta = event.metadata();
        let target = meta.target();
        let maybe_nsh_fps = target == "nsh::fps" || (target == "log" && crate::platform::perf::trace_enabled());
        let vdp_active = crate::platform::vdp_bus::is_vdp_log_active();
        if !maybe_nsh_fps && !vdp_active {
            return;
        }
        let mut visitor = VdpLineVisitor::new();
        event.record(&mut visitor);
        let effective_target = visitor.log_target.as_deref().unwrap_or(target);
        if effective_target == "nsh::fps" {
            crate::platform::perf::record_nsh_fps_line(visitor.message.clone());
            if !vdp_active {
                return;
            }
        } else if !vdp_active {
            return;
        }
        let mut count = 0u32;
        visitor.message = global_redactor().redact_owned(visitor.message, &mut count);
        let level = match *meta.level() {
            tracing::Level::TRACE => vibevalley_protocol::VdpLogLevel::Trace,
            tracing::Level::DEBUG => vibevalley_protocol::VdpLogLevel::Debug,
            tracing::Level::INFO => vibevalley_protocol::VdpLogLevel::Info,
            tracing::Level::WARN => vibevalley_protocol::VdpLogLevel::Warn,
            tracing::Level::ERROR => vibevalley_protocol::VdpLogLevel::Error,
        };
        let fields = (!visitor.fields.is_empty()).then_some(serde_json::Value::Object(visitor.fields));
        crate::platform::vdp_bus::emit_log_entry(level, effective_target, visitor.message, fields);
    }
}

pub fn init() {
    use tracing_subscriber::layer::Layer as _;

    let host_layer = crate::platform::host::OsLogLayer::new().and_then(VdpLogLayer);
    if let Err(err) = init_with_layer(profile(), Some(host_layer)) {
        eprintln!("vibevalley-mac: {err}");
        std::process::exit(1);
    }
}

pub fn format_diagnostic_report(failure: Option<&StartupFailure>, lines: &[String], log_path: &Path, extra_note: Option<&str>) -> String {
    let channel = vibevalley_env::home::current_channel();
    let version = crate::platform::env::bundle_version();
    let home_dir = failure.map(|f| f.home_dir.clone()).unwrap_or_else(crate::platform::env::server_home);
    let store_path = crate::platform::host::Storage::configured().database;

    let mut out = String::new();
    let _ = writeln!(out, "VibeValley Startup Diagnostics");
    let _ = writeln!(out, "==============================");
    let _ = writeln!(out, "Channel: {}", channel.as_str());
    let _ = writeln!(out, "Version: {version}");
    let _ = writeln!(out, "OS / Arch: {} / {}", std::env::consts::OS, std::env::consts::ARCH);
    let _ = writeln!(out, "Home dir: {}", home_dir.display());
    if let Some(db_path) = failure.and_then(|f| f.db_path.as_ref()) {
        let _ = writeln!(out, "Server DB: {}", db_path.display());
    } else {
        let _ = writeln!(out, "Server DB: {}", home_dir.join("server.db").display());
    }
    let _ = writeln!(out, "Workspace store: {}", store_path.display());
    let _ = writeln!(out, "Desktop log file: {}", log_path.display());

    let redactor = global_redactor();
    let mut redacted_count = 0u32;

    if let Some(fail) = failure {
        let _ = writeln!(out);
        let _ = writeln!(out, "Failure kind: {}", fail.kind.as_str());
        let _ = writeln!(out, "Summary: {}", redactor.redact_cow(&fail.summary, &mut redacted_count));
        if let Some(detail) = &fail.detail {
            let _ = writeln!(out);
            let _ = writeln!(out, "Details:");
            let _ = writeln!(out, "{}", redactor.redact_cow(detail, &mut redacted_count));
        }
    }

    if let Some(note) = extra_note
        && !note.trim().is_empty()
    {
        let _ = writeln!(out);
        let _ = writeln!(out, "Note: {}", redactor.redact_cow(note, &mut redacted_count));
    }

    let _ = writeln!(out);
    let _ = writeln!(out, "Recent Logs ({} lines):", lines.len());
    if lines.is_empty() {
        let _ = writeln!(out, "(none)");
    } else {
        for line in lines {
            let _ = writeln!(out, "{}", redactor.redact_cow(line, &mut redacted_count));
        }
    }
    out
}

pub fn build_diagnostic_report(failure: Option<&StartupFailure>, extra_note: Option<&str>) -> String {
    let lines = recent_lines();
    let path = log_file_path();
    format_diagnostic_report(failure, &lines, &path, extra_note)
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;

    use tracing_subscriber::layer::SubscriberExt as _;
    use v_core::sync::Mutex;
    use v_telemetry::{DEFAULT_LOG_FILTER, LogTarget, RotatingFileLayer, RotatingLogConfig, RotatingLogSink};

    use super::*;
    use crate::platform::env::StartupFailureKind;

    #[test]
    fn desktop_and_server_share_unified_log_filter_and_kit_init_profile() {
        let mac_profile = LogProfile::desktop(PathBuf::from("/tmp/vv"), false);
        let srv_profile = vibevalley_server::log::profile(PathBuf::from("/tmp/vv"), false);
        assert_eq!(mac_profile.target, LogTarget::Desktop);
        assert_eq!(srv_profile.target, LogTarget::Server);
        assert_eq!(mac_profile.default_filter(), DEFAULT_LOG_FILTER);
        assert_eq!(srv_profile.default_filter(), DEFAULT_LOG_FILTER);
        assert_eq!(mac_profile.log_path(), PathBuf::from("/tmp/vv/logs/desktop.log"));
        assert_eq!(srv_profile.log_path(), PathBuf::from("/tmp/vv/logs/server.log"));
    }

    #[test]
    fn diagnostic_report_includes_failure_detail_and_logs() {
        let failure = StartupFailure {
            kind: StartupFailureKind::DatabaseSchema,
            summary: "legacy database without migration tracking".into(),
            detail: Some("Detected schema drift (2 table(s)):\n  - session: missing columns: controller".into()),
            db_path: Some(PathBuf::from("/tmp/alpha/server.db")),
            home_dir: PathBuf::from("/tmp/alpha"),
        };
        let report = format_diagnostic_report(
            Some(&failure),
            &["[15:20:00.001] ERROR vibevalley_server::db: schema check failed".into()],
            Path::new("/tmp/alpha/logs/desktop.log"),
            None,
        );
        assert!(report.contains("Failure kind: database_schema"));
        assert!(report.contains("Server DB: /tmp/alpha/server.db"));
        assert!(report.contains("Desktop log file: /tmp/alpha/logs/desktop.log"));
        assert!(report.contains("missing columns: controller"));
        assert!(report.contains("[15:20:00.001] ERROR"));
    }

    #[test]
    fn info_event_with_fake_secret_is_redacted_in_desktop_log_and_diagnostic_report() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("logs/desktop.log");
        let sink = Arc::new(Mutex::new(RotatingLogSink::open(RotatingLogConfig::new(path.clone()))));
        let subscriber = tracing_subscriber::registry().with(RotatingFileLayer::new(sink.clone()));

        let fake_api_key = "fake-plain-api-key-0001";
        let fake_sk = "sk-fake-deepseek-987654321";
        let fake_gh = "ghp_FakeGitHubToken123456";

        tracing::subscriber::with_default(subscriber, || {
            tracing::info!(
                api_key = fake_api_key,
                token = fake_gh,
                "request failed with {fake_sk} and Bearer rawbearer9999"
            );
        });

        let disk_log = std::fs::read_to_string(&path).unwrap();
        let lines = sink.lock().recent_lines();
        let report = format_diagnostic_report(None, &lines, &path, Some(&format!("extra note with {fake_sk} and api_key={fake_api_key}")));

        for output in [&disk_log, &report] {
            assert!(output.contains(REDACTED), "expected redaction marker in: {output}");
            for secret in [fake_api_key, fake_sk, fake_gh, "rawbearer9999"] {
                assert!(!output.contains(secret), "secret `{secret}` leaked in: {output}");
            }
        }
    }

    #[test]
    fn default_log_filter_targets_real_tracing_crates() {
        assert!(!DEFAULT_LOG_FILTER.contains("vibevalley_runtime"));
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).parent().unwrap().parent().unwrap();
        for directive in DEFAULT_LOG_FILTER.split(',') {
            let Some((target, _level)) = directive.split_once('=') else {
                continue;
            };
            let Some(crate_name) = target.strip_prefix("vibevalley_") else {
                continue;
            };
            let cargo_toml = if crate_name == "mac" {
                root.join("apps/mac/Cargo.toml")
            } else {
                root.join("crates").join(crate_name).join("Cargo.toml")
            };
            let manifest = std::fs::read_to_string(&cargo_toml).unwrap_or_else(|e| panic!("missing crate manifest {}: {e}", cargo_toml.display()));
            assert!(
                manifest.contains("tracing"),
                "default log filter target `{target}` points to crate without tracing dependency: {}",
                cargo_toml.display()
            );
        }
    }
}
