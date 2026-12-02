//! Central startup reconciliation registry for tables with in-flight
//! (`claimed` / `processing` / `uploading`) states.
//!
//! Invoked sequentially by [`crate::app::create_app`] right after opening [`Context`]
//! and before any module or background worker starts.

use crate::config::{StartError, failed};
use crate::context::Context;
use crate::context::api::BoxFuture;

/// One table-level startup recovery routine.
pub struct ReconcileEntry {
    pub table: &'static str,
    pub run: fn(&Context) -> BoxFuture<'_, Result<u64, String>>,
}

/// Authoritative registry of table-level startup reconcilers.
///
/// Every SQL table that transitions rows into `"claimed"` or `"processing"` MUST have a
/// `locked_until` lease column and an entry here (enforced by the `xtask` ratchet).
pub const STARTUP_RECONCILERS: &[ReconcileEntry] = &[
    ReconcileEntry {
        table: "outbox_item",
        run: |ctx| Box::pin(async move { ctx.service.outbox.recover_processing(ctx.now()).await.map_err(|e| e.message) }),
    },
    ReconcileEntry {
        table: "session_mailbox",
        run: |ctx| Box::pin(async move { ctx.service.session.recover_claimed_mailboxes(ctx.now()).await.map_err(|e| e.to_string()) }),
    },
    ReconcileEntry {
        table: "connector_outbox",
        run: |ctx| Box::pin(async move { ctx.service.connector.recover_processing_outbox().await.map_err(|e| e.to_string()) }),
    },
    ReconcileEntry {
        table: "media_input",
        run: |ctx| Box::pin(async move { ctx.service.storage.fail_uploading_media_inputs().await.map_err(|e| e.to_string()) }),
    },
];

/// Runs every registered startup reconciler in order.
pub(crate) async fn run_startup_reconciliation_async(ctx: &Context) -> Result<Vec<(&'static str, u64)>, StartError> {
    let mut report = Vec::with_capacity(STARTUP_RECONCILERS.len());
    for entry in STARTUP_RECONCILERS {
        let recovered = (entry.run)(ctx)
            .await
            .map_err(|e| failed(&format!("startup reconciliation for `{}`", entry.table))(&e))?;
        if recovered > 0 {
            tracing::info!(table = entry.table, recovered, "startup reconciliation recovered in-flight rows");
        }
        report.push((entry.table, recovered));
    }
    Ok(report)
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    use vibevalley_execution::store_types::{MailboxSource, MailboxStatus};
    use vibevalley_kit::core::time::ManualClock;
    use vibevalley_oar::Registry;
    use vibevalley_protocol::{ActorKind, ConnectorID, CronRequest, CronWhen, CronWhenOnce};
    use vibevalley_store_sql::service::connector::DEFAULT_CONNECTOR_OUTBOX_LEASE_MS;
    use vibevalley_store_sql::service::outbox::DEFAULT_OUTBOX_LEASE_MS;
    use vibevalley_store_sql::service::session::DEFAULT_MAILBOX_LEASE_MS;

    use super::*;
    use crate::context::{Http, LiveState, OUTBOX_CRON_DUE, Outbox, OutboxEvent, PublicDownload, StateFeed, TaskGroup};
    use crate::issue::Board;
    use crate::runtime::{RuntimeConfig, RuntimeDriver};
    use crate::service::Service;

    async fn test_ctx(dir: &std::path::Path, clock: Arc<ManualClock>) -> Arc<Context> {
        let service = Service::open(dir).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()).with_clock(clock.clone()));
        Arc::new(Context::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            clock,
            Arc::new(Http),
            Arc::new(PublicDownload),
        ))
    }

    #[tokio::test]
    async fn crash_between_claim_and_settle_recovers_once_for_all_queue_tables() {
        let dir = tempfile::tempdir().unwrap();
        let t0 = 1_700_000_000_000i64;
        let clock = Arc::new(ManualClock::new(t0));
        let ctx = test_ctx(dir.path(), clock.clone()).await;

        // 1. session_mailbox: enqueue -> claim -> simulate crash (no settle) -> boot reconcile -> claim & settle once.
        let mb = ctx
            .service
            .session
            .enqueue_mailbox("sess-crash", "k-crash-1", MailboxSource::IssueComment, None, "ping", t0)
            .await
            .unwrap();
        let claimed = ctx.service.session.claim_next_mailbox("sess-crash", t0).await.unwrap().unwrap();
        assert_eq!(claimed.id, mb.id);
        assert_eq!(claimed.status, MailboxStatus::Claimed);
        // Active lease blocks duplicate claim before expiry.
        assert!(ctx.service.session.claim_next_mailbox("sess-crash", t0 + 1_000).await.unwrap().is_none());

        // 2. connector_outbox: enqueue -> claim -> simulate crash (no sent) -> boot reconcile -> claim & mark sent once.
        ctx.service
            .connector
            .add_outgoing(ConnectorID::Weixin, "msg-crash-1", &["hello".into()], t0)
            .await
            .unwrap();
        let pending_conn = ctx.service.connector.pending_outgoing(ConnectorID::Weixin).await.unwrap();
        assert_eq!(pending_conn.len(), 1);
        let seq = pending_conn[0].seq;
        assert!(
            ctx.service
                .connector
                .claim_outgoing(&[seq], t0, DEFAULT_CONNECTOR_OUTBOX_LEASE_MS)
                .await
                .unwrap()
        );
        // Active lease blocks duplicate claim.
        assert!(
            !ctx.service
                .connector
                .claim_outgoing(&[seq], t0 + 1_000, DEFAULT_CONNECTOR_OUTBOX_LEASE_MS)
                .await
                .unwrap()
        );

        // 3. outbox_item: enqueue -> claim -> simulate crash (no complete) -> boot reconcile -> drain once.
        let delivered = Arc::new(AtomicUsize::new(0));
        let delivered_cb = delivered.clone();
        ctx.outbox.register(crate::context::outbox::OUTBOX_SESSION_REMEMBER, move |_| {
            delivered_cb.fetch_add(1, Ordering::SeqCst);
            async { Ok::<(), String>(()) }
        });
        ctx.outbox
            .enqueue_event(&OutboxEvent::SessionRemember {
                agent: "a1".into(),
                text: "remember this".into(),
                repo: None,
            })
            .await
            .unwrap();
        let claimed_outbox = ctx.service.outbox.claim_pending(t0, 10).await.unwrap();
        assert_eq!(claimed_outbox.len(), 1);
        // Active lease blocks duplicate claim.
        assert!(ctx.service.outbox.claim_pending(t0 + 1_000, 10).await.unwrap().is_empty());

        // Simulate crash + restart: run startup reconciliation registry.
        let report = run_startup_reconciliation_async(&ctx).await.unwrap();
        let recovered_map: std::collections::HashMap<&str, u64> = report.into_iter().collect();
        assert_eq!(recovered_map.get("outbox_item"), Some(&1));
        assert_eq!(recovered_map.get("session_mailbox"), Some(&1));
        assert_eq!(recovered_map.get("connector_outbox"), Some(&1));

        // After restart: each item is processed once and not again.
        let mb_again = ctx.service.session.claim_next_mailbox("sess-crash", t0 + 2_000).await.unwrap().unwrap();
        assert_eq!(mb_again.id, mb.id);
        ctx.service.session.settle_mailbox(mb_again.id, true, Some("ok"), t0 + 2_100).await.unwrap();
        assert!(ctx.service.session.claim_next_mailbox("sess-crash", t0 + 2_200).await.unwrap().is_none());

        let conn_again = ctx.service.connector.pending_outgoing(ConnectorID::Weixin).await.unwrap();
        assert_eq!(conn_again.len(), 1);
        assert!(
            ctx.service
                .connector
                .claim_outgoing(&[seq], t0 + 2_000, DEFAULT_CONNECTOR_OUTBOX_LEASE_MS)
                .await
                .unwrap()
        );
        ctx.service.connector.sent(&[seq], t0 + 2_100, "ext-1").await.unwrap();
        assert!(ctx.service.connector.pending_outgoing(ConnectorID::Weixin).await.unwrap().is_empty());

        assert_eq!(ctx.outbox.drain_once_now().await.unwrap(), 1);
        assert_eq!(delivered.load(Ordering::SeqCst), 1);
        assert_eq!(ctx.outbox.drain_once_now().await.unwrap(), 0);
        assert_eq!(delivered.load(Ordering::SeqCst), 1);

        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn expired_leases_auto_reclaim_without_restart() {
        let dir = tempfile::tempdir().unwrap();
        let t0 = 1_700_000_000_000i64;
        let clock = Arc::new(ManualClock::new(t0));
        let ctx = test_ctx(dir.path(), clock.clone()).await;

        // session_mailbox lease expiry
        ctx.service
            .session
            .enqueue_mailbox("sess-lease", "k-lease", MailboxSource::IssueComment, None, "hi", t0)
            .await
            .unwrap();
        assert!(ctx.service.session.claim_next_mailbox("sess-lease", t0).await.unwrap().is_some());
        assert!(
            ctx.service
                .session
                .claim_next_mailbox("sess-lease", t0 + DEFAULT_MAILBOX_LEASE_MS - 1)
                .await
                .unwrap()
                .is_none()
        );
        assert!(
            ctx.service
                .session
                .claim_next_mailbox("sess-lease", t0 + DEFAULT_MAILBOX_LEASE_MS)
                .await
                .unwrap()
                .is_some()
        );

        // connector_outbox lease expiry
        ctx.service
            .connector
            .add_outgoing(ConnectorID::Weixin, "msg-lease", &["hi".into()], t0)
            .await
            .unwrap();
        let seq = ctx.service.connector.pending_outgoing(ConnectorID::Weixin).await.unwrap()[0].seq;
        assert!(
            ctx.service
                .connector
                .claim_outgoing(&[seq], t0, DEFAULT_CONNECTOR_OUTBOX_LEASE_MS)
                .await
                .unwrap()
        );
        assert_eq!(
            ctx.service
                .connector
                .reclaim_expired_outbox(t0 + DEFAULT_CONNECTOR_OUTBOX_LEASE_MS - 1)
                .await
                .unwrap(),
            0
        );
        assert_eq!(
            ctx.service
                .connector
                .reclaim_expired_outbox(t0 + DEFAULT_CONNECTOR_OUTBOX_LEASE_MS)
                .await
                .unwrap(),
            1
        );
        assert!(
            ctx.service
                .connector
                .claim_outgoing(&[seq], t0 + DEFAULT_CONNECTOR_OUTBOX_LEASE_MS, DEFAULT_CONNECTOR_OUTBOX_LEASE_MS)
                .await
                .unwrap()
        );

        // outbox_item lease expiry
        ctx.outbox
            .enqueue_event(&OutboxEvent::SessionRemember {
                agent: "a1".into(),
                text: "lease".into(),
                repo: None,
            })
            .await
            .unwrap();
        assert_eq!(ctx.service.outbox.claim_pending(t0, 10).await.unwrap().len(), 1);
        assert_eq!(ctx.service.outbox.reclaim_expired_leases(t0 + DEFAULT_OUTBOX_LEASE_MS - 1).await.unwrap(), 0);
        assert_eq!(ctx.service.outbox.reclaim_expired_leases(t0 + DEFAULT_OUTBOX_LEASE_MS).await.unwrap(), 1);
        assert_eq!(ctx.service.outbox.claim_pending(t0 + DEFAULT_OUTBOX_LEASE_MS, 10).await.unwrap().len(), 1);

        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }

    #[tokio::test]
    async fn cron_crash_after_last_run_advance_still_delivers_once_via_outbox() {
        let dir = tempfile::tempdir().unwrap();
        let t0 = 1_700_000_000_000i64;
        let clock = Arc::new(ManualClock::new(t0));
        let ctx = test_ctx(dir.path(), clock.clone()).await;

        let scheduler = crate::cron::open_scheduler_async(ctx.clone()).await.unwrap();
        let due_at = t0 + 60_000;
        let cron = scheduler
            .add_resolved_async(
                CronRequest {
                    name: "nightly".into(),
                    text: "run report".into(),
                    channel: None,
                    agent: None,
                    repo: None,
                    when: CronWhen::Once(CronWhenOnce { at: due_at }),
                    tz: Some("UTC".into()),
                },
                ActorKind::User,
                "general".into(),
                "general".into(),
                String::new(),
                None,
            )
            .await
            .unwrap();

        clock.advance(Duration::from_millis(60_000));
        // Advance last_run + enqueue outbox atomically, then simulate crash BEFORE any outbox drain.
        let due = scheduler.take_due_async().await;
        assert_eq!(due.len(), 1);
        let stored = scheduler.list_async().await.unwrap().into_iter().find(|c| c.id == cron.id).unwrap();
        assert_eq!(stored.last_run, Some(due_at));
        assert!(!stored.enabled);

        // Simulate restart: reopen scheduler + wire outbox handler, run startup reconciliation + drain.
        let _ = run_startup_reconciliation_async(&ctx).await.unwrap();
        let registry = Arc::new(Registry::new());
        let driver = Arc::new(RuntimeDriver { registry, model: None });
        let (runtime, opened) = crate::runtime::open_runtime_async(ctx.clone(), None, driver, RuntimeConfig::under(dir.path()))
            .await
            .unwrap();
        let _board = Board::open_async(ctx.clone(), runtime, opened, None).await.unwrap();
        let fired = Arc::new(AtomicUsize::new(0));
        let fired_cb = fired.clone();
        ctx.outbox.register(OUTBOX_CRON_DUE, move |delivery| {
            let fired_cb = fired_cb.clone();
            async move {
                let ev: crate::context::OutboxCronDue = delivery.decode().map_err(|e| e.to_string())?;
                assert_eq!(ev.cron.name, "nightly");
                fired_cb.fetch_add(1, Ordering::SeqCst);
                Ok::<(), String>(())
            }
        });

        assert_eq!(ctx.outbox.drain_once_now().await.unwrap(), 1);
        assert_eq!(fired.load(Ordering::SeqCst), 1);

        // Next tick & drain do not re-fire the completed once cron.
        let scheduler2 = crate::cron::open_scheduler_async(ctx.clone()).await.unwrap();
        clock.advance(Duration::from_secs(60));
        assert!(scheduler2.take_due_async().await.is_empty());
        assert_eq!(ctx.outbox.drain_once_now().await.unwrap(), 0);
        assert_eq!(fired.load(Ordering::SeqCst), 1);

        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
