//! Core file and staged media input storage (`Storage`), combining a pluggable
//! [`StorageBackend`] with content-addressed attachments ([`AttachmentStorage`]),
//! temporary staged uploads ([`MediaInputStorage`]), and note directories ([`NoteStorage`]).

pub mod attachment;
pub mod backend;
pub mod media_input;
pub mod retention;
pub use vibevalley_media::validate;
pub use vibevalley_note::storage as note;

use std::future::Future;
use std::io::Read;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use v_core::app::ServiceSupervisor;
use v_core::core::time::SharedClock;
use vibevalley_protocol::{ApiError, Attachment, AttachmentFile, AttachmentImportPathInput, AttachmentUpload, MediaInput, MediaInputRequest, Millis, Preview};

pub use attachment::{ATTACHMENT_MAX, AttachmentStorage};
pub use backend::{LocalFsBackend, MemoryBackend, ObjectMeta, S3Backend, S3Config, StorageBackend, StorageConfig, StorageError, StorageKind, build_backend};
pub use media_input::MediaInputStorage;
pub use note::NoteStorage;
pub use retention::{
    Housekeeper, OrphanAttachmentCandidate, OrphanAttachmentReport, OrphanNoteDirCandidate, OrphanNoteDirReport, RetentionPolicy, RetentionReport,
    RetentionStrategy, RetentionTarget, retention_strategy,
};
pub use validate::{AudioFacts, audio_facts};

use crate::context::{TaskGroup, Ticker, internal};
use crate::service::{Service, Tx};

/// Narrow L0 dependencies required by [`Storage`] and its sub-stores (decoupled from fat `Context`).
#[derive(Clone)]
pub struct StorageEnv {
    pub service: Arc<Service>,
    pub clock: SharedClock,
    pub task: TaskGroup,
    pub supervisor: ServiceSupervisor,
}

impl StorageEnv {
    pub fn new(service: Arc<Service>, clock: SharedClock, task: TaskGroup, supervisor: ServiceSupervisor) -> Self {
        Self {
            service,
            clock,
            task,
            supervisor,
        }
    }

    pub fn now(&self) -> Millis {
        self.clock.now_ms()
    }

    pub fn every<F, Fut>(&self, name: &'static str, interval: Duration, f: F) -> Ticker
    where
        F: FnMut() -> Fut + Send + 'static,
        Fut: Future<Output = bool> + Send + 'static,
    {
        self.task.every(name, interval, f)
    }
}

/// Unified server file storage: pluggable object backend, content-addressed attachments,
/// staged media inputs, note directories, and periodic retention housekeeping.
pub struct Storage {
    pub backend: Arc<dyn StorageBackend>,
    pub attachment: Arc<AttachmentStorage>,
    pub media_input: Arc<MediaInputStorage>,
    pub note: Arc<NoteStorage>,
    pub housekeeper: Arc<Housekeeper>,
}

/// Explicit backend, configuration, or retention policy overrides for [`Storage::open_with`].
#[derive(Default)]
pub struct StorageOpenOptions {
    pub backend: Option<Arc<dyn StorageBackend>>,
    pub config: Option<StorageConfig>,
    pub policy: Option<RetentionPolicy>,
}

impl Storage {
    /// Opens attachment CAS, staged media input storage, and note directory storage under `home`
    /// using the default [`LocalFsBackend`], awaiting the initial staged-input recovery sweep and
    /// starting the periodic sweepers on `env.task`.
    pub async fn open(home: &Path, env: StorageEnv) -> Result<Arc<Self>, ApiError> {
        Self::open_with(home, env, StorageOpenOptions::default()).await
    }

    /// Opens [`Storage`] with optional explicit backend, [`StorageConfig`], or [`RetentionPolicy`].
    pub async fn open_with(home: &Path, env: StorageEnv, opts: StorageOpenOptions) -> Result<Arc<Self>, ApiError> {
        let backend: Arc<dyn StorageBackend> = match (opts.backend, opts.config) {
            (Some(b), _) => b,
            (None, Some(cfg)) => build_backend(&cfg).map_err(internal)?,
            (None, None) => Arc::new(LocalFsBackend::new(home)),
        };
        let policy = opts.policy.unwrap_or_else(RetentionPolicy::from_env);
        let attachment = AttachmentStorage::open_with_backend(home, backend.clone(), env.clone());
        let media_input = MediaInputStorage::open(home, env.clone(), attachment.clone()).await?;
        let note = NoteStorage::open_with_backend(home, backend.clone(), env.clock.clone());
        let housekeeper = Housekeeper::open_and_start(home, backend.clone(), attachment.clone(), env, policy);
        Ok(Arc::new(Self {
            backend,
            attachment,
            media_input,
            note,
            housekeeper,
        }))
    }

    pub fn backend_kind(&self) -> StorageKind {
        self.backend.kind()
    }

    /// Returns a time-limited presigned GET URL for attachment `id` when supported by the backend.
    pub fn signed_attachment_url(&self, id: &str, expires_secs: u64) -> Option<String> {
        self.attachment.signed_url(id, expires_secs)
    }

    /// Stops the staged media input and retention sweepers cleanly.
    pub async fn close(&self) {
        self.housekeeper.close().await;
        self.media_input.close().await;
    }

    /// Executes one bounded retention cleanup pass across append-only tables and disk artifacts.
    pub async fn run_housekeeping(&self) -> Result<RetentionReport, ApiError> {
        self.housekeeper.run_once().await
    }

    /// Scans (or reclaims when `dry_run == false`) unreferenced attachments older than the grace window.
    pub async fn gc_orphan_attachments(&self, dry_run: bool) -> Result<OrphanAttachmentReport, ApiError> {
        self.housekeeper.gc_orphan_attachments(dry_run).await
    }

    /// Scans (or reclaims when `dry_run == false`) unreferenced note directories older than the grace window.
    pub async fn gc_orphan_note_dirs(&self, dry_run: bool) -> Result<OrphanNoteDirReport, ApiError> {
        self.housekeeper.gc_orphan_note_dirs(dry_run).await
    }

    pub fn path_of(&self, id: &str) -> PathBuf {
        self.attachment.path_of(id)
    }

    pub async fn attach(&self, upload: AttachmentUpload) -> Result<Attachment, ApiError> {
        self.attachment.attach(upload).await
    }

    pub async fn import_path(&self, input: AttachmentImportPathInput) -> Result<Attachment, ApiError> {
        self.attachment.import_path(input).await
    }

    pub async fn keep(&self, bytes: Vec<u8>, name: String, kind: String) -> Result<Attachment, ApiError> {
        self.attachment.keep(bytes, name, kind).await
    }

    pub async fn by_id(&self, id: &str) -> Result<Option<Attachment>, ApiError> {
        self.attachment.by_id(id).await
    }

    pub async fn of(&self, ids: &[String]) -> Result<Vec<Attachment>, ApiError> {
        self.attachment.of(ids).await
    }

    pub async fn file(&self, id: &str) -> Result<AttachmentFile, ApiError> {
        self.attachment.file(id).await
    }

    pub async fn read_bytes(&self, id: &str) -> Result<(String, Vec<u8>), ApiError> {
        self.attachment.read_bytes(id).await
    }

    pub async fn read_attachment_bytes(&self, id: &str) -> Result<(String, Vec<u8>), ApiError> {
        self.attachment.read_bytes(id).await
    }

    pub async fn get_input(&self, id: &str) -> Result<MediaInput, ApiError> {
        self.media_input.get(id).await
    }

    pub async fn list_inputs(&self) -> Result<Vec<MediaInput>, ApiError> {
        self.media_input.list().await
    }

    pub async fn create_input(&self, req: &MediaInputRequest) -> Result<MediaInput, ApiError> {
        self.media_input.create(req).await
    }

    pub async fn adopt_input(&self, attachment_id: &str) -> Result<MediaInput, ApiError> {
        self.media_input.adopt(attachment_id).await
    }

    pub async fn delete_input(&self, id: &str) -> Result<(), ApiError> {
        self.media_input.delete(id).await
    }

    pub async fn preview_delete_input(&self, id: &str) -> Result<Preview, ApiError> {
        self.media_input.preview_delete(id).await
    }

    pub async fn upload_input(&self, id: &str, source: Box<dyn Read + Send>) -> Result<MediaInput, ApiError> {
        self.media_input.upload(id, source).await
    }

    pub async fn upload_input_file(&self, id: &str, path: PathBuf) -> Result<MediaInput, ApiError> {
        self.media_input.upload_file(id, path).await
    }

    pub async fn input_content(&self, id: &str) -> Result<AttachmentFile, ApiError> {
        self.media_input.content(id).await
    }

    pub async fn sweep_inputs(&self) -> Result<(), ApiError> {
        self.media_input.sweep().await
    }

    pub(crate) async fn pin_inputs_in_tx(&self, tx: &Tx, ids: &[String], holder: &str) -> Result<(), ApiError> {
        self.media_input.pin_in_tx(tx, ids, holder).await
    }

    pub async fn pin_inputs(&self, ids: &[String], holder: &str) -> Result<(), ApiError> {
        self.media_input.pin(ids, holder).await
    }

    pub async fn release_input_pins(&self, holder: &str) -> Result<(), ApiError> {
        self.media_input.release(holder).await
    }
}

impl crate::context::api::media::MediaInputs for Storage {
    fn upload(self: Arc<Self>, id: String, source: Box<dyn Read + Send>) -> crate::BoxFuture<'static, Result<MediaInput, ApiError>> {
        self.media_input.clone().upload(id, source)
    }

    fn content(self: Arc<Self>, id: String) -> crate::BoxFuture<'static, Result<AttachmentFile, ApiError>> {
        self.media_input.clone().content(id)
    }
}
