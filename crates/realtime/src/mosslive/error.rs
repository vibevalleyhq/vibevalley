//! Error types and stable error codes for the MOSS Live client delegation SDK.
//!
//! Error codes mirror `@mossai/mosslive` so host logs, telemetry, and contract
//! tests speak the exact same failure taxonomy.

use std::fmt;

/// Closed taxonomy of MOSS Live delegation SDK failure codes.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum LiveErrorCode {
    InvalidConcurrency,
    InvalidQueue,
    InvalidTimeout,
    InvalidCancelGrace,
    InvalidAckTimeout,
    InvalidProgressLimit,
    InvalidPendingCapacity,
    InvalidTaskCapacity,
    InvalidConnectTimeout,
    OutputMustBe1To2000Characters,
    InvalidPublicProgress,
    TaskCancelled,
    ExecutionTimeout,
    CancellationUnconfirmed,
    DeliveryCapacity,
    DeliveryUnconfirmed,
    DeliveryFailed,
    DeliveryRejected,
    ExecutorFailed,
    InvalidEvent,
    InvalidPublicEvent,
    ClientDelegationRequired,
    SessionChanged,
    SessionNotAttached,
    InvalidDelegation,
    InvalidContext,
    DelegationConflict,
    SessionTaskCapacity,
    ConnectionClosed,
    ConnectionFailed,
    SendFailed,
    PublicWssUrlRequired,
    ApiKeyRequired,
    AttachTimeout,
    AttachRejected,
}

impl LiveErrorCode {
    /// Wire/SDK identifier matching `@mossai/mosslive` (`error.code`).
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::InvalidConcurrency => "INVALID_CONCURRENCY",
            Self::InvalidQueue => "INVALID_QUEUE",
            Self::InvalidTimeout => "INVALID_TIMEOUT",
            Self::InvalidCancelGrace => "INVALID_CANCEL_GRACE",
            Self::InvalidAckTimeout => "INVALID_ACK_TIMEOUT",
            Self::InvalidProgressLimit => "INVALID_PROGRESS_LIMIT",
            Self::InvalidPendingCapacity => "INVALID_PENDING_CAPACITY",
            Self::InvalidTaskCapacity => "INVALID_TASK_CAPACITY",
            Self::InvalidConnectTimeout => "INVALID_CONNECT_TIMEOUT",
            Self::OutputMustBe1To2000Characters => "OUTPUT_MUST_BE_1_TO_2000_CHARACTERS",
            Self::InvalidPublicProgress => "INVALID_PUBLIC_PROGRESS",
            Self::TaskCancelled => "TASK_CANCELLED",
            Self::ExecutionTimeout => "EXECUTION_TIMEOUT",
            Self::CancellationUnconfirmed => "CANCELLATION_UNCONFIRMED",
            Self::DeliveryCapacity => "DELIVERY_CAPACITY",
            Self::DeliveryUnconfirmed => "DELIVERY_UNCONFIRMED",
            Self::DeliveryFailed => "DELIVERY_FAILED",
            Self::DeliveryRejected => "DELIVERY_REJECTED",
            Self::ExecutorFailed => "EXECUTOR_FAILED",
            Self::InvalidEvent => "INVALID_EVENT",
            Self::InvalidPublicEvent => "INVALID_PUBLIC_EVENT",
            Self::ClientDelegationRequired => "CLIENT_DELEGATION_REQUIRED",
            Self::SessionChanged => "SESSION_CHANGED",
            Self::SessionNotAttached => "SESSION_NOT_ATTACHED",
            Self::InvalidDelegation => "INVALID_DELEGATION",
            Self::InvalidContext => "INVALID_CONTEXT",
            Self::DelegationConflict => "DELEGATION_CONFLICT",
            Self::SessionTaskCapacity => "SESSION_TASK_CAPACITY",
            Self::ConnectionClosed => "CONNECTION_CLOSED",
            Self::ConnectionFailed => "CONNECTION_FAILED",
            Self::SendFailed => "SEND_FAILED",
            Self::PublicWssUrlRequired => "PUBLIC_WSS_URL_REQUIRED",
            Self::ApiKeyRequired => "API_KEY_REQUIRED",
            Self::AttachTimeout => "ATTACH_TIMEOUT",
            Self::AttachRejected => "ATTACH_REJECTED",
        }
    }
}

impl fmt::Display for LiveErrorCode {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Structured error returned by the MOSS Live delegation bridge and connection helpers.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub struct LiveError {
    code: LiveErrorCode,
    detail: Option<String>,
}

impl LiveError {
    pub const fn new(code: LiveErrorCode) -> Self {
        Self { code, detail: None }
    }

    pub fn with_detail(code: LiveErrorCode, detail: impl Into<String>) -> Self {
        Self {
            code,
            detail: Some(detail.into()),
        }
    }

    pub const fn code(&self) -> LiveErrorCode {
        self.code
    }

    pub const fn code_str(&self) -> &'static str {
        self.code.as_str()
    }

    pub fn detail(&self) -> Option<&str> {
        self.detail.as_deref()
    }
}

impl fmt::Display for LiveError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match &self.detail {
            Some(detail) if !detail.is_empty() => write!(f, "{}: {detail}", self.code),
            _ => f.write_str(self.code.as_str()),
        }
    }
}
