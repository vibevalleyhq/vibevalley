//! Note lifecycle mutations: creation, versioning, metadata/tree updates, cover, and deletion.

use std::collections::HashSet;

use vibevalley_core::SliceMask;
use vibevalley_core::error::ApiResultExt as _;
use vibevalley_protocol::{
    ApiError, Note as Wire, NoteCover, NoteCoverSetRequest, NoteEvent, NoteFileEncoding, NoteFileWriteItem, NoteFileWriteRequest, NoteRequest,
    NoteTreeMoveRequest, NoteType, NoteUpdateRequest, NoteVersionRequest,
};

use super::collab_ops::{commit_meta_for_maker, export_doc_snapshot, guess_mime, ingest_files_into_doc, upsert_file_for_write};
use super::commit_tx::{NoteTxAction, NoteTxCommit};
use super::{Maker, NOTE_USER_ORIGIN, NoteManager, new_id};
use crate::collab::{CollabDoc, CommitMeta, encode_frontiers};
use crate::store_types::{NewNote, NewVersion, NoteCreateCommit, NoteMetaUpdate};
use crate::{extract_note_preview, starter, type_spec};

impl NoteManager {
    /// Saves, repositions, or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture).
    pub async fn set_cover_async(&self, req: &NoteCoverSetRequest) -> Result<Option<NoteCover>, ApiError> {
        let cover = self
            .commit_note_tx(&req.id, |ctx| async move {
                let ty = ctx.row.note_type;
                let mutation = self.storage.mutate_cover_async(&ctx.row.id, ty, &ctx.row.title, ctx.row.seq, req).await?;
                if !mutation.touched_directory {
                    return Ok(NoteTxAction::Skip(mutation.cover));
                }
                let fresh_disk = self.storage.read_all_raw_async(&ctx.row.id, None).await?;
                for m in &mutation.written_files {
                    if let Some(bytes) = fresh_disk.get(&m.path) {
                        upsert_file_for_write(&ctx.doc, &m.path, &m.mime, bytes)?;
                    }
                }
                for del in &mutation.deleted_files {
                    let _ = ctx.doc.entry_delete(del);
                }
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
                    at: ctx.at,
                };
                Ok(NoteTxAction::commit(
                    NoteTxCommit::with_commit(ctx.doc, fresh_disk, meta)
                        .written(mutation.written_files)
                        .deleted(mutation.deleted_files),
                    mutation.cover,
                ))
            })
            .await?
            .into_value();
        self.host.mark_dirty(SliceMask::COLLAB);
        Ok(cover)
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
        self.cache_created_doc(&id, doc, at);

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

    pub async fn remove_async(&self, id: &str) -> Result<(), ApiError> {
        self.flush_pending_writes_async(id).await;
        let _guard = self.note_lock(id).await;
        let _ = self.row_async(id).await?;
        self.host.delete_note_async(id).await?;
        self.storage.delete_directory_async(id).await?;
        self.invalidate_collab_room(id);
        self.presence_rooms.lock().remove(id);
        Ok(())
    }
}
