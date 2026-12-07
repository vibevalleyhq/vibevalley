//! Core issue domain types: [`BoardError`], [`BoardConfig`], and
//! [`IssueChange`] state machine transitions.

use std::collections::{HashMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::Arc;

use v_core::core::time::SharedClock;
use vibevalley_core::{Refusal, SliceMask, derive_issues};
use vibevalley_protocol::{
    ApiError, Assignment, Conflict, DeliveryReceipt, Execution, Finding, HumanPause, Issue, IssueAnswer, IssueCanceled, IssueMandate, Landing, Millis,
    PullRequest, Question, Session,
};

use crate::context::{LiveState, Outbox, StateFeed};
use crate::service::pull::PullRecord;
use crate::service::{DbError, Service};

/// Narrow L0 dependencies required by [`super::IssueState`] and [`super::Board`]
/// (decoupled from fat `Context`: zero access to `kit`, `supervisor`, `task`, `http`, or `download`).
#[derive(Clone)]
pub struct IssueEnv {
    pub service: Arc<Service>,
    pub live: Arc<LiveState>,
    pub outbox: Arc<Outbox>,
    pub feed: Arc<StateFeed>,
    pub clock: SharedClock,
}

impl IssueEnv {
    pub fn new(service: Arc<Service>, live: Arc<LiveState>, outbox: Arc<Outbox>, feed: Arc<StateFeed>, clock: SharedClock) -> Self {
        Self {
            service,
            live,
            outbox,
            feed,
            clock,
        }
    }

    pub fn now(&self) -> Millis {
        self.clock.now_ms()
    }

    pub fn mark_dirty(&self, mask: SliceMask) -> i64 {
        self.feed.mark_dirty(mask)
    }
}

/// Pure work-item configuration for the issue board (zero runtime/agent dependency).
#[derive(Debug, Clone)]
pub struct BoardConfig {
    pub data_dir: PathBuf,
    pub records_dir: PathBuf,
    pub repos_dir: Option<PathBuf>,
    pub space_limit: usize,
    pub per_repo: usize,
}

impl BoardConfig {
    pub fn under(dir: &Path) -> Self {
        Self {
            data_dir: dir.to_path_buf(),
            records_dir: dir.join("records"),
            repos_dir: None,
            space_limit: vibevalley_protocol::MAX_RUNNING,
            per_repo: 3,
        }
    }
}

impl Default for BoardConfig {
    fn default() -> Self {
        Self::under(Path::new("."))
    }
}

/// Errors returned by [`super::Board`] and [`super::IssueState`].
#[derive(Debug, thiserror::Error)]
pub enum BoardError {
    #[error("no issue {0}")]
    NoIssue(String),
    #[error("move refused: {0:?}")]
    Refused(Refusal),
    #[error("this move needs words: say what to do this time")]
    WordsRequired,
    #[error("no room: {0}")]
    NoRoom(String),
    #[error("another VibeValley process holds the board ({0})")]
    Busy(PathBuf),
    #[error("store: {0}")]
    Store(#[from] DbError),
    #[error("{0}")]
    Other(String),
    /// A refusal already worded for the endpoint.
    #[error("{}", .0.message)]
    Api(ApiError),
}

pub type Result<T> = std::result::Result<T, BoardError>;

pub(crate) fn board_io(e: std::io::Error) -> BoardError {
    BoardError::Other(e.to_string())
}

/// Lookup an issue by id, number, or `#number`.
pub(crate) fn find_issue<'a>(issues: &'a [Issue], reference: &str) -> Option<&'a Issue> {
    vibevalley_protocol::find_issue_by_ref(issues, reference)
}

pub(crate) use crate::service::pull::prefers_pull_for_issue;
use crate::service::pull::pull_record_to_summary;

/// Projects the primary [`PullRequest`] per issue id from persisted [`PullRecord`] rows.
pub(crate) fn best_pulls_by_issue(rows: &[PullRecord]) -> HashMap<String, PullRequest> {
    let mut best: HashMap<&str, &PullRecord> = HashMap::new();
    for row in rows {
        let Some(issue_id) = row.issue_id.as_deref() else {
            continue;
        };
        match best.get(issue_id) {
            Some(curr) if !prefers_pull_for_issue(row, curr) => {}
            _ => {
                best.insert(issue_id, row);
            }
        }
    }
    best.into_iter().map(|(id, row)| (id.to_owned(), pull_record_to_summary(row))).collect()
}

/// Projects the primary [`PullRequest`] for one `issue_id` from persisted [`PullRecord`] rows.
#[cfg(test)]
pub(crate) fn best_pull_for_issue(rows: &[PullRecord], issue_id: &str) -> Option<PullRequest> {
    let mut best: Option<&PullRecord> = None;
    for row in rows {
        if row.issue_id.as_deref() != Some(issue_id) {
            continue;
        }
        if best.is_none_or(|curr| prefers_pull_for_issue(row, curr)) {
            best = Some(row);
        }
    }
    best.map(pull_record_to_summary)
}

/// Canonical issue derivation over raw issues and overlaid sessions, ensuring
/// archived/closed issues outside the board window are still derived individually.
pub(crate) fn derive_all_issues(raw_issues: &[Issue], sessions: &[Session]) -> Vec<Issue> {
    let mut out = derive_issues(raw_issues, sessions);
    if out.len() < raw_issues.len() {
        let seen: HashSet<String> = out.iter().map(|i| i.id.clone()).collect();
        for issue in raw_issues {
            if !seen.contains(&issue.id) {
                out.extend(derive_issues(std::slice::from_ref(issue), sessions));
            }
        }
    }
    out
}

/// Every way an issue on the board changes after it is made, besides an
/// edit of its fields (`Board::edit`). [`IssueChange::fold`] is the
/// one place each is written.
#[derive(Debug, Clone)]
pub enum IssueChange {
    Queued,
    Unqueued,
    Reopened,
    Revived,
    Answered,
    Delivered(Landing, Option<DeliveryReceipt>),
    Canceled(IssueCanceled),
    Stuck {
        why: String,
        conflict: Option<Conflict>,
    },
    Reviewed(Option<vibevalley_protocol::ReviewRevision>),
    Failed {
        findings: Vec<Finding>,
    },
    Drafted {
        title: String,
        description: String,
        questions: Vec<Question>,
    },
    Reported {
        questions: Option<Vec<Question>>,
        answer: Option<IssueAnswer>,
        delivery_receipt: Option<DeliveryReceipt>,
    },
    Assigned(String),
    Started {
        session: String,
        drafting_name: Option<String>,
    },
    DraftCleared,
    Paused(HumanPause),
    Resumed,
    Mandate(IssueMandate),
}

impl IssueChange {
    pub(crate) fn dirty_mask(&self) -> SliceMask {
        let base = SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM;
        match self {
            IssueChange::Reopened
            | IssueChange::Delivered(_, _)
            | IssueChange::Stuck { conflict: Some(_), .. }
            | IssueChange::Started { .. }
            | IssueChange::DraftCleared => base | SliceMask::SESSIONS,
            IssueChange::Queued
            | IssueChange::Unqueued
            | IssueChange::Revived
            | IssueChange::Answered
            | IssueChange::Canceled(_)
            | IssueChange::Stuck { conflict: None, .. }
            | IssueChange::Reviewed(_)
            | IssueChange::Failed { .. }
            | IssueChange::Drafted { .. }
            | IssueChange::Reported { .. }
            | IssueChange::Assigned(_)
            | IssueChange::Paused(_)
            | IssueChange::Resumed
            | IssueChange::Mandate(_) => base,
        }
    }

    pub fn fold(self, t: &mut Issue, at: Millis) {
        match self {
            IssueChange::Queued => t.queued_at = Some(at),
            IssueChange::Unqueued => t.queued_at = None,
            IssueChange::Reopened => {
                t.closed_at = None;
                t.delivered = None;
                t.canceled = None;
                t.questions.clear();
                t.conflict = None;
                t.reviewed_at = None;
                t.queued_at = Some(at);
                t.mandate.pause = None;
            }
            IssueChange::Revived => {
                t.closed_at = None;
                t.canceled = None;
                t.queued_at = None;
                t.mandate.pause = None;
            }
            IssueChange::Answered => {
                t.questions.clear();
                t.reviewed_at = None;
                t.queued_at = Some(at);
            }
            IssueChange::Delivered(landing, receipt) => {
                if let Some(receipt) = receipt {
                    if let DeliveryReceipt::Commit { sha, .. } = &receipt {
                        t.delivery_evidence.get_or_insert_with(Default::default).merged_commit = Some(sha.clone());
                    }
                    t.delivery_receipt = Some(receipt);
                }
                t.delivered = Some(landing);
                t.closed_at = Some(at);
                t.conflict = None;
                t.queued_at = None;
                t.refining = None;
                t.questions.clear();
                t.mandate.pause = None;
            }
            IssueChange::Canceled(why) => {
                t.canceled = Some(why);
                t.closed_at = Some(at);
                t.queued_at = None;
                t.refining = None;
                t.mandate.pause = None;
            }
            IssueChange::Stuck { why, conflict } => {
                if conflict.is_some() {
                    t.conflict = conflict;
                }
                t.questions = vec![Question {
                    question: why,
                    options: vec![],
                }];
            }
            IssueChange::Reviewed(revision) => {
                if let Some(revision) = revision {
                    let evidence = t.delivery_evidence.get_or_insert_with(Default::default);
                    if evidence.reviews.last().is_none_or(|r| r.revision != revision) {
                        evidence.reviews.push(vibevalley_protocol::CodeReview { at, revision });
                    }
                }
                t.reviewed_at = Some(at);
                for f in &mut t.findings {
                    f.resolved = true;
                }
            }
            IssueChange::Failed { findings } => {
                t.findings = findings;
                t.reviewed_at = None;
            }
            IssueChange::Drafted { title, description, questions } => {
                t.title = title;
                t.description = description;
                t.questions = questions;
                t.refining = None;
            }
            IssueChange::Reported {
                questions,
                answer,
                delivery_receipt,
            } => {
                if let Some(q) = questions {
                    t.questions = q;
                }
                if answer.is_some() {
                    t.answer = answer;
                }
                if delivery_receipt.is_some() {
                    t.delivery_receipt = delivery_receipt;
                }
            }
            IssueChange::Assigned(agent) => {
                if let Some(c) = t.assignments.iter_mut().rev().find(|a| a.ended_at.is_none()) {
                    c.ended_at = Some(at);
                }
                t.assignments.push(Assignment {
                    id: format!("{}-a{}", t.id, t.assignments.len() + 1),
                    issue: t.id.clone(),
                    agent,
                    assigned_at: at,
                    ended_at: None,
                    executions: vec![],
                });
            }
            IssueChange::Started { session, drafting_name } => {
                t.queued_at = None;
                match drafting_name {
                    Some(name) => {
                        t.refining = Some(vibevalley_protocol::IssueRefining { session, name });
                    }
                    None => {
                        t.refining = None;
                        t.questions.clear();
                        t.reviewed_at = None;
                        t.mandate.pause = None;
                        if t.latest_session_id() != Some(&session)
                            && let Some(a) = t.assignments.iter_mut().rev().find(|a| a.ended_at.is_none())
                        {
                            a.executions.push(Execution::Worker { session, started_at: at });
                        }
                    }
                }
            }
            IssueChange::DraftCleared => {
                t.refining = None;
            }
            IssueChange::Paused(pause) => {
                t.mandate.pause = Some(pause);
                t.queued_at = None;
            }
            IssueChange::Resumed => {
                t.mandate.pause = None;
            }
            IssueChange::Mandate(mandate) => {
                t.mandate = mandate;
            }
        }
    }
}
