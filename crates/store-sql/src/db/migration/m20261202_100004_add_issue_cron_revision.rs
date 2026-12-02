//! Adds optimistic-locking `revision` columns (NOT NULL DEFAULT 1) to `issue` and `cron`.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        for table in ["issue", "cron"] {
            let cols = table_columns(manager, table).await?;
            if !cols.iter().any(|c| c == "revision") {
                manager
                    .alter_table(
                        Table::alter()
                            .table(Alias::new(table))
                            .add_column(ColumnDef::new(Alias::new("revision")).big_integer().not_null().default(1))
                            .to_owned(),
                    )
                    .await?;
            }
        }
        Ok(())
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        for table in ["issue", "cron"] {
            let cols = table_columns(manager, table).await?;
            if cols.iter().any(|c| c == "revision") {
                manager
                    .alter_table(Table::alter().table(Alias::new(table)).drop_column(Alias::new("revision")).to_owned())
                    .await?;
            }
        }
        Ok(())
    }
}

async fn table_columns(manager: &SchemaManager<'_>, table: &str) -> Result<Vec<String>, DbErr> {
    let conn = manager.get_connection();
    let backend = manager.get_database_backend();
    let sql = match backend {
        sea_orm::DatabaseBackend::Postgres => format!(
            "SELECT column_name AS name FROM information_schema.columns \
             WHERE table_schema = current_schema() AND table_name = '{table}'"
        ),
        _ => format!("PRAGMA table_info({table})"),
    };
    let rows = conn.query_all_raw(sea_orm::Statement::from_string(backend, sql)).await?;
    let mut names = Vec::with_capacity(rows.len());
    for row in rows {
        names.push(row.try_get::<String>("", "name")?);
    }
    Ok(names)
}
