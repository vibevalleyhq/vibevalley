use sea_orm::{DbErr, RuntimeErr, SqlErr};
use vibevalley_kit::core::fault::{ErrorClass, Reportable};
use vibevalley_protocol::{ApiError, BizCode};

use crate::db::verify::SchemaMismatchReport;

/// Opaque database error wrapping the underlying driver error or schema drift
/// diagnostics so callers outside `crate::db` never depend on `sea_orm::DbErr`.
#[derive(Debug, thiserror::Error)]
pub enum DbError {
    #[error("{0}")]
    Driver(#[from] DbErr),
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

fn sqlx_db_code_matches(err: &DbErr, codes: &[&str]) -> bool {
    let (DbErr::Exec(RuntimeErr::SqlxError(e)) | DbErr::Query(RuntimeErr::SqlxError(e))) = err else {
        return false;
    };
    let sea_orm::sqlx::Error::Database(db) = e.as_ref() else {
        return false;
    };
    db.code().is_some_and(|code| codes.contains(&code.as_ref()))
}

pub(crate) fn is_unique_violation_err(err: &DbErr) -> bool {
    matches!(err.sql_err(), Some(SqlErr::UniqueConstraintViolation(_))) || sqlx_db_code_matches(err, &["1555", "2067", "23505"])
}

pub(crate) fn is_fk_violation_err(err: &DbErr) -> bool {
    matches!(err.sql_err(), Some(SqlErr::ForeignKeyConstraintViolation(_))) || sqlx_db_code_matches(err, &["787", "23503"])
}

impl DbError {
    pub fn custom(message: impl Into<String>) -> Self {
        Self::Driver(DbErr::Custom(message.into()))
    }

    pub fn not_found(message: impl Into<String>) -> Self {
        Self::Driver(DbErr::RecordNotFound(message.into()))
    }

    pub fn from_schema_mismatch(report: SchemaMismatchReport) -> Self {
        Self::SchemaMismatch(Box::new(report))
    }

    pub fn schema_mismatch(&self) -> Option<&SchemaMismatchReport> {
        match self {
            Self::SchemaMismatch(report) => Some(report.as_ref()),
            Self::Driver(_) | Self::RevisionConflict { .. } => None,
        }
    }

    pub fn is_schema_mismatch(&self) -> bool {
        matches!(self, Self::SchemaMismatch(_))
    }

    pub fn is_revision_conflict(&self) -> bool {
        matches!(self, Self::RevisionConflict { .. })
    }

    pub fn is_unique_violation(&self) -> bool {
        matches!(self, Self::Driver(err) if is_unique_violation_err(err))
    }

    pub fn is_fk_violation(&self) -> bool {
        matches!(self, Self::Driver(err) if is_fk_violation_err(err))
    }

    pub fn is_not_found(&self) -> bool {
        matches!(self, Self::Driver(DbErr::RecordNotFound(_)))
    }

    pub fn with_biz_code(&self, code: BizCode) -> ApiError {
        ApiError::new(code, self.to_string())
    }

    pub fn into_api_error(self) -> ApiError {
        match self {
            Self::RevisionConflict { .. } => ApiError::new(BizCode::Refused, self.to_string()),
            other => ApiError::new(BizCode::InternalError, other.to_string()),
        }
    }

    pub fn into_durable_error(self) -> vibevalley_agent::durable::Error {
        match self {
            Self::Driver(err) => vibevalley_agent::durable::Error::Db(err),
            Self::SchemaMismatch(report) => vibevalley_agent::durable::Error::Db(DbErr::Custom(report.to_string())),
            err @ Self::RevisionConflict { .. } => vibevalley_agent::durable::Error::Db(DbErr::Custom(err.to_string())),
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
            Self::Driver(err) if is_unique_violation_err(err) => ErrorClass::Conflict,
            Self::Driver(err) if is_fk_violation_err(err) => ErrorClass::InvalidInput,
            Self::Driver(DbErr::RecordNotFound(_)) => ErrorClass::NotFound,
            Self::Driver(_) | Self::SchemaMismatch(_) => ErrorClass::Internal,
        }
    }
}

impl From<vibevalley_kit::db::DbEngineError> for DbError {
    fn from(err: vibevalley_kit::db::DbEngineError) -> Self {
        DbError::custom(err.to_string())
    }
}

impl From<vibevalley_kit::db::SeqError> for DbError {
    fn from(err: vibevalley_kit::db::SeqError) -> Self {
        DbError::custom(err.to_string())
    }
}

impl From<vibevalley_kit::queue::OutboxError> for DbError {
    fn from(err: vibevalley_kit::queue::OutboxError) -> Self {
        DbError::custom(err.to_string())
    }
}

pub fn internal_db(err: DbError) -> ApiError {
    err.into_api_error()
}
