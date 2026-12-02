//! L4 issue event dispatch subscriber (`orchestration::issue_dispatch`):
//! subscribes to [`IssueEvent`]s emitted by [`Board`], evaluates them against
//! a configurable [`DispatchRule`], and executes the resulting
//! [`DispatchAction`] through an [`IssueDispatchExecutor`].
//!
//! In full-server boot (`Orchestration::start_async`), the rule defaults to
//! [`DispatchRule::disabled`] while direct `Board::move_to_async` dispatch
//! remains active; enabling [`DispatchRule::default`] drives runs purely from
//! issue domain events through the orchestration port.

use std::sync::Arc;

use vibevalley_agent::durable::BoxFuture;
use vibevalley_core::{DispatchAction, DispatchReason, DispatchRule, IssueEvent};
use vibevalley_kit::app::{ServiceSupervisor, service};
use vibevalley_kit::broadcast::subscribe;
use vibevalley_kit::sync::{CancellationToken, RwLock};
use vibevalley_protocol::ResourceUri;

use super::issue_execution::BoardIssueDispatchExecutor;
use crate::context::Context;
use crate::issue::Board;

/// Execution port invoked by [`IssueDispatch`] when a [`DispatchRule`] decides to
/// start an agent run or notify a user.
pub trait IssueDispatchExecutor: Send + Sync {
    fn start_run<'a>(&'a self, issue_id: &'a str, agent_id: &'a str, reason: DispatchReason) -> BoxFuture<'a, std::result::Result<(), String>>;

    fn notify_user<'a>(&'a self, issue_id: &'a str, user_id: &'a str, reason: DispatchReason) -> BoxFuture<'a, ()>;
}

fn issue_id_of(uri: &ResourceUri) -> Option<&str> {
    match uri {
        ResourceUri::Issue { id, .. } => Some(id.as_str()),
        _ => None,
    }
}

/// Subscribes to [`Board::subscribe_events`] and evaluates each [`IssueEvent`]
/// with its configured [`DispatchRule`], executing actions via [`IssueDispatchExecutor`].
pub struct IssueDispatch {
    rule: RwLock<DispatchRule>,
    executor: Arc<dyn IssueDispatchExecutor>,
    stop: CancellationToken,
}

impl IssueDispatch {
    /// Registers the L4 issue-event subscriber service on `supervisor` backed by
    /// [`BoardIssueDispatchExecutor`].
    pub fn start(supervisor: &ServiceSupervisor, ctx: Arc<Context>, board: Arc<Board>, rule: DispatchRule) -> Arc<Self> {
        let executor: Arc<dyn IssueDispatchExecutor> = Arc::new(BoardIssueDispatchExecutor::new(ctx, board.clone()));
        Self::start_with_executor(supervisor, &board, rule, executor)
    }

    /// Registers the L4 issue-event subscriber service with an explicit [`IssueDispatchExecutor`].
    pub fn start_with_executor(supervisor: &ServiceSupervisor, board: &Board, rule: DispatchRule, executor: Arc<dyn IssueDispatchExecutor>) -> Arc<Self> {
        let this = Arc::new(Self {
            rule: RwLock::new(rule),
            executor,
            stop: CancellationToken::new(),
        });
        let rx = board.subscribe_events();
        let worker = Arc::downgrade(&this);
        let stop = this.stop.clone();
        supervisor.register(service("orchestration.issue_dispatch", move |cancel| async move {
            subscribe("orchestration.issue_dispatch", rx)
                .cancel(cancel)
                .cancel(stop)
                .run(move |event| {
                    let worker = worker.clone();
                    async move {
                        let Some(worker) = worker.upgrade() else { return false };
                        worker.handle_event(&event).await;
                        true
                    }
                })
                .await;
        }));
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

    /// Evaluates and executes one [`IssueEvent`] through the configured executor.
    pub async fn handle_event(&self, event: &IssueEvent) {
        match self.evaluate(event) {
            DispatchAction::StartRun { issue_uri, agent_id, reason } => {
                let Some(issue_id) = issue_id_of(&issue_uri) else {
                    return;
                };
                tracing::debug!(%issue_uri, %agent_id, ?reason, "orchestration.issue_dispatch executing StartRun");
                if let Err(err) = self.executor.start_run(issue_id, &agent_id, reason).await {
                    tracing::warn!(%issue_uri, %agent_id, ?reason, error = %err, "orchestration.issue_dispatch failed to start run");
                }
            }
            DispatchAction::NotifyUser { issue_uri, user_id, reason } => {
                let Some(issue_id) = issue_id_of(&issue_uri) else {
                    return;
                };
                tracing::debug!(%issue_uri, %user_id, ?reason, "orchestration.issue_dispatch executing NotifyUser");
                self.executor.notify_user(issue_id, &user_id, reason).await;
            }
            DispatchAction::Ignore => {}
        }
    }

    /// Cooperatively signals the supervised subscriber loop to stop.
    pub async fn close_async(&self) {
        self.stop.cancel();
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use vibevalley_agent::durable::BoxFuture;
    use vibevalley_core::{DispatchAction, DispatchReason, DispatchRule, IssueEvent};
    use vibevalley_kit::sync::Mutex;
    use vibevalley_protocol::{ActorRef, IssueStatus, IssueUpdate, ResourceUri, RunTriggerKind, Session, SessionClose};

    use super::*;
    use crate::context::{Context, Http, LiveState, Outbox, StateFeed, TaskGroup};
    use crate::issue::{
        BoardConfig, ClaimedIssueWords, DispatchIssueRun, DispatchedRun, IssueAgentInfo, IssueExecutionPort, IssueMessageDelivery, NewIssue, Result,
        StartRefineRun, StartedRefinement,
    };
    use crate::service::Service;

    /// Pure mock [`IssueExecutionPort`] that never touches `Runtime` or `SessionEngine`,
    /// recording every run dispatched through L4 orchestration.
    #[derive(Default)]
    struct RecordingExecutionPort {
        dispatched: Mutex<Vec<(String, Option<String>, RunTriggerKind)>>,
    }

    impl RecordingExecutionPort {
        fn recorded(&self) -> Vec<(String, Option<String>, RunTriggerKind)> {
            self.dispatched.lock().clone()
        }
    }

    impl IssueExecutionPort for RecordingExecutionPort {
        fn supports_direct_dispatch(&self) -> bool {
            false
        }

        fn check_agent(&self, _agent: &str) -> Result<()> {
            Ok(())
        }

        fn resolve_agent_key(&self, raw: &str) -> String {
            raw.trim().to_string()
        }

        fn profile_info(&self, _id: &str) -> Option<IssueAgentInfo> {
            None
        }

        fn dismiss_session<'a>(&'a self, _session_id: &'a str, _close: Option<SessionClose>) -> BoxFuture<'a, Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn abort_turn<'a>(&'a self, _session_id: &'a str) -> BoxFuture<'a, Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn abort_if_working<'a>(&'a self, _session_id: &'a str) -> BoxFuture<'a, Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn steer_session<'a>(&'a self, _session: &'a Session, _words: &'a str) -> BoxFuture<'a, Option<Result<()>>> {
            Box::pin(async { None })
        }

        fn enqueue_session_words<'a>(&'a self, _session_id: &'a str, _key: &'a str, _words: &'a str) -> BoxFuture<'a, Result<()>> {
            Box::pin(async { Ok(()) })
        }

        fn claim_issue_comments<'a>(&'a self, _session_id: &'a str) -> BoxFuture<'a, Result<ClaimedIssueWords>> {
            Box::pin(async { Ok(ClaimedIssueWords::default()) })
        }

        fn settle_mailboxes<'a>(&'a self, _claimed_ids: &'a [i64], _run_id: Option<&'a str>, _ok: bool) -> BoxFuture<'a, ()> {
            Box::pin(async {})
        }

        fn deliver_issue_message<'a>(
            &'a self,
            _worker_id: &'a str,
            _issue_id: &'a str,
            _key: &'a str,
            _words: &'a str,
            _board_session: Option<&'a Session>,
        ) -> BoxFuture<'a, Result<IssueMessageDelivery>> {
            Box::pin(async { Ok(IssueMessageDelivery::Handled) })
        }

        fn has_pending_issue_comments<'a>(&'a self, _worker_id: &'a str) -> BoxFuture<'a, bool> {
            Box::pin(async { false })
        }

        fn dispatch_issue_run<'a>(&'a self, req: DispatchIssueRun) -> BoxFuture<'a, Result<DispatchedRun>> {
            Box::pin(async move {
                let agent = req.issue.assigned_agent().map(str::to_string);
                self.dispatched.lock().push((req.issue.id.clone(), agent, req.kind));
                Ok(DispatchedRun {
                    session_id: format!("mock-session-{}", req.issue.id),
                    run_id: Some("mock-run-1".into()),
                })
            })
        }

        fn start_refinement<'a>(&'a self, _req: StartRefineRun) -> BoxFuture<'a, Result<StartedRefinement>> {
            Box::pin(async {
                Ok(StartedRefinement {
                    session_id: "mock-refine".into(),
                    assigned_agent: None,
                })
            })
        }

        fn close<'a>(&'a self) -> BoxFuture<'a, ()> {
            Box::pin(async {})
        }
    }

    async fn test_context(dir: &std::path::Path) -> Arc<Context> {
        let service = Service::open(dir).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let http: Arc<dyn crate::context::Fetch> = Arc::new(Http);
        Arc::new(Context::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            vibevalley_kit::core::time::system_clock(),
            http.clone(),
            http,
        ))
    }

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

    #[tokio::test]
    async fn issue_dispatch_triggers_execution_port_on_ready_and_assignment_events_without_runtime() {
        let dir = tempfile::tempdir().unwrap();
        let ctx = test_context(dir.path()).await;
        let port = Arc::new(RecordingExecutionPort::default());
        let board = Board::open_with_port(ctx.clone(), BoardConfig::under(dir.path()), port.clone(), None, None)
            .await
            .unwrap();

        let dispatch = IssueDispatch::start(&ctx.supervisor, ctx.clone(), board.clone(), DispatchRule::default());
        ctx.supervisor.start_all().await.unwrap();

        // 1. Creating an issue in Backlog assigned to an agent must NOT trigger a run yet.
        let created = board
            .create_async(NewIssue {
                title: "Event-driven task".into(),
                agent: "coder".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        assert_eq!(created.status, IssueStatus::Backlog);
        vibevalley_kit::task::sleep(Duration::from_millis(50)).await;
        assert!(port.recorded().is_empty(), "backlog assignment must not auto-dispatch");

        // 2. Moving Backlog -> Todo emits StatusChanged and auto-dispatches via IssueDispatch -> IssueExecutionPort.
        board.move_to_async(&created.id, IssueStatus::Todo, None).await.unwrap();
        let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
        while port.recorded().is_empty() && tokio::time::Instant::now() < deadline {
            vibevalley_kit::task::sleep(Duration::from_millis(10)).await;
        }
        assert_eq!(
            port.recorded(),
            vec![(created.id.clone(), Some("coder".to_string()), RunTriggerKind::Issue)],
            "moving assigned issue to Todo must dispatch through IssueDispatch"
        );

        // 3. Reassigning a Todo issue to another agent emits Assigned and triggers another dispatch.
        board
            .edit_async(
                &created.id,
                &IssueUpdate {
                    agent: Some("reviewer".into()),
                    ..Default::default()
                },
            )
            .await
            .unwrap();
        let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
        while port.recorded().len() < 2 && tokio::time::Instant::now() < deadline {
            vibevalley_kit::task::sleep(Duration::from_millis(10)).await;
        }
        assert_eq!(
            port.recorded().last().cloned(),
            Some((created.id.clone(), Some("reviewer".to_string()), RunTriggerKind::Issue))
        );

        // 4. Clearing agent (falling back to user owner) emits Assigned(User) -> NotifyUser, NOT StartRun.
        let mut live_rx = ctx.live.subscribe_live();
        board
            .edit_async(
                &created.id,
                &IssueUpdate {
                    agent: Some(String::new()),
                    ..Default::default()
                },
            )
            .await
            .unwrap();
        let noticed = vibevalley_kit::task::timeout(Duration::from_secs(2), async {
            loop {
                if let Ok(vibevalley_protocol::LiveEvent::Notice(n)) = live_rx.recv().await
                    && n.text.contains("Event-driven task")
                {
                    return true;
                }
            }
        })
        .await
        .unwrap_or(false);
        assert!(noticed, "assigning issue to user must emit user notice via IssueDispatch");
        assert_eq!(port.recorded().len(), 2, "user assignment must not start an agent run");

        // 5. Disabling the rule stops further auto-dispatch on subsequent transitions.
        dispatch.set_rule(DispatchRule::disabled());
        let second = board
            .create_async(NewIssue {
                title: "Manual task".into(),
                agent: "coder".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        board.move_to_async(&second.id, IssueStatus::Todo, None).await.unwrap();
        vibevalley_kit::task::sleep(Duration::from_millis(60)).await;
        assert_eq!(port.recorded().len(), 2, "disabled DispatchRule must not dispatch runs");

        dispatch.close_async().await;
        let _ = ctx.supervisor.shutdown(Duration::from_secs(1)).await;
        board.close_async().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
