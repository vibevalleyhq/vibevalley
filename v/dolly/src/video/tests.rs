#[cfg(test)]
mod tests {
    use std::collections::HashMap;
    use std::ffi::{CStr, CString, c_char, c_void};
    use std::fs;
    use std::path::PathBuf;
    use std::ptr;
    use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
    use std::sync::{Arc, Barrier, Mutex};
    use std::thread;
    use std::time::{Duration, SystemTime, UNIX_EPOCH};

    use crate::video::broker::{SharedVideoFile, VideoBroker, VideoMetadata};
    use crate::video::layer_math::{VideoFit, YCbCrMatrixKind, fit_layout, ycbcr_matrix};
    use crate::video::stream::{DollyVideoHostVTable, DollyVideoRawFrame, EPSILON};

    struct MockSource {
        id: usize,
    }

    struct MockReader {
        next_frame_idx: usize,
        fail_read: bool,
    }

    struct MockRaw {
        id: usize,
        bytes: usize,
    }

    struct MockDecoded {
        id: usize,
        refcount: AtomicUsize,
    }

    struct MockHostState {
        fps: f64,
        total_frames: usize,
        fail_load_initial: bool,
        fail_next_open: Mutex<Option<bool>>,
        load_initial_calls: AtomicUsize,
        load_source_calls: AtomicUsize,
        open_reader_calls: AtomicUsize,
        read_next_calls: AtomicUsize,
        materialize_calls: AtomicUsize,
        active_sources: AtomicUsize,
        active_readers: AtomicUsize,
        active_raws: AtomicUsize,
        active_decoded: AtomicUsize,
        next_id: AtomicUsize,
    }

    impl MockHostState {
        fn new(fps: f64, total_frames: usize) -> Arc<Self> {
            Arc::new(Self {
                fps,
                total_frames,
                fail_load_initial: false,
                fail_next_open: Mutex::new(None),
                load_initial_calls: AtomicUsize::new(0),
                load_source_calls: AtomicUsize::new(0),
                open_reader_calls: AtomicUsize::new(0),
                read_next_calls: AtomicUsize::new(0),
                materialize_calls: AtomicUsize::new(0),
                active_sources: AtomicUsize::new(0),
                active_readers: AtomicUsize::new(0),
                active_raws: AtomicUsize::new(0),
                active_decoded: AtomicUsize::new(0),
                next_id: AtomicUsize::new(1),
            })
        }

        fn vtable(self: &Arc<Self>) -> DollyVideoHostVTable {
            DollyVideoHostVTable {
                ctx: Arc::as_ptr(self) as *mut c_void,
                load_initial: mock_load_initial,
                load_source: mock_load_source,
                prewarm_sources: mock_prewarm_sources,
                open_reader: mock_open_reader,
                read_next: mock_read_next,
                materialize: mock_materialize,
                release_source: mock_release_source,
                cancel_and_release_reader: mock_release_reader,
                release_raw_frame: mock_release_raw,
                retain_decoded_frame: mock_retain_decoded,
                release_decoded_frame: mock_release_decoded,
            }
        }
    }

    fn alloc_err(msg: &str) -> *mut c_char {
        let cs = CString::new(msg).unwrap();
        let bytes = cs.as_bytes_with_nul();
        unsafe {
            let p = libc::malloc(bytes.len()) as *mut c_char;
            ptr::copy_nonoverlapping(bytes.as_ptr() as *const c_char, p, bytes.len());
            p
        }
    }

    unsafe extern "C" fn mock_load_initial(
        ctx: *mut c_void,
        _path_utf8: *const c_char,
        out_meta: *mut VideoMetadata,
        out_source: *mut *mut c_void,
        out_err: *mut *mut c_char,
    ) -> bool {
        let state = unsafe { &*(ctx as *const MockHostState) };
        state.load_initial_calls.fetch_add(1, Ordering::Relaxed);
        if state.fail_load_initial {
            unsafe {
                *out_err = alloc_err("mock load_initial error");
            }
            return false;
        }
        unsafe {
            *out_meta = VideoMetadata {
                track_id: 1,
                video_width: 160,
                video_height: 96,
                start: 0.0,
                duration: state.total_frames as f64 / state.fps,
                frame_rate: state.fps,
                has_non_identity_transform: false,
            };
        }
        let id = state.next_id.fetch_add(1, Ordering::Relaxed);
        let src = Box::new(MockSource { id });
        state.active_sources.fetch_add(1, Ordering::Relaxed);
        unsafe {
            *out_source = Box::into_raw(src) as *mut c_void;
        }
        true
    }

    unsafe extern "C" fn mock_load_source(
        ctx: *mut c_void,
        path_utf8: *const c_char,
        _track_id: i32,
        out_source: *mut *mut c_void,
        out_err: *mut *mut c_char,
    ) -> bool {
        let state = unsafe { &*(ctx as *const MockHostState) };
        state.load_source_calls.fetch_add(1, Ordering::Relaxed);
        let path = unsafe { CStr::from_ptr(path_utf8) }.to_str().unwrap();
        if !std::path::Path::new(path).exists() {
            unsafe {
                *out_err = alloc_err("mock missing file");
            }
            return false;
        }
        let id = state.next_id.fetch_add(1, Ordering::Relaxed);
        let src = Box::new(MockSource { id });
        state.active_sources.fetch_add(1, Ordering::Relaxed);
        unsafe {
            *out_source = Box::into_raw(src) as *mut c_void;
        }
        true
    }

    unsafe extern "C" fn mock_prewarm_sources(
        ctx: *mut c_void,
        file: *const SharedVideoFile,
        _path_utf8: *const c_char,
        _track_id: i32,
        needed: usize,
        _warm_vt: bool,
    ) {
        let state = unsafe { &*(ctx as *const MockHostState) };
        for _ in 0..needed {
            let id = state.next_id.fetch_add(1, Ordering::Relaxed);
            let src = Box::new(MockSource { id });
            state.active_sources.fetch_add(1, Ordering::Relaxed);
            let file_arc = unsafe { Arc::from_raw(file) };
            file_arc.finish_prewarm(Box::into_raw(src) as *mut c_void);
        }
    }

    unsafe extern "C" fn mock_open_reader(
        ctx: *mut c_void,
        _source_ptr: *mut c_void,
        from_seconds: f64,
        out_reader: *mut *mut c_void,
        out_first: *mut DollyVideoRawFrame,
        out_ended: *mut bool,
        out_err: *mut *mut c_char,
    ) -> bool {
        let state = unsafe { &*(ctx as *const MockHostState) };
        state.open_reader_calls.fetch_add(1, Ordering::Relaxed);
        if let Some(fail) = state.fail_next_open.lock().unwrap().take()
            && fail
        {
            unsafe {
                *out_err = alloc_err("mock injected open failure");
            }
            return false;
        }
        let idx = ((from_seconds * state.fps).floor() as isize).max(0) as usize;
        let mut reader = Box::new(MockReader {
            next_frame_idx: idx,
            fail_read: false,
        });
        state.active_readers.fetch_add(1, Ordering::Relaxed);
        let reached = emit_sample(state, &mut reader, out_first);
        unsafe {
            *out_ended = reached;
            *out_reader = Box::into_raw(reader) as *mut c_void;
        }
        true
    }

    unsafe extern "C" fn mock_read_next(
        ctx: *mut c_void,
        reader_ptr: *mut c_void,
        out_frame: *mut DollyVideoRawFrame,
        out_ended: *mut bool,
        out_err: *mut *mut c_char,
    ) -> bool {
        let state = unsafe { &*(ctx as *const MockHostState) };
        let reader = unsafe { &mut *(reader_ptr as *mut MockReader) };
        state.read_next_calls.fetch_add(1, Ordering::Relaxed);
        if reader.fail_read {
            unsafe {
                *out_err = alloc_err("mock read failed");
            }
            return false;
        }
        let reached = emit_sample(state, reader, out_frame);
        unsafe {
            *out_ended = reached;
        }
        true
    }

    fn emit_sample(state: &MockHostState, reader: &mut MockReader, out_frame: *mut DollyVideoRawFrame) -> bool {
        if reader.next_frame_idx >= state.total_frames {
            unsafe {
                *out_frame = DollyVideoRawFrame {
                    has_frame: false,
                    time: 0.0,
                    raw_ptr: ptr::null_mut(),
                    raw_id: 0,
                    buffer_bytes: 0,
                };
            }
            return true;
        }
        let idx = reader.next_frame_idx;
        reader.next_frame_idx += 1;
        let time = idx as f64 / state.fps;
        let raw_id = state.next_id.fetch_add(1, Ordering::Relaxed);
        let raw = Box::new(MockRaw {
            id: raw_id,
            bytes: 160 * 96 * 3 / 2,
        });
        state.active_raws.fetch_add(1, Ordering::Relaxed);
        let raw_ptr = Box::into_raw(raw) as *mut c_void;
        unsafe {
            *out_frame = DollyVideoRawFrame {
                has_frame: true,
                time,
                raw_ptr,
                raw_id,
                buffer_bytes: 160 * 96 * 3 / 2,
            };
        }
        false
    }

    unsafe extern "C" fn mock_materialize(
        ctx: *mut c_void,
        raw_ptr: *mut c_void,
        _time: f64,
        out_decoded_ptr: *mut *mut c_void,
        _out_err: *mut *mut c_char,
    ) -> bool {
        let state = unsafe { &*(ctx as *const MockHostState) };
        let raw = unsafe { &*(raw_ptr as *const MockRaw) };
        state.materialize_calls.fetch_add(1, Ordering::Relaxed);
        thread::sleep(Duration::from_micros(150));
        let dec = Box::new(MockDecoded {
            id: raw.id,
            refcount: AtomicUsize::new(1),
        });
        state.active_decoded.fetch_add(1, Ordering::Relaxed);
        unsafe {
            *out_decoded_ptr = Box::into_raw(dec) as *mut c_void;
        }
        true
    }

    unsafe extern "C" fn mock_release_source(ptr: *mut c_void) {
        let src = unsafe { Box::from_raw(ptr as *mut MockSource) };
        let _ = src.id;
    }

    unsafe extern "C" fn mock_release_reader(ptr: *mut c_void) {
        let reader = unsafe { Box::from_raw(ptr as *mut MockReader) };
        drop(reader);
    }

    unsafe extern "C" fn mock_release_raw(ptr: *mut c_void) {
        let raw = unsafe { Box::from_raw(ptr as *mut MockRaw) };
        let _ = raw.bytes;
    }

    unsafe extern "C" fn mock_retain_decoded(ptr: *mut c_void) -> *mut c_void {
        let dec = unsafe { &*(ptr as *const MockDecoded) };
        dec.refcount.fetch_add(1, Ordering::Relaxed);
        ptr
    }

    unsafe extern "C" fn mock_release_decoded(ptr: *mut c_void) {
        let dec = unsafe { &*(ptr as *const MockDecoded) };
        let prev = dec.refcount.fetch_sub(1, Ordering::AcqRel);
        if prev == 1 {
            let boxed = unsafe { Box::from_raw(ptr as *mut MockDecoded) };
            let _ = boxed.id;
        }
    }

    fn temp_file(name: &str, body: &[u8]) -> PathBuf {
        let nanos = SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_nanos();
        let dir = std::env::temp_dir().join(format!("dolly-video-test-{nanos}-{name}"));
        fs::create_dir_all(&dir).unwrap();
        let file = dir.join("clip.mp4");
        fs::write(&file, body).unwrap();
        file
    }

    #[test]
    fn fit_layout_and_color_matrix_match_spec() {
        let cover = fit_layout(96, 96, 160, 96, VideoFit::Cover);
        assert_eq!(cover.source, [32.0, 0.0, 96.0, 96.0]);
        assert_eq!(cover.place, [0.0, 0.0, 96.0, 96.0]);
        assert_eq!(cover.taps, [1.0, 1.0]);
        assert!(!cover.clear_background);

        let contain = fit_layout(96, 96, 160, 96, VideoFit::Contain);
        assert_eq!(contain.source, [0.0, 0.0, 160.0, 96.0]);
        assert_eq!(contain.place[0], 0.0);
        assert!((contain.place[2] - 96.0).abs() < 1e-5);
        assert!((contain.place[3] - 57.6).abs() < 1e-5);
        assert_eq!(contain.taps, [2.0, 2.0]);
        assert!(contain.clear_background);

        let fill = fit_layout(320, 192, 160, 96, VideoFit::Fill);
        assert_eq!(fill.source, [0.0, 0.0, 160.0, 96.0]);
        assert_eq!(fill.place, [0.0, 0.0, 320.0, 192.0]);
        assert!(!fill.clear_background);

        let m709 = ycbcr_matrix(YCbCrMatrixKind::Bt709, false);
        assert!((m709.r[0] - (255.0_f64 / 219.0) as f32).abs() < 1e-6);
        assert_eq!(m709.r[1], 0.0);
        assert_eq!(m709.b[2], 0.0);

        let m601_full = ycbcr_matrix(YCbCrMatrixKind::Bt601, true);
        assert_eq!(m601_full.r[0], 1.0);
        assert!((m601_full.r[2] - 1.402).abs() < 1e-5);

        let m2020 = ycbcr_matrix(YCbCrMatrixKind::Bt2020, false);
        assert!(m2020.g[1] < 0.0 && m2020.g[2] < 0.0);
    }

    #[test]
    fn broker_single_flight_and_overwrite_invalidation() {
        let file_path = temp_file("sf", b"v1");
        let path_str = file_path.to_str().unwrap().to_string();
        let host = MockHostState::new(60.0, 90);
        let broker = Arc::new(VideoBroker::new(host.vtable()));

        let barrier = Arc::new(Barrier::new(4));
        let mut handles = Vec::new();
        for _ in 0..4 {
            let b = Arc::clone(&broker);
            let bar = Arc::clone(&barrier);
            let p = path_str.clone();
            handles.push(thread::spawn(move || {
                bar.wait();
                b.acquire(&p, &p).unwrap()
            }));
        }
        let acquired: Vec<_> = handles.into_iter().map(|h| h.join().unwrap()).collect();
        assert_eq!(host.load_initial_calls.load(Ordering::Relaxed), 1);
        assert_eq!(broker.active_file_count(), 1);
        for (f, _) in &acquired {
            assert!(Arc::ptr_eq(f, &acquired[0].0));
        }

        for (f, _) in acquired {
            broker.release(&f);
        }
        assert_eq!(broker.active_file_count(), 0);

        // File overwrite with different size changes FileKey.
        fs::write(&file_path, b"v2-longer").unwrap();
        let (f2, _) = broker.acquire(&path_str, &path_str).unwrap();
        assert_eq!(host.load_initial_calls.load(Ordering::Relaxed), 2);
        broker.release(&f2);
        assert_eq!(broker.active_file_count(), 0);
        let _ = fs::remove_dir_all(file_path.parent().unwrap());
    }

    #[test]
    fn multi_worker_deduplication_and_bisect_lru_cache() {
        let file_path = temp_file("dedup", b"video");
        let path_str = file_path.to_str().unwrap().to_string();
        let host = MockHostState::new(60.0, 90);
        let broker = Arc::new(VideoBroker::new(host.vtable()));

        let workers = 4_usize;
        let block = 8_usize;
        let frame_count = 90_usize;

        let mut clients = Vec::new();
        for _ in 0..workers {
            clients.push(broker.acquire(&path_str, &path_str).unwrap());
        }

        let barrier = Arc::new(Barrier::new(workers));
        let pts_map = Arc::new(Mutex::new(HashMap::<usize, f64>::new()));
        let mut threads = Vec::new();
        for (w, (file, cid)) in clients.iter().cloned().enumerate() {
            let bar = Arc::clone(&barrier);
            let map = Arc::clone(&pts_map);
            threads.push(thread::spawn(move || {
                bar.wait();
                let mut stream: Option<Arc<crate::video::stream::DecoderStream>> = None;
                let mut base = w * block;
                while base < frame_count {
                    let end = frame_count.min(base + block);
                    for f in base..end {
                        let t = f as f64 / 60.0;
                        let res = if let Some(ref s) = stream
                            && let Some(hit) = s.try_frame(t, t, cid).unwrap()
                        {
                            hit
                        } else {
                            let routed = file.route(t, cid, stream.as_ref());
                            stream = Some(Arc::clone(&routed));
                            routed.frame(t, t, cid).unwrap()
                        };
                        map.lock().unwrap().insert(f, t);
                        drop(res);
                    }
                    base += workers * block;
                }
                if let Some(s) = stream {
                    file.detach(cid, &s);
                }
            }));
        }
        for th in threads {
            th.join().unwrap();
        }
        assert_eq!(pts_map.lock().unwrap().len(), frame_count);
        assert!(host.open_reader_calls.load(Ordering::Relaxed) <= 2);
        assert!(host.materialize_calls.load(Ordering::Relaxed) <= frame_count + 48);

        for (file, _) in clients {
            broker.release(&file);
        }
        assert_eq!(broker.active_file_count(), 0);
        assert_eq!(broker.active_stream_count(), 0);
        let _ = fs::remove_dir_all(file_path.parent().unwrap());
    }

    #[test]
    fn disjoint_seek_does_not_advertise_uncached_gap() {
        let file_path = temp_file("gap", b"gap");
        let path_str = file_path.to_str().unwrap().to_string();
        let host = MockHostState::new(60.0, 180);
        let broker = VideoBroker::new(host.vtable());

        let (file_a, cid_a) = broker.acquire(&path_str, &path_str).unwrap();
        let (file_b, cid_b) = broker.acquire(&path_str, &path_str).unwrap();

        let s_a = file_a.route(0.0, cid_a, None);
        let _ = s_a.frame(0.0, 0.0, cid_a).unwrap();
        let _ = s_a.frame(2.5, 2.5, cid_a).unwrap();
        assert_eq!(broker.active_stream_count(), 1);

        let s_b = file_b.route(1.2, cid_b, None);
        let _ = s_b.frame(1.2, 1.2, cid_b).unwrap();
        assert_eq!(broker.active_stream_count(), 2);

        file_a.detach(cid_a, &s_a);
        file_b.detach(cid_b, &s_b);
        broker.release(&file_a);
        broker.release(&file_b);
        assert_eq!(broker.active_file_count(), 0);
        let _ = fs::remove_dir_all(file_path.parent().unwrap());
    }

    #[test]
    fn dead_thread_pruning_clears_lead_after_exit() {
        let file_path = temp_file("tsd", b"tsd");
        let path_str = file_path.to_str().unwrap().to_string();
        let host = MockHostState::new(60.0, 180);
        let broker = VideoBroker::new(host.vtable());

        let (file_main, cid_main) = broker.acquire(&path_str, &path_str).unwrap();
        let (file_peer, cid_peer) = broker.acquire(&path_str, &path_str).unwrap();
        let (file_probe, cid_probe) = broker.acquire(&path_str, &path_str).unwrap();

        let alive = Arc::new(AtomicBool::new(false));
        let hold = Arc::new(AtomicBool::new(false));
        let alive_c = Arc::clone(&alive);
        let hold_c = Arc::clone(&hold);
        let fp = Arc::clone(&file_peer);

        let peer_handle = thread::spawn(move || {
            let s = fp.route(0.05, cid_peer, None);
            let _ = s.frame(0.05, 0.05, cid_peer).unwrap();
            alive_c.store(true, Ordering::Release);
            while !hold_c.load(Ordering::Acquire) {
                thread::sleep(Duration::from_millis(2));
            }
            fp.detach(cid_peer, &s);
        });
        while !alive.load(Ordering::Acquire) {
            thread::sleep(Duration::from_millis(2));
        }

        let s_main = file_main.route(0.40, cid_main, None);
        let _ = s_main.frame(0.40, 0.40, cid_main).unwrap();
        assert!(file_main.current_thread_lead() >= 0.30 - EPSILON);
        assert!(file_main.tracked_thread_lead_count() >= 2);

        hold.store(true, Ordering::Release);
        peer_handle.join().unwrap();
        thread::sleep(Duration::from_millis(20));

        let s_probe = file_probe.route(0.42, cid_probe, None);
        let _ = s_probe.frame(0.42, 0.42, cid_probe).unwrap();
        assert_eq!(file_main.tracked_thread_time_count(), 1);
        assert_eq!(file_main.tracked_thread_lead_count(), 0);
        assert_eq!(file_main.current_thread_lead(), 0.0);

        file_probe.detach(cid_probe, &s_probe);
        file_main.detach(cid_main, &s_main);
        broker.release(&file_probe);
        broker.release(&file_peer);
        broker.release(&file_main);
        assert_eq!(broker.active_file_count(), 0);
        let _ = fs::remove_dir_all(file_path.parent().unwrap());
    }

    #[test]
    fn open_reader_failure_recovers_cleanly() {
        let file_path = temp_file("recover", b"rec");
        let path_str = file_path.to_str().unwrap().to_string();
        let host = MockHostState::new(60.0, 180);
        let broker = VideoBroker::new(host.vtable());

        let (file, cid) = broker.acquire(&path_str, &path_str).unwrap();
        let stream = file.route(0.0, cid, None);
        let _ = stream.frame(0.0, 0.0, cid).unwrap();
        assert!(stream.has_open_reader());
        assert!(!stream.is_reader_ended());

        *host.fail_next_open.lock().unwrap() = Some(true);
        assert!(stream.frame(2.5, 2.5, cid).is_err());
        assert!(!stream.has_open_reader());
        assert!(!stream.is_reader_ended());

        let recovered = stream.frame(0.5, 0.5, cid).unwrap();
        assert!(!recovered.cache_hit);
        assert!(stream.has_open_reader());
        assert!(!stream.is_reader_ended());

        file.detach(cid, &stream);
        broker.release(&file);
        assert_eq!(broker.active_file_count(), 0);
        let _ = fs::remove_dir_all(file_path.parent().unwrap());
    }
}
