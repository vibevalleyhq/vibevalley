//! One chat app's account on the farm: its login, and while it is connected
//! a Tokio task that receives and a Tokio task that works through what came in
//! and what goes out, both cancelled and awaited before the account is replaced.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use tokio::sync::{Mutex as AsyncMutex, Notify};
use tracing::Instrument as _;
use v_core::core::sleep_cancelable;
use v_core::crypt::sha256_hex;
use v_core::queue::outbox::{DEFAULT_OUTBOX_LEASE_MS, OutboxDispatcherConfig};
use v_core::sync::CancellationToken;
use v_core::sync::Mutex;
use v_core::task::TaskGroup;
use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, ConnectorID, ConnectorLogin, ConnectorState, ConnectorStatus, Secret};

use super::adapter::{App, AppFailed, ConnectorHost, ConnectorStore, FailedKind, Inbound, InboundDispatch, LoginIo, Progress, Receiving};
use super::render::{DIGEST_OVER, DigestEntry, adapt_notification, is_pairing, parse_digest_entry, render_digest, short_id, split_text};
use vibevalley_store_sql::store_types::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};

/// WeChat's official client rests this long too.
const STALE_PAUSE_MS: i64 = 60 * 60_000;
/// Default idle poll interval when nothing wakes the connector outbox worker.
pub(super) const OUTBOX_IDLE_POLL: Duration = Duration::from_secs(60);

/// Account row hydrated with its credentials sealed inside [`Secret`].
#[derive(Clone)]
pub(super) struct Account {
    pub keys: Secret,
    /// `""` until the user pairs by a message.
    pub user: String,
    pub pair_code: String,
    pub reply_context: String,
    pub last_inbound: i64,
    pub paused_until: i64,
    pub connected_at: i64,
    pub channel: Option<String>,
}

impl From<ConnectorAccountRow> for Account {
    fn from(r: ConnectorAccountRow) -> Self {
        Self {
            keys: Secret::new(r.secrets),
            user: r.user,
            pair_code: r.pair_code,
            reply_context: r.reply_context,
            last_inbound: r.last_inbound,
            paused_until: r.paused_until,
            connected_at: r.connected_at,
            channel: r.channel,
        }
    }
}

fn inbound_to_row(m: &Inbound) -> ConnectorInboundRow {
    ConnectorInboundRow {
        id: m.id.clone(),
        from: m.from.clone(),
        text: m.text.clone(),
        reply: m.reply.clone(),
        quoted: m.quoted.clone(),
    }
}

fn inbound_from_row(r: ConnectorInboundRow) -> Inbound {
    Inbound {
        id: r.id,
        from: r.from,
        text: r.text,
        reply: r.reply,
        quoted: r.quoted,
    }
}

/// What every bridge works with.
pub struct Env {
    pub store: Arc<dyn ConnectorStore>,
    pub host: Arc<dyn ConnectorHost>,
    /// Outbox retry backoff, idle poll interval, and crash-recovery lease configuration.
    pub outbox: OutboxDispatcherConfig,
    /// A connection that ended is opened again after this long.
    pub reconnect: Duration,
    /// A login's answer waits this long for the code to show.
    pub moment: Duration,
    pub closing: AtomicBool,
}

/// Why a step did not go through: the database's or the farm's words.
#[derive(Debug)]
struct Held(String);

impl From<ApiError> for Held {
    fn from(e: ApiError) -> Held {
        Held(e.message)
    }
}

struct SigningIn {
    progress: Progress,
    code: String,
}

#[derive(Default)]
struct Shown {
    account: Option<Account>,
    signing_in: Option<SigningIn>,
    error: String,
    /// A login stopped by a newer one leaves the newer one's progress alone.
    login_try: u64,
}

/// One logical outgoing delivery batch, possibly split across channel-sized pieces.
struct DrainBatch {
    seqs: Vec<i64>,
    pieces: Vec<String>,
}

/// Prepared outgoing work for [`Bridge::drain`].
struct DrainPlan {
    account: Account,
    batches: Vec<DrainBatch>,
}

struct CoalescedOutgoing {
    message: String,
    body: String,
    seqs: Vec<i64>,
}

fn coalesce_outgoing(rows: &[&ConnectorOutgoingRow]) -> Vec<CoalescedOutgoing> {
    let mut grouped: Vec<CoalescedOutgoing> = Vec::new();
    for row in rows {
        if let Some(existing) = grouped.iter_mut().find(|g| g.message == row.message) {
            if !existing.body.is_empty() && !row.body.is_empty() {
                existing.body.push('\n');
            }
            existing.body.push_str(&row.body);
            existing.seqs.push(row.seq);
        } else {
            grouped.push(CoalescedOutgoing {
                message: row.message.clone(),
                body: row.body.clone(),
                seqs: vec![row.seq],
            });
        }
    }
    grouped
}

/// Packs a missed-batch digest into channel-sized batches so each delivered message immediately
/// acknowledges its own `seqs`. If a later batch hits WeChat's reachability/rate restriction,
/// earlier batches stay confirmed sent and are never re-sent on the next wake.
fn plan_digest_batches(channel: ConnectorID, coalesced: Vec<CoalescedOutgoing>, max_chars: usize) -> Vec<DrainBatch> {
    let items: Vec<(DigestEntry, Vec<i64>)> = coalesced
        .into_iter()
        .map(|group| (parse_digest_entry(&group.message, &group.body), group.seqs))
        .collect();
    let mut batches: Vec<DrainBatch> = Vec::new();
    let mut chunk_entries: Vec<DigestEntry> = Vec::new();
    let mut chunk_seqs: Vec<i64> = Vec::new();

    for (entry, seqs) in items {
        if !chunk_entries.is_empty() {
            chunk_entries.push(entry.clone());
            let candidate_len = render_digest(channel, &chunk_entries).chars().count();
            chunk_entries.pop();
            if candidate_len > max_chars {
                let rendered = render_digest(channel, &chunk_entries);
                let pieces = split_text(&rendered, max_chars);
                batches.push(DrainBatch {
                    seqs: std::mem::take(&mut chunk_seqs),
                    pieces,
                });
                chunk_entries.clear();
            }
        }
        chunk_entries.push(entry);
        chunk_seqs.extend(seqs);
    }

    if !chunk_entries.is_empty() {
        let rendered = render_digest(channel, &chunk_entries);
        let pieces = split_text(&rendered, max_chars);
        batches.push(DrainBatch { seqs: chunk_seqs, pieces });
    }
    batches
}

pub struct Bridge {
    app: Arc<dyn App>,
    env: Arc<Env>,
    shown: Mutex<Shown>,
    progressed: Notify,
    /// One command at a time; only its holder replaces the active task group.
    commands: AsyncMutex<Option<TaskGroup>>,
    wake: Notify,
    told: Mutex<Option<ConnectorStatus>>,
}

fn paused(a: &Account, at: i64) -> bool {
    a.paused_until != 0 && a.paused_until > at
}

fn pair_code() -> String {
    let random = uuid::Uuid::new_v4().as_u128() % 900_000;
    (100_000 + random).to_string()
}

impl Bridge {
    pub fn new(app: Arc<dyn App>, env: Arc<Env>) -> Arc<Bridge> {
        Arc::new(Bridge {
            app,
            env,
            shown: Mutex::default(),
            progressed: Notify::new(),
            commands: AsyncMutex::new(None),
            wake: Notify::new(),
            told: Mutex::new(None),
        })
    }

    pub fn id(&self) -> ConnectorID {
        self.app.id()
    }

    fn snapshot(&self) -> Option<Account> {
        self.shown.lock().account.clone()
    }

    fn closing(&self) -> bool {
        self.env.closing.load(Ordering::SeqCst)
    }

    fn status_core(&self, pending: i64) -> ConnectorStatus {
        let (account, progress, error) = {
            let s = self.shown.lock();
            (s.account.clone(), s.signing_in.as_ref().map(|x| x.progress.clone()), s.error.clone())
        };
        let mut status = ConnectorStatus {
            id: self.id(),
            state: ConnectorState::Off,
            qr: String::new(),
            pair_code: String::new(),
            channel: None,
            user: None,
            since: None,
            last_inbound: None,
            paused_until: None,
            pending,
            error,
        };
        if let Some(a) = &account {
            status.channel = self.env.host.channel_name(a.channel.as_deref()).filter(|n| !n.is_empty());
        }
        if let Some(p) = progress {
            status.state = p.state;
            status.qr = p.qr;
            return status;
        }
        let Some(a) = account else { return status };
        status.since = Some(a.connected_at);
        if a.user.is_empty() {
            status.state = ConnectorState::Pairing;
            status.pair_code = a.pair_code;
            return status;
        }
        let resting = paused(&a, self.env.store.now());
        status.state = if resting { ConnectorState::Paused } else { ConnectorState::Connected };
        status.paused_until = resting.then_some(a.paused_until);
        status.user = Some(short_id(&a.user));
        status.last_inbound = (a.last_inbound != 0).then_some(a.last_inbound);
        status
    }

    pub async fn status(&self) -> ConnectorStatus {
        let pending = self.env.store.count_pending_async(self.id()).await.unwrap_or(0);
        self.status_core(pending)
    }

    fn publish_status(&self, status: ConnectorStatus) {
        if self.closing() {
            return;
        }
        let mut told = self.told.lock();
        if told.as_ref() == Some(&status) {
            return;
        }
        *told = Some(status.clone());
        drop(told);
        if self.env.store.upsert_live_connector(status) {
            self.env.store.mark_dirty(SliceMask::COLLAB);
        }
    }

    async fn tell(&self) {
        if self.closing() {
            return;
        }
        let status = self.status().await;
        self.publish_status(status);
    }

    fn record_err(&self, e: impl Into<String>) -> bool {
        let e = e.into();
        let mut s = self.shown.lock();
        if s.error == e {
            return false;
        }
        s.error = e;
        true
    }

    async fn set_err(&self, e: impl Into<String>) {
        if self.record_err(e) {
            self.tell().await;
        }
    }

    async fn clear_transient_err(&self) {
        let now_ms = self.env.store.now();
        let changed = {
            let mut s = self.shown.lock();
            if s.account.as_ref().is_some_and(|a| paused(a, now_ms)) || s.error.is_empty() {
                false
            } else {
                s.error.clear();
                true
            }
        };
        if changed {
            self.tell().await;
        }
    }

    fn record_loaded(&self, account: Option<Account>, err: Option<String>) {
        let unread = account.as_ref().is_some_and(|a| !self.app.reads(&a.keys));
        {
            let mut s = self.shown.lock();
            s.account = account;
            if unread {
                s.error = t("server.connector.unreadSecrets", &[]);
            } else if let Some(err) = err {
                s.error = err;
            }
        }
        if unread {
            tracing::warn!(connector = %self.id().as_str(), "saved secrets cannot be read");
        }
    }

    async fn apply_loaded(&self, account: Option<Account>, err: Option<String>) {
        self.record_loaded(account, err);
        self.tell().await;
    }

    async fn reload(&self) -> Result<(), ApiError> {
        self.reload_with_err(None).await
    }

    /// Updates account and error under one lock so observers never see a torn status (e.g. `paused` with empty `error`).
    async fn reload_with_err(&self, err: Option<String>) -> Result<(), ApiError> {
        let account = self.env.store.account_async(self.id()).await?.map(Account::from);
        self.apply_loaded(account, err).await;
        Ok(())
    }

    /// Whether the pause was kept.
    async fn pause(&self) -> bool {
        let until = self.env.store.now() + STALE_PAUSE_MS;
        match self.env.store.pause_async(self.id(), Some(until)).await {
            Ok(()) => match self.reload_with_err(Some(t("server.connector.expired", &[]))).await {
                Ok(()) => true,
                Err(e) => {
                    self.set_err(e.message).await;
                    false
                }
            },
            Err(e) => {
                self.set_err(e.message).await;
                false
            }
        }
    }

    fn wake(&self) {
        self.wake.notify_waiters();
    }

    /// Something that decides what still goes out changed (a read, newer words): the worker looks again.
    pub async fn changed(&self) {
        self.wake();
        self.tell().await;
    }

    /// Queues a pre-formatted channel message to go out to the paired peer.
    pub async fn offer_text(self: &Arc<Self>, message_id: &str, text: &str) {
        if self.snapshot().filter(|a| !a.user.is_empty()).is_none() {
            return;
        }
        let pieces = split_text(text, self.app.max_chars());
        let at = self.env.store.now();
        match self.env.store.add_outgoing_async(self.id(), message_id, &pieces, at).await {
            Ok(()) if !pieces.is_empty() => self.changed().await,
            Ok(()) => {}
            Err(e) => self.set_err(e.message).await,
        }
    }

    /// A personal notification or scheduled digest pushed directly to the linked peer.
    pub async fn offer_notification(self: &Arc<Self>, message_id: &str, body: &str, at: i64) {
        if self.snapshot().filter(|a| !a.user.is_empty()).is_none() {
            return;
        }
        let pieces = split_text(body, self.app.max_chars());
        match self.env.store.add_outgoing_once_async(self.id(), message_id, &pieces, at).await {
            Ok(true) => self.changed().await,
            Ok(false) => {}
            Err(e) => self.set_err(e.message).await,
        }
    }

    /// Withdraws one specific pending push message by exact `message_id`.
    pub async fn withdraw_push_message(self: &Arc<Self>, message_id: &str) {
        if self.env.store.withdraw_async(message_id).await.is_ok() {
            self.tell().await;
        }
    }

    /// Withdraws all pending outgoing rows whose `message_id` starts with `prefix`.
    pub async fn withdraw_prefix(self: &Arc<Self>, prefix: &str) {
        let store = &self.env.store;
        let Ok(listed) = store.pending_outgoing_async(self.id()).await else {
            return;
        };
        let mut withdrew = false;
        for row in listed {
            if row.message.starts_with(prefix) && store.withdraw_async(&row.message).await.is_ok() {
                withdrew = true;
            }
        }
        if withdrew {
            self.tell().await;
        }
    }

    /// Explicitly bound channel id (`None` means default channel).
    pub fn bound_channel_id(&self) -> Option<String> {
        self.snapshot().and_then(|a| a.channel)
    }

    /// Prepares pending outgoing batches asynchronously.
    async fn prepare_drain(self: &Arc<Self>, late: bool) -> Result<Option<DrainPlan>, ()> {
        let Some(a) = self.snapshot().filter(|a| !a.user.is_empty()) else {
            return Ok(None);
        };
        let id = self.id();
        let store = &self.env.store;
        if let Err(e) = store.reclaim_expired_outbox_async(store.now()).await {
            tracing::warn!(connector = %id.as_str(), error = %e.message, "outbox lease reclaim failed");
        }
        let listed = match store.pending_outgoing_async(id).await {
            Ok(l) => l,
            Err(e) => {
                tracing::warn!(connector = %id.as_str(), error = %e.message, "outbox could not be read");
                return Err(());
            }
        };
        let mut settled: Vec<String> = vec![];
        let mut unseen: Vec<String> = vec![];
        for row in &listed {
            if settled.iter().any(|s| s == &row.message) || unseen.iter().any(|s| s == &row.message) {
                continue;
            }
            match self.env.host.is_outgoing_unseen(&row.message).await {
                Ok(true) => unseen.push(row.message.clone()),
                Ok(false) => {
                    if let Err(e) = store.withdraw_async(&row.message).await {
                        self.set_err(e.message).await;
                        return Err(());
                    }
                    settled.push(row.message.clone());
                }
                Err(e) => {
                    self.set_err(e.message).await;
                    return Err(());
                }
            }
        }
        let pending: Vec<_> = listed.iter().filter(|r| unseen.iter().any(|u| u == &r.message)).collect();
        if !settled.is_empty() {
            self.tell().await;
        }
        if paused(&a, store.now()) || pending.is_empty() {
            return Ok(None);
        }
        let (digests, regular): (Vec<_>, Vec<_>) = pending.into_iter().partition(|r| r.message.starts_with("digest:"));
        let mut batches: Vec<DrainBatch> = Vec::new();
        let coalesced = coalesce_outgoing(&regular);
        if late && coalesced.len() > DIGEST_OVER {
            batches.extend(plan_digest_batches(id, coalesced, self.app.max_chars()));
        } else {
            for r in regular {
                let text = if r.message.starts_with("push:") {
                    adapt_notification(id, &r.body)
                } else {
                    r.body.clone()
                };
                let pieces = split_text(&text, self.app.max_chars());
                batches.push(DrainBatch { seqs: vec![r.seq], pieces });
            }
        }
        for r in digests {
            let pieces = split_text(&r.body, self.app.max_chars());
            batches.push(DrainBatch { seqs: vec![r.seq], pieces });
        }
        Ok(Some(DrainPlan { account: a, batches }))
    }

    /// Sends what waits, in order; false when some of it is held. Only the worker calls it, so a message sent is
    /// marked before the next is looked at.
    async fn drain(self: &Arc<Self>, late: bool, cancel: &CancellationToken) -> bool {
        let DrainPlan { account: a, batches } = match self.prepare_drain(late).await {
            Ok(Some(plan)) => plan,
            Ok(None) => return true,
            Err(()) => return false,
        };
        let lease_ms = self.env.outbox.lease_ms.unwrap_or(DEFAULT_OUTBOX_LEASE_MS);
        let id = self.id();
        let store = &self.env.store;
        for batch in batches {
            match store.claim_outgoing_async(&batch.seqs, store.now(), lease_ms).await {
                Ok(true) => {}
                Ok(false) => continue,
                Err(e) => {
                    self.set_err(e.message).await;
                    return false;
                }
            }
            let mut last_ext = String::new();
            for piece in batch.pieces {
                if cancel.is_cancelled() {
                    let _ = store.not_sent_async(&batch.seqs, "").await;
                    return false;
                }
                match self.app.send(&a.keys, &a.user, &piece, &a.reply_context).await {
                    Ok(ext) => last_ext = ext,
                    Err(refused) => {
                        if let Err(e) = store.not_sent_async(&batch.seqs, &refused.message).await {
                            tracing::warn!(connector = %id.as_str(), error = %e.message, "failed to record unsent outbox batch");
                        }
                        match refused.kind {
                            FailedKind::Stale => {
                                self.pause().await;
                            }
                            // Tried again later, and with the user's next message.
                            FailedKind::Restricted => self.clear_transient_err().await,
                            FailedKind::Failed => self.set_err(refused.message).await,
                        }
                        return false;
                    }
                }
            }
            match store.sent_async(&batch.seqs, store.now(), &last_ext).await {
                Ok(()) => {
                    self.clear_transient_err().await;
                    self.tell().await;
                }
                Err(e) => {
                    self.set_err(e.message).await;
                    return false;
                }
            }
        }
        true
    }

    async fn quoted_message_id(&self, ext: &str) -> Result<Option<String>, Held> {
        if ext.is_empty() {
            return Ok(None);
        }
        Ok(self.env.store.message_of_ext_async(self.id(), ext).await?)
    }

    async fn send_reply_receipt(self: &Arc<Self>, inbound_id: &str, receipt: &str, cancel: &CancellationToken) -> Result<(), Held> {
        let pieces = split_text(receipt, self.app.max_chars());
        let receipt_msg_id = format!("push:receipt:{inbound_id}");
        if self
            .env
            .store
            .add_outgoing_once_async(self.id(), &receipt_msg_id, &pieces, self.env.store.now())
            .await?
        {
            self.tell().await;
        }
        self.drain(false, cancel).await;
        Ok(())
    }

    /// One message of the app's: the pairing word, or delegated to [`ConnectorHost::handle_inbound`].
    async fn got(self: &Arc<Self>, m: &Inbound, cancel: &CancellationToken) -> Result<Option<String>, Held> {
        enum Step {
            Ignore,
            Paired(Account),
            Speak { key: String },
        }
        let step = {
            let Some(a) = self.snapshot() else { return Ok(None) };
            let id = self.id();
            let store = &self.env.store;
            if a.user.is_empty() {
                if a.pair_code.is_empty() || !is_pairing(&m.text, &a.pair_code) {
                    Step::Ignore
                } else {
                    store.paired_async(id, &m.from, &m.id, &m.reply, store.now()).await?;
                    self.shown.lock().account = store.account_async(id).await?.map(Account::from);
                    Step::Paired(a)
                }
            } else if m.from != a.user {
                Step::Ignore
            } else {
                store.replied_async(id, &m.reply, store.now()).await?;
                self.reload().await?;
                let key = if m.text.is_empty() {
                    String::new()
                } else {
                    // Keyed by the app's message: one said but not yet settled when the farm stopped is said once, not twice.
                    sha256_hex(format!("{}:{}", id.as_str(), m.id).as_bytes())
                };
                Step::Speak { key }
            }
        };
        match step {
            Step::Ignore => Ok(None),
            Step::Paired(a) => {
                // Told once the user has the word: the status is not paired before the app's confirmation went out.
                if let Err(e) = self.app.send(&a.keys, &m.from, &t("server.connector.paired", &[]), &m.reply).await {
                    tracing::warn!(
                        connector = %self.id().as_str(),
                        error = %e.message,
                        "pairing confirmation was not sent",
                    );
                }
                self.tell().await;
                Ok(None)
            }
            Step::Speak { key } => {
                let quoted_message_id = self.quoted_message_id(&m.quoted).await?;
                let bound_channel_id = self.snapshot().and_then(|a| a.channel);
                let handled = self
                    .env
                    .host
                    .handle_inbound(InboundDispatch {
                        connector: self.id(),
                        inbound_id: m.id.clone(),
                        text: m.text.clone(),
                        send_key: key,
                        quoted_message_id,
                        bound_channel_id,
                    })
                    .await?;
                for msg_id in &handled.withdraw_messages {
                    self.withdraw_push_message(msg_id).await;
                }
                for prefix in &handled.withdraw_prefixes {
                    self.withdraw_prefix(prefix).await;
                }
                if let Some(reply) = handled.reply_text {
                    self.send_reply_receipt(&m.id, &reply, cancel).await?;
                    return Ok(handled.delivered_id);
                }
                // The user's words withdraw what they answer, before the fresh reply opens the app's delivery window.
                self.drain(true, cancel).await;
                Ok(handled.delivered_id)
            }
        }
    }

    async fn drain_inbox(self: &Arc<Self>, cancel: &CancellationToken) -> Result<(), Held> {
        let id = self.id();
        let store = &self.env.store;
        let pending: Vec<Inbound> = store.pending_inbound_async(id).await?.into_iter().map(inbound_from_row).collect();
        for m in pending {
            if cancel.is_cancelled() {
                break;
            }
            let said = self.got(&m, cancel).await?;
            store.delivered_async(id, &m.id, said.as_deref()).await?;
        }
        Ok(())
    }

    /// The worker: what came in goes to the farm in order, then what waits goes out; what is held is tried again.
    async fn work(self: Arc<Self>, cancel: CancellationToken) {
        let span = tracing::debug_span!("connector.bridge", account_id = self.id().as_str(), role = "work");
        async move {
            let mut retry_attempt: i64 = 0;
            while !cancel.is_cancelled() {
                let notified = self.wake.notified();
                tokio::pin!(notified);
                notified.as_mut().enable();
                let taken = match self.drain_inbox(&cancel).await {
                    Ok(()) => true,
                    Err(e) => {
                        self.set_err(e.0).await;
                        false
                    }
                };
                let held = !self.drain(false, &cancel).await || !taken;
                let wait_for = if held {
                    if retry_attempt == 0 {
                        retry_attempt = 1;
                    }
                    self.env.outbox.retry_policy.backoff_delay(retry_attempt)
                } else {
                    retry_attempt = 0;
                    self.env.outbox.poll_interval
                };
                tokio::select! {
                    biased;
                    _ = cancel.cancelled() => break,
                    _ = notified => {}
                    _ = v_core::task::sleep(wait_for) => {
                        if held {
                            retry_attempt = retry_attempt.saturating_add(1);
                        }
                    }
                }
            }
        }
        .instrument(span)
        .await
    }

    async fn accept(&self, messages: Vec<Inbound>, cursor: String) -> Result<(), AppFailed> {
        let named: Vec<ConnectorInboundRow> = messages
            .into_iter()
            .map(|m| {
                let m = if m.id.is_empty() {
                    Inbound {
                        id: uuid::Uuid::now_v7().to_string(),
                        ..m
                    }
                } else {
                    m
                };
                inbound_to_row(&m)
            })
            .collect();
        let at = self.env.store.now();
        match self.env.store.accept_async(self.id(), &named, &cursor, at).await {
            Ok(true) => {
                self.wake();
                Ok(())
            }
            Ok(false) => Err(AppFailed::failed(t("server.connector.stopped", &[]))),
            Err(e) => {
                let msg = e.message;
                if !self.closing() {
                    self.set_err(msg.clone()).await;
                }
                Err(AppFailed::failed(msg))
            }
        }
    }

    /// Receives until stopped: a connection that ends is opened again, a stale login rests.
    async fn receiving(self: Arc<Self>, cancel: CancellationToken) {
        let id = self.id();
        let span = tracing::debug_span!("connector.bridge", account_id = id.as_str(), role = "receiving");
        async move {
            let mut failures = 0;
            loop {
                let Some(a) = self.snapshot() else { return };
                let now_ms = self.env.store.now();
                if paused(&a, now_ms) {
                    if !sleep_cancelable(Duration::from_millis((a.paused_until - now_ms).max(0) as u64), &cancel).await {
                        return;
                    }
                    let resumed = match self.env.store.pause_async(id, None).await {
                        Ok(()) => self.reload().await,
                        Err(e) => Err(e),
                    };
                    if let Err(e) = resumed {
                        self.set_err(e.message).await;
                        if !sleep_cancelable(self.env.reconnect, &cancel).await {
                            return;
                        }
                    }
                    continue;
                }
                let cursor = match self.env.store.account_async(id).await {
                    Ok(row) => row.map(|r| r.cursor).unwrap_or_default(),
                    Err(e) => {
                        self.set_err(e.message).await;
                        if !sleep_cancelable(self.env.reconnect, &cancel).await {
                            return;
                        }
                        continue;
                    }
                };
                let accept = |messages: Vec<Inbound>, cursor: String| -> super::adapter::BoxFuture<'_, Result<(), AppFailed>> {
                    Box::pin(self.accept(messages, cursor))
                };
                let io = Receiving { cursor, accept: &accept };
                let ended = tokio::select! {
                    biased;
                    _ = cancel.cancelled() => return,
                    ended = self.app.receive(&a.keys, &io) => ended,
                };
                if ended.kind == FailedKind::Stale {
                    let paused_ok = self.pause().await;
                    if !paused_ok && !sleep_cancelable(self.env.reconnect, &cancel).await {
                        return;
                    }
                    continue;
                }
                self.set_err(ended.message).await;
                failures += 1;
                let mut wait = self.env.reconnect;
                if failures >= 3 {
                    wait *= 15;
                    failures = 0;
                }
                if !sleep_cancelable(wait, &cancel).await {
                    return;
                }
            }
        }
        .instrument(span)
        .await
    }

    async fn stop_generation(current: &mut Option<TaskGroup>) {
        if let Some(group) = current.take() {
            let _ = group.shutdown(Duration::from_secs(30)).await;
        }
    }

    fn connected(self: &Arc<Self>) -> Option<TaskGroup> {
        if self.closing() || self.snapshot().is_none() {
            return None;
        }
        let group = TaskGroup::new();
        group.spawn(self.clone().receiving(group.token()));
        group.spawn(self.clone().work(group.token()));
        Some(group)
    }

    fn logging_in(self: &Arc<Self>, input: ConnectorLogin, attempt: u64) -> TaskGroup {
        let group = TaskGroup::new();
        let (b, c) = (self.clone(), group.token());
        group.spawn(async move {
            let (tell_tx, mut tell_rx) =
                v_core::queue::bounded_stream::<()>(std::num::NonZeroUsize::new(1).expect("non-zero"), v_core::queue::OverflowPolicy::DropNewest);
            let progress = |p: Progress| {
                {
                    let mut shown = b.shown.lock();
                    if shown.login_try != attempt {
                        return;
                    }
                    let code = shown.signing_in.take().map(|x| x.code).unwrap_or_default();
                    shown.signing_in = Some(SigningIn { progress: p, code });
                }
                b.progressed.notify_waiters();
                let _ = tell_tx.try_send(());
            };
            let code = || b.shown.lock().signing_in.as_ref().map(|x| x.code.clone()).unwrap_or_default();
            let io = LoginIo {
                progress: &progress,
                code: &code,
            };
            let result = {
                let login_fut = b.app.login(&input, &io, &c);
                tokio::pin!(login_fut);
                loop {
                    tokio::select! {
                        res = &mut login_fut => break res,
                        Some(()) = tell_rx.recv() => {
                            while tell_rx.try_recv().is_some() {}
                            b.tell().await;
                        }
                    }
                }
            };
            if let Some(result) = result {
                b.logged_in(&c, result).await;
            }
        });
        group
    }

    /// The login's answer, taken as a command by the login's own task: a newer command that stops it first wins.
    async fn logged_in(self: &Arc<Self>, cancel: &CancellationToken, result: Result<super::adapter::Linked<Secret>, AppFailed>) {
        let Some(mut current) = (tokio::select! {
            biased;
            _ = cancel.cancelled() => None,
            guard = self.commands.lock() => Some(guard),
        }) else {
            return;
        };
        if cancel.is_cancelled() {
            return;
        }
        // This task is the generation: it ends by returning.
        *current = None;
        let failure = match result {
            Err(e) => Some(e.message),
            Ok(_) if self.closing() => None,
            Ok(linked) => {
                let pair = linked.user.is_empty().then(pair_code);
                let kept = self
                    .env
                    .store
                    .connect_async(
                        self.id(),
                        linked.keys.expose(),
                        &linked.user,
                        pair.as_deref(),
                        self.env.store.now(),
                        &t("server.connector.switched", &[]),
                    )
                    .await;
                match kept {
                    Ok(()) => match self.reload().await {
                        Ok(()) => None,
                        Err(e) => Some(e.message),
                    },
                    Err(e) => Some(e.message),
                }
            }
        };
        {
            let mut shown = self.shown.lock();
            shown.error = failure.unwrap_or_default();
            shown.signing_in = None;
        }
        self.progressed.notify_waiters();
        *current = self.connected();
        drop(current);
        self.tell().await;
    }

    pub async fn load(&self) {
        if let Err(e) = self.reload().await {
            tracing::warn!(connector = %self.id().as_str(), error = %e.message, "failed to load connector state");
        }
    }

    /// Goes on with the account there is.
    pub fn resume(self: &Arc<Self>) {
        if let Ok(mut current) = self.commands.try_lock()
            && current.is_none()
        {
            *current = self.connected();
        }
    }

    pub async fn login(self: &Arc<Self>, input: ConnectorLogin) -> ConnectorStatus {
        let started = {
            let mut current = self.commands.lock().await;
            let going = self.shown.lock().signing_in.is_some();
            if going && input.force != Some(true) {
                self.shown.lock().login_try
            } else {
                Self::stop_generation(&mut current).await;
                let attempt = {
                    let mut shown = self.shown.lock();
                    shown.login_try += 1;
                    shown.error.clear();
                    shown.signing_in = Some(SigningIn {
                        progress: Progress {
                            state: ConnectorState::Waiting,
                            qr: String::new(),
                        },
                        code: String::new(),
                    });
                    shown.login_try
                };
                *current = Some(self.logging_in(input, attempt));
                attempt
            }
        };
        self.tell().await;
        // The answer carries the code when it shows within a moment.
        let deadline = tokio::time::Instant::now() + self.env.moment;
        loop {
            let notified = self.progressed.notified();
            tokio::pin!(notified);
            notified.as_mut().enable();
            let there = {
                let shown = self.shown.lock();
                shown.login_try != started || shown.signing_in.as_ref().is_none_or(|x| !x.progress.qr.is_empty())
            };
            if there {
                break;
            }
            let now_inst = tokio::time::Instant::now();
            let Some(left) = deadline.checked_duration_since(now_inst) else {
                break;
            };
            if v_core::task::timeout(left, notified).await.is_err() {
                break;
            }
        }
        self.status().await
    }

    /// The code the user typed for the login going on; with none going on it is for none.
    pub async fn verify(&self, code: &str) -> ConnectorStatus {
        if let Some(signing) = self.shown.lock().signing_in.as_mut() {
            if signing.progress.state == ConnectorState::Verify {
                signing.progress.state = ConnectorState::Scanned;
            }
            signing.code = code.trim().to_string();
        }
        self.tell().await;
        self.status().await
    }

    pub async fn logout(self: &Arc<Self>) -> ConnectorStatus {
        {
            let mut current = self.commands.lock().await;
            Self::stop_generation(&mut current).await;
            let gone = self.env.store.disconnect_async(self.id(), &t("server.connector.disconnected", &[])).await;
            {
                let mut shown = self.shown.lock();
                shown.signing_in = None;
                shown.login_try += 1;
                match &gone {
                    Ok(()) => {
                        shown.account = None;
                        shown.error.clear();
                    }
                    Err(e) => shown.error = e.message.clone(),
                }
            }
            self.progressed.notify_waiters();
            if gone.is_err() {
                *current = self.connected();
            }
        }
        self.tell().await;
        self.status().await
    }

    pub async fn set_channel(&self, channel: Option<&str>) -> Result<ConnectorStatus, ApiError> {
        self.env.store.set_channel_async(self.id(), channel).await?;
        self.reload().await?;
        Ok(self.status().await)
    }

    pub fn has_account(&self) -> bool {
        self.snapshot().is_some()
    }

    pub fn is_paired(&self) -> bool {
        self.snapshot().is_some_and(|a| !a.user.is_empty())
    }

    pub async fn stop(&self) {
        let mut current = self.commands.lock().await;
        Self::stop_generation(&mut current).await;
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;
    use std::sync::Arc;
    use std::sync::atomic::AtomicBool;
    use std::time::Duration;

    use v_core::core::Clock as _;
    use v_core::core::time::ManualClock;
    use v_core::sync::CancellationToken;
    use v_core::sync::Mutex;
    use v_core::task::TaskGroup;
    use vibevalley_core::SliceMask;
    use vibevalley_protocol::{ApiError, ConnectorID, ConnectorLogin, ConnectorStatus};

    use super::*;
    use crate::connector::adapter::{AppFailed, BoxFuture, ConnectorHost, ConnectorStore, InboundDispatch, InboundHandled, Linked, LoginIo, Receiving};

    struct AlwaysUnseenHost;

    impl ConnectorHost for AlwaysUnseenHost {
        fn channel_name(&self, _channel_id: Option<&str>) -> Option<String> {
            Some("general".into())
        }

        fn is_outgoing_unseen<'a>(&'a self, _message_id: &'a str) -> BoxFuture<'a, Result<bool, ApiError>> {
            Box::pin(async { Ok(true) })
        }

        fn handle_inbound<'a>(&'a self, _req: InboundDispatch) -> BoxFuture<'a, Result<InboundHandled, ApiError>> {
            Box::pin(async { Ok(InboundHandled::default()) })
        }
    }

    #[derive(Default)]
    struct FakeState {
        accounts: HashMap<ConnectorID, ConnectorAccountRow>,
        outbox: Vec<(ConnectorID, ConnectorOutgoingRow, bool)>,
        next_seq: i64,
    }

    struct FakeConnectorStore {
        clock: Arc<ManualClock>,
        task: TaskGroup,
        state: Mutex<FakeState>,
    }

    impl FakeConnectorStore {
        fn new() -> Arc<Self> {
            Arc::new(Self {
                clock: Arc::new(ManualClock::new(1_700_000_000_000)),
                task: TaskGroup::new(),
                state: Mutex::new(FakeState::default()),
            })
        }
    }

    impl ConnectorStore for FakeConnectorStore {
        fn now(&self) -> i64 {
            self.clock.now_ms()
        }

        fn task(&self) -> &TaskGroup {
            &self.task
        }

        fn upsert_live_connector(&self, _status: ConnectorStatus) -> bool {
            false
        }

        fn mark_dirty(&self, _mask: SliceMask) {}

        fn account_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Option<ConnectorAccountRow>, ApiError>> {
            let out = self.state.lock().accounts.get(&id).cloned();
            Box::pin(async move { Ok(out) })
        }

        fn connect_async<'a>(
            &'a self,
            id: ConnectorID,
            secrets: &'a str,
            user: &'a str,
            pair_code: Option<&'a str>,
            at: i64,
            _retired: &'a str,
        ) -> BoxFuture<'a, Result<(), ApiError>> {
            let mut st = self.state.lock();
            st.accounts.insert(
                id,
                ConnectorAccountRow {
                    secrets: secrets.to_owned(),
                    user: user.to_owned(),
                    pair_code: pair_code.unwrap_or_default().to_owned(),
                    cursor: String::new(),
                    reply_context: String::new(),
                    last_inbound: 0,
                    paused_until: 0,
                    connected_at: at,
                    channel: None,
                },
            );
            Box::pin(async { Ok(()) })
        }

        fn disconnect_async<'a>(&'a self, id: ConnectorID, _retired: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
            self.state.lock().accounts.remove(&id);
            Box::pin(async { Ok(()) })
        }

        fn pause_async(&self, id: ConnectorID, until: Option<i64>) -> BoxFuture<'_, Result<(), ApiError>> {
            if let Some(acc) = self.state.lock().accounts.get_mut(&id) {
                acc.paused_until = until.unwrap_or(0);
            }
            Box::pin(async { Ok(()) })
        }

        fn paired_async<'a>(&'a self, id: ConnectorID, from: &'a str, _ext_id: &'a str, reply: &'a str, at: i64) -> BoxFuture<'a, Result<(), ApiError>> {
            if let Some(acc) = self.state.lock().accounts.get_mut(&id) {
                acc.user = from.to_owned();
                acc.pair_code.clear();
                acc.reply_context = reply.to_owned();
                acc.last_inbound = at;
            }
            Box::pin(async { Ok(()) })
        }

        fn replied_async<'a>(&'a self, id: ConnectorID, reply: &'a str, at: i64) -> BoxFuture<'a, Result<(), ApiError>> {
            if let Some(acc) = self.state.lock().accounts.get_mut(&id) {
                acc.reply_context = reply.to_owned();
                acc.last_inbound = at;
            }
            Box::pin(async { Ok(()) })
        }

        fn set_channel_async<'a>(&'a self, id: ConnectorID, channel: Option<&'a str>) -> BoxFuture<'a, Result<(), ApiError>> {
            if let Some(acc) = self.state.lock().accounts.get_mut(&id) {
                acc.channel = channel.map(str::to_owned);
            }
            Box::pin(async { Ok(()) })
        }

        fn accept_async<'a>(
            &'a self,
            _id: ConnectorID,
            _messages: &'a [ConnectorInboundRow],
            _cursor: &'a str,
            _at: i64,
        ) -> BoxFuture<'a, Result<bool, ApiError>> {
            Box::pin(async { Ok(true) })
        }

        fn pending_inbound_async(&self, _id: ConnectorID) -> BoxFuture<'_, Result<Vec<ConnectorInboundRow>, ApiError>> {
            Box::pin(async { Ok(Vec::new()) })
        }

        fn delivered_async<'a>(&'a self, _id: ConnectorID, _ext: &'a str, _message: Option<&'a str>) -> BoxFuture<'a, Result<(), ApiError>> {
            Box::pin(async { Ok(()) })
        }

        fn add_outgoing_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], _at: i64) -> BoxFuture<'a, Result<(), ApiError>> {
            let mut st = self.state.lock();
            for p in pieces {
                st.next_seq += 1;
                let seq = st.next_seq;
                st.outbox.push((
                    id,
                    ConnectorOutgoingRow {
                        seq,
                        message: message.to_owned(),
                        body: p.clone(),
                    },
                    true,
                ));
            }
            Box::pin(async { Ok(()) })
        }

        fn add_outgoing_once_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], _at: i64) -> BoxFuture<'a, Result<bool, ApiError>> {
            let mut st = self.state.lock();
            if st.outbox.iter().any(|(cid, r, _)| *cid == id && r.message == message) {
                return Box::pin(async { Ok(false) });
            }
            for p in pieces {
                st.next_seq += 1;
                let seq = st.next_seq;
                st.outbox.push((
                    id,
                    ConnectorOutgoingRow {
                        seq,
                        message: message.to_owned(),
                        body: p.clone(),
                    },
                    true,
                ));
            }
            Box::pin(async { Ok(true) })
        }

        fn pending_outgoing_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Vec<ConnectorOutgoingRow>, ApiError>> {
            let out = self
                .state
                .lock()
                .outbox
                .iter()
                .filter(|(cid, _, pending)| *cid == id && *pending)
                .map(|(_, r, _)| r.clone())
                .collect();
            Box::pin(async move { Ok(out) })
        }

        fn count_pending_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<i64, ApiError>> {
            let n = self.state.lock().outbox.iter().filter(|(cid, _, pending)| *cid == id && *pending).count() as i64;
            Box::pin(async move { Ok(n) })
        }

        fn claim_outgoing_async<'a>(&'a self, rows: &'a [i64], _at: i64, _lease_ms: i64) -> BoxFuture<'a, Result<bool, ApiError>> {
            let claimed = self.state.lock().outbox.iter().any(|(_, r, pending)| *pending && rows.contains(&r.seq));
            Box::pin(async move { Ok(claimed) })
        }

        fn reclaim_expired_outbox_async(&self, _at: i64) -> BoxFuture<'_, Result<u64, ApiError>> {
            Box::pin(async { Ok(0) })
        }

        fn withdraw_async<'a>(&'a self, message: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
            for (_, r, pending) in &mut self.state.lock().outbox {
                if r.message == message {
                    *pending = false;
                }
            }
            Box::pin(async { Ok(()) })
        }

        fn sent_async<'a>(&'a self, rows: &'a [i64], _at: i64, _ext: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
            for (_, r, pending) in &mut self.state.lock().outbox {
                if rows.contains(&r.seq) {
                    *pending = false;
                }
            }
            Box::pin(async { Ok(()) })
        }

        fn not_sent_async<'a>(&'a self, _rows: &'a [i64], _error: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
            Box::pin(async { Ok(()) })
        }

        fn message_of_ext_async<'a>(&'a self, _id: ConnectorID, _ext: &'a str) -> BoxFuture<'a, Result<Option<String>, ApiError>> {
            Box::pin(async { Ok(None) })
        }

        fn prune_async(&self, _before: i64) -> BoxFuture<'_, Result<(), ApiError>> {
            Box::pin(async { Ok(()) })
        }
    }

    #[tokio::test]
    async fn late_drain_routes_nineteen_review_notifications_through_channel_renderer() {
        let _locale = crate::LOCALE_TEST_LOCK.lock().await;
        struct ChannelStubApp {
            id: ConnectorID,
            max_chars: usize,
            sent: Mutex<Vec<String>>,
        }

        impl App for ChannelStubApp {
            fn id(&self) -> ConnectorID {
                self.id
            }

            fn max_chars(&self) -> usize {
                self.max_chars
            }

            fn reads(&self, _: &Secret) -> bool {
                true
            }

            fn login<'a>(
                &'a self,
                _: &'a ConnectorLogin,
                _: &'a LoginIo<'a>,
                _: &'a CancellationToken,
            ) -> super::super::adapter::BoxFuture<'a, Option<Result<Linked<Secret>, AppFailed>>> {
                unreachable!()
            }

            fn receive<'a>(&'a self, _: &'a Secret, _: &'a Receiving<'a>) -> super::super::adapter::BoxFuture<'a, AppFailed> {
                unreachable!()
            }

            fn send<'a>(&'a self, _: &'a Secret, _: &'a str, text: &'a str, _: &'a str) -> super::super::adapter::BoxFuture<'a, Result<String, AppFailed>> {
                let mut sent = self.sent.lock();
                sent.push(text.to_owned());
                let ext = format!("ext-{}", sent.len());
                Box::pin(async move { Ok(ext) })
            }
        }

        for (channel, max_chars) in [(ConnectorID::Weixin, 1800), (ConnectorID::Feishu, 4000), (ConnectorID::Qq, 2000)] {
            vibevalley_core::i18n::set_locale("zh");
            let store = FakeConnectorStore::new();
            let env = Arc::new(Env {
                store: store.clone(),
                host: Arc::new(AlwaysUnseenHost),
                outbox: OutboxDispatcherConfig {
                    retry_policy: v_core::queue::outbox::OutboxRetryPolicy::new(i64::MAX, Duration::from_millis(50), Duration::from_millis(200)),
                    poll_interval: OUTBOX_IDLE_POLL,
                    lease_ms: Some(DEFAULT_OUTBOX_LEASE_MS),
                    ..Default::default()
                },
                reconnect: Duration::from_millis(50),
                moment: Duration::from_millis(50),
                closing: AtomicBool::new(false),
            });
            let app = Arc::new(ChannelStubApp {
                id: channel,
                max_chars,
                sent: Mutex::new(Vec::new()),
            });
            let bridge = Bridge::new(app.clone(), env);
            store.connect_async(channel, "{}", "peer-1", None, 1_000, "retired").await.unwrap();
            bridge.load().await;

            // Queue 19 pending review notifications (simulating legacy repeated-title bodies + deduplicated bodies).
            for n in 83..102 {
                let body = format!("【待你验收 · #{n} [UX/工作区] 工单标题 {n}】\n[UX/工作区] 工单标题 {n}\n\n请在工作台验收或回复意见。");
                store
                    .add_outgoing_once_async(channel, &format!("push:run:reviewing:r-{n}"), &[body], 2_000 + n)
                    .await
                    .unwrap();
            }
            assert_eq!(store.count_pending_async(channel).await.unwrap(), 19);

            let cancel = CancellationToken::new();
            assert!(bridge.drain(true, &cancel).await);
            assert_eq!(store.count_pending_async(channel).await.unwrap(), 0);

            let sent = app.sent.lock().clone();
            assert_eq!(sent.len(), 1, "{channel:?} should coalesce 19 items into 1 digest message");
            let text = &sent[0];
            assert!(text.contains("1. #83 [UX/工作区] 工单标题 83"), "{channel:?}: {text}");
            assert!(text.contains("19. #101 [UX/工作区] 工单标题 101"), "{channel:?}: {text}");
            assert_eq!(text.matches("[UX/工作区] 工单标题 83").count(), 1, "{channel:?}: title duplicated: {text}");
            match channel {
                ConnectorID::Weixin | ConnectorID::Qq => {
                    assert!(text.contains("【待你验收 (19)】\n1. "), "{channel:?}: {text}");
                    assert!(!text.contains("**") && !text.contains("###"));
                }
                ConnectorID::Feishu => {
                    assert!(text.contains("**你不在的时候有 19 条消息**"), "{text}");
                    assert!(text.contains("### 【待你验收 (19)】\n1. "), "{text}");
                    assert!(text.contains("\n\n---\n完整的在默认频道里。"), "{text}");
                }
            }
        }
    }

    #[tokio::test]
    async fn digest_drain_acknowledges_each_chunk_before_next_restricted_failure() {
        struct FailAtSendApp {
            max_chars: usize,
            fail_on_call: Mutex<Option<usize>>,
            calls: Mutex<usize>,
            sent: Mutex<Vec<String>>,
        }
        impl App for FailAtSendApp {
            fn id(&self) -> ConnectorID {
                ConnectorID::Weixin
            }
            fn max_chars(&self) -> usize {
                self.max_chars
            }
            fn reads(&self, _: &Secret) -> bool {
                true
            }
            fn login<'a>(
                &'a self,
                _: &'a ConnectorLogin,
                _: &'a LoginIo<'a>,
                _: &'a CancellationToken,
            ) -> super::super::adapter::BoxFuture<'a, Option<Result<Linked<Secret>, AppFailed>>> {
                unreachable!()
            }
            fn receive<'a>(&'a self, _: &'a Secret, _: &'a Receiving<'a>) -> super::super::adapter::BoxFuture<'a, AppFailed> {
                unreachable!()
            }
            fn send<'a>(&'a self, _: &'a Secret, _: &'a str, text: &'a str, _: &'a str) -> super::super::adapter::BoxFuture<'a, Result<String, AppFailed>> {
                let mut calls = self.calls.lock();
                *calls += 1;
                let call_no = *calls;
                if *self.fail_on_call.lock() == Some(call_no) {
                    return Box::pin(async {
                        Err(AppFailed {
                            kind: FailedKind::Restricted,
                            message: "wechat reachability limit".into(),
                        })
                    });
                }
                let mut sent = self.sent.lock();
                sent.push(text.to_owned());
                let ext = format!("ext-{call_no}");
                Box::pin(async move { Ok(ext) })
            }
        }

        vibevalley_core::i18n::set_locale("zh");
        let store = FakeConnectorStore::new();
        let env = Arc::new(Env {
            store: store.clone(),
            host: Arc::new(AlwaysUnseenHost),
            outbox: OutboxDispatcherConfig {
                retry_policy: v_core::queue::outbox::OutboxRetryPolicy::new(i64::MAX, Duration::from_millis(50), Duration::from_millis(200)),
                poll_interval: OUTBOX_IDLE_POLL,
                lease_ms: Some(DEFAULT_OUTBOX_LEASE_MS),
                ..Default::default()
            },
            reconnect: Duration::from_millis(50),
            moment: Duration::from_millis(50),
            closing: AtomicBool::new(false),
        });
        // Small max_chars forces 12 notifications to split across 4+ digest chunks.
        let app = Arc::new(FailAtSendApp {
            max_chars: 140,
            fail_on_call: Mutex::new(Some(3)),
            calls: Mutex::new(0),
            sent: Mutex::new(Vec::new()),
        });
        let bridge = Bridge::new(app.clone(), env);
        store.connect_async(ConnectorID::Weixin, "{}", "peer-1", None, 1_000, "ctx-1").await.unwrap();
        bridge.load().await;

        for n in 1..=12 {
            let body = format!("【待你验收 · #{n} [UX/微信] 工单标题 {n}】\n[UX/微信] 工单标题 {n}\n\n请在工作台验收或回复意见。");
            store
                .add_outgoing_once_async(ConnectorID::Weixin, &format!("push:run:reviewing:r-{n}"), &[body], 2_000 + n)
                .await
                .unwrap();
        }
        assert_eq!(store.count_pending_async(ConnectorID::Weixin).await.unwrap(), 12);

        let cancel = CancellationToken::new();
        // First drain sends chunks 1 and 2, then hits Restricted on chunk 3.
        assert!(!bridge.drain(true, &cancel).await);
        let sent_first = app.sent.lock().clone();
        assert_eq!(sent_first.len(), 2, "chunks 1 and 2 must be sent before chunk 3 fails");
        let remaining_after_first = store.count_pending_async(ConnectorID::Weixin).await.unwrap();
        assert!(
            remaining_after_first > 0 && remaining_after_first < 12,
            "chunks 1 and 2 must already be acknowledged as sent (remaining={remaining_after_first})"
        );

        // User reactivates WeChat: second drain sends only the remaining unsent items without resending #1.
        *app.fail_on_call.lock() = None;
        assert!(bridge.drain(true, &cancel).await);
        assert_eq!(store.count_pending_async(ConnectorID::Weixin).await.unwrap(), 0);
        let all_sent = app.sent.lock().clone();
        let combined = all_sent.join("\n");
        for n in 1..=12 {
            let marker = format!("#{n} [UX/微信] 工单标题 {n}");
            assert_eq!(
                combined.matches(&marker).count(),
                1,
                "item {n} should be delivered exactly once across retries: {combined}"
            );
        }
    }
}
