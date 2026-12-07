//! `v-net`: domain-agnostic networking, HTTP client, Axum web facade, WebSockets, gateway RPC/FeedHub, and S3 object storage.

pub mod http;
pub mod net;
pub mod s3;
pub mod stream;
pub mod web;
pub mod ws;

use std::fmt;
use std::sync::Arc;

use v_core::core::fault::{ErrorClass, Reportable};
use v_core::storage::{LocalFsStorage, MemoryStorage, StorageBackend, StorageConfig, StorageError};

pub use s3::{S3Storage, SigV4Headers, presign_v4_get, sign_v4_request};

/// Constructs a concrete [`StorageBackend`] (including S3) from a validated [`StorageConfig`].
pub fn build_storage_backend(config: &StorageConfig) -> Result<Arc<dyn StorageBackend>, StorageError> {
    match config {
        StorageConfig::LocalFs { root } => Ok(Arc::new(LocalFsStorage::new(root))),
        StorageConfig::S3(s3) => Ok(Arc::new(S3Storage::new(s3.clone())?)),
        StorageConfig::Memory => Ok(Arc::new(MemoryStorage::new())),
    }
}

impl fmt::Display for crate::net::gateway::remote::PairingError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::RateLimited => f.write_str("pairing rate limited"),
            Self::InvalidCode => f.write_str("invalid pairing code"),
            Self::ExpiredCode => f.write_str("expired pairing code"),
        }
    }
}

impl std::error::Error for crate::net::gateway::remote::PairingError {}

impl Reportable for crate::net::gateway::remote::PairingError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::RateLimited => ErrorClass::from_http_status(429),
            Self::InvalidCode | Self::ExpiredCode => ErrorClass::Unauthorized,
        }
    }
}

impl Reportable for crate::http::HttpError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Cancelled | Self::Timeout => ErrorClass::Unavailable,
            Self::Redirect(_) | Self::BodyTooLarge { .. } | Self::Decode(_) => ErrorClass::InvalidInput,
            Self::Status { status, .. } => ErrorClass::from_http_status(*status),
            Self::Transport { retryable: true, .. } => ErrorClass::Unavailable,
            Self::Transport { retryable: false, .. } => ErrorClass::Internal,
        }
    }

    fn retry_after_ms(&self) -> Option<u64> {
        match self {
            Self::Status { retry_after: Some(d), .. } => u64::try_from(d.as_millis()).ok(),
            _ => None,
        }
    }
}

impl Reportable for crate::net::outbound::FetchError {
    fn error_class(&self) -> ErrorClass {
        ErrorClass::Unavailable
    }
}

impl Reportable for crate::net::outbound::PublicDownloadError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::BadUrl | Self::TooLarge => ErrorClass::InvalidInput,
            Self::Dns(_) | Self::Timeout | Self::Network(_) => ErrorClass::Unavailable,
            Self::HttpStatus(code) => ErrorClass::from_http_status(*code),
        }
    }
}

impl Reportable for crate::net::outbound::client::ClientInitError {
    fn error_class(&self) -> ErrorClass {
        ErrorClass::Internal
    }
}

impl Reportable for crate::net::outbound::ssrf::SsrfError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::InvalidRedirect(_) | Self::RejectedTarget(_) => ErrorClass::InvalidInput,
            Self::PublicIpv4Required => ErrorClass::Unavailable,
            Self::ClientInit(_) => ErrorClass::Internal,
        }
    }
}

impl Reportable for crate::web::ws::ServerWsError {
    fn error_class(&self) -> ErrorClass {
        ErrorClass::Unavailable
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::net::gateway::remote::PairingError;

    #[test]
    fn pairing_error_reportable() {
        assert_eq!(PairingError::RateLimited.error_class(), ErrorClass::RateLimited);
        assert_eq!(PairingError::InvalidCode.error_class(), ErrorClass::Unauthorized);
        assert_eq!(PairingError::ExpiredCode.error_class(), ErrorClass::Unauthorized);
        assert!(!PairingError::ExpiredCode.should_report());
    }
}
