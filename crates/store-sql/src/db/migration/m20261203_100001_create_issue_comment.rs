//! Creates the standalone `issue_comment` table owned directly by the `issue` domain (#354).

use sea_orm_migration::{prelude::*, schema::*};

#[derive(DeriveMigrationName)]
pub struct Migration;

#[derive(DeriveIden)]
enum IssueComment {
    Table,
    Id,
    IssueId,
    Author,
    Body,
    Attachments,
    SendKey,
    CreatedAt,
    UpdatedAt,
}

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(IssueComment::Table)
                    .if_not_exists()
                    .col(string(IssueComment::Id).primary_key())
                    .col(string(IssueComment::IssueId))
                    .col(text(IssueComment::Author))
                    .col(text(IssueComment::Body))
                    .col(text(IssueComment::Attachments).default("[]"))
                    .col(string_null(IssueComment::SendKey))
                    .col(big_integer(IssueComment::CreatedAt))
                    .col(big_integer_null(IssueComment::UpdatedAt))
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .if_not_exists()
                    .name("idx_issue_comment_issue_created")
                    .table(IssueComment::Table)
                    .col(IssueComment::IssueId)
                    .col(IssueComment::CreatedAt)
                    .col(IssueComment::Id)
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .if_not_exists()
                    .name("idx_issue_comment_issue_send_key")
                    .table(IssueComment::Table)
                    .col(IssueComment::IssueId)
                    .col(IssueComment::SendKey)
                    .unique()
                    .to_owned(),
            )
            .await?;

        Ok(())
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager.drop_table(Table::drop().table(IssueComment::Table).if_exists().to_owned()).await
    }
}
