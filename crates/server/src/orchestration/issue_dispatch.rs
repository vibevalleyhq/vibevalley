//! L4 issue event dispatch subscriber (`orchestration::issue_dispatch`):
//! subscribes to [`IssueEvent`]s emitted by [`Board`] and evaluates them against
//! a configurable [`DispatchRule`] to decide whether to start an agent run or
//! notify a user.
//!
//! During Step 1 of #259, the rule defaults to [`DispatchRule::disabled`] so
//! existing direct dispatch behavior stays unchanged while the event pipeline
//! runs end-to-end.

use std::sync::Arc;

use vibevalley_core::{DispatchAction, DispatchRule, IssueEvent};
use vibevalley_kit::broadcast::subscribe_loop;
use vibevalley_kit::schedule::ScheduledHandle;
use vibevalley_kit::sync::RwLock;
use vibevalley_kit::task::TaskGroup;

use crate::issue::Board;

/// Subscribes to [`Board::subscribe_events`] and evaluates each [`IssueEvent`]
/// with its configured [`DispatchRule`].
pub struct IssueDispatch {
    rule: RwLock<DispatchRule>,
    subscriber: vibevalley_kit::sync::Mutex<Option<ScheduledHandle>>,
}

impl IssueDispatch {
    /// Starts the L4 issue-event subscriber with `rule` bound to `tasks`.
    pub fn start(tasks: &TaskGroup, board: &Board, rule: DispatchRule) -> Arc<Self> {
        let this = Arc::new(Self {
            rule: RwLock::new(rule),
            subscriber: vibevalley_kit::sync::Mutex::new(None),
        });
        let rx = board.subscribe_events();
        let weak = Arc::downgrade(&this);
        let handle = subscribe_loop(tasks, "orchestration.issue_dispatch", rx, move |event| {
            let weak = weak.clone();
            async move {
                let Some(worker) = weak.upgrade() else { return false };
                match worker.evaluate(&event) {
                    DispatchAction::StartRun { issue_uri, agent_id, reason } => {
                        tracing::debug!(%issue_uri, %agent_id, ?reason, "orchestration.issue_dispatch evaluated StartRun");
                    }
                    DispatchAction::NotifyUser { issue_uri, user_id, reason } => {
                        tracing::debug!(%issue_uri, %user_id, ?reason, "orchestration.issue_dispatch evaluated NotifyUser");
                    }
                    DispatchAction::Ignore => {}
                }
                true
            }
        });
        *this.subscriber.lock() = Some(handle);
        this
    }

    pub fn rule(&self) -> DispatchRule {
        *self.rule.read()
    }

    pub fn set_rule(&self, rule: DispatchRule) {
        *self.rule.write() = rule;
    }

    /// Evaluates one event against the current [`DispatchRule`].
    pub fn evaluate(&self, event: &IssueEvent) -> DispatchAction {
        self.rule().evaluate(event)
    }

    /// Cooperatively stops the subscriber loop.
    pub async fn close_async(&self) {
        let handle = self.subscriber.lock().take();
        if let Some(handle) = handle {
            handle.stop().await;
        }
    }
}

#[cfg(test)]
mod tests {
    use vibevalley_core::{DispatchAction, DispatchReason, DispatchRule, IssueEvent};
    use vibevalley_protocol::{ActorRef, IssueStatus, ResourceUri};

    #[test]
    fn dispatch_rule_evaluates_assigned_status_and_comment_events() {
        let rule = DispatchRule::default();

        let assigned_backlog = IssueEvent::Assigned {
            issue_id: "i1".into(),
            issue_number: 1,
            status: IssueStatus::Backlog,
            assignee: ActorRef::Agent { id: "laozhou".into() },
            at: 10,
        };
        assert_eq!(rule.evaluate(&assigned_backlog), DispatchAction::Ignore);

        let assigned_todo = IssueEvent::Assigned {
            issue_id: "i1".into(),
            issue_number: 1,
            status: IssueStatus::Todo,
            assignee: ActorRef::Agent { id: "laozhou".into() },
            at: 11,
        };
        assert_eq!(
            rule.evaluate(&assigned_todo),
            DispatchAction::StartRun {
                issue_uri: ResourceUri::Issue { id: "i1".into(), child: None },
                agent_id: "laozhou".into(),
                reason: DispatchReason::Assigned,
            }
        );

        let assigned_user = IssueEvent::Assigned {
            issue_id: "i2".into(),
            issue_number: 2,
            status: IssueStatus::Todo,
            assignee: ActorRef::User { id: "self".into() },
            at: 12,
        };
        assert_eq!(
            rule.evaluate(&assigned_user),
            DispatchAction::NotifyUser {
                issue_uri: ResourceUri::Issue { id: "i2".into(), child: None },
                user_id: "self".into(),
                reason: DispatchReason::Assigned,
            }
        );

        assert_eq!(DispatchRule::disabled().evaluate(&assigned_todo), DispatchAction::Ignore);
    }
}
