//! Directory-level note file operations: list, get, batched/atomic write, and delete.

use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ApiError, BizCode, NoteFileContent, NoteFileDeleteRequest, NoteFileDeleteResult, NoteFileEncoding, NoteFileGetRequest, NoteFileListRequest,
    NoteFileListResult, NoteFileWriteRequest, NoteFileWriteResult, Suggestion, SuggestionChange,
};

use super::collab_ops::{BatchKey, sha256_hex_bytes, upsert_asset_ref, upsert_file_for_write};
use super::commit_tx::{NoteTxAction, NoteTxCommit, NoteTxOutcome, apply_origin_override};
use super::{Maker, NoteManager, is_user_actor, new_id, refused};
use crate::collab::CommitMeta;
use crate::store_types::StoredSuggestion;
use crate::{parse_manifest, validate_deletable_path, validate_note_path};

impl NoteManager {
    pub async fn list_files(&self, req: &NoteFileListRequest) -> Result<NoteFileListResult, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let row = self.row(&req.id).await?;
        let files = self.storage.list_files(&row.id, req.prefix.as_deref()).await?;
        Ok(NoteFileListResult {
            note_id: row.id,
            seq: row.seq,
            files,
        })
    }

    pub async fn get_file(&self, req: &NoteFileGetRequest) -> Result<NoteFileContent, ApiError> {
        if req.version.is_none() {
            self.flush_pending_writes(&req.id).await;
        }
        let row = self.row(&req.id).await?;
        let storage_id = match req.version {
            Some(ver) => {
                let v = self.host.get_version(&row.id, ver).await?.ok_or_else(|| {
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
        self.storage.read_file(&row.id, &row.title, &req.path, storage_id.as_deref()).await
    }

    pub async fn write_files_with_meta(&self, maker: &Maker, req: &NoteFileWriteRequest, meta: &CommitMeta) -> Result<NoteFileWriteResult, ApiError> {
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
                this.flush_batch_bucket(&key).await;
            } else if is_new {
                this.spawn_batch_flush_timer(key, window);
            }
            return rx
                .await
                .unwrap_or_else(|_| Err(ApiError::new(BizCode::ServiceUnavailable, "note batch cancelled")));
        }

        self.flush_batch_bucket(&key).await;
        let normalized_req = NoteFileWriteRequest {
            id: req.id.clone(),
            files: normalized_items,
            origin: Some(effective_meta.origin.clone()),
            summary: effective_meta.summary.clone(),
            announce: req.announce,
        };
        self.execute_write_files_now(maker, &normalized_req, &effective_meta).await
    }

    pub(super) async fn execute_write_files_now(&self, maker: &Maker, req: &NoteFileWriteRequest, meta: &CommitMeta) -> Result<NoteFileWriteResult, ApiError> {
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

        let outcome = self
            .commit_note_tx_inner(&req.id, |ctx| async move {
                let ty = ctx.row.note_type;
                let human_touched: std::collections::HashSet<&str> = ctx
                    .row
                    .human_touched_paths
                    .iter()
                    .map(String::as_str)
                    .filter(|p| *p != "manifest.json")
                    .collect();
                let is_agent = !is_user_actor(&maker.by) && !req.origin.as_deref().is_some_and(is_user_actor);
                let mut direct_items = Vec::new();
                let mut diverted_suggestions = Vec::new();

                for item in normalized_items {
                    if is_agent && human_touched.contains(item.path.as_str()) && item.encoding != Some(NoteFileEncoding::Base64) {
                        let current_hash = ctx.disk_files.get(&item.path).map(|b| sha256_hex_bytes(b));
                        let sug = Suggestion {
                            id: new_id("sug"),
                            note_id: ctx.row.id.clone(),
                            path: item.path.clone(),
                            author: maker.by.clone(),
                            base_rev: ctx.row.seq,
                            base_hash: current_hash,
                            change: SuggestionChange {
                                content: Some(item.content.clone()),
                                patch: None,
                                target: None,
                                delete: None,
                                summary: req.summary.clone().or_else(|| meta.summary.clone()),
                            },
                            status: vibevalley_protocol::SuggestionStatus::Open,
                            created_at: ctx.at,
                            resolved_at: None,
                            resolved_by: None,
                            cursor_start: None,
                            cursor_end: None,
                            start_offset: None,
                            end_offset: None,
                        };
                        self.host
                            .add_suggestion(&StoredSuggestion {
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
                    let all = self.host.stored_suggestions(&ctx.row.id, 1000).await?.into_iter().map(|s| s.wire).collect();
                    self.emit_suggestions(&ctx.row.id, all);
                }

                if direct_items.is_empty() {
                    return Ok(NoteTxAction::Skip(NoteFileWriteResult {
                        note_id: ctx.row.id,
                        seq: ctx.row.seq,
                        files: vec![],
                        frontiers: None,
                        suggestions: (!diverted_suggestions.is_empty()).then_some(diverted_suggestions),
                    }));
                }

                for item in &mut direct_items {
                    if item.path == "structure/base.json" && item.encoding != Some(NoteFileEncoding::Base64) {
                        let settled = self
                            .settle_acceptance_file(maker, &ctx.row.id, ty, &ctx.disk_files, Some(item.content.as_bytes()))
                            .await?;
                        if let Some(settled) = settled {
                            item.content = settled;
                        }
                    }
                }
                let written_metas = self.storage.write_files(&ctx.row.id, ty, &ctx.row.title, &direct_items).await?;

                let mut fresh_disk = ctx.disk_files;
                let mut saw_manifest = false;
                for m in &written_metas {
                    if m.path == "manifest.json" {
                        saw_manifest = true;
                    }
                    if m.path.starts_with("asset/") {
                        upsert_asset_ref(&ctx.doc, &m.path, &m.mime, &m.hash)?;
                    } else if let Some(bytes) = self.storage.read_raw_entry(&ctx.row.id, &m.path).await? {
                        upsert_file_for_write(&ctx.doc, &m.path, &m.mime, &bytes)?;
                        fresh_disk.insert(m.path.clone(), bytes);
                    }
                }
                if !saw_manifest && let Some(manifest_bytes) = self.storage.read_raw_entry(&ctx.row.id, "manifest.json").await? {
                    fresh_disk.insert("manifest.json".to_string(), manifest_bytes);
                }

                let mut effective_meta = meta.clone();
                apply_origin_override(&mut effective_meta, req.origin.as_deref());
                if req.summary.is_some() {
                    effective_meta.summary = req.summary.clone();
                }
                let record_human_touched = is_user_actor(&effective_meta.author);

                let new_title = if written_metas.iter().any(|m| m.path == "manifest.json")
                    && let Some(m_bytes) = fresh_disk.get("manifest.json")
                    && let Ok(m_str) = std::str::from_utf8(m_bytes)
                    && let Ok(manifest) = parse_manifest(m_str)
                    && !manifest.title.trim().is_empty()
                {
                    let trimmed = manifest.title.trim().to_string();
                    (trimmed != ctx.row.title).then_some(trimmed)
                } else {
                    None
                };

                Ok(NoteTxAction::commit(
                    NoteTxCommit::with_commit(ctx.doc, fresh_disk, effective_meta)
                        .title(new_title)
                        .human_touched(record_human_touched)
                        .written(written_metas),
                    (ctx.row.id, diverted_suggestions),
                ))
            })
            .await?;

        match outcome {
            NoteTxOutcome::Committed(edit, (note_id, diverted_suggestions)) => Ok(NoteFileWriteResult {
                note_id,
                seq: edit.seq,
                files: edit.files,
                frontiers: Some(edit.frontiers),
                suggestions: (!diverted_suggestions.is_empty()).then_some(diverted_suggestions),
            }),
            NoteTxOutcome::Skipped(result) => Ok(result),
        }
    }

    pub async fn delete_file_with_meta(&self, maker: &Maker, req: &NoteFileDeleteRequest, meta: &CommitMeta) -> Result<NoteFileDeleteResult, ApiError> {
        validate_deletable_path(&req.path).map_err(refused)?;
        let path = req.path.trim().to_string();

        let outcome = self
            .commit_note_tx(&req.id, |ctx| async move {
                let ty = ctx.row.note_type;
                if path == "structure/base.json" {
                    self.settle_acceptance_file(maker, &ctx.row.id, ty, &ctx.disk_files, None).await?;
                }
                self.storage.delete_file(&ctx.row.id, ty, &ctx.row.title, &path).await?;
                let _ = ctx.doc.entry_delete(&path);

                let mut effective_meta = meta.clone();
                apply_origin_override(&mut effective_meta, req.origin.as_deref());
                if req.summary.is_some() {
                    effective_meta.summary = req.summary.clone();
                }
                let fresh_disk = self.storage.read_structure_files(&ctx.row.id, None).await?;

                Ok(NoteTxAction::<_, std::convert::Infallible>::commit(
                    NoteTxCommit::with_commit(ctx.doc, fresh_disk, effective_meta).deleted(vec![path.clone()]),
                    (ctx.row.id, path),
                ))
            })
            .await?;

        match outcome {
            NoteTxOutcome::Committed(edit, (note_id, path)) => Ok(NoteFileDeleteResult {
                note_id,
                seq: edit.seq,
                path,
                frontiers: Some(edit.frontiers),
            }),
            NoteTxOutcome::Skipped(never) => match never {},
        }
    }
}
