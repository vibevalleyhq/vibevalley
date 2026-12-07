//! Media job engine (`Media`): admits up to eight active jobs across all
//! kinds, runs each kind's waiting jobs oldest-first under per-kind concurrency
//! gates, and handles cancel, download retry, resume, release, and restart recovery.

use std::collections::HashMap;
use std::num::NonZeroUsize;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, OnceLock, Weak};
use std::time::Duration;

use serde_json::Value;
use tokio::sync::{Mutex as AsyncMutex, OwnedSemaphorePermit, Semaphore, broadcast};
use v_core::broadcast::Broadcaster;
use v_core::cache::Cache;
use v_core::core::fault::{ErrorClass, Reportable};
use v_core::sync::CancellationToken;
use v_core::sync::{Mutex, MutexGuard};
use v_core::task::Ticker;
use v_core::task::try_blocking;
use v_net::net::outbound::{Fetch, FetchError, Request, public_https};
use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ATTACHMENT_MAX, ApiError, Attachment, BizCode, Caller, IMAGE_MODELS, JsNumber, MediaAudioFormat, MediaAudioJob, MediaAudioMetadata,
    MediaAudioMetadataSource, MediaAudioResult, MediaCleanup, MediaImageJob, MediaImageRequest, MediaInputKind, MediaInputReference, MediaInputRequest,
    MediaJob, MediaSource, MediaSpeakersRequest, MediaSpeechJob, MediaSpeechRequest, MediaUnderstandingJob, MediaVoiceDesignRequest, Millis, Preview,
    ProviderScene,
};

use super::codec::{decode_row, decode_rows, image_announcement, keyed, speech_audio_event, speech_done_event, speech_failed_event, speech_format_event};
use super::remote::RemoteState;
use super::state::{ACTIVE_PHASES, Ask, Held, Phase, Record, RecordUsage, WAITING_PHASES, active, image_view, refused, speech_view};
use super::vendor::{self, Account, Moss, MossBody, Outcome, Task, TaskKind, VendorError};
use super::{AdmitOutcome, MediaAnnouncement, MediaBoxFuture, MediaHost, SpeechClaim, SpeechStreams, Stop};

const ADMITTED: i64 = 8;
const RESULT_MAX: usize = 512_000_000;
const STREAM_MAX: usize = 128 * 1024 * 1024 - 44;
const POLL: Duration = Duration::from_secs(3);
const POLLS: usize = 600;
const DOWNLOAD_TIME: Duration = Duration::from_secs(300);
const HELD_CACHE_CAP: NonZeroUsize = NonZeroUsize::new(256).expect("invariant: 256 is non-zero");

type Kept = (Option<Attachment>, Option<MediaInputReference>, Option<MediaAudioMetadata>);

#[derive(Debug, thiserror::Error)]
enum AssetFetchError {
    #[error(transparent)]
    InvalidUrl(#[from] url::ParseError),
    #[error("not a public https address")]
    NotPublicHttps,
    #[error("{0:?}")]
    Fetch(#[from] FetchError),
    #[error("{status} {media_type}")]
    UnexpectedResponse { status: u16, media_type: String },
    #[error("declared size")]
    DeclaredSize,
    #[error("{0:?}")]
    ReadBody(#[from] VendorError),
    #[error("size")]
    SizeMismatch,
    #[error("blocking task cancelled")]
    BlockingCancelled,
    #[error("not the image asked for")]
    InvalidImage,
    #[error("nothing came")]
    EmptyStream,
    #[error("{}", .0.message)]
    Host(#[from] ApiError),
}

impl Reportable for AssetFetchError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::InvalidUrl(_) | Self::NotPublicHttps | Self::DeclaredSize | Self::SizeMismatch | Self::InvalidImage | Self::EmptyStream => {
                ErrorClass::InvalidInput
            }
            Self::Fetch(_) | Self::UnexpectedResponse { .. } | Self::ReadBody(_) | Self::BlockingCancelled => ErrorClass::Unavailable,
            Self::Host(_) => ErrorClass::Internal,
        }
    }
}

struct Stream {
    tx: tokio::sync::mpsc::Sender<Value>,
    rx: Option<tokio::sync::mpsc::Receiver<Value>>,
}

struct AssetFetchSpec<'a> {
    url: &'a str,
    allowed_mimes: &'a [&'a str],
    timeout: Duration,
    max_bytes: usize,
    require_exact_size: bool,
    stop: &'a Stop,
}

pub(super) struct VendorStream<E> {
    pub(super) rx: tokio::sync::mpsc::Receiver<E>,
    task: tokio::task::JoinHandle<Result<(), vendor::StreamError>>,
}

impl<E> VendorStream<E> {
    pub(super) async fn finish(self, mine_error: bool) -> Result<(), vendor::StreamError> {
        drop(self.rx);
        match self.task.await {
            Ok(res) if !mine_error => res,
            Ok(_) => Err(vendor::StreamError::Mine("stream error".into())),
            Err(_) => Err(vendor::StreamError::Mine("join error".into())),
        }
    }
}

struct KindSemaphores {
    image: Arc<Semaphore>,
    speech: Arc<Semaphore>,
    speakers: Arc<Semaphore>,
    voice_design: Arc<Semaphore>,
    clone: Arc<Semaphore>,
    transcription: Arc<Semaphore>,
    understanding: Arc<Semaphore>,
}

impl KindSemaphores {
    fn new() -> Self {
        Self {
            image: Arc::new(Semaphore::new(1)),
            speech: Arc::new(Semaphore::new(8)),
            speakers: Arc::new(Semaphore::new(8)),
            voice_design: Arc::new(Semaphore::new(8)),
            clone: Arc::new(Semaphore::new(8)),
            transcription: Arc::new(Semaphore::new(8)),
            understanding: Arc::new(Semaphore::new(8)),
        }
    }

    fn for_ask(&self, ask: &Ask) -> Arc<Semaphore> {
        match ask {
            Ask::Image(_) => self.image.clone(),
            Ask::Speech(_) => self.speech.clone(),
            Ask::Speakers(_) => self.speakers.clone(),
            Ask::VoiceDesign(_) => self.voice_design.clone(),
            Ask::Clone(_) => self.clone.clone(),
            Ask::Transcription(_) => self.transcription.clone(),
            Ask::Understanding(_) => self.understanding.clone(),
        }
    }
}

struct Running {
    stop: Stop,
    _permit: OwnedSemaphorePermit,
}

/// Manages media generation, transcription, and understanding jobs.
pub struct Media {
    pub(super) host: Arc<dyn MediaHost>,
    held: Cache<String, Held>,
    runs: Mutex<HashMap<String, Running>>,
    semaphores: KindSemaphores,
    scheduling: AsyncMutex<()>,
    pub(super) cleaning: AsyncMutex<()>,
    pub(super) moss: Moss,
    download: Arc<dyn Fetch>,
    job_updates: Broadcaster<Vec<MediaJob>>,
    announcements: Broadcaster<MediaAnnouncement>,
    closed: AtomicBool,
    me: OnceLock<Weak<Media>>,
    streams: Mutex<HashMap<String, Stream>>,
    cancel: CancellationToken,
    sweeper: Mutex<Option<Ticker>>,
}

impl Media {
    pub async fn open_with_host(host: Arc<dyn MediaHost>) -> Result<Arc<Media>, ApiError> {
        let cancel = host.task_group().child_token();
        let jobs = Arc::new(Media {
            moss: Moss { fetch: host.http() },
            download: host.download(),
            host,
            held: Cache::new(HELD_CACHE_CAP),
            runs: Mutex::default(),
            semaphores: KindSemaphores::new(),
            scheduling: AsyncMutex::new(()),
            cleaning: AsyncMutex::new(()),
            job_updates: Broadcaster::new(64usize),
            announcements: Broadcaster::new(128usize),
            closed: AtomicBool::new(false),
            me: OnceLock::new(),
            streams: Mutex::default(),
            cancel,
            sweeper: Mutex::new(None),
        });
        let _ = jobs.me.set(Arc::downgrade(&jobs));
        jobs.pick_up().await?;
        let recent = jobs.recent().await?;
        jobs.publish().await;
        jobs.schedule().await;
        for r in recent {
            jobs.post_back(&r);
        }
        jobs.sweep_each_minute();
        Ok(jobs)
    }

    pub fn subscribe_job_updates(&self) -> broadcast::Receiver<Vec<MediaJob>> {
        self.job_updates.subscribe()
    }

    pub fn subscribe_announcements(&self) -> broadcast::Receiver<MediaAnnouncement> {
        self.announcements.subscribe()
    }

    fn sweep_each_minute(self: &Arc<Self>) {
        let me = Arc::downgrade(self);
        let ticker = self.host.task_group().every("media.approval.expire", Duration::from_secs(60), move || {
            let me = me.clone();
            async move {
                let Some(jobs) = me.upgrade() else { return false };
                jobs.expire_approvals().await;
                true
            }
        });
        *self.sweeper.lock() = Some(ticker);
    }

    fn runs(&self) -> MutexGuard<'_, HashMap<String, Running>> {
        self.runs.lock()
    }

    async fn read_job(&self, id: &str) -> Result<Option<Record>, ApiError> {
        self.host.find_media_job(id.to_string()).await?.map(decode_row).transpose()
    }

    pub(super) async fn found(&self, id: &str) -> Result<Record, ApiError> {
        self.read_job(id).await?.ok_or_else(|| refused("missing"))
    }

    async fn recent(&self) -> Result<Vec<Record>, ApiError> {
        let rows = self.host.list_recent_media_jobs(100).await?;
        decode_rows(rows)
    }

    async fn waiting_jobs(&self) -> Result<Vec<Record>, ApiError> {
        let rows = self.host.list_media_jobs_by_phases(WAITING_PHASES, true).await?;
        decode_rows(rows)
    }

    async fn active_jobs(&self) -> Result<Vec<Record>, ApiError> {
        let rows = self.host.list_media_jobs_by_phases(ACTIVE_PHASES, false).await?;
        decode_rows(rows)
    }

    pub(super) async fn authorized_jobs(&self) -> Result<Vec<Record>, ApiError> {
        let rows = self.host.list_media_jobs_by_phases(&["authorized"], false).await?;
        decode_rows(rows)
    }

    pub(super) fn now_ms(&self) -> Millis {
        self.host.now()
    }

    async fn publish(&self) {
        match self.recent().await {
            Ok(jobs) => {
                let views: Vec<MediaJob> = jobs.iter().map(Record::view).collect();
                self.job_updates.send(views);
                self.host.mark_dirty(SliceMask::OPS);
            }
            Err(e) => tracing::warn!(error = %e.message, "failed to publish media jobs"),
        }
    }

    pub(super) async fn change<'a>(&self, id: &str, before: &[Phase], patch: impl FnOnce(&mut Record) + Send + 'a) -> Result<bool, ApiError> {
        if self.closed.load(Ordering::SeqCst) {
            return Ok(false);
        }
        let before_vec = before.to_vec();
        let at = self.now_ms();
        let changed = self
            .host
            .mutate_media_job(
                id.to_string(),
                ACTIVE_PHASES,
                ADMITTED,
                Box::new(move |row| {
                    let mut r = decode_row(row)?;
                    if !before_vec.contains(&r.phase) {
                        return Ok(None);
                    }
                    let was_active = active(r.phase);
                    patch(&mut r);
                    let check_cap = !was_active && active(r.phase);
                    r.updated_at = at;
                    Ok(Some((r.to_row()?, check_cap)))
                }),
            )
            .await?;
        if changed {
            self.publish().await;
        }
        Ok(changed)
    }

    pub(super) async fn note<'a>(&self, id: &str, patch: impl FnOnce(&mut Record) + Send + 'a) -> Result<bool, ApiError> {
        self.change(id, &Phase::ALL, patch).await
    }

    pub(super) fn open_for_work(&self) -> Result<(), ApiError> {
        if self.closed.load(Ordering::SeqCst) {
            return Err(ApiError::new(BizCode::ServiceUnavailable, "media closed"));
        }
        Ok(())
    }

    pub(super) async fn known(&self, ask: &Ask, alike: impl FnOnce(&Record) -> bool) -> Result<Option<Record>, ApiError> {
        match self.read_job(ask.id()).await? {
            Some(old) if old.ask != *ask || !alike(&old) => Err(refused("reusedId")),
            old => Ok(old),
        }
    }

    pub(super) async fn admit(&self, mut r: Record, held: Option<Held>) -> Result<Record, ApiError> {
        self.open_for_work()?;
        let (record, admitted) = {
            let _schedule = self.scheduling.lock().await;
            let job_id = r.id().to_string();
            let at = self.now_ms();
            let (row, admitted) = self
                .host
                .admit_media_job(
                    job_id,
                    ACTIVE_PHASES,
                    ADMITTED,
                    Box::new(move |existing| {
                        if let Some(old_row) = existing {
                            let old = decode_row(old_row.clone())?;
                            if old.ask != r.ask
                                || old.source != r.source
                                || old.authorization.as_ref().map(|a| &a.channel) != r.authorization.as_ref().map(|a| &a.channel)
                            {
                                return Err(refused("reusedId"));
                            }
                            return Ok(AdmitOutcome::Existing(old_row));
                        }
                        let pin_input_ids: Vec<String> = r.input.iter().chain(&r.inputs).map(|input| input.id.clone()).collect();
                        r.updated_at = at;
                        Ok(AdmitOutcome::Admit {
                            row: r.to_row()?,
                            pin_input_ids,
                        })
                    }),
                )
                .await?;
            let record = decode_row(row)?;
            if admitted && let Some(held) = held {
                self.hold(record.id(), held);
            }
            (record, admitted)
        };
        if !admitted {
            return Ok(record);
        }
        self.publish().await;
        self.schedule().await;
        Ok(record)
    }

    pub(super) fn hold(&self, id: &str, held: Held) {
        self.held.put(id.to_string(), held);
    }

    pub async fn image(&self, request: MediaImageRequest, source: MediaSource) -> Result<MediaImageJob, ApiError> {
        Moss::validate_image_request(&request).map_err(|_| refused("invalid"))?;
        if let MediaSource::Orchestrator { agent, channel } = &source
            && (agent.is_empty() || channel.is_empty())
        {
            return Err(refused("invalid"));
        }
        self.open_for_work()?;
        let ask = Ask::Image(request);
        if let Some(old) = self.known(&ask, |old| old.source == source).await? {
            return Ok(image_view(&old));
        }
        let Ask::Image(request) = &ask else { unreachable!() };
        let account = self.bound(ProviderScene::Image)?;
        if !IMAGE_MODELS.contains(&account.model.as_str()) {
            return Err(ApiError::new(BizCode::ProviderRefused, t("server.provider.imageModel", &[])));
        }
        let body = Moss::prepare_image(&account.model, request).map_err(|_| refused("invalid"))?;
        let r = Record::new(
            ask,
            source,
            account.connection.clone(),
            account.revision,
            account.model.clone(),
            account.fingerprint.clone(),
            self.now_ms(),
        );
        self.admit(r, Some(Held::Image { account, body })).await.map(|r| image_view(&r))
    }

    pub(super) fn bound(&self, scene: ProviderScene) -> Result<Account, ApiError> {
        let unbound = || {
            let words = match scene {
                ProviderScene::Image => t("server.provider.imageUnbound", &[]),
                ProviderScene::Speech => t("server.provider.speechUnbound", &[]),
                ProviderScene::Understanding => t("server.provider.understandingUnbound", &[]),
                _ => {
                    let capability = t(&format!("server.provider.use.{}", scene.as_str()), &[]);
                    t("server.provider.capabilityUnbound", &[("capability", capability.into())])
                }
            };
            ApiError::new(BizCode::ProviderRefused, words)
        };
        self.host.scene_account(scene).map(keyed).ok_or_else(unbound)
    }

    pub(super) fn on_connection(&self, connection: &str) -> Option<Account> {
        self.host.connection_account(connection, "").map(keyed)
    }

    pub(super) fn account_of(&self, r: &Record) -> Result<Account, ApiError> {
        self.host
            .connection_account(&r.connection, &r.model)
            .map(keyed)
            .filter(|a| a.fingerprint == r.fingerprint)
            .map(|a| Account { revision: r.revision, ..a })
            .ok_or_else(|| refused(r.ask.words().account_changed))
    }

    pub async fn speech(&self, request: MediaSpeechRequest, source: MediaSource) -> Result<MediaSpeechJob, ApiError> {
        self.open_for_work()?;
        let streaming = request.streaming == Some(true);
        if streaming && (!matches!(source, MediaSource::User {}) || request.asynchronous == Some(true) || request.format != MediaAudioFormat::Pcm) {
            return Err(refused("speechInvalid"));
        }
        if streaming && self.streams.lock().len() >= 8 {
            return Err(refused("speechInvalid"));
        }
        let ask = Ask::Speech(request.clone());
        if let Some(old) = self.known(&ask, |old| old.source == source).await? {
            return Ok(speech_view(&old));
        }
        let account = self.bound(ProviderScene::Speech)?;
        if request.connection != account.connection || request.revision != account.revision {
            return Err(refused("speechChanged"));
        }
        let body = Moss::prepare_speech(&account.model, &request.text, &request.voice, request.format.as_str()).map_err(|_| refused("speechInvalid"))?;
        if streaming {
            let (tx, rx) = tokio::sync::mpsc::channel(16);
            self.streams.lock().insert(request.id.clone(), Stream { tx, rx: Some(rx) });
        }
        let r = Record::new(
            ask,
            source,
            account.connection.clone(),
            account.revision,
            account.model.clone(),
            account.fingerprint.clone(),
            self.now_ms(),
        );
        self.admit(r, Some(Held::Speech { account, body })).await.map(|r| speech_view(&r))
    }

    pub(super) fn schedule(&self) -> MediaBoxFuture<'_, ()> {
        Box::pin(async move {
            if self.closed.load(Ordering::SeqCst) {
                return;
            }
            let Some(me) = self.me.get().and_then(Weak::upgrade) else { return };
            let _one = self.scheduling.lock().await;
            let waiting = match self.waiting_jobs().await {
                Ok(w) => w,
                Err(e) => {
                    tracing::warn!(error = %e.message, "failed to load waiting media jobs");
                    return;
                }
            };
            for r in waiting {
                if !r.is_schedulable() {
                    continue;
                }
                let stop = {
                    let mut runs = self.runs();
                    if runs.contains_key(r.id()) {
                        continue;
                    }
                    let Ok(permit) = self.semaphores.for_ask(&r.ask).try_acquire_owned() else {
                        continue;
                    };
                    let stop = Stop::default();
                    runs.insert(
                        r.id().to_string(),
                        Running {
                            stop: stop.clone(),
                            _permit: permit,
                        },
                    );
                    stop
                };
                let id = r.id().to_string();
                let work = me.clone();
                self.host.task_group().spawn_named("media.job.run", async move {
                    work.work(&id, &stop).await;
                    {
                        let mut runs = work.runs();
                        if runs.get(&id).is_some_and(|x| x.stop.same_as(&stop)) {
                            runs.remove(&id);
                        }
                    }
                    work.schedule().await;
                });
            }
        })
    }

    async fn work(self: &Arc<Self>, id: &str, stop: &Stop) {
        let Ok(r) = self.found(id).await else { return };
        match r.phase {
            Phase::Queued => self.generate(r, stop).await,
            Phase::Downloading => self.download(id, stop).await,
            Phase::Generating if r.remote_task.is_some() => self.poll(id, stop).await,
            _ => {}
        }
        self.settle(id).await;
    }

    async fn settle(&self, id: &str) {
        if self.closed.load(Ordering::SeqCst) {
            return;
        }
        if self.found(id).await.is_ok_and(|r| r.ask.is_audio()) {
            self.tidy_audio(id).await;
        }
    }

    async fn generate(self: &Arc<Self>, r: Record, stop: &Stop) {
        let id = r.id().to_string();
        let held = self.held.forget(&id);
        let first = r.initial_work_phase();
        if !matches!(self.change(&id, &[Phase::Queued], |r| r.phase = first).await, Ok(true)) {
            return;
        }
        match (held, &r.ask) {
            (Some(Held::Account(account)), Ask::Understanding(request)) => self.understand(&r, request, &account, stop).await,
            (Some(Held::Account(account)), ask) if ask.is_audio() => self.generate_audio(&r, &account, stop).await,
            (Some(Held::Image { account, body }), Ask::Image(request)) => {
                self.generate_image(&id, request.width, request.height, &account, &body, stop).await;
            }
            (Some(Held::Speech { account, body }), Ask::Speech(request)) => {
                if request.streaming == Some(true) {
                    self.receive(&id, &account, &body, stop).await;
                } else if request.asynchronous == Some(true) {
                    match self.moss.speech_task(&account.key, &body, stop).await {
                        Ok(task) => {
                            let _ = self
                                .change(&id, &[Phase::Generating, Phase::Canceled, Phase::Unknown], |r| r.remote_task = Some(task))
                                .await;
                            self.poll(&id, stop).await;
                        }
                        Err(e) if !stop.aborted() => self.failed(&id, e.outcome).await,
                        Err(_) => {}
                    }
                } else {
                    match self.moss.speech_generate(&account.key, &body, stop).await {
                        Ok(g) if !stop.aborted() => {
                            if self.made(&id, g).await {
                                self.download(&id, stop).await;
                            }
                        }
                        Ok(_) => {}
                        Err(e) if !stop.aborted() => self.failed(&id, e.outcome).await,
                        Err(_) => {}
                    }
                }
            }
            _ => self.failed(&id, Outcome::Unknown).await,
        }
    }

    async fn generate_image(self: &Arc<Self>, id: &str, width: i64, height: i64, account: &Account, body: &MossBody, stop: &Stop) {
        let result = self.moss.image(&account.key, body, width, height, stop).await;
        if stop.aborted() {
            return;
        }
        let moved = match result {
            Ok((url, usage)) => {
                self.change(id, &[Phase::Generating], |r| {
                    r.url = Some(url);
                    r.usage = Some(RecordUsage::Image(usage));
                    r.phase = Phase::Downloading;
                })
                .await
            }
            Err(e) => {
                self.failed(id, e.outcome).await;
                return;
            }
        };
        if matches!(moved, Ok(true)) {
            self.download(id, stop).await;
        }
    }

    pub(super) async fn failed(&self, id: &str, outcome: Outcome) {
        let Ok(r) = self.found(id).await else { return };
        let words = r.ask.words();
        let (phase, key) = match outcome {
            Outcome::Rejected | Outcome::NotSubmitted => (Phase::Failed, words.rejected),
            Outcome::Unknown => (Phase::Unknown, words.unknown),
        };
        let _ = self
            .change(id, &[Phase::Generating], |r| {
                r.phase = phase;
                r.problem = t(&format!("server.media.{key}"), &[]);
            })
            .await;
    }

    pub(super) async fn follow(self: &Arc<Self>, id: &str, key: &str, path: &str, body: &MossBody, stop: &Stop) {
        match self.moss.submit(key, path, body, stop).await {
            Ok(task) => {
                let _ = self
                    .change(id, &[Phase::Generating, Phase::Canceled, Phase::Unknown], |r| r.remote_task = Some(task))
                    .await;
                self.poll(id, stop).await;
            }
            Err(e) if !stop.aborted() => self.failed(id, e.outcome).await,
            Err(_) => {}
        }
    }

    async fn made(&self, id: &str, g: vendor::Generated) -> bool {
        matches!(
            self.change(id, &[Phase::Generating], |r| {
                r.url = Some(g.url);
                r.result_format = MediaAudioFormat::ALL.into_iter().find(|f| f.as_str() == g.format);
                r.content_type = Some(g.content_type);
                r.usage = g.usage.map(RecordUsage::Audio);
                r.phase = Phase::Downloading;
                r.problem.clear();
            })
            .await,
            Ok(true)
        )
    }

    async fn poll(self: &Arc<Self>, id: &str, stop: &Stop) {
        for _ in 0..POLLS {
            if stop.aborted() {
                return;
            }
            let Ok(r) = self.found(id).await else { return };
            let (Some(task), Phase::Generating) = (r.remote_task.clone(), r.phase) else {
                return;
            };
            let Ok(account) = self.account_of(&r) else { break };
            match self.moss.task(&account.key, &task, stop).await {
                Ok(Task::Waiting) => {}
                Ok(Task::Failed) => return self.failed(id, Outcome::Rejected).await,
                Ok(Task::Audio(kind, g)) if r.ask.task() == Some(kind) => {
                    if self.made(id, g).await {
                        self.download(id, stop).await;
                    }
                    return;
                }
                Ok(Task::Transcription { text, segments, usage }) if r.ask.task() == Some(TaskKind::Transcription) => {
                    let _ = self
                        .change(id, &[Phase::Generating], |r| {
                            r.made = Some(MediaAudioResult::Transcription { text, segments });
                            r.usage = usage.map(RecordUsage::Audio);
                            r.phase = Phase::Ready;
                            r.problem.clear();
                        })
                        .await;
                    return;
                }
                Ok(_) => return self.failed(id, Outcome::Unknown).await,
                Err(e) if e.retryable() => {}
                Err(_) => break,
            }
            if stop.wait_timeout(POLL).await {
                return;
            }
        }
        let _ = self
            .change(id, &[Phase::Generating], |r| {
                r.phase = Phase::Unknown;
                r.problem = t(&format!("server.media.{}", r.ask.words().paused), &[]);
            })
            .await;
    }

    async fn download(self: &Arc<Self>, id: &str, stop: &Stop) {
        let Ok(r) = self.found(id).await else { return };
        let (Some(url), Phase::Downloading) = (r.url.clone(), r.phase) else {
            return;
        };
        let (kept, failed_key) = match &r.ask {
            Ask::Image(request) => (self.fetch_image(&url, request.width, request.height, id, stop).await, "downloadFailed"),
            ask => match ask.audio() {
                Some(asked) => (self.fetch_audio(&url, r.result_format.unwrap_or(asked), id, stop).await, "speechDownloadFailed"),
                None => return,
            },
        };
        if stop.aborted() {
            return;
        }
        let preview = match (&r.ask, &kept) {
            (Ask::VoiceDesign(_), Ok((Some(attachment), _, Some(metadata)))) => self.preview(&r, attachment, metadata).await,
            _ => None,
        };
        let moved = match kept {
            Ok((attachment, input, metadata)) => {
                self.change(id, &[Phase::Downloading], |r| {
                    if metadata.is_some() {
                        r.metadata = metadata;
                    }
                    r.attachment = attachment;
                    r.result_input = input;
                    r.preview_input = preview;
                    r.url = None;
                    r.phase = Phase::Ready;
                    r.problem.clear();
                })
                .await
            }
            Err(why) => {
                tracing::warn!(job_id = %id, error = %why, "media download failed");
                self.change(id, &[Phase::Downloading], |r| {
                    r.phase = Phase::DownloadFailed;
                    r.problem = t(&format!("server.media.{failed_key}"), &[]);
                })
                .await
            }
        };
        if let Err(e) = moved {
            tracing::warn!(job_id = %id, error = %e.message, "failed to update media download state");
        }
        if let Ok(r) = self.found(id).await {
            self.post_back(&r);
        }
    }

    async fn fetch_public_asset<T, F>(&self, spec: AssetFetchSpec<'_>, validate: F) -> Result<(String, T), AssetFetchError>
    where
        T: Send + 'static,
        F: FnOnce(Vec<u8>, &str) -> Result<T, AssetFetchError> + Send + 'static,
    {
        let parsed = url::Url::parse(spec.url)?;
        if !public_https(&parsed) {
            return Err(AssetFetchError::NotPublicHttps);
        }
        let mut response = self
            .download
            .clone()
            .fetch(
                Request {
                    method: "GET",
                    url: spec.url.into(),
                    headers: vec![("accept".into(), spec.allowed_mimes.join(", "))],
                    body: None,
                    timeout: spec.timeout,
                },
                spec.stop.token(),
            )
            .await?;
        let kind = response.media_type();
        if response.status != 200 || !spec.allowed_mimes.contains(&kind.as_str()) {
            return Err(AssetFetchError::UnexpectedResponse {
                status: response.status,
                media_type: kind,
            });
        }
        let declared: Option<usize> = if spec.require_exact_size {
            let d = response.header("content-length").and_then(|l| l.parse().ok());
            if d.is_some_and(|n| n == 0 || n > spec.max_bytes) {
                return Err(AssetFetchError::DeclaredSize);
            }
            d
        } else {
            None
        };
        let stop_read = spec.stop.clone();
        let kind_check = kind.clone();
        let max_bytes = spec.max_bytes;
        let require_exact_size = spec.require_exact_size;
        let validated = try_blocking(
            move || -> Result<T, AssetFetchError> {
                let bytes = vendor::read_max(&mut response.body, max_bytes, Some(&stop_read))?;
                if require_exact_size && (declared.is_some_and(|n| n != bytes.len()) || bytes.is_empty()) {
                    return Err(AssetFetchError::SizeMismatch);
                }
                validate(bytes, &kind_check)
            },
            || AssetFetchError::BlockingCancelled,
        )
        .await?;
        Ok((kind, validated))
    }

    async fn fetch_image(&self, url: &str, width: i64, height: i64, id: &str, stop: &Stop) -> Result<Kept, AssetFetchError> {
        let (_, bytes) = self
            .fetch_public_asset(
                AssetFetchSpec {
                    url,
                    allowed_mimes: &["image/png"],
                    timeout: Duration::from_secs(60),
                    max_bytes: ATTACHMENT_MAX,
                    require_exact_size: false,
                    stop,
                },
                move |bytes, _| {
                    if !super::png::valid(&bytes, width, height) {
                        return Err(AssetFetchError::InvalidImage);
                    }
                    Ok(bytes)
                },
            )
            .await?;
        let attachment = self.host.keep_attachment(bytes, format!("moss-{id}.png"), "image/png".to_string()).await?;
        Ok((Some(attachment), None, None))
    }

    async fn fetch_audio(&self, url: &str, format: MediaAudioFormat, id: &str, stop: &Stop) -> Result<Kept, AssetFetchError> {
        let types = vendor::audio_mimes(format.as_str());
        let (kind, (bytes, facts)) = self
            .fetch_public_asset(
                AssetFetchSpec {
                    url,
                    allowed_mimes: types,
                    timeout: DOWNLOAD_TIME,
                    max_bytes: RESULT_MAX,
                    require_exact_size: true,
                    stop,
                },
                |bytes, kind_check| super::validate::audio_facts_owned(bytes, kind_check).map_err(AssetFetchError::Host),
            )
            .await?;
        let name = format!("moss-{id}.{}", format.as_str());
        let metadata = MediaAudioMetadata {
            source: MediaAudioMetadataSource::File,
            sample_rate: Some(JsNumber(facts.sample_rate.into())),
            duration: Some(JsNumber(facts.seconds)),
            channels: Some(facts.channels as i64),
            bit_depth: facts.bits.map(i64::from),
        };
        let (attachment, input) = self.keep_bytes(id, bytes, &name, &kind).await?;
        Ok((attachment, input, Some(metadata)))
    }

    async fn preview(&self, r: &Record, attachment: &Attachment, metadata: &MediaAudioMetadata) -> Option<String> {
        let short = metadata.duration.is_some_and(|d| d.0 <= 30.0) && attachment.size <= 10_000_000;
        let cloneable = matches!(r.result_format, Some(MediaAudioFormat::Wav | MediaAudioFormat::Mp3 | MediaAudioFormat::Flac));
        if !short || !cloneable {
            return None;
        }
        let input = self.host.adopt_input(attachment.id.clone()).await.ok()?;
        self.host.pin_inputs(vec![input.id.clone()], r.id().to_string()).await.ok()?;
        Some(input.id)
    }

    async fn keep_bytes(&self, id: &str, bytes: Vec<u8>, name: &str, kind: &str) -> Result<(Option<Attachment>, Option<MediaInputReference>), AssetFetchError> {
        if bytes.len() <= ATTACHMENT_MAX {
            let a = self.host.keep_attachment(bytes, name.to_string(), kind.to_string()).await?;
            return Ok((Some(a), None));
        }
        let input = self
            .host
            .create_input(MediaInputRequest {
                kind: MediaInputKind::Audio,
                name: name.to_string(),
                mime: kind.to_string(),
                size: bytes.len() as i64,
            })
            .await?;
        let input = self.host.upload_input(input.id.clone(), bytes).await?;
        self.host.pin_inputs(vec![input.id.clone()], id.to_string()).await?;
        Ok((
            None,
            Some(MediaInputReference {
                id: input.id,
                kind: input.kind,
                name: input.name,
                mime: input.mime,
                size: input.size,
                hash: input.hash.unwrap_or_default(),
            }),
        ))
    }

    async fn emit(&self, id: &str, event: Value, stop: &Stop) -> bool {
        let Some(tx) = self.streams.lock().get(id).map(|s| s.tx.clone()) else {
            return false;
        };
        if stop.aborted() {
            return false;
        }
        let token = stop.token();
        tokio::select! {
            biased;
            _ = token.cancelled() => false,
            res = tx.send(event) => res.is_ok(),
        }
    }

    pub(super) async fn record_remote_task(&self, id: &str, task: String) {
        let _ = self.change(id, &[Phase::Generating, Phase::Canceled], |r| r.remote_task = Some(task)).await;
    }

    pub(super) fn spawn_vendor_stream<E, P, PFut>(&self, task_name: &'static str, produce: P) -> VendorStream<E>
    where
        E: Send + 'static,
        P: FnOnce(tokio::sync::mpsc::Sender<E>) -> PFut + Send + 'static,
        PFut: std::future::Future<Output = Result<(), vendor::StreamError>> + Send + 'static,
    {
        let (tx, rx) = tokio::sync::mpsc::channel::<E>(32);
        let task = self.host.task_group().spawn_named(task_name, produce(tx));
        VendorStream { rx, task }
    }

    async fn receive(self: &Arc<Self>, id: &str, account: &Account, body: &MossBody, stop: &Stop) {
        let mut pcm: Vec<u8> = Vec::new();
        let mut pending: Vec<u8> = Vec::new();
        let mut sequence = 0i64;
        let mut format: Option<(i64, i64)> = None;
        let mut usage: Option<vibevalley_protocol::MediaAudioUsage> = None;
        let mut duration: Option<f64> = None;
        let mut complete = false;
        let moss = self.moss.clone();
        let key = account.key.clone();
        let body = body.clone();
        let stop_stream = stop.clone();
        let mut stream = self.spawn_vendor_stream("media.speech.stream", move |tx| async move {
            moss.speech_stream(&key, &body, &stop_stream, tx).await
        });
        let mut mine_error = false;
        while let Some(event) = stream.rx.recv().await {
            match event {
                vendor::SpeechEvent::TaskCreated(task) => self.record_remote_task(id, task).await,
                vendor::SpeechEvent::Created {
                    sample_rate,
                    channels,
                    bit_depth,
                } => {
                    if bit_depth != 16 {
                        mine_error = true;
                        break;
                    }
                    format = Some((sample_rate, channels));
                    self.emit(id, speech_format_event(sample_rate, channels), stop).await;
                }
                vendor::SpeechEvent::Delta(audio) => {
                    let Some((_, channels)) = format else {
                        mine_error = true;
                        break;
                    };
                    if pcm.len() + audio.len() > STREAM_MAX {
                        mine_error = true;
                        break;
                    }
                    let block = channels as usize * 2;
                    pcm.extend_from_slice(&audio);
                    pending.extend_from_slice(&audio);
                    let available = pending.len() - pending.len() % block;
                    let step = 32768 / block * block;
                    for part in pending[..available].chunks(step) {
                        self.emit(id, speech_audio_event(sequence, part), stop).await;
                        sequence += 1;
                    }
                    pending.drain(..available);
                }
                vendor::SpeechEvent::Done { usage: u, duration: d } => {
                    if pcm.is_empty() || !pending.is_empty() {
                        mine_error = true;
                        break;
                    }
                    usage = u;
                    duration = d;
                    complete = true;
                }
            }
        }
        let streamed = stream.finish(mine_error).await;
        let saved = match format {
            Some((rate, channels)) => Some(self.keep_stream(id, &pcm, rate, channels, complete, duration).await),
            None => None,
        };
        match (streamed, saved) {
            (_, Some(Ok(()))) if !stop.aborted() || complete => {
                if complete {
                    let _ = self.change(id, &[Phase::Ready], |r| r.usage = usage.take().map(RecordUsage::Audio)).await;
                    self.emit(id, speech_done_event(), stop).await;
                } else {
                    self.emit(id, speech_failed_event(), stop).await;
                }
            }
            (Err(_), _) | (_, Some(Err(_))) | (_, None) => {
                let _ = self
                    .change(id, &[Phase::Generating], |r| {
                        r.phase = Phase::Unknown;
                        r.problem = t("server.media.speechUnknown", &[]);
                    })
                    .await;
                self.emit(id, speech_failed_event(), stop).await;
            }
            _ => {}
        }
        let me = Arc::downgrade(self);
        let cancel = self.cancel.clone();
        let job = id.to_string();
        self.host.task_group().spawn_named("media.speech.stream_cleanup", async move {
            tokio::select! {
                biased;
                _ = cancel.cancelled() => {}
                _ = v_core::task::sleep(Duration::from_secs(60)) => {}
            }
            if let Some(me) = me.upgrade() {
                me.streams.lock().remove(&job);
            }
        });
    }

    async fn keep_stream(&self, id: &str, pcm: &[u8], rate: i64, channels: i64, complete: bool, duration: Option<f64>) -> Result<(), AssetFetchError> {
        let block = channels as usize * 2;
        let length = pcm.len() - pcm.len() % block;
        if length == 0 {
            return Err(AssetFetchError::EmptyStream);
        }
        let mut wav = v_audio::wav_with_header_pcm16(rate as u32, channels as u16, length as u32);
        wav.extend_from_slice(&pcm[..length]);
        let name = format!("moss-{id}{}.wav", if complete { "" } else { "-partial" });
        let (attachment, input) = self.keep_bytes(id, wav, &name, "audio/wav").await?;
        let seconds = match (complete, duration) {
            (true, Some(d)) => d,
            _ => length as f64 / (rate as f64 * block as f64),
        };
        let metadata = MediaAudioMetadata {
            source: if complete && duration.is_some() {
                MediaAudioMetadataSource::Provider
            } else {
                MediaAudioMetadataSource::File
            },
            sample_rate: Some(JsNumber(rate as f64)),
            duration: Some(JsNumber(seconds)),
            channels: Some(channels),
            bit_depth: Some(16),
        };
        let patch = |r: &mut Record| {
            r.attachment = attachment.clone();
            r.result_input = input.clone();
            r.result_format = Some(MediaAudioFormat::Wav);
            r.content_type = Some("audio/wav".into());
            r.metadata = Some(metadata.clone());
        };
        let moved = self
            .change(id, &[Phase::Generating], |r| {
                patch(r);
                if complete {
                    r.phase = Phase::Ready;
                    r.problem.clear();
                } else {
                    r.phase = Phase::Unknown;
                    r.problem = t("server.media.speechPartial", &[]);
                }
            })
            .await?;
        if !moved {
            self.change(id, &[Phase::Canceled], patch).await?;
        }
        Ok(())
    }

    fn post_back(&self, r: &Record) {
        if let Some(announcement) = image_announcement(r) {
            self.announcements.send(announcement);
        }
    }

    async fn pick_up(&self) -> Result<(), ApiError> {
        for r in self.active_jobs().await? {
            let id = r.id();
            self.note(id, |r| {
                for file in r.remote.iter_mut().filter(|f| f.state == RemoteState::Uploading) {
                    file.state = RemoteState::Unknown;
                }
            })
            .await?;
            match (r.phase, &r.remote_task) {
                (Phase::Downloading, _) => {}
                (Phase::Generating, Some(_)) if !r.ask.streamed() => {}
                (phase, _) => {
                    let unsent = matches!(phase, Phase::Queued | Phase::Authorized);
                    self.change(id, &[phase], |r| {
                        r.phase = if unsent { Phase::Canceled } else { Phase::Unknown };
                        r.problem = t("server.media.restarted", &[]);
                        if unsent && r.cleanup.is_some() {
                            r.cleanup = Some(MediaCleanup::Done);
                        }
                    })
                    .await?;
                    if unsent {
                        self.host.release_input_pins(id.to_string()).await?;
                    }
                }
            }
        }
        Ok(())
    }

    pub async fn list(&self) -> Result<Vec<MediaJob>, ApiError> {
        Ok(self.recent().await?.iter().map(Record::view).collect())
    }

    pub async fn get(&self, id: &str) -> Result<MediaJob, ApiError> {
        Ok(self.found(id).await?.view())
    }

    fn stop_run(&self, id: &str) {
        if let Some(run) = self.runs().remove(id) {
            run.stop.abort();
        }
    }

    pub async fn cancel(&self, id: &str) -> Result<MediaJob, ApiError> {
        let r = self.found(id).await?;
        if active(r.phase) {
            let unsent = matches!(r.ask, Ask::Understanding(_)) && matches!(r.phase, Phase::Authorized | Phase::Queued);
            let moved = self
                .change(id, &[r.phase], |r| {
                    r.phase = Phase::Canceled;
                    r.problem = t("server.media.canceled", &[]);
                    if unsent {
                        r.cleanup = Some(MediaCleanup::Done);
                    }
                })
                .await?;
            if moved && unsent {
                self.host.release_input_pins(id.to_string()).await?;
            }
            self.held.forget(id);
            self.stop_run(id);
            self.schedule().await;
            self.settle(id).await;
        }
        self.get(id).await
    }

    pub async fn retry_download(&self, id: &str) -> Result<MediaJob, ApiError> {
        self.open_for_work()?;
        let r = self.found(id).await?;
        if matches!(r.phase, Phase::Ready | Phase::Downloading) {
            return Ok(r.view());
        }
        if !r.can_retry_download() {
            return Err(refused("noDownload"));
        }
        self.change(id, &[r.phase], |r| {
            r.phase = Phase::Downloading;
            r.problem.clear();
        })
        .await?;
        self.schedule().await;
        self.get(id).await
    }

    pub(super) async fn resumed(&self, r: Record) -> Result<Record, ApiError> {
        if r.phase == Phase::Ready || active(r.phase) {
            return Ok(r);
        }
        if !r.can_resume() {
            return Err(refused(r.ask.words().no_resume));
        }
        self.account_of(&r)?;
        let updated = {
            let _schedule = self.scheduling.lock().await;
            self.change(r.id(), &[r.phase], |r| {
                r.phase = Phase::Generating;
                r.problem.clear();
            })
            .await?;
            self.found(r.id()).await?
        };
        self.schedule().await;
        Ok(updated)
    }

    pub async fn resume(&self, id: &str) -> Result<MediaSpeechJob, ApiError> {
        let r = self.found(id).await?;
        if !matches!(r.ask, Ask::Speech(_)) {
            return Err(refused("missing"));
        }
        Ok(speech_view(&self.resumed(r).await?))
    }

    pub async fn preview_release(&self, id: &str) -> Result<Preview, ApiError> {
        let r = self.found(id).await?;
        if active(r.phase) || !r.releasable() {
            return Err(refused("releaseUnavailable"));
        }
        let does = if r.can_release() {
            vec![
                t("server.media.releasePreview", &[]),
                t("server.media.releasePreserves", &[]),
                t("server.media.releaseAbandons", &[]),
            ]
        } else {
            vec![]
        };
        Ok(Preview { does })
    }

    pub async fn release(&self, id: &str) -> Result<MediaJob, ApiError> {
        let r = self.found(id).await?;
        if active(r.phase) || !r.releasable() {
            return Err(refused("releaseUnavailable"));
        }
        if !r.released {
            self.host.release_input_pins(id.to_string()).await?;
            for input in r.result_input.iter().map(|i| &i.id).chain(&r.preview_input) {
                let _ = self.host.delete_input(input.clone()).await;
            }
            self.change(id, &[r.phase], |r| {
                r.released = true;
                r.attachment = None;
                r.result_input = None;
                r.preview_input = None;
                r.url = None;
            })
            .await?;
        }
        self.get(id).await
    }

    pub fn close(&self) {
        self.cancel.cancel();
        if let Some(ticker) = self.sweeper.lock().take() {
            ticker.cancel();
        }
        self.closed.store(true, Ordering::SeqCst);
        for run in self.runs().values() {
            run.stop.abort();
        }
        self.runs().clear();
    }

    pub async fn create_image_for_caller(&self, caller: Caller, request: MediaImageRequest) -> Result<MediaImageJob, ApiError> {
        let source = match caller {
            Caller::User | Caller::Session => MediaSource::User {},
            _ => return Err(refused("userRequired")),
        };
        self.image(request, source).await
    }

    pub async fn create_speech_for_caller(&self, caller: Caller, request: MediaSpeechRequest) -> Result<MediaSpeechJob, ApiError> {
        if caller != Caller::User {
            return Err(refused("userRequired"));
        }
        self.speech(request, MediaSource::User {}).await
    }

    pub async fn create_speakers_for_caller(&self, caller: Caller, request: MediaSpeakersRequest) -> Result<MediaAudioJob, ApiError> {
        if caller != Caller::User {
            return Err(refused("userRequired"));
        }
        self.speakers(request, MediaSource::User {}).await
    }

    pub async fn create_voice_design_for_caller(&self, caller: Caller, request: MediaVoiceDesignRequest) -> Result<MediaAudioJob, ApiError> {
        if caller != Caller::User {
            return Err(refused("userRequired"));
        }
        self.voice_design(request, MediaSource::User {}).await
    }

    pub async fn start_understanding_for_caller_with_agent(
        &self,
        caller: Caller,
        id: &str,
        resolve_agent: impl FnOnce(&str) -> String,
    ) -> Result<MediaUnderstandingJob, ApiError> {
        if caller != Caller::Orchestrator {
            return Err(refused("authorizationRequired"));
        }
        self.start_understanding_with_agent(id, resolve_agent).await
    }
}

impl SpeechStreams for Media {
    fn claim(&self, id: &str) -> Result<SpeechClaim, ApiError> {
        let events = {
            let mut streams = self.streams.lock();
            let Some(rx) = streams.get_mut(id).and_then(|s| s.rx.take()) else {
                return Err(refused("speechStreamUnavailable"));
            };
            rx
        };
        let me = self.me.get().cloned().unwrap_or_default();
        let job = id.to_string();
        Ok(SpeechClaim {
            events,
            // Runs asynchronously so `Drop` never blocks a Tokio worker.
            gone: Box::new(move || {
                let Some(me) = me.upgrade() else { return };
                me.streams.lock().remove(&job);
                let host = me.host.clone();
                host.task_group().spawn_named("media.speech.cancel_on_drop", async move {
                    let _ = me
                        .change(&job, &[Phase::Queued, Phase::Generating], |r| {
                            r.phase = Phase::Canceled;
                            r.problem = t("server.media.canceled", &[]);
                        })
                        .await;
                    me.stop_run(&job);
                });
            }),
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::test_host::FakeMediaHost;

    #[tokio::test(start_paused = true)]
    async fn regression_speech_claim_gone_does_not_block_tokio_worker_on_drop() {
        let dir = tempfile::tempdir().unwrap();
        let host = FakeMediaHost::new(dir.path().to_path_buf(), v_core::core::time::system_clock());
        let jobs = Media::open_with_host(host.clone()).await.unwrap();

        let job_id = "speech-drop-1";
        let req = MediaSpeechRequest {
            id: job_id.into(),
            text: "hello".into(),
            voice: "alloy".into(),
            format: MediaAudioFormat::Pcm,
            connection: "moss".into(),
            revision: 1,
            streaming: Some(true),
            asynchronous: None,
        };
        let mut rec = Record::new(
            Ask::Speech(req),
            MediaSource::User {},
            "moss".into(),
            1,
            "moss-tts-1.0-pro".into(),
            "fp".into(),
            1_700_000_000_000,
        );
        rec.phase = Phase::Generating;
        let row = rec.to_row().unwrap();
        host.admit_media_job(
            job_id.into(),
            ACTIVE_PHASES,
            ADMITTED,
            Box::new(move |_| Ok(AdmitOutcome::Admit { row, pin_input_ids: vec![] })),
        )
        .await
        .unwrap();
        let (tx, rx) = tokio::sync::mpsc::channel(16);
        jobs.streams.lock().insert(job_id.into(), Stream { tx, rx: Some(rx) });

        let claim = jobs.claim(job_id).unwrap();

        let jobs_async = jobs.clone();
        let host_async = host.clone();
        v_core::task::spawn(async move {
            let held_write = host_async.write_gate.lock().await;
            (claim.gone)();
            assert!(!jobs_async.streams.lock().contains_key(job_id));
            drop(held_write);

            let deadline = tokio::time::Instant::now() + Duration::from_secs(3);
            loop {
                if jobs_async.found(job_id).await.unwrap().phase == Phase::Canceled {
                    break;
                }
                assert!(tokio::time::Instant::now() < deadline, "SpeechClaim::gone must cancel the job asynchronously");
                v_core::task::sleep(Duration::from_millis(10)).await;
            }
        })
        .await
        .unwrap();

        jobs.close();
        host.shutdown().await;
    }
}
