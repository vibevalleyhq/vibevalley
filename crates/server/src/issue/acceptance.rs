//! The issue's acceptance table (`NoteType::Base`, a hidden child of the body note), created and rewritten through
//! `vibevalley_core`, `Storage`, and `ctx.service.note` the way [`super::body`] keeps the body, so `issue/` stays
//! decoupled from the `note/` domain module. Edits made by people and agents go through the note module's Base
//! endpoints, which hold the dispatch lock; this module only seeds the table and replaces its standards before dispatch.

use std::collections::BTreeMap;

use vibevalley_core::SliceMask;
use vibevalley_core::collab::{CollabDoc, CommitMeta, encode_frontiers};
use vibevalley_core::note::acceptance::{AcceptanceRow, acceptance_base_document, acceptance_progress, acceptance_rows, replace_standards};
use vibevalley_core::note::base::{BaseDocument, parse_base_document, serialize_base_document};
use vibevalley_core::note::{default_manifest, extract_note_preview, serialize_manifest};
use vibevalley_protocol::{AcceptancePreset, AcceptanceProgress, Issue, NoteFileEncoding, NoteFileWriteItem, NoteType};

use super::board::Board;
use super::body::new_body_note_id;
use super::store::{BoardError, Result};
use crate::service::DbError;
use crate::service::note::{NewNote, NewVersion};

const BASE_FILE: &str = "structure/base.json";

fn other(e: impl std::fmt::Display) -> BoardError {
    BoardError::Other(e.to_string())
}

fn base_item(content: String) -> NoteFileWriteItem {
    NoteFileWriteItem {
        path: BASE_FILE.to_owned(),
        content,
        encoding: Some(NoteFileEncoding::Utf8),
        mime: Some("application/json".to_owned()),
        expected_hash: None,
    }
}

/// The ids a new issue's two notes get, so the body can embed the table before either exists.
pub(super) struct IssueNoteIds {
    pub body: String,
    pub acceptance: String,
}

impl IssueNoteIds {
    pub(super) fn fresh() -> Self {
        Self {
            body: new_body_note_id(),
            acceptance: new_body_note_id(),
        }
    }
}

/// A new issue's notes: the body and the acceptance table with its first tally.
pub(super) struct IssueNotes {
    pub body: String,
    pub acceptance: String,
    pub progress: AcceptanceProgress,
}

impl IssueNotes {
    /// Binds the notes to the issue being created.
    pub(super) fn bind(&self, issue: &mut Issue) {
        issue.body_note_id = self.body.clone();
        issue.acceptance_note_id = Some(self.acceptance.clone());
        issue.acceptance = Some(self.progress);
    }
}

impl Board {
    /// Creates a new issue's body Doc embedding its acceptance table, then the table seeded with `standards`.
    pub(super) async fn create_issue_notes_async(
        &self,
        title: &str,
        markdown: &str,
        preset: AcceptancePreset,
        standards: &[String],
        repo: Option<&str>,
        at: i64,
    ) -> Result<IssueNotes> {
        let ids = IssueNoteIds::fresh();
        let (body, _) = self
            .create_embedded_body_note_async(&ids.body, title, markdown, Some(&ids.acceptance), at)
            .await?;
        let progress = self.create_acceptance_note_async(&ids.acceptance, &body, preset, standards, repo, at).await?;
        Ok(IssueNotes {
            body,
            acceptance: ids.acceptance,
            progress,
        })
    }

    /// Creates the hidden acceptance table `note_id` under `parent_id`, seeded with one row per standard.
    pub(super) async fn create_acceptance_note_async(
        &self,
        note_id: &str,
        parent_id: &str,
        preset: AcceptancePreset,
        standards: &[String],
        repo: Option<&str>,
        at: i64,
    ) -> Result<AcceptanceProgress> {
        let title = vibevalley_i18n::t("server.acceptance.title", &[]);
        let doc = acceptance_base_document(preset, standards, repo, at);
        let base_json = serialize_base_document(&doc).map_err(other)?;
        let manifest_json = serialize_manifest(&default_manifest(note_id, NoteType::Base, &title)).map_err(other)?;
        let mut files = BTreeMap::new();
        files.insert("manifest.json".to_owned(), manifest_json.as_bytes().to_vec());
        files.insert(BASE_FILE.to_owned(), base_json.as_bytes().to_vec());
        let preview = extract_note_preview(NoteType::Base, &files);
        let progress = acceptance_progress(&doc);

        let (storage_id, size, paths) = if let Some(storage) = &self.storage() {
            let (metas, _) = storage
                .note
                .init_directory_async(note_id, NoteType::Base, &title, None, &[base_item(base_json.clone())])
                .await
                .map_err(BoardError::Api)?;
            storage
                .note
                .set_manifest_in_tree_async(note_id, NoteType::Base, &title, Some(false))
                .await
                .map_err(BoardError::Api)?;
            let (sid, total) = storage.note.snapshot_version_async(note_id).await.map_err(BoardError::Api)?;
            (sid, total, metas.into_iter().map(|m| m.path).collect::<Vec<_>>())
        } else {
            (
                "v1".to_owned(),
                (manifest_json.len() + base_json.len()) as i64,
                vec!["manifest.json".to_owned(), BASE_FILE.to_owned()],
            )
        };

        let collab = CollabDoc::new();
        for (path, text) in [("manifest.json", &manifest_json), (BASE_FILE, &base_json)] {
            collab.text_update_diff(path, text).map_err(other)?;
            collab.entry_put_text(path, "application/json", text).map_err(other)?;
        }
        let frontiers = collab.commit(&CommitMeta::user("user", Some(title.clone()), at)).map_err(other)?;
        let snapshot = collab.export_snapshot().map_err(other)?;
        let frontiers_b64 = encode_frontiers(&frontiers);

        let by_name = vibevalley_i18n::t("server.channel.name.user", &[]);
        let new_note = NewNote {
            id: note_id.to_owned(),
            title,
            note_type: NoteType::Base,
            parent_id: Some(parent_id.to_owned()),
            sort_order: 0,
            in_tree: false,
            preview: Some(preview),
            by_id: "user:self".to_owned(),
            by_name: by_name.clone(),
            version: 1,
            created_at: at,
        };
        let new_ver = NewVersion {
            note_id: note_id.to_owned(),
            version: 1,
            storage_id,
            size,
            note: None,
            by_id: "user:self".to_owned(),
            by_name,
            created_at: at,
        };
        let svc = self.ctx.service.clone();
        let svc_tx = svc.clone();
        let nid = note_id.to_owned();
        if let Err(err) = svc
            .transaction::<_, DbError>(move |tx| {
                Box::pin(async move {
                    svc_tx.note.add_in_tx(tx, new_note).await?;
                    svc_tx.note.add_version_in_tx(tx, new_ver).await?;
                    svc_tx.note.upsert_collab_snapshot_in_tx(tx, &nid, &snapshot, at).await?;
                    svc_tx.note.set_seq_in_tx(tx, &nid, 1, at).await?;
                    svc_tx
                        .note
                        .add_file_change_in_tx(tx, &nid, 1, "user", Some(&frontiers_b64), &paths, &[], at)
                        .await?;
                    Ok(())
                })
            })
            .await
        {
            if let Some(storage) = &self.storage() {
                let _ = storage.note.delete_directory_async(note_id).await;
            }
            return Err(BoardError::Store(err));
        }
        Ok(progress)
    }

    /// The issue's acceptance table as last saved; none when it has no table or the file cannot be read.
    pub async fn acceptance_doc_async(&self, issue: &Issue) -> Option<BaseDocument> {
        let note_id = issue.acceptance_note_id.as_deref()?;
        if let Some(storage) = self.storage()
            && let Ok(Some(bytes)) = storage.note.read_raw_entry_async(note_id, BASE_FILE).await
        {
            return parse_base_document(std::str::from_utf8(&bytes).ok()?).ok();
        }
        let snapshot = self.ctx.service.note.collab_snapshot(note_id).await.ok()??;
        let raw = CollabDoc::from_snapshot(&snapshot).ok()?.text_get(BASE_FILE)?;
        parse_base_document(&raw).ok()
    }

    /// The issue's acceptance rows, in table order.
    pub async fn acceptance_rows_async(&self, issue: &Issue) -> Vec<AcceptanceRow> {
        self.acceptance_doc_async(issue).await.map(|d| acceptance_rows(&d)).unwrap_or_default()
    }

    /// The standards the table holds, for redrafting.
    pub(super) async fn acceptance_standards_async(&self, issue: &Issue) -> Vec<String> {
        self.acceptance_rows_async(issue)
            .await
            .into_iter()
            .filter(|r| r.kind == vibevalley_core::note::acceptance::AcceptanceRowKind::Standard)
            .map(|r| r.standard)
            .collect()
    }

    /// Replaces the table's 标准 rows before dispatch (a draft or an edit before the issue is sent).
    pub(super) async fn replace_acceptance_standards_async(&self, issue: &Issue, standards: &[String], at: i64) -> Result<()> {
        let Some(note_id) = issue.acceptance_note_id.clone() else {
            return Ok(());
        };
        let Some(mut doc) = self.acceptance_doc_async(issue).await else {
            return Ok(());
        };
        replace_standards(&mut doc, standards, at);
        self.write_acceptance_doc_async(&note_id, &doc, at).await
    }

    async fn write_acceptance_doc_async(&self, note_id: &str, doc: &BaseDocument, at: i64) -> Result<()> {
        let Some(row) = self.ctx.service.note.get(note_id).await? else {
            return Ok(());
        };
        let base_json = serialize_base_document(doc).map_err(other)?;
        let paths = if let Some(storage) = &self.storage() {
            storage
                .note
                .write_files_async(note_id, NoteType::Base, &row.title, &[base_item(base_json.clone())])
                .await
                .map_err(BoardError::Api)?
                .into_iter()
                .map(|m| m.path)
                .collect()
        } else {
            vec![BASE_FILE.to_owned()]
        };
        let collab = match self.ctx.service.note.collab_snapshot(note_id).await? {
            Some(bytes) => CollabDoc::from_snapshot(&bytes).unwrap_or_else(|_| CollabDoc::new()),
            None => CollabDoc::new(),
        };
        collab.text_update_diff(BASE_FILE, &base_json).map_err(other)?;
        collab.entry_put_text(BASE_FILE, "application/json", &base_json).map_err(other)?;
        let frontiers = collab
            .commit(&CommitMeta::user("user", Some("Update acceptance standards".to_owned()), at))
            .map_err(other)?;
        let snapshot = collab.export_snapshot().map_err(other)?;
        let frontiers_b64 = encode_frontiers(&frontiers);
        let mut files = BTreeMap::new();
        files.insert(BASE_FILE.to_owned(), base_json.into_bytes());
        let preview = extract_note_preview(NoteType::Base, &files);
        let progress = acceptance_progress(doc);
        let new_seq = row.seq + 1;
        let svc = self.ctx.service.clone();
        let svc_tx = svc.clone();
        let nid = note_id.to_owned();
        svc.transaction::<_, DbError>(move |tx| {
            Box::pin(async move {
                svc_tx.note.upsert_collab_snapshot_in_tx(tx, &nid, &snapshot, at).await?;
                svc_tx.note.set_preview_in_tx(tx, &nid, Some(&preview), at).await?;
                svc_tx.note.set_seq_in_tx(tx, &nid, new_seq, at).await?;
                svc_tx
                    .note
                    .add_file_change_in_tx(tx, &nid, new_seq, "user", Some(&frontiers_b64), &paths, &[], at)
                    .await?;
                svc_tx.issue.set_acceptance_progress_in_tx(tx, &nid, &progress).await?;
                Ok(())
            })
        })
        .await?;
        self.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB);
        Ok(())
    }

    /// Deletes a removed issue's acceptance table, with the hidden row pages under it.
    pub(super) async fn cleanup_acceptance_note_async(&self, note_id: &str) {
        let pages = self.ctx.service.note.list_children(Some(note_id), None).await.unwrap_or_default();
        for id in pages
            .iter()
            .filter(|p| !p.in_tree)
            .map(|p| p.id.clone())
            .chain(std::iter::once(note_id.to_owned()))
        {
            if let Err(err) = self.ctx.service.note.delete(&id).await {
                tracing::warn!(note_id = %id, error = %err, "failed to delete a removed issue's acceptance note");
                continue;
            }
            if let Some(storage) = &self.storage() {
                let _ = storage.note.delete_directory_async(&id).await;
            }
        }
        self.ctx.mark_dirty(SliceMask::COLLAB);
    }
}
