//! Direct user workspace chat sessions (`session.openWorkspace`, `session.send`,
//! `session.respondPermission`, `session.respondInteraction`,
//! `session.setConfig`): a `Session` with `SessionController::User` and
//! `ExecutionPolicy::DirectCwd`, reusing `SessionEngine::go_live`,
//! `pump`, and `Trajectory`.

use std::path::{Path, PathBuf};

use tokio::sync::mpsc;
use v_oar::{AgentError, InteractionOption, PermissionDecision, PermissionMode, RefusableOption, SessionOptions, StopReason, SwarmMemberState};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ApiError, BizCode, EventTokens, ExecutionPolicy, Outcome, Session, SessionChildStep, SessionChildToolCall, SessionChildTranscript,
    SessionChildTranscriptInput, SessionController, SessionInteractionOption, SessionInteractionRequest, SessionOpenWorkspaceInput, SessionPermissionDecision,
    SessionPermissionMode, SessionPermissionRequest, SessionSlashCommand, SessionSwarmMember, SessionSwarmMemberState, SessionSwarmMessage,
    SessionSwarmOverview, SessionSwarmRole, SessionSwarmState, SessionSwarmThread, SessionWorkspace,
};

use vibevalley_core::error::{LookIn, missing};

use super::engine::SessionEngine;
use crate::runtime::{Result, RuntimeError};
use crate::store_types::SessionConfig;

v_core::mirror_enum!(
    pub(super) fn to_oar_permission(SessionPermissionMode) -> PermissionMode {
        Ask, AcceptEdits, Bypass, Plan
    }
    extra {
        SessionPermissionMode::ReadOnly => PermissionMode::Plan,
    }
);

// The mode a runtime reports it switched to; its plan mode is `Plan` (never `ReadOnly`, which only we ask for).
v_core::mirror_enum!(
    pub(super) fn from_oar_permission(PermissionMode) -> SessionPermissionMode {
        Ask, AcceptEdits, Bypass, Plan
    }
);

v_core::mirror_enum!(
    pub(super) fn allow_permission_decision(SessionPermissionDecision) -> Option<PermissionDecision> {
        AllowOnce, AllowAlways
    }
    extra {
        SessionPermissionDecision::Deny => None,
    }
);

v_core::mirror_enum!(
    fn map_swarm_member_state(SwarmMemberState) -> SessionSwarmMemberState {
        Working, Waiting, Stopped, Killed
    }
);

/// A proposed plan as the permission card that approves it.
pub(super) fn plan_request(request_id: String, plan: String) -> SessionPermissionRequest {
    SessionPermissionRequest {
        request_id,
        tool: "ExitPlanMode".into(),
        summary: t("server.session.workspace.planProposed", &[]),
        input: None,
        plan: Some(plan),
    }
}

pub(super) fn map_interaction_options(options: Vec<InteractionOption>) -> Vec<SessionInteractionOption> {
    options
        .into_iter()
        .map(|o| SessionInteractionOption {
            id: o.id,
            label: o.label,
            description: o.description,
            warning: o.warning,
        })
        .collect()
}

pub(super) fn clip_json_input(input: &serde_json::Value) -> Option<String> {
    let raw = match input {
        serde_json::Value::Null => return None,
        serde_json::Value::String(s) if s.trim().is_empty() => return None,
        serde_json::Value::String(s) => s.clone(),
        v => v.to_string(),
    };
    Some(vibevalley_core::rules::cut(&raw, 4000))
}

#[derive(Debug, Clone)]
pub struct WorkspaceMeta {
    pub title: Option<String>,
    pub model: Option<String>,
    pub effort: Option<String>,
    pub permission_mode: SessionPermissionMode,
}

impl Default for WorkspaceMeta {
    fn default() -> Self {
        Self {
            title: None,
            model: None,
            effort: None,
            permission_mode: SessionPermissionMode::Bypass,
        }
    }
}

impl From<SessionConfig> for WorkspaceMeta {
    fn from(cfg: SessionConfig) -> Self {
        Self {
            title: cfg.title,
            model: cfg.model,
            effort: cfg.effort,
            permission_mode: cfg.permission_mode.unwrap_or(SessionPermissionMode::Bypass),
        }
    }
}

#[derive(Default)]
pub(super) struct WorkspaceState {
    pub meta: WorkspaceMeta,
    pub pending_permissions: Vec<SessionPermissionRequest>,
    pub pending_interactions: Vec<SessionInteractionRequest>,
    pub tokens: Option<EventTokens>,
    pub commands: Vec<SessionSlashCommand>,
    pub watchers: Vec<mpsc::Sender<()>>,
}

#[derive(Debug, Clone)]
pub struct WorkspaceSnapshot {
    pub title: Option<String>,
    pub model: Option<String>,
    pub effort: Option<String>,
    pub permission_mode: SessionPermissionMode,
    pub pending_permissions: Vec<SessionPermissionRequest>,
    pub pending_interactions: Vec<SessionInteractionRequest>,
    pub tokens: Option<EventTokens>,
    pub commands: Vec<SessionSlashCommand>,
}

impl WorkspaceSnapshot {
    pub(super) fn into_meta(self) -> WorkspaceMeta {
        WorkspaceMeta {
            title: self.title,
            model: self.model,
            effort: self.effort,
            permission_mode: self.permission_mode,
        }
    }
}

impl WorkspaceMeta {
    pub(super) fn apply_config(&mut self, model: Option<&str>, effort: Option<&str>, permission_mode: Option<SessionPermissionMode>) {
        let model_changed = model.is_some_and(|m| self.model.as_deref() != Some(m));
        if let Some(m) = model {
            self.model = Some(m.to_string());
        }
        if let Some(e) = effort {
            self.effort = Some(e.to_string());
        } else if model_changed {
            self.effort = None;
        }
        if let Some(p) = permission_mode {
            self.permission_mode = p;
        }
    }
}

pub(super) fn missing_session(id: &str) -> RuntimeError {
    RuntimeError::Api(missing(t("server.helperRef", &[("id", id.into())]), LookIn::Session))
}

pub(super) fn invalid_input(message: String) -> RuntimeError {
    RuntimeError::Api(ApiError::new(BizCode::InvalidInput, message))
}

pub fn apply_workspace_input_updates(session: &mut Session, snap: WorkspaceSnapshot, input: &SessionOpenWorkspaceInput) -> WorkspaceMeta {
    let mut meta = snap.into_meta();
    let model_opt = input.model.as_deref().map(str::trim).filter(|m| !m.is_empty());
    let effort_opt = input.effort.as_deref().map(str::trim).filter(|e| !e.is_empty());
    meta.apply_config(model_opt, effort_opt, input.permission_mode);
    if let Some(title) = input.title.as_deref().map(str::trim).filter(|t| !t.is_empty()) {
        meta.title = Some(title.to_string());
        session.name = title.to_string();
        if session.brief.is_empty() {
            session.brief = title.to_string();
        }
    }
    meta
}

/// How a live agent took a config change.
pub(super) enum LiveConfig {
    Applied,
    /// The runtime cannot change it in place; it takes it at its next launch.
    NeedsRelaunch,
}

/// Asks the live agent to switch; a refusal is the user's to see, never dropped.
pub(super) async fn apply_live_config(
    agent: &dyn v_oar::Session,
    model: Option<&str>,
    effort: Option<&str>,
    permission_mode: Option<SessionPermissionMode>,
) -> Result<LiveConfig> {
    if model.is_none() && effort.is_none() && permission_mode.is_none() {
        return Ok(LiveConfig::Applied);
    }
    match agent.set_config(model, effort, permission_mode.map(to_oar_permission)).await {
        Ok(()) => Ok(LiveConfig::Applied),
        Err(AgentError::Unsupported { .. }) => Ok(LiveConfig::NeedsRelaunch),
        Err(e) => Err(RuntimeError::Api(ApiError::new(
            BizCode::RuntimeRefused,
            t("server.session.workspace.configRefused", &[("why", e.to_string().into())]),
        ))),
    }
}

pub(super) fn prepare_relaunch_session(
    session: &mut Session,
    cwd: String,
    input: SessionOpenWorkspaceInput,
    repo_name: Option<String>,
    permission_mode: SessionPermissionMode,
) {
    let runtime_id = if !input.runtime.trim().is_empty() {
        input.runtime.trim().to_string()
    } else {
        session.runtime.clone()
    };
    if let Ok(parsed) = vibevalley_protocol::RuntimeRef::parse(&runtime_id) {
        session.runtime = parsed.runtime_id.strip_prefix("acp:").unwrap_or(&parsed.runtime_id).to_string();
        session.machine = (!parsed.is_local()).then_some(parsed.machine_id);
    } else {
        session.runtime = runtime_id.strip_prefix("acp:").unwrap_or(&runtime_id).to_string();
    }
    if !cwd.is_empty() {
        session.cwd = Some(cwd);
    }
    session.policy = ExecutionPolicy::DirectCwd {
        repo: repo_name,
        permission_mode,
    };
}

pub(super) fn refused_session(message: String) -> RuntimeError {
    RuntimeError::Api(ApiError::new(BizCode::SessionRefused, message))
}

impl SessionEngine {
    #[doc(hidden)]
    pub async fn load_workspace_meta(&self, session_id: &str) -> WorkspaceMeta {
        match self.0.host.session_config(session_id).await {
            Ok(Some(cfg)) => WorkspaceMeta::from(cfg),
            Ok(None) => WorkspaceMeta::default(),
            Err(e) => {
                tracing::warn!(session_id = %session_id, error = %e, "failed to read session config");
                WorkspaceMeta::default()
            }
        }
    }

    #[doc(hidden)]
    pub async fn save_workspace_meta(&self, session_id: &str, meta: &WorkspaceMeta) {
        let cfg = SessionConfig {
            title: meta.title.clone(),
            model: meta.model.clone(),
            effort: meta.effort.clone(),
            permission_mode: Some(meta.permission_mode),
        };
        if let Err(e) = self.0.host.session_put_config(session_id, &cfg).await {
            tracing::warn!(session_id = %session_id, error = %e, "failed to save session config");
        }
    }

    #[doc(hidden)]
    pub fn has_workspace_state(&self, session_id: &str) -> bool {
        self.0.slots.lock().get(session_id).is_some_and(|s| s.workspace.is_some())
    }

    pub(super) fn remove_workspace_meta(&self, session_id: &str) {
        if let Some(slot) = self.0.slots.lock().get_mut(session_id) {
            slot.workspace = None;
        }
    }

    /// Aborts and disposes a user session when its tab closes, ending
    /// any running turn as interrupted without touching the project directory.
    pub async fn close_workspace(&self, session_id: &str) {
        let session_id = session_id.trim();
        if session_id.is_empty() {
            return;
        }
        let existing = self.session(session_id).await;
        if existing.as_ref().is_some_and(|s| s.controller != SessionController::User) {
            return;
        }
        if let Some(session) = existing.as_ref().filter(|s| s.phase.is_working()) {
            if let Err(e) = self.end_run(session_id, Outcome::Interrupted, "", None).await {
                tracing::warn!(session_id = %session_id, error = %e, "failed to end workspace run");
            }
            self.finish_workspace(session, StopReason::Aborted, None, "", None).await;
        }
        if let Err(e) = self.dismiss(session_id).await {
            tracing::warn!(session_id = %session_id, error = %e, "failed to dismiss workspace session");
            self.remove_workspace_meta(session_id);
        }
    }

    pub(super) fn ensure_workspace_entry<'a>(
        &self,
        map: &'a mut std::collections::HashMap<String, super::engine::SessionRuntimeSlot>,
        session_id: &str,
    ) -> &'a mut WorkspaceState {
        map.entry(session_id.to_string()).or_default().workspace.get_or_insert_with(Default::default)
    }

    pub(super) fn notify_workspace(&self, session_id: &str) {
        let mut map = self.0.slots.lock();
        let Some(ws) = map.get_mut(session_id).and_then(|s| s.workspace.as_mut()) else {
            return;
        };
        ws.watchers
            .retain(|tx| !matches!(tx.try_send(()), Err(tokio::sync::mpsc::error::TrySendError::Closed(_))));
    }

    /// Subscribes to out-of-band workspace state changes (pending permissions,
    /// pending interactions, live config, and latest token telemetry).
    pub fn watch_workspace(&self, session_id: &str) -> mpsc::Receiver<()> {
        let (tx, rx) = mpsc::channel(1);
        let mut map = self.0.slots.lock();
        let ws = self.ensure_workspace_entry(&mut map, session_id);
        ws.watchers.push(tx);
        rx
    }

    /// Reads the current workspace-specific state for `session_id`.
    pub fn workspace_snapshot(&self, session_id: &str) -> WorkspaceSnapshot {
        let mut map = self.0.slots.lock();
        let ws = self.ensure_workspace_entry(&mut map, session_id);
        WorkspaceSnapshot {
            title: ws.meta.title.clone(),
            model: ws.meta.model.clone(),
            effort: ws.meta.effort.clone(),
            permission_mode: ws.meta.permission_mode,
            pending_permissions: ws.pending_permissions.clone(),
            pending_interactions: ws.pending_interactions.clone(),
            tokens: ws.tokens.clone(),
            commands: ws.commands.clone(),
        }
    }

    /// Reads the live session's mtime-cached native swarm sidecar snapshot, if any.
    pub fn swarm_snapshot(&self, session_id: &str) -> Option<SessionSwarmState> {
        let agent = self.live_agent(session_id)?;
        let snap = agent.swarm_snapshot()?;
        let active_count = i64::from(snap.working_count) + i64::from(snap.waiting_count) + i64::from(snap.stopped_count);
        let members = snap
            .members
            .into_iter()
            .map(|m| SessionSwarmMember {
                name: m.name,
                conversation_id: m.conversation_id,
                role: if m.role == "coordinator" {
                    SessionSwarmRole::Coordinator
                } else {
                    SessionSwarmRole::Worker
                },
                state: map_swarm_member_state(m.state),
                wake_mode: m.wake_mode,
                wait_since: m.wait_since.and_then(|v| i64::try_from(v).ok()),
                model: m.model,
                workspace_mode: m.workspace_mode,
                workspace: m.workspace,
                diff_added: m.diff_added.and_then(|v| i64::try_from(v).ok()),
                diff_removed: m.diff_removed.and_then(|v| i64::try_from(v).ok()),
                task: m.task,
            })
            .collect();
        let overview = snap.plan.map(|p| SessionSwarmOverview {
            goal_title: p.goal_title,
            goal_line: p.goal_line,
            threads: p
                .threads
                .into_iter()
                .map(|t| SessionSwarmThread {
                    id: t.id,
                    title: t.title,
                    goal: t.goal,
                    members: t.tasks,
                })
                .collect(),
            tasks: p.tasks,
        });
        let messages = snap
            .messages
            .into_iter()
            .map(|m| SessionSwarmMessage {
                seq: i64::try_from(m.seq).unwrap_or(i64::MAX),
                agent: m.agent,
                text: m.text,
                time: m.time,
                kind: m.kind,
            })
            .collect();
        Some(SessionSwarmState {
            swarm_id: snap.swarm_id,
            title: snap.title,
            working_count: i64::from(snap.working_count),
            active_count,
            members,
            overview,
            messages,
            total_messages: i64::try_from(snap.total_messages).unwrap_or(i64::MAX),
        })
    }

    /// Reads bounded recent transcript steps for a child agent or swarm member.
    pub async fn read_child_transcript(&self, input: SessionChildTranscriptInput) -> Result<SessionChildTranscript> {
        let session = self.session(&input.id).await.ok_or_else(|| missing_session(&input.id))?;
        let conversation_id = input.conversation_id.trim().to_string();
        if conversation_id.is_empty()
            || conversation_id.contains("..")
            || conversation_id.contains('/')
            || conversation_id.contains('\\')
            || conversation_id.contains('\0')
        {
            return Err(invalid_input("invalid conversationId".into()));
        }
        let limit = input.limit.unwrap_or(30).clamp(1, 30) as usize;
        let agent = self.live_agent(&session.id);
        let steps = match agent {
            Some(agent) => agent
                .read_child_transcript(&conversation_id, limit)
                .into_iter()
                .map(|s| SessionChildStep {
                    step_index: i64::try_from(s.step_index).unwrap_or(0),
                    source: s.source,
                    kind: s.kind,
                    status: s.status,
                    created_at: s.created_at,
                    model: s.model,
                    thinking: s.thinking,
                    content: s.content,
                    error: s.error,
                    tool_calls: s
                        .tool_calls
                        .into_iter()
                        .map(|tc| SessionChildToolCall {
                            name: tc.name,
                            args: tc.summary,
                        })
                        .collect(),
                    input_tokens: s.input_tokens.and_then(|n| i64::try_from(n).ok()),
                    cache_read_tokens: s.cache_read_tokens.and_then(|n| i64::try_from(n).ok()),
                    output_tokens: s.output_tokens.and_then(|n| i64::try_from(n).ok()),
                })
                .collect(),
            None => Vec::new(),
        };
        Ok(SessionChildTranscript {
            conversation_id: input.conversation_id.trim().to_string(),
            steps,
        })
    }

    /// Reads the live runtime session title (persisting changes to workspace meta),
    /// falling back to the persisted workspace title.
    pub async fn session_title(&self, session_id: &str) -> Option<String> {
        let live = self
            .live_agent(session_id)
            .and_then(|agent| agent.session_title())
            .map(|t| t.trim().to_string())
            .filter(|t| !t.is_empty());
        let mut updated = None;
        let resolved = {
            let mut map = self.0.slots.lock();
            let ws = self.ensure_workspace_entry(&mut map, session_id);
            if let Some(title) = live {
                if ws.meta.title.as_deref() != Some(title.as_str()) {
                    ws.meta.title = Some(title.clone());
                    updated = Some(ws.meta.clone());
                }
                Some(title)
            } else {
                ws.meta.title.clone()
            }
        };
        if let Some(meta) = updated {
            self.save_workspace_meta(session_id, &meta).await;
        }
        resolved
    }

    pub(super) async fn workspace_reply(&self, session: Session) -> SessionWorkspace {
        let title = self.session_title(&session.id).await;
        let snap = self.workspace_snapshot(&session.id);
        SessionWorkspace {
            id: session.id.clone(),
            session,
            title,
            model: snap.model,
            effort: snap.effort,
            permission_mode: snap.permission_mode,
        }
    }

    /// Opens a new user workspace session or reconnects an existing one.
    pub async fn open_workspace(&self, input: SessionOpenWorkspaceInput) -> Result<SessionWorkspace> {
        let cwd = input.cwd.as_deref().unwrap_or("").trim().to_string();
        if let Some(existing_id) = input.session_id.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(String::from) {
            return self.reconnect_workspace(&existing_id, cwd, input).await;
        }
        self.create_workspace(cwd, input).await
    }

    async fn resolve_workspace_repo(&self, cwd: &str, requested_repo: Option<&str>) -> Option<String> {
        let requested = requested_repo.map(str::trim).filter(|r| !r.is_empty()).map(String::from);
        if !cwd.is_empty()
            && let Some(repos) = &self.0.config.repo
        {
            if let Some(inferred) = repos.infer_name_for_dir(Path::new(cwd)).await {
                return Some(inferred);
            }
            if let Some(name) = &requested
                && repos.exists(name).await
            {
                return None;
            }
        }
        requested
    }

    async fn reconnect_workspace(&self, existing_id: &str, cwd: String, input: SessionOpenWorkspaceInput) -> Result<SessionWorkspace> {
        let mut session = self.session(existing_id).await.ok_or_else(|| missing_session(existing_id))?;
        if session.controller != SessionController::User {
            return Err(refused_session(t("server.session.workspace.notWorkspace", &[])));
        }
        if session.machine.is_none() && !cwd.is_empty() && !Path::new(&cwd).is_dir() {
            return Err(invalid_input(t("server.session.workspace.badCwd", &[("cwd", cwd.into())])));
        }
        let snap = self.workspace_snapshot(&session.id);
        let next_meta = apply_workspace_input_updates(&mut session, snap, &input);
        if let Some(agent) = self.live_agent(&session.id) {
            let applied = apply_live_config(
                agent.as_ref(),
                input.model.as_deref().map(str::trim).filter(|m| !m.is_empty()),
                input.effort.as_deref().map(str::trim).filter(|e| !e.is_empty()),
                input.permission_mode,
            )
            .await?;
            if let LiveConfig::NeedsRelaunch = applied {
                return self.relaunch_with_config(session, next_meta).await;
            }
            self.set_workspace_meta(&session.id, next_meta).await;
            self.notify_workspace(&session.id);
            return Ok(self.workspace_reply(self.session(&session.id).await.unwrap_or(session)).await);
        }
        let effective_cwd = if cwd.is_empty() { session.cwd.as_deref().unwrap_or("") } else { &cwd };
        let resolved_repo = self
            .resolve_workspace_repo(effective_cwd, input.repo.as_deref().or_else(|| session.repo_name()))
            .await;
        prepare_relaunch_session(&mut session, cwd, input, resolved_repo, next_meta.permission_mode);
        let session = self.launch_workspace_agent(session, next_meta, true).await?;
        Ok(self.workspace_reply(session).await)
    }

    async fn create_workspace(&self, cwd: String, input: SessionOpenWorkspaceInput) -> Result<SessionWorkspace> {
        let profile_id = input.profile.as_deref().map(str::trim).filter(|p| !p.is_empty()).map(String::from);
        let drive = if let Some(pid) = profile_id.as_deref() {
            self.0.drivers.drive_profile(pid, input.model.as_deref(), input.effort.as_deref()).await?
        } else {
            let runtime_id = input.runtime.trim();
            if runtime_id.is_empty() {
                return Err(invalid_input(t("server.session.workspace.runtimeRequired", &[])));
            }
            self.0
                .drivers
                .drive_runtime(runtime_id, input.model.as_deref(), input.effort.as_deref())
                .await?
        };
        if drive.is_local && !cwd.is_empty() && !Path::new(&cwd).is_dir() {
            return Err(invalid_input(t("server.session.workspace.badCwd", &[("cwd", cwd.into())])));
        }
        let number = {
            let _write = self.0.write_lock.lock().await;
            self.0.host.next_seq("session", 0).await.map_err(RuntimeError::Store)?
        };
        let id = format!("w{number}");
        let permission_mode = input.permission_mode.unwrap_or(SessionPermissionMode::Bypass);
        let effective_effort = drive
            .effort
            .clone()
            .filter(|_| !drive.runtime.refused_options().contains(&RefusableOption::Effort));
        let title = input.title.as_deref().map(str::trim).filter(|t| !t.is_empty()).map(String::from);
        let repo_name = if drive.is_local {
            self.resolve_workspace_repo(&cwd, input.repo.as_deref()).await
        } else {
            input.repo.filter(|r| !r.trim().is_empty())
        };
        let policy = if !cwd.is_empty() || repo_name.is_some() {
            ExecutionPolicy::DirectCwd {
                repo: repo_name.clone(),
                permission_mode,
            }
        } else {
            ExecutionPolicy::SandboxDir
        };

        let mut session = Session::new(
            &id,
            SessionController::User,
            title.clone().unwrap_or_else(|| drive.name.clone()),
            drive.runtime_id.clone(),
            policy,
            self.0.host.now(),
        );
        session.profile = profile_id;
        session.machine = (!drive.is_local).then(|| drive.machine_id.clone());
        session.brief = title.clone().unwrap_or_default();
        session.cwd = (!cwd.is_empty()).then(|| cwd.clone());
        session.phase = super::run::resting_phase();

        let meta = WorkspaceMeta {
            title,
            model: drive.model.clone(),
            effort: effective_effort.clone(),
            permission_mode,
        };
        let launched = self
            .spawn_workspace_agent(session, &drive, meta, &cwd, repo_name.as_deref(), None, true)
            .await?;
        Ok(self.workspace_reply(launched).await)
    }

    #[allow(clippy::too_many_arguments)]
    async fn spawn_workspace_agent(
        &self,
        session: Session,
        drive: &super::driver::Drive,
        meta: WorkspaceMeta,
        cwd: &str,
        repo_name: Option<&str>,
        resume: Option<String>,
        include_persona: bool,
    ) -> Result<Session> {
        let id = session.id.clone();
        let mut mcp_servers: Vec<_> = self.door_for(&id).into_iter().collect();
        mcp_servers.extend(drive.mcp_servers.iter().cloned());
        let remote_dispatch = self.build_workspace_dispatch_meta(&id, drive, repo_name).await;
        let spawn_cwd = if !cwd.is_empty() {
            PathBuf::from(cwd)
        } else if drive.is_local {
            std::env::temp_dir()
        } else {
            PathBuf::new()
        };
        let trace_id = Some(v_telemetry::current_trace_id().unwrap_or_else(vibevalley_protocol::new_trace_id));
        let (system_prompt, append_system_prompt) = if include_persona {
            match &drive.persona {
                Some(super::driver::Persona::Replace(p)) => (Some(p.clone()), None),
                Some(super::driver::Persona::System(p)) => (None, Some(p.clone())),
                _ => (None, None),
            }
        } else {
            (None, None)
        };
        let opts = SessionOptions {
            cwd: spawn_cwd,
            model: meta.model.clone(),
            resume,
            permission_mode: to_oar_permission(meta.permission_mode),
            system_prompt,
            append_system_prompt,
            disallowed_tools: if include_persona { drive.disallowed_tools.clone() } else { Vec::new() },
            env: drive.env.clone(),
            record_to: Some(self.record_path(&id)),
            effort: meta.effort.clone(),
            mcp_servers,
            remote_dispatch,
            trace_id,
            ..Default::default()
        };
        let agent = self.open_runtime_for_session(drive.runtime.as_ref(), &session, opts).await?;
        self.go_live(agent, session.clone(), None).await?;
        self.set_workspace_meta(&id, meta).await;
        self.notify_workspace(&id);
        Ok(self.session(&id).await.unwrap_or(session))
    }

    async fn build_workspace_dispatch_meta(&self, id: &str, drive: &super::driver::Drive, repo_name: Option<&str>) -> Option<v_oar::RemoteDispatchMeta> {
        if drive.is_local {
            return None;
        }
        let repo_ref = match repo_name {
            Some(r) => Some(self.resolve_remote_repo_ref(r).await),
            None => None,
        };
        Some(v_oar::RemoteDispatchMeta {
            session_id: Some(id.to_string()),
            repo_ref,
            branch: None,
            base_ref: None,
            mcp_session_token: Some(self.mcp_token_for(id)),
        })
    }

    pub(super) async fn set_workspace_meta(&self, session_id: &str, meta: WorkspaceMeta) {
        self.save_workspace_meta(session_id, &meta).await;
        let mut map = self.0.slots.lock();
        let ws = self.ensure_workspace_entry(&mut map, session_id);
        ws.meta = meta;
    }

    pub(super) async fn launch_workspace_agent(&self, mut session: Session, mut meta: WorkspaceMeta, try_resume: bool) -> Result<Session> {
        let cwd = session.cwd.clone().unwrap_or_default();
        let runtime_target = match session.machine.as_deref() {
            Some(machine) if !machine.is_empty() => format!("{machine}/{}", session.runtime),
            _ => session.runtime.clone(),
        };
        let drive = self
            .0
            .drivers
            .drive_runtime(&runtime_target, meta.model.as_deref(), meta.effort.as_deref())
            .await?;
        if drive.is_local && !cwd.is_empty() && !Path::new(&cwd).is_dir() {
            return Err(invalid_input(t("server.session.workspace.badCwd", &[("cwd", cwd.into())])));
        }
        meta.model = drive.model.clone();
        meta.effort = drive
            .effort
            .clone()
            .filter(|_| !drive.runtime.refused_options().contains(&RefusableOption::Effort));
        let resume = if try_resume && drive.runtime.capabilities().resume {
            self.extra(&session.id).agent_session
        } else {
            None
        };
        let repo_name = session.repo_name().map(str::to_string);
        session.phase = super::run::resting_phase();
        self.spawn_workspace_agent(session, &drive, meta, &cwd, repo_name.as_deref(), resume, false)
            .await
    }
}
