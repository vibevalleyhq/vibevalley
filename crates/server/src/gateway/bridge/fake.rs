//! A server for building views without the real one.
//!
//! Backed by a `RwLock<SliceBundle>` plus 6 independent [`SliceFeed`]s.
//! [`FakeServer::from_dir`] reads `state.json` (a [`SliceBundle`]) and
//! `responses.json` (`{ "<op>": <data> }`, or a whole envelope when the value
//! has a `bizCode`). Views drive it with calls too:
//!
//! - `fake.setBundle` / `fake.setState` `{ bundle | state }` swaps the bundle,
//! - `fake.live` `{ event }` sends a `LiveEvent`,
//! - `fake.emit` `{ name, event }` / `fake.end` `{ name }` drive subscriptions,
//! - `fake.respond` `{ op, data }` sets a canned answer,
//! - `fake.calls` lists the calls received so far.
//!
//! `health` answers ok; other ops answer their canned response or
//! `RouteNotFound`. Subscriptions of any name are accepted except
//! `fake.refuse` (refused with `ChannelNotFound`).

use std::collections::HashMap;
use std::path::Path;
use std::sync::Arc;

use serde_json::{Value, json};
use tokio::sync::broadcast;
use v_core::sync::CancellationToken;
use v_core::sync::{Mutex, RwLock};
use vibevalley_protocol::{SliceBundle, SliceKind};

use crate::context::{SliceFeed, SliceSubscription, bridge_live_receiver};
use crate::gateway::api::{BizCode, CallerContext, ClientIdentity, Envelope, LiveEvent, Server, refusal};

struct FakeFeeds {
    board: SliceFeed,
    sessions: SliceFeed,
    collab: SliceFeed,
    inbox: SliceFeed,
    ops: SliceFeed,
    farm: SliceFeed,
}

impl FakeFeeds {
    fn new(bundle: &SliceBundle) -> Self {
        Self {
            board: SliceFeed::from_value(SliceKind::Board, bundle.board.seq, &bundle.board),
            sessions: SliceFeed::from_value(SliceKind::Sessions, bundle.sessions.seq, &bundle.sessions),
            collab: SliceFeed::from_value(SliceKind::Collab, bundle.collab.seq, &bundle.collab),
            inbox: SliceFeed::from_value(SliceKind::Inbox, bundle.inbox.seq, &bundle.inbox),
            ops: SliceFeed::from_value(SliceKind::Ops, bundle.ops.seq, &bundle.ops),
            farm: SliceFeed::from_value(SliceKind::Farm, bundle.farm.seq, &bundle.farm),
        }
    }

    fn replace_and_publish(&self, bundle: &SliceBundle) -> usize {
        self.board.publish_value(bundle.board.seq, &bundle.board);
        self.sessions.publish_value(bundle.sessions.seq, &bundle.sessions);
        self.collab.publish_value(bundle.collab.seq, &bundle.collab);
        self.inbox.publish_value(bundle.inbox.seq, &bundle.inbox);
        self.ops.publish_value(bundle.ops.seq, &bundle.ops);
        self.farm.publish_value(bundle.farm.seq, &bundle.farm);
        self.board.watcher_count()
            + self.sessions.watcher_count()
            + self.collab.watcher_count()
            + self.inbox.watcher_count()
            + self.ops.watcher_count()
            + self.farm.watcher_count()
    }
}

#[derive(Default)]
struct Inner {
    responses: HashMap<String, Value>,
    calls: Vec<(String, Value)>,
    last_client: Option<ClientIdentity>,
    subs: HashMap<u64, (String, tokio::sync::mpsc::Sender<Value>)>,
    next_sub: u64,
}

#[derive(Clone)]
pub struct FakeServer {
    bundle: Arc<RwLock<SliceBundle>>,
    feeds: Arc<FakeFeeds>,
    live: broadcast::Sender<LiveEvent>,
    inner: Arc<Mutex<Inner>>,
}

impl Default for FakeServer {
    fn default() -> Self {
        Self::new()
    }
}

/// VibeValley's empty [`SliceBundle`] at `seq`.
pub fn empty_bundle(seq: i64) -> SliceBundle {
    vibevalley_core::empty_slice_bundle(seq)
}

/// Typed error returned when loading fake server fixture files (`state.json` / `responses.json`).
#[derive(Debug, thiserror::Error)]
pub enum FixtureError {
    #[error("{file}: {source}")]
    Read {
        file: &'static str,
        #[source]
        source: std::io::Error,
    },
    #[error("{file}: {source}")]
    Parse {
        file: &'static str,
        #[source]
        source: serde_json::Error,
    },
}

impl v_core::core::fault::Reportable for FixtureError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        match self {
            Self::Read { .. } => v_core::core::fault::ErrorClass::Internal,
            Self::Parse { .. } => v_core::core::fault::ErrorClass::InvalidInput,
        }
    }
}

impl FakeServer {
    pub fn new() -> FakeServer {
        Self::from_bundle(empty_bundle(0))
    }

    pub fn from_bundle(bundle: SliceBundle) -> FakeServer {
        let feeds = Arc::new(FakeFeeds::new(&bundle));
        let (live, _rx) = broadcast::channel(512);
        FakeServer {
            bundle: Arc::new(RwLock::new(bundle)),
            feeds,
            live,
            inner: Arc::new(Mutex::new(Inner::default())),
        }
    }

    /// Builds a fake server from optional `state.json` and `responses.json` contents.
    pub fn from_fixture_strs(state_json: Option<&str>, responses_json: Option<&str>) -> Result<FakeServer, FixtureError> {
        let bundle = match state_json {
            Some(text) => serde_json::from_str::<SliceBundle>(text).map_err(|source| FixtureError::Parse { file: "state.json", source })?,
            None => empty_bundle(0),
        };
        let fake = FakeServer::from_bundle(bundle);
        if let Some(text) = responses_json {
            let value: Value = serde_json::from_str(text).map_err(|source| FixtureError::Parse {
                file: "responses.json",
                source,
            })?;
            if let Value::Object(map) = value {
                fake.inner.lock().responses.extend(map);
            }
        }
        Ok(fake)
    }

    /// Reads `state.json` (a [`SliceBundle`]) and `responses.json` from `dir` when present.
    pub async fn from_dir(dir: &Path) -> Result<FakeServer, FixtureError> {
        let state = match tokio::fs::read_to_string(dir.join("state.json")).await {
            Ok(text) => Some(text),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => None,
            Err(source) => return Err(FixtureError::Read { file: "state.json", source }),
        };
        let responses = match tokio::fs::read_to_string(dir.join("responses.json")).await {
            Ok(text) => Some(text),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => None,
            Err(source) => {
                return Err(FixtureError::Read {
                    file: "responses.json",
                    source,
                });
            }
        };
        Self::from_fixture_strs(state.as_deref(), responses.as_deref())
    }

    /// Replaces the backing [`SliceBundle`] and notifies every slice watcher.
    /// Returns the total number of active slice watchers notified.
    pub fn swap_bundle(&self, bundle: SliceBundle) -> usize {
        *self.bundle.write() = bundle.clone();
        self.feeds.replace_and_publish(&bundle)
    }

    pub fn bundle_now(&self) -> SliceBundle {
        self.bundle.read().clone()
    }

    pub fn slice_watchers(&self, slice: SliceKind) -> usize {
        match slice {
            SliceKind::Board => self.feeds.board.watcher_count(),
            SliceKind::Sessions => self.feeds.sessions.watcher_count(),
            SliceKind::Collab => self.feeds.collab.watcher_count(),
            SliceKind::Inbox => self.feeds.inbox.watcher_count(),
            SliceKind::Ops => self.feeds.ops.watcher_count(),
            SliceKind::Farm => self.feeds.farm.watcher_count(),
        }
    }

    pub fn push_live(&self, event: LiveEvent) {
        let _ = self.live.send(event);
    }

    pub fn live_watchers(&self) -> usize {
        self.live.receiver_count()
    }

    pub fn emit(&self, name: &str, event: Value) {
        self.inner.lock().subs.retain(|_, (n, tx)| {
            if n != name {
                return true;
            }
            match tx.try_send(event.clone()) {
                Ok(()) => true,
                Err(tokio::sync::mpsc::error::TrySendError::Full(_)) => {
                    tracing::warn!(subscription = name, "fake server subscription buffer full; disconnecting slow consumer");
                    false
                }
                Err(tokio::sync::mpsc::error::TrySendError::Closed(_)) => false,
            }
        });
    }

    /// Ends every subscription of `name` (drops its sender).
    pub fn end(&self, name: &str) {
        self.inner.lock().subs.retain(|_, (n, _)| n != name);
    }

    pub fn respond(&self, op: &str, data: Value) {
        self.inner.lock().responses.insert(op.to_string(), data);
    }

    pub fn calls(&self) -> Vec<(String, Value)> {
        self.inner.lock().calls.clone()
    }

    pub fn last_client(&self) -> Option<ClientIdentity> {
        self.inner.lock().last_client.clone()
    }

    pub fn subscriber_count(&self) -> usize {
        self.inner.lock().subs.len()
    }

    pub fn call_sync(&self, op: &str, payload: Value) -> Envelope {
        self.call_with_sync(&CallerContext::local(), op, payload)
    }

    pub fn call_with_sync(&self, ctx: &CallerContext, op: &str, payload: Value) -> Envelope {
        {
            let mut inner = self.inner.lock();
            inner.calls.push((op.to_string(), payload.clone()));
            if let Some(client) = &ctx.client {
                inner.last_client = Some(client.clone());
            }
        }
        let name = |key: &str| payload[key].as_str().unwrap_or_default().to_string();
        match op {
            "health" => Envelope::ok(json!({ "ok": true, "version": "fake" })),
            "fake.setBundle" | "fake.setState" => {
                let raw = if payload.get("bundle").is_some() {
                    payload["bundle"].clone()
                } else {
                    payload["state"].clone()
                };
                match serde_json::from_value::<SliceBundle>(raw) {
                    Ok(mut bundle) => {
                        let next_seq = self.bundle_now().seq + 1;
                        if bundle.seq <= self.bundle_now().seq {
                            bundle.seq = next_seq;
                            bundle.board.seq = next_seq;
                            bundle.sessions.seq = next_seq;
                            bundle.collab.seq = next_seq;
                            bundle.inbox.seq = next_seq;
                            bundle.ops.seq = next_seq;
                            bundle.farm.seq = next_seq;
                        }
                        self.swap_bundle(bundle);
                        Envelope::void()
                    }
                    Err(e) => refusal(BizCode::InvalidInput, format!("not a SliceBundle: {e}")),
                }
            }
            "fake.live" => match serde_json::from_value::<LiveEvent>(payload["event"].clone()) {
                Ok(event) => {
                    self.push_live(event);
                    Envelope::void()
                }
                Err(e) => refusal(BizCode::InvalidInput, format!("not a LiveEvent: {e}")),
            },
            "fake.emit" => {
                self.emit(&name("name"), payload["event"].clone());
                Envelope::void()
            }
            "fake.end" => {
                self.end(&name("name"));
                Envelope::void()
            }
            "fake.respond" => {
                self.respond(&name("op"), payload["data"].clone());
                Envelope::void()
            }
            "fake.calls" => Envelope::ok(json!(
                self.calls()
                    .into_iter()
                    .map(|(op, payload)| json!({ "op": op, "payload": payload }))
                    .collect::<Vec<_>>()
            )),
            _ => match self.inner.lock().responses.get(op).cloned() {
                Some(v) if v.get("bizCode").is_some() => {
                    serde_json::from_value(v).unwrap_or_else(|e| refusal(BizCode::InternalError, format!("bad canned envelope for {op}: {e}")))
                }
                Some(v) => Envelope::ok(v),
                None => refusal(BizCode::RouteNotFound, format!("the fake server has no answer for {op}")),
            },
        }
    }

    pub fn slice_snapshot(&self, slice: SliceKind) -> Value {
        serde_json::from_str(&self.slice_snapshot_json(slice)).unwrap_or(Value::Null)
    }

    #[allow(clippy::result_large_err)]
    pub fn subscribe_sync(&self, name: &str, _payload: Value) -> Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope> {
        if name == "fake.refuse" {
            return Err(refusal(BizCode::ChannelNotFound, "no such channel"));
        }
        let (tx, rx) = tokio::sync::mpsc::channel(crate::context::live::DEFAULT_SUBSCRIPTION_CAPACITY);
        let mut inner = self.inner.lock();
        inner.next_sub += 1;
        let id = inner.next_sub;
        inner.subs.insert(id, (name.to_string(), tx));
        Ok((id, rx))
    }
}

impl Server for FakeServer {
    fn call_with_raw(self: Arc<Self>, ctx: CallerContext, op: String, payload: Value) -> crate::gateway::api::BoxFuture<'static, Envelope> {
        Box::pin(async move { self.call_with_sync(&ctx, &op, payload) })
    }

    fn slice_snapshot_json(&self, slice: SliceKind) -> Arc<str> {
        match slice {
            SliceKind::Board => self.feeds.board.snapshot_json(),
            SliceKind::Sessions => self.feeds.sessions.snapshot_json(),
            SliceKind::Collab => self.feeds.collab.snapshot_json(),
            SliceKind::Inbox => self.feeds.inbox.snapshot_json(),
            SliceKind::Ops => self.feeds.ops.snapshot_json(),
            SliceKind::Farm => self.feeds.farm.snapshot_json(),
        }
    }

    fn subscribe_slice(&self, slice: SliceKind) -> Option<SliceSubscription> {
        Some(match slice {
            SliceKind::Board => self.feeds.board.subscribe(),
            SliceKind::Sessions => self.feeds.sessions.subscribe(),
            SliceKind::Collab => self.feeds.collab.subscribe(),
            SliceKind::Inbox => self.feeds.inbox.subscribe(),
            SliceKind::Ops => self.feeds.ops.subscribe(),
            SliceKind::Farm => self.feeds.farm.subscribe(),
        })
    }

    fn live(&self) -> tokio::sync::mpsc::Receiver<LiveEvent> {
        bridge_live_receiver(self.live.subscribe(), CancellationToken::new())
    }

    fn subscribe_live(&self) -> Option<broadcast::Receiver<LiveEvent>> {
        Some(self.live.subscribe())
    }

    fn subscribe_with_raw(
        self: Arc<Self>,
        _ctx: CallerContext,
        name: String,
        payload: Value,
    ) -> crate::gateway::api::BoxFuture<'static, Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope>> {
        Box::pin(async move { self.subscribe_sync(&name, payload) })
    }

    fn unsubscribe(&self, id: u64) {
        self.inner.lock().subs.remove(&id);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn regression_farm_fixture_is_a_complete_slice_bundle() {
        let bundle: SliceBundle = serde_json::from_str(include_str!("../../../fixtures/farm/state.json")).unwrap();
        for issue in &bundle.board.issues {
            if issue.status == vibevalley_protocol::IssueStatus::InProgress {
                let session = issue.latest_session_id().expect("a working issue has a worker execution");
                assert!(bundle.sessions.sessions.iter().any(|worker| &worker.id == session));
            }
        }
        let responses: Value = serde_json::from_str(include_str!("../../../fixtures/farm/responses.json")).unwrap();
        let _: vibevalley_protocol::AchievementList = serde_json::from_value(responses["game.achievement.list"].clone()).unwrap();
    }

    #[test]
    fn canned_answers_and_driving_calls() {
        let fake = FakeServer::new();
        assert_eq!(fake.call_sync("issue.list", json!({})).biz_code, 100005);
        fake.call_sync("fake.respond", json!({ "op": "issue.list", "data": [1, 2] }));
        assert_eq!(fake.call_sync("issue.list", json!({})).data, Some(json!([1, 2])));
        fake.respond("issue.create", json!({ "bizCode": 300002, "message": "no" }));
        assert_eq!(fake.call_sync("issue.create", json!({})).biz_code, 300002);
        fake.call_sync("fake.setBundle", json!({ "bundle": empty_bundle(0) }));
        assert_eq!(fake.bundle_now().seq, 1);
        assert_eq!(fake.slice_snapshot(SliceKind::Board)["seq"], 1);
        let live = fake.call_sync("fake.live", json!({ "event": { "type": "notice", "at": 1, "level": "info", "text": "hi" } }));
        assert_eq!(live.biz_code, 0, "{live:?}");
        assert_eq!(fake.call_sync("fake.live", json!({ "event": { "type": "bogus" } })).biz_code, 100001);
        let calls = fake.call_sync("fake.calls", Value::Null).data.unwrap();
        assert_eq!(calls.as_array().unwrap().len(), 8, "fake.calls counts itself");
    }

    #[tokio::test]
    async fn from_dir_reads_fixtures() {
        let dir = std::env::temp_dir().join(format!("vibevalley-bridge-fake-{}", std::process::id()));
        tokio::fs::create_dir_all(&dir).await.unwrap();
        let mut bundle = empty_bundle(7);
        bundle.board.issues.push(vibevalley_protocol::Issue::new("i1", 1, "Demo", 1));
        tokio::fs::write(dir.join("state.json"), serde_json::to_string(&bundle).unwrap()).await.unwrap();
        tokio::fs::write(dir.join("responses.json"), r#"{"repo.list": [{"id": "r"}]}"#).await.unwrap();
        let fake = FakeServer::from_dir(&dir).await.unwrap();
        assert_eq!(fake.slice_snapshot(SliceKind::Board)["issues"][0]["id"], "i1");
        assert_eq!(fake.call_sync("repo.list", Value::Null).data.unwrap()[0]["id"], "r");
        tokio::fs::remove_dir_all(&dir).await.unwrap();
    }
}
