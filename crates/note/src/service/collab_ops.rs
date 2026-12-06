//! Unified Loro collaborative engine, live presence, suggestions, and time-travel history
//! for directory-backed notes across all 4 `NoteType` primitives.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::Arc;
use std::time::Duration;

use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
use tokio::sync::broadcast;
use v_core::crypt::sha256_hex;
use v_core::queue::Sink;
use vibevalley_core::error::ApiResultExt as _;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ApiError, BizCode, JsNumber, Note as Wire, NoteCollabExportRequest, NoteCollabExportResult, NoteCollabImportRequest, NoteCollabImportResult, NoteEvent,
    NoteFileContent, NoteFileEncoding, NoteFileMeta, NoteFileWriteItem, NoteFileWriteRequest, NoteHistoryCompactRequest, NoteHistoryEntry,
    NoteHistoryForkRequest, NoteHistoryListRequest, NoteHistoryPreviewRequest, NoteHistoryPreviewResult, NoteHistoryRestoreRequest,
    NoteHistoryUndoOriginRequest, NotePresence, NotePresenceEvent, NotePresenceKind, NotePresenceUpdateRequest, NoteSuggestionAcceptInput,
    NoteSuggestionCreateInput, NoteType, Suggestion, SuggestionEvent, SuggestionEventKind, SuggestionStatus, ViewportRect,
};

use super::commit_tx::{NoteTxAction, NoteTxCommit, NoteTxOutcome};
use super::{Maker, NOTE_USER_ORIGIN, NoteManager, encode_manifest_title_if_needed, is_user_actor, new_id, refused};
use crate::collab::{
    CollabDoc, CommitMeta, DocSnapshot, FlushMode, HistoryEntry, PresenceHub, PresenceKind, PresencePayload, PresenceViewport, TextRangeAnchor,
    compute_file_sync_delta, decode_frontiers, decode_version_vector, encode_frontiers, encode_version_vector,
};
use crate::store_types::{NewNote, NewVersion, NoteCreateCommit, StoredSuggestion};
use crate::{apply_json_merge_patch, extract_note_preview, infer_mime, is_text_mime, parse_manifest, serialize_manifest, validate_note_path};

const DEFAULT_PRESENCE_COLORS: [&str; 6] = ["#3b82f6", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6", "#ec4899"];
const PRESENCE_EVICT_INTERVAL: Duration = Duration::from_secs(2);
const ASSET_SENTINEL_PREFIX: &str = "__vvAssetSha256:";
const CHANGE_EVENT_HISTORY_LIMIT: i64 = 256;
const SUGGESTIONS_LIMIT: i64 = 1000;
const DEFAULT_STREAM_BATCH_WINDOW: Duration = Duration::from_millis(25);
const MAX_STREAM_BATCH_ITEMS: usize = 64;

#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub(super) struct BatchKey {
    pub(super) note_id: String,
    pub(super) origin: String,
}

pub(super) struct PendingWriteBatch {
    pub(super) maker: Maker,
    pub(super) meta: CommitMeta,
    pub(super) items: Vec<NoteFileWriteItem>,
    pub(super) waiters: Vec<tokio::sync::oneshot::Sender<Result<NoteFileWriteResult, ApiError>>>,
    op_count: usize,
}

type NoteFileWriteResult = vibevalley_protocol::NoteFileWriteResult;

pub(super) struct OriginWriteBatcher {
    window: v_core::sync::Mutex<Duration>,
    buckets: v_core::sync::Mutex<HashMap<BatchKey, PendingWriteBatch>>,
}

impl Default for OriginWriteBatcher {
    fn default() -> Self {
        Self {
            window: v_core::sync::Mutex::new(DEFAULT_STREAM_BATCH_WINDOW),
            buckets: v_core::sync::Mutex::new(HashMap::new()),
        }
    }
}

impl OriginWriteBatcher {
    pub(super) fn window(&self) -> Duration {
        *self.window.lock()
    }

    pub(super) fn set_window(&self, window: Duration) {
        *self.window.lock() = window;
    }

    pub(super) fn enqueue(
        &self,
        key: BatchKey,
        maker: Maker,
        meta: CommitMeta,
        items: Vec<NoteFileWriteItem>,
    ) -> (tokio::sync::oneshot::Receiver<Result<NoteFileWriteResult, ApiError>>, bool, bool) {
        let (tx, rx) = tokio::sync::oneshot::channel();
        let mut buckets = self.buckets.lock();
        let is_new = !buckets.contains_key(&key);
        let batch = buckets.entry(key).or_insert_with(|| PendingWriteBatch {
            maker: maker.clone(),
            meta: meta.clone(),
            items: Vec::new(),
            waiters: Vec::new(),
            op_count: 0,
        });
        if meta.summary.is_some() {
            batch.meta.summary = meta.summary;
        }
        for item in items {
            if let Some(existing) = batch.items.iter_mut().find(|cur| cur.path == item.path) {
                *existing = item;
            } else {
                batch.items.push(item);
            }
        }
        batch.waiters.push(tx);
        batch.op_count += 1;
        let hit_cap = batch.op_count >= MAX_STREAM_BATCH_ITEMS;
        (rx, is_new, hit_cap)
    }

    pub(super) fn take_bucket(&self, key: &BatchKey) -> Option<PendingWriteBatch> {
        self.buckets.lock().remove(key)
    }

    pub(super) fn take_note_buckets(&self, note_id: &str) -> Vec<(BatchKey, PendingWriteBatch)> {
        let mut buckets = self.buckets.lock();
        let keys: Vec<BatchKey> = buckets.keys().filter(|k| k.note_id == note_id).cloned().collect();
        let mut out = Vec::with_capacity(keys.len());
        for key in keys {
            if let Some(batch) = buckets.remove(&key) {
                out.push((key, batch));
            }
        }
        out
    }

    pub(super) fn take_all_buckets(&self) -> Vec<(BatchKey, PendingWriteBatch)> {
        let mut buckets = self.buckets.lock();
        buckets.drain().collect()
    }
}

type PresenceExtraMap = HashMap<String, (Option<String>, Option<String>)>;

#[derive(Default)]
pub(super) struct PresenceRoom {
    pub(super) hub: PresenceHub,
    pub(super) meta: v_core::sync::Mutex<PresenceExtraMap>,
}

pub(super) fn commit_meta_for_actor(actor: &str, summary: Option<String>, at: i64) -> CommitMeta {
    if is_user_actor(actor) {
        CommitMeta::user(NOTE_USER_ORIGIN, summary, at)
    } else {
        CommitMeta {
            author: actor.to_string(),
            agent: Some(actor.to_string()),
            session_id: None,
            turn: None,
            origin: format!("agent:{actor}"),
            summary,
            at,
        }
    }
}

pub fn commit_meta_for_maker(maker: &Maker, summary: Option<String>, at: i64) -> CommitMeta {
    if is_user_actor(&maker.by) {
        CommitMeta::user(NOTE_USER_ORIGIN, summary, at)
    } else if maker.from != maker.by && !maker.from.is_empty() {
        CommitMeta::session(&maker.by, &maker.by, &maker.from, 1, summary, at)
    } else {
        commit_meta_for_actor(&maker.by, summary, at)
    }
}

fn default_color_for(id: &str) -> String {
    let hash = id.bytes().fold(0usize, |acc, b| acc.wrapping_mul(31).wrapping_add(b as usize));
    DEFAULT_PRESENCE_COLORS[hash % DEFAULT_PRESENCE_COLORS.len()].to_string()
}

v_core::mirror_enum!(
    fn presence_kind_to_core(NotePresenceKind) -> PresenceKind {
        Cursor, Selection, Highlight, Viewport
    }
);

v_core::mirror_enum!(
    fn presence_kind_from_core(PresenceKind) -> NotePresenceKind {
        Cursor, Selection, Highlight, Viewport
    }
    extra {
        PresenceKind::BlockCursor => NotePresenceKind::Cursor,
    }
);

fn presence_to_payload(p: &NotePresence) -> PresencePayload {
    PresencePayload {
        id: p.id.clone(),
        name: p.name.clone(),
        color: p.color.clone().unwrap_or_else(|| default_color_for(&p.id)),
        avatar: p.avatar.clone(),
        kind: presence_kind_to_core(p.kind),
        x: p.x.map(JsNumber::get),
        y: p.y.map(JsNumber::get),
        w: p.w.map(JsNumber::get),
        h: p.h.map(JsNumber::get),
        status: p.status.clone(),
        block_id: p.node_id.clone(),
        offset: p.offset,
        end_offset: p.end_offset,
        selector: p.selector.clone(),
        viewport: p.viewport.as_ref().map(|v| PresenceViewport {
            x: v.x.get(),
            y: v.y.get(),
            w: v.w.get(),
            h: v.h.get(),
            zoom: v.zoom.map(JsNumber::get),
        }),
        updated_at: p.updated_at,
    }
}

fn payload_to_presence(p: &PresencePayload, extra: Option<(Option<String>, Option<String>)>) -> NotePresence {
    let (path, session_id) = extra.unwrap_or((None, None));
    NotePresence {
        id: p.id.clone(),
        name: p.name.clone(),
        color: Some(p.color.clone()),
        avatar: p.avatar.clone(),
        kind: presence_kind_from_core(p.kind),
        x: p.x.map(JsNumber),
        y: p.y.map(JsNumber),
        w: p.w.map(JsNumber),
        h: p.h.map(JsNumber),
        status: p.status.clone(),
        node_id: p.block_id.clone(),
        offset: p.offset,
        end_offset: p.end_offset,
        selector: p.selector.clone(),
        path,
        viewport: p.viewport.as_ref().map(|v| ViewportRect {
            x: JsNumber(v.x),
            y: JsNumber(v.y),
            w: JsNumber(v.w),
            h: JsNumber(v.h),
            zoom: v.zoom.map(JsNumber),
        }),
        session_id,
        updated_at: p.updated_at,
    }
}

fn history_entry_to_wire(e: &HistoryEntry) -> NoteHistoryEntry {
    let meta = e.meta.as_ref();
    NoteHistoryEntry {
        frontiers: encode_frontiers(&e.after_frontiers),
        author: meta.map_or_else(String::new, |m| m.author.clone()),
        agent: meta.and_then(|m| m.agent.clone()),
        session_id: meta.and_then(|m| m.session_id.clone()),
        turn: meta.and_then(|m| m.turn.map(i64::from)),
        origin: meta.map_or_else(String::new, |m| m.origin.clone()),
        summary: meta.and_then(|m| m.summary.clone()),
        at: meta.map_or(e.timestamp * 1000, |m| m.at),
    }
}

pub(super) fn sha256_hex_bytes(bytes: &[u8]) -> String {
    sha256_hex(bytes)
}

pub(super) fn guess_mime(path: &str, bytes: &[u8]) -> String {
    let inferred = infer_mime(path);
    if inferred != "application/octet-stream" {
        return inferred.to_string();
    }
    if std::str::from_utf8(bytes).is_ok() {
        "text/plain; charset=utf-8".to_string()
    } else {
        inferred.to_string()
    }
}

pub(super) fn ingest_files_into_doc(doc: &CollabDoc, files: &BTreeMap<String, Vec<u8>>, existing_paths: &HashSet<String>) -> Result<(), ApiError> {
    for deleted_path in existing_paths {
        if !files.contains_key(deleted_path) {
            let _ = doc.entry_delete(deleted_path);
        }
    }
    for (path, bytes) in files {
        upsert_single_file_in_doc(doc, path, &guess_mime(path, bytes), bytes)?;
    }
    Ok(())
}

pub(super) fn upsert_file_for_write(doc: &CollabDoc, path: &str, mime: &str, bytes: &[u8]) -> Result<(), ApiError> {
    upsert_single_file_in_doc(doc, path, mime, bytes)
}

pub(super) fn upsert_asset_ref(doc: &CollabDoc, path: &str, mime: &str, hash: &str) -> Result<(), ApiError> {
    let sentinel = format!("{ASSET_SENTINEL_PREFIX}{hash}");
    doc.entry_put_text(path, mime, &sentinel).internal_ctx(&format!("collab asset `{path}`"))
}

pub(super) fn write_doc_json_entry_only(doc: &CollabDoc) -> Result<(), ApiError> {
    doc.entry_set_meta("structure/doc.json", "projected", "application/json")
        .internal_ctx("collab entry meta `structure/doc.json`")
}

pub(super) fn write_board_json_entry_only(doc: &CollabDoc) -> Result<(), ApiError> {
    doc.entry_set_meta(crate::canvas::BOARD_FILE_PATH, "projected", "application/json")
        .internal_ctx("collab entry meta `structure/board.json`")
}

fn upsert_single_file_in_doc(doc: &CollabDoc, path: &str, mime: &str, bytes: &[u8]) -> Result<(), ApiError> {
    if (is_text_mime(mime) || !path.starts_with("asset/"))
        && let Ok(text) = std::str::from_utf8(bytes)
    {
        if path == "structure/doc.json"
            && let Ok(parsed_doc) = crate::doc::parse_doc_document(text)
        {
            doc.sync_doc_blocks(&parsed_doc.blocks).internal_ctx("collab sync doc blocks")?;
            doc.entry_set_meta(path, "projected", mime)
                .internal_ctx("collab entry meta `structure/doc.json`")?;
        } else if path == crate::canvas::BOARD_FILE_PATH
            && let Ok(parsed_board) = crate::canvas::parse_board_json(text)
        {
            crate::canvas::sync_canvas_full_into_doc(doc, &parsed_board).internal_ctx("collab sync canvas elements")?;
            doc.entry_set_meta(path, "projected", mime)
                .internal_ctx("collab entry meta `structure/board.json`")?;
        } else {
            doc.entry_put_text(path, mime, text).internal_ctx(&format!("collab entry `{path}`"))?;
        }
    } else {
        let sentinel = format!("{ASSET_SENTINEL_PREFIX}{}", sha256_hex_bytes(bytes));
        doc.entry_put_text(path, mime, &sentinel).internal_ctx(&format!("collab asset `{path}`"))?;
    }
    Ok(())
}

pub(super) fn export_doc_snapshot(doc: &CollabDoc) -> Result<Vec<u8>, ApiError> {
    doc.export_snapshot().internal_ctx("collab export")
}

fn projected_doc_json_from_snapshot(snap: &DocSnapshot) -> Option<String> {
    let blocks = crate::collab::doc::doc_blocks_from_snapshot(snap)?;
    let doc = crate::doc::DocDocument {
        version: crate::doc::DOC_SCHEMA_VERSION,
        blocks,
    };
    crate::doc::serialize_doc_document(&doc).ok()
}

fn projected_canvas_json_from_snapshot(snap: &DocSnapshot) -> Option<String> {
    let board = crate::canvas::project_canvas_from_snapshot(snap)?;
    crate::canvas::encode_board_json(&board).ok()
}

fn snapshot_to_raw_files(snap: &DocSnapshot, disk_fallback: &BTreeMap<String, Vec<u8>>) -> BTreeMap<String, Vec<u8>> {
    let mut out = BTreeMap::new();
    let projected_doc_json = projected_doc_json_from_snapshot(snap);
    let projected_canvas_json = projected_canvas_json_from_snapshot(snap);
    for entry in &snap.store_entries {
        if entry.content.starts_with(ASSET_SENTINEL_PREFIX) {
            if let Some(bytes) = disk_fallback.get(&entry.path) {
                out.insert(entry.path.clone(), bytes.clone());
            }
            continue;
        }
        if entry.path == "structure/doc.json"
            && let Some(ref doc_json) = projected_doc_json
        {
            out.insert(entry.path.clone(), doc_json.as_bytes().to_vec());
            continue;
        }
        if entry.path == crate::canvas::BOARD_FILE_PATH
            && let Some(ref board_json) = projected_canvas_json
        {
            out.insert(entry.path.clone(), board_json.as_bytes().to_vec());
            continue;
        }
        let content = snap.texts.get(&entry.path).map(String::as_str).unwrap_or(entry.content.as_str());
        out.insert(entry.path.clone(), content.as_bytes().to_vec());
    }
    if !out.contains_key("structure/doc.json")
        && let Some(doc_json) = projected_doc_json
    {
        out.insert("structure/doc.json".to_string(), doc_json.into_bytes());
    }
    if !out.contains_key(crate::canvas::BOARD_FILE_PATH)
        && let Some(board_json) = projected_canvas_json
    {
        out.insert(crate::canvas::BOARD_FILE_PATH.to_string(), board_json.into_bytes());
    }
    for (path, text) in &snap.texts {
        if !out.contains_key(path) && path.starts_with("structure/") && validate_note_path(path).is_ok() {
            out.insert(path.clone(), text.as_bytes().to_vec());
        }
    }
    out
}

fn snapshot_to_file_contents(note_id: &str, snap: &DocSnapshot, disk_fallback: &BTreeMap<String, Vec<u8>>, updated_at: i64) -> Vec<NoteFileContent> {
    let mut out = Vec::new();
    let projected_doc_json = projected_doc_json_from_snapshot(snap);
    let projected_canvas_json = projected_canvas_json_from_snapshot(snap);
    for entry in &snap.store_entries {
        if entry.content.starts_with(ASSET_SENTINEL_PREFIX) {
            if let Some(bytes) = disk_fallback.get(&entry.path) {
                out.push(NoteFileContent {
                    note_id: note_id.to_string(),
                    path: entry.path.clone(),
                    mime: entry.mime.clone(),
                    encoding: NoteFileEncoding::Base64,
                    content: BASE64.encode(bytes),
                    size: bytes.len() as i64,
                    hash: sha256_hex_bytes(bytes),
                    updated_at,
                });
            }
            continue;
        }
        let text = if entry.path == "structure/doc.json"
            && let Some(ref doc_json) = projected_doc_json
        {
            doc_json.clone()
        } else if entry.path == crate::canvas::BOARD_FILE_PATH
            && let Some(ref board_json) = projected_canvas_json
        {
            board_json.clone()
        } else {
            snap.texts.get(&entry.path).cloned().unwrap_or_else(|| entry.content.clone())
        };
        let bytes = text.as_bytes();
        out.push(NoteFileContent {
            note_id: note_id.to_string(),
            path: entry.path.clone(),
            mime: entry.mime.clone(),
            encoding: NoteFileEncoding::Utf8,
            size: bytes.len() as i64,
            hash: sha256_hex_bytes(bytes),
            content: text,
            updated_at,
        });
    }
    out
}

impl NoteManager {
    pub(super) fn presence_room(&self, note_id: &str) -> Arc<PresenceRoom> {
        let mut rooms = self.presence_rooms.lock();
        if rooms.len() >= 16 {
            rooms.retain(|id, room| id == note_id || Arc::strong_count(room) > 1 || !room.hub.is_empty());
        }
        rooms.entry(note_id.to_string()).or_insert_with(|| Arc::new(PresenceRoom::default())).clone()
    }

    pub(super) fn emit_change(&self, note_id: &str, event: NoteEvent) {
        let _ = self.changes.send((note_id.to_string(), event));
    }

    pub(super) fn emit_suggestions(&self, note_id: &str, suggestions: Vec<Suggestion>) {
        let _ = self.suggestion_events.send((
            note_id.to_string(),
            SuggestionEvent {
                tag: SuggestionEventKind::Suggestions,
                suggestions,
            },
        ));
    }

    pub(super) fn emit_presence(&self, note_id: &str, event: NotePresenceEvent) {
        let _ = self.presence_events.send((note_id.to_string(), event));
    }

    pub(super) async fn flush_batch_bucket(&self, key: &BatchKey) {
        let Some(batch) = self.write_batcher.take_bucket(key) else {
            return;
        };
        self.run_pending_batch(key.note_id.clone(), batch).await;
    }

    pub async fn flush_pending_writes(&self, note_id: &str) {
        let pending = self.write_batcher.take_note_buckets(note_id);
        for (key, batch) in pending {
            self.run_pending_batch(key.note_id, batch).await;
        }
    }

    pub(super) async fn run_pending_batch(&self, note_id: String, batch: PendingWriteBatch) {
        let req = NoteFileWriteRequest {
            id: note_id,
            files: batch.items,
            origin: Some(batch.meta.origin.clone()),
            summary: batch.meta.summary.clone(),
            announce: Some(false),
        };
        let res = self.execute_write_files_now(&batch.maker, &req, &batch.meta).await;
        for tx in batch.waiters {
            let _ = tx.send(res.clone());
        }
    }

    pub(super) fn spawn_batch_flush_timer(self: &Arc<Self>, key: BatchKey, window: Duration) {
        let this = Arc::clone(self);
        let cancel = self.host.task().token();
        self.host.task().spawn_named("note.collab.batch", async move {
            tokio::select! {
                biased;
                _ = cancel.cancelled() => {},
                _ = v_core::task::sleep(window) => {},
            }
            this.flush_batch_bucket(&key).await;
        });
    }

    pub async fn suggestions(&self, id: &str) -> Result<Vec<Suggestion>, ApiError> {
        let _ = self.row(id).await?;
        let stored = self.host.stored_suggestions(id, SUGGESTIONS_LIMIT).await?;
        Ok(stored.into_iter().map(|s| s.wire).collect())
    }

    pub async fn create_suggestion(&self, actor: &str, req: &NoteSuggestionCreateInput) -> Result<Suggestion, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let _guard = self.note_lock(&req.id).await;

        let row = self.row(&req.id).await?;
        validate_note_path(&req.path).map_err(refused)?;
        let path = req.path.trim().to_string();
        let change = &req.change;
        let has_content = change.content.is_some();
        let has_patch = change.patch.is_some();
        let is_delete = change.delete == Some(true);
        if !has_content && !has_patch && !is_delete {
            return Err(refused(t("server.note.suggestion.empty", &[])));
        }
        if is_delete && (req.start_offset.is_some() || req.end_offset.is_some() || req.cursor_start.is_some() || req.cursor_end.is_some()) {
            return Err(refused(t("server.note.suggestion.deleteConflict", &[])));
        }
        if req.base_rev > row.seq {
            return Err(refused(t(
                "server.note.suggestion.beyond",
                &[("rev", req.base_rev.into()), ("now", row.seq.into())],
            )));
        }

        let disk_files = self.storage.read_all_raw(&row.id, None).await?;
        let current_bytes = disk_files.get(&path);
        let base_hash = req.base_hash.clone().or_else(|| current_bytes.map(|b| sha256_hex_bytes(b)));

        let (cursor_start, cursor_end) = if let (Some(start), Some(end)) = (req.start_offset, req.end_offset) {
            let Some(bytes) = current_bytes else {
                return Err(refused(t(
                    "server.note.file.missing",
                    &[("title", row.title.as_str().into()), ("path", path.as_str().into())],
                )));
            };
            let Ok(text) = std::str::from_utf8(bytes) else {
                return Err(refused("Range suggestions require a UTF-8 text file"));
            };
            let (doc, mut needs_flush) = self.load_or_bootstrap_doc(&row, &disk_files).await?;
            if doc.text_get(&path).is_none() {
                doc.text_update_diff(&path, text)
                    .internal_ctx(&format!("collab seed text anchor `{path}`"))?;
                let seed_meta = commit_meta_for_actor(&row.by_id, Some("Seed suggestion anchor".to_string()), self.host.now());
                doc.commit(&seed_meta).internal_ctx("collab seed anchor commit")?;
                let _ = self.collab_cache.mark_dirty(&row.id, self.host.now());
                needs_flush = true;
            }
            let anchor = doc
                .anchor_text_range(&path, start as usize, end.max(start) as usize)
                .map_err(|e| refused(format!("cannot anchor text range: {e}")))?;
            if needs_flush {
                self.flush_collab_room_locked(&row.id, FlushMode::FullOrCompact).await?;
            }
            (Some(anchor.start_cursor), Some(anchor.end_cursor))
        } else {
            (req.cursor_start.clone(), req.cursor_end.clone())
        };

        let at = self.host.now();
        let suggestion = Suggestion {
            id: new_id("sug"),
            note_id: row.id.clone(),
            path: path.clone(),
            author: actor.to_string(),
            base_rev: req.base_rev,
            base_hash,
            change: req.change.clone(),
            status: SuggestionStatus::Open,
            created_at: at,
            resolved_at: None,
            resolved_by: None,
            cursor_start,
            cursor_end,
            start_offset: req.start_offset,
            end_offset: req.end_offset,
        };
        self.host
            .add_suggestion(&StoredSuggestion {
                wire: suggestion.clone(),
                origin: Some(commit_meta_for_actor(actor, req.change.summary.clone(), at).origin),
            })
            .await?;

        let all = self
            .host
            .stored_suggestions(&row.id, SUGGESTIONS_LIMIT)
            .await?
            .into_iter()
            .map(|s| s.wire)
            .collect();
        self.emit_suggestions(&row.id, all);
        Ok(suggestion)
    }

    pub async fn accept_suggestion(&self, resolver: &str, req: &NoteSuggestionAcceptInput) -> Result<Suggestion, ApiError> {
        let note_id = self
            .commit_note_tx(&req.id, |ctx| async move {
                let ty = ctx.row.note_type;
                let stored = self
                    .host
                    .stored_suggestion(&req.suggestion)
                    .await?
                    .filter(|s| s.wire.note_id == req.id)
                    .ok_or_else(|| refused(t("server.note.suggestion.missing", &[("id", req.suggestion.as_str().into())])))?;

                if stored.wire.status != SuggestionStatus::Open {
                    return Err(refused("Suggestion is already resolved"));
                }

                let sug = &stored.wire;
                validate_note_path(&sug.path).map_err(refused)?;
                let path = sug.path.trim().to_string();
                let meta = commit_meta_for_actor(
                    resolver,
                    sug.change.summary.clone().or_else(|| Some(format!("Accept suggestion {}", sug.id))),
                    ctx.at,
                );

                let mut changed_files_meta = Vec::new();
                let mut deleted_paths = Vec::new();
                let resolver_maker = Maker {
                    from: resolver.to_owned(),
                    by: resolver.to_owned(),
                    run: None,
                };

                let check_base_hash = || -> Result<(), ApiError> {
                    if let (Some(expected), Some(actual_bytes)) = (sug.base_hash.as_deref(), ctx.disk_files.get(&path))
                        && sha256_hex_bytes(actual_bytes) != expected
                    {
                        return Err(ApiError::new(
                            BizCode::NoteRefused,
                            t("server.note.suggestion.staleFile", &[("path", path.as_str().into()), ("hash", expected.into())]),
                        ));
                    }
                    Ok(())
                };

                if sug.change.delete == Some(true) {
                    if path == "structure/base.json" {
                        self.settle_acceptance_file(&resolver_maker, &ctx.row.id, ty, &ctx.disk_files, None).await?;
                    }
                    check_base_hash()?;
                    self.storage.delete_file(&ctx.row.id, ty, &ctx.row.title, &path).await?;
                    let _ = ctx.doc.entry_delete(&path);
                    deleted_paths.push(path.clone());
                } else {
                    let (new_content, mime) =
                        if let (Some(cs), Some(ce), Some(content)) = (sug.cursor_start.as_deref(), sug.cursor_end.as_deref(), sug.change.content.as_deref()) {
                            let anchor = TextRangeAnchor {
                                text_key: path.clone(),
                                start_cursor: cs.to_string(),
                                end_cursor: ce.to_string(),
                            };
                            ctx.doc
                                .apply_anchored_replacement(&anchor, content)
                                .map_err(|e| ApiError::new(BizCode::NoteRefused, format!("apply anchored suggestion: {e}")))?;
                            let updated_text = ctx.doc.text_get(&path).unwrap_or_default();
                            if path == "structure/base.json" {
                                self.settle_acceptance_file(&resolver_maker, &ctx.row.id, ty, &ctx.disk_files, Some(updated_text.as_bytes()))
                                    .await?;
                            }
                            let mime = guess_mime(&path, updated_text.as_bytes());
                            if path == "structure/doc.json"
                                && let Ok(parsed_doc) = crate::doc::parse_doc_document(&updated_text)
                            {
                                ctx.doc.sync_doc_blocks(&parsed_doc.blocks).internal_ctx("collab sync doc blocks")?;
                                ctx.doc
                                    .entry_set_meta(&path, "projected", &mime)
                                    .internal_ctx("collab entry meta `structure/doc.json`")?;
                            } else if path == crate::canvas::BOARD_FILE_PATH
                                && let Ok(parsed_board) = crate::canvas::parse_board_json(&updated_text)
                            {
                                crate::canvas::sync_canvas_full_into_doc(&ctx.doc, &parsed_board)
                                    .internal_ctx("collab sync canvas elements")?;
                                ctx.doc
                                    .entry_set_meta(&path, "projected", &mime)
                                    .internal_ctx("collab entry meta `structure/board.json`")?;
                            } else {
                                ctx.doc
                                    .entry_set_meta(&path, "text", &mime)
                                    .internal_ctx(&format!("collab entry meta `{path}`"))?;
                            }
                            (updated_text, mime)
                        } else {
                            check_base_hash()?;
                            let new_content = if let Some(patch_raw) = sug.change.patch.as_deref() {
                                let current_raw = ctx.disk_files.get(&path).and_then(|bytes| std::str::from_utf8(bytes).ok());
                                apply_json_merge_patch(current_raw, patch_raw).map_err(refused)?
                            } else {
                                sug.change.content.clone().unwrap_or_default()
                            };
                            let new_content = if path == "structure/base.json" {
                                self.settle_acceptance_file(&resolver_maker, &ctx.row.id, ty, &ctx.disk_files, Some(new_content.as_bytes()))
                                    .await?
                                    .unwrap_or(new_content)
                            } else {
                                new_content
                            };
                            let mime = guess_mime(&path, new_content.as_bytes());
                            upsert_single_file_in_doc(&ctx.doc, &path, &mime, new_content.as_bytes())?;
                            (new_content, mime)
                        };
                    let written = self
                        .storage
                        .write_files(
                            &ctx.row.id,
                            ty,
                            &ctx.row.title,
                            &[NoteFileWriteItem {
                                path: path.clone(),
                                content: new_content,
                                encoding: Some(NoteFileEncoding::Utf8),
                                mime: Some(mime),
                                expected_hash: None,
                            }],
                        )
                        .await?;
                    changed_files_meta.extend(written);
                }

                let fresh_disk = self.storage.read_structure_files(&ctx.row.id, None).await?;
                Ok(NoteTxAction::<String, String>::commit(
                    NoteTxCommit::with_commit(ctx.doc, fresh_disk, meta)
                        .written(changed_files_meta)
                        .deleted(deleted_paths)
                        .accepted_suggestion((req.suggestion.clone(), resolver.to_string())),
                    ctx.row.id,
                ))
            })
            .await?
            .into_value();

        self.finish_suggestion_resolution(&note_id, &req.suggestion).await
    }

    async fn finish_suggestion_resolution(&self, note_id: &str, suggestion_id: &str) -> Result<Suggestion, ApiError> {
        let all = self
            .host
            .stored_suggestions(note_id, SUGGESTIONS_LIMIT)
            .await?
            .into_iter()
            .map(|s| s.wire)
            .collect();
        self.emit_suggestions(note_id, all);

        self.host
            .stored_suggestion(suggestion_id)
            .await?
            .map(|s| s.wire)
            .ok_or_else(|| refused(t("server.note.suggestion.missing", &[("id", suggestion_id.into())])))
    }

    pub async fn reject_suggestion(&self, resolver: &str, id: &str, suggestion_id: &str) -> Result<Suggestion, ApiError> {
        let _ = self.row(id).await?;
        let stored = self
            .host
            .stored_suggestion(suggestion_id)
            .await?
            .filter(|s| s.wire.note_id == id)
            .ok_or_else(|| refused(t("server.note.suggestion.missing", &[("id", suggestion_id.into())])))?;
        if stored.wire.status != SuggestionStatus::Open {
            return Err(refused("Suggestion is already resolved"));
        }
        let at = self.host.now();
        self.host.resolve_suggestion(suggestion_id, SuggestionStatus::Rejected, at, resolver).await?;

        self.finish_suggestion_resolution(id, suggestion_id).await
    }

    pub async fn update_presence(&self, req: &NotePresenceUpdateRequest) -> Result<Vec<NotePresence>, ApiError> {
        let _ = self.row(&req.id).await?;
        let room = self.presence_room(&req.id);
        let mut evicted_ids = room.hub.evict_stale(self.host.now());
        if !evicted_ids.is_empty() {
            let mut meta = room.meta.lock();
            for id in &evicted_ids {
                meta.remove(id);
            }
        }
        for id in evicted_ids.drain(..) {
            self.emit_presence(&req.id, NotePresenceEvent::Remove { peer_id: id });
        }

        if let Some(mut presence) = req.presence.clone() {
            if presence.updated_at <= 0 {
                presence.updated_at = self.host.now();
            }
            if presence.color.is_none() {
                presence.color = Some(default_color_for(&presence.id));
            }
            let extra = (presence.path.clone(), presence.session_id.clone());
            room.meta.lock().insert(presence.id.clone(), extra);
            room.hub.upsert(presence_to_payload(&presence)).internal_ctx("presence upsert")?;
            self.emit_presence(&req.id, NotePresenceEvent::Upsert { peer: presence });
        } else if let Some(peer_id) = req.peer_id.as_deref() {
            room.hub.remove(peer_id);
            room.meta.lock().remove(peer_id);
            self.emit_presence(&req.id, NotePresenceEvent::Remove { peer_id: peer_id.to_string() });
        }

        Ok(self.presence_snapshot_of(&room))
    }

    fn presence_snapshot_of(&self, room: &PresenceRoom) -> Vec<NotePresence> {
        let meta = room.meta.lock();
        room.hub
            .snapshot()
            .into_iter()
            .map(|p| {
                let extra = meta.get(&p.id).cloned();
                payload_to_presence(&p, extra)
            })
            .collect()
    }

    pub async fn history_list(&self, req: &NoteHistoryListRequest) -> Result<Vec<NoteHistoryEntry>, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let _guard = self.note_lock(&req.id).await;
        let row = self.row(&req.id).await?;
        let disk_files = self.storage.read_all_raw(&row.id, None).await?;
        let (doc, _) = self.load_or_bootstrap_doc(&row, &disk_files).await?;
        let mut entries: Vec<NoteHistoryEntry> = doc.history().internal_ctx("collab history")?.iter().rev().map(history_entry_to_wire).collect();
        let limit = req.limit.unwrap_or(50).clamp(1, 500) as usize;
        entries.truncate(limit);
        Ok(entries)
    }

    pub async fn history_preview(&self, req: &NoteHistoryPreviewRequest) -> Result<NoteHistoryPreviewResult, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let _guard = self.note_lock(&req.id).await;
        let row = self.row(&req.id).await?;
        let ty = row.note_type;
        let disk_files = self.storage.read_all_raw(&row.id, None).await?;
        let (doc, _) = self.load_or_bootstrap_doc(&row, &disk_files).await?;
        let frontiers = decode_frontiers(&req.frontiers).map_err(|e| refused(format!("invalid frontiers: {e}")))?;
        let snap = doc.checkout_snapshot(&frontiers).internal_ctx("collab preview")?;
        let entry = doc
            .history()
            .internal_ctx("collab history")?
            .into_iter()
            .find(|h| encode_frontiers(&h.after_frontiers) == req.frontiers)
            .map(|h| history_entry_to_wire(&h));
        let files = snapshot_to_file_contents(&row.id, &snap, &disk_files, row.updated_at);
        Ok(NoteHistoryPreviewResult {
            note_id: row.id,
            note_type: ty,
            frontiers: req.frontiers.clone(),
            entry,
            files,
        })
    }

    pub async fn history_restore(&self, maker: &Maker, req: &NoteHistoryRestoreRequest) -> Result<Wire, ApiError> {
        let target = decode_frontiers(&req.frontiers).map_err(|e| refused(format!("invalid frontiers: {e}")))?;
        let note_id = self
            .commit_note_tx(&req.id, |ctx| async move {
                let ty = ctx.row.note_type;
                let meta = commit_meta_for_maker(maker, req.note.clone().or_else(|| Some("Restore snapshot".into())), ctx.at);
                let new_frontiers = ctx.doc.restore_to(&target, &meta).internal_ctx("collab restore")?;
                let snap = ctx.doc.project_snapshot();
                let mut restored_files = snapshot_to_raw_files(&snap, &ctx.disk_files);
                self.settle_acceptance_file(
                    maker,
                    &ctx.row.id,
                    ty,
                    &ctx.disk_files,
                    restored_files.get("structure/base.json").map(Vec::as_slice),
                )
                .await?;

                let mut new_title = ctx.row.title.clone();
                if let Some(manifest_bytes) = restored_files.get("manifest.json")
                    && let Ok(manifest_raw) = std::str::from_utf8(manifest_bytes)
                    && let Ok(manifest) = parse_manifest(manifest_raw)
                {
                    new_title = manifest.title;
                }
                encode_manifest_title_if_needed(&mut restored_files, ty, &new_title)?;
                upsert_single_file_in_doc(
                    &ctx.doc,
                    "manifest.json",
                    "application/json",
                    restored_files.get("manifest.json").map(Vec::as_slice).unwrap_or_default(),
                )?;

                let (files_meta, deleted_paths, _) = self.sync_projected_files(&ctx.row.id, ty, &new_title, &ctx.disk_files, &restored_files).await?;
                Ok(NoteTxAction::<String, String>::commit(
                    NoteTxCommit::already_committed(ctx.doc, restored_files, encode_frontiers(&new_frontiers), meta.author, meta.origin, ctx.at)
                        .title((new_title != ctx.row.title).then_some(new_title))
                        .written(files_meta)
                        .deleted(deleted_paths),
                    ctx.row.id,
                ))
            })
            .await?
            .into_value();
        self.get(&note_id).await
    }

    pub async fn history_fork(&self, maker: &Maker, req: &NoteHistoryForkRequest) -> Result<Wire, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let (row, disk_files, forked) = {
            let _guard = self.note_lock(&req.id).await;
            let row = self.row(&req.id).await?;
            let disk_files = self.storage.read_all_raw(&row.id, None).await?;
            let (doc, _) = self.load_or_bootstrap_doc(&row, &disk_files).await?;
            let target = decode_frontiers(&req.frontiers).map_err(|e| refused(format!("invalid frontiers: {e}")))?;
            let forked = doc.fork_at(&target).internal_ctx("collab fork")?;
            (row, disk_files, forked)
        };
        let ty = row.note_type;

        let snap = forked.project_snapshot();
        let mut forked_files = snapshot_to_raw_files(&snap, &disk_files);
        let new_id = new_id("note");
        let new_title = req
            .title
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(str::to_string)
            .unwrap_or_else(|| format!("{} (fork)", row.title));
        encode_manifest_title_if_needed(&mut forked_files, ty, &new_title)?;
        if let Some(manifest_bytes) = forked_files.get("manifest.json")
            && let Ok(manifest_text) = std::str::from_utf8(manifest_bytes)
        {
            upsert_single_file_in_doc(&forked, "manifest.json", "application/json", manifest_text.as_bytes())?;
        }
        let at = self.host.now();
        let meta = commit_meta_for_maker(maker, Some(format!("Fork from {}", row.id)), at);
        let frontiers = forked.commit(&meta).internal_ctx("collab fork commit")?;
        let frontiers_b64 = encode_frontiers(&frontiers);
        let forked_bytes = export_doc_snapshot(&forked)?;

        let (files_meta, _) = self.storage.materialize_directory(&new_id, ty, &new_title, &forked_files).await?;
        let (storage_id, size) = self.storage.snapshot_version(&new_id).await?;

        let channel_id = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(str::to_string);
        let preview = extract_note_preview(ty, &forked_files);
        let by_name = self.actor_name(&maker.by);
        let paths_list: Vec<String> = files_meta.iter().map(|m| m.path.clone()).collect();
        let new_row = NewNote {
            id: new_id.clone(),
            title: new_title.clone(),
            note_type: ty,
            parent_id: row.parent_id.clone(),
            sort_order: row.sort_order,
            in_tree: row.in_tree,
            preview: Some(preview.clone()),
            by_id: maker.by.clone(),
            by_name: by_name.clone(),
            version: 1,
            created_at: at,
        };
        let ver = NewVersion {
            note_id: new_id.clone(),
            version: 1,
            storage_id,
            size,
            note: Some(format!("Forked from {}", row.title)),
            by_id: maker.by.clone(),
            by_name,
            created_at: at,
        };

        let parsed_links_fork = Self::extract_note_parsed_links(&new_id, &new_title, ty, &forked_files);
        self.host
            .create_note(NoteCreateCommit {
                note: new_row,
                version: ver,
                doc_snapshot: forked_bytes,
                issue_id: None,
                channel_id,
                actor: meta.author,
                frontiers: Some(frontiers_b64),
                paths: paths_list,
                parsed_links: parsed_links_fork,
                sync_preview: Some(preview),
                at,
            })
            .await?;
        self.cache_created_doc(&new_id, forked, at);

        self.get(&new_id).await
    }

    pub async fn history_undo_origin(&self, maker: &Maker, req: &NoteHistoryUndoOriginRequest) -> Result<Wire, ApiError> {
        let note_id = self
            .commit_note_tx(&req.id, |ctx| async move {
                let ty = ctx.row.note_type;
                let undo_meta = CommitMeta::undo(&maker.by, &req.origin, Some(format!("Undo {}", req.origin)), ctx.at);
                let reverted = ctx.doc.selective_undo_origin(&req.origin, &undo_meta).internal_ctx("collab undo origin")?;
                if reverted == 0 {
                    return Ok(NoteTxAction::Skip(ctx.row.id));
                }

                let snap = ctx.doc.project_snapshot();
                let mut updated_files = snapshot_to_raw_files(&snap, &ctx.disk_files);
                self.settle_acceptance_file(
                    maker,
                    &ctx.row.id,
                    ty,
                    &ctx.disk_files,
                    updated_files.get("structure/base.json").map(Vec::as_slice),
                )
                .await?;
                encode_manifest_title_if_needed(&mut updated_files, ty, &ctx.row.title)?;
                let (files_meta, deleted_paths, _) = self
                    .sync_projected_files(&ctx.row.id, ty, &ctx.row.title, &ctx.disk_files, &updated_files)
                    .await?;
                let frontiers_b64 = encode_frontiers(&ctx.doc.frontiers());

                Ok(NoteTxAction::commit(
                    NoteTxCommit::already_committed(ctx.doc, updated_files, frontiers_b64, undo_meta.author, undo_meta.origin, ctx.at)
                        .written(files_meta)
                        .deleted(deleted_paths),
                    ctx.row.id,
                ))
            })
            .await?
            .into_value();
        self.get(&note_id).await
    }

    pub async fn history_compact(&self, req: &NoteHistoryCompactRequest) -> Result<Wire, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let _guard = self.note_lock(&req.id).await;

        let row = self.row(&req.id).await?;
        let disk_files = self.storage.read_all_raw(&row.id, None).await?;
        let (doc, _) = self.load_or_bootstrap_doc(&row, &disk_files).await?;
        let vv = doc.version_vector();
        let compacted = doc.compact_shallow_snapshot().internal_ctx("collab compact")?;
        let at = self.host.now();
        self.host.upsert_collab_snapshot(&row.id, &compacted, at).await?;
        self.collab_cache
            .mark_flushed_and_shrink(&row.id, &vv, &compacted, at)
            .internal_ctx("collab compact shrink")?;
        self.get(&row.id).await
    }

    pub async fn collab_export(&self, req: &NoteCollabExportRequest) -> Result<NoteCollabExportResult, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let _guard = self.note_lock(&req.id).await;

        let row = self.row(&req.id).await?;
        let disk_files = self.storage.read_all_raw(&row.id, None).await?;
        let (doc, bootstrapped) = self.load_or_bootstrap_doc(&row, &disk_files).await?;
        if bootstrapped {
            self.flush_collab_room_locked(&row.id, FlushMode::FullOrCompact).await?;
        }

        let from_vv = match req.version_vector.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            Some(encoded) => Some(decode_version_vector(encoded).map_err(|e| refused(format!("invalid versionVector: {e}")))?),
            None => None,
        };
        let exported = doc.export_sync_since(from_vv.as_ref()).internal_ctx("collab export")?;

        Ok(NoteCollabExportResult {
            note_id: row.id,
            seq: row.seq,
            version_vector: encode_version_vector(&exported.version_vector),
            frontiers: encode_frontiers(&exported.frontiers),
            snapshot: exported.is_snapshot,
            update: BASE64.encode(&exported.bytes),
        })
    }

    pub async fn collab_import(&self, maker: &Maker, req: &NoteCollabImportRequest) -> Result<NoteCollabImportResult, ApiError> {
        let update_bytes = BASE64.decode(req.update.trim()).map_err(|e| refused(format!("invalid base64 update: {e}")))?;
        let client_vv = match req.client_version_vector.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            Some(encoded) => Some(decode_version_vector(encoded).map_err(|e| refused(format!("invalid clientVersionVector: {e}")))?),
            None => None,
        };

        let outcome = self
            .commit_note_tx(&req.id, |ctx| async move {
                let ty = ctx.row.note_type;
                let imported_new_ops = ctx
                    .doc
                    .import_bytes_with_status(&update_bytes)
                    .map_err(|e| refused(format!("invalid collab update: {e}")))?;

                let snap = ctx.doc.project_snapshot();
                let mut merged_files = snapshot_to_raw_files(&snap, &ctx.disk_files);
                self.settle_acceptance_file(
                    maker,
                    &ctx.row.id,
                    ty,
                    &ctx.disk_files,
                    merged_files.get("structure/base.json").map(Vec::as_slice),
                )
                .await?;

                let delta = compute_file_sync_delta(&ctx.disk_files, &merged_files);
                let changed_paths: HashSet<String> = delta.upsert.keys().filter(|p| p.as_str() != "manifest.json").cloned().collect();
                let has_removed = delta.delete.iter().any(|p| p != "manifest.json");

                let frontiers_b64 = encode_frontiers(&ctx.doc.frontiers());
                let version_vector = encode_version_vector(&ctx.doc.version_vector());
                let (server_update, server_snapshot) = match client_vv {
                    Some(ref cvv) => {
                        let sync = ctx.doc.export_sync_since(Some(cvv)).internal_ctx("collab export delta")?;
                        (Some(BASE64.encode(&sync.bytes)), Some(sync.is_snapshot))
                    }
                    None => (None, None),
                };

                if !changed_paths.is_empty() || has_removed {
                    encode_manifest_title_if_needed(&mut merged_files, ty, &ctx.row.title)?;
                    let (changed_metas, materialized_deleted, _) = self
                        .sync_projected_files(&ctx.row.id, ty, &ctx.row.title, &ctx.disk_files, &merged_files)
                        .await?;
                    let changed_metas: Vec<NoteFileMeta> = changed_metas.into_iter().filter(|m| changed_paths.contains(&m.path)).collect();

                    let latest_meta = ctx.doc.latest_commit_meta();
                    let effective_origin = req
                        .origin
                        .as_deref()
                        .map(str::trim)
                        .filter(|s| !s.is_empty())
                        .map(str::to_string)
                        .or_else(|| latest_meta.as_ref().map(|m| m.origin.clone()).filter(|s| !s.is_empty()))
                        .unwrap_or_else(|| commit_meta_for_maker(maker, req.summary.clone(), ctx.at).origin);
                    let effective_actor = latest_meta
                        .as_ref()
                        .map(|m| m.author.clone())
                        .filter(|s| !s.is_empty())
                        .unwrap_or_else(|| maker.by.clone());

                    return Ok(NoteTxAction::commit(
                        NoteTxCommit::already_committed(ctx.doc, merged_files, frontiers_b64, effective_actor, effective_origin, ctx.at)
                            .written(changed_metas)
                            .deleted(materialized_deleted),
                        (ctx.row.id, version_vector, server_update, server_snapshot),
                    ));
                }

                if imported_new_ops || ctx.bootstrapped {
                    let dirty_state = self.collab_cache.mark_dirty(&ctx.row.id, ctx.at);
                    if dirty_state.is_some_and(|s| s.should_flush || s.should_compact) {
                        self.flush_collab_room_locked(&ctx.row.id, FlushMode::FullOrCompact).await?;
                    }
                }

                Ok(NoteTxAction::Skip(NoteCollabImportResult {
                    note_id: ctx.row.id,
                    seq: ctx.row.seq,
                    version_vector,
                    frontiers: frontiers_b64,
                    files: Vec::new(),
                    deleted: Vec::new(),
                    server_update,
                    server_snapshot,
                }))
            })
            .await?;

        match outcome {
            NoteTxOutcome::Committed(edit, (note_id, version_vector, server_update, server_snapshot)) => Ok(NoteCollabImportResult {
                note_id,
                seq: edit.seq,
                version_vector,
                frontiers: edit.frontiers,
                files: edit.files,
                deleted: edit.deleted,
                server_update,
                server_snapshot,
            }),
            NoteTxOutcome::Skipped(result) => Ok(result),
        }
    }

    pub async fn follow_files(&self, id: &str, after: i64, sink: Sink) -> Result<(), ApiError> {
        let row = self.row(id).await?;
        let rx = self.changes.subscribe();

        let mut last_seq = after;
        if row.seq > after {
            let changes = self.host.file_changes_after(&row.id, after, CHANGE_EVENT_HISTORY_LIMIT + 1).await?;
            if changes.len() > CHANGE_EVENT_HISTORY_LIMIT as usize {
                let _ = sink.send(&NoteEvent::Reset {});
                last_seq = row.seq;
            } else {
                let current_metas: HashMap<String, NoteFileMeta> =
                    self.storage.list_files(&row.id, None).await?.into_iter().map(|m| (m.path.clone(), m)).collect();
                for change in changes {
                    let files = change.paths.iter().filter_map(|p| current_metas.get(p).cloned()).collect();
                    let _ = sink.send(&NoteEvent::Files {
                        seq: change.seq,
                        files,
                        deleted: change.deleted,
                        origin: Some(change.actor),
                        frontiers: change.frontiers,
                    });
                    last_seq = last_seq.max(change.seq);
                }
            }
        }

        let note_id = row.id;
        self.host.task().spawn_named("note.follow", async move {
            v_core::broadcast::subscribe("note.follow", rx)
                .cancel(&sink.stop)
                .on_lag_sync(|_| sink.send(&NoteEvent::Reset {}))
                .run_sync(|(id, ev)| {
                    if id == note_id {
                        if let NoteEvent::Files { seq, .. } = &ev {
                            if *seq <= last_seq {
                                return true;
                            }
                            last_seq = *seq;
                        }
                        return sink.send(&ev);
                    }
                    true
                })
                .await;
        });
        Ok(())
    }

    pub async fn follow_suggestions(&self, id: &str, sink: Sink) -> Result<(), ApiError> {
        let initial = self.suggestions(id).await?;
        let _ = sink.send(&SuggestionEvent {
            tag: SuggestionEventKind::Suggestions,
            suggestions: initial,
        });
        let rx = self.suggestion_events.subscribe();
        let note_id = id.to_string();
        self.host.task().spawn_named("note.suggestion.follow", async move {
            v_core::broadcast::subscribe("note.suggestion.follow", rx)
                .cancel(&sink.stop)
                .on_lag_sync(|_| true)
                .run_sync(move |(id, ev)| id != note_id || sink.send(&ev))
                .await;
        });
        Ok(())
    }

    pub async fn follow_presence(&self, id: &str, sink: Sink) -> Result<(), ApiError> {
        let _ = self.row(id).await?;
        let Some(this) = self.me.upgrade() else {
            return Ok(());
        };
        let room = self.presence_room(id);
        let initial = self.presence_snapshot_of(&room);
        let _ = sink.send(&NotePresenceEvent::Snapshot { peers: initial });
        let mut rx = self.presence_events.subscribe();
        let note_id = id.to_string();
        self.host.task().spawn_named("note.presence.follow", async move {
            let mut ticker = v_core::task::Ticker::periodic(PRESENCE_EVICT_INTERVAL);
            loop {
                tokio::select! {
                    biased;
                    _ = sink.stop.cancelled() => return,
                    _ = ticker.tick() => {
                        let evicted = room.hub.evict_stale(this.host.now());
                        if !evicted.is_empty() {
                            room.meta.lock().retain(|k, _| !evicted.contains(k));
                            for peer_id in evicted {
                                if !sink.send(&NotePresenceEvent::Remove { peer_id }) {
                                    return;
                                }
                            }
                        }
                    }
                    msg = rx.recv() => match msg {
                        Ok((id, ev)) => {
                            if id == note_id && !sink.send(&ev) {
                                return;
                            }
                        }
                        Err(broadcast::error::RecvError::Lagged(_)) => {
                            let peers = this.presence_snapshot_of(&room);
                            if !sink.send(&NotePresenceEvent::Snapshot { peers }) {
                                return;
                            }
                        }
                        Err(broadcast::error::RecvError::Closed) => return,
                    }
                }
            }
        });
        Ok(())
    }
}

pub(super) fn sync_manifest_title_raw(manifest_bytes: &[u8], _ty: NoteType, title: &str) -> Result<Vec<u8>, ApiError> {
    let raw = std::str::from_utf8(manifest_bytes).map_err(|e| refused(format!("invalid UTF-8 manifest.json: {e}")))?;
    let mut manifest = parse_manifest(raw).map_err(refused)?;
    manifest.title = title.to_string();
    Ok(serialize_manifest(&manifest).map_err(refused)?.into_bytes())
}
