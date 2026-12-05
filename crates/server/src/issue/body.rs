//! Helpers binding an issue's required [`Issue::body_note_id`] (`NoteType::Doc`)
//! directly through `vibevalley_core`, `Storage`, and `ctx.service.note` while
//! keeping `issue/` decoupled from the `note/` domain module.

use std::collections::BTreeMap;

use vibevalley_core::SliceMask;
use vibevalley_note::acceptance::{drop_acceptance_embed, ensure_acceptance_embed};
use vibevalley_note::collab::doc::doc_blocks_from_snapshot;
use vibevalley_note::collab::{CollabDoc, CommitMeta, encode_frontiers};
use vibevalley_note::doc::{
    DOC_SCHEMA_VERSION, DocDocument, blocks_to_markdown, extract_doc_links, markdown_to_blocks, parse_doc_document, serialize_doc_document,
};
use vibevalley_note::{default_manifest, extract_note_preview, serialize_manifest, summary_from_note_preview};
use vibevalley_protocol::{EntityRef, Issue, NoteFileEncoding, NoteFileWriteItem, NoteLinkRef, NoteType};

use super::board::Board;
use super::store::{BoardError, Result};
use crate::service::DbError;
use crate::service::note::{NewNote, NewVersion};

struct BuiltDocArtifacts {
    doc_json: String,
    manifest_json: String,
    preview: vibevalley_protocol::NotePreview,
    summary: String,
    links: Vec<NoteLinkRef>,
    collab_snapshot: Vec<u8>,
    frontiers_b64: String,
    blocks: Vec<vibevalley_protocol::DocBlock>,
}

pub(super) fn new_body_note_id() -> String {
    format!("note_{}", uuid::Uuid::now_v7().simple())
}

fn build_doc_artifacts(note_id: &str, title: &str, markdown: &str, acceptance_note_id: Option<&str>, at: i64) -> Result<BuiltDocArtifacts> {
    let mut blocks = markdown_to_blocks(markdown);
    if let Some(acceptance) = acceptance_note_id {
        ensure_acceptance_embed(&mut blocks, acceptance);
    }
    let doc_json = serialize_doc_document(&DocDocument {
        version: DOC_SCHEMA_VERSION,
        blocks: blocks.clone(),
    })
    .map_err(BoardError::Other)?;
    let manifest_json = serialize_manifest(&default_manifest(note_id, NoteType::Doc, title)).map_err(BoardError::Other)?;

    let mut files = BTreeMap::new();
    files.insert("manifest.json".to_owned(), manifest_json.as_bytes().to_vec());
    files.insert("structure/doc.json".to_owned(), doc_json.as_bytes().to_vec());
    let preview = extract_note_preview(NoteType::Doc, &files);
    let summary = summary_from_note_preview(&preview);
    let links = extract_doc_links(&blocks);

    let collab = CollabDoc::new();
    collab
        .text_update_diff("manifest.json", &manifest_json)
        .map_err(|e| BoardError::Other(e.to_string()))?;
    collab
        .entry_put_text("manifest.json", "application/json", &manifest_json)
        .map_err(|e| BoardError::Other(e.to_string()))?;
    collab
        .text_update_diff("structure/doc.json", &doc_json)
        .map_err(|e| BoardError::Other(e.to_string()))?;
    collab
        .entry_put_text("structure/doc.json", "application/json", &doc_json)
        .map_err(|e| BoardError::Other(e.to_string()))?;
    collab.sync_doc_blocks(&blocks).map_err(|e| BoardError::Other(e.to_string()))?;
    let frontiers = collab
        .commit(&CommitMeta::user("user", Some(title.to_owned()), at))
        .map_err(|e| BoardError::Other(e.to_string()))?;
    let collab_snapshot = collab.export_snapshot().map_err(|e| BoardError::Other(e.to_string()))?;

    Ok(BuiltDocArtifacts {
        doc_json,
        manifest_json,
        preview,
        summary,
        links,
        collab_snapshot,
        frontiers_b64: encode_frontiers(&frontiers),
        blocks,
    })
}

impl Board {
    /// Creates an internal embedded `NoteType::Doc` (`in_tree = false`) for a newly created issue, embedding its
    /// acceptance table when it has one, and returns `(note_id, summary)`.
    pub(super) async fn create_embedded_body_note(
        &self,
        note_id: &str,
        title: &str,
        markdown: &str,
        acceptance_note_id: Option<&str>,
        at: i64,
    ) -> Result<(String, String)> {
        let note_id = note_id.to_owned();
        let built = build_doc_artifacts(&note_id, title, markdown, acceptance_note_id, at)?;
        let init_items = vec![NoteFileWriteItem {
            path: "structure/doc.json".to_owned(),
            content: built.doc_json.clone(),
            encoding: Some(NoteFileEncoding::Utf8),
            mime: Some("application/json".to_owned()),
            expected_hash: None,
        }];

        let (storage_id, size, paths_list): (String, i64, Vec<String>) = if let Some(storage) = &self.storage() {
            let (metas, _) = storage
                .note
                .init_directory(&note_id, NoteType::Doc, title, None, &init_items)
                .await
                .map_err(BoardError::Api)?;
            storage
                .note
                .set_manifest_in_tree(&note_id, NoteType::Doc, title, Some(false))
                .await
                .map_err(BoardError::Api)?;
            let (sid, total_size) = storage.note.snapshot_version(&note_id).await.map_err(BoardError::Api)?;
            let paths: Vec<String> = metas.into_iter().map(|m| m.path).collect();
            (sid, total_size, paths)
        } else {
            let total_size = (built.manifest_json.len() + built.doc_json.len()) as i64;
            ("v1".to_owned(), total_size, vec!["manifest.json".to_owned(), "structure/doc.json".to_owned()])
        };

        self.persist_v1_hidden_note(
            &note_id,
            title.to_owned(),
            NoteType::Doc,
            None,
            built.preview,
            storage_id,
            size,
            built.collab_snapshot,
            built.frontiers_b64,
            paths_list,
            Some(built.links),
            at,
        )
        .await?;

        Ok((note_id, built.summary))
    }

    #[allow(clippy::too_many_arguments)]
    pub(super) async fn persist_v1_hidden_note(
        &self,
        note_id: &str,
        title: String,
        note_type: NoteType,
        parent_id: Option<String>,
        preview: vibevalley_protocol::NotePreview,
        storage_id: String,
        size: i64,
        snapshot: Vec<u8>,
        frontiers_b64: String,
        paths: Vec<String>,
        links: Option<Vec<NoteLinkRef>>,
        at: i64,
    ) -> Result<()> {
        let by_name = vibevalley_core::i18n::t("server.channel.name.user", &[]);
        let new_note = NewNote {
            id: note_id.to_owned(),
            title,
            note_type,
            parent_id,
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
                    if let Some(links) = links {
                        svc_tx
                            .link
                            .replace_parsed_links_in_tx(tx, &EntityRef::Note { id: nid }, &links, "user:self", at)
                            .await?;
                    }
                    Ok(())
                })
            })
            .await
        {
            if let Some(storage) = &self.storage() {
                let _ = storage.note.delete_directory(note_id).await;
            }
            return Err(BoardError::Store(err));
        }
        Ok(())
    }

    /// Writes updated Markdown into an issue's `body_note_id` Doc, keeping its acceptance table embedded, and refreshes
    /// its cached preview & links.
    pub(super) async fn write_body_note_markdown(
        &self,
        note_id: &str,
        title: &str,
        markdown: &str,
        acceptance_note_id: Option<&str>,
        at: i64,
    ) -> Result<String> {
        let Some(row) = self.ctx.service.note.get(note_id).await? else {
            return Ok(markdown.to_owned());
        };
        let built = build_doc_artifacts(note_id, title, markdown, acceptance_note_id, at)?;
        let is_uninitialized = row.seq == 0;
        let doc_title = if row.in_tree { row.title.as_str() } else { title };
        let seed_version: Option<(String, i64, String)> = if let Some(storage) = &self.storage() {
            if is_uninitialized {
                let init_items = vec![NoteFileWriteItem {
                    path: "structure/doc.json".to_owned(),
                    content: built.doc_json.clone(),
                    encoding: Some(NoteFileEncoding::Utf8),
                    mime: Some("application/json".to_owned()),
                    expected_hash: None,
                }];
                storage
                    .note
                    .init_directory(note_id, NoteType::Doc, doc_title, None, &init_items)
                    .await
                    .map_err(BoardError::Api)?;
                storage
                    .note
                    .set_manifest_in_tree(note_id, NoteType::Doc, doc_title, Some(row.in_tree))
                    .await
                    .map_err(BoardError::Api)?;
                let (sid, total_size) = storage.note.snapshot_version(note_id).await.map_err(BoardError::Api)?;
                (row.version == 0).then(|| (sid, total_size, vibevalley_core::i18n::t("server.channel.name.user", &[])))
            } else {
                storage
                    .note
                    .write_files(
                        note_id,
                        NoteType::Doc,
                        doc_title,
                        &[NoteFileWriteItem {
                            path: "structure/doc.json".to_owned(),
                            content: built.doc_json.clone(),
                            encoding: Some(NoteFileEncoding::Utf8),
                            mime: Some("application/json".to_owned()),
                            expected_hash: None,
                        }],
                    )
                    .await
                    .map_err(BoardError::Api)?;
                if !row.in_tree && row.title != title {
                    storage.note.sync_manifest_title(note_id, NoteType::Doc, title).await.map_err(BoardError::Api)?;
                }
                None
            }
        } else if is_uninitialized && row.version == 0 {
            let total_size = (built.manifest_json.len() + built.doc_json.len()) as i64;
            Some(("v1".to_owned(), total_size, vibevalley_core::i18n::t("server.channel.name.user", &[])))
        } else {
            None
        };

        let collab = match self.ctx.service.note.collab_snapshot(note_id).await? {
            Some(bytes) => CollabDoc::from_snapshot(&bytes).unwrap_or_else(|_| CollabDoc::new()),
            None => CollabDoc::new(),
        };
        if is_uninitialized {
            collab
                .text_update_diff("manifest.json", &built.manifest_json)
                .map_err(|e| BoardError::Other(e.to_string()))?;
            collab
                .entry_put_text("manifest.json", "application/json", &built.manifest_json)
                .map_err(|e| BoardError::Other(e.to_string()))?;
        }
        collab
            .text_update_diff("structure/doc.json", &built.doc_json)
            .map_err(|e| BoardError::Other(e.to_string()))?;
        collab
            .entry_put_text("structure/doc.json", "application/json", &built.doc_json)
            .map_err(|e| BoardError::Other(e.to_string()))?;
        collab.sync_doc_blocks(&built.blocks).map_err(|e| BoardError::Other(e.to_string()))?;
        let frontiers = collab
            .commit(&CommitMeta::user("user", Some("Update issue body".to_owned()), at))
            .map_err(|e| BoardError::Other(e.to_string()))?;
        let snapshot = collab.export_snapshot().map_err(|e| BoardError::Other(e.to_string()))?;
        let frontiers_b64 = encode_frontiers(&frontiers);
        let new_seq = row.seq + 1;
        let init_paths: Vec<String> = if is_uninitialized {
            vec!["manifest.json".to_owned(), "structure/doc.json".to_owned()]
        } else {
            vec!["structure/doc.json".to_owned()]
        };

        let svc = self.ctx.service.clone();
        let svc_tx = svc.clone();
        let nid_tx = note_id.to_owned();
        let preview_tx = built.preview.clone();
        let update_title = (!row.in_tree && row.title != title).then(|| title.to_owned());
        svc.transaction::<_, DbError>(move |tx| {
            Box::pin(async move {
                svc_tx.note.upsert_collab_snapshot_in_tx(tx, &nid_tx, &snapshot, at).await?;
                if let Some((storage_id, size, by_name)) = seed_version {
                    svc_tx
                        .note
                        .add_version_in_tx(
                            tx,
                            NewVersion {
                                note_id: nid_tx.clone(),
                                version: 1,
                                storage_id,
                                size,
                                note: None,
                                by_id: "user:self".to_owned(),
                                by_name,
                                created_at: at,
                            },
                        )
                        .await?;
                    svc_tx.note.set_version_in_tx(tx, &nid_tx, 1, at).await?;
                }
                if let Some(new_title) = update_title {
                    svc_tx.note.rename_in_tx(tx, &nid_tx, &new_title, at).await?;
                }
                svc_tx.note.set_preview_in_tx(tx, &nid_tx, Some(&preview_tx), at).await?;
                svc_tx.note.set_seq_in_tx(tx, &nid_tx, new_seq, at).await?;
                svc_tx.note.clear_legacy_markdown_seed_in_tx(tx, &nid_tx).await?;
                let links_tx = built.links;
                let nid_link_tx = nid_tx.clone();
                svc_tx
                    .note
                    .add_file_change_in_tx(tx, &nid_tx, new_seq, "user", Some(&frontiers_b64), &init_paths, &[], at)
                    .await?;
                svc_tx
                    .link
                    .replace_parsed_links_in_tx(tx, &EntityRef::Note { id: nid_link_tx.clone() }, &links_tx, "user:self", at)
                    .await?;
                if let Some(issue) = svc_tx.issue.find_by_body_note_id_in_tx(tx, &nid_link_tx).await? {
                    svc_tx
                        .link
                        .replace_parsed_links_in_tx(tx, &EntityRef::Issue { id: issue.id }, &links_tx, "user:self", at)
                        .await?;
                }
                Ok(())
            })
        })
        .await?;

        self.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB | SliceMask::INBOX);
        Ok(built.summary)
    }

    /// Hydrates any `seq == 0` legacy issue body notes synthesized by Batch 3 migration into
    /// full 24-block Docs, Loro snapshots, and storage directories on board startup.
    pub(super) async fn hydrate_migrated_body_notes(&self) -> Result<()> {
        let seeds = self.ctx.service.note.pending_legacy_markdown_seeds().await?;
        for (note_id, markdown) in seeds {
            let Some(row) = self.ctx.service.note.get(&note_id).await? else {
                continue;
            };
            self.write_body_note_markdown(&note_id, &row.title, &markdown, None, row.created_at).await?;
        }
        Ok(())
    }

    /// Reads the full Markdown body of an issue from its `body_note_id` Doc for prompts/tools.
    pub async fn read_body_note_markdown(&self, issue: &Issue) -> String {
        if let Some(storage) = &self.storage()
            && let Ok(files) = storage.note.read_all_raw(&issue.body_note_id, None).await
            && let Some(bytes) = files.get("structure/doc.json")
            && let Ok(raw) = std::str::from_utf8(bytes)
            && let Ok(mut doc) = parse_doc_document(raw)
        {
            if let Some(acceptance) = issue.acceptance_note_id.as_deref() {
                drop_acceptance_embed(&mut doc.blocks, acceptance);
            }
            return blocks_to_markdown(&doc.blocks);
        }
        if let Ok(Some(snapshot)) = self.ctx.service.note.collab_snapshot(&issue.body_note_id).await
            && let Ok(collab) = CollabDoc::from_snapshot(&snapshot)
        {
            let snap = collab.project_snapshot();
            if let Some(mut blocks) = doc_blocks_from_snapshot(&snap) {
                if let Some(acceptance) = issue.acceptance_note_id.as_deref() {
                    drop_acceptance_embed(&mut blocks, acceptance);
                }
                return blocks_to_markdown(&blocks);
            }
        }
        issue.description.clone()
    }

    /// Cleans up an unshared, hidden (`in_tree == false`) embedded body note after its issue is removed.
    pub(super) async fn cleanup_orphan_body_note(&self, body_note_id: &str) {
        let Ok(Some(row)) = self.ctx.service.note.get(body_note_id).await else {
            return;
        };
        if row.in_tree {
            return;
        }
        let Ok(ref_count) = self.ctx.service.issue.count_referencing_body_note(body_note_id).await else {
            return;
        };
        if ref_count > 0 {
            return;
        }
        if let Err(err) = self.ctx.service.note.delete(body_note_id).await {
            tracing::warn!(note_id = %body_note_id, error = %err, "failed to delete orphaned embedded body note row");
            return;
        }
        if let Some(storage) = &self.storage() {
            let _ = storage.note.delete_directory(body_note_id).await;
        }
        self.ctx.mark_dirty(SliceMask::COLLAB);
    }
}
