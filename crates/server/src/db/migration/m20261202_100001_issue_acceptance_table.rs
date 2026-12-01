//! Moves acceptance off the issue row into the issue's acceptance table (a `base` note): the row keeps the table's id and
//! its tally, and the old `criteria` and `checks` columns go.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        let cols = table_columns(manager, "issue").await?;
        for name in ["acceptance_note_id", "acceptance"] {
            if !cols.iter().any(|c| c == name) {
                manager
                    .alter_table(
                        Table::alter()
                            .table(Alias::new("issue"))
                            .add_column(ColumnDef::new(Alias::new(name)).text().null())
                            .to_owned(),
                    )
                    .await?;
            }
        }
        for name in ["criteria", "checks"] {
            if cols.iter().any(|c| c == name) {
                manager
                    .alter_table(Table::alter().table(Alias::new("issue")).drop_column(Alias::new(name)).to_owned())
                    .await?;
            }
        }
        Ok(())
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        let cols = table_columns(manager, "issue").await?;
        for name in ["criteria", "checks"] {
            if !cols.iter().any(|c| c == name) {
                manager
                    .alter_table(
                        Table::alter()
                            .table(Alias::new("issue"))
                            .add_column(ColumnDef::new(Alias::new(name)).text().not_null().default("[]"))
                            .to_owned(),
                    )
                    .await?;
            }
        }
        for name in ["acceptance_note_id", "acceptance"] {
            if cols.iter().any(|c| c == name) {
                manager
                    .alter_table(Table::alter().table(Alias::new("issue")).drop_column(Alias::new(name)).to_owned())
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
