//! Bounded block scheduler, ordered slot delivery, and per-worker draw accounting for multi-worker renders.

use std::{
    collections::{BTreeMap, HashSet},
    ffi::{CString, c_char, c_void},
    sync::{Condvar, Mutex},
};

use crate::error::DollyError;

#[derive(Debug)]
struct OpaqueToken(*mut c_void);

// SAFETY: Opaque pointers represent retained CVPixelBuffer wrappers whose ownership transfers
// strictly from submitter -> ready map -> consumer (or finish/drop cleanup).
unsafe impl Send for OpaqueToken {}

struct FrameOrderState {
    next_unit: Vec<usize>,
    available: Vec<usize>,
    waiting: Vec<bool>,
    draw_times: Vec<f64>,
    ready: BTreeMap<usize, OpaqueToken>,
    released_ahead: HashSet<usize>,
    oldest_unreleased: usize,
    in_flight: usize,
    peak_in_flight: usize,
    failure: Option<String>,
    stopped: bool,
}

pub struct FrameOrder {
    workers: usize,
    block: usize,
    units: usize,
    pub in_flight_limit: usize,
    urgent_headroom: usize,
    state: Mutex<FrameOrderState>,
    cvar: Condvar,
}

impl FrameOrder {
    pub fn new(workers: usize, block: usize, units: usize, max_in_flight: Option<usize>, subframes: usize) -> Self {
        let workers = workers.max(1);
        let block = block.max(1);
        let total_quota = workers * block;
        let default_limit = total_quota.min((workers * 3).max(block));
        let in_flight_limit = 1.max(total_quota.min(max_in_flight.unwrap_or(default_limit)));
        let urgent_headroom = block.min(2.max(subframes));
        let next_unit = (0..workers).map(|w| w * block).collect();
        Self {
            workers,
            block,
            units,
            in_flight_limit,
            urgent_headroom,
            state: Mutex::new(FrameOrderState {
                next_unit,
                available: vec![block; workers],
                waiting: vec![false; workers],
                draw_times: vec![0.0; workers],
                ready: BTreeMap::new(),
                released_ahead: HashSet::new(),
                oldest_unreleased: 0,
                in_flight: 0,
                peak_in_flight: 0,
                failure: None,
                stopped: false,
            }),
            cvar: Condvar::new(),
        }
    }

    fn has_earlier_waiter(state: &FrameOrderState, workers: usize, unit: usize) -> bool {
        (0..workers).any(|k| state.waiting[k] && state.available[k] > 0 && state.next_unit[k] < unit)
    }

    fn can_reserve(&self, state: &FrameOrderState, worker: usize) -> bool {
        if state.available[worker] == 0 {
            return false;
        }
        let unit = state.next_unit[worker];
        if unit < state.oldest_unreleased + self.urgent_headroom {
            return true;
        }
        state.in_flight < self.in_flight_limit && !Self::has_earlier_waiter(state, self.workers, unit)
    }

    /// Reserves one sub-frame for `worker`, blocking until quota/ordering allows or the render stops.
    pub fn next(&self, worker: usize) -> Option<usize> {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        if worker >= self.workers || state.next_unit[worker] >= self.units {
            if worker < self.workers {
                state.waiting[worker] = false;
            }
            return None;
        }
        while !self.can_reserve(&state, worker) && !state.stopped {
            state.waiting[worker] = true;
            // Nudge an earlier waiter in case a slot opened before it re-acquired the mutex.
            if state.in_flight < self.in_flight_limit && state.available[worker] > 0 {
                self.cvar.notify_all();
            }
            state = self.cvar.wait(state).unwrap_or_else(|e| e.into_inner());
        }
        state.waiting[worker] = false;
        if state.stopped {
            return None;
        }
        let unit = state.next_unit[worker];
        state.next_unit[worker] += 1;
        if state.next_unit[worker] % self.block == 0 {
            state.next_unit[worker] += (self.workers - 1) * self.block;
        }
        state.available[worker] -= 1;
        state.in_flight += 1;
        if state.in_flight > state.peak_in_flight {
            state.peak_in_flight = state.in_flight;
        }
        if state.in_flight < self.in_flight_limit {
            self.cvar.notify_all();
        }
        Some(unit)
    }

    pub fn fail(&self, message: &str) {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        if state.failure.is_none() {
            state.failure = Some(message.to_owned());
        }
        state.stopped = true;
        self.cvar.notify_all();
    }

    /// Stores a completed buffer token for `unit`. Returns `false` if already stopped so caller can release it.
    pub fn complete(&self, unit: usize, token: *mut c_void) -> bool {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        let accepted = !state.stopped;
        if accepted {
            state.ready.insert(unit, OpaqueToken(token));
        }
        self.cvar.notify_all();
        accepted
    }

    pub fn take(&self, unit: usize) -> Result<*mut c_void, DollyError> {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        while !state.ready.contains_key(&unit) && !state.stopped {
            state = self.cvar.wait(state).unwrap_or_else(|e| e.into_inner());
        }
        if state.stopped {
            return Err(DollyError::FrameOrder(state.failure.clone().unwrap_or_else(|| "render stopped".to_owned())));
        }
        Ok(state.ready.remove(&unit).expect("ready slot present after wait").0)
    }

    pub fn release(&self, unit: usize) {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        state.available[(unit / self.block) % self.workers] += 1;
        state.in_flight = state.in_flight.saturating_sub(1);
        if unit == state.oldest_unreleased {
            let mut next = unit + 1;
            while state.released_ahead.remove(&next) {
                next += 1;
            }
            state.oldest_unreleased = next;
        } else if unit > state.oldest_unreleased {
            state.released_ahead.insert(unit);
        }
        self.cvar.notify_all();
    }

    pub fn record_draw(&self, worker: usize, seconds: f64) -> f64 {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        if worker < state.draw_times.len() {
            state.draw_times[worker] += seconds;
            state.draw_times[worker]
        } else {
            0.0
        }
    }

    pub fn drawing_seconds(&self) -> f64 {
        let state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        state.draw_times.iter().sum()
    }

    pub fn max_observed_in_flight(&self) -> usize {
        let state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        state.peak_in_flight
    }

    pub fn stop(&self) {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        state.stopped = true;
        self.cvar.notify_all();
    }

    pub fn drain_ready(&self) -> Vec<*mut c_void> {
        let mut state = self.state.lock().unwrap_or_else(|e| e.into_inner());
        let map = std::mem::take(&mut state.ready);
        map.into_values().map(|t| t.0).collect()
    }
}

pub mod ffi {
    use super::*;
    use std::ffi::CStr;

    pub struct DollyFrameOrder {
        inner: FrameOrder,
    }

    pub type FnReleaseToken = unsafe extern "C" fn(*mut c_void);

    fn to_cstring_ptr(s: &str) -> *mut c_char {
        CString::new(s).unwrap_or_else(|_| CString::new(s.replace('\0', "")).unwrap()).into_raw()
    }

    #[unsafe(no_mangle)]
    pub extern "C" fn dolly_frame_order_create(
        workers: usize,
        block: usize,
        units: usize,
        has_max_in_flight: bool,
        max_in_flight: usize,
        subframes: usize,
    ) -> *mut DollyFrameOrder {
        let limit = has_max_in_flight.then_some(max_in_flight);
        Box::into_raw(Box::new(DollyFrameOrder {
            inner: FrameOrder::new(workers, block, units, limit, subframes),
        }))
    }

    /// # Safety
    /// `order` must be null or returned by `dolly_frame_order_create`, freed once.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_free(order: *mut DollyFrameOrder, release_cb: Option<FnReleaseToken>) {
        if order.is_null() {
            return;
        }
        let boxed = unsafe { Box::from_raw(order) };
        let leftover = boxed.inner.drain_ready();
        if let Some(cb) = release_cb {
            for ptr in leftover {
                unsafe { cb(ptr) };
            }
        }
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_in_flight_limit(order: *const DollyFrameOrder) -> usize {
        if order.is_null() {
            return 0;
        }
        unsafe { &*order }.inner.in_flight_limit
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_next(order: *const DollyFrameOrder, worker: usize, out_unit: *mut usize) -> bool {
        if order.is_null() {
            return false;
        }
        match unsafe { &*order }.inner.next(worker) {
            Some(u) => {
                if !out_unit.is_null() {
                    unsafe { *out_unit = u };
                }
                true
            }
            None => false,
        }
    }

    /// # Safety
    /// `order` must be valid and `message_utf8` must be null or a valid C string.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_fail(order: *const DollyFrameOrder, message_utf8: *const c_char) {
        if order.is_null() {
            return;
        }
        let msg = if message_utf8.is_null() {
            "render stopped"
        } else {
            unsafe { CStr::from_ptr(message_utf8) }.to_str().unwrap_or("render stopped")
        };
        unsafe { &*order }.inner.fail(msg);
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_complete(order: *const DollyFrameOrder, unit: usize, token: *mut c_void) -> bool {
        if order.is_null() {
            return false;
        }
        unsafe { &*order }.inner.complete(unit, token)
    }

    /// Caller frees `out_error` via `dolly_core_string_free`.
    ///
    /// # Safety
    /// `order` must be valid; `out_token` and `out_error` must be null or valid writable pointers.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_take(
        order: *const DollyFrameOrder,
        unit: usize,
        out_token: *mut *mut c_void,
        out_error: *mut *mut c_char,
    ) -> bool {
        if order.is_null() {
            return false;
        }
        match unsafe { &*order }.inner.take(unit) {
            Ok(token) => {
                if !out_token.is_null() {
                    unsafe { *out_token = token };
                }
                true
            }
            Err(err) => {
                if !out_error.is_null() {
                    unsafe { *out_error = to_cstring_ptr(&err.to_string()) };
                }
                false
            }
        }
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_release(order: *const DollyFrameOrder, unit: usize) {
        if !order.is_null() {
            unsafe { &*order }.inner.release(unit);
        }
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_record_draw(order: *const DollyFrameOrder, worker: usize, seconds: f64) -> f64 {
        if order.is_null() {
            return 0.0;
        }
        unsafe { &*order }.inner.record_draw(worker, seconds)
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_drawing_seconds(order: *const DollyFrameOrder) -> f64 {
        if order.is_null() {
            return 0.0;
        }
        unsafe { &*order }.inner.drawing_seconds()
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_max_observed_in_flight(order: *const DollyFrameOrder) -> usize {
        if order.is_null() {
            return 0;
        }
        unsafe { &*order }.inner.max_observed_in_flight()
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_stop(order: *const DollyFrameOrder) {
        if !order.is_null() {
            unsafe { &*order }.inner.stop();
        }
    }

    /// # Safety
    /// `order` must be a valid pointer returned by `dolly_frame_order_create`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_frame_order_drain_ready(order: *const DollyFrameOrder, release_cb: Option<FnReleaseToken>) {
        if order.is_null() {
            return;
        }
        let leftover = unsafe { &*order }.inner.drain_ready();
        if let Some(cb) = release_cb {
            for ptr in leftover {
                unsafe { cb(ptr) };
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::{
        Arc,
        atomic::{AtomicUsize, Ordering},
    };
    use std::thread;
    use std::time::Duration;

    #[test]
    fn bounded_out_of_order_never_deadlocks_and_caps_in_flight() {
        let workers = 4;
        let block = 8;
        let units = 64;
        let limit = 12;
        let order = Arc::new(FrameOrder::new(workers, block, units, Some(limit), 1));
        assert_eq!(order.in_flight_limit, limit);

        let gate_worker0 = Arc::new((Mutex::new(false), Condvar::new()));
        let saturated = Arc::new((Mutex::new(0usize), Condvar::new()));

        let mut handles = Vec::new();
        for w in 0..workers {
            let order = Arc::clone(&order);
            let gate = Arc::clone(&gate_worker0);
            let sat = Arc::clone(&saturated);
            handles.push(thread::spawn(move || {
                if w == 0 {
                    let (lock, cv) = &*gate;
                    let mut open = lock.lock().unwrap();
                    while !*open {
                        open = cv.wait(open).unwrap();
                    }
                }
                while let Some(unit) = order.next(w) {
                    assert_eq!((unit / block) % workers, w);
                    assert!(order.complete(unit, (unit + 1) as *mut c_void));
                    if w != 0 {
                        let (lock, cv) = &*sat;
                        let mut count = lock.lock().unwrap();
                        *count += 1;
                        if *count == limit {
                            cv.notify_all();
                        }
                    }
                }
            }));
        }

        {
            let (lock, cv) = &*saturated;
            let mut count = lock.lock().unwrap();
            while *count < limit {
                count = cv.wait(count).unwrap();
            }
        }
        thread::sleep(Duration::from_millis(20));
        assert_eq!(order.max_observed_in_flight(), limit);

        {
            let (lock, cv) = &*gate_worker0;
            *lock.lock().unwrap() = true;
            cv.notify_all();
        }

        for unit in 0..units {
            let tok = order.take(unit).unwrap();
            assert_eq!(tok as usize, unit + 1);
            order.release(unit);
        }
        for h in handles {
            h.join().unwrap();
        }
        assert!(order.max_observed_in_flight() <= limit + 2);
    }

    #[test]
    fn first_failure_wins_and_wakes_waiters() {
        let order = FrameOrder::new(1, 1, 2, None, 1);
        assert_eq!(order.next(0), Some(0));
        assert!(order.complete(0, 1 as *mut c_void));
        order.fail("first");
        order.fail("second");
        assert_eq!(order.next(0), None);
        assert_eq!(order.take(0).unwrap_err().to_string(), "first");
        let drained = order.drain_ready();
        assert_eq!(drained.len(), 1);
    }

    #[test]
    fn motion_blur_urgent_headroom_and_draw_accounting() {
        let order = Arc::new(FrameOrder::new(2, 8, 16, Some(4), 4));
        let done_w1 = Arc::new(AtomicUsize::new(0));
        let d1 = Arc::clone(&done_w1);
        let o1 = Arc::clone(&order);
        let h1 = thread::spawn(move || {
            while let Some(u) = o1.next(1) {
                assert!(o1.complete(u, (u + 10) as *mut c_void));
                d1.fetch_add(1, Ordering::Relaxed);
            }
        });
        while done_w1.load(Ordering::Relaxed) < 4 {
            thread::sleep(Duration::from_millis(5));
        }
        for j in 0..4 {
            let u = order.next(0).unwrap();
            assert_eq!(u, j);
            assert!(order.complete(u, (u + 10) as *mut c_void));
        }
        order.record_draw(0, 1.5);
        order.record_draw(1, 2.25);
        assert_eq!(order.drawing_seconds(), 3.75);
        order.stop();
        h1.join().unwrap();
        assert!(order.max_observed_in_flight() <= 8);
    }
}
