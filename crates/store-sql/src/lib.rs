//! VibeValley's L2 SQL persistence adapter (`vibevalley-store-sql`):
//! encapsulates all 30 business `sql_table!` entities (`db/entity/`, strictly `pub(crate)`),
//! forward-only SQLite/PostgreSQL migrations (`db/migration/`), [`db::Database`]
//! and [`service::Tx`], and the typed business data [`Service`].

pub mod db;
pub mod service;
pub mod store_types;

pub use db::entity::issue::IssueAutoReviewState;
pub use service::{SchemaTable, Service};
