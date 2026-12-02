//! VibeValley's L1 media domain (`vibevalley-media`):
//! container/audio stream validation (`validate`), PNG checks (`png`),
//! MOSS multimodal vendor client (`vendor`), 11-state media job engine (`Media`),
//! streamed speech delivery (`SpeechStreams`), and media library (`Library`).
//!
//! Zero `SeaORM`, zero `vibevalley-store-sql`, zero `&Tx`, and zero `Context`
//! imports: all host persistence, staged input files, and provider lookups flow
//! exclusively through [`MediaHost`].

mod audio;
mod codec;
pub mod job;
pub mod library;
pub mod png;
mod remote;
mod state;
#[cfg(test)]
pub(crate) mod test_host;
mod understanding;
pub mod validate;
pub mod vendor;

use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;
use std::time::Duration;

use vibevalley_core::SliceMask;
use vibevalley_kit::net::outbound::Fetch;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{
    ApiError, Attachment, AttachmentFile, LibraryItem, LibraryListRequest, LibraryOrigin, MediaInput, MediaInputRequest, MediaJobRow, Millis, ProviderScene,
    SceneAccount,
};

pub use job::Media;
pub use library::{AddedBy, Library};
pub use validate::{AudioFacts, audio_facts};

pub type MediaBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;
pub type MediaJobPatch<'a> = Box<dyn FnOnce(MediaJobRow) -> Result<Option<(MediaJobRow, bool)>, ApiError> + Send + 'a>;
pub type MediaJobAdmit<'a> = Box<dyn FnOnce(Option<MediaJobRow>) -> Result<AdmitOutcome, ApiError> + Send + 'a>;

/// Outcome returned by the atomic admission callback inside [`MediaHost::admit_media_job`].
pub enum AdmitOutcome {
    /// Job already existed with an identical idempotent request.
    Existing(MediaJobRow),
    /// New job to admit, optionally pinning staged `input_ids` in the same transaction.
    Admit { row: MediaJobRow, pin_input_ids: Vec<String> },
}

/// Narrow host port decoupling [`Media`] and [`Library`] from `Context`, `Setting`,
/// `Storage`, `vibevalley-store-sql`, and `&Tx`.
pub trait MediaHost: Send + Sync + 'static {
    fn now(&self) -> Millis;
    fn task_group(&self) -> &TaskGroup;
    fn http(&self) -> Arc<dyn Fetch>;
    fn download(&self) -> Arc<dyn Fetch>;
    fn mark_dirty(&self, mask: SliceMask);

    fn scene_account(&self, scene: ProviderScene) -> Option<SceneAccount>;
    fn connection_account(&self, connection: &str, model: &str) -> Option<SceneAccount>;

    fn get_input(&self, id: String) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>>;
    fn input_content(&self, id: String) -> MediaBoxFuture<'_, Result<AttachmentFile, ApiError>>;
    fn create_input(&self, req: MediaInputRequest) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>>;
    fn upload_input(&self, id: String, bytes: Vec<u8>) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>>;
    fn adopt_input(&self, attachment_id: String) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>>;
    fn pin_inputs(&self, ids: Vec<String>, job_id: String) -> MediaBoxFuture<'_, Result<(), ApiError>>;
    fn release_input_pins(&self, job_id: String) -> MediaBoxFuture<'_, Result<(), ApiError>>;
    fn delete_input(&self, id: String) -> MediaBoxFuture<'_, Result<(), ApiError>>;

    fn keep_attachment(&self, bytes: Vec<u8>, name: String, content_type: String) -> MediaBoxFuture<'_, Result<Attachment, ApiError>>;
    fn require_attachment(&self, id: String) -> MediaBoxFuture<'_, Result<Attachment, ApiError>>;

    fn find_media_job(&self, id: String) -> MediaBoxFuture<'_, Result<Option<MediaJobRow>, ApiError>>;
    fn list_recent_media_jobs(&self, limit: u64) -> MediaBoxFuture<'_, Result<Vec<MediaJobRow>, ApiError>>;
    fn list_media_jobs_by_phases(&self, phases: &'static [&'static str], oldest_first: bool) -> MediaBoxFuture<'_, Result<Vec<MediaJobRow>, ApiError>>;

    /// Atomically reads `id` in a write transaction, runs `patch(row)` returning
    /// `Ok(Some((updated_row, needs_capacity_check)))` or `Ok(None)` when unchanged,
    /// verifies active capacity `< max_admitted` if `needs_capacity_check`, and saves `updated_row`.
    fn mutate_media_job<'a>(
        &'a self,
        id: String,
        active_phases: &'static [&'static str],
        max_admitted: i64,
        patch: MediaJobPatch<'a>,
    ) -> MediaBoxFuture<'a, Result<bool, ApiError>>;

    /// Atomically checks whether `id` already exists in a write transaction, runs `decide(existing)`,
    /// and when admitting a new job verifies active capacity `< max_admitted`, pins `pin_input_ids`,
    /// and saves `row`.
    fn admit_media_job<'a>(
        &'a self,
        id: String,
        active_phases: &'static [&'static str],
        max_admitted: i64,
        decide: MediaJobAdmit<'a>,
    ) -> MediaBoxFuture<'a, Result<(MediaJobRow, bool), ApiError>>;

    fn find_library_item(&self, id: String) -> MediaBoxFuture<'_, Result<Option<LibraryItem>, ApiError>>;
    fn keep_library_item(&self, id: String, origin: LibraryOrigin, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>>;
    fn record_generated_library_item(&self, attachment_id: String, job_id: String, origin: LibraryOrigin, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>>;
    fn list_library_items(&self, req: LibraryListRequest, limit: u64) -> MediaBoxFuture<'_, Result<Vec<LibraryItem>, ApiError>>;
    fn remove_library_item(&self, id: String, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>>;
}

/// A streamed speech job's events (`GET /api/v1/media/speech/:id/stream`).
pub trait SpeechStreams: Send + Sync {
    fn claim(&self, id: &str) -> Result<SpeechClaim, ApiError>;
}

pub struct SpeechClaim {
    pub events: tokio::sync::mpsc::Receiver<serde_json::Value>,
    /// Called once when the reader goes away.
    pub gone: Box<dyn FnOnce() + Send>,
}

pub type SharedSpeechStreams = Arc<dyn SpeechStreams>;

/// Ready media job announcement emitted by [`Media`] for application orchestration
/// to post into the originating channel.
#[derive(Debug, Clone)]
pub struct MediaAnnouncement {
    pub from: String,
    pub channel: String,
    pub text: String,
    pub attachments: Vec<String>,
    pub send_key: String,
}

/// Cooperative cancellation token for blocking or async vendor work (job cancel or shutdown).
#[derive(Clone, Default)]
pub struct Stop(Arc<CancellationToken>);

impl Stop {
    pub fn abort(&self) {
        self.0.cancel();
    }

    pub fn aborted(&self) -> bool {
        self.0.is_cancelled()
    }

    pub(crate) fn same_as(&self, other: &Self) -> bool {
        Arc::ptr_eq(&self.0, &other.0)
    }

    pub(crate) fn token(&self) -> CancellationToken {
        (*self.0).clone()
    }

    /// Waits for `duration`, returning `true` early if aborted.
    pub(crate) async fn wait_timeout_async(&self, duration: Duration) -> bool {
        if self.aborted() {
            return true;
        }
        tokio::select! {
            biased;
            _ = self.0.cancelled() => true,
            _ = vibevalley_kit::task::sleep(duration) => false,
        }
    }
}
