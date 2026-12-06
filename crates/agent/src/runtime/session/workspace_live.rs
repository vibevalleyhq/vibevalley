//! Live workspace turn dispatch, permission/interaction responses, config relaunch,
//! and live pump callbacks (`SessionEngine`).

use std::path::PathBuf;

use v_oar::{ContentBlock, InteractionDecision, PermissionDecision, PermissionMode, StopReason, TurnOptions, Usage};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ExecutionPolicy, Outcome, Phase, Session, SessionAction, SessionController, SessionInteractionRequest, SessionPermissionMode, SessionPermissionRequest,
    SessionRespondInteractionInput, SessionRespondPermissionInput, SessionSendInput, SessionSetConfigInput, SessionSlashCommand, SessionWorkspace, Spent,
};

use super::engine::{PermissionEvent, SessionEngine};
use super::mailbox::MailboxSource;
use super::workspace::{
    LiveConfig, WorkspaceMeta, allow_permission_decision, apply_live_config, clip_json_input, from_oar_permission, invalid_input, missing_session,
    plan_request, refused_session,
};
use crate::runtime::{Result, RuntimeError, Step};

impl SessionEngine {
    /// Sends a user message to a user workspace session: starts a turn when idle,
    /// or steers/queues when a turn is already running.
    pub async fn send_workspace(&self, input: SessionSendInput) -> Result<Session> {
        self.send_workspace_with_trace(input, None).await
    }

    pub async fn send_workspace_with_trace(&self, input: SessionSendInput, trace_id: Option<String>) -> Result<Session> {
        let has_text = !input.text.trim().is_empty();
        let has_attachments = input.attachments.as_ref().is_some_and(|a| !a.is_empty());
        let has_context = input.context_files.as_ref().is_some_and(|f| !f.is_empty());
        if !has_text && !has_attachments && !has_context {
            return Err(invalid_input(t("server.session.workspace.emptyMessage", &[])));
        }
        let session = self.session(&input.id).await.ok_or_else(|| missing_session(&input.id))?;
        if session.controller != SessionController::User {
            return Err(refused_session(t("server.session.workspace.notWorkspace", &[])));
        }

        let cwd = session.cwd.as_deref().map(PathBuf::from).unwrap_or_default();
        let mut blocks = Vec::new();
        if has_text {
            blocks.push(ContentBlock::Text(input.text.clone()));
        }
        for file in input.context_files.unwrap_or_default() {
            let p = PathBuf::from(&file.path);
            let path = if p.is_absolute() || cwd.as_os_str().is_empty() { p } else { cwd.join(p) };
            let lines = match (file.start_line, file.end_line) {
                (Some(s), Some(e)) if s > 0 && e >= s => Some((s as u32, e as u32)),
                (Some(s), None) if s > 0 => Some((s as u32, s as u32)),
                _ => None,
            };
            blocks.push(ContentBlock::File { path, lines });
        }
        let mut images = Vec::new();
        for att_id in input.attachments.unwrap_or_default() {
            if let Some(res) = self.0.host.attachment_file(&att_id).await {
                let (file_path, media_type) = res.map_err(RuntimeError::Api)?;
                let path = PathBuf::from(file_path);
                if media_type.starts_with("image/") {
                    images.push(att_id.clone());
                    blocks.push(ContentBlock::Image { path });
                } else {
                    blocks.push(ContentBlock::File { path, lines: None });
                }
            } else {
                blocks.push(ContentBlock::File {
                    path: PathBuf::from(att_id),
                    lines: None,
                });
            }
        }

        let logged_text = if has_text {
            input.text.clone()
        } else {
            format!("[{} attachment(s)]", blocks.len())
        };
        let dedupe_part = input
            .send_key
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToOwned::to_owned)
            .unwrap_or_else(|| uuid::Uuid::new_v4().to_string());
        let mail_key = format!("ws:{}:{dedupe_part}", session.id);
        let entry = self
            .enqueue_mailbox(&session.id, &mail_key, MailboxSource::WorkspaceUser, None, &logged_text)
            .await?;

        let agent = match self.live_agent(&session.id) {
            Some(agent) => agent,
            None => {
                let snap = self.workspace_snapshot(&session.id);
                let meta = WorkspaceMeta {
                    title: snap.title,
                    model: snap.model,
                    effort: snap.effort,
                    permission_mode: snap.permission_mode,
                };
                match self.launch_workspace_agent(session.clone(), meta, true).await {
                    Ok(_) => self
                        .live_agent(&session.id)
                        .ok_or_else(|| refused_session(t("server.session.workspace.notLive", &[])))?,
                    Err(e) => {
                        self.settle_mailbox_logged(entry.id, false, Some(&e.to_string())).await;
                        return Err(e);
                    }
                }
            }
        };

        if !self.claim_mailbox_by_key(&entry.idempotency_key).await? {
            return Ok(self.session(&session.id).await.unwrap_or(session));
        }
        let settle_id = entry.id;

        let turn_opts = TurnOptions { trace_id };
        if session.phase.is_working() {
            self.record(
                &session.id,
                Step::Asked {
                    text: logged_text,
                    attachments: images,
                    send_key: input.send_key,
                },
            )
            .await;
            let sent = match agent.steer(blocks.clone()).await {
                Ok(()) => Ok(()),
                Err(_) => agent.queue_with(blocks, turn_opts).await,
            };
            if let Err(e) = sent {
                self.settle_mailbox_logged(settle_id, false, Some(&e.to_string())).await;
                return Err(e.into());
            }
            self.settle_mailbox_logged(settle_id, true, None).await;
            return Ok(self.session(&session.id).await.unwrap_or(session));
        }

        let phase = Phase::working(self.0.host.now(), SessionAction::Thinking, "");
        let brief = (session.brief.is_empty() || vibevalley_core::rules::extract_issue_number_from_text(&logged_text).is_some())
            .then(|| vibevalley_core::text::clip(&logged_text, 120));
        self.persist_phase_change(&session.id, phase, brief, None).await?;
        self.record(
            &session.id,
            Step::Asked {
                text: logged_text,
                attachments: images,
                send_key: input.send_key,
            },
        )
        .await;
        if let Err(e) = agent.prompt_with(blocks, turn_opts).await {
            self.settle_mailbox_logged(settle_id, false, Some(&e.to_string())).await;
            if let Err(phase_err) = self.persist_phase_change(&session.id, super::run::failed_phase(), None, None).await {
                tracing::warn!(session_id = %session.id, error = %phase_err, "failed to persist Failed phase after prompt error");
            }
            self.notify_workspace(&session.id);
            return Err(e.into());
        }
        self.settle_mailbox_logged(settle_id, true, None).await;
        self.notify_workspace(&session.id);
        Ok(self.session(&session.id).await.unwrap_or(session))
    }

    async fn settle_mailbox_logged(&self, id: i64, ok: bool, result: Option<&str>) {
        if let Err(err) = self.settle_mailbox(id, ok, result).await {
            tracing::warn!(mailbox_id = id, ok, error = %err, "failed to settle workspace session mailbox");
        }
    }

    /// Answers a pending tool permission request on a live session.
    pub async fn respond_permission(&self, input: SessionRespondPermissionInput) -> Result<()> {
        let session = self.session(&input.id).await.ok_or_else(|| missing_session(&input.id))?;
        let agent = self
            .live_agent(&session.id)
            .ok_or_else(|| refused_session(t("server.session.workspace.notLive", &[])))?;
        let decision = allow_permission_decision(input.decision).unwrap_or(PermissionDecision::Deny { message: input.message });
        agent.respond_permission(&input.request_id, decision).await?;
        self.on_workspace_permission_resolved(&session.id, &input.request_id);
        Ok(())
    }

    /// Answers a pending interactive question (`interaction_*`) on a live session.
    pub async fn respond_interaction(&self, input: SessionRespondInteractionInput) -> Result<()> {
        let session = self.session(&input.id).await.ok_or_else(|| missing_session(&input.id))?;
        let agent = self
            .live_agent(&session.id)
            .ok_or_else(|| refused_session(t("server.session.workspace.notLive", &[])))?;
        let picked: Vec<String> = input
            .option_ids
            .unwrap_or_default()
            .into_iter()
            .map(|id| id.trim().to_string())
            .filter(|id| !id.is_empty())
            .collect();
        let decision = if input.cancelled == Some(true) {
            InteractionDecision::Cancel
        } else if let Some(text) = input.text.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            InteractionDecision::Custom { text: text.to_string() }
        } else if !picked.is_empty() {
            InteractionDecision::SelectMany { option_ids: picked }
        } else if let Some(option_id) = input.option_id.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            InteractionDecision::Select {
                option_id: option_id.to_string(),
            }
        } else {
            return Err(invalid_input(t("server.session.workspace.interactionDecisionRequired", &[])));
        };
        agent.respond_interaction(&input.request_id, decision).await?;
        self.on_workspace_interaction_resolved(&session.id, &input.request_id);
        Ok(())
    }

    /// Updates a user session's `model`, `effort`, and/or `permission_mode`.
    pub async fn set_workspace_config(&self, input: SessionSetConfigInput) -> Result<SessionWorkspace> {
        let mut session = self.session(&input.id).await.ok_or_else(|| missing_session(&input.id))?;
        if session.controller != SessionController::User {
            return Err(refused_session(t("server.session.workspace.notWorkspace", &[])));
        }
        let mut next = self.workspace_snapshot(&session.id).into_meta();
        let model_opt = input.model.as_deref().map(str::trim).filter(|m| !m.is_empty());
        let effort_opt = input.effort.as_deref().map(str::trim).filter(|e| !e.is_empty());
        next.apply_config(model_opt, effort_opt, input.permission_mode);
        let relaunch = match self.live_agent(&session.id) {
            Some(agent) => matches!(
                apply_live_config(agent.as_ref(), model_opt, effort_opt, input.permission_mode).await?,
                LiveConfig::NeedsRelaunch
            ),
            None => false,
        };
        if let ExecutionPolicy::DirectCwd { repo, .. } = &session.policy {
            let next_policy = ExecutionPolicy::DirectCwd {
                repo: repo.clone(),
                permission_mode: next.permission_mode,
            };
            if session.policy != next_policy {
                session.policy = next_policy;
                if let Err(err) = self.persist_session_update(&session).await {
                    tracing::warn!(session_id = %session.id, error = %err, "failed to persist updated workspace permission policy");
                }
            }
        }
        if relaunch {
            return self.relaunch_with_config(session, next).await;
        }
        self.set_workspace_meta(&session.id, next).await;
        self.notify_workspace(&session.id);
        Ok(self.workspace_reply(self.session(&session.id).await.unwrap_or(session)).await)
    }

    /// Restarts an idle session's agent on the same conversation (`resume`) so it launches
    /// with `meta`; a running turn would be cut, so that is refused instead.
    pub(super) async fn relaunch_with_config(&self, session: Session, meta: WorkspaceMeta) -> Result<SessionWorkspace> {
        let current = self.session(&session.id).await.unwrap_or(session);
        if current.phase.is_working() {
            return Err(refused_session(t("server.session.workspace.configBusy", &[])));
        }
        self.retire_live_agent(&current.id).await;
        let relaunched = self.launch_workspace_agent(current, meta, true).await?;
        Ok(self.workspace_reply(relaunched).await)
    }

    async fn mutate_workspace_meta(&self, session_id: &str, f: impl FnOnce(&mut WorkspaceMeta) -> bool) {
        let updated = {
            let mut map = self.0.slots.lock();
            let ws = self.ensure_workspace_entry(&mut map, session_id);
            f(&mut ws.meta).then(|| ws.meta.clone())
        };
        if let Some(meta) = updated {
            self.save_workspace_meta(session_id, &meta).await;
            self.notify_workspace(session_id);
        }
    }

    /// The runtime reports it switched mode (an approved plan leaves plan mode); the chat follows.
    pub(super) async fn on_workspace_permission_mode_changed(&self, session_id: &str, mode: PermissionMode) {
        let mode = from_oar_permission(mode);
        self.mutate_workspace_meta(session_id, |meta| {
            let changed = meta.permission_mode != mode;
            if changed {
                meta.permission_mode = mode;
            }
            changed
        })
        .await;
    }

    pub(super) fn on_workspace_commands(&self, session_id: &str, commands: Vec<v_oar::SlashCommand>) {
        let commands = commands
            .into_iter()
            .map(|c| SessionSlashCommand {
                name: c.name,
                description: (!c.description.is_empty()).then_some(c.description),
                argument_hint: (!c.argument_hint.is_empty()).then_some(c.argument_hint),
            })
            .collect();
        {
            let mut map = self.0.slots.lock();
            self.ensure_workspace_entry(&mut map, session_id).commands = commands;
        }
        self.notify_workspace(session_id);
    }

    pub(super) async fn on_workspace_session_started(&self, session_id: &str, model: Option<String>) {
        let Some(model) = model.filter(|m| !m.trim().is_empty()) else { return };
        if !self.session(session_id).await.is_some_and(|s| s.controller == SessionController::User) {
            return;
        }
        self.mutate_workspace_meta(session_id, |meta| {
            let empty = meta.model.is_none();
            if empty {
                meta.model = Some(model);
            }
            empty
        })
        .await;
    }

    /// Handles `EventKind::PermissionRequested` for a workspace session: auto-approves
    /// only when the workspace session's `permission_mode == Bypass`; otherwise records
    /// a pending permission card and wakes `session.watch` subscribers.
    pub(super) fn on_workspace_permission_requested(&self, session: &Session, request_id: String, tool: String, input: serde_json::Value, summary: String) {
        let session_id = session.id.as_str();
        let mode = self.workspace_snapshot(session_id).permission_mode;
        if mode == SessionPermissionMode::Bypass {
            if let Some(agent) = self.live_agent(session_id) {
                let sid = session_id.to_owned();
                self.0.host.spawn(
                    "session.workspace.auto_allow",
                    Box::pin(async move {
                        if let Err(err) = agent.respond_permission(&request_id, PermissionDecision::AllowOnce).await {
                            tracing::warn!(session_id = %sid, request_id = %request_id, error = %err, "failed to auto-allow workspace permission");
                        }
                    }),
                );
            }
            return;
        }
        let req = SessionPermissionRequest {
            request_id,
            tool,
            summary,
            input: clip_json_input(&input),
            plan: None,
        };
        self.hold_workspace_permission(session, req);
    }

    /// A proposed plan waits for the user whatever the mode: approving it is the point of planning.
    pub(super) fn on_workspace_plan_proposed(&self, session: &Session, request_id: String, plan: String) {
        self.hold_workspace_permission(session, plan_request(request_id, plan));
    }

    fn hold_workspace_permission(&self, session: &Session, req: SessionPermissionRequest) {
        let session_id = session.id.as_str();
        let request_id = req.request_id.clone();
        {
            let mut map = self.0.slots.lock();
            let ws = self.ensure_workspace_entry(&mut map, session_id);
            ws.pending_permissions.retain(|p| p.request_id != request_id);
            ws.pending_permissions.push(req.clone());
        }
        self.emit_permission(PermissionEvent::Requested {
            session_id: session.id.clone(),
            session_name: session.name.clone(),
            channel_id: session.channel_id().map(str::to_owned),
            request: req,
            at: self.0.host.now(),
        });
        self.notify_workspace(session_id);
    }

    pub(super) fn on_workspace_permission_resolved(&self, session_id: &str, request_id: &str) {
        let changed = {
            let mut map = self.0.slots.lock();
            if let Some(ws) = map.get_mut(session_id).and_then(|s| s.workspace.as_mut()) {
                let before = ws.pending_permissions.len();
                ws.pending_permissions.retain(|p| p.request_id != request_id);
                ws.pending_permissions.len() != before
            } else {
                false
            }
        };
        if changed {
            self.emit_permission(PermissionEvent::Resolved {
                session_id: session_id.to_owned(),
                request_id: request_id.to_owned(),
            });
            self.notify_workspace(session_id);
        }
    }

    /// Handles `EventKind::InteractionRequested` for a workspace session.
    /// Interactive questions are NEVER auto-approved, even in `Bypass` mode.
    pub(super) fn on_workspace_interaction_requested(&self, session_id: &str, req: SessionInteractionRequest) {
        let request_id = req.request_id.clone();
        {
            let mut map = self.0.slots.lock();
            let ws = self.ensure_workspace_entry(&mut map, session_id);
            ws.pending_interactions.retain(|i| i.request_id != request_id);
            ws.pending_interactions.push(req);
        }
        self.notify_workspace(session_id);
    }

    pub(super) fn on_workspace_interaction_resolved(&self, session_id: &str, request_id: &str) {
        let changed = {
            let mut map = self.0.slots.lock();
            if let Some(ws) = map.get_mut(session_id).and_then(|s| s.workspace.as_mut()) {
                let before = ws.pending_interactions.len();
                ws.pending_interactions.retain(|i| i.request_id != request_id);
                ws.pending_interactions.len() != before
            } else {
                false
            }
        };
        if changed {
            self.notify_workspace(session_id);
        }
    }

    pub(super) fn on_workspace_turn_finished(&self, session_id: &str, usage: &Usage) {
        let tokens = super::journal::event_tokens_of(usage);
        let cleared_perms = {
            let mut map = self.0.slots.lock();
            let ws = self.ensure_workspace_entry(&mut map, session_id);
            let had_perms = !ws.pending_permissions.is_empty();
            ws.pending_permissions.clear();
            ws.pending_interactions.clear();
            if let Some(tokens) = tokens {
                ws.tokens = Some(tokens);
            }
            had_perms
        };
        if cleared_perms {
            self.emit_permission(PermissionEvent::ClearedSession {
                session_id: session_id.to_owned(),
            });
        }
        self.notify_workspace(session_id);
    }

    pub(super) async fn finish_workspace(&self, session: &Session, reason: StopReason, spent: Option<Spent>, said: &str, failure: Option<&str>) {
        let outcome = super::stop_reason_to_outcome(reason);
        let summary = if outcome == Outcome::Failed {
            failure
                .map(|e| vibevalley_core::text::clip(e, 400))
                .filter(|s| !s.is_empty())
                .unwrap_or_else(|| "Did not finish.".into())
        } else {
            let read = vibevalley_core::text::summary_of(said);
            if !read.is_empty() {
                vibevalley_core::text::clip(&read, 400)
            } else if outcome == Outcome::Completed {
                "Done.".into()
            } else {
                "Did not finish.".into()
            }
        };
        if let Err(err) = self.settle_report(session, super::engine::ReportSettlement::new(outcome, summary, spent)).await {
            tracing::warn!(session_id = %session.id, error = %err, "failed to settle workspace turn report");
        }
        self.notify_workspace(&session.id);
    }

    pub(super) async fn on_workspace_pump_exited(&self, session_id: &str) {
        let Some(session) = self.session(session_id).await.filter(|s| s.controller == SessionController::User) else {
            return;
        };
        let (had_pending, had_perms) = {
            let mut map = self.0.slots.lock();
            if let Some(ws) = map.get_mut(session_id).and_then(|s| s.workspace.as_mut()) {
                let any = !ws.pending_permissions.is_empty() || !ws.pending_interactions.is_empty();
                let perms = !ws.pending_permissions.is_empty();
                ws.pending_permissions.clear();
                ws.pending_interactions.clear();
                (any, perms)
            } else {
                (false, false)
            }
        };
        if had_perms {
            self.emit_permission(PermissionEvent::ClearedSession {
                session_id: session_id.to_owned(),
            });
        }
        if session.phase.is_working() {
            if let Err(err) = self.persist_phase_change(session_id, super::run::resting_phase(), None, None).await {
                tracing::warn!(session_id, error = %err, "failed to persist Resting phase after workspace pump exit");
            }
            self.notify_workspace(session_id);
        } else if had_pending {
            self.notify_workspace(session_id);
        }
    }
}
