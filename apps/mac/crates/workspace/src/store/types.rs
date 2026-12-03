use std::path::PathBuf;

use serde::{Deserialize, Serialize};
use vibevalley_kit::db::QbError;

use super::schema::ProjectRow;

#[derive(Debug, thiserror::Error)]
pub enum StoreError {
    #[error("database: {0}")]
    Db(String),
    #[error("io: {0}")]
    Io(String),
    #[error("not found")]
    NotFound,
}

pub type Result<T> = std::result::Result<T, StoreError>;

pub type ProjectId = i64;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Project {
    pub id: ProjectId,
    pub path: PathBuf,
    pub name: String,
    /// Position in the project rail.
    pub position: i64,
    /// Milliseconds since the Unix epoch.
    pub last_opened_ms: i64,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SavedTerminal {
    /// Stable id the layout refers to.
    pub id: String,
    pub project_id: ProjectId,
    pub cwd: PathBuf,
    pub title: Option<String>,
    pub scrollback: String,
}

impl From<QbError> for StoreError {
    fn from(e: QbError) -> Self {
        match e {
            QbError::RowNotFound => StoreError::NotFound,
            other => StoreError::Db(other.to_string()),
        }
    }
}

impl From<serde_json::Error> for StoreError {
    fn from(e: serde_json::Error) -> Self {
        StoreError::Db(format!("json: {e}"))
    }
}

pub(super) fn project_from_row(row: ProjectRow) -> Project {
    Project {
        id: row.id,
        path: row.path.into(),
        name: row.name,
        position: row.position,
        last_opened_ms: row.last_opened_ms,
    }
}
