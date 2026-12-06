//! Live agent event stream pump loop (`SessionEngine::pump` + `handle_pump_event`).

use std::time::Duration;

use tokio::sync::mpsc;
use tracing::Instrument as _;
use v_core::core::OptionStrExt;
use v_core::sync::CancellationToken;
use v_oar::{EventKind, PermissionDecision, PermissionMode, StopReason};
use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{Doing, Phase, Question, SessionAction};

use super::engine::{SessionEngine, reported_spent};
use crate::runtime::Step;

impl SessionEngine {
    pub(super) async fn pump(&self, session_id: String, generation: u64, mut events: mpsc::Receiver<v_oar::Event>, cancel: CancellationToken) {
        let span = tracing::debug_span!("session.pump", session_id = %session_id, generation);
        async move {
            let quiet_after = self.0.config.quiet_after;
            let tick = quiet_after.min(Duration::from_secs(5)).max(Duration::from_millis(20));
            let mut last_event = tokio::time::Instant::now();
            let is_user_controller = self
                .session(&session_id)
                .await
                .is_some_and(|s| s.controller == vibevalley_protocol::SessionController::User);
            let mut state = PumpState {
                is_user_controller,
                ..PumpState::default()
            };
            loop {
                let event = tokio::select! {
                    biased;
                    _ = cancel.cancelled() => return,
                    res = v_core::task::timeout(tick, events.recv()) => match res {
                        Ok(Some(event)) => event,
                        Ok(None) => break,
                        Err(_) => {
                            if !self.current(&session_id, generation) {
                                return;
                            }
                            if !state.is_quiet && last_event.elapsed() >= quiet_after {
                                self.set_quiet(&session_id, Some(self.0.host.now())).await;
                                state.is_quiet = true;
                            }
                            continue;
                        }
                    },
                };
                if cancel.is_cancelled() || !self.current(&session_id, generation) {
                    return;
                }
                last_event = tokio::time::Instant::now();
                let ended = self.handle_pump_event(&session_id, generation, event, &mut state).await;
                if ended {
                    break;
                }
            }
            if cancel.is_cancelled() {
                return;
            }
            if self.0.live.remove_if_current(&session_id, generation).is_some() {
                if !state.turn_settled && self.extra(&session_id).run.is_some() && !state.is_user_controller {
                    let fallback_disconnect = t("server.session.disconnect.unexpected", &[]);
                    let disconnect_error = state.failure.trimmed_non_empty().unwrap_or(&fallback_disconnect);
                    self.finish(
                        &session_id,
                        StopReason::Error,
                        None,
                        &state.said,
                        &state.asked,
                        Some(disconnect_error),
                        state.failure_fix,
                    )
                    .await;
                    if let Some(rounds) = self.0.rounds.get() {
                        rounds.after().await;
                    }
                } else {
                    self.on_workspace_pump_exited(&session_id).await;
                }
                if !self.is_live(&session_id)
                    && let Some(slot) = self.0.slots.lock().get_mut(&session_id)
                {
                    slot.cwd = None;
                }
            }
        }
        .instrument(span)
        .await
    }

    async fn handle_pump_event(&self, session_id: &str, generation: u64, event: v_oar::Event, state: &mut PumpState) -> bool {
        if !self.current(session_id, generation) {
            return true;
        }
        if state.is_quiet {
            self.set_quiet(session_id, None).await;
            state.is_quiet = false;
        }
        let root = event.agent_path.is_empty();
        if state.observed_run.is_none() || (root && matches!(event.kind, EventKind::TurnStarted { .. })) {
            state.observed_run = self.extra(session_id).run;
        }
        if let Some(run) = state.observed_run.as_deref()
            && super::subagent::relevant(&event)
            && let Err(error) = self.observe_subagents(session_id, generation, run, &event).await
        {
            tracing::warn!(session_id = %session_id, error = %error, "failed to record subagent progress");
        }
        if let EventKind::ToolImages { id, images } = event.kind {
            self.keep_tool_images(session_id, event.agent_path, id, images).await;
            return false;
        }
        if let EventKind::ToolCallStarted { id: call, name, input } = event.kind {
            let cwd = self.session_cwd(session_id).await;
            let action = super::journal::tool_action(&name, &input);
            let detail = super::journal::tool_detail(&input, &cwd);
            let serialized_input = match &input {
                serde_json::Value::Null => None,
                serde_json::Value::String(s) => Some(s.clone()),
                v => Some(v.to_string()),
            };
            self.record(
                session_id,
                Step::ToolStarted {
                    call,
                    name: name.clone(),
                    action,
                    detail: detail.clone(),
                    input: serialized_input,
                    from: event.agent_path,
                },
            )
            .await;
            if root {
                let label = if detail.is_empty() && action == vibevalley_protocol::ToolAction::Other {
                    name
                } else {
                    detail.chars().take(512).collect()
                };
                self.set_doing(session_id, Doing { action: action.into(), label }).await;
            }
            return false;
        }
        self.record(session_id, Step::Agent(event.clone())).await;
        match event.kind {
            EventKind::SessionStarted { session_id: vendor, model } if root => {
                if let Err(err) = self.set_extra(session_id, |e| e.agent_session = Some(vendor)).await {
                    tracing::warn!(session_id, error = %err, "failed to persist vendor agent_session id");
                }
                self.on_workspace_session_started(session_id, model).await;
            }
            EventKind::TurnStarted { .. } if root => {
                state.said.clear();
                state.asked.clear();
                state.failure = None;
                state.failure_fix = None;
                state.turn_settled = false;
                let phase = Phase::working(self.0.host.now(), SessionAction::Thinking, "");
                if let Err(err) = self.persist_phase_change(session_id, phase, None, None).await {
                    tracing::warn!(session_id, error = %err, "failed to persist Working phase on TurnStarted");
                }
            }
            EventKind::TextDelta { text } if root => state.said.push_str(&text),
            EventKind::Question { text } if root => {
                state.asked.push(Question {
                    question: text,
                    options: vec![],
                });
            }
            EventKind::PermissionRequested {
                request_id,
                tool,
                input,
                summary,
            } => {
                if state.is_user_controller
                    && let Some(session) = self.session(session_id).await
                {
                    self.on_workspace_permission_requested(&session, request_id, tool, input, summary);
                } else if !state.is_user_controller
                    && self.0.config.permission == PermissionMode::Bypass
                    && let Some(agent) = self.0.live.get_if_current(session_id, generation)
                    && let Err(err) = agent.respond_permission(&request_id, PermissionDecision::AllowOnce).await
                {
                    tracing::warn!(session_id, request_id = %request_id, error = %err, "failed to auto-allow permission in bypass mode");
                }
            }
            EventKind::PermissionResolved { request_id, .. } => {
                self.on_workspace_permission_resolved(session_id, &request_id);
            }
            EventKind::PlanProposed { request_id, plan } => {
                if state.is_user_controller
                    && let Some(session) = self.session(session_id).await
                {
                    self.on_workspace_plan_proposed(&session, request_id, plan);
                } else if !state.is_user_controller
                    && self.0.config.permission == PermissionMode::Bypass
                    && let Some(agent) = self.0.live.get_if_current(session_id, generation)
                    && let Err(err) = agent.respond_permission(&request_id, PermissionDecision::AllowOnce).await
                {
                    tracing::warn!(session_id, request_id = %request_id, error = %err, "failed to auto-allow plan in bypass mode");
                }
            }
            EventKind::PermissionModeChanged { mode } if root => {
                self.on_workspace_permission_mode_changed(session_id, mode).await;
            }
            EventKind::CommandsAvailable { commands } if root => self.on_workspace_commands(session_id, commands),
            EventKind::InteractionRequested {
                request_id,
                question,
                options,
                allow_custom,
                header,
                multi_select,
            } => {
                if state.is_user_controller {
                    self.on_workspace_interaction_requested(
                        session_id,
                        vibevalley_protocol::SessionInteractionRequest {
                            request_id,
                            question,
                            options: super::workspace::map_interaction_options(options),
                            allow_custom,
                            header,
                            multi_select,
                        },
                    );
                } else if root {
                    state.asked.push(Question {
                        question,
                        options: options.into_iter().map(|o| o.label).collect(),
                    });
                }
            }
            EventKind::InteractionResolved { request_id, .. } => {
                self.on_workspace_interaction_resolved(session_id, &request_id);
            }
            EventKind::Error { message, code } if root => {
                let (text, fix) = super::journal::localize_oar_error(&message, code);
                state.failure = Some(text);
                state.failure_fix = fix;
                let at = self.0.host.now();
                self.0.host.live_update_session(
                    session_id,
                    Box::new(move |snap| {
                        let tel = snap.telemetry.get_or_insert_with(Default::default);
                        tel.run_errors += 1;
                        snap.last_event_at = Some(at);
                    }),
                );
                self.0.host.mark_dirty(SliceMask::SESSIONS);
            }
            EventKind::TurnFinished { reason, usage } if root => {
                state.observed_run = None;
                state.turn_settled = true;
                let spent = reported_spent(&usage);
                if let Some(tokens) = super::journal::event_tokens_of(&usage) {
                    let spent_clone = spent.clone();
                    let at = self.0.host.now();
                    self.0.host.live_update_session(
                        session_id,
                        Box::new(move |snap| {
                            let tel = snap.telemetry.get_or_insert_with(Default::default);
                            vibevalley_core::merge_session_telemetry_usage(tel, &tokens);
                            if let Some(s) = &spent_clone {
                                snap.spent = Some(s.clone());
                            }
                            snap.last_event_at = Some(at);
                        }),
                    );
                    self.0.host.mark_dirty(SliceMask::SESSIONS);
                }
                let is_user = self
                    .session(session_id)
                    .await
                    .is_some_and(|s| s.controller == vibevalley_protocol::SessionController::User);
                if is_user {
                    self.on_workspace_turn_finished(session_id, &usage);
                }
                self.finish(
                    session_id,
                    reason,
                    spent,
                    &state.said,
                    &state.asked,
                    state.failure.as_deref(),
                    state.failure_fix,
                )
                .await;
                if !is_user && let Some(rounds) = self.0.rounds.get() {
                    rounds.after().await;
                }
            }
            EventKind::SessionEnded => return true,
            _ => {}
        }
        false
    }
}

#[derive(Default)]
struct PumpState {
    is_user_controller: bool,
    is_quiet: bool,
    observed_run: Option<String>,
    said: String,
    asked: Vec<Question>,
    failure: Option<String>,
    failure_fix: Option<vibevalley_protocol::Missing>,
    turn_settled: bool,
}
