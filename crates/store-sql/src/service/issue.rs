//! Dual-backend persistence for board issues (`issue`, `issue_comment`, `issue_activity`).
//!
//! Derived issue status and stage are rebuilt from issues and sessions, never persisted.

use std::collections::{HashMap, HashSet};
use std::fmt::Write as _;
use std::sync::Arc;

use v_db::{FromSqlRow, IntoExec, Json, RawQuery, RowSetter, SqlRow, SqlVal, UpsertSpec, table};
use vibevalley_note::doc::{DOC_SCHEMA_VERSION, DocDocument, markdown_to_blocks, serialize_doc_document};
use vibevalley_note::{extract_note_preview, summary_from_note_preview};
use vibevalley_protocol::{
    AcceptanceProgress, ActorRef, Attachment, DeliveryEvidence, EntityKind, Issue, IssueActivityRecord, IssueComment, IssueRefining, JsNumber, NotePreview,
    NoteType, RelationKind,
};

use super::MAX_SQL_BIND_PARAMS;
use super::sql::ReborrowExec;
use crate::db::entity::issue::{IssueAutoReviewState, StoredDeliveryEvidence};
use crate::db::entity::{issue, issue_activity, issue_comment, note};
use crate::db::enums::{DbDeliverable, DbIssueCanceled, DbIssueStatus, DbLanding, DbNoteType, DbPriority};
use crate::db::{Database, DbError, DbResult, Tx};

#[derive(Debug, Clone)]
pub struct NewIssueComment {
    pub id: String,
    pub issue_id: String,
    pub author: ActorRef,
    pub body: String,
    pub attachments: Vec<Attachment>,
    pub send_key: Option<String>,
    pub created_at: i64,
}

fn read_issue_comment(r: issue_comment::Row) -> IssueComment {
    IssueComment {
        id: r.id,
        issue_id: r.issue_id,
        author: r.author.into_inner(),
        body: r.body,
        attachments: r.attachments.into_inner(),
        send_key: r.send_key,
        created_at: r.created_at,
        updated_at: r.updated_at,
    }
}

fn read_issue(r: issue::Row, note_preview: Option<&NotePreview>) -> Issue {
    let mut item = Issue::new(r.id, r.number, r.title, r.created_at);
    item.description = note_preview.map(summary_from_note_preview).unwrap_or_default();
    item.repo = r.repo;
    item.machine_id = r.machine_id;
    item.parent = r.parent;
    item.rank = r.rank;
    item.queued_at = r.queued_at;
    item.closed_at = r.closed_at;
    item.reviewed_at = r.reviewed_at;
    item.priority = r.priority.into();
    item.status = r.status.into();
    item.deliver = r.deliver.into();
    item.canceled = r.canceled.map(Into::into);
    item.delivered = r.delivered.map(Into::into);
    item.mandate = r.mandate.into_inner();
    item.blocked_by = r.blocked_by.into_inner();
    item.findings = r.findings.into_inner();
    item.questions = r.questions.into_inner();
    item.assignments = r.assignments.into_inner();
    item.attachments = r.attachments.into_inner();
    item.tags = r.tags_json.into_inner();
    item.start_at = r.start_at.map(JsNumber::from);
    item.due_at = r.due_at.map(JsNumber::from);
    item.owner = r.owner.map(Json::into_inner);
    item.body_note_id = r.body_note_id;
    item.acceptance_note_id = r.acceptance_note_id;
    item.acceptance = r.acceptance.map(Json::into_inner);
    item.constraints = r.constraints.map(Json::into_inner);
    item.conflict = r.conflict.map(Json::into_inner);
    item.last_run = r.last_run.map(Json::into_inner);
    item.answer = r.answer.map(Json::into_inner);
    item.refining = r.refining.map(Json::into_inner);
    if let Some(stored) = r.delivery_evidence.map(Json::into_inner) {
        item.delivery_receipt = stored.receipt;
        if !stored.reviews.is_empty() || stored.check.is_some() || stored.merged_commit.is_some() {
            item.delivery_evidence = Some(DeliveryEvidence {
                reviews: stored.reviews,
                check: stored.check,
                merged_commit: stored.merged_commit,
            });
        }
    }
    item
}

fn issue_with_note_select_from() -> String {
    let mut sql = String::from("SELECT ");
    for col in issue::TABLE.columns {
        let _ = write!(sql, "i.\"{col}\", ");
    }
    sql.push_str("n.\"preview_json\" AS \"__note_preview\" FROM \"issue\" AS i LEFT JOIN \"note\" AS n ON n.\"id\" = i.\"body_note_id\"");
    sql
}

fn decode_issue_with_note(row: &SqlRow) -> DbResult<(Issue, i64)> {
    let r = issue::Row::from_sql_row(row)?;
    let rev = r.revision;
    let preview: Option<Json<NotePreview>> = row.get("__note_preview")?;
    Ok((read_issue(r, preview.as_deref()), rev))
}

async fn all_issues_impl(mut db: impl ReborrowExec) -> DbResult<Vec<Issue>> {
    let exec = db.as_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql(&issue_with_note_select_from()).sql(" ORDER BY i.\"number\" ASC");
    let rows = q.query_all(exec).await?;
    let mut items: Vec<Issue> = rows
        .iter()
        .map(|row| decode_issue_with_note(row).map(|(item, _)| item))
        .collect::<DbResult<_>>()?;
    super::link::hydrate_issue_links(db, &mut items).await?;
    Ok(items)
}

async fn get_issue_with_revision_impl(mut db: impl ReborrowExec, id: &str) -> DbResult<Option<(Issue, i64)>> {
    let exec = db.as_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql(&issue_with_note_select_from())
        .sql(" WHERE i.\"id\" = ")
        .bind(SqlVal::Text(id.to_owned()))
        .sql(" LIMIT 1");
    let Some(row) = q.query_optional(exec).await? else {
        return Ok(None);
    };
    let (mut item, rev) = decode_issue_with_note(&row)?;
    super::link::hydrate_issue_links(db, std::slice::from_mut(&mut item)).await?;
    Ok(Some((item, rev)))
}

async fn get_issue_impl(db: impl ReborrowExec, id: &str) -> DbResult<Option<Issue>> {
    Ok(get_issue_with_revision_impl(db, id).await?.map(|(item, _)| item))
}

async fn find_issue_by_number_impl(mut db: impl ReborrowExec, number: i64) -> DbResult<Option<Issue>> {
    let exec = db.as_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql(&issue_with_note_select_from())
        .sql(" WHERE i.\"number\" = ")
        .bind(SqlVal::Int(number))
        .sql(" LIMIT 1");
    let Some(row) = q.query_optional(exec).await? else {
        return Ok(None);
    };
    let (mut item, _) = decode_issue_with_note(&row)?;
    super::link::hydrate_issue_links(db, std::slice::from_mut(&mut item)).await?;
    Ok(Some(item))
}

fn preview_for_markdown(description: &str) -> NotePreview {
    let doc_json = serialize_doc_document(&DocDocument {
        version: DOC_SCHEMA_VERSION,
        blocks: markdown_to_blocks(description),
    })
    .unwrap_or_else(|_| "{\"version\":1,\"blocks\":[]}\n".to_owned());
    let mut files = std::collections::BTreeMap::new();
    files.insert("structure/doc.json".to_owned(), doc_json.into_bytes());
    extract_note_preview(NoteType::Doc, &files)
}

async fn ensure_issue_body_notes_impl(mut db: impl ReborrowExec, issues: &[&Issue]) -> DbResult<()> {
    use note::cols as c;
    if issues.is_empty() {
        return Ok(());
    }
    let mut unique_refs: HashMap<&str, &Issue> = HashMap::with_capacity(issues.len());
    for item in issues {
        unique_refs.entry(item.body_note_id.as_str()).or_insert(item);
    }
    let note_ids: Vec<String> = unique_refs.keys().map(|s| (*s).to_owned()).collect();
    let mut existing_seq: HashMap<String, i64> = HashMap::with_capacity(note_ids.len());
    for chunk in note_ids.chunks(MAX_SQL_BIND_PARAMS) {
        let exec = db.as_exec();
        let vals: Vec<SqlVal> = chunk.iter().cloned().map(SqlVal::Text).collect();
        let mut q = RawQuery::new(exec.backend());
        q.sql("SELECT \"id\", \"seq\" FROM \"note\" WHERE \"id\" IN (").bind_in(&vals).sql(")");
        for row in q.query_all(exec).await? {
            let id: String = row.get_index(0)?;
            let seq: i64 = row.get_index(1)?;
            existing_seq.insert(id, seq);
        }
    }

    for (note_id, iss) in unique_refs {
        match existing_seq.get(note_id).copied() {
            None => {
                let preview = preview_for_markdown(&iss.description);
                table(note::TABLE)
                    .insert(|s| {
                        s.set(c::id, note_id)
                            .set(c::title, iss.title.as_str())
                            .set(c::note_type, DbNoteType::Doc)
                            .set(c::parent_id, None::<String>)
                            .set(c::sort_order, 0i64)
                            .set(c::in_tree, false)
                            .set(c::preview_json, Some(Json(preview)))
                            .set(c::by_id, "user:self")
                            .set(c::by_name, "User")
                            .set(c::version, 0i64)
                            .set(c::seq, 0i64)
                            .set(c::human_touched_paths, Json(Vec::<String>::new()))
                            .set(c::created_at, iss.created_at)
                            .set(c::updated_at, iss.created_at)
                    })
                    .exec(db.as_exec())
                    .await?;
            }
            Some(0) => {
                let preview = preview_for_markdown(&iss.description);
                table(note::TABLE)
                    .where_eq(c::id, note_id)
                    .where_eq(c::seq, 0i64)
                    .update(|s| s.set(c::title, iss.title.as_str()).set(c::preview_json, Some(Json(preview))))
                    .exec(db.as_exec())
                    .await?;
            }
            Some(_) => {}
        }
    }
    Ok(())
}

fn stored_delivery_evidence(t: &Issue) -> Option<StoredDeliveryEvidence> {
    if t.delivery_evidence.is_none() && t.delivery_receipt.is_none() {
        return None;
    }
    let ev = t.delivery_evidence.clone().unwrap_or_default();
    Some(StoredDeliveryEvidence {
        reviews: ev.reviews,
        check: ev.check,
        merged_commit: ev.merged_commit,
        receipt: t.delivery_receipt.clone(),
    })
}

fn set_issue_update_fields(s: RowSetter, t: &Issue) -> RowSetter {
    use issue::cols as c;
    let delivery_evidence = stored_delivery_evidence(t).map(Json);
    s.set(c::number, t.number)
        .set(c::title, t.title.as_str())
        .set(c::repo, t.repo.as_deref())
        .set(c::machine_id, t.machine_id.as_deref())
        .set(c::priority, DbPriority::from(t.priority))
        .set(c::status, DbIssueStatus::from(t.status))
        .set(c::rank, t.rank)
        .set(c::deliver, DbDeliverable::from(t.deliver))
        .set(c::parent, t.parent.as_deref())
        .set(c::created_at, t.created_at)
        .set(c::queued_at, t.queued_at)
        .set(c::closed_at, t.closed_at)
        .set(c::reviewed_at, t.reviewed_at)
        .set(c::canceled, t.canceled.map(DbIssueCanceled::from))
        .set(c::delivered, t.delivered.map(DbLanding::from))
        .set(c::mandate, Json(t.mandate.clone()))
        .set(c::constraints, t.constraints.clone().map(Json))
        .set(c::conflict, t.conflict.clone().map(Json))
        .set(c::last_run, t.last_run.clone().map(Json))
        .set(c::answer, t.answer.clone().map(Json))
        .set(c::delivery_evidence, delivery_evidence)
        .set(c::blocked_by, Json(t.blocked_by.clone()))
        .set(c::findings, Json(t.findings.clone()))
        .set(c::questions, Json(t.questions.clone()))
        .set(c::assignments, Json(t.assignments.clone()))
        .set(c::attachments, Json(t.attachments.clone()))
        .set(c::tags_json, Json(t.tags.clone()))
        .set(c::start_at, t.start_at.map(|v| v.get().round() as i64))
        .set(c::due_at, t.due_at.map(|v| v.get().round() as i64))
        .set(c::owner, t.owner.clone().map(Json))
        .set(c::body_note_id, t.body_note_id.as_str())
        .set(c::refining, t.refining.clone().map(Json))
        .set(c::acceptance_note_id, t.acceptance_note_id.as_deref())
        .set(c::acceptance, t.acceptance.map(Json))
}

fn set_issue_insert_fields(s: RowSetter, t: &Issue) -> RowSetter {
    use issue::cols as c;
    set_issue_update_fields(s.set(c::id, t.id.as_str()), t).set(c::revision, 1i64)
}

const ISSUE_UPSERT_COLS: [&str; 34] = [
    issue::cols::number.name(),
    issue::cols::title.name(),
    issue::cols::repo.name(),
    issue::cols::machine_id.name(),
    issue::cols::priority.name(),
    issue::cols::status.name(),
    issue::cols::rank.name(),
    issue::cols::deliver.name(),
    issue::cols::parent.name(),
    issue::cols::created_at.name(),
    issue::cols::queued_at.name(),
    issue::cols::closed_at.name(),
    issue::cols::reviewed_at.name(),
    issue::cols::canceled.name(),
    issue::cols::delivered.name(),
    issue::cols::mandate.name(),
    issue::cols::constraints.name(),
    issue::cols::conflict.name(),
    issue::cols::last_run.name(),
    issue::cols::answer.name(),
    issue::cols::delivery_evidence.name(),
    issue::cols::blocked_by.name(),
    issue::cols::findings.name(),
    issue::cols::questions.name(),
    issue::cols::assignments.name(),
    issue::cols::attachments.name(),
    issue::cols::tags_json.name(),
    issue::cols::start_at.name(),
    issue::cols::due_at.name(),
    issue::cols::owner.name(),
    issue::cols::body_note_id.name(),
    issue::cols::refining.name(),
    issue::cols::acceptance_note_id.name(),
    issue::cols::acceptance.name(),
];

fn issue_upsert_spec(u: UpsertSpec) -> UpsertSpec {
    u.update_cols(&ISSUE_UPSERT_COLS).increment(issue::cols::revision, 1)
}

async fn sync_issue_session_owners_impl(mut db: impl ReborrowExec, t: &Issue) -> DbResult<()> {
    let mut session_ids: Vec<&str> = t
        .executions()
        .filter_map(|e| match e {
            vibevalley_protocol::Execution::Worker { session, .. } => Some(session.as_str()),
            vibevalley_protocol::Execution::Orchestrator { .. } => None,
        })
        .collect();
    if let Some(refining) = &t.refining {
        session_ids.push(refining.session.as_str());
    }
    for sid in session_ids {
        super::session::set_owner_raw(db.as_exec(), sid, "issue", &t.id).await?;
    }
    Ok(())
}

async fn put_issue_checked_impl(mut db: impl ReborrowExec, t: &Issue, expected_revision: i64) -> DbResult<i64> {
    use issue::cols as c;
    ensure_issue_body_notes_impl(&mut db, &[t]).await?;
<<<<<<< HEAD
    super::exec_cas_update(db.as_exec(), "issue", issue::TABLE, c::id, c::revision, &t.id, expected_revision, |s| {
        set_issue_update_fields(s, t)
||||||| parent of 7d330cf60 (Add canonical session owner_type/owner_id spine and O(1) owner queries)
    let exec = db.as_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql("SELECT \"auto_review\", \"revision\" FROM \"issue\" WHERE \"id\" = ")
        .bind(SqlVal::Text(t.id.clone()))
        .sql(" LIMIT 1");
    let Some(row) = q.query_optional(exec).await? else {
        return Err(DbError::RevisionConflict {
            entity: "issue",
            id: t.id.clone(),
            expected: expected_revision,
            actual: None,
        });
    };
    let existing_auto_review: Option<Json<StoredAutoReview>> = row.get_index(0)?;
    let actual_rev: i64 = row.get_index(1)?;
    if actual_rev != expected_revision {
        return Err(DbError::RevisionConflict {
            entity: "issue",
            id: t.id.clone(),
            expected: expected_revision,
            actual: Some(actual_rev),
        });
    }
    let existing_ar = existing_auto_review.map(Json::into_inner);
    super::exec_cas_update(db.as_exec(), "issue", issue::TABLE, c::id, c::revision, &t.id, expected_revision, |s| {
        set_issue_update_fields(s, t, existing_ar)
=======
    let exec = db.as_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql("SELECT \"auto_review\", \"revision\" FROM \"issue\" WHERE \"id\" = ")
        .bind(SqlVal::Text(t.id.clone()))
        .sql(" LIMIT 1");
    let Some(row) = q.query_optional(exec).await? else {
        return Err(DbError::RevisionConflict {
            entity: "issue",
            id: t.id.clone(),
            expected: expected_revision,
            actual: None,
        });
    };
    let existing_auto_review: Option<Json<StoredAutoReview>> = row.get_index(0)?;
    let actual_rev: i64 = row.get_index(1)?;
    if actual_rev != expected_revision {
        return Err(DbError::RevisionConflict {
            entity: "issue",
            id: t.id.clone(),
            expected: expected_revision,
            actual: Some(actual_rev),
        });
    }
    let existing_ar = existing_auto_review.map(Json::into_inner);
    let next_rev = super::exec_cas_update(db.as_exec(), "issue", issue::TABLE, c::id, c::revision, &t.id, expected_revision, |s| {
        set_issue_update_fields(s, t, existing_ar)
>>>>>>> 7d330cf60 (Add canonical session owner_type/owner_id spine and O(1) owner queries)
    })
    .await?;
    sync_issue_session_owners_impl(&mut db, t).await?;
    Ok(next_rev)
}

async fn put_issue_impl(mut db: impl ReborrowExec, t: &Issue) -> DbResult<()> {
    use issue::cols as c;
    ensure_issue_body_notes_impl(&mut db, &[t]).await?;
    table(issue::TABLE)
        .upsert(&[c::id.name()], |s| set_issue_insert_fields(s, t), issue_upsert_spec)
        .exec(db.as_exec())
        .await?;
    sync_issue_session_owners_impl(&mut db, t).await?;
    Ok(())
}

async fn put_issues_batch_impl(mut db: impl ReborrowExec, issues: &[Issue]) -> DbResult<()> {
    use issue::cols as c;
    if issues.is_empty() {
        return Ok(());
    }
    // Deduplicate by `id` (last-write-wins) so PostgreSQL never sees duplicate conflict keys in one statement.
    let mut index_by_id: HashMap<&str, usize> = HashMap::with_capacity(issues.len());
    let mut deduped: Vec<&Issue> = Vec::with_capacity(issues.len());
    for item in issues {
        if let Some(&idx) = index_by_id.get(item.id.as_str()) {
            deduped[idx] = item;
        } else {
            index_by_id.insert(item.id.as_str(), deduped.len());
            deduped.push(item);
        }
    }
    ensure_issue_body_notes_impl(&mut db, &deduped).await?;

    table(issue::TABLE)
        .insert_all_on_conflict(
            &deduped,
            &[c::id.name()],
            |s, item| set_issue_insert_fields(s, item),
            issue_upsert_spec,
            db.as_exec(),
        )
        .await?;
    Ok(())
}

#[derive(Clone)]
pub struct IssueService {
    db: Arc<Database>,
}

impl IssueService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    crate::service::db_delegate! {
        pub read fn all() -> DbResult<Vec<Issue>> => all_issues_impl;
        pub read fn get(id: &str) -> DbResult<Option<Issue>> => get_issue_impl;
        pub tx fn get_in_tx(id: &str) -> DbResult<Option<Issue>> => get_issue_impl;
        pub tx fn put_in_tx(issue: &Issue) -> DbResult<()> => put_issue_impl;
        pub read fn get_with_revision(id: &str) -> DbResult<Option<(Issue, i64)>> => get_issue_with_revision_impl;
        pub tx fn get_with_revision_in_tx(id: &str) -> DbResult<Option<(Issue, i64)>> => get_issue_with_revision_impl;
        pub tx fn put_checked_in_tx(issue: &Issue, expected_revision: i64) -> DbResult<i64> => put_issue_checked_impl;
    }

    /// Resolves a single issue by `id`, `number`, or `#number` using primary/unique index lookups.
    pub async fn get_by_ref(&self, reference: &str) -> DbResult<Option<Issue>> {
        let trimmed = reference.trim();
        let stripped = trimmed.trim_start_matches('#');
        if stripped.is_empty() {
            return Ok(None);
        }
        let looks_numeric = trimmed.starts_with('#') || stripped.bytes().all(|b| b.is_ascii_digit());
        if looks_numeric && let Ok(number) = stripped.parse::<i64>() {
            if let Some(item) = find_issue_by_number_impl(self.db.read_pool(), number).await? {
                return Ok(Some(item));
            }
            return get_issue_impl(self.db.read_pool(), stripped).await;
        }
        if let Some(found) = get_issue_impl(self.db.read_pool(), stripped).await? {
            return Ok(Some(found));
        }
        if let Ok(number) = stripped.parse::<i64>() {
            return find_issue_by_number_impl(self.db.read_pool(), number).await;
        }
        Ok(None)
    }

    /// Loads all descendant sub-issues of `root_id` via indexed `issue_parent` traversal.
    pub async fn list_descendants(&self, root_id: &str) -> DbResult<Vec<Issue>> {
        let pool = self.db.read_pool();
        let backend = pool.backend();
        let select_from = issue_with_note_select_from();
        let mut out = Vec::new();
        let mut visited: HashSet<String> = HashSet::from([root_id.to_owned()]);
        let mut frontier: Vec<String> = vec![root_id.to_owned()];
        while !frontier.is_empty() {
            let mut next = Vec::new();
            for chunk in frontier.chunks(MAX_SQL_BIND_PARAMS) {
                let vals: Vec<SqlVal> = chunk.iter().cloned().map(SqlVal::Text).collect();
                let mut q = RawQuery::new(backend);
                q.sql(&select_from)
                    .sql(" WHERE i.\"parent\" IN (")
                    .bind_in(&vals)
                    .sql(") ORDER BY i.\"number\" ASC");
                for row in q.query_all(pool).await? {
                    let (item, _) = decode_issue_with_note(&row)?;
                    if visited.insert(item.id.clone()) {
                        next.push(item.id.clone());
                        out.push(item);
                    }
                }
            }
            frontier = next;
        }
        super::link::hydrate_issue_links(pool, &mut out).await?;
        Ok(out)
    }

    /// Loads the active board window: all open issues (`closed_at IS NULL`), the latest
    /// `keep_closed` closed top-level issues and their descendants, plus any explicit `include_ids`
    /// (e.g. issues currently bound to active sessions). Avoids deserializing archived history.
    pub async fn list_board_window(&self, keep_closed: usize, include_ids: &[String]) -> DbResult<Vec<Issue>> {
        self.db
            .query_metrics()
            .observe("issue.list_board_window", "SELECT issue (board window)", async {
                list_board_window_impl(self.db.read_pool(), keep_closed, include_ids).await
            })
            .await
    }

    /// Reads active sessions and the board issue window inside one consistent read transaction
    /// so slice projections never observe a torn `(session, issue)` pair across a concurrent commit.
    pub async fn board_projection_snapshot(
        &self,
        sessions: &super::SessionService,
        keep_closed: usize,
    ) -> DbResult<(Vec<vibevalley_protocol::Session>, Vec<Issue>)> {
        let tx = crate::db::begin_read_tx(self.db.read_pool()).await?;
        let result = async {
            let raw_sessions = sessions.all_in_tx(&tx).await?;
            let raw_issues = self
                .db
                .query_metrics()
                .observe("issue.list_board_window", "SELECT issue (board window)", async {
                    let mut guard = tx.lock().await;
                    list_board_window_impl(&mut *guard, keep_closed, &[]).await
                })
                .await?;
            Ok::<_, DbError>((raw_sessions, raw_issues))
        }
        .await;
        let _ = crate::db::rollback_tx(tx).await;
        result
    }

    pub async fn resolve_id_or_number(&self, raw_ref: &str) -> DbResult<Option<String>> {
        use issue::cols as c;
        let trimmed = raw_ref.trim();
        if trimmed.is_empty() {
            return Ok(None);
        }
        let num_str = trimmed.trim_start_matches('#');
        let query = if let Ok(num) = num_str.parse::<i64>() {
            table(issue::TABLE).where_any(|q| q.where_eq(c::id, trimmed).where_eq(c::number, num))
        } else {
            table(issue::TABLE).where_eq(c::id, trimmed)
        };
        Ok(query.value(c::id, self.db.read_pool()).await?)
    }

    async fn find_by_body_note_id_impl<'a>(db: impl IntoExec<'a>, note_id: &str) -> DbResult<Option<Issue>> {
        let exec = db.into_exec();
        let mut q = RawQuery::new(exec.backend());
        q.sql(&issue_with_note_select_from())
            .sql(" WHERE i.\"body_note_id\" = ")
            .bind(SqlVal::Text(note_id.to_owned()))
            .sql(" LIMIT 1");
        q.query_optional(exec)
            .await?
            .as_ref()
            .map(|row| decode_issue_with_note(row).map(|(item, _)| item))
            .transpose()
    }

    pub async fn find_by_body_note_id_in_tx(&self, tx: &Tx, note_id: &str) -> DbResult<Option<Issue>> {
        let mut guard = tx.lock().await;
        Self::find_by_body_note_id_impl(&mut *guard, note_id).await
    }

    /// The issue whose acceptance table is `note_id`.
    pub async fn find_by_acceptance_note_id(&self, note_id: &str) -> DbResult<Option<Issue>> {
        let pool = self.db.read_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql(&issue_with_note_select_from())
            .sql(" WHERE i.\"acceptance_note_id\" = ")
            .bind(SqlVal::Text(note_id.to_owned()))
            .sql(" LIMIT 1");
        q.query_optional(pool)
            .await?
            .as_ref()
            .map(|row| decode_issue_with_note(row).map(|(item, _)| item))
            .transpose()
    }

    /// Records the tally of the acceptance table `note_id` on the issue that owns it; false when no issue does.
    pub async fn set_acceptance_progress_in_tx(&self, tx: &Tx, note_id: &str, progress: &AcceptanceProgress) -> DbResult<bool> {
        use issue::cols as c;
        let mut guard = tx.lock().await;
        let affected = table(issue::TABLE)
            .where_eq(c::acceptance_note_id, Some(note_id))
            .update(|s| s.set(c::acceptance, Some(Json(*progress))))
            .exec(&mut *guard)
            .await?;
        Ok(affected > 0)
    }

    pub async fn count_referencing_body_note(&self, note_id: &str) -> DbResult<u64> {
        let count = table(issue::TABLE)
            .where_eq(issue::cols::body_note_id, note_id)
            .count(self.db.read_pool())
            .await?;
        Ok(u64::try_from(count).unwrap_or(0))
    }

    #[cfg(any(test, feature = "fake"))]
    pub async fn put(&self, issue: &Issue) -> DbResult<()> {
        put_issue_impl(self.db.write_pool(), issue).await
    }

    /// Updates an existing issue only if its stored `revision == expected_revision`,
    /// bumping `revision` by 1 and returning the new revision (or [`DbError::RevisionConflict`]).
    pub async fn put_checked(&self, issue: &Issue, expected_revision: i64) -> DbResult<i64> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                put_issue_checked_impl(&mut *guard, issue, expected_revision).await
            })
            .await
    }

    pub async fn put_batch(&self, issues: &[Issue]) -> DbResult<()> {
        if issues.is_empty() {
            return Ok(());
        }
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                put_issues_batch_impl(&mut *guard, issues).await
            })
            .await
    }

    pub async fn remove(&self, id: &str) -> DbResult<()> {
        super::delete_by_id(self.db.write_pool(), issue::TABLE, issue::cols::id, id).await
    }

    pub async fn get_auto_review(&self, issue_id: &str) -> DbResult<Option<IssueAutoReviewState>> {
        use issue::cols as c;
        let found: Option<Option<Json<IssueAutoReviewState>>> =
            table(issue::TABLE).where_eq(c::id, issue_id).value(c::auto_review, self.db.read_pool()).await?;
        Ok(found.flatten().map(Json::into_inner))
    }

    pub async fn set_auto_review(&self, issue_id: &str, state: Option<&IssueAutoReviewState>) -> DbResult<()> {
        use issue::cols as c;
        super::update_col_by_id(self.db.write_pool(), issue::TABLE, c::id, issue_id, c::auto_review, state.cloned().map(Json)).await
    }
}

async fn list_board_window_impl(mut db: impl ReborrowExec, keep_closed: usize, include_ids: &[String]) -> DbResult<Vec<Issue>> {
    let select_from = issue_with_note_select_from();
    let mut by_id: HashMap<String, Issue> = HashMap::new();

    // 1. All non-closed issues.
    {
        let exec = db.as_exec();
        let mut q = RawQuery::new(exec.backend());
        q.sql(&select_from).sql(" WHERE i.\"closed_at\" IS NULL ORDER BY i.\"number\" ASC");
        for row in q.query_all(exec).await? {
            let (item, _) = decode_issue_with_note(&row)?;
            by_id.insert(item.id.clone(), item);
        }
    }

    // 2. Latest `keep_closed` closed top-level issues.
    if keep_closed > 0 {
        let exec = db.as_exec();
        let mut q = RawQuery::new(exec.backend());
        q.sql(&select_from).sql(&format!(
            " WHERE i.\"parent\" IS NULL AND i.\"closed_at\" IS NOT NULL ORDER BY i.\"closed_at\" DESC, i.\"number\" DESC LIMIT {keep_closed}"
        ));
        for row in q.query_all(exec).await? {
            let (item, _) = decode_issue_with_note(&row)?;
            by_id.insert(item.id.clone(), item);
        }
    }

    // 3. Closed descendants of retained issues.
    let mut frontier: Vec<String> = by_id.keys().cloned().collect();
    let mut expanded: HashSet<String> = frontier.iter().cloned().collect();
    while !frontier.is_empty() {
        let mut next = Vec::new();
        for chunk in frontier.chunks(MAX_SQL_BIND_PARAMS) {
            let exec = db.as_exec();
            let vals: Vec<SqlVal> = chunk.iter().cloned().map(SqlVal::Text).collect();
            let mut q = RawQuery::new(exec.backend());
            q.sql(&select_from)
                .sql(" WHERE i.\"parent\" IN (")
                .bind_in(&vals)
                .sql(") AND i.\"closed_at\" IS NOT NULL");
            for row in q.query_all(exec).await? {
                let (item, _) = decode_issue_with_note(&row)?;
                if expanded.insert(item.id.clone()) {
                    next.push(item.id.clone());
                }
                by_id.entry(item.id.clone()).or_insert(item);
            }
        }
        frontier = next;
    }

    // 4. Any explicitly requested IDs (e.g. issues bound to active sessions).
    let missing_ids: Vec<String> = include_ids.iter().filter(|id| !by_id.contains_key(id.as_str())).cloned().collect();
    for chunk in missing_ids.chunks(MAX_SQL_BIND_PARAMS) {
        let exec = db.as_exec();
        let vals: Vec<SqlVal> = chunk.iter().cloned().map(SqlVal::Text).collect();
        let mut q = RawQuery::new(exec.backend());
        q.sql(&select_from).sql(" WHERE i.\"id\" IN (").bind_in(&vals).sql(")");
        for row in q.query_all(exec).await? {
            let (item, _) = decode_issue_with_note(&row)?;
            by_id.insert(item.id.clone(), item);
        }
    }

    let mut out: Vec<Issue> = by_id.into_values().collect();
    out.sort_by_key(|i| i.number);
    super::link::hydrate_issue_links(db, &mut out).await?;
    Ok(out)
}

impl IssueService {
    /// Lists standalone comments for `issue_id` ordered oldest-first by `(created_at, id)`.
    /// When `before` is provided, returns comments strictly older than `before`; when `limit`
    /// is provided, returns the most recent `limit` matching comments in ascending order.
    pub async fn list_comments(&self, issue_id: &str, limit: Option<u64>, before: Option<i64>) -> DbResult<Vec<IssueComment>> {
        use issue_comment::cols as c;
        let query = table(issue_comment::TABLE)
            .where_eq(c::issue_id, issue_id)
            .when_some(before, |q, ts| q.where_lt(c::created_at, ts));
        let rows = if let Some(limit) = limit {
            let mut desc = query
                .order_desc(c::created_at)
                .order_desc(c::id)
                .limit(usize::try_from(limit).unwrap_or(usize::MAX))
                .get(self.db.read_pool())
                .await?;
            desc.reverse();
            desc
        } else {
            query.order_asc(c::created_at).order_asc(c::id).get(self.db.read_pool()).await?
        };
        Ok(rows.into_iter().map(read_issue_comment).collect())
    }

    /// Loads one standalone comment belonging to `issue_id`.
    pub async fn get_comment(&self, issue_id: &str, comment_id: &str) -> DbResult<Option<IssueComment>> {
        use issue_comment::cols as c;
        Ok(table(issue_comment::TABLE)
            .where_eq(c::id, comment_id)
            .where_eq(c::issue_id, issue_id)
            .first(self.db.read_pool())
            .await?
            .map(read_issue_comment))
    }

    /// Persists a standalone comment on `input.issue_id`, deduplicating on `(issue_id, send_key)`.
    /// Returns `(comment, true)` when inserted or `(existing, false)` on idempotent replay.
    pub async fn create_comment(&self, input: NewIssueComment) -> DbResult<(IssueComment, bool)> {
        let send_key = input.send_key.as_deref().map(str::trim).filter(|k| !k.is_empty()).map(str::to_owned);
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                use issue_comment::cols as c;
                let mut guard = tx.conn().lock().await;
                if let Some(ref key) = send_key
                    && let Some(existing) = table(issue_comment::TABLE)
                        .where_eq(c::issue_id, input.issue_id.as_str())
                        .where_eq(c::send_key, Some(key.as_str()))
                        .first(&mut *guard)
                        .await?
                {
                    return Ok((read_issue_comment(existing), false));
                }
                let model = issue_comment::Row {
                    id: input.id,
                    issue_id: input.issue_id,
                    author: Json(input.author),
                    body: input.body,
                    attachments: Json(input.attachments),
                    send_key,
                    created_at: input.created_at,
                    updated_at: None,
                };
                table(issue_comment::TABLE)
                    .insert(|s| {
                        s.set(c::id, model.id.as_str())
                            .set(c::issue_id, model.issue_id.as_str())
                            .set(c::author, model.author.clone())
                            .set(c::body, model.body.as_str())
                            .set(c::attachments, model.attachments.clone())
                            .set(c::send_key, model.send_key.as_deref())
                            .set(c::created_at, model.created_at)
                            .set(c::updated_at, model.updated_at)
                    })
                    .exec(&mut *guard)
                    .await?;
                Ok((read_issue_comment(model), true))
            })
            .await
    }

    /// Deletes one standalone comment owned by `issue_id`. Returns `true` if a row was removed.
    pub async fn delete_comment(&self, issue_id: &str, comment_id: &str) -> DbResult<bool> {
        use issue_comment::cols as c;
        let affected = table(issue_comment::TABLE)
            .where_eq(c::id, comment_id)
            .where_eq(c::issue_id, issue_id)
            .delete(self.db.write_pool())
            .await?;
        Ok(affected > 0)
    }

    /// Deletes every standalone comment attached to `issue_id` (parent cascade cleanup).
    pub async fn delete_comments_for_issue(&self, issue_id: &str) -> DbResult<u64> {
        Ok(table(issue_comment::TABLE)
            .where_eq(issue_comment::cols::issue_id, issue_id)
            .delete(self.db.write_pool())
            .await?)
    }

    /// Counts standalone comments attached to `issue_id`.
    pub async fn count_comments(&self, issue_id: &str) -> DbResult<u64> {
        let count = table(issue_comment::TABLE)
            .where_eq(issue_comment::cols::issue_id, issue_id)
            .count(self.db.read_pool())
            .await?;
        Ok(u64::try_from(count).unwrap_or(0))
    }

    /// Lists persisted property/status activity records for `issue_id` ordered oldest-first by `(created_at, id)`.
    pub async fn list_activities(&self, issue_id: &str) -> DbResult<Vec<IssueActivityRecord>> {
        use issue_activity::cols as c;
        let rows = table(issue_activity::TABLE)
            .where_eq(c::issue_id, issue_id)
            .order_asc(c::created_at)
            .order_asc(c::id)
            .get(self.db.read_pool())
            .await?;
        Ok(rows
            .into_iter()
            .map(|r| IssueActivityRecord {
                id: r.id,
                issue_id: r.issue_id,
                actor: r.actor.0,
                payload: r.payload.0,
                created_at: r.created_at,
            })
            .collect())
    }

    /// Persists a batch of structured activity records in one write transaction.
    pub async fn append_activities(&self, records: &[IssueActivityRecord]) -> DbResult<()> {
        if records.is_empty() {
            return Ok(());
        }
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                use issue_activity::cols as c;
                let mut guard = tx.conn().lock().await;
                for record in records {
                    let kind = record.payload.milestone_kind().as_str();
                    table(issue_activity::TABLE)
                        .insert(|s| {
                            s.set(c::id, record.id.as_str())
                                .set(c::issue_id, record.issue_id.as_str())
                                .set(c::kind, kind)
                                .set(c::actor, Json(record.actor.clone()))
                                .set(c::payload, Json(record.payload.clone()))
                                .set(c::created_at, record.created_at)
                        })
                        .exec(&mut *guard)
                        .await?;
                }
                Ok(())
            })
            .await
    }

    /// Deletes every persisted activity record attached to `issue_id` (parent cascade cleanup).
    pub async fn delete_activities_for_issue(&self, issue_id: &str) -> DbResult<u64> {
        Ok(table(issue_activity::TABLE)
            .where_eq(issue_activity::cols::issue_id, issue_id)
            .delete(self.db.write_pool())
            .await?)
    }
}

impl super::Service {
    /// Resolves the [`Issue`] owned by a worker, drafting, or readonly helper session:
    /// 1. O(1) PK lookup on `session.(owner_type, owner_id)` (canonical spine)
    /// 2. O(1) indexed `HelperSession` entity link
    /// 3. Fallback narrow SQL prefilter for unbackfilled fixture rows.
    pub async fn issue_for_session(&self, session_id: &str) -> DbResult<Option<Issue>> {
        if let Some((owner_type, owner_id)) = self.session.owner_of(session_id).await?
            && owner_type == "issue"
            && let Some(issue) = self.issue.get(&owner_id).await?
        {
            return Ok(Some(issue));
        }
        if let Some(issue_id) = self
            .link
            .find_primary_source(EntityKind::Session, session_id, RelationKind::HelperSession)
            .await?
        {
            return self.issue.get(&issue_id).await;
        }
        let escaped = super::escape_like(session_id);
        let pattern = format!("%\"{escaped}\"%");
        let mut q = RawQuery::new(self.database.backend());
        q.sql("SELECT \"id\" FROM \"issue\" WHERE \"assignments\" LIKE ")
            .bind(SqlVal::Text(pattern.clone()))
            .sql(" ESCAPE '\\' OR \"auto_review\" LIKE ")
            .bind(SqlVal::Text(pattern))
            .sql(" ESCAPE '\\'");
        let rows = q.query_all(self.database.read_pool()).await?;
        for row in rows {
            let candidate_id: String = row.get_index(0)?;
            if let Some(candidate) = self.issue.get(&candidate_id).await?
                && (candidate.executions().any(|exec| exec.session() == session_id) || candidate.refining.as_ref().is_some_and(|r| r.session == session_id))
            {
                return Ok(Some(candidate));
            }
        }
        Ok(None)
    }

    /// Loads only the sessions needed to derive a single issue (and its descendants):
    /// targeted batched PK lookup for `session_ids` plus any refining or readonly helper sessions attached to `issue_ids`.
    pub async fn sessions_for_issues(&self, session_ids: &[String], issue_ids: &[String]) -> DbResult<Vec<vibevalley_protocol::Session>> {
        use issue::cols as c;
        let mut needed: HashSet<String> = session_ids.iter().cloned().collect();
        if !issue_ids.is_empty() {
            let rows: Vec<Option<Json<IssueRefining>>> = super::query_chunked(issue_ids, |chunk| async move {
                Ok(table(issue::TABLE)
                    .where_in(c::id, chunk)
                    .where_not_null(c::refining)
                    .pluck(c::refining, self.database.read_pool())
                    .await?)
            })
            .await?;
            for refining in rows.into_iter().flatten() {
                needed.insert(refining.into_inner().session);
            }
            needed.extend(self.link.helper_session_ids_for_issues(issue_ids).await?);
        }
        let needed_vec: Vec<String> = needed.into_iter().collect();
        self.session.get_many(&needed_vec).await
    }

    /// Builds `(session_id -> issue_id, drafting_session_ids)` on boot so `runtime` stays decoupled from `service.issue`.
    pub async fn session_issue_bootstrap(&self) -> DbResult<(HashMap<String, String>, HashSet<String>)> {
        let (all_issues, helper_links) = tokio::try_join!(self.issue.all(), self.link.list_links_by_kind(RelationKind::HelperSession))?;
        let mut session_to_issue = HashMap::new();
        let mut drafting_sessions = HashSet::new();
        for (_, issue_id, sid) in helper_links {
            session_to_issue.insert(sid, issue_id);
        }
        for issue in all_issues {
            if let Some(refining) = &issue.refining {
                drafting_sessions.insert(refining.session.clone());
                session_to_issue.insert(refining.session.clone(), issue.id.clone());
            }
            for exec in issue.executions() {
                session_to_issue.insert(exec.session().to_owned(), issue.id.clone());
            }
        }
        Ok((session_to_issue, drafting_sessions))
    }

    /// Seeds issue and session fixtures directly into persistence for integration tests.
    #[cfg(any(test, feature = "fake"))]
    pub async fn seed_for_test(&self, issues: &[Issue], sessions: &[(&vibevalley_protocol::Session, bool)]) -> DbResult<()> {
        if !issues.is_empty() {
            self.issue.put_batch(issues).await?;
            v_db::tx(self)
                .execute(async |tx| {
                    for iss in issues {
                        if !iss.relations.is_empty() {
                            super::link::replace_issue_relations_conn(tx.conn(), &iss.id, &iss.relations, "user:self", iss.created_at).await?;
                        }
                        if iss.repo.is_some() {
                            super::link::sync_primary_project_conn(
                                tx.conn(),
                                &vibevalley_protocol::EntityRef::Issue { id: iss.id.clone() },
                                iss.repo.as_deref(),
                                "user:self",
                                iss.created_at,
                            )
                            .await?;
                        }
                    }
                    Ok::<_, DbError>(())
                })
                .await?;
        }
        for (session, departed) in sessions {
            self.session.put(session, *departed).await?;
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::service::Service;

    #[tokio::test]
    async fn issue_comment_crud_idempotency_pagination_and_cascade() {
        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();
        svc.issue.put(&Issue::new("i1", 1, "Issue 1", 10)).await.unwrap();
        svc.issue.put(&Issue::new("i2", 2, "Issue 2", 20)).await.unwrap();

        let (c1, inserted1) = svc
            .issue
            .create_comment(NewIssueComment {
                id: "ic_1".into(),
                issue_id: "i1".into(),
                author: ActorRef::self_user(),
                body: "first comment".into(),
                attachments: vec![],
                send_key: Some("k1".into()),
                created_at: 100,
            })
            .await
            .unwrap();
        assert!(inserted1);
        assert_eq!(c1.id, "ic_1");
        assert_eq!(c1.body, "first comment");

        // Duplicate (issue_id, send_key) is idempotent and returns the existing comment.
        let (dup, inserted_dup) = svc
            .issue
            .create_comment(NewIssueComment {
                id: "ic_dup".into(),
                issue_id: "i1".into(),
                author: ActorRef::self_user(),
                body: "ignored duplicate".into(),
                attachments: vec![],
                send_key: Some("k1".into()),
                created_at: 150,
            })
            .await
            .unwrap();
        assert!(!inserted_dup);
        assert_eq!(dup.id, "ic_1");
        assert_eq!(dup.body, "first comment");

        // Same send_key on a different issue is allowed; null send_key allows multiple rows.
        let (_, inserted2) = svc
            .issue
            .create_comment(NewIssueComment {
                id: "ic_2".into(),
                issue_id: "i1".into(),
                author: ActorRef::Agent { id: "coder".into() },
                body: "second comment".into(),
                attachments: vec![Attachment {
                    id: "att_1".into(),
                    name: "log.txt".into(),
                    r#type: "text/plain".into(),
                    size: 12,
                    width: None,
                    height: None,
                }],
                send_key: None,
                created_at: 200,
            })
            .await
            .unwrap();
        assert!(inserted2);

        let (_, inserted3) = svc
            .issue
            .create_comment(NewIssueComment {
                id: "ic_3".into(),
                issue_id: "i1".into(),
                author: ActorRef::self_user(),
                body: "third comment".into(),
                attachments: vec![],
                send_key: None,
                created_at: 300,
            })
            .await
            .unwrap();
        assert!(inserted3);

        let (_, other_inserted) = svc
            .issue
            .create_comment(NewIssueComment {
                id: "ic_other".into(),
                issue_id: "i2".into(),
                author: ActorRef::self_user(),
                body: "other issue".into(),
                attachments: vec![],
                send_key: Some("k1".into()),
                created_at: 250,
            })
            .await
            .unwrap();
        assert!(other_inserted);

        assert_eq!(svc.issue.count_comments("i1").await.unwrap(), 3);
        let all = svc.issue.list_comments("i1", None, None).await.unwrap();
        let ids: Vec<&str> = all.iter().map(|c| c.id.as_str()).collect();
        assert_eq!(ids, vec!["ic_1", "ic_2", "ic_3"]);
        assert_eq!(all[1].attachments.len(), 1);
        assert_eq!(all[1].attachments[0].id, "att_1");

        // Limit returns latest N oldest-first; before filters strictly older timestamps.
        let latest_two = svc.issue.list_comments("i1", Some(2), None).await.unwrap();
        assert_eq!(latest_two.iter().map(|c| c.id.as_str()).collect::<Vec<_>>(), vec!["ic_2", "ic_3"]);
        let before_300 = svc.issue.list_comments("i1", Some(1), Some(300)).await.unwrap();
        assert_eq!(before_300.iter().map(|c| c.id.as_str()).collect::<Vec<_>>(), vec!["ic_2"]);

        // Scoped delete refuses mismatched issue_id and removes matching row.
        assert!(!svc.issue.delete_comment("i2", "ic_2").await.unwrap());
        assert!(svc.issue.delete_comment("i1", "ic_2").await.unwrap());
        assert!(!svc.issue.delete_comment("i1", "ic_2").await.unwrap());
        assert_eq!(svc.issue.count_comments("i1").await.unwrap(), 2);

        // Cascade delete clears only target issue's comments.
        assert_eq!(svc.issue.delete_comments_for_issue("i1").await.unwrap(), 2);
        assert_eq!(svc.issue.count_comments("i1").await.unwrap(), 0);
        assert_eq!(svc.issue.count_comments("i2").await.unwrap(), 1);

        svc.close().await;
    }

    #[tokio::test]
    async fn issue_activity_append_list_and_cascade() {
        use vibevalley_protocol::{IssueActivityPayload, IssueStatus, Priority};

        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();
        svc.issue.put(&Issue::new("i1", 1, "Issue 1", 10)).await.unwrap();
        svc.issue.put(&Issue::new("i2", 2, "Issue 2", 20)).await.unwrap();

        let records = vec![
            IssueActivityRecord {
                id: "act_2".into(),
                issue_id: "i1".into(),
                actor: ActorRef::self_user(),
                payload: IssueActivityPayload::PriorityChanged {
                    from: Priority::Medium,
                    to: Priority::High,
                },
                created_at: 200,
            },
            IssueActivityRecord {
                id: "act_1".into(),
                issue_id: "i1".into(),
                actor: ActorRef::self_user(),
                payload: IssueActivityPayload::StatusChanged {
                    from: IssueStatus::Backlog,
                    to: IssueStatus::Todo,
                },
                created_at: 100,
            },
            IssueActivityRecord {
                id: "act_other".into(),
                issue_id: "i2".into(),
                actor: ActorRef::self_user(),
                payload: IssueActivityPayload::DueAtChanged { from: None, to: Some(5000) },
                created_at: 150,
            },
        ];
        svc.issue.append_activities(&records).await.unwrap();

        let listed = svc.issue.list_activities("i1").await.unwrap();
        assert_eq!(listed.len(), 2);
        assert_eq!(listed[0].id, "act_1");
        assert_eq!(listed[1].id, "act_2");
        assert_eq!(
            listed[0].payload,
            IssueActivityPayload::StatusChanged {
                from: IssueStatus::Backlog,
                to: IssueStatus::Todo,
            }
        );

        assert_eq!(svc.issue.delete_activities_for_issue("i1").await.unwrap(), 2);
        assert!(svc.issue.list_activities("i1").await.unwrap().is_empty());
        assert_eq!(svc.issue.list_activities("i2").await.unwrap().len(), 1);

        svc.close().await;
    }

    #[tokio::test]
    async fn session_owner_spine_syncs_workspace_issue_refining_and_helper_sessions() {
        use vibevalley_protocol::{
            AgentRole, Assignment, EntityRef, Execution, ExecutionPolicy, IssueRefining, LinkOrigin, Phase, PhaseResting, RelationKind, Session,
            SessionController,
        };

        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();

        let make = |id: &str, controller: SessionController, role: Option<AgentRole>, hired_at: i64| Session {
            id: id.to_owned(),
            controller,
            role,
            name: format!("Agent {id}"),
            profile: None,
            runtime: "claude".to_owned(),
            brief: String::new(),
            cwd: None,
            policy: ExecutionPolicy::SandboxDir,
            bindings: Vec::new(),
            hired_at,
            runs: 0,
            last_run: None,
            spent: None,
            subagents: None,
            tool_connections: None,
            telemetry: None,
            machine: None,
            phase: Phase::Resting(PhaseResting {}),
        };

        // 1. Default owner derivation on put: Orchestrator / Workspace / IssueBoard.
        let s_orch = make("s-orch", SessionController::Daemon, Some(AgentRole::Orchestrator), 100);
        let s_ws = make("s-ws", SessionController::User, Some(AgentRole::Worker), 200);
        let s_worker = make("s-worker", SessionController::IssueBoard, Some(AgentRole::Worker), 300);
        let s_refine = make("s-refine", SessionController::IssueBoard, Some(AgentRole::Worker), 400);
        let s_helper = make("s-helper", SessionController::IssueBoard, Some(AgentRole::Worker), 500);
        for s in [&s_orch, &s_ws, &s_worker, &s_refine, &s_helper] {
            svc.session.put(s, false).await.unwrap();
        }
        assert_eq!(svc.session.owner_of("s-orch").await.unwrap(), Some(("orchestrator".into(), "s-orch".into())));
        assert_eq!(svc.session.owner_of("s-ws").await.unwrap(), Some(("workspace".into(), "s-ws".into())));
        assert_eq!(svc.session.owner_of("s-worker").await.unwrap(), None);

        // 2. Saving an issue with worker + orchestrator execution + refining syncs worker/refining
        //    to owner_type = 'issue' while preserving the global orchestrator's ownership.
        let mut issue = Issue::new("iss-owner-1", 1, "Owner spine test", 1_000);
        issue.assignments.push(Assignment {
            id: "asg-1".into(),
            issue: "iss-owner-1".into(),
            agent: "coder".into(),
            assigned_at: 1_000,
            ended_at: None,
            executions: vec![
                Execution::Worker {
                    session: "s-worker".into(),
                    started_at: 1_000,
                },
                Execution::Orchestrator {
                    session: "s-orch".into(),
                    started_at: 1_001,
                },
            ],
        });
        issue.refining = Some(IssueRefining {
            session: "s-refine".into(),
            name: "Refiner".into(),
        });
        svc.issue.put(&issue).await.unwrap();

        assert_eq!(svc.session.owner_of("s-orch").await.unwrap(), Some(("orchestrator".into(), "s-orch".into())));
        assert_eq!(svc.session.owner_of("s-worker").await.unwrap(), Some(("issue".into(), "iss-owner-1".into())));
        assert_eq!(svc.session.owner_of("s-refine").await.unwrap(), Some(("issue".into(), "iss-owner-1".into())));

        // 3. Linking a HelperSession also syncs owner_type = 'issue'.
        let helper_link = vibevalley_core::CanonicalLink::from_wire(
            EntityRef::Issue { id: "iss-owner-1".into() },
            RelationKind::HelperSession,
            EntityRef::Session { id: "s-helper".into() },
            LinkOrigin::Explicit,
            None,
            "user",
            1_000,
        )
        .unwrap();
        svc.link.upsert(&helper_link).await.unwrap();
        assert_eq!(svc.session.owner_of("s-helper").await.unwrap(), Some(("issue".into(), "iss-owner-1".into())));

        // 4. Re-upserting an owned session preserves its issue ownership.
        svc.session.put(&s_worker, false).await.unwrap();
        assert_eq!(svc.session.owner_of("s-worker").await.unwrap(), Some(("issue".into(), "iss-owner-1".into())));

        // 5. O(1) issue_for_session, indexed list_by_owner, and batched get_many.
        for sid in ["s-worker", "s-refine", "s-helper"] {
            let found = svc.issue_for_session(sid).await.unwrap().expect("issue_for_session");
            assert_eq!(found.id, "iss-owner-1");
        }
        assert!(svc.issue_for_session("s-ws").await.unwrap().is_none());

        let owned = svc.session.list_by_owner("issue", "iss-owner-1").await.unwrap();
        let owned_ids: Vec<&str> = owned.iter().map(|s| s.id.as_str()).collect();
        assert_eq!(owned_ids, vec!["s-helper", "s-refine", "s-worker"]);

        let batch = svc.session.get_many(&["s-worker".into(), "s-ws".into(), "missing".into()]).await.unwrap();
        assert_eq!(batch.len(), 2);

        svc.close().await;
    }
}
