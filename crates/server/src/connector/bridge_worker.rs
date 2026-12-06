//! Connector bridge inbound receive loop and durable outbox drain worker.

use std::sync::Arc;
use std::time::Duration;

use tracing::Instrument as _;
use v_core::core::sleep_cancelable;
use v_core::crypt::sha256_hex;
use v_core::queue::outbox::DEFAULT_OUTBOX_LEASE_MS;
use v_core::sync::CancellationToken;
use vibevalley_core::i18n::t;

use super::adapter::{AppFailed, FailedKind, Inbound, InboundDispatch, Receiving};
use super::bridge::{Account, Bridge, DrainBatch, DrainPlan, Held, coalesce_outgoing, inbound_from_row, inbound_to_row, paused, plan_digest_batches};
use super::render::{DIGEST_OVER, adapt_notification, is_pairing, split_text};
use crate::service::internal_db;
use vibevalley_store_sql::store_types::ConnectorInboundRow;

impl Bridge {
    pub(super) async fn prepare_drain(self: &Arc<Self>, late: bool) -> Result<Option<DrainPlan>, ()> {
        let Some(a) = self.snapshot().filter(|a| !a.user.is_empty()) else {
            return Ok(None);
        };
        let id = self.id();
        let store = &self.env.ctx.service.connector;
        let now_ms = self.env.ctx.now();
        if let Err(e) = store.reclaim_expired_outbox(now_ms).await {
            tracing::warn!(connector = %id.as_str(), error = %e, "outbox lease reclaim failed");
        }
        let listed = match store.pending_outgoing_due(id, now_ms).await {
            Ok(l) => l,
            Err(e) => {
                tracing::warn!(connector = %id.as_str(), error = %e, "outbox could not be read");
                return Err(());
            }
        };
        let mut unique_ids = Vec::new();
        let mut seen_ids = std::collections::HashSet::with_capacity(listed.len());
        for row in &listed {
            if seen_ids.insert(row.message.clone()) {
                unique_ids.push(row.message.clone());
            }
        }
        let unseen = match self.env.host.filter_unseen_outgoing(&unique_ids).await {
            Ok(set) => set,
            Err(e) => {
                self.set_err(e.message).await;
                return Err(());
            }
        };
        let mut withdrew_any = false;
        for msg_id in &unique_ids {
            if !unseen.contains(msg_id) {
                if let Err(e) = store.withdraw(msg_id).await.map_err(internal_db) {
                    self.set_err(e.message).await;
                    return Err(());
                }
                withdrew_any = true;
            }
        }
        let pending: Vec<_> = listed.iter().filter(|r| unseen.contains(&r.message)).collect();
        if withdrew_any {
            self.tell().await;
        }
        if paused(&a, self.env.ctx.now()) || pending.is_empty() {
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
    pub(super) async fn drain(self: &Arc<Self>, late: bool, cancel: &CancellationToken) -> bool {
        let DrainPlan { account: a, batches } = match self.prepare_drain(late).await {
            Ok(Some(plan)) => plan,
            Ok(None) => return true,
            Err(()) => return false,
        };
        let lease_ms = self.env.outbox.lease_ms.unwrap_or(DEFAULT_OUTBOX_LEASE_MS);
        let id = self.id();
        let store = &self.env.ctx.service.connector;
        for batch in batches {
            match store.claim_outgoing(&batch.seqs, self.env.ctx.now(), lease_ms).await.map_err(internal_db) {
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
                    let _ = store.not_sent(&batch.seqs, "").await;
                    return false;
                }
                match self.app.send(&a.keys, &a.user, &piece, &a.reply_context).await {
                    Ok(ext) => last_ext = ext,
                    Err(refused) => {
                        if let Err(e) = store.not_sent(&batch.seqs, &refused.message).await {
                            tracing::warn!(connector = %id.as_str(), error = %e, "failed to record unsent outbox batch");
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
            match store.sent(&batch.seqs, self.env.ctx.now(), &last_ext).await.map_err(internal_db) {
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
        Ok(self.env.ctx.service.connector.message_of_ext(self.id(), ext).await?)
    }

    async fn send_reply_receipt(self: &Arc<Self>, inbound_id: &str, receipt: &str, cancel: &CancellationToken) -> Result<(), Held> {
        let pieces = split_text(receipt, self.app.max_chars());
        let receipt_msg_id = format!("push:receipt:{inbound_id}");
        if self
            .env
            .ctx
            .service
            .connector
            .add_outgoing_once(self.id(), &receipt_msg_id, &pieces, self.env.ctx.now())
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
            let store = &self.env.ctx.service.connector;
            if a.user.is_empty() {
                if a.pair_code.is_empty() || !is_pairing(&m.text, &a.pair_code) {
                    Step::Ignore
                } else {
                    store.paired(id, &m.from, &m.id, &m.reply, self.env.ctx.now()).await?;
                    self.shown.lock().account = store.account(id).await?.map(Account::from);
                    Step::Paired(a)
                }
            } else if m.from != a.user {
                Step::Ignore
            } else {
                store.replied(id, &m.reply, self.env.ctx.now()).await?;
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
        let store = &self.env.ctx.service.connector;
        let pending: Vec<Inbound> = store.pending_inbound(id).await?.into_iter().map(inbound_from_row).collect();
        for m in pending {
            if cancel.is_cancelled() {
                break;
            }
            let said = self.got(&m, cancel).await?;
            store.delivered(id, &m.id, said.as_deref()).await?;
        }
        Ok(())
    }

    /// The worker: what came in goes to the farm in order, then what waits goes out; what is held is tried again.
    pub(super) async fn work(self: Arc<Self>, cancel: CancellationToken) {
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
                    let poll = self.env.outbox.poll_interval;
                    match self.env.ctx.service.connector.next_pending_outgoing_at(self.id()).await {
                        Ok(Some(next_at)) => {
                            let delay_ms = next_at.saturating_sub(self.env.ctx.now()).max(1);
                            poll.min(Duration::from_millis(u64::try_from(delay_ms).unwrap_or(u64::MAX)))
                        }
                        _ => poll,
                    }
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
        let at = self.env.ctx.now();
        match self.env.ctx.service.connector.accept(self.id(), &named, &cursor, at).await.map_err(internal_db) {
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
    pub(super) async fn receiving(self: Arc<Self>, cancel: CancellationToken) {
        let id = self.id();
        let span = tracing::debug_span!("connector.bridge", account_id = id.as_str(), role = "receiving");
        async move {
            let mut failures = 0;
            loop {
                let Some(a) = self.snapshot() else { return };
                let now_ms = self.env.ctx.now();
                if paused(&a, now_ms) {
                    if !sleep_cancelable(Duration::from_millis((a.paused_until - now_ms).max(0) as u64), &cancel).await {
                        return;
                    }
                    let resumed = match self.env.ctx.service.connector.pause(id, None).await.map_err(internal_db) {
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
                let cursor = match self.env.ctx.service.connector.account(id).await.map_err(internal_db) {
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
}
