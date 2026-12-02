//! Thin L3 server adapter wiring [`vibevalley_note::service::NoteManager`],
//! [`vibevalley_media`], HTML export (`vibevalley_export`), and progressive-disclosure
//! note skill guides (`assets/note/types/`).

mod caller;
pub mod export;
mod host;
pub mod media;
pub mod types;

use std::ops::Deref;
use std::sync::Arc;

use tokio::sync::broadcast;
use vibevalley_kit::app::ShutdownPhase;
use vibevalley_note::host::NoteHost;
pub use vibevalley_note::service::{
    CollabCacheConfig, CollabCacheStats, EvidenceSource, ExecutedAgentCellOutcome, FlushMode, Maker, NOTE_USER_ORIGIN, NoteManager, PreparedAgentCellTask,
    PreparedAgentColumnRun, commit_meta_for_maker, is_user_actor,
};
use vibevalley_protocol::{ApiError, BizCode, NoteExportHtmlRequest, NoteExportHtmlResult};

pub use media::{AddedBy, Library, Media, MediaAnnouncement};

use crate::context::api::media::SharedSpeechStreams;
use crate::context::{Context, internal_ctx};
use crate::setting::Setting;
use crate::storage::Storage;
use host::ServerNoteHost;

pub(in crate::note) fn refused(text: impl Into<String>) -> ApiError {
    crate::context::refused(BizCode::NoteRefused, text)
}

pub(in crate::note) fn q(e: impl std::fmt::Display) -> ApiError {
    internal_ctx("note", e)
}

/// Server-side note facade composing [`NoteManager`], [`Library`], [`Media`], and caller context helpers.
pub struct Manager {
    inner: Arc<NoteManager>,
    pub(super) ctx: Arc<Context>,
    pub library: Arc<Library>,
    pub media: Arc<Media>,
}

impl Deref for Manager {
    type Target = NoteManager;

    fn deref(&self) -> &Self::Target {
        &self.inner
    }
}

impl Manager {
    pub async fn open_async(ctx: Arc<Context>, setting: Arc<Setting>, storage: Arc<Storage>) -> Result<Arc<Self>, ApiError> {
        let (media, library) = media::open_media_and_library_async(ctx.clone(), setting, storage.clone()).await?;
        let host: Arc<dyn NoteHost> = Arc::new(ServerNoteHost {
            ctx: ctx.clone(),
            storage: storage.clone(),
            media: media.clone(),
        });
        let inner = NoteManager::open(host, storage.note.clone());
        let flush_on_shutdown = Arc::clone(&inner);
        ctx.kit
            .lifecycle
            .on_shutdown_async(ShutdownPhase::Modules, "note.collab_flush", move || async move {
                if let Err(err) = flush_on_shutdown.close().await {
                    tracing::warn!(error = %err.message, "note.collab_flush failed during shutdown");
                }
            });
        Ok(Arc::new(Self { inner, ctx, library, media }))
    }

    pub fn say_for_note_event(key: &str, title: &str, note: &str) -> String {
        NoteManager::say_for_note_event(key, title, note)
    }

    pub fn close(&self) {
        self.library.close();
        self.media.close();
    }

    pub fn speech_streams(&self) -> SharedSpeechStreams {
        self.media.clone()
    }

    pub fn subscribe_media_announcements(&self) -> broadcast::Receiver<MediaAnnouncement> {
        self.media.subscribe_announcements()
    }

    pub async fn export_html_async(&self, req: &NoteExportHtmlRequest) -> Result<NoteExportHtmlResult, ApiError> {
        export::export_html_async(self, req).await
    }
}
