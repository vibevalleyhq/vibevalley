//! Direct [`RuntimeHost`] implementation backed by [`Service`] and [`RuntimeEnv`].

use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::Arc;

use tokio::sync::broadcast;
use vibevalley_core::events::OutboxEvent;
use vibevalley_core::{LiveSessionOverlay, LiveSessionSnapshot, SliceMask};
use vibevalley_execution::runtime::{AtomicTxHook, FinishTurnCommit, RuntimeBoxFuture, RuntimeHost, SessionTx, SessionsSliceSubscription};
use vibevalley_kit::db::{SqlTx, SqlVal, query_scalar_params};
use vibevalley_kit::queue::outbox::{DEFAULT_OUTBOX_TABLE, enqueue_outbox_sql};
use vibevalley_kit::sync::Mutex;

type SessionIssueBootstrap = (HashMap<String, String>, HashSet<String>);
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{
    ApiError, Issue, LastRun, LiveEvent, Millis, Outcome, Phase, Run, Session, SessionController, SessionEvent, SessionSubagents, SessionTelemetry, Spent,
};

use super::super::{DbError, Service, Tx, link};
use super::{MailboxEntry, MailboxSource, SessionConfig, SessionExtra, query};

enum SessionTxHandle<'a, 'b> {
    Store(&'a Tx),
    Durable(&'a vibevalley_agent::durable::DbTx<'b>),
}

struct SqlSessionTx<'a, 'b> {
    service: &'a Service,
    tx: SessionTxHandle<'a, 'b>,
}

impl SessionTx for SqlSessionTx<'_, '_> {
    fn get_issue<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<Issue>, String>> {
        Box::pin(async move {
            match self.tx {
                SessionTxHandle::Store(tx) => self.service.issue.get_in_tx(tx, id).await.map_err(|e| e.to_string()),
                SessionTxHandle::Durable(db_tx) => {
                    let mut sql_tx = db_tx.lock().await;
                    self.service.issue.get_in_sql_tx(&mut sql_tx, id).await.map_err(|e| e.to_string())
                }
            }
        })
    }

    fn put_issue<'a>(&'a self, issue: &'a Issue) -> RuntimeBoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            match self.tx {
                SessionTxHandle::Store(tx) => self.service.issue.put_in_tx(tx, issue).await.map_err(|e| e.to_string()),
                SessionTxHandle::Durable(db_tx) => {
                    let mut sql_tx = db_tx.lock().await;
                    self.service.issue.put_in_sql_tx(&mut sql_tx, issue).await.map_err(|e| e.to_string())
                }
            }
        })
    }
}

/// Non-persistence host callbacks (clock, task group, live state, storage) required by [`SqlRuntimeHost`].
pub trait RuntimeEnv: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn spawn(&self, name: &'static str, fut: RuntimeBoxFuture<'static, ()>) -> tokio::task::JoinHandle<()>;
    fn mark_dirty(&self, mask: SliceMask);
    fn live_session(&self, id: &str) -> Option<LiveSessionSnapshot>;
    fn live_session_phase(&self, id: &str) -> Option<Phase>;
    fn live_session_overlay(&self, id: &str) -> Option<LiveSessionOverlay>;
    fn live_core_session_overlays(&self) -> BTreeMap<String, LiveSessionOverlay>;
    fn live_set_session(&self, id: String, snap: LiveSessionSnapshot);
    fn live_remove_session(&self, id: &str);
    fn live_update_session(&self, id: &str, f: Box<dyn FnOnce(&mut LiveSessionSnapshot) + Send>);
    fn live_publish_session_event(&self, at: Millis, id: String, event: SessionEvent);
    fn live_subscribe(&self) -> broadcast::Receiver<LiveEvent>;
    fn subscribe_sessions_slice(&self) -> Box<dyn SessionsSliceSubscription>;
    fn keep_tool_image_async<'a>(&'a self, bytes: Vec<u8>, filename: String, media_type: String) -> RuntimeBoxFuture<'a, Option<Result<String, String>>>;
    fn attachment_file_async<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Option<Result<(String, String), ApiError>>>;
    fn outbox_wake(&self);
}

/// Direct [`RuntimeHost`] implementation backed by [`Service`] and [`RuntimeEnv`].
pub struct SqlRuntimeHost<E> {
    service: Arc<Service>,
    env: Arc<E>,
}

impl<E> SqlRuntimeHost<E> {
    pub fn new(service: Arc<Service>, env: E) -> Self {
        Self { service, env: Arc::new(env) }
    }
}

async fn interrupt_on_reopen(
    sql_tx: &mut SqlTx,
    session: &Session,
    extra: Option<&SessionExtra>,
    drafting: bool,
    at: Millis,
    summary: &str,
) -> vibevalley_agent::durable::Result<Option<(String, bool)>> {
    let Some(mut extra) = extra.cloned() else { return Ok(None) };
    let Some(id) = extra.run.take() else { return Ok(None) };
    let mut needs_reconciliation = false;
    if let Some(mut run) = query::run_impl(&mut *sql_tx, &id).await.map_err(DbError::into_durable_error)? {
        if run.outcome.is_none() {
            run.ended_at = Some(at);
            run.outcome = Some(Outcome::Interrupted);
            run.summary = summary.into();
            if !drafting && session.controller == SessionController::IssueBoard && session.runtime != vibevalley_agent::runtime::ID {
                run.needs_reconciliation = true;
            }
            query::put_run_impl(&mut *sql_tx, &run).await.map_err(DbError::into_durable_error)?;
        }
        needs_reconciliation = run.needs_reconciliation;
    }
    query::put_extra_impl(&mut *sql_tx, &session.id, &extra)
        .await
        .map_err(DbError::into_durable_error)?;
    Ok(Some((id, needs_reconciliation)))
}

impl<E: RuntimeEnv> RuntimeHost for SqlRuntimeHost<E> {
    fn now(&self) -> i64 {
        self.env.now()
    }

    fn task(&self) -> &TaskGroup {
        self.env.task()
    }

    fn spawn(&self, name: &'static str, fut: RuntimeBoxFuture<'static, ()>) -> tokio::task::JoinHandle<()> {
        self.env.spawn(name, fut)
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.env.mark_dirty(mask);
    }

    fn live_session(&self, id: &str) -> Option<LiveSessionSnapshot> {
        self.env.live_session(id)
    }

    fn live_session_phase(&self, id: &str) -> Option<Phase> {
        self.env.live_session_phase(id)
    }

    fn live_session_overlay(&self, id: &str) -> Option<LiveSessionOverlay> {
        self.env.live_session_overlay(id)
    }

    fn live_core_session_overlays(&self) -> BTreeMap<String, LiveSessionOverlay> {
        self.env.live_core_session_overlays()
    }

    fn live_set_session(&self, id: String, snap: LiveSessionSnapshot) {
        self.env.live_set_session(id, snap);
    }

    fn live_remove_session(&self, id: &str) {
        self.env.live_remove_session(id);
    }

    fn live_update_session(&self, id: &str, f: Box<dyn FnOnce(&mut LiveSessionSnapshot) + Send>) {
        self.env.live_update_session(id, f);
    }

    fn live_publish_session_event(&self, at: Millis, id: String, event: SessionEvent) {
        self.env.live_publish_session_event(at, id, event);
    }

    fn live_subscribe(&self) -> broadcast::Receiver<LiveEvent> {
        self.env.live_subscribe()
    }

    fn subscribe_sessions_slice(&self) -> Box<dyn SessionsSliceSubscription> {
        self.env.subscribe_sessions_slice()
    }

    fn keep_tool_image_async<'a>(&'a self, bytes: Vec<u8>, filename: String, media_type: String) -> RuntimeBoxFuture<'a, Option<Result<String, String>>> {
        self.env.keep_tool_image_async(bytes, filename, media_type)
    }

    fn attachment_file_async<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Option<Result<(String, String), ApiError>>> {
        self.env.attachment_file_async(id)
    }

    super::super::delegate_async_port! {
        target = self.service,
        future = RuntimeBoxFuture,
        err = String,
        map_err = |e| e.to_string();

        fn next_seq<'a>(&'a self, name: &'a str, min_value: i64) -> i64 => next_seq;
        fn session_issue_bootstrap<'a>(&'a self) -> SessionIssueBootstrap => session_issue_bootstrap;
    }

    fn durable_store<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<Arc<vibevalley_agent::durable::Store>, String>> {
        Box::pin(async move { self.service.durable().await.map(Arc::new).map_err(|e| e.to_string()) })
    }

    fn outbox_enqueue_session_remember<'a>(&'a self, agent: String, text: String, repo: Option<String>) -> RuntimeBoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            let event = OutboxEvent::SessionRemember { agent, text, repo };
            self.service.outbox.enqueue_event(&event, self.env.now()).await.map_err(|e| e.message)?;
            self.env.outbox_wake();
            Ok(())
        })
    }

    fn outbox_wake(&self) {
        self.env.outbox_wake();
    }

    fn issue_id_for_session<'a>(&'a self, session_id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<String>, String>> {
        Box::pin(async move {
            self.service
                .issue_for_session(session_id)
                .await
                .map(|opt| opt.map(|i| i.id))
                .map_err(|e| e.to_string())
        })
    }

    super::super::delegate_async_port! {
        target = self.service.session,
        future = RuntimeBoxFuture,
        err = String,
        map_err = |e| e.to_string();

        fn session_get<'a>(&'a self, id: &'a str) -> Option<Session> => get;
        fn session_past<'a>(&'a self, id: &'a str) -> Option<Session> => past;
        fn session_all<'a>(&'a self) -> Vec<Session> => all;
        fn session_telemetry_for_session<'a>(&'a self, id: &'a str) -> Option<SessionTelemetry> => telemetry_for_session;
        fn session_telemetry_by_session<'a>(&'a self) -> HashMap<String, SessionTelemetry> => telemetry_by_session;
        fn session_extras<'a>(&'a self) -> HashMap<String, SessionExtra> => extras;
        fn session_put_extra<'a>(&'a self, id: &'a str, extra: &'a SessionExtra) -> () => put_extra;
        fn session_remove_extra<'a>(&'a self, id: &'a str) -> () => remove_extra;
        fn session_helper_mode<'a>(&'a self, id: &'a str) -> Option<String> => helper_mode;
        fn session_helper_modes<'a>(&'a self) -> HashMap<String, String> => helper_modes;
        fn session_config<'a>(&'a self, id: &'a str) -> Option<SessionConfig> => config;
        fn session_put_config<'a>(&'a self, id: &'a str, cfg: &'a SessionConfig) -> () => put_config;
        fn session_configs<'a>(&'a self) -> HashMap<String, SessionConfig> => configs;
        fn session_run<'a>(&'a self, run_id: &'a str) -> Option<Run> => run;
        fn session_run_set_pgid<'a>(&'a self, run_id: &'a str, pgid: Option<u32>) -> () => set_run_pgid;
        fn session_run_active_pgids<'a>(&'a self) -> Vec<(String, u32)> => active_run_pgids;
        fn session_list_events_tail<'a>(&'a self, id: &'a str, run_id: &'a str, limit: i64) -> Vec<SessionEvent> => list_events_tail;
        fn session_list_events_after<'a>(&'a self, id: &'a str, run_id: &'a str, after_seq: i64, limit: i64) -> Vec<SessionEvent> => list_events_after;
        fn session_list_events_before<'a>(&'a self, id: &'a str, run_id: &'a str, before_seq: i64, limit: i64) -> Vec<SessionEvent> => list_events_before;
        fn session_delete_events<'a>(&'a self, id: &'a str) -> () => delete_events;
        fn session_enqueue_mailbox<'a>(&'a self, session_id: &'a str, idempotency_key: &'a str, source: MailboxSource, source_message_id: Option<&'a str>, payload_json: &'a str, now: i64) -> MailboxEntry => enqueue_mailbox;
        fn session_withdraw_mailbox<'a>(&'a self, idempotency_key: &'a str, now: i64) -> bool => withdraw_mailbox;
        fn session_withdraw_mailbox_by_message<'a>(&'a self, message_id: &'a str, now: i64) -> u64 => withdraw_mailbox_by_message;
        fn session_claim_next_mailbox<'a>(&'a self, session_id: &'a str, now: i64) -> Option<MailboxEntry> => claim_next_mailbox;
        fn session_claim_mailbox_by_key<'a>(&'a self, idempotency_key: &'a str, now: i64) -> bool => claim_mailbox_by_key;
        fn session_settle_mailbox<'a>(&'a self, id: i64, ok: bool, result: Option<&'a str>, now: i64) -> () => settle_mailbox;
        fn session_list_mailbox<'a>(&'a self, session_id: &'a str) -> Vec<MailboxEntry> => list_mailbox;
        fn session_drain_passive_context<'a>(&'a self, session_id: &'a str, now: i64) -> Vec<MailboxEntry> => drain_passive_context;
        fn session_has_pending_issue_comments<'a>(&'a self, session_id: &'a str) -> bool => has_pending_issue_comments;
        fn session_claim_pending_issue_comments<'a>(&'a self, session_id: &'a str, now: i64) -> Vec<MailboxEntry> => claim_pending_issue_comments;
        fn session_requeue_claimed_mailboxes<'a>(&'a self, ids: &'a [i64], now: i64) -> () => requeue_claimed_mailboxes;
    }

    fn session_max_event_seq<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<i64>, String>> {
        Box::pin(async move { self.service.session.max_event_seq(id).await.map(Some).map_err(|e| e.to_string()) })
    }

    fn session_upsert_events_batch<'a>(&'a self, writes: &'a [(String, SessionEvent)]) -> RuntimeBoxFuture<'a, Result<(), String>> {
        let mut grouped: Vec<(String, Vec<SessionEvent>)> = Vec::new();
        for (id, ev) in writes {
            if let Some(last) = grouped.last_mut().filter(|(gid, _)| gid == id) {
                last.1.push(ev.clone());
            } else {
                grouped.push((id.clone(), vec![ev.clone()]));
            }
        }
        Box::pin(async move { self.service.session.upsert_events_batch(&grouped).await.map_err(|e| e.to_string()) })
    }

    fn reopen_interrupt_session<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        mut session: Session,
        drafting: bool,
        at: Millis,
        summary: &'a str,
    ) -> RuntimeBoxFuture<'a, Result<Option<String>, String>> {
        Box::pin(async move {
            if let Some(children) = &mut session.subagents {
                children.disconnected_at.get_or_insert(at);
            }
            session.phase = Phase::resting();
            session.runs += 1;
            let (_, run) = durable
                .write_with((session, drafting, at, summary), |tx, state| {
                    let mut session = state.0.clone();
                    let drafting = state.1;
                    let at = state.2;
                    let summary = state.3;
                    Box::pin(async move {
                        let mut sql_tx = tx.sql_tx().await;
                        let extras = query::extras_impl(&mut *sql_tx).await.map_err(DbError::into_durable_error)?;
                        let recovery = interrupt_on_reopen(&mut sql_tx, &session, extras.get(&session.id), drafting, at, summary).await?;
                        session.last_run = Some(LastRun {
                            needs_reconciliation: recovery.as_ref().is_some_and(|(_, rec)| *rec),
                            outcome: Outcome::Interrupted,
                            summary: summary.into(),
                            at,
                            spent: None,
                            answer: None,
                            fix: None,
                        });
                        if let Some(children) = &session.subagents {
                            query::put_subagents_impl(&mut *sql_tx, children).await.map_err(DbError::into_durable_error)?;
                        }
                        query::put_impl(&mut *sql_tx, &session, false).await.map_err(DbError::into_durable_error)?;
                        Ok((session, recovery.map(|(run_id, _)| run_id)))
                    })
                })
                .await
                .map_err(|e| e.to_string())?;
            Ok(run)
        })
    }

    fn tx_go_live<'a>(
        &'a self,
        session: Session,
        extra: SessionExtra,
        helper_tag: Option<String>,
        link_readonly_issue_id: Option<String>,
        at: Millis,
        tx_hook: Option<Box<dyn AtomicTxHook>>,
    ) -> RuntimeBoxFuture<'a, Result<SliceMask, String>> {
        let service = self.service.clone();
        Box::pin(async move {
            let sid = session.id.clone();
            super::super::with_write_tx(&service.database, async |tx| {
                {
                    let mut guard = tx.lock().await;
                    query::put_impl(&mut *guard, &session, false).await?;
                    query::put_extra_impl(&mut *guard, &sid, &extra).await?;
                    if let Some(tag) = &helper_tag {
                        query::put_helper_mode_impl(&mut *guard, &sid, Some(tag)).await?;
                    }
                }
                if let Some(iid) = &link_readonly_issue_id {
                    link::set_helper_session(tx, iid, &sid, at).await?;
                }
                let mut dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
                if let Some(hook) = tx_hook {
                    let session_tx = SqlSessionTx {
                        service: &service,
                        tx: SessionTxHandle::Store(tx),
                    };
                    dirty |= hook.apply(&session_tx, at).await.map_err(DbError::custom)?;
                }
                Ok::<_, DbError>(dirty)
            })
            .await
            .map_err(|e| e.to_string())
        })
    }

    fn tx_live_turn<'a>(
        &'a self,
        session: Session,
        at: Millis,
        on_live_turn: Option<Box<dyn AtomicTxHook>>,
    ) -> RuntimeBoxFuture<'a, Result<SliceMask, String>> {
        let service = self.service.clone();
        Box::pin(async move {
            super::super::with_write_tx(&service.database, async |tx| {
                {
                    let mut guard = tx.lock().await;
                    query::put_impl(&mut *guard, &session, false).await?;
                }
                let mut dirty = SliceMask::SESSIONS;
                if let Some(hook) = on_live_turn {
                    let session_tx = SqlSessionTx {
                        service: &service,
                        tx: SessionTxHandle::Store(tx),
                    };
                    dirty |= hook.apply(&session_tx, at).await.map_err(DbError::custom)?;
                }
                Ok::<_, DbError>(dirty)
            })
            .await
            .map_err(|e| e.to_string())
        })
    }

    fn tx_put_session<'a>(&'a self, session: Session, dirty: SliceMask) -> RuntimeBoxFuture<'a, Result<SliceMask, String>> {
        let service = self.service.clone();
        Box::pin(async move {
            super::super::with_write_tx(&service.database, async |tx| {
                let mut guard = tx.lock().await;
                query::put_impl(&mut *guard, &session, false).await?;
                Ok::<_, DbError>(dirty)
            })
            .await
            .map_err(|e| e.to_string())
        })
    }

    fn tx_dismiss_session<'a>(&'a self, session: Session, dirty: SliceMask) -> RuntimeBoxFuture<'a, Result<SliceMask, String>> {
        let service = self.service.clone();
        Box::pin(async move {
            super::super::with_write_tx(&service.database, async |tx| {
                let mut guard = tx.lock().await;
                query::put_impl(&mut *guard, &session, true).await?;
                query::remove_extra_impl(&mut *guard, &session.id).await?;
                Ok::<_, DbError>(dirty)
            })
            .await
            .map_err(|e| e.to_string())
        })
    }

    fn tx_persist_phase_change<'a>(
        &'a self,
        id: String,
        phase: Phase,
        brief: Option<String>,
        spent: Option<Spent>,
        dirty: SliceMask,
    ) -> RuntimeBoxFuture<'a, Result<(Option<Session>, SliceMask), String>> {
        let service = self.service.clone();
        Box::pin(async move {
            super::super::with_write_tx(&service.database, async |tx| {
                let mut guard = tx.lock().await;
                let Some(mut session) = query::find_by_departed_impl(&mut *guard, &id, false).await? else {
                    return Ok::<_, DbError>((None, SliceMask::NONE));
                };
                session.phase = phase;
                if let Some(b) = brief {
                    session.brief = b;
                }
                if let Some(s) = spent {
                    session.spent = Some(s);
                }
                query::put_impl(&mut *guard, &session, false).await?;
                Ok((Some(session), dirty))
            })
            .await
            .map_err(|e| e.to_string())
        })
    }

    fn tx_observe_subagents<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        session_id: String,
        run: String,
        root: String,
        summary: SessionSubagents,
    ) -> RuntimeBoxFuture<'a, Result<bool, String>> {
        Box::pin(async move {
            durable
                .write_with((session_id, run, root, summary), |tx, state| {
                    let session_id = state.0.clone();
                    let run = state.1.clone();
                    let root = state.2.clone();
                    let summary = state.3.clone();
                    Box::pin(async move {
                        let mut sql_tx = tx.sql_tx().await;
                        let active = query::active_run_impl(&mut *sql_tx, &session_id, &run, &root)
                            .await
                            .map_err(DbError::into_durable_error)?;
                        if active {
                            query::put_subagents_impl(&mut *sql_tx, &summary).await.map_err(DbError::into_durable_error)?;
                        }
                        Ok(active)
                    })
                })
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn tx_reconcile_subagents<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        summary: SessionSubagents,
    ) -> RuntimeBoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            durable
                .write_with(summary, |tx, summary| {
                    let summary = summary.clone();
                    Box::pin(async move {
                        let mut sql_tx = tx.sql_tx().await;
                        query::put_subagents_impl(&mut *sql_tx, &summary).await.map_err(DbError::into_durable_error)
                    })
                })
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn tx_append_run_heard<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        run_id: String,
        message_ids: Vec<String>,
    ) -> RuntimeBoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            durable
                .write_with((run_id, message_ids), |tx, state| {
                    let id = state.0.clone();
                    let message_ids = state.1.clone();
                    Box::pin(async move {
                        let mut sql_tx = tx.sql_tx().await;
                        if let Some(mut run) = query::run_impl(&mut *sql_tx, &id).await.map_err(DbError::into_durable_error)? {
                            let mut changed = false;
                            for mid in message_ids {
                                if !mid.is_empty() && !run.heard.contains(&mid) {
                                    run.heard.push(mid);
                                    changed = true;
                                }
                            }
                            if changed {
                                query::put_run_impl(&mut *sql_tx, &run).await.map_err(DbError::into_durable_error)?;
                            }
                        }
                        Ok(())
                    })
                })
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn tx_begin_run<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        session_id: String,
        run: Run,
        extra: SessionExtra,
    ) -> RuntimeBoxFuture<'a, Result<SessionExtra, String>> {
        Box::pin(async move {
            durable
                .write_with((session_id, run, extra), |tx, state| {
                    let session = state.0.clone();
                    let run = state.1.clone();
                    let extra = state.2.clone();
                    Box::pin(async move {
                        let mut sql_tx = tx.sql_tx().await;
                        query::put_run_impl(&mut *sql_tx, &run).await.map_err(DbError::into_durable_error)?;
                        query::put_extra_impl(&mut *sql_tx, &session, &extra)
                            .await
                            .map_err(DbError::into_durable_error)?;
                        Ok(extra)
                    })
                })
                .await
                .map_err(|e| e.to_string())
        })
    }

    #[allow(clippy::too_many_arguments)]
    fn tx_end_run<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        session_id: String,
        run_id: String,
        at: Millis,
        outcome: Outcome,
        summary: String,
        spent: Option<Spent>,
        extra: SessionExtra,
    ) -> RuntimeBoxFuture<'a, Result<SessionExtra, String>> {
        Box::pin(async move {
            durable
                .write_with((session_id, run_id, outcome, summary, spent, extra), |tx, state| {
                    let session = state.0.clone();
                    let id = state.1.clone();
                    let outcome = state.2;
                    let summary = state.3.clone();
                    let spent = state.4.clone();
                    let extra = state.5.clone();
                    Box::pin(async move {
                        let mut sql_tx = tx.sql_tx().await;
                        if let Some(mut run) = query::run_impl(&mut *sql_tx, &id).await.map_err(DbError::into_durable_error)? {
                            run.ended_at = Some(at);
                            run.outcome = Some(outcome);
                            run.summary = summary;
                            run.spent = spent;
                            query::put_run_impl(&mut *sql_tx, &run).await.map_err(DbError::into_durable_error)?;
                        }
                        query::put_extra_impl(&mut *sql_tx, &session, &extra)
                            .await
                            .map_err(DbError::into_durable_error)?;
                        Ok(extra)
                    })
                })
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn tx_finish_turn<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        commit: FinishTurnCommit,
    ) -> RuntimeBoxFuture<'a, Result<Option<Session>, String>> {
        let service = self.service.clone();
        let now_ms = self.env.now();
        Box::pin(async move {
            let hook_slot = Mutex::new(commit.tx_hook);
            let session_id = commit.session_id;
            let at = commit.at;
            let outcome = commit.outcome;
            let summary = commit.summary;
            let spent = commit.spent;
            let run_id = commit.run_id;
            let next_runs = commit.next_runs;
            let next_phase = commit.next_phase;
            let next_last_run = commit.next_last_run;
            let outbox_payload = commit.outbox_payload;
            let (updated, _) = durable
                .write_with(
                    (
                        service,
                        session_id,
                        summary,
                        spent,
                        run_id,
                        next_runs,
                        next_phase,
                        next_last_run,
                        outbox_payload,
                        &hook_slot,
                    ),
                    |tx, state| {
                        let service = state.0.clone();
                        let session_id = state.1.clone();
                        let summary = state.2.clone();
                        let spent = state.3.clone();
                        let run_id = state.4.clone();
                        let next_runs = state.5;
                        let next_phase = state.6.clone();
                        let next_last_run = state.7.clone();
                        let outbox_payload = state.8.clone();
                        let hook = state.9.lock().take();
                        Box::pin(async move {
                            let db_tx = tx
                                .db_tx()
                                .ok_or_else(|| vibevalley_agent::durable::Error::Invalid("tx_finish_turn requires SQL durable store".into()))?;
                            if let Some(id) = run_id.as_deref() {
                                let mut sql_tx = db_tx.lock().await;
                                if let Some(mut r) = query::run_impl(&mut *sql_tx, id).await.map_err(DbError::into_durable_error)? {
                                    r.ended_at = Some(at);
                                    r.outcome = Some(outcome);
                                    r.summary = summary.clone();
                                    r.spent = spent.clone();
                                    r.fix = next_last_run.fix;
                                    query::put_run_impl(&mut *sql_tx, &r).await.map_err(DbError::into_durable_error)?;
                                    query::clear_run_impl(&mut *sql_tx, &session_id, id)
                                        .await
                                        .map_err(DbError::into_durable_error)?;
                                }
                            }
                            if let Some(hook) = hook {
                                let session_tx = SqlSessionTx {
                                    service: &service,
                                    tx: SessionTxHandle::Durable(db_tx),
                                };
                                let _ = hook.apply(&session_tx, at).await.map_err(vibevalley_agent::durable::Error::Invalid)?;
                            }
                            let mut sql_tx = db_tx.lock().await;
                            let Some(mut stored) = query::find_by_departed_impl(&mut *sql_tx, &session_id, false)
                                .await
                                .map_err(DbError::into_durable_error)?
                            else {
                                return Ok((None, false));
                            };
                            stored.runs = next_runs;
                            stored.phase = next_phase;
                            stored.last_run = Some(next_last_run);
                            if let Some(s) = spent {
                                stored.spent = Some(s);
                            }
                            query::put_impl(&mut *sql_tx, &stored, false).await.map_err(DbError::into_durable_error)?;
                            let event = OutboxEvent::SessionReported(outbox_payload);
                            let payload_json = event
                                .serialize_payload_json()
                                .map_err(|e| vibevalley_agent::durable::Error::Invalid(e.message))?;
                            let outbox_sql = enqueue_outbox_sql(sql_tx.backend(), DEFAULT_OUTBOX_TABLE)
                                .map_err(|e| vibevalley_agent::durable::Error::Invalid(e.to_string()))?;
                            let _outbox_id: i64 = query_scalar_params(
                                &mut *sql_tx,
                                &outbox_sql,
                                &[
                                    SqlVal::Text(event.topic().to_owned()),
                                    SqlVal::Text(payload_json),
                                    SqlVal::Int(now_ms),
                                    SqlVal::Int(now_ms),
                                ],
                            )
                            .await
                            .map_err(DbError::from)
                            .map_err(DbError::into_durable_error)?
                            .ok_or_else(|| vibevalley_agent::durable::Error::Invalid("outbox_item insert returned no row".into()))?;
                            Ok((Some(stored), true))
                        })
                    },
                )
                .await
                .map_err(|e| e.to_string())?;
            Ok(updated)
        })
    }
}
