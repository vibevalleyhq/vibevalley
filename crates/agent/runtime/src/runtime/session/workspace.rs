//! Direct user workspace chat sessions (`session.openWorkspace`, `session.send`,
//! `session.respondPermission`, `session.respondInteraction`,
//! `session.setConfig`): a `Session` with `SessionController::User` and
//! `ExecutionPolicy::DirectCwd`, reusing `SessionEngine::go_live`,
//! `pump`, and `Trajectory`.

use std::path::{Path, PathBuf};

use tokio::sync::mpsc;
use vibevalley_i18n::t;
use vibevalley_oar::{
    AgentError, ContentBlock, InteractionDecision, InteractionOption, PermissionDecision, PermissionMode, RefusableOption, SessionOptions, StopReason,
    SwarmMemberState, TurnOptions, Usage,
};
use vibevalley_protocol::{
    ApiError, BizCode, EventTokens, ExecutionPolicy, Outcome, Phase, PhaseFailed, PhaseResting, Session, SessionAction, SessionChildStep, SessionChildToolCall,
    SessionChildTranscript, SessionChildTranscriptInput, SessionController, SessionInteractionOption, SessionInteractionRequest, SessionOpenWorkspaceInput,
    SessionPermissionDecision, SessionPermissionMode, SessionPermissionRequest, SessionRespondInteractionInput, SessionRespondPermissionInput,
    SessionSendInput, SessionSetConfigInput, SessionSlashCommand, SessionSwarmMember, SessionSwarmMemberState, SessionSwarmMessage, SessionSwarmOverview,
    SessionSwarmRole, SessionSwarmState, SessionSwarmThread, SessionWorkspace, Spent,
};

use vibevalley_core::error::{LookIn, missing};

use super::engine::{PermissionEvent, SessionEngine};
use super::mailbox::MailboxSource;
use crate::runtime::{Result, RuntimeError, Step};
use crate::store_types::SessionConfig;

vibevalley_kit::mirror_enum!(
    pub(super) fn to_oar_permission(SessionPermissionMode) -> PermissionMode {
        Ask, AcceptEdits, Bypass, Plan
    }
    extra {
        SessionPermissionMode::ReadOnly => PermissionMode::Plan,
    }
);

// The mode a runtime reports it switched to; its plan mode is `Plan` (never `ReadOnly`, which only we ask for).
vibevalley_kit::mirror_enum!(
    pub(super) fn from_oar_permission(PermissionMode) -> SessionPermissionMode {
        Ask, AcceptEdits, Bypass, Plan
    }
);

vibevalley_kit::mirror_enum!(
    fn allow_permission_decision(SessionPermissionDecision) -> Option<PermissionDecision> {
        AllowOnce, AllowAlways
    }
    extra {
        SessionPermissionDecision::Deny => None,
    }
);

vibevalley_kit::mirror_enum!(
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

fn missing_session(id: &str) -> RuntimeError {
    RuntimeError::Api(missing(t("server.helperRef", &[("id", id.into())]), LookIn::Session))
}

fn invalid_input(message: String) -> RuntimeError {
    RuntimeError::Api(ApiError::new(BizCode::InvalidInput, message))
}

pub fn apply_workspace_input_updates(session: &mut Session, mut snap: WorkspaceSnapshot, input: &SessionOpenWorkspaceInput) -> WorkspaceMeta {
    let model_opt = input.model.as_deref().map(str::trim).filter(|m| !m.is_empty());
    let effort_opt = input.effort.as_deref().map(str::trim).filter(|e| !e.is_empty());
    let model_changed = model_opt.is_some_and(|m| snap.model.as_deref() != Some(m));
    if let Some(m) = model_opt {
        snap.model = Some(m.to_string());
    }
    if let Some(e) = effort_opt {
        snap.effort = Some(e.to_string());
    } else if model_changed {
        snap.effort = None;
    }
    if let Some(p) = input.permission_mode {
        snap.permission_mode = p;
    }
    if let Some(title) = input.title.as_deref().map(str::trim).filter(|t| !t.is_empty()) {
        snap.title = Some(title.to_string());
        session.name = title.to_string();
        if session.brief.is_empty() {
            session.brief = title.to_string();
        }
    }
    WorkspaceMeta {
        title: snap.title,
        model: snap.model,
        effort: snap.effort,
        permission_mode: snap.permission_mode,
    }
}

/// How a live agent took a config change.
pub(super) enum LiveConfig {
    Applied,
    /// The runtime cannot change it in place; it takes it at its next launch.
    NeedsRelaunch,
}

/// Asks the live agent to switch; a refusal is the user's to see, never dropped.
pub(super) async fn apply_live_config(
    agent: &dyn vibevalley_oar::Session,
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

fn prepare_relaunch_session(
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

fn refused_session(message: String) -> RuntimeError {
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

    fn ensure_workspace_entry<'a>(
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

    async fn workspace_reply(&self, session: Session) -> SessionWorkspace {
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
            if let Some(inferred) = repos.infer_name_for_dir_async(Path::new(cwd)).await {
                return Some(inferred);
            }
            if let Some(name) = &requested
                && repos.exists_async(name).await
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
        session.phase = Phase::Resting(PhaseResting {});

        let meta = WorkspaceMeta {
            title,
            model: drive.model.clone(),
            effort: effective_effort.clone(),
            permission_mode,
        };
        let mut mcp_servers: Vec<_> = self.door_for(&id).into_iter().collect();
        mcp_servers.extend(drive.mcp_servers.iter().cloned());
        let env = drive.env.clone();
        let remote_dispatch = self.build_workspace_dispatch_meta(&id, &drive, repo_name.as_deref()).await;
        let spawn_cwd = if !cwd.is_empty() {
            PathBuf::from(&cwd)
        } else if drive.is_local {
            std::env::temp_dir()
        } else {
            PathBuf::new()
        };
        let trace_id = Some(vibevalley_kit::trace::current_trace_id().unwrap_or_else(vibevalley_protocol::new_trace_id));
        let system_prompt = match &drive.persona {
            Some(super::driver::Persona::Replace(persona)) => Some(persona.clone()),
            _ => None,
        };
        let append_system_prompt = match &drive.persona {
            Some(super::driver::Persona::System(persona)) => Some(persona.clone()),
            _ => None,
        };
        let opts = SessionOptions {
            cwd: spawn_cwd,
            model: drive.model.clone(),
            resume: None,
            permission_mode: to_oar_permission(permission_mode),
            system_prompt,
            append_system_prompt,
            disallowed_tools: drive.disallowed_tools.clone(),
            env,
            record_to: Some(self.record_path(&id)),
            effort: effective_effort,
            mcp_servers,
            remote_dispatch,
            trace_id,
            ..Default::default()
        };
        let agent = self.open_runtime_for_session(drive.runtime.as_ref(), &session, opts).await?;
        self.go_live(agent, session.clone(), None).await?;
        self.set_workspace_meta(&id, meta).await;
        self.notify_workspace(&id);
        Ok(self.workspace_reply(self.session(&id).await.unwrap_or(session)).await)
    }

    async fn build_workspace_dispatch_meta(
        &self,
        id: &str,
        drive: &super::driver::Drive,
        repo_name: Option<&str>,
    ) -> Option<vibevalley_oar::RemoteDispatchMeta> {
        if drive.is_local {
            return None;
        }
        let repo_ref = match repo_name {
            Some(r) => Some(self.resolve_remote_repo_ref(r).await),
            None => None,
        };
        Some(vibevalley_oar::RemoteDispatchMeta {
            session_id: Some(id.to_string()),
            repo_ref,
            branch: None,
            base_ref: None,
            mcp_session_token: Some(self.mcp_token_for(id)),
        })
    }

    async fn set_workspace_meta(&self, session_id: &str, meta: WorkspaceMeta) {
        self.save_workspace_meta(session_id, &meta).await;
        let mut map = self.0.slots.lock();
        let ws = self.ensure_workspace_entry(&mut map, session_id);
        ws.meta = meta;
    }

    async fn launch_workspace_agent(&self, mut session: Session, mut meta: WorkspaceMeta, try_resume: bool) -> Result<Session> {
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
        let mut mcp_servers: Vec<_> = self.door_for(&session.id).into_iter().collect();
        mcp_servers.extend(drive.mcp_servers.iter().cloned());
        let env = drive.env.clone();
        let remote_dispatch = self.build_workspace_dispatch_meta(&session.id, &drive, session.repo_name()).await;
        let spawn_cwd = if !cwd.is_empty() {
            PathBuf::from(&cwd)
        } else if drive.is_local {
            std::env::temp_dir()
        } else {
            PathBuf::new()
        };
        let trace_id = Some(vibevalley_kit::trace::current_trace_id().unwrap_or_else(vibevalley_protocol::new_trace_id));
        let opts = SessionOptions {
            cwd: spawn_cwd,
            model: meta.model.clone(),
            resume,
            permission_mode: to_oar_permission(meta.permission_mode),
            env,
            record_to: Some(self.record_path(&session.id)),
            effort: meta.effort.clone(),
            mcp_servers,
            remote_dispatch,
            trace_id,
            ..Default::default()
        };
        let agent = self.open_runtime_for_session(drive.runtime.as_ref(), &session, opts).await?;
        session.phase = Phase::Resting(PhaseResting {});
        self.go_live(agent, session.clone(), None).await?;
        self.set_workspace_meta(&session.id, meta).await;
        self.notify_workspace(&session.id);
        Ok(self.session(&session.id).await.unwrap_or(session))
    }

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
            if let Some(res) = self.0.host.attachment_file_async(&att_id).await {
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
        let mail_key = format!("ws:{}:{}", session.id, uuid::Uuid::new_v4());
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
            if let Err(phase_err) = self.persist_phase_change(&session.id, Phase::Failed(PhaseFailed {}), None, None).await {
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
        let snap = self.workspace_snapshot(&session.id);
        let mut next = WorkspaceMeta {
            title: snap.title,
            model: snap.model,
            effort: snap.effort,
            permission_mode: snap.permission_mode,
        };
        let model_opt = input.model.as_deref().map(str::trim).filter(|m| !m.is_empty());
        let effort_opt = input.effort.as_deref().map(str::trim).filter(|e| !e.is_empty());
        let model_changed = model_opt.is_some_and(|m| next.model.as_deref() != Some(m));
        if let Some(m) = model_opt {
            next.model = Some(m.to_string());
        }
        if let Some(e) = effort_opt {
            next.effort = Some(e.to_string());
        } else if model_changed {
            next.effort = None;
        }
        if let Some(p) = input.permission_mode {
            next.permission_mode = p;
        }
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
    async fn relaunch_with_config(&self, session: Session, meta: WorkspaceMeta) -> Result<SessionWorkspace> {
        let current = self.session(&session.id).await.unwrap_or(session);
        if current.phase.is_working() {
            return Err(refused_session(t("server.session.workspace.configBusy", &[])));
        }
        self.retire_live_agent(&current.id).await;
        let relaunched = self.launch_workspace_agent(current, meta, true).await?;
        Ok(self.workspace_reply(relaunched).await)
    }

    /// The runtime reports it switched mode (an approved plan leaves plan mode); the chat follows.
    pub(super) async fn on_workspace_permission_mode_changed(&self, session_id: &str, mode: PermissionMode) {
        let mode = from_oar_permission(mode);
        let updated = {
            let mut map = self.0.slots.lock();
            let ws = self.ensure_workspace_entry(&mut map, session_id);
            (ws.meta.permission_mode != mode).then(|| {
                ws.meta.permission_mode = mode;
                ws.meta.clone()
            })
        };
        if let Some(meta) = updated {
            self.save_workspace_meta(session_id, &meta).await;
            self.notify_workspace(session_id);
        }
    }

    pub(super) fn on_workspace_commands(&self, session_id: &str, commands: Vec<vibevalley_oar::SlashCommand>) {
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
        let mut updated = None;
        {
            let mut map = self.0.slots.lock();
            let ws = self.ensure_workspace_entry(&mut map, session_id);
            if ws.meta.model.is_none() {
                ws.meta.model = Some(model);
                updated = Some(ws.meta.clone());
            }
        }
        if let Some(meta) = updated {
            self.save_workspace_meta(session_id, &meta).await;
            self.notify_workspace(session_id);
        }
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
            if let Err(err) = self.persist_phase_change(session_id, Phase::Resting(PhaseResting {}), None, None).await {
                tracing::warn!(session_id, error = %err, "failed to persist Resting phase after workspace pump exit");
            }
            self.notify_workspace(session_id);
        } else if had_pending {
            self.notify_workspace(session_id);
        }
    }
}
