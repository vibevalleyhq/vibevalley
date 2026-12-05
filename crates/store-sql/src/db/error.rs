use v_core::core::fault::{ErrorClass, Reportable};
use v_db::QbError;
use vibevalley_protocol::{ApiError, BizCode};

use crate::db::verify::SchemaMismatchReport;

/// Opaque database error wrapping the underlying query-builder error or schema drift
/// diagnostics so callers outside `crate::db` never depend on `sqlx` or `QbError`.
#[derive(Debug, thiserror::Error)]
pub enum DbError {
    #[error("{0}")]
    Qb(#[from] QbError),
    #[error("{0}")]
    Custom(String),
    #[error("{0}")]
    NotFound(String),
    #[error("{0}")]
    SchemaMismatch(Box<SchemaMismatchReport>),
    #[error("{entity} {id} revision conflict: expected {expected}, actual {actual:?}")]
    RevisionConflict {
        entity: &'static str,
        id: String,
        expected: i64,
        actual: Option<i64>,
    },
}

/// Result alias returned by [`crate::db::Database`] and `crate::service::*` methods.
pub type DbResult<T> = Result<T, DbError>;

impl DbError {
    pub fn custom(message: impl Into<String>) -> Self {
        Self::Custom(message.into())
    }

    pub fn not_found(message: impl Into<String>) -> Self {
        Self::NotFound(message.into())
    }

    pub fn from_schema_mismatch(report: SchemaMismatchReport) -> Self {
        Self::SchemaMismatch(Box::new(report))
    }

    pub fn schema_mismatch(&self) -> Option<&SchemaMismatchReport> {
        match self {
            Self::SchemaMismatch(report) => Some(report.as_ref()),
            Self::Qb(_) | Self::Custom(_) | Self::NotFound(_) | Self::RevisionConflict { .. } => None,
        }
    }

    pub fn is_schema_mismatch(&self) -> bool {
        matches!(self, Self::SchemaMismatch(_))
    }

    pub fn is_revision_conflict(&self) -> bool {
        matches!(self, Self::RevisionConflict { .. } | Self::Qb(QbError::RevisionConflict { .. }))
    }

    pub fn is_unique_violation(&self) -> bool {
        matches!(self, Self::Qb(err) if err.is_unique_violation())
    }

    pub fn is_fk_violation(&self) -> bool {
        matches!(self, Self::Qb(err) if err.is_foreign_key_violation())
    }

    pub fn is_not_found(&self) -> bool {
        matches!(self, Self::NotFound(_) | Self::Qb(QbError::RowNotFound))
    }

    pub fn with_biz_code(&self, code: BizCode) -> ApiError {
        ApiError::new(code, self.to_string())
    }

    pub fn into_api_error(self) -> ApiError {
        match self {
            Self::RevisionConflict { .. } | Self::Qb(QbError::RevisionConflict { .. }) => ApiError::new(BizCode::Refused, self.to_string()),
            other => ApiError::new(BizCode::InternalError, other.to_string()),
        }
    }

    pub fn into_durable_error(self) -> v_agent::durable::Error {
        match self {
            Self::Qb(QbError::Sqlx(err)) => v_agent::durable::Error::Sql(err),
            other => v_agent::durable::Error::Invalid(other.to_string()),
        }
    }
}

impl From<DbError> for ApiError {
    fn from(err: DbError) -> Self {
        err.into_api_error()
    }
}

impl Reportable for DbError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::RevisionConflict { .. } => ErrorClass::Conflict,
            Self::Qb(err) => err.error_class(),
            Self::NotFound(_) => ErrorClass::NotFound,
            Self::Custom(_) | Self::SchemaMismatch(_) => ErrorClass::Internal,
        }
    }
}

impl From<v_db::DbEngineError> for DbError {
    fn from(err: v_db::DbEngineError) -> Self {
        DbError::custom(err.to_string())
    }
}

impl From<v_db::SeqError> for DbError {
    fn from(err: v_db::SeqError) -> Self {
        DbError::custom(err.to_string())
    }
}

impl From<v_core::queue::OutboxError> for DbError {
    fn from(err: v_core::queue::OutboxError) -> Self {
        DbError::custom(err.to_string())
    }
}

impl From<v_db::CodecError> for DbError {
    fn from(err: v_db::CodecError) -> Self {
        DbError::custom(err.0)
    }
}

pub fn internal_db(err: DbError) -> ApiError {
    err.into_api_error()
}
