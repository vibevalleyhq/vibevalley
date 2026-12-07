use std::time::Duration;

/// How long a hidden hosted chrome surface (devtools overlay) keeps its view
/// and QuickJS VM alive so reopening shows the last content at once before reclaiming memory.
pub(in crate::shell) const SURFACE_KEEP_ALIVE: Duration = Duration::from_secs(5);

/// Staggered keep-alive durations for workspace sidebar & inspector so the two VMs never
/// drop (`Engine::drop` -> `thread.join()`) back-to-back on the exact same main-thread tick,
/// while still reclaiming both VMs within ~5s after leaving `/workspace`.
pub(in crate::shell) const SIDEBAR_KEEP_ALIVE: Duration = Duration::from_secs(5);
pub(in crate::shell) const INSPECTOR_KEEP_ALIVE: Duration = Duration::from_secs(4);

/// How long a newly made inspector may show its placeholder before the view is shown without content.
pub(in crate::shell) const INSPECTOR_REVEAL_TIMEOUT: Duration = Duration::from_millis(1500);

/// Lifecycle action for a lazily-mounted hosted chrome surface on each render/sync pass.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(in crate::shell) enum SurfaceSyncDecision {
    /// Surface should be mounted and has no live view yet: create it lazily.
    Mount,
    /// Surface should be mounted and already has a live view: keep it active and void any release timer.
    Keep,
    /// Surface should not be mounted, but a live view is still allocated: arm a deferred release.
    ScheduleRelease,
    /// Surface is neither mounted nor allocated: do nothing.
    Idle,
}

/// Computes the next lifecycle action for a lazy hosted surface (`sidebar`, `inspector`, `devtools`).
pub(in crate::shell) fn surface_sync_decision(should_mount: bool, has_view: bool) -> SurfaceSyncDecision {
    match (should_mount, has_view) {
        (true, false) => SurfaceSyncDecision::Mount,
        (true, true) => SurfaceSyncDecision::Keep,
        (false, true) => SurfaceSyncDecision::ScheduleRelease,
        (false, false) => SurfaceSyncDecision::Idle,
    }
}

/// Tracks deferred reclamation for a hidden hosted surface: hiding arms one release ticket,
/// and showing again voids it.
#[derive(Debug, Default)]
pub struct SurfaceRetention {
    issued: u64,
    armed: Option<u64>,
}

impl SurfaceRetention {
    /// The surface is hidden with its view still alive. Returns a ticket to release it with after
    /// [`SURFACE_KEEP_ALIVE`] only on the first call of a hidden spell; repeated calls while hidden return `None`.
    pub(in crate::shell) fn closed(&mut self) -> Option<u64> {
        if self.armed.is_some() {
            return None;
        }
        self.issued += 1;
        self.armed = Some(self.issued);
        self.armed
    }

    /// The surface is shown again (or its view is gone): any armed ticket no longer releases it.
    /// Returns `true` if a pending release ticket was cancelled.
    pub(in crate::shell) fn opened(&mut self) -> bool {
        self.armed.take().is_some()
    }

    /// Whether the view should be dropped now that `ticket`'s timer ran out; consumes the ticket when it does.
    pub(in crate::shell) fn expire(&mut self, ticket: u64) -> bool {
        if self.armed != Some(ticket) {
            return false;
        }
        self.armed = None;
        true
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_close_arms_one_ticket_that_releases_the_view() {
        let mut r = SurfaceRetention::default();
        let ticket = r.closed().expect("first close arms a ticket");
        assert_eq!(r.closed(), None, "renders while closed do not arm another timer");
        assert!(r.expire(ticket));
        assert!(!r.expire(ticket), "a ticket releases once");
    }

    #[test]
    fn reopening_before_the_timer_keeps_the_view() {
        let mut r = SurfaceRetention::default();
        assert!(!r.opened(), "opening when unarmed reports no cancelled ticket");
        let stale = r.closed().unwrap();
        assert!(r.opened(), "reopening cancels the armed release ticket");
        assert!(!r.opened(), "subsequent renders while open do not report reopening");
        assert!(!r.expire(stale), "opened in between: the old timer must not drop the shown view");
    }

    #[test]
    fn only_the_latest_close_releases_after_close_open_close() {
        let mut r = SurfaceRetention::default();
        let first = r.closed().unwrap();
        assert!(r.opened());
        let second = r.closed().unwrap();
        assert_ne!(first, second);
        assert!(!r.expire(first), "the first spell's timer fires early relative to the second close");
        assert!(r.expire(second));
    }

    #[test]
    fn surface_sync_decision_covers_all_mount_and_allocation_states() {
        assert_eq!(surface_sync_decision(false, false), SurfaceSyncDecision::Idle);
        assert_eq!(surface_sync_decision(true, false), SurfaceSyncDecision::Mount);
        assert_eq!(surface_sync_decision(true, true), SurfaceSyncDecision::Keep);
        assert_eq!(surface_sync_decision(false, true), SurfaceSyncDecision::ScheduleRelease);
    }
}
