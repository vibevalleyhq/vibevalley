//! In-memory [`MediaHost`] double for fast, SQLite-free unit tests inside `vibevalley-media`.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use tokio::sync::Mutex as AsyncMutex;
use vibevalley_core::SliceMask;
use vibevalley_i18n::t;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_kit::net::outbound::{Fetch, FetchError, Request, Response};
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::sync::Mutex;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{
    ApiError, Attachment, AttachmentFile, BizCode, LibraryItem, LibraryListRequest, LibraryOrigin, MediaInput, MediaInputPhase, MediaInputRequest, MediaJobRow,
    Millis, ProviderScene, SceneAccount, Secret,
};

use crate::{AdmitOutcome, MediaBoxFuture, MediaHost, MediaJobAdmit, MediaJobPatch};

struct UnusedFetch;

impl Fetch for UnusedFetch {
    fn fetch_async(self: Arc<Self>, _request: Request, _cancel: CancellationToken) -> crate::MediaBoxFuture<'static, Result<Response, FetchError>> {
        Box::pin(async { Err(FetchError::Network("unused in media unit test".into())) })
    }
}

struct StoredLibraryItem {
    attachment: Attachment,
    origin: LibraryOrigin,
    added_at: i64,
    last_at: i64,
    removed_at: Option<i64>,
    source_job_id: Option<String>,
}

pub(crate) struct FakeMediaHost {
    clock: SharedClock,
    tasks: TaskGroup,
    http: Arc<dyn Fetch>,
    pub(crate) write_gate: Arc<AsyncMutex<()>>,
    scenes: Mutex<HashMap<ProviderScene, SceneAccount>>,
    connections: Mutex<HashMap<String, SceneAccount>>,
    inputs: Mutex<HashMap<String, (MediaInput, Option<PathBuf>)>>,
    pins: Mutex<HashMap<String, HashSet<String>>>,
    attachments: Mutex<HashMap<String, (Attachment, PathBuf)>>,
    jobs: Mutex<BTreeMap<String, MediaJobRow>>,
    library: Mutex<BTreeMap<String, StoredLibraryItem>>,
    temp_dir: PathBuf,
    next_seq: std::sync::atomic::AtomicU64,
}

impl FakeMediaHost {
    pub(crate) fn new(temp_dir: PathBuf, clock: SharedClock) -> Arc<Self> {
        let fetch: Arc<dyn Fetch> = Arc::new(UnusedFetch);
        Arc::new(Self {
            clock,
            tasks: TaskGroup::new(),
            http: fetch,
            write_gate: Arc::new(AsyncMutex::new(())),
            scenes: Mutex::default(),
            connections: Mutex::default(),
            inputs: Mutex::default(),
            pins: Mutex::default(),
            attachments: Mutex::default(),
            jobs: Mutex::default(),
            library: Mutex::default(),
            temp_dir,
            next_seq: std::sync::atomic::AtomicU64::new(1),
        })
    }

    pub(crate) fn bind_scene(&self, scene: ProviderScene, connection: &str, revision: i64, model: &str, key: &str) {
        let acc = SceneAccount {
            connection: connection.into(),
            revision,
            model: model.into(),
            key: Secret::new(key),
        };
        self.scenes.lock().insert(scene, acc.clone());
        self.connections.lock().insert(connection.into(), acc);
    }

    pub(crate) fn attachment_path(&self, id: &str) -> PathBuf {
        self.attachments.lock().get(id).expect("attachment exists").1.clone()
    }

    pub(crate) async fn shutdown(&self) {
        self.tasks.shutdown(Duration::from_secs(2)).await;
    }

    fn is_input_pinned(&self, input_id: &str) -> bool {
        self.pins.lock().values().any(|set| set.contains(input_id))
    }
}

impl MediaHost for FakeMediaHost {
    fn now(&self) -> Millis {
        self.clock.now_ms()
    }

    fn task_group(&self) -> &TaskGroup {
        &self.tasks
    }

    fn http(&self) -> Arc<dyn Fetch> {
        self.http.clone()
    }

    fn download(&self) -> Arc<dyn Fetch> {
        self.http.clone()
    }

    fn mark_dirty(&self, _mask: SliceMask) {}

    fn scene_account(&self, scene: ProviderScene) -> Option<SceneAccount> {
        self.scenes.lock().get(&scene).cloned()
    }

    fn connection_account(&self, connection: &str, model: &str) -> Option<SceneAccount> {
        let mut acc = self.connections.lock().get(connection).cloned()?;
        if !model.is_empty() {
            acc.model = model.into();
        }
        Some(acc)
    }

    fn get_input(&self, id: String) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move {
            let mut input = self
                .inputs
                .lock()
                .get(&id)
                .map(|(i, _)| i.clone())
                .ok_or_else(|| ApiError::new(BizCode::NotFound, "missing input"))?;
            input.can_delete = !self.is_input_pinned(&id);
            Ok(input)
        })
    }

    fn input_content(&self, id: String) -> MediaBoxFuture<'_, Result<AttachmentFile, ApiError>> {
        Box::pin(async move {
            let (input, path) = self
                .inputs
                .lock()
                .get(&id)
                .cloned()
                .ok_or_else(|| ApiError::new(BizCode::NotFound, "missing input"))?;
            let path = path.ok_or_else(|| ApiError::new(BizCode::MediaRefused, "input not uploaded"))?;
            Ok(AttachmentFile {
                path: path.to_string_lossy().into_owned(),
                r#type: input.mime,
                name: input.name,
            })
        })
    }

    fn create_input(&self, req: MediaInputRequest) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move {
            crate::validate::declared(&req)?;
            let n = self.next_seq.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
            let id = format!("inp_{n}");
            let input = MediaInput {
                id: id.clone(),
                kind: req.kind,
                name: req.name,
                mime: req.mime,
                size: req.size,
                phase: MediaInputPhase::Uploading,
                hash: None,
                created_at: self.now(),
                expires_at: self.now() + 86_400_000,
                can_delete: true,
            };
            self.inputs.lock().insert(id, (input.clone(), None));
            Ok(input)
        })
    }

    fn upload_input(&self, id: String, bytes: Vec<u8>) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move {
            let path = self.temp_dir.join(&id);
            std::fs::write(&path, &bytes).unwrap();
            let mut guard = self.inputs.lock();
            let (input, slot_path) = guard.get_mut(&id).ok_or_else(|| ApiError::new(BizCode::NotFound, "missing input"))?;
            input.phase = MediaInputPhase::Ready;
            input.hash = Some(format!("sha256_{}", bytes.len()));
            *slot_path = Some(path);
            Ok(input.clone())
        })
    }

    fn adopt_input(&self, attachment_id: String) -> MediaBoxFuture<'_, Result<MediaInput, ApiError>> {
        Box::pin(async move {
            let (att, path) = self
                .attachments
                .lock()
                .get(&attachment_id)
                .cloned()
                .ok_or_else(|| ApiError::new(BizCode::NotFound, "missing attachment"))?;
            let n = self.next_seq.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
            let id = format!("adopted_{n}");
            let input = MediaInput {
                id: id.clone(),
                kind: vibevalley_protocol::MediaInputKind::Audio,
                name: att.name,
                mime: att.r#type,
                size: att.size,
                phase: MediaInputPhase::Ready,
                hash: Some(format!("adopted_hash_{n}")),
                created_at: self.now(),
                expires_at: self.now() + 86_400_000,
                can_delete: true,
            };
            self.inputs.lock().insert(id, (input.clone(), Some(path)));
            Ok(input)
        })
    }

    fn pin_inputs(&self, ids: Vec<String>, job_id: String) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            self.pins.lock().entry(job_id).or_default().extend(ids);
            Ok(())
        })
    }

    fn release_input_pins(&self, job_id: String) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            self.pins.lock().remove(&job_id);
            Ok(())
        })
    }

    fn delete_input(&self, id: String) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            if !self.is_input_pinned(&id) {
                self.inputs.lock().remove(&id);
            }
            Ok(())
        })
    }

    fn keep_attachment(&self, bytes: Vec<u8>, name: String, content_type: String) -> MediaBoxFuture<'_, Result<Attachment, ApiError>> {
        Box::pin(async move {
            let n = self.next_seq.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
            let id = format!("att_{n}");
            let path = self.temp_dir.join(&id);
            std::fs::write(&path, &bytes).unwrap();
            let att = Attachment {
                id: id.clone(),
                name,
                r#type: content_type,
                size: bytes.len() as i64,
                width: None,
                height: None,
            };
            self.attachments.lock().insert(id, (att.clone(), path));
            Ok(att)
        })
    }

    fn require_attachment(&self, id: String) -> MediaBoxFuture<'_, Result<Attachment, ApiError>> {
        Box::pin(async move {
            self.attachments
                .lock()
                .get(&id)
                .map(|(a, _)| a.clone())
                .ok_or_else(|| ApiError::new(BizCode::NotFound, "missing attachment"))
        })
    }

    fn find_media_job(&self, id: String) -> MediaBoxFuture<'_, Result<Option<MediaJobRow>, ApiError>> {
        Box::pin(async move { Ok(self.jobs.lock().get(&id).cloned()) })
    }

    fn list_recent_media_jobs(&self, limit: u64) -> MediaBoxFuture<'_, Result<Vec<MediaJobRow>, ApiError>> {
        Box::pin(async move { Ok(self.jobs.lock().values().rev().take(limit as usize).cloned().collect()) })
    }

    fn list_media_jobs_by_phases(&self, phases: &'static [&'static str], oldest_first: bool) -> MediaBoxFuture<'_, Result<Vec<MediaJobRow>, ApiError>> {
        Box::pin(async move {
            let mut rows: Vec<MediaJobRow> = self.jobs.lock().values().filter(|r| phases.contains(&r.phase.as_str())).cloned().collect();
            if oldest_first {
                rows.sort_by_key(|r| r.created_at);
            } else {
                rows.sort_by_key(|r| std::cmp::Reverse(r.created_at));
            }
            Ok(rows)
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
            let _tx = self.write_gate.lock().await;
            let mut jobs = self.jobs.lock();
            let Some(existing) = jobs.get(&id).cloned() else { return Ok(false) };
            let Some((updated, check_cap)) = patch(existing)? else {
                return Ok(false);
            };
            if check_cap {
                let active_count = jobs.values().filter(|r| active_phases.contains(&r.phase.as_str())).count() as i64;
                if active_count >= max_admitted {
                    return Err(ApiError::new(BizCode::MediaRefused, t("server.media.busy", &[])));
                }
            }
            jobs.insert(id, updated);
            Ok(true)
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
            let _tx = self.write_gate.lock().await;
            let mut jobs = self.jobs.lock();
            let existing = jobs.get(&id).cloned();
            match decide(existing)? {
                AdmitOutcome::Existing(old) => Ok((old, false)),
                AdmitOutcome::Admit { row, pin_input_ids } => {
                    let active_count = jobs.values().filter(|r| active_phases.contains(&r.phase.as_str())).count() as i64;
                    if active_count >= max_admitted {
                        return Err(ApiError::new(BizCode::MediaRefused, t("server.media.busy", &[])));
                    }
                    if !pin_input_ids.is_empty() {
                        self.pins.lock().entry(id.clone()).or_default().extend(pin_input_ids);
                    }
                    jobs.insert(id, row.clone());
                    Ok((row, true))
                }
            }
        })
    }

    fn find_library_item(&self, id: String) -> MediaBoxFuture<'_, Result<Option<LibraryItem>, ApiError>> {
        Box::pin(async move {
            let guard = self.library.lock();
            let Some(item) = guard.get(&id).filter(|i| i.removed_at.is_none()) else {
                return Ok(None);
            };
            Ok(Some(LibraryItem {
                attachment: item.attachment.clone(),
                origin: item.origin.clone(),
                added_at: item.added_at,
                last_at: item.last_at,
            }))
        })
    }

    fn keep_library_item(&self, id: String, origin: LibraryOrigin, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            let att = self.require_attachment(id.clone()).await?;
            let mut guard = self.library.lock();
            match guard.get_mut(&id) {
                Some(existing) => {
                    existing.removed_at = None;
                    existing.last_at = existing.last_at.max(at);
                }
                None => {
                    guard.insert(
                        id,
                        StoredLibraryItem {
                            attachment: att,
                            origin,
                            added_at: at,
                            last_at: at,
                            removed_at: None,
                            source_job_id: None,
                        },
                    );
                }
            }
            Ok(())
        })
    }

    fn record_generated_library_item(&self, attachment_id: String, job_id: String, origin: LibraryOrigin, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            let att = self.require_attachment(attachment_id.clone()).await?;
            let mut guard = self.library.lock();
            if let Some(existing) = guard.get_mut(&attachment_id) {
                if existing.source_job_id.as_deref() == Some(job_id.as_str()) {
                    return Ok(());
                }
                existing.last_at = existing.last_at.max(at);
                return Ok(());
            }
            guard.insert(
                attachment_id,
                StoredLibraryItem {
                    attachment: att,
                    origin,
                    added_at: at,
                    last_at: at,
                    removed_at: None,
                    source_job_id: Some(job_id),
                },
            );
            Ok(())
        })
    }

    fn list_library_items(&self, _req: LibraryListRequest, limit: u64) -> MediaBoxFuture<'_, Result<Vec<LibraryItem>, ApiError>> {
        Box::pin(async move {
            Ok(self
                .library
                .lock()
                .values()
                .filter(|i| i.removed_at.is_none())
                .take(limit as usize)
                .map(|i| LibraryItem {
                    attachment: i.attachment.clone(),
                    origin: i.origin.clone(),
                    added_at: i.added_at,
                    last_at: i.last_at,
                })
                .collect())
        })
    }

    fn remove_library_item(&self, id: String, at: i64) -> MediaBoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move {
            if let Some(item) = self.library.lock().get_mut(&id) {
                item.removed_at = Some(at);
            }
            Ok(())
        })
    }
}
