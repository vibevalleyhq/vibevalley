//! Batch 3 storage consolidation:
//! 1. Removes upper-domain foreign keys from `note` (`issue`, `channel_id`, `message_id`)
//!    and `note_version.message_id`, preserving non-body links in `note_link`.
//! 2. Promotes `in_tree` (`BOOL NOT NULL DEFAULT TRUE`) and lightweight cached `preview_json`
//!    (`TEXT NULL`) onto `note`.
//! 3. Upgrades `issue.body_note_id -> note.id` to `NOT NULL` (`ON DELETE RESTRICT`),
//!    synthesizing missing embedded `doc` notes (`in_tree = FALSE`) and cached summaries
//!    before dropping `issue.description`.

use std::collections::{HashMap, HashSet};

use sea_orm::{DatabaseBackend, Statement};
use sea_orm_migration::{prelude::*, schema::*};
use serde_json::json;
use vibevalley_kit::db::schema::batch_chunk_rows;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        let old_notes = load_old_notes(manager).await?;
        let old_issues = load_old_issues(manager).await?;

        let existing_note_ids: HashSet<String> = old_notes.iter().map(|n| n.id.clone()).collect();
        let issue_body_by_issue: HashMap<String, String> = old_issues
            .iter()
            .filter_map(|i| i.body_note_id.as_ref().map(|nid| (i.id.clone(), nid.clone())))
            .collect();
        let body_note_ids: HashSet<String> = old_issues
            .iter()
            .filter_map(|i| i.body_note_id.clone())
            .filter(|nid| existing_note_ids.contains(nid))
            .collect();

        // 1. Preserve legacy note.issue / note.channel_id associations inside note_link before dropping columns.
        backfill_note_links(manager, &old_notes, &issue_body_by_issue).await?;

        // 2. Compute in_tree + preview_json for existing notes, and synthesize missing body notes for legacy issues.
        let mut preview_by_note: HashMap<String, String> = HashMap::new();
        for iss in &old_issues {
            if let Some(ref existing_nid) = iss.body_note_id
                && existing_note_ids.contains(existing_nid)
                && !iss.description.trim().is_empty()
                && !preview_by_note.contains_key(existing_nid)
            {
                let preview_json = legacy_doc_preview_json(&iss.description)?;
                preview_by_note.insert(existing_nid.clone(), preview_json);
            }
        }

        let mut note_rows: Vec<NewNoteRow> = old_notes
            .into_iter()
            .map(|n| {
                let preview_json = preview_by_note.remove(&n.id);
                let in_tree = !body_note_ids.contains(&n.id);
                NewNoteRow {
                    id: n.id,
                    title: n.title,
                    note_type: n.note_type,
                    parent_id: n.parent_id,
                    sort_order: n.sort_order,
                    in_tree,
                    preview_json,
                    by_id: n.by_id,
                    by_name: n.by_name,
                    version: n.version,
                    seq: n.seq,
                    human_touched_paths: n.human_touched_paths,
                    created_at: n.created_at,
                    updated_at: n.updated_at,
                }
            })
            .collect();

        let mut taken_note_ids = existing_note_ids;
        let mut synthesized_changes: Vec<NoteChangeRow> = Vec::new();
        let mut synthesized_note_ids: Vec<(String, String, Option<String>)> = Vec::new();
        let mut new_issues: Vec<NewIssueRow> = Vec::with_capacity(old_issues.len());

        for iss in old_issues {
            let resolved_body_id = match iss.body_note_id {
                Some(ref nid) if taken_note_ids.contains(nid) => nid.clone(),
                _ => {
                    let mut candidate = format!("note_iss_{}", iss.id);
                    while taken_note_ids.contains(&candidate) {
                        candidate.push_str("_body");
                    }
                    taken_note_ids.insert(candidate.clone());
                    let preview_json = legacy_doc_preview_json(&iss.description)?;
                    note_rows.push(NewNoteRow {
                        id: candidate.clone(),
                        title: iss.title.clone(),
                        note_type: "doc".to_owned(),
                        parent_id: None,
                        sort_order: 0,
                        in_tree: false,
                        preview_json: Some(preview_json.clone()),
                        by_id: "user:self".to_owned(),
                        by_name: "User".to_owned(),
                        version: 0,
                        seq: 0,
                        human_touched_paths: "[]".to_owned(),
                        created_at: iss.created_at,
                        updated_at: iss.created_at,
                    });
                    if !iss.description.trim().is_empty() {
                        synthesized_changes.push(NoteChangeRow {
                            note_id: candidate.clone(),
                            seq: 0,
                            kind: "files".to_owned(),
                            batch_id: None,
                            actor: "migration".to_owned(),
                            targets: "[\"structure/doc.json\"]".to_owned(),
                            payload: iss.description.clone(),
                            created_at: iss.created_at,
                        });
                    }
                    synthesized_note_ids.push((iss.id.clone(), candidate.clone(), Some(preview_json)));
                    candidate
                }
            };

            new_issues.push(NewIssueRow {
                id: iss.id,
                number: iss.number,
                title: iss.title,
                repo: iss.repo,
                machine_id: iss.machine_id,
                priority: iss.priority,
                status: iss.status,
                rank: iss.rank,
                deliver: iss.deliver,
                parent: iss.parent,
                created_at: iss.created_at,
                queued_at: iss.queued_at,
                closed_at: iss.closed_at,
                reviewed_at: iss.reviewed_at,
                canceled: iss.canceled,
                delivered: iss.delivered,
                mandate: iss.mandate,
                constraints: iss.constraints,
                conflict: iss.conflict,
                last_run: iss.last_run,
                answer: iss.answer,
                delivery_evidence: iss.delivery_evidence,
                blocked_by: iss.blocked_by,
                criteria: iss.criteria,
                checks: iss.checks,
                findings: iss.findings,
                questions: iss.questions,
                assignments: iss.assignments,
                attachments: iss.attachments,
                tags_json: iss.tags_json,
                start_at: iss.start_at,
                due_at: iss.due_at,
                owner: iss.owner,
                relations: iss.relations,
                body_note_id: resolved_body_id,
                auto_review: iss.auto_review,
            });
        }

        let backend = manager.get_connection().get_database_backend();
        match backend {
            DatabaseBackend::Postgres => {
                upgrade_postgres(manager, &note_rows, &synthesized_changes, &synthesized_note_ids, &new_issues).await?;
            }
            _ => {
                upgrade_sqlite(manager, &note_rows, &synthesized_changes, &new_issues).await?;
            }
        }

        Ok(())
    }

    async fn down(&self, _manager: &SchemaManager) -> Result<(), DbErr> {
        Ok(())
    }
}

struct OldNoteRow {
    id: String,
    title: String,
    note_type: String,
    parent_id: Option<String>,
    sort_order: i64,
    channel_id: Option<String>,
    issue: Option<String>,
    by_id: String,
    by_name: String,
    version: i64,
    seq: i64,
    human_touched_paths: String,
    created_at: i64,
    updated_at: i64,
}

#[derive(Clone)]
struct NewNoteRow {
    id: String,
    title: String,
    note_type: String,
    parent_id: Option<String>,
    sort_order: i64,
    in_tree: bool,
    preview_json: Option<String>,
    by_id: String,
    by_name: String,
    version: i64,
    seq: i64,
    human_touched_paths: String,
    created_at: i64,
    updated_at: i64,
}

struct OldIssueRow {
    id: String,
    number: i64,
    title: String,
    description: String,
    repo: Option<String>,
    machine_id: Option<String>,
    priority: String,
    status: String,
    rank: Option<i64>,
    deliver: String,
    parent: Option<String>,
    created_at: i64,
    queued_at: Option<i64>,
    closed_at: Option<i64>,
    reviewed_at: Option<i64>,
    canceled: Option<String>,
    delivered: Option<String>,
    mandate: String,
    constraints: Option<String>,
    conflict: Option<String>,
    last_run: Option<String>,
    answer: Option<String>,
    delivery_evidence: Option<String>,
    blocked_by: String,
    criteria: String,
    checks: String,
    findings: String,
    questions: String,
    assignments: String,
    attachments: String,
    tags_json: String,
    start_at: Option<i64>,
    due_at: Option<i64>,
    owner: Option<String>,
    relations: String,
    body_note_id: Option<String>,
    auto_review: Option<String>,
}

struct NewIssueRow {
    id: String,
    number: i64,
    title: String,
    repo: Option<String>,
    machine_id: Option<String>,
    priority: String,
    status: String,
    rank: Option<i64>,
    deliver: String,
    parent: Option<String>,
    created_at: i64,
    queued_at: Option<i64>,
    closed_at: Option<i64>,
    reviewed_at: Option<i64>,
    canceled: Option<String>,
    delivered: Option<String>,
    mandate: String,
    constraints: Option<String>,
    conflict: Option<String>,
    last_run: Option<String>,
    answer: Option<String>,
    delivery_evidence: Option<String>,
    blocked_by: String,
    criteria: String,
    checks: String,
    findings: String,
    questions: String,
    assignments: String,
    attachments: String,
    tags_json: String,
    start_at: Option<i64>,
    due_at: Option<i64>,
    owner: Option<String>,
    relations: String,
    body_note_id: String,
    auto_review: Option<String>,
}

struct NoteVersionRow {
    note_id: String,
    version: i64,
    storage_id: String,
    size: i64,
    note: Option<String>,
    by_id: String,
    by_name: String,
    created_at: i64,
}

#[derive(Clone)]
struct NoteChangeRow {
    note_id: String,
    seq: i64,
    kind: String,
    batch_id: Option<String>,
    actor: String,
    targets: String,
    payload: String,
    created_at: i64,
}

struct NoteSuggestionRow {
    id: String,
    note_id: String,
    path: String,
    author: String,
    origin: Option<String>,
    at_rev: i64,
    base_hash: Option<String>,
    change: String,
    cursor_start: Option<String>,
    cursor_end: Option<String>,
    start_offset: Option<i64>,
    end_offset: Option<i64>,
    status: String,
    created_at: i64,
    resolved_at: Option<i64>,
    resolved_by: Option<String>,
}

#[derive(Clone)]
struct NoteCollabRow {
    note_id: String,
    snapshot: Vec<u8>,
    updated_at: i64,
}

struct CronRow {
    id: String,
    name: String,
    body: String,
    channel_id: String,
    agent: Option<String>,
    repo: Option<String>,
    issue_id: Option<String>,
    spec: String,
    tz: String,
    enabled: bool,
    created_at: i64,
    last_run: Option<i64>,
    set_by: String,
    pending: bool,
}

struct PullRow {
    id: String,
    platform: String,
    repo: String,
    number: i64,
    url: String,
    branch: String,
    base: String,
    state: String,
    issue_id: Option<String>,
    check_fingerprint: String,
    check_revision: i64,
    known_events: String,
    created_at: i64,
    updated_at: i64,
}

fn decode_bool(backend: DatabaseBackend, row: &sea_orm::QueryResult, idx: usize) -> Result<bool, DbErr> {
    match backend {
        DatabaseBackend::Postgres => row.try_get_by_index::<bool>(idx),
        _ => Ok(row.try_get_by_index::<i64>(idx)? != 0),
    }
}

fn legacy_doc_preview_json(markdown: &str) -> Result<String, DbErr> {
    let trimmed = markdown.trim();
    if trimmed.is_empty() {
        return serde_json::to_string(&json!({
            "_tag": "doc",
            "excerpt": "",
            "blockCount": 0,
            "slideCount": 0,
            "outline": [],
        }))
        .map_err(|e| DbErr::Custom(e.to_string()));
    }
    let mut heading: Option<String> = None;
    let mut excerpt_lines: Vec<&str> = Vec::new();
    for line in trimmed.lines() {
        let s = line.trim();
        if s.is_empty() {
            continue;
        }
        if heading.is_none()
            && let Some(stripped) = s.strip_prefix('#')
        {
            let h = stripped.trim_start_matches('#').trim();
            if !h.is_empty() {
                heading = Some(h.to_owned());
                continue;
            }
        }
        excerpt_lines.push(s);
    }
    let raw_excerpt = if excerpt_lines.is_empty() {
        heading.as_deref().unwrap_or("")
    } else {
        &excerpt_lines.join(" ")
    };
    let excerpt: String = raw_excerpt.chars().take(240).collect();
    let payload = match heading {
        Some(h) => json!({
            "_tag": "doc",
            "heading": h,
            "excerpt": excerpt,
            "blockCount": 1,
            "slideCount": 0,
            "outline": [],
        }),
        None => json!({
            "_tag": "doc",
            "excerpt": excerpt,
            "blockCount": 1,
            "slideCount": 0,
            "outline": [],
        }),
    };
    serde_json::to_string(&payload).map_err(|e| DbErr::Custom(e.to_string()))
}

async fn insert_note_changes(manager: &SchemaManager<'_>, rows: &[NoteChangeRow], ignore_conflicts: bool) -> Result<(), DbErr> {
    for chunk in rows.chunks(batch_chunk_rows(8)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("note_change")).columns([
            Alias::new("note_id"),
            Alias::new("seq"),
            Alias::new("kind"),
            Alias::new("batch_id"),
            Alias::new("actor"),
            Alias::new("targets"),
            Alias::new("payload"),
            Alias::new("created_at"),
        ]);
        if ignore_conflicts {
            insert.on_conflict(OnConflict::columns([Alias::new("note_id"), Alias::new("seq")]).do_nothing().to_owned());
        }
        for c in chunk {
            insert.values_panic([
                c.note_id.clone().into(),
                c.seq.into(),
                c.kind.clone().into(),
                c.batch_id.clone().into(),
                c.actor.clone().into(),
                c.targets.clone().into(),
                c.payload.clone().into(),
                c.created_at.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }
    Ok(())
}

async fn load_old_notes(manager: &SchemaManager<'_>) -> Result<Vec<OldNoteRow>, DbErr> {
    if !manager.has_table("note").await? {
        return Ok(Vec::new());
    }
    let rows = manager
        .get_connection()
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("title"),
                    Alias::new("note_type"),
                    Alias::new("parent_id"),
                    Alias::new("sort_order"),
                    Alias::new("channel_id"),
                    Alias::new("issue"),
                    Alias::new("by_id"),
                    Alias::new("by_name"),
                    Alias::new("version"),
                    Alias::new("seq"),
                    Alias::new("human_touched_paths"),
                    Alias::new("created_at"),
                    Alias::new("updated_at"),
                ])
                .from(Alias::new("note"))
                .to_owned(),
        )
        .await?;
    let mut out = Vec::with_capacity(rows.len());
    for r in rows {
        out.push(OldNoteRow {
            id: r.try_get_by_index(0)?,
            title: r.try_get_by_index(1)?,
            note_type: r.try_get_by_index(2)?,
            parent_id: r.try_get_by_index(3)?,
            sort_order: r.try_get_by_index(4)?,
            channel_id: r.try_get_by_index(5)?,
            issue: r.try_get_by_index(6)?,
            by_id: r.try_get_by_index(7)?,
            by_name: r.try_get_by_index(8)?,
            version: r.try_get_by_index(9)?,
            seq: r.try_get_by_index(10)?,
            human_touched_paths: r.try_get_by_index(11)?,
            created_at: r.try_get_by_index(12)?,
            updated_at: r.try_get_by_index(13)?,
        });
    }
    Ok(out)
}

async fn load_old_issues(manager: &SchemaManager<'_>) -> Result<Vec<OldIssueRow>, DbErr> {
    if !manager.has_table("issue").await? {
        return Ok(Vec::new());
    }
    let rows = manager
        .get_connection()
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("number"),
                    Alias::new("title"),
                    Alias::new("description"),
                    Alias::new("repo"),
                    Alias::new("machine_id"),
                    Alias::new("priority"),
                    Alias::new("status"),
                    Alias::new("rank"),
                    Alias::new("deliver"),
                    Alias::new("parent"),
                    Alias::new("created_at"),
                    Alias::new("queued_at"),
                    Alias::new("closed_at"),
                    Alias::new("reviewed_at"),
                    Alias::new("canceled"),
                    Alias::new("delivered"),
                    Alias::new("mandate"),
                    Alias::new("constraints"),
                    Alias::new("conflict"),
                    Alias::new("last_run"),
                    Alias::new("answer"),
                    Alias::new("delivery_evidence"),
                    Alias::new("blocked_by"),
                    Alias::new("criteria"),
                    Alias::new("checks"),
                    Alias::new("findings"),
                    Alias::new("questions"),
                    Alias::new("assignments"),
                    Alias::new("attachments"),
                    Alias::new("tags_json"),
                    Alias::new("start_at"),
                    Alias::new("due_at"),
                    Alias::new("owner"),
                    Alias::new("relations"),
                    Alias::new("body_note_id"),
                    Alias::new("auto_review"),
                ])
                .from(Alias::new("issue"))
                .to_owned(),
        )
        .await?;
    let mut out = Vec::with_capacity(rows.len());
    for r in rows {
        out.push(OldIssueRow {
            id: r.try_get_by_index(0)?,
            number: r.try_get_by_index(1)?,
            title: r.try_get_by_index(2)?,
            description: r.try_get_by_index(3)?,
            repo: r.try_get_by_index(4)?,
            machine_id: r.try_get_by_index(5)?,
            priority: r.try_get_by_index(6)?,
            status: r.try_get_by_index(7)?,
            rank: r.try_get_by_index(8)?,
            deliver: r.try_get_by_index(9)?,
            parent: r.try_get_by_index(10)?,
            created_at: r.try_get_by_index(11)?,
            queued_at: r.try_get_by_index(12)?,
            closed_at: r.try_get_by_index(13)?,
            reviewed_at: r.try_get_by_index(14)?,
            canceled: r.try_get_by_index(15)?,
            delivered: r.try_get_by_index(16)?,
            mandate: r.try_get_by_index(17)?,
            constraints: r.try_get_by_index(18)?,
            conflict: r.try_get_by_index(19)?,
            last_run: r.try_get_by_index(20)?,
            answer: r.try_get_by_index(21)?,
            delivery_evidence: r.try_get_by_index(22)?,
            blocked_by: r.try_get_by_index(23)?,
            criteria: r.try_get_by_index(24)?,
            checks: r.try_get_by_index(25)?,
            findings: r.try_get_by_index(26)?,
            questions: r.try_get_by_index(27)?,
            assignments: r.try_get_by_index(28)?,
            attachments: r.try_get_by_index(29)?,
            tags_json: r.try_get_by_index(30)?,
            start_at: r.try_get_by_index(31)?,
            due_at: r.try_get_by_index(32)?,
            owner: r.try_get_by_index(33)?,
            relations: r.try_get_by_index(34)?,
            body_note_id: r.try_get_by_index(35)?,
            auto_review: r.try_get_by_index(36)?,
        });
    }
    Ok(out)
}

struct PendingNoteLink {
    id: String,
    source_kind: String,
    source_id: String,
    target_kind: String,
    target_id: String,
    relation: String,
    title: String,
    created_at: i64,
}

async fn backfill_note_links(manager: &SchemaManager<'_>, old_notes: &[OldNoteRow], issue_body_by_issue: &HashMap<String, String>) -> Result<(), DbErr> {
    if !manager.has_table("note_link").await? {
        return Ok(());
    }
    let mut rows: Vec<PendingNoteLink> = Vec::new();
    for n in old_notes {
        if let Some(ref iss_id) = n.issue
            && !iss_id.trim().is_empty()
            && issue_body_by_issue.get(iss_id).map(String::as_str) != Some(n.id.as_str())
        {
            rows.push(PendingNoteLink {
                id: format!("nl_b3_iss_{}_{}", iss_id, n.id),
                source_kind: "issue".to_owned(),
                source_id: iss_id.clone(),
                target_kind: "note".to_owned(),
                target_id: n.id.clone(),
                relation: "link".to_owned(),
                title: n.title.clone(),
                created_at: n.created_at,
            });
        }
        if let Some(ref ch_id) = n.channel_id
            && !ch_id.trim().is_empty()
        {
            rows.push(PendingNoteLink {
                id: format!("nl_b3_ch_{}_{}", ch_id, n.id),
                source_kind: "talk".to_owned(),
                source_id: ch_id.clone(),
                target_kind: "note".to_owned(),
                target_id: n.id.clone(),
                relation: "link".to_owned(),
                title: n.title.clone(),
                created_at: n.created_at,
            });
        }
    }
    for chunk in rows.chunks(batch_chunk_rows(8)) {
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
        for r in chunk {
            insert.values_panic([
                r.id.clone().into(),
                r.source_kind.clone().into(),
                r.source_id.clone().into(),
                r.target_kind.clone().into(),
                r.target_id.clone().into(),
                r.relation.clone().into(),
                Some(r.title.clone()).into(),
                r.created_at.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }
    Ok(())
}

async fn insert_note_rows(manager: &SchemaManager<'_>, rows: &[NewNoteRow]) -> Result<(), DbErr> {
    for chunk in rows.chunks(batch_chunk_rows(14)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("note")).columns([
            Alias::new("id"),
            Alias::new("title"),
            Alias::new("note_type"),
            Alias::new("parent_id"),
            Alias::new("sort_order"),
            Alias::new("in_tree"),
            Alias::new("preview_json"),
            Alias::new("by_id"),
            Alias::new("by_name"),
            Alias::new("version"),
            Alias::new("seq"),
            Alias::new("human_touched_paths"),
            Alias::new("created_at"),
            Alias::new("updated_at"),
        ]);
        for n in chunk {
            insert.values_panic([
                n.id.clone().into(),
                n.title.clone().into(),
                n.note_type.clone().into(),
                n.parent_id.clone().into(),
                n.sort_order.into(),
                n.in_tree.into(),
                n.preview_json.clone().into(),
                n.by_id.clone().into(),
                n.by_name.clone().into(),
                n.version.into(),
                n.seq.into(),
                n.human_touched_paths.clone().into(),
                n.created_at.into(),
                n.updated_at.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }
    Ok(())
}

async fn insert_note_collabs(manager: &SchemaManager<'_>, rows: &[NoteCollabRow]) -> Result<(), DbErr> {
    for chunk in rows.chunks(batch_chunk_rows(3)) {
        let mut insert = Query::insert();
        insert
            .into_table(Alias::new("note_collab"))
            .columns([Alias::new("note_id"), Alias::new("snapshot"), Alias::new("updated_at")])
            .on_conflict(OnConflict::column(Alias::new("note_id")).do_nothing().to_owned());
        for c in chunk {
            insert.values_panic([c.note_id.clone().into(), c.snapshot.clone().into(), c.updated_at.into()]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }
    Ok(())
}

async fn upgrade_postgres(
    manager: &SchemaManager<'_>,
    note_rows: &[NewNoteRow],
    synthesized_changes: &[NoteChangeRow],
    synthesized_note_ids: &[(String, String, Option<String>)],
    _new_issues: &[NewIssueRow],
) -> Result<(), DbErr> {
    let conn = manager.get_connection();

    if !manager.has_column("note", "in_tree").await? {
        manager
            .alter_table(
                Table::alter()
                    .table(Alias::new("note"))
                    .add_column(boolean(Alias::new("in_tree")).default(true))
                    .to_owned(),
            )
            .await?;
    }
    if !manager.has_column("note", "preview_json").await? {
        manager
            .alter_table(
                Table::alter()
                    .table(Alias::new("note"))
                    .add_column(text_null(Alias::new("preview_json")))
                    .to_owned(),
            )
            .await?;
    }

    // Update existing note rows with computed `in_tree` and initial `preview_json`.
    let synth_set: HashSet<&str> = synthesized_note_ids.iter().map(|(_, nid, _)| nid.as_str()).collect();
    for n in note_rows {
        if synth_set.contains(n.id.as_str()) {
            continue;
        }
        let mut update = Query::update();
        update
            .table(Alias::new("note"))
            .value(Alias::new("in_tree"), n.in_tree)
            .value(Alias::new("preview_json"), n.preview_json.clone())
            .and_where(Expr::col(Alias::new("id")).eq(n.id.clone()));
        manager.exec_stmt(update.to_owned()).await?;
    }

    // Insert synthesized body notes & initial legacy markdown seeds.
    let synth_notes: Vec<NewNoteRow> = note_rows.iter().filter(|n| synth_set.contains(n.id.as_str())).cloned().collect();
    insert_note_rows(manager, &synth_notes).await?;
    insert_note_changes(manager, synthesized_changes, true).await?;

    // Drop legacy indexes & FK(s) & columns on `note`, and add `note_by_tree_parent`.
    conn.execute_unprepared("DROP INDEX IF EXISTS \"note_by_channel\"").await?;
    conn.execute_unprepared("DROP INDEX IF EXISTS \"note_by_issue\"").await?;
    let fk_rows = conn
        .query_all_raw(Statement::from_string(
            DatabaseBackend::Postgres,
            "SELECT conname FROM pg_constraint WHERE conrelid = 'note'::regclass AND contype = 'f'",
        ))
        .await?;
    for row in fk_rows {
        let name: String = row.try_get_by_index(0)?;
        let escaped = name.replace('"', "\"\"");
        conn.execute_unprepared(&format!("ALTER TABLE \"note\" DROP CONSTRAINT \"{escaped}\"")).await?;
    }
    conn.execute_unprepared("ALTER TABLE \"note\" DROP COLUMN IF EXISTS \"channel_id\", DROP COLUMN IF EXISTS \"message_id\", DROP COLUMN IF EXISTS \"issue\"")
        .await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("note_by_tree_parent")
                .table(Alias::new("note"))
                .col(Alias::new("in_tree"))
                .col(Alias::new("parent_id"))
                .col(Alias::new("sort_order"))
                .col(Alias::new("updated_at"))
                .to_owned(),
        )
        .await?;

    if manager.has_column("note_version", "message_id").await? {
        conn.execute_unprepared("ALTER TABLE \"note_version\" DROP COLUMN IF EXISTS \"message_id\"")
            .await?;
    }

    // Backfill issue.body_note_id, set NOT NULL + FK, drop issue.description.
    for (issue_id, note_id, _) in synthesized_note_ids {
        manager
            .exec_stmt(
                Query::update()
                    .table(Alias::new("issue"))
                    .value(Alias::new("body_note_id"), note_id.clone())
                    .and_where(Expr::col(Alias::new("id")).eq(issue_id.clone()))
                    .to_owned(),
            )
            .await?;
    }
    conn.execute_unprepared("ALTER TABLE \"issue\" ALTER COLUMN \"body_note_id\" SET NOT NULL")
        .await?;
    conn.execute_unprepared(
        "ALTER TABLE \"issue\" ADD CONSTRAINT \"fk_issue_body_note_id\" FOREIGN KEY (\"body_note_id\") REFERENCES \"note\" (\"id\") ON DELETE RESTRICT",
    )
    .await?;
    conn.execute_unprepared("ALTER TABLE \"issue\" DROP COLUMN IF EXISTS \"description\"").await?;
    manager
        .create_index(
            Index::create()
                .if_not_exists()
                .name("issue_by_body_note")
                .table(Alias::new("issue"))
                .col(Alias::new("body_note_id"))
                .to_owned(),
        )
        .await?;

    Ok(())
}

async fn upgrade_sqlite(
    manager: &SchemaManager<'_>,
    note_rows: &[NewNoteRow],
    synthesized_changes: &[NoteChangeRow],
    new_issues: &[NewIssueRow],
) -> Result<(), DbErr> {
    let conn = manager.get_connection();
    let backend = conn.get_database_backend();

    // Load leaf tables referencing `note` and `issue` before topological drop & recreate.
    let versions = conn
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("note_id"),
                    Alias::new("version"),
                    Alias::new("storage_id"),
                    Alias::new("size"),
                    Alias::new("note"),
                    Alias::new("by_id"),
                    Alias::new("by_name"),
                    Alias::new("created_at"),
                ])
                .from(Alias::new("note_version"))
                .to_owned(),
        )
        .await?
        .into_iter()
        .map(|r| {
            Ok(NoteVersionRow {
                note_id: r.try_get_by_index(0)?,
                version: r.try_get_by_index(1)?,
                storage_id: r.try_get_by_index(2)?,
                size: r.try_get_by_index(3)?,
                note: r.try_get_by_index(4)?,
                by_id: r.try_get_by_index(5)?,
                by_name: r.try_get_by_index(6)?,
                created_at: r.try_get_by_index(7)?,
            })
        })
        .collect::<Result<Vec<_>, DbErr>>()?;

    let mut changes = conn
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("note_id"),
                    Alias::new("seq"),
                    Alias::new("kind"),
                    Alias::new("batch_id"),
                    Alias::new("actor"),
                    Alias::new("targets"),
                    Alias::new("payload"),
                    Alias::new("created_at"),
                ])
                .from(Alias::new("note_change"))
                .to_owned(),
        )
        .await?
        .into_iter()
        .map(|r| {
            Ok(NoteChangeRow {
                note_id: r.try_get_by_index(0)?,
                seq: r.try_get_by_index(1)?,
                kind: r.try_get_by_index(2)?,
                batch_id: r.try_get_by_index(3)?,
                actor: r.try_get_by_index(4)?,
                targets: r.try_get_by_index(5)?,
                payload: r.try_get_by_index(6)?,
                created_at: r.try_get_by_index(7)?,
            })
        })
        .collect::<Result<Vec<_>, DbErr>>()?;
    let existing_change_keys: HashSet<(String, i64)> = changes.iter().map(|c| (c.note_id.clone(), c.seq)).collect();
    for c in synthesized_changes {
        if !existing_change_keys.contains(&(c.note_id.clone(), c.seq)) {
            changes.push(c.clone());
        }
    }

    let suggestions = conn
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("note_id"),
                    Alias::new("path"),
                    Alias::new("author"),
                    Alias::new("origin"),
                    Alias::new("at_rev"),
                    Alias::new("base_hash"),
                    Alias::new("change"),
                    Alias::new("cursor_start"),
                    Alias::new("cursor_end"),
                    Alias::new("start_offset"),
                    Alias::new("end_offset"),
                    Alias::new("status"),
                    Alias::new("created_at"),
                    Alias::new("resolved_at"),
                    Alias::new("resolved_by"),
                ])
                .from(Alias::new("note_suggestion"))
                .to_owned(),
        )
        .await?
        .into_iter()
        .map(|r| {
            Ok(NoteSuggestionRow {
                id: r.try_get_by_index(0)?,
                note_id: r.try_get_by_index(1)?,
                path: r.try_get_by_index(2)?,
                author: r.try_get_by_index(3)?,
                origin: r.try_get_by_index(4)?,
                at_rev: r.try_get_by_index(5)?,
                base_hash: r.try_get_by_index(6)?,
                change: r.try_get_by_index(7)?,
                cursor_start: r.try_get_by_index(8)?,
                cursor_end: r.try_get_by_index(9)?,
                start_offset: r.try_get_by_index(10)?,
                end_offset: r.try_get_by_index(11)?,
                status: r.try_get_by_index(12)?,
                created_at: r.try_get_by_index(13)?,
                resolved_at: r.try_get_by_index(14)?,
                resolved_by: r.try_get_by_index(15)?,
            })
        })
        .collect::<Result<Vec<_>, DbErr>>()?;

    let collabs = conn
        .query_all(
            &Query::select()
                .columns([Alias::new("note_id"), Alias::new("snapshot"), Alias::new("updated_at")])
                .from(Alias::new("note_collab"))
                .to_owned(),
        )
        .await?
        .into_iter()
        .map(|r| {
            Ok(NoteCollabRow {
                note_id: r.try_get_by_index(0)?,
                snapshot: r.try_get_by_index(1)?,
                updated_at: r.try_get_by_index(2)?,
            })
        })
        .collect::<Result<Vec<_>, DbErr>>()?;

    let crons = conn
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("name"),
                    Alias::new("body"),
                    Alias::new("channel_id"),
                    Alias::new("agent"),
                    Alias::new("repo"),
                    Alias::new("issue_id"),
                    Alias::new("spec"),
                    Alias::new("tz"),
                    Alias::new("enabled"),
                    Alias::new("created_at"),
                    Alias::new("last_run"),
                    Alias::new("set_by"),
                    Alias::new("pending"),
                ])
                .from(Alias::new("cron"))
                .to_owned(),
        )
        .await?
        .into_iter()
        .map(|r| {
            Ok(CronRow {
                id: r.try_get_by_index(0)?,
                name: r.try_get_by_index(1)?,
                body: r.try_get_by_index(2)?,
                channel_id: r.try_get_by_index(3)?,
                agent: r.try_get_by_index(4)?,
                repo: r.try_get_by_index(5)?,
                issue_id: r.try_get_by_index(6)?,
                spec: r.try_get_by_index(7)?,
                tz: r.try_get_by_index(8)?,
                enabled: decode_bool(backend, &r, 9)?,
                created_at: r.try_get_by_index(10)?,
                last_run: r.try_get_by_index(11)?,
                set_by: r.try_get_by_index(12)?,
                pending: decode_bool(backend, &r, 13)?,
            })
        })
        .collect::<Result<Vec<_>, DbErr>>()?;

    let pulls = conn
        .query_all(
            &Query::select()
                .columns([
                    Alias::new("id"),
                    Alias::new("platform"),
                    Alias::new("repo"),
                    Alias::new("number"),
                    Alias::new("url"),
                    Alias::new("branch"),
                    Alias::new("base"),
                    Alias::new("state"),
                    Alias::new("issue_id"),
                    Alias::new("check_fingerprint"),
                    Alias::new("check_revision"),
                    Alias::new("known_events"),
                    Alias::new("created_at"),
                    Alias::new("updated_at"),
                ])
                .from(Alias::new("pull"))
                .to_owned(),
        )
        .await?
        .into_iter()
        .map(|r| {
            Ok(PullRow {
                id: r.try_get_by_index(0)?,
                platform: r.try_get_by_index(1)?,
                repo: r.try_get_by_index(2)?,
                number: r.try_get_by_index(3)?,
                url: r.try_get_by_index(4)?,
                branch: r.try_get_by_index(5)?,
                base: r.try_get_by_index(6)?,
                state: r.try_get_by_index(7)?,
                issue_id: r.try_get_by_index(8)?,
                check_fingerprint: r.try_get_by_index(9)?,
                check_revision: r.try_get_by_index(10)?,
                known_events: r.try_get_by_index(11)?,
                created_at: r.try_get_by_index(12)?,
                updated_at: r.try_get_by_index(13)?,
            })
        })
        .collect::<Result<Vec<_>, DbErr>>()?;

    // Leaf-to-root drop keeps PRAGMA foreign_keys = ON valid without cascade side effects.
    for table in ["note_collab", "note_suggestion", "note_change", "note_version", "cron", "pull", "note", "issue"] {
        manager.drop_table(Table::drop().table(Alias::new(table)).if_exists().to_owned()).await?;
    }

    // 1. Recreate `note` (pure content primitive: no issue/channel_id/message_id, adds in_tree & preview_json).
    manager
        .create_table(
            Table::create()
                .table(Alias::new("note"))
                .col(text(Alias::new("id")).primary_key())
                .col(text(Alias::new("title")))
                .col(text(Alias::new("note_type")).check(Expr::col(Alias::new("note_type")).is_in(["doc", "base", "canvas", "media"])))
                .col(text_null(Alias::new("parent_id")))
                .col(big_integer(Alias::new("sort_order")).default(0))
                .col(boolean(Alias::new("in_tree")).default(true))
                .col(text_null(Alias::new("preview_json")))
                .col(text(Alias::new("by_id")))
                .col(text(Alias::new("by_name")))
                .col(big_integer(Alias::new("version")))
                .col(big_integer(Alias::new("seq")).default(0))
                .col(text(Alias::new("human_touched_paths")).default("[]"))
                .col(big_integer(Alias::new("created_at")))
                .col(big_integer(Alias::new("updated_at")))
                .to_owned(),
        )
        .await?;
    for idx in [
        Index::create()
            .if_not_exists()
            .name("note_by_parent")
            .table(Alias::new("note"))
            .col(Alias::new("parent_id"))
            .col(Alias::new("sort_order"))
            .col(Alias::new("updated_at"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("note_by_tree_parent")
            .table(Alias::new("note"))
            .col(Alias::new("in_tree"))
            .col(Alias::new("parent_id"))
            .col(Alias::new("sort_order"))
            .col(Alias::new("updated_at"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("note_by_type")
            .table(Alias::new("note"))
            .col(Alias::new("note_type"))
            .col(Alias::new("updated_at"))
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    insert_note_rows(manager, note_rows).await?;

    // 2. Recreate note child tables and restore rows.
    manager
        .create_table(
            Table::create()
                .table(Alias::new("note_version"))
                .col(text(Alias::new("note_id")))
                .col(big_integer(Alias::new("version")))
                .col(text(Alias::new("storage_id")))
                .col(big_integer(Alias::new("size")))
                .col(text_null(Alias::new("note")))
                .col(text(Alias::new("by_id")))
                .col(text(Alias::new("by_name")))
                .col(big_integer(Alias::new("created_at")))
                .primary_key(Index::create().col(Alias::new("note_id")).col(Alias::new("version")))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("note_version"), Alias::new("note_id"))
                        .to(Alias::new("note"), Alias::new("id"))
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;
    for chunk in versions.chunks(batch_chunk_rows(8)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("note_version")).columns([
            Alias::new("note_id"),
            Alias::new("version"),
            Alias::new("storage_id"),
            Alias::new("size"),
            Alias::new("note"),
            Alias::new("by_id"),
            Alias::new("by_name"),
            Alias::new("created_at"),
        ]);
        for v in chunk {
            insert.values_panic([
                v.note_id.clone().into(),
                v.version.into(),
                v.storage_id.clone().into(),
                v.size.into(),
                v.note.clone().into(),
                v.by_id.clone().into(),
                v.by_name.clone().into(),
                v.created_at.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    manager
        .create_table(
            Table::create()
                .table(Alias::new("note_change"))
                .col(text(Alias::new("note_id")))
                .col(big_integer(Alias::new("seq")))
                .col(text(Alias::new("kind")).check(Expr::col(Alias::new("kind")).is_in(["files"])))
                .col(text_null(Alias::new("batch_id")))
                .col(text(Alias::new("actor")))
                .col(text(Alias::new("targets")))
                .col(text(Alias::new("payload")))
                .col(big_integer(Alias::new("created_at")))
                .primary_key(Index::create().col(Alias::new("note_id")).col(Alias::new("seq")))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("note_change"), Alias::new("note_id"))
                        .to(Alias::new("note"), Alias::new("id"))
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
                .table(Alias::new("note_change"))
                .col(Alias::new("created_at"))
                .to_owned(),
        )
        .await?;
    insert_note_changes(manager, &changes, false).await?;

    manager
        .create_table(
            Table::create()
                .table(Alias::new("note_suggestion"))
                .col(text(Alias::new("id")).primary_key())
                .col(text(Alias::new("note_id")))
                .col(text(Alias::new("path")))
                .col(text(Alias::new("author")))
                .col(text_null(Alias::new("origin")))
                .col(big_integer(Alias::new("at_rev")))
                .col(text_null(Alias::new("base_hash")))
                .col(text(Alias::new("change")))
                .col(text_null(Alias::new("cursor_start")))
                .col(text_null(Alias::new("cursor_end")))
                .col(big_integer_null(Alias::new("start_offset")))
                .col(big_integer_null(Alias::new("end_offset")))
                .col(
                    text(Alias::new("status"))
                        .default("open")
                        .check(Expr::col(Alias::new("status")).is_in(["open", "accepted", "rejected"])),
                )
                .col(big_integer(Alias::new("created_at")))
                .col(big_integer_null(Alias::new("resolved_at")))
                .col(text_null(Alias::new("resolved_by")))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("note_suggestion"), Alias::new("note_id"))
                        .to(Alias::new("note"), Alias::new("id"))
                        .on_delete(ForeignKeyAction::Cascade),
                )
                .to_owned(),
        )
        .await?;
    for idx in [
        Index::create()
            .if_not_exists()
            .name("note_suggestion_by_note")
            .table(Alias::new("note_suggestion"))
            .col(Alias::new("note_id"))
            .col(Alias::new("created_at"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("note_suggestion_by_note_created_id")
            .table(Alias::new("note_suggestion"))
            .col(Alias::new("note_id"))
            .col(Alias::new("created_at"))
            .col(Alias::new("id"))
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    for chunk in suggestions.chunks(batch_chunk_rows(16)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("note_suggestion")).columns([
            Alias::new("id"),
            Alias::new("note_id"),
            Alias::new("path"),
            Alias::new("author"),
            Alias::new("origin"),
            Alias::new("at_rev"),
            Alias::new("base_hash"),
            Alias::new("change"),
            Alias::new("cursor_start"),
            Alias::new("cursor_end"),
            Alias::new("start_offset"),
            Alias::new("end_offset"),
            Alias::new("status"),
            Alias::new("created_at"),
            Alias::new("resolved_at"),
            Alias::new("resolved_by"),
        ]);
        for s in chunk {
            insert.values_panic([
                s.id.clone().into(),
                s.note_id.clone().into(),
                s.path.clone().into(),
                s.author.clone().into(),
                s.origin.clone().into(),
                s.at_rev.into(),
                s.base_hash.clone().into(),
                s.change.clone().into(),
                s.cursor_start.clone().into(),
                s.cursor_end.clone().into(),
                s.start_offset.into(),
                s.end_offset.into(),
                s.status.clone().into(),
                s.created_at.into(),
                s.resolved_at.into(),
                s.resolved_by.clone().into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    manager
        .create_table(
            Table::create()
                .table(Alias::new("note_collab"))
                .col(text(Alias::new("note_id")).primary_key())
                .col(blob(Alias::new("snapshot")))
                .col(big_integer(Alias::new("updated_at")))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("note_collab"), Alias::new("note_id"))
                        .to(Alias::new("note"), Alias::new("id"))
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
                .table(Alias::new("note_collab"))
                .col((Alias::new("updated_at"), IndexOrder::Desc))
                .col(Alias::new("note_id"))
                .to_owned(),
        )
        .await?;
    insert_note_collabs(manager, &collabs).await?;

    // 3. Recreate `issue` without `description`, with `body_note_id NOT NULL REFERENCES note(id) ON DELETE RESTRICT`.
    manager
        .create_table(
            Table::create()
                .table(Alias::new("issue"))
                .col(text(Alias::new("id")).primary_key())
                .col(big_integer_uniq(Alias::new("number")))
                .col(text(Alias::new("title")))
                .col(text_null(Alias::new("repo")))
                .col(text_null(Alias::new("machine_id")))
                .col(text(Alias::new("priority")))
                .col(text(Alias::new("status")).default("backlog"))
                .col(big_integer_null(Alias::new("rank")))
                .col(text(Alias::new("deliver")))
                .col(text_null(Alias::new("parent")))
                .col(big_integer(Alias::new("created_at")))
                .col(big_integer_null(Alias::new("queued_at")))
                .col(big_integer_null(Alias::new("closed_at")))
                .col(big_integer_null(Alias::new("reviewed_at")))
                .col(text_null(Alias::new("canceled")))
                .col(text_null(Alias::new("delivered")))
                .col(text(Alias::new("mandate")))
                .col(text_null(Alias::new("constraints")))
                .col(text_null(Alias::new("conflict")))
                .col(text_null(Alias::new("last_run")))
                .col(text_null(Alias::new("answer")))
                .col(text_null(Alias::new("delivery_evidence")))
                .col(text(Alias::new("blocked_by")))
                .col(text(Alias::new("criteria")))
                .col(text(Alias::new("checks")))
                .col(text(Alias::new("findings")))
                .col(text(Alias::new("questions")))
                .col(text(Alias::new("assignments")))
                .col(text(Alias::new("attachments")).default("[]"))
                .col(text(Alias::new("tags_json")).default("[]"))
                .col(big_integer_null(Alias::new("start_at")))
                .col(big_integer_null(Alias::new("due_at")))
                .col(text_null(Alias::new("owner")))
                .col(text(Alias::new("relations")).default("[]"))
                .col(text(Alias::new("body_note_id")))
                .col(text_null(Alias::new("auto_review")))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("issue"), Alias::new("body_note_id"))
                        .to(Alias::new("note"), Alias::new("id"))
                        .on_delete(ForeignKeyAction::Restrict),
                )
                .to_owned(),
        )
        .await?;
    for idx in [
        Index::create()
            .if_not_exists()
            .name("issue_parent")
            .table(Alias::new("issue"))
            .col(Alias::new("parent"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("issue_status_rank")
            .table(Alias::new("issue"))
            .col(Alias::new("status"))
            .col(Alias::new("rank"))
            .col(Alias::new("number"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("issue_by_body_note")
            .table(Alias::new("issue"))
            .col(Alias::new("body_note_id"))
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    for chunk in new_issues.chunks(batch_chunk_rows(36)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("issue")).columns([
            Alias::new("id"),
            Alias::new("number"),
            Alias::new("title"),
            Alias::new("repo"),
            Alias::new("machine_id"),
            Alias::new("priority"),
            Alias::new("status"),
            Alias::new("rank"),
            Alias::new("deliver"),
            Alias::new("parent"),
            Alias::new("created_at"),
            Alias::new("queued_at"),
            Alias::new("closed_at"),
            Alias::new("reviewed_at"),
            Alias::new("canceled"),
            Alias::new("delivered"),
            Alias::new("mandate"),
            Alias::new("constraints"),
            Alias::new("conflict"),
            Alias::new("last_run"),
            Alias::new("answer"),
            Alias::new("delivery_evidence"),
            Alias::new("blocked_by"),
            Alias::new("criteria"),
            Alias::new("checks"),
            Alias::new("findings"),
            Alias::new("questions"),
            Alias::new("assignments"),
            Alias::new("attachments"),
            Alias::new("tags_json"),
            Alias::new("start_at"),
            Alias::new("due_at"),
            Alias::new("owner"),
            Alias::new("relations"),
            Alias::new("body_note_id"),
            Alias::new("auto_review"),
        ]);
        for i in chunk {
            insert.values_panic([
                i.id.clone().into(),
                i.number.into(),
                i.title.clone().into(),
                i.repo.clone().into(),
                i.machine_id.clone().into(),
                i.priority.clone().into(),
                i.status.clone().into(),
                i.rank.into(),
                i.deliver.clone().into(),
                i.parent.clone().into(),
                i.created_at.into(),
                i.queued_at.into(),
                i.closed_at.into(),
                i.reviewed_at.into(),
                i.canceled.clone().into(),
                i.delivered.clone().into(),
                i.mandate.clone().into(),
                i.constraints.clone().into(),
                i.conflict.clone().into(),
                i.last_run.clone().into(),
                i.answer.clone().into(),
                i.delivery_evidence.clone().into(),
                i.blocked_by.clone().into(),
                i.criteria.clone().into(),
                i.checks.clone().into(),
                i.findings.clone().into(),
                i.questions.clone().into(),
                i.assignments.clone().into(),
                i.attachments.clone().into(),
                i.tags_json.clone().into(),
                i.start_at.into(),
                i.due_at.into(),
                i.owner.clone().into(),
                i.relations.clone().into(),
                i.body_note_id.clone().into(),
                i.auto_review.clone().into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    // 4. Recreate `cron` and `pull` with restored rows and FK to `issue(id)`.
    manager
        .create_table(
            Table::create()
                .table(Alias::new("cron"))
                .col(text(Alias::new("id")).primary_key())
                .col(text(Alias::new("name")))
                .col(text(Alias::new("body")))
                .col(text(Alias::new("channel_id")))
                .col(text_null(Alias::new("agent")))
                .col(text_null(Alias::new("repo")))
                .col(text_null(Alias::new("issue_id")))
                .col(text(Alias::new("spec")))
                .col(text(Alias::new("tz")))
                .col(boolean(Alias::new("enabled")).default(true))
                .col(big_integer(Alias::new("created_at")))
                .col(big_integer_null(Alias::new("last_run")))
                .col(
                    text(Alias::new("set_by"))
                        .default("user")
                        .check(Expr::col(Alias::new("set_by")).is_in(["user", "agent", "system"])),
                )
                .col(boolean(Alias::new("pending")).default(false))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("cron"), Alias::new("issue_id"))
                        .to(Alias::new("issue"), Alias::new("id"))
                        .on_delete(ForeignKeyAction::SetNull),
                )
                .to_owned(),
        )
        .await?;
    for idx in [
        Index::create()
            .if_not_exists()
            .name("cron_by_channel")
            .table(Alias::new("cron"))
            .col(Alias::new("channel_id"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("cron_by_issue")
            .table(Alias::new("cron"))
            .col(Alias::new("issue_id"))
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    for chunk in crons.chunks(batch_chunk_rows(14)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("cron")).columns([
            Alias::new("id"),
            Alias::new("name"),
            Alias::new("body"),
            Alias::new("channel_id"),
            Alias::new("agent"),
            Alias::new("repo"),
            Alias::new("issue_id"),
            Alias::new("spec"),
            Alias::new("tz"),
            Alias::new("enabled"),
            Alias::new("created_at"),
            Alias::new("last_run"),
            Alias::new("set_by"),
            Alias::new("pending"),
        ]);
        for c in chunk {
            insert.values_panic([
                c.id.clone().into(),
                c.name.clone().into(),
                c.body.clone().into(),
                c.channel_id.clone().into(),
                c.agent.clone().into(),
                c.repo.clone().into(),
                c.issue_id.clone().into(),
                c.spec.clone().into(),
                c.tz.clone().into(),
                c.enabled.into(),
                c.created_at.into(),
                c.last_run.into(),
                c.set_by.clone().into(),
                c.pending.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    manager
        .create_table(
            Table::create()
                .table(Alias::new("pull"))
                .col(text(Alias::new("id")).primary_key())
                .col(text(Alias::new("platform")).check(Expr::col(Alias::new("platform")).is_in(["github", "gitlab"])))
                .col(text(Alias::new("repo")))
                .col(big_integer(Alias::new("number")))
                .col(text(Alias::new("url")))
                .col(text(Alias::new("branch")).default(""))
                .col(text(Alias::new("base")).default(""))
                .col(text(Alias::new("state")).check(Expr::col(Alias::new("state")).is_in(["open", "merged", "closed"])))
                .col(text_null(Alias::new("issue_id")))
                .col(text(Alias::new("check_fingerprint")).default(""))
                .col(big_integer(Alias::new("check_revision")).default(0))
                .col(text(Alias::new("known_events")).default("[]"))
                .col(big_integer(Alias::new("created_at")))
                .col(big_integer(Alias::new("updated_at")))
                .foreign_key(
                    ForeignKey::create()
                        .from(Alias::new("pull"), Alias::new("issue_id"))
                        .to(Alias::new("issue"), Alias::new("id"))
                        .on_delete(ForeignKeyAction::SetNull),
                )
                .to_owned(),
        )
        .await?;
    for idx in [
        Index::create()
            .if_not_exists()
            .name("pull_repo_number_uidx")
            .table(Alias::new("pull"))
            .col(Alias::new("repo"))
            .col(Alias::new("number"))
            .unique()
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("pull_by_issue")
            .table(Alias::new("pull"))
            .col(Alias::new("issue_id"))
            .to_owned(),
        Index::create()
            .if_not_exists()
            .name("pull_by_state")
            .table(Alias::new("pull"))
            .col(Alias::new("state"))
            .and_where(Expr::col(Alias::new("state")).eq("open"))
            .to_owned(),
    ] {
        manager.create_index(idx).await?;
    }
    for chunk in pulls.chunks(batch_chunk_rows(14)) {
        let mut insert = Query::insert();
        insert.into_table(Alias::new("pull")).columns([
            Alias::new("id"),
            Alias::new("platform"),
            Alias::new("repo"),
            Alias::new("number"),
            Alias::new("url"),
            Alias::new("branch"),
            Alias::new("base"),
            Alias::new("state"),
            Alias::new("issue_id"),
            Alias::new("check_fingerprint"),
            Alias::new("check_revision"),
            Alias::new("known_events"),
            Alias::new("created_at"),
            Alias::new("updated_at"),
        ]);
        for p in chunk {
            insert.values_panic([
                p.id.clone().into(),
                p.platform.clone().into(),
                p.repo.clone().into(),
                p.number.into(),
                p.url.clone().into(),
                p.branch.clone().into(),
                p.base.clone().into(),
                p.state.clone().into(),
                p.issue_id.clone().into(),
                p.check_fingerprint.clone().into(),
                p.check_revision.into(),
                p.known_events.clone().into(),
                p.created_at.into(),
                p.updated_at.into(),
            ]);
        }
        manager.exec_stmt(insert.to_owned()).await?;
    }

    Ok(())
}
