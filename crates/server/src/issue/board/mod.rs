//! The issue board (`Board`): workflow rules of `vibevalley-core` at work on
//! issues — creating, moving, telling, queueing and sending, accepting and
//! delivering, closing. Sessions and worktrees live in [`crate::runtime::Runtime`],
//! and state transitions persist through [`IssueState`].
//!
//! One process holds a board at a time (a lock file next to its data); others
//! read it with [`Board::snapshot_async`].

mod dispatch;
mod helpers;
mod lifecycle;
mod messaging;
mod mutations;
mod queries;
mod review;
mod types;

use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, Weak};

use tokio::sync::{Mutex as AsyncMutex, broadcast};
use vibevalley_core::IssueEvent;
use vibevalley_kit::sync::{KeyLock, KeyLockGuard, Mutex};
use vibevalley_protocol::{AppliedIssue, Issue};

use super::store::IssueState;
use crate::context::{AsyncRequestKeys, Context};
use crate::repo::Repo;
use crate::runtime::Runtime;
use crate::storage::Storage;

#[cfg(test)]
pub(super) use helpers::brief;
pub(super) use helpers::{
    attachments_brief, clean_tags, default_words, effective_assignee, effective_limits, normalize_owner, normalize_owner_with_driver, normalize_timestamp,
    resolve_blocked_by, resolve_relations,
};
pub(super) use types::TriageStore;
pub use types::{IssueThreadPort, NewIssue, Sent};

/// Issue board domain service.
pub struct Board {
    pub(super) ctx: Arc<Context>,
    pub(super) state: Arc<IssueState>,
    pub(super) runtime: Arc<Runtime>,
    pub(super) repos: Option<Arc<Repo>>,
    storage: Option<Arc<Storage>>,
    thread_port: vibevalley_kit::sync::RwLock<Option<Weak<dyn IssueThreadPort>>>,
    pub(super) create_keys: AsyncRequestKeys<AppliedIssue>,
    pub(super) status_keys: AsyncRequestKeys<AppliedIssue>,
    /// Held for short workflow state checks and room reservations so slow
    /// dispatch I/O runs outside this coarse lock.
    pub(super) work: AsyncMutex<()>,
    pub(super) triage_path: PathBuf,
    pub(super) triage: AsyncMutex<TriageStore>,
    issue_locks: KeyLock<String>,
    in_flight: Mutex<HashMap<String, Option<String>>>,
    events: broadcast::Sender<IssueEvent>,
    lock: Mutex<Option<tokio::fs::File>>,
}

struct InFlightGuard<'a> {
    board: &'a Board,
    issue_id: String,
}

impl Drop for InFlightGuard<'_> {
    fn drop(&mut self) {
        self.board.in_flight.lock().remove(&self.issue_id);
    }
}

impl Board {
    pub(super) async fn issue_lock(&self, id: &str) -> KeyLockGuard<'_, String> {
        self.issue_locks.lock(id.to_owned()).await
    }

    fn reserve_in_flight(&self, issue: &Issue) -> InFlightGuard<'_> {
        self.in_flight.lock().insert(issue.id.clone(), issue.repo.clone());
        InFlightGuard {
            board: self,
            issue_id: issue.id.clone(),
        }
    }
}
