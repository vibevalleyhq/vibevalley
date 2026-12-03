//! Server-side host adapter wiring [`vibevalley_agent::voice::VoiceAgent`] and
//! [`vibevalley_agent::orchestrator::LoopDispatcher`] to VibeValley's [`Orchestrator`],
//! `Runtime` (`SessionEngine`), and `Board`.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use serde::Deserialize;
use serde_json::json;
use tokio::sync::mpsc;
use vibevalley_agent::orchestrator::{LoopDispatcher, TextLoop, TextLoopDispatchResult, TurnEnvelope};
use vibevalley_agent::voice::{
    DispatchedJob, VoiceAgent, VoiceAgentConfig, VoiceBackgroundEvent, VoiceToolHost, VoiceToolInvocation, VoiceToolResult, VoiceToolSpec,
};
use vibevalley_kit::sync::{CancellationToken, Mutex};
use vibevalley_oar::BoxFuture;

use super::state::Orchestrator;
use super::types::Input;

const VOICE_BRIEF_WAIT: Duration = Duration::from_secs(60);

/// Fast tool name: returns a compact JSON snapshot of active sessions and repo health.
pub const TOOL_GET_WORKSPACE_STATUS: &str = "get_workspace_status";
/// Async dispatch tool name: delegates a question or multi-step task to the durable orchestrator.
pub const TOOL_ASK_ORCHESTRATOR: &str = "ask_orchestrator";

/// Adapts [`Orchestrator`] to [`vibevalley_agent::orchestrator::TextLoop`].
pub struct OrchestratorTextLoop {
    orchestrator: Arc<Orchestrator>,
}

impl OrchestratorTextLoop {
    pub fn new(orchestrator: Arc<Orchestrator>) -> Self {
        Self { orchestrator }
    }
}

impl TextLoop for OrchestratorTextLoop {
    fn enqueue<'a>(&'a self, envelope: TurnEnvelope) -> BoxFuture<'a, TextLoopDispatchResult> {
        Box::pin(async move {
            let accepted = self
                .orchestrator
                .hear(Input {
                    agent: envelope.agent,
                    channel: envelope.channel,
                    source: envelope.source,
                    line: envelope.line,
                    user: envelope.from_user,
                    picked: None,
                    messages: envelope.messages,
                    port: envelope.port,
                    cron_id: None,
                })
                .await;
            if accepted {
                TextLoopDispatchResult::Accepted
            } else {
                TextLoopDispatchResult::Rejected
            }
        })
    }

    fn stop<'a>(&'a self, agent_id: Option<&'a str>) -> BoxFuture<'a, ()> {
        Box::pin(async move {
            self.orchestrator.stop(agent_id).await;
        })
    }
}

struct ActiveVoiceJob {
    cancel: CancellationToken,
}

struct JobGuard {
    jobs: Arc<Mutex<HashMap<String, ActiveVoiceJob>>>,
    job_id: String,
}

impl Drop for JobGuard {
    fn drop(&mut self) {
        self.jobs.lock().remove(&self.job_id);
    }
}

#[derive(Deserialize)]
struct AskOrchestratorArgs {
    question: String,
}

/// Server-side [`VoiceToolHost`] connecting [`VoiceAgent`] to [`Orchestrator`], `Board`, and `Runtime`.
pub struct VoiceAgentHost {
    orchestrator: Arc<Orchestrator>,
    jobs: Arc<Mutex<HashMap<String, ActiveVoiceJob>>>,
}

impl VoiceAgentHost {
    pub fn new(orchestrator: Arc<Orchestrator>) -> Self {
        Self {
            orchestrator,
            jobs: Arc::new(Mutex::new(HashMap::new())),
        }
    }

    /// Number of currently tracked background voice jobs.
    pub fn active_job_count(&self) -> usize {
        self.jobs.lock().len()
    }
}

impl VoiceToolHost for VoiceAgentHost {
    fn tools(&self) -> Vec<VoiceToolSpec> {
        vec![
            VoiceToolSpec::fast(
                TOOL_GET_WORKSPACE_STATUS,
                "Read current active sessions and repository health status without stalling the call.",
                json!({
                    "type": "object",
                    "properties": {}
                }),
            ),
            VoiceToolSpec::async_dispatch(
                TOOL_ASK_ORCHESTRATOR,
                "Delegate a question, board action, or coding task to the background orchestrator.",
                json!({
                    "type": "object",
                    "properties": {
                        "question": {
                            "type": "string",
                            "description": "What to ask or instruct the orchestrator to do."
                        }
                    },
                    "required": ["question"]
                }),
            ),
        ]
    }

    fn execute_fast<'a>(&'a self, call: &'a VoiceToolInvocation) -> BoxFuture<'a, VoiceToolResult> {
        Box::pin(async move {
            match call.name.as_str() {
                TOOL_GET_WORKSPACE_STATUS => {
                    let roster = self.orchestrator.tool.roster().await;
                    let sessions: Vec<_> = roster
                        .iter()
                        .map(|h| {
                            json!({
                                "id": h.id,
                                "channel": h.channel_id(),
                            })
                        })
                        .collect();
                    let healths = self
                        .orchestrator
                        .issue
                        .repo_health_list(self.orchestrator.ctx.now())
                        .await
                        .unwrap_or_default();
                    let repos: Vec<_> = healths
                        .into_iter()
                        .map(|h| {
                            json!({
                                "repo": h.repo,
                                "status": h.status,
                            })
                        })
                        .collect();
                    VoiceToolResult::ok(
                        json!({
                            "active_sessions": sessions.len(),
                            "sessions": sessions,
                            "repos": repos,
                        })
                        .to_string(),
                    )
                }
                other => VoiceToolResult::err(format!("unsupported fast voice tool: {other}")),
            }
        })
    }

    fn dispatch_async<'a>(
        &'a self,
        call: VoiceToolInvocation,
        events: mpsc::Sender<VoiceBackgroundEvent>,
    ) -> BoxFuture<'a, Result<DispatchedJob, String>> {
        Box::pin(async move {
            if call.name != TOOL_ASK_ORCHESTRATOR {
                return Err(format!("unsupported async voice tool: {}", call.name));
            }
            let args: AskOrchestratorArgs = call
                .parse_arguments()
                .map_err(|e| format!("invalid `{TOOL_ASK_ORCHESTRATOR}` arguments: {e}"))?;
            let question = args.question.trim().to_string();
            if question.is_empty() {
                return Err("question must be non-empty".into());
            }

            let job_id = format!("voice-job-{}", uuid::Uuid::now_v7());
            let cancel = CancellationToken::new();
            self.jobs.lock().insert(
                job_id.clone(),
                ActiveVoiceJob {
                    cancel: cancel.clone(),
                },
            );

            let orchestrator = self.orchestrator.clone();
            let jobs_bg = self.jobs.clone();
            let job_id_bg = job_id.clone();
            let cancel_bg = cancel.clone();
            let summary = vibevalley_core::text::clip(&question, 120);
            let summary_bg = summary.clone();
            let tool_name = call.name;

            self.orchestrator.ctx.spawn("orchestrator.voice_job", async move {
                let _guard = JobGuard {
                    jobs: jobs_bg,
                    job_id: job_id_bg.clone(),
                };
                let _ = events
                    .send(VoiceBackgroundEvent::WorkerStarted {
                        job_id: job_id_bg.clone(),
                        tool_name,
                        summary: summary_bg.clone(),
                    })
                    .await;

                let answer = tokio::select! {
                    biased;
                    _ = cancel_bg.cancelled() => return,
                    res = orchestrator.brief_wait(question, VOICE_BRIEF_WAIT) => res,
                };

                if cancel_bg.is_cancelled() {
                    return;
                }

                match answer {
                    Some(text) if !text.trim().is_empty() => {
                        let _ = events
                            .send(VoiceBackgroundEvent::WorkerCompleted {
                                job_id: job_id_bg,
                                summary: summary_bg,
                                output: Some(text),
                            })
                            .await;
                    }
                    Some(_) => {
                        let _ = events
                            .send(VoiceBackgroundEvent::WorkerCompleted {
                                job_id: job_id_bg,
                                summary: summary_bg,
                                output: None,
                            })
                            .await;
                    }
                    None => {
                        let _ = events
                            .send(VoiceBackgroundEvent::WorkerFailed {
                                job_id: job_id_bg,
                                error: "orchestrator did not return a reply in time".into(),
                            })
                            .await;
                    }
                }
            });

            Ok(DispatchedJob {
                job_id,
                summary,
                cancel,
            })
        })
    }

    fn steer_job<'a>(&'a self, job_id: &'a str, instruction: &'a str) -> BoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            let exists = self.jobs.lock().contains_key(job_id);
            if !exists {
                return Err(format!("unknown voice job `{job_id}`"));
            }
            let prompt = format!("[steer {job_id}] {}", instruction.trim());
            if self.orchestrator.brief(prompt).await.is_none() {
                return Err("orchestrator is unavailable to accept steering instruction".into());
            }
            Ok(())
        })
    }

    fn cancel_job<'a>(&'a self, job_id: &'a str, _reason: Option<&'a str>) -> BoxFuture<'a, Result<(), String>> {
        Box::pin(async move {
            let job = self.jobs.lock().remove(job_id);
            if let Some(job) = job {
                job.cancel.cancel();
                self.orchestrator.stop(None).await;
                Ok(())
            } else {
                Err(format!("unknown voice job `{job_id}`"))
            }
        })
    }
}

impl Orchestrator {
    /// Builds a [`LoopDispatcher`] wrapping this orchestrator's durable text loop.
    pub fn loop_dispatcher(self: &Arc<Self>) -> LoopDispatcher {
        LoopDispatcher::new(Arc::new(OrchestratorTextLoop::new(self.clone())))
    }

    /// Creates a [`VoiceAgentHost`] wired to this orchestrator, `Board`, and `Runtime`.
    pub fn voice_agent_host(self: &Arc<Self>) -> Arc<VoiceAgentHost> {
        Arc::new(VoiceAgentHost::new(self.clone()))
    }

    /// Factory constructing a [`VoiceAgent`] connected to this orchestrator's [`VoiceAgentHost`].
    pub fn build_voice_agent(self: &Arc<Self>, config: VoiceAgentConfig) -> VoiceAgent {
        VoiceAgent::new(config, self.voice_agent_host())
    }
}
