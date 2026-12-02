//! Server [`NoteHost`] implementation bridging [`vibevalley_note::service::NoteManager`]
//! onto [`Context`], [`Storage`], and [`Media`].

use std::collections::HashMap;
use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_kit::net::outbound::Fetch;
use vibevalley_kit::task::TaskGroup;
use vibevalley_note::host::{ImportedAttachment, IssueAcceptanceNote, NoteBoxFuture, NoteHost};
use vibevalley_note::store_types::{
    FileChangeRow, NewVersion, NoteCommitInput, NoteCreateCommit, NoteListFilter, NoteMetaUpdate, NoteRow, StoredSuggestion, VersionRow,
};
use vibevalley_protocol::{ApiError, EntityLinkListRequest, EntityLinkListResult, MediaJob, SuggestionStatus};

use super::media::Media;
use crate::context::{ApiResultExt, Context};
use crate::storage::Storage;

pub(super) struct ServerNoteHost {
    pub(super) ctx: Arc<Context>,
    pub(super) storage: Arc<Storage>,
    pub(super) media: Arc<Media>,
}

impl NoteHost for ServerNoteHost {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn clock(&self) -> SharedClock {
        self.ctx.clock.clone()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn download(&self) -> Arc<dyn Fetch> {
        self.ctx.download.clone()
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn get_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<Option<NoteRow>, ApiError>> {
        let id = id.to_owned();
        Box::pin(async move { self.ctx.service.note.get(&id).await.internal_ctx("note") })
    }

    fn list_notes_async(&self, filter: NoteListFilter) -> NoteBoxFuture<'_, Result<Vec<NoteRow>, ApiError>> {
        Box::pin(async move {
            match filter {
                NoteListFilter::All { note_type, limit } => self.ctx.service.note.list(note_type, limit).await.internal_ctx("note"),
                NoteListFilter::InChannel { channel, note_type } => self.ctx.service.note.list_in_channel(&channel, note_type).await.internal_ctx("note"),
                NoteListFilter::ForIssue { issue_id, note_type } => self.ctx.service.note.list_for_issue(&issue_id, note_type).await.internal_ctx("note"),
                NoteListFilter::Children { parent_id, note_type } => {
                    self.ctx.service.note.list_children(parent_id.as_deref(), note_type).await.internal_ctx("note")
                }
            }
        })
    }

    fn list_versions_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Vec<VersionRow>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.versions(&note_id).await.internal_ctx("note") })
    }

    fn versions_by_note_ids_async(&self, note_ids: &[String]) -> NoteBoxFuture<'_, Result<HashMap<String, Vec<VersionRow>>, ApiError>> {
        let note_ids = note_ids.to_vec();
        Box::pin(async move { self.ctx.service.note.versions_by_note_ids(&note_ids).await.internal_ctx("note") })
    }

    fn get_version_async(&self, note_id: &str, version: i64) -> NoteBoxFuture<'_, Result<Option<VersionRow>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.version(&note_id, version).await.internal_ctx("note") })
    }

    fn delete_note_async(&self, id: &str) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let id = id.to_owned();
        Box::pin(async move { self.ctx.service.note.delete(&id).await.internal_ctx("note") })
    }

    fn collab_snapshot_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<Option<Vec<u8>>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.collab_snapshot(&note_id).await.internal_ctx("note") })
    }

    fn upsert_collab_snapshot_async(&self, note_id: &str, snapshot: &[u8], at: i64) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let note_id = note_id.to_owned();
        let snapshot = snapshot.to_vec();
        Box::pin(async move { self.ctx.service.note.upsert_collab_snapshot(&note_id, &snapshot, at).await.internal_ctx("note") })
    }

    fn file_changes_after_async(&self, note_id: &str, after_seq: i64, limit: i64) -> NoteBoxFuture<'_, Result<Vec<FileChangeRow>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.file_changes_after(&note_id, after_seq, limit).await.internal_ctx("note") })
    }

    fn stored_suggestions_async(&self, note_id: &str, limit: i64) -> NoteBoxFuture<'_, Result<Vec<StoredSuggestion>, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move { self.ctx.service.note.stored_suggestions(&note_id, limit).await.internal_ctx("note") })
    }

    fn stored_suggestion_async(&self, suggestion_id: &str) -> NoteBoxFuture<'_, Result<Option<StoredSuggestion>, ApiError>> {
        let suggestion_id = suggestion_id.to_owned();
        Box::pin(async move { self.ctx.service.note.stored_suggestion(&suggestion_id).await.internal_ctx("note") })
    }

    fn add_suggestion_async(&self, sug: &StoredSuggestion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let sug = sug.clone();
        Box::pin(async move { self.ctx.service.note.add_suggestion(&sug).await.internal_ctx("note") })
    }

    fn resolve_suggestion_async(&self, id: &str, status: SuggestionStatus, at: i64, resolved_by: &str) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        let id = id.to_owned();
        let resolved_by = resolved_by.to_owned();
        Box::pin(async move {
            self.ctx
                .service
                .note
                .resolve_suggestion(&id, status, at, &resolved_by)
                .await
                .internal_ctx("note")
        })
    }

    fn list_entity_links_async(&self, req: &EntityLinkListRequest) -> NoteBoxFuture<'_, Result<EntityLinkListResult, ApiError>> {
        let req = req.clone();
        Box::pin(async move { self.ctx.service.link.list_for_entity(&req).await.internal_ctx("note") })
    }

    fn create_note_async(&self, commit: NoteCreateCommit) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.create_note_commit(commit).await.internal_ctx("note") })
    }

    fn commit_note_edit_async(&self, commit: NoteCommitInput) -> NoteBoxFuture<'_, Result<bool, ApiError>> {
        Box::pin(async move { self.ctx.service.commit_note_edit(commit).await.internal_ctx("note") })
    }

    fn add_note_version_async(&self, ver: NewVersion) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.add_note_version(ver).await.internal_ctx("note") })
    }

    fn update_note_meta_async(&self, update: NoteMetaUpdate) -> NoteBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.update_note_meta(update).await })
    }

    fn resolve_issue_ref_async(&self, issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<String>, ApiError>> {
        let issue_ref = issue_ref.to_owned();
        Box::pin(async move { self.ctx.service.issue.resolve_id_or_number(&issue_ref).await.internal_ctx("note") })
    }

    fn issue_acceptance_note_async(&self, issue_ref: &str) -> NoteBoxFuture<'_, Result<Option<IssueAcceptanceNote>, ApiError>> {
        let issue_ref = issue_ref.to_owned();
        Box::pin(async move {
            Ok(self
                .ctx
                .service
                .issue
                .get_by_ref(&issue_ref)
                .await
                .internal_ctx("note")?
                .map(|iss| (iss.number, iss.acceptance_note_id)))
        })
    }

    fn is_acceptance_note_dispatched_async(&self, note_id: &str) -> NoteBoxFuture<'_, Result<bool, ApiError>> {
        let note_id = note_id.to_owned();
        Box::pin(async move {
            Ok(self
                .ctx
                .service
                .issue
                .find_by_acceptance_note_id(&note_id)
                .await
                .internal_ctx("note")?
                .is_some_and(|issue| issue.executions().next().is_some()))
        })
    }

    fn issue_repo_async(&self, issue_id: &str) -> NoteBoxFuture<'_, Result<Option<Option<String>>, ApiError>> {
        let issue_id = issue_id.to_owned();
        Box::pin(async move { Ok(self.ctx.service.issue.get(&issue_id).await.internal_ctx("note")?.map(|iss| iss.repo)) })
    }

    fn read_attachment_for_import_async(&self, attachment_id: &str) -> NoteBoxFuture<'_, Result<Option<ImportedAttachment>, ApiError>> {
        let attachment_id = attachment_id.to_owned();
        Box::pin(async move {
            let Some(att) = self.storage.by_id_async(&attachment_id).await? else {
                return Ok(None);
            };
            let (_mime, bytes) = self.storage.read_attachment_bytes(&attachment_id).await?;
            Ok(Some((att.name, bytes)))
        })
    }

    fn media_job_async(&self, job_id: &str) -> NoteBoxFuture<'_, Result<MediaJob, ApiError>> {
        let job_id = job_id.to_owned();
        Box::pin(async move { self.media.get_async(&job_id).await })
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
    use vibevalley_note::collab::{CollabDoc, CommitMeta, VersionVector};
    use vibevalley_protocol::{NoteCollabExportRequest, NoteCollabImportRequest, NoteRequest, NoteType};

    use crate::context::{Context, Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
    use crate::note::{Maker, Manager, NOTE_USER_ORIGIN};
    use crate::service::Service;
    use crate::setting::{Setting, SettingConfig};
    use crate::storage::Storage;

    #[tokio::test]
    async fn server_note_manager_flushes_dirty_collab_rooms_on_lifecycle_shutdown() {
        let dir = tempfile::tempdir().unwrap();
        let home = dir.path().join("home");
        tokio::fs::create_dir_all(&home).await.unwrap();

        let service = Service::open(&home).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let ctx = Arc::new(Context::new(
            service.clone(),
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            vibevalley_kit::core::time::system_clock(),
            Arc::new(Http),
            Arc::new(PublicDownload),
        ));
        let setting = Setting::open_async(SettingConfig {
            home: home.clone(),
            work_root: dir.path().join("work"),
            version: "test".into(),
            deepseek_api_key: Default::default(),
            github_token: None,
            storage_backend: None,
        })
        .await;
        let storage = Storage::open_async(&home, ctx.clone()).await.unwrap();
        let note = Manager::open_async(ctx.clone(), setting, storage).await.unwrap();
        note.set_stream_batch_window(Duration::ZERO);

        let user = Maker {
            from: NOTE_USER_ORIGIN.into(),
            by: NOTE_USER_ORIGIN.into(),
            run: None,
        };
        let created = note
            .create_async(
                &user,
                &NoteRequest {
                    title: "Server Shutdown Flush".into(),
                    note_type: NoteType::Doc,
                    markdown: Some("# Hello".into()),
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
            .unwrap();

        let exp = note
            .collab_export_async(&NoteCollabExportRequest {
                id: created.id.clone(),
                version_vector: None,
            })
            .await
            .unwrap();
        let peer = CollabDoc::from_snapshot(&BASE64.decode(&exp.update).unwrap()).unwrap();
        peer.text_update_diff("ephemeral_shutdown_probe", "persisted-on-close").unwrap();
        peer.commit(&CommitMeta::user("user", Some("probe".into()), ctx.now())).unwrap();
        let update_b64 = BASE64.encode(peer.export_updates_since(&VersionVector::new()).unwrap());

        let _ = note
            .collab_import_async(
                &user,
                &NoteCollabImportRequest {
                    id: created.id.clone(),
                    update: update_b64,
                    client_version_vector: None,
                    origin: Some("user".into()),
                    summary: None,
                },
            )
            .await
            .unwrap();
        assert_eq!(note.collab_cache_stats().dirty_rooms, 1);

        // Lifecycle shutdown must invoke the registered `note.collab_flush` hook before DB closes.
        let _ = ctx.kit.lifecycle.shutdown_all(&ctx.task, Duration::from_secs(2), Duration::from_secs(2)).await;
        assert_eq!(note.collab_cache_stats().dirty_rooms, 0);

        let persisted = service.note.collab_snapshot(&created.id).await.unwrap().expect("persisted snapshot");
        let reloaded = CollabDoc::from_snapshot(&persisted).unwrap();
        assert_eq!(reloaded.text_get("ephemeral_shutdown_probe").as_deref(), Some("persisted-on-close"));

        note.close();
        service.close().await;
    }
}
