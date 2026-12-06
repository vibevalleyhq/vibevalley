//! One chat app's account on the farm: its login, and while it is connected
//! a Tokio task that receives and a Tokio task that works through what came in
//! and what goes out, both cancelled and awaited before the account is replaced.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use tokio::sync::{Mutex as AsyncMutex, Notify};
use v_core::queue::outbox::OutboxDispatcherConfig;
use v_core::sync::CancellationToken;
use v_core::sync::Mutex;
use v_core::task::TaskGroup;
use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, ConnectorID, ConnectorLogin, ConnectorState, ConnectorStatus, Secret};

use super::adapter::{App, AppFailed, ConnectorHost, Inbound, LoginIo, Progress};
use super::render::{DigestEntry, parse_digest_entry, render_digest, short_id, split_text};
use crate::context::Context;
use crate::service::internal_db;
use vibevalley_store_sql::store_types::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};

/// WeChat's official client rests this long too.
pub(super) const STALE_PAUSE_MS: i64 = 60 * 60_000;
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

pub(super) fn inbound_to_row(m: &Inbound) -> ConnectorInboundRow {
    ConnectorInboundRow {
        id: m.id.clone(),
        from: m.from.clone(),
        text: m.text.clone(),
        reply: m.reply.clone(),
        quoted: m.quoted.clone(),
    }
}

pub(super) fn inbound_from_row(r: ConnectorInboundRow) -> Inbound {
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
    pub ctx: Arc<Context>,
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
pub(super) struct Held(pub(super) String);

impl From<ApiError> for Held {
    fn from(e: ApiError) -> Held {
        Held(e.message)
    }
}

impl From<crate::db::DbError> for Held {
    fn from(e: crate::db::DbError) -> Held {
        Held(internal_db(e).message)
    }
}

struct SigningIn {
    progress: Progress,
    code: String,
}

#[derive(Default)]
pub(super) struct Shown {
    pub(super) account: Option<Account>,
    signing_in: Option<SigningIn>,
    error: String,
    /// A login stopped by a newer one leaves the newer one's progress alone.
    login_try: u64,
}

/// One logical outgoing delivery batch, possibly split across channel-sized pieces.
pub(super) struct DrainBatch {
    pub(super) seqs: Vec<i64>,
    pub(super) pieces: Vec<String>,
}

/// Prepared outgoing work for [`Bridge::drain`].
pub(super) struct DrainPlan {
    pub(super) account: Account,
    pub(super) batches: Vec<DrainBatch>,
}

pub(super) struct CoalescedOutgoing {
    pub(super) message: String,
    pub(super) body: String,
    pub(super) meta: Option<String>,
    pub(super) seqs: Vec<i64>,
}

pub(super) fn coalesce_outgoing(rows: &[&ConnectorOutgoingRow]) -> Vec<CoalescedOutgoing> {
    let mut grouped: Vec<CoalescedOutgoing> = Vec::new();
    for row in rows {
        if let Some(existing) = grouped.iter_mut().find(|g| g.message == row.message) {
            if !existing.body.is_empty() && !row.body.is_empty() {
                existing.body.push('\n');
            }
            existing.body.push_str(&row.body);
            if existing.meta.is_none() && row.meta.is_some() {
                existing.meta = row.meta.clone();
            }
            existing.seqs.push(row.seq);
        } else {
            grouped.push(CoalescedOutgoing {
                message: row.message.clone(),
                body: row.body.clone(),
                meta: row.meta.clone(),
                seqs: vec![row.seq],
            });
        }
    }
    grouped
}

/// Packs a missed-batch digest into channel-sized batches so each delivered message immediately
/// acknowledges its own `seqs`. If a later batch hits WeChat's reachability/rate restriction,
/// earlier batches stay confirmed sent and are never re-sent on the next wake.
pub(super) fn plan_digest_batches(channel: ConnectorID, coalesced: Vec<CoalescedOutgoing>, max_chars: usize) -> Vec<DrainBatch> {
    let items: Vec<(DigestEntry, Vec<i64>)> = coalesced
        .into_iter()
        .map(|group| {
            let entry = group
                .meta
                .as_deref()
                .and_then(|raw| serde_json::from_str::<DigestEntry>(raw).ok())
                .unwrap_or_else(|| parse_digest_entry(&group.message, &group.body));
            (entry, group.seqs)
        })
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
    pub(super) app: Arc<dyn App>,
    pub(super) env: Arc<Env>,
    pub(super) shown: Mutex<Shown>,
    progressed: Notify,
    /// One command at a time; only its holder replaces the active task group.
    commands: AsyncMutex<Option<TaskGroup>>,
    pub(super) wake: Notify,
    told: Mutex<Option<ConnectorStatus>>,
}

pub(super) fn paused(a: &Account, at: i64) -> bool {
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

    pub(super) fn snapshot(&self) -> Option<Account> {
        self.shown.lock().account.clone()
    }

    pub(super) fn closing(&self) -> bool {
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
        let resting = paused(&a, self.env.ctx.now());
        status.state = if resting { ConnectorState::Paused } else { ConnectorState::Connected };
        status.paused_until = resting.then_some(a.paused_until);
        status.user = Some(short_id(&a.user));
        status.last_inbound = (a.last_inbound != 0).then_some(a.last_inbound);
        status
    }

    pub async fn status(&self) -> ConnectorStatus {
        let pending = self.env.ctx.service.connector.count_pending(self.id()).await.unwrap_or(0);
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
        if self.env.ctx.live.upsert_connector(status) {
            self.env.ctx.mark_dirty(SliceMask::COLLAB);
        }
    }

    pub(super) async fn tell(&self) {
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

    pub(super) async fn set_err(&self, e: impl Into<String>) {
        if self.record_err(e) {
            self.tell().await;
        }
    }

    pub(super) async fn clear_transient_err(&self) {
        let now_ms = self.env.ctx.now();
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

    pub(super) async fn reload(&self) -> Result<(), ApiError> {
        self.reload_with_err(None).await
    }

    /// Updates account and error under one lock so observers never see a torn status (e.g. `paused` with empty `error`).
    pub(super) async fn reload_with_err(&self, err: Option<String>) -> Result<(), ApiError> {
        let account = self.env.ctx.service.connector.account(self.id()).await.map_err(internal_db)?.map(Account::from);
        self.apply_loaded(account, err).await;
        Ok(())
    }

    /// Whether the pause was kept.
    pub(super) async fn pause(&self) -> bool {
        let until = self.env.ctx.now() + STALE_PAUSE_MS;
        match self.env.ctx.service.connector.pause(self.id(), Some(until)).await.map_err(internal_db) {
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

    pub(super) fn wake(&self) {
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
        let at = self.env.ctx.now();
        match self
            .env
            .ctx
            .service
            .connector
            .add_outgoing(self.id(), message_id, &pieces, at)
            .await
            .map_err(internal_db)
        {
            Ok(()) if !pieces.is_empty() => self.changed().await,
            Ok(()) => {}
            Err(e) => self.set_err(e.message).await,
        }
    }

    /// A personal notification or scheduled digest pushed directly to the linked peer.
    pub async fn offer_notification(self: &Arc<Self>, message_id: &str, body: &str, at: i64) {
        self.offer_notification_at(message_id, body, None, at, at).await;
    }

    /// A personal notification or scheduled digest scheduled in `connector_outbox` for `available_at`.
    pub async fn offer_notification_at(self: &Arc<Self>, message_id: &str, body: &str, meta: Option<&str>, created_at: i64, available_at: i64) {
        if self.snapshot().filter(|a| !a.user.is_empty()).is_none() {
            return;
        }
        let pieces = split_text(body, self.app.max_chars());
        match self
            .env
            .ctx
            .service
            .connector
            .add_outgoing_once_at(self.id(), message_id, &pieces, meta, created_at, available_at)
            .await
            .map_err(internal_db)
        {
            Ok(true) => self.changed().await,
            Ok(false) => {}
            Err(e) => self.set_err(e.message).await,
        }
    }

    /// Withdraws one specific pending push message by exact `message_id`.
    pub async fn withdraw_push_message(self: &Arc<Self>, message_id: &str) {
        if self.env.ctx.service.connector.withdraw(message_id).await.is_ok() {
            self.tell().await;
        }
    }

    /// Withdraws all pending outgoing rows whose `message_id` starts with `prefix` in a single SQL statement.
    pub async fn withdraw_prefix(self: &Arc<Self>, prefix: &str) {
        if let Ok(rows) = self.env.ctx.service.connector.withdraw_by_prefix(self.id(), prefix).await
            && rows > 0
        {
            self.tell().await;
        }
    }

    /// Explicitly bound channel id (`None` means default channel).
    pub fn bound_channel_id(&self) -> Option<String> {
        self.snapshot().and_then(|a| a.channel)
    }

    /// Prepares pending outgoing batches asynchronously.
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
                    .ctx
                    .service
                    .connector
                    .connect(
                        self.id(),
                        linked.keys.expose(),
                        &linked.user,
                        pair.as_deref(),
                        self.env.ctx.now(),
                        &t("server.connector.switched", &[]),
                    )
                    .await
                    .map_err(internal_db);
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
            let gone = self
                .env
                .ctx
                .service
                .connector
                .disconnect(self.id(), &t("server.connector.disconnected", &[]))
                .await
                .map_err(internal_db);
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
        self.env.ctx.service.connector.set_channel(self.id(), channel).await.map_err(internal_db)?;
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
    use std::sync::Arc;
    use std::sync::atomic::AtomicBool;
    use std::time::Duration;

    use v_core::core::time::ManualClock;
    use v_core::queue::outbox::DEFAULT_OUTBOX_LEASE_MS;
    use v_core::sync::CancellationToken;
    use v_core::sync::Mutex;
    use vibevalley_protocol::{ApiError, ConnectorID, ConnectorLogin};

    use super::*;
    use crate::connector::adapter::{AppFailed, BoxFuture, ConnectorHost, FailedKind, InboundDispatch, InboundHandled, Linked, LoginIo, Receiving};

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

    async fn test_connector_ctx(dir: &std::path::Path) -> Arc<Context> {
        let service = crate::service::Service::open(dir).await.unwrap();
        Context::test_with_clock(service, Arc::new(ManualClock::new(1_700_000_000_000)))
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
            let dir = tempfile::tempdir().unwrap();
            let ctx = test_connector_ctx(dir.path()).await;
            let store = &ctx.service.connector;
            let env = Arc::new(Env {
                ctx: ctx.clone(),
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
            store.connect(channel, "{}", "peer-1", None, 1_000, "retired").await.unwrap();
            bridge.load().await;

            // Queue 19 pending review notifications (simulating legacy repeated-title bodies + deduplicated bodies).
            for n in 83..102 {
                let body = format!("【待你验收 · #{n} [UX/工作区] 工单标题 {n}】\n[UX/工作区] 工单标题 {n}\n\n请在工作台验收或回复意见。");
                store
                    .add_outgoing_once(channel, &format!("push:run:reviewing:r-{n}"), &[body], 2_000 + n)
                    .await
                    .unwrap();
            }
            assert_eq!(store.count_pending(channel).await.unwrap(), 19);

            let cancel = CancellationToken::new();
            assert!(bridge.drain(true, &cancel).await);
            assert_eq!(store.count_pending(channel).await.unwrap(), 0);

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
        let dir = tempfile::tempdir().unwrap();
        let ctx = test_connector_ctx(dir.path()).await;
        let store = &ctx.service.connector;
        let env = Arc::new(Env {
            ctx: ctx.clone(),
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
        store.connect(ConnectorID::Weixin, "{}", "peer-1", None, 1_000, "ctx-1").await.unwrap();
        bridge.load().await;

        for n in 1..=12 {
            let body = format!("【待你验收 · #{n} [UX/微信] 工单标题 {n}】\n[UX/微信] 工单标题 {n}\n\n请在工作台验收或回复意见。");
            store
                .add_outgoing_once(ConnectorID::Weixin, &format!("push:run:reviewing:r-{n}"), &[body], 2_000 + n)
                .await
                .unwrap();
        }
        assert_eq!(store.count_pending(ConnectorID::Weixin).await.unwrap(), 12);

        let cancel = CancellationToken::new();
        // First drain sends chunks 1 and 2, then hits Restricted on chunk 3.
        assert!(!bridge.drain(true, &cancel).await);
        let sent_first = app.sent.lock().clone();
        assert_eq!(sent_first.len(), 2, "chunks 1 and 2 must be sent before chunk 3 fails");
        let remaining_after_first = store.count_pending(ConnectorID::Weixin).await.unwrap();
        assert!(
            remaining_after_first > 0 && remaining_after_first < 12,
            "chunks 1 and 2 must already be acknowledged as sent (remaining={remaining_after_first})"
        );

        // User reactivates WeChat: second drain sends only the remaining unsent items without resending #1.
        *app.fail_on_call.lock() = None;
        assert!(bridge.drain(true, &cancel).await);
        assert_eq!(store.count_pending(ConnectorID::Weixin).await.unwrap(), 0);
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
