use std::time::Duration;

use tokio::sync::broadcast;
use tokio_util::sync::CancellationToken;
use vibevalley_i18n::t;
use vibevalley_protocol::{
    ApiError, BizCode, LiveEvent, Session, SessionChildTranscript, SessionChildTranscriptInput, SessionController, SessionEventListInput, SessionEventPage,
    SessionOpenWorkspaceInput, SessionRespondInteractionInput, SessionRespondPermissionInput, SessionSendInput, SessionSetConfigInput, SessionWatchEvent,
    SessionWatchPayload, SessionWorkspace, SliceKind,
};
use vibevalley_runtime::oar::{ControlAction, ControlStatus};

use super::engine::SessionEngine;
use super::types::{helper_ref, session_error};
use crate::context::feed::SliceSubscription;
use crate::storage::Storage;

const WATCH_HISTORY_LIMIT: usize = 2_000;

fn send_watch_event<T: serde::Serialize>(sink: &crate::context::Sink, event: &T) -> bool {
    sink.send(event)
}

/// A session as its endpoints answer it: with the telemetry the sessions slice shows too.
fn settled(mut session: Session) -> Session {
    session.telemetry = vibevalley_core::settled_session_telemetry(&session);
    session
}

fn watch_stopped(sink: &crate::context::Sink) -> bool {
    sink.stopped() || sink.events.is_closed()
}

impl SessionEngine {
    pub(crate) async fn list_endpoint_async(&self, profile: Option<String>, controller: Option<SessionController>) -> Result<Vec<Session>, ApiError> {
        let profile = profile.unwrap_or_default();
        let all = self.sessions_with_telemetry_async().await.map_err(session_error)?;
        let mut out: Vec<_> = all
            .into_iter()
            .filter(|x| (profile.is_empty() || x.profile_id() == Some(profile.as_str())) && controller.is_none_or(|c| x.controller == c))
            .map(settled)
            .collect();
        out.sort_by_key(|s| std::cmp::Reverse(s.hired_at));
        Ok(out)
    }

    pub(crate) async fn get_endpoint_async(&self, id: &str) -> Result<Session, ApiError> {
        self.session_with_telemetry_async(id).await.map(settled).ok_or_else(|| helper_ref(id))
    }

    pub(crate) async fn event_list_endpoint_async(&self, input: &SessionEventListInput) -> Result<SessionEventPage, ApiError> {
        let Some(tr) = &self.0.trajectory else {
            return Ok(SessionEventPage::default());
        };
        Ok(tr.events_page_async(input).await.unwrap_or_default())
    }

    /// Aborts any active turn on a live session and returns its current snapshot.
    pub async fn stop_async(&self, id: &str) -> Result<Session, ApiError> {
        let Some(session) = self.session_async(id).await.filter(|s| self.is_live(&s.id)) else {
            return Err(helper_ref(id));
        };
        if session.phase.is_working() {
            let _ = self.abort_turn_async(&session.id).await;
        }
        Ok(session)
    }

    pub(crate) async fn open_workspace_endpoint_async(&self, input: SessionOpenWorkspaceInput) -> Result<SessionWorkspace, ApiError> {
        self.open_workspace_async(input).await.map_err(session_error)
    }

    pub(crate) async fn close_workspace_endpoint_async(&self, id: &str) -> Result<(), ApiError> {
        self.close_workspace_async(id).await;
        Ok(())
    }

    pub(crate) async fn send_workspace_endpoint_async(
        &self,
        input: SessionSendInput,
        storage: Option<&Storage>,
        trace_id: Option<u64>,
    ) -> Result<Session, ApiError> {
        self.send_workspace_with_trace_async(input, storage, trace_id).await.map_err(session_error)
    }

    pub(crate) async fn respond_permission_endpoint_async(&self, input: SessionRespondPermissionInput) -> Result<(), ApiError> {
        self.respond_permission_async(input).await.map_err(session_error)
    }

    pub(crate) async fn respond_interaction_endpoint_async(&self, input: SessionRespondInteractionInput) -> Result<(), ApiError> {
        self.respond_interaction_async(input).await.map_err(session_error)
    }

    pub(crate) async fn set_config_endpoint_async(&self, input: SessionSetConfigInput) -> Result<SessionWorkspace, ApiError> {
        self.set_workspace_config_async(input).await.map_err(session_error)
    }

    pub(crate) async fn child_transcript_endpoint_async(&self, input: SessionChildTranscriptInput) -> Result<SessionChildTranscript, ApiError> {
        self.read_child_transcript_async(input).await.map_err(session_error)
    }

    pub(crate) async fn compact_live_async(&self, id: &str) -> Result<(), ApiError> {
        let Some(agent) = self.live_agent(id) else {
            return Err(ApiError::new(BizCode::SessionRefused, t("server.session.workspace.notLive", &[])));
        };
        let key = format!("compact-{}", uuid::Uuid::now_v7());
        let outcome = agent
            .control(ControlAction::Compact, "", &key, &key)
            .await
            .map_err(|e| session_error(e.into()))?;
        match outcome.status {
            ControlStatus::Accepted => Ok(()),
            ControlStatus::Unsupported => Err(ApiError::new(BizCode::RuntimeRefused, outcome.reason)),
            ControlStatus::Rejected | ControlStatus::NotRunning => Err(ApiError::new(BizCode::SessionRefused, outcome.reason)),
        }
    }

    pub(crate) fn worker_conversation(&self, id: &str) -> Option<String> {
        self.extra(id)
            .agent_session
            .filter(|vendor| !vendor.trim().is_empty())
            .map(|vendor| vibevalley_runtime::agent::harness::worker_conversation(&vendor))
    }

    pub(crate) async fn watch_session_async(&self, input: SessionWatchPayload, sink: crate::context::Sink) -> Result<(), ApiError> {
        let initial = self.session_async(&input.id).await.ok_or_else(|| helper_ref(&input.id))?;
        let live = self.0.ctx.live.subscribe_live();
        let sessions_sub = self.0.ctx.feed.subscribe(SliceKind::Sessions);
        let workspace_updates = self.watch_workspace(&initial.id);
        let cancel = self.0.ctx.task.child_token();
        let me = self.clone();
        self.0.ctx.spawn(
            "session.watch",
            watch_session(initial, input.after_seq, me, sessions_sub, live, workspace_updates, cancel, sink),
        );
        Ok(())
    }
}

async fn workspace_state_event_async(session: Session, sessions: &SessionEngine) -> SessionWatchEvent {
    let title = sessions.session_title_async(&session.id).await;
    let snap = sessions.workspace_snapshot(&session.id);
    let swarm = sessions.swarm_snapshot(&session.id);
    SessionWatchEvent::State {
        session,
        title,
        model: snap.model,
        effort: snap.effort,
        permission_mode: snap.permission_mode,
        pending_permissions: snap.pending_permissions,
        pending_interactions: snap.pending_interactions,
        tokens: snap.tokens,
        swarm,
        commands: snap.commands,
    }
}

async fn emit_watch_state_async(
    id: &str,
    sessions: &SessionEngine,
    sink: &crate::context::Sink,
    cancel: &CancellationToken,
    previous: &mut Option<SessionWatchEvent>,
) -> bool {
    let current = sessions.session_async(id).await;
    let Some(session) = current else {
        let missing = SessionWatchEvent::Missing { session: id.to_owned() };
        if previous.as_ref() != Some(&missing) {
            if !send_watch_event(sink, &missing) {
                return false;
            }
            *previous = Some(missing);
        }
        return true;
    };
    let state = workspace_state_event_async(session, sessions).await;
    if watch_stopped(sink) || cancel.is_cancelled() {
        return false;
    }
    if previous.as_ref() == Some(&state) {
        return true;
    }
    if !send_watch_event(sink, &state) {
        return false;
    }
    *previous = Some(state);
    true
}

#[allow(clippy::too_many_arguments, reason = "watch task carries engine, streams, cancel token, and channels")]
async fn watch_session(
    initial: Session,
    after_seq: Option<i64>,
    sessions: SessionEngine,
    mut sessions_sub: SliceSubscription,
    mut live: broadcast::Receiver<LiveEvent>,
    mut workspace_updates: tokio::sync::mpsc::Receiver<()>,
    cancel: CancellationToken,
    sink: crate::context::Sink,
) {
    let id = initial.id.clone();
    let history: Vec<_> = match &sessions.0.trajectory {
        Some(tr) => match after_seq {
            Some(after) => tr.events_after_async(&id, None, after, WATCH_HISTORY_LIMIT).await.unwrap_or_default(),
            None => tr.events_tail_async(&id, None, WATCH_HISTORY_LIMIT).await.unwrap_or_default(),
        },
        None => Vec::new(),
    };
    let snap_tokens = sessions.workspace_snapshot(&id).tokens;
    // The watcher's chat, folded here once per event: the client gets the snapshot, then one delta per event.
    let mut chat = vibevalley_core::chat_watch::ChatWatch::new(history, snap_tokens.as_ref(), WATCH_HISTORY_LIMIT, 200_000);
    if !send_watch_event(
        &sink,
        &SessionWatchEvent::History {
            session: id.clone(),
            projection: chat.projection().clone(),
        },
    ) {
        return;
    }
    let first_state = workspace_state_event_async(initial, &sessions).await;
    if watch_stopped(&sink) || cancel.is_cancelled() || !send_watch_event(&sink, &first_state) {
        return;
    }
    let mut previous: Option<SessionWatchEvent> = Some(first_state);
    let mut workspace_open = true;
    enum Msg {
        State,
        SwarmTick,
        WorkspaceDropped,
        Live(Box<LiveEvent>),
        Stop,
    }
    loop {
        if watch_stopped(&sink) || cancel.is_cancelled() {
            return;
        }
        let poll_swarm = sessions
            .live_agent(&id)
            .is_some_and(|agent| matches!(agent.runtime_id(), "antigravity" | "acp:antigravity"));
        let got = tokio::select! {
            biased;
            _ = cancel.cancelled() => Msg::Stop,
            _ = sink.stop.cancelled() => Msg::Stop,
            changed = sessions_sub.changed() => if changed { Msg::State } else { Msg::Stop },
            ws = workspace_updates.recv(), if workspace_open => {
                if ws.is_some() { Msg::State } else { Msg::WorkspaceDropped }
            }
            ev = live.recv() => match ev {
                Ok(e) => Msg::Live(Box::new(e)),
                Err(broadcast::error::RecvError::Lagged(skipped)) => {
                    tracing::warn!(skipped, session_id = %id, "session.watch live stream lagged; resyncing state");
                    Msg::State
                }
                Err(broadcast::error::RecvError::Closed) => Msg::Stop,
            },
            // Poll mtime-cached native-swarm snapshots on the 500 ms tick only while a native-swarm agent is live.
            _ = tokio::time::sleep(Duration::from_millis(500)), if poll_swarm => Msg::SwarmTick,
        };
        match got {
            Msg::Stop => return,
            Msg::Live(ev) => {
                if let LiveEvent::Event(e) = *ev
                    && e.id == id
                {
                    let snap_tokens = sessions.workspace_snapshot(&id).tokens;
                    let delta = chat.apply(&e.activity, snap_tokens.as_ref());
                    if !send_watch_event(
                        &sink,
                        &SessionWatchEvent::Event {
                            session: e.id.clone(),
                            event: e.activity,
                            delta,
                        },
                    ) {
                        return;
                    }
                }
            }
            Msg::SwarmTick => {
                let next_swarm = sessions.swarm_snapshot(&id);
                if matches!(&previous, Some(SessionWatchEvent::State { swarm, .. }) if *swarm == next_swarm) {
                    continue;
                }
                if !emit_watch_state_async(&id, &sessions, &sink, &cancel, &mut previous).await {
                    return;
                }
            }
            Msg::State | Msg::WorkspaceDropped => {
                if matches!(got, Msg::WorkspaceDropped) {
                    workspace_open = false;
                }
                if !emit_watch_state_async(&id, &sessions, &sink, &cancel, &mut previous).await {
                    return;
                }
            }
        }
    }
}
