//! `DecoderStream` sliding-window frame index, LRU eviction, reader ownership coordination, and `StreamHint`.

use std::collections::{HashMap, HashSet};
use std::ffi::{CStr, CString, c_char, c_void};
use std::ptr::{self, NonNull};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Condvar, Mutex, Weak};

use crate::error::DollyError;
use crate::video::broker::{SharedVideoFile, VideoMetadata};

/// Tolerance on presentation times, well under any frame's length.
pub const EPSILON: f64 = 1e-4;
/// How far past the frame shown decoding forward is still cheaper than opening the reader again.
pub const SEEK_AHEAD: f64 = 1.0;
/// Base decoded NV12 pixel buffer window retained per single-client VideoLayer.
pub const CACHE_CAPACITY: usize = 24;
/// Shared streams retain at least this many frames before pruning behind the slowest attached worker.
pub const SHARED_PRUNE_FLOOR: usize = 36;
/// Minimum cache capacity once shared across >= 2 clients (covers default 4-worker x 8-frame block = 32 frames).
pub const MIN_SHARED_CAPACITY: usize = 48;
/// Hard ceiling on decoded NV12 buffers held by one shared stream.
pub const MAX_SHARED_CAPACITY: usize = 96;

/// Routing summary of a `DecoderStream` read under `SharedVideoFile`'s lock without nesting the stream's locks.
#[derive(Clone, Copy, Debug)]
pub struct StreamHint {
    pub min_cached_time: f64,
    pub max_cached_end: f64,
    pub head_time: f64,
    pub has_first: bool,
    pub first_time: f64,
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct DollyVideoRawFrame {
    pub has_frame: bool,
    pub time: f64,
    pub raw_ptr: *mut c_void,
    pub raw_id: usize,
    pub buffer_bytes: usize,
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct DollyVideoFrameResult {
    pub frame_ptr: *mut c_void,
    pub cache_hit: bool,
    pub decoded_delta: i64,
    pub seeks_delta: i64,
}

/// Host callbacks implemented in Swift for Apple AVFoundation / CoreVideo / Metal operations.
#[repr(C)]
#[derive(Clone, Copy)]
pub struct DollyVideoHostVTable {
    pub ctx: *mut c_void,
    pub load_initial: unsafe extern "C" fn(
        ctx: *mut c_void,
        path_utf8: *const c_char,
        out_meta: *mut VideoMetadata,
        out_source: *mut *mut c_void,
        out_err: *mut *mut c_char,
    ) -> bool,
    pub load_source:
        unsafe extern "C" fn(ctx: *mut c_void, path_utf8: *const c_char, track_id: i32, out_source: *mut *mut c_void, out_err: *mut *mut c_char) -> bool,
    pub prewarm_sources:
        unsafe extern "C" fn(ctx: *mut c_void, file: *const SharedVideoFile, path_utf8: *const c_char, track_id: i32, needed: usize, warm_vt: bool),
    pub open_reader: unsafe extern "C" fn(
        ctx: *mut c_void,
        source_ptr: *mut c_void,
        from_seconds: f64,
        out_reader: *mut *mut c_void,
        out_first: *mut DollyVideoRawFrame,
        out_ended: *mut bool,
        out_err: *mut *mut c_char,
    ) -> bool,
    pub read_next: unsafe extern "C" fn(
        ctx: *mut c_void,
        reader_ptr: *mut c_void,
        out_frame: *mut DollyVideoRawFrame,
        out_ended: *mut bool,
        out_err: *mut *mut c_char,
    ) -> bool,
    pub materialize:
        unsafe extern "C" fn(ctx: *mut c_void, raw_ptr: *mut c_void, time: f64, out_decoded_ptr: *mut *mut c_void, out_err: *mut *mut c_char) -> bool,
    pub release_source: unsafe extern "C" fn(source_ptr: *mut c_void),
    pub cancel_and_release_reader: unsafe extern "C" fn(reader_ptr: *mut c_void),
    pub release_raw_frame: unsafe extern "C" fn(raw_ptr: *mut c_void),
    pub retain_decoded_frame: unsafe extern "C" fn(decoded_ptr: *mut c_void) -> *mut c_void,
    pub release_decoded_frame: unsafe extern "C" fn(decoded_ptr: *mut c_void),
}

// SAFETY: Host vtable pointers live in the process image and all callbacks are thread-safe.
unsafe impl Send for DollyVideoHostVTable {}
unsafe impl Sync for DollyVideoHostVTable {}

/// Converts a `libc::malloc`-allocated C error string returned by host callbacks into `String` and frees it.
pub(crate) unsafe fn take_host_error(err_ptr: *mut c_char, fallback: &str) -> String {
    if err_ptr.is_null() {
        return fallback.to_string();
    }
    // SAFETY: Caller guarantees `err_ptr` was allocated with `strdup`/`malloc` and is NUL-terminated.
    let msg = unsafe { CStr::from_ptr(err_ptr) }.to_string_lossy().into_owned();
    // SAFETY: `err_ptr` was allocated by `strdup`/`malloc`.
    unsafe {
        libc::free(err_ptr as *mut c_void);
    }
    msg
}

pub struct OwnedSource {
    ptr: NonNull<c_void>,
    release: unsafe extern "C" fn(*mut c_void),
}

// SAFETY: Host `VideoSource` handles are `@unchecked Sendable` and transferred across exclusive ownership.
unsafe impl Send for OwnedSource {}
unsafe impl Sync for OwnedSource {}

impl OwnedSource {
    pub unsafe fn from_raw(ptr: *mut c_void, release: unsafe extern "C" fn(*mut c_void)) -> Option<Self> {
        NonNull::new(ptr).map(|ptr| Self { ptr, release })
    }

    pub fn as_ptr(&self) -> *mut c_void {
        self.ptr.as_ptr()
    }
}

impl Drop for OwnedSource {
    fn drop(&mut self) {
        // SAFETY: `self.ptr` is owned and released once.
        unsafe {
            (self.release)(self.ptr.as_ptr());
        }
    }
}

pub struct OwnedReader {
    ptr: NonNull<c_void>,
    release: unsafe extern "C" fn(*mut c_void),
}

// SAFETY: Reader handles are accessed exclusively while holding `reader_busy`.
unsafe impl Send for OwnedReader {}
unsafe impl Sync for OwnedReader {}

impl OwnedReader {
    unsafe fn from_raw(ptr: *mut c_void, release: unsafe extern "C" fn(*mut c_void)) -> Option<Self> {
        NonNull::new(ptr).map(|ptr| Self { ptr, release })
    }

    fn as_ptr(&self) -> *mut c_void {
        self.ptr.as_ptr()
    }
}

impl Drop for OwnedReader {
    fn drop(&mut self) {
        // SAFETY: `self.ptr` is owned and cancelled/released once.
        unsafe {
            (self.release)(self.ptr.as_ptr());
        }
    }
}

pub struct OwnedRawBuffer {
    ptr: NonNull<c_void>,
    pub id: usize,
    pub bytes: usize,
    release: unsafe extern "C" fn(*mut c_void),
}

// SAFETY: `CVPixelBuffer` is thread-safe for read/retain/release across worker threads.
unsafe impl Send for OwnedRawBuffer {}
unsafe impl Sync for OwnedRawBuffer {}

impl OwnedRawBuffer {
    unsafe fn from_raw(ptr: *mut c_void, id: usize, bytes: usize, release: unsafe extern "C" fn(*mut c_void)) -> Option<Self> {
        NonNull::new(ptr).map(|ptr| Self { ptr, id, bytes, release })
    }

    fn as_ptr(&self) -> *mut c_void {
        self.ptr.as_ptr()
    }
}

impl Drop for OwnedRawBuffer {
    fn drop(&mut self) {
        // SAFETY: `self.ptr` is owned and released once.
        unsafe {
            (self.release)(self.ptr.as_ptr());
        }
    }
}

pub struct OwnedDecodedFrame {
    ptr: NonNull<c_void>,
    pub raw_id: usize,
    pub bytes: usize,
    retain: unsafe extern "C" fn(*mut c_void) -> *mut c_void,
    release: unsafe extern "C" fn(*mut c_void),
}

// SAFETY: `DecodedVideoFrame` is immutable and `@unchecked Sendable`.
unsafe impl Send for OwnedDecodedFrame {}
unsafe impl Sync for OwnedDecodedFrame {}

impl OwnedDecodedFrame {
    unsafe fn from_raw(
        ptr: *mut c_void,
        raw_id: usize,
        bytes: usize,
        retain: unsafe extern "C" fn(*mut c_void) -> *mut c_void,
        release: unsafe extern "C" fn(*mut c_void),
    ) -> Option<Self> {
        NonNull::new(ptr).map(|ptr| Self {
            ptr,
            raw_id,
            bytes,
            retain,
            release,
        })
    }

    pub fn into_raw(self) -> *mut c_void {
        let ptr = self.ptr.as_ptr();
        std::mem::forget(self);
        ptr
    }
}

impl Clone for OwnedDecodedFrame {
    fn clone(&self) -> Self {
        // SAFETY: `self.ptr` is live and `retain` returns a new retained handle.
        let cloned = unsafe { (self.retain)(self.ptr.as_ptr()) };
        Self {
            ptr: NonNull::new(cloned).expect("video: retain_decoded_frame returned null"),
            raw_id: self.raw_id,
            bytes: self.bytes,
            retain: self.retain,
            release: self.release,
        }
    }
}

impl Drop for OwnedDecodedFrame {
    fn drop(&mut self) {
        // SAFETY: `self.ptr` is owned and released once.
        unsafe {
            (self.release)(self.ptr.as_ptr());
        }
    }
}

pub struct FrameResult {
    pub frame: OwnedDecodedFrame,
    pub cache_hit: bool,
    pub decoded_delta: i64,
    pub seeks_delta: i64,
}

struct RawFrame {
    time: f64,
    buffer: OwnedRawBuffer,
    decoded: Option<OwnedDecodedFrame>,
}

struct CachedFrame {
    time: f64,
    end: f64,
    is_first: bool,
    lru_seq: u64,
    frame: OwnedDecodedFrame,
}

struct ClientActivity {
    time: f64,
    seq: u64,
}

struct WaiterSignal {
    ready: Mutex<bool>,
    cvar: Condvar,
}

impl WaiterSignal {
    fn new() -> Self {
        Self {
            ready: Mutex::new(false),
            cvar: Condvar::new(),
        }
    }

    fn wait(&self) {
        let mut guard = self.ready.lock().unwrap();
        while !*guard {
            guard = self.cvar.wait(guard).unwrap();
        }
    }

    fn signal(&self) {
        let mut guard = self.ready.lock().unwrap();
        *guard = true;
        self.cvar.notify_all();
    }
}

struct FrameWaiter {
    target_time: f64,
    sig: WaiterSignal,
}

impl FrameWaiter {
    fn new(target_time: f64) -> Self {
        Self {
            target_time,
            sig: WaiterSignal::new(),
        }
    }
}

struct CacheState {
    closed: bool,
    reader_torn_down: bool,
    reader_busy: bool,
    waiters: Vec<Arc<FrameWaiter>>,
    close_waiters: Vec<Arc<WaiterSignal>>,
    /// Kept sorted ascending by `time` for O(log N) bisect lookup and contiguous hint scanning.
    frame_cache: Vec<CachedFrame>,
    lru_seq: u64,
    client_activity: HashMap<u64, ClientActivity>,
    activity_seq: u64,
    last_reported_head: f64,
    head_time: Option<f64>,
    has_open_reader: bool,
    reader_ended: bool,
    pending_lead: f64,
}

struct ReaderState {
    source: Option<OwnedSource>,
    reader: Option<OwnedReader>,
    current: Option<RawFrame>,
    next: Option<RawFrame>,
    ended: bool,
}

enum TryAcquire {
    Hit(OwnedDecodedFrame),
    OwnReader,
    Wait(Arc<FrameWaiter>),
    Miss,
}

enum FrameAcquire {
    Closed,
    Hit(OwnedDecodedFrame),
    OwnReader,
    Wait(Arc<FrameWaiter>),
}

enum CloseAction {
    Done,
    TearDown,
    Wait(Arc<WaiterSignal>),
}

struct ReaderGuard<'a> {
    stream: &'a DecoderStream,
}

impl Drop for ReaderGuard<'_> {
    fn drop(&mut self) {
        self.stream.release_reader();
    }
}

/// One sequential reader and bounded sliding frame window shared by clients tracking the same playhead.
///
/// Lock order is strictly `reader_busy` (exclusive owner) -> `cache` (leaf mutex, nanoseconds only). `cache` is never
/// held across host track loading, reader creation/start, sample reading, or Metal texture materialization.
pub struct DecoderStream {
    pub id: u64,
    file: Weak<SharedVideoFile>,
    path_cstr: CString,
    metadata: VideoMetadata,
    host: DollyVideoHostVTable,
    cache: Mutex<CacheState>,
    reader_state: Mutex<ReaderState>,
    atomic_client_count: AtomicUsize,
    atomic_buffer_bytes: AtomicUsize,
    atomic_cached_count: AtomicUsize,
}

impl DecoderStream {
    pub(crate) fn new(
        id: u64,
        file: Weak<SharedVideoFile>,
        path_cstr: CString,
        metadata: VideoMetadata,
        host: DollyVideoHostVTable,
        initial_source: Option<OwnedSource>,
        initial_lead: f64,
    ) -> Self {
        Self {
            id,
            file,
            path_cstr,
            metadata,
            host,
            cache: Mutex::new(CacheState {
                closed: false,
                reader_torn_down: false,
                reader_busy: false,
                waiters: Vec::new(),
                close_waiters: Vec::new(),
                frame_cache: Vec::new(),
                lru_seq: 0,
                client_activity: HashMap::new(),
                activity_seq: 0,
                last_reported_head: f64::NEG_INFINITY,
                head_time: None,
                has_open_reader: false,
                reader_ended: false,
                pending_lead: initial_lead,
            }),
            reader_state: Mutex::new(ReaderState {
                source: initial_source,
                reader: None,
                current: None,
                next: None,
                ended: false,
            }),
            atomic_client_count: AtomicUsize::new(1),
            atomic_buffer_bytes: AtomicUsize::new(0),
            atomic_cached_count: AtomicUsize::new(0),
        }
    }

    pub fn set_client_count(&self, count: usize) {
        self.atomic_client_count.store(count.max(1), Ordering::Relaxed);
    }

    pub fn cached_frame_count(&self) -> usize {
        self.atomic_cached_count.load(Ordering::Relaxed)
    }

    pub fn share_bytes(&self) -> usize {
        let total = self.atomic_buffer_bytes.load(Ordering::Relaxed);
        let clients = self.atomic_client_count.load(Ordering::Relaxed).max(1);
        total / clients
    }

    pub fn has_open_reader(&self) -> bool {
        self.cache.lock().unwrap().has_open_reader
    }

    pub fn is_reader_ended(&self) -> bool {
        self.cache.lock().unwrap().reader_ended
    }

    /// Fast path for a client already attached to this stream: returns the frame if cached or forward-reachable, or
    /// `None` if the caller should consult `SharedVideoFile::route` first.
    pub fn try_frame(&self, t: f64, seconds: f64, client_id: u64) -> Result<Option<FrameResult>, DollyError> {
        loop {
            let step = {
                let mut s = self.cache.lock().unwrap();
                if s.closed {
                    TryAcquire::Miss
                } else if let Some(hit) = Self::cached_frame(t, &mut s) {
                    Self::record_activity(client_id, t, &mut s);
                    TryAcquire::Hit(hit)
                } else if let Some(head) = s.head_time
                    && t + EPSILON >= head
                    && t <= head + SEEK_AHEAD
                {
                    if !s.reader_busy {
                        s.reader_busy = true;
                        TryAcquire::OwnReader
                    } else {
                        let waiter = Arc::new(FrameWaiter::new(t));
                        s.waiters.push(Arc::clone(&waiter));
                        TryAcquire::Wait(waiter)
                    }
                } else {
                    TryAcquire::Miss
                }
            };

            match step {
                TryAcquire::Hit(frame) => {
                    return Ok(Some(FrameResult {
                        frame,
                        cache_hit: true,
                        decoded_delta: 0,
                        seeks_delta: 0,
                    }));
                }
                TryAcquire::Miss => return Ok(None),
                TryAcquire::Wait(waiter) => {
                    waiter.sig.wait();
                }
                TryAcquire::OwnReader => {
                    let (result, hint_update) = {
                        let _guard = ReaderGuard { stream: self };
                        let mut rs = self.reader_state.lock().unwrap();
                        let forward_ok = rs.current.as_ref().is_some_and(|c| t + EPSILON >= c.time && t <= c.time + SEEK_AHEAD);
                        if !forward_ok {
                            (None, None)
                        } else {
                            let (res, hint) = self.advance_with_reader(&mut rs, t, seconds, client_id, Some(f64::NEG_INFINITY), 0, 0, false)?;
                            (Some(res), hint)
                        }
                    };
                    if let Some(hint) = hint_update
                        && let Some(file) = self.file.upgrade()
                    {
                        file.update_hint(self.id, hint);
                    }
                    return Ok(result);
                }
            }
        }
    }

    /// Fetches the frame at file time `t`, hitting the cache, advancing forward, or seeking the reader as needed.
    pub fn frame(&self, t: f64, seconds: f64, client_id: u64) -> Result<FrameResult, DollyError> {
        loop {
            let step = {
                let mut s = self.cache.lock().unwrap();
                if s.closed {
                    FrameAcquire::Closed
                } else if let Some(hit) = Self::cached_frame(t, &mut s) {
                    Self::record_activity(client_id, t, &mut s);
                    FrameAcquire::Hit(hit)
                } else if !s.reader_busy {
                    s.reader_busy = true;
                    FrameAcquire::OwnReader
                } else {
                    let waiter = Arc::new(FrameWaiter::new(t));
                    s.waiters.push(Arc::clone(&waiter));
                    FrameAcquire::Wait(waiter)
                }
            };

            match step {
                FrameAcquire::Closed => return Err(DollyError::Video("video: decoder stream closed".to_owned())),
                FrameAcquire::Hit(frame) => {
                    return Ok(FrameResult {
                        frame,
                        cache_hit: true,
                        decoded_delta: 0,
                        seeks_delta: 0,
                    });
                }
                FrameAcquire::Wait(waiter) => {
                    waiter.sig.wait();
                }
                FrameAcquire::OwnReader => {
                    let (result, hint_update) = {
                        let _guard = ReaderGuard { stream: self };
                        let mut rs = self.reader_state.lock().unwrap();
                        let mut seeks_delta = 0_i64;
                        let mut decoded_delta = 0_i64;
                        let cache_from: Option<f64>;

                        let forward_ok = rs.current.as_ref().is_some_and(|c| t + EPSILON >= c.time && t <= c.time + SEEK_AHEAD);
                        if forward_ok {
                            cache_from = Some(f64::NEG_INFINITY);
                        } else {
                            let clients = self.atomic_client_count.load(Ordering::Relaxed);
                            let lead = {
                                let mut s = self.cache.lock().unwrap();
                                let v = s.pending_lead;
                                s.pending_lead = 0.0;
                                v
                            };
                            let custom_from: Option<f64>;
                            if clients > 1
                                && let Some(old_head) = rs.current.as_ref().map(|c| c.time)
                                && t < old_head
                            {
                                let target_start = self.metadata.start.max(t.min(old_head - 0.55));
                                custom_from = Some(self.metadata.start.max(target_start - self.base_preroll()));
                                cache_from = Some(target_start);
                            } else if rs.current.is_none() && lead > 0.0 {
                                let target_start = self.metadata.start.max(t - lead - EPSILON);
                                custom_from = Some(self.metadata.start.max(target_start - self.base_preroll()));
                                cache_from = Some(target_start);
                            } else {
                                custom_from = None;
                                cache_from = None;
                            }
                            decoded_delta += self.open_with_reader(&mut rs, t, custom_from)?;
                            seeks_delta += 1;
                        }

                        self.advance_with_reader(&mut rs, t, seconds, client_id, cache_from, decoded_delta, seeks_delta, seeks_delta > 0)?
                    };
                    if let Some(hint) = hint_update
                        && let Some(file) = self.file.upgrade()
                    {
                        file.update_hint(self.id, hint);
                    }
                    return Ok(result);
                }
            }
        }
    }

    pub fn close(&self) {
        loop {
            let (action, woken, dropped) = {
                let mut s = self.cache.lock().unwrap();
                s.closed = true;
                let dropped = std::mem::take(&mut s.frame_cache);
                s.client_activity.clear();
                s.head_time = None;
                self.atomic_buffer_bytes.store(0, Ordering::Relaxed);
                self.atomic_cached_count.store(0, Ordering::Relaxed);
                let pending = std::mem::take(&mut s.waiters);

                if s.reader_torn_down {
                    (CloseAction::Done, pending, dropped)
                } else if !s.reader_busy {
                    s.reader_busy = true;
                    (CloseAction::TearDown, pending, dropped)
                } else {
                    let sig = Arc::new(WaiterSignal::new());
                    s.close_waiters.push(Arc::clone(&sig));
                    (CloseAction::Wait(sig), pending, dropped)
                }
            };
            drop(dropped);
            for waiter in woken {
                waiter.sig.signal();
            }

            match action {
                CloseAction::Done => return,
                CloseAction::Wait(sig) => sig.wait(),
                CloseAction::TearDown => {
                    {
                        let mut rs = self.reader_state.lock().unwrap();
                        rs.reader = None;
                        rs.source = None;
                        rs.current = None;
                        rs.next = None;
                        rs.ended = false;
                    }
                    let (to_wake, closers, more_dropped) = {
                        let mut s = self.cache.lock().unwrap();
                        s.reader_torn_down = true;
                        s.has_open_reader = false;
                        s.reader_ended = false;
                        s.reader_busy = false;
                        let more = std::mem::take(&mut s.frame_cache);
                        s.client_activity.clear();
                        self.atomic_buffer_bytes.store(0, Ordering::Relaxed);
                        self.atomic_cached_count.store(0, Ordering::Relaxed);
                        let w = std::mem::take(&mut s.waiters);
                        let c = std::mem::take(&mut s.close_waiters);
                        (w, c, more)
                    };
                    drop(more_dropped);
                    for waiter in to_wake {
                        waiter.sig.signal();
                    }
                    for sig in closers {
                        sig.signal();
                    }
                    return;
                }
            }
        }
    }

    fn release_reader(&self) {
        let (to_wake, closers) = {
            let mut s = self.cache.lock().unwrap();
            s.reader_busy = false;
            let w = std::mem::take(&mut s.waiters);
            let c = std::mem::take(&mut s.close_waiters);
            (w, c)
        };
        for waiter in to_wake {
            waiter.sig.signal();
        }
        for sig in closers {
            sig.signal();
        }
    }

    fn base_preroll(&self) -> f64 {
        (3.0 / self.metadata.frame_rate.max(1.0)).clamp(0.05, 0.25)
    }

    fn materialize(&self, raw: &mut RawFrame) -> Result<OwnedDecodedFrame, DollyError> {
        if let Some(existing) = &raw.decoded {
            return Ok(existing.clone());
        }
        let mut decoded_ptr: *mut c_void = ptr::null_mut();
        let mut err_ptr: *mut c_char = ptr::null_mut();
        // SAFETY: Host callback reads `raw.buffer` and returns a retained `DecodedVideoFrame` or error string.
        let ok = unsafe { (self.host.materialize)(self.host.ctx, raw.buffer.as_ptr(), raw.time, &mut decoded_ptr, &mut err_ptr) };
        if !ok {
            return Err(DollyError::Video(unsafe { take_host_error(err_ptr, "video: materialize failed") }));
        }
        let made = unsafe {
            OwnedDecodedFrame::from_raw(
                decoded_ptr,
                raw.buffer.id,
                raw.buffer.bytes,
                self.host.retain_decoded_frame,
                self.host.release_decoded_frame,
            )
        }
        .ok_or_else(|| DollyError::Video("video: materialize returned null frame".to_owned()))?;
        raw.decoded = Some(made.clone());
        Ok(made)
    }

    #[allow(clippy::too_many_arguments)]
    fn advance_with_reader(
        &self,
        rs: &mut ReaderState,
        t: f64,
        seconds: f64,
        client_id: u64,
        cache_from: Option<f64>,
        initial_decoded: i64,
        initial_seeks: i64,
        force_hint: bool,
    ) -> Result<(FrameResult, Option<StreamHint>), DollyError> {
        let mut decoded = initial_decoded;
        while rs.next.as_ref().is_some_and(|n| n.time <= t + EPSILON) {
            let next_time = rs.next.as_ref().unwrap().time;
            if let Some(cf) = cache_from
                && next_time > cf - EPSILON
                && let Some(mut c) = rs.current.take()
            {
                let frame = self.materialize(&mut c)?;
                let is_first = frame_time_is_first(c.time, self.metadata.start);
                let cur_raw = (c.buffer.id, c.buffer.bytes);
                let next_raw = rs.next.as_ref().map(|n| (n.buffer.id, n.buffer.bytes));
                rs.current = Some(c);
                if !self.publish_intermediate(c_time_from(&rs.current), next_time, is_first, frame, Some(cur_raw), next_raw) {
                    return Err(DollyError::Video("video: decoder stream closed".to_owned()));
                }
            } else if self.cache.lock().unwrap().closed {
                return Err(DollyError::Video("video: decoder stream closed".to_owned()));
            }

            let popped_next = rs.next.take();
            rs.current = popped_next;
            let next_read = self.read_next_with_reader(rs)?;
            if next_read.is_some() {
                decoded += 1;
            }
            rs.next = next_read;
        }

        // Before the first frame there is: the first frame.
        if rs.current.is_none() {
            rs.current = rs.next.take();
            let next_read = self.read_next_with_reader(rs)?;
            if next_read.is_some() {
                decoded += 1;
            }
            rs.next = next_read;
        }

        let Some(mut current) = rs.current.take() else {
            return Err(DollyError::Video(format!("video: no frame at {seconds} s")));
        };
        let cur_time = current.time;
        let current_frame = self.materialize(&mut current)?;
        rs.current = Some(current);

        let end = rs.next.as_ref().map(|n| n.time).unwrap_or(if rs.ended { f64::INFINITY } else { cur_time });
        let cur_raw = rs.current.as_ref().map(|c| (c.buffer.id, c.buffer.bytes));
        let next_raw = rs.next.as_ref().map(|n| (n.buffer.id, n.buffer.bytes));
        let is_first = frame_time_is_first(cur_time, self.metadata.start);

        let mut dropped = Vec::new();
        let (closed, hint) = {
            let mut s = self.cache.lock().unwrap();
            if s.closed {
                (true, None)
            } else {
                if end > cur_time {
                    Self::record_cached(cur_time, end, is_first, current_frame.clone(), &mut s, &mut dropped);
                }
                s.head_time = Some(cur_time);
                s.reader_ended = rs.ended;
                Self::record_activity(client_id, t, &mut s);
                self.evict_if_needed(&mut s, &mut dropped);
                self.sync_stats(cur_raw, next_raw, &s);
                let hint = self.make_hint_if_changed(&mut s, force_hint);
                (false, hint)
            }
        };
        drop(dropped);

        if closed {
            return Err(DollyError::Video("video: decoder stream closed".to_owned()));
        }

        Ok((
            FrameResult {
                frame: current_frame,
                cache_hit: false,
                decoded_delta: decoded,
                seeks_delta: initial_seeks,
            },
            hint,
        ))
    }

    fn publish_intermediate(
        &self,
        frame_time: f64,
        end: f64,
        is_first: bool,
        frame: OwnedDecodedFrame,
        cur_raw: Option<(usize, usize)>,
        next_raw: Option<(usize, usize)>,
    ) -> bool {
        let mut dropped = Vec::new();
        let (ok, to_wake) = {
            let mut s = self.cache.lock().unwrap();
            if s.closed {
                (false, Vec::new())
            } else {
                Self::record_cached(frame_time, end, is_first, frame, &mut s, &mut dropped);
                s.head_time = Some(frame_time);
                let mut woken = Vec::new();
                if !s.waiters.is_empty() {
                    let mut remaining = Vec::with_capacity(s.waiters.len());
                    for waiter in s.waiters.drain(..) {
                        let wt = waiter.target_time;
                        if (frame_time <= wt + EPSILON && wt + EPSILON < end) || (is_first && wt < frame_time) {
                            woken.push(waiter);
                        } else {
                            remaining.push(waiter);
                        }
                    }
                    s.waiters = remaining;
                    if !woken.is_empty() {
                        self.sync_stats(cur_raw, next_raw, &s);
                    }
                }
                (true, woken)
            }
        };
        drop(dropped);
        for waiter in to_wake {
            waiter.sig.signal();
        }
        ok
    }

    fn record_activity(client_id: u64, time: f64, s: &mut CacheState) {
        s.activity_seq = s.activity_seq.wrapping_add(1);
        s.client_activity.insert(client_id, ClientActivity { time, seq: s.activity_seq });
    }

    /// Bisects the time-sorted sliding window for the cached frame covering `t`, updating its LRU sequence.
    fn cached_frame(t: f64, s: &mut CacheState) -> Option<OwnedDecodedFrame> {
        if let Some(first) = s.frame_cache.first_mut()
            && first.is_first
            && t < first.time
        {
            s.lru_seq = s.lru_seq.wrapping_add(1);
            first.lru_seq = s.lru_seq;
            return Some(first.frame.clone());
        }

        let pos = s.frame_cache.partition_point(|e| e.time <= t + EPSILON);
        let mut idx = pos;
        while idx > 0 {
            idx -= 1;
            let e = &mut s.frame_cache[idx];
            if (e.time <= t + EPSILON && t + EPSILON < e.end) || (e.is_first && t < e.time) {
                s.lru_seq = s.lru_seq.wrapping_add(1);
                e.lru_seq = s.lru_seq;
                return Some(e.frame.clone());
            }
            if e.end + EPSILON < t {
                break;
            }
        }
        None
    }

    fn record_cached(time: f64, end: f64, is_first: bool, frame: OwnedDecodedFrame, s: &mut CacheState, dropped: &mut Vec<CachedFrame>) {
        s.lru_seq = s.lru_seq.wrapping_add(1);
        let seq = s.lru_seq;

        let check_from = s.frame_cache.partition_point(|e| e.time < time - EPSILON);
        if check_from < s.frame_cache.len() && (s.frame_cache[check_from].time - time).abs() < EPSILON {
            let old = std::mem::replace(
                &mut s.frame_cache[check_from],
                CachedFrame {
                    time,
                    end,
                    is_first,
                    lru_seq: seq,
                    frame,
                },
            );
            dropped.push(old);
            return;
        }

        let insert_at = s.frame_cache.partition_point(|e| e.time < time);
        s.frame_cache.insert(
            insert_at,
            CachedFrame {
                time,
                end,
                is_first,
                lru_seq: seq,
                frame,
            },
        );
    }

    fn capacity(&self) -> usize {
        let clients = self.atomic_client_count.load(Ordering::Relaxed);
        if clients <= 1 {
            CACHE_CAPACITY
        } else {
            (clients * 16).clamp(MIN_SHARED_CAPACITY, MAX_SHARED_CAPACITY)
        }
    }

    fn evict_if_needed(&self, s: &mut CacheState, dropped: &mut Vec<CachedFrame>) {
        let clients = self.atomic_client_count.load(Ordering::Relaxed);
        let hard_cap = self.capacity();

        let stale_horizon = s.activity_seq.saturating_sub(64);
        if stale_horizon > 0 && s.client_activity.len() > clients {
            s.client_activity.retain(|_, v| v.seq >= stale_horizon);
        }

        // In multi-worker renders, drop frames strictly older than every recently active worker once past the floor.
        if clients > 1 && s.client_activity.len() > 1 && s.frame_cache.len() > SHARED_PRUNE_FLOOR {
            let mut min_client = f64::INFINITY;
            for entry in s.client_activity.values() {
                if entry.seq >= stale_horizon && entry.time < min_client {
                    min_client = entry.time;
                }
            }
            if min_client.is_finite() {
                let cutoff = min_client - EPSILON;
                let max_remove = s.frame_cache.len().saturating_sub(SHARED_PRUNE_FLOOR);
                let mut candidates: Vec<(u64, usize)> = s
                    .frame_cache
                    .iter()
                    .enumerate()
                    .filter(|(_, e)| e.end <= cutoff)
                    .map(|(idx, e)| (e.lru_seq, idx))
                    .collect();
                if !candidates.is_empty() {
                    if candidates.len() > max_remove {
                        candidates.sort_unstable_by_key(|&(seq, _)| seq);
                        candidates.truncate(max_remove);
                    }
                    let mut remove_indices: Vec<usize> = candidates.into_iter().map(|(_, idx)| idx).collect();
                    remove_indices.sort_unstable();
                    let mut remove_iter = remove_indices.into_iter().peekable();
                    let mut i = 0_usize;
                    let old_entries = std::mem::take(&mut s.frame_cache);
                    s.frame_cache.reserve(old_entries.len());
                    for entry in old_entries {
                        if remove_iter.peek() == Some(&i) {
                            remove_iter.next();
                            dropped.push(entry);
                        } else {
                            s.frame_cache.push(entry);
                        }
                        i += 1;
                    }
                }
            }
        }

        if s.frame_cache.len() > hard_cap {
            let excess = s.frame_cache.len() - hard_cap;
            let mut seqs: Vec<u64> = s.frame_cache.iter().map(|e| e.lru_seq).collect();
            let (_, nth, _) = seqs.select_nth_unstable(excess - 1);
            let cutoff_seq = *nth;
            let old_entries = std::mem::take(&mut s.frame_cache);
            s.frame_cache.reserve(hard_cap);
            for entry in old_entries {
                if entry.lru_seq <= cutoff_seq {
                    dropped.push(entry);
                } else {
                    s.frame_cache.push(entry);
                }
            }
        }
    }

    fn open_with_reader(&self, rs: &mut ReaderState, t: f64, custom_from: Option<f64>) -> Result<i64, DollyError> {
        let preroll = self.base_preroll();
        let from = custom_from.unwrap_or_else(|| self.metadata.start.max(t - preroll));
        let mut decoded = self.open_reader(rs, from)?;
        // Fallback for low-FPS / VFR tracks where the frame covering `t` started earlier than `preroll`.
        if custom_from.is_none() && preroll < 0.25 && from > self.metadata.start && rs.next.as_ref().is_some_and(|first| first.time > t + EPSILON) {
            decoded += self.open_reader(rs, self.metadata.start.max(t - 0.25))?;
        }
        Ok(decoded)
    }

    fn clear_reader_state(&self, rs: &mut ReaderState) {
        rs.reader = None;
        rs.current = None;
        rs.next = None;
        rs.ended = false;
        let mut s = self.cache.lock().unwrap();
        s.head_time = None;
        s.has_open_reader = false;
        s.reader_ended = false;
        self.sync_stats(None, None, &s);
    }

    fn open_reader(&self, rs: &mut ReaderState, from: f64) -> Result<i64, DollyError> {
        // Clear reader pointers immediately after cancelling so any subsequent failure never leaves a cancelled
        // reader attached to `current`/`next`.
        self.clear_reader_state(rs);

        if rs.source.is_none() {
            if let Some(spare) = self.file.upgrade().and_then(|f| f.take_spare_source()) {
                rs.source = Some(spare);
            } else {
                let mut src_ptr: *mut c_void = ptr::null_mut();
                let mut err_ptr: *mut c_char = ptr::null_mut();
                // SAFETY: Valid C string path and out-pointers.
                let ok = unsafe { (self.host.load_source)(self.host.ctx, self.path_cstr.as_ptr(), self.metadata.track_id, &mut src_ptr, &mut err_ptr) };
                if !ok {
                    return Err(DollyError::Video(unsafe { take_host_error(err_ptr, "video: load source failed") }));
                }
                rs.source = unsafe { OwnedSource::from_raw(src_ptr, self.host.release_source) };
            }
        }

        let source_ptr = rs
            .source
            .as_ref()
            .ok_or_else(|| DollyError::Video("video: missing source".to_owned()))?
            .as_ptr();
        let mut reader_ptr: *mut c_void = ptr::null_mut();
        let mut first_raw = DollyVideoRawFrame {
            has_frame: false,
            time: 0.0,
            raw_ptr: ptr::null_mut(),
            raw_id: 0,
            buffer_bytes: 0,
        };
        let mut reached_end = false;
        let mut err_ptr: *mut c_char = ptr::null_mut();
        // SAFETY: `source_ptr` is owned and valid while holding `reader_state`.
        let ok = unsafe { (self.host.open_reader)(self.host.ctx, source_ptr, from, &mut reader_ptr, &mut first_raw, &mut reached_end, &mut err_ptr) };
        if !ok {
            return Err(DollyError::Video(unsafe { take_host_error(err_ptr, "video: open reader failed") }));
        }

        let reader = unsafe { OwnedReader::from_raw(reader_ptr, self.host.cancel_and_release_reader) }
            .ok_or_else(|| DollyError::Video("video: open_reader returned null reader".to_owned()))?;
        let first = if first_raw.has_frame {
            let buffer = unsafe { OwnedRawBuffer::from_raw(first_raw.raw_ptr, first_raw.raw_id, first_raw.buffer_bytes, self.host.release_raw_frame) }
                .ok_or_else(|| DollyError::Video("video: open_reader returned null raw frame".to_owned()))?;
            Some(RawFrame {
                time: first_raw.time,
                buffer,
                decoded: None,
            })
        } else {
            None
        };
        let first_time = first.as_ref().map(|f| f.time);

        rs.reader = Some(reader);
        rs.current = None;
        rs.next = first;
        rs.ended = reached_end;

        let had_first = first_time.is_some();
        {
            let mut s = self.cache.lock().unwrap();
            s.head_time = first_time;
            s.has_open_reader = true;
            s.reader_ended = reached_end;
        }
        Ok(i64::from(had_first))
    }

    fn read_next_with_reader(&self, rs: &mut ReaderState) -> Result<Option<RawFrame>, DollyError> {
        if rs.ended {
            return Ok(None);
        }
        let Some(reader) = rs.reader.as_ref() else {
            return Ok(None);
        };
        let mut next_raw = DollyVideoRawFrame {
            has_frame: false,
            time: 0.0,
            raw_ptr: ptr::null_mut(),
            raw_id: 0,
            buffer_bytes: 0,
        };
        let mut reached_end = false;
        let mut err_ptr: *mut c_char = ptr::null_mut();
        // SAFETY: `reader` is valid and owned by `rs`.
        let ok = unsafe { (self.host.read_next)(self.host.ctx, reader.as_ptr(), &mut next_raw, &mut reached_end, &mut err_ptr) };
        if !ok {
            self.clear_reader_state(rs);
            return Err(DollyError::Video(unsafe { take_host_error(err_ptr, "video: decoding failed") }));
        }
        if reached_end {
            rs.ended = true;
        }
        if !next_raw.has_frame {
            return Ok(None);
        }
        let buffer = unsafe { OwnedRawBuffer::from_raw(next_raw.raw_ptr, next_raw.raw_id, next_raw.buffer_bytes, self.host.release_raw_frame) }
            .ok_or_else(|| DollyError::Video("video: read_next returned null raw frame".to_owned()))?;
        Ok(Some(RawFrame {
            time: next_raw.time,
            buffer,
            decoded: None,
        }))
    }

    fn sync_stats(&self, cur_raw: Option<(usize, usize)>, next_raw: Option<(usize, usize)>, s: &CacheState) {
        let mut total = 0_usize;
        let mut seen = HashSet::with_capacity(s.frame_cache.len() + 2);
        if let Some((id, bytes)) = cur_raw
            && seen.insert(id)
        {
            total += bytes;
        }
        if let Some((id, bytes)) = next_raw
            && seen.insert(id)
        {
            total += bytes;
        }
        for entry in &s.frame_cache {
            if seen.insert(entry.frame.raw_id) {
                total += entry.frame.bytes;
            }
        }
        self.atomic_buffer_bytes.store(total, Ordering::Relaxed);
        self.atomic_cached_count.store(s.frame_cache.len(), Ordering::Relaxed);
    }

    fn make_hint_if_changed(&self, s: &mut CacheState, force: bool) -> Option<StreamHint> {
        let head = s.head_time.unwrap_or(self.metadata.start);
        if !force && (head - s.last_reported_head).abs() < 0.05 {
            return None;
        }
        s.last_reported_head = head;

        let mut min_time = head;
        let mut max_end = head;
        let mut has_first = false;
        let mut first_time = f64::INFINITY;

        // `s.frame_cache` is already sorted by `time`; bisect to find the contiguous cached interval around `head`.
        let anchor = {
            let pos = s.frame_cache.partition_point(|e| e.time <= head + EPSILON);
            let mut found = None;
            let mut i = pos;
            while i > 0 {
                i -= 1;
                let e = &s.frame_cache[i];
                if e.time <= head + EPSILON && head + EPSILON < e.end {
                    found = Some(i);
                    break;
                }
                if e.end + EPSILON < head {
                    break;
                }
            }
            if found.is_none() {
                found = s.frame_cache.iter().rposition(|e| (e.time - head).abs() <= EPSILON);
            }
            found
        };

        if let Some(anchor_idx) = anchor {
            let a = &s.frame_cache[anchor_idx];
            min_time = a.time;
            max_end = a.end;
            if a.is_first {
                has_first = true;
                first_time = a.time;
            }

            let mut left = anchor_idx;
            while left > 0 {
                left -= 1;
                let e = &s.frame_cache[left];
                if e.end + EPSILON >= min_time {
                    min_time = min_time.min(e.time);
                    if e.is_first {
                        has_first = true;
                        first_time = first_time.min(e.time);
                    }
                } else {
                    break;
                }
            }

            let mut right = anchor_idx + 1;
            while right < s.frame_cache.len() {
                let e = &s.frame_cache[right];
                if e.time <= max_end + EPSILON {
                    max_end = max_end.max(e.end);
                    right += 1;
                } else {
                    break;
                }
            }
        }

        Some(StreamHint {
            min_cached_time: min_time,
            max_cached_end: max_end,
            head_time: head,
            has_first,
            first_time,
        })
    }
}

#[inline]
fn frame_time_is_first(time: f64, start: f64) -> bool {
    time <= start + EPSILON
}

#[inline]
fn c_time_from(cur: &Option<RawFrame>) -> f64 {
    cur.as_ref().map(|c| c.time).unwrap_or(0.0)
}
