//! Unified directory-backed note [`NoteManager`] and [`Maker`] identity.

pub mod acceptance_ops;
pub mod annotation_ops;
pub mod asset_import;
pub mod base_ops;
pub mod canvas_ops;
mod collab_cache;
pub mod collab_ops;
mod commit_tx;
mod crud_ops;
pub mod doc_ops;
mod file_ops;
mod read_ops;

use std::collections::{BTreeMap, HashMap};
use std::sync::atomic::AtomicBool;
use std::sync::{Arc, Weak};
use std::time::Duration;

use vibevalley_core::error::{LookIn, missing};
use vibevalley_i18n::t;
use vibevalley_kit::broadcast::Broadcaster;
use vibevalley_kit::sync::Mutex;
use vibevalley_protocol::{ApiError, BizCode, NoteEvent, NotePresenceEvent, NoteType, SuggestionEvent};

pub use acceptance_ops::EvidenceSource;
pub use base_ops::{ExecutedAgentCellOutcome, PreparedAgentCellTask, PreparedAgentColumnRun};
pub use collab_ops::commit_meta_for_maker;

use crate::collab::CollabRoomCache;
pub use crate::collab::{CollabCacheConfig, CollabCacheStats, FlushMode};
use crate::host::NoteHost;
use crate::storage::NoteStorage;
use crate::store_types::NoteRow;
use crate::unfurl::Unfurler;
use collab_ops::{OriginWriteBatcher, PresenceRoom, sync_manifest_title_raw};

pub const NOTE_USER_ORIGIN: &str = "user";

pub fn is_user_actor(actor: &str) -> bool {
    actor == NOTE_USER_ORIGIN || vibevalley_protocol::ParticipantId::parse(actor).is_some_and(|p| p.is_human())
}

const TITLE_MAX: usize = 200;

pub(in crate::service) fn refused(text: impl Into<String>) -> ApiError {
    vibevalley_core::error::refused(BizCode::NoteRefused, text)
}

pub(in crate::service) fn new_id(prefix: &str) -> String {
    format!("{prefix}_{}", uuid::Uuid::now_v7().simple())
}

pub(in crate::service) fn encode_manifest_title_if_needed(files: &mut BTreeMap<String, Vec<u8>>, ty: NoteType, title: &str) -> Result<(), ApiError> {
    if let Some(existing) = files.get("manifest.json") {
        let updated = sync_manifest_title_raw(existing, ty, title)?;
        files.insert("manifest.json".to_string(), updated);
    }
    Ok(())
}

/// Identity of a note creator or editor.
#[derive(Clone, Debug)]
pub struct Maker {
    /// Channel, agent, or source identifier that initiated the write.
    pub from: String,
    /// Stable actor/author identifier (e.g. `"user"` or agent profile id).
    pub by: String,
    pub run: Option<String>,
}

/// Owns directory-backed notes, collaborative Loro CRDT editing state, presence,
/// suggestions, Doc/Base mutations, acceptance table verification, and URL unfurling.
pub struct NoteManager {
    me: Weak<Self>,
    host: Arc<dyn NoteHost>,
    pub storage: Arc<NoteStorage>,
    pub embed: Arc<Unfurler>,
    changes: Broadcaster<(String, NoteEvent)>,
    suggestion_events: Broadcaster<(String, SuggestionEvent)>,
    presence_events: Broadcaster<(String, NotePresenceEvent)>,
    presence_rooms: Mutex<HashMap<String, Arc<PresenceRoom>>>,
    write_batcher: OriginWriteBatcher,
    collab_cache: CollabRoomCache,
    collab_flush_scheduled: AtomicBool,
    doc_locks: vibevalley_kit::sync::KeyLock<String>,
}

impl NoteManager {
    pub fn open(host: Arc<dyn NoteHost>, storage: Arc<NoteStorage>) -> Arc<Self> {
        Self::open_with_cache_config(host, storage, CollabCacheConfig::default())
    }

    pub fn open_with_cache_config(host: Arc<dyn NoteHost>, storage: Arc<NoteStorage>, cache_config: CollabCacheConfig) -> Arc<Self> {
        let embed = Arc::new(Unfurler::new(host.clock(), host.download(), true));
        Arc::new_cyclic(|me| Self {
            me: me.clone(),
            host,
            storage,
            embed,
            changes: Broadcaster::new(512usize),
            suggestion_events: Broadcaster::new(512usize),
            presence_events: Broadcaster::new(512usize),
            presence_rooms: Mutex::new(HashMap::new()),
            write_batcher: OriginWriteBatcher::default(),
            collab_cache: CollabRoomCache::new(cache_config),
            collab_flush_scheduled: AtomicBool::new(false),
            doc_locks: vibevalley_kit::sync::KeyLock::new(),
        })
    }

    pub fn set_stream_batch_window(&self, window: Duration) {
        self.write_batcher.set_window(window);
    }

    pub fn say_for_note_event(key: &str, title: &str, note: &str) -> String {
        let base = t(key, &[("title", title.into())]);
        let trimmed = note.trim();
        if trimmed.is_empty() {
            base
        } else {
            t("server.note.withNote", &[("said", base.into()), ("note", trimmed.into())])
        }
    }

    pub(super) async fn note_lock(&self, id: &str) -> vibevalley_kit::sync::KeyLockGuard<'_, String> {
        self.doc_locks.lock(id.to_string()).await
    }

    pub(super) async fn row(&self, id: &str) -> Result<NoteRow, ApiError> {
        self.host
            .get_note_async(id)
            .await?
            .ok_or_else(|| missing(t("server.note.missing", &[("id", id.into())]), LookIn::Note))
    }

    pub(super) fn actor_name(&self, by_id: &str) -> String {
        if is_user_actor(by_id) {
            return t("server.channel.name.user", &[]);
        }
        by_id.to_string()
    }

    pub(super) async fn issue_id_for_ref(&self, issue_ref: &str) -> Result<String, ApiError> {
        let trimmed = issue_ref.trim();
        if let Some(found) = self.host.resolve_issue_ref_async(trimmed).await? {
            return Ok(found);
        }
        Err(missing(t("server.issue.notFound", &[("id", trimmed.into())]), LookIn::Issue))
    }

    pub(super) fn check_title(&self, title: &str) -> Result<String, ApiError> {
        let t_str = title.trim();
        if t_str.is_empty() {
            return Err(refused(t("server.note.noTitle", &[])));
        }
        if t_str.chars().count() > TITLE_MAX {
            return Err(refused(t("server.note.longTitle", &[("max", (TITLE_MAX as i64).into())])));
        }
        Ok(t_str.to_string())
    }
}
