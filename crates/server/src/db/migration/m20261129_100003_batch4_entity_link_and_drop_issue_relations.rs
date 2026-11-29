//! Batch 4 storage consolidation:
//! 1. Upgrades `note_link` -> canonical composite-PK `entity_link(source_kind, source_id, kind, target_kind, target_id, origin, reason, created_by, created_at)`
//!    with reverse index `(target_kind, target_id, kind)`, source+origin index, and partial unique slot index (`primary_thread`, `primary_project`).
//! 2. Backfills legacy `note_link`, `issue.relations` (normalizing symmetric `related` to a single row),
//!    and `issue.repo` / `channel.repo` into canonical `entity_link` rows.
//! 3. Drops `note_link` and `issue.relations`.

use std::collections::{BTreeMap, HashSet};

use sea_orm::Statement;
use sea_orm_migration::{prelude::*, schema::*};
use serde_json::Value;
use vibevalley_kit::db::schema::batch_chunk_rows;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        create_entity_link_table(manager).await?;

        let mut rows: BTreeMap<LinkKey, LinkRow> = BTreeMap::new();
        let mut primary_slots: HashSet<(String, String, String)> = HashSet::new();

        collect_legacy_note_links(manager, &mut rows, &mut primary_slots).await?;
        collect_issue_relations_and_projects(manager, &mut rows, &mut primary_slots).await?;
        collect_channel_projects(manager, &mut rows, &mut primary_slots).await?;

        insert_entity_links(manager, rows.into_values().collect()).await?;

        if manager.has_table("note_link").await? {
            manager.drop_table(Table::drop().table(Alias::new("note_link")).if_exists().to_owned()).await?;
        }
        if manager.has_table("issue").await? && manager.has_column("issue", "relations").await? {
            manager.get_connection().execute_unprepared("ALTER TABLE issue DROP COLUMN relations").await?;
        }

        Ok(())
    }

    async fn down(&self, _manager: &SchemaManager) -> Result<(), DbErr> {
        Ok(())
    }
}

type LinkKey = (String, String, String, String, String);

struct LinkRow {
    source_kind: String,
    source_id: String,
    kind: String,
    target_kind: String,
    target_id: String,
    origin: String,
    reason: Option<String>,
    created_by: String,
    created_at: i64,
}

fn canon_kind(raw: &str) -> Option<&'static str> {
    match raw.trim() {
        "channel" | "talk" => Some("channel"),
        "message" => Some("message"),
        "issue" => Some("issue"),
        "project" | "repo" => Some("project"),
        "note" => Some("note"),
        "session" => Some("session"),
        "pull" => Some("pull"),
        _ => None,
    }
}

fn canon_relation(raw: &str) -> &'static str {
    match raw.trim() {
        "embed" => "embed",
        "mentions" => "mentions",
        "primary_thread" => "primary_thread",
        "discusses" => "discusses",
        "primary_project" => "primary_project",
        "in_project" => "in_project",
        "related" => "related",
        "duplicate" => "duplicate",
        "helper_session" => "helper_session",
        _ => "link",
    }
}

fn push_canonical_row(rows: &mut BTreeMap<LinkKey, LinkRow>, primary_slots: &mut HashSet<(String, String, String)>, mut row: LinkRow) {
    let Some(sk) = canon_kind(&row.source_kind) else {
        return;
    };
    let Some(tk) = canon_kind(&row.target_kind) else {
        return;
    };
    row.source_kind = sk.to_owned();
    row.target_kind = tk.to_owned();
    row.source_id = row.source_id.trim().to_owned();
    row.target_id = row.target_id.trim().to_owned();
    row.kind = canon_relation(&row.kind).to_owned();
    if row.source_id.is_empty() || row.target_id.is_empty() {
        return;
    }
    if row.source_kind == row.target_kind && row.source_id == row.target_id {
        return;
    }
    if row.kind == "related" && (row.source_kind.as_str(), row.source_id.as_str()) > (row.target_kind.as_str(), row.target_id.as_str()) {
        std::mem::swap(&mut row.source_kind, &mut row.target_kind);
        std::mem::swap(&mut row.source_id, &mut row.target_id);
    }
    if row.kind == "primary_thread" || row.kind == "primary_project" {
        if row.kind == "primary_thread" && (row.source_kind != "issue" || row.target_kind != "channel") {
            return;
        }
        if row.kind == "primary_project" && (!matches!(row.source_kind.as_str(), "issue" | "channel" | "note") || row.target_kind != "project") {
            return;
        }
        let slot_key = (row.source_kind.clone(), row.source_id.clone(), row.kind.clone());
        if !primary_slots.insert(slot_key) {
            return;
        }
    }
    let key = (
        row.source_kind.clone(),
        row.source_id.clone(),
        row.kind.clone(),
        row.target_kind.clone(),
        row.target_id.clone(),
    );
    rows.entry(key).or_insert(row);
}

async fn create_entity_link_table(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Alias::new("entity_link"))
                .if_not_exists()
                .col(text(Alias::new("source_kind")))
                .col(text(Alias::new("source_id")))
                .col(text(Alias::new("kind")))
                .col(text(Alias::new("target_kind")))
                .col(text(Alias::new("target_id")))
                .col(text(Alias::new("origin")).default("explicit"))
                .col(text_null(Alias::new("reason")))
                .col(text(Alias::new("created_by")).default("user:self"))
                .col(big_integer(Alias::new("created_at")))
                .primary_key(
                    Index::create()
                        .col(Alias::new("source_kind"))
                        .col(Alias::new("source_id"))
                        .col(Alias::new("kind"))
                        .col(Alias::new("target_kind"))
                        .col(Alias::new("target_id")),
                )
                .to_owned(),
        )
        .await?;

    for idx in [
        Index::create()
            .if_not_exists()
            .name("idx_entity_link_target")
            .table(Alias::new("entity_link"))
            .col(Alias::new("target_kind"))
            .col(Alias::new("target_id"))
            .col(Alias::new("kind"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("idx_entity_link_target_created")
            .table(Alias::new("entity_link"))
            .col(Alias::new("target_kind"))
            .col(Alias::new("target_id"))
            .col(Alias::new("created_at"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("idx_entity_link_source_origin")
            .table(Alias::new("entity_link"))
            .col(Alias::new("source_kind"))
            .col(Alias::new("source_id"))
            .col(Alias::new("origin"))
            .col(Alias::new("created_at"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("idx_entity_link_source_created")
            .table(Alias::new("entity_link"))
            .col(Alias::new("source_kind"))
            .col(Alias::new("source_id"))
            .col(Alias::new("created_at"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("idx_entity_link_primary_slot")
            .table(Alias::new("entity_link"))
            .unique()
            .col(Alias::new("source_kind"))
            .col(Alias::new("source_id"))
            .col(Alias::new("kind"))
            .and_where(Expr::col(Alias::new("kind")).is_in(["primary_thread", "primary_project"]))
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    Ok(())
}

async fn collect_legacy_note_links(
    manager: &SchemaManager<'_>,
    out: &mut BTreeMap<LinkKey, LinkRow>,
    primary_slots: &mut HashSet<(String, String, String)>,
) -> Result<(), DbErr> {
    if !manager.has_table("note_link").await? {
        return Ok(());
    }
    let backend = manager.get_connection().get_database_backend();
    let rows = manager
        .get_connection()
        .query_all_raw(Statement::from_string(
            backend,
            "SELECT source_kind, source_id, target_kind, target_id, relation, title, created_at FROM note_link ORDER BY created_at ASC",
        ))
        .await?;

    for row in rows {
        let source_kind: String = row.try_get_by_index(0)?;
        let source_id: String = row.try_get_by_index(1)?;
        let target_kind: String = row.try_get_by_index(2)?;
        let target_id: String = row.try_get_by_index(3)?;
        let relation: String = row.try_get_by_index(4)?;
        let title: Option<String> = row.try_get_by_index(5)?;
        let created_at: i64 = row.try_get_by_index(6)?;

        let rel = canon_relation(&relation);
        let sk_raw = source_kind.trim();
        let (origin, created_by, reason) = match rel {
            "primary_thread" | "helper_session" => ("explicit", "system", None),
            "embed" => ("parsed", "system", None),
            _ if sk_raw == "talk" || (sk_raw == "issue" && target_kind.trim() == "note" && title.is_some()) => ("explicit", "user:self", None),
            _ => ("parsed", "user:self", None),
        };
        push_canonical_row(
            out,
            primary_slots,
            LinkRow {
                source_kind,
                source_id,
                kind: rel.to_owned(),
                target_kind,
                target_id,
                origin: origin.to_owned(),
                reason,
                created_by: created_by.to_owned(),
                created_at,
            },
        );
    }
    Ok(())
}

async fn collect_issue_relations_and_projects(
    manager: &SchemaManager<'_>,
    out: &mut BTreeMap<LinkKey, LinkRow>,
    primary_slots: &mut HashSet<(String, String, String)>,
) -> Result<(), DbErr> {
    if !manager.has_table("issue").await? {
        return Ok(());
    }
    let backend = manager.get_connection().get_database_backend();
    let has_relations = manager.has_column("issue", "relations").await?;
    let sql = if has_relations {
        "SELECT id, repo, relations, created_at FROM issue ORDER BY created_at ASC"
    } else {
        "SELECT id, repo, '[]' AS relations, created_at FROM issue ORDER BY created_at ASC"
    };
    let rows = manager.get_connection().query_all_raw(Statement::from_string(backend, sql)).await?;

    for row in rows {
        let id: String = row.try_get_by_index(0)?;
        let repo: Option<String> = row.try_get_by_index(1)?;
        let relations_raw: String = row.try_get_by_index(2)?;
        let created_at: i64 = row.try_get_by_index(3)?;

        if let Some(repo_id) = repo.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            push_canonical_row(
                out,
                primary_slots,
                LinkRow {
                    source_kind: "issue".to_owned(),
                    source_id: id.clone(),
                    kind: "primary_project".to_owned(),
                    target_kind: "project".to_owned(),
                    target_id: repo_id.to_owned(),
                    origin: "explicit".to_owned(),
                    reason: None,
                    created_by: "user:self".to_owned(),
                    created_at,
                },
            );
            push_canonical_row(
                out,
                primary_slots,
                LinkRow {
                    source_kind: "issue".to_owned(),
                    source_id: id.clone(),
                    kind: "in_project".to_owned(),
                    target_kind: "project".to_owned(),
                    target_id: repo_id.to_owned(),
                    origin: "explicit".to_owned(),
                    reason: None,
                    created_by: "user:self".to_owned(),
                    created_at,
                },
            );
        }

        if let Ok(Value::Array(items)) = serde_json::from_str::<Value>(&relations_raw) {
            for item in items {
                let Some(peer) = item.get("issue").and_then(Value::as_str).map(str::trim).filter(|s| !s.is_empty()) else {
                    continue;
                };
                let rel_kind = match item.get("kind").and_then(Value::as_str) {
                    Some("duplicate") => "duplicate",
                    _ => "related",
                };
                push_canonical_row(
                    out,
                    primary_slots,
                    LinkRow {
                        source_kind: "issue".to_owned(),
                        source_id: id.clone(),
                        kind: rel_kind.to_owned(),
                        target_kind: "issue".to_owned(),
                        target_id: peer.to_owned(),
                        origin: "explicit".to_owned(),
                        reason: None,
                        created_by: "user:self".to_owned(),
                        created_at,
                    },
                );
            }
        }
    }
    Ok(())
}

async fn collect_channel_projects(
    manager: &SchemaManager<'_>,
    out: &mut BTreeMap<LinkKey, LinkRow>,
    primary_slots: &mut HashSet<(String, String, String)>,
) -> Result<(), DbErr> {
    if !manager.has_table("channel").await? || !manager.has_column("channel", "repo").await? {
        return Ok(());
    }
    let backend = manager.get_connection().get_database_backend();
    let rows = manager
        .get_connection()
        .query_all_raw(Statement::from_string(
            backend,
            "SELECT id, repo, created_at FROM channel WHERE repo IS NOT NULL ORDER BY created_at ASC",
        ))
        .await?;

    for row in rows {
        let id: String = row.try_get_by_index(0)?;
        let repo: Option<String> = row.try_get_by_index(1)?;
        let created_at: i64 = row.try_get_by_index(2)?;
        if let Some(repo_id) = repo.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            push_canonical_row(
                out,
                primary_slots,
                LinkRow {
                    source_kind: "channel".to_owned(),
                    source_id: id.clone(),
                    kind: "primary_project".to_owned(),
                    target_kind: "project".to_owned(),
                    target_id: repo_id.to_owned(),
                    origin: "explicit".to_owned(),
                    reason: None,
                    created_by: "user:self".to_owned(),
                    created_at,
                },
            );
            push_canonical_row(
                out,
                primary_slots,
                LinkRow {
                    source_kind: "channel".to_owned(),
                    source_id: id,
                    kind: "in_project".to_owned(),
                    target_kind: "project".to_owned(),
                    target_id: repo_id.to_owned(),
                    origin: "explicit".to_owned(),
                    reason: None,
                    created_by: "user:self".to_owned(),
                    created_at,
                },
            );
        }
    }
    Ok(())
}

async fn insert_entity_links(manager: &SchemaManager<'_>, rows: Vec<LinkRow>) -> Result<(), DbErr> {
    if rows.is_empty() {
        return Ok(());
    }
    for chunk in rows.chunks(batch_chunk_rows(9)) {
        let mut insert = Query::insert()
            .into_table(Alias::new("entity_link"))
            .columns([
                Alias::new("source_kind"),
                Alias::new("source_id"),
                Alias::new("kind"),
                Alias::new("target_kind"),
                Alias::new("target_id"),
                Alias::new("origin"),
                Alias::new("reason"),
                Alias::new("created_by"),
                Alias::new("created_at"),
            ])
            .to_owned();
        for row in chunk {
            insert.values_panic([
                row.source_kind.clone().into(),
                row.source_id.clone().into(),
                row.kind.clone().into(),
                row.target_kind.clone().into(),
                row.target_id.clone().into(),
                row.origin.clone().into(),
                row.reason.clone().into(),
                row.created_by.clone().into(),
                row.created_at.into(),
            ]);
        }
        insert.on_conflict(
            OnConflict::columns([
                Alias::new("source_kind"),
                Alias::new("source_id"),
                Alias::new("kind"),
                Alias::new("target_kind"),
                Alias::new("target_id"),
            ])
            .do_nothing()
            .to_owned(),
        );
        manager.exec_stmt(insert.to_owned()).await?;
    }
    Ok(())
}
