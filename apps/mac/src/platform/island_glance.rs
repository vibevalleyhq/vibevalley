use std::collections::{BTreeMap, HashMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::Arc;

use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ActorRef, Agent, AgentRole, BoardSlice, HostIslandAgentPolicy, HostIslandAgentVisibility, HostIslandCompactStyle, HostIslandTriggerMode, Issue,
    IssueStageKind, LiveEvent, OpsSlice, OrchestratorLook, PhaseView, SessionAction, SessionView, SessionsSlice, Species, StuckReason, ToolAction,
};
pub use vibevalley_protocol::{HostIslandActivityKind as ActivityKind, HostIslandGlance as Glance, HostIslandGlanceRow as Row, HostIslandGlanceStrip as Strip};

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct IslandSettings {
    pub trigger_mode: HostIslandTriggerMode,
    pub compact_style: HostIslandCompactStyle,
    pub redact_details: bool,
    pub agent_policies: BTreeMap<String, HostIslandAgentPolicy>,
}

impl IslandSettings {
    pub fn from_ui(settings: &crate::platform::theme::Settings) -> Self {
        Self {
            trigger_mode: settings.island_trigger_mode,
            compact_style: settings.island_compact_style,
            redact_details: settings.island_redact_details,
            agent_policies: settings.island_agent_policies.clone(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LiveActivity {
    pub at: i64,
    pub kind: ActivityKind,
    pub target: Option<String>,
    pub error: Option<String>,
}

#[derive(Debug, Default)]
struct AssetPathCache {
    assets_dir: Option<PathBuf>,
    files: HashMap<(&'static str, String), Option<String>>,
}

impl AssetPathCache {
    fn resolve_file(&mut self, sub: &'static str, name: String) -> Option<String> {
        let dir: &Path = self.assets_dir.get_or_insert_with(crate::platform::assets::assets_dir);
        self.files
            .entry((sub, name))
            .or_insert_with_key(|(sub, name)| {
                let path = dir.join(sub).join(name);
                path.is_file().then(|| path.to_string_lossy().into_owned())
            })
            .clone()
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum IslandClickTarget {
    Route(String),
    WorkspaceSession {
        session_id: String,
        cwd: PathBuf,
        runtime: Option<String>,
    },
}

fn percent_encode_path_segment(input: &str) -> String {
    let mut out = String::with_capacity(input.len());
    for byte in input.bytes() {
        let safe = byte.is_ascii_alphanumeric() || matches!(byte, b'-' | b'_' | b'.' | b'~');
        if safe {
            out.push(byte as char);
        } else {
            use std::fmt::Write as _;
            let _ = write!(out, "%{byte:02X}");
        }
    }
    out
}

/// Resolves the canonical click target for a session shown in the Dynamic Island.
pub fn click_target_for_session(session: &SessionView) -> IslandClickTarget {
    if let Some(issue_id) = session.issue.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        return IslandClickTarget::Route(format!("/issues/{issue_id}"));
    }
    let cwd = session.cwd.as_deref().map(str::trim).filter(|s| !s.is_empty());
    let channel = session.channel.as_deref().map(str::trim).filter(|s| !s.is_empty());
    if let Some(cwd) = cwd
        && (session.free_user || (!session.orchestrator && channel.is_none()))
    {
        return IslandClickTarget::WorkspaceSession {
            session_id: session.id.clone(),
            cwd: PathBuf::from(cwd),
            runtime: (!session.runtime.trim().is_empty()).then(|| session.runtime.clone()),
        };
    }
    if let Some(channel_id) = channel {
        return IslandClickTarget::Route(format!("/chat/{}", percent_encode_path_segment(channel_id)));
    }
    if session.orchestrator {
        return IslandClickTarget::Route("/chat".into());
    }
    IslandClickTarget::Route(format!("/runs?session={}", session.id))
}

#[derive(Debug, Default)]
pub struct IslandState {
    pub board: Option<Arc<BoardSlice>>,
    pub sessions: Option<Arc<SessionsSlice>>,
    pub ops: Option<Arc<OpsSlice>>,
    pub agents: HashMap<String, Agent>,
    pub live_sessions: HashMap<String, LiveActivity>,
    pub targets: HashMap<String, IslandClickTarget>,
    asset_cache: AssetPathCache,
}

impl IslandState {
    pub fn set_agents(&mut self, agents: Vec<Agent>) {
        self.agents = agents.into_iter().map(|a| (a.id.clone(), a)).collect();
    }

    pub fn apply_board(&mut self, board: Arc<BoardSlice>) {
        self.board = Some(board);
    }

    pub fn apply_sessions(&mut self, sessions: Arc<SessionsSlice>) {
        let active_ids: HashSet<&str> = sessions.sessions.iter().map(|s| s.id.as_str()).collect();
        self.live_sessions.retain(|id, _| active_ids.contains(id.as_str()));
        self.sessions = Some(sessions);
    }

    pub fn apply_ops(&mut self, ops: Arc<OpsSlice>) {
        self.ops = Some(ops);
    }

    pub fn apply_live(&mut self, event: &LiveEvent) {
        use vibevalley_protocol::SessionEventKind as K;
        let LiveEvent::Event(ev) = event else { return };
        let act = &ev.activity;
        let next = match &act.kind {
            K::RunEnd { .. } | K::RunStart { .. } | K::UserMessage { .. } => {
                self.live_sessions.remove(&ev.id);
                return;
            }
            K::ToolCall { action, input, tool, text, .. } => {
                let kind = match action {
                    Some(ToolAction::EditFile) => ActivityKind::Editing,
                    Some(ToolAction::RunCommand) => ActivityKind::RunningCmd,
                    Some(ToolAction::Search | ToolAction::Web | ToolAction::ReadFile) => ActivityKind::Searching,
                    Some(ToolAction::Mcp | ToolAction::Wait | ToolAction::Other) | None => ActivityKind::Working,
                };
                let target = extract_tool_target(*action, input.as_deref(), tool.as_deref(), text);
                LiveActivity {
                    at: ev.at,
                    kind,
                    target,
                    error: None,
                }
            }
            K::AssistantThinking { .. } => LiveActivity {
                at: ev.at,
                kind: ActivityKind::Thinking,
                target: None,
                error: None,
            },
            K::AssistantMessage { .. } | K::LlmRetry { .. } | K::PermissionResolved { .. } | K::InteractionResolved { .. } => LiveActivity {
                at: ev.at,
                kind: ActivityKind::Working,
                target: None,
                error: None,
            },
            K::PermissionRequest { permission, .. } => LiveActivity {
                at: ev.at,
                kind: ActivityKind::Asking,
                target: permission.as_ref().map(|p| p.summary.clone()).filter(|s| !s.is_empty()),
                error: None,
            },
            K::InteractionRequest { interaction, .. } => LiveActivity {
                at: ev.at,
                kind: ActivityKind::Asking,
                target: interaction.as_ref().map(|i| i.question.clone()).filter(|s| !s.is_empty()),
                error: None,
            },
            K::RunError { text, .. } => LiveActivity {
                at: ev.at,
                kind: ActivityKind::Error,
                target: None,
                error: (!text.trim().is_empty()).then(|| text.trim().to_string()),
            },
            _ => return,
        };
        self.live_sessions.insert(ev.id.clone(), next);
    }

    pub fn has_unknown_profiles(&self) -> bool {
        let missing_session = self
            .sessions
            .as_ref()
            .is_some_and(|s| s.sessions.iter().any(|x| x.profile.as_ref().is_some_and(|p| !self.agents.contains_key(p))));
        let missing_board = self
            .board
            .as_ref()
            .is_some_and(|b| b.issues.iter().any(|i| i.assignments.iter().any(|a| !self.agents.contains_key(&a.agent))));
        missing_session || missing_board
    }

    pub fn build_glance(&mut self, settings: &IslandSettings) -> Glance {
        let is_en = vibevalley_core::i18n::locale() == "en";
        let Self {
            board,
            sessions,
            agents,
            live_sessions,
            targets,
            asset_cache,
            ..
        } = self;
        let sessions = sessions.as_ref().map_or(&[][..], |s| s.sessions.as_slice());
        let mut bound_sessions: HashSet<String> = HashSet::new();

        // Keep previously seen targets across refreshes so clicking a card that just finished never
        // falls back to a broken `/issues/<session_id>` route; prune only if the cache grows large.
        if targets.len() > 256 {
            let live_ids: HashSet<&str> = sessions
                .iter()
                .map(|s| s.id.as_str())
                .chain(board.iter().flat_map(|b| b.issues.iter().map(|i| i.id.as_str())))
                .collect();
            targets.retain(|id, _| live_ids.contains(id.as_str()));
        }

        // Record click targets for all sessions upfront so even non-working or just-finished sessions stay resolvable.
        for session in sessions {
            targets.insert(session.id.clone(), click_target_for_session(session));
        }

        let mut entries: Vec<(bool, Row)> = Vec::new();
        let mut push_if_kept = |row: Row, target: IslandClickTarget, policy: Option<&HostIslandAgentPolicy>| {
            targets.insert(row.issue.clone(), target);
            if should_keep_row(&row, policy, settings.trigger_mode) {
                let pinned = policy.and_then(|p| p.visibility) == Some(HostIslandAgentVisibility::Pinned);
                entries.push((pinned, row));
            }
        };

        let ctx = BuildCtx {
            redact: settings.redact_details,
            is_en,
        };

        if let Some(board) = board.as_ref() {
            for issue in &board.issues {
                let Some(tone) = issue_tone(issue.stage.state) else { continue };
                let session = find_session_for_issue(issue, sessions);
                if let Some(s) = session {
                    bound_sessions.insert(s.id.clone());
                }
                let live = session.and_then(|s| live_sessions.get(&s.id));
                let agent_id = session
                    .and_then(|s| s.profile.clone())
                    .or_else(|| active_assignment_agent(issue))
                    .or_else(|| owner_agent_id(issue));
                let agent = agent_id.as_deref().and_then(|id| agents.get(id));
                let policy = agent_id.as_deref().and_then(|id| settings.agent_policies.get(id));
                let row = build_issue_row(issue, tone, session, live, agent_id, agent, policy, asset_cache, &ctx);
                push_if_kept(row, IslandClickTarget::Route(format!("/issues/{}", issue.id)), policy);
            }
        }

        for session in sessions {
            if bound_sessions.contains(&session.id) {
                continue;
            }
            let PhaseView::Working(working_phase) = &session.phase else { continue };
            let live = live_sessions.get(&session.id);
            let agent_id = session.profile.clone();
            let agent = agent_id.as_deref().and_then(|id| agents.get(id));
            let policy = agent_id.as_deref().and_then(|id| settings.agent_policies.get(id));
            let row = build_session_row(session, working_phase.since, live, agent_id, agent, policy, asset_cache, &ctx);
            push_if_kept(row, click_target_for_session(session), policy);
        }

        let working = entries.iter().filter(|(_, r)| r.tone == "working").count();
        let waiting = entries.len() - working;
        entries.sort_by_key(|(pinned, r)| (!*pinned, row_priority(r), r.agent_id.is_none(), r.number == 0, r.number, r.issue.clone()));
        entries.truncate(12);

        Glance {
            working,
            waiting,
            strip: Strip {
                working: t("desktop.working", &[("n", working.into())]),
                waiting: t("desktop.waiting", &[("n", waiting.into())]),
                idle: t("desktop.islandIdle", &[]),
            },
            rows: entries.into_iter().map(|(_, r)| r).collect(),
            compact_style: settings.compact_style,
            trigger_mode: settings.trigger_mode,
        }
    }
}

#[cfg(test)]
pub fn glance(board: &BoardSlice) -> Glance {
    let mut state = IslandState {
        board: Some(Arc::new(board.clone())),
        ..IslandState::default()
    };
    state.build_glance(&IslandSettings::default())
}

fn issue_tone(stage: IssueStageKind) -> Option<&'static str> {
    match stage {
        IssueStageKind::Working => Some("working"),
        IssueStageKind::Asking | IssueStageKind::Reviewing => Some("waiting"),
        IssueStageKind::Stuck => Some("stuck"),
        IssueStageKind::Draft | IssueStageKind::Queued | IssueStageKind::Done | IssueStageKind::Canceled => None,
    }
}

fn should_keep_row(row: &Row, policy: Option<&HostIslandAgentPolicy>, trigger: HostIslandTriggerMode) -> bool {
    let vis = policy.and_then(|p| p.visibility).unwrap_or(HostIslandAgentVisibility::Normal);
    match vis {
        HostIslandAgentVisibility::Muted => return false,
        HostIslandAgentVisibility::AlertsOnly => {
            if row.tone == "working" && !row.needs_human {
                return false;
            }
        }
        HostIslandAgentVisibility::Pinned | HostIslandAgentVisibility::Normal => {}
    }
    !(trigger == HostIslandTriggerMode::AlertsOnly && row.tone == "working" && !row.needs_human)
}

fn row_priority(row: &Row) -> u8 {
    match (row.tone.as_str(), row.activity_kind) {
        ("waiting", ActivityKind::Asking) => 0,
        ("stuck", _) => 1,
        ("working", _) => 2,
        // Passive review backlog never crowds out actively working agents or urgent blockers.
        _ => 3,
    }
}

fn owner_agent_id(issue: &Issue) -> Option<String> {
    match issue.owner.as_ref()? {
        ActorRef::Agent { id } => {
            let trimmed = id.trim();
            (!trimmed.is_empty()).then(|| trimmed.to_owned())
        }
        ActorRef::User { .. } => None,
    }
}

fn active_assignment_agent(issue: &Issue) -> Option<String> {
    issue
        .assignments
        .iter()
        .rev()
        .find(|a| a.ended_at.is_none())
        .or_else(|| issue.assignments.last())
        .map(|a| a.agent.clone())
}

fn find_session_for_issue<'a>(issue: &Issue, sessions: &'a [SessionView]) -> Option<&'a SessionView> {
    if let Some(latest) = issue.latest_session_id()
        && let Some(found) = sessions.iter().find(|s| &s.id == latest)
    {
        return Some(found);
    }
    let mut matches: Vec<&SessionView> = sessions.iter().filter(|s| issue.executions().any(|e| e.session() == s.id)).collect();
    if let Some(working) = matches.iter().copied().find(|s| matches!(s.phase, PhaseView::Working(_))) {
        return Some(working);
    }
    matches.pop()
}

struct BuildCtx {
    redact: bool,
    is_en: bool,
}

struct RowMeta<'a> {
    session: Option<&'a SessionView>,
    agent_id: Option<String>,
    agent: Option<&'a Agent>,
    policy: Option<&'a HostIslandAgentPolicy>,
    asset_cache: &'a mut AssetPathCache,
}

struct RowSpec {
    id: String,
    number: i64,
    title: String,
    tone: &'static str,
    needs_human: bool,
    activity_kind: ActivityKind,
    activity_detail: String,
    since_ms: Option<i64>,
}

fn assemble_row(spec: RowSpec, meta: RowMeta<'_>) -> Row {
    let since_ms = spec.since_ms.filter(|&ms| ms > 0);
    let agent_name = meta.agent.map(|a| a.name.clone()).or_else(|| meta.session.map(|s| s.name.clone()));
    let agent_code = meta.agent.map(|a| a.code.clone()).filter(|c| !c.is_empty());
    let runtime = meta.agent.map(|a| a.runtime.as_str()).or_else(|| meta.session.map(|s| s.runtime.as_str()));
    let avatar_path = resolve_avatar_path(meta.asset_cache, meta.agent, meta.agent_id.as_deref());
    let runtime_icon_path = runtime.and_then(|r| resolve_runtime_icon_path(meta.asset_cache, r));
    let doing = match &agent_name {
        Some(name) => format!("{name} · {}", spec.activity_detail),
        None => spec.activity_detail.clone(),
    };
    Row {
        issue: spec.id,
        number: spec.number,
        title: spec.title,
        doing,
        tone: spec.tone.into(),
        agent_id: meta.agent_id,
        agent_name,
        agent_code,
        avatar_path,
        runtime_icon_path,
        activity_kind: spec.activity_kind,
        activity_detail: spec.activity_detail,
        since_ms,
        needs_human: spec.needs_human,
        ring_tone: meta.policy.and_then(|p| p.ring_tone.clone()).filter(|s| !s.is_empty()),
        show_runtime_badge: meta.policy.and_then(|p| p.show_runtime_badge).unwrap_or(true),
    }
}

#[allow(clippy::too_many_arguments)]
fn build_issue_row(
    issue: &Issue,
    tone: &'static str,
    session: Option<&SessionView>,
    live: Option<&LiveActivity>,
    agent_id: Option<String>,
    agent: Option<&Agent>,
    policy: Option<&HostIslandAgentPolicy>,
    asset_cache: &mut AssetPathCache,
    ctx: &BuildCtx,
) -> Row {
    let mut resolved_tone = tone;
    let mut needs_human = tone != "working";
    let (activity_kind, activity_detail) = match issue.stage.state {
        IssueStageKind::Asking => {
            let summary = live
                .filter(|l| l.kind == ActivityKind::Asking)
                .and_then(|l| l.target.as_deref())
                .or_else(|| issue.questions.last().map(|q| q.question.as_str()));
            (ActivityKind::Asking, format_activity(ActivityKind::Asking, summary, ctx.redact, ctx.is_en))
        }
        IssueStageKind::Reviewing => (ActivityKind::Reviewing, format_activity(ActivityKind::Reviewing, None, ctx.redact, ctx.is_en)),
        IssueStageKind::Stuck => {
            let reason = stuck_reason_text(issue.stage.stuck, ctx.is_en);
            (ActivityKind::Error, format_activity(ActivityKind::Error, Some(reason), ctx.redact, ctx.is_en))
        }
        IssueStageKind::Working => {
            if let Some(live) = live {
                if live.kind == ActivityKind::Asking {
                    resolved_tone = "waiting";
                    needs_human = true;
                } else if live.kind == ActivityKind::Error {
                    resolved_tone = "stuck";
                    needs_human = true;
                }
                let arg = if live.kind == ActivityKind::Error {
                    live.error.as_deref()
                } else {
                    live.target.as_deref()
                };
                (live.kind, format_activity(live.kind, arg, ctx.redact, ctx.is_en))
            } else if let Some(PhaseView::Working(w)) = session.map(|s| &s.phase) {
                activity_from_session_doing(w.doing.action, &w.doing.label, &w.doing.action_text, ctx.redact, ctx.is_en)
            } else {
                (ActivityKind::Working, t(&format!("shared.stage.{}", issue.stage.state.as_str()), &[]))
            }
        }
        _ => (ActivityKind::Working, t(&format!("shared.stage.{}", issue.stage.state.as_str()), &[])),
    };
    let since_ms = session
        .and_then(|s| match &s.phase {
            PhaseView::Working(w) => Some(w.since),
            _ => None,
        })
        .or(issue.stage.since);
    let spec = RowSpec {
        id: issue.id.clone(),
        number: issue.number,
        title: issue.title.clone(),
        tone: resolved_tone,
        needs_human,
        activity_kind,
        activity_detail,
        since_ms,
    };
    assemble_row(
        spec,
        RowMeta {
            session,
            agent_id,
            agent,
            policy,
            asset_cache,
        },
    )
}

#[allow(clippy::too_many_arguments)]
fn build_session_row(
    session: &SessionView,
    since_ms: i64,
    live: Option<&LiveActivity>,
    agent_id: Option<String>,
    agent: Option<&Agent>,
    policy: Option<&HostIslandAgentPolicy>,
    asset_cache: &mut AssetPathCache,
    ctx: &BuildCtx,
) -> Row {
    let (tone, needs_human, activity_kind, activity_detail) = if let Some(live) = live {
        let arg = if live.kind == ActivityKind::Error {
            live.error.as_deref()
        } else {
            live.target.as_deref()
        };
        let detail = format_activity(live.kind, arg, ctx.redact, ctx.is_en);
        match live.kind {
            ActivityKind::Asking => ("waiting", true, ActivityKind::Asking, detail),
            ActivityKind::Error => ("stuck", true, ActivityKind::Error, detail),
            other => ("working", false, other, detail),
        }
    } else if let PhaseView::Working(w) = &session.phase {
        let (k, d) = activity_from_session_doing(w.doing.action, &w.doing.label, &w.doing.action_text, ctx.redact, ctx.is_en);
        ("working", false, k, d)
    } else {
        ("working", false, ActivityKind::Working, t("shared.stage.working", &[]))
    };
    let title = if session.brief.trim().is_empty() {
        session.name.clone()
    } else {
        truncate_chars(session.brief.trim(), 48)
    };
    let spec = RowSpec {
        id: session.id.clone(),
        number: 0,
        title,
        tone,
        needs_human,
        activity_kind,
        activity_detail,
        since_ms: Some(since_ms),
    };
    assemble_row(
        spec,
        RowMeta {
            session: Some(session),
            agent_id,
            agent,
            policy,
            asset_cache,
        },
    )
}

fn activity_from_session_doing(action: SessionAction, label: &str, action_text: &str, redact: bool, is_en: bool) -> (ActivityKind, String) {
    let trimmed = label.trim();
    match action {
        SessionAction::EditFile => {
            let file = (!trimmed.is_empty()).then(|| basename_or_short(trimmed));
            (ActivityKind::Editing, format_activity(ActivityKind::Editing, file.as_deref(), redact, is_en))
        }
        SessionAction::RunCommand => {
            let cmd = (!trimmed.is_empty()).then(|| short_command(trimmed));
            (
                ActivityKind::RunningCmd,
                format_activity(ActivityKind::RunningCmd, cmd.as_deref(), redact, is_en),
            )
        }
        SessionAction::Thinking => (ActivityKind::Thinking, format_activity(ActivityKind::Thinking, None, redact, is_en)),
        SessionAction::Search | SessionAction::Web | SessionAction::ReadFile => {
            let target = (!trimmed.is_empty()).then(|| basename_or_short(trimmed));
            (
                ActivityKind::Searching,
                format_activity(ActivityKind::Searching, target.as_deref(), redact, is_en),
            )
        }
        SessionAction::SpeakingText => (ActivityKind::Working, if is_en { "Writing update".into() } else { "正在汇报".into() }),
        SessionAction::Wait => (ActivityKind::Working, if is_en { "Waiting".into() } else { "等待中".into() }),
        SessionAction::Mcp | SessionAction::Other | SessionAction::None => {
            let fallback = if !redact && !trimmed.is_empty() {
                truncate_chars(trimmed, 24)
            } else if !action_text.trim().is_empty() {
                action_text.trim().to_string()
            } else {
                format_activity(ActivityKind::Working, None, redact, is_en)
            };
            (ActivityKind::Working, fallback)
        }
    }
}

fn format_activity(kind: ActivityKind, detail: Option<&str>, redact: bool, is_en: bool) -> String {
    let clean = detail.map(str::trim).filter(|s| !s.is_empty() && !redact);
    let pick = |en: &'static str, zh: &'static str| if is_en { en.to_string() } else { zh.to_string() };
    match kind {
        ActivityKind::Editing => clean.map_or_else(
            || pick("Editing file", "正在编辑文件"),
            |f| if is_en { format!("Editing {f}") } else { format!("正在编辑 {f}") },
        ),
        ActivityKind::RunningCmd => clean.map_or_else(
            || pick("Running command", "运行命令中"),
            |c| if is_en { format!("Running {c}") } else { format!("运行 {c}") },
        ),
        ActivityKind::Thinking => pick("Thinking", "深度推理中"),
        ActivityKind::Searching => clean.map_or_else(
            || pick("Searching", "深度检索中"),
            |t| if is_en { format!("Searching {t}") } else { format!("检索 {t}") },
        ),
        ActivityKind::Asking => clean.map_or_else(
            || pick("Needs input", "等你回答"),
            |s| {
                let short = truncate_chars(s, 22);
                if is_en {
                    format!("Needs input: {short}")
                } else {
                    format!("等你回答：{short}")
                }
            },
        ),
        ActivityKind::Reviewing => pick("Ready for review", "等你验收"),
        ActivityKind::Error => clean.map_or_else(
            || pick("Blocked", "执行受阻"),
            |w| {
                let short = truncate_chars(w, 22);
                if is_en { format!("Blocked: {short}") } else { format!("受阻：{short}") }
            },
        ),
        ActivityKind::Working => clean.map_or_else(|| pick("Working", "正在处理"), |t| truncate_chars(t, 24)),
    }
}

fn stuck_reason_text(reason: Option<StuckReason>, is_en: bool) -> &'static str {
    match (reason, is_en) {
        (Some(StuckReason::Conflict), true) => "merge conflict",
        (Some(StuckReason::Conflict), false) => "有冲突",
        (Some(StuckReason::Failed), true) => "run failed",
        (Some(StuckReason::Failed), false) => "没做成",
        (Some(StuckReason::Interrupted), true) => "interrupted",
        (Some(StuckReason::Interrupted), false) => "停在半路",
        (Some(StuckReason::Quiet), true) => "gone quiet",
        (Some(StuckReason::Quiet), false) => "没动静",
        (None, true) => "stuck",
        (None, false) => "卡住了",
    }
}

fn extract_tool_target(action: Option<ToolAction>, input: Option<&str>, tool: Option<&str>, text: &str) -> Option<String> {
    let format_raw = |s: &str| match action {
        Some(ToolAction::RunCommand) => short_command(s),
        Some(ToolAction::EditFile | ToolAction::ReadFile) => basename_or_short(s),
        _ => truncate_chars(s, 22),
    };
    let text = text.trim();
    if !text.is_empty() {
        return Some(format_raw(text));
    }
    let raw = input.map(str::trim).unwrap_or("");
    if raw.starts_with('{')
        && let Ok(val) = serde_json::from_str::<serde_json::Value>(raw)
    {
        for key in [
            "path",
            "file_path",
            "filePath",
            "target_file",
            "targetFile",
            "command",
            "cmd",
            "query",
            "pattern",
            "url",
        ] {
            if let Some(s) = val.get(key).and_then(|v| v.as_str()).map(str::trim).filter(|s| !s.is_empty()) {
                return Some(format_raw(s));
            }
        }
    }
    if !raw.is_empty() {
        return Some(format_raw(raw));
    }
    tool.map(str::trim).filter(|s| !s.is_empty()).map(|s| truncate_chars(s, 20))
}

fn basename_or_short(raw: &str) -> String {
    let first_line = raw.lines().next().unwrap_or(raw).trim();
    let base = Path::new(first_line)
        .file_name()
        .and_then(|n| n.to_str())
        .filter(|s| !s.is_empty())
        .unwrap_or(first_line);
    truncate_chars(base, 24)
}

fn short_command(raw: &str) -> String {
    let first_line = raw.lines().next().unwrap_or(raw).trim();
    let mut parts = first_line.split_whitespace();
    let head = parts.next().unwrap_or("");
    let compact = match (head, parts.next()) {
        ("", _) => String::new(),
        (h, Some(s)) if !s.starts_with('-') => format!("{h} {s}"),
        (h, _) => h.to_string(),
    };
    truncate_chars(&compact, 22)
}

fn truncate_chars(s: &str, max: usize) -> String {
    let mut chars = s.chars();
    let collected: String = chars.by_ref().take(max).collect();
    if chars.next().is_some() { format!("{collected}…") } else { collected }
}

fn resolve_avatar_path(cache: &mut AssetPathCache, agent: Option<&Agent>, agent_id: Option<&str>) -> Option<String> {
    if let Some(a) = agent {
        if let Some(avatar) = a.look.avatar.as_deref().map(str::trim).filter(|s| !s.is_empty())
            && let Some(p) = cache.resolve_file("avatars", format!("{avatar}.png"))
        {
            return Some(p);
        }
        if a.role == AgentRole::Orchestrator {
            let key = match a.look.orchestrator {
                Some(OrchestratorLook::Auntie) => "auntie",
                Some(OrchestratorLook::Foreman) => "foreman",
                Some(OrchestratorLook::Gardener) => "gardener",
                Some(OrchestratorLook::Grandpa) => "grandpa",
                Some(OrchestratorLook::Robot) => "robot",
                Some(OrchestratorLook::Farmer) | None => "default",
            };
            if let Some(p) = cache.resolve_file("avatars", format!("manager-{key}.png")) {
                return Some(p);
            }
        }
    }
    let id = agent.map(|a| a.id.as_str()).or(agent_id).filter(|s| !s.is_empty())?;
    let species = agent.and_then(|a| a.look.species).unwrap_or_else(|| {
        let h = id.encode_utf16().fold(0u32, |acc, c| acc.wrapping_mul(31).wrapping_add(u32::from(c)));
        Species::ALL[(h as usize) % Species::ALL.len()]
    });
    cache.resolve_file("avatars", format!("species-{}.png", species.as_str()))
}

fn resolve_runtime_icon_path(cache: &mut AssetPathCache, runtime: &str) -> Option<String> {
    let lower = runtime.trim().to_ascii_lowercase();
    let key = lower.strip_prefix("acp:").unwrap_or(&lower);
    if key.is_empty() || !key.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_') {
        return None;
    }
    cache.resolve_file("engines", format!("{key}.png"))
}

#[cfg(test)]
mod tests {
    use super::*;
    use vibevalley_protocol::{
        AgentExecutionMode, Assignment, Build, DoingView, Execution, ExecutionPolicy, Head, Issue, LiveEventSession, Look, PersonaMode, PhaseWorkingView,
        SessionController, SessionEvent, SessionPermissionRequest,
    };

    fn test_agent(id: &str, name: &str, code: &str, avatar: Option<&str>, runtime: &str) -> Agent {
        Agent {
            id: id.into(),
            code: code.into(),
            name: name.into(),
            role: AgentRole::Worker,
            mode: AgentExecutionMode::Managed,
            duty: String::new(),
            enabled: true,
            runtime: runtime.into(),
            machine_id: None,
            model: "sonnet".into(),
            effort: "high".into(),
            persona: String::new(),
            persona_mode: PersonaMode::Append,
            skills: vec![],
            toolsets: vec![],
            mcp_servers: vec![],
            disallowed_tools: vec![],
            env: BTreeMap::new(),
            workdir: String::new(),
            tags: vec![],
            look: Look {
                species: Some(Species::Fox),
                outfit: None,
                orchestrator: None,
                build: Build::Biped,
                head: Head::Rounded,
                body: String::new(),
                trim: String::new(),
                hat: String::new(),
                eye: String::new(),
                avatar: avatar.map(Into::into),
            },
            voice: None,
            from: None,
            default_runtime: None,
        }
    }

    fn test_session(id: &str, agent_id: &str, runtime: &str, action: SessionAction, label: &str) -> SessionView {
        SessionView {
            id: id.into(),
            controller: SessionController::IssueBoard,
            role: Some(AgentRole::Worker),
            subject: None,
            mode: None,
            name: "阿狐".into(),
            profile: Some(agent_id.into()),
            runtime: runtime.into(),
            brief: "fix".into(),
            cwd: None,
            policy: ExecutionPolicy::SandboxDir,
            bindings: vec![],
            hired_at: 1000,
            runs: 1,
            last_run: None,
            spent: None,
            subagents: None,
            tool_connections: None,
            telemetry: None,
            machine: None,
            issue: None,
            channel: None,
            repo: None,
            orchestrator: false,
            free_user: false,
            phase: PhaseView::Working(PhaseWorkingView {
                since: 10_000,
                quiet_since: None,
                retry: None,
                doing: DoingView {
                    action,
                    label: label.into(),
                    action_text: "doing".into(),
                },
            }),
            phase_text: String::new(),
        }
    }

    #[test]
    fn regression_an_empty_glance_carries_the_idle_line_the_island_opens_to() {
        vibevalley_core::i18n::set_locale("zh");
        let empty = glance(&BoardSlice::default());
        assert!(empty.rows.is_empty());
        assert!(
            !empty.strip.idle.is_empty(),
            "hovering an always-on island with nothing in flight must open to a line"
        );
    }

    #[test]
    fn live_activity_redaction_and_avatar_resolution() {
        vibevalley_core::i18n::set_locale("zh");
        let mut issue = Issue::new("i-1", 41, "Fix Island", 1000);
        issue.stage.state = IssueStageKind::Working;
        issue.assignments.push(Assignment {
            id: "a-1".into(),
            issue: "i-1".into(),
            agent: "fox-1".into(),
            assigned_at: 1000,
            ended_at: None,
            executions: vec![Execution::Worker {
                session: "s-1".into(),
                started_at: 1000,
            }],
        });

        let mut state = IslandState::default();
        state.set_agents(vec![test_agent("fox-1", "阿狐", "W-01", Some("avatar-frontend"), "claude")]);
        state.apply_board(Arc::new(BoardSlice {
            seq: 1,
            issues: vec![issue],
            ..Default::default()
        }));
        state.apply_sessions(Arc::new(SessionsSlice {
            seq: 1,
            sessions: vec![test_session(
                "s-1",
                "fox-1",
                "claude",
                SessionAction::RunCommand,
                "cargo test -p vibevalley-mac",
            )],
            machines: vec![],
        }));
        state.apply_live(&LiveEvent::Event(LiveEventSession {
            at: 20_000,
            id: "s-1".into(),
            activity: SessionEvent::new(
                1,
                1,
                20_000,
                vibevalley_protocol::SessionEventKind::ToolCall {
                    text: String::new(),
                    action: Some(ToolAction::EditFile),
                    action_text: None,
                    tool: Some("edit_file".into()),
                    input: Some(r#"{"path":"apps/mac/src/island.rs"}"#.into()),
                    output: None,
                    ok: None,
                    attachments: None,
                    connection: None,
                },
            ),
        }));

        let unredacted = state.build_glance(&IslandSettings::default());
        assert_eq!(unredacted.rows.len(), 1);
        let row = &unredacted.rows[0];
        assert_eq!(row.activity_kind, ActivityKind::Editing);
        assert_eq!(row.activity_detail, "正在编辑 island.rs");
        assert_eq!(row.since_ms, Some(10_000));
        assert_eq!(row.agent_name.as_deref(), Some("阿狐"));
        assert_eq!(row.agent_code.as_deref(), Some("W-01"));
        assert!(row.avatar_path.as_deref().unwrap_or("").ends_with("avatar-frontend.png"));
        assert!(row.runtime_icon_path.as_deref().unwrap_or("").ends_with("claude.png"));
        assert!(!state.asset_cache.files.is_empty());

        let redacted = state.build_glance(&IslandSettings {
            redact_details: true,
            ..Default::default()
        });
        assert_eq!(redacted.rows[0].activity_detail, "正在编辑文件");

        // Permission request flips row to asking / needs_human.
        state.apply_live(&LiveEvent::Event(LiveEventSession {
            at: 26_000,
            id: "s-1".into(),
            activity: SessionEvent::new(
                2,
                1,
                26_000,
                vibevalley_protocol::SessionEventKind::PermissionRequest {
                    text: String::new(),
                    tool: Some("bash".into()),
                    input: None,
                    permission: Some(SessionPermissionRequest {
                        request_id: "p1".into(),
                        tool: "bash".into(),
                        summary: "rm -rf /tmp/old".into(),
                        input: None,
                        plan: None,
                    }),
                },
            ),
        }));
        let asking = state.build_glance(&IslandSettings::default());
        assert_eq!(asking.rows[0].tone, "waiting");
        assert!(asking.rows[0].needs_human);
        assert_eq!(asking.rows[0].activity_kind, ActivityKind::Asking);
        assert!(asking.rows[0].activity_detail.contains("等你回答"));
    }

    #[test]
    fn applies_trigger_modes_and_four_tier_agent_policies() {
        let mk_issue = |id: &str, num: i64, title: &str, state: IssueStageKind, aid: &str, agent: &str| {
            let mut issue = Issue::new(id, num, title, 1);
            issue.stage.state = state;
            issue.assignments.push(Assignment {
                id: aid.into(),
                issue: id.into(),
                agent: agent.into(),
                assigned_at: 1,
                ended_at: None,
                executions: vec![],
            });
            issue
        };
        let mut state = IslandState::default();
        state.apply_board(Arc::new(BoardSlice {
            seq: 1,
            issues: vec![
                mk_issue("i-1", 10, "Working pinned", IssueStageKind::Working, "a1", "pinned-agent"),
                mk_issue("i-2", 11, "Waiting normal", IssueStageKind::Asking, "a2", "normal-agent"),
                mk_issue("i-3", 12, "Working alerts only", IssueStageKind::Working, "a3", "alerts-agent"),
                mk_issue("i-4", 13, "Waiting muted", IssueStageKind::Reviewing, "a4", "muted-agent"),
            ],
            ..Default::default()
        }));

        let policies = BTreeMap::from([
            (
                "pinned-agent".into(),
                HostIslandAgentPolicy {
                    visibility: Some(HostIslandAgentVisibility::Pinned),
                    ring_tone: Some("wheat".into()),
                    show_runtime_badge: Some(false),
                },
            ),
            (
                "alerts-agent".into(),
                HostIslandAgentPolicy {
                    visibility: Some(HostIslandAgentVisibility::AlertsOnly),
                    ring_tone: None,
                    show_runtime_badge: None,
                },
            ),
            (
                "muted-agent".into(),
                HostIslandAgentPolicy {
                    visibility: Some(HostIslandAgentVisibility::Muted),
                    ring_tone: None,
                    show_runtime_badge: None,
                },
            ),
        ]);

        let settings = IslandSettings {
            trigger_mode: HostIslandTriggerMode::ActiveOrWaiting,
            compact_style: HostIslandCompactStyle::CountDots,
            redact_details: false,
            agent_policies: policies,
        };
        let glance = state.build_glance(&settings);
        // muted-agent & working alerts-agent filtered out; pinned-agent sorts before normal waiting-agent.
        assert_eq!(glance.rows.len(), 2);
        assert_eq!(glance.rows[0].issue, "i-1");
        assert_eq!(glance.rows[0].ring_tone.as_deref(), Some("wheat"));
        assert!(!glance.rows[0].show_runtime_badge);
        assert_eq!(glance.rows[1].issue, "i-2");
        assert_eq!(glance.compact_style, HostIslandCompactStyle::CountDots);

        // Global alertsOnly keeps only waiting/stuck rows.
        let alerts_settings = IslandSettings {
            trigger_mode: HostIslandTriggerMode::AlertsOnly,
            ..settings
        };
        let alerts_glance = state.build_glance(&alerts_settings);
        assert_eq!(alerts_glance.rows.len(), 1);
        assert_eq!(alerts_glance.rows[0].issue, "i-2");
    }

    #[test]
    fn regression_working_agents_sort_ahead_of_passive_reviewing_backlog_and_survive_truncation() {
        let mut issues = Vec::new();
        for n in 1..=15 {
            let mut rev = Issue::new(format!("rev-{n}"), n, format!("[验收] 待看 #{n}"), 1);
            rev.stage.state = IssueStageKind::Reviewing;
            issues.push(rev);
        }
        let mut working = Issue::new("work-1", 99, "修灵动岛", 2);
        working.stage.state = IssueStageKind::Working;
        working.owner = Some(ActorRef::Agent { id: "fox-1".into() });
        issues.push(working);

        let mut state = IslandState::default();
        state.set_agents(vec![test_agent("fox-1", "阿狐", "W-01", Some("avatar-frontend"), "claude")]);
        state.apply_board(Arc::new(BoardSlice {
            seq: 1,
            issues,
            ..Default::default()
        }));

        let out = state.build_glance(&IslandSettings::default());
        assert_eq!(out.working, 1);
        assert_eq!(out.waiting, 15);
        assert_eq!(out.rows.len(), 12);
        assert_eq!(out.rows[0].issue, "work-1");
        assert_eq!(out.rows[0].agent_id.as_deref(), Some("fox-1"));
        assert!(out.rows[0].avatar_path.as_deref().unwrap_or("").ends_with("avatar-frontend.png"));
    }

    #[test]
    fn island_click_targets_route_workspace_channel_issue_and_survive_completion() {
        let mut ws_session = test_session("ws-1", "a-1", "antigravity", SessionAction::Thinking, "Thinking");
        ws_session.free_user = true;
        ws_session.cwd = Some("/tmp/repo-a".into());

        let mut channel_session = test_session("orch-1", "a-2", "antigravity", SessionAction::Thinking, "Thinking");
        channel_session.orchestrator = true;
        channel_session.channel = Some("#general".into());

        let mut state = IslandState::default();
        state.apply_sessions(Arc::new(SessionsSlice {
            seq: 1,
            sessions: vec![ws_session.clone(), channel_session],
            ..Default::default()
        }));
        let out = state.build_glance(&IslandSettings::default());
        assert_eq!(out.rows.len(), 2);
        assert_eq!(
            state.targets.get("ws-1"),
            Some(&IslandClickTarget::WorkspaceSession {
                session_id: "ws-1".into(),
                cwd: PathBuf::from("/tmp/repo-a"),
                runtime: Some("antigravity".into()),
            })
        );
        assert_eq!(state.targets.get("orch-1"), Some(&IslandClickTarget::Route("/chat/%23general".into())));

        // Once ws-1 finishes and drops out of active glance rows, its click target MUST still resolve cleanly.
        let mut finished = ws_session;
        finished.phase = PhaseView::Done(vibevalley_protocol::PhaseDone {});
        state.apply_sessions(Arc::new(SessionsSlice {
            seq: 2,
            sessions: vec![finished],
            ..Default::default()
        }));
        let after = state.build_glance(&IslandSettings::default());
        assert!(after.rows.is_empty());
        assert_eq!(
            state.targets.get("ws-1"),
            Some(&IslandClickTarget::WorkspaceSession {
                session_id: "ws-1".into(),
                cwd: PathBuf::from("/tmp/repo-a"),
                runtime: Some("antigravity".into()),
            })
        );
    }
}
