//! Hand-written helpers on the generated types, and the constants of
//! `common/shapes.ts` and the server's core.

use crate::contract::*;
use crate::secret::Secret;

/// Unix milliseconds.
pub type Millis = i64;

/// The orchestrator profile every place has.
pub const DEFAULT_ORCHESTRATOR: &str = "orchestrator";
/// The runtime the orchestrator runs on.
pub const ORCHESTRATOR_RUNTIME: &str = "vivian";
/// The mention that reaches everyone in a channel.
pub const EVERYONE: &str = "everyone";
/// The local user as a participant.
pub const LOCAL_USER_PARTICIPANT: &str = "user:self";
/// An agent's memories past this go, the longest unused first.
pub const MEMORY_KEEP: usize = 300;
/// The percent of a quota window still left below which a runtime is nearly out: the farm warns, and the
/// orchestrator sends someone else if it can.
pub const QUOTA_LOW: f64 = 15.0;
pub const MAX_RUNNING: usize = 6;
/// The thinking levels offered for a model of an engine that lists none of its own, lowest first.
pub const DEFAULT_EFFORT_LEVELS: [EffortLevel; 3] = [EffortLevel::Low, EffortLevel::Medium, EffortLevel::High];

/// The constants above that the page reads too, as (name, JSON value) for `common/shapes.gen.ts`.
#[cfg(feature = "ts-gen")]
pub(crate) fn ts_constants() -> Vec<(&'static str, serde_json::Value)> {
    vec![
        ("DEFAULT_ORCHESTRATOR", DEFAULT_ORCHESTRATOR.into()),
        ("ORCHESTRATOR_RUNTIME", ORCHESTRATOR_RUNTIME.into()),
        ("EVERYONE", EVERYONE.into()),
        ("LOCAL_USER_PARTICIPANT", LOCAL_USER_PARTICIPANT.into()),
        ("MEMORY_KEEP", MEMORY_KEEP.into()),
        ("QUOTA_LOW", QUOTA_LOW.into()),
        ("DAY_MS", DAY_MS.into()),
        ("DEFAULT_EFFORT_LEVELS", serde_json::to_value(DEFAULT_EFFORT_LEVELS).unwrap_or_default()),
    ]
}

impl Actor {
    pub fn is_human(&self) -> bool {
        matches!(self, Actor::User { .. })
    }

    pub fn participant_id(&self) -> Option<ParticipantId> {
        match self {
            Actor::User { id, .. } => Some(ParticipantId::parse(id).unwrap_or_else(|| ParticipantId::user(id.clone()))),
            Actor::Agent { id, .. } => Some(ParticipantId::parse(id).unwrap_or_else(|| ParticipantId::agent(id.clone()))),
            Actor::System { .. } => None,
        }
    }
}
pub const DAY_MS: Millis = 86_400_000;
/// At most one state frame per this many milliseconds (`stateEveryMs`).
pub const STATE_EVERY_MS: u64 = 200;

/// Every endpoint is a POST at its op.
pub fn path_of(op: &str) -> String {
    format!("/api/v1/{}", op.replace('.', "/"))
}

impl Execution {
    pub fn session(&self) -> &str {
        match self {
            Execution::Worker { session, .. } | Execution::Orchestrator { session, .. } => session,
        }
    }

    pub fn started_at(&self) -> Millis {
        match self {
            Execution::Worker { started_at, .. } | Execution::Orchestrator { started_at, .. } => *started_at,
        }
    }
}

crate::wire::wire_mirror_from!(ToolAction => SessionAction {
    RunCommand,
    ReadFile,
    EditFile,
    Search,
    Web,
    Mcp,
    Wait,
    Other,
});

crate::wire::wire_mirror_from!(IssueStatus => IssueLane {
    Backlog,
    Todo,
    InProgress,
    InReview,
    Done,
    Canceled,
});

impl MachinePlatform {
    /// Returns the platform of the host executing the current binary.
    pub fn current() -> Self {
        if cfg!(target_os = "macos") {
            Self::Macos
        } else if cfg!(target_os = "linux") {
            Self::Linux
        } else {
            Self::Other
        }
    }
}

impl IssueStatus {
    pub fn is_closed(self) -> bool {
        matches!(self, IssueStatus::Done | IssueStatus::Canceled)
    }
}

impl IssueStageKind {
    /// Questions the user for something: the page leads with it, the board flags it (`ISSUE_STAGE_WANTS_USER`).
    pub fn wants_user(self) -> bool {
        matches!(self, IssueStageKind::Asking | IssueStageKind::Reviewing | IssueStageKind::Stuck)
    }
}

impl IssueAction {
    pub fn act(&self) -> IssueAct {
        match self {
            IssueAction::Move { act, .. } | IssueAction::Say { act } | IssueAction::Stop { act } => *act,
        }
    }
}

impl Issue {
    pub fn executions(&self) -> impl Iterator<Item = &Execution> {
        self.assignments.iter().flat_map(|a| a.executions.iter())
    }

    /// The newest worker session.
    pub fn latest_session_id(&self) -> Option<&SessionId> {
        self.worker_sessions().last()
    }

    pub fn was_sent(&self) -> bool {
        self.executions().next().is_some() || self.last_run.is_some()
    }

    /// The open assignment's profile.
    pub fn assigned_agent(&self) -> Option<&str> {
        self.assignments.iter().rev().find(|a| a.ended_at.is_none()).map(|a| a.agent.as_str())
    }

    /// The worker sessions that executed it, oldest first.
    pub fn worker_sessions(&self) -> impl Iterator<Item = &SessionId> {
        self.executions().filter_map(|e| match e {
            Execution::Worker { session, .. } => Some(session),
            Execution::Orchestrator { .. } => None,
        })
    }

    /// Writes `assigned_agent` and `sessions`, the wire's reading of `assignments`, so no client folds them itself.
    pub fn fill_assignment_fields(&mut self) {
        self.assigned_agent = self.assigned_agent().map(str::to_owned);
        self.sessions = self.worker_sessions().cloned().collect();
    }
}

impl Phase {
    pub fn is_working(&self) -> bool {
        matches!(self, Phase::Working(_))
    }
}

/// `defaultBotReviewRounds` (`issue/creation.ts`).
pub const DEFAULT_BOT_REVIEW_ROUNDS: i64 = 3;

impl IssueMandate {
    /// `explicitMandate`.
    pub fn explicit(origin_trigger_id: &str, auto_submit_pr: bool) -> IssueMandate {
        IssueMandate {
            origin_trigger_id: (!origin_trigger_id.is_empty()).then(|| origin_trigger_id.to_string()),
            strength: MandateStrength::Explicit,
            max_bot_review_rounds: DEFAULT_BOT_REVIEW_ROUNDS,
            auto_submit_pr,
            pause: None,
        }
    }

    /// `inferredMandate`.
    pub fn inferred(origin_trigger_id: &str) -> IssueMandate {
        IssueMandate {
            strength: MandateStrength::Inferred,
            ..IssueMandate::explicit(origin_trigger_id, false)
        }
    }

    /// True when an explicit human pause blocks automated/background resumption.
    pub fn is_paused(&self) -> bool {
        self.pause.is_some()
    }
}

impl IssueStage {
    /// A new backlog issue's stage before the fold words it.
    pub fn draft(since: Millis) -> IssueStage {
        IssueStage {
            state: IssueStageKind::Draft,
            since: Some(since),
            stuck: None,
            lead: None,
            acts: vec![],
            prompt: None,
        }
    }
}

impl ActorRef {
    /// The local interactive user (`self`).
    pub fn self_user() -> Self {
        Self::User { id: "self".into() }
    }

    pub fn id(&self) -> &str {
        match self {
            Self::User { id } | Self::Agent { id } => id,
        }
    }
}

impl Issue {
    /// A fresh issue in the backlog, asked for explicitly, delivering a change.
    pub fn new(id: impl Into<IssueId>, number: i64, title: impl Into<String>, created_at: Millis) -> Issue {
        let id = id.into();
        let body_note_id = format!("note_iss_{id}");
        Issue {
            constraints: None,
            id,
            number,
            title: title.into(),
            description: String::new(),
            mandate: IssueMandate::explicit("", false),
            conflict: None,
            repo: None,
            machine_id: None,
            assignments: vec![],
            priority: Priority::Medium,
            rank: None,
            created_at,
            queued_at: None,
            closed_at: None,
            delivered: None,
            canceled: None,
            parent: None,
            blocked_by: vec![],
            cron: None,
            status: IssueStatus::Backlog,
            moves: vec![],
            pull_request: None,
            deliver: Deliverable::Change,
            reviewed_at: None,
            delivery_evidence: None,
            delivery_receipt: None,
            findings: vec![],
            questions: vec![],
            refining: None,
            last_run: None,
            answer: None,
            stage: IssueStage::draft(created_at),
            attachments: vec![],
            tags: vec![],
            start_at: None,
            due_at: None,
            owner: None,
            relations: vec![],
            projects: vec![],
            body_note_id,
            acceptance_note_id: None,
            acceptance: None,
            assigned_agent: None,
            sessions: vec![],
        }
    }
}

pub fn session_issue<'a>(issues: &'a [Issue], session_id: &str) -> Option<&'a Issue> {
    issues
        .iter()
        .find(|issue| issue.latest_session_id().is_some_and(|s| *s == session_id) || issue.executions().any(|exec| exec.session() == session_id))
}

/// The issue a reference (`i12`, `12`, `#12`) names; see [`IssueRef::parse`].
pub fn find_issue_by_ref<'a>(issues: &'a [Issue], reference: &str) -> Option<&'a Issue> {
    let r = IssueRef::parse(reference)?;
    issues.iter().find(|issue| r.matches(issue))
}

pub fn session_issue_id<'a>(issues: &'a [Issue], session_id: &str) -> Option<&'a str> {
    session_issue(issues, session_id).map(|issue| issue.id.as_str())
}

fn channel_binding(bindings: &[ContextRef]) -> Option<&str> {
    bindings.first().map(|ContextRef::Channel { id }| id.as_str())
}

fn policy_repo(policy: &ExecutionPolicy) -> Option<&str> {
    match policy {
        ExecutionPolicy::DirectCwd { repo, .. } => repo.as_deref(),
        ExecutionPolicy::SandboxDir => None,
    }
}

fn same_binding_key(a: &ContextRef, b: &ContextRef) -> bool {
    match (a, b) {
        (ContextRef::Channel { id: x }, ContextRef::Channel { id: y }) => x == y,
    }
}

macro_rules! impl_session_readers {
    ($ty:ty) => {
        impl $ty {
            pub fn issue_id(&self) -> Option<&str> {
                match &self.subject {
                    Some(SessionSubject::Issue { id }) => Some(id.as_str()),
                    _ => None,
                }
            }

            pub fn channel_id(&self) -> Option<&str> {
                match &self.subject {
                    Some(SessionSubject::Channel { id }) => Some(id.as_str()),
                    _ => channel_binding(&self.bindings),
                }
            }

            pub fn repo_name(&self) -> Option<&str> {
                policy_repo(&self.policy)
            }

            pub fn profile_id(&self) -> Option<&str> {
                self.profile.as_deref()
            }

            pub fn is_readonly_issue_helper(&self) -> bool {
                matches!(self.mode, Some(SessionMode::Review | SessionMode::Collaborate))
                    || (self.controller == SessionController::IssueBoard
                        && matches!(
                            self.policy,
                            ExecutionPolicy::DirectCwd {
                                permission_mode: SessionPermissionMode::ReadOnly,
                                ..
                            }
                        ))
            }

            pub fn is_board_worker(&self) -> bool {
                self.controller == SessionController::IssueBoard && !self.is_readonly_issue_helper()
            }

            pub fn is_direct_talker(&self) -> bool {
                self.controller == SessionController::Channel
            }

            pub fn is_daemon(&self) -> bool {
                self.controller == SessionController::Daemon
            }

            pub fn is_orchestrator(&self) -> bool {
                self.controller == SessionController::Daemon && self.role == Some(AgentRole::Orchestrator)
            }

            pub fn is_free_user(&self) -> bool {
                self.controller == SessionController::User && self.bindings.is_empty()
            }
        }
    };
}

impl_session_readers!(Session);
impl_session_readers!(SessionView);

impl Session {
    /// A newly created resting session without initial bindings or profile.
    pub fn new(
        id: impl Into<SessionId>,
        controller: SessionController,
        name: impl Into<String>,
        runtime: impl Into<String>,
        policy: ExecutionPolicy,
        hired_at: Millis,
    ) -> Session {
        Session {
            id: id.into(),
            controller,
            role: match controller {
                SessionController::Daemon => Some(AgentRole::Orchestrator),
                SessionController::IssueBoard | SessionController::Channel => Some(AgentRole::Worker),
                SessionController::User => None,
            },
            subject: None,
            mode: Some(if controller == SessionController::IssueBoard {
                SessionMode::Execute
            } else if controller == SessionController::Daemon {
                SessionMode::Daemon
            } else {
                SessionMode::Interactive
            }),
            name: name.into(),
            profile: None,
            runtime: runtime.into(),
            brief: String::new(),
            cwd: None,
            policy,
            bindings: vec![],
            hired_at,
            runs: 0,
            last_run: None,
            spent: None,
            subagents: None,
            tool_connections: None,
            telemetry: None,
            machine: None,
            phase: Phase::resting(),
        }
    }

    /// Attaches or updates a context binding; returns true if `self.bindings` changed.
    pub fn attach_binding(&mut self, binding: ContextRef) -> bool {
        if self.bindings.contains(&binding) {
            return false;
        }
        self.bindings.retain(|existing| !same_binding_key(existing, &binding));
        self.bindings.push(binding);
        true
    }
}

impl Phase {
    pub fn done() -> Phase {
        Phase::Done(PhaseDone {})
    }

    pub fn failed() -> Phase {
        Phase::Failed(PhaseFailed {})
    }

    pub fn resting() -> Phase {
        Phase::Resting(PhaseResting {})
    }

    pub fn working(since: Millis, action: SessionAction, label: impl Into<String>) -> Phase {
        Phase::Working(PhaseWorking {
            since,
            quiet_since: None,
            retry: None,
            doing: Doing { action, label: label.into() },
        })
    }
}

impl Fact {
    pub fn issue_changed(at: Millis, issue: Issue) -> Fact {
        Fact::IssueChanged(FactIssueChanged { at, issue })
    }

    pub fn issue_removed(at: Millis, id: impl Into<IssueId>) -> Fact {
        Fact::IssueRemoved(FactIssueRemoved { at, id: id.into() })
    }

    pub fn session_changed(at: Millis, session: Session) -> Fact {
        Fact::SessionChanged(FactSessionChanged { at, session })
    }

    pub fn session_left(at: Millis, id: impl Into<SessionId>, closed: Option<SessionClose>) -> Fact {
        Fact::SessionLeft(FactSessionLeft {
            at,
            id: id.into(),
            closed,
            merged: None,
        })
    }

    pub fn session_phase_changed(at: Millis, id: impl Into<SessionId>, phase: Phase, channel: Option<String>) -> Fact {
        Fact::SessionPhaseChanged(FactSessionPhaseChanged {
            at,
            id: id.into(),
            phase,
            channel,
            spent: None,
            brief: None,
        })
    }

    pub fn runtime_inbox_changed(at: Millis, items: Vec<InboxItem>) -> Fact {
        Fact::RuntimeInboxChanged(FactRuntimeInboxChanged { at, items })
    }

    pub fn machine_changed(at: Millis, machine: Machine) -> Fact {
        Fact::MachineChanged(FactMachineChanged { at, machine })
    }

    pub fn machine_removed(at: Millis, id: impl Into<String>) -> Fact {
        Fact::MachineRemoved(FactMachineRemoved { at, id: id.into() })
    }

    /// When it happened.
    pub fn at(&self) -> Millis {
        match self {
            Fact::CallChanged(f) => f.at,
            Fact::SessionToolChanged(f) => f.at,
            Fact::SessionToolsReset(f) => f.at,
            Fact::SessionSubagentsChanged(f) => f.at,
            Fact::SessionPhaseChanged(f) => f.at,
            Fact::MessageChanged(f) => f.at,
            Fact::ChannelChanged(f) => f.at,
            Fact::UserMentionsChanged(f) => f.at,
            Fact::SessionChanged(f) => f.at,
            Fact::SessionReported(f) => f.at,
            Fact::SessionLeft(f) => f.at,
            Fact::ProgressChanged(f) => f.at,
            Fact::IssueChanged(f) => f.at,
            Fact::IssueRemoved(f) => f.at,
            Fact::ChannelRemoved(f) => f.at,
            Fact::CronChanged(f) => f.at,
            Fact::CronRemoved(f) => f.at,
            Fact::ConnectorChanged(f) => f.at,
            Fact::MachineChanged(f) => f.at,
            Fact::MachineRemoved(f) => f.at,
            Fact::MediaChanged(f) => f.at,
            Fact::RuntimeInboxChanged(f) => f.at,
        }
    }
}

/// A new issue's priority when none is said.
impl Default for Priority {
    fn default() -> Self {
        Priority::Medium
    }
}

/// A new issue delivers a change unless it says otherwise.
impl Default for Deliverable {
    fn default() -> Self {
        Deliverable::Change
    }
}

crate::wire_enum! {
    /// What an acceptance table row is: a standard set before dispatch, a standard added after it, or a review finding.
    pub enum AcceptanceRowKind {
        Standard => "standard",
        Supplement => "supplement",
        Finding => "finding",
    }
}

impl AcceptanceRowKind {
    pub fn parse(raw: &str) -> Option<Self> {
        Self::from_wire(raw.trim())
    }
}

crate::wire_enum! {
    /// How an acceptance row is verified.
    pub enum VerifyMethod {
        Test => "test",
        Vdp => "vdp",
        Manual => "manual",
    }
}

/// One row of an acceptance table, read for briefs, rubrics and tools.
#[derive(Debug, Clone, PartialEq)]
pub struct AcceptanceRow {
    pub id: String,
    pub standard: String,
    pub kind: AcceptanceRowKind,
    pub method: Option<String>,
    pub result: AcceptanceResult,
    pub proof: String,
    pub compare: Vec<ComparePair>,
}

fn validate_compare_image(img: &CompareImage) -> bool {
    if img.attachment.as_ref().is_some_and(String::is_empty) {
        return false;
    }
    if img.url.as_ref().is_some_and(String::is_empty) {
        return false;
    }
    img.attachment.as_ref().is_some_and(|s| !s.is_empty()) || img.url.as_ref().is_some_and(|s| !s.is_empty())
}

fn validate_compare_annotation(ann: &CompareAnnotation) -> bool {
    ann.n > 0 && ann.rect.iter().all(|v| v.is_finite() && (0.0..=1.0).contains(v))
}

/// Parses and validates raw JSON from a fenced `compare` block; returns `None` on malformed input.
pub fn parse_compare_spec(raw: &str) -> Option<CompareSpec> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return None;
    }
    let spec: CompareSpec = serde_json::from_str(trimmed).ok()?;
    if spec.before.is_none() && spec.after.is_none() && spec.image.is_none() {
        return None;
    }
    if let Some(before) = &spec.before
        && !validate_compare_image(before)
    {
        return None;
    }
    if let Some(after) = &spec.after
        && !validate_compare_image(after)
    {
        return None;
    }
    if let Some(image) = &spec.image
        && !validate_compare_image(image)
    {
        return None;
    }
    if let Some(annotations) = &spec.annotations
        && !annotations.iter().all(validate_compare_annotation)
    {
        return None;
    }
    Some(spec)
}

/// Maximum byte size of an uploaded or fetched attachment (`25 MiB`).
pub const ATTACHMENT_MAX: usize = 25 * 1024 * 1024;

pub const MOSS: &str = "https://api.mosi.cn/v1";

impl ProviderConnectionAdapter {
    /// Canonical default API base URL for each provider adapter (SSOT for both Rust server and generated TS).
    pub const fn default_base_url(self) -> &'static str {
        match self {
            Self::DeepSeek => "https://api.deepseek.com",
            Self::MiniMax => "https://api.minimaxi.com/v1",
            Self::Moss => MOSS,
            Self::Kimi => "https://api.moonshot.cn/v1",
            Self::OpenRouter => "https://openrouter.ai/api/v1",
            Self::Qwen => "https://dashscope.aliyuncs.com/compatible-mode/v1",
            Self::Zhipu => "https://open.bigmodel.cn/api/paas/v4",
            Self::SiliconFlow => "https://api.siliconflow.cn/v1",
            Self::Doubao => "https://ark.cn-beijing.volces.com/api/v3",
            Self::OpenAi => "https://api.openai.com/v1",
            Self::Anthropic => "https://api.anthropic.com/v1",
            Self::Gemini => "https://generativelanguage.googleapis.com/v1beta",
            Self::Grok => "https://api.x.ai/v1",
            Self::CustomOpenAi => "https://api.openai.com/v1",
        }
    }
}
pub const IMAGE_MODELS: [&str; 4] = [
    "moss-image-base-1.0",
    "moss-image-sft-1.0",
    "moss-image-base-1.0-2026-10-09",
    "moss-image-sft-1.0-2026-10-09",
];
pub const LIVE_MODELS: [&str; 2] = ["moss-live-1.0", "moss-live-1.0-2026-11-02"];
pub const SPEAKERS_MODELS: [&str; 2] = ["moss-ttsd-1.0", "moss-ttsd-1.0-2026-03-20"];
pub const SPEECH_MODELS: [&str; 6] = [
    "moss-tts-2.0-flash-preview",
    "moss-tts-2.0-flash-preview-2026-11-04",
    "moss-tts-1.5-flash",
    "moss-tts-1.5-flash-2026-06-26",
    "moss-tts-1.0-pro",
    "moss-tts-1.0-pro-2026-02-07",
];
pub const TRANSCRIPTION_MODELS: [&str; 3] = [
    "moss-transcribe-diarize-pro",
    "moss-transcribe-diarize-pro-2026-07-03",
    "moss-transcribe-diarize-flash-2026-09-02",
];
pub const UNDERSTANDING_MODELS: [&str; 2] = ["moss-vl-1.0", "moss-vl-1.0-2026-07-08"];
pub const VISION_MODELS: [&str; 2] = ["moss-vl-realtime-1.0", "moss-vl-realtime-1.0-2026-09-09"];
pub const VOICE_DESIGN_MODELS: [&str; 2] = ["moss-voice-generator-1.0", "moss-voice-generator-1.0-2026-07-22"];

/// One scene's resolved account: the connection, its revision, model, and API key.
#[derive(Debug, Clone)]
pub struct SceneAccount {
    pub connection: String,
    pub revision: i64,
    pub model: String,
    pub key: Secret,
}

/// Persisted row representation of a `media_job` record.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct MediaJobRow {
    pub id: String,
    pub kind: String,
    pub phase: String,
    pub data: String,
    pub created_at: i64,
    pub updated_at: i64,
}
