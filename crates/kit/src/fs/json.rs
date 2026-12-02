use std::path::{Path, PathBuf};

use serde::Serialize;
use serde::de::DeserializeOwned;

use super::atomic::{WriteFile, write_atomic_sync_with_mode, write_atomic_with_mode};

/// Errors produced by typed JSON file helpers ([`read_json`], [`write_json`], [`WriteFile::json`]).
#[derive(Debug, thiserror::Error)]
pub enum FsJsonError {
    #[error("file I/O failed for `{path}`: {source}")]
    Io {
        path: PathBuf,
        #[source]
        source: std::io::Error,
    },
    #[error("JSON codec failed for `{path}`: {source}")]
    Json {
        path: PathBuf,
        #[source]
        source: serde_json::Error,
    },
}

impl FsJsonError {
    pub fn is_not_found(&self) -> bool {
        matches!(self, Self::Io { source, .. } if source.kind() == std::io::ErrorKind::NotFound)
    }
}

/// Reads and deserializes a JSON file from `path`.
pub async fn read_json<T: DeserializeOwned>(path: impl AsRef<Path>) -> Result<T, FsJsonError> {
    let path = path.as_ref();
    let bytes = tokio::fs::read(path).await.map_err(|source| FsJsonError::Io {
        path: path.to_path_buf(),
        source,
    })?;
    serde_json::from_slice(&bytes).map_err(|source| FsJsonError::Json {
        path: path.to_path_buf(),
        source,
    })
}

/// Pretty-prints `value` as JSON and writes it atomically to `path`.
pub async fn write_json<T: Serialize + ?Sized>(path: impl AsRef<Path>, value: &T) -> Result<(), FsJsonError> {
    WriteFile::new(path).json(value).await
}

impl WriteFile {
    /// Pretty-prints `value` as JSON and writes it atomically asynchronously.
    pub async fn json<T: Serialize + ?Sized>(self, value: &T) -> Result<(), FsJsonError> {
        let bytes = serde_json::to_vec_pretty(value).map_err(|source| FsJsonError::Json {
            path: self.path.clone(),
            source,
        })?;
        write_atomic_with_mode(&self.path, &bytes, self.owner_only)
            .await
            .map_err(|source| FsJsonError::Io { path: self.path, source })
    }

    /// Pretty-prints `value` as JSON and writes it atomically synchronously.
    pub fn json_sync<T: Serialize + ?Sized>(self, value: &T) -> Result<(), FsJsonError> {
        let bytes = serde_json::to_vec_pretty(value).map_err(|source| FsJsonError::Json {
            path: self.path.clone(),
            source,
        })?;
        write_atomic_sync_with_mode(&self.path, &bytes, self.owner_only).map_err(|source| FsJsonError::Io { path: self.path, source })
    }
}

#[cfg(test)]
mod tests {
    use serde::{Deserialize, Serialize};

    use super::*;

    #[derive(Debug, Serialize, Deserialize, PartialEq, Eq)]
    struct SampleConfig {
        name: String,
        port: u16,
    }

    #[tokio::test]
    async fn json_helpers_roundtrip_private_mode_sync_and_errors() {
        let dir = tempfile::tempdir().unwrap();
        let file = dir.path().join("nested/cfg.json");

        let missing = read_json::<SampleConfig>(&file).await.unwrap_err();
        assert!(missing.is_not_found());

        let cfg = SampleConfig { name: "vv".into(), port: 8790 };
        write_json(&file, &cfg).await.unwrap();
        assert_eq!(read_json::<SampleConfig>(&file).await.unwrap(), cfg);

        let secret_file = dir.path().join("nested/secret.json");
        WriteFile::new(&secret_file).private().json(&cfg).await.unwrap();
        assert_eq!(read_json::<SampleConfig>(&secret_file).await.unwrap(), cfg);
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt as _;
            let mode = std::fs::metadata(&secret_file).unwrap().permissions().mode() & 0o777;
            assert_eq!(mode, 0o600);
        }

        let sync_file = dir.path().join("nested/sync.json");
        WriteFile::new(&sync_file).private().json_sync(&cfg).unwrap();
        assert_eq!(read_json::<SampleConfig>(&sync_file).await.unwrap(), cfg);

        tokio::fs::write(&file, b"{not valid json").await.unwrap();
        let decode_err = read_json::<SampleConfig>(&file).await.unwrap_err();
        assert!(matches!(decode_err, FsJsonError::Json { .. }));
    }
}
