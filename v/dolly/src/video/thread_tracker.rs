//! Per-OS-thread liveness token cleared automatically by `pthread_key_create` TSD teardown on thread exit.
//!
//! Avoids passing dangling `pthread_t` values to `pthread_kill` and prevents ABA collisions when the OS recycles a
//! `pthread_t` address.

use std::ffi::c_void;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, OnceLock};

pub struct ThreadLiveness {
    pub id: u64,
    alive: AtomicBool,
}

impl ThreadLiveness {
    fn new(id: u64) -> Self {
        Self {
            id,
            alive: AtomicBool::new(true),
        }
    }

    #[inline]
    pub fn is_alive(&self) -> bool {
        self.alive.load(Ordering::Acquire)
    }

    #[inline]
    fn mark_dead(&self) {
        self.alive.store(false, Ordering::Release);
    }
}

unsafe extern "C" fn tsd_destructor(raw: *mut c_void) {
    if raw.is_null() {
        return;
    }
    // SAFETY: `raw` was produced by `Arc::into_raw` when stored via `pthread_setspecific`.
    let token = unsafe { Arc::from_raw(raw as *const ThreadLiveness) };
    token.mark_dead();
}

pub struct ThreadTracker {
    next_id: AtomicU64,
    key: libc::pthread_key_t,
}

impl ThreadTracker {
    pub fn shared() -> &'static Self {
        static TRACKER: OnceLock<ThreadTracker> = OnceLock::new();
        TRACKER.get_or_init(|| {
            let mut key: libc::pthread_key_t = 0;
            // SAFETY: Valid pointer to `key` and valid `extern "C"` destructor function.
            let rc = unsafe { libc::pthread_key_create(&mut key, Some(tsd_destructor)) };
            assert_eq!(rc, 0, "video: pthread_key_create failed with {rc}");
            Self {
                next_id: AtomicU64::new(1),
                key,
            }
        })
    }

    pub fn current(&self) -> Arc<ThreadLiveness> {
        // SAFETY: `self.key` was created by `pthread_key_create`.
        let raw = unsafe { libc::pthread_getspecific(self.key) };
        if !raw.is_null() {
            // SAFETY: The current OS thread owns the TSD `Arc` ref until thread exit (`tsd_destructor` runs after
            // this function returns), so incrementing the strong count before building an `Arc` is always valid.
            unsafe {
                Arc::increment_strong_count(raw as *const ThreadLiveness);
                return Arc::from_raw(raw as *const ThreadLiveness);
            }
        }
        let id = self.next_id.fetch_add(1, Ordering::Relaxed);
        let token = Arc::new(ThreadLiveness::new(id));
        let tsd_ptr = Arc::into_raw(Arc::clone(&token)) as *mut c_void;
        // SAFETY: `self.key` is valid and `tsd_ptr` transfers one `Arc` ref to TSD ownership.
        let rc = unsafe { libc::pthread_setspecific(self.key, tsd_ptr) };
        if rc != 0 {
            // SAFETY: Reclaim the ref we tried to transfer if `pthread_setspecific` failed.
            unsafe {
                drop(Arc::from_raw(tsd_ptr as *const ThreadLiveness));
            }
            panic!("video: pthread_setspecific failed with {rc}");
        }
        token
    }
}
