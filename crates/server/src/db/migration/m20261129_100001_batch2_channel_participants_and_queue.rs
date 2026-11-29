//! Batch 2 storage consolidation:
//! 1. Strips legacy `ContextRef::Issue` entries from `session.bindings`.
//! 2. Backfills `note_link` (`relation = 'primary_thread'`) from `channel.subject_*`
//!    before removing `(subject_kind, subject_id, peer_id)` from `channel`.
//! 3. Inlines `(sender_kind, sender_name, sender_agent)` onto `channel_message`
//!    and removes its FK dependency on `channel_participant(id)`.
//! 4. Consolidates `channel_participant`, `channel_member`, `channel_read_cursor`,
//!    and `channel_seen` into composite-PK `channel_participant(channel_id, participant_id)`
//!    while dropping `channel_member`, `channel_read_cursor`, and `channel_seen`.
//! 5. Drops dead `channel_mention.resolved`, `issue.queued_words`, and `session_run.issue`.
//! 6. Purges legacy `issue:*` rows from `session_mailbox` and `durable_conversation`.

use std::collections::{BTreeMap, BTreeSet, HashMap};

use sea_orm::{DatabaseBackend, Statement};
use sea_orm_migration::{prelude::*, schema::*};
use serde_json::Value;
use vibevalley_kit::db::schema::batch_chunk_rows;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        drop_legacy_channel_views(manager).await?;
        strip_issue_context_bindings(manager).await?;
        widen_note_link_checks(manager).await?;
        backfill_issue_primary_threads(manager).await?;

        if !channel_tables_already_upgraded(manager).await? {
            let participants = load_old_participants(manager).await?;
            let members = load_old_members(manager).await?;
            let cursors = load_old_cursors(manager).await?;
            let channels = load_old_channels(manager).await?;
            let unified = build_unified_participants(&participants, &members, &cursors, &channels);

            let backend = manager.get_connection().get_database_backend();
            match backend {
                DatabaseBackend::Postgres => {
                    upgrade_postgres_channel_tables(manager, &participants, &unified).await?;
                }
                _ => {
                    upgrade_sqlite_channel_tables(manager, &participants, &channels, &unified).await?;
                }
            }
        }

        drop_legacy_columns_and_orphan_queues(manager).await?;
        Ok(())
    }

    async fn down(&self, _manager: &SchemaManager) -> Result<(), DbErr> {
        Ok(())
    }
}

async fn drop_legacy_channel_views(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    let conn = manager.get_connection();
    for view in ["channel_message_location", "channel_message_detail"] {
        conn.execute_unprepared(&format!("DROP VIEW IF EXISTS {view}")).await?;
    }
    Ok(())
}

async fn channel_tables_already_upgraded(manager: &SchemaManager<'_>) -> Result<bool, DbErr> {
    let participants_upgraded = manager.has_table("channel_participant").await?
        && manager.has_column("channel_participant", "participant_id").await?
        && !manager.has_column("channel_participant", "id").await?;
    let messages_upgraded = manager.has_table("channel_message").await?
        && manager.has_column("channel_message", "sender_kind").await?
        && manager.has_column("channel_message", "sender_name").await?
        && manager.has_column("channel_message", "sender_agent").await?;
    let channels_upgraded = manager.has_table("channel").await?
        && !manager.has_column("channel", "subject_kind").await?
        && !manager.has_column("channel", "subject_id").await?
        && !manager.has_column("channel", "peer_id").await?;
    let mentions_upgraded = manager.has_table("channel_mention").await? && !manager.has_column("channel_mention", "resolved").await?;
    let legacy_tables_gone =
        !manager.has_table("channel_member").await? && !manager.has_table("channel_read_cursor").await? && !manager.has_table("channel_seen").await?;

    Ok(participants_upgraded && messages_upgraded && channels_upgraded && mentions_upgraded && legacy_tables_gone)
}

#[derive(Clone)]
struct OldParticipant {
    id: String,
    kind: String,
    name: String,
    agent_id: Option<String>,
    home_id: Option<String>,
    joined_at: i64,
    left_at: Option<i64>,
}

struct OldMember {
    channel_id: String,
    participant_id: String,
    from_number: i64,
    left_at: Option<i64>,
}

struct OldCursor {
    participant_id: String,
    channel_id: String,
    read_number: i64,
    updated_at: i64,
}

struct OldChannel {
    id: String,
    channel_type: String,
    is_default: bool,
    root_id: Option<String>,
    root_number: Option<i64>,
    last_number: Option<i64>,
    reply_count: i64,
    created_at: i64,
    name: Option<String>,
    description: Option<String>,
    repo: Option<String>,
    parent_id: Option<String>,
    peer_id: Option<String>,
    revision: i64,
    category: Option<String>,
    position: Option<i64>,
    archived_at: Option<i64>,
    notify: String,
}

#[derive(Clone)]
struct NewParticipantRow {
    channel_id: String,
    participant_id: String,
    kind: String,
    name: String,
    agent_id: Option<String>,
    is_home: bool,
    from_number: Option<i64>,
    read_number: i64,
    read_at: Option<i64>,
    joined_at: i64,
    left_at: Option<i64>,
}

fn decode_bool(backend: DatabaseBackend, row: &sea_orm::QueryResult, idx: usize) -> Result<bool, DbErr> {
    match backend {
        DatabaseBackend::Postgres => row.try_get_by_index::<bool>(idx),
        _ => Ok(row.try_get_by_index::<i64>(idx)? != 0),
    }
}

fn infer_identity(participant_id: &str, dir: &HashMap<String, OldParticipant>) -> (String, String, Option<String>, i64) {
    if let Some(p) = dir.get(participant_id) {
        return (p.kind.clone(), p.name.clone(), p.agent_id.clone(), p.joined_at);
    }
    if participant_id == "user:self" || participant_id == "user" {
        return ("user".into(), "用户".into(), None, 0);
    }
    if let Some(agent) = participant_id.strip_prefix("agent:") {
        return ("agent".into(), agent.to_owned(), Some(agent.to_owned()), 0);
    }
    if participant_id == "system" {
        return ("system".into(), "System".into(), None, 0);
    }
    ("agent".into(), participant_id.to_owned(), None, 0)
}

async fn strip_issue_context_bindings(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    if !manager.has_table("session").await? || !manager.has_column("session", "bindings").await? {
        return Ok(());
    }
    let conn = manager.get_connection();
    let rows = conn
        .query_all(
            &Query::select()
                .columns([Alias::new("id"), Alias::new("bindings")])
                .from(Alias::new("session"))
                .and_where(Expr::col(Alias::new("bindings")).like("%\"issue\"%"))
                .to_owned(),
        )
        .await?;
    for row in rows {
        let id: String = row.try_get_by_index(0)?;
        let raw: String = row.try_get_by_index(1)?;
        let Ok(Value::Array(items)) = serde_json::from_str::<Value>(&raw) else {
            continue;
        };
        let filtered: Vec<Value> = items.into_iter().filter(|v| v.get("kind").and_then(Value::as_str) != Some("issue")).collect();
        let next = serde_json::to_string(&filtered).map_err(|e| DbErr::Custom(e.to_string()))?;
        if next != raw {
            manager
                .exec_stmt(
                    Query::update()
                        .table(Alias::new("session"))
                        .value(Alias::new("bindings"), next)
                        .and_where(Expr::col(Alias::new("id")).eq(id))
                        .to_owned(),
                )
                .await?;
        }
    }
    Ok(())
}

async fn widen_note_link_checks(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    if !manager.has_table("note_link").await? {
        return Ok(());
    }
    let conn = manager.get_connection();
    match conn.get_database_backend() {
        DatabaseBackend::Postgres => {
            let rows = conn
                .query_all_raw(Statement::from_string(
                    DatabaseBackend::Postgres,
                    "SELECT conname FROM pg_constraint WHERE conrelid = 'note_link'::regclass AND contype = 'c'",
                ))
                .await?;
            for r in rows {
                let name: String = r.try_get_by_index(0)?;
                let escaped = name.replace('"', "\"\"");
                conn.execute_unprepared(&format!("ALTER TABLE \"note_link\" DROP CONSTRAINT \"{escaped}\""))
                    .await?;
            }
            conn.execute_unprepared(
                "ALTER TABLE \"note_link\" \
                 ADD CONSTRAINT \"note_link_source_kind_check\" CHECK (\"source_kind\" IN ('note', 'issue', 'talk')), \
                 ADD CONSTRAINT \"note_link_target_kind_check\" CHECK (\"target_kind\" IN ('note', 'issue', 'channel', 'session')), \
                 ADD CONSTRAINT \"note_link_relation_check\" CHECK (\"relation\" IN ('link', 'embed', 'primary_thread', 'helper_session'))",
            )
            .await?;
        }
        _ => {
            for sql in [
                "DROP TABLE IF EXISTS \"note_link_new\"",
                "CREATE TABLE \"note_link_new\" (\
                    \"id\" TEXT NOT NULL PRIMARY KEY, \
                    \"source_kind\" TEXT NOT NULL CHECK (\"source_kind\" IN ('note', 'issue', 'talk')), \
                    \"source_id\" TEXT NOT NULL, \
                    \"target_kind\" TEXT NOT NULL CHECK (\"target_kind\" IN ('note', 'issue', 'channel', 'session')), \
                    \"target_id\" TEXT NOT NULL, \
                    \"relation\" TEXT NOT NULL CHECK (\"relation\" IN ('link', 'embed', 'primary_thread', 'helper_session')), \
                    \"title\" TEXT, \
                    \"created_at\" BIGINT NOT NULL\
                )",
                "INSERT INTO \"note_link_new\" (\"id\", \"source_kind\", \"source_id\", \"target_kind\", \"target_id\", \"relation\", \"title\", \"created_at\") \
                 SELECT \"id\", \"source_kind\", \"source_id\", \"target_kind\", \"target_id\", \"relation\", \"title\", \"created_at\" FROM \"note_link\"",
                "DROP TABLE \"note_link\"",
                "ALTER TABLE \"note_link_new\" RENAME TO \"note_link\"",
                "CREATE INDEX IF NOT EXISTS \"note_link_by_source\" ON \"note_link\" (\"source_kind\", \"source_id\")",
                "CREATE INDEX IF NOT EXISTS \"note_link_by_target\" ON \"note_link\" (\"target_kind\", \"target_id\")",
                "CREATE INDEX IF NOT EXISTS \"note_link_by_source_created\" ON \"note_link\" (\"source_kind\", \"source_id\", \"created_at\")",
                "CREATE INDEX IF NOT EXISTS \"note_link_by_target_created\" ON \"note_link\" (\"target_kind\", \"target_id\", \"created_at\")",
            ] {
                conn.execute_unprepared(sql).await?;
            }
        }
    }
    Ok(())
}

async fn backfill_issue_primary_threads(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    if !manager.has_table("channel").await? || !manager.has_column("channel", "subject_kind").await? || !manager.has_table("note_link").await? {
        return Ok(());
    }
    let conn = manager.get_connection();
    let mut existing_ids: BTreeSet<String> = BTreeSet::new();
    let mut existing_issues: BTreeSet<String> = BTreeSet::new();
    let mut existing_talks: BTreeSet<String> = BTreeSet::new();
    let existing_rows = conn
        .query_all(
            &Query::select()
                .columns([Alias::new("id"), Alias::new("source_kind"), Alias::new("source_id"), Alias::new("target_id")])
                .from(Alias::new("note_link"))
                .and_where(Expr::col(Alias::new("relation")).eq("primary_thread"))
                .to_owned(),
        )
        .await?;
    for r in existing_rows {
        let id: String = r.try_get_by_index(0)?;
        let sk: String = r.try_get_by_index(1)?;
        let sid: String = r.try_get_by_index(2)?;
        let tid: String = r.try_get_by_index(3)?;
        existing_ids.insert(id);
        if sk == "issue" {
            existing_issues.insert(sid);
        } else if sk == "talk" {
            existing_talks.insert(tid);
        }
    }

    let thread_rows = conn
        .query_all(
            &Query::select()
                .columns([Alias::new("id"), Alias::new("subject_kind"), Alias::new("subject_id"), Alias::new("created_at")])
                .from(Alias::new("channel"))
                .and_where(Expr::col(Alias::new("subject_kind")).is_in(["issue", "talk"]))
                .and_where(Expr::col(Alias::new("subject_id")).is_not_null())
                .to_owned(),
        )
        .await?;

    let mut to_insert: Vec<(String, String, String, String, i64)> = Vec::new();
    for r in thread_rows {
        let channel_id: String = r.try_get_by_index(0)?;
        let subject_kind: String = r.try_get_by_index(1)?;
        let Some(subject_id): Option<String> = r.try_get_by_index(2)? else { continue };
        if subject_id.trim().is_empty() {
            continue;
        }
        let created_at: i64 = r.try_get_by_index(3)?;
        let link_id = if subject_kind == "talk" {
            if !existing_talks.insert(channel_id.clone()) {
                continue;
            }
            format!("tk:{channel_id}")
        } else {
            if !existing_issues.insert(subject_id.clone()) {
                continue;
            }
            format!("th:{subject_id}")
        };
        if existing_ids.insert(link_id.clone()) {
            to_insert.push((link_id, subject_kind, subject_id, channel_id, created_at));
        }
    }
    for chunk in to_insert.chunks(batch_chunk_rows(8)) {
        let mut insert = Query::insert();
        insert
            .into_table(Alias::new("note_link"))
            .columns([
                Alias::new("id"),
                Alias::new("source_kind"),
                Alias::new("source_id"),
                Alias::new("target_kind"),
                Alias::new("target_id"),
                Alias::new("relation"),
                Alias::new("title"),
                Alias::new("created_at"),
            ])
            .on_conflict(OnConflict::column(Alias::new("id")).do_nothing().to_owned());
        for (link_id, source_kind, subject_id, channel_id, created_at) in chunk {
            insert.values_panic([
                link_id.clone().into(),
                source_kind.clone().into(),
                subject_id.clone().into(),
                "channel".into(),
                channel_id.clone().into(),
                "primary_thread".into(),
                Option::<String>::None.into(),
                (*created_at).into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }
    Ok(())
}

async fn load_old_participants(manager: &SchemaManager<'_>) -> Result<Vec<OldParticipant>, DbErr> {
    if !manager.has_table("channel_participant").await? || !manager.has_column("channel_participant", "id").await? {
        return Ok(Vec::new());
    }
    let rows = manager
        .get_connection()
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("kind"),
                    Alias::new("name"),
                    Alias::new("agent_id"),
                    Alias::new("home_id"),
                    Alias::new("joined_at"),
                    Alias::new("left_at"),
                ])
                .from(Alias::new("channel_participant"))
                .to_owned(),
        )
        .await?;
    let mut out = Vec::with_capacity(rows.len());
    for r in rows {
        out.push(OldParticipant {
            id: r.try_get_by_index(0)?,
            kind: r.try_get_by_index(1)?,
            name: r.try_get_by_index(2)?,
            agent_id: r.try_get_by_index(3)?,
            home_id: r.try_get_by_index(4)?,
            joined_at: r.try_get_by_index(5)?,
            left_at: r.try_get_by_index(6)?,
        });
    }
    Ok(out)
}

async fn load_old_members(manager: &SchemaManager<'_>) -> Result<Vec<OldMember>, DbErr> {
    if !manager.has_table("channel_member").await? {
        return Ok(Vec::new());
    }
    let rows = manager
        .get_connection()
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("channel_id"),
                    Alias::new("participant_id"),
                    Alias::new("from_number"),
                    Alias::new("left_at"),
                ])
                .from(Alias::new("channel_member"))
                .to_owned(),
        )
        .await?;
    let mut out = Vec::with_capacity(rows.len());
    for r in rows {
        out.push(OldMember {
            channel_id: r.try_get_by_index(0)?,
            participant_id: r.try_get_by_index(1)?,
            from_number: r.try_get_by_index(2)?,
            left_at: r.try_get_by_index(3)?,
        });
    }
    Ok(out)
}

async fn load_old_cursors(manager: &SchemaManager<'_>) -> Result<Vec<OldCursor>, DbErr> {
    if !manager.has_table("channel_read_cursor").await? {
        return Ok(Vec::new());
    }
    let rows = manager
        .get_connection()
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("participant_id"),
                    Alias::new("channel_id"),
                    Alias::new("read_number"),
                    Alias::new("updated_at"),
                ])
                .from(Alias::new("channel_read_cursor"))
                .to_owned(),
        )
        .await?;
    let mut out = Vec::with_capacity(rows.len());
    for r in rows {
        out.push(OldCursor {
            participant_id: r.try_get_by_index(0)?,
            channel_id: r.try_get_by_index(1)?,
            read_number: r.try_get_by_index(2)?,
            updated_at: r.try_get_by_index(3)?,
        });
    }
    Ok(out)
}

async fn load_old_channels(manager: &SchemaManager<'_>) -> Result<Vec<OldChannel>, DbErr> {
    if !manager.has_table("channel").await? {
        return Ok(Vec::new());
    }
    let conn = manager.get_connection();
    let backend = conn.get_database_backend();
    let has_peer = manager.has_column("channel", "peer_id").await?;
    let mut query = Query::select();
    query
        .columns([
            Alias::new("id"),
            Alias::new("type"),
            Alias::new("is_default"),
            Alias::new("root_id"),
            Alias::new("root_number"),
            Alias::new("last_number"),
            Alias::new("reply_count"),
            Alias::new("created_at"),
            Alias::new("name"),
            Alias::new("description"),
            Alias::new("repo"),
            Alias::new("parent_id"),
            Alias::new("revision"),
            Alias::new("category"),
            Alias::new("position"),
            Alias::new("archived_at"),
            Alias::new("notify"),
        ])
        .from(Alias::new("channel"));
    if has_peer {
        query.column(Alias::new("peer_id"));
    }
    let rows = conn.query_all(&query).await?;
    let mut out = Vec::with_capacity(rows.len());
    for r in rows {
        let peer_id = if has_peer { r.try_get_by_index(17)? } else { None };
        out.push(OldChannel {
            id: r.try_get_by_index(0)?,
            channel_type: r.try_get_by_index(1)?,
            is_default: decode_bool(backend, &r, 2)?,
            root_id: r.try_get_by_index(3)?,
            root_number: r.try_get_by_index(4)?,
            last_number: r.try_get_by_index(5)?,
            reply_count: r.try_get_by_index(6)?,
            created_at: r.try_get_by_index(7)?,
            name: r.try_get_by_index(8)?,
            description: r.try_get_by_index(9)?,
            repo: r.try_get_by_index(10)?,
            parent_id: r.try_get_by_index(11)?,
            peer_id,
            revision: r.try_get_by_index(12)?,
            category: r.try_get_by_index(13)?,
            position: r.try_get_by_index(14)?,
            archived_at: r.try_get_by_index(15)?,
            notify: r.try_get_by_index(16)?,
        });
    }
    Ok(out)
}

fn build_unified_participants(
    participants: &[OldParticipant],
    members: &[OldMember],
    cursors: &[OldCursor],
    channels: &[OldChannel],
) -> Vec<NewParticipantRow> {
    let dir: HashMap<String, OldParticipant> = participants.iter().map(|p| (p.id.clone(), p.clone())).collect();
    let mut rows: BTreeMap<(String, String), NewParticipantRow> = BTreeMap::new();

    fn ensure_room_row<'a>(
        rows: &'a mut BTreeMap<(String, String), NewParticipantRow>,
        dir: &HashMap<String, OldParticipant>,
        channel_id: &str,
        participant_id: &str,
        fallback_joined_at: i64,
    ) -> &'a mut NewParticipantRow {
        rows.entry((channel_id.to_owned(), participant_id.to_owned())).or_insert_with(|| {
            let (kind, name, agent_id, joined) = infer_identity(participant_id, dir);
            NewParticipantRow {
                channel_id: channel_id.to_owned(),
                participant_id: participant_id.to_owned(),
                kind,
                name,
                agent_id,
                is_home: false,
                from_number: None,
                read_number: 0,
                read_at: None,
                joined_at: if joined > 0 { joined } else { fallback_joined_at },
                left_at: None,
            }
        })
    }

    for p in participants {
        rows.insert(
            (String::new(), p.id.clone()),
            NewParticipantRow {
                channel_id: String::new(),
                participant_id: p.id.clone(),
                kind: p.kind.clone(),
                name: p.name.clone(),
                agent_id: p.agent_id.clone(),
                is_home: false,
                from_number: None,
                read_number: 0,
                read_at: None,
                joined_at: p.joined_at,
                left_at: p.left_at,
            },
        );
        if let Some(home_id) = &p.home_id
            && !home_id.is_empty()
        {
            let entry = ensure_room_row(&mut rows, &dir, home_id, &p.id, p.joined_at);
            entry.is_home = true;
        }
    }

    for m in members {
        let entry = ensure_room_row(&mut rows, &dir, &m.channel_id, &m.participant_id, 0);
        entry.from_number = Some(m.from_number);
        entry.left_at = m.left_at;
    }

    for c in cursors {
        let entry = ensure_room_row(&mut rows, &dir, &c.channel_id, &c.participant_id, c.updated_at);
        entry.read_number = std::cmp::Ord::max(entry.read_number, c.read_number);
        entry.read_at = Some(entry.read_at.map_or(c.updated_at, |x| std::cmp::Ord::max(x, c.updated_at)));
    }

    for ch in channels {
        if ch.channel_type == "direct"
            && let Some(peer_id) = &ch.peer_id
        {
            for pid in ["user:self", peer_id.as_str()] {
                let entry = ensure_room_row(&mut rows, &dir, &ch.id, pid, ch.created_at);
                if entry.from_number.is_none() {
                    entry.from_number = Some(0);
                }
            }
        }
    }

    rows.into_values().collect()
}

async fn create_unified_participant_table(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Alias::new("channel_participant"))
                .if_not_exists()
                .col(text(Alias::new("channel_id")))
                .col(text(Alias::new("participant_id")))
                .col(text(Alias::new("kind")).check(Expr::col(Alias::new("kind")).is_in(["user", "agent", "system"])))
                .col(text(Alias::new("name")))
                .col(text_null(Alias::new("agent_id")))
                .col(boolean(Alias::new("is_home")).default(false))
                .col(big_integer_null(Alias::new("from_number")))
                .col(big_integer(Alias::new("read_number")).default(0))
                .col(big_integer_null(Alias::new("read_at")))
                .col(big_integer(Alias::new("joined_at")))
                .col(big_integer_null(Alias::new("left_at")))
                .primary_key(Index::create().col(Alias::new("channel_id")).col(Alias::new("participant_id")))
                .check(Expr::col(Alias::new("kind")).eq("agent").or(Expr::col(Alias::new("agent_id")).is_null()))
                .to_owned(),
        )
        .await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("channel_participant_by_participant")
                .table(Alias::new("channel_participant"))
                .col(Alias::new("participant_id"))
                .col(Alias::new("channel_id"))
                .to_owned(),
        )
        .await
}

async fn insert_unified_participants(manager: &SchemaManager<'_>, rows: &[NewParticipantRow]) -> Result<(), DbErr> {
    for chunk in rows.chunks(batch_chunk_rows(11)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("channel_participant")).columns([
            Alias::new("channel_id"),
            Alias::new("participant_id"),
            Alias::new("kind"),
            Alias::new("name"),
            Alias::new("agent_id"),
            Alias::new("is_home"),
            Alias::new("from_number"),
            Alias::new("read_number"),
            Alias::new("read_at"),
            Alias::new("joined_at"),
            Alias::new("left_at"),
        ]);
        for row in chunk {
            insert.values_panic([
                row.channel_id.clone().into(),
                row.participant_id.clone().into(),
                row.kind.clone().into(),
                row.name.clone().into(),
                row.agent_id.clone().into(),
                row.is_home.into(),
                row.from_number.into(),
                row.read_number.into(),
                row.read_at.into(),
                row.joined_at.into(),
                row.left_at.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }
    Ok(())
}

async fn upgrade_postgres_channel_tables(manager: &SchemaManager<'_>, participants: &[OldParticipant], unified: &[NewParticipantRow]) -> Result<(), DbErr> {
    let conn = manager.get_connection();
    let by_sender: HashMap<&str, &OldParticipant> = participants.iter().map(|p| (p.id.as_str(), p)).collect();

    // 1. Add inline sender columns to channel_message and backfill from old channel_participant.
    for (col, ty_sql) in [
        ("sender_kind", "TEXT NOT NULL DEFAULT 'user'"),
        ("sender_name", "TEXT NOT NULL DEFAULT ''"),
        ("sender_agent", "TEXT"),
    ] {
        if !manager.has_column("channel_message", col).await? {
            conn.execute_unprepared(&format!("ALTER TABLE channel_message ADD COLUMN {col} {ty_sql}"))
                .await?;
        }
    }
    if manager.has_table("channel_participant").await? && manager.has_column("channel_participant", "id").await? {
        conn.execute_unprepared(
            "UPDATE channel_message m \
             SET sender_kind = p.kind, sender_name = p.name, sender_agent = p.agent_id \
             FROM channel_participant p WHERE p.id = m.sender_id",
        )
        .await?;
    } else if !by_sender.is_empty() {
        for (sid, p) in by_sender {
            manager
                .exec_stmt(
                    Query::update()
                        .table(Alias::new("channel_message"))
                        .values([
                            (Alias::new("sender_kind"), p.kind.clone().into()),
                            (Alias::new("sender_name"), p.name.clone().into()),
                            (Alias::new("sender_agent"), p.agent_id.clone().into()),
                        ])
                        .and_where(Expr::col(Alias::new("sender_id")).eq(sid))
                        .to_owned(),
                )
                .await?;
        }
    }
    conn.execute_unprepared("UPDATE channel_message SET sender_name = sender_id WHERE sender_name = ''")
        .await?;

    // Drop any foreign keys referencing channel_participant before replacing it.
    let fk_rows = conn
        .query_all_raw(Statement::from_string(
            DatabaseBackend::Postgres,
            "SELECT tc.table_name, tc.constraint_name \
             FROM information_schema.table_constraints tc \
             JOIN information_schema.constraint_column_usage ccu \
               ON tc.constraint_name = ccu.constraint_name AND tc.table_schema = ccu.table_schema \
             WHERE tc.constraint_type = 'FOREIGN KEY' \
               AND tc.table_schema = current_schema() \
               AND ccu.table_name = 'channel_participant'",
        ))
        .await?;
    for r in fk_rows {
        let tbl: String = r.try_get_by_index(0)?;
        let cname: String = r.try_get_by_index(1)?;
        conn.execute_unprepared(&format!("ALTER TABLE \"{tbl}\" DROP CONSTRAINT IF EXISTS \"{cname}\""))
            .await?;
    }

    for tbl in ["channel_seen", "channel_read_cursor", "channel_member"] {
        manager.drop_table(Table::drop().table(Alias::new(tbl)).if_exists().to_owned()).await?;
    }
    if manager.has_column("channel_participant", "id").await? {
        manager
            .drop_table(Table::drop().table(Alias::new("channel_participant")).if_exists().to_owned())
            .await?;
    }
    create_unified_participant_table(manager).await?;
    insert_unified_participants(manager, unified).await?;

    // Strip subject_kind, subject_id, peer_id from channel & resolved from channel_mention.
    conn.execute_unprepared("DROP INDEX IF EXISTS channel_by_subject").await?;
    conn.execute_unprepared("ALTER TABLE channel DROP CONSTRAINT IF EXISTS channel_peer_id_key")
        .await?;
    for col in ["subject_kind", "subject_id", "peer_id"] {
        if manager.has_column("channel", col).await? {
            conn.execute_unprepared(&format!("ALTER TABLE channel DROP COLUMN {col}")).await?;
        }
    }
    if manager.has_column("channel_mention", "resolved").await? {
        conn.execute_unprepared("ALTER TABLE channel_mention DROP COLUMN resolved").await?;
    }
    Ok(())
}

struct OldMessage {
    id: String,
    channel_id: String,
    number: i64,
    sender_id: String,
    kind: String,
    body: String,
    meta: Option<String>,
    system_code: Option<String>,
    send_key: Option<String>,
    created_at: i64,
    revision: i64,
    reply_number: Option<i64>,
    edited_at: Option<i64>,
    deleted_at: Option<i64>,
    pinned_at: Option<i64>,
    reactions: Option<String>,
    has_file: bool,
    has_image: bool,
    has_link: bool,
}

struct OldDelivery {
    id: i64,
    message_id: String,
    channel_id: String,
    recipient_kind: String,
    recipient_id: String,
    reason: String,
    wakes: bool,
    held_by: Option<String>,
    status: String,
    created_at: i64,
    settled_at: Option<i64>,
}

async fn upgrade_sqlite_channel_tables(
    manager: &SchemaManager<'_>,
    participants: &[OldParticipant],
    channels: &[OldChannel],
    unified: &[NewParticipantRow],
) -> Result<(), DbErr> {
    let conn = manager.get_connection();
    let backend = conn.get_database_backend();
    let dir: HashMap<String, OldParticipant> = participants.iter().map(|p| (p.id.clone(), p.clone())).collect();

    // Load channel_message, channel_mention, channel_delivery before leaf-to-root table rebuild.
    let msg_rows = conn
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("channel_id"),
                    Alias::new("number"),
                    Alias::new("sender_id"),
                    Alias::new("kind"),
                    Alias::new("body"),
                    Alias::new("meta"),
                    Alias::new("system_code"),
                    Alias::new("send_key"),
                    Alias::new("created_at"),
                    Alias::new("revision"),
                    Alias::new("reply_number"),
                    Alias::new("edited_at"),
                    Alias::new("deleted_at"),
                    Alias::new("pinned_at"),
                    Alias::new("reactions"),
                    Alias::new("has_file"),
                    Alias::new("has_image"),
                    Alias::new("has_link"),
                ])
                .from(Alias::new("channel_message"))
                .to_owned(),
        )
        .await?;
    let mut old_messages = Vec::with_capacity(msg_rows.len());
    for r in msg_rows {
        old_messages.push(OldMessage {
            id: r.try_get_by_index(0)?,
            channel_id: r.try_get_by_index(1)?,
            number: r.try_get_by_index(2)?,
            sender_id: r.try_get_by_index(3)?,
            kind: r.try_get_by_index(4)?,
            body: r.try_get_by_index(5)?,
            meta: r.try_get_by_index(6)?,
            system_code: r.try_get_by_index(7)?,
            send_key: r.try_get_by_index(8)?,
            created_at: r.try_get_by_index(9)?,
            revision: r.try_get_by_index(10)?,
            reply_number: r.try_get_by_index(11)?,
            edited_at: r.try_get_by_index(12)?,
            deleted_at: r.try_get_by_index(13)?,
            pinned_at: r.try_get_by_index(14)?,
            reactions: r.try_get_by_index(15)?,
            has_file: decode_bool(backend, &r, 16)?,
            has_image: decode_bool(backend, &r, 17)?,
            has_link: decode_bool(backend, &r, 18)?,
        });
    }

    let mention_rows = conn
        .query_all(
            &Query::select()
                .columns([Alias::new("message_id"), Alias::new("target_id")])
                .from(Alias::new("channel_mention"))
                .to_owned(),
        )
        .await?;
    let mut old_mentions: Vec<(String, String)> = Vec::with_capacity(mention_rows.len());
    for r in mention_rows {
        old_mentions.push((r.try_get_by_index(0)?, r.try_get_by_index(1)?));
    }

    let delivery_rows = conn
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("message_id"),
                    Alias::new("channel_id"),
                    Alias::new("recipient_kind"),
                    Alias::new("recipient_id"),
                    Alias::new("reason"),
                    Alias::new("wakes"),
                    Alias::new("held_by"),
                    Alias::new("status"),
                    Alias::new("created_at"),
                    Alias::new("settled_at"),
                ])
                .from(Alias::new("channel_delivery"))
                .order_by(Alias::new("id"), Order::Asc)
                .to_owned(),
        )
        .await?;
    let mut old_deliveries = Vec::with_capacity(delivery_rows.len());
    for r in delivery_rows {
        old_deliveries.push(OldDelivery {
            id: r.try_get_by_index(0)?,
            message_id: r.try_get_by_index(1)?,
            channel_id: r.try_get_by_index(2)?,
            recipient_kind: r.try_get_by_index(3)?,
            recipient_id: r.try_get_by_index(4)?,
            reason: r.try_get_by_index(5)?,
            wakes: decode_bool(backend, &r, 6)?,
            held_by: r.try_get_by_index(7)?,
            status: r.try_get_by_index(8)?,
            created_at: r.try_get_by_index(9)?,
            settled_at: r.try_get_by_index(10)?,
        });
    }

    // Clear self-FK before dropping `channel` with foreign_keys = ON.
    conn.execute_unprepared("UPDATE channel SET parent_id = NULL").await?;

    // Drop in strict leaf-to-root order so `PRAGMA foreign_keys = ON` always holds cleanly.
    for sql in [
        "DROP TRIGGER IF EXISTS channel_message_fts_ai",
        "DROP TRIGGER IF EXISTS channel_message_fts_ad",
        "DROP TRIGGER IF EXISTS channel_message_fts_au",
        "DROP TABLE IF EXISTS channel_message_fts",
    ] {
        conn.execute_unprepared(sql).await?;
    }
    for tbl in [
        "channel_seen",
        "channel_read_cursor",
        "channel_member",
        "channel_delivery",
        "channel_mention",
        "channel_message",
        "channel",
        "channel_participant",
    ] {
        manager.drop_table(Table::drop().table(Alias::new(tbl)).if_exists().to_owned()).await?;
    }

    // Recreate tables in topological order.
    create_unified_participant_table(manager).await?;
    create_channel_table_and_indexes(manager).await?;
    create_channel_message_table_and_indexes(manager).await?;
    create_channel_mention_table_and_indexes(manager).await?;
    super::m20261124_100001_create_server_tables::create_channel_delivery_table_and_indexes(manager).await?;
    create_channel_delivery_perf_indexes(manager).await?;

    // Restore channels (parents cleared first, then self-FK populated).
    for chunk in channels.chunks(batch_chunk_rows(17)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("channel")).columns([
            Alias::new("id"),
            Alias::new("type"),
            Alias::new("is_default"),
            Alias::new("root_id"),
            Alias::new("root_number"),
            Alias::new("last_number"),
            Alias::new("reply_count"),
            Alias::new("created_at"),
            Alias::new("name"),
            Alias::new("description"),
            Alias::new("repo"),
            Alias::new("parent_id"),
            Alias::new("revision"),
            Alias::new("category"),
            Alias::new("position"),
            Alias::new("archived_at"),
            Alias::new("notify"),
        ]);
        for ch in chunk {
            insert.values_panic([
                ch.id.clone().into(),
                ch.channel_type.clone().into(),
                ch.is_default.into(),
                ch.root_id.clone().into(),
                ch.root_number.into(),
                ch.last_number.into(),
                ch.reply_count.into(),
                ch.created_at.into(),
                ch.name.clone().into(),
                ch.description.clone().into(),
                ch.repo.clone().into(),
                Option::<String>::None.into(),
                ch.revision.into(),
                ch.category.clone().into(),
                ch.position.into(),
                ch.archived_at.into(),
                ch.notify.clone().into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }
    for ch in channels {
        if let Some(parent_id) = &ch.parent_id {
            manager
                .exec_stmt(
                    Query::update()
                        .table(Alias::new("channel"))
                        .value(Alias::new("parent_id"), parent_id.clone())
                        .and_where(Expr::col(Alias::new("id")).eq(ch.id.clone()))
                        .to_owned(),
                )
                .await?;
        }
    }

    insert_unified_participants(manager, unified).await?;

    for chunk in old_messages.chunks(batch_chunk_rows(22)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("channel_message")).columns([
            Alias::new("id"),
            Alias::new("channel_id"),
            Alias::new("number"),
            Alias::new("sender_id"),
            Alias::new("sender_kind"),
            Alias::new("sender_name"),
            Alias::new("sender_agent"),
            Alias::new("kind"),
            Alias::new("body"),
            Alias::new("meta"),
            Alias::new("system_code"),
            Alias::new("send_key"),
            Alias::new("created_at"),
            Alias::new("revision"),
            Alias::new("reply_number"),
            Alias::new("edited_at"),
            Alias::new("deleted_at"),
            Alias::new("pinned_at"),
            Alias::new("reactions"),
            Alias::new("has_file"),
            Alias::new("has_image"),
            Alias::new("has_link"),
        ]);
        for m in chunk {
            let (skind, sname, sagent, _) = infer_identity(&m.sender_id, &dir);
            insert.values_panic([
                m.id.clone().into(),
                m.channel_id.clone().into(),
                m.number.into(),
                m.sender_id.clone().into(),
                skind.into(),
                sname.into(),
                sagent.into(),
                m.kind.clone().into(),
                m.body.clone().into(),
                m.meta.clone().into(),
                m.system_code.clone().into(),
                m.send_key.clone().into(),
                m.created_at.into(),
                m.revision.into(),
                m.reply_number.into(),
                m.edited_at.into(),
                m.deleted_at.into(),
                m.pinned_at.into(),
                m.reactions.clone().into(),
                m.has_file.into(),
                m.has_image.into(),
                m.has_link.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    // Recreate FTS5 table + triggers + rebuild index after inserting restored rows.
    for sql in [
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
    ] {
        conn.execute_unprepared(sql).await?;
    }

    for chunk in old_mentions.chunks(batch_chunk_rows(2)) {
        let mut insert = Query::insert();
        insert
            .into_table(Alias::new("channel_mention"))
            .columns([Alias::new("message_id"), Alias::new("target_id")]);
        for (mid, tid) in chunk {
            insert.values_panic([mid.clone().into(), tid.clone().into()]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    for chunk in old_deliveries.chunks(batch_chunk_rows(11)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("channel_delivery")).columns([
            Alias::new("id"),
            Alias::new("message_id"),
            Alias::new("channel_id"),
            Alias::new("recipient_kind"),
            Alias::new("recipient_id"),
            Alias::new("reason"),
            Alias::new("wakes"),
            Alias::new("held_by"),
            Alias::new("status"),
            Alias::new("created_at"),
            Alias::new("settled_at"),
        ]);
        for d in chunk {
            insert.values_panic([
                d.id.into(),
                d.message_id.clone().into(),
                d.channel_id.clone().into(),
                d.recipient_kind.clone().into(),
                d.recipient_id.clone().into(),
                d.reason.clone().into(),
                d.wakes.into(),
                d.held_by.clone().into(),
                d.status.clone().into(),
                d.created_at.into(),
                d.settled_at.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    Ok(())
}

async fn create_channel_table_and_indexes(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Alias::new("channel"))
                .if_not_exists()
                .col(text(Alias::new("id")).primary_key())
                .col(text(Alias::new("type")).check(Expr::col(Alias::new("type")).is_in(["channel", "direct", "thread"])))
                .col(boolean(Alias::new("is_default")).default(false))
                .col(text_null(Alias::new("root_id")).unique_key())
                .col(big_integer_null(Alias::new("root_number")))
                .col(big_integer_null(Alias::new("last_number")))
                .col(big_integer(Alias::new("reply_count")).default(0))
                .col(big_integer(Alias::new("created_at")))
                .col(text_null(Alias::new("name")))
                .col(text_null(Alias::new("description")))
                .col(text_null(Alias::new("repo")))
                .col(text_null(Alias::new("parent_id")))
                .col(big_integer(Alias::new("revision")).default(0))
                .col(text_null(Alias::new("category")))
                .col(big_integer_null(Alias::new("position")))
                .col(big_integer_null(Alias::new("archived_at")))
                .col(
                    text(Alias::new("notify"))
                        .default("all")
                        .check(Expr::col(Alias::new("notify")).is_in(["all", "mentions", "none"])),
                )
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("channel"), Alias::new("parent_id"))
                        .to(Alias::new("channel"), Alias::new("id")),
                )
                .to_owned(),
        )
        .await?;
    for idx in [
        Index::create()
            .if_not_exists()
            .name("channel_by_name")
            .table(Alias::new("channel"))
            .col(Alias::new("name"))
            .unique()
            .and_where(Expr::col(Alias::new("name")).is_not_null())
            .and_where(Expr::col(Alias::new("type")).ne("thread"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_one_default")
            .table(Alias::new("channel"))
            .col(Alias::new("is_default"))
            .unique()
            .and_where(Expr::col(Alias::new("is_default")).eq(true))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_by_parent")
            .table(Alias::new("channel"))
            .col(Alias::new("parent_id"))
            .and_where(Expr::col(Alias::new("parent_id")).is_not_null())
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    Ok(())
}

async fn create_channel_message_table_and_indexes(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Alias::new("channel_message"))
                .if_not_exists()
                .col(text(Alias::new("id")).primary_key())
                .col(text(Alias::new("channel_id")))
                .col(big_integer(Alias::new("number")))
                .col(text(Alias::new("sender_id")))
                .col(text(Alias::new("sender_kind")))
                .col(text(Alias::new("sender_name")))
                .col(text_null(Alias::new("sender_agent")))
                .col(text(Alias::new("kind")).check(Expr::col(Alias::new("kind")).is_in(["chat", "dispatch", "report", "notice"])))
                .col(text(Alias::new("body")))
                .col(text_null(Alias::new("meta")))
                .col(text_null(Alias::new("system_code")))
                .col(text_null(Alias::new("send_key")))
                .col(big_integer(Alias::new("created_at")))
                .col(big_integer(Alias::new("revision")))
                .col(big_integer_null(Alias::new("reply_number")))
                .col(big_integer_null(Alias::new("edited_at")))
                .col(big_integer_null(Alias::new("deleted_at")))
                .col(big_integer_null(Alias::new("pinned_at")))
                .col(text_null(Alias::new("reactions")))
                .col(boolean(Alias::new("has_file")).default(false))
                .col(boolean(Alias::new("has_image")).default(false))
                .col(boolean(Alias::new("has_link")).default(false))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("channel_message"), Alias::new("channel_id"))
                        .to(Alias::new("channel"), Alias::new("id")),
                )
                .to_owned(),
        )
        .await?;

    let indexes = [
        Index::create()
            .if_not_exists()
            .name("channel_message_channel_number_uidx")
            .table(Alias::new("channel_message"))
            .col(Alias::new("channel_id"))
            .col(Alias::new("number"))
            .unique()
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_channel_revision_uidx")
            .table(Alias::new("channel_message"))
            .col(Alias::new("channel_id"))
            .col(Alias::new("revision"))
            .unique()
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_by_channel")
            .table(Alias::new("channel_message"))
            .col(Alias::new("channel_id"))
            .col(Alias::new("number"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_by_sender")
            .table(Alias::new("channel_message"))
            .col(Alias::new("sender_id"))
            .col(Alias::new("id"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_send_key")
            .table(Alias::new("channel_message"))
            .col(Alias::new("sender_id"))
            .col(Alias::new("send_key"))
            .unique()
            .and_where(Expr::col(Alias::new("send_key")).is_not_null())
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_system_code")
            .table(Alias::new("channel_message"))
            .col(Alias::new("channel_id"))
            .col(Alias::new("system_code"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_kind_id")
            .table(Alias::new("channel_message"))
            .col(Alias::new("kind"))
            .col((Alias::new("id"), IndexOrder::Desc))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_pinned")
            .table(Alias::new("channel_message"))
            .col(Alias::new("channel_id"))
            .col((Alias::new("pinned_at"), IndexOrder::Desc))
            .and_where(Expr::col(Alias::new("pinned_at")).is_not_null())
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_search_active")
            .table(Alias::new("channel_message"))
            .col((Alias::new("id"), IndexOrder::Desc))
            .col(Alias::new("created_at"))
            .and_where(Expr::col(Alias::new("deleted_at")).is_null())
            .and_where(Expr::col(Alias::new("kind")).ne("notice"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_has_file")
            .table(Alias::new("channel_message"))
            .col((Alias::new("id"), IndexOrder::Desc))
            .col(Alias::new("created_at"))
            .and_where(Expr::col(Alias::new("has_file")).eq(true))
            .and_where(Expr::col(Alias::new("deleted_at")).is_null())
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_has_image")
            .table(Alias::new("channel_message"))
            .col((Alias::new("id"), IndexOrder::Desc))
            .col(Alias::new("created_at"))
            .and_where(Expr::col(Alias::new("has_image")).eq(true))
            .and_where(Expr::col(Alias::new("deleted_at")).is_null())
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_has_link")
            .table(Alias::new("channel_message"))
            .col((Alias::new("id"), IndexOrder::Desc))
            .col(Alias::new("created_at"))
            .and_where(Expr::col(Alias::new("has_link")).eq(true))
            .and_where(Expr::col(Alias::new("deleted_at")).is_null())
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_channel_sender_id")
            .table(Alias::new("channel_message"))
            .col(Alias::new("channel_id"))
            .col(Alias::new("sender_id"))
            .col((Alias::new("id"), IndexOrder::Desc))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_message_channel_kind")
            .table(Alias::new("channel_message"))
            .col(Alias::new("channel_id"))
            .col(Alias::new("kind"))
            .to_owned(),
    ];
    for idx in indexes {
        manager.create_index(idx).await?;
    }
    Ok(())
}

async fn create_channel_mention_table_and_indexes(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    manager
        .create_table(
            Table::create()
                .table(Alias::new("channel_mention"))
                .if_not_exists()
                .col(text(Alias::new("message_id")))
                .col(text(Alias::new("target_id")))
                .primary_key(Index::create().col(Alias::new("message_id")).col(Alias::new("target_id")))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("channel_mention"), Alias::new("message_id"))
                        .to(Alias::new("channel_message"), Alias::new("id"))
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
                .table(Alias::new("channel_mention"))
                .col(Alias::new("target_id"))
                .col(Alias::new("message_id"))
                .to_owned(),
        )
        .await
}

async fn create_channel_delivery_perf_indexes(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    for idx in [
        Index::create()
            .if_not_exists()
            .name("channel_delivery_kind_pending_id")
            .table(Alias::new("channel_delivery"))
            .col(Alias::new("recipient_kind"))
            .col(Alias::new("id"))
            .and_where(Expr::col(Alias::new("status")).eq("pending"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("channel_delivery_settled_prune")
            .table(Alias::new("channel_delivery"))
            .col(Alias::new("settled_at"))
            .col(Alias::new("id"))
            .and_where(Expr::col(Alias::new("status")).ne("pending"))
            .and_where(Expr::col(Alias::new("settled_at")).is_not_null())
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    Ok(())
}

async fn drop_legacy_columns_and_orphan_queues(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    let conn = manager.get_connection();
    if manager.has_table("issue").await? && manager.has_column("issue", "queued_words").await? {
        conn.execute_unprepared("ALTER TABLE issue DROP COLUMN queued_words").await?;
    }
    if manager.has_table("session_run").await? && manager.has_column("session_run", "issue").await? {
        conn.execute_unprepared("DROP INDEX IF EXISTS session_run_issue").await?;
        conn.execute_unprepared("ALTER TABLE session_run DROP COLUMN issue").await?;
    }
    if manager.has_table("session_mailbox").await? {
        conn.execute_unprepared("DELETE FROM session_mailbox WHERE session_id LIKE 'issue:%'").await?;
    }
    if manager.has_table("durable_conversation").await? {
        conn.execute_unprepared("DELETE FROM durable_conversation WHERE id LIKE 'issue:%'").await?;
    }
    Ok(())
}
