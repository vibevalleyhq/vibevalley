//! Structured Block Doc view projection and block-append endpoints (#38, #39).

use vibevalley_core::SliceMask;
use vibevalley_core::error::ApiResultExt as _;
use vibevalley_protocol::{
    ApiError, DocView, NoteDocAppendBlockRequest, NoteDocApplyOpsRequest, NoteEvent, NoteFileEncoding, NoteFileWriteItem, NoteFileWriteRequest, NoteType,
};

use super::{Maker, NOTE_USER_ORIGIN, NoteManager, is_user_actor, refused};
use crate::acceptance::acceptance_progress_of_files;
use crate::collab::encode_frontiers;
use crate::doc::{DOC_SCHEMA_VERSION, DocDocument, append_block, parse_doc_document, project_doc_view, serialize_doc_document};
use crate::extract_note_preview;
use crate::store_types::NoteCommitInput;

impl NoteManager {
    /// Projects `structure/doc.json` of a note into [`DocView`].
    pub async fn doc_view_async(&self, id: &str) -> Result<DocView, ApiError> {
        self.flush_pending_writes_async(id).await;
        let row = self.row_async(id).await?;
        let ty = row.note_type;
        if ty != NoteType::Doc {
            return Err(refused(format!("note `{}` is `{}`, expected `doc`", row.id, ty.as_str())));
        }
        let raw_files = self.storage.read_all_raw_async(&row.id, None).await?;
        Ok(project_doc_view(&row.id, &row.title, &raw_files))
    }

    /// Appends or inserts a [`DocBlock`] into `structure/doc.json` through the collaborative write path.
    pub async fn doc_append_block_async(&self, maker: &Maker, req: &NoteDocAppendBlockRequest) -> Result<DocView, ApiError> {
        self.flush_pending_writes_async(&req.id).await;
        let row = self.row_async(&req.id).await?;
        let ty = row.note_type;
        if ty != NoteType::Doc {
            return Err(refused(format!("note `{}` is `{}`, expected `doc`", row.id, ty.as_str())));
        }

        let raw_files = self.storage.read_all_raw_async(&row.id, None).await?;
        let mut doc = if let Some(bytes) = raw_files.get("structure/doc.json")
            && let Ok(text) = std::str::from_utf8(bytes)
        {
            parse_doc_document(text).map_err(refused)?
        } else {
            DocDocument::default()
        };

        append_block(&mut doc, req.block.clone(), req.after_block_id.as_deref());
        let encoded = serialize_doc_document(&doc).map_err(refused)?;
        let meta = super::collab_ops::commit_meta_for_maker(maker, Some("Append block".to_owned()), self.host.now());
        self.write_files_with_meta_async(
            maker,
            &NoteFileWriteRequest {
                id: row.id.clone(),
                files: vec![NoteFileWriteItem {
                    path: "structure/doc.json".to_owned(),
                    content: encoded,
                    encoding: Some(NoteFileEncoding::Utf8),
                    mime: Some("application/json".to_owned()),
                    expected_hash: None,
                }],
                origin: req.origin.clone().or_else(|| Some(NOTE_USER_ORIGIN.to_owned())),
                summary: Some("Append doc block".to_owned()),
                announce: Some(false),
            },
            &meta,
        )
        .await?;

        self.doc_view_async(&row.id).await
    }

    /// Applies incremental [`DocMutationOp`] operations to a `doc` note cleanly via Loro CRDT.
    pub async fn doc_apply_ops_async(&self, maker: &Maker, req: &NoteDocApplyOpsRequest) -> Result<DocView, ApiError> {
        self.flush_pending_writes_async(&req.id).await;
        let _guard = self.note_lock(&req.id).await;

        let row = self.row_async(&req.id).await?;
        let ty = row.note_type;
        if ty != NoteType::Doc {
            return Err(refused(format!("note `{}` is `{}`, expected `doc`", row.id, ty.as_str())));
        }

        let mut disk_files = self.storage.read_all_raw_async(&row.id, None).await?;
        if req.ops.is_empty() {
            return Ok(project_doc_view(&row.id, &row.title, &disk_files));
        }

        let (collab_doc, _) = self.load_or_bootstrap_doc_async(&row, &disk_files).await?;
        if !collab_doc.has_doc_blocks()
            && let Some(bytes) = disk_files.get("structure/doc.json")
            && let Ok(text) = std::str::from_utf8(bytes)
            && let Ok(parsed) = parse_doc_document(text)
        {
            collab_doc.sync_doc_blocks(&parsed.blocks).internal_ctx("collab seed doc blocks")?;
        }

        collab_doc.apply_doc_ops(&req.ops).map_err(|e| refused(format!("doc applyOps: {e}")))?;

        let updated_doc = collab_doc
            .export_doc_blocks()
            .map(|blocks| DocDocument {
                version: DOC_SCHEMA_VERSION,
                blocks,
            })
            .unwrap_or_default();
        let encoded = serialize_doc_document(&updated_doc).map_err(refused)?;
        super::collab_ops::write_doc_json_entry_only(&collab_doc, &encoded)?;

        let written_metas = self
            .storage
            .write_files_async(
                &row.id,
                ty,
                &row.title,
                &[NoteFileWriteItem {
                    path: "structure/doc.json".to_owned(),
                    content: encoded.clone(),
                    encoding: Some(NoteFileEncoding::Utf8),
                    mime: Some("application/json".to_owned()),
                    expected_hash: None,
                }],
            )
            .await?;

        let at = self.host.now();
        let mut meta = super::collab_ops::commit_meta_for_maker(maker, req.summary.clone().or_else(|| Some("Apply doc ops".to_owned())), at);
        if let Some(origin_override) = req.origin.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            meta.origin = origin_override.to_owned();
        }
        let frontiers = collab_doc.commit(&meta).internal_ctx("collab commit")?;
        let frontiers_b64 = encode_frontiers(&frontiers);
        let doc_bytes = super::collab_ops::export_doc_snapshot(&collab_doc)?;
        let new_seq = row.seq + 1;
        let written_paths: Vec<String> = written_metas.iter().map(|m| m.path.clone()).collect();

        disk_files.insert("structure/doc.json".to_owned(), encoded.into_bytes());
        let parsed_links = Self::extract_note_parsed_links(&row.id, &row.title, ty, &disk_files);
        let preview = extract_note_preview(ty, &disk_files);
        let acceptance = acceptance_progress_of_files(ty, &disk_files);

        let dirty_issue = self
            .host
            .commit_note_edit_async(NoteCommitInput {
                note_id: row.id.clone(),
                note_type: ty,
                new_seq,
                new_title: None,
                doc_snapshot: doc_bytes,
                actor: meta.author.clone(),
                record_human_touched: is_user_actor(&meta.author),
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
                files: written_metas,
                deleted: vec![],
                origin: Some(meta.origin),
                frontiers: Some(frontiers_b64),
            },
        );

        Ok(project_doc_view(&row.id, &row.title, &disk_files))
    }
}
