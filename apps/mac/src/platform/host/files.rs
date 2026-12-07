use std::fmt;
use std::path::{Path, PathBuf};

use crate::platform::objc_app::ObjcAppError;

pub use vibevalley_protocol::HostLocalFile as LocalFile;
pub use vibevalley_protocol::HostLocalFolder as LocalFolder;

#[derive(Debug)]
pub enum HostFileError {
    Io(std::io::Error),
    PathIo { path: PathBuf, source: std::io::Error },
    NotAFile(PathBuf),
    TooLarge(PathBuf),
    InvalidFolder,
    InvalidFile,
    DestinationNotAbsolute,
    SameSourceAndDestination,
    PathNotFound(PathBuf),
    Workspace(ObjcAppError),
}

impl fmt::Display for HostFileError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Io(err) => write!(f, "{err}"),
            Self::PathIo { path, source } => write!(f, "{}: {source}", path.display()),
            Self::NotAFile(path) => write!(f, "{} is not a file", path.display()),
            Self::TooLarge(path) => write!(f, "{} is larger than 50 MB", path.display()),
            Self::InvalidFolder => f.write_str("a local folder must be an absolute path to a directory"),
            Self::InvalidFile => f.write_str("a local file must be an absolute path to a regular file"),
            Self::DestinationNotAbsolute => f.write_str("save destination must be absolute"),
            Self::SameSourceAndDestination => f.write_str("source and destination are the same file"),
            Self::PathNotFound(path) => write!(f, "path does not exist: {}", path.display()),
            Self::Workspace(err) => write!(f, "{err}"),
        }
    }
}

impl std::error::Error for HostFileError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Io(err) | Self::PathIo { source: err, .. } => Some(err),
            Self::Workspace(err) => Some(err),
            _ => None,
        }
    }
}

impl From<std::io::Error> for HostFileError {
    fn from(err: std::io::Error) -> Self {
        Self::Io(err)
    }
}

impl From<ObjcAppError> for HostFileError {
    fn from(err: ObjcAppError) -> Self {
        Self::Workspace(err)
    }
}

/// The largest file `read_file` hands a view.
const MAX_READ: u64 = 50 << 20;

pub struct Storage {
    pub database: PathBuf,
    pub views: PathBuf,
}

impl Storage {
    pub fn configured() -> Self {
        Self::for_channel(
            vibevalley_env::env::var_os("VIBEVALLEY_STORE").as_deref(),
            vibevalley_env::home::current_channel(),
        )
    }

    pub(super) fn for_channel(override_path: Option<&std::ffi::OsStr>, channel: vibevalley_env::home::ReleaseChannel) -> Self {
        let database = override_path
            .filter(|v| !v.is_empty())
            .map(PathBuf::from)
            .unwrap_or_else(|| vibevalley_workspace::Store::default_path_for(channel.home_dir_name()));
        let views = if database.file_name() == Some(std::ffi::OsStr::new("state.db")) {
            database.with_file_name("nsh")
        } else {
            database.with_added_extension("nsh")
        };
        Self { database, views }
    }
}

pub fn worktree_file(worktree: &Path, relative: &Path) -> Option<(PathBuf, PathBuf)> {
    if !worktree.is_absolute() || relative.as_os_str().is_empty() || !relative.components().all(|part| matches!(part, std::path::Component::Normal(_))) {
        return None;
    }
    let root = worktree.canonicalize().ok()?;
    let path = root.join(relative).canonicalize().ok()?;
    (path.starts_with(&root) && path.is_file()).then_some((root, path))
}

/// `%XX` escapes of a `file:` URL's path decoded (spaces, CJK names).
pub(crate) fn percent_decode(raw: &str) -> String {
    percent_encoding::percent_decode_str(raw).decode_utf8_lossy().into_owned()
}

/// A regular file's bytes as base64, with its name and a type guessed from
/// its extension.
pub fn read_file(path: &Path) -> Result<vibevalley_protocol::HostFileBytes, HostFileError> {
    use base64::Engine as _;
    let meta = std::fs::metadata(path).map_err(|source| HostFileError::PathIo {
        path: path.to_path_buf(),
        source,
    })?;
    if !meta.is_file() {
        return Err(HostFileError::NotAFile(path.to_path_buf()));
    }
    if meta.len() > MAX_READ {
        return Err(HostFileError::TooLarge(path.to_path_buf()));
    }
    let bytes = std::fs::read(path)?;
    let info = file_info(path)?;
    Ok(vibevalley_protocol::HostFileBytes {
        data: base64::engine::general_purpose::STANDARD.encode(&bytes),
        kind: info.kind,
        name: info.name,
    })
}

pub fn folder_info(path: &Path) -> Result<LocalFolder, HostFileError> {
    let metadata = std::fs::metadata(path)?;
    if !path.is_absolute() || !metadata.is_dir() {
        return Err(HostFileError::InvalidFolder);
    }
    let canon = std::fs::canonicalize(path).unwrap_or_else(|_| path.to_path_buf());
    let name = canon.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    let git = canon.join(".git").exists();
    Ok(LocalFolder {
        path: canon.to_string_lossy().into_owned(),
        name,
        git,
    })
}

pub fn file_info(path: &Path) -> Result<LocalFile, HostFileError> {
    let metadata = std::fs::metadata(path)?;
    if !path.is_absolute() || !metadata.is_file() {
        return Err(HostFileError::InvalidFile);
    }
    let name = path.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    let ext = path.extension().map(|e| e.to_string_lossy().to_lowercase()).unwrap_or_default();
    let kind = match ext.as_str() {
        "png" => "image/png",
        "jpg" | "jpeg" => "image/jpeg",
        "gif" => "image/gif",
        "webp" => "image/webp",
        "heic" => "image/heic",
        "svg" => "image/svg+xml",
        "pdf" => "application/pdf",
        "txt" | "log" => "text/plain",
        "md" => "text/markdown",
        "json" => "application/json",
        "csv" => "text/csv",
        "html" | "htm" => "text/html",
        "mp4" | "m4v" => "video/mp4",
        "mov" => "video/quicktime",
        "webm" => "video/webm",
        "mp3" => "audio/mpeg",
        "m4a" => "audio/mp4",
        "flac" => "audio/flac",
        "aac" => "audio/aac",
        "ogg" | "opus" => "audio/ogg",
        "wav" => "audio/wav",
        "zip" => "application/zip",
        _ => "application/octet-stream",
    };
    Ok(LocalFile {
        path: path.to_string_lossy().into_owned(),
        name,
        kind: kind.to_owned(),
        size: metadata.len(),
    })
}

pub fn copy_file(source: &Path, target: &Path) -> Result<(), HostFileError> {
    file_info(source)?;
    if !target.is_absolute() {
        return Err(HostFileError::DestinationNotAbsolute);
    }
    if source == target || matches!((source.canonicalize(), target.canonicalize()), (Ok(a), Ok(b)) if a == b) {
        return Err(HostFileError::SameSourceAndDestination);
    }
    std::fs::copy(source, target)?;
    Ok(())
}

/// Opens `path` in its default macOS app via `NSWorkspace` without spawning `/usr/bin/open`.
pub fn open(path: &Path) -> Result<(), HostFileError> {
    if !path.exists() {
        return Err(HostFileError::PathNotFound(path.to_path_buf()));
    }
    crate::platform::objc_app::workspace_open_path(path)?;
    Ok(())
}

/// Reveals `path` in Finder via `NSWorkspace` without spawning `/usr/bin/open -R`.
pub fn reveal(path: &Path) -> Result<(), HostFileError> {
    if !path.exists() {
        return Err(HostFileError::PathNotFound(path.to_path_buf()));
    }
    crate::platform::objc_app::workspace_reveal_path(path);
    Ok(())
}
