//! The moves a user may make on the board.
//! The reasons are values, not sentences: the UI words them.

use serde::{Deserialize, Serialize};

use vibevalley_i18n::t;
use vibevalley_protocol::*;

/// What a move does; the contract's [`IssueMove`], so the UI reads the server's answer instead of guessing.
pub use vibevalley_protocol::IssueMove as Move;

/// Why a move is refused.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "why", rename_all = "snake_case")]
pub enum Refusal {
    Same,
    /// A draft is being written by this session.
    Drafting {
        name: String,
    },
}

impl Refusal {
    /// The reason as VibeValley says it (`statusMove`'s second value).
    pub fn text(&self) -> String {
        match self {
            Refusal::Same => t("server.issue.move.same", &[]),
            Refusal::Drafting { name } => t("server.issue.move.drafting", &[("name", name.clone().into())]),
        }
    }
}

impl std::fmt::Display for Refusal {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.text())
    }
}

pub fn status_move(issue: &Issue, to: IssueStatus) -> Result<Move, Refusal> {
    use IssueStatus::*;
    let from = issue.status;
    if from == to {
        return Err(Refusal::Same);
    }
    let sent = issue.was_sent();
    if !sent {
        return Ok(match (from, to) {
            (Backlog, Todo) => match &issue.refining {
                Some(r) => return Err(Refusal::Drafting { name: r.name.clone() }),
                None => start_or_track(issue),
            },
            (Todo, Backlog) => Move::Unqueue,
            (_, Done) => Move::Complete,
            (_, Canceled) => Move::Drop,
            (Done | Canceled, Backlog) => Move::Revive,
            _ => Move::Track,
        });
    }
    Ok(match (from, to) {
        (Backlog, Todo) => match &issue.refining {
            Some(r) => return Err(Refusal::Drafting { name: r.name.clone() }),
            None => start_or_track(issue),
        },
        (Todo, Backlog) => Move::Unqueue,
        (InProgress | InReview, Todo) => Move::Round,
        (Done | Canceled, Todo) => Move::Reopen,
        (_, Done) => Move::Complete,
        (_, Canceled) => Move::Cancel,
        (_, Backlog | InProgress | InReview) => Move::Track,
        (Todo, Todo) => unreachable!(),
    })
}

/// Moving to todo starts the assigned agent; with no agent the issue only changes lane and waits for one,
/// so a drag never bounces back for want of an assignee.
fn start_or_track(issue: &Issue) -> Move {
    if issue.assigned_agent().is_some() { Move::Start } else { Move::Track }
}

/// Every status the issue may move to, with what each move does.
pub fn status_moves(issue: &Issue) -> Vec<IssueMoveOption> {
    IssueStatus::ALL
        .into_iter()
        .filter_map(|to| status_move(issue, to).ok().map(|does| IssueMoveOption { to, does }))
        .collect()
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeMap;

    use super::*;

    /// `status_move` for every (sent, from, to), as the desktop test fixtures read it
    /// (`apps/mac/ui/fixtures/issueMoves.ts`). `VV_WRITE_GOLDEN=1` rewrites the file.
    #[test]
    fn issue_moves_golden_fixture_matches_status_move() {
        const PATH: &str = concat!(env!("CARGO_MANIFEST_DIR"), "/../../apps/mac/ui/fixtures/issueMoves.golden.json");
        let mut table: BTreeMap<&str, BTreeMap<&str, BTreeMap<&str, Option<Move>>>> = BTreeMap::new();
        for (sent, key) in [(false, "unsent"), (true, "sent")] {
            for from in IssueStatus::ALL {
                let mut issue = Issue::new("i1", 1, "golden", 100);
                issue.status = from;
                if sent {
                    issue.last_run = Some(IssueLastRun {
                        started_at: 100,
                        ended_at: Some(200),
                        outcome: None,
                    });
                }
                let row = IssueStatus::ALL
                    .into_iter()
                    .filter(|to| *to != from)
                    .map(|to| (to.as_str(), status_move(&issue, to).ok()))
                    .collect();
                table.entry(key).or_default().insert(from.as_str(), row);
            }
        }
        let rendered = format!("{}\n", serde_json::to_string_pretty(&table).expect("render golden"));
        if std::env::var_os("VV_WRITE_GOLDEN").is_some() {
            std::fs::write(PATH, &rendered).expect("write issueMoves.golden.json");
        }
        let committed = std::fs::read_to_string(PATH).expect("read issueMoves.golden.json");
        assert_eq!(committed, rendered, "issueMoves.golden.json is stale: rerun with VV_WRITE_GOLDEN=1");
    }

    fn assign(issue: &mut Issue, agent: &str) {
        issue.assignments.push(Assignment {
            id: format!("a-{agent}"),
            issue: issue.id.clone(),
            agent: agent.to_string(),
            assigned_at: 100,
            ended_at: None,
            executions: vec![],
        });
    }

    #[test]
    fn backlog_and_todo_allow_direct_done_and_canceled() {
        let mut issue = Issue::new("i1", 1, "Manual UX review", 100);
        assert_eq!(status_move(&issue, IssueStatus::Done), Ok(Move::Complete));
        assert_eq!(status_move(&issue, IssueStatus::Canceled), Ok(Move::Drop));
        assert_eq!(status_move(&issue, IssueStatus::Todo), Ok(Move::Track));
        assign(&mut issue, "claude");
        assert_eq!(status_move(&issue, IssueStatus::Todo), Ok(Move::Start));

        issue.status = IssueStatus::Todo;
        assert_eq!(status_move(&issue, IssueStatus::Done), Ok(Move::Complete));
        assert_eq!(status_move(&issue, IssueStatus::Canceled), Ok(Move::Drop));
        assert_eq!(status_move(&issue, IssueStatus::Backlog), Ok(Move::Unqueue));

        // Unsent manual completion can revive back to backlog.
        issue.status = IssueStatus::Done;
        issue.delivered = Some(Landing::None);
        issue.closed_at = Some(200);
        assert_eq!(status_move(&issue, IssueStatus::Backlog), Ok(Move::Revive));
    }

    #[test]
    fn running_and_failed_sessions_can_be_closed_by_the_user() {
        let mut issue = Issue::new("i2", 2, "Running issue", 100);
        issue.last_run = Some(IssueLastRun {
            started_at: 100,
            ended_at: None,
            outcome: None,
        });
        issue.status = IssueStatus::InProgress;
        issue.stage.state = IssueStageKind::Working;
        assert_eq!(status_move(&issue, IssueStatus::InReview), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Done), Ok(Move::Complete));
        assert_eq!(status_move(&issue, IssueStatus::Canceled), Ok(Move::Cancel));
        assert_eq!(status_move(&issue, IssueStatus::Backlog), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Todo), Ok(Move::Round));

        issue.stage.state = IssueStageKind::Stuck;
        issue.stage.stuck = Some(StuckReason::Failed);
        assert_eq!(status_move(&issue, IssueStatus::Done), Ok(Move::Complete));
    }

    #[test]
    fn unsent_issues_unlock_all_six_statuses_while_keeping_graph_protection() {
        let mut issue = Issue::new("i3", 3, "External MCP tracked", 100);
        assert_eq!(status_move(&issue, IssueStatus::InProgress), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::InReview), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Todo), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Done), Ok(Move::Complete));
        assert_eq!(status_move(&issue, IssueStatus::Canceled), Ok(Move::Drop));

        issue.status = IssueStatus::InProgress;
        assert_eq!(status_move(&issue, IssueStatus::InProgress), Err(Refusal::Same));
        assert_eq!(status_move(&issue, IssueStatus::InReview), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Todo), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Backlog), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Done), Ok(Move::Complete));
        assert_eq!(status_move(&issue, IssueStatus::Canceled), Ok(Move::Drop));

        issue.status = IssueStatus::InReview;
        assert_eq!(status_move(&issue, IssueStatus::InProgress), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Todo), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Backlog), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Done), Ok(Move::Complete));
        assert_eq!(status_move(&issue, IssueStatus::Canceled), Ok(Move::Drop));

        issue.status = IssueStatus::Done;
        issue.delivered = Some(Landing::None);
        assert_eq!(status_move(&issue, IssueStatus::Backlog), Ok(Move::Revive));
        assert_eq!(status_move(&issue, IssueStatus::InProgress), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::InReview), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Todo), Ok(Move::Track));
        assert_eq!(status_move(&issue, IssueStatus::Canceled), Ok(Move::Drop));
    }
}
