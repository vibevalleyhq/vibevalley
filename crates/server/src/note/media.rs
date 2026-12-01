//! Thin server-side [`MediaHost`] adapter wiring [`vibevalley_media::Media`]
//! and [`vibevalley_media::Library`] to [`Context`], [`Setting`], and [`Storage`].

use std::io::Cursor;
use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_i18n::t;
use vibevalley_kit::net::outbound::Fetch;
use vibevalley_kit::task::TaskGroup;
pub use vibevalley_media::{AddedBy, Library, Media, MediaAnnouncement, png, validate, vendor};
use vibevalley_media::{AdmitOutcome, MediaBoxFuture, MediaHost, MediaJobAdmit, MediaJobPatch};
use vibevalley_protocol::{
    ApiError, Attachment, AttachmentFile, BizCode, LibraryItem, LibraryListRequest, LibraryOrigin, MediaInput, MediaInputRequest, MediaJobRow, Millis,
    ProviderScene, SceneAccount,
};

use crate::context::{Context, internal_ctx};
use crate::setting::{Setting, Use};
use crate::storage::Storage;

struct ServerMediaHost {
    ctx: Arc<Context>,
    setting: Arc<Setting>,
    storage: Arc<Storage>,
}

fn db_err(scope: &'static str, err: impl std::fmt::Display) -> ApiError {
    internal_ctx(scope, err)
}

impl MediaHost for ServerMediaHost {
    fn now(&self) -> Millis {
        self.ctx.now()
    }

    fn task_group(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn http(&self) -> Arc<dyn Fetch> {
        self.ctx.http.clone()
    }

    fn download(&self) -> Arc<dyn Fetch> {
        self.ctx.download.clone()
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn scene_account(&self, scene: ProviderScene) -> Option<SceneAccount> {
        self.setting.providers().account(Use::from_scene(scene))
    }

    fn connection_account(&self, connection: &str, model: &str) -> Option<SceneAccount> {
        self.setting.providers().account_on(connection, model)
    }

    fn get_input(&self, id: String) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move { self.storage.get_input_async(&id).await })
    }

    fn input_content(&self, id: String) -> MediaBoxFuture<'_, Result<AttachmentFile, ApiError>> {
        Box::pin(async move { self.storage.input_content_async(&id).await })
    }

    fn create_input(&self, req: MediaInputRequest) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move { self.storage.create_input_async(&req).await })
    }

    fn upload_input(&self, id: String, bytes: Vec<u8>) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move { self.storage.upload_input_async(&id, Box::new(Cursor::new(bytes))).await })
    }

    fn adopt_input(&self, attachment_id: String) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move { self.storage.adopt_input_async(&attachment_id).await })
    }

    fn pin_inputs(&self, ids: Vec<String>, job_id: String) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.storage.pin_inputs_async(&ids, &job_id).await })
    }

    fn release_input_pins(&self, job_id: String) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.storage.release_input_pins_async(&job_id).await })
    }

    fn delete_input(&self, id: String) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.storage.delete_input_async(&id).await })
    }

    fn keep_attachment(&self, bytes: Vec<u8>, name: String, content_type: String) -> MediaBoxFuture<'_, Result<Attachment, ApiError>> {
        Box::pin(async move { self.storage.keep_async(bytes, name, content_type).await })
    }

    fn require_attachment(&self, id: String) -> MediaBoxFuture<'_, Result<Attachment, ApiError>> {
        Box::pin(async move {
            let mut found = self.storage.of_async(std::slice::from_ref(&id)).await?;
            found.pop().ok_or_else(|| ApiError::new(BizCode::NotFound, format!("missing attachment {id}")))
        })
    }

    fn find_media_job(&self, id: String) -> MediaBoxFuture<'_, Result<Option<MediaJobRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.note.find_media_job(&id).await.map_err(|e| db_err("media job storage", e)) })
    }

    fn list_recent_media_jobs(&self, limit: u64) -> MediaBoxFuture<'_, Result<Vec<MediaJobRow>, ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .note
                .list_recent_media_jobs(limit)
                .await
                .map_err(|e| db_err("media job storage", e))
        })
    }

    fn list_media_jobs_by_phases(&self, phases: &'static [&'static str], oldest_first: bool) -> MediaBoxFuture<'_, Result<Vec<MediaJobRow>, ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .note
                .list_media_jobs_by_phases(phases, oldest_first)
                .await
                .map_err(|e| db_err("media job storage", e))
        })
    }

    fn mutate_media_job<'a>(
        &'a self,
        id: String,
        active_phases: &'static [&'static str],
        max_admitted: i64,
        patch: MediaJobPatch<'a>,
    ) -> MediaBoxFuture<'a, Result<bool, ApiError>> {
        Box::pin(async move {
            let tx = self.ctx.service.begin_tx().await.map_err(|e| db_err("media job storage", e))?;
            let outcome: Result<bool, ApiError> = async {
                let Some(existing) = self
                    .ctx
                    .service
                    .note
                    .find_media_job_in_tx(&tx, &id)
                    .await
                    .map_err(|e| db_err("media job storage", e))?
                else {
                    return Ok(false);
                };
                let Some((updated, check_cap)) = patch(existing)? else {
                    return Ok(false);
                };
                if check_cap {
                    let count = self
                        .ctx
                        .service
                        .note
                        .count_media_jobs_in_phases_in_tx(&tx, active_phases)
                        .await
                        .map_err(|e| db_err("media job storage", e))?;
                    if count as i64 >= max_admitted {
                        return Err(ApiError::new(BizCode::MediaRefused, t("server.media.busy", &[])));
                    }
                }
                self.ctx
                    .service
                    .note
                    .save_media_job_in_tx(&tx, &updated)
                    .await
                    .map_err(|e| db_err("media job storage", e))?;
                Ok(true)
            }
            .await;
            match outcome {
                Ok(changed) => {
                    self.ctx.service.commit_tx(tx).await.map_err(|e| db_err("media job storage", e))?;
                    Ok(changed)
                }
                Err(err) => {
                    let _ = self.ctx.service.rollback_tx(tx).await;
                    Err(err)
                }
            }
        })
    }

    fn admit_media_job<'a>(
        &'a self,
        id: String,
        active_phases: &'static [&'static str],
        max_admitted: i64,
        decide: MediaJobAdmit<'a>,
    ) -> MediaBoxFuture<'a, Result<(MediaJobRow, bool), ApiError>> {
        Box::pin(async move {
            let tx = self.ctx.service.begin_tx().await.map_err(|e| db_err("media job storage", e))?;
            let outcome: Result<(MediaJobRow, bool), ApiError> = async {
                let existing = self
                    .ctx
                    .service
                    .note
                    .find_media_job_in_tx(&tx, &id)
                    .await
                    .map_err(|e| db_err("media job storage", e))?;
                match decide(existing)? {
                    AdmitOutcome::Existing(old) => Ok((old, false)),
                    AdmitOutcome::Admit { row, pin_input_ids } => {
                        let count = self
                            .ctx
                            .service
                            .note
                            .count_media_jobs_in_phases_in_tx(&tx, active_phases)
                            .await
                            .map_err(|e| db_err("media job storage", e))?;
                        if count as i64 >= max_admitted {
                            return Err(ApiError::new(BizCode::MediaRefused, t("server.media.busy", &[])));
                        }
                        if !pin_input_ids.is_empty() {
                            self.storage.pin_inputs_in_tx(&tx, &pin_input_ids, &row.id).await?;
                        }
                        self.ctx
                            .service
                            .note
                            .save_media_job_in_tx(&tx, &row)
                            .await
                            .map_err(|e| db_err("media job storage", e))?;
                        Ok((row, true))
                    }
                }
            }
            .await;
            match outcome {
                Ok(res) => {
                    self.ctx.service.commit_tx(tx).await.map_err(|e| db_err("media job storage", e))?;
                    Ok(res)
                }
                Err(err) => {
                    let _ = self.ctx.service.rollback_tx(tx).await;
                    Err(err)
                }
            }
        })
    }

    fn find_library_item(&self, id: String) -> MediaBoxFuture<'_, Result<Option<LibraryItem>, ApiError>> {
        Box::pin(async move { self.ctx.service.note.find_library_item(&id).await.map_err(|e| db_err("library", e)) })
    }

    fn keep_library_item(&self, id: String, origin: LibraryOrigin, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .note
                .keep_library_item(&id, &origin, at)
                .await
                .map_err(|e| db_err("library", e))
        })
    }

    fn record_generated_library_item(&self, attachment_id: String, job_id: String, origin: LibraryOrigin, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .note
                .record_generated_library_item(&attachment_id, &job_id, &origin, at)
                .await
                .map_err(|e| db_err("library", e))
        })
    }

    fn list_library_items(&self, req: LibraryListRequest, limit: u64) -> MediaBoxFuture<'_, Result<Vec<LibraryItem>, ApiError>> {
        Box::pin(async move { self.ctx.service.note.list_library_items(&req, limit).await.map_err(|e| db_err("library", e)) })
    }

    fn remove_library_item(&self, id: String, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.note.remove_library_item(&id, at).await.map_err(|e| db_err("library", e)) })
    }
}

pub async fn open_media_and_library_async(ctx: Arc<Context>, setting: Arc<Setting>, storage: Arc<Storage>) -> Result<(Arc<Media>, Arc<Library>), ApiError> {
    let host: Arc<dyn MediaHost> = Arc::new(ServerMediaHost { ctx, setting, storage });
    let media = Media::open_with_host_async(host.clone()).await?;
    let library = Library::open_with_host(host, Some(media.subscribe_job_updates()));
    Ok((media, library))
}
