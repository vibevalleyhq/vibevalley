//! Pre-release squashed baseline schema for VibeValley (`vibevalley-store-sql`).
//!
//! Creates all 29 SeaORM business tables, 2 `vibevalley-kit` mechanism tables
//! (`seq_counter`, `outbox_item`), their indexes, foreign keys, CHECK constraints,
//! and backend-specific full-text search indexes (SQLite FTS5 + triggers / PostgreSQL GIN).
//!
//! All DDL statements use `IF NOT EXISTS` so running against an already up-to-date
//! local dev/alpha database is idempotent.

use sea_orm_migration::sea_orm::DatabaseBackend;
use sea_orm_migration::sea_query::IndexOrder;
use sea_orm_migration::{prelude::*, schema::*};

#[derive(DeriveMigrationName)]
pub struct Migration;

// ── Kit mechanism tables ────────────────────────────────────────────────────

#[derive(DeriveIden)]
enum SeqCounter {
    Table,
    Name,
    LastNumber,
}

#[derive(DeriveIden)]
enum OutboxItem {
    Table,
    Id,
    Topic,
    PayloadJson,
    Status,
    Attempts,
    AvailableAt,
    CreatedAt,
    LastError,
    LockedUntil,
}

// ── Note & entity graph ─────────────────────────────────────────────────────

#[derive(DeriveIden)]
#[allow(clippy::enum_variant_names)]
enum Note {
    Table,
    Id,
    Title,
    NoteType,
    ParentId,
    SortOrder,
    InTree,
    PreviewJson,
    ById,
    ByName,
    Version,
    Seq,
    HumanTouchedPaths,
    CreatedAt,
    UpdatedAt,
}

#[derive(DeriveIden)]
enum NoteVersion {
    Table,
    NoteId,
    Version,
    StorageId,
    Size,
    Note,
    ById,
    ByName,
    CreatedAt,
}

#[derive(DeriveIden)]
enum NoteChange {
    Table,
    NoteId,
    Seq,
    Kind,
    BatchId,
    Actor,
    Targets,
    Payload,
    CreatedAt,
}

#[derive(DeriveIden)]
enum NoteSuggestion {
    Table,
    Id,
    NoteId,
    Path,
    Author,
    Origin,
    AtRev,
    BaseHash,
    Change,
    CursorStart,
    CursorEnd,
    StartOffset,
    EndOffset,
    Status,
    CreatedAt,
    ResolvedAt,
    ResolvedBy,
}

#[derive(DeriveIden)]
enum NoteCollab {
    Table,
    NoteId,
    Snapshot,
    UpdatedAt,
}

#[derive(DeriveIden)]
enum EntityLink {
    Table,
    SourceKind,
    SourceId,
    Kind,
    TargetKind,
    TargetId,
    Origin,
    Reason,
    CreatedBy,
    CreatedAt,
}

// ── Work (issue, issue_comment, cron, pull) ─────────────────────────────────

#[derive(DeriveIden)]
enum Issue {
    Table,
    Id,
    Number,
    Title,
    Repo,
    MachineId,
    Priority,
    Status,
    Rank,
    Deliver,
    Parent,
    CreatedAt,
    QueuedAt,
    ClosedAt,
    ReviewedAt,
    Canceled,
    Delivered,
    Mandate,
    Constraints,
    Conflict,
    LastRun,
    Answer,
    DeliveryEvidence,
    BlockedBy,
    Findings,
    Questions,
    Assignments,
    Attachments,
    TagsJson,
    StartAt,
    DueAt,
    Owner,
    BodyNoteId,
    AutoReview,
    AcceptanceNoteId,
    Acceptance,
    Revision,
}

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

#[derive(DeriveIden)]
enum Cron {
    Table,
    Id,
    Name,
    Body,
    ChannelId,
    Agent,
    Repo,
    IssueId,
    Spec,
    Tz,
    Enabled,
    CreatedAt,
    LastRun,
    SetBy,
    Pending,
    Revision,
}

#[derive(DeriveIden)]
enum Pull {
    Table,
    Id,
    Platform,
    Repo,
    Number,
    Url,
    Branch,
    Base,
    State,
    IssueId,
    CheckFingerprint,
    CheckRevision,
    KnownEvents,
    CreatedAt,
    UpdatedAt,
}

// ── Execution (session, session_run, session_mailbox, session_event) ────────

#[derive(DeriveIden)]
#[allow(clippy::enum_variant_names)]
enum Session {
    Table,
    Id,
    Controller,
    Role,
    Name,
    Profile,
    Runtime,
    Brief,
    Cwd,
    Policy,
    Bindings,
    HiredAt,
    Runs,
    LastRun,
    Spent,
    ToolConnections,
    Machine,
    Phase,
    Departed,
    Title,
    Model,
    Effort,
    PermissionMode,
    AgentSession,
    Base,
    Run,
    HelperMode,
}

#[derive(DeriveIden)]
enum SessionRun {
    Table,
    Id,
    Session,
    TriggeredBy,
    Heard,
    StartedAt,
    EndedAt,
    Outcome,
    Summary,
    Spent,
    SubagentSummary,
    NeedsReconciliation,
    Fix,
    Pgid,
}

#[derive(DeriveIden)]
enum SessionMailbox {
    Table,
    Id,
    SessionId,
    IdempotencyKey,
    Source,
    SourceMessageId,
    Payload,
    Status,
    CreatedAt,
    UpdatedAt,
    Result,
    LockedUntil,
}

#[derive(DeriveIden)]
enum SessionEvent {
    Table,
    SessionId,
    Seq,
    RunId,
    EventType,
    Payload,
}

// ── Collab (channel, connector) ─────────────────────────────────────────────

#[derive(DeriveIden)]
enum ChannelParticipant {
    Table,
    ChannelId,
    ParticipantId,
    Kind,
    Name,
    AgentId,
    IsHome,
    FromNumber,
    ReadNumber,
    ReadAt,
    JoinedAt,
    LeftAt,
}

#[derive(DeriveIden)]
enum Channel {
    Table,
    Id,
    Type,
    IsDefault,
    RootId,
    RootNumber,
    LastNumber,
    ReplyCount,
    CreatedAt,
    Name,
    Description,
    Repo,
    ParentId,
    Revision,
    Category,
    Position,
    ArchivedAt,
    Notify,
}

#[derive(DeriveIden)]
enum ChannelMessage {
    Table,
    Id,
    ChannelId,
    Number,
    SenderId,
    SenderKind,
    SenderName,
    SenderAgent,
    Kind,
    Body,
    Meta,
    SystemCode,
    SendKey,
    CreatedAt,
    Revision,
    ReplyNumber,
    EditedAt,
    DeletedAt,
    PinnedAt,
    Reactions,
    HasFile,
    HasImage,
    HasLink,
}

#[derive(DeriveIden)]
enum ChannelMention {
    Table,
    MessageId,
    TargetId,
}

#[derive(DeriveIden)]
enum ChannelDelivery {
    Table,
    Id,
    MessageId,
    ChannelId,
    RecipientKind,
    RecipientId,
    Reason,
    Wakes,
    HeldBy,
    Status,
    CreatedAt,
    SettledAt,
}

#[derive(DeriveIden)]
enum ConnectorAccount {
    Table,
    Connector,
    Secrets,
    UserId,
    PairCode,
    Cursor,
    ReplyContext,
    LastInbound,
    PausedUntil,
    ConnectedAt,
    ChannelId,
}

#[derive(DeriveIden)]
enum ConnectorInbound {
    Table,
    Seq,
    Connector,
    ExtId,
    FromId,
    Body,
    Reply,
    Quoted,
    MessageId,
    CreatedAt,
    Delivered,
}

#[derive(DeriveIden)]
enum ConnectorOutbox {
    Table,
    Seq,
    Connector,
    MessageId,
    Body,
    State,
    ExtId,
    Error,
    CreatedAt,
    SentAt,
    LockedUntil,
}

// ── Media & library ─────────────────────────────────────────────────────────

#[derive(DeriveIden)]
enum Attachment {
    Table,
    Id,
    Name,
    Type,
    Size,
    CreatedAt,
}

#[derive(DeriveIden)]
enum MediaLibraryItem {
    Table,
    AttachmentId,
    Kind,
    Origin,
    AddedAt,
    LastAt,
    SourceJobId,
    RemovedAt,
}

#[derive(DeriveIden)]
enum MediaInput {
    Table,
    Id,
    Metadata,
    Size,
    Phase,
    Hash,
    CreatedAt,
    ExpiresAt,
}

#[derive(DeriveIden)]
enum MediaInputPin {
    Table,
    InputId,
    Holder,
}

#[derive(DeriveIden)]
enum MediaJob {
    Table,
    Id,
    Kind,
    Phase,
    Data,
    CreatedAt,
    UpdatedAt,
}

// ── Memory & remote ─────────────────────────────────────────────────────────

#[derive(DeriveIden)]
enum Memory {
    Table,
    Id,
    Agent,
    Kind,
    Scope,
    Title,
    Body,
    Repo,
    Session,
    Author,
    Importance,
    ReplacedBy,
    CreatedAt,
    UpdatedAt,
    Recalled,
    RecalledAt,
}

#[derive(DeriveIden)]
enum RemoteDevice {
    Table,
    Id,
    Name,
    Platform,
    TokenHash,
    Scope,
    CreatedAt,
    LastSeenAt,
    ExpiresAt,
    RevokedAt,
}

async fn create_indexes(manager: &SchemaManager<'_>, indexes: impl IntoIterator<Item = IndexCreateStatement>) -> Result<(), DbErr> {
    for idx in indexes {
        manager.create_index(idx).await?;
    }
    Ok(())
}

async fn create_kit_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(SeqCounter::Table)
                .if_not_exists()
                .col(text(SeqCounter::Name).primary_key())
                .col(big_integer(SeqCounter::LastNumber))
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(OutboxItem::Table)
                .if_not_exists()
                .col(big_pk_auto(OutboxItem::Id))
                .col(text(OutboxItem::Topic))
                .col(text(OutboxItem::PayloadJson))
                .col(
                    text(OutboxItem::Status)
                        .default("pending")
                        .check(Expr::col(OutboxItem::Status).is_in(["pending", "processing", "done", "failed"])),
                )
                .col(big_integer(OutboxItem::Attempts).default(0))
                .col(big_integer(OutboxItem::AvailableAt))
                .col(big_integer(OutboxItem::CreatedAt))
                .col(text_null(OutboxItem::LastError))
                .col(big_integer_null(OutboxItem::LockedUntil))
                .to_owned(),
        )
        .await?;

    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("outbox_item_claim")
                .table(OutboxItem::Table)
                .col(OutboxItem::Status)
                .col(OutboxItem::AvailableAt)
                .col(OutboxItem::Id)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("outbox_item_topic_status")
                .table(OutboxItem::Table)
                .col(OutboxItem::Topic)
                .col(OutboxItem::Status)
                .col(OutboxItem::Id)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("outbox_item_done_prune")
                .table(OutboxItem::Table)
                .col(OutboxItem::CreatedAt)
                .col(OutboxItem::Id)
                .and_where(Expr::col(OutboxItem::Status).eq("done"))
                .to_owned(),
        ],
    )
    .await
}

async fn create_note_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Note::Table)
                .if_not_exists()
                .col(text(Note::Id).primary_key())
                .col(text(Note::Title))
                .col(text(Note::NoteType).check(Expr::col(Note::NoteType).is_in(["doc", "base", "canvas", "media"])))
                .col(text_null(Note::ParentId))
                .col(big_integer(Note::SortOrder).default(0))
                .col(boolean(Note::InTree).default(true))
                .col(text_null(Note::PreviewJson))
                .col(text(Note::ById))
                .col(text(Note::ByName))
                .col(big_integer(Note::Version))
                .col(big_integer(Note::Seq).default(0))
                .col(text(Note::HumanTouchedPaths).default("[]"))
                .col(big_integer(Note::CreatedAt))
                .col(big_integer(Note::UpdatedAt))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("note_by_parent")
                .table(Note::Table)
                .col(Note::ParentId)
                .col(Note::SortOrder)
                .col(Note::UpdatedAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("note_by_tree_parent")
                .table(Note::Table)
                .col(Note::InTree)
                .col(Note::ParentId)
                .col(Note::SortOrder)
                .col(Note::UpdatedAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("note_by_type")
                .table(Note::Table)
                .col(Note::NoteType)
                .col(Note::UpdatedAt)
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(NoteVersion::Table)
                .if_not_exists()
                .col(text(NoteVersion::NoteId))
                .col(big_integer(NoteVersion::Version))
                .col(text(NoteVersion::StorageId))
                .col(big_integer(NoteVersion::Size))
                .col(text_null(NoteVersion::Note))
                .col(text(NoteVersion::ById))
                .col(text(NoteVersion::ByName))
                .col(big_integer(NoteVersion::CreatedAt))
                .primary_key(Index::create().col(NoteVersion::NoteId).col(NoteVersion::Version))
                .foreign_key(
                    ForeignKey::create()
                        .from(NoteVersion::Table, NoteVersion::NoteId)
                        .to(Note::Table, Note::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(NoteChange::Table)
                .if_not_exists()
                .col(text(NoteChange::NoteId))
                .col(big_integer(NoteChange::Seq))
                .col(text(NoteChange::Kind).check(Expr::col(NoteChange::Kind).is_in(["files"])))
                .col(text_null(NoteChange::BatchId))
                .col(text(NoteChange::Actor))
                .col(text(NoteChange::Targets))
                .col(text(NoteChange::Payload))
                .col(big_integer(NoteChange::CreatedAt))
                .primary_key(Index::create().col(NoteChange::NoteId).col(NoteChange::Seq))
                .foreign_key(
                    ForeignKey::create()
                        .from(NoteChange::Table, NoteChange::NoteId)
                        .to(Note::Table, Note::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("note_change_by_created")
                .table(NoteChange::Table)
                .col(NoteChange::CreatedAt)
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(NoteSuggestion::Table)
                .if_not_exists()
                .col(text(NoteSuggestion::Id).primary_key())
                .col(text(NoteSuggestion::NoteId))
                .col(text(NoteSuggestion::Path))
                .col(text(NoteSuggestion::Author))
                .col(text_null(NoteSuggestion::Origin))
                .col(big_integer(NoteSuggestion::AtRev))
                .col(text_null(NoteSuggestion::BaseHash))
                .col(text(NoteSuggestion::Change))
                .col(text_null(NoteSuggestion::CursorStart))
                .col(text_null(NoteSuggestion::CursorEnd))
                .col(big_integer_null(NoteSuggestion::StartOffset))
                .col(big_integer_null(NoteSuggestion::EndOffset))
                .col(
                    text(NoteSuggestion::Status)
                        .default("open")
                        .check(Expr::col(NoteSuggestion::Status).is_in(["open", "accepted", "rejected"])),
                )
                .col(big_integer(NoteSuggestion::CreatedAt))
                .col(big_integer_null(NoteSuggestion::ResolvedAt))
                .col(text_null(NoteSuggestion::ResolvedBy))
                .foreign_key(
                    ForeignKey::create()
                        .from(NoteSuggestion::Table, NoteSuggestion::NoteId)
                        .to(Note::Table, Note::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("note_suggestion_by_note")
                .table(NoteSuggestion::Table)
                .col(NoteSuggestion::NoteId)
                .col(NoteSuggestion::CreatedAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("note_suggestion_by_note_created_id")
                .table(NoteSuggestion::Table)
                .col(NoteSuggestion::NoteId)
                .col(NoteSuggestion::CreatedAt)
                .col(NoteSuggestion::Id)
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(NoteCollab::Table)
                .if_not_exists()
                .col(text(NoteCollab::NoteId).primary_key())
                .col(blob(NoteCollab::Snapshot))
                .col(big_integer(NoteCollab::UpdatedAt))
                .foreign_key(
                    ForeignKey::create()
                        .from(NoteCollab::Table, NoteCollab::NoteId)
                        .to(Note::Table, Note::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("note_collab_updated")
                .table(NoteCollab::Table)
                .col((NoteCollab::UpdatedAt, IndexOrder::Desc))
                .col(NoteCollab::NoteId)
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(EntityLink::Table)
                .if_not_exists()
                .col(text(EntityLink::SourceKind))
                .col(text(EntityLink::SourceId))
                .col(text(EntityLink::Kind))
                .col(text(EntityLink::TargetKind))
                .col(text(EntityLink::TargetId))
                .col(text(EntityLink::Origin).default("explicit"))
                .col(text_null(EntityLink::Reason))
                .col(text(EntityLink::CreatedBy).default("user:self"))
                .col(big_integer(EntityLink::CreatedAt))
                .primary_key(
                    Index::create()
                        .col(EntityLink::SourceKind)
                        .col(EntityLink::SourceId)
                        .col(EntityLink::Kind)
                        .col(EntityLink::TargetKind)
                        .col(EntityLink::TargetId),
                )
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("idx_entity_link_target")
                .table(EntityLink::Table)
                .col(EntityLink::TargetKind)
                .col(EntityLink::TargetId)
                .col(EntityLink::Kind)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("idx_entity_link_target_created")
                .table(EntityLink::Table)
                .col(EntityLink::TargetKind)
                .col(EntityLink::TargetId)
                .col(EntityLink::CreatedAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("idx_entity_link_source_origin")
                .table(EntityLink::Table)
                .col(EntityLink::SourceKind)
                .col(EntityLink::SourceId)
                .col(EntityLink::Origin)
                .col(EntityLink::CreatedAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("idx_entity_link_source_created")
                .table(EntityLink::Table)
                .col(EntityLink::SourceKind)
                .col(EntityLink::SourceId)
                .col(EntityLink::CreatedAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("idx_entity_link_primary_slot")
                .table(EntityLink::Table)
                .unique()
                .col(EntityLink::SourceKind)
                .col(EntityLink::SourceId)
                .col(EntityLink::Kind)
                .and_where(Expr::col(EntityLink::Kind).is_in(["primary_thread", "primary_project"]))
                .to_owned(),
        ],
    )
    .await
}

async fn create_work_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Issue::Table)
                .if_not_exists()
                .col(text(Issue::Id).primary_key())
                .col(big_integer_uniq(Issue::Number))
                .col(text(Issue::Title))
                .col(text_null(Issue::Repo))
                .col(text_null(Issue::MachineId))
                .col(text(Issue::Priority))
                .col(text(Issue::Status).default("backlog"))
                .col(big_integer_null(Issue::Rank))
                .col(text(Issue::Deliver))
                .col(text_null(Issue::Parent))
                .col(big_integer(Issue::CreatedAt))
                .col(big_integer_null(Issue::QueuedAt))
                .col(big_integer_null(Issue::ClosedAt))
                .col(big_integer_null(Issue::ReviewedAt))
                .col(text_null(Issue::Canceled))
                .col(text_null(Issue::Delivered))
                .col(text(Issue::Mandate))
                .col(text_null(Issue::Constraints))
                .col(text_null(Issue::Conflict))
                .col(text_null(Issue::LastRun))
                .col(text_null(Issue::Answer))
                .col(text_null(Issue::DeliveryEvidence))
                .col(text(Issue::BlockedBy))
                .col(text(Issue::Findings))
                .col(text(Issue::Questions))
                .col(text(Issue::Assignments))
                .col(text(Issue::Attachments).default("[]"))
                .col(text(Issue::TagsJson).default("[]"))
                .col(big_integer_null(Issue::StartAt))
                .col(big_integer_null(Issue::DueAt))
                .col(text_null(Issue::Owner))
                .col(text(Issue::BodyNoteId))
                .col(text_null(Issue::AutoReview))
                .col(text_null(Issue::AcceptanceNoteId))
                .col(text_null(Issue::Acceptance))
                .col(big_integer(Issue::Revision).default(1))
                .foreign_key(
                    ForeignKey::create()
                        .from(Issue::Table, Issue::BodyNoteId)
                        .to(Note::Table, Note::Id)
                        .on_delete(ForeignKeyAction::Restrict),
                )
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("issue_parent")
                .table(Issue::Table)
                .col(Issue::Parent)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("issue_status_rank")
                .table(Issue::Table)
                .col(Issue::Status)
                .col(Issue::Rank)
                .col(Issue::Number)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("issue_by_body_note")
                .table(Issue::Table)
                .col(Issue::BodyNoteId)
                .to_owned(),
        ],
    )
    .await?;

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
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("idx_issue_comment_issue_created")
                .table(IssueComment::Table)
                .col(IssueComment::IssueId)
                .col(IssueComment::CreatedAt)
                .col(IssueComment::Id)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("idx_issue_comment_issue_send_key")
                .table(IssueComment::Table)
                .col(IssueComment::IssueId)
                .col(IssueComment::SendKey)
                .unique()
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(Cron::Table)
                .if_not_exists()
                .col(text(Cron::Id).primary_key())
                .col(text(Cron::Name))
                .col(text(Cron::Body))
                .col(text(Cron::ChannelId))
                .col(text_null(Cron::Agent))
                .col(text_null(Cron::Repo))
                .col(text_null(Cron::IssueId))
                .col(text(Cron::Spec))
                .col(text(Cron::Tz))
                .col(boolean(Cron::Enabled).default(true))
                .col(big_integer(Cron::CreatedAt))
                .col(big_integer_null(Cron::LastRun))
                .col(
                    text(Cron::SetBy)
                        .default("user")
                        .check(Expr::col(Cron::SetBy).is_in(["user", "agent", "system"])),
                )
                .col(boolean(Cron::Pending).default(false))
                .col(big_integer(Cron::Revision).default(1))
                .foreign_key(
                    ForeignKey::create()
                        .from(Cron::Table, Cron::IssueId)
                        .to(Issue::Table, Issue::Id)
                        .on_delete(ForeignKeyAction::SetNull),
                )
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("cron_by_channel")
                .table(Cron::Table)
                .col(Cron::ChannelId)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("cron_by_issue")
                .table(Cron::Table)
                .col(Cron::IssueId)
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(Pull::Table)
                .if_not_exists()
                .col(text(Pull::Id).primary_key())
                .col(text(Pull::Platform).check(Expr::col(Pull::Platform).is_in(["github", "gitlab"])))
                .col(text(Pull::Repo))
                .col(big_integer(Pull::Number))
                .col(text(Pull::Url))
                .col(text(Pull::Branch).default(""))
                .col(text(Pull::Base).default(""))
                .col(text(Pull::State).check(Expr::col(Pull::State).is_in(["open", "merged", "closed"])))
                .col(text_null(Pull::IssueId))
                .col(text(Pull::CheckFingerprint).default(""))
                .col(big_integer(Pull::CheckRevision).default(0))
                .col(text(Pull::KnownEvents).default("[]"))
                .col(big_integer(Pull::CreatedAt))
                .col(big_integer(Pull::UpdatedAt))
                .foreign_key(
                    ForeignKey::create()
                        .from(Pull::Table, Pull::IssueId)
                        .to(Issue::Table, Issue::Id)
                        .on_delete(ForeignKeyAction::SetNull),
                )
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("pull_repo_number_uidx")
                .table(Pull::Table)
                .col(Pull::Repo)
                .col(Pull::Number)
                .unique()
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("pull_by_issue")
                .table(Pull::Table)
                .col(Pull::IssueId)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("pull_by_state")
                .table(Pull::Table)
                .col(Pull::State)
                .and_where(Expr::col(Pull::State).eq("open"))
                .to_owned(),
        ],
    )
    .await
}

async fn create_session_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Session::Table)
                .if_not_exists()
                .col(text(Session::Id).primary_key())
                .col(text(Session::Controller))
                .col(text_null(Session::Role))
                .col(text(Session::Name))
                .col(text_null(Session::Profile))
                .col(text(Session::Runtime))
                .col(text(Session::Brief))
                .col(text_null(Session::Cwd))
                .col(text(Session::Policy))
                .col(text(Session::Bindings))
                .col(big_integer(Session::HiredAt))
                .col(big_integer(Session::Runs))
                .col(text_null(Session::LastRun))
                .col(text_null(Session::Spent))
                .col(text_null(Session::ToolConnections))
                .col(text_null(Session::Machine))
                .col(text(Session::Phase))
                .col(boolean(Session::Departed).default(false))
                .col(text_null(Session::Title))
                .col(text_null(Session::Model))
                .col(text_null(Session::Effort))
                .col(text_null(Session::PermissionMode))
                .col(text_null(Session::AgentSession))
                .col(text_null(Session::Base))
                .col(text_null(Session::Run))
                .col(text_null(Session::HelperMode))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("session_departed")
                .table(Session::Table)
                .col(Session::Departed)
                .col(Session::HiredAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("session_departed_hired_id")
                .table(Session::Table)
                .col(Session::Departed)
                .col(Session::HiredAt)
                .col(Session::Id)
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(SessionRun::Table)
                .if_not_exists()
                .col(text(SessionRun::Id).primary_key())
                .col(text(SessionRun::Session))
                .col(text(SessionRun::TriggeredBy))
                .col(text(SessionRun::Heard))
                .col(big_integer(SessionRun::StartedAt))
                .col(big_integer_null(SessionRun::EndedAt))
                .col(text_null(SessionRun::Outcome))
                .col(text(SessionRun::Summary))
                .col(text_null(SessionRun::Spent))
                .col(text_null(SessionRun::SubagentSummary))
                .col(boolean(SessionRun::NeedsReconciliation).default(false))
                .col(text_null(SessionRun::Fix))
                .col(big_integer_null(SessionRun::Pgid))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("session_run_session")
                .table(SessionRun::Table)
                .col(SessionRun::Session)
                .col((SessionRun::StartedAt, IndexOrder::Desc))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("session_run_session_started_id")
                .table(SessionRun::Table)
                .col(SessionRun::Session)
                .col((SessionRun::StartedAt, IndexOrder::Desc))
                .col((SessionRun::Id, IndexOrder::Desc))
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(SessionMailbox::Table)
                .if_not_exists()
                .col(big_pk_auto(SessionMailbox::Id))
                .col(text(SessionMailbox::SessionId))
                .col(text_uniq(SessionMailbox::IdempotencyKey))
                .col(text(SessionMailbox::Source))
                .col(text_null(SessionMailbox::SourceMessageId))
                .col(text(SessionMailbox::Payload))
                .col(text(SessionMailbox::Status))
                .col(big_integer(SessionMailbox::CreatedAt))
                .col(big_integer(SessionMailbox::UpdatedAt))
                .col(text_null(SessionMailbox::Result))
                .col(big_integer_null(SessionMailbox::LockedUntil))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("session_mailbox_pending")
                .table(SessionMailbox::Table)
                .col(SessionMailbox::SessionId)
                .col(SessionMailbox::Status)
                .col(SessionMailbox::Id)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("session_mailbox_source_message")
                .table(SessionMailbox::Table)
                .col(SessionMailbox::SourceMessageId)
                .col(SessionMailbox::Status)
                .and_where(Expr::col(SessionMailbox::SourceMessageId).is_not_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("session_mailbox_settled_prune")
                .table(SessionMailbox::Table)
                .col(SessionMailbox::UpdatedAt)
                .col(SessionMailbox::Id)
                .and_where(Expr::col(SessionMailbox::Status).is_not_in(["pending", "claimed"]))
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(SessionEvent::Table)
                .if_not_exists()
                .col(text(SessionEvent::SessionId))
                .col(big_integer(SessionEvent::Seq))
                .col(text_null(SessionEvent::RunId))
                .col(text_null(SessionEvent::EventType))
                .col(text(SessionEvent::Payload))
                .primary_key(Index::create().col(SessionEvent::SessionId).col(SessionEvent::Seq))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("session_event_run")
                .table(SessionEvent::Table)
                .col(SessionEvent::SessionId)
                .col(SessionEvent::RunId)
                .col(SessionEvent::Seq)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("session_event_telemetry")
                .table(SessionEvent::Table)
                .col(SessionEvent::SessionId)
                .col(SessionEvent::Seq)
                .and_where(Expr::col(SessionEvent::EventType).is_in(["llm/usage", "llm/retry", "run/error"]))
                .to_owned(),
        ],
    )
    .await
}

async fn create_channel_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(ChannelParticipant::Table)
                .if_not_exists()
                .col(text(ChannelParticipant::ChannelId))
                .col(text(ChannelParticipant::ParticipantId))
                .col(text(ChannelParticipant::Kind).check(Expr::col(ChannelParticipant::Kind).is_in(["user", "agent", "system"])))
                .col(text(ChannelParticipant::Name))
                .col(text_null(ChannelParticipant::AgentId))
                .col(boolean(ChannelParticipant::IsHome).default(false))
                .col(big_integer_null(ChannelParticipant::FromNumber))
                .col(big_integer(ChannelParticipant::ReadNumber).default(0))
                .col(big_integer_null(ChannelParticipant::ReadAt))
                .col(big_integer(ChannelParticipant::JoinedAt))
                .col(big_integer_null(ChannelParticipant::LeftAt))
                .primary_key(Index::create().col(ChannelParticipant::ChannelId).col(ChannelParticipant::ParticipantId))
                .check(
                    Expr::col(ChannelParticipant::Kind)
                        .eq("agent")
                        .or(Expr::col(ChannelParticipant::AgentId).is_null()),
                )
                .to_owned(),
        )
        .await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("channel_participant_by_participant")
                .table(ChannelParticipant::Table)
                .col(ChannelParticipant::ParticipantId)
                .col(ChannelParticipant::ChannelId)
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(Channel::Table)
                .if_not_exists()
                .col(text(Channel::Id).primary_key())
                .col(text(Channel::Type).check(Expr::col(Channel::Type).is_in(["channel", "direct", "thread"])))
                .col(boolean(Channel::IsDefault).default(false))
                .col(text_null(Channel::RootId).unique_key())
                .col(big_integer_null(Channel::RootNumber))
                .col(big_integer_null(Channel::LastNumber))
                .col(big_integer(Channel::ReplyCount).default(0))
                .col(big_integer(Channel::CreatedAt))
                .col(text_null(Channel::Name))
                .col(text_null(Channel::Description))
                .col(text_null(Channel::Repo))
                .col(text_null(Channel::ParentId))
                .col(big_integer(Channel::Revision).default(0))
                .col(text_null(Channel::Category))
                .col(big_integer_null(Channel::Position))
                .col(big_integer_null(Channel::ArchivedAt))
                .col(
                    text(Channel::Notify)
                        .default("all")
                        .check(Expr::col(Channel::Notify).is_in(["all", "mentions", "none"])),
                )
                .foreign_key(ForeignKey::create().from(Channel::Table, Channel::ParentId).to(Channel::Table, Channel::Id))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("channel_by_name")
                .table(Channel::Table)
                .col(Channel::Name)
                .unique()
                .and_where(Expr::col(Channel::Name).is_not_null())
                .and_where(Expr::col(Channel::Type).ne("thread"))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_one_default")
                .table(Channel::Table)
                .col(Channel::IsDefault)
                .unique()
                .and_where(Expr::col(Channel::IsDefault).eq(true))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_by_parent")
                .table(Channel::Table)
                .col(Channel::ParentId)
                .and_where(Expr::col(Channel::ParentId).is_not_null())
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(ChannelMessage::Table)
                .if_not_exists()
                .col(text(ChannelMessage::Id).primary_key())
                .col(text(ChannelMessage::ChannelId))
                .col(big_integer(ChannelMessage::Number))
                .col(text(ChannelMessage::SenderId))
                .col(text(ChannelMessage::SenderKind))
                .col(text(ChannelMessage::SenderName))
                .col(text_null(ChannelMessage::SenderAgent))
                .col(text(ChannelMessage::Kind).check(Expr::col(ChannelMessage::Kind).is_in(["chat", "dispatch", "report", "notice"])))
                .col(text(ChannelMessage::Body))
                .col(text_null(ChannelMessage::Meta))
                .col(text_null(ChannelMessage::SystemCode))
                .col(text_null(ChannelMessage::SendKey))
                .col(big_integer(ChannelMessage::CreatedAt))
                .col(big_integer(ChannelMessage::Revision))
                .col(big_integer_null(ChannelMessage::ReplyNumber))
                .col(big_integer_null(ChannelMessage::EditedAt))
                .col(big_integer_null(ChannelMessage::DeletedAt))
                .col(big_integer_null(ChannelMessage::PinnedAt))
                .col(text_null(ChannelMessage::Reactions))
                .col(boolean(ChannelMessage::HasFile).default(false))
                .col(boolean(ChannelMessage::HasImage).default(false))
                .col(boolean(ChannelMessage::HasLink).default(false))
                .foreign_key(
                    ForeignKey::create()
                        .from(ChannelMessage::Table, ChannelMessage::ChannelId)
                        .to(Channel::Table, Channel::Id),
                )
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("channel_message_channel_number_uidx")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::ChannelId)
                .col(ChannelMessage::Number)
                .unique()
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_channel_revision_uidx")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::ChannelId)
                .col(ChannelMessage::Revision)
                .unique()
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_by_channel")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::ChannelId)
                .col(ChannelMessage::Number)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_by_sender")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::SenderId)
                .col(ChannelMessage::Id)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_send_key")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::SenderId)
                .col(ChannelMessage::SendKey)
                .unique()
                .and_where(Expr::col(ChannelMessage::SendKey).is_not_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_system_code")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::ChannelId)
                .col(ChannelMessage::SystemCode)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_kind_id")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::Kind)
                .col((ChannelMessage::Id, IndexOrder::Desc))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_pinned")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::ChannelId)
                .col((ChannelMessage::PinnedAt, IndexOrder::Desc))
                .and_where(Expr::col(ChannelMessage::PinnedAt).is_not_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_search_active")
                .table(ChannelMessage::Table)
                .col((ChannelMessage::Id, IndexOrder::Desc))
                .col(ChannelMessage::CreatedAt)
                .and_where(Expr::col(ChannelMessage::DeletedAt).is_null())
                .and_where(Expr::col(ChannelMessage::Kind).ne("notice"))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_has_file")
                .table(ChannelMessage::Table)
                .col((ChannelMessage::Id, IndexOrder::Desc))
                .col(ChannelMessage::CreatedAt)
                .and_where(Expr::col(ChannelMessage::HasFile).eq(true))
                .and_where(Expr::col(ChannelMessage::DeletedAt).is_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_has_image")
                .table(ChannelMessage::Table)
                .col((ChannelMessage::Id, IndexOrder::Desc))
                .col(ChannelMessage::CreatedAt)
                .and_where(Expr::col(ChannelMessage::HasImage).eq(true))
                .and_where(Expr::col(ChannelMessage::DeletedAt).is_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_has_link")
                .table(ChannelMessage::Table)
                .col((ChannelMessage::Id, IndexOrder::Desc))
                .col(ChannelMessage::CreatedAt)
                .and_where(Expr::col(ChannelMessage::HasLink).eq(true))
                .and_where(Expr::col(ChannelMessage::DeletedAt).is_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_channel_sender_id")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::ChannelId)
                .col(ChannelMessage::SenderId)
                .col((ChannelMessage::Id, IndexOrder::Desc))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_message_channel_kind")
                .table(ChannelMessage::Table)
                .col(ChannelMessage::ChannelId)
                .col(ChannelMessage::Kind)
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(ChannelMention::Table)
                .if_not_exists()
                .col(text(ChannelMention::MessageId))
                .col(text(ChannelMention::TargetId))
                .primary_key(Index::create().col(ChannelMention::MessageId).col(ChannelMention::TargetId))
                .foreign_key(
                    ForeignKey::create()
                        .from(ChannelMention::Table, ChannelMention::MessageId)
                        .to(ChannelMessage::Table, ChannelMessage::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("channel_mention_by_target")
                .table(ChannelMention::Table)
                .col(ChannelMention::TargetId)
                .col(ChannelMention::MessageId)
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(ChannelDelivery::Table)
                .if_not_exists()
                .col(big_pk_auto(ChannelDelivery::Id))
                .col(text(ChannelDelivery::MessageId))
                .col(text(ChannelDelivery::ChannelId))
                .col(text(ChannelDelivery::RecipientKind).check(Expr::col(ChannelDelivery::RecipientKind).is_in(["user", "agent", "session"])))
                .col(text(ChannelDelivery::RecipientId))
                .col(text(ChannelDelivery::Reason).check(Expr::col(ChannelDelivery::Reason).is_in([
                    "mention",
                    "everyone",
                    "own_thread",
                    "member",
                    "channel",
                    "direct",
                    "addressed",
                ])))
                .col(boolean(ChannelDelivery::Wakes).default(false))
                .col(text_null(ChannelDelivery::HeldBy).check(Expr::col(ChannelDelivery::HeldBy).is_in(["hop_limit", "cooldown"])))
                .col(
                    text(ChannelDelivery::Status)
                        .default("pending")
                        .check(Expr::col(ChannelDelivery::Status).is_in(["pending", "delivered", "withdrawn", "failed"])),
                )
                .col(big_integer(ChannelDelivery::CreatedAt))
                .col(big_integer_null(ChannelDelivery::SettledAt))
                .foreign_key(
                    ForeignKey::create()
                        .from(ChannelDelivery::Table, ChannelDelivery::MessageId)
                        .to(ChannelMessage::Table, ChannelMessage::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .foreign_key(
                    ForeignKey::create()
                        .from(ChannelDelivery::Table, ChannelDelivery::ChannelId)
                        .to(Channel::Table, Channel::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("channel_delivery_msg_recipient_uidx")
                .table(ChannelDelivery::Table)
                .col(ChannelDelivery::MessageId)
                .col(ChannelDelivery::RecipientKind)
                .col(ChannelDelivery::RecipientId)
                .unique()
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_delivery_by_recipient")
                .table(ChannelDelivery::Table)
                .col(ChannelDelivery::RecipientKind)
                .col(ChannelDelivery::RecipientId)
                .col(ChannelDelivery::Status)
                .col(ChannelDelivery::Id)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_delivery_by_message")
                .table(ChannelDelivery::Table)
                .col(ChannelDelivery::MessageId)
                .col(ChannelDelivery::Status)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_delivery_kind_pending_id")
                .table(ChannelDelivery::Table)
                .col(ChannelDelivery::RecipientKind)
                .col(ChannelDelivery::Id)
                .and_where(Expr::col(ChannelDelivery::Status).eq("pending"))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("channel_delivery_settled_prune")
                .table(ChannelDelivery::Table)
                .col(ChannelDelivery::SettledAt)
                .col(ChannelDelivery::Id)
                .and_where(Expr::col(ChannelDelivery::Status).ne("pending"))
                .and_where(Expr::col(ChannelDelivery::SettledAt).is_not_null())
                .to_owned(),
        ],
    )
    .await
}

async fn create_connector_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(ConnectorAccount::Table)
                .if_not_exists()
                .col(text(ConnectorAccount::Connector).primary_key())
                .col(text(ConnectorAccount::Secrets))
                .col(text_null(ConnectorAccount::UserId))
                .col(text_null(ConnectorAccount::PairCode))
                .col(text(ConnectorAccount::Cursor).default(""))
                .col(text_null(ConnectorAccount::ReplyContext))
                .col(big_integer_null(ConnectorAccount::LastInbound))
                .col(big_integer_null(ConnectorAccount::PausedUntil))
                .col(big_integer(ConnectorAccount::ConnectedAt))
                .col(text_null(ConnectorAccount::ChannelId))
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(ConnectorInbound::Table)
                .if_not_exists()
                .col(big_pk_auto(ConnectorInbound::Seq))
                .col(text(ConnectorInbound::Connector))
                .col(text(ConnectorInbound::ExtId))
                .col(text(ConnectorInbound::FromId))
                .col(text(ConnectorInbound::Body))
                .col(text(ConnectorInbound::Reply))
                .col(text(ConnectorInbound::Quoted))
                .col(text_null(ConnectorInbound::MessageId))
                .col(big_integer(ConnectorInbound::CreatedAt))
                .col(boolean(ConnectorInbound::Delivered).default(false))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("connector_inbound_ext_uidx")
                .table(ConnectorInbound::Table)
                .col(ConnectorInbound::Connector)
                .col(ConnectorInbound::ExtId)
                .unique()
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("connector_inbound_pending")
                .table(ConnectorInbound::Table)
                .col(ConnectorInbound::Connector)
                .col(ConnectorInbound::Seq)
                .and_where(Expr::col(ConnectorInbound::Delivered).eq(false))
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(ConnectorOutbox::Table)
                .if_not_exists()
                .col(big_pk_auto(ConnectorOutbox::Seq))
                .col(text(ConnectorOutbox::Connector))
                .col(text(ConnectorOutbox::MessageId))
                .col(text(ConnectorOutbox::Body))
                .col(text(ConnectorOutbox::State).default("pending").check(Expr::col(ConnectorOutbox::State).is_in([
                    "pending",
                    "processing",
                    "sent",
                    "dropped",
                ])))
                .col(text_null(ConnectorOutbox::ExtId))
                .col(text_null(ConnectorOutbox::Error))
                .col(big_integer(ConnectorOutbox::CreatedAt))
                .col(big_integer_null(ConnectorOutbox::SentAt))
                .col(big_integer_null(ConnectorOutbox::LockedUntil))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("connector_outbox_waiting")
                .table(ConnectorOutbox::Table)
                .col(ConnectorOutbox::Connector)
                .col(ConnectorOutbox::State)
                .col(ConnectorOutbox::Seq)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("connector_outbox_ext")
                .table(ConnectorOutbox::Table)
                .col(ConnectorOutbox::Connector)
                .col(ConnectorOutbox::ExtId)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("connector_outbox_message")
                .table(ConnectorOutbox::Table)
                .col(ConnectorOutbox::Connector)
                .col(ConnectorOutbox::MessageId)
                .col(ConnectorOutbox::State)
                .to_owned(),
        ],
    )
    .await
}

async fn create_media_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Attachment::Table)
                .if_not_exists()
                .col(text(Attachment::Id).primary_key())
                .col(text(Attachment::Name))
                .col(text(Attachment::Type))
                .col(big_integer(Attachment::Size))
                .col(big_integer(Attachment::CreatedAt))
                .to_owned(),
        )
        .await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("attachment_created_at")
                .table(Attachment::Table)
                .col(Attachment::CreatedAt)
                .col(Attachment::Id)
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(MediaLibraryItem::Table)
                .if_not_exists()
                .col(text(MediaLibraryItem::AttachmentId).primary_key())
                .col(text(MediaLibraryItem::Kind).check(Expr::col(MediaLibraryItem::Kind).is_in(["generated", "uploaded", "fetched"])))
                .col(text(MediaLibraryItem::Origin))
                .col(big_integer(MediaLibraryItem::AddedAt))
                .col(big_integer(MediaLibraryItem::LastAt))
                .col(text_null(MediaLibraryItem::SourceJobId))
                .col(big_integer_null(MediaLibraryItem::RemovedAt))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("media_library_item_recent")
                .table(MediaLibraryItem::Table)
                .col((MediaLibraryItem::LastAt, IndexOrder::Desc))
                .col(MediaLibraryItem::AttachmentId)
                .and_where(Expr::col(MediaLibraryItem::RemovedAt).is_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("media_library_item_by_job")
                .table(MediaLibraryItem::Table)
                .col(MediaLibraryItem::SourceJobId)
                .unique()
                .and_where(Expr::col(MediaLibraryItem::SourceJobId).is_not_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("media_library_item_kind_recent")
                .table(MediaLibraryItem::Table)
                .col(MediaLibraryItem::Kind)
                .col((MediaLibraryItem::LastAt, IndexOrder::Desc))
                .col(MediaLibraryItem::AttachmentId)
                .and_where(Expr::col(MediaLibraryItem::RemovedAt).is_null())
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(MediaInput::Table)
                .if_not_exists()
                .col(text(MediaInput::Id).primary_key())
                .col(text(MediaInput::Metadata))
                .col(big_integer(MediaInput::Size))
                .col(text(MediaInput::Phase))
                .col(text_null(MediaInput::Hash))
                .col(big_integer(MediaInput::CreatedAt))
                .col(big_integer(MediaInput::ExpiresAt))
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(MediaInputPin::Table)
                .if_not_exists()
                .col(text(MediaInputPin::InputId))
                .col(text(MediaInputPin::Holder))
                .primary_key(Index::create().col(MediaInputPin::InputId).col(MediaInputPin::Holder))
                .foreign_key(
                    ForeignKey::create()
                        .from(MediaInputPin::Table, MediaInputPin::InputId)
                        .to(MediaInput::Table, MediaInput::Id)
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;

    manager
        .create_table(
            Table::create()
                .table(MediaJob::Table)
                .if_not_exists()
                .col(text(MediaJob::Id).primary_key())
                .col(text(MediaJob::Kind))
                .col(text(MediaJob::Phase))
                .col(text(MediaJob::Data))
                .col(big_integer(MediaJob::CreatedAt))
                .col(big_integer(MediaJob::UpdatedAt))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("media_job_recent")
                .table(MediaJob::Table)
                .col((MediaJob::CreatedAt, IndexOrder::Desc))
                .col(MediaJob::Id)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("media_job_phase")
                .table(MediaJob::Table)
                .col(MediaJob::Phase)
                .to_owned(),
        ],
    )
    .await
}

async fn create_memory_and_remote_tables(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Memory::Table)
                .if_not_exists()
                .col(text(Memory::Id).primary_key())
                .col(text(Memory::Agent))
                .col(text(Memory::Kind))
                .col(text(Memory::Scope).default("agent"))
                .col(text_null(Memory::Title))
                .col(text(Memory::Body))
                .col(text_null(Memory::Repo))
                .col(text_null(Memory::Session))
                .col(text(Memory::Author))
                .col(big_integer(Memory::Importance).default(0))
                .col(text_null(Memory::ReplacedBy))
                .col(big_integer(Memory::CreatedAt))
                .col(big_integer(Memory::UpdatedAt))
                .col(big_integer(Memory::Recalled).default(0))
                .col(big_integer_null(Memory::RecalledAt))
                .to_owned(),
        )
        .await?;
    create_indexes(
        manager,
        [
            Index::create()
                .if_not_exists()
                .name("memory_agent")
                .table(Memory::Table)
                .col(Memory::Agent)
                .col(Memory::CreatedAt)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("memory_issue_session")
                .table(Memory::Table)
                .col(Memory::Agent)
                .col(Memory::Session)
                .unique()
                .and_where(Expr::col(Memory::Kind).eq("issue"))
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("memory_scope_kind")
                .table(Memory::Table)
                .col(Memory::Scope)
                .col(Memory::Kind)
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("memory_agent_active")
                .table(Memory::Table)
                .col(Memory::Agent)
                .col((Memory::CreatedAt, IndexOrder::Desc))
                .col((Memory::Id, IndexOrder::Desc))
                .and_where(Expr::col(Memory::ReplacedBy).is_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("memory_active_created")
                .table(Memory::Table)
                .col((Memory::CreatedAt, IndexOrder::Desc))
                .col((Memory::Id, IndexOrder::Desc))
                .and_where(Expr::col(Memory::ReplacedBy).is_null())
                .to_owned(),
            Index::create()
                .if_not_exists()
                .name("memory_farm_profiles")
                .table(Memory::Table)
                .col(Memory::Scope)
                .col(Memory::Kind)
                .col((Memory::Importance, IndexOrder::Desc))
                .col((Memory::UpdatedAt, IndexOrder::Desc))
                .col((Memory::Id, IndexOrder::Desc))
                .and_where(Expr::col(Memory::ReplacedBy).is_null())
                .to_owned(),
        ],
    )
    .await?;

    manager
        .create_table(
            Table::create()
                .table(RemoteDevice::Table)
                .if_not_exists()
                .col(text(RemoteDevice::Id).primary_key())
                .col(text(RemoteDevice::Name))
                .col(text(RemoteDevice::Platform))
                .col(text_uniq(RemoteDevice::TokenHash))
                .col(text(RemoteDevice::Scope))
                .col(big_integer(RemoteDevice::CreatedAt))
                .col(big_integer_null(RemoteDevice::LastSeenAt))
                .col(big_integer_null(RemoteDevice::ExpiresAt))
                .col(big_integer_null(RemoteDevice::RevokedAt))
                .to_owned(),
        )
        .await
}

async fn create_sqlite_fts5_indexes(conn: &SchemaManagerConnection<'_>) -> Result<(), DbErr> {
    let ddl = [
        "CREATE VIRTUAL TABLE IF NOT EXISTS channel_message_fts USING fts5(body, content='channel_message', content_rowid='rowid', tokenize='trigram')",
        "CREATE TRIGGER IF NOT EXISTS channel_message_fts_ai AFTER INSERT ON channel_message BEGIN \
             INSERT INTO channel_message_fts(rowid, body) VALUES (new.rowid, new.body); \
         END",
        "CREATE TRIGGER IF NOT EXISTS channel_message_fts_ad AFTER DELETE ON channel_message BEGIN \
             INSERT INTO channel_message_fts(channel_message_fts, rowid, body) VALUES ('delete', old.rowid, old.body); \
         END",
        "CREATE TRIGGER IF NOT EXISTS channel_message_fts_au AFTER UPDATE OF body ON channel_message BEGIN \
             INSERT INTO channel_message_fts(channel_message_fts, rowid, body) VALUES ('delete', old.rowid, old.body); \
             INSERT INTO channel_message_fts(rowid, body) VALUES (new.rowid, new.body); \
         END",
        "INSERT INTO channel_message_fts(channel_message_fts) VALUES ('rebuild')",
        "CREATE VIRTUAL TABLE IF NOT EXISTS memory_fts USING fts5(title, body, content='memory', content_rowid='rowid', tokenize='trigram')",
        "CREATE TRIGGER IF NOT EXISTS memory_fts_ai AFTER INSERT ON memory BEGIN \
             INSERT INTO memory_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body); \
         END",
        "CREATE TRIGGER IF NOT EXISTS memory_fts_ad AFTER DELETE ON memory BEGIN \
             INSERT INTO memory_fts(memory_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body); \
         END",
        "CREATE TRIGGER IF NOT EXISTS memory_fts_au AFTER UPDATE OF title, body ON memory BEGIN \
             INSERT INTO memory_fts(memory_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body); \
             INSERT INTO memory_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body); \
         END",
        "INSERT INTO memory_fts(memory_fts) VALUES ('rebuild')",
        "CREATE VIRTUAL TABLE IF NOT EXISTS attachment_fts USING fts5(name, content='attachment', content_rowid='rowid', tokenize='trigram')",
        "CREATE TRIGGER IF NOT EXISTS attachment_fts_ai AFTER INSERT ON attachment BEGIN \
             INSERT INTO attachment_fts(rowid, name) VALUES (new.rowid, new.name); \
         END",
        "CREATE TRIGGER IF NOT EXISTS attachment_fts_ad AFTER DELETE ON attachment BEGIN \
             INSERT INTO attachment_fts(attachment_fts, rowid, name) VALUES ('delete', old.rowid, old.name); \
         END",
        "CREATE TRIGGER IF NOT EXISTS attachment_fts_au AFTER UPDATE OF name ON attachment BEGIN \
             INSERT INTO attachment_fts(attachment_fts, rowid, name) VALUES ('delete', old.rowid, old.name); \
             INSERT INTO attachment_fts(rowid, name) VALUES (new.rowid, new.name); \
         END",
        "INSERT INTO attachment_fts(attachment_fts) VALUES ('rebuild')",
    ];
    for sql in ddl {
        conn.execute_unprepared(sql).await?;
    }
    Ok(())
}

async fn create_postgres_search_indexes(conn: &SchemaManagerConnection<'_>) -> Result<(), DbErr> {
    conn.execute_unprepared("CREATE INDEX IF NOT EXISTS channel_message_body_tsv_idx ON channel_message USING gin (to_tsvector('simple', body))")
        .await?;

    if conn.execute_unprepared("CREATE EXTENSION IF NOT EXISTS pg_trgm").await.is_ok() {
        for sql in [
            "CREATE INDEX IF NOT EXISTS channel_message_body_trgm_idx ON channel_message USING gin (LOWER(body) gin_trgm_ops)",
            "CREATE INDEX IF NOT EXISTS memory_text_trgm_idx ON memory USING gin (LOWER(COALESCE(title, '') || ' ' || body) gin_trgm_ops)",
            "CREATE INDEX IF NOT EXISTS attachment_name_trgm_idx ON attachment USING gin (LOWER(name) gin_trgm_ops)",
        ] {
            conn.execute_unprepared(sql).await?;
        }
    }
    Ok(())
}

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        create_kit_tables(manager).await?;
        create_note_tables(manager).await?;
        create_work_tables(manager).await?;
        create_session_tables(manager).await?;
        create_channel_tables(manager).await?;
        create_connector_tables(manager).await?;
        create_media_tables(manager).await?;
        create_memory_and_remote_tables(manager).await?;

        let conn = manager.get_connection();
        match conn.get_database_backend() {
            DatabaseBackend::Postgres => create_postgres_search_indexes(conn).await?,
            _ => create_sqlite_fts5_indexes(conn).await?,
        }
        Ok(())
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        let conn = manager.get_connection();
        match conn.get_database_backend() {
            DatabaseBackend::Postgres => {
                for sql in [
                    "DROP INDEX IF EXISTS channel_message_body_trgm_idx",
                    "DROP INDEX IF EXISTS channel_message_body_tsv_idx",
                    "DROP INDEX IF EXISTS memory_text_trgm_idx",
                    "DROP INDEX IF EXISTS attachment_name_trgm_idx",
                ] {
                    conn.execute_unprepared(sql).await?;
                }
            }
            _ => {
                for sql in [
                    "DROP TRIGGER IF EXISTS channel_message_fts_ai",
                    "DROP TRIGGER IF EXISTS channel_message_fts_ad",
                    "DROP TRIGGER IF EXISTS channel_message_fts_au",
                    "DROP TABLE IF EXISTS channel_message_fts",
                    "DROP TRIGGER IF EXISTS memory_fts_ai",
                    "DROP TRIGGER IF EXISTS memory_fts_ad",
                    "DROP TRIGGER IF EXISTS memory_fts_au",
                    "DROP TABLE IF EXISTS memory_fts",
                    "DROP TRIGGER IF EXISTS attachment_fts_ai",
                    "DROP TRIGGER IF EXISTS attachment_fts_ad",
                    "DROP TRIGGER IF EXISTS attachment_fts_au",
                    "DROP TABLE IF EXISTS attachment_fts",
                ] {
                    conn.execute_unprepared(sql).await?;
                }
            }
        }

        for table in [
            RemoteDevice::Table.into_iden(),
            Memory::Table.into_iden(),
            MediaJob::Table.into_iden(),
            MediaInputPin::Table.into_iden(),
            MediaInput::Table.into_iden(),
            MediaLibraryItem::Table.into_iden(),
            Attachment::Table.into_iden(),
            ConnectorOutbox::Table.into_iden(),
            ConnectorInbound::Table.into_iden(),
            ConnectorAccount::Table.into_iden(),
            ChannelDelivery::Table.into_iden(),
            ChannelMention::Table.into_iden(),
            ChannelMessage::Table.into_iden(),
            Channel::Table.into_iden(),
            ChannelParticipant::Table.into_iden(),
            SessionEvent::Table.into_iden(),
            SessionMailbox::Table.into_iden(),
            SessionRun::Table.into_iden(),
            Session::Table.into_iden(),
            Pull::Table.into_iden(),
            Cron::Table.into_iden(),
            IssueComment::Table.into_iden(),
            Issue::Table.into_iden(),
            EntityLink::Table.into_iden(),
            NoteCollab::Table.into_iden(),
            NoteSuggestion::Table.into_iden(),
            NoteChange::Table.into_iden(),
            NoteVersion::Table.into_iden(),
            Note::Table.into_iden(),
            OutboxItem::Table.into_iden(),
            SeqCounter::Table.into_iden(),
        ] {
            manager.drop_table(Table::drop().if_exists().table(table).to_owned()).await?;
        }
        Ok(())
    }
}
