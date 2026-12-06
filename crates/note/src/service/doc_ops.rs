//! Structured Block Doc view projection and block-append endpoints (#38, #39).

use std::collections::BTreeMap;

use vibevalley_core::error::ApiResultExt as _;
use vibevalley_protocol::{ApiError, DocView, NoteDocAppendBlockRequest, NoteDocApplyOpsRequest, NoteFileEncoding, NoteFileWriteItem, NoteType};

use super::commit_tx::{NoteTxAction, NoteTxCommit};
use super::{Maker, NoteManager, is_user_actor, refused};
use crate::doc::{DOC_SCHEMA_VERSION, DocDocument, append_block, parse_doc_document, project_doc_view, serialize_doc_document};

impl NoteManager {
    /// Projects `structure/doc.json` of a note into [`DocView`].
    pub async fn doc_view(&self, id: &str) -> Result<DocView, ApiError> {
        self.flush_pending_writes(id).await;
        let row = self.row(id).await?;
        let ty = row.note_type;
        if ty != NoteType::Doc {
            return Err(refused(format!("note `{}` is `{}`, expected `doc`", row.id, ty.as_str())));
        }
        let mut raw_files = BTreeMap::new();
        if let Some(bytes) = self.storage.read_raw_entry(&row.id, "structure/doc.json").await? {
            raw_files.insert("structure/doc.json".to_owned(), bytes);
        }
        Ok(project_doc_view(&row.id, &row.title, &raw_files))
    }

    /// Appends or inserts a [`DocBlock`] into `structure/doc.json` atomically inside `commit_note_tx`
    /// (eliminating unlocked read-modify-write races and keeping Loro doc blocks in sync).
    pub async fn doc_append_block(&self, maker: &Maker, req: &NoteDocAppendBlockRequest) -> Result<DocView, ApiError> {
        let outcome = self
            .commit_note_tx(&req.id, |mut ctx| async move {
                let ty = ctx.row.note_type;
                if ty != NoteType::Doc {
                    return Err(refused(format!("note `{}` is `{}`, expected `doc`", ctx.row.id, ty.as_str())));
                }
                let mut doc = if let Some(bytes) = ctx.disk_files.get("structure/doc.json")
                    && let Ok(text) = std::str::from_utf8(bytes)
                {
                    parse_doc_document(text).map_err(refused)?
                } else {
                    DocDocument::default()
                };

                append_block(&mut doc, req.block.clone(), req.after_block_id.as_deref());
                ctx.doc.sync_doc_blocks(&doc.blocks).internal_ctx("collab sync appended doc block")?;
                let encoded = serialize_doc_document(&doc).map_err(refused)?;
                super::collab_ops::write_doc_json_entry_only(&ctx.doc, &encoded)?;

                let written_metas = self
                    .storage
                    .write_files(
                        &ctx.row.id,
                        ty,
                        &ctx.row.title,
                        &[NoteFileWriteItem {
                            path: "structure/doc.json".to_owned(),
                            content: encoded.clone(),
                            encoding: Some(NoteFileEncoding::Utf8),
                            mime: Some("application/json".to_owned()),
                            expected_hash: None,
                        }],
                    )
                    .await?;

                let mut meta = super::collab_ops::commit_meta_for_maker(maker, Some("Append doc block".to_owned()), ctx.at);
                if let Some(origin_override) = req.origin.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                    meta.origin = origin_override.to_owned();
                }
                let record_human_touched = is_user_actor(&meta.author);

                ctx.disk_files.insert("structure/doc.json".to_owned(), encoded.into_bytes());
                let view = project_doc_view(&ctx.row.id, &ctx.row.title, &ctx.disk_files);

                Ok(NoteTxAction::commit(
                    NoteTxCommit::with_commit(ctx.doc, ctx.disk_files, meta)
                        .written(written_metas)
                        .human_touched(record_human_touched),
                    view,
                ))
            })
            .await?;
        Ok(outcome.into_value())
    }

    /// Applies incremental [`DocMutationOp`] operations to a `doc` note cleanly via Loro CRDT.
    pub async fn doc_apply_ops(&self, maker: &Maker, req: &NoteDocApplyOpsRequest) -> Result<DocView, ApiError> {
        let outcome = self
            .commit_note_tx(&req.id, |mut ctx| async move {
                let ty = ctx.row.note_type;
                if ty != NoteType::Doc {
                    return Err(refused(format!("note `{}` is `{}`, expected `doc`", ctx.row.id, ty.as_str())));
                }
                if req.ops.is_empty() {
                    return Ok(NoteTxAction::Skip(project_doc_view(&ctx.row.id, &ctx.row.title, &ctx.disk_files)));
                }
                if !ctx.doc.has_doc_blocks()
                    && let Some(bytes) = ctx.disk_files.get("structure/doc.json")
                    && let Ok(text) = std::str::from_utf8(bytes)
                    && let Ok(parsed) = parse_doc_document(text)
                {
                    ctx.doc.sync_doc_blocks(&parsed.blocks).internal_ctx("collab seed doc blocks")?;
                }

                ctx.doc.apply_doc_ops(&req.ops).map_err(|e| refused(format!("doc applyOps: {e}")))?;

                let updated_doc = ctx
                    .doc
                    .export_doc_blocks()
                    .map(|blocks| DocDocument {
                        version: DOC_SCHEMA_VERSION,
                        blocks,
                    })
                    .unwrap_or_default();
                let encoded = serialize_doc_document(&updated_doc).map_err(refused)?;
                super::collab_ops::write_doc_json_entry_only(&ctx.doc, &encoded)?;

                let written_metas = self
                    .storage
                    .write_files(
                        &ctx.row.id,
                        ty,
                        &ctx.row.title,
                        &[NoteFileWriteItem {
                            path: "structure/doc.json".to_owned(),
                            content: encoded.clone(),
                            encoding: Some(NoteFileEncoding::Utf8),
                            mime: Some("application/json".to_owned()),
                            expected_hash: None,
                        }],
                    )
                    .await?;

                let mut meta = super::collab_ops::commit_meta_for_maker(maker, req.summary.clone().or_else(|| Some("Apply doc ops".to_owned())), ctx.at);
                if let Some(origin_override) = req.origin.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                    meta.origin = origin_override.to_owned();
                }
                let record_human_touched = is_user_actor(&meta.author);

                ctx.disk_files.insert("structure/doc.json".to_owned(), encoded.into_bytes());
                let view = project_doc_view(&ctx.row.id, &ctx.row.title, &ctx.disk_files);

                Ok(NoteTxAction::commit(
                    NoteTxCommit::with_commit(ctx.doc, ctx.disk_files, meta)
                        .written(written_metas)
                        .human_touched(record_human_touched),
                    view,
                ))
            })
            .await?;
        Ok(outcome.into_value())
    }
}
