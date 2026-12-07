use std::path::{Path, PathBuf};
use std::time::Duration;

use v_oar::PermissionMode;
use vibevalley_protocol::{ApiError, Outcome};

use super::host::RuntimeBoxFuture;

/// Narrow read-only repository lookup port for `runtime`.
pub trait WorkspaceRepoResolver: Send + Sync + 'static {
    fn root(&self) -> &Path;
    fn origin_url<'a>(&'a self, name: &'a str) -> RuntimeBoxFuture<'a, Option<String>>;
    fn house_rules<'a>(&'a self) -> RuntimeBoxFuture<'a, String>;
    fn infer_name_for_dir<'a>(&'a self, dir: &'a Path) -> RuntimeBoxFuture<'a, Option<String>>;
    fn exists<'a>(&'a self, name: &'a str) -> RuntimeBoxFuture<'a, bool>;
}

/// Errors returned by [`super::Runtime`].
#[derive(Debug, thiserror::Error)]
pub enum RuntimeError {
    #[error("durable: {0}")]
    Durable(#[from] v_agent::durable::Error),
    #[error("agent: {0}")]
    Agent(#[from] v_oar::AgentError),
    #[error("store: {0}")]
    Store(String),
    #[error("{0}")]
    Other(String),
    /// A refusal already worded for the endpoint (from a [`super::SessionDriver`]).
    #[error("{}", .0.message)]
    Api(ApiError),
}

impl RuntimeError {
    pub fn store(err: impl std::fmt::Display) -> Self {
        Self::Store(err.to_string())
    }
}

impl From<ApiError> for RuntimeError {
    fn from(err: ApiError) -> Self {
        Self::Api(err)
    }
}

impl v_core::core::fault::Reportable for RuntimeError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        use v_core::core::fault::ErrorClass;
        match self {
            Self::Api(api) => ErrorClass::from_http_status(api.biz_code.meta().status),
            Self::Durable(_) | Self::Agent(_) | Self::Store(_) | Self::Other(_) => ErrorClass::Internal,
        }
    }
}

pub type Result<T> = std::result::Result<T, RuntimeError>;

/// Configuration for the execution runtime and concurrency limits.
#[derive(Clone)]
pub struct RuntimeConfig {
    /// Sessions working at once in the whole workspace.
    pub space_limit: usize,
    /// Sessions working at once per repository (0: no limit of its own).
    pub per_repo: usize,
    /// Where agent reports and runtime scratch data go (`<home>/issues`).
    pub data_dir: PathBuf,
    /// Canonical directory for `oar-voyage/3` JSONL trajectory records (`<home>/records`).
    pub records_dir: PathBuf,
    /// What agents may do without asking. The workflow runs unattended, so
    /// the default does not ask.
    pub permission: PermissionMode,
    pub model: Option<String>,
    /// A working session with no event for this long is quiet.
    pub quiet_after: Duration,
    /// Where repos live by name (`<work root>/repos`).
    pub repos_dir: Option<PathBuf>,
    /// Shared repository manager for resolving mounted external repos and symlinks.
    pub repo: Option<std::sync::Arc<dyn WorkspaceRepoResolver>>,
}

impl std::fmt::Debug for RuntimeConfig {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("RuntimeConfig")
            .field("space_limit", &self.space_limit)
            .field("per_repo", &self.per_repo)
            .field("data_dir", &self.data_dir)
            .field("records_dir", &self.records_dir)
            .field("permission", &self.permission)
            .field("model", &self.model)
            .field("quiet_after", &self.quiet_after)
            .field("repos_dir", &self.repos_dir)
            .field("repo", &self.repo.as_ref().map(|r| r.root()))
            .finish()
    }
}

impl RuntimeConfig {
    pub fn under(dir: &Path) -> RuntimeConfig {
        RuntimeConfig {
            space_limit: 6,
            per_repo: 3,
            data_dir: dir.join(vibevalley_env::home::ISSUES_DIR),
            records_dir: vibevalley_env::home::records_dir(dir),
            permission: PermissionMode::Bypass,
            model: None,
            quiet_after: Duration::from_secs(240),
            repos_dir: None,
            repo: None,
        }
    }

    /// Next to the store.
    pub fn beside(store_path: &Path) -> RuntimeConfig {
        RuntimeConfig::under(store_path.parent().unwrap_or(Path::new(".")))
    }
}

pub(crate) fn io(e: std::io::Error) -> RuntimeError {
    RuntimeError::Other(e.to_string())
}

/// What a session's work log is told.
#[derive(Debug, Clone)]
pub enum Step {
    /// A round starts (`runStarted`).
    RunStarted { run: String },
    /// The round ends with `outcome` (`runEnded`).
    RunEnded { run: String, outcome: Outcome },
    /// Words sent to the agent (`asked`), with the attachment ids of the images sent along.
    Asked {
        text: String,
        attachments: Vec<String>,
        /// The client's key for the message (`SessionSendInput.send_key`); only a workspace send has one.
        send_key: Option<String>,
    },
    /// What the agent did.
    Agent(v_oar::Event),
    /// Pre-normalized tool call start so `(action, detail)` is extracted once at ingress.
    ToolStarted {
        call: String,
        name: String,
        action: vibevalley_protocol::ToolAction,
        detail: String,
        input: Option<String>,
        from: Vec<String>,
    },
    /// Images a finished tool call `call` (of the agent at `from`) returned, kept as attachments.
    ToolImages {
        call: String,
        from: Vec<String>,
        attachments: Vec<String>,
    },
}

/// What opening found that callers (e.g. `issue::Board`) must still settle.
#[derive(Default)]
pub struct Opened {
    /// Sessions and their interrupted runs for the work log.
    pub interrupted: Vec<(String, String)>,
    pub recoverable: Vec<String>,
    /// Drafting sessions cut short.
    pub drafts: Vec<String>,
}
