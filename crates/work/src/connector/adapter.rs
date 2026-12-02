//! What a chat app is to the bridge: it signs an account in, hands over what
//! the user says there, and takes the farm's words out. Each app keeps its
//! own typed keys; the bridge holds them sealed, as one `Secret`.

use std::future::Future;
use std::pin::Pin;
use std::time::Duration;

use parking_lot::Mutex;
use serde::Serialize;
use serde::de::DeserializeOwned;
use tokio_util::sync::CancellationToken;
use vibevalley_core::SliceMask;
use vibevalley_i18n::t;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, ConnectorID, ConnectorLogin, ConnectorState, ConnectorStatus, Secret};

use crate::store_types::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};

/// Authenticated inbound message delivered by a paired IM peer to the host.
#[derive(Debug, Clone)]
pub struct InboundDispatch {
    pub connector: ConnectorID,
    pub inbound_id: String,
    pub text: String,
    pub send_key: String,
    pub quoted_message_id: Option<String>,
    pub bound_channel_id: Option<String>,
}

/// Outcome returned by [`ConnectorHost::handle_inbound`] for the bridge to persist/send.
#[derive(Debug, Clone, Default)]
pub struct InboundHandled {
    /// Farm message id recorded as delivered (when posted to a channel).
    pub delivered_id: Option<String>,
    /// Immediate receipt text sent back to the external IM peer (e.g. quote-reply action outcome).
    pub reply_text: Option<String>,
    /// Exact pending push message ids to withdraw from this connector's outbox.
    pub withdraw_messages: Vec<String>,
    /// Prefix of pending push message ids to withdraw (e.g. all pushes for an accepted issue).
    pub withdraw_prefixes: Vec<String>,
}

/// Domain-agnostic host callbacks supplied by the application orchestration layer
/// when opening [`crate::connector::Connector`]. Carries only primitive ids and text —
/// zero `channel`, `issue`, or `runtime` types.
pub trait ConnectorHost: Send + Sync {
    /// Resolves the display name of a bound channel id (`None` = default channel).
    fn channel_name(&self, channel_id: Option<&str>) -> Option<String>;
    /// Checks whether a queued outgoing `message_id` is still unseen/unsettled before sending.
    fn is_outgoing_unseen<'a>(&'a self, message_id: &'a str) -> BoxFuture<'a, Result<bool, ApiError>>;
    /// Handles an authenticated inbound message from a paired IM peer.
    fn handle_inbound<'a>(&'a self, req: InboundDispatch) -> BoxFuture<'a, Result<InboundHandled, ApiError>>;
}

/// Narrow persistence and live-state port decoupling [`crate::connector::Connector`] from SQL and `Context`.
pub trait ConnectorStore: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn upsert_live_connector(&self, status: ConnectorStatus) -> bool;
    fn mark_dirty(&self, mask: SliceMask);

    fn account_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Option<ConnectorAccountRow>, ApiError>>;
    fn connect_async<'a>(
        &'a self,
        id: ConnectorID,
        secrets: &'a str,
        user: &'a str,
        pair_code: Option<&'a str>,
        at: i64,
        retired: &'a str,
    ) -> BoxFuture<'a, Result<(), ApiError>>;
    fn disconnect_async<'a>(&'a self, id: ConnectorID, retired: &'a str) -> BoxFuture<'a, Result<(), ApiError>>;
    fn pause_async(&self, id: ConnectorID, until: Option<i64>) -> BoxFuture<'_, Result<(), ApiError>>;
    fn paired_async<'a>(&'a self, id: ConnectorID, from: &'a str, ext_id: &'a str, reply: &'a str, at: i64) -> BoxFuture<'a, Result<(), ApiError>>;
    fn replied_async<'a>(&'a self, id: ConnectorID, reply: &'a str, at: i64) -> BoxFuture<'a, Result<(), ApiError>>;
    fn set_channel_async<'a>(&'a self, id: ConnectorID, channel: Option<&'a str>) -> BoxFuture<'a, Result<(), ApiError>>;
    fn accept_async<'a>(&'a self, id: ConnectorID, messages: &'a [ConnectorInboundRow], cursor: &'a str, at: i64) -> BoxFuture<'a, Result<bool, ApiError>>;
    fn pending_inbound_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Vec<ConnectorInboundRow>, ApiError>>;
    fn delivered_async<'a>(&'a self, id: ConnectorID, ext: &'a str, message: Option<&'a str>) -> BoxFuture<'a, Result<(), ApiError>>;
    fn add_outgoing_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], at: i64) -> BoxFuture<'a, Result<(), ApiError>>;
    fn add_outgoing_once_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], at: i64) -> BoxFuture<'a, Result<bool, ApiError>>;
    fn pending_outgoing_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Vec<ConnectorOutgoingRow>, ApiError>>;
    fn count_pending_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<i64, ApiError>>;
    fn claim_outgoing_async<'a>(&'a self, rows: &'a [i64], at: i64, lease_ms: i64) -> BoxFuture<'a, Result<bool, ApiError>>;
    fn reclaim_expired_outbox_async(&self, at: i64) -> BoxFuture<'_, Result<u64, ApiError>>;
    fn withdraw_async<'a>(&'a self, message: &'a str) -> BoxFuture<'a, Result<(), ApiError>>;
    fn sent_async<'a>(&'a self, rows: &'a [i64], at: i64, ext: &'a str) -> BoxFuture<'a, Result<(), ApiError>>;
    fn not_sent_async<'a>(&'a self, rows: &'a [i64], error: &'a str) -> BoxFuture<'a, Result<(), ApiError>>;
    fn message_of_ext_async<'a>(&'a self, id: ConnectorID, ext: &'a str) -> BoxFuture<'a, Result<Option<String>, ApiError>>;
    fn prune_async(&self, before: i64) -> BoxFuture<'_, Result<(), ApiError>>;
}

/// Standalone fallback host for tests or detached adapter operation without an orchestration layer.
#[derive(Debug, Default, Clone, Copy)]
pub struct DetachedConnectorHost;

impl ConnectorHost for DetachedConnectorHost {
    fn channel_name(&self, _channel_id: Option<&str>) -> Option<String> {
        None
    }

    fn is_outgoing_unseen<'a>(&'a self, _message_id: &'a str) -> BoxFuture<'a, Result<bool, ApiError>> {
        Box::pin(async { Ok(true) })
    }

    fn handle_inbound<'a>(&'a self, _req: InboundDispatch) -> BoxFuture<'a, Result<InboundHandled, ApiError>> {
        Box::pin(async {
            Ok(InboundHandled {
                reply_text: Some(t("server.connector.reply.noActionPort", &[])),
                ..Default::default()
            })
        })
    }
}

/// One message of the outside chat.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Inbound {
    /// Each is taken once; "" when the app names none.
    pub id: String,
    pub from: String,
    pub text: String,
    /// WeChat's context token, QQ's message id; "" for none.
    pub reply: String,
    /// The app's id of the message this one quotes; "" for none.
    pub quoted: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FailedKind {
    /// The app would not take it now (a closed reply window): tried again later.
    Restricted,
    /// The login is no longer good: the account rests.
    Stale,
    Failed,
}

/// Why an app did not do what it was asked. The message is what the user sees.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AppFailed {
    pub kind: FailedKind,
    pub message: String,
}

impl AppFailed {
    pub fn new(kind: FailedKind, message: impl Into<String>) -> AppFailed {
        AppFailed { kind, message: message.into() }
    }

    pub fn failed(message: impl Into<String>) -> AppFailed {
        AppFailed::new(FailedKind::Failed, message)
    }
}

pub struct Linked<K> {
    pub keys: K,
    /// The user's id in the app; "" until the user pairs by a message.
    pub user: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Progress {
    pub state: ConnectorState,
    /// The code to scan; "" while there is none.
    pub qr: String,
}

pub struct LoginIo<'a> {
    pub progress: &'a (dyn Fn(Progress) + Sync),
    /// The verification code the user typed for this login; "" for none.
    pub code: &'a (dyn Fn() -> String + Sync),
}

/// Takes what the app hands over, and how far it read (a cursor; "" for none).
pub type Accept<'a> = dyn Fn(Vec<Inbound>, String) -> BoxFuture<'a, Result<(), AppFailed>> + Send + Sync + 'a;

pub struct Receiving<'a> {
    pub cursor: String,
    /// Kept durably before it returns: only then may the app consider them taken.
    pub accept: &'a Accept<'a>,
}

/// Boxed `Send` future for dyn-dispatched [`App`] methods.
pub type BoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// One chat app, with its own keys.
pub trait Adapter: Send + Sync + 'static {
    type Keys: Serialize + DeserializeOwned + Send + Sync;
    const ID: ConnectorID;
    /// In UTF-16 units; longer messages are cut.
    const MAX_CHARS: usize;

    fn login(&self, input: &ConnectorLogin, io: &LoginIo<'_>) -> impl Future<Output = Result<Linked<Self::Keys>, AppFailed>> + Send;
    /// Until the connection ends: why it did.
    fn receive(&self, keys: &Self::Keys, io: &Receiving<'_>) -> impl Future<Output = AppFailed> + Send;
    /// The app's id of what was sent; "" when it names none.
    fn send(&self, keys: &Self::Keys, to: &str, text: &str, reply: &str) -> impl Future<Output = Result<String, AppFailed>> + Send;
}

/// An adapter as the bridge holds it: async receive/send, its keys sealed.
pub trait App: Send + Sync {
    fn id(&self) -> ConnectorID;
    fn max_chars(&self) -> usize;
    fn reads(&self, keys: &Secret) -> bool;
    /// Drives login until completion or cancellation (`None` when cancelled).
    fn login<'a>(
        &'a self,
        input: &'a ConnectorLogin,
        io: &'a LoginIo<'a>,
        cancel: &'a CancellationToken,
    ) -> BoxFuture<'a, Option<Result<Linked<Secret>, AppFailed>>>;
    fn receive<'a>(&'a self, keys: &'a Secret, io: &'a Receiving<'a>) -> BoxFuture<'a, AppFailed>;
    fn send<'a>(&'a self, keys: &'a Secret, to: &'a str, text: &'a str, reply: &'a str) -> BoxFuture<'a, Result<String, AppFailed>>;
}

fn unsealed<K: DeserializeOwned>(keys: &Secret) -> Result<K, AppFailed> {
    serde_json::from_str(keys.expose()).map_err(|_| AppFailed::failed(t("server.connector.unreadSecrets", &[])))
}

impl<A: Adapter> App for A {
    fn id(&self) -> ConnectorID {
        A::ID
    }

    fn max_chars(&self) -> usize {
        A::MAX_CHARS
    }

    fn reads(&self, keys: &Secret) -> bool {
        unsealed::<A::Keys>(keys).is_ok()
    }

    fn login<'a>(
        &'a self,
        input: &'a ConnectorLogin,
        io: &'a LoginIo<'a>,
        cancel: &'a CancellationToken,
    ) -> BoxFuture<'a, Option<Result<Linked<Secret>, AppFailed>>> {
        Box::pin(async move {
            let linked = tokio::select! {
                biased;
                _ = cancel.cancelled() => return None,
                done = Adapter::login(self, input, io) => done,
            };
            Some(linked.and_then(|l| {
                let sealed = serde_json::to_string(&l.keys).map_err(|e| AppFailed::failed(e.to_string()))?;
                Ok(Linked {
                    keys: Secret::new(sealed),
                    user: l.user,
                })
            }))
        })
    }

    fn receive<'a>(&'a self, keys: &'a Secret, io: &'a Receiving<'a>) -> BoxFuture<'a, AppFailed> {
        Box::pin(async move {
            let keys = match unsealed::<A::Keys>(keys) {
                Ok(k) => k,
                Err(e) => return e,
            };
            Adapter::receive(self, &keys, io).await
        })
    }

    fn send<'a>(&'a self, keys: &'a Secret, to: &'a str, text: &'a str, reply: &'a str) -> BoxFuture<'a, Result<String, AppFailed>> {
        Box::pin(async move {
            let keys = unsealed::<A::Keys>(keys)?;
            Adapter::send(self, &keys, to, text, reply).await
        })
    }
}

/// Shared `reqwest::Client` reused across connector calls via `vibevalley_kit::net::outbound::pooled_client`.
pub fn client() -> Result<reqwest::Client, AppFailed> {
    vibevalley_kit::net::outbound::pooled_client().cloned().map_err(AppFailed::failed)
}

struct CachedToken {
    of: String,
    token: String,
    until: i64,
}

/// Caches one active credential-scoped token until 60 s before expiry.
#[derive(Default)]
pub(super) struct TokenCache(Mutex<Option<CachedToken>>);

impl TokenCache {
    pub(super) fn get(&self, of: &str, at: i64) -> Option<String> {
        self.0.lock().as_ref().filter(|c| c.of == of && c.until > at).map(|c| c.token.clone())
    }

    pub(super) fn put(&self, of: String, token: String, at: i64, ttl_seconds: i64) {
        *self.0.lock() = Some(CachedToken {
            of,
            token,
            until: at + (ttl_seconds - 60) * 1000,
        });
    }
}

/// `work` with a deadline; past it, what `late` says.
pub async fn timed<T>(within: Duration, late: impl FnOnce() -> AppFailed, work: impl Future<Output = Result<T, AppFailed>>) -> Result<T, AppFailed> {
    match tokio::time::timeout(within, work).await {
        Ok(done) => done,
        Err(_) => Err(late()),
    }
}

/// A vendor's id that may come as a 64-bit number or as text: kept as text.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct VendorId(pub String);

impl<'de> serde::Deserialize<'de> for VendorId {
    fn deserialize<D: serde::Deserializer<'de>>(d: D) -> Result<VendorId, D::Error> {
        #[derive(serde::Deserialize)]
        #[serde(untagged)]
        enum Raw {
            Text(String),
            Unsigned(u64),
            Signed(i64),
        }
        Ok(VendorId(match Raw::deserialize(d)? {
            Raw::Text(s) => s,
            Raw::Unsigned(n) => n.to_string(),
            Raw::Signed(n) => n.to_string(),
        }))
    }
}
