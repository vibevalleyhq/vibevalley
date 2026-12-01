//! Thin server adapter for [`vibevalley_execution::runtime`].

use std::collections::{BTreeMap, HashMap, HashSet};
use std::path::Path;
use std::sync::Arc;

use parking_lot::Mutex;
use tokio::sync::broadcast;
use vibevalley_core::{LiveSessionOverlay, LiveSessionSnapshot, SliceMask};
use vibevalley_kit::task::TaskGroup;
use vibevalley_oar::Registry;
use vibevalley_protocol::{
    ApiError, LastRun, LiveEvent, Millis, Outcome, Phase, Run, Session, SessionController, SessionEvent, SessionSubagents, SessionTelemetry, SliceKind, Spent,
};

pub use vibevalley_execution::runtime::*;

use crate::context::{Context, OutboxEvent, SliceSubscription};
use crate::repo::Repo;
use crate::service::DbError;
use crate::service::session::{SessionConfig, SessionExtra, SessionService};
use crate::storage::Storage;

pub struct ServerRepoResolver(pub Arc<Repo>);

impl WorkspaceRepoResolver for ServerRepoResolver {
    fn root(&self) -> &Path {
        self.0.root()
    }

    fn origin_url_async<'a>(&'a self, name: &'a str) -> RuntimeBoxFuture<'a, Option<String>> {
        Box::pin(self.0.origin_url_async(name))
    }

    fn house_rules_async<'a>(&'a self) -> RuntimeBoxFuture<'a, String> {
        Box::pin(self.0.house_rules_async())
    }

    fn infer_name_for_dir_async<'a>(&'a self, dir: &'a Path) -> RuntimeBoxFuture<'a, Option<String>> {
        Box::pin(self.0.infer_name_for_dir_async(dir))
    }

    fn exists_async<'a>(&'a self, name: &'a str) -> RuntimeBoxFuture<'a, bool> {
        Box::pin(async move { self.0.find_async(name).await.is_some() })
    }
}

pub fn repo_resolver(repo: Arc<Repo>) -> Arc<dyn WorkspaceRepoResolver> {
    Arc::new(ServerRepoResolver(repo))
}

struct ServerSessionsSliceSubscription(SliceSubscription);

impl SessionsSliceSubscription for ServerSessionsSliceSubscription {
    fn changed<'a>(&'a mut self) -> RuntimeBoxFuture<'a, bool> {
        Box::pin(self.0.changed())
    }
}

pub struct ServerRuntimeHost {
    pub ctx: Arc<Context>,
    pub storage: Option<Arc<Storage>>,
}

impl ServerRuntimeHost {
    pub fn new(ctx: Arc<Context>, storage: Option<Arc<Storage>>) -> Self {
        Self { ctx, storage }
    }
}

async fn interrupt_on_reopen(
    session_svc: &SessionService,
    tx: &mut vibevalley_agent::durable::Tx<'_>,
    session: &Session,
    extra: Option<&SessionExtra>,
    drafting: bool,
    at: Millis,
    summary: &str,
) -> vibevalley_agent::durable::Result<Option<(String, bool)>> {
    let Some(mut extra) = extra.cloned() else { return Ok(None) };
    let Some(id) = extra.run.take() else { return Ok(None) };
    let mut needs_reconciliation = false;
    if let Some(mut run) = session_svc.run_in_tx(tx.transaction(), &id).await.map_err(DbError::into_durable_error)? {
        if run.outcome.is_none() {
            run.ended_at = Some(at);
            run.outcome = Some(Outcome::Interrupted);
            run.summary = summary.into();
            if !drafting && session.controller == SessionController::IssueBoard && session.runtime != vibevalley_agent::runtime::ID {
                run.needs_reconciliation = true;
            }
            session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
        }
        needs_reconciliation = run.needs_reconciliation;
    }
    session_svc
        .put_extra_in_tx(tx.transaction(), &session.id, &extra)
        .await
        .map_err(DbError::into_durable_error)?;
    Ok(Some((id, needs_reconciliation)))
}

impl RuntimeHost for ServerRuntimeHost {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn spawn(&self, name: &'static str, fut: RuntimeBoxFuture<'static, ()>) -> tokio::task::JoinHandle<()> {
        self.ctx.spawn(name, fut)
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn live_session(&self, id: &str) -> Option<LiveSessionSnapshot> {
        self.ctx.live.session(id)
    }

    fn live_session_phase(&self, id: &str) -> Option<Phase> {
        self.ctx.live.session_phase(id)
    }

    fn live_session_overlay(&self, id: &str) -> Option<LiveSessionOverlay> {
        self.ctx.live.session_overlay(id)
    }

    fn live_core_session_overlays(&self) -> BTreeMap<String, LiveSessionOverlay> {
        self.ctx.live.core_session_overlays()
    }

    fn live_set_session(&self, id: String, snap: LiveSessionSnapshot) {
        self.ctx.live.set_session(id, snap);
    }

    fn live_remove_session(&self, id: &str) {
        self.ctx.live.remove_session(id);
    }

    fn live_update_session(&self, id: &str, f: Box<dyn FnOnce(&mut LiveSessionSnapshot) + Send>) {
        self.ctx.live.update_session(id, f);
    }

    fn live_publish_session_event(&self, at: Millis, id: String, event: SessionEvent) {
        self.ctx.live.publish_session_event(at, id, event);
    }

    fn live_subscribe(&self) -> broadcast::Receiver<LiveEvent> {
        self.ctx.live.subscribe_live()
    }

    fn subscribe_sessions_slice(&self) -> Box<dyn SessionsSliceSubscription> {
        Box::new(ServerSessionsSliceSubscription(self.ctx.feed.subscribe(SliceKind::Sessions)))
    }

    fn keep_tool_image_async<'a>(
        &'a self,
        bytes: Vec<u8>,
        filename: String,
        media_type: String,
    ) -> RuntimeBoxFuture<'a, Option<std::result::Result<String, String>>> {
        Box::pin(async move {
            let storage = self.storage.as_ref()?;
            Some(storage.keep_async(bytes, filename, media_type).await.map(|att| att.id).map_err(|e| e.message))
        })
    }

    fn attachment_file_async<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Option<std::result::Result<(String, String), ApiError>>> {
        Box::pin(async move {
            let storage = self.storage.as_ref()?;
            Some(storage.file_async(id).await.map(|f| (f.path, f.r#type)))
        })
    }

    fn next_seq<'a>(&'a self, name: &'a str, min_value: i64) -> RuntimeBoxFuture<'a, std::result::Result<i64, String>> {
        Box::pin(async move { self.ctx.service.next_seq(name, min_value).await.map_err(|e| e.to_string()) })
    }

    fn durable_store<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<Arc<vibevalley_agent::durable::Store>, String>> {
        Box::pin(async move { self.ctx.service.durable().await.map(Arc::new).map_err(|e| e.to_string()) })
    }

    fn outbox_enqueue_session_remember<'a>(
        &'a self,
        agent: String,
        text: String,
        repo: Option<String>,
    ) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move {
            self.ctx
                .outbox
                .enqueue_event(&OutboxEvent::SessionRemember { agent, text, repo })
                .await
                .map(|_| ())
                .map_err(|e| e.message)
        })
    }

    fn outbox_wake(&self) {
        self.ctx.outbox.wake();
    }

    fn issue_id_for_session<'a>(&'a self, session_id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<String>, String>> {
        Box::pin(async move {
            self.ctx
                .service
                .issue_for_session(session_id)
                .await
                .map(|opt| opt.map(|i| i.id))
                .map_err(|e| e.to_string())
        })
    }

    fn session_issue_bootstrap<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<(HashMap<String, String>, HashSet<String>), String>> {
        Box::pin(async move { self.ctx.service.session_issue_bootstrap().await.map_err(|e| e.to_string()) })
    }

    fn session_get<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<Session>, String>> {
        Box::pin(async move { self.ctx.service.session.get(id).await.map_err(|e| e.to_string()) })
    }

    fn session_past<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<Session>, String>> {
        Box::pin(async move { self.ctx.service.session.past(id).await.map_err(|e| e.to_string()) })
    }

    fn session_all<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<Vec<Session>, String>> {
        Box::pin(async move { self.ctx.service.session.all().await.map_err(|e| e.to_string()) })
    }

    fn session_telemetry_for_session<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<SessionTelemetry>, String>> {
        Box::pin(async move { self.ctx.service.session.telemetry_for_session(id).await.map_err(|e| e.to_string()) })
    }

    fn session_telemetry_by_session<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<HashMap<String, SessionTelemetry>, String>> {
        Box::pin(async move { self.ctx.service.session.telemetry_by_session().await.map_err(|e| e.to_string()) })
    }

    fn session_extras<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<HashMap<String, SessionExtra>, String>> {
        Box::pin(async move { self.ctx.service.session.extras().await.map_err(|e| e.to_string()) })
    }

    fn session_put_extra<'a>(&'a self, id: &'a str, extra: &'a SessionExtra) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move { self.ctx.service.session.put_extra(id, extra).await.map_err(|e| e.to_string()) })
    }

    fn session_remove_extra<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move { self.ctx.service.session.remove_extra(id).await.map_err(|e| e.to_string()) })
    }

    fn session_helper_mode<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<String>, String>> {
        Box::pin(async move { self.ctx.service.session.helper_mode(id).await.map_err(|e| e.to_string()) })
    }

    fn session_helper_modes<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<HashMap<String, String>, String>> {
        Box::pin(async move { self.ctx.service.session.helper_modes().await.map_err(|e| e.to_string()) })
    }

    fn session_config<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<SessionConfig>, String>> {
        Box::pin(async move { self.ctx.service.session.config(id).await.map_err(|e| e.to_string()) })
    }

    fn session_put_config<'a>(&'a self, id: &'a str, cfg: &'a SessionConfig) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move { self.ctx.service.session.put_config(id, cfg).await.map_err(|e| e.to_string()) })
    }

    fn session_configs<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<HashMap<String, SessionConfig>, String>> {
        Box::pin(async move { self.ctx.service.session.configs().await.map_err(|e| e.to_string()) })
    }

    fn session_run<'a>(&'a self, run_id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<Run>, String>> {
        Box::pin(async move { self.ctx.service.session.run(run_id).await.map_err(|e| e.to_string()) })
    }

    fn session_run_set_pgid<'a>(&'a self, run_id: &'a str, pgid: Option<u32>) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move { self.ctx.service.session.set_run_pgid(run_id, pgid).await.map_err(|e| e.to_string()) })
    }

    fn session_run_active_pgids<'a>(&'a self) -> RuntimeBoxFuture<'a, std::result::Result<Vec<(String, u32)>, String>> {
        Box::pin(async move { self.ctx.service.session.active_run_pgids().await.map_err(|e| e.to_string()) })
    }

    fn session_list_events_tail<'a>(
        &'a self,
        id: &'a str,
        run_id: &'a str,
        limit: i64,
    ) -> RuntimeBoxFuture<'a, std::result::Result<Vec<SessionEvent>, String>> {
        Box::pin(async move { self.ctx.service.session.list_events_tail(id, run_id, limit).await.map_err(|e| e.to_string()) })
    }

    fn session_list_events_after<'a>(
        &'a self,
        id: &'a str,
        run_id: &'a str,
        after_seq: i64,
        limit: i64,
    ) -> RuntimeBoxFuture<'a, std::result::Result<Vec<SessionEvent>, String>> {
        Box::pin(async move {
            self.ctx
                .service
                .session
                .list_events_after(id, run_id, after_seq, limit)
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn session_list_events_before<'a>(
        &'a self,
        id: &'a str,
        run_id: &'a str,
        before_seq: i64,
        limit: i64,
    ) -> RuntimeBoxFuture<'a, std::result::Result<Vec<SessionEvent>, String>> {
        Box::pin(async move {
            self.ctx
                .service
                .session
                .list_events_before(id, run_id, before_seq, limit)
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn session_max_event_seq<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Option<i64>, String>> {
        Box::pin(async move { self.ctx.service.session.max_event_seq(id).await.map(Some).map_err(|e| e.to_string()) })
    }

    fn session_upsert_events_batch<'a>(&'a self, writes: &'a [(String, SessionEvent)]) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        let mut grouped: Vec<(String, Vec<SessionEvent>)> = Vec::new();
        for (id, ev) in writes {
            if let Some(last) = grouped.last_mut().filter(|(gid, _)| gid == id) {
                last.1.push(ev.clone());
            } else {
                grouped.push((id.clone(), vec![ev.clone()]));
            }
        }
        Box::pin(async move { self.ctx.service.session.upsert_events_batch(&grouped).await.map_err(|e| e.to_string()) })
    }

    fn session_delete_events<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move { self.ctx.service.session.delete_events(id).await.map_err(|e| e.to_string()) })
    }

    fn session_enqueue_mailbox<'a>(
        &'a self,
        session_id: &'a str,
        idempotency_key: &'a str,
        source: MailboxSource,
        source_message_id: Option<&'a str>,
        payload_json: &'a str,
        now: i64,
    ) -> RuntimeBoxFuture<'a, std::result::Result<MailboxEntry, String>> {
        Box::pin(async move {
            self.ctx
                .service
                .session
                .enqueue_mailbox(session_id, idempotency_key, source, source_message_id, payload_json, now)
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn session_withdraw_mailbox<'a>(&'a self, idempotency_key: &'a str, now: i64) -> RuntimeBoxFuture<'a, std::result::Result<bool, String>> {
        Box::pin(async move { self.ctx.service.session.withdraw_mailbox(idempotency_key, now).await.map_err(|e| e.to_string()) })
    }

    fn session_withdraw_mailbox_by_message<'a>(&'a self, message_id: &'a str, now: i64) -> RuntimeBoxFuture<'a, std::result::Result<u64, String>> {
        Box::pin(async move {
            self.ctx
                .service
                .session
                .withdraw_mailbox_by_message(message_id, now)
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn session_claim_next_mailbox<'a>(&'a self, session_id: &'a str, now: i64) -> RuntimeBoxFuture<'a, std::result::Result<Option<MailboxEntry>, String>> {
        Box::pin(async move { self.ctx.service.session.claim_next_mailbox(session_id, now).await.map_err(|e| e.to_string()) })
    }

    fn session_claim_mailbox_by_key<'a>(&'a self, idempotency_key: &'a str, now: i64) -> RuntimeBoxFuture<'a, std::result::Result<bool, String>> {
        Box::pin(async move {
            self.ctx
                .service
                .session
                .claim_mailbox_by_key(idempotency_key, now)
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn session_settle_mailbox<'a>(&'a self, id: i64, ok: bool, result: Option<&'a str>, now: i64) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move { self.ctx.service.session.settle_mailbox(id, ok, result, now).await.map_err(|e| e.to_string()) })
    }

    fn session_list_mailbox<'a>(&'a self, session_id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<Vec<MailboxEntry>, String>> {
        Box::pin(async move { self.ctx.service.session.list_mailbox(session_id).await.map_err(|e| e.to_string()) })
    }

    fn session_drain_passive_context<'a>(&'a self, session_id: &'a str, now: i64) -> RuntimeBoxFuture<'a, std::result::Result<Vec<MailboxEntry>, String>> {
        Box::pin(async move { self.ctx.service.session.drain_passive_context(session_id, now).await.map_err(|e| e.to_string()) })
    }

    fn session_has_pending_issue_comments<'a>(&'a self, session_id: &'a str) -> RuntimeBoxFuture<'a, std::result::Result<bool, String>> {
        Box::pin(async move { self.ctx.service.session.has_pending_issue_comments(session_id).await.map_err(|e| e.to_string()) })
    }

    fn session_claim_pending_issue_comments<'a>(
        &'a self,
        session_id: &'a str,
        now: i64,
    ) -> RuntimeBoxFuture<'a, std::result::Result<Vec<MailboxEntry>, String>> {
        Box::pin(async move {
            self.ctx
                .service
                .session
                .claim_pending_issue_comments(session_id, now)
                .await
                .map_err(|e| e.to_string())
        })
    }

    fn session_requeue_claimed_mailboxes<'a>(&'a self, ids: &'a [i64], now: i64) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move { self.ctx.service.session.requeue_claimed_mailboxes(ids, now).await.map_err(|e| e.to_string()) })
    }

    fn reopen_interrupt_session<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        mut session: Session,
        drafting: bool,
        at: Millis,
        summary: &'a str,
    ) -> RuntimeBoxFuture<'a, std::result::Result<Option<String>, String>> {
        Box::pin(async move {
            if let Some(children) = &mut session.subagents {
                children.disconnected_at.get_or_insert(at);
            }
            session.phase = Phase::resting();
            session.runs += 1;
            let session_svc = self.ctx.service.session.clone();
            let (_, run) = durable
                .write_with_async((session_svc, session, drafting, at, summary), |tx, state| {
                    let session_svc = state.0.clone();
                    let mut session = state.1.clone();
                    let drafting = state.2;
                    let at = state.3;
                    let summary = state.4;
                    Box::pin(async move {
                        let extras = session_svc.extras_in_tx(tx.transaction()).await.map_err(DbError::into_durable_error)?;
                        let recovery = interrupt_on_reopen(&session_svc, tx, &session, extras.get(&session.id), drafting, at, summary).await?;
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
                            session_svc
                                .put_subagents_in_tx(tx.transaction(), children)
                                .await
                                .map_err(DbError::into_durable_error)?;
                        }
                        session_svc
                            .put_in_tx(tx.transaction(), &session, false)
                            .await
                            .map_err(DbError::into_durable_error)?;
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
    ) -> RuntimeBoxFuture<'a, std::result::Result<SliceMask, String>> {
        let service = self.ctx.service.clone();
        Box::pin(async move {
            let sid = session.id.clone();
            let service_tx = service.clone();
            let (_, dirty) = service
                .write_dirty_with(
                    |e: DbError| e.to_string(),
                    move |tx| {
                        let service = service_tx.clone();
                        Box::pin(async move {
                            service.session.put_in_tx(tx, &session, false).await.map_err(|e| e.to_string())?;
                            service.session.put_extra_in_tx(tx, &sid, &extra).await.map_err(|e| e.to_string())?;
                            if let Some(tag) = helper_tag {
                                service.session.put_helper_mode_in_tx(tx, &sid, Some(&tag)).await.map_err(|e| e.to_string())?;
                            }
                            if let Some(iid) = link_readonly_issue_id {
                                crate::service::EntityLinkService::set_helper_session_in_tx(tx, &iid, &sid, at)
                                    .await
                                    .map_err(|e| e.to_string())?;
                            }
                            let mut dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
                            if let Some(hook) = tx_hook {
                                dirty |= hook.apply(tx, at).await?;
                            }
                            Ok::<_, String>(((), dirty))
                        })
                    },
                )
                .await?;
            Ok(dirty)
        })
    }

    fn tx_live_turn<'a>(
        &'a self,
        session: Session,
        at: Millis,
        on_live_turn: Option<Box<dyn AtomicTxHook>>,
    ) -> RuntimeBoxFuture<'a, std::result::Result<SliceMask, String>> {
        let service = self.ctx.service.clone();
        Box::pin(async move {
            let service_tx = service.clone();
            let (_, dirty) = service
                .write_dirty_with(
                    |e: DbError| e.to_string(),
                    move |tx| {
                        let service = service_tx.clone();
                        Box::pin(async move {
                            service.session.put_in_tx(tx, &session, false).await.map_err(|e| e.to_string())?;
                            let mut dirty = SliceMask::SESSIONS;
                            if let Some(hook) = on_live_turn {
                                dirty |= hook.apply(tx, at).await?;
                            }
                            Ok::<_, String>(((), dirty))
                        })
                    },
                )
                .await?;
            Ok(dirty)
        })
    }

    fn tx_put_session<'a>(&'a self, session: Session, dirty: SliceMask) -> RuntimeBoxFuture<'a, std::result::Result<SliceMask, String>> {
        let service = self.ctx.service.clone();
        Box::pin(async move {
            let service_tx = service.clone();
            let (_, written) = service
                .write_dirty_with(
                    |e: DbError| e.to_string(),
                    move |tx| {
                        let service = service_tx.clone();
                        Box::pin(async move {
                            service.session.put_in_tx(tx, &session, false).await.map_err(|e| e.to_string())?;
                            Ok::<_, String>(((), dirty))
                        })
                    },
                )
                .await?;
            Ok(written)
        })
    }

    fn tx_dismiss_session<'a>(&'a self, session: Session, dirty: SliceMask) -> RuntimeBoxFuture<'a, std::result::Result<SliceMask, String>> {
        let service = self.ctx.service.clone();
        Box::pin(async move {
            let service_tx = service.clone();
            let (_, written) = service
                .write_dirty_with(
                    |e: DbError| e.to_string(),
                    move |tx| {
                        let service = service_tx.clone();
                        Box::pin(async move {
                            service.session.put_in_tx(tx, &session, true).await.map_err(|e| e.to_string())?;
                            service.session.remove_extra_in_tx(tx, &session.id).await.map_err(|e| e.to_string())?;
                            Ok::<_, String>(((), dirty))
                        })
                    },
                )
                .await?;
            Ok(written)
        })
    }

    fn tx_persist_phase_change<'a>(
        &'a self,
        id: String,
        phase: Phase,
        brief: Option<String>,
        spent: Option<Spent>,
        dirty: SliceMask,
    ) -> RuntimeBoxFuture<'a, std::result::Result<(Option<Session>, SliceMask), String>> {
        let service = self.ctx.service.clone();
        Box::pin(async move {
            let service_tx = service.clone();
            service
                .write_dirty_with(
                    |e: DbError| e.to_string(),
                    move |tx| {
                        let service = service_tx.clone();
                        Box::pin(async move {
                            let Some(mut session) = service.session.get_in_tx(tx, &id).await.map_err(|e| e.to_string())? else {
                                return Ok::<_, String>((None, SliceMask::NONE));
                            };
                            session.phase = phase;
                            if let Some(b) = brief {
                                session.brief = b;
                            }
                            if let Some(s) = spent {
                                session.spent = Some(s);
                            }
                            service.session.put_in_tx(tx, &session, false).await.map_err(|e| e.to_string())?;
                            Ok::<_, String>((Some(session), dirty))
                        })
                    },
                )
                .await
        })
    }

    fn tx_observe_subagents<'a>(
        &'a self,
        durable: &'a vibevalley_agent::durable::Store,
        session_id: String,
        run: String,
        root: String,
        summary: SessionSubagents,
    ) -> RuntimeBoxFuture<'a, std::result::Result<bool, String>> {
        let session_svc = self.ctx.service.session.clone();
        Box::pin(async move {
            durable
                .write_with_async((session_svc, session_id, run, root, summary), |tx, state| {
                    let session_svc = state.0.clone();
                    let session_id = state.1.clone();
                    let run = state.2.clone();
                    let root = state.3.clone();
                    let summary = state.4.clone();
                    Box::pin(async move {
                        let active = session_svc
                            .active_run_in_tx(tx.transaction(), &session_id, &run, &root)
                            .await
                            .map_err(DbError::into_durable_error)?;
                        if active {
                            session_svc
                                .put_subagents_in_tx(tx.transaction(), &summary)
                                .await
                                .map_err(DbError::into_durable_error)?;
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
    ) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        let session_svc = self.ctx.service.session.clone();
        Box::pin(async move {
            durable
                .write_with_async((session_svc, summary), |tx, state| {
                    let session_svc = state.0.clone();
                    let summary = state.1.clone();
                    Box::pin(async move {
                        session_svc
                            .put_subagents_in_tx(tx.transaction(), &summary)
                            .await
                            .map_err(DbError::into_durable_error)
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
    ) -> RuntimeBoxFuture<'a, std::result::Result<(), String>> {
        let session_svc = self.ctx.service.session.clone();
        Box::pin(async move {
            durable
                .write_with_async((session_svc, run_id, message_ids), |tx, state| {
                    let session_svc = state.0.clone();
                    let id = state.1.clone();
                    let message_ids = state.2.clone();
                    Box::pin(async move {
                        if let Some(mut run) = session_svc.run_in_tx(tx.transaction(), &id).await.map_err(DbError::into_durable_error)? {
                            let mut changed = false;
                            for mid in message_ids {
                                if !mid.is_empty() && !run.heard.contains(&mid) {
                                    run.heard.push(mid);
                                    changed = true;
                                }
                            }
                            if changed {
                                session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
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
    ) -> RuntimeBoxFuture<'a, std::result::Result<SessionExtra, String>> {
        let session_svc = self.ctx.service.session.clone();
        Box::pin(async move {
            durable
                .write_with_async((session_svc, session_id, run, extra), |tx, state| {
                    let session_svc = state.0.clone();
                    let session = state.1.clone();
                    let run = state.2.clone();
                    let extra = state.3.clone();
                    Box::pin(async move {
                        session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
                        session_svc
                            .put_extra_in_tx(tx.transaction(), &session, &extra)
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
    ) -> RuntimeBoxFuture<'a, std::result::Result<SessionExtra, String>> {
        let session_svc = self.ctx.service.session.clone();
        Box::pin(async move {
            durable
                .write_with_async((session_svc, session_id, run_id, outcome, summary, spent, extra), |tx, state| {
                    let session_svc = state.0.clone();
                    let session = state.1.clone();
                    let id = state.2.clone();
                    let outcome = state.3;
                    let summary = state.4.clone();
                    let spent = state.5.clone();
                    let extra = state.6.clone();
                    Box::pin(async move {
                        if let Some(mut run) = session_svc.run_in_tx(tx.transaction(), &id).await.map_err(DbError::into_durable_error)? {
                            run.ended_at = Some(at);
                            run.outcome = Some(outcome);
                            run.summary = summary;
                            run.spent = spent;
                            session_svc.put_run_in_tx(tx.transaction(), &run).await.map_err(DbError::into_durable_error)?;
                        }
                        session_svc
                            .put_extra_in_tx(tx.transaction(), &session, &extra)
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
    ) -> RuntimeBoxFuture<'a, std::result::Result<Option<Session>, String>> {
        let ctx = self.ctx.clone();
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
                .write_with_async(
                    (
                        ctx,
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
                        let ctx = state.0.clone();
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
                            let db_tx = tx.transaction();
                            if let Some(id) = run_id.as_deref()
                                && let Some(mut r) = ctx.service.session.run_in_tx(db_tx, id).await.map_err(DbError::into_durable_error)?
                            {
                                r.ended_at = Some(at);
                                r.outcome = Some(outcome);
                                r.summary = summary.clone();
                                r.spent = spent.clone();
                                r.fix = next_last_run.fix;
                                ctx.service.session.put_run_in_tx(db_tx, &r).await.map_err(DbError::into_durable_error)?;
                                ctx.service
                                    .session
                                    .clear_run_in_tx(db_tx, &session_id, id)
                                    .await
                                    .map_err(DbError::into_durable_error)?;
                            }
                            let db_tx = tx.transaction();
                            if let Some(hook) = hook {
                                let _ = hook.apply(db_tx, at).await.map_err(vibevalley_agent::durable::Error::Invalid)?;
                            }
                            let Some(mut stored) = ctx.service.session.get_in_tx(db_tx, &session_id).await.map_err(DbError::into_durable_error)? else {
                                return Ok((None, false));
                            };
                            stored.runs = next_runs;
                            stored.phase = next_phase;
                            stored.last_run = Some(next_last_run);
                            if let Some(s) = spent {
                                stored.spent = Some(s);
                            }
                            ctx.service
                                .session
                                .put_in_tx(db_tx, &stored, false)
                                .await
                                .map_err(DbError::into_durable_error)?;
                            let _ = ctx
                                .outbox
                                .enqueue_event_in_tx(db_tx, &OutboxEvent::SessionReported(outbox_payload))
                                .await
                                .map_err(|e| vibevalley_agent::durable::Error::Invalid(e.message))?;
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

pub fn runtime_host(ctx: Arc<Context>, storage: Option<Arc<Storage>>) -> Arc<dyn RuntimeHost> {
    Arc::new(ServerRuntimeHost::new(ctx, storage))
}

pub async fn open_runtime_async(
    ctx: Arc<Context>,
    storage: Option<Arc<Storage>>,
    drivers: Arc<dyn SessionDriver>,
    config: RuntimeConfig,
) -> Result<(Arc<Runtime>, Opened)> {
    Runtime::open_async(runtime_host(ctx, storage), drivers, config).await
}

pub async fn open_runtime_with_paused_async(
    ctx: Arc<Context>,
    storage: Option<Arc<Storage>>,
    drivers: Arc<dyn SessionDriver>,
    config: RuntimeConfig,
    paused_issues: &HashSet<String>,
) -> Result<(Arc<Runtime>, Opened)> {
    Runtime::open_with_paused_async(runtime_host(ctx, storage), drivers, config, paused_issues).await
}

pub async fn open_runtime_with_registry_async(
    ctx: Arc<Context>,
    storage: Option<Arc<Storage>>,
    registry: Arc<Registry>,
    config: RuntimeConfig,
) -> Result<(Arc<Runtime>, Opened)> {
    Runtime::open_with_registry_async(runtime_host(ctx, storage), registry, config).await
}

#[cfg(test)]
#[path = "runtime_tests.rs"]
mod tests;
