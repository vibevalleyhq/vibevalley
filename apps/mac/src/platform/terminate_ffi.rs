//! Deferred macOS application termination (`applicationShouldTerminate:` -> `NSTerminateLater`).
//!
//! GPUI's built-in `on_app_quit` runs inside `applicationWillTerminate:` with a fixed
//! 200ms `SHUTDOWN_TIMEOUT`, which truncates the embedded server's 15s graceful drain
//! (`App::close`). Installing `applicationShouldTerminate:` on GPUI's `NSApplicationDelegate`
//! class lets AppKit wait asynchronously (`NSTerminateLater`) until `Running::shutdown`
//! completes (bounded by `vibevalley_server::SHUTDOWN_BUDGET`), then replies with
//! `[NSApp replyToApplicationShouldTerminate:YES]`.

use std::ffi::c_void;
use std::future::Future;
use std::pin::Pin;
use std::sync::OnceLock;
use std::sync::atomic::{AtomicU8, Ordering};
use std::time::Duration;

use objc2::runtime::{AnyObject, Bool, Imp, Sel};
use objc2::{msg_send, sel};
use objc2_app_kit::NSApplication;
use objc2_foundation::MainThreadMarker;

/// `NSApplicationTerminateReply::NSTerminateNow`
const NS_TERMINATE_NOW: usize = 1;
/// `NSApplicationTerminateReply::NSTerminateLater`
const NS_TERMINATE_LATER: usize = 2;

const STATE_IDLE: u8 = 0;
const STATE_IN_PROGRESS: u8 = 1;
const STATE_DONE: u8 = 2;

type ShutdownFuture = Pin<Box<dyn Future<Output = ()> + Send>>;
type TakeShutdown = Box<dyn Fn() -> Option<ShutdownFuture> + Send + Sync>;

struct TerminationHook {
    budget: Duration,
    take_shutdown: TakeShutdown,
    state: AtomicU8,
}

static HOOK: OnceLock<TerminationHook> = OnceLock::new();

// SAFETY: CoreFoundation run loop timer APIs are thread-safe and part of macOS CoreFoundation.
// Using `CFRunLoopGetMain()` + `kCFRunLoopCommonModes` instead of `_dispatch_main_q` is essential:
// `gpui_macos::MacPlatform::quit()` dispatches `[NSApp terminate:nil]` onto `_dispatch_main_q`
// (a serial queue), and when `applicationShouldTerminate:` returns `NSTerminateLater`, AppKit
// spins a nested `CFRunLoop` inside `-[NSApplication _shouldTerminate]` while still holding
// `_dispatch_main_q`. Posting the reply back to `_dispatch_main_q` would deadlock forever.
#[link(name = "CoreFoundation", kind = "framework")]
unsafe extern "C" {
    static kCFRunLoopCommonModes: *const c_void;
    fn CFRunLoopGetMain() -> *mut c_void;
    fn CFRunLoopTimerCreate(
        allocator: *const c_void,
        fire_date: f64,
        interval: f64,
        flags: usize,
        order: isize,
        callout: extern "C" fn(*mut c_void, *mut c_void),
        context: *const c_void,
    ) -> *mut c_void;
    fn CFRunLoopAddTimer(rl: *mut c_void, timer: *mut c_void, mode: *const c_void);
    fn CFRunLoopWakeUp(rl: *mut c_void);
    fn CFRelease(cf: *const c_void);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Decision {
    TerminateNow,
    TerminateLater,
}

impl TerminationHook {
    fn decide(&self, spawn_and_reply: impl FnOnce(Duration, ShutdownFuture)) -> Decision {
        match self.state.load(Ordering::SeqCst) {
            STATE_DONE => return Decision::TerminateNow,
            // A second explicit quit request while draining lets the user exit immediately instead of appearing stuck.
            STATE_IN_PROGRESS => {
                self.state.store(STATE_DONE, Ordering::SeqCst);
                return Decision::TerminateNow;
            }
            _ => {}
        }
        if self
            .state
            .compare_exchange(STATE_IDLE, STATE_IN_PROGRESS, Ordering::SeqCst, Ordering::SeqCst)
            .is_err()
        {
            return if self.state.load(Ordering::SeqCst) == STATE_DONE {
                Decision::TerminateNow
            } else {
                Decision::TerminateLater
            };
        }
        let Some(fut) = (self.take_shutdown)() else {
            self.state.store(STATE_DONE, Ordering::SeqCst);
            return Decision::TerminateNow;
        };
        spawn_and_reply(self.budget, fut);
        Decision::TerminateLater
    }
}

extern "C" fn reply_terminate_yes(_timer: *mut c_void, _info: *mut c_void) {
    let Some(mtm) = MainThreadMarker::new() else {
        tracing::warn!("reply_terminate_yes fired off main thread");
        return;
    };
    tracing::info!("desktop deferred termination replying YES to AppKit");
    let app = NSApplication::sharedApplication(mtm);
    // SAFETY: Called on the main `CFRunLoop` in response to `NSTerminateLater`.
    unsafe {
        let _: () = msg_send![&*app, replyToApplicationShouldTerminate: Bool::YES];
    }
}

fn schedule_reply_terminate_yes() {
    // SAFETY: `CFRunLoopGetMain`, `CFRunLoopTimerCreate`, `CFRunLoopAddTimer`, `CFRunLoopWakeUp`,
    // and `CFRelease` are thread-safe CoreFoundation APIs. A one-shot timer with `fire_date = 0.0`
    // and `interval = 0.0` fires immediately on the main run loop in any common mode (including
    // `NSDefaultRunLoopMode` and `NSModalPanelRunLoopMode` used by `-[NSApplication _shouldTerminate]`)
    // without blocking on the serial `_dispatch_main_q`.
    unsafe {
        let main_rl = CFRunLoopGetMain();
        let timer = CFRunLoopTimerCreate(std::ptr::null(), 0.0, 0.0, 0, 0, reply_terminate_yes, std::ptr::null());
        if !main_rl.is_null() && !timer.is_null() {
            CFRunLoopAddTimer(main_rl, timer, kCFRunLoopCommonModes);
            CFRunLoopWakeUp(main_rl);
            CFRelease(timer.cast_const());
        } else {
            tracing::error!(
                main_rl_null = main_rl.is_null(),
                timer_null = timer.is_null(),
                "failed to schedule CFRunLoopTimer for deferred termination reply"
            );
        }
    }
}

extern "C-unwind" fn application_should_terminate(_this: &AnyObject, _cmd: Sel, _sender: *mut AnyObject) -> usize {
    let Some(hook) = HOOK.get() else {
        tracing::info!("applicationShouldTerminate called without hook; terminating immediately");
        return NS_TERMINATE_NOW;
    };
    let prev_state = hook.state.load(Ordering::SeqCst);
    let decision = hook.decide(|budget, fut| {
        v_core::rt::current_or_global_handle().spawn(async move {
            let started = std::time::Instant::now();
            match v_core::task::timeout(budget, fut).await {
                Ok(()) => tracing::info!(duration_us = started.elapsed().as_micros() as u64, "desktop server shutdown drained cleanly"),
                Err(_) => tracing::warn!(
                    budget_secs = budget.as_secs(),
                    "desktop deferred termination timed out waiting for server shutdown"
                ),
            }
            if let Some(hook) = HOOK.get() {
                hook.state.store(STATE_DONE, Ordering::SeqCst);
            }
            schedule_reply_terminate_yes();
        });
    });
    tracing::info!(prev_state, ?decision, "applicationShouldTerminate decided");
    match decision {
        Decision::TerminateNow => NS_TERMINATE_NOW,
        Decision::TerminateLater => {
            // Hide the app immediately so Cmd+Q / Menu Quit gives instant visual feedback while the server drains.
            if let Some(mtm) = MainThreadMarker::new() {
                let app = NSApplication::sharedApplication(mtm);
                // SAFETY: Calling `[NSApp hide:nil]` on the main thread hides all windows immediately during shutdown drain.
                unsafe {
                    let _: () = msg_send![&*app, hide: std::ptr::null_mut::<AnyObject>()];
                }
            }
            NS_TERMINATE_LATER
        }
    }
}

/// Installs `applicationShouldTerminate:` on the active `NSApplication`'s delegate class
/// so Cmd+Q / Menu Quit / Dock Quit / `cx.quit()` wait for `take_shutdown` up to `budget`.
pub fn install_deferred_termination(budget: Duration, take_shutdown: impl Fn() -> Option<ShutdownFuture> + Send + Sync + 'static) {
    let _ = HOOK.set(TerminationHook {
        budget,
        take_shutdown: Box::new(take_shutdown),
        state: AtomicU8::new(STATE_IDLE),
    });

    let Some(mtm) = MainThreadMarker::new() else {
        tracing::warn!("install_deferred_termination called off the main thread");
        return;
    };
    let app = NSApplication::sharedApplication(mtm);
    // SAFETY: Reading `NSApp.delegate` on the main thread returns the GPUI delegate installed by `app.run`.
    let delegate: *mut AnyObject = unsafe { msg_send![&*app, delegate] };
    if delegate.is_null() {
        tracing::warn!("NSApplication has no delegate; deferred termination not installed");
        return;
    }
    // SAFETY: `delegate` is a valid non-null ObjC object; `class_addMethod` registers
    // `applicationShouldTerminate:` (encoding `Q@:@`: `NSUInteger (id, SEL, id)`) if not already present.
    unsafe {
        let cls = objc2::ffi::object_getClass(delegate.cast()).cast_mut();
        if !cls.is_null() {
            let imp: Imp = std::mem::transmute(application_should_terminate as extern "C-unwind" fn(&AnyObject, Sel, *mut AnyObject) -> usize);
            let added = objc2::ffi::class_addMethod(cls, sel!(applicationShouldTerminate:), imp, c"Q@:@".as_ptr());
            if added.as_bool() {
                // Re-assign the delegate so AppKit refreshes its cached `respondsToSelector:` bitmask for `applicationShouldTerminate:`.
                let _: () = msg_send![&*app, setDelegate: std::ptr::null_mut::<AnyObject>()];
                let _: () = msg_send![&*app, setDelegate: delegate];
            } else {
                tracing::debug!("applicationShouldTerminate: already present on delegate class");
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Arc;
    use std::sync::atomic::AtomicUsize;

    #[test]
    fn terminates_immediately_when_no_shutdown_work_is_pending() {
        let hook = TerminationHook {
            budget: Duration::from_secs(16),
            take_shutdown: Box::new(|| None),
            state: AtomicU8::new(STATE_IDLE),
        };
        let spawned = Arc::new(AtomicUsize::new(0));
        let s = spawned.clone();
        assert_eq!(
            hook.decide(|_, _| {
                s.fetch_add(1, Ordering::SeqCst);
            }),
            Decision::TerminateNow
        );
        assert_eq!(spawned.load(Ordering::SeqCst), 0);
        assert_eq!(hook.state.load(Ordering::SeqCst), STATE_DONE);
    }

    #[test]
    fn defers_once_and_returns_now_after_completion() {
        let calls = Arc::new(AtomicUsize::new(0));
        let c = calls.clone();
        let hook = TerminationHook {
            budget: Duration::from_secs(16),
            take_shutdown: Box::new(move || {
                c.fetch_add(1, Ordering::SeqCst);
                Some(Box::pin(async {}))
            }),
            state: AtomicU8::new(STATE_IDLE),
        };
        let spawned = Arc::new(AtomicUsize::new(0));
        let s1 = spawned.clone();
        assert_eq!(
            hook.decide(|budget, _| {
                assert_eq!(budget, Duration::from_secs(16));
                s1.fetch_add(1, Ordering::SeqCst);
            }),
            Decision::TerminateLater
        );
        // A second explicit quit request while draining must terminate immediately without re-invoking take_shutdown.
        let s2 = spawned.clone();
        assert_eq!(
            hook.decide(|_, _| {
                s2.fetch_add(1, Ordering::SeqCst);
            }),
            Decision::TerminateNow
        );
        assert_eq!(calls.load(Ordering::SeqCst), 1);
        assert_eq!(spawned.load(Ordering::SeqCst), 1);

        // Once shutdown finishes, subsequent check stays TerminateNow.
        hook.state.store(STATE_DONE, Ordering::SeqCst);
        assert_eq!(hook.decide(|_, _| unreachable!()), Decision::TerminateNow);
    }
}
