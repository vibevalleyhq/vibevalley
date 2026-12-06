//! Media library: indexes kept attachments as reusable material from generated
//! media jobs, user chat uploads, and agent-fetched URLs or workspace files.

use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use tokio::sync::broadcast;
use v_core::cache::Cache;
use v_core::sync::CancellationToken;
use v_net::net::outbound::{PublicBytes, PublicDownload, PublicDownloadError};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ATTACHMENT_MAX, Actor, ApiError, BizCode, ChatMessage, JobKind, LibraryAddRequest, LibraryItem, LibraryListRequest, LibraryOrigin,
    LibraryOriginFetchedFrom, MediaAudioJob, MediaJob, MediaPhase, MessageKind, Preview,
};

use crate::MediaHost;

const LIST_MAX: u64 = 500;
const DOWNLOAD: Duration = Duration::from_secs(60);
const RECORDED_JOBS_CACHE_CAP: usize = 512;

fn refused(text: impl Into<String>) -> ApiError {
    ApiError::new(BizCode::LibraryRefused, text.into())
}

/// Who puts a file into the library: the user (existing attachment upload only)
/// or an agent (URL download or path inside its working directory).
#[derive(Debug, Clone)]
pub enum AddedBy {
    User,
    Agent {
        agent: String,
        session: Option<String>,
        dir: Option<PathBuf>,
    },
}

fn type_of_name(name: &str) -> &'static str {
    let ext = if name.contains('.') {
        name.rsplit('.').next().unwrap_or("").to_lowercase()
    } else {
        String::new()
    };
    match ext.as_str() {
        "png" => "image/png",
        "jpg" | "jpeg" => "image/jpeg",
        "gif" => "image/gif",
        "webp" => "image/webp",
        "svg" => "image/svg+xml",
        "mp3" => "audio/mpeg",
        "wav" => "audio/wav",
        "m4a" => "audio/mp4",
        "flac" => "audio/flac",
        "ogg" => "audio/ogg",
        "mp4" => "video/mp4",
        "mov" => "video/quicktime",
        "webm" => "video/webm",
        "pdf" => "application/pdf",
        "txt" => "text/plain",
        "md" => "text/markdown",
        "csv" => "text/csv",
        "json" => "application/json",
        "html" => "text/html",
        _ => "application/octet-stream",
    }
}

fn given(text: &Option<String>) -> Option<&str> {
    text.as_deref().filter(|t| !t.trim().is_empty())
}

/// Media library service indexing attachments from chat, media jobs, and agent imports.
pub struct Library {
    host: Arc<dyn MediaHost>,
    cancel: CancellationToken,
    recorded_jobs: Cache<(String, String), ()>,
}

impl Library {
    pub fn open_with_host(host: Arc<dyn MediaHost>, media_jobs: Option<broadcast::Receiver<Vec<MediaJob>>>) -> Arc<Self> {
        let cancel = host.task_group().child_token();
        let store = Arc::new(Self {
            host: host.clone(),
            cancel: cancel.clone(),
            recorded_jobs: Cache::new(RECORDED_JOBS_CACHE_CAP),
        });

        if let Some(rx) = media_jobs {
            let weak = Arc::downgrade(&store);
            let task_cancel = cancel;
            v_core::broadcast::subscribe("library.media_jobs", rx)
                .cancel(task_cancel)
                .on_lag_sync(|_| true)
                .spawn_on(host.task_group(), move |jobs| {
                    let weak = weak.clone();
                    async move {
                        let Some(l) = weak.upgrade() else { return false };
                        if let Err(e) = l.record_made(&jobs).await {
                            tracing::warn!(error = %e.message, "library recording failed");
                        }
                        true
                    }
                });
        }

        store
    }

    pub fn close(&self) {
        self.cancel.cancel();
    }

    async fn found(&self, id: &str) -> Result<LibraryItem, ApiError> {
        self.host
            .find_library_item(id.to_string())
            .await?
            .ok_or_else(|| ApiError::new(BizCode::LibraryNotFound, t("server.library.noItem", &[("id", id.into())])))
    }

    async fn keep(&self, id: &str, origin: &LibraryOrigin, at: i64) -> Result<(), ApiError> {
        self.host.keep_library_item(id.to_string(), origin.clone(), at).await
    }

    /// Records ready media job outputs once per `(attachment_id, source_job_id)`.
    pub async fn record_made(&self, jobs: &[MediaJob]) -> Result<(), ApiError> {
        for job in jobs {
            let Some((id, job_kind, attachment, updated_at)) = ready_made(job) else {
                continue;
            };
            let cache_key = (id.to_string(), attachment.to_string());
            if self.recorded_jobs.get(&cache_key).is_some() {
                continue;
            }
            let origin = LibraryOrigin::Generated { job: id.into(), job_kind };
            self.host
                .record_generated_library_item(attachment.to_string(), id.to_string(), origin, updated_at)
                .await?;
            self.recorded_jobs.put(cache_key, ());
        }
        Ok(())
    }

    /// Indexes attachments from a user chat message.
    pub async fn record_said(&self, message: &ChatMessage) -> Result<(), ApiError> {
        if !matches!(message.actor, Actor::User { .. }) || message.kind != MessageKind::Chat {
            return Ok(());
        }
        let at = message.edited.unwrap_or(message.at);
        for a in &message.attachments {
            let origin = LibraryOrigin::Uploaded {
                channel: Some(message.channel.clone()),
                message: Some(message.id.clone()),
            };
            self.keep(&a.id, &origin, at).await?;
        }
        Ok(())
    }

    pub async fn list(&self, req: &LibraryListRequest) -> Result<Vec<LibraryItem>, ApiError> {
        self.host.list_library_items(req.clone(), LIST_MAX).await
    }

    pub async fn add(&self, req: &LibraryAddRequest, by: &AddedBy) -> Result<LibraryItem, ApiError> {
        let sources = [given(&req.attachment), given(&req.url), given(&req.path)]
            .iter()
            .filter(|s| s.is_some())
            .count();
        if sources != 1 {
            return Err(refused(t("server.library.oneSource", &[])));
        }
        let name = given(&req.name).map(|n| n.trim().to_string()).unwrap_or_default();
        if let Some(id) = given(&req.attachment) {
            if !matches!(by, AddedBy::User) {
                return Err(refused(t("server.library.agentAttachment", &[])));
            }
            let id = id.to_string();
            let at = self.host.now();
            self.host.require_attachment(id.clone()).await?;
            self.keep(&id, &LibraryOrigin::Uploaded { channel: None, message: None }, at).await?;
            return self.found(&id).await;
        }
        let AddedBy::Agent { agent, session, dir } = by else {
            return Err(refused(t("server.library.userFetch", &[])));
        };
        let url = given(&req.url).map(|u| u.trim().to_string());
        let path = req.path.clone().unwrap_or_default();
        let (bytes, found_name, kind) = match &url {
            Some(u) => download(u).await?,
            None => {
                let (bytes, name) = work_file(dir.as_deref(), &path).await?;
                (bytes, name, String::new())
            }
        };
        let at = self.host.now();
        let name = if name.is_empty() { found_name } else { name };
        let kind = if kind.is_empty() { type_of_name(&name).to_string() } else { kind };
        let attachment = self.host.keep_attachment(bytes, name, kind).await?;
        let from = match url {
            Some(url) => LibraryOriginFetchedFrom::Url { url },
            None => LibraryOriginFetchedFrom::Path { path },
        };
        self.keep(
            &attachment.id,
            &LibraryOrigin::Fetched {
                agent: agent.clone(),
                session: session.clone(),
                from,
            },
            at,
        )
        .await?;
        self.found(&attachment.id).await
    }

    pub async fn remove(&self, id: &str) -> Result<(), ApiError> {
        self.found(id).await?;
        self.host.remove_library_item(id.to_string(), self.host.now()).await
    }

    pub async fn preview_remove(&self, id: &str) -> Result<Preview, ApiError> {
        let item = self.found(id).await?;
        Ok(Preview {
            does: vec![t("server.library.preview.remove", &[("name", item.attachment.name.into())])],
        })
    }
}

fn too_big() -> ApiError {
    refused(t("server.library.tooBig", &[("mb", (ATTACHMENT_MAX / 1024 / 1024).into())]))
}

fn map_download_err(address: &str, err: PublicDownloadError) -> ApiError {
    match err {
        PublicDownloadError::BadUrl => refused(t("server.library.badUrl", &[("url", address.into())])),
        PublicDownloadError::Dns(why) => refused(t("server.library.notFetched", &[("url", address.into()), ("why", why.into())])),
        PublicDownloadError::Timeout => refused(t("server.library.slow", &[])),
        PublicDownloadError::HttpStatus(status) => refused(t("server.library.notFetched", &[("url", address.into()), ("why", status.to_string().into())])),
        PublicDownloadError::TooLarge => too_big(),
        PublicDownloadError::Network(why) => refused(t("server.library.notFetched", &[("url", "".into()), ("why", why.into())])),
    }
}

fn downloaded_tuple(fetched: PublicBytes) -> (Vec<u8>, String, String) {
    let host = fetched.url.host_str().unwrap_or("").to_string();
    let segment = fetched.url.path().rsplit('/').next().unwrap_or("");
    let named = percent_encoding::percent_decode_str(segment)
        .decode_utf8()
        .map(std::borrow::Cow::into_owned)
        .unwrap_or_else(|_| segment.to_string());
    (fetched.bytes, if named.is_empty() { host } else { named }, fetched.media_type)
}

async fn download(address: &str) -> Result<(Vec<u8>, String, String), ApiError> {
    let fetched = PublicDownload::get_bytes(address, DOWNLOAD, ATTACHMENT_MAX)
        .await
        .map_err(|e| map_download_err(address, e))?;
    Ok(downloaded_tuple(fetched))
}

/// Reads a regular file inside `dir` (after symlink/path canonicalization), up to `ATTACHMENT_MAX`.
async fn work_file(dir: Option<&Path>, path: &str) -> Result<(Vec<u8>, String), ApiError> {
    let Some(dir) = dir else {
        return Err(refused(t("server.library.noPlace", &[])));
    };
    let unreadable = |e: std::io::Error| refused(t("server.library.unreadable", &[("path", path.into()), ("why", e.to_string().into())]));
    let root = tokio::fs::canonicalize(dir).await.map_err(unreadable)?;
    let full = tokio::fs::canonicalize(root.join(path))
        .await
        .map_err(|_| refused(t("server.library.notFile", &[("path", path.into())])))?;
    if !full.starts_with(&root) {
        return Err(refused(t("server.library.outside", &[("path", path.into())])));
    }
    let info = tokio::fs::metadata(&full).await.map_err(unreadable)?;
    if !info.is_file() {
        return Err(refused(t("server.library.notFile", &[("path", path.into())])));
    }
    if info.len() > ATTACHMENT_MAX as u64 {
        return Err(too_big());
    }
    let bytes = tokio::fs::read(&full).await.map_err(unreadable)?;
    let name = full.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    Ok((bytes, name))
}

fn ready_made(job: &MediaJob) -> Option<(&str, JobKind, &str, i64)> {
    match job {
        MediaJob::MediaImageJob(j) if j.phase == MediaPhase::Ready => Some((&j.id, JobKind::Image, &j.attachment.as_ref()?.id, j.updated_at)),
        MediaJob::MediaSpeechJob(j) if j.phase == MediaPhase::Ready => Some((&j.id, JobKind::Speech, &j.attachment.as_ref()?.id, j.updated_at)),
        MediaJob::MediaAudioJob(MediaAudioJob::Speakers {
            id,
            phase: MediaPhase::Ready,
            attachment: Some(a),
            updated_at,
            ..
        }) => Some((id, JobKind::Speakers, &a.id, *updated_at)),
        MediaJob::MediaAudioJob(MediaAudioJob::VoiceDesign {
            id,
            phase: MediaPhase::Ready,
            attachment: Some(a),
            updated_at,
            ..
        }) => Some((id, JobKind::VoiceDesign, &a.id, *updated_at)),
        MediaJob::MediaAudioJob(MediaAudioJob::Clone {
            id,
            phase: MediaPhase::Ready,
            attachment: Some(a),
            updated_at,
            ..
        }) => Some((id, JobKind::Clone, &a.id, *updated_at)),
        MediaJob::MediaAudioJob(MediaAudioJob::Transcription {
            id,
            phase: MediaPhase::Ready,
            attachment: Some(a),
            updated_at,
            ..
        }) => Some((id, JobKind::Transcription, &a.id, *updated_at)),
        MediaJob::MediaImageJob(_) | MediaJob::MediaUnderstandingJob(_) | MediaJob::MediaSpeechJob(_) | MediaJob::MediaAudioJob(_) => None,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::test_host::FakeMediaHost;

    #[tokio::test]
    async fn generated_item_records_idempotently_and_stays_removed_after_reopen() {
        let home = tempfile::tempdir().unwrap();
        let host = FakeMediaHost::new(home.path().to_path_buf(), v_core::core::time::system_clock());
        let attachment = host
            .keep_attachment(b"image".to_vec(), "image.png".to_string(), "image/png".to_string())
            .await
            .unwrap();
        let job: MediaJob = serde_json::from_value(serde_json::json!({
            "kind":"image","id":"job","prompt":"p","model":"m","connection":"c","revision":1,
            "source":{"kind":"user"},"phase":"ready","phaseText":"","problem":"","canCancel":false,
            "canRetryDownload":false,"createdAt":1,"updatedAt":2,"attachment":attachment
        }))
        .unwrap();

        let library = Library::open_with_host(host.clone(), None);
        library.record_made(std::slice::from_ref(&job)).await.unwrap();
        library.record_made(std::slice::from_ref(&job)).await.unwrap();
        let stored = library.found(&attachment.id).await.unwrap();
        assert_eq!(stored.attachment, attachment);
        assert!(matches!(stored.origin, LibraryOrigin::Generated { ref job, .. } if job == "job"));

        library.remove(&attachment.id).await.unwrap();
        library.close();
        drop(library);

        let library = Library::open_with_host(host.clone(), None);
        library.record_made(&[job]).await.unwrap();
        assert_eq!(library.found(&attachment.id).await.unwrap_err().biz_code, BizCode::LibraryNotFound);
        assert_eq!(std::fs::read(host.attachment_path(&attachment.id)).unwrap(), b"image");

        library.close();
        host.shutdown().await;
    }
}
