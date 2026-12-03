//! SeaORM migrations for the VibeValley server schema (SQLite + PostgreSQL).
//!
//! Applied versions are tracked in `seaql_server_migrations` and verified on
//! startup by `db::verify::verify_schema`. Pre-release schema changes may squash
//! into the baseline migration (`just db-reset` resets dev DBs); post-release
//! changes must append forward-only `mYYYYMMDD_HHMMSS_<desc>` modules without
//! editing shipped migrations in place.

pub mod m20261203_000001_baseline;

use sea_orm_migration::prelude::*;

pub struct Migrator;

#[async_trait::async_trait]
impl MigratorTrait for Migrator {
    fn migration_table_name() -> DynIden {
        Alias::new("seaql_server_migrations").into_iden()
    }

    fn migrations() -> Vec<Box<dyn MigrationTrait>> {
        vec![Box::new(m20261203_000001_baseline::Migration)]
    }
}
