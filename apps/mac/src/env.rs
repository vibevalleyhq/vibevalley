//! Zero-dependency desktop host environment, paths, bundle version, devtools flags,
//! and startup failure descriptors shared across `log`, `serving`, `hosted`, `update`,
//! `applet`, `shell`, and `debug`.

use std::collections::HashMap;
use std::path::{Path, PathBuf};

use quick_xml::Reader;
use quick_xml::events::Event;

/// The farm's home: `VIBEVALLEY_HOME`, else `$HOME/<current_channel().home_dir_name()>`.
pub fn server_home() -> PathBuf {
    vibevalley_server::home::home()
}

/// Resolves `VIBEVALLEY_WORK_ROOT`, defaulting to `~/vibevalley-dev`.
pub fn work_root() -> PathBuf {
    vibevalley_server::Config::default_work_root()
}

/// Extracts the enclosing `.app` bundle path from an executable path.
pub fn bundle_of(exe: &str) -> Option<&str> {
    let at = exe.rfind(".app/Contents/MacOS/")?;
    Some(&exe[..at + ".app".len()])
}

pub(crate) fn xml_escape(raw: &str) -> String {
    quick_xml::escape::escape(raw).into_owned()
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum PlistValue {
    String(String),
    Bool(bool),
}

#[derive(Debug, Default, Clone, PartialEq, Eq)]
pub(crate) struct PlistDict(HashMap<String, PlistValue>);

enum ParsedEntry<'a> {
    String { raw: &'a str, unescaped: String },
    Bool(bool),
}

fn walk_plist<'a>(xml: &'a str, mut on_entry: impl FnMut(&str, ParsedEntry<'a>) -> bool) {
    let mut reader = Reader::from_str(xml);
    let mut current_key: Option<String> = None;
    let mut in_key = false;
    let mut string_start: Option<usize> = None;
    let mut buf = String::new();
    let mut dict_depth = 0usize;

    loop {
        let pos_before = reader.buffer_position() as usize;
        let in_text = in_key || string_start.is_some();
        match reader.read_event() {
            Ok(Event::Start(e)) => match e.name().as_ref() {
                "dict" => dict_depth += 1,
                "key" if dict_depth <= 1 => {
                    in_key = true;
                    buf.clear();
                }
                "string" if dict_depth <= 1 && current_key.is_some() => {
                    string_start = Some(reader.buffer_position() as usize);
                    buf.clear();
                }
                _ if dict_depth <= 1 && current_key.is_some() => {
                    current_key = None;
                }
                _ => {}
            },
            Ok(Event::Empty(e)) if dict_depth <= 1 => {
                if let Some(key) = current_key.take() {
                    let entry = match e.name().as_ref() {
                        "true" => Some(ParsedEntry::Bool(true)),
                        "false" => Some(ParsedEntry::Bool(false)),
                        "string" => Some(ParsedEntry::String {
                            raw: "",
                            unescaped: String::new(),
                        }),
                        _ => None,
                    };
                    if let Some(entry) = entry
                        && !on_entry(&key, entry)
                    {
                        break;
                    }
                }
            }
            Ok(Event::Text(e)) if in_text => buf.push_str(e.as_ref()),
            Ok(Event::CData(e)) if in_text => buf.push_str(e.as_ref()),
            Ok(Event::GeneralRef(e)) if in_text => {
                if let Ok(Some(ch)) = e.resolve_char_ref() {
                    buf.push(ch);
                } else {
                    let name = e.as_ref();
                    if let Some(resolved) = quick_xml::escape::resolve_xml_entity(name) {
                        buf.push_str(resolved);
                    } else {
                        buf.push('&');
                        buf.push_str(name);
                        buf.push(';');
                    }
                }
            }
            Ok(Event::End(e)) => match e.name().as_ref() {
                "dict" => dict_depth = dict_depth.saturating_sub(1),
                "key" if in_key => {
                    in_key = false;
                    current_key = Some(buf.trim().to_string());
                    buf.clear();
                }
                "string" if string_start.is_some() => {
                    let start = string_start.take().unwrap_or(pos_before);
                    if let Some(key) = current_key.take()
                        && !on_entry(
                            &key,
                            ParsedEntry::String {
                                raw: &xml[start..pos_before],
                                unescaped: std::mem::take(&mut buf),
                            },
                        )
                    {
                        break;
                    }
                }
                _ => {}
            },
            Ok(Event::Eof) | Err(_) => break,
            _ => {}
        }
    }
}

impl PlistDict {
    pub(crate) fn parse(xml: &str) -> Self {
        let mut fields = HashMap::new();
        walk_plist(xml, |key, entry| {
            let value = match entry {
                ParsedEntry::String { unescaped, .. } => PlistValue::String(unescaped),
                ParsedEntry::Bool(b) => PlistValue::Bool(b),
            };
            fields.insert(key.to_owned(), value);
            true
        });
        Self(fields)
    }

    pub(crate) fn string(&self, key: &str) -> Option<&str> {
        match self.0.get(key) {
            Some(PlistValue::String(v)) => Some(v.as_str()),
            _ => None,
        }
    }

    pub(crate) fn bool(&self, key: &str) -> bool {
        matches!(self.0.get(key), Some(PlistValue::Bool(true)))
    }
}

pub(crate) fn plist_string<'a>(xml: &'a str, key: &str) -> Option<&'a str> {
    let mut found = None;
    walk_plist(xml, |k, entry| {
        if k == key
            && let ParsedEntry::String { raw, .. } = entry
        {
            found = Some(raw.trim());
            return false;
        }
        true
    });
    found
}

pub fn plist_version(xml: &str) -> Option<&str> {
    plist_string(xml, "VibeValleyVersion").or_else(|| plist_string(xml, "CFBundleShortVersionString"))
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
