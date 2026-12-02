//! Post-commit typed [`DomainEvent`] dispatch seam (`context::events`).
//!
//! Server write transactions stage [`DomainEvent`]s via [`PostCommitHooks::emit`]
//! (or [`stage_domain_event`]). Only after the database transaction commits does
//! [`crate::context::Context::dispatch_domain_events`] derive the exact
//! [`SliceMask`], mark [`crate::context::StateFeed`] dirty, and emit the typed
//! events onto `ctx.kit.events` via [`CommitEvents`].

use vibevalley_core::SliceMask;
use vibevalley_kit::core::DirtyMask;
use vibevalley_kit::db::PostCommitHooks;
use vibevalley_kit::events::{CommitEvents, Event, EventBus};
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::SliceKind;

/// Typed domain event staged inside a write transaction and dispatched only after commit.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DomainEvent {
    /// Issue created, updated, deleted, split, or triaged.
    IssueMutated { issue_id: String, affects_sessions: bool },
    /// Execution session created, transitioned, stopped, or reported.
    SessionMutated { session_id: String },
    /// Channel or channel message/reaction/pin/read state mutated.
    ChannelMutated { channel_id: String, affects_board: bool },
    /// Human delivery queued or settled in a channel.
    HumanDeliverySettled { delivery_id: i64 },
    /// Scheduled cron created, updated, deleted, or fired.
    CronMutated { cron_id: String, affects_board: bool },
    /// Note or acceptance record mutated.
    NoteMutated { note_id: String, affects_board: bool },
    /// Media job or library item mutated.
    MediaMutated { id: String },
    /// Repository health or workspace summary updated.
    RepoUpdated { repo_id: String },
    /// Farm/game state or transient effect mutated.
    FarmUpdated,
    /// Global settings (for example locale) changed, invalidating all slices.
    GlobalSettingsChanged,
}

impl Event for DomainEvent {
    const NAME: &'static str = "server.domain_event";
}

impl DomainEvent {
    /// Derives the [`SliceMask`] invalidated by this domain event.
    pub fn dirty_mask(&self) -> SliceMask {
        match self {
            Self::IssueMutated { affects_sessions: true, .. } => SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM,
            Self::IssueMutated { affects_sessions: false, .. } => SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM,
            Self::SessionMutated { .. } => SliceMask::SESSIONS | SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM,
            Self::ChannelMutated { affects_board: true, .. } => SliceMask::COLLAB | SliceMask::INBOX | SliceMask::BOARD,
            Self::ChannelMutated { affects_board: false, .. } => SliceMask::COLLAB | SliceMask::INBOX,
            Self::HumanDeliverySettled { .. } => SliceMask::INBOX | SliceMask::COLLAB,
            Self::CronMutated { affects_board: true, .. } => SliceMask::OPS | SliceMask::INBOX | SliceMask::BOARD,
            Self::CronMutated { affects_board: false, .. } => SliceMask::OPS | SliceMask::INBOX,
            Self::NoteMutated { affects_board: true, .. } => SliceMask::COLLAB | SliceMask::BOARD,
            Self::NoteMutated { affects_board: false, .. } => SliceMask::COLLAB,
            Self::MediaMutated { .. } => SliceMask::OPS,
            Self::RepoUpdated { .. } => SliceMask::BOARD,
            Self::FarmUpdated => SliceMask::FARM,
            Self::GlobalSettingsChanged => SliceMask::ALL,
        }
    }

    /// Combines the [`SliceMask`] of all `events` into a single dirty mask.
    pub fn combine_mask(events: &[Self]) -> SliceMask {
        events.iter().fold(SliceMask::NONE, |acc, ev| acc | ev.dirty_mask())
    }
}

/// Converts a Ring-0 [`DirtyMask`] bitset into a [`SliceMask`].
pub fn slice_mask_from_dirty(mask: DirtyMask) -> SliceMask {
    let bits = mask.bits();
    let mut out = SliceMask::NONE;
    for kind in SliceKind::ALL {
        let single = SliceMask::from_kind(kind);
        if (bits & u32::from(single.bits())) != 0 {
            out |= single;
        }
    }
    out
}

/// Stages a single typed [`DomainEvent`] inside a write transaction's [`PostCommitHooks`].
pub fn stage_domain_event(hooks: &mut PostCommitHooks, event: DomainEvent) {
    hooks.emit(event);
}

/// Stages multiple typed [`DomainEvent`]s in order inside a write transaction's [`PostCommitHooks`].
pub fn stage_domain_events(hooks: &mut PostCommitHooks, events: impl IntoIterator<Item = DomainEvent>) {
    hooks.emit_all(events);
}

/// Emits committed [`DomainEvent`]s onto `bus` via [`CommitEvents`] tracked by `task`.
pub(crate) fn emit_committed_events(bus: &EventBus, task: &TaskGroup, events: Vec<DomainEvent>) {
    if events.is_empty() {
        return;
    }
    let mut staged = CommitEvents::new();
    staged.extend(events);
    staged.emit_to(bus, task);
}

impl super::Context {
    /// Derives [`SliceMask`] from committed [`DomainEvent`]s, marks [`Self::feed`] dirty,
    /// and emits the typed events onto `self.kit.events` via [`CommitEvents`].
    pub fn dispatch_domain_events(&self, events: Vec<DomainEvent>) -> (SliceMask, i64) {
        self.dispatch_committed(DirtyMask::default(), events)
    }

    /// Combines an explicit transaction [`DirtyMask`] with committed [`DomainEvent`]s,
    /// marks [`Self::feed`] dirty once, and emits the typed events onto `self.kit.events`.
    pub fn dispatch_committed(&self, dirty: DirtyMask, events: Vec<DomainEvent>) -> (SliceMask, i64) {
        let mask = slice_mask_from_dirty(dirty) | DomainEvent::combine_mask(&events);
        let seq = if mask.is_empty() { 0 } else { self.feed.mark_dirty(mask) };
        emit_committed_events(&self.kit.events, &self.task, events);
        (mask, seq)
    }

    /// Fires post-commit callbacks and dispatches staged [`DomainEvent`]s + [`DirtyMask`].
    pub fn commit_hooks(&self, hooks: PostCommitHooks) -> (SliceMask, i64) {
        let (dirty, events) = hooks.fire_with_events::<DomainEvent>();
        self.dispatch_committed(dirty, events)
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use vibevalley_kit::core::time::ManualClock;
    use vibevalley_kit::sync::Mutex;
    use vibevalley_protocol::{ApiError, BizCode};

    use super::*;
    use crate::context::{Context, Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
    use crate::service::Service;

    async fn test_context() -> (tempfile::TempDir, Context) {
        let dir = tempfile::tempdir().unwrap();
        let service = Service::open(dir.path()).await.unwrap();
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let outbox = Arc::new(Outbox::new(service.clone()).with_clock(clock.clone()));
        let ctx = Context::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            clock,
            Arc::new(Http),
            Arc::new(PublicDownload),
        );
        (dir, ctx)
    }

    #[test]
    fn domain_event_dirty_masks_cover_all_slices() {
        assert_eq!(
            DomainEvent::IssueMutated {
                issue_id: "i1".into(),
                affects_sessions: false,
            }
            .dirty_mask(),
            SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM
        );
        assert_eq!(
            DomainEvent::IssueMutated {
                issue_id: "i1".into(),
                affects_sessions: true,
            }
            .dirty_mask(),
            SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM
        );
        assert_eq!(
            DomainEvent::HumanDeliverySettled { delivery_id: 7 }.dirty_mask(),
            SliceMask::INBOX | SliceMask::COLLAB
        );
        assert_eq!(
            DomainEvent::CronMutated {
                cron_id: "c1".into(),
                affects_board: true,
            }
            .dirty_mask(),
            SliceMask::OPS | SliceMask::INBOX | SliceMask::BOARD
        );
        assert_eq!(DomainEvent::MediaMutated { id: "m1".into() }.dirty_mask(), SliceMask::OPS);
        assert_eq!(DomainEvent::RepoUpdated { repo_id: "r1".into() }.dirty_mask(), SliceMask::BOARD);
        assert_eq!(DomainEvent::FarmUpdated.dirty_mask(), SliceMask::FARM);
        assert_eq!(DomainEvent::GlobalSettingsChanged.dirty_mask(), SliceMask::ALL);

        let combined = DomainEvent::combine_mask(&[DomainEvent::RepoUpdated { repo_id: "r1".into() }, DomainEvent::MediaMutated { id: "m1".into() }]);
        assert_eq!(combined, SliceMask::BOARD | SliceMask::OPS);
        assert_eq!(
            slice_mask_from_dirty(DirtyMask::from_bits(u32::from((SliceMask::BOARD | SliceMask::COLLAB).bits()))),
            SliceMask::BOARD | SliceMask::COLLAB
        );
    }

    #[tokio::test]
    async fn tx_with_events_drops_on_rollback_and_dispatches_after_commit() {
        let (_dir, ctx) = test_context().await;
        let seen = Arc::new(Mutex::new(Vec::<DomainEvent>::new()));
        let seen_c = seen.clone();
        ctx.kit.events.listen_sync::<DomainEvent, _>("record_domain_events", move |ev| {
            seen_c.lock().push(ev.clone());
        });

        // Rolled-back transaction discards staged DomainEvents and does not dirty StateFeed.
        let rolled_back: Result<((), DirtyMask, Vec<DomainEvent>), ApiError> = vibevalley_kit::db::tx(ctx.service.as_ref())
            .with_events::<DomainEvent>()
            .run(async |_tx, hooks| {
                stage_domain_event(
                    hooks,
                    DomainEvent::IssueMutated {
                        issue_id: "iss-rb".into(),
                        affects_sessions: false,
                    },
                );
                Err(ApiError::new(BizCode::InternalError, "simulated rollback"))
            })
            .await;
        assert!(rolled_back.is_err());
        assert!(seen.lock().is_empty());
        assert_eq!(ctx.feed.seq(), 0);

        // Committed transaction yields staged DomainEvents in FIFO order; dispatch marks StateFeed dirty and notifies EventBus.
        let (_, raw_dirty, events) = vibevalley_kit::db::tx(ctx.service.as_ref())
            .with_events::<DomainEvent>()
            .run(async |_tx, hooks| {
                stage_domain_events(
                    hooks,
                    [
                        DomainEvent::RepoUpdated { repo_id: "repo-1".into() },
                        DomainEvent::MediaMutated { id: "media-1".into() },
                    ],
                );
                Ok::<_, ApiError>(())
            })
            .await
            .unwrap();

        let (mask, seq) = ctx.dispatch_committed(raw_dirty, events);
        assert_eq!(mask, SliceMask::BOARD | SliceMask::OPS);
        assert_eq!(seq, 1);
        assert_eq!(ctx.feed.dirty_seq(SliceKind::Board), 1);
        assert_eq!(ctx.feed.dirty_seq(SliceKind::Ops), 1);
        assert_eq!(ctx.feed.dirty_seq(SliceKind::Collab), 0);

        assert!(ctx.shutdown(Duration::from_secs(2)).await);
        assert_eq!(
            *seen.lock(),
            vec![
                DomainEvent::RepoUpdated { repo_id: "repo-1".into() },
                DomainEvent::MediaMutated { id: "media-1".into() },
            ]
        );
        ctx.service.close().await;
    }

    #[tokio::test]
    async fn commit_hooks_combines_dirty_mask_callbacks_and_domain_events() {
        let (_dir, ctx) = test_context().await;
        let fired = Arc::new(std::sync::atomic::AtomicBool::new(false));
        let fired_c = fired.clone();

        let mut hooks = PostCommitHooks::new();
        hooks.mark_dirty(DirtyMask::from_bits(u32::from(SliceMask::FARM.bits())));
        hooks.on_commit(move || fired_c.store(true, std::sync::atomic::Ordering::SeqCst));
        stage_domain_event(&mut hooks, DomainEvent::HumanDeliverySettled { delivery_id: 42 });

        let (mask, seq) = ctx.commit_hooks(hooks);
        assert!(fired.load(std::sync::atomic::Ordering::SeqCst));
        assert_eq!(mask, SliceMask::FARM | SliceMask::INBOX | SliceMask::COLLAB);
        assert_eq!(seq, 1);
        assert_eq!(ctx.feed.dirty_seq(SliceKind::Farm), 1);
        assert_eq!(ctx.feed.dirty_seq(SliceKind::Inbox), 1);
        assert_eq!(ctx.feed.dirty_seq(SliceKind::Collab), 1);
        assert_eq!(ctx.feed.dirty_seq(SliceKind::Board), 0);

        assert!(ctx.shutdown(Duration::from_secs(2)).await);
        ctx.service.close().await;
    }
}
