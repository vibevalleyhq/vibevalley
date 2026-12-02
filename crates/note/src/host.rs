//! Narrow dependency-inversion port (`NoteHost`) decoupling [`crate::service::NoteManager`]
//! from SQL persistence, `Context`, `SeaORM`, `&Tx`, and `Media`.

use std::collections::HashMap;
use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_kit::net::outbound::Fetch;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, EntityLinkListRequest, EntityLinkListResult, MediaJob, SuggestionStatus};

use crate::store_types::{FileChangeRow, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion, VersionRow};

pub type NoteBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;
pub type IssueAcceptanceNote = (i64, Option<String>);
pub type ImportedAttachment = (String, Vec<u8>);

/// Narrow host port supplying clock, tasks, persistence commits, and cross-domain
/// read probes required by [`crate::service::NoteManager`].
pub trait NoteHost: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn clock(&self) -> SharedClock;
    fn task(&self) -> &TaskGroup;
    fn download(&self) -> Arc<dyn Fetch>;
    fn mark_dirty(&self, mask: SliceMask);

    fn get_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<Option<NoteRow>, ApiError>>;
    fn list_notes_async(&self, filter: NoteListFilter) -> NoteBoxFuture<'_, Result<Vec<NoteRow>, ApiError>>;
    fn list_versions_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Vec<VersionRow>, ApiError>>;
    fn versions_by_note_ids_async(&self, note_ids: &[String]) -> NoteBoxFuture<'_, Result<HashMap<String, Vec<VersionRow>>, ApiError>>;
    fn get_version_async(&self, note_id: &str, version: i64) -> NoteBoxFuture<'_, Result<Option<VersionRow>, ApiError>>;
    fn delete_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<(), ApiError>>;

    fn collab_snapshot_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Option<Vec<u8>>, ApiError>>;
    fn upsert_collab_snapshot_async(&self, note_id: &str, snapshot: &[u8], at: i64) -> NoteBoxFuture<'_, Result<(), ApiError>>;
    fn file_changes_after_async(&self, note_id: &str, after_seq: i64, limit: i64) -> NoteBoxFuture<'_, Result<Vec<FileChangeRow>, ApiError>>;

    fn stored_suggestions_async(&self, note_id: &str, limit: i64) -> NoteBoxFuture<'_, Result<Vec<StoredSuggestion>, ApiError>>;
    fn stored_suggestion_async(&self, suggestion_id: &str) -> NoteBoxFuture<'_, Result<Option<StoredSuggestion>, ApiError>>;
    fn add_suggestion_async(&self, sug: &StoredSuggestion) -> NoteBoxFuture<'_, Result<(), ApiError>>;
    fn resolve_suggestion_async(&self, id: &str, status: SuggestionStatus, at: i64, resolved_by: &str) -> NoteBoxFuture<'_, Result<(), ApiError>>;

    fn list_entity_links_async(&self, req: &EntityLinkListRequest) -> NoteBoxFuture<'_, Result<EntityLinkListResult, ApiError>>;

    fn create_note_async(&self, commit: NoteCreateCommit) -> NoteBoxFuture<'_, Result<(), ApiError>>;
    fn commit_note_edit_async(&self, commit: NoteCommitInput) -> NoteBoxFuture<'_, Result<bool, ApiError>>;
    fn add_note_version_async(&self, ver: NewVersion) -> NoteBoxFuture<'_, Result<(), ApiError>>;
    fn update_note_meta_async(&self, update: NoteMetaUpdate) -> NoteBoxFuture<'_, Result<(), ApiError>>;

    fn resolve_issue_ref_async(&self, issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<String>, ApiError>>;
    fn issue_acceptance_note_async(&self, issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<IssueAcceptanceNote>, ApiError>>;
    fn is_acceptance_note_dispatched_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<bool, ApiError>>;
    fn issue_repo_async(&self, issue_id: &str) -> NoteBoxFuture<'_, Result<Option<Option<String>>, ApiError>>;

    fn read_attachment_for_import_async(&self, attachment_id: &str) -> NoteBoxFuture<'_, Result<Option<ImportedAttachment>, ApiError>>;
    fn media_job_async(&self, job_id: &str) -> NoteBoxFuture<'_, Result<MediaJob, ApiError>>;
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;
    use std::io::Cursor;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicI64, Ordering};

    use vibevalley_core::SliceMask;
    use vibevalley_kit::core::Clock as _;
    use vibevalley_kit::core::time::{ManualClock, SharedClock};
    use vibevalley_kit::net::outbound::{Fetch, FetchError, Request, Response};
    use vibevalley_kit::sync::CancellationToken;
    use vibevalley_kit::sync::Mutex;
    use vibevalley_kit::task::TaskGroup;
    use vibevalley_protocol::{
        ApiError, BaseCreateRequest, BizCode, EntityLinkListRequest, EntityLinkListResult, MediaJob, NoteCollabExportRequest, NoteFileWriteItem,
        NoteFileWriteRequest, NoteListRequest, NoteRequest, NoteType, SuggestionStatus,
    };

    use super::{ImportedAttachment, IssueAcceptanceNote, NoteBoxFuture, NoteHost};
    use crate::service::{Maker, NOTE_USER_ORIGIN, NoteManager};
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
        changes: HashMap<String, Vec<FileChangeRow>>,
        suggestions: HashMap<String, Vec<StoredSuggestion>>,
    }

    struct FakeNoteHost {
        clock: Arc<ManualClock>,
        task: TaskGroup,
        fetch: Arc<dyn Fetch>,
        state: Mutex<MemState>,
        dirty_bits: AtomicI64,
    }

    impl FakeNoteHost {
        fn new() -> Arc<Self> {
            Arc::new(Self {
                clock: Arc::new(ManualClock::new(1_700_000_000_000)),
                task: TaskGroup::new(),
                fetch: Arc::new(StubFetch),
                state: Mutex::new(MemState::default()),
                dirty_bits: AtomicI64::new(0),
            })
        }
    }

    impl NoteHost for FakeNoteHost {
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

        fn mark_dirty(&self, mask: SliceMask) {
            self.dirty_bits.fetch_or(i64::from(mask.bits()), Ordering::Relaxed);
        }

        fn get_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<Option<NoteRow>, ApiError>> {
            let out = self.state.lock().notes.get(id).cloned();
            Box::pin(async move { Ok(out) })
        }

        fn list_notes_async(&self, filter: NoteListFilter) -> NoteBoxFuture<'_, Result<Vec<NoteRow>, ApiError>> {
            let mut rows: Vec<NoteRow> = self
                .state
                .lock()
                .notes
                .values()
                .filter(|r| match &filter {
                    NoteListFilter::All { note_type, .. } => note_type.is_none_or(|ty| r.note_type == ty),
                    NoteListFilter::Children { parent_id, note_type } => r.parent_id == *parent_id && note_type.is_none_or(|ty| r.note_type == ty),
                    NoteListFilter::InChannel { note_type, .. } | NoteListFilter::ForIssue { note_type, .. } => note_type.is_none_or(|ty| r.note_type == ty),
                })
                .cloned()
                .collect();
            rows.sort_by(|a, b| a.sort_order.cmp(&b.sort_order).then_with(|| a.id.cmp(&b.id)));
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
            st.changes.remove(id);
            st.suggestions.remove(id);
            Box::pin(async { Ok(()) })
        }

        fn collab_snapshot_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Option<Vec<u8>>, ApiError>> {
            let out = self.state.lock().snapshots.get(note_id).cloned();
            Box::pin(async move { Ok(out) })
        }

        fn upsert_collab_snapshot_async(&self, note_id: &str, snapshot: &[u8], _at: i64) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            self.state.lock().snapshots.insert(note_id.to_owned(), snapshot.to_vec());
            Box::pin(async { Ok(()) })
        }

        fn file_changes_after_async(&self, note_id: &str, after_seq: i64, _limit: i64) -> NoteBoxFuture<'_, Result<Vec<FileChangeRow>, ApiError>> {
            let out = self
                .state
                .lock()
                .changes
                .get(note_id)
                .map(|cs| cs.iter().filter(|c| c.seq > after_seq).cloned().collect())
                .unwrap_or_default();
            Box::pin(async move { Ok(out) })
        }

        fn stored_suggestions_async(&self, note_id: &str, _limit: i64) -> NoteBoxFuture<'_, Result<Vec<StoredSuggestion>, ApiError>> {
            let out = self.state.lock().suggestions.get(note_id).cloned().unwrap_or_default();
            Box::pin(async move { Ok(out) })
        }

        fn stored_suggestion_async(&self, suggestion_id: &str) -> NoteBoxFuture<'_, Result<Option<StoredSuggestion>, ApiError>> {
            let out = self.state.lock().suggestions.values().flatten().find(|s| s.wire.id == suggestion_id).cloned();
            Box::pin(async move { Ok(out) })
        }

        fn add_suggestion_async(&self, sug: &StoredSuggestion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            self.state.lock().suggestions.entry(sug.wire.note_id.clone()).or_default().push(sug.clone());
            Box::pin(async { Ok(()) })
        }

        fn resolve_suggestion_async(&self, id: &str, status: SuggestionStatus, at: i64, resolved_by: &str) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            for list in st.suggestions.values_mut() {
                for s in list.iter_mut() {
                    if s.wire.id == id {
                        s.wire.status = status;
                        s.wire.resolved_at = Some(at);
                        s.wire.resolved_by = Some(resolved_by.to_owned());
                    }
                }
            }
            Box::pin(async { Ok(()) })
        }

        fn list_entity_links_async(&self, _req: &EntityLinkListRequest) -> NoteBoxFuture<'_, Result<EntityLinkListResult, ApiError>> {
            let res = EntityLinkListResult {
                outgoing: vec![],
                backlinks: vec![],
            };
            Box::pin(async move { Ok(res) })
        }

        fn create_note_async(&self, commit: NoteCreateCommit) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            let id = commit.note.id.clone();
            let preview = commit.sync_preview.or(commit.note.preview);
            st.notes.insert(
                id.clone(),
                NoteRow {
                    id: id.clone(),
                    title: commit.note.title,
                    note_type: commit.note.note_type,
                    parent_id: commit.note.parent_id,
                    sort_order: commit.note.sort_order,
                    in_tree: commit.note.in_tree,
                    preview,
                    by_id: commit.note.by_id,
                    by_name: commit.note.by_name,
                    version: commit.note.version,
                    seq: 1,
                    human_touched_paths: vec![],
                    created_at: commit.note.created_at,
                    updated_at: commit.at,
                },
            );
            st.versions.entry(id.clone()).or_default().push(VersionRow {
                version: commit.version.version,
                storage_id: commit.version.storage_id,
                size: commit.version.size,
                note: commit.version.note,
                by_id: commit.version.by_id,
                by_name: commit.version.by_name,
                created_at: commit.version.created_at,
            });
            st.snapshots.insert(id.clone(), commit.doc_snapshot);
            st.changes.entry(id).or_default().push(FileChangeRow {
                seq: 1,
                frontiers: commit.frontiers,
                actor: commit.actor,
                paths: commit.paths,
                deleted: vec![],
            });
            Box::pin(async { Ok(()) })
        }

        fn commit_note_edit_async(&self, commit: NoteCommitInput) -> NoteBoxFuture<'_, Result<bool, ApiError>> {
            let mut st = self.state.lock();
            if let Some(row) = st.notes.get_mut(&commit.note_id) {
                if let Some(t) = commit.new_title {
                    row.title = t;
                }
                row.seq = commit.new_seq;
                row.updated_at = commit.at;
                if let Some(p) = commit.preview {
                    row.preview = Some(p);
                }
                if commit.record_human_touched {
                    for p in &commit.written_paths {
                        if !row.human_touched_paths.contains(p) {
                            row.human_touched_paths.push(p.clone());
                        }
                    }
                }
            }
            st.snapshots.insert(commit.note_id.clone(), commit.doc_snapshot);
            st.changes.entry(commit.note_id).or_default().push(FileChangeRow {
                seq: commit.new_seq,
                frontiers: commit.frontiers,
                actor: commit.actor,
                paths: commit.written_paths,
                deleted: commit.deleted_paths,
            });
            Box::pin(async { Ok(false) })
        }

        fn add_note_version_async(&self, ver: NewVersion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            if let Some(row) = st.notes.get_mut(&ver.note_id) {
                row.version = ver.version;
                row.updated_at = ver.created_at;
            }
            st.versions.entry(ver.note_id).or_default().push(VersionRow {
                version: ver.version,
                storage_id: ver.storage_id,
                size: ver.size,
                note: ver.note,
                by_id: ver.by_id,
                by_name: ver.by_name,
                created_at: ver.created_at,
            });
            Box::pin(async { Ok(()) })
        }

        fn update_note_meta_async(&self, update: NoteMetaUpdate) -> NoteBoxFuture<'_, Result<(), ApiError>> {
            let mut st = self.state.lock();
            if let Some(row) = st.notes.get_mut(&update.note_id) {
                if let Some(t) = update.new_title {
                    row.title = t;
                }
                if let Some(in_tree) = update.in_tree {
                    row.in_tree = in_tree;
                }
                if let Some((parent_id, sort_order)) = update.tree_order {
                    row.parent_id = parent_id;
                    row.sort_order = sort_order;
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

    #[tokio::test]
    async fn note_manager_drives_doc_and_base_lifecycle_via_fake_host() {
        let dir = tempfile::tempdir().expect("tempdir");
        let host = FakeNoteHost::new();
        let storage = NoteStorage::open(dir.path(), host.clock());
        let mgr = NoteManager::open(host, storage);
        mgr.set_stream_batch_window(std::time::Duration::ZERO);

        let user = Maker {
            from: NOTE_USER_ORIGIN.into(),
            by: NOTE_USER_ORIGIN.into(),
            run: None,
        };

        let doc = mgr
            .create_async(
                &user,
                &NoteRequest {
                    title: "Architecture Spec".into(),
                    note_type: NoteType::Doc,
                    markdown: Some("# Layer 1\n\nPure domain note manager.".into()),
                    parent_id: None,
                    sort_order: None,
                    in_tree: None,
                    content: None,
                    files: None,
                    announce: Some(false),
                    note: None,
                    channel: None,
                    issue: None,
                },
            )
            .await
            .expect("create doc");
        assert_eq!(doc.title, "Architecture Spec");
        assert_eq!(doc.seq, 1);

        let meta = crate::service::commit_meta_for_maker(&user, Some("Add extra file".into()), 1_700_000_001_000);
        let write = mgr
            .write_files_with_meta_async(
                &user,
                &NoteFileWriteRequest {
                    id: doc.id.clone(),
                    files: vec![NoteFileWriteItem {
                        path: "structure/notes.md".into(),
                        content: "updated".into(),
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
            .expect("write file");
        assert_eq!(write.seq, 2);

        let exported = mgr
            .collab_export_async(&NoteCollabExportRequest {
                id: doc.id.clone(),
                version_vector: None,
            })
            .await
            .expect("collab export");
        assert!(exported.snapshot);
        assert!(!exported.update.is_empty());

        let base = mgr
            .base_create_async(
                &user,
                &BaseCreateRequest {
                    title: "Sprint Board".into(),
                    template: None,
                    sheets: None,
                    decoration: None,
                    parent_id: None,
                    in_tree: None,
                    announce: Some(false),
                    channel: None,
                    issue: None,
                },
            )
            .await
            .expect("base create");
        assert_eq!(base.note.note_type, NoteType::Base);
        assert!(!base.snapshot.columns.is_empty());

        let all = mgr
            .list_async(&NoteListRequest {
                note_type: None,
                parent_id: None,
                channel: None,
                issue: None,
            })
            .await
            .expect("list notes");
        assert!(all.len() >= 2);
    }
}
