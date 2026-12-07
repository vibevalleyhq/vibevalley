//! Process-wide `VideoDecodeBroker` registry (`FileKey` stat identity, single-flight cold-load coordination) and
//! `SharedVideoFile` 5-priority playhead router.

use std::collections::{HashMap, HashSet};
use std::ffi::{CString, c_char, c_void};
use std::ptr;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Condvar, Mutex, OnceLock};

use crate::error::DollyError;
use crate::video::stream::{DecoderStream, DollyVideoHostVTable, EPSILON, OwnedSource, SEEK_AHEAD, StreamHint, take_host_error};
use crate::video::thread_tracker::{ThreadLiveness, ThreadTracker};

/// Upper bound on asynchronously pre-loaded source handles held per file for multi-stream startup.
const MAX_PREWARM_SOURCES: usize = 12;

/// Snapshot of a video track's static properties loaded once per file.
#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct VideoMetadata {
    pub track_id: i32,
    pub video_width: i64,
    pub video_height: i64,
    pub start: f64,
    pub duration: f64,
    pub frame_rate: f64,
    pub has_non_identity_transform: bool,
}

#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct FileKey {
    pub path: String,
    pub file_size: i64,
    pub mtime_sec: i64,
    pub mtime_nsec: i64,
    pub inode: u64,
}

impl FileKey {
    pub fn from_path(resolved_path: &str) -> Option<Self> {
        let c_path = CString::new(resolved_path).ok()?;
        let mut st: libc::stat = unsafe { std::mem::zeroed() };
        // SAFETY: `c_path` is NUL-terminated and `st` is valid stack storage.
        let rc = unsafe { libc::stat(c_path.as_ptr(), &mut st) };
        if rc != 0 {
            return None;
        }
        Some(Self {
            path: resolved_path.to_string(),
            file_size: st.st_size,
            mtime_sec: st.st_mtime as i64,
            mtime_nsec: st.st_mtime_nsec as i64,
            inode: st.st_ino,
        })
    }
}

struct InFlightLoad {
    outcome: Mutex<Option<Result<(), DollyError>>>,
    cvar: Condvar,
}

impl InFlightLoad {
    fn new() -> Self {
        Self {
            outcome: Mutex::new(None),
            cvar: Condvar::new(),
        }
    }

    fn finish(&self, result: Result<(), DollyError>) {
        let mut guard = self.outcome.lock().unwrap();
        *guard = Some(result);
        self.cvar.notify_all();
    }

    fn wait(&self) -> Result<(), DollyError> {
        let mut guard = self.outcome.lock().unwrap();
        while guard.is_none() {
            guard = self.cvar.wait(guard).unwrap();
        }
        guard.as_ref().unwrap().clone()
    }
}

struct BrokerState {
    files: HashMap<FileKey, Arc<SharedVideoFile>>,
    in_flight: HashMap<FileKey, Arc<InFlightLoad>>,
    next_client_id: u64,
}

enum AcquireStep {
    Existing(Arc<SharedVideoFile>, u64),
    Wait(Arc<InFlightLoad>),
    Lead(Arc<InFlightLoad>),
}

/// Process-wide (or per-test-instance) registry mapping canonical video files to `SharedVideoFile` instances.
pub struct VideoBroker {
    host: DollyVideoHostVTable,
    state: Mutex<BrokerState>,
    vt_prewarmed: Arc<AtomicBool>,
}

impl VideoBroker {
    pub fn new(host: DollyVideoHostVTable) -> Self {
        Self {
            host,
            state: Mutex::new(BrokerState {
                files: HashMap::new(),
                in_flight: HashMap::new(),
                next_client_id: 1,
            }),
            vt_prewarmed: Arc::new(AtomicBool::new(false)),
        }
    }

    pub fn shared() -> Option<&'static Self> {
        SHARED_BROKER.get()
    }

    pub fn register_shared(host: DollyVideoHostVTable) {
        let _ = SHARED_BROKER.set(Self::new(host));
    }

    pub fn acquire(&self, resolved_path: &str, display_path: &str) -> Result<(Arc<SharedVideoFile>, u64), DollyError> {
        let Some(key) = FileKey::from_path(resolved_path) else {
            return Err(DollyError::Video(format!("video: no file {display_path}")));
        };
        let path_cstr = CString::new(resolved_path).map_err(|_| DollyError::Video(format!("video: invalid path {display_path}")))?;

        loop {
            let step = {
                let mut s = self.state.lock().unwrap();
                if let Some(file) = s.files.get(&key).cloned() {
                    let id = s.next_client_id;
                    s.next_client_id = s.next_client_id.wrapping_add(1);
                    file.retain_client();
                    AcquireStep::Existing(file, id)
                } else if let Some(loader) = s.in_flight.get(&key) {
                    AcquireStep::Wait(Arc::clone(loader))
                } else {
                    let loader = Arc::new(InFlightLoad::new());
                    s.in_flight.insert(key.clone(), Arc::clone(&loader));
                    AcquireStep::Lead(loader)
                }
            };

            match step {
                AcquireStep::Existing(file, id) => {
                    file.ensure_spare_sources_prewarmed();
                    return Ok((file, id));
                }
                AcquireStep::Wait(loader) => {
                    loader.wait()?;
                    continue;
                }
                AcquireStep::Lead(loader) => {
                    let mut meta = VideoMetadata {
                        track_id: 0,
                        video_width: 0,
                        video_height: 0,
                        start: 0.0,
                        duration: 0.0,
                        frame_rate: 0.0,
                        has_non_identity_transform: false,
                    };
                    let mut source_ptr: *mut c_void = ptr::null_mut();
                    let mut err_ptr: *mut c_char = ptr::null_mut();
                    // SAFETY: Valid C string path and out-pointers.
                    let ok = unsafe { (self.host.load_initial)(self.host.ctx, path_cstr.as_ptr(), &mut meta, &mut source_ptr, &mut err_ptr) };
                    if !ok {
                        let err = DollyError::Video(unsafe { take_host_error(err_ptr, "video: load failed") });
                        {
                            let mut s = self.state.lock().unwrap();
                            if s.in_flight.get(&key).is_some_and(|cur| Arc::ptr_eq(cur, &loader)) {
                                s.in_flight.remove(&key);
                            }
                        }
                        loader.finish(Err(err.clone()));
                        return Err(err);
                    }

                    let initial_source = unsafe { OwnedSource::from_raw(source_ptr, self.host.release_source) };
                    let Some(initial_source) = initial_source else {
                        let err = DollyError::Video("video: load_initial returned null source".to_owned());
                        {
                            let mut s = self.state.lock().unwrap();
                            if s.in_flight.get(&key).is_some_and(|cur| Arc::ptr_eq(cur, &loader)) {
                                s.in_flight.remove(&key);
                            }
                        }
                        loader.finish(Err(err.clone()));
                        return Err(err);
                    };

                    let created = Arc::new(SharedVideoFile::new(
                        key.clone(),
                        path_cstr,
                        meta,
                        self.host,
                        Arc::clone(&self.vt_prewarmed),
                        initial_source,
                    ));
                    let client_id = {
                        let mut s = self.state.lock().unwrap();
                        let id = s.next_client_id;
                        s.next_client_id = s.next_client_id.wrapping_add(1);
                        created.retain_client();
                        s.files.insert(key.clone(), Arc::clone(&created));
                        if s.in_flight.get(&key).is_some_and(|cur| Arc::ptr_eq(cur, &loader)) {
                            s.in_flight.remove(&key);
                        }
                        id
                    };
                    loader.finish(Ok(()));
                    return Ok((created, client_id));
                }
            }
        }
    }

    pub fn release(&self, file: &Arc<SharedVideoFile>) {
        let should_close = {
            let mut s = self.state.lock().unwrap();
            if file.release_client() != 0 {
                false
            } else {
                if s.files.get(&file.key).is_some_and(|cur| Arc::ptr_eq(cur, file)) {
                    s.files.remove(&file.key);
                }
                true
            }
        };
        if should_close {
            file.close_all();
        }
    }

    pub fn shared_file(&self, resolved_path: &str) -> Option<Arc<SharedVideoFile>> {
        let key = FileKey::from_path(resolved_path)?;
        self.state.lock().unwrap().files.get(&key).cloned()
    }

    pub fn active_file_count(&self) -> usize {
        self.state.lock().unwrap().files.len()
    }

    pub fn active_stream_count(&self) -> usize {
        let files: Vec<Arc<SharedVideoFile>> = self.state.lock().unwrap().files.values().cloned().collect();
        files.iter().map(|f| f.active_stream_count()).sum()
    }

    pub fn total_cached_frames(&self) -> usize {
        let files: Vec<Arc<SharedVideoFile>> = self.state.lock().unwrap().files.values().cloned().collect();
        files.iter().map(|f| f.total_cached_frames()).sum()
    }
}

static SHARED_BROKER: OnceLock<VideoBroker> = OnceLock::new();

struct ThreadTime {
    time: f64,
    liveness: Arc<ThreadLiveness>,
}

struct ThreadLeadEntry {
    lead: f64,
    liveness: Arc<ThreadLiveness>,
}

struct StreamEntry {
    id: u64,
    stream: Arc<DecoderStream>,
    clients: HashSet<u64>,
    thread_times: HashMap<u64, ThreadTime>,
    hint: StreamHint,
}

struct RoutingState {
    streams: Vec<StreamEntry>,
    next_stream_id: u64,
    thread_lead: HashMap<u64, ThreadLeadEntry>,
    spare_sources: Vec<OwnedSource>,
    in_flight_prewarms: usize,
    closed: bool,
}

/// Manages active `DecoderStream`s for one canonical video file across all workers and clips.
pub struct SharedVideoFile {
    pub key: FileKey,
    path_cstr: CString,
    pub metadata: VideoMetadata,
    host: DollyVideoHostVTable,
    vt_prewarmed: Arc<AtomicBool>,
    client_count: Mutex<usize>,
    routing: Mutex<RoutingState>,
}

impl SharedVideoFile {
    fn new(
        key: FileKey,
        path_cstr: CString,
        metadata: VideoMetadata,
        host: DollyVideoHostVTable,
        vt_prewarmed: Arc<AtomicBool>,
        initial_source: OwnedSource,
    ) -> Self {
        Self {
            key,
            path_cstr,
            metadata,
            host,
            vt_prewarmed,
            client_count: Mutex::new(0),
            routing: Mutex::new(RoutingState {
                streams: Vec::new(),
                next_stream_id: 1,
                thread_lead: HashMap::new(),
                spare_sources: vec![initial_source],
                in_flight_prewarms: 0,
                closed: false,
            }),
        }
    }

    fn retain_client(&self) {
        let mut count = self.client_count.lock().unwrap();
        *count += 1;
    }

    fn release_client(&self) -> usize {
        let mut count = self.client_count.lock().unwrap();
        *count = count.saturating_sub(1);
        *count
    }

    fn ensure_spare_sources_prewarmed(self: &Arc<Self>) {
        let clients = *self.client_count.lock().unwrap();
        if clients < 2 {
            return;
        }
        let target = clients.min(MAX_PREWARM_SOURCES);
        let needed = {
            let mut s = self.routing.lock().unwrap();
            if s.closed {
                return;
            }
            let have = s.streams.len() + s.spare_sources.len() + s.in_flight_prewarms;
            let delta = target.saturating_sub(have);
            s.in_flight_prewarms += delta;
            delta
        };
        if needed == 0 {
            return;
        }
        let should_warm_vt = !self.vt_prewarmed.swap(true, Ordering::AcqRel);
        // Transfer one `Arc` ref per expected `finish_prewarm` callback so `self` stays valid until all complete.
        let file_ptr = Arc::as_ptr(self);
        for _ in 0..needed {
            // SAFETY: Balanced by `Arc::from_raw` in `finish_prewarm` called once per prewarm task.
            unsafe {
                Arc::increment_strong_count(file_ptr);
            }
        }
        // SAFETY: `path_cstr` is valid for the lifetime of `SharedVideoFile`, retained `needed` times.
        unsafe {
            (self.host.prewarm_sources)(self.host.ctx, file_ptr, self.path_cstr.as_ptr(), self.metadata.track_id, needed, should_warm_vt);
        }
    }

    pub fn finish_prewarm(&self, source_ptr: *mut c_void) {
        let source = unsafe { OwnedSource::from_raw(source_ptr, self.host.release_source) };
        let discarded: Option<OwnedSource>;
        {
            let mut s = self.routing.lock().unwrap();
            s.in_flight_prewarms = s.in_flight_prewarms.saturating_sub(1);
            if s.closed || s.spare_sources.len() >= MAX_PREWARM_SOURCES {
                discarded = source;
            } else {
                if let Some(src) = source {
                    s.spare_sources.push(src);
                }
                discarded = None;
            }
        }
        drop(discarded);
    }

    pub(crate) fn take_spare_source(&self) -> Option<OwnedSource> {
        let mut s = self.routing.lock().unwrap();
        if s.closed {
            return None;
        }
        s.spare_sources.pop()
    }

    #[inline]
    fn forward_match(&self) -> f64 {
        SEEK_AHEAD.min(48.0 / self.metadata.frame_rate.max(1.0))
    }

    #[inline]
    fn backward_match(&self) -> f64 {
        0.6_f64.min(32.0 / self.metadata.frame_rate.max(1.0))
    }

    /// Resolves which `DecoderStream` handles `t` for `client_id`, detaching `current` if switching streams and closing
    /// any stream that becomes orphaned. Never acquires any `DecoderStream` locks while holding `routing`.
    pub fn route(self: &Arc<Self>, t: f64, client_id: u64, current: Option<&Arc<DecoderStream>>) -> Arc<DecoderStream> {
        let fwd = self.forward_match();
        let bwd = self.backward_match();
        let thread = ThreadTracker::shared().current();

        let (chosen, chosen_count, old_count, orphaned) = {
            let mut s = self.routing.lock().unwrap();
            Self::prune_dead_threads(&mut s);

            // 1. Prefer an existing stream whose cached window already covers `t`.
            if let Some(idx) = s.streams.iter().position(|entry| {
                let h = entry.hint;
                (h.min_cached_time <= t + EPSILON && t + EPSILON < h.max_cached_end) || (h.has_first && t < h.first_time)
            }) {
                let target = Arc::clone(&s.streams[idx].stream);
                Self::record_thread_lead(&thread, t, idx, bwd, &mut s);
                let (target_count, prev_count, orphan) = Self::switch_client(client_id, current, idx, &mut s);
                (target, target_count, prev_count, orphan)
            } else if let Some(idx) = {
                // 2. Join the closest stream whose playhead can advance forward to `t` within the sliding window.
                let mut best_idx = None;
                let mut best_head = f64::NEG_INFINITY;
                for (i, entry) in s.streams.iter().enumerate() {
                    let h = entry.hint;
                    if t + EPSILON >= h.head_time && t <= h.head_time + fwd && h.head_time > best_head {
                        best_head = h.head_time;
                        best_idx = Some(i);
                    }
                }
                best_idx
            } {
                let target = Arc::clone(&s.streams[idx].stream);
                Self::record_thread_lead(&thread, t, idx, bwd, &mut s);
                let (target_count, prev_count, orphan) = Self::switch_client(client_id, current, idx, &mut s);
                (target, target_count, prev_count, orphan)
            } else if let Some(idx) = {
                // 3. Join a stream slightly ahead of `t` (e.g. a later worker block arrived before block 0 at startup).
                let mut best_idx = None;
                let mut best_head = f64::INFINITY;
                for (i, entry) in s.streams.iter().enumerate() {
                    let h = entry.hint;
                    if t < h.head_time && h.head_time - t <= bwd && h.head_time < best_head {
                        best_head = h.head_time;
                        best_idx = Some(i);
                    }
                }
                best_idx
            } {
                let target = Arc::clone(&s.streams[idx].stream);
                Self::record_thread_lead(&thread, t, idx, bwd, &mut s);
                let (target_count, prev_count, orphan) = Self::switch_client(client_id, current, idx, &mut s);
                (target, target_count, prev_count, orphan)
            } else if let Some(cur) = current
                && let Some(cur_idx) = s.streams.iter().position(|e| Arc::ptr_eq(&e.stream, cur))
                && s.streams[cur_idx].clients.len() == 1
                && s.streams[cur_idx].clients.contains(&client_id)
            {
                // 4. Sole owner of `current`: reuse in place for a random seek (preserving its LRU).
                s.streams[cur_idx].hint.head_time = t;
                s.streams[cur_idx].thread_times.clear();
                s.streams[cur_idx].thread_times.insert(thread.id, ThreadTime { time: t, liveness: thread });
                (Arc::clone(cur), 1, None, None)
            } else {
                // 5. Open an independent `DecoderStream` for this playhead (detaching from `current` if any).
                let (prev_count, orphan) = Self::detach_locked(client_id, current, &mut s);
                let stream_id = s.next_stream_id;
                s.next_stream_id = s.next_stream_id.wrapping_add(1);
                let lead = s.thread_lead.get(&thread.id).map(|e| e.lead).unwrap_or(0.0);
                let spare = s.spare_sources.pop();
                let stream = Arc::new(DecoderStream::new(
                    stream_id,
                    Arc::downgrade(self),
                    self.path_cstr.clone(),
                    self.metadata,
                    self.host,
                    spare,
                    lead,
                ));
                let initial_min = if lead > 0.0 { self.metadata.start.max(t - lead) } else { t };
                let initial_hint = StreamHint {
                    min_cached_time: initial_min,
                    max_cached_end: t,
                    head_time: t,
                    has_first: false,
                    first_time: f64::INFINITY,
                };
                let mut clients = HashSet::new();
                clients.insert(client_id);
                let mut thread_times = HashMap::new();
                thread_times.insert(thread.id, ThreadTime { time: t, liveness: thread });
                s.streams.push(StreamEntry {
                    id: stream_id,
                    stream: Arc::clone(&stream),
                    clients,
                    thread_times,
                    hint: initial_hint,
                });
                (stream, 1, prev_count, orphan)
            }
        };

        if let Some(ref orphan) = orphaned {
            orphan.close();
        }
        chosen.set_client_count(chosen_count);
        if let (Some(cur), Some(old_c)) = (current, old_count)
            && !Arc::ptr_eq(cur, &chosen)
            && orphaned.as_ref().is_none_or(|o| !Arc::ptr_eq(cur, o))
        {
            cur.set_client_count(old_c);
        }
        chosen
    }

    fn prune_dead_threads(s: &mut RoutingState) {
        if !s.thread_lead.is_empty() {
            s.thread_lead.retain(|_, v| v.liveness.is_alive());
        }
        for entry in &mut s.streams {
            if !entry.thread_times.is_empty() {
                entry.thread_times.retain(|_, v| v.liveness.is_alive());
            }
        }
    }

    fn record_thread_lead(thread: &Arc<ThreadLiveness>, t: f64, idx: usize, bwd: f64, s: &mut RoutingState) {
        s.streams[idx].thread_times.insert(
            thread.id,
            ThreadTime {
                time: t,
                liveness: Arc::clone(thread),
            },
        );
        if s.streams[idx].thread_times.len() <= 1 {
            s.thread_lead.remove(&thread.id);
            return;
        }
        let mut min_time = f64::INFINITY;
        for entry in s.streams[idx].thread_times.values() {
            if entry.time < min_time {
                min_time = entry.time;
            }
        }
        if !min_time.is_finite() {
            return;
        }
        for (&tid, entry) in &s.streams[idx].thread_times {
            let lead = bwd.min((entry.time - min_time).max(0.0));
            s.thread_lead.insert(
                tid,
                ThreadLeadEntry {
                    lead,
                    liveness: Arc::clone(&entry.liveness),
                },
            );
        }
    }

    pub fn detach(&self, client_id: u64, stream: &Arc<DecoderStream>) {
        let (remaining, orphaned) = {
            let mut s = self.routing.lock().unwrap();
            Self::prune_dead_threads(&mut s);
            Self::detach_locked(client_id, Some(stream), &mut s)
        };
        if let Some(orphan) = orphaned {
            orphan.close();
        } else if let Some(rem) = remaining {
            stream.set_client_count(rem);
        }
    }

    pub(crate) fn update_hint(&self, stream_id: u64, hint: StreamHint) {
        let mut s = self.routing.lock().unwrap();
        if let Some(entry) = s.streams.iter_mut().find(|e| e.id == stream_id) {
            entry.hint = hint;
        }
    }

    pub(crate) fn close_all(&self) {
        let (streams, spares) = {
            let mut s = self.routing.lock().unwrap();
            s.closed = true;
            let all: Vec<Arc<DecoderStream>> = s.streams.drain(..).map(|e| e.stream).collect();
            s.thread_lead.clear();
            let spares = std::mem::take(&mut s.spare_sources);
            (all, spares)
        };
        drop(spares);
        for stream in streams {
            stream.close();
        }
    }

    pub fn active_stream_count(&self) -> usize {
        self.routing.lock().unwrap().streams.len()
    }

    pub fn total_cached_frames(&self) -> usize {
        let streams = self.active_streams_snapshot();
        streams.iter().map(|s| s.cached_frame_count()).sum()
    }

    pub fn tracked_thread_lead_count(&self) -> usize {
        self.routing.lock().unwrap().thread_lead.len()
    }

    pub fn tracked_thread_time_count(&self) -> usize {
        self.routing.lock().unwrap().streams.iter().map(|e| e.thread_times.len()).sum()
    }

    pub fn current_thread_lead(&self) -> f64 {
        let tid = ThreadTracker::shared().current().id;
        self.routing.lock().unwrap().thread_lead.get(&tid).map(|e| e.lead).unwrap_or(0.0)
    }

    pub fn active_streams_snapshot(&self) -> Vec<Arc<DecoderStream>> {
        self.routing.lock().unwrap().streams.iter().map(|e| Arc::clone(&e.stream)).collect()
    }

    fn switch_client(
        client_id: u64,
        current: Option<&Arc<DecoderStream>>,
        to_idx: usize,
        s: &mut RoutingState,
    ) -> (usize, Option<usize>, Option<Arc<DecoderStream>>) {
        let target = Arc::clone(&s.streams[to_idx].stream);
        s.streams[to_idx].clients.insert(client_id);
        let target_count = s.streams[to_idx].clients.len();
        if let Some(cur) = current
            && !Arc::ptr_eq(cur, &target)
        {
            let (old_count, orphan) = Self::detach_locked(client_id, Some(cur), s);
            return (target_count, old_count, orphan);
        }
        (target_count, None, None)
    }

    fn detach_locked(client_id: u64, stream: Option<&Arc<DecoderStream>>, s: &mut RoutingState) -> (Option<usize>, Option<Arc<DecoderStream>>) {
        let Some(stream) = stream else {
            return (None, None);
        };
        let Some(idx) = s.streams.iter().position(|e| Arc::ptr_eq(&e.stream, stream)) else {
            return (None, None);
        };
        s.streams[idx].clients.remove(&client_id);
        if s.streams[idx].clients.is_empty() {
            let removed = s.streams.remove(idx);
            return (Some(0), Some(removed.stream));
        }
        (Some(s.streams[idx].clients.len()), None)
    }
}
