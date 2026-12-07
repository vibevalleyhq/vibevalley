//! MOSS failures: the HTTP error envelope with its closed code set, transport failures,
//! and requests refused locally because they break a documented limit.

use std::fmt;

use serde::Deserialize;

/// Closed vendor code set with aliases; a code MOSS adds later lands in `Unknown` instead of failing the decode.
macro_rules! codes {
    (@first $first:literal $(, $rest:literal)*) => { $first };
    ($(#[$doc:meta])* $name:ident { $($variant:ident => [$($id:literal),+]),+ $(,)? }) => {
        $(#[$doc])*
        #[derive(Debug, Clone, PartialEq, Eq)]
        pub enum $name {
            $($variant,)+
            Unknown(String),
        }

        impl $name {
            pub fn parse(raw: &str) -> Self {
                match raw {
                    $($($id)|+ => Self::$variant,)+
                    other => Self::Unknown(other.to_owned()),
                }
            }

            pub fn as_str(&self) -> &str {
                match self {
                    $(Self::$variant => codes!(@first $($id),+),)+
                    Self::Unknown(raw) => raw,
                }
            }
        }

        impl std::fmt::Display for $name {
            fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                f.write_str(self.as_str())
            }
        }

        impl<'de> serde::Deserialize<'de> for $name {
            fn deserialize<D: serde::Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
                Ok(Self::parse(&String::deserialize(d)?))
            }
        }
    };
}
pub(crate) use codes;

codes! {
    /// `error.code` (or `error.type` when the code is absent) of a failed HTTP call.
    ErrorCode {
        InvalidRequest => ["invalid_request_error", "invalid_request"],
        MissingRequiredField => ["missing_required_field"],
        InvalidFieldValue => ["invalid_field_value"],
        InvalidRange => ["invalid_range"],
        UnsupportedResponseFormat => ["unsupported_response_format"],
        UnsupportedFeatureForModel => ["unsupported_feature_for_model"],
        InvalidUrl => ["invalid_url"],
        UrlNotAllowed => ["url_not_allowed"],
        UnsupportedStream => ["unsupported_stream"],
        UnsupportedForStream => ["unsupported_for_stream"],
        UnsupportedWithAsync => ["unsupported_with_async"],
        UnsupportedWithWebhook => ["unsupported_with_webhook"],
        InvalidInputSource => ["invalid_input_source"],
        InvalidKeyterms => ["invalid_keyterms"],
        Authentication => ["authentication_error"],
        Permission => ["permission_error"],
        SafetyBlocked => ["safety_guardrail_blocked"],
        InsufficientCredits => ["insufficient_credits", "billing_error"],
        NotFound => ["not_found_error"],
        VoiceNotFound => ["voice_not_found"],
        TaskNotFound => ["task_not_found"],
        Conflict => ["conflict_error"],
        RateLimited => ["rate_limit_exceeded", "rate_limit_error"],
        ConcurrencyLimited => ["concurrency_limit_exceeded"],
        Internal => ["internal"],
        Upstream => ["upstream"],
        Service => ["service"],
        Timeout => ["timeout"],
    }
}

impl ErrorCode {
    fn of_status(status: u16) -> Self {
        match status {
            400 => Self::InvalidRequest,
            401 => Self::Authentication,
            402 => Self::InsufficientCredits,
            403 => Self::Permission,
            404 => Self::NotFound,
            409 => Self::Conflict,
            429 => Self::RateLimited,
            500 => Self::Internal,
            502 => Self::Upstream,
            503 => Self::Service,
            504 => Self::Timeout,
            other => Self::Unknown(format!("http_{other}")),
        }
    }
}

/// A non-2xx MOSS answer.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MossApiError {
    pub status: u16,
    pub code: ErrorCode,
    pub message: String,
    pub param: Option<String>,
}

#[derive(Deserialize)]
struct Envelope {
    error: Option<Detail>,
}

#[derive(Deserialize)]
struct Detail {
    #[serde(default)]
    code: Option<String>,
    #[serde(default, rename = "type")]
    kind: Option<String>,
    #[serde(default)]
    message: Option<String>,
    #[serde(default)]
    param: Option<String>,
}

/// Longest vendor error message kept; the rest is noise and may echo request content.
const MESSAGE_CHARS: usize = 500;

impl MossApiError {
    pub fn from_response(status: u16, body: &[u8]) -> Self {
        let detail = serde_json::from_slice::<Envelope>(body).ok().and_then(|e| e.error);
        let (code, message, param) = match detail {
            Some(d) => {
                let code = d
                    .code
                    .or(d.kind)
                    .filter(|c| !c.is_empty())
                    .map_or_else(|| ErrorCode::of_status(status), |c| ErrorCode::parse(&c));
                (code, d.message.unwrap_or_default(), d.param)
            }
            None => (ErrorCode::of_status(status), String::new(), None),
        };
        Self {
            status,
            code,
            message: message.chars().take(MESSAGE_CHARS).collect(),
            param,
        }
    }

    /// Worth retrying later with the same request.
    pub fn retryable(&self) -> bool {
        matches!(
            self.code,
            ErrorCode::RateLimited | ErrorCode::ConcurrencyLimited | ErrorCode::Internal | ErrorCode::Upstream | ErrorCode::Service | ErrorCode::Timeout
        ) || self.status == 429
            || self.status >= 500
    }

    /// The API key itself is refused, so retrying with it cannot succeed.
    pub fn rejects_key(&self) -> bool {
        matches!(self.code, ErrorCode::Authentication | ErrorCode::Permission) || self.status == 401
    }
}

impl fmt::Display for MossApiError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "HTTP {} {}", self.status, self.code)?;
        if !self.message.is_empty() {
            write!(f, ": {}", self.message)?;
        }
        Ok(())
    }
}

/// A request refused before sending because it breaks a limit MOSS documents.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{what} is {got}; MOSS allows {allowed}")]
pub struct Limit {
    pub what: &'static str,
    pub got: String,
    pub allowed: String,
}

impl Limit {
    pub(crate) fn new(what: &'static str, got: impl fmt::Display, allowed: impl fmt::Display) -> Self {
        Self {
            what,
            got: got.to_string(),
            allowed: allowed.to_string(),
        }
    }

    pub(crate) fn chars(what: &'static str, s: &str, min: usize, max: usize) -> Result<(), Limit> {
        let n = s.chars().count();
        if (min..=max).contains(&n) {
            Ok(())
        } else {
            Err(Self::new(what, format!("{n} characters"), format!("{min}..={max}")))
        }
    }

    pub(crate) fn bytes(what: &'static str, n: usize, max: usize) -> Result<(), Limit> {
        if n <= max {
            Ok(())
        } else {
            Err(Self::new(what, format!("{n} bytes"), format!("at most {max}")))
        }
    }

    pub(crate) fn count(what: &'static str, n: usize, min: usize, max: usize) -> Result<(), Limit> {
        if (min..=max).contains(&n) {
            Ok(())
        } else {
            Err(Self::new(what, n, format!("{min}..={max}")))
        }
    }

    pub(crate) fn range<T: PartialOrd + fmt::Display>(what: &'static str, v: T, min: T, max: T) -> Result<(), Limit> {
        if v >= min && v <= max {
            Ok(())
        } else {
            Err(Self::new(what, &v, format!("{min}..={max}")))
        }
    }

    pub(crate) fn one_of<T: PartialEq + fmt::Display>(what: &'static str, v: T, allowed: &[T]) -> Result<(), Limit> {
        if allowed.contains(&v) {
            return Ok(());
        }
        let list = allowed.iter().map(ToString::to_string).collect::<Vec<_>>().join(", ");
        Err(Self::new(what, &v, format!("one of {list}")))
    }
}

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error("MOSS refused the request: {0}")]
    Api(MossApiError),
    #[error("MOSS request failed: {0}")]
    Network(String),
    #[error("MOSS request timed out")]
    Timeout,
    #[error("MOSS sent something this client cannot read: {0}")]
    Decode(String),
    #[error(transparent)]
    Limit(#[from] Limit),
    #[error("MOSS request was cancelled")]
    Cancelled,
}

impl Error {
    pub fn retryable(&self) -> bool {
        match self {
            Self::Api(e) => e.retryable(),
            Self::Network(_) | Self::Timeout => true,
            Self::Decode(_) | Self::Limit(_) | Self::Cancelled => false,
        }
    }
}

/// Closed taxonomy of MOSS Live delegation SDK failure codes (matching `@mossai/mosslive`).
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_envelope_code_wins_then_its_type_then_the_status() {
        let e = MossApiError::from_response(404, br#"{"error":{"code":"voice_not_found","type":"not_found_error","message":"no"}}"#);
        assert_eq!((e.code, e.message.as_str()), (ErrorCode::VoiceNotFound, "no"));
        let e = MossApiError::from_response(402, br#"{"error":{"type":"billing_error"}}"#);
        assert_eq!(e.code, ErrorCode::InsufficientCredits);
        let e = MossApiError::from_response(503, b"<html>gateway</html>");
        assert_eq!(e.code, ErrorCode::Service);
        assert!(e.retryable());
        let e = MossApiError::from_response(400, br#"{"error":{"code":"brand_new_code"}}"#);
        assert_eq!(e.code, ErrorCode::Unknown("brand_new_code".into()));
        assert!(!e.retryable());
    }

    #[test]
    fn a_refused_key_is_not_retryable() {
        let e = MossApiError::from_response(401, b"{}");
        assert!(e.rejects_key() && !e.retryable());
    }
}
