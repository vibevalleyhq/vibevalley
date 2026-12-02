//! Unified directory-backed note [`NoteManager`] and [`Maker`] identity.

pub mod acceptance_ops;
pub mod annotation_ops;
pub mod asset_import;
pub mod base_ops;
pub mod collab_ops;
pub mod doc_ops;

use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::{Arc, Weak};
use std::time::Duration;

use tokio::sync::broadcast;
use vibevalley_core::SliceMask;
use vibevalley_core::error::{ApiResultExt as _, LookIn, missing};
use vibevalley_i18n::t;
use vibevalley_kit::stream::{self, StreamExt as _};
use vibevalley_kit::sync::Mutex;
use vibevalley_protocol::{
    ApiError, BizCode, EmbedMeta, EntityKind, EntityLinkListRequest, EntityLinkListResult, Note as Wire, NoteAssetImportRequest, NoteAssetImportResult,
    NoteContent, NoteCover, NoteCoverSetRequest, NoteEmbedUnfurlRequest, NoteEvent, NoteFileContent, NoteFileDeleteRequest, NoteFileDeleteResult,
    NoteFileEncoding, NoteFileGetRequest, NoteFileListRequest, NoteFileListResult, NoteFileWriteItem, NoteFileWriteRequest, NoteFileWriteResult, NoteLinkRef,
    NoteListRequest, NotePresenceEvent, NoteRequest, NoteTreeMoveRequest, NoteType, NoteUpdateRequest, NoteVersion, NoteVersionRequest, Preview, Suggestion,
    SuggestionChange, SuggestionEvent,
};

pub use acceptance_ops::EvidenceSource;
pub use base_ops::{ExecutedAgentCellOutcome, PreparedAgentCellTask, PreparedAgentColumnRun};
pub use collab_ops::commit_meta_for_maker;

use crate::acceptance::acceptance_progress_of_files;
use crate::annotation::{extract_annotation_links, extract_media_doc_annotations};
use crate::base::extract_base_links;
use crate::collab::{CollabDoc, CommitMeta, encode_frontiers};
use crate::doc::project_doc_view;
use crate::host::NoteHost;
use crate::links::{dedup_links, extract_markdown_links};
use crate::storage::NoteStorage;
use crate::store_types::{NewNote, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion, VersionRow};
use crate::unfurl::Unfurler;
use crate::{extract_note_preview, parse_manifest, starter, type_spec, validate_deletable_path, validate_note_path};
use collab_ops::{
    BatchKey, OriginWriteBatcher, PresenceRoom, export_doc_snapshot, guess_mime, ingest_files_into_doc, sha256_hex_bytes, sync_manifest_title_raw,
    upsert_file_for_write,
};

pub const NOTE_USER_ORIGIN: &str = "user";

pub fn is_user_actor(actor: &str) -> bool {
    actor == NOTE_USER_ORIGIN || vibevalley_protocol::ParticipantId::parse(actor).is_some_and(|p| p.is_human())
}

const TITLE_MAX: usize = 200;
const LIST_LIMIT: i64 = 500;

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
    changes: broadcast::Sender<(String, NoteEvent)>,
    suggestion_events: broadcast::Sender<(String, SuggestionEvent)>,
    presence_events: broadcast::Sender<(String, NotePresenceEvent)>,
    presence_rooms: Mutex<HashMap<String, Arc<PresenceRoom>>>,
    write_batcher: OriginWriteBatcher,
    doc_locks: vibevalley_kit::sync::KeyLock<String>,
}

impl NoteManager {
    pub fn open(host: Arc<dyn NoteHost>, storage: Arc<NoteStorage>) -> Arc<Self> {
        let embed = Arc::new(Unfurler::new(host.clock(), host.download(), true));
        let (changes, _) = broadcast::channel(512);
        let (suggestion_events, _) = broadcast::channel(512);
        let (presence_events, _) = broadcast::channel(512);
        Arc::new_cyclic(|me| Self {
            me: me.clone(),
            host,
            storage,
            embed,
            changes,
            suggestion_events,
            presence_events,
            presence_rooms: Mutex::new(HashMap::new()),
            write_batcher: OriginWriteBatcher::default(),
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

    pub(super) async fn row_async(&self, id: &str) -> Result<NoteRow, ApiError> {
        self.host
            .get_note_async(id)
            .await?
            .ok_or_else(|| missing(t("server.note.missing", &[("id", id.into())]), LookIn::Note))
    }

    /// Resolves `(row, snapshot_storage_id)` for HTML export after flushing pending batch writes.
    pub async fn resolve_export_source_async(&self, id: &str, version: Option<i64>) -> Result<(NoteRow, Option<String>), ApiError> {
        if version.is_none() {
            self.flush_pending_writes_async(id).await;
        }
        let row = self.row_async(id).await?;
        let storage_id = match version {
            Some(ver) => {
                let v = self.host.get_version_async(&row.id, ver).await?.ok_or_else(|| {
                    ApiError::new(
                        BizCode::NoteNotFound,
                        t(
                            "server.note.noVersion",
                            &[("title", row.title.as_str().into()), ("version", ver.into()), ("latest", row.version.into())],
                        ),
                    )
                })?;
                Some(v.storage_id)
            }
            None => None,
        };
        Ok((row, storage_id))
    }

    pub(super) fn actor_name(&self, by_id: &str) -> String {
        if is_user_actor(by_id) {
            return t("server.channel.name.user", &[]);
        }
        by_id.to_string()
    }

    async fn issue_id_for_ref_async(&self, issue_ref: &str) -> Result<String, ApiError> {
        let trimmed = issue_ref.trim();
        if let Some(found) = self.host.resolve_issue_ref_async(trimmed).await? {
            return Ok(found);
        }
        Err(missing(t("server.issue.notFound", &[("id", trimmed.into())]), LookIn::Issue))
    }

    fn check_title(&self, title: &str) -> Result<String, ApiError> {
        let t_str = title.trim();
        if t_str.is_empty() {
            return Err(refused(t("server.note.noTitle", &[])));
        }
        if t_str.chars().count() > TITLE_MAX {
            return Err(refused(t("server.note.longTitle", &[("max", (TITLE_MAX as i64).into())])));
        }
        Ok(t_str.to_string())
    }

    pub(super) fn extract_note_parsed_links(note_id: &str, title: &str, ty: NoteType, files: &BTreeMap<String, Vec<u8>>) -> Vec<NoteLinkRef> {
        match ty {
            NoteType::Doc => project_doc_view(note_id, title, files).extracted_links,
            NoteType::Base => {
                let mut acc = extract_base_links(files);
                for (path, bytes) in files {
                    if path != "structure/base.json"
                        && path.starts_with("structure/")
                        && (path.ends_with(".md") || path.ends_with(".txt") || path.ends_with(".json"))
                        && let Ok(text) = std::str::from_utf8(bytes)
                    {
                        acc.extend(extract_markdown_links(text));
                    }
                }
                dedup_links(acc)
            }
            NoteType::Canvas | NoteType::Media => {
                let mut acc = Vec::new();
                if ty == NoteType::Media
                    && let Some(bytes) = files.get("structure/media.json")
                    && let Ok(text) = std::str::from_utf8(bytes)
                {
                    let anns = extract_media_doc_annotations(text);
                    acc.extend(extract_annotation_links(&anns));
                }
                for (path, bytes) in files {
                    if path.starts_with("structure/")
                        && (path.ends_with(".md") || path.ends_with(".txt") || path.ends_with(".json"))
                        && let Ok(text) = std::str::from_utf8(bytes)
                    {
                        acc.extend(extract_markdown_links(text));
                    }
                }
                dedup_links(acc)
            }
        }
    }

    async fn wire_of_async(&self, row: NoteRow, versions: Vec<VersionRow>) -> Result<Wire, ApiError> {
        let ty = row.note_type;
        let preview = match row.preview {
            Some(mut cached) => {
                if matches!(cached, vibevalley_protocol::NotePreview::Media { .. }) {
                    self.storage.hydrate_preview_async(&row.id, &mut cached).await;
                }
                cached
            }
            None => self.storage.preview_async(&row.id, ty, row.seq).await,
        };
        let cover = self.storage.cover_async(&row.id).await;
        let wire_versions = versions
            .into_iter()
            .map(|v| NoteVersion {
                version: v.version,
                size: v.size,
                note: v.note.unwrap_or_default(),
                by: v.by_id,
                by_name: v.by_name,
                at: v.created_at,
            })
            .collect();
        Ok(Wire {
            id: row.id,
            title: row.title,
            note_type: ty,
            parent_id: row.parent_id,
            sort_order: row.sort_order,
            in_tree: Some(row.in_tree),
            by: row.by_id,
            by_name: row.by_name,
            version: row.version,
            seq: row.seq,
            versions: wire_versions,
            at: row.created_at,
            updated: row.updated_at,
            preview: Some(Box::new(preview)),
            cover: cover.map(Box::new),
        })
    }

    /// Saves, repositions, or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture).
    pub async fn set_cover_async(&self, req: &NoteCoverSetRequest) -> Result<Option<NoteCover>, ApiError> {
        self.flush_pending_writes_async(&req.id).await;
        let _guard = self.note_lock(&req.id).await;
        let row = self.row_async(&req.id).await?;
        let ty = row.note_type;
        let mutation = self.storage.mutate_cover_async(&row.id, ty, &row.title, row.seq, req).await?;

        if mutation.touched_directory {
            let disk_files = self.storage.read_all_raw_async(&row.id, None).await?;
            let (doc, _) = self.load_or_bootstrap_doc_async(&row, &disk_files).await?;
            for m in &mutation.written_files {
                if let Some(bytes) = disk_files.get(&m.path) {
                    upsert_file_for_write(&doc, &m.path, &m.mime, bytes)?;
                }
            }
            for del in &mutation.deleted_files {
                let _ = doc.entry_delete(del);
            }
            let at = self.host.now();
            let meta = CommitMeta {
                author: NOTE_USER_ORIGIN.to_owned(),
                agent: None,
                session_id: None,
                turn: None,
                origin: NOTE_USER_ORIGIN.to_owned(),
                summary: Some(if req.clear == Some(true) {
                    "Clear note cover".to_owned()
                } else {
                    "Set note cover".to_owned()
                }),
                at,
            };
            let frontiers = doc.commit(&meta).internal_ctx("collab commit")?;
            let frontiers_b64 = encode_frontiers(&frontiers);
            let doc_bytes = export_doc_snapshot(&doc)?;
            let new_seq = row.seq + 1;
            let written_paths: Vec<String> = mutation.written_files.iter().map(|m| m.path.clone()).collect();
            let deleted_paths = mutation.deleted_files.clone();
            let updated_preview = extract_note_preview(ty, &disk_files);

            self.host
                .commit_note_edit_async(NoteCommitInput {
                    note_id: row.id.clone(),
                    note_type: ty,
                    new_seq,
                    new_title: None,
                    doc_snapshot: doc_bytes,
                    actor: NOTE_USER_ORIGIN.to_owned(),
                    record_human_touched: false,
                    frontiers: Some(frontiers_b64.clone()),
                    written_paths,
                    deleted_paths,
                    parsed_links: None,
                    preview: Some(updated_preview),
                    acceptance: None,
                    accepted_suggestion: None,
                    at,
                })
                .await?;

            self.emit_change(
                &row.id,
                NoteEvent::Files {
                    seq: new_seq,
                    files: mutation.written_files,
                    deleted: mutation.deleted_files,
                    origin: Some(NOTE_USER_ORIGIN.into()),
                    frontiers: Some(frontiers_b64),
                },
            );
        }
        self.host.mark_dirty(SliceMask::COLLAB);
        Ok(mutation.cover)
    }

    pub async fn import_asset_async(&self, req: &NoteAssetImportRequest) -> Result<NoteAssetImportResult, ApiError> {
        asset_import::import_asset_async(self, req).await
    }

    pub async fn unfurl_embed_async(&self, req: &NoteEmbedUnfurlRequest) -> Result<EmbedMeta, ApiError> {
        self.embed.unfurl_async(&req.url).await
    }

    pub async fn list_async(&self, req: &NoteListRequest) -> Result<Vec<Wire>, ApiError> {
        let type_filter = req.note_type;
        let filter = if let Some(ch) = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            NoteListFilter::InChannel {
                channel: ch.to_owned(),
                note_type: type_filter,
            }
        } else if let Some(iss) = req.issue.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            let issue_id = self.issue_id_for_ref_async(iss).await?;
            NoteListFilter::ForIssue {
                issue_id,
                note_type: type_filter,
            }
        } else if let Some(pid) = req.parent_id.as_deref().map(str::trim) {
            NoteListFilter::Children {
                parent_id: (!pid.is_empty()).then(|| pid.to_owned()),
                note_type: type_filter,
            }
        } else {
            NoteListFilter::All {
                note_type: type_filter,
                limit: LIST_LIMIT,
            }
        };
        let rows = self.host.list_notes_async(filter).await?;
        let note_ids: Vec<String> = rows.iter().map(|r| r.id.clone()).collect();
        let mut versions_map = self.host.versions_by_note_ids_async(&note_ids).await?;
        stream::iter(rows.into_iter().map(|row| {
            let versions = versions_map.remove(&row.id).unwrap_or_default();
            self.wire_of_async(row, versions)
        }))
        .buffered(16)
        .collect::<Vec<_>>()
        .await
        .into_iter()
        .collect()
    }

    pub async fn get_async(&self, id: &str) -> Result<Wire, ApiError> {
        let row = self.row_async(id).await?;
        let versions = self.host.list_versions_async(&row.id).await?;
        self.wire_of_async(row, versions).await
    }

    pub async fn content_async(&self, id: &str, version: Option<i64>) -> Result<NoteContent, ApiError> {
        if version.is_none() {
            self.flush_pending_writes_async(id).await;
        }
        let row = self.row_async(id).await?;
        let ty = row.note_type;
        let spec = type_spec(ty);
        let (target_version, storage_id) = match version {
            Some(ver) => {
                let v = self.host.get_version_async(&row.id, ver).await?.ok_or_else(|| {
                    ApiError::new(
                        BizCode::NoteNotFound,
                        t(
                            "server.note.noVersion",
                            &[("title", row.title.as_str().into()), ("version", ver.into()), ("latest", row.version.into())],
                        ),
                    )
                })?;
                (v.version, Some(v.storage_id))
            }
            None => (row.version, None),
        };
        let file = self
            .storage
            .read_file_async(&row.id, &row.title, spec.entry_path, storage_id.as_deref())
            .await?;
        Ok(NoteContent {
            version: target_version,
            content: file.content,
        })
    }

    pub async fn create_async(&self, maker: &Maker, req: &NoteRequest) -> Result<Wire, ApiError> {
        let title = self.check_title(&req.title)?;
        let ty = req.note_type;

        let parent_id = match req.parent_id.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            Some(pid) => {
                let _ = self.row_async(pid).await?;
                Some(pid.to_owned())
            }
            None => None,
        };
        let sort_order = req.sort_order.unwrap_or(0);

        let mut initial_files = req.files.clone().unwrap_or_default();
        let seeded = req.markdown.as_deref().map(|md| starter::markdown_entry_content(ty, &title, md));
        if let Some(content) = req.content.as_ref().or(seeded.as_ref()) {
            let entry = type_spec(ty).entry_path;
            if !initial_files.iter().any(|f| f.path == entry) {
                initial_files.push(NoteFileWriteItem {
                    path: entry.to_string(),
                    content: content.clone(),
                    encoding: Some(NoteFileEncoding::Utf8),
                    mime: Some(guess_mime(entry, content.as_bytes())),
                    expected_hash: None,
                });
            }
        }

        let channel_id = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(str::to_string);
        let issue_id = match req.issue.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            Some(iss) => Some(self.issue_id_for_ref_async(iss).await?),
            None => None,
        };
        let in_tree = req.in_tree.unwrap_or(true);

        let id = new_id("note");
        let (metas, raw_files) = self.storage.init_directory_async(&id, ty, &title, None, &initial_files).await?;
        if !in_tree {
            self.storage.set_manifest_in_tree_async(&id, ty, &title, Some(false)).await?;
        }
        let (storage_id, size) = self.storage.snapshot_version_async(&id).await?;

        let at = self.host.now();
        let meta = commit_meta_for_maker(maker, req.note.clone().or_else(|| Some(format!("Create {title}"))), at);
        let doc = CollabDoc::new();
        ingest_files_into_doc(&doc, &raw_files, &HashSet::new())?;
        let frontiers = doc.commit(&meta).internal_ctx("collab commit")?;
        let frontiers_b64 = encode_frontiers(&frontiers);
        let doc_bytes = export_doc_snapshot(&doc)?;

        let preview = extract_note_preview(ty, &raw_files);
        let by_name = self.actor_name(&maker.by);
        let note = req.note.clone().filter(|s| !s.is_empty());
        let paths: Vec<String> = metas.iter().map(|m| m.path.clone()).collect();
        let new_row = NewNote {
            id: id.clone(),
            title: title.clone(),
            note_type: ty,
            parent_id,
            sort_order,
            in_tree,
            preview: Some(preview),
            by_id: maker.by.clone(),
            by_name: by_name.clone(),
            version: 1,
            created_at: at,
        };
        let new_ver = NewVersion {
            note_id: id.clone(),
            version: 1,
            storage_id,
            size,
            note,
            by_id: maker.by.clone(),
            by_name,
            created_at: at,
        };

        let parsed_links = Self::extract_note_parsed_links(&id, &title, ty, &raw_files);
        if let Err(err) = self
            .host
            .create_note_async(NoteCreateCommit {
                note: new_row,
                version: new_ver,
                doc_snapshot: doc_bytes,
                issue_id,
                channel_id,
                actor: meta.author,
                frontiers: Some(frontiers_b64),
                paths,
                parsed_links,
                sync_preview: None,
                at,
            })
            .await
        {
            let _ = self.storage.delete_directory_async(&id).await;
            return Err(err);
        }

        if ty == NoteType::Base {
            self.ensure_base_row_pages_async(maker, &id, &title).await?;
        }

        self.get_async(&id).await
    }

    pub async fn version_async(&self, maker: &Maker, req: &NoteVersionRequest) -> Result<Wire, ApiError> {
        let meta = commit_meta_for_maker(maker, req.note.clone(), self.host.now());
        self.version_with_meta_async(maker, req, &meta).await
    }

    pub async fn version_with_meta_async(&self, maker: &Maker, req: &NoteVersionRequest, meta: &CommitMeta) -> Result<Wire, ApiError> {
        self.flush_pending_writes_async(&req.id).await;
        let row = self.row_async(&req.id).await?;
        let ty = row.note_type;
        if let Some(content) = &req.content {
            let entry = type_spec(ty).entry_path;
            let write_req = NoteFileWriteRequest {
                id: row.id.clone(),
                files: vec![NoteFileWriteItem {
                    path: entry.to_string(),
                    content: content.clone(),
                    encoding: Some(NoteFileEncoding::Utf8),
                    mime: Some(guess_mime(entry, content.as_bytes())),
                    expected_hash: None,
                }],
                origin: Some(meta.origin.clone()),
                summary: req.note.clone(),
                announce: Some(false),
            };
            self.write_files_with_meta_async(maker, &write_req, meta).await?;
        }

        let _guard = self.note_lock(&req.id).await;
        let fresh = self.row_async(&req.id).await?;
        let next_ver = fresh.version + 1;
        let (storage_id, size) = self.storage.snapshot_version_async(&fresh.id).await?;
        let at = self.host.now();
        let by_name = self.actor_name(&maker.by);
        let note = req.note.clone().filter(|s| !s.is_empty());
        self.host
            .add_note_version_async(NewVersion {
                note_id: fresh.id.clone(),
                version: next_ver,
                storage_id,
                size,
                note,
                by_id: maker.by.clone(),
                by_name,
                created_at: at,
            })
            .await?;

        self.get_async(&fresh.id).await
    }

    pub async fn update_async(&self, req: &NoteUpdateRequest) -> Result<Wire, ApiError> {
        self.flush_pending_writes_async(&req.id).await;
        let _guard = self.note_lock(&req.id).await;

        let row = self.row_async(&req.id).await?;
        let ty = row.note_type;
        let at = self.host.now();

        let new_title = match &req.title {
            Some(t) => Some(self.check_title(t)?),
            None => None,
        };
        let explicit_issue = match req.issue.as_deref().map(str::trim) {
            Some("") => Some(None),
            Some(iss) => Some(Some(self.issue_id_for_ref_async(iss).await?)),
            None => None,
        };
        let touch_tree = req.parent_id.is_some() || req.sort_order.is_some();
        let next_parent: Option<String> = match req.parent_id.as_deref().map(str::trim) {
            Some("") => None,
            Some(pid) => Some(pid.to_owned()),
            None => row.parent_id.clone(),
        };
        let next_sort = req.sort_order.unwrap_or(row.sort_order);

        let target_title = new_title.as_deref().unwrap_or(&row.title);
        if new_title.is_some() {
            self.storage.sync_manifest_title_async(&row.id, ty, target_title).await?;
        }
        if let Some(in_tree) = req.in_tree {
            self.storage.set_manifest_in_tree_async(&row.id, ty, target_title, Some(in_tree)).await?;
        }

        self.host
            .update_note_meta_async(NoteMetaUpdate {
                note_id: row.id.clone(),
                new_title: new_title.clone(),
                in_tree: req.in_tree,
                tree_order: touch_tree.then(|| (next_parent.clone(), next_sort)),
                explicit_issue,
                at,
            })
            .await?;

        if new_title.is_some() || req.in_tree.is_some() {
            if let Some(ref updated_t) = new_title
                && ty == NoteType::Doc
                && let Some(ref pid) = next_parent
            {
                self.sync_row_page_title_to_parent_base_async(&row.id, pid, updated_t).await;
            }
            let meta = self.storage.list_files_async(&row.id, Some("manifest.json")).await?;
            let seq = self.row_async(&row.id).await?.seq;
            self.emit_change(
                &row.id,
                NoteEvent::Files {
                    seq,
                    files: meta,
                    deleted: vec![],
                    origin: Some(NOTE_USER_ORIGIN.into()),
                    frontiers: None,
                },
            );
        }
        self.get_async(&row.id).await
    }

    pub async fn move_tree_async(&self, req: &NoteTreeMoveRequest) -> Result<Wire, ApiError> {
        let row = self.row_async(&req.id).await?;
        let at = self.host.now();
        let parent_id = req.parent_id.clone().map(|s| s.trim().to_owned()).filter(|s| !s.is_empty());
        self.host
            .update_note_meta_async(NoteMetaUpdate {
                note_id: row.id,
                new_title: None,
                in_tree: None,
                tree_order: Some((parent_id, req.sort_order)),
                explicit_issue: None,
                at,
            })
            .await?;
        self.get_async(&req.id).await
    }

    pub async fn list_links_async(&self, req: &EntityLinkListRequest) -> Result<EntityLinkListResult, ApiError> {
        let mut normalized = req.clone();
        normalized.entity_id = req.entity_id.trim().to_owned();
        if matches!(normalized.entity_kind, EntityKind::Issue)
            && normalized.entity_id.starts_with('#')
            && let Ok(resolved) = self.issue_id_for_ref_async(&normalized.entity_id).await
        {
            normalized.entity_id = resolved;
        }
        self.host.list_entity_links_async(&normalized).await
    }

    pub async fn remove_async(&self, id: &str) -> Result<(), ApiError> {
        self.flush_pending_writes_async(id).await;
        let _guard = self.note_lock(id).await;
        let _ = self.row_async(id).await?;
        self.host.delete_note_async(id).await?;
        self.storage.delete_directory_async(id).await?;
        self.presence_rooms.lock().remove(id);
        Ok(())
    }

    pub async fn preview_remove_async(&self, id: &str) -> Result<Preview, ApiError> {
        let row = self.row_async(id).await?;
        let versions = self.host.list_versions_async(&row.id).await?;
        let n = versions.len();
        let does = vec![t("server.note.preview.remove", &[("title", row.title.as_str().into()), ("n", n.into())])];
        Ok(Preview { does })
    }

    pub async fn list_files_async(&self, req: &NoteFileListRequest) -> Result<NoteFileListResult, ApiError> {
        self.flush_pending_writes_async(&req.id).await;
        let row = self.row_async(&req.id).await?;
        let files = self.storage.list_files_async(&row.id, req.prefix.as_deref()).await?;
        Ok(NoteFileListResult {
            note_id: row.id,
            seq: row.seq,
            files,
        })
    }

    pub async fn get_file_async(&self, req: &NoteFileGetRequest) -> Result<NoteFileContent, ApiError> {
        if req.version.is_none() {
            self.flush_pending_writes_async(&req.id).await;
        }
        let row = self.row_async(&req.id).await?;
        let storage_id = match req.version {
            Some(ver) => {
                let v = self.host.get_version_async(&row.id, ver).await?.ok_or_else(|| {
                    ApiError::new(
                        BizCode::NoteNotFound,
                        t(
                            "server.note.noVersion",
                            &[("title", row.title.as_str().into()), ("version", ver.into()), ("latest", row.version.into())],
                        ),
                    )
                })?;
                Some(v.storage_id)
            }
            None => None,
        };
        self.storage.read_file_async(&row.id, &row.title, &req.path, storage_id.as_deref()).await
    }

    pub async fn write_files_with_meta_async(&self, maker: &Maker, req: &NoteFileWriteRequest, meta: &CommitMeta) -> Result<NoteFileWriteResult, ApiError> {
        if req.files.is_empty() {
            return Err(refused("No files supplied"));
        }

        let mut normalized_items = Vec::with_capacity(req.files.len());
        for item in &req.files {
            validate_note_path(&item.path).map_err(refused)?;
            let mut normalized = item.clone();
            normalized.path = item.path.trim().to_string();
            normalized_items.push(normalized);
        }

        let mut effective_meta = meta.clone();
        apply_origin_override(&mut effective_meta, req.origin.as_deref());
        if req.summary.is_some() {
            effective_meta.summary = req.summary.clone();
        }

        let batchable = req.files.iter().all(|f| f.expected_hash.is_none()) && !req.announce.unwrap_or(false);
        let window = self.write_batcher.window();
        let key = BatchKey {
            note_id: req.id.clone(),
            origin: effective_meta.origin.clone(),
        };

        if batchable
            && !window.is_zero()
            && let Some(this) = self.me.upgrade()
        {
            let (rx, is_new, hit_cap) = self.write_batcher.enqueue(key.clone(), maker.clone(), effective_meta, normalized_items);
            if hit_cap {
                this.flush_batch_bucket_async(&key).await;
            } else if is_new {
                this.spawn_batch_flush_timer(key, window);
            }
            return rx
                .await
                .unwrap_or_else(|_| Err(ApiError::new(BizCode::ServiceUnavailable, "note batch cancelled")));
        }

        self.flush_batch_bucket_async(&key).await;
        let normalized_req = NoteFileWriteRequest {
            id: req.id.clone(),
            files: normalized_items,
            origin: Some(effective_meta.origin.clone()),
            summary: effective_meta.summary.clone(),
            announce: req.announce,
        };
        self.execute_write_files_now_async(maker, &normalized_req, &effective_meta).await
    }

    pub(super) async fn execute_write_files_now_async(
        &self,
        maker: &Maker,
        req: &NoteFileWriteRequest,
        meta: &CommitMeta,
    ) -> Result<NoteFileWriteResult, ApiError> {
        let _guard = self.note_lock(&req.id).await;

        let row = self.row_async(&req.id).await?;
        let ty = row.note_type;
        if req.files.is_empty() {
            return Err(refused("No files supplied"));
        }

        let mut normalized_items = Vec::with_capacity(req.files.len());
        for item in &req.files {
            validate_note_path(&item.path).map_err(refused)?;
            let mut normalized = item.clone();
            normalized.path = item.path.trim().to_string();
            normalized_items.push(normalized);
        }

        let disk_files = self.storage.read_all_raw_async(&row.id, None).await?;
        let human_touched = self.human_touched_paths_async(&row.id).await?;
        let (doc, _) = self.load_or_bootstrap_doc_async(&row, &disk_files).await?;
        let at = self.host.now();

        let is_agent = !is_user_actor(&maker.by) && !req.origin.as_deref().is_some_and(is_user_actor);
        let mut direct_items = Vec::new();
        let mut diverted_suggestions = Vec::new();

        for item in normalized_items {
            if is_agent && human_touched.contains(&item.path) && item.encoding != Some(NoteFileEncoding::Base64) {
                let current_hash = disk_files.get(&item.path).map(|b| sha256_hex_bytes(b));
                let sug = Suggestion {
                    id: new_id("sug"),
                    note_id: row.id.clone(),
                    path: item.path.clone(),
                    author: maker.by.clone(),
                    base_rev: row.seq,
                    base_hash: current_hash,
                    change: SuggestionChange {
                        content: Some(item.content.clone()),
                        patch: None,
                        target: None,
                        delete: None,
                        summary: req.summary.clone().or_else(|| meta.summary.clone()),
                    },
                    status: vibevalley_protocol::SuggestionStatus::Open,
                    created_at: at,
                    resolved_at: None,
                    resolved_by: None,
                    cursor_start: None,
                    cursor_end: None,
                    start_offset: None,
                    end_offset: None,
                };
                self.host
                    .add_suggestion_async(&StoredSuggestion {
                        wire: sug.clone(),
                        origin: Some(meta.origin.clone()),
                    })
                    .await?;
                diverted_suggestions.push(sug);
            } else {
                direct_items.push(item);
            }
        }

        if !diverted_suggestions.is_empty() {
            let all = self.host.stored_suggestions_async(&row.id, 1000).await?.into_iter().map(|s| s.wire).collect();
            self.emit_suggestions(&row.id, all);
        }

        if direct_items.is_empty() {
            return Ok(NoteFileWriteResult {
                note_id: row.id,
                seq: row.seq,
                files: vec![],
                frontiers: None,
                suggestions: if diverted_suggestions.is_empty() { None } else { Some(diverted_suggestions) },
            });
        }

        for item in &mut direct_items {
            if item.path == "structure/base.json" && item.encoding != Some(NoteFileEncoding::Base64) {
                let settled = self
                    .settle_acceptance_file_async(maker, &row.id, ty, &disk_files, Some(item.content.as_bytes()))
                    .await?;
                if let Some(settled) = settled {
                    item.content = settled;
                }
            }
        }
        let written_metas = self.storage.write_files_async(&row.id, ty, &row.title, &direct_items).await?;

        let fresh_disk = self.storage.read_all_raw_async(&row.id, None).await?;
        for m in &written_metas {
            if let Some(bytes) = fresh_disk.get(&m.path) {
                upsert_file_for_write(&doc, &m.path, &m.mime, bytes)?;
            }
        }

        let mut effective_meta = meta.clone();
        apply_origin_override(&mut effective_meta, req.origin.as_deref());
        if req.summary.is_some() {
            effective_meta.summary = req.summary.clone();
        }
        let frontiers = doc.commit(&effective_meta).internal_ctx("collab commit")?;
        let frontiers_b64 = encode_frontiers(&frontiers);
        let doc_bytes = export_doc_snapshot(&doc)?;
        let new_seq = row.seq + 1;
        let written_paths: Vec<String> = written_metas.iter().map(|m| m.path.clone()).collect();

        let mut updated_title = row.title.clone();
        if written_paths.iter().any(|p| p == "manifest.json")
            && let Some(m_bytes) = fresh_disk.get("manifest.json")
            && let Ok(m_str) = std::str::from_utf8(m_bytes)
            && let Ok(manifest) = parse_manifest(m_str)
            && !manifest.title.trim().is_empty()
        {
            updated_title = manifest.title.trim().to_string();
        }

        let parsed_links = Self::extract_note_parsed_links(&row.id, &updated_title, ty, &fresh_disk);
        let preview = extract_note_preview(ty, &fresh_disk);
        let acceptance = acceptance_progress_of_files(ty, &fresh_disk);
        let dirty_issue = self
            .host
            .commit_note_edit_async(NoteCommitInput {
                note_id: row.id.clone(),
                note_type: ty,
                new_seq,
                new_title: (updated_title != row.title).then_some(updated_title),
                doc_snapshot: doc_bytes,
                actor: effective_meta.author.clone(),
                record_human_touched: is_user_actor(&effective_meta.author),
                frontiers: Some(frontiers_b64.clone()),
                written_paths,
                deleted_paths: Vec::new(),
                parsed_links: Some(parsed_links),
                preview: Some(preview),
                acceptance,
                accepted_suggestion: None,
                at,
            })
            .await?;
        if dirty_issue {
            self.host.mark_dirty(SliceMask::BOARD | SliceMask::INBOX);
        }

        self.emit_change(
            &row.id,
            NoteEvent::Files {
                seq: new_seq,
                files: written_metas.clone(),
                deleted: vec![],
                origin: Some(effective_meta.origin),
                frontiers: Some(frontiers_b64.clone()),
            },
        );

        Ok(NoteFileWriteResult {
            note_id: row.id,
            seq: new_seq,
            files: written_metas,
            frontiers: Some(frontiers_b64),
            suggestions: if diverted_suggestions.is_empty() { None } else { Some(diverted_suggestions) },
        })
    }

    pub async fn delete_file_with_meta_async(&self, maker: &Maker, req: &NoteFileDeleteRequest, meta: &CommitMeta) -> Result<NoteFileDeleteResult, ApiError> {
        self.flush_pending_writes_async(&req.id).await;
        let _guard = self.note_lock(&req.id).await;

        let row = self.row_async(&req.id).await?;
        let ty = row.note_type;
        validate_deletable_path(&req.path).map_err(refused)?;
        let path = req.path.trim().to_string();
        let disk_files = self.storage.read_all_raw_async(&row.id, None).await?;
        let (doc, _) = self.load_or_bootstrap_doc_async(&row, &disk_files).await?;
        if path == "structure/base.json" {
            self.settle_acceptance_file_async(maker, &row.id, ty, &disk_files, None).await?;
        }

        self.storage.delete_file_async(&row.id, ty, &row.title, &path).await?;
        let _ = doc.entry_delete(&path);
        let mut effective_meta = meta.clone();
        apply_origin_override(&mut effective_meta, req.origin.as_deref());
        if req.summary.is_some() {
            effective_meta.summary = req.summary.clone();
        }
        let frontiers = doc.commit(&effective_meta).internal_ctx("collab commit")?;
        let frontiers_b64 = encode_frontiers(&frontiers);
        let doc_bytes = export_doc_snapshot(&doc)?;
        let new_seq = row.seq + 1;
        let at = self.host.now();

        let fresh_disk = self.storage.read_all_raw_async(&row.id, None).await?;
        let parsed_links = Self::extract_note_parsed_links(&row.id, &row.title, ty, &fresh_disk);
        let preview = extract_note_preview(ty, &fresh_disk);
        let acceptance = acceptance_progress_of_files(ty, &fresh_disk);
        let dirty_issue = self
            .host
            .commit_note_edit_async(NoteCommitInput {
                note_id: row.id.clone(),
                note_type: ty,
                new_seq,
                new_title: None,
                doc_snapshot: doc_bytes,
                actor: effective_meta.author.clone(),
                record_human_touched: false,
                frontiers: Some(frontiers_b64.clone()),
                written_paths: Vec::new(),
                deleted_paths: vec![path.clone()],
                parsed_links: Some(parsed_links),
                preview: Some(preview),
                acceptance,
                accepted_suggestion: None,
                at,
            })
            .await?;
        if dirty_issue {
            self.host.mark_dirty(SliceMask::BOARD | SliceMask::INBOX);
        }

        self.emit_change(
            &row.id,
            NoteEvent::Files {
                seq: new_seq,
                files: vec![],
                deleted: vec![path.clone()],
                origin: Some(effective_meta.origin),
                frontiers: Some(frontiers_b64.clone()),
            },
        );

        Ok(NoteFileDeleteResult {
            note_id: row.id,
            seq: new_seq,
            path,
            frontiers: Some(frontiers_b64),
        })
    }
}

fn apply_origin_override(meta: &mut CommitMeta, raw_origin: Option<&str>) {
    let Some(origin) = raw_origin.map(str::trim).filter(|s| !s.is_empty()) else {
        return;
    };
    meta.origin = origin.to_string();
    if let Some(actor) = origin.strip_prefix("agent:").map(str::trim).filter(|s| !s.is_empty()) {
        meta.author = actor.to_string();
        meta.agent = Some(actor.to_string());
    } else if is_user_actor(origin) {
        meta.author = NOTE_USER_ORIGIN.to_string();
        meta.agent = None;
    }
}
