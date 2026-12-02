use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::Arc;

use vibevalley_kit::sync::Mutex;

use serde_json::Value;
use vibevalley_kit::sync::{CancellationToken, DropGuard};
use vibevalley_oar::BoxFuture;
use vibevalley_oar::core::{CoreSession, Driver, SessionCore, render_text};
use vibevalley_oar::{
    AgentError, Capabilities, ContentBlock, EventKind, FileChangeKind, PermissionDecision, PermissionMode, Result, Session, StopReason, SubagentStatus, Usage,
};

use crate::ai::models::{charge_usd, model_price};
use crate::core::doc::{CONVERSATION_SCOPE, GovernanceDoc, OarSessionDoc, OarSessionState, read_doc_opt, write_doc};
use crate::core::engine::{KIND as GENERATION_KIND, Request};
use crate::core::events::{AgentEvent, Brain, TurnOutcome};
use crate::core::inbox::{WhenBusy, submit_steer};
use crate::durable::{Error as StoreError, SubmissionStatus, Task, TaskStatus};
use crate::extensions::governance::{Decision, resolve};
use crate::harness::{SharedExecution, worker_conversation};

pub(crate) struct WorkerDriver {
    execution: SharedExecution,
    conversation: String,
    brain: Arc<Brain>,
    core: Arc<SessionCore>,
    active: Arc<Mutex<Option<String>>>,
    cancel: CancellationToken,
    _cancel_guard: DropGuard,
}

impl WorkerDriver {
    pub(crate) async fn open(
        execution: SharedExecution,
        session: &str,
        brain: Brain,
        core: Arc<SessionCore>,
        cwd: PathBuf,
        permission_mode: PermissionMode,
        caps: Capabilities,
    ) -> Result<Arc<dyn Session>> {
        let conversation = worker_conversation(session);
        let commands: Mutex<HashMap<String, (String, Value)>> = Mutex::new(HashMap::new());
        let sink = core.clone();
        let observer_cwd = cwd.clone();
        let observer = move |event| match event {
            AgentEvent::TextDelta { delta } => sink.emit_root(EventKind::TextDelta { text: delta }),
            AgentEvent::ReasoningDelta { delta } => sink.emit_root(EventKind::ThinkingDelta { text: delta }),
            AgentEvent::ToolStart { id, name, arguments } => {
                let input: Value = serde_json::from_str(&arguments).unwrap_or(Value::String(arguments));
                commands.lock().insert(id.clone(), (name.clone(), input.clone()));
                sink.emit_root(EventKind::ToolCallStarted { id, name, input });
            }
            AgentEvent::ToolEnd { id, name: _, output } => {
                let ok = !output.is_error;
                sink.emit_root(EventKind::ToolCallFinished {
                    id: id.clone(),
                    ok,
                    output: output.text,
                });
                let tracked = commands.lock().remove(&id);
                if let Some((tool, input)) = tracked
                    && ok
                    && matches!(tool.as_str(), "write" | "edit")
                    && let Some(path) = input["path"].as_str()
                {
                    sink.emit_root(EventKind::FileChanged {
                        path: observer_cwd.join(path),
                        change: if tool == "write" { FileChangeKind::Created } else { FileChangeKind::Modified },
                    });
                }
            }
            AgentEvent::PermissionRequested {
                task_id: _,
                tool_call_id,
                tool_name,
                arguments,
                reason,
            } => {
                let input: Value = serde_json::from_str(&arguments).unwrap_or(Value::String(arguments));
                sink.emit_root(EventKind::PermissionRequested {
                    request_id: tool_call_id,
                    tool: tool_name,
                    input,
                    summary: reason,
                });
            }
            AgentEvent::SubagentSpawned {
                parent_conversation_id,
                child_conversation_id,
                task_id: _,
                label,
                brief,
            } => {
                sink.emit_root(EventKind::SubagentSpawned {
                    parent_thread_id: parent_conversation_id,
                    thread_id: child_conversation_id,
                    task: (!brief.is_empty()).then_some(brief),
                    agent_name: (!label.is_empty()).then_some(label),
                });
            }
            AgentEvent::SubagentStatusChanged {
                child_conversation_id,
                task_id,
                status,
                message,
            } => {
                sink.emit_root(EventKind::SubagentStatusChanged {
                    thread_id: child_conversation_id,
                    turn_id: (!task_id.is_empty()).then_some(task_id),
                    status: map_subagent_status(&status),
                    message: (!message.is_empty()).then_some(message),
                });
            }
            AgentEvent::Error { message, code } => sink.emit_root(EventKind::Error { message, code }),
            AgentEvent::AgentStart
            | AgentEvent::TurnStart { .. }
            | AgentEvent::ToolUpdate { .. }
            | AgentEvent::Compacted { .. }
            | AgentEvent::TurnEnd { .. } => {}
            AgentEvent::AgentEnd {
                outcome: TurnOutcome::TooLong, ..
            } => {}
            AgentEvent::AgentEnd { .. } => {}
        };
        let brain = Arc::new(brain);

        let conv_write = conversation.clone();
        let model_write = brain.model.clone();
        let session_owned = session.to_owned();
        let cwd_str = cwd.display().to_string();
        execution
            .store()
            .write_async(move |tx| {
                Box::pin(async move {
                    match tx.conversation_async(&conv_write).await {
                        Err(StoreError::Missing(_)) => {
                            tx.create_conversation_async(&conv_write, &model_write).await?;
                        }
                        Ok(_) => (),
                        Err(e) => return Err(e),
                    }
                    write_doc::<OarSessionDoc>(
                        tx,
                        CONVERSATION_SCOPE,
                        &conv_write,
                        &OarSessionState {
                            runtime_id: "vibevalley".into(),
                            vendor_session_id: session_owned,
                            cwd: cwd_str,
                            permission_mode: permission_mode_str(permission_mode).into(),
                            status: "open".into(),
                        },
                    )
                    .await?;
                    Ok(())
                })
            })
            .await
            .map_err(failed)?;

        let conv_read = conversation.clone();
        let (unfinished, pending_approvals) = execution
            .store()
            .read_async(move |tx| {
                Box::pin(async move {
                    let task = tx
                        .tasks_by_conversation_async(&conv_read)
                        .await?
                        .into_iter()
                        .find(|t| t.kind == GENERATION_KIND && t.status != TaskStatus::Terminal);
                    let gov = read_doc_opt::<GovernanceDoc>(tx, CONVERSATION_SCOPE, &conv_read).await?;
                    let approvals: Vec<_> = gov.map(|g| g.pending_permissions.into_values().collect()).unwrap_or_default();
                    Ok((task, approvals))
                })
            })
            .await
            .map_err(failed)?;

        // Register the resumed turn in `SessionCore` before `attach_worker` wakes any sleeping task
        // so resumed stream/permission events strictly follow `TurnStarted`.
        if let Some(ref task) = unfinished {
            let prompt = task.checkpoint["prompt"].as_str().unwrap_or_default();
            core.begin_turn(prompt)?;
            for pending in pending_approvals {
                core.emit_root(EventKind::PermissionRequested {
                    request_id: pending.tool_call_id,
                    tool: pending.tool_name,
                    input: pending.args_json,
                    summary: pending.evaluation.reason,
                });
            }
        }

        execution
            .harness
            .attach_worker(&conversation, brain.clone(), Arc::new(observer))
            .await
            .map_err(failed)?;

        let cancel = CancellationToken::new();
        let driver = Self {
            execution,
            conversation,
            brain,
            core,
            active: Default::default(),
            _cancel_guard: cancel.clone().drop_guard(),
            cancel,
        };
        if let Some(task) = unfinished {
            driver.follow(task)?;
        }
        Ok(CoreSession::new(driver.core.clone(), driver, caps))
    }

    fn follow(&self, task: Task) -> Result<()> {
        let shared = self.execution.clone();
        let core = self.core.clone();
        let active = self.active.clone();
        let model = self.brain.model.clone();
        let cancel = self.cancel.child_token();
        *active.lock() = Some(task.id.clone());
        let tasks = self.core.tasks().clone();
        tasks.spawn_named("agent.worker.follow", async move {
            let result = shared.scheduler.wait_until_done(&task.id, &cancel).await;
            {
                let mut guard = active.lock();
                if guard.as_deref() != Some(&task.id) {
                    return;
                }
                *guard = None;
            }
            let result = match result {
                Ok(done) => done,
                Err(StoreError::Closed) => return,
                Err(e) => {
                    let code = matches!(e, StoreError::MissingApiKey).then_some(vibevalley_oar::ErrorCode::MissingApiKey);
                    core.emit_root(EventKind::Error { message: e.to_string(), code });
                    core.emit_root(EventKind::TurnFinished {
                        reason: StopReason::Error,
                        usage: Usage::default(),
                    });
                    return;
                }
            };
            if result.terminal_reason == "completed" {
                let usage: crate::ai::types::Usage = serde_json::from_value(result.result["usage"].clone()).unwrap_or_default();
                let reason = if result.result["maxIterationsReached"] == true {
                    let verdict = &result.result["rubricVerdict"];
                    let unmet = verdict["unmetItems"]
                        .as_array()
                        .into_iter()
                        .flatten()
                        .filter_map(Value::as_str)
                        .collect::<Vec<_>>()
                        .join(", ");
                    core.emit_root(EventKind::Error {
                        message: format!(
                            "{}{}{}",
                            verdict["summary"].as_str().unwrap_or_default(),
                            if unmet.is_empty() { "" } else { ": " },
                            unmet
                        ),
                        code: None,
                    });
                    StopReason::MaxTurns
                } else {
                    StopReason::Completed
                };
                core.emit_root(EventKind::TurnFinished {
                    reason,
                    usage: Usage {
                        input_tokens: Some(usage.input),
                        output_tokens: Some(usage.output),
                        cost_usd: model_price(&model).map(|p| charge_usd(p, usage)),
                        ..Default::default()
                    },
                });
            } else {
                if !result.error_text.is_empty() {
                    core.emit_root(EventKind::Error {
                        message: result.error_text.clone(),
                        code: None,
                    });
                }
                if let Some(sub) = task.checkpoint["submission"].as_str().map(str::to_owned) {
                    let store = shared.store().clone();
                    let terminal_reason = result.terminal_reason.clone();
                    let error_text = result.error_text.clone();
                    let _ = store
                        .write_async(move |tx| {
                            Box::pin(async move {
                                tx.settle_async(
                                    &sub,
                                    SubmissionStatus::Unanswered,
                                    &serde_json::json!({ "reason": terminal_reason, "error": error_text }),
                                )
                                .await
                            })
                        })
                        .await;
                }
                core.emit_root(EventKind::TurnFinished {
                    reason: if result.terminal_reason == "aborted" {
                        StopReason::Aborted
                    } else {
                        StopReason::Error
                    },
                    usage: Usage::default(),
                });
            }
        });
        Ok(())
    }
}

impl Driver for WorkerDriver {
    fn start_turn(&self, content: Vec<ContentBlock>) -> BoxFuture<'_, Result<()>> {
        Box::pin(async move {
            let prompt = render_text(&content);
            let span = self.core.span_id();
            let key = if span.starts_with("work:") { span } else { uuid::Uuid::now_v7().to_string() };
            let (_, task, _) = self
                .execution
                .harness
                .submit(Request {
                    conversation: &self.conversation,
                    provider: &self.brain.model,
                    request_id: &key,
                    prompt: &prompt,
                    source: "agent",
                    system: &self.brain.system,
                    when_busy: WhenBusy::Reject,
                    ..Default::default()
                })
                .await
                .map_err(failed)?;
            self.follow(task)
        })
    }

    fn steer(&self, content: Vec<ContentBlock>) -> BoxFuture<'_, Result<()>> {
        Box::pin(async move {
            let prompt = render_text(&content);
            let key = uuid::Uuid::now_v7().to_string();
            let conv = self.conversation.clone();
            self.execution
                .store()
                .write_async(move |tx| Box::pin(async move { submit_steer(tx, &conv, &key, &prompt).await }))
                .await
                .map_err(failed)?;
            Ok(())
        })
    }

    fn abort(&self) -> BoxFuture<'_, Result<()>> {
        Box::pin(async move {
            let active_id = self.active.lock().clone();
            if let Some(id) = active_id {
                self.execution.scheduler.abort(&id).await.map_err(failed)?;
            }
            Ok(())
        })
    }

    fn compact(&self) -> BoxFuture<'_, Result<()>> {
        Box::pin(async move {
            self.execution
                .harness
                .engine()
                .compact_manual(&self.conversation, &self.brain.model)
                .await
                .map(|_| ())
                .map_err(|e| match e {
                    StoreError::Invalid(msg) => AgentError::Rejected(format!("busy: {msg}")),
                    other => failed(other),
                })
        })
    }

    fn respond_permission<'a>(&'a self, id: &'a str, decision: &'a PermissionDecision) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            let conv = self.conversation.clone();
            let id_owned = id.to_owned();
            let task = self
                .execution
                .store()
                .read_async(move |tx| {
                    Box::pin(async move {
                        let gov = read_doc_opt::<GovernanceDoc>(tx, CONVERSATION_SCOPE, &conv).await?;
                        Ok(gov.and_then(|g| g.pending_permissions.into_values().find(|p| p.tool_call_id == id_owned).map(|p| p.task_id)))
                    })
                })
                .await
                .map_err(failed)?
                .or_else(|| self.active.lock().clone())
                .ok_or_else(|| AgentError::Rejected(format!("unknown_request: {id}")))?;
            let (approved, reason) = match decision {
                PermissionDecision::AllowOnce | PermissionDecision::AllowAlways => (true, String::new()),
                PermissionDecision::Deny { message } => (false, message.clone().unwrap_or_default()),
            };
            resolve(
                self.execution.store(),
                &self.execution.scheduler,
                &self.conversation,
                &task,
                Decision {
                    tool_call_id: id.into(),
                    approved,
                    reason,
                },
            )
            .await
            .map_err(failed)
        })
    }

    fn dispose(&self) -> BoxFuture<'_, ()> {
        Box::pin(async move {
            let _ = self.abort().await;
            self.cancel.cancel();
            self.execution.workers().detach(&self.conversation);
        })
    }

    fn signal_dispose(&self) {
        self.cancel.cancel();
        self.execution.workers().detach(&self.conversation);
        if let Some(id) = self.active.lock().clone() {
            let scheduler = self.execution.scheduler.clone();
            self.core.tasks().spawn_named("agent.worker.abort", async move {
                let _ = scheduler.abort(&id).await;
            });
        }
    }
}

fn permission_mode_str(mode: PermissionMode) -> &'static str {
    match mode {
        PermissionMode::Ask => "ask",
        PermissionMode::AcceptEdits => "accept_edits",
        PermissionMode::Bypass => "bypass",
        PermissionMode::Plan => "plan",
    }
}

fn map_subagent_status(status: &str) -> SubagentStatus {
    match status {
        "pending_init" => SubagentStatus::PendingInit,
        "running" => SubagentStatus::Running,
        "interrupted" => SubagentStatus::Interrupted,
        "completed" => SubagentStatus::Completed,
        "errored" => SubagentStatus::Errored,
        "shutdown" => SubagentStatus::Shutdown,
        _ => SubagentStatus::NotFound,
    }
}

fn failed(e: StoreError) -> AgentError {
    AgentError::Io(e.to_string())
}
