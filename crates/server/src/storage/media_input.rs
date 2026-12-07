//! Staged media input reservations, streaming uploads, TTL sweep, and job pins.
//! The async mutex protects admission and pins, never a streaming read or CAS promotion.

use std::collections::HashSet;
use std::io::Read;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, UNIX_EPOCH};

use tokio::io::AsyncReadExt as _;
use tokio::sync::Mutex as AsyncMutex;
use v_core::cache::Cache;
use v_core::storage::{CasError, StageError, StageLimits, StagingArea, cas_sha256_stem, verify_file_cas};
use v_core::sync::Mutex as SyncMutex;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, AttachmentFile, BizCode, MediaInput, MediaInputKind, MediaInputPhase, MediaInputRequest, Preview};

use super::StorageEnv;
use super::attachment::AttachmentStorage;
use super::validate;
use crate::context::Ticker;
use crate::service::Tx;
use v_core::task::try_blocking;

const LIFETIME: i64 = 86_400_000;
const QUOTA_BYTES: i64 = 2 * 1024 * 1024 * 1024;
const QUOTA_ENTRIES: i64 = 256;
const VERIFIED_CAS_CACHE_CAP: usize = 256;

fn refused(key: &str) -> ApiError {
    crate::context::refused_t(BizCode::MediaRefused, &format!("server.media.{key}"), &[])
}

fn storage(_: impl std::fmt::Display) -> ApiError {
    refused("inputStorage")
}

trait MediaStorageResultExt<T> {
    fn or_storage(self) -> Result<T, ApiError>;
    fn or_media_refused(self, key: &str) -> Result<T, ApiError>;
}

impl<T, E: std::fmt::Display> MediaStorageResultExt<T> for Result<T, E> {
    fn or_storage(self) -> Result<T, ApiError> {
        self.map_err(storage)
    }

    fn or_media_refused(self, key: &str) -> Result<T, ApiError> {
        self.map_err(|_| refused(key))
    }
}

struct Inner {
    uploading: HashSet<String>,
}

/// Manages temporary staged media inputs, quota enforcement, expiration sweeps, and job pins.
pub struct MediaInputStorage {
    env: StorageEnv,
    inner: AsyncMutex<Inner>,
    attachment: Arc<AttachmentStorage>,
    staging: PathBuf,
    sweeper: SyncMutex<Option<Ticker>>,
    verified_cas: Cache<String, (u64, u128)>,
}

fn stage_upload_blocking(directory: &Path, r: &MediaInput, source: Box<dyn Read + Send>) -> Result<(PathBuf, String), ApiError> {
    let area = StagingArea::with_prefix(directory, ".content-");
    let limits = StageLimits::exact(r.size.max(0) as u64).with_timeout(Duration::from_secs(300));
    let mime = r.mime.clone();
    let staged = area
        .stage_reader_blocking(source, limits, 16, move |prefix| {
            if validate::container(&mime, prefix) {
                Ok(())
            } else {
                Err(StageError::Rejected("invalid container signature".into()))
            }
        })
        .map_err(|err| match err {
            StageError::Timeout => refused("inputTimeout"),
            StageError::Read(_) => refused("inputDisconnected"),
            StageError::Empty | StageError::TooLarge { .. } | StageError::SizeMismatch { .. } | StageError::Rejected(_) => refused("inputInvalid"),
            StageError::Io(e) => storage(e),
        })?;
    if r.hash.as_ref().is_some_and(|h| cas_sha256_stem(h).unwrap_or(h.as_str()) != staged.sha256) {
        return Err(refused("inputChanged"));
    }
    Ok((staged.path, staged.sha256))
}

async fn verify_content(path: &Path, expected_size: u64, expected_hash: &str) -> Result<(), ApiError> {
    verify_file_cas(path, expected_size, expected_hash).await.map_err(|err| match err {
        CasError::HashMismatch { .. } | CasError::SizeMismatch { .. } => refused("inputChanged"),
        CasError::Io(e) => storage(e),
    })
}

impl MediaInputStorage {
    pub async fn open(home: &Path, env: StorageEnv, attachment: Arc<AttachmentStorage>) -> Result<Arc<Self>, ApiError> {
        let inputs = Arc::new(Self {
            env,
            inner: AsyncMutex::new(Inner { uploading: HashSet::new() }),
            attachment,
            staging: home.join("attachments/.staging/media"),
            sweeper: SyncMutex::new(None),
            verified_cas: Cache::new(VERIFIED_CAS_CACHE_CAP),
        });
        inputs.restore().await?;
        inputs.sweep().await?;
        inputs.start_sweeper();
        Ok(inputs)
    }

    fn start_sweeper(self: &Arc<Self>) {
        let weak = Arc::downgrade(self);
        let ticker = self.env.every("storage.media_input.sweep", Duration::from_secs(60), move || {
            let weak = weak.clone();
            async move {
                let Some(inputs) = weak.upgrade() else { return false };
                // Tombstones survive storage failures and are retried next tick.
                if let Err(error) = inputs.sweep().await {
                    tracing::warn!(error = %error.message, "media input cleanup failed");
                }
                true
            }
        });
        *self.sweeper.lock() = Some(ticker);
    }

    pub async fn close(&self) {
        let ticker = self.sweeper.lock().take();
        if let Some(ticker) = ticker {
            ticker.stop().await;
        }
    }

    async fn find_read(&self, inner: &Inner, id: &str) -> Result<Option<MediaInput>, ApiError> {
        let mut record = self.env.service.storage.find_media_input(id).await.or_storage()?;
        if let Some(r) = &mut record {
            r.can_delete &= !inner.uploading.contains(id);
        }
        Ok(record)
    }

    async fn found_read(&self, inner: &Inner, id: &str) -> Result<MediaInput, ApiError> {
        self.find_read(inner, id).await?.ok_or_else(|| refused("inputMissing"))
    }

    async fn find_write(&self, inner: &Inner, id: &str) -> Result<Option<MediaInput>, ApiError> {
        let mut record = self.env.service.storage.find_media_input_write(id).await.or_storage()?;
        if let Some(r) = &mut record {
            r.can_delete &= !inner.uploading.contains(id);
        }
        Ok(record)
    }

    async fn found_write(&self, inner: &Inner, id: &str) -> Result<MediaInput, ApiError> {
        self.find_write(inner, id).await?.ok_or_else(|| refused("inputMissing"))
    }

    pub async fn get(&self, id: &str) -> Result<MediaInput, ApiError> {
        let inner = self.inner.lock().await;
        self.found_read(&inner, id).await
    }

    pub async fn list(&self) -> Result<Vec<MediaInput>, ApiError> {
        let uploading = self.inner.lock().await.uploading.clone();
        let mut rows = self.env.service.storage.list_media_inputs().await.or_storage()?;
        for r in &mut rows {
            r.can_delete &= !uploading.contains(&r.id);
        }
        Ok(rows)
    }

    pub async fn create(&self, r: &MediaInputRequest) -> Result<MediaInput, ApiError> {
        validate::declared(r)?;
        self.sweep().await?;
        let id = uuid::Uuid::now_v7().to_string();
        let time = self.env.now();
        let _inner = self.inner.lock().await;
        self.env
            .service
            .storage
            .reserve_media_input(&id, r, time, time + LIFETIME, QUOTA_ENTRIES, QUOTA_BYTES)
            .await
            .or_storage()?
            .ok_or_else(|| refused("inputQuota"))
    }

    async fn remove(&self, r: &MediaInput) -> Result<(), ApiError> {
        if !r.can_delete {
            return Err(refused("inputBusy"));
        }
        let marked = self.env.service.storage.mark_media_input_deleting_if_unpinned(&r.id).await.or_storage()?;
        if !marked {
            return Err(refused("inputBusy"));
        }
        remove_dir(self.staging.join(&r.id)).await?;
        self.env.service.storage.delete_media_input(&r.id).await.or_storage()?;
        Ok(())
    }

    pub async fn delete(&self, id: &str) -> Result<(), ApiError> {
        let inner = self.inner.lock().await;
        if let Some(r) = self.find_write(&inner, id).await? {
            self.remove(&r).await?;
        }
        Ok(())
    }

    pub async fn preview_delete(&self, id: &str) -> Result<Preview, ApiError> {
        let inner = self.inner.lock().await;
        let Some(r) = self.find_read(&inner, id).await? else {
            return Ok(Preview { does: vec![] });
        };
        if !r.can_delete {
            return Err(refused("inputBusy"));
        }
        Ok(Preview {
            does: vec![t("server.media.inputDeletePreview", &[("name", r.name.into())])],
        })
    }

    pub async fn sweep(&self) -> Result<(), ApiError> {
        let inner = self.inner.lock().await;
        let ids = self.env.service.storage.list_sweepable_media_input_ids(self.env.now()).await.or_storage()?;
        for id in ids {
            let r = self.found_write(&inner, &id).await?;
            if r.can_delete
                && let Err(error) = self.remove(&r).await
            {
                tracing::warn!(input_id = %id, error = %error.message, "media input cleanup pending");
            }
        }
        Ok(())
    }

    async fn restore(&self) -> Result<(), ApiError> {
        let _inner = self.inner.lock().await;
        remove_dir(self.staging.clone()).await?;
        self.env.service.storage.fail_uploading_media_inputs().await.or_storage()?;
        let rows = self.env.service.storage.list_media_inputs_write().await.or_storage()?;
        for r in rows {
            if r.phase == MediaInputPhase::Ready {
                let exists = match r.hash.as_ref() {
                    Some(h) => self.attachment.exists_blob(h).await,
                    None => false,
                };
                if !exists {
                    self.env
                        .service
                        .storage
                        .set_media_input_phase(&r.id, MediaInputPhase::Failed)
                        .await
                        .or_storage()?;
                }
            }
        }
        Ok(())
    }

    /// Streams bounded chunks into a private file; only a complete verified file is promoted.
    pub async fn upload(&self, id: &str, source: Box<dyn Read + Send>) -> Result<MediaInput, ApiError> {
        let r = {
            let mut inner = self.inner.lock().await;
            let r = self.found_write(&inner, id).await?;
            if r.phase == MediaInputPhase::Ready {
                return Ok(r);
            }
            if r.phase == MediaInputPhase::Deleting || inner.uploading.contains(id) || r.expires_at <= self.env.now() || inner.uploading.len() >= 8 {
                return Err(refused("inputBusy"));
            }
            remove_dir(self.staging.join(id)).await?;
            self.env
                .service
                .storage
                .set_media_input_phase(id, MediaInputPhase::Uploading)
                .await
                .or_storage()?;
            inner.uploading.insert(id.to_owned());
            r
        };
        let result = self.upload_inner(&r, source).await;
        // Always release the upload slot even when staging or promotion fails.
        let cleanup = remove_dir(self.staging.join(id)).await;
        let mut inner = self.inner.lock().await;
        inner.uploading.remove(id);
        if result.is_err() {
            self.env.service.storage.set_media_input_phase(id, MediaInputPhase::Failed).await.or_storage()?;
        }
        result?;
        if let Err(error) = cleanup {
            tracing::warn!(input_id = %id, error = %error.message, "media staging cleanup failed");
        }
        self.found_write(&inner, id).await
    }

    async fn upload_inner(&self, r: &MediaInput, source: Box<dyn Read + Send>) -> Result<(), ApiError> {
        let directory = self.staging.join(&r.id);
        let record = r.clone();
        let (path, hash) = try_blocking(
            move || stage_upload_blocking(&directory, &record, source),
            || storage("media upload staging worker cancelled"),
        )
        .await?;
        if r.kind == MediaInputKind::Audio {
            validate::audio(&path, &r.mime).await?;
        }
        let att_id = AttachmentStorage::staged_cas_id(&path, &hash, &r.name, &r.mime).await?;
        {
            let _inner = self.inner.lock().await;
            self.env.service.storage.set_media_input_hash(&r.id, &att_id).await.or_storage()?;
        }
        self.attachment.keep_staged(path, hash, r.size, r.name.clone(), r.mime.clone()).await?;
        {
            let _inner = self.inner.lock().await;
            self.env
                .service
                .storage
                .mark_media_input_ready(&r.id, self.env.now() + LIFETIME)
                .await
                .or_storage()?;
        }
        Ok(())
    }

    pub async fn adopt(&self, id: &str) -> Result<MediaInput, ApiError> {
        let files = self.attachment.of(&[id.to_owned()]).await.or_media_refused("inputInvalid")?;
        let file = &files[0];
        let kind = match file.r#type.split('/').next() {
            Some("image") => MediaInputKind::Image,
            Some("video") => MediaInputKind::Video,
            Some("audio") => MediaInputKind::Audio,
            _ => return Err(refused("inputInvalid")),
        };
        let r = self
            .create(&MediaInputRequest {
                kind,
                name: file.name.clone(),
                mime: file.r#type.clone(),
                size: file.size,
            })
            .await?;
        let source_path = self.attachment.materialize_local(id).await.or_media_refused("inputInvalid")?;
        // Fast zero-copy path when `id` is already a content-addressed blob in `AttachmentStorage`:
        // validate header magic, size, and optional audio metadata in-place without re-staging or re-hashing.
        if cas_sha256_stem(id).is_some() {
            let adopt_res: Result<(), ApiError> = async {
                let meta = tokio::fs::metadata(&source_path).await.or_storage()?;
                if !meta.is_file() || meta.len() != file.size.max(0) as u64 {
                    return Err(refused("inputInvalid"));
                }
                let mut f = tokio::fs::File::open(&source_path).await.or_storage()?;
                let mut prefix = [0u8; 16];
                let n = f.read(&mut prefix).await.or_storage()?;
                if n == 0 || !validate::container(&file.r#type, &prefix[..n]) {
                    return Err(refused("inputInvalid"));
                }
                if kind == MediaInputKind::Audio {
                    validate::audio(&source_path, &file.r#type).await?;
                }
                Ok(())
            }
            .await;
            if let Err(err) = adopt_res {
                let _ = self.env.service.storage.set_media_input_phase(&r.id, MediaInputPhase::Failed).await;
                return Err(err);
            }
            {
                let _inner = self.inner.lock().await;
                self.env.service.storage.set_media_input_hash(&r.id, id).await.or_storage()?;
                self.env
                    .service
                    .storage
                    .mark_media_input_ready(&r.id, self.env.now() + LIFETIME)
                    .await
                    .or_storage()?;
            }
            return self.get(&r.id).await;
        }
        let opened = tokio::fs::File::open(&source_path).await.or_storage()?.into_std().await;
        self.upload(&r.id, Box::new(opened)).await
    }

    pub async fn upload_file(&self, id: &str, path: PathBuf) -> Result<MediaInput, ApiError> {
        if !path.is_absolute() {
            return Err(refused("inputInvalid"));
        }
        let sym_meta = tokio::fs::symlink_metadata(&path).await.or_storage()?;
        if sym_meta.file_type().is_symlink() || !sym_meta.is_file() {
            return Err(refused("inputInvalid"));
        }
        let file = tokio::fs::File::open(&path).await.or_storage()?;
        let metadata = file.metadata().await.or_storage()?;
        if !metadata.is_file() {
            return Err(refused("inputInvalid"));
        }
        let file_len = metadata.len();
        if file_len != self.get(id).await?.size as u64 {
            return Err(refused("inputInvalid"));
        }
        self.upload(id, Box::new(file.into_std().await)).await
    }

    pub async fn content(&self, id: &str) -> Result<AttachmentFile, ApiError> {
        let r = self.get(id).await?;
        if r.phase != MediaInputPhase::Ready || (r.can_delete && r.expires_at <= self.env.now()) {
            return Err(refused("inputMissing"));
        }
        let att_id = r.hash.clone().ok_or_else(|| refused("inputMissing"))?;
        let expected_sha256 = cas_sha256_stem(&att_id).ok_or_else(|| refused("inputChanged"))?;
        let path = self.attachment.materialize_local(&att_id).await.or_media_refused("inputMissing")?;
        let expected_size = r.size.max(0) as u64;
        let meta = tokio::fs::metadata(&path).await.or_storage()?;
        if meta.len() != expected_size {
            return Err(refused("inputChanged"));
        }
        let mtime_nanos = meta
            .modified()
            .ok()
            .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
            .map(|d| d.as_nanos())
            .unwrap_or(0);
        let stamp = (expected_size, mtime_nanos);
        if self.verified_cas.get(&att_id) != Some(stamp) {
            verify_content(&path, expected_size, expected_sha256).await?;
            self.verified_cas.put(att_id, stamp);
        }
        Ok(AttachmentFile {
            path: path.to_string_lossy().into_owned(),
            r#type: r.mime,
            name: r.name,
        })
    }

    /// Pins ready media input ids to `holder` inside an existing write transaction.
    pub(crate) async fn pin_in_tx(&self, tx: &Tx, ids: &[String], holder: &str) -> Result<(), ApiError> {
        if ids.is_empty() || ids.len() > 5 {
            return Err(refused("inputInvalid"));
        }
        for id in ids {
            let r = self
                .env
                .service
                .storage
                .find_media_input_in_tx(tx, id)
                .await
                .or_storage()?
                .ok_or_else(|| refused("inputMissing"))?;
            let has_file = match r.hash.as_ref() {
                Some(h) => self.attachment.exists_blob(h).await,
                None => false,
            };
            if r.phase != MediaInputPhase::Ready || (r.can_delete && r.expires_at <= self.env.now()) || !has_file {
                return Err(refused("inputMissing"));
            }
            self.env.service.storage.pin_media_input_in_tx(tx, id, holder).await.or_storage()?;
        }
        Ok(())
    }

    pub async fn pin(&self, ids: &[String], holder: &str) -> Result<(), ApiError> {
        let _inner = self.inner.lock().await;
        let tx = self.env.service.begin_tx().await.or_storage()?;
        match self.pin_in_tx(&tx, ids, holder).await {
            Ok(()) => {
                self.env.service.commit_tx(tx).await.or_storage()?;
                Ok(())
            }
            Err(err) => {
                let _ = self.env.service.rollback_tx(tx).await;
                Err(err)
            }
        }
    }

    pub async fn release(&self, holder: &str) -> Result<(), ApiError> {
        let _inner = self.inner.lock().await;
        self.env.service.storage.release_media_input_pins(holder).await.or_storage()?;
        Ok(())
    }
}

async fn remove_dir(path: PathBuf) -> Result<(), ApiError> {
    match tokio::fs::remove_dir_all(&path).await {
        Ok(()) => Ok(()),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(()),
        Err(e) => Err(storage(e)),
    }
}

impl crate::context::api::media::MediaInputs for MediaInputStorage {
    fn upload(self: Arc<Self>, id: String, source: Box<dyn Read + Send>) -> crate::BoxFuture<'static, Result<MediaInput, ApiError>> {
        Box::pin(async move { MediaInputStorage::upload(&self, &id, source).await })
    }

    fn content(self: Arc<Self>, id: String) -> crate::BoxFuture<'static, Result<AttachmentFile, ApiError>> {
        Box::pin(async move { MediaInputStorage::content(&self, &id).await })
    }
}

#[cfg(test)]
mod tests {
    use std::io::Cursor;

    use serde_json::json;
    use v_core::core::time::{Clock, ManualClock};

    use super::*;
    use crate::service::Service;

    fn png_request() -> MediaInputRequest {
        serde_json::from_value(json!({ "kind": "image", "mime": "image/png", "name": "sample.png", "size": 24 })).unwrap()
    }

    fn png_bytes() -> Vec<u8> {
        let mut bytes = b"\x89PNG\r\n\x1a\n".to_vec();
        bytes.resize(24, 0);
        bytes
    }

    async fn test_inputs(clock: Arc<ManualClock>) -> (tempfile::TempDir, Arc<crate::context::Context>, Arc<MediaInputStorage>) {
        let dir = tempfile::tempdir().unwrap();
        let ctx = crate::context::Context::test_with_clock(Service::open(dir.path()).await.unwrap(), clock);
        let env = StorageEnv::new(ctx.service.clone(), ctx.clock.clone(), ctx.task.clone(), ctx.supervisor.clone());
        let attachment = AttachmentStorage::open(dir.path(), env.clone());
        let inputs = MediaInputStorage::open(dir.path(), env, attachment).await.unwrap();
        (dir, ctx, inputs)
    }

    #[tokio::test]
    async fn manual_clock_drives_input_ttl_expiry_and_pin_protection_without_sleep() {
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let (_dir, ctx, inputs) = test_inputs(clock.clone()).await;

        let reserved = inputs.create(&png_request()).await.unwrap();
        assert_eq!(reserved.created_at, 1_700_000_000_000);
        assert_eq!(reserved.expires_at, 1_700_000_000_000 + LIFETIME);

        clock.advance(Duration::from_secs(60));
        let ready = inputs.upload(&reserved.id, Box::new(Cursor::new(png_bytes()))).await.unwrap();
        assert_eq!(ready.expires_at, clock.now_ms() + LIFETIME);

        clock.advance(Duration::from_millis((LIFETIME - 1) as u64));
        inputs.sweep().await.unwrap();
        assert!(inputs.content(&ready.id).await.is_ok());

        clock.advance(Duration::from_millis(1));
        assert!(inputs.content(&ready.id).await.is_err());
        inputs.sweep().await.unwrap();
        assert!(inputs.list().await.unwrap().is_empty());

        let pending = inputs.create(&png_request()).await.unwrap();
        clock.advance(Duration::from_millis(LIFETIME as u64));
        assert!(inputs.upload(&pending.id, Box::new(Cursor::new(png_bytes()))).await.is_err());
        inputs.sweep().await.unwrap();
        assert!(inputs.list().await.unwrap().is_empty());

        let pinned = inputs.create(&png_request()).await.unwrap();
        let pinned = inputs.upload(&pinned.id, Box::new(Cursor::new(png_bytes()))).await.unwrap();
        inputs.pin(std::slice::from_ref(&pinned.id), "job-1").await.unwrap();
        clock.advance(Duration::from_millis(LIFETIME as u64));
        inputs.sweep().await.unwrap();
        assert!(inputs.content(&pinned.id).await.is_ok());
        inputs.release("job-1").await.unwrap();
        assert!(inputs.content(&pinned.id).await.is_err());
        inputs.sweep().await.unwrap();
        assert!(inputs.list().await.unwrap().is_empty());

        inputs.close().await;
        ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }

    #[tokio::test]
    async fn media_inputs_trait_upload_and_content_async_run_without_blocking() {
        use crate::gateway::api::media::SharedMediaInputs;

        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let (_dir, ctx, inputs) = test_inputs(clock).await;

        let shared: SharedMediaInputs = inputs.clone();
        let inputs_async = inputs.clone();
        let file = v_core::task::spawn(async move {
            let reserved = inputs_async.create(&png_request()).await.unwrap();
            let uploaded = shared.clone().upload(reserved.id.clone(), Box::new(Cursor::new(png_bytes()))).await.unwrap();
            assert_eq!(uploaded.phase, MediaInputPhase::Ready);
            shared.content(reserved.id).await.unwrap()
        })
        .await
        .unwrap();
        assert_eq!(file.r#type, "image/png");
        assert_eq!(file.name, "sample.png");
        assert!(Path::new(&file.path).is_file());

        inputs.close().await;
        ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }
}
