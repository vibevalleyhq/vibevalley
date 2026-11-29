use std::sync::Arc;
use std::time::Instant;

use gpui::Context;
use serde_json::{Value, json};
use tokio::sync::watch;
use vibevalley_protocol::{BoardSlice, CollabSlice, FarmFrame, InboxSlice, SessionsSlice};
use vibevalley_server::gateway::bridge::Server;

use crate::hosted::BridgeHub;

use super::{DioramaView, SceneState};

/// One typed slice update for the diorama, shared with the server's feed (no JSON in between).
pub(super) enum DioramaSlice {
    Farm(Arc<FarmFrame>),
    Board(Arc<BoardSlice>),
    Sessions(Arc<SessionsSlice>),
    Inbox(Arc<InboxSlice>),
    Collab(Arc<CollabSlice>),
}

/// The five typed slice feeds the diorama draws from; a feed the server cannot
/// provide, or one that closed, is `None`.
pub(super) struct DioramaFeeds {
    farm: Option<watch::Receiver<Arc<FarmFrame>>>,
    board: Option<watch::Receiver<Arc<BoardSlice>>>,
    sessions: Option<watch::Receiver<Arc<SessionsSlice>>>,
    inbox: Option<watch::Receiver<Arc<InboxSlice>>>,
    collab: Option<watch::Receiver<Arc<CollabSlice>>>,
}

impl DioramaFeeds {
    /// Waits for a late-starting server, then subscribes to the five typed feeds.
    pub(super) async fn subscribe(server: &dyn Server) -> Self {
        if let Some(ready) = server.ready_async() {
            ready.await;
        }
        Self {
            farm: server.subscribe_farm_typed(),
            board: server.subscribe_board_typed(),
            sessions: server.subscribe_sessions_typed(),
            inbox: server.subscribe_inbox_typed(),
            collab: server.subscribe_collab_typed(),
        }
    }

    pub(super) fn is_empty(&self) -> bool {
        self.farm.is_none() && self.board.is_none() && self.sessions.is_none() && self.inbox.is_none() && self.collab.is_none()
    }

    /// Current value of every present feed, marked seen. The farm's one-shot
    /// effects are dropped so a re-attached view does not replay old sounds.
    pub(super) fn current(&mut self) -> Vec<DioramaSlice> {
        let mut out = Vec::with_capacity(5);
        if let Some(rx) = self.farm.as_mut() {
            let farm = rx.borrow_and_update().clone();
            let farm = if farm.effects.is_empty() {
                farm
            } else {
                let mut clean = FarmFrame::clone(&farm);
                clean.effects.clear();
                Arc::new(clean)
            };
            out.push(DioramaSlice::Farm(farm));
        }
        if let Some(rx) = self.board.as_mut() {
            out.push(DioramaSlice::Board(rx.borrow_and_update().clone()));
        }
        if let Some(rx) = self.sessions.as_mut() {
            out.push(DioramaSlice::Sessions(rx.borrow_and_update().clone()));
        }
        if let Some(rx) = self.inbox.as_mut() {
            out.push(DioramaSlice::Inbox(rx.borrow_and_update().clone()));
        }
        if let Some(rx) = self.collab.as_mut() {
            out.push(DioramaSlice::Collab(rx.borrow_and_update().clone()));
        }
        out
    }

    /// Next update on any feed; `None` once every feed has closed.
    pub(super) async fn next(&mut self) -> Option<DioramaSlice> {
        while !self.is_empty() {
            let slice = tokio::select! {
                farm = next_value(&mut self.farm) => farm.map(DioramaSlice::Farm),
                board = next_value(&mut self.board) => board.map(DioramaSlice::Board),
                sessions = next_value(&mut self.sessions) => sessions.map(DioramaSlice::Sessions),
                inbox = next_value(&mut self.inbox) => inbox.map(DioramaSlice::Inbox),
                collab = next_value(&mut self.collab) => collab.map(DioramaSlice::Collab),
            };
            if slice.is_some() {
                return slice;
            }
        }
        None
    }
}

/// Next value of one feed; drops the feed and yields `None` when its sender closes,
/// and parks forever when the feed is already gone.
async fn next_value<T>(rx: &mut Option<watch::Receiver<Arc<T>>>) -> Option<Arc<T>> {
    let Some(feed) = rx.as_mut() else {
        return std::future::pending().await;
    };
    if feed.changed().await.is_ok() {
        return Some(feed.borrow_and_update().clone());
    }
    *rx = None;
    None
}

/// Feeds the current value and then every update of the diorama's typed slices
/// to `apply` until it returns `false` or every feed closes.
pub(super) async fn pump_diorama_slices(server: Arc<dyn Server>, mut apply: impl FnMut(DioramaSlice) -> bool) {
    let mut feeds = DioramaFeeds::subscribe(server.as_ref()).await;
    drop(server);
    for slice in feeds.current() {
        if !apply(slice) {
            return;
        }
    }
    while let Some(slice) = feeds.next().await {
        if !apply(slice) {
            break;
        }
    }
}

impl DioramaView {
    pub(super) fn on_scene_ready(&mut self, cx: &mut Context<Self>) {
        if let SceneState::Ready(d) = &mut self.scene {
            if self.frames_seen > 0 {
                d.apply_frame(std::mem::take(&mut self.frame));
                d.phone.feed(&d.frame.inbox, Instant::now());
            }
            if let Some(repo) = self.props["repo"].as_str() {
                d.repo = Some(repo.to_string());
                d.sync_from_frame();
            }
            self.fetch_agents(cx);
        }
    }

    pub(super) fn on_slice(&mut self, slice: DioramaSlice, cx: &mut Context<Self>) {
        self.frames_seen += 1;
        match slice {
            DioramaSlice::Farm(farm) => {
                let farm = Arc::unwrap_or_clone(farm);
                if let SceneState::Ready(d) = &mut self.scene {
                    d.apply_farm(farm);
                } else {
                    self.frame.apply_farm(farm);
                }
            }
            DioramaSlice::Board(board) => {
                let board = Arc::unwrap_or_clone(board);
                if let SceneState::Ready(d) = &mut self.scene {
                    d.apply_board(board);
                } else {
                    self.frame.apply_board(board);
                }
            }
            DioramaSlice::Sessions(sessions) => {
                let sessions = Arc::unwrap_or_clone(sessions);
                if let SceneState::Ready(d) = &mut self.scene {
                    d.apply_sessions(sessions);
                } else {
                    self.frame.apply_sessions(sessions);
                }
            }
            DioramaSlice::Inbox(inbox) => {
                let inbox = Arc::unwrap_or_clone(inbox);
                if let SceneState::Ready(d) = &mut self.scene {
                    d.apply_inbox(inbox);
                    d.phone.feed(&d.frame.inbox, Instant::now());
                } else {
                    self.frame.apply_inbox(inbox);
                }
            }
            DioramaSlice::Collab(collab) => {
                let collab = Arc::unwrap_or_clone(collab);
                if let SceneState::Ready(d) = &mut self.scene {
                    d.apply_collab(collab);
                } else {
                    self.frame.apply_collab(collab);
                }
            }
        }
        cx.notify();
    }

    fn fetch_agents(&mut self, cx: &mut Context<Self>) {
        let server = cx.global::<BridgeHub>().0.server().clone();
        let task = vibevalley_kit::rt::current_or_global_handle().spawn(async move {
            server
                .call_with_async(vibevalley_server::gateway::bridge::CallerContext::local(), "agent.list".into(), json!({}))
                .await
        });
        cx.spawn(async move |this, cx| {
            let Ok(envelope) = task.await else { return };
            let _ = this.update(cx, |v, cx| {
                let agents = match envelope.error() {
                    Some(e) => Err(e.message),
                    None => serde_json::from_value::<Vec<vibevalley_protocol::Agent>>(envelope.data.unwrap_or(Value::Null)).map_err(|err| err.to_string()),
                };
                if let SceneState::Ready(d) = &mut v.scene {
                    match agents {
                        Ok(agents) => d.set_profiles(agents),
                        Err(error) => d.show_toast(error),
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }
}
