use std::time::Duration;

/// How long a closed inspector keeps its view (and QuickJS engine) so reopening shows the last content at once.
pub(super) const INSPECTOR_KEEP_ALIVE: Duration = Duration::from_secs(180);

/// How long a newly made inspector may show its placeholder before the view is shown without content.
pub(super) const INSPECTOR_REVEAL_TIMEOUT: Duration = Duration::from_millis(1500);

/// When a closed inspector's view is let go: each close arms one release ticket, and opening again voids it.
#[derive(Debug, Default)]
pub struct InspectorRetention {
    issued: u64,
    armed: Option<u64>,
}

impl InspectorRetention {
    /// The inspector is closed with its view alive. Returns a ticket to release it with after [`INSPECTOR_KEEP_ALIVE`]
    /// only on the first call of a closed spell; repeated calls while closed return `None`.
    pub(super) fn closed(&mut self) -> Option<u64> {
        if self.armed.is_some() {
            return None;
        }
        self.issued += 1;
        self.armed = Some(self.issued);
        self.armed
    }

    /// The inspector is shown again (or its view is gone): any armed ticket no longer releases it.
    pub(super) fn opened(&mut self) {
        self.armed = None;
    }

    /// Whether the view should be dropped now that `ticket`'s timer ran out; consumes the ticket when it does.
    pub(super) fn expire(&mut self, ticket: u64) -> bool {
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
        let mut r = InspectorRetention::default();
        let ticket = r.closed().expect("first close arms a ticket");
        assert_eq!(r.closed(), None, "renders while closed do not arm another timer");
        assert!(r.expire(ticket));
        assert!(!r.expire(ticket), "a ticket releases once");
    }

    #[test]
    fn reopening_before_the_timer_keeps_the_view() {
        let mut r = InspectorRetention::default();
        let stale = r.closed().unwrap();
        r.opened();
        assert!(!r.expire(stale), "opened in between: the old timer must not drop the shown view");
    }

    #[test]
    fn only_the_latest_close_releases_after_close_open_close() {
        let mut r = InspectorRetention::default();
        let first = r.closed().unwrap();
        r.opened();
        let second = r.closed().unwrap();
        assert_ne!(first, second);
        assert!(!r.expire(first), "the first spell's timer fires early relative to the second close");
        assert!(r.expire(second));
    }
}
