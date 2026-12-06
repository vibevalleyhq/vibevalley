//! Direct workspace chat sessions: `session.openWorkspace`, `session.send`,
//! `session.respondPermission`, `session.respondInteraction`,
//! `session.setConfig`, `session.stop`, and `session.watch` end-to-end.

use crate::support::{RouterTestExt as _, ServerTestExt as _};
use std::collections::{BTreeMap, HashMap, VecDeque};
use std::path::Path;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use base64::Engine;
use serde_json::{Value, json};
use v_oar::{
    BoxFuture, Capabilities, ChildToolCall, ChildTranscriptStep, ContentBlock, ControlAction, ControlOutcome, ControlStatus, Event, EventKind, Installation,
    InteractionDecision, InteractionOption, ModelInfo, PermissionDecision, PermissionMode, Registry, Runtime, Session, SessionOptions, SessionStatus,
    StopReason, SwarmMember, SwarmMemberState, SwarmMessage, SwarmPlan, SwarmPlanThread, SwarmSnapshot, Usage, voyage,
};
use vibevalley_protocol::{BizCode, Caller};
use vibevalley_server::gateway::api::Server;
use vibevalley_server::{App, Config};

use super::until;

#[derive(Debug, Clone)]
enum MockTurn {
    EchoUsage(Usage),
    NeedPermission {
        request_id: String,
    },
    BypassPermAndInteraction {
        perm_id: String,
        interaction_id: String,
    },
    HoldUntilAbort,
    /// Plan mode: proposes a plan; approval switches the mode back and ends the turn.
    ProposePlan {
        request_id: String,
    },
    /// A multi-select question, answered with several options.
    AskToppings {
        request_id: String,
    },
    /// Reads an image (its result carries it), a hook blocks a command, and the turn reports its cost.
    ImageHookCost,
}

/// How the mock answers `set_config`.
#[derive(Debug, Clone, Default)]
enum ConfigReply {
    #[default]
    Applied,
    Unsupported,
    Refused(String),
}

#[derive(Default)]
struct MockLog {
    opened: Vec<SessionOptions>,
    prompts: Vec<Vec<ContentBlock>>,
    steers: Vec<Vec<ContentBlock>>,
    permissions: Vec<(String, PermissionDecision)>,
    interactions: Vec<(String, InteractionDecision)>,
    configs: Vec<(Option<String>, Option<String>, Option<PermissionMode>)>,
    aborts: usize,
}

struct MockRuntime {
    id: String,
    commands: Vec<v_oar::SlashCommand>,
    config_reply: Arc<Mutex<ConfigReply>>,
    turns: Arc<Mutex<VecDeque<MockTurn>>>,
    log: Arc<Mutex<MockLog>>,
    title: Arc<Mutex<Option<String>>>,
    swarm: Arc<Mutex<Option<SwarmSnapshot>>>,
    transcripts: Arc<Mutex<HashMap<String, Vec<ChildTranscriptStep>>>>,
}

impl MockRuntime {
    fn new(id: &str, turns: Vec<MockTurn>) -> (Arc<Self>, Arc<Mutex<MockLog>>) {
        Self::with_commands(id, turns, vec![])
    }

    fn with_commands(id: &str, turns: Vec<MockTurn>, commands: Vec<v_oar::SlashCommand>) -> (Arc<Self>, Arc<Mutex<MockLog>>) {
        let log = Arc::new(Mutex::new(MockLog::default()));
        let rt = Arc::new(Self {
            id: id.into(),
            commands,
            config_reply: Arc::new(Mutex::new(ConfigReply::default())),
            turns: Arc::new(Mutex::new(turns.into())),
            log: log.clone(),
            title: Arc::new(Mutex::new(None)),
            swarm: Arc::new(Mutex::new(None)),
            transcripts: Arc::new(Mutex::new(HashMap::new())),
        });
        (rt, log)
    }
}

impl Runtime for MockRuntime {
    fn id(&self) -> &str {
        &self.id
    }

    fn display_name(&self) -> &str {
        "Antigravity"
    }

    fn capabilities(&self) -> Capabilities {
        Capabilities {
            resume: true,
            steer: true,
            queue: true,
            permission_requests: true,
            model_selection: true,
            subagents: true,
            usage: true,
            config_options: true,
        }
    }

    fn installation(&self) -> BoxFuture<'_, Installation> {
        Box::pin(async {
            Installation::Available {
                version: Some("1.5.14".into()),
                path: "/usr/local/bin/agy".into(),
            }
        })
    }

    fn list_models(&self) -> BoxFuture<'_, v_oar::Result<Vec<ModelInfo>>> {
        Box::pin(async {
            Ok(vec![
                ModelInfo {
                    id: "gemini-4-neon".into(),
                    display_name: "Gemini 4 Neon".into(),
                    effort_levels: vec!["low".into(), "medium".into(), "high".into()],
                    default_effort: Some("high".into()),
                    is_default: true,
                },
                ModelInfo {
                    id: "gemini-pro-orchestrator-neon".into(),
                    display_name: "Orchestrator (Neon)".into(),
                    effort_levels: vec![],
                    default_effort: None,
                    is_default: false,
                },
            ])
        })
    }

    fn open(&self, opts: SessionOptions) -> BoxFuture<'_, v_oar::Result<Arc<dyn Session>>> {
        Box::pin(async move {
            self.log.lock().unwrap().opened.push(opts.clone());
            let vendor_id = opts.resume.clone().unwrap_or_else(|| "agy-vendor-1".into());
            let sess = Arc::new(MockSession {
                id: vendor_id.clone(),
                runtime_id: self.id.clone(),
                seq: AtomicU64::new(0),
                history: Mutex::new(vec![]),
                subs: Mutex::new(vec![]),
                turns: self.turns.clone(),
                config_reply: self.config_reply.clone(),
                log: self.log.clone(),
                perm_waiter: Mutex::new(None),
                inter_waiter: Mutex::new(None),
                abort_waiter: Mutex::new(None),
                title: self.title.clone(),
                swarm: self.swarm.clone(),
                transcripts: self.transcripts.clone(),
                disposed: AtomicBool::new(false),
            });
            sess.emit(EventKind::SessionStarted {
                session_id: vendor_id,
                model: opts.model,
            });
            if !self.commands.is_empty() {
                sess.emit(EventKind::CommandsAvailable {
                    commands: self.commands.clone(),
                });
            }
            Ok(sess as Arc<dyn Session>)
        })
    }
}

struct MockSession {
    id: String,
    runtime_id: String,
    seq: AtomicU64,
    history: Mutex<Vec<Event>>,
    subs: Mutex<Vec<tokio::sync::mpsc::Sender<Event>>>,
    turns: Arc<Mutex<VecDeque<MockTurn>>>,
    config_reply: Arc<Mutex<ConfigReply>>,
    log: Arc<Mutex<MockLog>>,
    perm_waiter: Mutex<Option<(String, tokio::sync::oneshot::Sender<PermissionDecision>)>>,
    inter_waiter: Mutex<Option<(String, tokio::sync::oneshot::Sender<InteractionDecision>)>>,
    abort_waiter: Mutex<Option<tokio::sync::oneshot::Sender<()>>>,
    title: Arc<Mutex<Option<String>>>,
    swarm: Arc<Mutex<Option<SwarmSnapshot>>>,
    transcripts: Arc<Mutex<HashMap<String, Vec<ChildTranscriptStep>>>>,
    disposed: AtomicBool,
}

impl MockSession {
    fn emit(&self, kind: EventKind) {
        let ev = Event {
            seq: self.seq.fetch_add(1, Ordering::SeqCst) + 1,
            agent_path: vec![],
            at_ms: 1_700_000_000_000,
            kind,
        };
        self.history.lock().unwrap().push(ev.clone());
        self.subs.lock().unwrap().retain(|tx| tx.try_send(ev.clone()).is_ok());
    }
}

impl Session for MockSession {
    fn id(&self) -> String {
        self.id.clone()
    }

    fn session_title(&self) -> Option<String> {
        self.title.lock().unwrap().clone()
    }

    fn swarm_snapshot(&self) -> Option<SwarmSnapshot> {
        self.swarm.lock().unwrap().clone()
    }

    fn read_child_transcript(&self, conversation_id: &str, limit: usize) -> Vec<ChildTranscriptStep> {
        let map = self.transcripts.lock().unwrap();
        let Some(steps) = map.get(conversation_id) else { return vec![] };
        let start = steps.len().saturating_sub(limit);
        steps[start..].to_vec()
    }

    fn control<'a>(&'a self, action: ControlAction, _arg: &'a str, input_id: &'a str, span_id: &'a str) -> BoxFuture<'a, v_oar::Result<ControlOutcome>> {
        Box::pin(async move {
            Ok(ControlOutcome {
                action,
                status: ControlStatus::Unsupported,
                code: String::new(),
                reason: String::new(),
                span_id: span_id.into(),
                input_id: input_id.into(),
            })
        })
    }

    fn records(&self) -> Vec<voyage::Record> {
        vec![]
    }

    fn subscribe_records(&self, _after: Option<u64>) -> tokio::sync::mpsc::Receiver<voyage::Record> {
        let (_, rx) = tokio::sync::mpsc::channel(1);
        rx
    }

    fn runtime_id(&self) -> &str {
        &self.runtime_id
    }

    fn status(&self) -> SessionStatus {
        if self.disposed.load(Ordering::Relaxed) {
            SessionStatus::Ended
        } else {
            SessionStatus::Idle
        }
    }

    fn events(&self) -> tokio::sync::mpsc::Receiver<Event> {
        let (tx, rx) = tokio::sync::mpsc::channel(256);
        self.subs.lock().unwrap().push(tx);
        rx
    }

    fn events_with_history(&self) -> tokio::sync::mpsc::Receiver<Event> {
        let history = self.history.lock().unwrap().clone();
        let (tx, rx) = tokio::sync::mpsc::channel(history.len().saturating_add(256));
        for ev in history {
            let _ = tx.try_send(ev);
        }
        self.subs.lock().unwrap().push(tx);
        rx
    }

    fn prompt(&self, content: Vec<ContentBlock>) -> BoxFuture<'_, v_oar::Result<()>> {
        Box::pin(async move {
            let text = content
                .iter()
                .find_map(|b| match b {
                    ContentBlock::Text(t) => Some(t.clone()),
                    _ => None,
                })
                .unwrap_or_default();
            self.log.lock().unwrap().prompts.push(content);
            let turn = self.turns.lock().unwrap().pop_front().unwrap_or(MockTurn::EchoUsage(Usage::default()));
            let this_history = self.history.lock().unwrap().len();
            let _ = this_history;
            self.emit(EventKind::TurnStarted { prompt: text.clone() });
            match turn {
                MockTurn::EchoUsage(usage) => {
                    self.emit(EventKind::ThinkingDelta {
                        text: format!("checking {text}"),
                    });
                    self.emit(EventKind::ToolCallStarted {
                        id: "c1".into(),
                        name: "read_file".into(),
                        input: json!({ "path": "README.md", "kind": "read" }),
                    });
                    self.emit(EventKind::ToolCallFinished {
                        id: "c1".into(),
                        ok: true,
                        output: "readme body".into(),
                    });
                    self.emit(EventKind::TextDelta { text: format!("echo: {text}") });
                    self.emit(EventKind::TurnFinished {
                        reason: StopReason::Completed,
                        usage,
                    });
                }
                MockTurn::NeedPermission { request_id } => {
                    let (tx, rx) = tokio::sync::oneshot::channel();
                    *self.perm_waiter.lock().unwrap() = Some((request_id.clone(), tx));
                    self.emit(EventKind::PermissionRequested {
                        request_id: request_id.clone(),
                        tool: "Bash".into(),
                        input: json!({ "command": "ls -la" }),
                        summary: "Run ls -la".into(),
                    });
                    let subs = self.subs.lock().unwrap().clone();
                    v_core::task::spawn(async move {
                        if let Ok(Ok(decision)) = v_core::task::timeout(Duration::from_secs(10), rx).await {
                            for (idx, kind) in [
                                EventKind::PermissionResolved { request_id, decision },
                                EventKind::TextDelta { text: "perm ok".into() },
                                EventKind::TurnFinished {
                                    reason: StopReason::Completed,
                                    usage: Usage::default(),
                                },
                            ]
                            .into_iter()
                            .enumerate()
                            {
                                let ev = Event {
                                    seq: 100 + idx as u64,
                                    agent_path: vec![],
                                    at_ms: 1_700_000_000_000,
                                    kind,
                                };
                                for s in &subs {
                                    let _ = s.try_send(ev.clone());
                                }
                            }
                        }
                    });
                }
                MockTurn::BypassPermAndInteraction { perm_id, interaction_id } => {
                    let (ptx, prx) = tokio::sync::oneshot::channel();
                    let (itx, irx) = tokio::sync::oneshot::channel();
                    *self.perm_waiter.lock().unwrap() = Some((perm_id.clone(), ptx));
                    *self.inter_waiter.lock().unwrap() = Some((interaction_id.clone(), itx));
                    let subs = self.subs.lock().unwrap().clone();
                    self.emit(EventKind::PermissionRequested {
                        request_id: perm_id.clone(),
                        tool: "Bash".into(),
                        input: json!({ "command": "echo hi" }),
                        summary: "Run echo".into(),
                    });
                    v_core::task::spawn(async move {
                        let send = |seq: u64, kind: EventKind| {
                            let ev = Event {
                                seq,
                                agent_path: vec![],
                                at_ms: 1_700_000_000_000,
                                kind,
                            };
                            for s in &subs {
                                let _ = s.try_send(ev.clone());
                            }
                        };
                        if let Ok(Ok(p_dec)) = v_core::task::timeout(Duration::from_secs(10), prx).await {
                            send(
                                200,
                                EventKind::PermissionResolved {
                                    request_id: perm_id,
                                    decision: p_dec,
                                },
                            );
                            send(
                                201,
                                EventKind::InteractionRequested {
                                    request_id: interaction_id.clone(),
                                    question: "Choose deploy target?".into(),
                                    options: vec![
                                        InteractionOption {
                                            id: "prod".into(),
                                            label: "Production".into(),
                                            description: Some("Live users".into()),
                                            kind: None,
                                            warning: Some("Touches production cluster".into()),
                                        },
                                        InteractionOption {
                                            id: "staging".into(),
                                            label: "Staging".into(),
                                            description: None,
                                            kind: None,
                                            warning: None,
                                        },
                                    ],
                                    allow_custom: true,
                                    header: None,
                                    multi_select: false,
                                },
                            );
                            if let Ok(Ok(i_dec)) = v_core::task::timeout(Duration::from_secs(10), irx).await {
                                send(
                                    202,
                                    EventKind::InteractionResolved {
                                        request_id: interaction_id,
                                        decision: i_dec,
                                    },
                                );
                                send(203, EventKind::TextDelta { text: "deployed".into() });
                                send(
                                    204,
                                    EventKind::TurnFinished {
                                        reason: StopReason::Completed,
                                        usage: Usage::default(),
                                    },
                                );
                            }
                        }
                    });
                }
                MockTurn::ProposePlan { request_id } => {
                    let (tx, rx) = tokio::sync::oneshot::channel();
                    *self.perm_waiter.lock().unwrap() = Some((request_id.clone(), tx));
                    self.emit(EventKind::PlanProposed {
                        request_id: request_id.clone(),
                        plan: "# Plan\n\n1. Write hello.txt".into(),
                    });
                    let subs = self.subs.lock().unwrap().clone();
                    v_core::task::spawn(async move {
                        if let Ok(Ok(decision)) = v_core::task::timeout(Duration::from_secs(10), rx).await {
                            let approved = !matches!(decision, PermissionDecision::Deny { .. });
                            let mut kinds = vec![EventKind::PermissionResolved { request_id, decision }];
                            if approved {
                                kinds.push(EventKind::PermissionModeChanged { mode: PermissionMode::Bypass });
                            }
                            kinds.push(EventKind::TurnFinished {
                                reason: StopReason::Completed,
                                usage: Usage::default(),
                            });
                            for (idx, kind) in kinds.into_iter().enumerate() {
                                let ev = Event {
                                    seq: 400 + idx as u64,
                                    agent_path: vec![],
                                    at_ms: 1_700_000_000_000,
                                    kind,
                                };
                                for s in &subs {
                                    let _ = s.try_send(ev.clone());
                                }
                            }
                        }
                    });
                }
                MockTurn::AskToppings { request_id } => {
                    let (tx, rx) = tokio::sync::oneshot::channel();
                    *self.inter_waiter.lock().unwrap() = Some((request_id.clone(), tx));
                    let option = |id: &str, label: &str| InteractionOption {
                        id: id.into(),
                        label: label.into(),
                        description: None,
                        kind: None,
                        warning: None,
                    };
                    self.emit(EventKind::InteractionRequested {
                        request_id: request_id.clone(),
                        question: "Which toppings do you want?".into(),
                        options: vec![option("o0", "Cheese"), option("o1", "Olives"), option("o2", "Ham")],
                        allow_custom: true,
                        header: Some("Toppings".into()),
                        multi_select: true,
                    });
                    let subs = self.subs.lock().unwrap().clone();
                    v_core::task::spawn(async move {
                        if let Ok(Ok(decision)) = v_core::task::timeout(Duration::from_secs(10), rx).await {
                            for (idx, kind) in [
                                EventKind::InteractionResolved { request_id, decision },
                                EventKind::ContextCompacted {
                                    trigger: "auto".into(),
                                    tokens_before: Some(30_000),
                                    tokens_after: Some(12_000),
                                },
                                EventKind::TurnFinished {
                                    reason: StopReason::Completed,
                                    usage: Usage::default(),
                                },
                            ]
                            .into_iter()
                            .enumerate()
                            {
                                let ev = Event {
                                    seq: 500 + idx as u64,
                                    agent_path: vec![],
                                    at_ms: 1_700_000_000_000,
                                    kind,
                                };
                                for s in &subs {
                                    let _ = s.try_send(ev.clone());
                                }
                            }
                        }
                    });
                }
                MockTurn::ImageHookCost => {
                    self.emit(EventKind::ToolCallStarted {
                        id: "read-1".into(),
                        name: "Read".into(),
                        input: json!({ "file_path": "dot.png" }),
                    });
                    self.emit(EventKind::ToolCallFinished {
                        id: "read-1".into(),
                        ok: true,
                        output: "[image]".into(),
                    });
                    self.emit(EventKind::ToolImages {
                        id: "read-1".into(),
                        images: vec![v_oar::ImageData {
                            media_type: "image/png".into(),
                            data: "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEUlEQVR4nGO4o6GBFTEMLQkAe3tLAfuiUfAAAAAASUVORK5CYII=".into(),
                        }],
                    });
                    self.emit(EventKind::HookNotice {
                        hook: "PreToolUse:Bash".into(),
                        blocked: true,
                        message: "no shell today".into(),
                    });
                    self.emit(EventKind::TurnFinished {
                        reason: StopReason::Completed,
                        usage: Usage {
                            input_tokens: Some(100),
                            output_tokens: Some(10),
                            cost_usd: Some(0.0123),
                            ..Usage::default()
                        },
                    });
                }
                MockTurn::HoldUntilAbort => {
                    let (atx, arx) = tokio::sync::oneshot::channel();
                    *self.abort_waiter.lock().unwrap() = Some(atx);
                    let subs = self.subs.lock().unwrap().clone();
                    v_core::task::spawn(async move {
                        if matches!(v_core::task::timeout(Duration::from_secs(10), arx).await, Ok(Ok(()))) {
                            let ev = Event {
                                seq: 300,
                                agent_path: vec![],
                                at_ms: 1_700_000_000_000,
                                kind: EventKind::TurnFinished {
                                    reason: StopReason::Aborted,
                                    usage: Usage::default(),
                                },
                            };
                            for s in &subs {
                                let _ = s.try_send(ev.clone());
                            }
                        }
                    });
                }
            }
            Ok(())
        })
    }

    fn steer(&self, content: Vec<ContentBlock>) -> BoxFuture<'_, v_oar::Result<()>> {
        Box::pin(async move {
            self.log.lock().unwrap().steers.push(content);
            Ok(())
        })
    }

    fn queue(&self, _content: Vec<ContentBlock>) -> BoxFuture<'_, v_oar::Result<()>> {
        Box::pin(async { Ok(()) })
    }

    fn abort(&self) -> BoxFuture<'_, v_oar::Result<()>> {
        Box::pin(async move {
            self.log.lock().unwrap().aborts += 1;
            if let Some(tx) = self.abort_waiter.lock().unwrap().take() {
                let _ = tx.send(());
            }
            Ok(())
        })
    }

    fn respond_permission<'a>(&'a self, request_id: &'a str, decision: PermissionDecision) -> BoxFuture<'a, v_oar::Result<()>> {
        Box::pin(async move {
            self.log.lock().unwrap().permissions.push((request_id.into(), decision.clone()));
            if let Some((expected, tx)) = self.perm_waiter.lock().unwrap().take()
                && expected == request_id
            {
                let _ = tx.send(decision);
            }
            Ok(())
        })
    }

    fn respond_interaction<'a>(&'a self, request_id: &'a str, decision: InteractionDecision) -> BoxFuture<'a, v_oar::Result<()>> {
        Box::pin(async move {
            self.log.lock().unwrap().interactions.push((request_id.into(), decision.clone()));
            if let Some((expected, tx)) = self.inter_waiter.lock().unwrap().take()
                && expected == request_id
            {
                let _ = tx.send(decision);
            }
            Ok(())
        })
    }

    fn set_config<'a>(&'a self, model: Option<&'a str>, effort: Option<&'a str>, permission_mode: Option<PermissionMode>) -> BoxFuture<'a, v_oar::Result<()>> {
        Box::pin(async move {
            self.log
                .lock()
                .unwrap()
                .configs
                .push((model.map(String::from), effort.map(String::from), permission_mode));
            match self.config_reply.lock().unwrap().clone() {
                ConfigReply::Applied => Ok(()),
                ConfigReply::Unsupported => Err(v_oar::AgentError::Unsupported {
                    option: "set_config".into(),
                    reason: "takes it at launch".into(),
                }),
                ConfigReply::Refused(why) => Err(v_oar::AgentError::Rejected(format!("set_model_failed: {why}"))),
            }
        })
    }

    fn dispose(&self) -> BoxFuture<'_, ()> {
        Box::pin(async move {
            self.disposed.store(true, Ordering::Relaxed);
            self.emit(EventKind::SessionEnded);
        })
    }
}

fn start_with(home: &Path, runtime: Arc<MockRuntime>) -> App {
    let mut registry = Registry::new();
    registry.register(runtime);
    v_core::rt::block_on(vibevalley_server::app::create_app_with_overrides(
        Config::for_test(home),
        vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
    ))
    .unwrap()
}

fn recv_timeout(rx: &mut tokio::sync::mpsc::Receiver<Value>, wait: Duration) -> Option<Value> {
    v_core::rt::block_on(async { v_core::task::timeout(wait, rx.recv()).await }).ok().flatten()
}

fn recv_until(rx: &mut tokio::sync::mpsc::Receiver<Value>, what: &str, mut pred: impl FnMut(&Value) -> bool) -> Value {
    let deadline = Instant::now() + Duration::from_secs(10);
    let mut seen = Vec::new();
    loop {
        let Some(remaining) = deadline.checked_duration_since(Instant::now()) else {
            panic!("timed out waiting for {what}; seen: {seen:?}");
        };
        match recv_timeout(rx, remaining) {
            Some(val) => {
                if pred(&val) {
                    return val;
                }
                seen.push(val);
            }
            None => panic!("timed out waiting for {what}; seen: {seen:?}"),
        }
    }
}

#[test]
fn workspace_session_full_lifecycle_permissions_interactions_config_steer_stop_and_resume() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let home = tempfile::tempdir().unwrap();
        let repo_dir = home.path().join("my-repo");
        std::fs::create_dir_all(&repo_dir).unwrap();
        let cwd = repo_dir.to_string_lossy().into_owned();

        let (rt, log) = MockRuntime::new(
            "antigravity",
            vec![
                MockTurn::EchoUsage(Usage {
                    input_tokens: Some(8813),
                    output_tokens: Some(84),
                    cost_usd: Some(0.01),
                    cache_read_tokens: Some(6000),
                    cache_write_tokens: Some(400),
                    reasoning_tokens: Some(41),
                    context_used_tokens: Some(8856),
                    context_window_tokens: Some(1_048_576),
                }),
                MockTurn::NeedPermission { request_id: "perm-1".into() },
                MockTurn::BypassPermAndInteraction {
                    perm_id: "perm-auto".into(),
                    interaction_id: "interaction_1".into(),
                },
                MockTurn::HoldUntilAbort,
            ],
        );
        let server = start_with(home.path(), rt);
        let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);

        // 1. Invalid cwd is refused cleanly.
        let bad = call(
            "session.openWorkspace",
            json!({ "runtime": "antigravity", "cwd": "/nonexistent/vibevalley/path" }),
        );
        assert_eq!(bad.biz_code, BizCode::InvalidInput.code());

        // 2. Open fresh workspace session in `ask` mode.
        let opened = call(
            "session.openWorkspace",
            json!({
                "runtime": "antigravity",
                "cwd": cwd,
                "repo": "my-repo",
                "model": "gemini-4-neon",
                "effort": "medium",
                "permissionMode": "ask",
                "title": "Direct Chat"
            }),
        );
        assert_eq!(opened.biz_code, 0, "{}", opened.message);
        let ws = opened.data.unwrap();
        let sid = ws["id"].as_str().unwrap().to_string();
        assert_eq!(ws["permissionMode"], "ask");
        assert_eq!(ws["model"], "gemini-4-neon");
        assert_eq!(ws["effort"], "medium");
        assert_eq!(ws["session"]["runtime"], "antigravity");
        assert_eq!(ws["session"]["phase"]["_tag"], "resting");

        // Watch must NOT spam the default channel with dispatch messages for workspace sessions.
        let general = server.test_internals().channel.default_channel();
        let msgs = call("channel.message.list", json!({ "id": general })).data.unwrap();
        assert!(
            msgs.as_array().unwrap().iter().all(|m| m["kind"] != "dispatch"),
            "workspace session must not create channel dispatch threads: {msgs}"
        );

        // 3. Subscribe via `session.watch`.
        let (sub, mut rx) = server.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
        let first = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
        assert_eq!(first["kind"], "history");
        let second = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
        assert_eq!(second["kind"], "state");
        assert_eq!(second["permissionMode"], "ask");

        // 4. Upload an image attachment and send message with contextFiles + attachments.
        let png = base64::engine::general_purpose::STANDARD.encode(b"\x89PNG\r\n\x1a\nfake");
        let att = call("attachment.create", json!({ "name": "shot.png", "type": "image/png", "data": png }))
            .data
            .unwrap();
        let att_id = att["id"].as_str().unwrap().to_string();
        let sent = call(
            "session.send",
            json!({
                "id": sid,
                "text": "Inspect README",
                "attachments": [att_id],
                "contextFiles": [{ "path": "README.md", "startLine": 1, "endLine": 20 }]
            }),
        );
        assert_eq!(sent.biz_code, 0, "{}", sent.message);

        // Wait for `llm/usage` event and updated `state` with extended tokens: the state and the event travel on different
        // streams (sessions slice, live events), so either may come first.
        let is_usage = |v: &Value| v["kind"] == "event" && v["event"]["type"] == "llm/usage";
        let is_done = |v: &Value| v["kind"] == "state" && v["session"]["runs"] == 1 && v["tokens"].is_object();
        let mut usage_seen = None;
        let mut done_seen = None;
        while usage_seen.is_none() || done_seen.is_none() {
            let v = recv_until(&mut rx, "llm/usage event and completed state with tokens", |v| is_usage(v) || is_done(v));
            if is_usage(&v) {
                usage_seen = Some(v);
            } else {
                done_seen = Some(v);
            }
        }
        let (usage_ev, done_state) = (usage_seen.unwrap(), done_seen.unwrap());
        assert_eq!(usage_ev["event"]["tokens"]["input"], 8813);
        assert_eq!(usage_ev["event"]["tokens"]["cacheRead"], 6000);
        assert_eq!(usage_ev["event"]["tokens"]["cacheWrite"], 400);
        assert_eq!(usage_ev["event"]["tokens"]["output"], 84);
        assert_eq!(usage_ev["event"]["tokens"]["reasoning"], 41);
        assert_eq!(usage_ev["event"]["tokens"]["contextUsed"], 8856);
        assert_eq!(usage_ev["event"]["tokens"]["contextWindow"], 1_048_576);

        assert_eq!(done_state["tokens"]["reasoning"], 41);

        // Verify `ContentBlock::File` & `ContentBlock::Image` reached the OAR session.
        {
            let l = log.lock().unwrap();
            assert_eq!(l.prompts.len(), 1);
            assert!(matches!(l.prompts[0][0], ContentBlock::Text(_)));
            assert!(matches!(l.prompts[0][1], ContentBlock::File { lines: Some((1, 20)), .. }));
            assert!(matches!(l.prompts[0][2], ContentBlock::Image { .. }));
        }

        // Verify `afterSeq` filtering on a second `session.watch` subscription.
        (server.test_internals().runtime.trajectory().flush(true)).await;
        let all_page = call("session.event.list", json!({ "id": sid })).data.unwrap();
        let all_arr = all_page["events"].as_array().unwrap();
        assert!(all_arr.len() >= 3, "{all_page}");
        let cutoff = all_arr[1]["seq"].as_i64().unwrap();
        let (sub2, mut rx2) = server.router().subscribe("session.watch", json!({ "id": sid, "afterSeq": cutoff })).unwrap();
        let filtered = recv_timeout(&mut rx2, Duration::from_secs(2)).unwrap();
        assert_eq!(filtered["kind"], "history");
        let evs = filtered["projection"]["visibleSteps"].as_array().unwrap();
        assert!(!evs.is_empty());
        assert!(evs.iter().all(|e| e["seq"].as_i64().unwrap() > cutoff), "{evs:?}");
        server.router().unsubscribe(sub2);

        // 5. Permission flow in `ask` mode: waits until `session.respondPermission`.
        let sent2 = call("session.send", json!({ "id": sid, "text": "run ls" }));
        assert_eq!(sent2.biz_code, 0, "{}", sent2.message);
        let perm_state = recv_until(&mut rx, "pending permission in state", |v| {
            v["kind"] == "state" && v["pendingPermissions"].as_array().is_some_and(|a| a.iter().any(|p| p["requestId"] == "perm-1"))
        });
        assert_eq!(perm_state["pendingPermissions"][0]["tool"], "Bash");
        let perm_reply = call(
            "session.respondPermission",
            json!({ "id": sid, "requestId": "perm-1", "decision": "allowOnce" }),
        );
        assert_eq!(perm_reply.biz_code, 0, "{}", perm_reply.message);
        recv_until(&mut rx, "turn 2 completed", |v| v["kind"] == "state" && v["session"]["runs"] == 2);

        // 6. Live `session.setConfig` switching to `bypass` mode + `high` effort.
        let cfg = call(
            "session.setConfig",
            json!({ "id": sid, "model": "gemini-4-neon", "effort": "high", "permissionMode": "bypass" }),
        );
        assert_eq!(cfg.biz_code, 0, "{}", cfg.message);
        assert_eq!(cfg.data.unwrap()["permissionMode"], "bypass");
        recv_until(&mut rx, "state reflects bypass + high", |v| {
            v["kind"] == "state" && v["permissionMode"] == "bypass" && v["effort"] == "high"
        });
        assert_eq!(
            log.lock().unwrap().configs.last(),
            Some(&(Some("gemini-4-neon".into()), Some("high".into()), Some(PermissionMode::Bypass)))
        );

        // 7. In `bypass` mode: `perm-auto` auto-approves, but `interaction_1` MUST STILL WAIT!
        let sent3 = call("session.send", json!({ "id": sid, "text": "deploy" }));
        assert_eq!(sent3.biz_code, 0, "{}", sent3.message);
        let inter_state = recv_until(&mut rx, "pending interaction even in bypass mode", |v| {
            v["kind"] == "state"
                && v["pendingInteractions"]
                    .as_array()
                    .is_some_and(|a| a.iter().any(|i| i["requestId"] == "interaction_1"))
        });
        let inter = &inter_state["pendingInteractions"][0];
        assert_eq!(inter["question"], "Choose deploy target?");
        assert_eq!(inter["options"][0]["warning"], "Touches production cluster");
        assert_eq!(inter["allowCustom"], true);

        // Empty interaction response is refused cleanly.
        let bad_inter = call("session.respondInteraction", json!({ "id": sid, "requestId": "interaction_1" }));
        assert_eq!(bad_inter.biz_code, BizCode::InvalidInput.code());

        // Answer the interactive question; turn completes.
        let ok_inter = call(
            "session.respondInteraction",
            json!({ "id": sid, "requestId": "interaction_1", "optionId": "staging" }),
        );
        assert_eq!(ok_inter.biz_code, 0, "{}", ok_inter.message);
        recv_until(&mut rx, "turn 3 completed", |v| v["kind"] == "state" && v["session"]["runs"] == 3);
        assert!(
            log.lock()
                .unwrap()
                .permissions
                .iter()
                .any(|(id, d)| id == "perm-auto" && *d == PermissionDecision::AllowOnce)
        );
        assert_eq!(
            log.lock().unwrap().interactions.last(),
            Some(&("interaction_1".into(), InteractionDecision::Select { option_id: "staging".into() }))
        );

        // 8. In-turn `steer` when working, followed by `session.stop`.
        let sent4 = call("session.send", json!({ "id": sid, "text": "long task" }));
        assert_eq!(sent4.biz_code, 0, "{}", sent4.message);
        until("workspace session working", || {
            crate::support::board_session(server.test_internals().board, &sid).filter(|s| s.phase.is_working())
        });
        let steered = call("session.send", json!({ "id": sid, "text": "focus on tests" }));
        assert_eq!(steered.biz_code, 0, "{}", steered.message);
        assert_eq!(log.lock().unwrap().steers.len(), 1);
        let stopped = call("session.stop", json!({ "id": sid }));
        assert_eq!(stopped.biz_code, 0, "{}", stopped.message);
        recv_until(&mut rx, "turn 4 aborted", |v| {
            v["kind"] == "state" && v["session"]["runs"] == 4 && v["session"]["phase"]["_tag"] == "resting"
        });
        assert_eq!(log.lock().unwrap().aborts, 1);
        server.router().unsubscribe(sub);

        // 9. Restart server and verify persisted config + history + lazy resume on `session.send`!
        server.close().await;
        drop(server);

        let (rt2, log2) = MockRuntime::new(
            "antigravity",
            vec![MockTurn::EchoUsage(Usage {
                input_tokens: Some(100),
                output_tokens: Some(20),
                ..Default::default()
            })],
        );
        let reopened = start_with(home.path(), rt2);
        let (sub3, mut rx3) = reopened.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
        let hist3 = recv_timeout(&mut rx3, Duration::from_secs(2)).unwrap();
        assert_eq!(hist3["kind"], "history");
        assert!(!hist3["projection"]["visibleSteps"].as_array().unwrap().is_empty(), "history survives restart");
        let state3 = recv_timeout(&mut rx3, Duration::from_secs(2)).unwrap();
        assert_eq!(state3["kind"], "state");
        assert_eq!(state3["permissionMode"], "bypass");
        assert_eq!(state3["effort"], "high");
        assert_eq!(state3["model"], "gemini-4-neon");

        // Sending a message lazily reopens with `resume == Some("agy-vendor-1")`.
        let resumed = reopened
            .router()
            .call_as_sync(Caller::User, "session.send", json!({ "id": sid, "text": "after restart" }));
        assert_eq!(resumed.biz_code, 0, "{}", resumed.message);
        recv_until(&mut rx3, "resumed turn completes", |v| v["kind"] == "state" && v["session"]["runs"] == 5);
        assert_eq!(log2.lock().unwrap().opened.len(), 1);
        assert_eq!(log2.lock().unwrap().opened[0].resume.as_deref(), Some("agy-vendor-1"));
        assert_eq!(log2.lock().unwrap().opened[0].permission_mode, PermissionMode::Bypass);
        reopened.router().unsubscribe(sub3);
        reopened.close().await;
    });
}

#[test]
fn workspace_plan_mode_multi_select_questions_commands_compaction_and_config_errors_reach_the_chat() {
    vibevalley_core::i18n::set_locale("en");
    let home = tempfile::tempdir().unwrap();
    let repo_dir = home.path().join("repo");
    std::fs::create_dir_all(&repo_dir).unwrap();
    let cwd = repo_dir.to_string_lossy().into_owned();
    let (rt, log) = MockRuntime::with_commands(
        "antigravity",
        vec![
            MockTurn::ProposePlan { request_id: "plan-1".into() },
            MockTurn::ProposePlan { request_id: "plan-2".into() },
            MockTurn::AskToppings { request_id: "ask-1#0".into() },
        ],
        vec![v_oar::SlashCommand {
            name: "deploy-check".into(),
            description: "Run the deploy checklist".into(),
            argument_hint: "<env>".into(),
        }],
    );
    let config_reply = rt.config_reply.clone();
    let server = start_with(home.path(), rt);
    let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);

    let opened = call(
        "session.openWorkspace",
        json!({ "runtime": "antigravity", "cwd": cwd, "permissionMode": "plan" }),
    );
    assert_eq!(opened.biz_code, 0, "{}", opened.message);
    let sid = opened.data.unwrap()["id"].as_str().unwrap().to_string();
    assert_eq!(log.lock().unwrap().opened[0].permission_mode, PermissionMode::Plan);
    let (sub, mut rx) = server.router().subscribe("session.watch", json!({ "id": sid })).unwrap();

    // The session's commands reach the chat for its `/` menu.
    let with_commands = recv_until(&mut rx, "state with the session's commands", |v| {
        v["kind"] == "state" && v["commands"].as_array().is_some_and(|c| !c.is_empty())
    });
    assert_eq!(
        with_commands["commands"][0],
        json!({ "name": "deploy-check", "description": "Run the deploy checklist", "argumentHint": "<env>" })
    );
    assert_eq!(with_commands["permissionMode"], "plan");

    // A plan waits as a plan card; "keep planning" sends the words back.
    assert_eq!(call("session.send", json!({ "id": sid, "text": "add hello.txt" })).biz_code, 0);
    let planned = recv_until(&mut rx, "pending plan", |v| {
        v["kind"] == "state" && v["pendingPermissions"].as_array().is_some_and(|a| a.iter().any(|p| p["requestId"] == "plan-1"))
    });
    assert_eq!(planned["pendingPermissions"][0]["plan"], "# Plan\n\n1. Write hello.txt");
    assert_eq!(planned["pendingPermissions"][0]["tool"], "ExitPlanMode");
    let kept = call(
        "session.respondPermission",
        json!({ "id": sid, "requestId": "plan-1", "decision": "deny", "message": "also add bye.txt" }),
    );
    assert_eq!(kept.biz_code, 0, "{}", kept.message);
    recv_until(&mut rx, "turn 1 done", |v| v["kind"] == "state" && v["session"]["runs"] == 1);
    assert_eq!(
        log.lock().unwrap().permissions.last(),
        Some(&(
            "plan-1".into(),
            PermissionDecision::Deny {
                message: Some("also add bye.txt".into())
            }
        ))
    );

    // Even in bypass a plan is never approved for the user; approving it reports the mode it returns to.
    assert_eq!(call("session.setConfig", json!({ "id": sid, "permissionMode": "bypass" })).biz_code, 0);
    assert_eq!(log.lock().unwrap().configs.last(), Some(&(None, None, Some(PermissionMode::Bypass))));
    assert_eq!(call("session.send", json!({ "id": sid, "text": "again" })).biz_code, 0);
    recv_until(&mut rx, "second plan pending", |v| {
        v["kind"] == "state" && v["pendingPermissions"].as_array().is_some_and(|a| a.iter().any(|p| p["requestId"] == "plan-2"))
    });
    assert!(!log.lock().unwrap().permissions.iter().any(|(id, _)| id == "plan-2"));
    assert_eq!(
        call(
            "session.respondPermission",
            json!({ "id": sid, "requestId": "plan-2", "decision": "allowOnce" })
        )
        .biz_code,
        0
    );
    recv_until(&mut rx, "approved plan leaves plan mode", |v| {
        v["kind"] == "state" && v["permissionMode"] == "bypass" && v["session"]["runs"] == 2
    });

    // A multi-select question answered with several options; the feed shows their labels, then the compaction marker.
    assert_eq!(call("session.send", json!({ "id": sid, "text": "pizza" })).biz_code, 0);
    let asked = recv_until(&mut rx, "multi-select question", |v| {
        v["kind"] == "state" && v["pendingInteractions"].as_array().is_some_and(|a| !a.is_empty())
    });
    assert_eq!(asked["pendingInteractions"][0]["multiSelect"], true);
    assert_eq!(asked["pendingInteractions"][0]["header"], "Toppings");
    let answered = call(
        "session.respondInteraction",
        json!({ "id": sid, "requestId": "ask-1#0", "optionIds": ["o0", "o2"] }),
    );
    assert_eq!(answered.biz_code, 0, "{}", answered.message);
    let resolved = recv_until(&mut rx, "resolution in the feed", |v| {
        v["kind"] == "event" && v["event"]["type"] == "interaction/resolved"
    });
    assert_eq!(resolved["event"]["interactionResolution"]["choice"], "Cheese, Ham");
    let compacted = recv_until(&mut rx, "compaction marker", |v| {
        v["kind"] == "event" && v["event"]["type"] == "context/compacted"
    });
    assert_eq!(compacted["event"]["text"], "auto");
    assert_eq!(compacted["event"]["tokens"]["contextUsed"], 12_000);
    assert_eq!(
        log.lock().unwrap().interactions.last(),
        Some(&(
            "ask-1#0".into(),
            InteractionDecision::SelectMany {
                option_ids: vec!["o0".into(), "o2".into()]
            }
        ))
    );
    recv_until(&mut rx, "turn 3 done", |v| v["kind"] == "state" && v["session"]["runs"] == 3);

    // A refused switch is the user's to see.
    *config_reply.lock().unwrap() = ConfigReply::Refused("Model 'nope' not found".into());
    let refused = call("session.setConfig", json!({ "id": sid, "model": "nope" }));
    assert_eq!(refused.biz_code, BizCode::RuntimeRefused.code());
    assert!(refused.message.contains("Model 'nope' not found"), "{}", refused.message);

    // A runtime that takes its configuration at launch is restarted on the same conversation.
    *config_reply.lock().unwrap() = ConfigReply::Unsupported;
    let opened_before = log.lock().unwrap().opened.len();
    let relaunched = call("session.setConfig", json!({ "id": sid, "model": "gemini-pro-orchestrator-neon" }));
    assert_eq!(relaunched.biz_code, 0, "{}", relaunched.message);
    {
        let l = log.lock().unwrap();
        assert_eq!(l.opened.len(), opened_before + 1);
        let last = l.opened.last().unwrap();
        assert_eq!(last.model.as_deref(), Some("gemini-pro-orchestrator-neon"));
        assert_eq!(last.resume.as_deref(), Some("agy-vendor-1"));
    }
    server.router().unsubscribe(sub);
}

#[test]
fn workspace_pasted_images_tool_images_blocking_hooks_and_turn_cost_reach_the_chat() {
    vibevalley_core::i18n::set_locale("en");
    let home = tempfile::tempdir().unwrap();
    let repo_dir = home.path().join("repo");
    std::fs::create_dir_all(&repo_dir).unwrap();
    let cwd = repo_dir.to_string_lossy().into_owned();
    let (rt, log) = MockRuntime::new("antigravity", vec![MockTurn::ImageHookCost]);
    let server = start_with(home.path(), rt);
    let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);
    let opened = call("session.openWorkspace", json!({ "runtime": "antigravity", "cwd": cwd }));
    assert_eq!(opened.biz_code, 0, "{}", opened.message);
    let sid = opened.data.unwrap()["id"].as_str().unwrap().to_string();
    let (sub, mut rx) = server.router().subscribe("session.watch", json!({ "id": sid })).unwrap();

    let png = base64::engine::general_purpose::STANDARD.encode(b"\x89PNG\r\n\x1a\nfake");
    let pasted = call("attachment.create", json!({ "name": "paste.png", "type": "image/png", "data": png }))
        .data
        .unwrap();
    let pasted_id = pasted["id"].as_str().unwrap().to_string();
    assert!(pasted_id.ends_with(".png"), "expected .png extension on CAS id, got {pasted_id}");
    let sent = call("session.send", json!({ "id": sid, "text": "what is this?", "attachments": [pasted_id] }));
    assert_eq!(sent.biz_code, 0, "{}", sent.message);
    match &log.lock().unwrap().prompts[0][1] {
        ContentBlock::Image { path } => assert_eq!(path.extension().and_then(|e| e.to_str()), Some("png")),
        other => panic!("expected ContentBlock::Image, got {other:?}"),
    }

    // The message carries the pasted image; the tool's image is kept and put on its result.
    let asked = recv_until(&mut rx, "user message with its image", |v| {
        v["kind"] == "event" && v["event"]["type"] == "user/message"
    });
    assert_eq!(asked["event"]["attachments"], json!([pasted_id]));
    let result = recv_until(&mut rx, "tool result with its image", |v| {
        v["kind"] == "event" && v["event"]["type"] == "tool/result" && v["event"]["attachments"].is_array()
    });
    let kept = result["event"]["attachments"][0].as_str().unwrap();
    assert!(kept.ends_with(".png"), "expected .png extension on tool image CAS id, got {kept}");
    assert_ne!(kept, pasted_id);
    let hook = recv_until(&mut rx, "hook notice", |v| v["kind"] == "event" && v["event"]["type"] == "hook/notice");
    assert_eq!(hook["event"]["tool"], "PreToolUse:Bash");
    assert_eq!(hook["event"]["text"], "no shell today");
    assert_eq!(hook["event"]["ok"], false);
    let usage = recv_until(&mut rx, "turn usage with its cost", |v| {
        v["kind"] == "event" && v["event"]["type"] == "llm/usage"
    });
    assert_eq!(usage["event"]["tokens"]["costMicros"], 12_300);
    assert_eq!(usage["delta"]["telemetry"]["costMicros"], 12_300);
    assert_eq!(usage["delta"]["telemetry"]["lastTurnCostMicros"], 12_300);
    server.router().unsubscribe(sub);
}

#[test]
fn workspace_session_missing_reconnect_custom_cancel_and_board_room_isolation() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let home = tempfile::tempdir().unwrap();
        let repo_dir = home.path().join("demo");
        std::fs::create_dir_all(&repo_dir).unwrap();
        let cwd = repo_dir.to_string_lossy().into_owned();

        let (rt, log) = MockRuntime::new(
            "antigravity",
            vec![
                MockTurn::BypassPermAndInteraction {
                    perm_id: "p-custom".into(),
                    interaction_id: "i-custom".into(),
                },
                MockTurn::BypassPermAndInteraction {
                    perm_id: "p-cancel".into(),
                    interaction_id: "i-cancel".into(),
                },
                MockTurn::HoldUntilAbort,
            ],
        );
        let mut registry = Registry::new();
        registry.register(rt);
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let server = (vibevalley_server::app::create_app_with_overrides(
            Config::for_test(home.path()),
            vibevalley_server::app::TestOverrides::new().with_registry(Arc::new(registry)),
        ))
        .await
        .unwrap();
        let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);

        // Unknown session watch is refused cleanly.
        let missing_watch = server.router().subscribe("session.watch", json!({ "id": "w999" }));
        assert_eq!(missing_watch.err().unwrap().biz_code, BizCode::SessionNotFound.code());

        // Open in bypass mode and test custom + cancel interaction decisions.
        let opened = call(
            "session.openWorkspace",
            json!({ "runtime": "antigravity", "cwd": cwd, "permissionMode": "bypass" }),
        )
        .data
        .unwrap();
        let sid = opened["id"].as_str().unwrap().to_string();
        let (sub, mut rx) = server.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
        let _ = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
        let _ = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();

        // Reconnect via `session.openWorkspace` with `sessionId` + config patch.
        let reconnected = call(
            "session.openWorkspace",
            json!({ "sessionId": sid, "runtime": "antigravity", "cwd": cwd, "effort": "low" }),
        );
        assert_eq!(reconnected.biz_code, 0, "{}", reconnected.message);
        assert_eq!(reconnected.data.unwrap()["effort"], "low");

        // Turn 1: custom text reply to `interaction_*`.
        assert_eq!(call("session.send", json!({ "id": sid, "text": "go 1" })).biz_code, 0);
        recv_until(&mut rx, "i-custom pending", |v| {
            v["kind"] == "state"
                && v["pendingInteractions"]
                    .as_array()
                    .is_some_and(|a| a.iter().any(|i| i["requestId"] == "i-custom"))
        });
        assert_eq!(
            call(
                "session.respondInteraction",
                json!({ "id": sid, "requestId": "i-custom", "text": "canary region" })
            )
            .biz_code,
            0
        );
        recv_until(&mut rx, "turn 1 done", |v| v["kind"] == "state" && v["session"]["runs"] == 1);
        assert_eq!(
            log.lock().unwrap().interactions.last(),
            Some(&("i-custom".into(), InteractionDecision::Custom { text: "canary region".into() }))
        );

        // Turn 2: cancel reply to `interaction_*`.
        assert_eq!(call("session.send", json!({ "id": sid, "text": "go 2" })).biz_code, 0);
        recv_until(&mut rx, "i-cancel pending", |v| {
            v["kind"] == "state"
                && v["pendingInteractions"]
                    .as_array()
                    .is_some_and(|a| a.iter().any(|i| i["requestId"] == "i-cancel"))
        });
        assert_eq!(
            call("session.respondInteraction", json!({ "id": sid, "requestId": "i-cancel", "cancelled": true })).biz_code,
            0
        );
        recv_until(&mut rx, "turn 2 done", |v| v["kind"] == "state" && v["session"]["runs"] == 2);
        assert_eq!(log.lock().unwrap().interactions.last(), Some(&("i-cancel".into(), InteractionDecision::Cancel)));

        // Turn 3: hold working while an issue dispatches in the same farm without being blocked.
        assert_eq!(call("session.send", json!({ "id": sid, "text": "hold" })).biz_code, 0);
        until("workspace working", || {
            crate::support::board_session(server.test_internals().board, &sid).filter(|s| s.phase.is_working())
        });

        let mut helper = (server.test_internals().agent.profile.store.install_template("reviewer")).await.unwrap();
        helper.runtime = "scripted".into();
        let helper = (server.test_internals().agent.profile.store.save(helper)).await.unwrap();
        assert_eq!(call("repo.create", json!({ "name": "farm" })).biz_code, 0);
        let issue = call("issue.create", json!({ "title": "parallel work", "repo": "farm", "agent": helper.id }))
            .data
            .unwrap();
        let issue_id = issue["id"].as_str().unwrap().to_string();
        assert_eq!(call("issue.status.update", json!({ "id": issue_id, "status": "todo" })).biz_code, 0);
        let worker_sess = crate::support::await_transition_with(
            server.ctx(),
            Duration::from_secs(20),
            "issue session starts alongside workspace session",
            async || {
                let issues = server.test_internals().board.issues().await.unwrap_or_default();
                crate::support::board_sessions(server.test_internals().board)
                    .into_iter()
                    .find(|x| vibevalley_protocol::session_issue_id(&issues, &x.id) == Some(issue_id.as_str()))
            },
        )
        .await;

        // Opening an issue session as a workspace chat is refused cleanly.
        let wrong = call(
            "session.openWorkspace",
            json!({ "sessionId": worker_sess.id, "runtime": "scripted", "cwd": cwd }),
        );
        assert_eq!(wrong.biz_code, BizCode::SessionRefused.code());

        // Dismissing the workspace session emits `missing` to `session.watch`.
        (server.test_internals().runtime.session_engine().dismiss(&sid)).await.unwrap();
        let miss = recv_until(&mut rx, "missing event after dismiss", |v| {
            v["kind"] == "missing" && v["session"] == sid.as_str()
        });
        assert_eq!(miss["session"], sid.as_str());

        server.router().unsubscribe(sub);
        server.close().await;
    });
}

#[test]
fn workspace_session_swarm_watch_deltas_dedup_and_child_transcript() {
    vibevalley_core::i18n::set_locale("zh");
    let home = tempfile::tempdir().unwrap();
    let repo_dir = home.path().join("swarm-repo");
    std::fs::create_dir_all(&repo_dir).unwrap();
    let cwd = repo_dir.to_string_lossy().into_owned();

    let (rt, _log) = MockRuntime::new("antigravity", vec![]);
    let swarm_handle = rt.swarm.clone();
    let transcripts_handle = rt.transcripts.clone();
    let server = start_with(home.path(), rt);
    let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);

    let opened = call("session.openWorkspace", json!({ "runtime": "antigravity", "cwd": cwd })).data.unwrap();
    let sid = opened["id"].as_str().unwrap().to_string();

    let (sub, mut rx) = server.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
    let _hist = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
    let initial_state = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
    assert_eq!(initial_state["kind"], "state");
    assert!(initial_state.get("swarm").is_none(), "non-swarm session omits swarm field: {initial_state}");

    // Activate swarm snapshot and verify 500 ms watch tick pushes the delta cleanly.
    let mut tasks = BTreeMap::new();
    tasks.insert("worker-a".into(), "Implement protocol".into());
    let snap1 = SwarmSnapshot {
        swarm_id: "sw-1".into(),
        title: Some("Swarm V1".into()),
        created_at: Some("2026-11-22T05:00:00Z".into()),
        members: vec![
            SwarmMember {
                name: "coordinator".into(),
                conversation_id: "coord-1".into(),
                role: "coordinator".into(),
                state: SwarmMemberState::Waiting,
                wake_mode: Some("mentions".into()),
                wait_since: Some(1),
                last_read_seq: Some(1),
                model: Some("gemini-4-neon".into()),
                workspace_mode: Some("inherit".into()),
                workspace: None,
                diff_added: None,
                diff_removed: None,
                task: None,
            },
            SwarmMember {
                name: "worker-a".into(),
                conversation_id: "child-1".into(),
                role: "worker".into(),
                state: SwarmMemberState::Working,
                wake_mode: Some("working".into()),
                wait_since: None,
                last_read_seq: Some(1),
                model: Some("gemini-4-neon".into()),
                workspace_mode: Some("inherit".into()),
                workspace: None,
                diff_added: None,
                diff_removed: None,
                task: Some("Implement protocol".into()),
            },
            SwarmMember {
                name: "retired".into(),
                conversation_id: "child-old".into(),
                role: "worker".into(),
                state: SwarmMemberState::Killed,
                wake_mode: None,
                wait_since: None,
                last_read_seq: None,
                model: None,
                workspace_mode: None,
                workspace: None,
                diff_added: None,
                diff_removed: None,
                task: None,
            },
        ],
        working_count: 1,
        waiting_count: 1,
        stopped_count: 0,
        killed_count: 1,
        plan: Some(SwarmPlan {
            goal_title: Some("Ship Swarm V1".into()),
            goal_line: Some("Inspect live board and member transcripts".into()),
            tasks,
            threads: vec![SwarmPlanThread {
                id: "t1".into(),
                title: "Backend".into(),
                goal: Some("Protocol & server".into()),
                tasks: vec!["worker-a".into()],
            }],
        }),
        messages: vec![SwarmMessage {
            seq: 1,
            agent: "coordinator".into(),
            text: "@worker-a start protocol".into(),
            time: "2026-11-22 13:50:00".into(),
            kind: Some("brief".into()),
        }],
        total_messages: 1,
    };
    *swarm_handle.lock().unwrap() = Some(snap1.clone());

    let pushed1 = recv_until(&mut rx, "swarm snapshot pushed", |v| v["kind"] == "state" && v["swarm"]["swarmId"] == "sw-1");
    assert_eq!(pushed1["swarm"]["workingCount"], 1);
    assert_eq!(pushed1["swarm"]["activeCount"], 2);
    assert_eq!(pushed1["swarm"]["overview"]["goalTitle"], "Ship Swarm V1");
    assert_eq!(pushed1["swarm"]["overview"]["threads"][0]["members"], json!(["worker-a"]));
    assert_eq!(pushed1["swarm"]["messages"][0]["seq"], 1);
    assert_eq!(pushed1["swarm"]["totalMessages"], 1);

    // Unchanged ticks must NOT push duplicate state events.
    assert!(
        recv_timeout(&mut rx, Duration::from_millis(700)).is_none(),
        "unchanged swarm snapshot should be deduplicated"
    );

    // Updating swarm state pushes the next delta.
    let mut snap2 = snap1;
    snap2.working_count = 0;
    snap2.waiting_count = 2;
    snap2.members[1].state = SwarmMemberState::Waiting;
    snap2.messages.push(SwarmMessage {
        seq: 2,
        agent: "worker-a".into(),
        text: "@coordinator [done] landed".into(),
        time: "2026-11-22 13:52:00".into(),
        kind: None,
    });
    snap2.total_messages = 2;
    *swarm_handle.lock().unwrap() = Some(snap2);

    let pushed2 = recv_until(&mut rx, "updated swarm delta", |v| v["kind"] == "state" && v["swarm"]["totalMessages"] == 2);
    assert_eq!(pushed2["swarm"]["workingCount"], 0);
    assert_eq!(pushed2["swarm"]["members"][1]["state"], "waiting");

    // Child transcript drill-down: bounded steps + traversal & missing-session rejection.
    transcripts_handle.lock().unwrap().insert(
        "child-1".into(),
        vec![
            ChildTranscriptStep {
                step_index: 1,
                source: "USER".into(),
                kind: "USER_INPUT".into(),
                status: Some("DONE".into()),
                created_at: Some("2026-11-22T05:50:00Z".into()),
                model: None,
                input_tokens: None,
                cache_read_tokens: None,
                output_tokens: None,
                thinking: None,
                content: Some("Start".into()),
                error: None,
                tool_calls: vec![],
            },
            ChildTranscriptStep {
                step_index: 2,
                source: "MODEL".into(),
                kind: "PLANNER_RESPONSE".into(),
                status: Some("DONE".into()),
                created_at: Some("2026-11-22T05:50:05Z".into()),
                model: Some("gemini-4-neon".into()),
                input_tokens: Some(4200),
                cache_read_tokens: Some(3000),
                output_tokens: Some(180),
                thinking: Some("Checking files".into()),
                content: Some("Edited contract".into()),
                error: None,
                tool_calls: vec![ChildToolCall {
                    name: "edit_file".into(),
                    summary: Some("session.rs".into()),
                }],
            },
            ChildTranscriptStep {
                step_index: 3,
                source: "MODEL".into(),
                kind: "PLANNER_RESPONSE".into(),
                status: Some("DONE".into()),
                created_at: Some("2026-11-22T05:50:10Z".into()),
                model: Some("gemini-4-neon".into()),
                input_tokens: Some(5000),
                cache_read_tokens: Some(4100),
                output_tokens: Some(90),
                thinking: None,
                content: Some("All tests green".into()),
                error: None,
                tool_calls: vec![],
            },
        ],
    );

    let transcript = call("session.childTranscript", json!({ "id": sid, "conversationId": "child-1", "limit": 2 }));
    assert_eq!(transcript.biz_code, 0, "{}", transcript.message);
    let data = transcript.data.unwrap();
    assert_eq!(data["conversationId"], "child-1");
    let steps = data["steps"].as_array().unwrap();
    assert_eq!(steps.len(), 2);
    assert_eq!(steps[0]["stepIndex"], 2);
    assert_eq!(steps[0]["thinking"], "Checking files");
    assert_eq!(steps[0]["toolCalls"][0]["name"], "edit_file");
    assert_eq!(steps[0]["toolCalls"][0]["args"], "session.rs");
    assert_eq!(steps[0]["inputTokens"], 4200);
    assert_eq!(steps[0]["cacheReadTokens"], 3000);
    assert_eq!(steps[0]["outputTokens"], 180);
    assert_eq!(steps[1]["stepIndex"], 3);

    let bad_conv = call("session.childTranscript", json!({ "id": sid, "conversationId": "../etc/passwd" }));
    assert_eq!(bad_conv.biz_code, BizCode::InvalidInput.code());

    let missing_sess = call("session.childTranscript", json!({ "id": "w404", "conversationId": "child-1" }));
    assert_eq!(missing_sess.biz_code, BizCode::SessionNotFound.code());

    server.router().unsubscribe(sub);
    v_core::rt::block_on(server.close());
}

#[test]
fn workspace_session_title_updates_dedup_and_persists_across_restart() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let home = tempfile::tempdir().unwrap();
        let repo_dir = home.path().join("title-repo");
        std::fs::create_dir_all(&repo_dir).unwrap();
        let cwd = repo_dir.to_string_lossy().into_owned();

        let (rt, _log) = MockRuntime::new("antigravity", vec![]);
        let title_handle = rt.title.clone();
        *title_handle.lock().unwrap() = Some("Initial Runtime Title".into());
        let server = start_with(home.path(), rt);
        let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);

        let opened = call("session.openWorkspace", json!({ "runtime": "antigravity", "cwd": cwd })).data.unwrap();
        let sid = opened["id"].as_str().unwrap().to_string();
        assert_eq!(opened["title"], "Initial Runtime Title");

        let (sub, mut rx) = server.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
        let _hist = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
        let initial_state = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
        assert_eq!(initial_state["kind"], "state");
        assert_eq!(initial_state["title"], "Initial Runtime Title");

        // Live title update pushes on the 500 ms watch tick.
        *title_handle.lock().unwrap() = Some("  Refactor Workspace Titles  ".into());
        let pushed = recv_until(&mut rx, "updated session title", |v| {
            v["kind"] == "state" && v["title"] == "Refactor Workspace Titles"
        });
        assert_eq!(pushed["title"], "Refactor Workspace Titles");

        // Blank/whitespace titles keep the previous title and unchanged ticks deduplicate.
        *title_handle.lock().unwrap() = Some("   ".into());
        assert!(
            recv_timeout(&mut rx, Duration::from_millis(700)).is_none(),
            "unchanged or blank session title should be deduplicated"
        );

        server.router().unsubscribe(sub);
        server.close().await;
        drop(server);

        // Persisted title survives restart before the runtime is reopened.
        let (rt2, _log2) = MockRuntime::new("antigravity", vec![]);
        let reopened = start_with(home.path(), rt2);
        let (sub2, mut rx2) = reopened.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
        let _hist2 = recv_timeout(&mut rx2, Duration::from_secs(2)).unwrap();
        let state2 = recv_timeout(&mut rx2, Duration::from_secs(2)).unwrap();
        assert_eq!(state2["kind"], "state");
        assert_eq!(state2["title"], "Refactor Workspace Titles");
        reopened.router().unsubscribe(sub2);
        reopened.close().await;
    });
}

#[test]
fn workspace_session_omits_effort_for_models_without_effort_levels_and_clears_on_model_switch() {
    v_core::testing::async_test(async {
        vibevalley_core::i18n::set_locale("zh");
        let home = tempfile::tempdir().unwrap();
        let repo_dir = home.path().join("effort-repo");
        std::fs::create_dir_all(&repo_dir).unwrap();
        let cwd = repo_dir.to_string_lossy().into_owned();

        let (rt, log) = MockRuntime::new("antigravity", vec![]);
        let server = start_with(home.path(), rt);
        let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);

        // Populate cached runtime models and set a runtime-wide default effort.
        let refreshed = call("runtime.refresh", json!({ "id": "antigravity" }));
        assert_eq!(refreshed.biz_code, 0, "{}", refreshed.message);
        let updated = call(
            "runtime.setting.update",
            json!({
                "id": "antigravity",
                "enabled": true,
                "binPath": "",
                "defaultModel": "",
                "defaultEffort": "medium",
                "env": {}
            }),
        );
        assert_eq!(updated.biz_code, 0, "{}", updated.message);

        // 1. Opening a model with empty `effort_levels` omits inherited runtime default effort.
        let opened_default = call(
            "session.openWorkspace",
            json!({
                "runtime": "antigravity",
                "cwd": cwd,
                "model": "gemini-pro-orchestrator-neon"
            }),
        );
        assert_eq!(opened_default.biz_code, 0, "{}", opened_default.message);
        let ws_default = opened_default.data.unwrap();
        assert_eq!(ws_default["model"], "gemini-pro-orchestrator-neon");
        assert!(ws_default["effort"].is_null(), "expected null effort: {ws_default}");
        assert_eq!(log.lock().unwrap().opened.last().unwrap().effort, None);

        // 2. Passing a stale effort for a model with empty `effort_levels` also resolves to None.
        let opened_stale = call(
            "session.openWorkspace",
            json!({
                "runtime": "antigravity",
                "cwd": cwd,
                "model": "gemini-pro-orchestrator-neon",
                "effort": "high"
            }),
        );
        assert_eq!(opened_stale.biz_code, 0, "{}", opened_stale.message);
        let ws_stale = opened_stale.data.unwrap();
        assert_eq!(ws_stale["model"], "gemini-pro-orchestrator-neon");
        assert!(ws_stale["effort"].is_null(), "expected null effort: {ws_stale}");
        assert_eq!(log.lock().unwrap().opened.last().unwrap().effort, None);

        // 3. Opening a model that supports the runtime default keeps it, and switching models
        // via `session.setConfig` without passing `effort` clears the stale effort.
        let opened_neon = call(
            "session.openWorkspace",
            json!({
                "runtime": "antigravity",
                "cwd": cwd,
                "model": "gemini-4-neon"
            }),
        );
        assert_eq!(opened_neon.biz_code, 0, "{}", opened_neon.message);
        let ws_neon = opened_neon.data.unwrap();
        let sid = ws_neon["id"].as_str().unwrap().to_string();
        assert_eq!(ws_neon["effort"], "medium");
        assert_eq!(log.lock().unwrap().opened.last().unwrap().effort.as_deref(), Some("medium"));

        let (sub, mut rx) = server.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
        let _hist = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
        let initial_state = recv_timeout(&mut rx, Duration::from_secs(2)).unwrap();
        assert_eq!(initial_state["effort"], "medium");

        // Updating only permissionMode keeps the current effort.
        let perm_only = call("session.setConfig", json!({ "id": sid, "permissionMode": "bypass" }));
        assert_eq!(perm_only.biz_code, 0, "{}", perm_only.message);
        assert_eq!(perm_only.data.unwrap()["effort"], "medium");

        // Switching model without passing `effort` clears effort in reply, watch state, and persisted meta.
        let switched = call("session.setConfig", json!({ "id": sid, "model": "gemini-pro-orchestrator-neon" }));
        assert_eq!(switched.biz_code, 0, "{}", switched.message);
        let switched_data = switched.data.unwrap();
        assert_eq!(switched_data["model"], "gemini-pro-orchestrator-neon");
        assert!(switched_data["effort"].is_null(), "expected null effort after model switch: {switched_data}");
        assert_eq!(
            log.lock().unwrap().configs.last(),
            Some(&(Some("gemini-pro-orchestrator-neon".into()), None, None))
        );
        let switched_state = recv_until(&mut rx, "model switch clears effort", |v| {
            v["kind"] == "state" && v["model"] == "gemini-pro-orchestrator-neon"
        });
        assert!(switched_state["effort"].is_null(), "watch state retained stale effort: {switched_state}");

        server.router().unsubscribe(sub);
        server.close().await;
        drop(server);

        // Persisted workspace meta retains the cleared effort across restart.
        let (rt2, _log2) = MockRuntime::new("antigravity", vec![]);
        let reopened = start_with(home.path(), rt2);
        let (sub2, mut rx2) = reopened.router().subscribe("session.watch", json!({ "id": sid })).unwrap();
        let _hist2 = recv_timeout(&mut rx2, Duration::from_secs(2)).unwrap();
        let state2 = recv_timeout(&mut rx2, Duration::from_secs(2)).unwrap();
        assert_eq!(state2["kind"], "state");
        assert_eq!(state2["model"], "gemini-pro-orchestrator-neon");
        assert!(state2["effort"].is_null(), "persisted state retained stale effort: {state2}");
        reopened.router().unsubscribe(sub2);
        reopened.close().await;
    });
}

#[test]
fn pr2_zero_binding_isolation_and_dynamic_binding_attach_detach() {
    v_core::testing::async_test(async {
        let home = tempfile::tempdir().unwrap();
        let repo_dir = home.path().join("demo");
        std::fs::create_dir_all(&repo_dir).unwrap();
        let cwd = repo_dir.to_string_lossy().into_owned();

        let (rt, _log) = MockRuntime::new(
            "antigravity",
            vec![MockTurn::EchoUsage(Usage {
                input_tokens: Some(12),
                output_tokens: Some(4),
                ..Default::default()
            })],
        );
        let server = start_with(home.path(), rt);
        let call = |op: &str, p: Value| server.router().call_as_sync(Caller::User, op, p);

        assert_eq!(call("repo.create", json!({ "name": "demo" })).biz_code, 0);
        let opened = call("session.openWorkspace", json!({ "runtime": "antigravity", "cwd": cwd, "repo": "demo" }));
        assert_eq!(opened.biz_code, 0, "{}", opened.message);
        let sid = opened.data.unwrap()["id"].as_str().unwrap().to_string();

        assert_eq!(call("session.send", json!({ "id": sid, "text": "hello" })).biz_code, 0);
        until("workspace turn finishes", || {
            crate::support::board_session(server.test_internals().board, &sid).filter(|s| s.runs >= 1 && !s.phase.is_working())
        });

        // F1 leak isolation: 0-binding User session never enters board slots, inbox, FarmView plays/agents, memories, or issue_chat.
        let bundle = crate::support::board_bundle(server.test_internals().board);
        let sessions = crate::support::board_sessions(server.test_internals().board);
        let room = vibevalley_core::rules::room_left(&sessions, "demo", 6, 4, "");
        assert_eq!(room.farm, 6);
        assert_eq!(room.repo, Some(4));
        assert!(bundle.inbox.items.is_empty());
        assert!(!bundle.farm.view.plays.contains_key(&sid));
        assert!(bundle.farm.view.plots.is_empty());
        assert!(bundle.farm.progress.as_ref().is_none_or(|p| p.agents.is_empty()));
        assert!((server.test_internals().agent.memory.list_memories("antigravity")).await.unwrap().is_empty());
        let general = server.test_internals().channel.default_channel();
        let msgs = call("channel.message.list", json!({ "id": general })).data.unwrap();
        assert!(msgs.as_array().unwrap().iter().all(|m| m["kind"] != "dispatch"));

        // Attach a ContextRef::Note binding dynamically to the User session and persist across restart.
        let binding = vibevalley_protocol::ContextRef::Note { id: "n-1".into() };
        let attached_data = (server
            .test_internals()
            .runtime
            .session_engine()
            .attach_binding(vibevalley_protocol::SessionBindingInput {
                id: sid.clone(),
                binding: binding.clone(),
            }))
        .await
        .unwrap();
        assert_eq!(attached_data.controller, vibevalley_protocol::SessionController::User);
        assert_eq!(attached_data.bindings, vec![binding.clone()]);
        assert!(!crate::support::board_session(server.test_internals().board, &sid).unwrap().is_board_worker());

        // Binding persists across server restart; detaching removes it cleanly.
        server.close().await;
        drop(server);
        let (rt2, _log2) = MockRuntime::new("antigravity", vec![]);
        let reopened = start_with(home.path(), rt2);
        let persisted = crate::support::board_session(reopened.test_internals().board, &sid).unwrap();
        assert_eq!(persisted.bindings, vec![binding.clone()]);
        let detached_data = (reopened
            .test_internals()
            .runtime
            .session_engine()
            .detach_binding(vibevalley_protocol::SessionBindingInput { id: sid.clone(), binding }))
        .await
        .unwrap();
        assert!(detached_data.bindings.is_empty());
        assert!(!crate::support::board_session(reopened.test_internals().board, &sid).unwrap().is_board_worker());
        assert!(reopened.server().ports().voice.is_some(), "started server exposes voice");
        let closed = reopened.router().call_as_sync(Caller::User, "session.closeWorkspace", json!({ "id": sid }));
        assert_eq!(closed.biz_code, 0, "{}", closed.message);
        assert!(crate::support::board_session(reopened.test_internals().board, &sid).is_none());
        reopened.close().await;
    });
}
