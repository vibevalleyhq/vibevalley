//! Single typed registry and boundary decoder for VibeValley environment variables
//! (`VIBEVALLEY_*`, `DEEPSEEK_*`, `GITHUB_TOKEN`).
//!
//! Every `VIBEVALLEY_*` and `DEEPSEEK_*` process lookup across workspace crates flows
//! through this module so names, types, defaults, secret redaction, and parse errors
//! have one source of truth (enforced by `v-ward` rule `no-scattered-vibevalley-env`).

use std::ffi::OsString;
use std::fmt;
use std::path::PathBuf;

use crate::home::ReleaseChannel;
use vibevalley_protocol::Secret;

/// Which binaries/subsystems read a given environment variable.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum EnvScope {
    Server,
    Mac,
    Cli,
    Shared,
}

/// Value type decoded at process startup for a registered environment variable.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum EnvType {
    String,
    Path,
    Bool,
    Port,
    U64,
    Usize,
    Csv,
    Channel,
    Url,
    LogFilter,
}

/// Static metadata row for one registered environment variable.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct EnvSpec {
    pub name: &'static str,
    pub kind: EnvType,
    pub default: Option<&'static str>,
    pub secret: bool,
    pub scopes: &'static [EnvScope],
    pub description: &'static str,
}

/// Typed decode error returned when an environment variable holds an invalid value.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EnvError {
    pub name: &'static str,
    pub reason: String,
}

impl fmt::Display for EnvError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "invalid environment variable {}: {}", self.name, self.reason)
    }
}

impl std::error::Error for EnvError {}

/// Single source of truth for all VibeValley environment variables.
pub const ENV_REGISTRY: &[EnvSpec] = &[
    EnvSpec {
        name: "DEEPSEEK_API_KEY",
        kind: EnvType::String,
        default: None,
        secret: true,
        scopes: &[EnvScope::Server, EnvScope::Cli],
        description: "DeepSeek API key supplied at startup.",
    },
    EnvSpec {
        name: "DEEPSEEK_BASE_URL",
        kind: EnvType::Url,
        default: Some("https://api.deepseek.com"),
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Override base URL for DeepSeek OpenAI-compatible API.",
    },
    EnvSpec {
        name: "GITHUB_TOKEN",
        kind: EnvType::String,
        default: None,
        secret: true,
        scopes: &[EnvScope::Server],
        description: "GitHub personal access token for PR publishing and polling.",
    },
    EnvSpec {
        name: "VIBEVALLEY_AGENT_STARTERS",
        kind: EnvType::Csv,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Comma-separated starter agent template IDs to install on boot.",
    },
    EnvSpec {
        name: "VIBEVALLEY_AGENTS_TRACE",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Directory where raw coding-agent process traces are written.",
    },
    EnvSpec {
        name: "VIBEVALLEY_APPS_DIR",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Override directory where macOS WebView applets are installed.",
    },
    EnvSpec {
        name: "VIBEVALLEY_ASSETS",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server, EnvScope::Mac],
        description: "Override path to Papertrails static assets directory.",
    },
    EnvSpec {
        name: "VIBEVALLEY_ASSETS_REPO",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Shared],
        description: "Path to sibling vibevalley-assets repository.",
    },
    EnvSpec {
        name: "VIBEVALLEY_CHANNEL",
        kind: EnvType::Channel,
        default: Some("dev"),
        secret: false,
        scopes: &[EnvScope::Shared],
        description: "Release channel override (dev, alpha, beta, release).",
    },
    EnvSpec {
        name: "VIBEVALLEY_CONTROL_PLANE_LABEL",
        kind: EnvType::String,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Display label for desktop remote control-plane override.",
    },
    EnvSpec {
        name: "VIBEVALLEY_CONTROL_PLANE_TOKEN",
        kind: EnvType::String,
        default: None,
        secret: true,
        scopes: &[EnvScope::Mac],
        description: "Bearer token for desktop remote control-plane override.",
    },
    EnvSpec {
        name: "VIBEVALLEY_CONTROL_PLANE_URL",
        kind: EnvType::Url,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Base URL for desktop remote control-plane override.",
    },
    EnvSpec {
        name: "VIBEVALLEY_DATABASE_URL",
        kind: EnvType::Url,
        default: None,
        secret: true,
        scopes: &[EnvScope::Server],
        description: "Database connection URL (SQLite or PostgreSQL).",
    },
    EnvSpec {
        name: "VIBEVALLEY_DEBUG",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Server, EnvScope::Mac],
        description: "Enables debug logging and devtools.",
    },
    EnvSpec {
        name: "VIBEVALLEY_DEBUG_PORT",
        kind: EnvType::Port,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Explicit loopback port for the VDP devtools WebSocket server.",
    },
    EnvSpec {
        name: "VIBEVALLEY_DIORAMA_DIST",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Override path to diorama static assets.",
    },
    EnvSpec {
        name: "VIBEVALLEY_EMBED_UI",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Embeds compiled UI bundle into vibevalley-mac binary at build time.",
    },
    EnvSpec {
        name: "VIBEVALLEY_FAKE_SERVER",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Fixture directory for running desktop UI against FakeServer.",
    },
    EnvSpec {
        name: "VIBEVALLEY_GIT_EMAILS",
        kind: EnvType::Csv,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Comma-separated git author emails treated as the user.",
    },
    EnvSpec {
        name: "VIBEVALLEY_GITHUB_PR_POLL_SECONDS",
        kind: EnvType::U64,
        default: Some("180"),
        secret: false,
        scopes: &[EnvScope::Server],
        description: "GitHub PR status polling interval in seconds.",
    },
    EnvSpec {
        name: "VIBEVALLEY_HOME",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Shared],
        description: "VibeValley data home directory override.",
    },
    EnvSpec {
        name: "VIBEVALLEY_IO_WORKERS",
        kind: EnvType::Usize,
        default: None,
        secret: false,
        scopes: &[EnvScope::Shared],
        description: "Worker thread count for the shared Tokio runtime.",
    },
    EnvSpec {
        name: "VIBEVALLEY_ISLAND",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Explicit path to the macOS Dynamic Island helper binary.",
    },
    EnvSpec {
        name: "VIBEVALLEY_LOG",
        kind: EnvType::LogFilter,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server, EnvScope::Mac],
        description: "Tracing EnvFilter directive string.",
    },
    EnvSpec {
        name: "VIBEVALLEY_NO_ANIMATION",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Disables UI and diorama animations.",
    },
    EnvSpec {
        name: "VIBEVALLEY_NO_ISLAND",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Disables launching the macOS Dynamic Island helper.",
    },
    EnvSpec {
        name: "VIBEVALLEY_NO_OPENING",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Skips the desktop opening animation.",
    },
    EnvSpec {
        name: "VIBEVALLEY_NOTARY_PROFILE",
        kind: EnvType::String,
        default: None,
        secret: false,
        scopes: &[EnvScope::Shared],
        description: "Apple notarytool keychain profile for release signing.",
    },
    EnvSpec {
        name: "VIBEVALLEY_OAR_DEPTH",
        kind: EnvType::U64,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Nesting depth counter for spawned coding-agent subprocesses.",
    },
    EnvSpec {
        name: "VIBEVALLEY_PORT",
        kind: EnvType::Port,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server, EnvScope::Mac],
        description: "Loopback HTTP listener port override.",
    },
    EnvSpec {
        name: "VIBEVALLEY_REMOTE_ALLOW_ALL",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Allows remote listener to bind any interface (including 0.0.0.0).",
    },
    EnvSpec {
        name: "VIBEVALLEY_REMOTE_ALLOW_LAN",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Allows remote listener to bind plaintext RFC1918 LAN / IPv6 ULA addresses.",
    },
    EnvSpec {
        name: "VIBEVALLEY_REMOTE_BIND",
        kind: EnvType::String,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Explicit IP address for the remote listener.",
    },
    EnvSpec {
        name: "VIBEVALLEY_REMOTE_TOKEN",
        kind: EnvType::String,
        default: None,
        secret: true,
        scopes: &[EnvScope::Cli],
        description: "Bearer token override for CLI remote requests.",
    },
    EnvSpec {
        name: "VIBEVALLEY_S3_ACCESS_KEY_ID",
        kind: EnvType::String,
        default: None,
        secret: true,
        scopes: &[EnvScope::Server],
        description: "S3 access key ID override for object storage backend.",
    },
    EnvSpec {
        name: "VIBEVALLEY_S3_ENDPOINT",
        kind: EnvType::Url,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Custom S3-compatible endpoint URL for object storage backend.",
    },
    EnvSpec {
        name: "VIBEVALLEY_S3_REGION",
        kind: EnvType::String,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "S3 region override for object storage backend.",
    },
    EnvSpec {
        name: "VIBEVALLEY_S3_SECRET_ACCESS_KEY",
        kind: EnvType::String,
        default: None,
        secret: true,
        scopes: &[EnvScope::Server],
        description: "S3 secret access key override for object storage backend.",
    },
    EnvSpec {
        name: "VIBEVALLEY_SANDBOX",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Cli],
        description: "Marks the machine agent as running inside an isolated sandbox.",
    },
    EnvSpec {
        name: "VIBEVALLEY_SERVER",
        kind: EnvType::Url,
        default: None,
        secret: false,
        scopes: &[EnvScope::Cli],
        description: "Server base URL override for CLI commands.",
    },
    EnvSpec {
        name: "VIBEVALLEY_SERVER_BIN",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Shared],
        description: "Override path to vibevalley-server binary in verification scripts.",
    },
    EnvSpec {
        name: "VIBEVALLEY_SERVER_NAME",
        kind: EnvType::String,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Display name for this VibeValley machine.",
    },
    EnvSpec {
        name: "VIBEVALLEY_SHIM_BIN",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Override path to macOS Applet WebView shim binary.",
    },
    EnvSpec {
        name: "VIBEVALLEY_SIGN_IDENTITY",
        kind: EnvType::String,
        default: None,
        secret: false,
        scopes: &[EnvScope::Shared],
        description: "Apple codesign identity for release builds.",
    },
    EnvSpec {
        name: "VIBEVALLEY_SKIP_LOGIN_PATH",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Skips macOS login-item installation check.",
    },
    EnvSpec {
        name: "VIBEVALLEY_STORAGE_URL",
        kind: EnvType::Url,
        default: None,
        secret: true,
        scopes: &[EnvScope::Server],
        description: "Object storage URL override (local fs or S3).",
    },
    EnvSpec {
        name: "VIBEVALLEY_STORE",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Override path to desktop workspace state directory.",
    },
    EnvSpec {
        name: "VIBEVALLEY_TEST_MODEL_PORT",
        kind: EnvType::Port,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Port of local mock model server for fake runtime tests.",
    },
    EnvSpec {
        name: "VIBEVALLEY_TEST_RUNTIMES",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Server],
        description: "Enables scripted fake runtimes on server boot.",
    },
    EnvSpec {
        name: "VIBEVALLEY_TOKEN",
        kind: EnvType::String,
        default: None,
        secret: true,
        scopes: &[EnvScope::Cli],
        description: "Bearer token override for CLI / machine agent.",
    },
    EnvSpec {
        name: "VIBEVALLEY_UI_BUNDLE",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Override directory containing prebuilt UI bundles.",
    },
    EnvSpec {
        name: "VIBEVALLEY_UI_DEV",
        kind: EnvType::Url,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Dev server URL for hot-reloading desktop UI.",
    },
    EnvSpec {
        name: "VIBEVALLEY_UPDATE_ALLOW_ADHOC",
        kind: EnvType::Bool,
        default: Some("0"),
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Allow auto-updating an ad-hoc signed desktop build (developer opt-in only).",
    },
    EnvSpec {
        name: "VIBEVALLEY_UPDATE_FEED",
        kind: EnvType::Url,
        default: None,
        secret: false,
        scopes: &[EnvScope::Mac],
        description: "Override update feed URL (or 'off' to disable).",
    },
    EnvSpec {
        name: "VIBEVALLEY_WORK_ROOT",
        kind: EnvType::Path,
        default: None,
        secret: false,
        scopes: &[EnvScope::Server, EnvScope::Cli],
        description: "Root directory for managed repositories and worktrees.",
    },
];

/// Parses a boolean env value strictly (trimmed): `1`/`true`/`yes`/`on` -> `true`, `0`/`false`/`no`/`off` -> `false`.
pub fn parse_bool(name: &'static str, raw: &str) -> Result<bool, EnvError> {
    match raw.trim().to_ascii_lowercase().as_str() {
        "1" | "true" | "yes" | "on" => Ok(true),
        "0" | "false" | "no" | "off" => Ok(false),
        other => Err(EnvError {
            name,
            reason: format!("expected boolean (1/0/true/false), got {other:?}"),
        }),
    }
}

/// Parses a `u16` port strictly (trimmed).
pub fn parse_port(name: &'static str, raw: &str) -> Result<u16, EnvError> {
    raw.trim().parse::<u16>().map_err(|e| EnvError {
        name,
        reason: format!("expected port (0..=65535), got {:?}: {e}", raw.trim()),
    })
}

/// Parses a `u64` strictly (trimmed).
pub fn parse_u64(name: &'static str, raw: &str) -> Result<u64, EnvError> {
    raw.trim().parse::<u64>().map_err(|e| EnvError {
        name,
        reason: format!("expected unsigned integer, got {:?}: {e}", raw.trim()),
    })
}

/// Parses a comma-separated list of non-empty trimmed items.
pub fn parse_csv(raw: &str) -> Vec<String> {
    raw.split(',').map(str::trim).filter(|s| !s.is_empty()).map(String::from).collect()
}

/// Typed, startup-decoded snapshot of server/CLI environment configuration.
#[derive(Debug, Clone)]
pub struct Env {
    pub deepseek_api_key: Secret,
    pub deepseek_base_url: Option<String>,
    pub github_token: Option<Secret>,
    pub agent_starters: Vec<String>,
    pub git_emails: Vec<String>,
    pub github_pr_poll_seconds: u64,
    pub debug: bool,
    pub database_url: Option<String>,
    pub port: Option<u16>,
    pub remote_allow_all: bool,
    pub remote_allow_lan: bool,
    pub remote_bind: Option<String>,
}

impl Env {
    /// Decodes the current process environment once with strict validation.
    pub fn from_process() -> Result<Self, EnvError> {
        Self::from_lookup(|name| std::env::var(name).ok())
    }

    /// Decodes from a custom lookup function (for deterministic unit testing).
    pub fn from_lookup<F>(lookup: F) -> Result<Self, EnvError>
    where
        F: Fn(&str) -> Option<String>,
    {
        let non_empty = |name: &str| -> Option<String> { lookup(name).map(|v| v.trim().to_string()).filter(|v| !v.is_empty()) };

        let github_pr_poll_seconds = match non_empty("VIBEVALLEY_GITHUB_PR_POLL_SECONDS") {
            Some(raw) => parse_u64("VIBEVALLEY_GITHUB_PR_POLL_SECONDS", &raw)?,
            None => 180,
        };
        let debug = match non_empty("VIBEVALLEY_DEBUG") {
            Some(raw) => parse_bool("VIBEVALLEY_DEBUG", &raw)?,
            None => false,
        };
        let port = match non_empty("VIBEVALLEY_PORT") {
            Some(raw) => Some(parse_port("VIBEVALLEY_PORT", &raw)?),
            None => None,
        };
        let remote_allow_all = match non_empty("VIBEVALLEY_REMOTE_ALLOW_ALL") {
            Some(raw) => parse_bool("VIBEVALLEY_REMOTE_ALLOW_ALL", &raw)?,
            None => false,
        };
        let remote_allow_lan = match non_empty("VIBEVALLEY_REMOTE_ALLOW_LAN") {
            Some(raw) => parse_bool("VIBEVALLEY_REMOTE_ALLOW_LAN", &raw)?,
            None => false,
        };
        if let Some(raw_channel) = non_empty("VIBEVALLEY_CHANNEL")
            && ReleaseChannel::parse(&raw_channel).is_none()
        {
            return Err(EnvError {
                name: "VIBEVALLEY_CHANNEL",
                reason: format!("unknown release channel {raw_channel:?} (expected dev, alpha, beta, or release)"),
            });
        }

        Ok(Self {
            deepseek_api_key: non_empty("DEEPSEEK_API_KEY").map(Secret::new).unwrap_or_default(),
            deepseek_base_url: non_empty("DEEPSEEK_BASE_URL").map(|s| s.trim_end_matches('/').to_string()),
            github_token: non_empty("GITHUB_TOKEN").map(Secret::new),
            agent_starters: non_empty("VIBEVALLEY_AGENT_STARTERS").map(|s| parse_csv(&s)).unwrap_or_default(),
            git_emails: non_empty("VIBEVALLEY_GIT_EMAILS").map(|s| parse_csv(&s)).unwrap_or_default(),
            github_pr_poll_seconds,
            debug,
            database_url: non_empty("VIBEVALLEY_DATABASE_URL"),
            port,
            remote_allow_all,
            remote_allow_lan,
            remote_bind: non_empty("VIBEVALLEY_REMOTE_BIND"),
        })
    }
}

/// Reads an environment variable as a UTF-8 `String` (registered in [`ENV_REGISTRY`]).
pub fn var(name: &'static str) -> Option<String> {
    std::env::var(name).ok()
}

/// Reads an environment variable as a non-empty trimmed `String`.
pub fn var_trimmed(name: &'static str) -> Option<String> {
    std::env::var(name).ok().map(|v| v.trim().to_string()).filter(|v| !v.is_empty())
}

/// Reads an environment variable as a raw `OsString`.
pub fn var_os(name: &'static str) -> Option<OsString> {
    std::env::var_os(name)
}

/// Returns `true` if the environment variable is present in the process environment.
pub fn is_set(name: &'static str) -> bool {
    std::env::var_os(name).is_some()
}

/// Reads a non-empty path from an environment variable.
pub fn var_path(name: &'static str) -> Option<PathBuf> {
    std::env::var_os(name).filter(|v| !v.is_empty()).map(PathBuf::from)
}

/// Reads a non-empty secret from an environment variable.
pub fn var_secret(name: &'static str) -> Option<Secret> {
    var_trimmed(name).map(Secret::new)
}

/// Reads a boolean flag from an environment variable (`1`/`true`/`yes`/`on`, case-insensitive, trimmed).
pub fn var_flag(name: &'static str) -> bool {
    std::env::var(name).ok().is_some_and(|raw| parse_bool(name, &raw).unwrap_or(false))
}

#[cfg(test)]
mod tests {
    use std::collections::{BTreeMap, BTreeSet};

    use super::*;
    use crate::home::CANONICAL_ENV_VARS;

    #[test]
    fn env_registry_is_unique_and_covers_all_canonical_vibevalley_and_deepseek_vars() {
        let mut seen = BTreeSet::new();
        for spec in ENV_REGISTRY {
            assert!(!spec.name.is_empty());
            assert!(!spec.scopes.is_empty(), "{} has no scopes", spec.name);
            assert!(!spec.description.is_empty(), "{} has no description", spec.name);
            assert!(seen.insert(spec.name), "duplicate ENV_REGISTRY entry: {}", spec.name);
        }
        let mut canonical_managed = BTreeSet::new();
        for &canonical in CANONICAL_ENV_VARS {
            if canonical.starts_with("VIBEVALLEY_") || canonical.starts_with("DEEPSEEK_") || canonical == "GITHUB_TOKEN" {
                assert!(seen.contains(canonical), "CANONICAL_ENV_VARS entry {canonical} missing from ENV_REGISTRY");
                canonical_managed.insert(canonical);
            }
        }
        for spec in ENV_REGISTRY {
            assert!(
                canonical_managed.contains(spec.name),
                "ENV_REGISTRY entry {} missing from CANONICAL_ENV_VARS",
                spec.name
            );
        }
    }

    #[test]
    fn env_from_lookup_decodes_valid_values_and_rejects_bad_values_without_silent_fallback() {
        let mut map = BTreeMap::new();
        map.insert("DEEPSEEK_API_KEY", " sk-secret-123456 ");
        map.insert("DEEPSEEK_BASE_URL", "https://api.deepseek.test///");
        map.insert("GITHUB_TOKEN", "ghp_abcdef123456");
        map.insert("VIBEVALLEY_AGENT_STARTERS", " docs , backend , ");
        map.insert("VIBEVALLEY_GITHUB_PR_POLL_SECONDS", "45");
        map.insert("VIBEVALLEY_DEBUG", " true ");
        map.insert("VIBEVALLEY_PORT", "8791");
        map.insert("VIBEVALLEY_REMOTE_ALLOW_LAN", "1");
        map.insert("VIBEVALLEY_CHANNEL", "alpha");

        let env = Env::from_lookup(|k| map.get(k).map(|v| (*v).to_string())).unwrap();
        assert_eq!(env.deepseek_api_key.expose(), "sk-secret-123456");
        assert_eq!(env.deepseek_base_url.as_deref(), Some("https://api.deepseek.test"));
        assert_eq!(env.github_token.as_ref().map(Secret::expose), Some("ghp_abcdef123456"));
        assert_eq!(env.agent_starters, vec!["docs", "backend"]);
        assert_eq!(env.github_pr_poll_seconds, 45);
        assert!(env.debug);
        assert_eq!(env.port, Some(8791));
        assert!(env.remote_allow_lan);
        assert!(!env.remote_allow_all);
        // Secrets must never appear in Debug output.
        let dbg = format!("{env:?}");
        assert!(!dbg.contains("sk-secret-123456"));
        assert!(!dbg.contains("ghp_abcdef123456"));

        // Bad poll interval must error instead of silently falling back to 180.
        let err = Env::from_lookup(|k| (k == "VIBEVALLEY_GITHUB_PR_POLL_SECONDS").then(|| "not-a-number".into())).unwrap_err();
        assert_eq!(err.name, "VIBEVALLEY_GITHUB_PR_POLL_SECONDS");

        // Bad port must error.
        let err = Env::from_lookup(|k| (k == "VIBEVALLEY_PORT").then(|| "99999".into())).unwrap_err();
        assert_eq!(err.name, "VIBEVALLEY_PORT");

        // Bad bool must error.
        let err = Env::from_lookup(|k| (k == "VIBEVALLEY_DEBUG").then(|| "maybe".into())).unwrap_err();
        assert_eq!(err.name, "VIBEVALLEY_DEBUG");

        // Bad channel must error.
        let err = Env::from_lookup(|k| (k == "VIBEVALLEY_CHANNEL").then(|| "nightly".into())).unwrap_err();
        assert_eq!(err.name, "VIBEVALLEY_CHANNEL");
    }
}
