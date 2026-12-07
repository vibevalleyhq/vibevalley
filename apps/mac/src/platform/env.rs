//! Zero-dependency desktop host environment, paths, bundle version, devtools flags,
//! and startup failure descriptors shared across `log`, `serving`, `hosted`, `update`,
//! `applet`, `shell`, and `debug`.

use std::path::{Path, PathBuf};

pub use vibevalley_env::plist::plist_version;
pub(crate) use vibevalley_env::plist::{PlistDict, plist_string, xml_escape};

/// The farm's home: `VIBEVALLEY_HOME`, else `$HOME/<current_channel().home_dir_name()>`.
pub fn server_home() -> PathBuf {
    vibevalley_server::home::home()
}

/// Resolves `VIBEVALLEY_WORK_ROOT`, defaulting to `~/vibevalley-dev`.
pub fn work_root() -> PathBuf {
    vibevalley_server::Config::default_work_root()
}

/// Default local directory for standalone Dolly video projects (`<work_root>/videos`).
pub fn videos_root() -> PathBuf {
    work_root().join("videos")
}

/// Extracts the enclosing `.app` bundle path from an executable path.
pub fn bundle_of(exe: &str) -> Option<&str> {
    let at = exe.rfind(".app/Contents/MacOS/")?;
    Some(&exe[..at + ".app".len()])
}

pub fn bundle_version() -> String {
    let exe = std::env::current_exe().ok();
    exe.as_deref()
        .and_then(Path::to_str)
        .and_then(bundle_of)
        .and_then(|b| std::fs::read_to_string(Path::new(b).join("Contents/Info.plist")).ok())
        .and_then(|xml| {
            let dict = PlistDict::parse(&xml);
            dict.string("VibeValleyVersion")
                .or_else(|| dict.string("CFBundleShortVersionString"))
                .map(|s| s.trim().to_string())
        })
        .unwrap_or_else(|| env!("CARGO_PKG_VERSION").to_string())
}

pub fn devtools_enabled_from(raw: Option<&str>) -> bool {
    raw.is_some_and(|v| vibevalley_env::env::parse_bool("VIBEVALLEY_DEBUG", v).unwrap_or(false))
}

pub fn devtools_enabled() -> bool {
    devtools_enabled_from(vibevalley_env::env::var("VIBEVALLEY_DEBUG").as_deref())
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StartupFailureKind {
    AlreadyRunning,
    DatabaseSchema,
    Database,
    ServerBoot,
    HttpBind,
    RemoteConnection,
    WorkspaceStore,
}

impl StartupFailureKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::AlreadyRunning => "already_running",
            Self::DatabaseSchema => "database_schema",
            Self::Database => "database",
            Self::ServerBoot => "server_boot",
            Self::HttpBind => "http_bind",
            Self::RemoteConnection => "remote_connection",
            Self::WorkspaceStore => "workspace_store",
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StartupFailure {
    pub kind: StartupFailureKind,
    pub summary: String,
    pub detail: Option<String>,
    pub db_path: Option<PathBuf>,
    pub home_dir: PathBuf,
}

impl StartupFailure {
    pub fn simple(kind: StartupFailureKind, summary: impl Into<String>, home_dir: PathBuf) -> Self {
        Self {
            kind,
            summary: summary.into(),
            detail: None,
            db_path: None,
            home_dir,
        }
    }

    pub fn from_start_error(err: &vibevalley_server::StartError, home_dir: PathBuf) -> Self {
        let kind = match err.kind {
            vibevalley_server::StartErrorKind::AlreadyRunning => StartupFailureKind::AlreadyRunning,
            vibevalley_server::StartErrorKind::DatabaseSchema => StartupFailureKind::DatabaseSchema,
            vibevalley_server::StartErrorKind::Database => StartupFailureKind::Database,
            vibevalley_server::StartErrorKind::Storage | vibevalley_server::StartErrorKind::Boot => StartupFailureKind::ServerBoot,
        };
        Self {
            kind,
            summary: err.to_string(),
            detail: err.detail.clone(),
            db_path: err.db_path.clone(),
            home_dir,
        }
    }
}
