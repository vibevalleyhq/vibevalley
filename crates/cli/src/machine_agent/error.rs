use std::fmt;
use std::path::PathBuf;

use v_core::core::fault::{ErrorClass, Reportable};
use v_oar::AgentError;

/// Typed domain errors for the outbound machine execution daemon (`vibevalley machine up`).
#[derive(Debug)]
pub enum MachineAgentError {
    EmptyIdentifier,
    InvalidPathIdentifier(String),
    PathOutsideBase {
        target: PathBuf,
        base: PathBuf,
    },
    WorkdirTraversal(String),
    IoContext {
        action: &'static str,
        path: PathBuf,
        source: std::io::Error,
    },
    McpProxyBind(std::io::Error),
    McpProxyLocalAddr(std::io::Error),
    Io(std::io::Error),
    Json(serde_json::Error),
    Oar(AgentError),
}

impl fmt::Display for MachineAgentError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptyIdentifier => f.write_str("identifier must not be empty"),
            Self::InvalidPathIdentifier(raw) => write!(f, "invalid path identifier `{raw}`"),
            Self::PathOutsideBase { target, base } => {
                write!(
                    f,
                    "refusing to operate on `{}`: path must be strictly inside `{}`",
                    target.display(),
                    base.display()
                )
            }
            Self::WorkdirTraversal(dir) => write!(f, "relative workdir `{dir}` must not traverse outside --workdir"),
            Self::IoContext { action, path, source } => write!(f, "{action} {}: {source}", path.display()),
            Self::McpProxyBind(source) => write!(f, "failed to bind local MCP proxy: {source}"),
            Self::McpProxyLocalAddr(source) => write!(f, "failed to read local MCP proxy address: {source}"),
            Self::Io(source) => write!(f, "io error: {source}"),
            Self::Json(source) => write!(f, "json error: {source}"),
            Self::Oar(source) => write!(f, "{source}"),
        }
    }
}

impl std::error::Error for MachineAgentError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::IoContext { source, .. } | Self::McpProxyBind(source) | Self::McpProxyLocalAddr(source) | Self::Io(source) => Some(source),
            Self::Json(source) => Some(source),
            Self::Oar(source) => Some(source),
            Self::EmptyIdentifier | Self::InvalidPathIdentifier(_) | Self::PathOutsideBase { .. } | Self::WorkdirTraversal(_) => None,
        }
    }
}

impl From<std::io::Error> for MachineAgentError {
    fn from(source: std::io::Error) -> Self {
        Self::Io(source)
    }
}

impl From<serde_json::Error> for MachineAgentError {
    fn from(source: serde_json::Error) -> Self {
        Self::Json(source)
    }
}

impl From<AgentError> for MachineAgentError {
    fn from(source: AgentError) -> Self {
        Self::Oar(source)
    }
}

impl Reportable for MachineAgentError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::EmptyIdentifier | Self::InvalidPathIdentifier(_) | Self::PathOutsideBase { .. } | Self::WorkdirTraversal(_) | Self::Json(_) => {
                ErrorClass::InvalidInput
            }
            Self::Oar(AgentError::UnknownRuntime(_) | AgentError::Unsupported { .. } | AgentError::Rejected(_)) => ErrorClass::InvalidInput,
            Self::Oar(AgentError::NotAvailable(_)) => ErrorClass::Unavailable,
            Self::Oar(AgentError::Io(_) | AgentError::Protocol(_))
            | Self::IoContext { .. }
            | Self::McpProxyBind(_)
            | Self::McpProxyLocalAddr(_)
            | Self::Io(_) => ErrorClass::Internal,
        }
    }
}
