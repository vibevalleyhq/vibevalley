use std::ffi::OsString;
use std::io::{self, Write as _};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use tokio::io::AsyncWriteExt as _;

static TMP_SEQ: AtomicU64 = AtomicU64::new(1);

fn sibling_tmp_path(target: &Path) -> io::Result<PathBuf> {
    let file_name = target
        .file_name()
        .filter(|n| !n.is_empty())
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidInput, "atomic write target must have a file name"))?;
    let parent = target.parent().unwrap_or_else(|| Path::new("."));
    let seq = TMP_SEQ.fetch_add(1, Ordering::Relaxed);
    let mut tmp_name = OsString::from(".");
    tmp_name.push(file_name);
    tmp_name.push(format!(".{}.{seq}.tmp", std::process::id()));
    Ok(parent.join(tmp_name))
}

pub(crate) async fn write_atomic_with_mode(path: &Path, bytes: &[u8], owner_only: bool) -> io::Result<()> {
    if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
        tokio::fs::create_dir_all(parent).await?;
    }
    let tmp = sibling_tmp_path(path)?;
    let mut opts = tokio::fs::OpenOptions::new();
    opts.write(true).create_new(true);
    #[cfg(unix)]
    if owner_only {
        opts.mode(0o600);
    }
    #[cfg(not(unix))]
    let _ = owner_only;

    let mut file = opts.open(&tmp).await?;
    let write_res = async {
        file.write_all(bytes).await?;
        file.sync_all().await?;
        Ok::<(), io::Error>(())
    }
    .await;
    drop(file);

    if let Err(err) = write_res {
        let _ = tokio::fs::remove_file(&tmp).await;
        return Err(err);
    }
    if let Err(err) = tokio::fs::rename(&tmp, path).await {
        let _ = tokio::fs::remove_file(&tmp).await;
        return Err(err);
    }
    Ok(())
}

pub(crate) fn write_atomic_sync_with_mode(path: &Path, bytes: &[u8], owner_only: bool) -> io::Result<()> {
    if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
        std::fs::create_dir_all(parent)?;
    }
    let tmp = sibling_tmp_path(path)?;
    let mut opts = std::fs::OpenOptions::new();
    opts.write(true).create_new(true);
    #[cfg(unix)]
    if owner_only {
        use std::os::unix::fs::OpenOptionsExt as _;
        opts.mode(0o600);
    }
    #[cfg(not(unix))]
    let _ = owner_only;

    let mut file = opts.open(&tmp)?;
    let write_res = (|| -> io::Result<()> {
        file.write_all(bytes)?;
        file.sync_all()?;
        #[cfg(unix)]
        if owner_only {
            use std::os::unix::fs::PermissionsExt as _;
            std::fs::set_permissions(&tmp, std::fs::Permissions::from_mode(0o600))?;
        }
        Ok(())
    })();
    drop(file);

    if let Err(err) = write_res {
        let _ = std::fs::remove_file(&tmp);
        return Err(err);
    }
    if let Err(err) = std::fs::rename(&tmp, path) {
        let _ = std::fs::remove_file(&tmp);
        return Err(err);
    }
    Ok(())
}

/// Atomically writes `bytes` to `path` via a unique sibling `.{filename}.{pid}.{counter}.tmp`
/// file (`sync_all` + `rename`), creating parent directories if needed and cleaning up on failure.
pub async fn write(path: impl AsRef<Path>, bytes: impl AsRef<[u8]>) -> io::Result<()> {
    write_atomic_with_mode(path.as_ref(), bytes.as_ref(), false).await
}

/// Fluent builder for crash-safe atomic file writes with optional `0o600` owner-only permissions
/// and synchronous/JSON terminals.
#[derive(Debug, Clone)]
pub struct WriteFile {
    pub(crate) path: PathBuf,
    pub(crate) owner_only: bool,
}

impl WriteFile {
    pub fn new(path: impl AsRef<Path>) -> Self {
        Self {
            path: path.as_ref().to_path_buf(),
            owner_only: false,
        }
    }

    /// Enforces `0o600` owner-only permissions on Unix (for secret/credential files).
    pub fn private(mut self) -> Self {
        self.owner_only = true;
        self
    }

    /// Atomically writes `bytes` asynchronously.
    pub async fn bytes(self, bytes: impl AsRef<[u8]>) -> io::Result<()> {
        write_atomic_with_mode(&self.path, bytes.as_ref(), self.owner_only).await
    }

    /// Atomically writes `bytes` synchronously (for CLI / bootstrap boundaries outside async handlers).
    pub fn bytes_sync(self, bytes: impl AsRef<[u8]>) -> io::Result<()> {
        write_atomic_sync_with_mode(&self.path, bytes.as_ref(), self.owner_only)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn write_and_write_file_replace_target_without_leaving_tmp_siblings() {
        let dir = tempfile::tempdir().unwrap();
        let nested = dir.path().join("sub/config.json");

        write(&nested, br#"{"v":1}"#).await.unwrap();
        assert_eq!(tokio::fs::read_to_string(&nested).await.unwrap(), r#"{"v":1}"#);

        WriteFile::new(&nested).private().bytes(br#"{"v":2}"#).await.unwrap();
        assert_eq!(tokio::fs::read_to_string(&nested).await.unwrap(), r#"{"v":2}"#);
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt as _;
            let mode = std::fs::metadata(&nested).unwrap().permissions().mode() & 0o777;
            assert_eq!(mode, 0o600);
        }

        let sync_target = dir.path().join("sub/sync.txt");
        WriteFile::new(&sync_target).bytes_sync(b"hello atomic").unwrap();
        assert_eq!(std::fs::read_to_string(&sync_target).unwrap(), "hello atomic");

        // Failing rename (target is an existing directory) cleans up sibling .tmp file.
        let as_dir = dir.path().join("sub/existing_dir");
        std::fs::create_dir_all(&as_dir).unwrap();
        assert!(write(&as_dir, b"nope").await.is_err());
        assert!(WriteFile::new(&as_dir).bytes_sync(b"nope").is_err());

        let leftovers: Vec<_> = std::fs::read_dir(dir.path().join("sub"))
            .unwrap()
            .filter_map(Result::ok)
            .filter(|e| e.file_name().to_string_lossy().ends_with(".tmp"))
            .collect();
        assert!(leftovers.is_empty(), "leftover tmp files: {leftovers:?}");
    }
}
