//! Hot `CollabDoc` LRU cache wiring, crash-safe two-phase incremental flush,
//! automatic shallow compaction, shutdown draining, and delta-only file sync.

use std::collections::{BTreeMap, HashSet};
use std::sync::Arc;
use std::sync::atomic::Ordering;

use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
use vibevalley_core::error::ApiResultExt as _;
use vibevalley_protocol::{ApiError, NoteFileEncoding, NoteFileMeta, NoteFileWriteItem, NoteType};

use super::NoteManager;
use super::collab_ops::{commit_meta_for_actor, guess_mime, ingest_files_into_doc};
use crate::collab::{CollabCacheStats, CollabDoc, FileSyncDelta, FlushMode, compute_file_sync_delta};
use crate::store_types::NoteRow;
use crate::{is_text_mime, validate_note_path};

impl NoteManager {
    /// Returns live LRU hit/miss, dirty room, flush, and compaction telemetry.
    pub fn collab_cache_stats(&self) -> CollabCacheStats {
        self.collab_cache.stats()
    }

    /// Loads a note's `CollabDoc` from the hot LRU cache, falling back to storage
    /// (or bootstrapping from directory files) on cache miss.
    pub(super) async fn load_or_bootstrap_doc(&self, row: &NoteRow, disk_files: &BTreeMap<String, Vec<u8>>) -> Result<(Arc<CollabDoc>, bool), ApiError> {
        let now = self.host.now();
        if let Some(doc) = self.collab_cache.get(&row.id, now) {
            return Ok((doc, false));
        }

        let (handle, bootstrapped) = if let Some(bytes) = self.host.collab_snapshot_async(&row.id).await? {
            let doc = CollabDoc::from_snapshot(&bytes).internal_ctx("collab load")?;
            (self.collab_cache.insert(row.id.clone(), doc, now), false)
        } else {
            let doc = CollabDoc::new();
            ingest_files_into_doc(&doc, disk_files, &HashSet::new())?;
            let meta = commit_meta_for_actor(&row.by_id, Some(row.title.clone()), row.created_at);
            doc.commit(&meta).internal_ctx("collab init commit")?;
            (self.collab_cache.insert_dirty(row.id.clone(), doc, now), true)
        };

        self.maybe_spawn_due_collab_flush();
        Ok((handle, bootstrapped))
    }

    pub(super) fn cache_created_doc(&self, note_id: &str, doc: CollabDoc, at: i64) {
        self.collab_cache.insert(note_id.to_owned(), doc, at);
        self.maybe_spawn_due_collab_flush();
    }

    pub(super) fn invalidate_collab_room(&self, note_id: &str) {
        self.collab_cache.invalidate(note_id);
    }

    /// Schedules a single coalesced background drain whenever dirty rooms were
    /// evicted from the hot LRU or crossed their flush thresholds.
    pub(super) fn maybe_spawn_due_collab_flush(&self) {
        let stats = self.collab_cache.stats();
        if stats.evicted_dirty_rooms == 0 && self.collab_cache.dirty_rooms_due(self.host.now()).is_empty() {
            return;
        }
        let Some(this) = self.me.upgrade() else {
            return;
        };
        if self
            .collab_flush_scheduled
            .compare_exchange(false, true, Ordering::AcqRel, Ordering::Acquire)
            .is_err()
        {
            return;
        }
        self.host.task().spawn_named("note.collab.flush", async move {
            loop {
                this.collab_flush_scheduled.store(false, Ordering::Release);
                if this.flush_due_collab_rooms().await.is_err() {
                    return;
                }
                if this.collab_cache.dirty_rooms_due(this.host.now()).is_empty() {
                    return;
                }
                if this
                    .collab_flush_scheduled
                    .compare_exchange(false, true, Ordering::AcqRel, Ordering::Acquire)
                    .is_err()
                {
                    return;
                }
            }
        });
    }

    /// Two-phase crash-safe flush of a single dirty room while the caller holds `note_lock(note_id)`.
    pub(super) async fn flush_collab_room_locked(&self, note_id: &str, mode: FlushMode) -> Result<bool, ApiError> {
        let Some(payload) = self.collab_cache.prepare_flush(note_id, mode).internal_ctx("collab prepare flush")? else {
            return Ok(false);
        };
        let at = self.host.now();

        let (bytes, compacted, flushed_vv) = match payload.snapshot {
            Some(snapshot) => (snapshot, payload.compacted, payload.version_vector),
            None => {
                if payload.incremental_update.is_empty() {
                    self.collab_cache.mark_flushed(note_id, &payload.version_vector, false, at);
                    return Ok(false);
                }
                let Some(full) = self
                    .collab_cache
                    .prepare_flush(note_id, FlushMode::FullOrCompact)
                    .internal_ctx("collab prepare snapshot flush")?
                else {
                    return Ok(false);
                };
                let Some(snapshot) = full.snapshot else {
                    return Ok(false);
                };
                (snapshot, full.compacted, full.version_vector)
            }
        };

        self.host.upsert_collab_snapshot_async(note_id, &bytes, at).await?;
        if compacted {
            self.collab_cache
                .mark_flushed_and_shrink(note_id, &flushed_vv, &bytes, at)
                .internal_ctx("collab shrink")?;
        } else {
            self.collab_cache.mark_flushed(note_id, &flushed_vv, false, at);
        }
        Ok(true)
    }

    /// Acquires `note_lock(note_id)` and flushes any dirty collaborative state to storage.
    pub async fn flush_collab_room(&self, note_id: &str, mode: FlushMode) -> Result<bool, ApiError> {
        let _guard = self.note_lock(note_id).await;
        self.flush_collab_room_locked(note_id, mode).await
    }

    /// Flushes all dirty rooms that were evicted from the LRU or exceeded edit/age thresholds.
    pub async fn flush_due_collab_rooms(&self) -> Result<usize, ApiError> {
        let due = self.collab_cache.dirty_rooms_due(self.host.now());
        let mut flushed = 0usize;
        for note_id in due {
            if self.flush_collab_room(&note_id, FlushMode::FullOrCompact).await? {
                flushed += 1;
            }
        }
        Ok(flushed)
    }

    /// Flushes every dirty room currently tracked by the collaborative cache.
    pub async fn flush_all_collab_rooms(&self) -> Result<usize, ApiError> {
        let dirty = self.collab_cache.all_dirty_rooms();
        let mut flushed = 0usize;
        for note_id in dirty {
            if self.flush_collab_room(&note_id, FlushMode::FullOrCompact).await? {
                flushed += 1;
            }
        }
        Ok(flushed)
    }

    /// Drains all pending debounced write batches and flushes every dirty collab room cleanly.
    pub async fn close(&self) -> Result<usize, ApiError> {
        let pending = self.write_batcher.take_all_buckets();
        for (key, batch) in pending {
            self.run_pending_batch_async(key.note_id, batch).await;
        }
        self.flush_all_collab_rooms().await
    }

    /// Syncs `target` projected files onto disk relative to `previous`, writing only
    /// changed files and skipping byte-identical files and untouched binary assets.
    pub(super) async fn sync_projected_files(
        &self,
        note_id: &str,
        ty: NoteType,
        title: &str,
        previous: &BTreeMap<String, Vec<u8>>,
        target: &BTreeMap<String, Vec<u8>>,
    ) -> Result<(Vec<NoteFileMeta>, Vec<String>, FileSyncDelta), ApiError> {
        let delta = compute_file_sync_delta(previous, target);
        if delta.upsert.is_empty() && delta.delete.is_empty() {
            return Ok((Vec::new(), Vec::new(), delta));
        }

        if delta.delete.is_empty() && delta.upsert.keys().all(|p| validate_note_path(p).is_ok()) {
            let mut items = Vec::with_capacity(delta.upsert.len());
            for (path, bytes) in &delta.upsert {
                let mime = guess_mime(path, bytes);
                let (encoding, content) = if (is_text_mime(&mime) || !path.starts_with("asset/"))
                    && let Ok(text) = std::str::from_utf8(bytes)
                {
                    (NoteFileEncoding::Utf8, text.to_owned())
                } else {
                    (NoteFileEncoding::Base64, BASE64.encode(bytes))
                };
                items.push(NoteFileWriteItem {
                    path: path.clone(),
                    content,
                    encoding: Some(encoding),
                    mime: Some(mime),
                    expected_hash: None,
                });
            }
            let metas = self.storage.write_files_async(note_id, ty, title, &items).await?;
            return Ok((metas, Vec::new(), delta));
        }

        let (all_metas, deleted) = self.storage.materialize_directory_async(note_id, ty, title, target).await?;
        let changed_metas: Vec<NoteFileMeta> = all_metas.into_iter().filter(|m| delta.upsert.contains_key(&m.path)).collect();
        Ok((changed_metas, deleted, delta))
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;
    use std::io::Cursor;
    use std::num::NonZeroUsize;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
    use vibevalley_core::SliceMask;
    use vibevalley_kit::core::Clock as _;
    use vibevalley_kit::core::time::{ManualClock, SharedClock};
    use vibevalley_kit::net::outbound::{Fetch, FetchError, Request, Response};
    use vibevalley_kit::sync::{CancellationToken, Mutex};
    use vibevalley_kit::task::TaskGroup;
    use vibevalley_protocol::{
        ApiError, BizCode, EntityLinkListRequest, EntityLinkListResult, MediaJob, NoteCollabExportRequest, NoteCollabImportRequest, NoteFileEncoding,
        NoteFileWriteItem, NoteFileWriteRequest, NoteHistoryListRequest, NoteHistoryRestoreRequest, NoteRequest, NoteType, SuggestionStatus,
    };

    use crate::collab::{CollabCacheConfig, CollabDoc, CommitMeta};
    use crate::host::{ImportedAttachment, IssueAcceptanceNote, NoteBoxFuture, NoteHost};
    use crate::service::{Maker, NOTE_USER_ORIGIN, NoteManager, commit_meta_for_maker};
    use crate::storage::NoteStorage;
    use crate::store_types::{
        FileChangeRow, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion, VersionRow,
    };

    struct StubFetch;
    impl Fetch for StubFetch {
        fn fetch_async(self: Arc<Self>, _req: Request, _cancel: CancellationToken) -> NoteBoxFuture<'static, Result<Response, FetchError>> {
            Box::pin(async {
                Ok(Response {
                    status: 404,
                    headers: vec![],
                    body: Box::new(Cursor::new(Vec::new())),
                })
            })
        }
    }

    #[derive(Default)]
    struct MemState {
        notes: HashMap<String, NoteRow>,
        versions: HashMap<String, Vec<VersionRow>>,
        snapshots: HashMap<String, Vec<u8>>,
    }

    struct CountingNoteHost {
        clock: Arc<ManualClock>,
        task: TaskGroup,
        fetch: Arc<dyn Fetch>,
        state: Mutex<MemState>,
        snapshot_reads: AtomicUsize,
        snapshot_writes: AtomicUsize,
    }

    impl CountingNoteHost {
        fn new() -> Arc<Self> {
            Arc::new(Self {
                clock: Arc::new(ManualClock::new(1_700_000_000_000)),
                task: TaskGroup::new(),
                fetch: Arc::new(StubFetch),
                state: Mutex::new(MemState::default()),
                snapshot_reads: AtomicUsize::new(0),
                snapshot_writes: AtomicUsize::new(0),
            })
        }

        fn snapshot_reads(&self) -> usize {
            self.snapshot_reads.load(Ordering::Acquire)
        }

        fn snapshot_writes(&self) -> usize {
            self.snapshot_writes.load(Ordering::Acquire)
        }

        fn persisted_snapshot(&self, note_id: &str) -> Option<Vec<u8>> {
            self.state.lock().snapshots.get(note_id).cloned()
        }
    }

    impl NoteHost for CountingNoteHost {
        fn now(&self) -> i64 {
            self.clock.now_ms()
        }

        fn clock(&self) -> SharedClock {
            self.clock.clone()
        }

        fn task(&self) -> &TaskGroup {
            &self.task
        }

        fn download(&self) -> Arc<dyn Fetch> {
            self.fetch.clone()
        }

        fn mark_dirty(&self, _mask: SliceMask) {}

        fn get_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<Option<NoteRow>, ApiError>> {
            let out = self.state.lock().notes.get(id).cloned();
            Box::pin(async move { Ok(out) })
        }

        fn list_notes_async(&self, _filter: NoteListFilter) -> NoteBoxFuture<'_, Result<Vec<NoteRow>, ApiError>> {
            let rows = self.state.lock().notes.values().cloned().collect();
            Box::pin(async move { Ok(rows) })
        }

        fn list_versions_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Vec<VersionRow>, ApiError>> {
            let out = self.state.lock().versions.get(note_id).cloned().unwrap_or_default();
            Box::pin(async move { Ok(out) })
        }

        fn versions_by_note_ids_async(&self, note_ids: &[String]) -> NoteBoxFuture<'_, Result<HashMap<String, Vec<VersionRow>>, ApiError>> {
            let st = self.state.lock();
            let out = note_ids
                .iter()
                .map(|id| (id.clone(), st.versions.get(id).cloned().unwrap_or_default()))
                .collect();
            Box::pin(async move { Ok(out) })
        }

        fn get_version_async(&self, note_id: &str, version: i64) -> NoteBoxFuture<'_, Result<Option<VersionRow>, ApiError>> {
            let out = self
                .state
                .lock()
                .versions
                .get(note_id)
                .and_then(|vs| vs.iter().find(|v| v.version == version).cloned());
            Box::pin(async move { Ok(out) })
        }

        fn delete_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            st.notes.remove(id);
            st.versions.remove(id);
            st.snapshots.remove(id);
            Box::pin(async { Ok(()) })
        }

        fn collab_snapshot_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Option<Vec<u8>>, ApiError>> {
            self.snapshot_reads.fetch_add(1, Ordering::AcqRel);
            let out = self.state.lock().snapshots.get(note_id).cloned();
            Box::pin(async move { Ok(out) })
        }

        fn upsert_collab_snapshot_async(&self, note_id: &str, snapshot: &[u8], _at: i64) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            self.snapshot_writes.fetch_add(1, Ordering::AcqRel);
            self.state.lock().snapshots.insert(note_id.to_owned(), snapshot.to_vec());
            Box::pin(async { Ok(()) })
        }

        fn file_changes_after_async(&self, _note_id: &str, _after_seq: i64, _limit: i64) -> NoteBoxFuture<'_, Result<Vec<FileChangeRow>, ApiError>> {
            Box::pin(async { Ok(Vec::new()) })
        }

        fn stored_suggestions_async(&self, _note_id: &str, _limit: i64) -> NoteBoxFuture<'_, Result<Vec<StoredSuggestion>, ApiError>> {
            Box::pin(async { Ok(Vec::new()) })
        }

        fn stored_suggestion_async(&self, _suggestion_id: &str) -> NoteBoxFuture<'_, Result<Option<StoredSuggestion>, ApiError>> {
            Box::pin(async { Ok(None) })
        }

        fn add_suggestion_async(&self, _sug: &StoredSuggestion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            Box::pin(async { Ok(()) })
        }

        fn resolve_suggestion_async(&self, _id: &str, _status: SuggestionStatus, _at: i64, _resolved_by: &str) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            Box::pin(async { Ok(()) })
        }

        fn list_entity_links_async(&self, _req: &EntityLinkListRequest) -> NoteBoxFuture<'_, Result<EntityLinkListResult, ApiError>> {
            Box::pin(async {
                Ok(EntityLinkListResult {
                    outgoing: vec![],
                    backlinks: vec![],
                })
            })
        }

        fn create_note_async(&self, commit: NoteCreateCommit) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            st.notes.insert(
                commit.note.id.clone(),
                NoteRow {
                    id: commit.note.id.clone(),
                    title: commit.note.title,
                    note_type: commit.note.note_type,
                    parent_id: commit.note.parent_id,
                    sort_order: commit.note.sort_order,
                    in_tree: commit.note.in_tree,
                    preview: commit.note.preview,
                    by_id: commit.note.by_id,
                    by_name: commit.note.by_name,
                    version: commit.note.version,
                    seq: 1,
                    human_touched_paths: vec![],
                    created_at: commit.note.created_at,
                    updated_at: commit.at,
                },
            );
            st.versions.entry(commit.note.id.clone()).or_default().push(VersionRow {
                version: commit.version.version,
                storage_id: commit.version.storage_id,
                size: commit.version.size,
                note: commit.version.note,
                by_id: commit.version.by_id,
                by_name: commit.version.by_name,
                created_at: commit.version.created_at,
            });
            st.snapshots.insert(commit.note.id, commit.doc_snapshot);
            Box::pin(async { Ok(()) })
        }

        fn commit_note_edit_async(&self, commit: NoteCommitInput) -> NoteBoxFuture<'_, Result<bool, ApiError>> {
            self.snapshot_writes.fetch_add(1, Ordering::AcqRel);
            let mut st = self.state.lock();
            if let Some(row) = st.notes.get_mut(&commit.note_id) {
                row.seq = commit.new_seq;
                row.updated_at = commit.at;
                if let Some(title) = commit.new_title {
                    row.title = title;
                }
                if let Some(preview) = commit.preview {
                    row.preview = Some(preview);
                }
            }
            st.snapshots.insert(commit.note_id, commit.doc_snapshot);
            Box::pin(async { Ok(false) })
        }

        fn add_note_version_async(&self, ver: NewVersion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            st.versions.entry(ver.note_id.clone()).or_default().push(VersionRow {
                version: ver.version,
                storage_id: ver.storage_id,
                size: ver.size,
                note: ver.note,
                by_id: ver.by_id,
                by_name: ver.by_name,
                created_at: ver.created_at,
            });
            if let Some(row) = st.notes.get_mut(&ver.note_id) {
                row.version = ver.version;
            }
            Box::pin(async { Ok(()) })
        }

        fn update_note_meta_async(&self, update: NoteMetaUpdate) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            if let Some(row) = st.notes.get_mut(&update.note_id) {
                if let Some(title) = update.new_title {
                    row.title = title;
                }
                row.updated_at = update.at;
            }
            Box::pin(async { Ok(()) })
        }

        fn resolve_issue_ref_async(&self, _issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<String>, ApiError>> {
            Box::pin(async { Ok(None) })
        }

        fn issue_acceptance_note_async(&self, _issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<IssueAcceptanceNote>, ApiError>> {
            Box::pin(async { Ok(None) })
        }

        fn is_acceptance_note_dispatched_async(&self, _note_id: &str) -> NoteBoxFuture<'_, Result<bool, ApiError>> {
            Box::pin(async { Ok(false) })
        }

        fn issue_repo_async(&self, _issue_id: &str) -> NoteBoxFuture<'_, Result<Option<Option<String>>, ApiError>> {
            Box::pin(async { Ok(None) })
        }

        fn read_attachment_for_import_async(&self, _attachment_id: &str) -> NoteBoxFuture<'_, Result<Option<ImportedAttachment>, ApiError>> {
            Box::pin(async { Ok(None) })
        }

        fn media_job_async(&self, job_id: &str) -> NoteBoxFuture<'_, Result<MediaJob, ApiError>> {
            let msg = format!("job {job_id} missing");
            Box::pin(async move { Err(ApiError::new(BizCode::NotFound, msg)) })
        }
    }

    fn user_maker() -> Maker {
        Maker {
            from: NOTE_USER_ORIGIN.into(),
            by: NOTE_USER_ORIGIN.into(),
            run: None,
        }
    }

    fn doc_req(title: &str) -> NoteRequest {
        NoteRequest {
            title: title.into(),
            note_type: NoteType::Doc,
            markdown: Some(format!("# {title}\n\nBody.")),
            parent_id: None,
            sort_order: None,
            in_tree: None,
            content: None,
            files: None,
            announce: Some(false),
            note: None,
            channel: None,
            issue: None,
        }
    }

    fn nz(n: usize) -> NonZeroUsize {
        NonZeroUsize::new(n).expect("non-zero capacity")
    }

    #[tokio::test]
    async fn hot_lru_cache_hits_eliminate_repeated_snapshot_reads_and_auto_compact() {
        let dir = tempfile::tempdir().unwrap();
        let host = CountingNoteHost::new();
        let storage = NoteStorage::open(dir.path(), host.clock());
        let cfg = CollabCacheConfig {
            capacity: nz(4),
            flush_after_edits: 8,
            compact_after_edits: 3,
            max_dirty_age_ms: 5_000,
        };
        let mgr = NoteManager::open_with_cache_config(host.clone(), storage, cfg);
        mgr.set_stream_batch_window(Duration::ZERO);
        let user = user_maker();

        let created = mgr.create_async(&user, &doc_req("Hot Note")).await.unwrap();
        assert_eq!(host.snapshot_reads(), 0, "create_async seeds cache directly without reading DB");

        // Repeated reads and edits hit the hot LRU cache with zero snapshot reads from DB.
        for i in 1..=3 {
            let meta = commit_meta_for_maker(&user, Some(format!("edit {i}")), host.now());
            mgr.write_files_with_meta_async(
                &user,
                &NoteFileWriteRequest {
                    id: created.id.clone(),
                    files: vec![NoteFileWriteItem {
                        path: "structure/notes.md".into(),
                        content: format!("revision {i}"),
                        encoding: None,
                        mime: None,
                        expected_hash: None,
                    }],
                    origin: None,
                    summary: None,
                    announce: Some(false),
                },
                &meta,
            )
            .await
            .unwrap();
        }
        let _ = mgr
            .collab_export_async(&NoteCollabExportRequest {
                id: created.id.clone(),
                version_vector: None,
            })
            .await
            .unwrap();
        let _ = mgr
            .history_list_async(&NoteHistoryListRequest {
                id: created.id.clone(),
                limit: Some(10),
            })
            .await
            .unwrap();

        assert_eq!(host.snapshot_reads(), 0, "all hot reads/writes must hit CollabRoomCache");
        let stats = mgr.collab_cache_stats();
        assert!(stats.lru.hits >= 5, "expected >= 5 cache hits, got {stats:?}");
        assert!(stats.total_compactions >= 1, "expected auto shallow compaction at 3 edits, got {stats:?}");
        assert_eq!(stats.dirty_rooms, 0);
    }

    #[tokio::test]
    async fn deferred_collab_import_eviction_and_shutdown_flush_persist_cleanly() {
        let dir = tempfile::tempdir().unwrap();
        let host = CountingNoteHost::new();
        let storage = NoteStorage::open(dir.path(), host.clock());
        let cfg = CollabCacheConfig {
            capacity: nz(2),
            flush_after_edits: 10,
            compact_after_edits: 50,
            max_dirty_age_ms: 5_000,
        };
        let mgr = NoteManager::open_with_cache_config(host.clone(), storage, cfg);
        mgr.set_stream_batch_window(Duration::ZERO);
        let user = user_maker();

        let n1 = mgr.create_async(&user, &doc_req("Room A")).await.unwrap();
        let exp = mgr
            .collab_export_async(&NoteCollabExportRequest {
                id: n1.id.clone(),
                version_vector: None,
            })
            .await
            .unwrap();

        // Build a metadata-only Loro op (no disk file change) so collab_import takes the deferred cache path.
        let peer_bytes = BASE64.decode(&exp.update).unwrap();
        let peer = CollabDoc::from_snapshot(&peer_bytes).unwrap();
        peer.text_update_diff("ephemeral_scratch", "hello from peer").unwrap();
        peer.commit(&CommitMeta::user("user", Some("scratch".into()), host.now())).unwrap();
        let update_b64 = BASE64.encode(peer.export_updates_since(&loro::VersionVector::new()).unwrap());

        let writes_before = host.snapshot_writes();
        let _ = mgr
            .collab_import_async(
                &user,
                &NoteCollabImportRequest {
                    id: n1.id.clone(),
                    update: update_b64,
                    client_version_vector: None,
                    origin: Some("user".into()),
                    summary: Some("scratch".into()),
                },
            )
            .await
            .unwrap();
        assert_eq!(host.snapshot_writes(), writes_before, "sub-threshold collab import must defer DB write");
        assert_eq!(mgr.collab_cache_stats().dirty_rooms, 1);

        // Creating two more notes fills capacity=2 and evicts n1 from LRU, triggering eviction flush!
        let _n2 = mgr.create_async(&user, &doc_req("Room B")).await.unwrap();
        let _n3 = mgr.create_async(&user, &doc_req("Room C")).await.unwrap();

        // Wait briefly for the spawned eviction flush (or drain explicitly if already finished).
        let _ = mgr.flush_due_collab_rooms().await.unwrap();
        assert_eq!(mgr.collab_cache_stats().dirty_rooms, 0, "evicted dirty room must flush cleanly");
        assert!(host.snapshot_writes() > writes_before, "eviction flush must persist snapshot to host");

        // Verify persisted snapshot contains the imported op.
        let persisted = CollabDoc::from_snapshot(&host.persisted_snapshot(&n1.id).unwrap()).unwrap();
        assert_eq!(persisted.text_get("ephemeral_scratch").as_deref(), Some("hello from peer"));

        // Dirty n1 again and verify shutdown (`NoteManager::close`) flushes it cleanly.
        let peer2 = CollabDoc::from_snapshot(&host.persisted_snapshot(&n1.id).unwrap()).unwrap();
        peer2.text_update_diff("ephemeral_scratch", "flushed on shutdown").unwrap();
        peer2.commit(&CommitMeta::user("user", Some("shutdown".into()), host.now())).unwrap();
        let update2 = BASE64.encode(peer2.export_updates_since(&loro::VersionVector::new()).unwrap());
        let writes_before_shutdown = host.snapshot_writes();
        let _ = mgr
            .collab_import_async(
                &user,
                &NoteCollabImportRequest {
                    id: n1.id.clone(),
                    update: update2,
                    client_version_vector: None,
                    origin: Some("user".into()),
                    summary: None,
                },
            )
            .await
            .unwrap();
        assert_eq!(host.snapshot_writes(), writes_before_shutdown);
        assert_eq!(mgr.collab_cache_stats().dirty_rooms, 1);

        mgr.close().await.unwrap();
        assert_eq!(mgr.collab_cache_stats().dirty_rooms, 0);
        assert!(host.snapshot_writes() > writes_before_shutdown);
        let persisted2 = CollabDoc::from_snapshot(&host.persisted_snapshot(&n1.id).unwrap()).unwrap();
        assert_eq!(persisted2.text_get("ephemeral_scratch").as_deref(), Some("flushed on shutdown"));
    }

    #[tokio::test]
    async fn file_sync_delta_skips_rewriting_unchanged_files_and_binary_assets_on_restore() {
        let dir = tempfile::tempdir().unwrap();
        let host = CountingNoteHost::new();
        let storage = NoteStorage::open(dir.path(), host.clock());
        let mgr = NoteManager::open(host.clone(), storage);
        mgr.set_stream_batch_window(Duration::ZERO);
        let user = user_maker();

        let created = mgr.create_async(&user, &doc_req("Asset Note")).await.unwrap();
        let png_bytes = b"\x89PNG\r\n\x1a\nfake-binary-asset";
        let meta1 = commit_meta_for_maker(&user, Some("add asset and text".into()), host.now());
        mgr.write_files_with_meta_async(
            &user,
            &NoteFileWriteRequest {
                id: created.id.clone(),
                files: vec![
                    NoteFileWriteItem {
                        path: "asset/photo.png".into(),
                        content: BASE64.encode(png_bytes),
                        encoding: Some(NoteFileEncoding::Base64),
                        mime: Some("image/png".into()),
                        expected_hash: None,
                    },
                    NoteFileWriteItem {
                        path: "structure/notes.md".into(),
                        content: "v1 text".into(),
                        encoding: Some(NoteFileEncoding::Utf8),
                        mime: Some("text/markdown".into()),
                        expected_hash: None,
                    },
                ],
                origin: None,
                summary: None,
                announce: Some(false),
            },
            &meta1,
        )
        .await
        .unwrap();

        let hist_v1 = mgr
            .history_list_async(&NoteHistoryListRequest {
                id: created.id.clone(),
                limit: Some(5),
            })
            .await
            .unwrap();
        let v1_frontiers = hist_v1[0].frontiers.clone();

        // Mutate only structure/notes.md while leaving asset/photo.png untouched.
        host.clock.advance(Duration::from_secs(2));
        let meta2 = commit_meta_for_maker(&user, Some("edit text only".into()), host.now());
        mgr.write_files_with_meta_async(
            &user,
            &NoteFileWriteRequest {
                id: created.id.clone(),
                files: vec![NoteFileWriteItem {
                    path: "structure/notes.md".into(),
                    content: "v2 text".into(),
                    encoding: Some(NoteFileEncoding::Utf8),
                    mime: Some("text/markdown".into()),
                    expected_hash: None,
                }],
                origin: None,
                summary: None,
                announce: Some(false),
            },
            &meta2,
        )
        .await
        .unwrap();

        let asset_path = dir.path().join("note").join(&created.id).join("asset/photo.png");
        let asset_mtime_before = std::fs::metadata(&asset_path).unwrap().modified().unwrap();

        // Restore to v1: only structure/notes.md should change; asset/photo.png must not be rewritten.
        host.clock.advance(Duration::from_secs(2));
        let _ = mgr
            .history_restore_async(
                &user,
                &NoteHistoryRestoreRequest {
                    id: created.id.clone(),
                    frontiers: v1_frontiers,
                    note: Some("restore v1".into()),
                },
            )
            .await
            .unwrap();

        let asset_mtime_after = std::fs::metadata(&asset_path).unwrap().modified().unwrap();
        assert_eq!(asset_mtime_before, asset_mtime_after, "untouched binary asset must not be rewritten");
        let notes_text = std::fs::read_to_string(dir.path().join("note").join(&created.id).join("structure/notes.md")).unwrap();
        assert_eq!(notes_text, "v1 text");
    }

    #[tokio::test]
    async fn incremental_flush_and_max_dirty_age_due_flush_persist_via_manual_clock() {
        let dir = tempfile::tempdir().unwrap();
        let host = CountingNoteHost::new();
        let storage = NoteStorage::open(dir.path(), host.clock());
        let cfg = CollabCacheConfig {
            capacity: nz(4),
            flush_after_edits: 100,
            compact_after_edits: 200,
            max_dirty_age_ms: 5_000,
        };
        let mgr = NoteManager::open_with_cache_config(host.clone(), storage, cfg);
        mgr.set_stream_batch_window(Duration::ZERO);
        let user = user_maker();

        let created = mgr.create_async(&user, &doc_req("Age Flush Note")).await.unwrap();
        let exp = mgr
            .collab_export_async(&NoteCollabExportRequest {
                id: created.id.clone(),
                version_vector: None,
            })
            .await
            .unwrap();

        let peer = CollabDoc::from_snapshot(&BASE64.decode(&exp.update).unwrap()).unwrap();
        peer.text_update_diff("ephemeral_note", "v1").unwrap();
        peer.commit(&CommitMeta::user("user", Some("v1".into()), host.now())).unwrap();
        let upd1 = BASE64.encode(peer.export_updates_since(&loro::VersionVector::new()).unwrap());

        let writes_before = host.snapshot_writes();
        let _ = mgr
            .collab_import_async(
                &user,
                &NoteCollabImportRequest {
                    id: created.id.clone(),
                    update: upd1,
                    client_version_vector: None,
                    origin: Some("user".into()),
                    summary: None,
                },
            )
            .await
            .unwrap();
        assert_eq!(host.snapshot_writes(), writes_before);

        // Explicit incremental flush persists the delta and cleans the room.
        assert!(mgr.flush_collab_room(&created.id, crate::collab::FlushMode::Incremental).await.unwrap());
        assert_eq!(mgr.collab_cache_stats().dirty_rooms, 0);
        assert_eq!(host.snapshot_writes(), writes_before + 1);

        // Second deferred op becomes due once ManualClock advances past max_dirty_age_ms.
        peer.text_update_diff("ephemeral_note", "v2").unwrap();
        peer.commit(&CommitMeta::user("user", Some("v2".into()), host.now())).unwrap();
        let upd2 = BASE64.encode(peer.export_updates_since(&loro::VersionVector::new()).unwrap());
        let _ = mgr
            .collab_import_async(
                &user,
                &NoteCollabImportRequest {
                    id: created.id.clone(),
                    update: upd2,
                    client_version_vector: None,
                    origin: Some("user".into()),
                    summary: None,
                },
            )
            .await
            .unwrap();
        assert_eq!(mgr.flush_due_collab_rooms().await.unwrap(), 0, "not yet aged out");

        host.clock.advance(Duration::from_millis(5_000));
        assert_eq!(mgr.flush_due_collab_rooms().await.unwrap(), 1, "due after max_dirty_age_ms");
        assert_eq!(mgr.collab_cache_stats().dirty_rooms, 0);
        let persisted = CollabDoc::from_snapshot(&host.persisted_snapshot(&created.id).unwrap()).unwrap();
        assert_eq!(persisted.text_get("ephemeral_note").as_deref(), Some("v2"));
    }
}
