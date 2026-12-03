//! Persistent app state in one SQLite file: projects, per-project layout,
//! terminal restore data, and settings. Source files never go in here.
//! `Store` is `Send + Sync`; all database methods are async.

mod schema;
mod sqlite;
#[cfg(test)]
mod tests;
mod types;

pub use sqlite::Store;
pub use types::{Project, ProjectId, Result, SavedTerminal, StoreError};

#[cfg(test)]
use schema::{layouts, projects, terminals};
#[cfg(test)]
use std::path::{Path, PathBuf};
