//! Unified transactional commit pipeline for directory-backed note edits.

use std::collections::BTreeMap;
use std::future::Future;
use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_core::error::ApiResultExt as _;
use vibevalley_protocol::{ApiError, NoteEvent, NoteFileMeta};

use super::collab_ops::export_doc_snapshot;
use super::{NOTE_USER_ORIGIN, NoteManager, is_user_actor};
use crate::acceptance::acceptance_progress_of_files;
use crate::collab::{CollabDoc, CommitMeta, FlushMode, encode_frontiers};
use crate::extract_note_preview;
use crate::store_types::{NoteCommitInput, NoteRow};

/// Snapshot of a locked note before applying a disk + Loro mutation.
pub(super) struct NoteTxContext {
    pub row: NoteRow,
    pub disk_files: BTreeMap<String, Vec<u8>>,
    pub doc: Arc<CollabDoc>,
    pub bootstrapped: bool,
    pub at: i64,
}

/// How the Loro document's frontiers/actor/origin are obtained during commit.
pub(super) enum LoroCommitMode {
    /// Commit pending Loro mutations using `CommitMeta`.
    Commit(CommitMeta),
    /// Caller already committed or imported into `doc` (e.g. restore, undo, collab import).
    AlreadyCommitted { frontiers_b64: String, actor: String, origin: String },
}

/// Inputs for persisting a mutated note directory and Loro document.
pub(super) struct NoteTxCommit {
    pub doc: Arc<CollabDoc>,
    pub final_files: BTreeMap<String, Vec<u8>>,
    pub loro: LoroCommitMode,
    pub new_title: Option<String>,
    pub record_human_touched: bool,
    pub written_files: Vec<NoteFileMeta>,
    pub deleted_paths: Vec<String>,
    pub accepted_suggestion: Option<(String, String)>,
    pub at: i64,
}

impl NoteTxCommit {
    pub(super) fn with_commit(doc: Arc<CollabDoc>, final_files: BTreeMap<String, Vec<u8>>, meta: CommitMeta) -> Self {
        let at = meta.at;
        Self::new(doc, final_files, LoroCommitMode::Commit(meta), at)
    }

    pub(super) fn already_committed(
        doc: Arc<CollabDoc>,
        final_files: BTreeMap<String, Vec<u8>>,
        frontiers_b64: String,
        actor: String,
        origin: String,
        at: i64,
    ) -> Self {
        Self::new(doc, final_files, LoroCommitMode::AlreadyCommitted { frontiers_b64, actor, origin }, at)
    }

    fn new(doc: Arc<CollabDoc>, final_files: BTreeMap<String, Vec<u8>>, loro: LoroCommitMode, at: i64) -> Self {
        Self {
            doc,
            final_files,
            loro,
            new_title: None,
            record_human_touched: false,
            written_files: Vec::new(),
            deleted_paths: Vec::new(),
            accepted_suggestion: None,
            at,
        }
    }

    pub(super) fn written(mut self, files: Vec<NoteFileMeta>) -> Self {
        self.written_files = files;
        self
    }

    pub(super) fn deleted(mut self, paths: Vec<String>) -> Self {
        self.deleted_paths = paths;
        self
    }

    pub(super) fn title(mut self, title: Option<String>) -> Self {
        self.new_title = title;
        self
    }

    pub(super) fn human_touched(mut self, yes: bool) -> Self {
        self.record_human_touched = yes;
        self
    }

    pub(super) fn accepted_suggestion(mut self, suggestion: (String, String)) -> Self {
        self.accepted_suggestion = Some(suggestion);
        self
    }
}

/// Metadata emitted by a completed note edit commit.
pub(super) struct CommittedEdit {
    pub seq: i64,
    pub frontiers: String,
    pub files: Vec<NoteFileMeta>,
    pub deleted: Vec<String>,
}

/// Decision returned by a `commit_note_tx` mutation closure.
pub(super) enum NoteTxAction<C, S = C> {
    Commit(Box<NoteTxCommit>, C),
    Skip(S),
}

impl<C, S> NoteTxAction<C, S> {
    pub(super) fn commit(commit: NoteTxCommit, value: C) -> Self {
        Self::Commit(Box::new(commit), value)
    }
}

/// Result of `NoteManager::commit_note_tx`.
pub(super) enum NoteTxOutcome<C, S = C> {
    Committed(CommittedEdit, C),
    Skipped(S),
}

impl<R> NoteTxOutcome<R, R> {
    pub(super) fn into_value(self) -> R {
        match self {
            Self::Committed(_, value) | Self::Skipped(value) => value,
        }
    }
}

/// Applies an optional `origin` override (`"agent:<id>"` or human actor) onto `CommitMeta`.
pub(super) fn apply_origin_override(meta: &mut CommitMeta, raw_origin: Option<&str>) {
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

impl NoteManager {
    /// Flushes pending debounced writes, then runs a per-note locked mutation and commits Loro + links/preview/acceptance + DB + event atomically.
    pub(super) async fn commit_note_tx<C, S, F, Fut>(&self, note_id: &str, mutate: F) -> Result<NoteTxOutcome<C, S>, ApiError>
    where
        F: FnOnce(NoteTxContext) -> Fut,
        Fut: Future<Output = Result<NoteTxAction<C, S>, ApiError>>,
    {
        self.flush_pending_writes_async(note_id).await;
        self.commit_note_tx_inner(note_id, mutate).await
    }

    /// Runs a per-note locked mutation without flushing pending writes (used when already inside a flush or without pending-write flushing).
    pub(super) async fn commit_note_tx_inner<C, S, F, Fut>(&self, note_id: &str, mutate: F) -> Result<NoteTxOutcome<C, S>, ApiError>
    where
        F: FnOnce(NoteTxContext) -> Fut,
        Fut: Future<Output = Result<NoteTxAction<C, S>, ApiError>>,
    {
        let result = {
            let _guard = self.note_lock(note_id).await;
            let row = self.row_async(note_id).await?;
            let disk_files = self.storage.read_all_raw_async(&row.id, None).await?;
            let (doc, bootstrapped) = self.load_or_bootstrap_doc(&row, &disk_files).await?;
            let at = self.host.now();
            let ctx = NoteTxContext {
                row: row.clone(),
                disk_files,
                doc,
                bootstrapped,
                at,
            };
            match mutate(ctx).await {
                Ok(NoteTxAction::Skip(value)) => Ok(NoteTxOutcome::Skipped(value)),
                Ok(NoteTxAction::Commit(commit, value)) => match self.finalize_note_commit(&row, *commit).await {
                    Ok(edited) => Ok(NoteTxOutcome::Committed(edited, value)),
                    Err(err) => {
                        self.invalidate_collab_room(&row.id);
                        Err(err)
                    }
                },
                Err(err) => {
                    self.invalidate_collab_room(&row.id);
                    Err(err)
                }
            }
        };
        self.maybe_spawn_due_collab_flush();
        result
    }

    async fn finalize_note_commit(&self, row: &NoteRow, commit: NoteTxCommit) -> Result<CommittedEdit, ApiError> {
        let ty = row.note_type;
        let (frontiers_b64, actor, origin) = match commit.loro {
            LoroCommitMode::Commit(meta) => {
                let frontiers = commit.doc.commit(&meta).internal_ctx("collab commit")?;
                (encode_frontiers(&frontiers), meta.author, meta.origin)
            }
            LoroCommitMode::AlreadyCommitted { frontiers_b64, actor, origin } => (frontiers_b64, actor, origin),
        };
        let _ = self.collab_cache.mark_dirty(&row.id, commit.at);
        let prepared = self
            .collab_cache
            .prepare_flush(&row.id, FlushMode::FullOrCompact)
            .internal_ctx("collab prepare flush")?;
        let (doc_bytes, compacted, flushed_vv) = match prepared {
            Some(payload) => {
                let bytes = match payload.snapshot {
                    Some(snap) => snap,
                    None => export_doc_snapshot(&commit.doc)?,
                };
                (bytes, payload.compacted, Some(payload.version_vector))
            }
            None => (export_doc_snapshot(&commit.doc)?, false, None),
        };
        let new_seq = row.seq + 1;
        let written_paths: Vec<String> = commit.written_files.iter().map(|m| m.path.clone()).collect();
        let effective_title = commit.new_title.as_deref().unwrap_or(&row.title);

        let parsed_links = Self::extract_note_parsed_links(&row.id, effective_title, ty, &commit.final_files);
        let preview = extract_note_preview(ty, &commit.final_files);
        let acceptance = acceptance_progress_of_files(ty, &commit.final_files);

        let dirty_issue = self
            .host
            .commit_note_edit_async(NoteCommitInput {
                note_id: row.id.clone(),
                note_type: ty,
                new_seq,
                new_title: commit.new_title,
                doc_snapshot: doc_bytes.clone(),
                actor,
                record_human_touched: commit.record_human_touched,
                frontiers: Some(frontiers_b64.clone()),
                written_paths,
                deleted_paths: commit.deleted_paths.clone(),
                parsed_links: Some(parsed_links),
                preview: Some(preview),
                acceptance,
                accepted_suggestion: commit.accepted_suggestion,
                at: commit.at,
            })
            .await?;
        if let Some(vv) = flushed_vv {
            if compacted {
                self.collab_cache
                    .mark_flushed_and_shrink(&row.id, &vv, &doc_bytes, commit.at)
                    .internal_ctx("collab shrink")?;
            } else {
                self.collab_cache.mark_flushed(&row.id, &vv, false, commit.at);
            }
        }
        if dirty_issue {
            self.host.mark_dirty(SliceMask::BOARD | SliceMask::INBOX);
        }

        self.emit_change(
            &row.id,
            NoteEvent::Files {
                seq: new_seq,
                files: commit.written_files.clone(),
                deleted: commit.deleted_paths.clone(),
                origin: Some(origin),
                frontiers: Some(frontiers_b64.clone()),
            },
        );

        Ok(CommittedEdit {
            seq: new_seq,
            frontiers: frontiers_b64,
            files: commit.written_files,
            deleted: commit.deleted_paths,
        })
    }
}
