use std::path::Path;
use std::sync::Arc;

use serde_json::Value;
use v_core::core::fault::{ErrorClass, Reportable};

use crate::ai::CancelToken;
use crate::ai::types::ToolSpec;
use crate::durable::{Scheduler, Store};
use v_oar::BoxFuture;

#[derive(Debug, thiserror::Error)]
pub enum ToolError {
    #[error("aborted by the user")]
    Cancelled,
    #[error("{0}")]
    InvalidInput(String),
    #[error("{0}")]
    NotFound(String),
    #[error("{0}")]
    PermissionDenied(String),
    #[error("{0}")]
    Execution(String),
    #[error(transparent)]
    Io(#[from] std::io::Error),
    #[error("{path}: {source}")]
    PathIo {
        path: String,
        #[source]
        source: std::io::Error,
    },
    #[error("workspace root error: {0}")]
    WorkspaceRoot(#[source] v_core::fs::RootedPathError),
    #[error("path '{path}' rejected: {source}")]
    PathRejected {
        path: String,
        #[source]
        source: v_core::fs::RootedPathError,
    },
    #[error(transparent)]
    Json(#[from] serde_json::Error),
    #[error("{context}: {source}")]
    JsonContext {
        context: &'static str,
        #[source]
        source: serde_json::Error,
    },
    #[error(transparent)]
    Http(#[from] v_net::http::HttpError),
    #[error("{context}: {source}")]
    HttpContext {
        context: &'static str,
        #[source]
        source: v_net::http::HttpError,
    },
    #[error("fetch failed: {0}")]
    Download(#[from] v_net::net::outbound::PublicDownloadError),
    #[error("invalid regex: {0}")]
    Regex(#[from] regex::Error),
    #[error("{context}: {source}")]
    Glob {
        context: &'static str,
        #[source]
        source: globset::Error,
    },
    #[error("invalid URL: {0}")]
    Url(#[from] url::ParseError),
    #[error(transparent)]
    Durable(#[from] crate::durable::Error),
    #[error(transparent)]
    Oar(#[from] v_oar::AgentError),
    #[error("failed to steer OAR session: {0}")]
    OarSteer(#[source] v_oar::AgentError),
}

impl ToolError {
    pub fn invalid_input(msg: impl Into<String>) -> Self {
        Self::InvalidInput(msg.into())
    }

    pub fn not_found(msg: impl Into<String>) -> Self {
        Self::NotFound(msg.into())
    }

    pub fn permission_denied(msg: impl Into<String>) -> Self {
        Self::PermissionDenied(msg.into())
    }

    pub fn execution(msg: impl Into<String>) -> Self {
        Self::Execution(msg.into())
    }

    pub fn path_io(path: impl AsRef<Path>, source: std::io::Error) -> Self {
        Self::PathIo {
            path: path.as_ref().display().to_string(),
            source,
        }
    }

    pub fn is_cancelled(&self) -> bool {
        matches!(self, Self::Cancelled | Self::Http(v_net::http::HttpError::Cancelled))
    }

    pub(crate) fn from_http(context: &'static str, err: v_net::http::HttpError) -> Self {
        if matches!(err, v_net::http::HttpError::Cancelled) {
            Self::Cancelled
        } else {
            Self::HttpContext { context, source: err }
        }
    }
}

impl Reportable for ToolError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Cancelled => ErrorClass::Unavailable,
            Self::InvalidInput(_)
            | Self::Json(_)
            | Self::JsonContext { .. }
            | Self::Regex(_)
            | Self::Glob { .. }
            | Self::Url(_)
            | Self::PathRejected { .. } => ErrorClass::InvalidInput,
            Self::NotFound(_) => ErrorClass::NotFound,
            Self::PermissionDenied(_) => ErrorClass::Forbidden,
            Self::Http(err) | Self::HttpContext { source: err, .. } => err.error_class(),
            Self::Download(err) => err.error_class(),
            Self::Io(err) | Self::PathIo { source: err, .. } => ErrorClass::from_io_kind(err.kind()),
            Self::WorkspaceRoot(_) | Self::Durable(_) | Self::Oar(_) | Self::OarSteer(_) | Self::Execution(_) => ErrorClass::Internal,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ReplayPolicy {
    Safe,
    Unsafe,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ToolUpdate {
    pub text: String,
}

#[derive(Clone)]
pub struct ToolContext {
    pub cancel: CancelToken,
    pub on_update: Option<Arc<dyn Fn(ToolUpdate) + Send + Sync>>,
    pub conversation_id: String,
    pub task_id: String,
    pub store: Option<Store>,
    pub scheduler: Option<Scheduler>,
}

impl std::fmt::Debug for ToolContext {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("ToolContext")
            .field("cancel", &self.cancel.is_cancelled())
            .field("has_on_update", &self.on_update.is_some())
            .field("conversation_id", &self.conversation_id)
            .field("task_id", &self.task_id)
            .field("has_store", &self.store.is_some())
            .field("has_scheduler", &self.scheduler.is_some())
            .finish()
    }
}

impl Default for ToolContext {
    fn default() -> Self {
        Self::background()
    }
}

impl ToolContext {
    pub fn background() -> Self {
        Self {
            cancel: CancelToken::never(),
            on_update: None,
            conversation_id: String::new(),
            task_id: String::new(),
            store: None,
            scheduler: None,
        }
    }

    pub fn with_cancel(cancel: CancelToken) -> Self {
        Self { cancel, ..Self::background() }
    }

    pub fn emit_update(&self, text: impl Into<String>) {
        if let Some(cb) = &self.on_update {
            cb(ToolUpdate { text: text.into() });
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ToolOutput {
    pub text: String,
    pub is_error: bool,
}

impl ToolOutput {
    pub fn ok(text: impl Into<String>) -> Self {
        Self {
            text: text.into(),
            is_error: false,
        }
    }

    pub fn error(text: impl Into<String>) -> Self {
        Self {
            text: text.into(),
            is_error: true,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TypedToolOutput<D = Value> {
    pub text: String,
    pub details: Option<D>,
    pub is_error: bool,
}

impl<D> TypedToolOutput<D> {
    pub fn ok(text: impl Into<String>) -> Self {
        Self {
            text: text.into(),
            details: None,
            is_error: false,
        }
    }

    pub fn ok_with(text: impl Into<String>, details: D) -> Self {
        Self {
            text: text.into(),
            details: Some(details),
            is_error: false,
        }
    }

    pub fn error(text: impl Into<String>) -> Self {
        Self {
            text: text.into(),
            details: None,
            is_error: true,
        }
    }
}

pub trait TypedTool: Send + Sync {
    type Args: serde::de::DeserializeOwned + schemars::JsonSchema + Send + 'static;
    type Details: serde::Serialize + Send;

    fn name(&self) -> &'static str;
    fn description(&self) -> &'static str;
    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Unsafe
    }
    fn execute<'a>(&'a self, args: Self::Args, ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>>;
}

pub trait Tool: Send + Sync {
    fn spec(&self) -> ToolSpec;
    fn is_mcp(&self) -> bool {
        false
    }
    /// Safe to run again if the process died while it ran (reads only).
    fn replay_safe(&self) -> bool {
        false
    }
    fn execute<'a>(&'a self, args: &'a Value) -> BoxFuture<'a, ToolOutput>;
    fn execute_with_context<'a>(&'a self, args: &'a Value, ctx: &'a ToolContext) -> BoxFuture<'a, ToolOutput> {
        Box::pin(async move {
            if ctx.cancel.is_cancelled() {
                return ToolOutput::error("aborted by the user");
            }
            self.execute(args).await
        })
    }
}

pub struct TypedToolAdapter<T>(pub T);

pub fn typed_spec<T: TypedTool>(tool: &T) -> ToolSpec {
    ToolSpec {
        name: tool.name().to_string(),
        description: tool.description().to_string(),
        parameters: schemars::schema_for!(T::Args).to_value(),
    }
}

pub async fn typed_execute<T: TypedTool>(tool: &T, args: &Value, ctx: &ToolContext) -> ToolOutput {
    if ctx.cancel.is_cancelled() {
        return ToolOutput::error("aborted by the user");
    }
    let parsed: T::Args = match serde_json::from_value(args.clone()) {
        Ok(parsed) => parsed,
        Err(err) => {
            return ToolOutput::error(format!("invalid arguments for `{}`: {err}", tool.name()));
        }
    };
    match tool.execute(parsed, ctx).await {
        Ok(out) => ToolOutput {
            text: out.text,
            is_error: out.is_error,
        },
        Err(err) => ToolOutput::error(err.to_string()),
    }
}

impl<T: TypedTool> Tool for TypedToolAdapter<T> {
    fn spec(&self) -> ToolSpec {
        typed_spec(&self.0)
    }

    fn replay_safe(&self) -> bool {
        self.0.replay() == ReplayPolicy::Safe
    }

    fn execute<'a>(&'a self, args: &'a Value) -> BoxFuture<'a, ToolOutput> {
        Box::pin(async move {
            let ctx = ToolContext::background();
            self.execute_with_context(args, &ctx).await
        })
    }

    fn execute_with_context<'a>(&'a self, args: &'a Value, ctx: &'a ToolContext) -> BoxFuture<'a, ToolOutput> {
        Box::pin(typed_execute(&self.0, args, ctx))
    }
}
