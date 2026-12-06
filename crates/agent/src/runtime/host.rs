use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::Arc;

use tokio::sync::broadcast;
use v_core::task::TaskGroup;
use vibevalley_core::{LiveSessionOverlay, LiveSessionSnapshot, OutboxSessionReported, SliceMask};
use vibevalley_protocol::{ApiError, Issue, LastRun, LiveEvent, Millis, Outcome, Phase, Run, Session, SessionEvent, SessionSubagents, SessionTelemetry, Spent};

use crate::store_types::{MailboxEntry, MailboxSource, SessionConfig, SessionExtra};

pub use v_core::rt::BoxFuture as RuntimeBoxFuture;
pub type SessionIssueBootstrap = (HashMap<String, String>, HashSet<String>);

/// Subscription handle for watching `sessions` slice updates.
pub trait SessionsSliceSubscription: Send {
    fn changed<'a>(&'a mut self) -> RuntimeBoxFuture<'a, bool>;
}

/// Typed transactional port exposed to [`AtomicTxHook`] inside a [`RuntimeHost`] DB transaction.
pub trait SessionTx: Send + Sync {
    fn get_issue<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<Issue>, String>>;
    fn put_issue<'a>(&'a self, issue: &'a Issue) -> RuntimeBoxFuture<'a, Result<(), String>>;
}

/// Optional caller-supplied write hook executed atomically inside a
/// [`super::session::SessionEngine`] DB transaction (e.g., `issue::Board` folding an
/// `IssueChange` in the same commit as a session phase transition).
pub trait AtomicTxHook: Send {
    fn apply<'a>(self: Box<Self>, tx: &'a dyn SessionTx, at: Millis) -> RuntimeBoxFuture<'a, std::result::Result<SliceMask, String>>;
}

/// Parameters for atomically committing a finished session turn and enqueuing `SessionReported`.
pub struct FinishTurnCommit {
    pub session_id: String,
    pub at: Millis,
    pub outcome: Outcome,
    pub summary: String,
    pub spent: Option<Spent>,
    pub run_id: Option<String>,
    pub next_runs: i64,
    pub next_phase: Phase,
    pub next_last_run: LastRun,
    pub outbox_payload: OutboxSessionReported,
    pub tx_hook: Option<Box<dyn AtomicTxHook>>,
}

/// Narrow host port decoupling `vibevalley-execution::runtime` from `Context`, `Service`, and `Storage`.
pub trait RuntimeHost: Send + Sync + 'static {
    // ── Context & task primitives ──
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn spawn(&self, name: &'static str, fut: RuntimeBoxFuture<'static, ()>) -> tokio::task::JoinHandle<()>;
    fn mark_dirty(&self, mask: SliceMask);

    // ── Live state & subscriptions ──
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

    // ── Storage & attachments ──
    fn keep_tool_image<'a>(&'a self, bytes: Vec<u8>, filename: String, media_type: String) -> RuntimeBoxFuture<'a, Option<Result<String, String>>>;
    fn attachment_file<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Option<Result<(String, String), ApiError>>>;

    // ── Sequences, durable store & issue lookup ──
    fn next_seq<'a>(&'a self, name: &'a str, min_value: i64) -> RuntimeBoxFuture<'a, Result<i64, String>>;
    fn durable_store<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<Arc<v_agent::durable::Store>, String>>;
    fn outbox_enqueue_session_remember<'a>(&'a self, agent: String, text: String, repo: Option<String>) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn outbox_wake(&self);
    fn issue_id_for_session<'a>(&'a self, session_id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<String>, String>>;
    fn session_issue_bootstrap<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<SessionIssueBootstrap, String>>;

    // ── Session reads & simple writes ──
    fn session_get<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<Session>, String>>;
    fn session_past<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<Session>, String>>;
    fn session_all<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<Vec<Session>, String>>;
    fn session_telemetry_for_session<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<SessionTelemetry>, String>>;
    fn session_telemetry_by_session<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<HashMap<String, SessionTelemetry>, String>>;
    fn session_extras<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<HashMap<String, SessionExtra>, String>>;
    fn session_put_extra<'a>(&'a self, id: &'a str, extra: &'a SessionExtra) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn session_remove_extra<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn session_helper_mode<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<String>, String>>;
    fn session_helper_modes<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<HashMap<String, String>, String>>;
    fn session_config<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<SessionConfig>, String>>;
    fn session_put_config<'a>(&'a self, id: &'a str, cfg: &'a SessionConfig) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn session_configs<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<HashMap<String, SessionConfig>, String>>;
    fn session_run<'a>(&'a self, run_id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<Run>, String>>;
    fn session_run_set_pgid<'a>(&'a self, run_id: &'a str, pgid: Option<u32>) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn session_run_active_pgids<'a>(&'a self) -> RuntimeBoxFuture<'a, Result<Vec<(String, u32)>, String>>;

    // ── Session events (Trajectory) ──
    fn session_list_events_tail<'a>(&'a self, id: &'a str, run_id: &'a str, limit: i64) -> RuntimeBoxFuture<'a, Result<Vec<SessionEvent>, String>>;
    fn session_list_events_after<'a>(
        &'a self,
        id: &'a str,
        run_id: &'a str,
        after_seq: i64,
        limit: i64,
    ) -> RuntimeBoxFuture<'a, Result<Vec<SessionEvent>, String>>;
    fn session_list_events_before<'a>(
        &'a self,
        id: &'a str,
        run_id: &'a str,
        before_seq: i64,
        limit: i64,
    ) -> RuntimeBoxFuture<'a, Result<Vec<SessionEvent>, String>>;
    fn session_list_events_recent_runs<'a>(
        &'a self,
        id: &'a str,
        before_seq: Option<i64>,
        recent_runs: i64,
        max_events: i64,
    ) -> RuntimeBoxFuture<'a, Result<(Vec<SessionEvent>, bool), String>>;
    fn session_max_event_seq<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<Option<i64>, String>>;
    fn session_upsert_events_batch<'a>(&'a self, writes: &'a [(String, SessionEvent)]) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn session_delete_events<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Result<(), String>>;

    // ── Session mailbox ──
    fn session_enqueue_mailbox<'a>(
        &'a self,
        session_id: &'a str,
        idempotency_key: &'a str,
        source: MailboxSource,
        source_message_id: Option<&'a str>,
        payload_json: &'a str,
        now: i64,
    ) -> RuntimeBoxFuture<'a, Result<MailboxEntry, String>>;
    fn session_withdraw_mailbox<'a>(&'a self, idempotency_key: &'a str, now: i64) -> RuntimeBoxFuture<'a, Result<bool, String>>;
    fn session_withdraw_mailbox_by_message<'a>(&'a self, message_id: &'a str, now: i64) -> RuntimeBoxFuture<'a, Result<u64, String>>;
    fn session_claim_next_mailbox<'a>(&'a self, session_id: &'a str, now: i64) -> RuntimeBoxFuture<'a, Result<Option<MailboxEntry>, String>>;
    fn session_claim_mailbox_by_key<'a>(&'a self, idempotency_key: &'a str, now: i64) -> RuntimeBoxFuture<'a, Result<bool, String>>;
    fn session_settle_mailbox<'a>(&'a self, id: i64, ok: bool, result: Option<&'a str>, now: i64) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn session_list_mailbox<'a>(&'a self, session_id: &'a str) -> RuntimeBoxFuture<'a, Result<Vec<MailboxEntry>, String>>;
    fn session_drain_passive_context<'a>(&'a self, session_id: &'a str, now: i64) -> RuntimeBoxFuture<'a, Result<Vec<MailboxEntry>, String>>;
    fn session_has_pending_issue_comments<'a>(&'a self, session_id: &'a str) -> RuntimeBoxFuture<'a, Result<bool, String>>;
    fn session_claim_pending_issue_comments<'a>(&'a self, session_id: &'a str, now: i64) -> RuntimeBoxFuture<'a, Result<Vec<MailboxEntry>, String>>;
    fn session_requeue_claimed_mailboxes<'a>(&'a self, ids: &'a [i64], now: i64) -> RuntimeBoxFuture<'a, Result<(), String>>;

    // ── Atomic transactions ──
    fn reopen_interrupt_session<'a>(
        &'a self,
        durable: &'a v_agent::durable::Store,
        session: Session,
        drafting: bool,
        at: Millis,
        summary: &'a str,
    ) -> RuntimeBoxFuture<'a, Result<Option<String>, String>>;
    fn tx_go_live<'a>(
        &'a self,
        session: Session,
        extra: SessionExtra,
        helper_tag: Option<String>,
        link_readonly_issue_id: Option<String>,
        at: Millis,
        tx_hook: Option<Box<dyn AtomicTxHook>>,
    ) -> RuntimeBoxFuture<'a, Result<SliceMask, String>>;
    fn tx_live_turn<'a>(&'a self, session: Session, at: Millis, on_live_turn: Option<Box<dyn AtomicTxHook>>)
    -> RuntimeBoxFuture<'a, Result<SliceMask, String>>;
    fn tx_put_session<'a>(&'a self, session: Session, dirty: SliceMask) -> RuntimeBoxFuture<'a, Result<SliceMask, String>>;
    fn tx_dismiss_session<'a>(&'a self, session: Session, dirty: SliceMask) -> RuntimeBoxFuture<'a, Result<SliceMask, String>>;
    fn tx_persist_phase_change<'a>(
        &'a self,
        id: String,
        phase: Phase,
        brief: Option<String>,
        spent: Option<Spent>,
        dirty: SliceMask,
    ) -> RuntimeBoxFuture<'a, Result<(Option<Session>, SliceMask), String>>;
    fn tx_observe_subagents<'a>(
        &'a self,
        durable: &'a v_agent::durable::Store,
        session_id: String,
        run: String,
        root: String,
        summary: SessionSubagents,
    ) -> RuntimeBoxFuture<'a, Result<bool, String>>;
    fn tx_reconcile_subagents<'a>(&'a self, durable: &'a v_agent::durable::Store, summary: SessionSubagents) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn tx_append_run_heard<'a>(
        &'a self,
        durable: &'a v_agent::durable::Store,
        run_id: String,
        message_ids: Vec<String>,
    ) -> RuntimeBoxFuture<'a, Result<(), String>>;
    fn tx_begin_run<'a>(
        &'a self,
        durable: &'a v_agent::durable::Store,
        session_id: String,
        run: Run,
        extra: SessionExtra,
    ) -> RuntimeBoxFuture<'a, Result<SessionExtra, String>>;
    #[allow(clippy::too_many_arguments)]
    fn tx_end_run<'a>(
        &'a self,
        durable: &'a v_agent::durable::Store,
        session_id: String,
        run_id: String,
        at: Millis,
        outcome: Outcome,
        summary: String,
        spent: Option<Spent>,
        extra: SessionExtra,
    ) -> RuntimeBoxFuture<'a, Result<SessionExtra, String>>;
    fn tx_finish_turn<'a>(&'a self, durable: &'a v_agent::durable::Store, commit: FinishTurnCommit) -> RuntimeBoxFuture<'a, Result<Option<Session>, String>>;
}
