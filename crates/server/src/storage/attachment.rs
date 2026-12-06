//! Content-addressed attachment storage: each file kept once by the SHA-256
//! of its bytes plus its canonical file extension at key `attachments/<sha256>[.<ext>]`
//! on the configured [`StorageBackend`] and indexed via `ctx.service.storage`.
//!
//! When backed by [`LocalFsBackend`], objects live directly at `<home>/attachments/<sha256>[.<ext>]`.
//! When backed by a remote or in-memory backend (`backend.local_path(...) == None`),
//! reads requiring a native OS path (`file_async`, `materialize_local`) transparently
//! populate a read-through cache under `<home>/.cache/storage/attachments/<sha256>[.<ext>]`.

use std::path::{Path, PathBuf};
use std::sync::Arc;

use base64::Engine;
use v_core::core::secret::sha256_hex;
use v_core::storage::{StageError, StageLimits, StagingArea, is_sha256_hex};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, Attachment, AttachmentFile, AttachmentImportPathInput, AttachmentUpload, BizCode};

use super::StorageEnv;
use super::backend::{LocalFsBackend, StorageBackend, StorageKind};
use crate::context::internal;
use v_core::task::{blocking, try_blocking};

/// Maximum uploaded attachment size (25 MB).
pub use vibevalley_protocol::ATTACHMENT_MAX;

/// Content-addressed attachment file store backed by a pluggable [`StorageBackend`]
/// and [`crate::service::StorageService`].
pub struct AttachmentStorage {
    /// Direct local directory (`<home>/attachments` for `LocalFs`) or read-through
    /// cache directory (`<home>/.cache/storage/attachments` for remote/memory backends).
    cache_root: PathBuf,
    backend: Arc<dyn StorageBackend>,
    env: StorageEnv,
}

fn attachment_key(id: &str) -> String {
    format!("attachments/{id}")
}

fn refused(text: String) -> ApiError {
    crate::context::refused(BizCode::AttachmentRefused, text)
}

fn no_attachment(id: &str) -> ApiError {
    ApiError::new(BizCode::NotFound, t("server.attachment.noAttachment", &[("id", id.into())]))
}

fn sanitized_name_ext(name: &str) -> Option<String> {
    let raw = Path::new(name.trim()).extension()?.to_str()?.to_ascii_lowercase();
    let normalized = match raw.as_str() {
        "jpeg" => "jpg",
        "htm" => "html",
        "tif" => "tiff",
        other => other,
    };
    ((1..=12).contains(&normalized.len()) && normalized.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit())).then(|| normalized.to_owned())
}

fn sniff_magic_ext(header: &[u8], name: &str) -> Option<&'static str> {
    if header.starts_with(b"\x89PNG\r\n\x1a\n") {
        return Some("png");
    }
    if header.starts_with(b"\xff\xd8\xff") {
        return Some("jpg");
    }
    if header.starts_with(b"GIF87a") || header.starts_with(b"GIF89a") {
        return Some("gif");
    }
    if header.len() >= 12 && &header[..4] == b"RIFF" && &header[8..12] == b"WEBP" {
        return Some("webp");
    }
    if header.len() >= 12 && &header[..4] == b"RIFF" && &header[8..12] == b"WAVE" {
        return Some("wav");
    }
    if header.starts_with(b"%PDF-") {
        return Some("pdf");
    }
    if header.starts_with(b"OggS") {
        return Some("ogg");
    }
    if header.starts_with(b"fLaC") {
        return Some("flac");
    }
    if header.starts_with(b"\x1a\x45\xdf\xa3") {
        return if sanitized_name_ext(name).as_deref() == Some("mkv") {
            Some("mkv")
        } else {
            Some("webm")
        };
    }
    if header.len() >= 12 && &header[4..8] == b"ftyp" {
        return Some(match &header[8..12] {
            b"avif" | b"avis" => "avif",
            b"heic" | b"heix" | b"hevc" | b"hevx" => "heic",
            b"M4A " => "m4a",
            b"qt  " => "mov",
            _ => "mp4",
        });
    }
    None
}

fn mime_ext(mime: &str) -> Option<&'static str> {
    let base = mime.split(';').next().unwrap_or("").trim().to_ascii_lowercase();
    match base.as_str() {
        "image/png" => Some("png"),
        "image/jpeg" | "image/jpg" => Some("jpg"),
        "image/webp" => Some("webp"),
        "image/gif" => Some("gif"),
        "image/svg+xml" => Some("svg"),
        "image/bmp" | "image/x-ms-bmp" => Some("bmp"),
        "image/tiff" => Some("tiff"),
        "image/avif" => Some("avif"),
        "image/heic" => Some("heic"),
        "image/x-icon" | "image/vnd.microsoft.icon" => Some("ico"),
        "application/pdf" => Some("pdf"),
        "audio/mpeg" | "audio/mp3" => Some("mp3"),
        "audio/wav" | "audio/x-wav" | "audio/wave" => Some("wav"),
        "audio/ogg" => Some("ogg"),
        "audio/webm" => Some("webm"),
        "audio/mp4" | "audio/x-m4a" | "audio/aac" => Some("m4a"),
        "audio/flac" => Some("flac"),
        "video/mp4" => Some("mp4"),
        "video/webm" => Some("webm"),
        "video/quicktime" => Some("mov"),
        "application/json" => Some("json"),
        "text/markdown" => Some("md"),
        "text/html" => Some("html"),
        "text/csv" => Some("csv"),
        "application/zip" => Some("zip"),
        _ => None,
    }
}

/// Formats `<sha256>[.<ext>]` deterministically from file header magic bytes, declared MIME, or filename.
pub(crate) fn format_cas_id(sha256: &str, header: &[u8], mime: &str, name: &str) -> String {
    let ext = sniff_magic_ext(header, name)
        .map(str::to_owned)
        .or_else(|| mime_ext(mime).map(str::to_owned))
        .or_else(|| sanitized_name_ext(name))
        .or_else(|| {
            mime.split(';')
                .next()
                .unwrap_or("")
                .trim()
                .eq_ignore_ascii_case("text/plain")
                .then(|| "txt".to_owned())
        });
    match ext {
        Some(ext) => format!("{sha256}.{ext}"),
        None => sha256.to_owned(),
    }
}

async fn read_header_prefix(path: &Path, buf: &mut [u8; 16]) -> Result<usize, ApiError> {
    let mut file = tokio::fs::File::open(path).await.map_err(|e| refused(e.to_string()))?;
    let mut filled = 0usize;
    while filled < buf.len() {
        let n = tokio::io::AsyncReadExt::read(&mut file, &mut buf[filled..])
            .await
            .map_err(|e| refused(e.to_string()))?;
        if n == 0 {
            break;
        }
        filled += n;
    }
    Ok(filled)
}

impl AttachmentStorage {
    pub fn open(home: &Path, env: StorageEnv) -> Arc<Self> {
        let backend: Arc<dyn StorageBackend> = Arc::new(LocalFsBackend::new(home));
        Self::open_with_backend(home, backend, env)
    }

    pub fn open_with_backend(home: &Path, backend: Arc<dyn StorageBackend>, env: StorageEnv) -> Arc<Self> {
        let cache_root = match backend.local_path("attachments/_probe").and_then(|p| p.parent().map(Path::to_path_buf)) {
            Some(dir) => dir,
            None => home.join(".cache").join("storage").join("attachments"),
        };
        Arc::new(Self { cache_root, backend, env })
    }

    pub fn backend(&self) -> &Arc<dyn StorageBackend> {
        &self.backend
    }

    /// Local filesystem path where an attachment's bytes live (direct path on `LocalFsBackend`,
    /// or the local read-through cache path on remote/memory backends).
    pub fn path_of(&self, id: &str) -> PathBuf {
        self.backend.local_path(&attachment_key(id)).unwrap_or_else(|| self.cache_root.join(id))
    }

    /// Time-limited presigned GET URL for attachment `id` when supported by the backend.
    pub fn signed_url(&self, id: &str, expires_secs: u64) -> Option<String> {
        self.backend.signed_url(&attachment_key(id), expires_secs)
    }

    /// Returns whether the content-addressed blob for `id` exists in the configured backend.
    pub async fn exists_blob(&self, id: &str) -> bool {
        self.backend.exists(&attachment_key(id)).await.unwrap_or(false)
    }

    /// Ensures attachment blob `id` is available as a regular file on the local filesystem,
    /// transparently hydrating the read-through cache on remote/memory backends.
    pub async fn materialize_local(&self, id: &str) -> Result<PathBuf, ApiError> {
        let att_id = v_core::fs::AttachmentId::parse(id).map_err(|_| no_attachment(id))?;
        let key = attachment_key(att_id.as_str());
        if let Some(local) = self.backend.local_path(&key) {
            if !tokio::fs::metadata(&local).await.is_ok_and(|m| m.is_file()) {
                return Err(no_attachment(id));
            }
            return Ok(local);
        }

        let cached = v_core::fs::RootedPath::new(&self.cache_root)
            .and_then(|root| root.join(&att_id.as_rel_path()))
            .map_err(|e| refused(e.to_string()))?
            .into_path_buf();
        if tokio::fs::metadata(&cached).await.is_ok_and(|m| m.is_file()) {
            return Ok(cached);
        }

        let Some(bytes) = self.backend.get(&key).await.map_err(|e| refused(e.to_string()))? else {
            return Err(no_attachment(id));
        };
        write_once_at(&self.cache_root, att_id.as_str(), &bytes)
            .await
            .map_err(|e| refused(e.to_string()))?;
        Ok(cached)
    }

    async fn put_blob_once(&self, id: &str, bytes: Vec<u8>, content_type: &str) -> Result<(), ApiError> {
        let key = attachment_key(id);
        if self.backend.exists(&key).await.map_err(|e| refused(e.to_string()))? {
            return Ok(());
        }
        self.backend.put(&key, bytes, Some(content_type)).await.map_err(|e| refused(e.to_string()))?;
        Ok(())
    }

    /// Decodes a base64 upload, writes it to CAS, and records metadata.
    pub async fn attach(&self, upload: AttachmentUpload) -> Result<Attachment, ApiError> {
        let data = upload.data;
        let (sha256, bytes) = try_blocking(
            move || -> Result<(String, Vec<u8>), ApiError> {
                let bytes = base64::engine::general_purpose::STANDARD
                    .decode(data.trim())
                    .map_err(|e| ApiError::new(BizCode::InvalidInput, format!("data: {e}")))?;
                if bytes.len() > ATTACHMENT_MAX {
                    return Err(file_too_big());
                }
                if bytes.is_empty() {
                    return Err(refused(t("server.attachment.emptyFile", &[])));
                }
                let sha256 = sha256_hex(&bytes);
                Ok((sha256, bytes))
            },
            || internal("attachment decode worker cancelled"),
        )
        .await?;
        let size = bytes.len() as i64;
        let kind = if upload.r#type.trim().is_empty() {
            "application/octet-stream"
        } else {
            upload.r#type.trim()
        };
        let id = format_cas_id(&sha256, &bytes, kind, &upload.name);
        self.put_blob_once(&id, bytes, kind).await?;
        self.record(&id, &upload.name, kind, size).await
    }

    /// Streams a local regular file directly from disk into CAS without base64 framing (`Caller::User` only).
    pub async fn import_path(&self, input: AttachmentImportPathInput) -> Result<Attachment, ApiError> {
        let (id, name, mime, size) = if self.backend.kind() == StorageKind::LocalFs {
            stream_import_to_cas(&self.cache_root, &input).await?
        } else {
            let (id, name, mime, size, staged) = stream_import_to_staging(&self.cache_root, &input).await?;
            let bytes = tokio::fs::read(&staged).await.map_err(|e| refused(e.to_string()))?;
            let put_res = self.put_blob_once(&id, bytes, &mime).await;
            let _ = tokio::fs::remove_file(&staged).await;
            put_res?;
            (id, name, mime, size)
        };
        self.record(&id, &name, &mime, size).await
    }

    /// Stores raw bytes once by their SHA-256 with no upload size cap.
    pub async fn keep(&self, bytes: Vec<u8>, name: String, kind: String) -> Result<Attachment, ApiError> {
        if bytes.is_empty() {
            return Err(refused(t("server.attachment.emptyFile", &[])));
        }
        let bytes_for_hash = bytes.clone();
        let (sha256, size) = blocking(move || {
            let sha256 = sha256_hex(&bytes_for_hash);
            (sha256, bytes_for_hash.len() as i64)
        })
        .await;
        let content_type = if kind.trim().is_empty() { "application/octet-stream" } else { kind.trim() };
        let id = format_cas_id(&sha256, &bytes, content_type, &name);
        self.put_blob_once(&id, bytes, content_type).await?;
        self.record(&id, &name, content_type, size).await
    }

    /// Computes the canonical `<sha256>[.<ext>]` CAS ID for a verified staged file on disk.
    pub(crate) async fn staged_cas_id(path: &Path, hash: &str, name: &str, kind: &str) -> Result<String, ApiError> {
        if !is_sha256_hex(hash) {
            return Err(refused("invalid content hash".into()));
        }
        let mut header = [0u8; 16];
        let n = read_header_prefix(path, &mut header).await?;
        Ok(format_cas_id(hash, &header[..n], kind, name))
    }

    /// Promotes a verified private staging file into CAS (atomic rename on `LocalFsBackend`,
    /// backend upload on remote/memory backends).
    pub(crate) async fn keep_staged(&self, path: PathBuf, hash: String, size: i64, name: String, kind: String) -> Result<Attachment, ApiError> {
        let id = Self::staged_cas_id(&path, &hash, &name, &kind).await?;
        let key = attachment_key(&id);
        if let Some(target) = self.backend.local_path(&key) {
            if let Some(parent) = target.parent() {
                tokio::fs::create_dir_all(parent).await.map_err(|e| refused(e.to_string()))?;
            }
            tokio::fs::rename(&path, &target).await.map_err(|e| refused(e.to_string()))?;
        } else {
            let bytes = tokio::fs::read(&path).await.map_err(|e| refused(e.to_string()))?;
            let content_type = if kind.trim().is_empty() { "application/octet-stream" } else { kind.trim() };
            self.put_blob_once(&id, bytes, content_type).await?;
            let _ = tokio::fs::remove_file(&path).await;
        }
        self.record(&id, &name, &kind, size).await
    }

    async fn record(&self, id: &str, given: &str, given_type: &str, size: i64) -> Result<Attachment, ApiError> {
        let name = if given.trim().is_empty() { "file" } else { given.trim() };
        let kind = if given_type.trim().is_empty() {
            "application/octet-stream"
        } else {
            given_type.trim()
        };
        self.env
            .service
            .storage
            .insert_attachment(id, name, kind, size, self.env.now())
            .await
            .map_err(internal)?;
        Ok(Attachment {
            id: id.into(),
            name: name.into(),
            r#type: kind.into(),
            size,
            width: None,
            height: None,
        })
    }

    pub async fn by_id(&self, id: &str) -> Result<Option<Attachment>, ApiError> {
        self.env.service.storage.find_attachment(id).await.map_err(internal)
    }

    /// Resolves a deduplicated ordered list of attachment ids; fails if any id is missing.
    pub async fn of(&self, ids: &[String]) -> Result<Vec<Attachment>, ApiError> {
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        let map = self.env.service.storage.find_attachments_map(ids).await.map_err(internal)?;
        let mut out: Vec<Attachment> = Vec::with_capacity(ids.len());
        for id in ids {
            if out.iter().any(|a| &a.id == id) {
                continue;
            }
            let att = map.get(id).cloned().ok_or_else(|| no_attachment(id))?;
            out.push(att);
        }
        Ok(out)
    }

    /// Returns the absolute local filesystem path and media type for a kept attachment,
    /// transparently populating the local read-through cache when using a remote/memory backend.
    pub async fn file(&self, id: &str) -> Result<AttachmentFile, ApiError> {
        let a = self.by_id(id).await?.ok_or_else(|| no_attachment(id))?;
        let path = self.materialize_local(&a.id).await?;
        Ok(AttachmentFile {
            path: path.to_string_lossy().into_owned(),
            r#type: a.r#type,
            name: a.name,
        })
    }

    /// Reads a kept attachment's media type and raw bytes asynchronously.
    pub async fn read_bytes(&self, id: &str) -> Result<(String, Vec<u8>), ApiError> {
        let a = self.by_id(id).await?.ok_or_else(|| no_attachment(id))?;
        let key = attachment_key(&a.id);
        if let Some(local) = self.backend.local_path(&key) {
            let bytes = tokio::fs::read(&local).await.map_err(|_| no_attachment(id))?;
            return Ok((a.r#type, bytes));
        }
        let cached = self.cache_root.join(&a.id);
        if let Ok(bytes) = tokio::fs::read(&cached).await {
            return Ok((a.r#type, bytes));
        }
        let Some(bytes) = self.backend.get(&key).await.map_err(|e| refused(e.to_string()))? else {
            return Err(no_attachment(id));
        };
        let _ = write_once_at(&self.cache_root, &a.id, &bytes).await;
        Ok((a.r#type, bytes))
    }
}

/// Writes bytes via a sibling temp file + atomic rename so readers never observe partial content.
async fn write_once_at(root: &Path, id: &str, bytes: &[u8]) -> std::io::Result<()> {
    let target = root.join(id);
    if tokio::fs::metadata(&target).await.is_ok_and(|m| m.len() == bytes.len() as u64) {
        return Ok(());
    }
    tokio::fs::create_dir_all(root).await?;
    let staging = root.join(format!(".put-{}", uuid::Uuid::new_v4()));
    let mut f = tokio::fs::File::create(&staging).await?;
    tokio::io::AsyncWriteExt::write_all(&mut f, bytes).await?;
    f.sync_all().await?;
    tokio::fs::rename(&staging, &target).await
}

async fn stream_import_to_staging(root: &Path, input: &AttachmentImportPathInput) -> Result<(String, String, String, i64, PathBuf), ApiError> {
    let raw = input.path.trim();
    let path = Path::new(raw);
    if raw.is_empty() || !path.is_absolute() {
        return Err(ApiError::new(BizCode::InvalidInput, "path must be an absolute path to a regular file"));
    }
    let sym_meta = tokio::fs::symlink_metadata(path)
        .await
        .map_err(|e| refused(format!("{}: {e}", path.display())))?;
    if sym_meta.file_type().is_symlink() {
        return Err(refused("symlinks cannot be imported as attachments".into()));
    }
    if !sym_meta.file_type().is_file() {
        return Err(refused(format!("{} is not a regular file", path.display())));
    }
    if sym_meta.len() == 0 {
        return Err(refused(t("server.attachment.emptyFile", &[])));
    }
    if sym_meta.len() > ATTACHMENT_MAX as u64 {
        return Err(file_too_big());
    }

    let source = tokio::fs::File::open(path).await.map_err(|e| refused(format!("{}: {e}", path.display())))?;
    let file_meta = source.metadata().await.map_err(|e| refused(format!("{}: {e}", path.display())))?;
    if !file_meta.is_file() {
        return Err(refused(format!("{} is not a regular file", path.display())));
    }
    if file_meta.len() > ATTACHMENT_MAX as u64 {
        return Err(file_too_big());
    }

    let staging_area = StagingArea::with_prefix(root, ".put-");
    let staged = staging_area
        .stage_async_read(source, StageLimits::max_only(ATTACHMENT_MAX as u64))
        .await
        .map_err(|err| match err {
            StageError::TooLarge { .. } => file_too_big(),
            StageError::Empty => refused(t("server.attachment.emptyFile", &[])),
            other => refused(other.to_string()),
        })?;
    let (sha256, size, staging) = (staged.sha256, staged.size as i64, staged.path);

    let fallback_name = path.file_name().and_then(|n| n.to_str()).unwrap_or("file");
    let name = input
        .name
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or(fallback_name)
        .to_owned();
    let mime = input
        .mime
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| vibevalley_note::infer_mime(&path.to_string_lossy()))
        .to_owned();
    let mut header = [0u8; 16];
    let n = match read_header_prefix(&staging, &mut header).await {
        Ok(n) => n,
        Err(err) => {
            let _ = tokio::fs::remove_file(&staging).await;
            return Err(err);
        }
    };
    let id = format_cas_id(&sha256, &header[..n], &mime, &name);
    Ok((id, name, mime, size, staging))
}

async fn stream_import_to_cas(root: &Path, input: &AttachmentImportPathInput) -> Result<(String, String, String, i64), ApiError> {
    let (id, name, mime, size, staging) = stream_import_to_staging(root, input).await?;
    let target = root.join(&id);
    if tokio::fs::metadata(&target).await.is_ok_and(|m| m.len() == size as u64) {
        let _ = tokio::fs::remove_file(&staging).await;
    } else if let Err(err) = tokio::fs::rename(&staging, &target).await {
        let _ = tokio::fs::remove_file(&staging).await;
        return Err(refused(err.to_string()));
    }
    Ok((id, name, mime, size))
}

fn file_too_big() -> ApiError {
    refused(t(
        "server.attachment.fileTooBig",
        &[("mb", ((ATTACHMENT_MAX as f64) / 1024.0 / 1024.0).round().into())],
    ))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::context::Context;

    async fn test_storage() -> (tempfile::TempDir, Arc<Context>, Arc<AttachmentStorage>) {
        let dir = tempfile::tempdir().expect("tempdir");
        let ctx = Context::test_in(dir.path()).await;
        let files = AttachmentStorage::open(
            dir.path(),
            StorageEnv::new(ctx.service.clone(), ctx.clock.clone(), ctx.task.clone(), ctx.supervisor.clone()),
        );
        (dir, ctx, files)
    }

    #[tokio::test]
    async fn import_path_and_create_deduplicate_by_content_hash() {
        let (dir, ctx, files) = test_storage().await;
        let sample = dir.path().join("diagram.png");
        let payload = b"\x89PNG\r\n\x1a\nlocal-import-bytes";
        std::fs::write(&sample, payload).expect("write sample");

        let att = files
            .import_path(AttachmentImportPathInput {
                path: sample.to_string_lossy().into_owned(),
                name: None,
                mime: None,
            })
            .await
            .expect("import path");
        assert_eq!(att.name, "diagram.png");
        assert_eq!(att.r#type, "image/png");
        assert_eq!(att.size, payload.len() as i64);
        assert!(att.id.ends_with(".png"), "expected .png extension on CAS id, got {}", att.id);
        assert_eq!(files.path_of(&att.id).extension().and_then(|e| e.to_str()), Some("png"));
        assert_eq!(std::fs::read(files.path_of(&att.id)).expect("cas bytes"), payload);

        let b64 = base64::engine::general_purpose::STANDARD.encode(payload);
        let att2 = files
            .attach(AttachmentUpload {
                name: "copy.png".into(),
                r#type: "image/png".into(),
                data: b64,
            })
            .await
            .expect("attach");
        assert_eq!(att.id, att2.id);

        ctx.service.close().await;
    }

    #[tokio::test]
    async fn import_path_enforces_absolute_regular_non_symlink_and_size_checks() {
        let (dir, ctx, files) = test_storage().await;

        let rel = files
            .import_path(AttachmentImportPathInput {
                path: "relative/file.txt".into(),
                name: None,
                mime: None,
            })
            .await;
        assert_eq!(rel.unwrap_err().biz_code, BizCode::InvalidInput);

        let subdir = dir.path().join("folder");
        std::fs::create_dir_all(&subdir).expect("mkdir");
        let dir_res = files
            .import_path(AttachmentImportPathInput {
                path: subdir.to_string_lossy().into_owned(),
                name: None,
                mime: None,
            })
            .await;
        assert_eq!(dir_res.unwrap_err().biz_code, BizCode::AttachmentRefused);

        let empty = dir.path().join("empty.txt");
        std::fs::write(&empty, b"").expect("write empty");
        let empty_res = files
            .import_path(AttachmentImportPathInput {
                path: empty.to_string_lossy().into_owned(),
                name: None,
                mime: None,
            })
            .await;
        assert_eq!(empty_res.unwrap_err().biz_code, BizCode::AttachmentRefused);

        #[cfg(unix)]
        {
            let target = dir.path().join("real.txt");
            let link = dir.path().join("link.txt");
            std::fs::write(&target, b"secret").expect("write target");
            std::os::unix::fs::symlink(&target, &link).expect("symlink");
            let link_res = files
                .import_path(AttachmentImportPathInput {
                    path: link.to_string_lossy().into_owned(),
                    name: None,
                    mime: None,
                })
                .await;
            assert_eq!(link_res.unwrap_err().biz_code, BizCode::AttachmentRefused);
        }

        let custom = dir.path().join("blob");
        std::fs::write(&custom, b"hello world").expect("write custom");
        let att = files
            .import_path(AttachmentImportPathInput {
                path: custom.to_string_lossy().into_owned(),
                name: Some("notes.md".into()),
                mime: Some("text/markdown".into()),
            })
            .await
            .expect("custom import");
        assert_eq!(att.name, "notes.md");
        assert_eq!(att.r#type, "text/markdown");
        assert_eq!(att.size, 11);
        assert!(att.id.ends_with(".md"), "expected .md extension on CAS id, got {}", att.id);

        ctx.service.close().await;
    }
}
