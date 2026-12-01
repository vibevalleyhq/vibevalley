//! Typed issue domain events ([`IssueEvent`]) and pure configurable dispatch
//! rules ([`DispatchRule`] -> [`DispatchAction`]).
//!
//! An issue is a work item that emits events when assigned, moved, or commented
//! on. Whether an event starts an agent run or notifies a human is decided by
//! a separate rule in the L4 orchestration layer, never inside the issue model.

use vibevalley_protocol::{ActorRef, IssueStatus, ResourceUri};

/// Typed domain event emitted by the issue board after persisting a change.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum IssueEvent {
    Assigned {
        issue_id: String,
        issue_number: i64,
        status: IssueStatus,
        assignee: ActorRef,
        at: i64,
    },
    StatusChanged {
        issue_id: String,
        issue_number: i64,
        from: IssueStatus,
        to: IssueStatus,
        assignee: Option<ActorRef>,
        at: i64,
    },
    Commented {
        issue_id: String,
        issue_number: i64,
        status: IssueStatus,
        author: ActorRef,
        assignee: Option<ActorRef>,
        at: i64,
    },
}

impl IssueEvent {
    pub fn issue_id(&self) -> &str {
        match self {
            Self::Assigned { issue_id, .. } | Self::StatusChanged { issue_id, .. } | Self::Commented { issue_id, .. } => issue_id,
        }
    }

    pub fn issue_uri(&self) -> ResourceUri {
        ResourceUri::Issue {
            id: self.issue_id().to_string(),
            child: None,
        }
    }
}

/// Why a dispatch rule decided to start a run or notify a person.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DispatchReason {
    Assigned,
    BecameReady,
    Reopened,
    Commented,
}

/// Configurable rule governing how [`IssueEvent`]s turn into runs or notifications.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct DispatchRule {
    /// Master switch: when false, every event evaluates to [`DispatchAction::Ignore`].
    pub enabled: bool,
    /// When true, assigning an agent only starts a run once the issue is ready
    /// (`Todo` or `InProgress`), skipping `Backlog` / `InReview` / closed statuses.
    pub only_when_ready: bool,
    /// Start a run when an agent-assigned issue is reopened from `Done`/`Canceled`
    /// into `Todo`/`InProgress`.
    pub on_reopen: bool,
    /// Start a run when a user comments on an open issue assigned to an agent.
    pub on_comment: bool,
}

impl Default for DispatchRule {
    fn default() -> Self {
        Self {
            enabled: true,
            only_when_ready: true,
            on_reopen: true,
            on_comment: true,
        }
    }
}

impl DispatchRule {
    /// Observation-only rule (`enabled: false`): subscribes to events without
    /// triggering runs (useful during phased migration or when auto-dispatch is off).
    pub const fn disabled() -> Self {
        Self {
            enabled: false,
            only_when_ready: true,
            on_reopen: false,
            on_comment: false,
        }
    }

    /// Evaluates one [`IssueEvent`] into a pure [`DispatchAction`].
    pub fn evaluate(&self, event: &IssueEvent) -> DispatchAction {
        if !self.enabled {
            return DispatchAction::Ignore;
        }
        let issue_uri = event.issue_uri();
        match event {
            IssueEvent::Assigned { status, assignee, .. } => {
                if status.is_closed() {
                    return DispatchAction::Ignore;
                }
                match assignee {
                    ActorRef::User { id } => DispatchAction::NotifyUser {
                        issue_uri,
                        user_id: id.clone(),
                        reason: DispatchReason::Assigned,
                    },
                    ActorRef::Agent { id } => {
                        if self.only_when_ready && !is_ready_for_run(*status) {
                            return DispatchAction::Ignore;
                        }
                        DispatchAction::StartRun {
                            issue_uri,
                            agent_id: id.clone(),
                            reason: DispatchReason::Assigned,
                        }
                    }
                }
            }
            IssueEvent::StatusChanged { from, to, assignee, .. } => {
                let Some(ActorRef::Agent { id }) = assignee else {
                    return DispatchAction::Ignore;
                };
                if !is_ready_for_run(*to) {
                    return DispatchAction::Ignore;
                }
                if from.is_closed() {
                    if self.on_reopen {
                        return DispatchAction::StartRun {
                            issue_uri,
                            agent_id: id.clone(),
                            reason: DispatchReason::Reopened,
                        };
                    }
                    return DispatchAction::Ignore;
                }
                if self.only_when_ready && !is_ready_for_run(*from) {
                    return DispatchAction::StartRun {
                        issue_uri,
                        agent_id: id.clone(),
                        reason: DispatchReason::BecameReady,
                    };
                }
                DispatchAction::Ignore
            }
            IssueEvent::Commented { status, author, assignee, .. } => {
                if !self.on_comment || status.is_closed() {
                    return DispatchAction::Ignore;
                }
                match (author, assignee) {
                    (ActorRef::User { .. }, Some(ActorRef::Agent { id })) => DispatchAction::StartRun {
                        issue_uri,
                        agent_id: id.clone(),
                        reason: DispatchReason::Commented,
                    },
                    (ActorRef::Agent { .. }, Some(ActorRef::User { id })) => DispatchAction::NotifyUser {
                        issue_uri,
                        user_id: id.clone(),
                        reason: DispatchReason::Commented,
                    },
                    _ => DispatchAction::Ignore,
                }
            }
        }
    }
}

/// Pure decision produced by [`DispatchRule::evaluate`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DispatchAction {
    StartRun {
        issue_uri: ResourceUri,
        agent_id: String,
        reason: DispatchReason,
    },
    NotifyUser {
        issue_uri: ResourceUri,
        user_id: String,
        reason: DispatchReason,
    },
    Ignore,
}

fn is_ready_for_run(status: IssueStatus) -> bool {
    matches!(status, IssueStatus::Todo | IssueStatus::InProgress)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn agent(id: &str) -> ActorRef {
        ActorRef::Agent { id: id.into() }
    }

    fn user(id: &str) -> ActorRef {
        ActorRef::User { id: id.into() }
    }

    #[test]
    fn assign_to_agent_respects_only_when_ready_and_notifies_users() {
        let rule = DispatchRule::default();

        let backlog_agent = IssueEvent::Assigned {
            issue_id: "i1".into(),
            issue_number: 1,
            status: IssueStatus::Backlog,
            assignee: agent("laozhou"),
            at: 100,
        };
        assert_eq!(rule.evaluate(&backlog_agent), DispatchAction::Ignore);

        let eager = DispatchRule {
            only_when_ready: false,
            ..rule
        };
        assert_eq!(
            eager.evaluate(&backlog_agent),
            DispatchAction::StartRun {
                issue_uri: ResourceUri::Issue { id: "i1".into(), child: None },
                agent_id: "laozhou".into(),
                reason: DispatchReason::Assigned,
            }
        );

        let todo_agent = IssueEvent::Assigned {
            issue_id: "i1".into(),
            issue_number: 1,
            status: IssueStatus::Todo,
            assignee: agent("laozhou"),
            at: 101,
        };
        assert_eq!(
            rule.evaluate(&todo_agent),
            DispatchAction::StartRun {
                issue_uri: ResourceUri::Issue { id: "i1".into(), child: None },
                agent_id: "laozhou".into(),
                reason: DispatchReason::Assigned,
            }
        );

        let todo_user = IssueEvent::Assigned {
            issue_id: "i2".into(),
            issue_number: 2,
            status: IssueStatus::Backlog,
            assignee: user("self"),
            at: 102,
        };
        assert_eq!(
            rule.evaluate(&todo_user),
            DispatchAction::NotifyUser {
                issue_uri: ResourceUri::Issue { id: "i2".into(), child: None },
                user_id: "self".into(),
                reason: DispatchReason::Assigned,
            }
        );

        assert_eq!(DispatchRule::disabled().evaluate(&todo_agent), DispatchAction::Ignore);
    }

    #[test]
    fn status_transitions_and_comments_follow_rule_toggles() {
        let rule = DispatchRule::default();

        let became_ready = IssueEvent::StatusChanged {
            issue_id: "i3".into(),
            issue_number: 3,
            from: IssueStatus::Backlog,
            to: IssueStatus::Todo,
            assignee: Some(agent("coder")),
            at: 200,
        };
        assert_eq!(
            rule.evaluate(&became_ready),
            DispatchAction::StartRun {
                issue_uri: ResourceUri::Issue { id: "i3".into(), child: None },
                agent_id: "coder".into(),
                reason: DispatchReason::BecameReady,
            }
        );

        let reopened = IssueEvent::StatusChanged {
            issue_id: "i3".into(),
            issue_number: 3,
            from: IssueStatus::Done,
            to: IssueStatus::Todo,
            assignee: Some(agent("coder")),
            at: 201,
        };
        assert_eq!(
            rule.evaluate(&reopened),
            DispatchAction::StartRun {
                issue_uri: ResourceUri::Issue { id: "i3".into(), child: None },
                agent_id: "coder".into(),
                reason: DispatchReason::Reopened,
            }
        );
        assert_eq!(DispatchRule { on_reopen: false, ..rule }.evaluate(&reopened), DispatchAction::Ignore);

        let human_comment = IssueEvent::Commented {
            issue_id: "i3".into(),
            issue_number: 3,
            status: IssueStatus::InReview,
            author: user("self"),
            assignee: Some(agent("coder")),
            at: 202,
        };
        assert_eq!(
            rule.evaluate(&human_comment),
            DispatchAction::StartRun {
                issue_uri: ResourceUri::Issue { id: "i3".into(), child: None },
                agent_id: "coder".into(),
                reason: DispatchReason::Commented,
            }
        );

        let self_comment = IssueEvent::Commented {
            issue_id: "i3".into(),
            issue_number: 3,
            status: IssueStatus::InProgress,
            author: agent("coder"),
            assignee: Some(agent("coder")),
            at: 203,
        };
        assert_eq!(rule.evaluate(&self_comment), DispatchAction::Ignore);
    }
}
