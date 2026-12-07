use std::sync::Arc;
use std::time::Instant;

use gpui::Context;
use serde_json::json;
use tokio::sync::watch;
use vibevalley_protocol::{BoardSlice, CollabSlice, FarmFrame, InboxSlice, SessionsSlice};
use vibevalley_server::gateway::bridge::Server;

use crate::hosted::{BridgeHub, call_server_typed, next_watch};

use super::DioramaView;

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
        if let Some(ready) = server.ready() {
            ready.await;
        }
        Self {
            farm: crate::hosted::watch_typed_slice::<FarmFrame>(server),
            board: crate::hosted::watch_typed_slice::<BoardSlice>(server),
            sessions: crate::hosted::watch_typed_slice::<SessionsSlice>(server),
            inbox: crate::hosted::watch_typed_slice::<InboxSlice>(server),
            collab: crate::hosted::watch_typed_slice::<CollabSlice>(server),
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
                farm = next_watch(&mut self.farm) => farm.map(DioramaSlice::Farm),
                board = next_watch(&mut self.board) => board.map(DioramaSlice::Board),
                sessions = next_watch(&mut self.sessions) => sessions.map(DioramaSlice::Sessions),
                inbox = next_watch(&mut self.inbox) => inbox.map(DioramaSlice::Inbox),
                collab = next_watch(&mut self.collab) => collab.map(DioramaSlice::Collab),
            };
            if slice.is_some() {
                return slice;
            }
        }
        None
    }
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
    pub(super) fn on_slice(&mut self, slice: DioramaSlice, cx: &mut Context<Self>) {
        self.frames_seen += 1;
        match slice {
            DioramaSlice::Farm(farm) => self.scene.apply_farm(farm),
            DioramaSlice::Board(board) => self.scene.apply_board(board),
            DioramaSlice::Sessions(sessions) => self.scene.apply_sessions(sessions),
            DioramaSlice::Inbox(inbox) => {
                self.scene.apply_inbox(inbox);
                self.scene.phone.feed(self.scene.frame.inbox_items(), Instant::now());
            }
            DioramaSlice::Collab(collab) => self.scene.apply_collab(collab),
        }
        cx.notify();
    }

    pub(super) fn fetch_agents(&mut self, cx: &mut Context<Self>) {
        let server = cx.global::<BridgeHub>().0.server().clone();
        let task = v_core::rt::current_or_global_handle().spawn(async move {
            call_server_typed::<Vec<vibevalley_protocol::Agent>>(&server, vibevalley_server::gateway::bridge::CallerContext::local(), "agent.list", json!({}))
                .await
        });
        cx.spawn(async move |this, cx| {
            let Ok(result) = task.await else { return };
            let _ = this.update(cx, |v, cx| {
                match result {
                    Ok(agents) => v.scene.set_profiles(agents),
                    Err(err) => v.scene.show_toast(err.to_string()),
                }
                cx.notify();
            });
        })
        .detach();
    }
}
