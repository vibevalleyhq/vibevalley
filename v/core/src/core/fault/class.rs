use std::borrow::Cow;
use std::fmt;
#[cfg(feature = "rt")]
use std::io::ErrorKind;

use serde::{Deserialize, Serialize};

/// Eight orthogonal domain-agnostic error categories used across `v`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ErrorClass {
    InvalidInput,
    NotFound,
    Unauthorized,
    Forbidden,
    Conflict,
    RateLimited,
    Unavailable,
    Internal,
}

impl ErrorClass {
    pub const fn is_retryable(self) -> bool {
        matches!(self, Self::RateLimited | Self::Unavailable)
    }

    pub const fn is_server_fault(self) -> bool {
        matches!(self, Self::Unavailable | Self::Internal)
    }

    pub const fn http_status(self) -> u16 {
        match self {
            Self::InvalidInput => 400,
            Self::Unauthorized => 401,
            Self::Forbidden => 403,
            Self::NotFound => 404,
            Self::Conflict => 409,
            Self::RateLimited => 429,
            Self::Unavailable => 503,
            Self::Internal => 500,
        }
    }

    pub const fn from_http_status(status: u16) -> Self {
        match status {
            400 | 413 | 422 => Self::InvalidInput,
            401 => Self::Unauthorized,
            403 => Self::Forbidden,
            404 => Self::NotFound,
            409 => Self::Conflict,
            429 => Self::RateLimited,
            502..=504 => Self::Unavailable,
            _ => Self::Internal,
        }
    }

    pub fn from_io_kind(kind: std::io::ErrorKind) -> Self {
        Self::from(kind)
    }
}

crate::mirror_enum!(
    impl From<std::io::ErrorKind> for ErrorClass {
        NotFound, InvalidInput
    }
    extra {
        std::io::ErrorKind::PermissionDenied => ErrorClass::Forbidden,
        _ => ErrorClass::Internal,
    }
);

/// Uniform error classification and wire-rendering contract across `v` and domain crates.
pub trait Reportable: std::error::Error + Send + Sync + 'static {
    /// Domain-agnostic error class driving HTTP status, retryability, and reporting.
    fn error_class(&self) -> ErrorClass;

    /// Whether this error represents an operational fault worth logging when surfaced.
    fn should_report(&self) -> bool {
        self.error_class().is_server_fault()
    }

    /// Optional retry-after hint in milliseconds for rate-limited or transient failures.
    fn retry_after_ms(&self) -> Option<u64> {
        None
    }

    /// Client-facing message suitable for API/UI wire envelopes.
    fn client_message(&self) -> Cow<'_, str> {
        Cow::Owned(self.to_string())
    }

    /// Renders this error into a serializable [`WireError`] envelope.
    fn to_wire(&self) -> WireError {
        let wire = WireError::new(self.error_class(), self.client_message().into_owned());
        match self.retry_after_ms() {
            Some(ms) => wire.with_retry_after_ms(ms),
            None => wire,
        }
    }
}

/// Lightweight serializable error envelope carrying an [`ErrorClass`] and message.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct WireError {
    pub class: ErrorClass,
    pub message: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub retry_after_ms: Option<u64>,
}

impl WireError {
    pub fn new(class: ErrorClass, message: impl Into<String>) -> Self {
        Self {
            class,
            message: message.into(),
            retry_after_ms: None,
        }
    }

    pub fn with_retry_after_ms(mut self, retry_after_ms: u64) -> Self {
        self.retry_after_ms = Some(retry_after_ms);
        self
    }
}

impl fmt::Display for WireError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{:?}: {}", self.class, self.message)
    }
}

impl std::error::Error for WireError {}

impl Reportable for WireError {
    fn error_class(&self) -> ErrorClass {
        self.class
    }

    fn retry_after_ms(&self) -> Option<u64> {
        self.retry_after_ms
    }

    fn client_message(&self) -> Cow<'_, str> {
        Cow::Borrowed(self.message.as_str())
    }
}

#[cfg(feature = "rt")]
impl Reportable for crate::task::CronError {
    fn error_class(&self) -> ErrorClass {
        ErrorClass::InvalidInput
    }
}

#[cfg(feature = "rt")]
impl Reportable for crate::queue::OutboxError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::InvalidTableName(_) => ErrorClass::InvalidInput,
            Self::Store(_) => ErrorClass::Internal,
        }
    }
}

#[cfg(feature = "rt")]
impl Reportable for crate::fs::FsJsonError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Io { source, .. } if source.kind() == ErrorKind::NotFound => ErrorClass::NotFound,
            Self::Io { .. } | Self::Json { .. } => ErrorClass::Internal,
        }
    }
}

#[cfg(feature = "rt")]
impl Reportable for crate::process::ProcessError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Timeout { .. } | Self::Cancelled { .. } => ErrorClass::Unavailable,
            Self::Spawn { source, .. } if source.kind() == ErrorKind::NotFound => ErrorClass::NotFound,
            Self::Spawn { .. } | Self::Io { .. } | Self::Failed { .. } => ErrorClass::Internal,
        }
    }
}

#[cfg(feature = "rt")]
impl Reportable for crate::storage::StorageError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::InvalidKey { .. } | Self::Config(_) => ErrorClass::InvalidInput,
            Self::Http { status, .. } => ErrorClass::from_http_status(*status),
            Self::Transport(_) => ErrorClass::Unavailable,
            Self::Io(_) | Self::Protocol(_) => ErrorClass::Internal,
        }
    }
}

#[cfg(feature = "rt")]
impl Reportable for crate::storage::CasError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::HashMismatch { .. } | Self::SizeMismatch { .. } => ErrorClass::InvalidInput,
            Self::Io(_) => ErrorClass::Internal,
        }
    }
}

#[cfg(feature = "rt")]
impl Reportable for crate::storage::StageError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Empty | Self::TooLarge { .. } | Self::SizeMismatch { .. } | Self::Rejected(_) => ErrorClass::InvalidInput,
            Self::Timeout => ErrorClass::Unavailable,
            Self::Read(_) | Self::Io(_) => ErrorClass::Internal,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn error_class_retryability_and_http_mapping() {
        assert!(ErrorClass::RateLimited.is_retryable());
        assert!(ErrorClass::Unavailable.is_retryable());
        assert!(!ErrorClass::InvalidInput.is_retryable());
        assert!(!ErrorClass::Forbidden.is_server_fault());
        assert!(ErrorClass::Internal.is_server_fault());
        assert!(ErrorClass::Unavailable.is_server_fault());
        assert_eq!(ErrorClass::Forbidden.http_status(), 403);
        assert_eq!(ErrorClass::Conflict.http_status(), 409);
        assert_eq!(ErrorClass::from_http_status(403), ErrorClass::Forbidden);
        assert_eq!(ErrorClass::from_http_status(429), ErrorClass::RateLimited);
        assert_eq!(ErrorClass::from_http_status(503), ErrorClass::Unavailable);

        let err = WireError::new(ErrorClass::RateLimited, "slow down").with_retry_after_ms(1500);
        assert_eq!(err.retry_after_ms, Some(1500));
        assert!(err.to_string().contains("slow down"));
        assert_eq!(err.to_wire(), err);
        assert!(!err.should_report());
    }

    #[test]
    fn kit_errors_implement_reportable() {
        let cron = crate::task::CronError::WrongFieldCount;
        assert_eq!(cron.error_class(), ErrorClass::InvalidInput);
        assert!(!cron.should_report());

        let outbox = crate::queue::OutboxError::Store("disk full".into());
        assert_eq!(outbox.error_class(), ErrorClass::Internal);
        assert!(outbox.should_report());

        let wire = outbox.to_wire();
        assert_eq!(wire.class, ErrorClass::Internal);
        assert!(wire.message.contains("disk full"));
    }
}
