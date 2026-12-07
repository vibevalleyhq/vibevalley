//! Assembled multi-slice state for Papertrails farm/diorama clients, fed incrementally
//! by per-domain server slices (`Farm`, `Board`, `Sessions`, `Inbox`, `Collab`).
//!
//! Shared across desktop GPUI diorama and future mobile/web farm views.

use std::collections::BTreeMap;
use std::sync::Arc;

use vibevalley_protocol::{
    BoardSlice, CallState, Chat, CollabSlice, FarmFrame, FarmLevel, FarmView, GameEffect, InboxItem, InboxSlice, Issue, PhaseView, PlotView, Progress,
    SessionController, SessionView, SessionsSlice, SliceBundle,
};

pub trait SessionExt {
    /// The farm's plot key: the issue it works, else itself.
    fn plot_key<'a>(&'a self, issues: &'a [Issue]) -> &'a str;
    /// The action of a working session.
    fn doing(&self) -> Option<&'static str>;
    fn is_worker(&self) -> bool;
}

impl SessionExt for SessionView {
    fn plot_key<'a>(&'a self, issues: &'a [Issue]) -> &'a str {
        vibevalley_protocol::session_issue_id(issues, &self.id).unwrap_or(&self.id)
    }

    fn doing(&self) -> Option<&'static str> {
        match &self.phase {
            PhaseView::Working(w) => Some(w.doing.action.as_str()),
            PhaseView::Done(_) | PhaseView::Failed(_) | PhaseView::Resting(_) | PhaseView::Closed(_) => None,
        }
    }

    fn is_worker(&self) -> bool {
        self.controller == SessionController::IssueBoard || self.controller == SessionController::Channel
    }
}

#[derive(Debug, Clone)]
pub struct FarmSliceFrame {
    pub seq: u64,
    pub farm: Arc<FarmFrame>,
    pub board: Arc<BoardSlice>,
    pub sessions: Arc<SessionsSlice>,
    pub inbox: Arc<InboxSlice>,
    pub collab: Arc<CollabSlice>,
}

impl Default for FarmSliceFrame {
    fn default() -> Self {
        Self {
            seq: 0,
            farm: Arc::new(FarmFrame {
                seq: 0,
                view: FarmView {
                    level: FarmLevel { level: 1, xp: 0, need: 10 },
                    plots: BTreeMap::new(),
                    plays: BTreeMap::new(),
                    decorations: Vec::new(),
                },
                progress: None,
                effects: Vec::new(),
            }),
            board: Arc::new(BoardSlice::default()),
            sessions: Arc::new(SessionsSlice::default()),
            inbox: Arc::new(InboxSlice {
                seq: 0,
                items: Vec::new(),
                call: CallState::Idle,
                call_reason: String::new(),
            }),
            collab: Arc::new(CollabSlice::default()),
        }
    }
}

impl FarmSliceFrame {
    pub fn from_bundle(bundle: SliceBundle) -> Self {
        let mut frame = Self {
            seq: bundle.seq.max(0) as u64,
            ..Self::default()
        };
        frame.apply_board(Arc::new(bundle.board));
        frame.apply_sessions(Arc::new(bundle.sessions));
        frame.apply_collab(Arc::new(bundle.collab));
        frame.apply_inbox(Arc::new(bundle.inbox));
        frame.apply_farm(Arc::new(bundle.farm));
        frame
    }

    pub fn apply_board(&mut self, board: Arc<BoardSlice>) {
        self.seq = self.seq.max(board.seq.max(0) as u64);
        self.board = board;
    }

    pub fn apply_sessions(&mut self, sessions: Arc<SessionsSlice>) {
        self.seq = self.seq.max(sessions.seq.max(0) as u64);
        self.sessions = sessions;
    }

    pub fn apply_collab(&mut self, collab: Arc<CollabSlice>) {
        self.seq = self.seq.max(collab.seq.max(0) as u64);
        self.collab = collab;
    }

    pub fn apply_inbox(&mut self, inbox: Arc<InboxSlice>) {
        self.seq = self.seq.max(inbox.seq.max(0) as u64);
        self.inbox = inbox;
    }

    pub fn apply_farm(&mut self, farm: Arc<FarmFrame>) {
        self.seq = self.seq.max(farm.seq.max(0) as u64);
        self.farm = farm;
    }

    pub fn issues(&self) -> &[Issue] {
        &self.board.issues
    }

    pub fn sessions(&self) -> &[SessionView] {
        &self.sessions.sessions
    }

    pub fn inbox_items(&self) -> &[InboxItem] {
        &self.inbox.items
    }

    pub fn call(&self) -> CallState {
        self.inbox.call
    }

    pub fn effects(&self) -> &[GameEffect] {
        &self.farm.effects
    }

    pub fn view(&self) -> &FarmView {
        &self.farm.view
    }

    pub fn progress(&self) -> Option<&Progress> {
        self.farm.progress.as_ref()
    }

    pub fn chat(&self) -> Option<&Chat> {
        self.collab.chat.as_ref()
    }

    /// 0..5, or -1 while every bed is taken.
    pub fn station_of(&self, s: &SessionView) -> i32 {
        self.farm.view.plays.get(&s.id).map(|p| p.station as i32).unwrap_or(-1)
    }

    pub fn plot_of(&self, s: &SessionView) -> Option<&PlotView> {
        self.farm.view.plots.get(s.plot_key(&self.board.issues))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use vibevalley_protocol::{AgentRole, Assignment, Crop, DoingView, Execution, ExecutionPolicy, PhaseWorkingView, SessionAction, SessionPlayView};

    #[test]
    fn reads_empty_bundle_and_incremental_slices() {
        let bundle = crate::empty_slice_bundle(3);
        let f = FarmSliceFrame::from_bundle(bundle);
        assert_eq!(f.seq, 3);
        assert!(f.sessions().is_empty());

        let mut frame = FarmSliceFrame::default();
        let mut issue = Issue::new("i1", 1, "Issue 1", 0);
        issue.assignments = vec![Assignment {
            id: "a1".into(),
            issue: "i1".into(),
            agent: "a".into(),
            assigned_at: 0,
            ended_at: None,
            executions: vec![Execution::Worker {
                session: "s1".into(),
                started_at: 0,
            }],
        }];
        let board = Arc::new(BoardSlice {
            seq: 1,
            issues: vec![issue],
            board_summary: Default::default(),
            commits: None,
            repo_health: vec![],
        });
        frame.apply_board(Arc::clone(&board));
        assert!(Arc::ptr_eq(&frame.board, &board), "apply_board must share Arc without cloning");
        let sessions = Arc::new(SessionsSlice {
            seq: 1,
            sessions: vec![SessionView {
                id: "s1".into(),
                controller: SessionController::IssueBoard,
                role: Some(AgentRole::Worker),
                subject: None,
                mode: None,
                name: "owl".into(),
                profile: Some("a".into()),
                runtime: "claude".into(),
                brief: String::new(),
                cwd: None,
                policy: ExecutionPolicy::SandboxDir,
                bindings: vec![],
                hired_at: 0,
                runs: 1,
                last_run: None,
                spent: None,
                telemetry: None,
                subagents: None,
                tool_connections: None,
                machine: None,
                issue: None,
                channel: None,
                repo: None,
                orchestrator: false,
                free_user: false,
                phase: PhaseView::Working(PhaseWorkingView {
                    since: 1,
                    quiet_since: None,
                    retry: None,
                    doing: DoingView {
                        action: SessionAction::ReadFile,
                        label: "x".into(),
                        action_text: "x".into(),
                    },
                }),
                phase_text: "working".into(),
            }],
            machines: vec![],
        });
        frame.apply_sessions(Arc::clone(&sessions));
        assert!(Arc::ptr_eq(&frame.sessions, &sessions), "apply_sessions must share Arc without cloning");
        let mut plots = BTreeMap::new();
        plots.insert(
            "i1".into(),
            PlotView {
                crop: Crop::Leafy,
                badge: None,
            },
        );
        let mut plays = BTreeMap::new();
        plays.insert(
            "s1".into(),
            SessionPlayView {
                station: 2,
                ..Default::default()
            },
        );
        let farm = Arc::new(FarmFrame {
            seq: 2,
            view: FarmView {
                level: FarmLevel { level: 3, xp: 4, need: 30 },
                plots,
                plays,
                decorations: Vec::new(),
            },
            progress: None,
            effects: vec![],
        });
        frame.apply_farm(Arc::clone(&farm));
        assert!(Arc::ptr_eq(&frame.farm, &farm), "apply_farm must share Arc without cloning");
        assert_eq!(frame.seq, 2);
        let s = &frame.sessions()[0];
        assert_eq!(frame.station_of(s), 2);
        assert_eq!(frame.plot_of(s).map(|p| p.crop), Some(Crop::Leafy));
        assert_eq!(s.doing(), Some("read_file"));
    }
}
