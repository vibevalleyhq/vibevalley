//! Adds `locked_until` lease columns to `outbox_item`, `session_mailbox`, and `connector_outbox`,
//! and widens `connector_outbox.state` CHECK constraint to include `'processing'`.

use sea_orm::DatabaseBackend;
use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        for table in ["outbox_item", "session_mailbox"] {
            let cols = table_columns(manager, table).await?;
            if !cols.iter().any(|c| c == "locked_until") {
                manager
                    .alter_table(
                        Table::alter()
                            .table(Alias::new(table))
                            .add_column(ColumnDef::new(Alias::new("locked_until")).big_integer().null())
                            .to_owned(),
                    )
                    .await?;
            }
        }

        let conn = manager.get_connection();
        match manager.get_database_backend() {
            DatabaseBackend::Postgres => {
                let cols = table_columns(manager, "connector_outbox").await?;
                if !cols.iter().any(|c| c == "locked_until") {
                    manager
                        .alter_table(
                            Table::alter()
                                .table(Alias::new("connector_outbox"))
                                .add_column(ColumnDef::new(Alias::new("locked_until")).big_integer().null())
                                .to_owned(),
                        )
                        .await?;
                }
                conn.execute_unprepared(
                    "ALTER TABLE connector_outbox DROP CONSTRAINT IF EXISTS connector_outbox_state_check; \
                     ALTER TABLE connector_outbox ADD CONSTRAINT connector_outbox_state_check \
                     CHECK (state IN ('pending', 'processing', 'sent', 'dropped'));",
                )
                .await?;
            }
            _ => {
                let cols = table_columns(manager, "connector_outbox").await?;
                if !cols.iter().any(|c| c == "locked_until") {
                    conn.execute_unprepared(
                        "CREATE TABLE connector_outbox_new (\
                             seq INTEGER PRIMARY KEY AUTOINCREMENT, \
                             connector TEXT NOT NULL, \
                             message_id TEXT NOT NULL, \
                             body TEXT NOT NULL, \
                             state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'processing', 'sent', 'dropped')), \
                             ext_id TEXT, \
                             error TEXT, \
                             created_at BIGINT NOT NULL, \
                             sent_at BIGINT, \
                             locked_until BIGINT\
                         ); \
                         INSERT INTO connector_outbox_new (seq, connector, message_id, body, state, ext_id, error, created_at, sent_at, locked_until) \
                         SELECT seq, connector, message_id, body, state, ext_id, error, created_at, sent_at, NULL FROM connector_outbox; \
                         DROP TABLE connector_outbox; \
                         ALTER TABLE connector_outbox_new RENAME TO connector_outbox; \
                         CREATE INDEX IF NOT EXISTS connector_outbox_waiting ON connector_outbox (connector, state, seq); \
                         CREATE INDEX IF NOT EXISTS connector_outbox_ext ON connector_outbox (connector, ext_id); \
                         CREATE INDEX IF NOT EXISTS connector_outbox_message ON connector_outbox (connector, message_id, state);",
                    )
                    .await?;
                }
            }
        }
        Ok(())
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        for table in ["outbox_item", "session_mailbox"] {
            let cols = table_columns(manager, table).await?;
            if cols.iter().any(|c| c == "locked_until") {
                manager
                    .alter_table(Table::alter().table(Alias::new(table)).drop_column(Alias::new("locked_until")).to_owned())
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
        DatabaseBackend::Postgres => format!(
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
