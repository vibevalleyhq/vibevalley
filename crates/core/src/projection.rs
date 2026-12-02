//! Pure, side-effect-free slice projections from DB domain snapshots +
//! ephemeral `LiveOverlay` (`LiveSnapshot`).
//!
//! Computes all six slices (`BoardSlice`, `SessionsSlice`, `CollabSlice`,
//! `InboxSlice`, `OpsSlice`, `FarmFrame`) without requiring a mutable shadow
//! `SpaceState` or `Fact` replay.

use std::collections::{BTreeMap, HashMap};

use vibevalley_protocol::{
    BoardSlice, CallState, Channel, Chat, CollabSlice, CommitCount, ConnectorStatus, ContextRef, Cron, EventTokens, FarmFrame, GameEffect, InboxItem,
    InboxSlice, Issue, Machine, MediaJob, OpsSlice, Outcome, Phase, Progress, Session, SessionController, SessionEvent, SessionEventType, SessionId,
    SessionPlay, SessionSubagents, SessionTelemetry, SessionsSlice, Spent, ToolConnection, UserMention,
};

use crate::channel::{sort_channels_for_sidebar, trim_channels};
use crate::core::{channel_summary, cron_view, media_summary, session_view};
use crate::game::farm_view;
use crate::inbox::inbox_items;
use crate::status::{KEEP_CLOSED_ISSUES, apply_issue_statuses, board_summary, retain_recent_closed_and_sort};

/// Maximum number of closed top-level issues retained in board/inbox/farm projections.
pub const BOARD_KEEP_CLOSED_ISSUES: usize = KEEP_CLOSED_ISSUES;

/// Ephemeral in-memory overlay for a single running or live-updated session.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct LiveSessionOverlay {
    pub phase: Option<Phase>,
    /// `None` keeps the DB binding, `Some(None)` removes any channel binding,
    /// and `Some(Some(id))` attaches/replaces the channel binding.
    pub channel: Option<Option<String>>,
    pub brief: Option<String>,
    pub spent: Option<Spent>,
    /// `None` keeps DB subagents; `Some(v)` overrides `session.subagents = v`.
    pub subagents: Option<Option<SessionSubagents>>,
    /// `None` keeps DB tool connections; `Some(v)` overrides `session.tool_connections = Some(v)`.
    pub tool_connections: Option<Vec<ToolConnection>>,
    /// `None` keeps DB-folded telemetry; `Some(v)` overrides `session.telemetry = Some(v)`.
    pub telemetry: Option<SessionTelemetry>,
}

/// Ephemeral `LiveOverlay` snapshot combined with DB snapshots during slice projection.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct LiveSnapshot {
    pub sessions: BTreeMap<SessionId, LiveSessionOverlay>,
    pub plays: BTreeMap<SessionId, SessionPlay>,
    pub effects: Vec<GameEffect>,
}

/// Domain inputs needed to project [`BoardSlice`].
#[derive(Debug, Clone, Default, PartialEq)]
pub struct BoardInput {
    pub issues: Vec<Issue>,
    pub sessions: Vec<Session>,
    pub channels: Vec<Channel>,
    pub commits: Option<CommitCount>,
    pub repos: Vec<crate::health::RepoHealthInput>,
    pub evaluated_at: Option<i64>,
}

/// Domain inputs needed to project [`SessionsSlice`].
#[derive(Debug, Clone, Default, PartialEq)]
pub struct SessionInput {
    pub sessions: Vec<Session>,
    pub issues: Vec<Issue>,
    pub machines: Vec<Machine>,
}

/// Domain inputs needed to project [`CollabSlice`].
#[derive(Debug, Clone, Default, PartialEq)]
pub struct CollabInput {
    pub chat: Option<Chat>,
    pub connectors: Vec<ConnectorStatus>,
}

/// Domain inputs needed to project [`InboxSlice`].
#[derive(Debug, Clone, PartialEq)]
pub struct InboxInput {
    pub issues: Vec<Issue>,
    pub sessions: Vec<Session>,
    pub crons: Vec<Cron>,
    pub user_mentions: Vec<UserMention>,
    pub runtime_inbox_items: Vec<InboxItem>,
    pub call: CallState,
    pub call_reason: String,
}

impl Default for InboxInput {
    fn default() -> Self {
        Self {
            issues: Vec::new(),
            sessions: Vec::new(),
            crons: Vec::new(),
            user_mentions: Vec::new(),
            runtime_inbox_items: Vec::new(),
            call: CallState::Idle,
            call_reason: String::new(),
        }
    }
}

/// Domain inputs needed to project [`OpsSlice`].
#[derive(Debug, Clone, Default, PartialEq)]
pub struct OpsInput {
    pub crons: Vec<Cron>,
    pub media: Option<Vec<MediaJob>>,
}

/// Domain inputs needed to project [`FarmFrame`].
#[derive(Debug, Clone, Default, PartialEq)]
pub struct FarmInput {
    pub issues: Vec<Issue>,
    pub sessions: Vec<Session>,
    pub progress: Option<Progress>,
    pub commits: Option<CommitCount>,
}

fn overlay_session(session: &Session, overlay: &LiveSessionOverlay) -> Session {
    let mut next = session.clone();
    if let Some(phase) = &overlay.phase {
        // Issue-bound sessions commit `Working <-> Resting` atomically with `last_run` and
        // `issue.questions` in SQLite; never let a newer `Resting` live overlay downgrade a
        // pre-commit `Working` DB row onto stale `last_run` metadata.
        let would_tear_issue_finish = session.controller == SessionController::IssueBoard && session.phase.is_working() && !phase.is_working();
        if !would_tear_issue_finish {
            next.phase = phase.clone();
        }
    }
    if let Some(channel) = &overlay.channel {
        match channel {
            Some(ch) => {
                next.attach_binding(ContextRef::Channel { id: ch.clone() });
            }
            None => {
                next.bindings.retain(|b| !matches!(b, ContextRef::Channel { .. }));
            }
        }
    }
    if let Some(brief) = &overlay.brief {
        next.brief.clone_from(brief);
    }
    if let Some(spent) = &overlay.spent {
        next.spent = Some(spent.clone());
    }
    if let Some(subagents) = &overlay.subagents {
        next.subagents.clone_from(subagents);
    }
    if let Some(connections) = &overlay.tool_connections {
        next.tool_connections = Some(connections.clone());
    }
    if let Some(telemetry) = &overlay.telemetry {
        next.telemetry = Some(telemetry.clone());
    }
    next
}

/// Folds token usage and context window metrics from a single [`EventTokens`] record into [`SessionTelemetry`].
pub fn merge_session_telemetry_usage(dst: &mut SessionTelemetry, tok: &EventTokens) {
    let input = tok.input.max(0);
    let cache_read = tok.cache_read.max(0);
    let output = tok.output.max(0);
    dst.input_tokens += input;
    dst.cache_read_tokens += cache_read;
    dst.output_tokens += output;
    if let Some(cw) = tok.cache_write.filter(|&v| v > 0) {
        dst.cache_write_tokens = Some(dst.cache_write_tokens.unwrap_or(0) + cw);
    }
    if let Some(r) = tok.reasoning.filter(|&v| v > 0) {
        dst.reasoning_tokens = Some(dst.reasoning_tokens.unwrap_or(0) + r);
    }
    if let Some(used) = tok.context_used.filter(|&v| v > 0) {
        dst.context_used = Some(used);
    } else {
        let fallback = input.max(cache_read);
        if fallback > 0 {
            dst.context_used = Some(fallback);
        }
    }
    if let Some(win) = tok.context_window.filter(|&v| v > 0) {
        dst.context_window = Some(win);
    }
}

/// Applies one trajectory [`SessionEvent`] onto a [`SessionTelemetry`] accumulator.
pub fn apply_session_telemetry(dst: &mut SessionTelemetry, event: &SessionEvent) -> bool {
    let mut touched = false;
    match event.event_type() {
        SessionEventType::LlmRetry => {
            dst.llm_retries += 1;
            touched = true;
        }
        SessionEventType::RunError => {
            dst.run_errors += 1;
            touched = true;
        }
        _ => {}
    }
    if let Some(tok) = event.tokens() {
        merge_session_telemetry_usage(dst, tok);
        touched = true;
    }
    touched
}

/// Aggregates token usage, context saturation, retries, and errors across ordered session events.
pub fn fold_session_telemetry(events: &[SessionEvent]) -> Option<SessionTelemetry> {
    let mut dst = SessionTelemetry::default();
    let mut any = false;
    for event in events {
        if apply_session_telemetry(&mut dst, event) {
            any = true;
        }
    }
    any.then_some(dst)
}

/// The one telemetry a session is shown with: its folded log, raised to what its phase already says.
/// A working retry counts as at least `max(1, attempt)` retries, and a failed phase or failed last run
/// as at least one error, before the log has recorded them.
pub fn settled_session_telemetry(session: &Session) -> Option<SessionTelemetry> {
    let retry_floor = match &session.phase {
        Phase::Working(p) => p.retry.as_ref().map_or(0, |r| r.attempt.max(1)),
        _ => 0,
    };
    let failed = matches!(session.phase, Phase::Failed(_)) || session.last_run.as_ref().is_some_and(|r| r.outcome == Outcome::Failed);
    let error_floor = i64::from(failed);
    if retry_floor == 0 && error_floor == 0 {
        return session.telemetry.clone();
    }
    let mut tel = session.telemetry.clone().unwrap_or_default();
    tel.llm_retries = tel.llm_retries.max(retry_floor);
    tel.run_errors = tel.run_errors.max(error_floor);
    Some(tel)
}

/// Overlays ephemeral [`LiveSessionOverlay`] entries onto DB-backed sessions.
pub fn overlay_sessions(sessions: &[Session], live: &BTreeMap<SessionId, LiveSessionOverlay>) -> Vec<Session> {
    if live.is_empty() {
        return sessions.to_vec();
    }
    sessions
        .iter()
        .map(|s| match live.get(&s.id) {
            Some(overlay) => overlay_session(s, overlay),
            None => s.clone(),
        })
        .collect()
}

/// Retains recent closed issues, sorts by [`crate::issue_order`], and derives
/// `status`, `refining`, `stage`, and `moves` from `sessions`.
pub fn derive_issues(issues: &[Issue], sessions: &[Session]) -> Vec<Issue> {
    let mut out = issues.to_vec();
    retain_recent_closed_and_sort(&mut out);
    apply_issue_statuses(&mut out, sessions);
    out
}

/// Derives `status`, `refining`, `stage`, and `moves` for a single `target` issue
/// using only its `descendants` subtree and relevant `sessions`, avoiding a full-board scan.
pub fn derive_single_issue(target: &Issue, descendants: &[Issue], sessions: &[Session]) -> Issue {
    let mut subset = Vec::with_capacity(1 + descendants.len());
    subset.push(target.clone());
    subset.extend(descendants.iter().cloned());
    apply_issue_statuses(&mut subset, sessions);
    subset.swap_remove(0)
}

/// Shared overlaid sessions + derived issues reused across `Board`, `Sessions`,
/// `Inbox`, and `Farm` projections within a single `StateFeed` flush batch.
#[derive(Debug, Clone)]
pub struct SharedProjectionContext {
    pub overlaid_sessions: Vec<Session>,
    pub derived_issues: Vec<Issue>,
}

/// Builds a [`SharedProjectionContext`] once for a flush batch so `Board`, `Sessions`,
/// `Inbox`, and `Farm` reuse the same overlaid sessions and derived issues.
pub fn prepare_shared_context(raw_issues: &[Issue], raw_sessions: &[Session], live: &LiveSnapshot) -> SharedProjectionContext {
    let overlaid_sessions = overlay_sessions(raw_sessions, &live.sessions);
    let derived_issues = derive_issues(raw_issues, &overlaid_sessions);
    SharedProjectionContext {
        overlaid_sessions,
        derived_issues,
    }
}

/// Projects [`BoardSlice`] reusing a batch-shared [`SharedProjectionContext`].
pub fn project_board_shared(
    shared: &SharedProjectionContext,
    channels: &[Channel],
    commits: Option<CommitCount>,
    repos: &[crate::health::RepoHealthInput],
    evaluated_at: Option<i64>,
    seq: i64,
) -> BoardSlice {
    let summary = board_summary(&shared.derived_issues, &shared.overlaid_sessions, channels, evaluated_at);
    let repo_health = if repos.is_empty() {
        Vec::new()
    } else {
        crate::health::assess_repos_health(repos, &shared.derived_issues, &[], evaluated_at.unwrap_or(0))
    };
    BoardSlice {
        seq,
        issues: shared.derived_issues.clone(),
        board_summary: summary,
        commits,
        repo_health,
    }
}

/// Projects [`SessionsSlice`] reusing a batch-shared [`SharedProjectionContext`],
/// applying DB-folded telemetry only where the live overlay did not override it.
pub fn project_sessions_shared(
    shared: &SharedProjectionContext,
    raw_issues: &[Issue],
    live: &LiveSnapshot,
    telemetry: &mut HashMap<String, SessionTelemetry>,
    machines: Vec<Machine>,
    seq: i64,
) -> SessionsSlice {
    let session_issues = crate::rules::session_issues_map(raw_issues);
    let sessions = shared
        .overlaid_sessions
        .iter()
        .map(|h| {
            let issue = session_issues.get(h.id.as_str()).copied();
            let live_has_tel = live.sessions.get(&h.id).is_some_and(|o| o.telemetry.is_some());
            if !live_has_tel && let Some(tel) = telemetry.remove(&h.id) {
                let mut with_tel = h.clone();
                with_tel.telemetry = Some(tel);
                return session_view(&with_tel, issue);
            }
            session_view(h, issue)
        })
        .collect();
    SessionsSlice { seq, sessions, machines }
}

/// Projects [`InboxSlice`] reusing a batch-shared [`SharedProjectionContext`].
pub fn project_inbox_shared(
    shared: &SharedProjectionContext,
    crons: &[Cron],
    user_mentions: &[UserMention],
    runtime_inbox_items: &[InboxItem],
    call: CallState,
    call_reason: String,
    seq: i64,
) -> InboxSlice {
    let items = inbox_items(&shared.derived_issues, &shared.overlaid_sessions, crons, user_mentions, runtime_inbox_items);
    InboxSlice { seq, items, call, call_reason }
}

/// Projects [`FarmFrame`] reusing a batch-shared [`SharedProjectionContext`].
pub fn project_farm_shared(
    shared: &SharedProjectionContext,
    live: &LiveSnapshot,
    progress: Option<Progress>,
    commits: Option<CommitCount>,
    seq: i64,
) -> FarmFrame {
    let view = farm_view(
        &shared.derived_issues,
        &shared.overlaid_sessions,
        Some(&live.plays),
        commits.as_ref(),
        progress.as_ref(),
    );
    FarmFrame {
        seq,
        view,
        progress,
        effects: live.effects.clone(),
    }
}

/// Projects [`BoardSlice`] directly from [`BoardInput`] + [`LiveSnapshot`].
pub fn project_board(input: &BoardInput, live: &LiveSnapshot, seq: i64) -> BoardSlice {
    let shared = prepare_shared_context(&input.issues, &input.sessions, live);
    project_board_shared(&shared, &input.channels, input.commits.clone(), &input.repos, input.evaluated_at, seq)
}

/// Projects [`SessionsSlice`] directly from [`SessionInput`] + [`LiveSnapshot`].
pub fn project_sessions(input: &SessionInput, live: &LiveSnapshot, seq: i64) -> SessionsSlice {
    let sessions = overlay_sessions(&input.sessions, &live.sessions);
    let session_issues = crate::rules::session_issues_map(&input.issues);
    SessionsSlice {
        seq,
        sessions: sessions.iter().map(|h| session_view(h, session_issues.get(h.id.as_str()).copied())).collect(),
        machines: input.machines.clone(),
    }
}

/// Projects [`CollabSlice`] directly from [`CollabInput`].
pub fn project_collab(input: &CollabInput, seq: i64) -> CollabSlice {
    let chat = input.chat.as_ref().map(|c| {
        let mut channels = c.channels.clone();
        trim_channels(&mut channels);
        sort_channels_for_sidebar(&mut channels);
        Chat {
            channels,
            user_mentions: c.user_mentions.clone(),
        }
    });
    let summary = channel_summary(chat.as_ref().map_or(&[][..], |c| &c.channels[..]));
    CollabSlice {
        seq,
        chat,
        channel_summary: summary,
        connectors: input.connectors.clone(),
    }
}

/// Projects [`InboxSlice`] directly from [`InboxInput`] + [`LiveSnapshot`].
pub fn project_inbox(input: &InboxInput, live: &LiveSnapshot, seq: i64) -> InboxSlice {
    let sessions = overlay_sessions(&input.sessions, &live.sessions);
    let issues = derive_issues(&input.issues, &sessions);
    let items = inbox_items(&issues, &sessions, &input.crons, &input.user_mentions, &input.runtime_inbox_items);
    InboxSlice {
        seq,
        items,
        call: input.call,
        call_reason: input.call_reason.clone(),
    }
}

/// Projects [`OpsSlice`] directly from [`OpsInput`].
pub fn project_ops(input: &OpsInput, seq: i64) -> OpsSlice {
    OpsSlice {
        seq,
        crons: input.crons.iter().map(cron_view).collect(),
        media: input.media.clone(),
        media_summary: media_summary(input.media.as_deref()),
    }
}

/// Projects [`FarmFrame`] directly from [`FarmInput`] + [`LiveSnapshot`].
pub fn project_farm(input: &FarmInput, live: &LiveSnapshot, seq: i64) -> FarmFrame {
    let sessions = overlay_sessions(&input.sessions, &live.sessions);
    let issues = derive_issues(&input.issues, &sessions);
    let view = farm_view(&issues, &sessions, Some(&live.plays), input.commits.as_ref(), input.progress.as_ref());
    FarmFrame {
        seq,
        view,
        progress: input.progress.clone(),
        effects: live.effects.clone(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::core::{board_slice, collab_slice, empty_space_state, farm_frame, inbox_slice, ops_slice, reduce, sessions_slice};
    use vibevalley_protocol::*;

    fn assert_state_parity(state: &SpaceState, effects: Vec<GameEffect>, seq: i64) {
        let live = LiveSnapshot {
            sessions: BTreeMap::new(),
            plays: state.plays.clone().unwrap_or_default(),
            effects: effects.clone(),
        };
        let board_in = BoardInput {
            issues: state.issues.clone(),
            sessions: state.sessions.clone(),
            channels: state.chat.as_ref().map_or_else(Vec::new, |c| c.channels.clone()),
            commits: state.commits.clone(),
            ..Default::default()
        };
        let session_in = SessionInput {
            sessions: state.sessions.clone(),
            issues: state.issues.clone(),
            machines: state.machines.clone(),
        };
        let collab_in = CollabInput {
            chat: state.chat.clone(),
            connectors: state.connectors.clone(),
        };
        let inbox_in = InboxInput {
            issues: state.issues.clone(),
            sessions: state.sessions.clone(),
            crons: state.crons.clone(),
            user_mentions: state.chat.as_ref().map_or_else(Vec::new, |c| c.user_mentions.clone()),
            runtime_inbox_items: state.runtime_inbox_items.clone(),
            call: state.call,
            call_reason: state.call_reason.clone(),
        };
        let ops_in = OpsInput {
            crons: state.crons.clone(),
            media: state.media.clone(),
        };
        let farm_in = FarmInput {
            issues: state.issues.clone(),
            sessions: state.sessions.clone(),
            progress: state.progress.clone(),
            commits: state.commits.clone(),
        };

        assert_eq!(project_board(&board_in, &live, seq), board_slice(state, seq));
        assert_eq!(project_sessions(&session_in, &live, seq), sessions_slice(state, seq));
        assert_eq!(project_collab(&collab_in, seq), collab_slice(state, seq));
        assert_eq!(project_inbox(&inbox_in, &live, seq), inbox_slice(state, seq));
        assert_eq!(project_ops(&ops_in, seq), ops_slice(state, seq));
        assert_eq!(project_farm(&farm_in, &live, seq), farm_frame(state, effects, seq));
    }

    #[test]
    fn empty_inputs_match_empty_space_state() {
        let state = empty_space_state();
        assert_state_parity(&state, vec![], 0);
    }

    #[test]
    fn golden_scenarios_match_space_state_at_every_fold() {
        for name in ["board", "sessions_and_farm", "chat_crons_and_rest", "families", "reviewed_and_answers"] {
            let path = format!("{}/../protocol/golden/projection/{name}.json", env!("CARGO_MANIFEST_DIR"));
            let golden: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
            let mut state = empty_space_state();
            let mut seq = 0;
            let mut all_effects = vec![];
            assert_state_parity(&state, vec![], seq);

            for fold in golden["folds"].as_array().unwrap() {
                let fact: Fact = serde_json::from_value(fold["fact"].clone()).unwrap();
                let before = state.clone();
                let dirty = reduce(&mut state, &fact);
                if !dirty.is_empty() {
                    seq += 1;
                    all_effects.extend(crate::game::effects_of(&before, &fact));
                    assert_state_parity(&state, all_effects.clone(), seq);
                }
            }
        }
    }

    #[test]
    fn slices_carry_the_assignment_and_session_readings_clients_used_to_fold() {
        let mut issue = Issue::new("i1", 1, "Fix login", 100);
        issue.assignments.push(Assignment {
            id: "a0".into(),
            issue: "i1".into(),
            agent: "orchestrator".into(),
            assigned_at: 100,
            ended_at: Some(105),
            executions: vec![Execution::Orchestrator {
                session: "o1".into(),
                started_at: 101,
            }],
        });
        issue.assignments.push(Assignment {
            id: "a1".into(),
            issue: "i1".into(),
            agent: "laozhou".into(),
            assigned_at: 110,
            ended_at: None,
            executions: vec![
                Execution::Worker {
                    session: "w1".into(),
                    started_at: 110,
                },
                Execution::Worker {
                    session: "w2".into(),
                    started_at: 120,
                },
            ],
        });
        let mut worker = Session::new(
            "w2",
            SessionController::IssueBoard,
            "Laozhou",
            "claude",
            ExecutionPolicy::DirectCwd {
                repo: Some("demo".into()),
                permission_mode: SessionPermissionMode::Bypass,
            },
            120,
        );
        worker.bindings = vec![ContextRef::Channel { id: "general".into() }];
        let mut orchestrator = Session::new("o9", SessionController::Daemon, "Orchestrator", "vibevalley", ExecutionPolicy::SandboxDir, 90);
        orchestrator.role = Some(AgentRole::Orchestrator);
        let free = Session::new("u1", SessionController::User, "Scratch", "claude", ExecutionPolicy::SandboxDir, 95);
        let sessions = vec![worker, orchestrator, free];
        let issues = vec![issue];
        let live = LiveSnapshot::default();

        let board = project_board(
            &BoardInput {
                issues: issues.clone(),
                sessions: sessions.clone(),
                ..Default::default()
            },
            &live,
            1,
        );
        assert_eq!(board.issues[0].assigned_agent.as_deref(), Some("laozhou"));
        assert_eq!(board.issues[0].sessions, vec![SessionId::from("w1"), SessionId::from("w2")]);
        let applied = AppliedIssue::from_issue(issues[0].clone(), 1);
        assert_eq!(applied.assigned_agent.as_deref(), Some("laozhou"));
        assert_eq!(applied.sessions, board.issues[0].sessions);

        let slice = project_sessions(
            &SessionInput {
                sessions,
                issues,
                ..Default::default()
            },
            &live,
            1,
        );
        let view = |id: &str| slice.sessions.iter().find(|s| s.id == id).unwrap();
        let w2 = view("w2");
        assert_eq!(w2.issue.as_deref(), Some("i1"));
        assert_eq!(w2.channel.as_deref(), Some("general"));
        assert_eq!(w2.repo.as_deref(), Some("demo"));
        assert!(!w2.orchestrator && !w2.free_user);
        let o9 = view("o9");
        assert!(o9.orchestrator && !o9.free_user && o9.issue.is_none());
        let u1 = view("u1");
        assert!(u1.free_user && !u1.orchestrator && u1.repo.is_none());
    }

    #[test]
    fn live_session_overlay_drives_working_issue_and_farm_without_mutating_db_session() {
        let mut db_issue = Issue::new("i1", 1, "Fix login", 100);
        db_issue.queued_at = Some(100);
        db_issue.assignments.push(Assignment {
            id: "a1".into(),
            issue: "i1".into(),
            agent: "laozhou".into(),
            assigned_at: 110,
            ended_at: None,
            executions: vec![Execution::Worker {
                session: "w1".into(),
                started_at: 110,
            }],
        });

        let mut db_session = Session::new(
            "w1",
            SessionController::IssueBoard,
            "Laozhou",
            "claude",
            ExecutionPolicy::DirectCwd {
                repo: Some("demo".into()),
                permission_mode: SessionPermissionMode::Bypass,
            },
            110,
        );
        db_session.profile = Some("laozhou".into());

        let mut state = empty_space_state();
        reduce(&mut state, &Fact::issue_changed(100, db_issue.clone()));
        reduce(&mut state, &Fact::session_changed(110, db_session.clone()));
        let live_phase = Phase::Working(PhaseWorking {
            since: 200,
            quiet_since: Some(300),
            retry: None,
            doing: Doing {
                action: SessionAction::EditFile,
                label: "auth.rs".into(),
            },
        });
        let spent = Spent {
            tokens: 1200,
            cny: Some(JsNumber::from(0.05)),
        };
        reduce(
            &mut state,
            &Fact::SessionPhaseChanged(FactSessionPhaseChanged {
                at: 200,
                id: "w1".into(),
                phase: live_phase.clone(),
                channel: Some("general".into()),
                brief: Some("updated brief".into()),
                spent: Some(spent.clone()),
            }),
        );
        let subagents = SessionSubagents {
            run: "r1".into(),
            root_thread_id: "root".into(),
            disconnected_at: None,
            threads: vec![],
            waits: vec![],
        };
        reduce(
            &mut state,
            &Fact::SessionSubagentsChanged(FactSessionSubagentsChanged {
                at: 210,
                id: "w1".into(),
                subagents: Some(subagents.clone()),
            }),
        );
        let tool = ToolConnection {
            server: "mcp".into(),
            status: ToolConnectionStatus::Ready,
            reason: None,
        };
        reduce(
            &mut state,
            &Fact::SessionToolChanged(FactSessionToolChanged {
                at: 220,
                id: "w1".into(),
                connection: tool.clone(),
            }),
        );

        let mut live = LiveSnapshot {
            plays: state.plays.clone().unwrap_or_default(),
            effects: vec![GameEffect::LevelUp(GameEffectLevelUp { level: 2 })],
            ..LiveSnapshot::default()
        };
        live.sessions.insert(
            "w1".into(),
            LiveSessionOverlay {
                phase: Some(live_phase),
                channel: Some(Some("general".into())),
                brief: Some("updated brief".into()),
                spent: Some(spent),
                subagents: Some(Some(subagents)),
                tool_connections: Some(vec![tool]),
                telemetry: None,
            },
        );

        let board = project_board(
            &BoardInput {
                issues: vec![db_issue.clone()],
                sessions: vec![db_session.clone()],
                channels: vec![],
                commits: None,
                ..Default::default()
            },
            &live,
            42,
        );
        assert_eq!(board, board_slice(&state, 42));
        assert_eq!(board.issues[0].status, IssueStatus::InProgress);
        assert_eq!(board.issues[0].stage.state, IssueStageKind::Stuck);
        assert_eq!(board.issues[0].stage.stuck, Some(StuckReason::Quiet));

        let sessions = project_sessions(
            &SessionInput {
                sessions: vec![db_session.clone()],
                issues: vec![db_issue.clone()],
                machines: vec![],
            },
            &live,
            42,
        );
        assert_eq!(sessions, sessions_slice(&state, 42));

        let inbox = project_inbox(
            &InboxInput {
                issues: vec![db_issue.clone()],
                sessions: vec![db_session.clone()],
                crons: vec![],
                user_mentions: vec![],
                runtime_inbox_items: vec![],
                call: state.call,
                call_reason: state.call_reason.clone(),
            },
            &live,
            42,
        );
        assert_eq!(inbox, inbox_slice(&state, 42));

        let farm = project_farm(
            &FarmInput {
                issues: vec![db_issue],
                sessions: vec![db_session],
                progress: None,
                commits: None,
            },
            &live,
            42,
        );
        assert_eq!(farm, farm_frame(&state, live.effects.clone(), 42));
    }

    #[test]
    fn collab_and_board_handle_channel_eviction_and_closed_issue_retention() {
        let mut state = empty_space_state();
        for idx in 0..105 {
            let mut ch = Channel {
                id: format!("t-{idx:03}"),
                r#type: ChannelType::Thread,
                default: false,
                peer: None,
                orchestrator: (idx == 0).then(|| "orch-custom".into()),
                members: None,
                parent: Some("general".into()),
                category: String::new(),
                position: None,
                archived: None,
                notify: Notify::All,
                root: None,
                root_number: None,
                name: None,
                description: String::new(),
                repo: None,
                subject_kind: None,
                subject_id: None,
                last_number: Some(idx),
                replies: 0,
                read: None,
                unread: (idx % 3 == 0).then_some(1),
                title: format!("Thread {idx}"),
                last: None,
                at: idx,
            };
            if idx == 0 {
                ch.r#type = ChannelType::Channel;
                ch.parent = None;
            }
            reduce(&mut state, &Fact::ChannelChanged(FactChannelChanged { at: idx, channel: ch }));
        }
        for idx in 0..55 {
            let mut issue = Issue::new(format!("i-{idx:03}"), idx + 1, format!("Closed {idx}"), idx);
            issue.closed_at = Some(1_000 + idx);
            issue.delivered = Some(Landing::Merged);
            reduce(&mut state, &Fact::issue_changed(1_000 + idx, issue));
        }

        assert_state_parity(&state, vec![], 99);
    }

    #[test]
    fn settled_session_telemetry_counts_what_the_phase_already_says() {
        let session = |phase: serde_json::Value, telemetry: Option<SessionTelemetry>| -> Session {
            let mut s: Session = serde_json::from_value(serde_json::json!({
                "bindings": [], "brief": "", "controller": "issueBoard", "hiredAt": 1, "id": "w1", "name": "w1",
                "phase": phase, "policy": {"kind": "directCwd", "permissionMode": "bypass", "repo": "demo"},
                "runs": 1, "runtime": "claude"
            }))
            .expect("session");
            s.telemetry = telemetry;
            s
        };
        let resting = serde_json::json!({"_tag": "resting"});
        assert_eq!(settled_session_telemetry(&session(resting.clone(), None)), None);

        let logged = SessionTelemetry {
            input_tokens: 10,
            llm_retries: 3,
            run_errors: 2,
            ..SessionTelemetry::default()
        };
        assert_eq!(settled_session_telemetry(&session(resting, Some(logged.clone()))), Some(logged.clone()));

        let failed = settled_session_telemetry(&session(serde_json::json!({"_tag": "failed"}), None)).expect("a failure counts");
        assert_eq!((failed.run_errors, failed.llm_retries), (1, 0));

        let retrying = serde_json::json!({
            "_tag": "working", "since": 1, "retry": {"attempt": 0},
            "doing": {"action": "run_command", "label": "vp test"}
        });
        let live = settled_session_telemetry(&session(retrying.clone(), Some(logged))).expect("telemetry");
        assert_eq!(
            (live.llm_retries, live.run_errors, live.input_tokens),
            (3, 2, 10),
            "never lowers what the log counted"
        );
        assert_eq!(settled_session_telemetry(&session(retrying, None)).map(|t| t.llm_retries), Some(1));
    }

    #[test]
    fn fold_session_telemetry_aggregates_usage_context_retries_and_errors() {
        let base_event = |seq: i64, r#type: SessionEventType| {
            let mut ev = SessionEvent::new(
                seq,
                1,
                seq * 1000,
                vibevalley_protocol::SessionEventKind::from_type_and_text(r#type, String::new()),
            );
            ev.run = Some("r1".into());
            ev
        };

        assert_eq!(fold_session_telemetry(&[base_event(1, SessionEventType::UserMessage)]), None);

        let mut u1 = SessionEvent::new(
            2,
            1,
            2000,
            vibevalley_protocol::SessionEventKind::LlmUsage {
                text: String::new(),
                tokens: Some(EventTokens {
                    input: 10_000,
                    cache_read: 4_000,
                    output: 1_200,
                    cache_write: Some(500),
                    reasoning: Some(300),
                    context_used: Some(14_000),
                    context_window: Some(200_000),
                    cost_micros: None,
                }),
            },
        );
        u1.run = Some("r1".into());
        let retry = base_event(3, SessionEventType::LlmRetry);
        let err = base_event(4, SessionEventType::RunError);
        let mut u2 = SessionEvent::new(
            5,
            1,
            5000,
            vibevalley_protocol::SessionEventKind::LlmUsage {
                text: String::new(),
                tokens: Some(EventTokens {
                    input: 20_000,
                    cache_read: 12_000,
                    output: 800,
                    cache_write: None,
                    reasoning: Some(200),
                    context_used: Some(32_000),
                    context_window: Some(200_000),
                    cost_micros: None,
                }),
            },
        );
        u2.run = Some("r1".into());

        let got = fold_session_telemetry(&[u1, retry, err, u2]).expect("telemetry");
        assert_eq!(got.input_tokens, 30_000);
        assert_eq!(got.cache_read_tokens, 16_000);
        assert_eq!(got.output_tokens, 2_000);
        assert_eq!(got.cache_write_tokens, Some(500));
        assert_eq!(got.reasoning_tokens, Some(500));
        assert_eq!(got.context_used, Some(32_000));
        assert_eq!(got.context_window, Some(200_000));
        assert_eq!(got.llm_retries, 1);
        assert_eq!(got.run_errors, 1);
    }

    #[test]
    fn derive_single_issue_and_shared_projection_match_full_projection() {
        let parent = Issue::new("iss-parent", 1, "Parent", 100);
        let mut child = Issue::new("iss-child", 2, "Child", 101);
        child.parent = Some("iss-parent".into());
        child.queued_at = Some(150);
        let mut archived = Issue::new("iss-old", 3, "Old", 50);
        archived.delivered = Some(Landing::Merged);
        archived.closed_at = Some(60);

        let all_issues = vec![parent.clone(), child.clone(), archived.clone()];
        let sessions = vec![];
        let full = derive_issues(&all_issues, &sessions);
        let full_parent = full.iter().find(|i| i.id == "iss-parent").unwrap();
        let single_parent = derive_single_issue(&parent, std::slice::from_ref(&child), &sessions);
        assert_eq!(
            single_parent, *full_parent,
            "derive_single_issue must match full derive_issues for parent+child"
        );

        let full_child = full.iter().find(|i| i.id == "iss-child").unwrap();
        let single_child = derive_single_issue(&child, &[], &sessions);
        assert_eq!(single_child, *full_child, "derive_single_issue must match full derive_issues for leaf");

        // Shared projection parity across Board, Sessions, Inbox, Farm.
        let live = LiveSnapshot::default();
        let shared = prepare_shared_context(&all_issues, &sessions, &live);
        let board_shared = project_board_shared(&shared, &[], None, &[], Some(500), 9);
        let board_direct = project_board(
            &BoardInput {
                issues: all_issues.clone(),
                sessions: sessions.clone(),
                evaluated_at: Some(500),
                ..Default::default()
            },
            &live,
            9,
        );
        assert_eq!(board_shared, board_direct);

        let inbox_shared = project_inbox_shared(&shared, &[], &[], &[], CallState::Idle, String::new(), 9);
        let inbox_direct = project_inbox(
            &InboxInput {
                issues: all_issues.clone(),
                sessions: sessions.clone(),
                ..Default::default()
            },
            &live,
            9,
        );
        assert_eq!(inbox_shared, inbox_direct);

        let farm_shared = project_farm_shared(&shared, &live, None, None, 9);
        let farm_direct = project_farm(
            &FarmInput {
                issues: all_issues.clone(),
                sessions: sessions.clone(),
                ..Default::default()
            },
            &live,
            9,
        );
        assert_eq!(farm_shared, farm_direct);

        let mut tel = HashMap::new();
        let sess_shared = project_sessions_shared(&shared, &all_issues, &live, &mut tel, vec![], 9);
        let sess_direct = project_sessions(
            &SessionInput {
                sessions,
                issues: all_issues,
                machines: vec![],
            },
            &live,
            9,
        );
        assert_eq!(sess_shared, sess_direct);
    }
}
