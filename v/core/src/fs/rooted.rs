//! Root-confined filesystem paths and validated storage IDs.
//!
//! `RootedPath` guarantees that every joined path stays inside its canonicalized root directory,
//! rejecting `..` traversal, absolute paths, NUL bytes, and symlink escapes without ever falling
//! back to an unverified path.

use std::fmt;
use std::io;
use std::path::{Component, Path, PathBuf};

/// Errors produced when validating or resolving a [`RelPath`], [`RootedPath`], or typed storage ID.
#[derive(Debug)]
pub enum RootedPathError {
    EmptyPath,
    NullByte,
    AbsolutePath,
    ParentTraversal,
    InvalidSegment(String),
    SymlinkEscape { root: PathBuf, resolved: PathBuf },
    Io { path: PathBuf, source: io::Error },
}

impl fmt::Display for RootedPathError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptyPath => write!(f, "path must not be empty"),
            Self::NullByte => write!(f, "path must not contain NUL bytes"),
            Self::AbsolutePath => write!(f, "absolute paths are not allowed inside a rooted directory"),
            Self::ParentTraversal => write!(f, "'..' path traversal is not allowed"),
            Self::InvalidSegment(s) => write!(f, "invalid path segment '{s}'"),
            Self::SymlinkEscape { root, resolved } => {
                write!(f, "resolved path '{}' escapes root '{}'", resolved.display(), root.display())
            }
            Self::Io { path, source } => write!(f, "failed to resolve '{}': {source}", path.display()),
        }
    }
}

impl std::error::Error for RootedPathError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Io { source, .. } => Some(source),
            _ => None,
        }
    }
}

/// A validated relative path containing only normal components (no root, prefix, `..`, or NUL).
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct RelPath(PathBuf);

impl RelPath {
    /// Parses a relative path with one or more normal components.
    pub fn parse(raw: &str) -> Result<Self, RootedPathError> {
        let trimmed = raw.trim();
        if trimmed.is_empty() {
            return Err(RootedPathError::EmptyPath);
        }
        if trimmed.bytes().any(|b| b == 0) {
            return Err(RootedPathError::NullByte);
        }
        let mut out = PathBuf::new();
        for comp in Path::new(trimmed).components() {
            match comp {
                Component::Normal(part) => out.push(part),
                Component::CurDir => {}
                Component::ParentDir => return Err(RootedPathError::ParentTraversal),
                Component::RootDir | Component::Prefix(_) => return Err(RootedPathError::AbsolutePath),
            }
        }
        if out.as_os_str().is_empty() {
            return Err(RootedPathError::EmptyPath);
        }
        Ok(Self(out))
    }

    /// Parses a single safe path segment (no `/`, `\`, `.`, `..`, or NUL).
    pub fn segment(raw: &str) -> Result<Self, RootedPathError> {
        let trimmed = raw.trim();
        if trimmed.is_empty() {
            return Err(RootedPathError::EmptyPath);
        }
        if trimmed.bytes().any(|b| b == 0) {
            return Err(RootedPathError::NullByte);
        }
        if trimmed == "." || trimmed == ".." || trimmed.contains('/') || trimmed.contains('\\') {
            return Err(RootedPathError::InvalidSegment(trimmed.to_owned()));
        }
        Ok(Self(PathBuf::from(trimmed)))
    }

    pub fn as_path(&self) -> &Path {
        &self.0
    }
}

impl AsRef<Path> for RelPath {
    fn as_ref(&self) -> &Path {
        &self.0
    }
}

/// Validates a single directory-safe storage identifier (`[A-Za-z0-9_-]{1,128}`).
fn validate_storage_id(raw: &str) -> Result<String, RootedPathError> {
    let trimmed = raw.trim();
    if trimmed.is_empty() || trimmed.len() > 128 {
        return Err(RootedPathError::InvalidSegment(trimmed.to_owned()));
    }
    if !trimmed.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'-') {
        return Err(RootedPathError::InvalidSegment(trimmed.to_owned()));
    }
    Ok(trimmed.to_owned())
}

/// Validates an attachment filename identifier (`<stem>` or `<stem>.<ext>`, where `<stem>` is
/// `[A-Za-z0-9_-]+` and `<ext>` is `[a-z0-9]{1,16}`).
fn validate_attachment_id(raw: &str) -> Result<String, RootedPathError> {
    let trimmed = raw.trim();
    if trimmed.is_empty() || trimmed.len() > 128 {
        return Err(RootedPathError::InvalidSegment(trimmed.to_owned()));
    }
    let (stem, ext) = match trimmed.split_once('.') {
        Some((s, e)) => (s, Some(e)),
        None => (trimmed, None),
    };
    if stem.is_empty() || !stem.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'-') {
        return Err(RootedPathError::InvalidSegment(trimmed.to_owned()));
    }
    if let Some(ext) = ext
        && (!(1..=16).contains(&ext.len()) || !ext.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit()))
    {
        return Err(RootedPathError::InvalidSegment(trimmed.to_owned()));
    }
    Ok(trimmed.to_owned())
}

macro_rules! define_storage_id {
    ($name:ident, $validator:ident, $doc:literal) => {
        #[doc = $doc]
        #[derive(Debug, Clone, PartialEq, Eq, Hash)]
        pub struct $name(String);

        impl $name {
            pub fn parse(raw: &str) -> Result<Self, RootedPathError> {
                $validator(raw).map(Self)
            }

            pub fn as_str(&self) -> &str {
                &self.0
            }

            pub fn as_rel_path(&self) -> RelPath {
                RelPath(PathBuf::from(&self.0))
            }
        }

        impl AsRef<str> for $name {
            fn as_ref(&self) -> &str {
                &self.0
            }
        }

        impl fmt::Display for $name {
            fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str(&self.0)
            }
        }
    };
}

define_storage_id!(NoteId, validate_storage_id, "Validated note identifier safe for use as a directory segment.");
define_storage_id!(
    AttachmentId,
    validate_attachment_id,
    "Validated attachment identifier safe for use as a filename segment (`<stem>` or `<stem>.<ext>`)."
);

/// Resolves a path by canonicalizing its deepest existing ancestor and appending the remaining tail.
fn canonicalize_with_tail(path: &Path) -> Result<PathBuf, RootedPathError> {
    let mut existing = path.to_path_buf();
    let mut tail = Vec::new();
    while !existing.exists() {
        let Some(name) = existing.file_name() else {
            return Err(RootedPathError::Io {
                path: path.to_path_buf(),
                source: io::Error::new(io::ErrorKind::NotFound, "no existing ancestor directory"),
            });
        };
        tail.push(name.to_os_string());
        if !existing.pop() {
            return Err(RootedPathError::Io {
                path: path.to_path_buf(),
                source: io::Error::new(io::ErrorKind::NotFound, "no existing ancestor directory"),
            });
        }
    }
    let mut resolved = std::fs::canonicalize(&existing).map_err(|source| RootedPathError::Io {
        path: existing.clone(),
        source,
    })?;
    for part in tail.into_iter().rev() {
        resolved.push(part);
    }
    Ok(resolved)
}

/// A filesystem path proven to lie within a canonicalized root directory.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RootedPath {
    root: PathBuf,
    path: PathBuf,
}

impl RootedPath {
    /// Creates a new [`RootedPath`] anchored at `root`.
    pub fn new(root: impl AsRef<Path>) -> Result<Self, RootedPathError> {
        let canonical_root = canonicalize_with_tail(root.as_ref())?;
        Ok(Self {
            path: canonical_root.clone(),
            root: canonical_root,
        })
    }

    /// Joins a validated [`RelPath`] onto this rooted path, rejecting symlink escapes.
    pub fn join(&self, rel: &RelPath) -> Result<Self, RootedPathError> {
        let candidate = self.path.join(rel.as_path());
        let resolved = canonicalize_with_tail(&candidate)?;
        if !resolved.starts_with(&self.root) {
            return Err(RootedPathError::SymlinkEscape {
                root: self.root.clone(),
                resolved,
            });
        }
        Ok(Self {
            root: self.root.clone(),
            path: resolved,
        })
    }

    /// Convenience helper: validates `raw` as a [`RelPath`] and joins it.
    pub fn join_str(&self, raw: &str) -> Result<Self, RootedPathError> {
        let rel = RelPath::parse(raw)?;
        self.join(&rel)
    }

    /// Convenience helper: validates `segment` as a single safe segment and joins it.
    pub fn join_segment(&self, segment: &str) -> Result<Self, RootedPathError> {
        let rel = RelPath::segment(segment)?;
        self.join(&rel)
    }

    pub fn root(&self) -> &Path {
        &self.root
    }

    pub fn as_path(&self) -> &Path {
        &self.path
    }

    pub fn into_path_buf(self) -> PathBuf {
        self.path
    }
}

impl AsRef<Path> for RootedPath {
    fn as_ref(&self) -> &Path {
        &self.path
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rel_path_rejects_traversal_absolute_and_nul() {
        assert!(matches!(RelPath::parse(""), Err(RootedPathError::EmptyPath)));
        assert!(matches!(RelPath::parse("   "), Err(RootedPathError::EmptyPath)));
        assert!(matches!(RelPath::parse("/etc/passwd"), Err(RootedPathError::AbsolutePath)));
        assert!(matches!(RelPath::parse("../secret"), Err(RootedPathError::ParentTraversal)));
        assert!(matches!(RelPath::parse("a/../../b"), Err(RootedPathError::ParentTraversal)));
        assert!(matches!(RelPath::parse("a\0b"), Err(RootedPathError::NullByte)));
        assert_eq!(RelPath::parse("asset/img.png").unwrap().as_path(), Path::new("asset/img.png"));
    }

    #[test]
    fn storage_ids_enforce_safe_charset() {
        assert_eq!(NoteId::parse("note_01a2-bc").unwrap().as_str(), "note_01a2-bc");
        assert_eq!(AttachmentId::parse("deadbeef0123").unwrap().as_str(), "deadbeef0123");
        assert_eq!(AttachmentId::parse("deadbeef0123.png").unwrap().as_str(), "deadbeef0123.png");
        assert!(NoteId::parse("../escape").is_err());
        assert!(NoteId::parse("a/b").is_err());
        assert!(NoteId::parse("a.b").is_err());
        assert!(AttachmentId::parse("../escape").is_err());
        assert!(AttachmentId::parse(".hidden").is_err());
        assert!(AttachmentId::parse("stem.").is_err());
        assert!(AttachmentId::parse("a..b").is_err());
        assert!(AttachmentId::parse("a.b.c").is_err());
        assert!(AttachmentId::parse("a.PNG").is_err());
        assert!(AttachmentId::parse("").is_err());
    }

    #[test]
    fn rooted_path_allows_nested_new_files_and_blocks_symlink_escape() {
        let tmp = tempfile::tempdir().unwrap();
        let root_dir = tmp.path().join("root");
        let outside_dir = tmp.path().join("outside");
        std::fs::create_dir_all(&root_dir).unwrap();
        std::fs::create_dir_all(&outside_dir).unwrap();

        let rooted = RootedPath::new(&root_dir).unwrap();
        let nested = rooted.join_str("sub/dir/file.txt").unwrap();
        assert!(nested.as_path().starts_with(rooted.root()));

        #[cfg(unix)]
        {
            let link = root_dir.join("escape");
            std::os::unix::fs::symlink(&outside_dir, &link).unwrap();
            let err = rooted.join_str("escape/pwn.txt").unwrap_err();
            assert!(matches!(err, RootedPathError::SymlinkEscape { .. }));
        }
    }
}
