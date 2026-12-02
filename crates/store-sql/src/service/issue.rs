//! Dual-backend persistence for board issues (`issue`) and tracked pull requests (`pull`).
//!
//! Derived issue status and stage are rebuilt from issues and sessions, never persisted.

use std::collections::{HashMap, HashSet};
use std::sync::Arc;

use sea_orm::sea_query::{Alias, Condition, Expr, Func, OnConflict};
use sea_orm::{
    ActiveModelTrait, ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, PaginatorTrait, QueryFilter, QueryOrder, QuerySelect, Update,
};
use vibevalley_note::doc::{DOC_SCHEMA_VERSION, DocDocument, markdown_to_blocks, serialize_doc_document};
use vibevalley_note::{extract_note_preview, summary_from_note_preview};
use vibevalley_protocol::{
    AcceptanceProgress, ActorRef, Attachment, DeliveryEvidence, EntityKind, Issue, IssueComment, IssueRefining, JsNumber, NotePreview, NoteType,
    PublishPlatform, PullRequest, PullRequestState, RelationKind,
};

use super::{batch_chunk_rows, with_write_tx};
use crate::db::column::DbJson;
use crate::db::entity::issue::{StoredAutoReview, StoredDeliveryEvidence};
pub use crate::db::entity::pull::KnownPullEvent;
use crate::db::entity::{issue, issue_comment, note, pull};
use crate::db::enums::{DbNoteType, DbPullRequestState};
use crate::db::{Database, DbError, DbResult, Tx};

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PullRecord {
    pub id: String,
    pub platform: PublishPlatform,
    pub repo: String,
    pub number: i64,
    pub url: String,
    pub branch: String,
    pub base: String,
    pub state: PullRequestState,
    pub issue_id: Option<String>,
    pub check_fingerprint: String,
    pub check_revision: i64,
    pub created_at: i64,
    pub updated_at: i64,
}

#[derive(Debug, Clone)]
pub struct UpsertPullInput {
    pub platform: PublishPlatform,
    pub repo: String,
    pub number: i64,
    pub url: String,
    pub branch: String,
    pub base: String,
    pub state: PullRequestState,
    pub issue_id: Option<String>,
    pub at: i64,
}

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

fn read_issue_comment(r: issue_comment::Model) -> IssueComment {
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

fn merge_auto_review_refining(existing: Option<StoredAutoReview>, refining: Option<&IssueRefining>) -> Option<DbJson<StoredAutoReview>> {
    let mut stored = existing.unwrap_or_default();
    stored.refining = refining.cloned();
    if stored.rest.is_empty() && stored.refining.is_none() {
        return None;
    }
    Some(DbJson(stored))
}

fn read_issue(r: issue::Model, note_preview: Option<&NotePreview>) -> Issue {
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
    item.owner = r.owner.map(DbJson::into_inner);
    item.body_note_id = r.body_note_id;
    item.acceptance_note_id = r.acceptance_note_id;
    item.acceptance = r.acceptance.map(DbJson::into_inner);
    item.constraints = r.constraints.map(DbJson::into_inner);
    item.conflict = r.conflict.map(DbJson::into_inner);
    item.last_run = r.last_run.map(DbJson::into_inner);
    item.answer = r.answer.map(DbJson::into_inner);
    item.refining = r.auto_review.and_then(|s| s.into_inner().refining);
    if let Some(stored) = r.delivery_evidence.map(DbJson::into_inner) {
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

fn read_pull(r: pull::Model) -> PullRecord {
    PullRecord {
        id: r.id,
        platform: r.platform.into(),
        repo: r.repo,
        number: r.number,
        url: r.url,
        branch: r.branch,
        base: r.base,
        state: r.state.into(),
        issue_id: r.issue_id,
        check_fingerprint: r.check_fingerprint,
        check_revision: r.check_revision,
        created_at: r.created_at,
        updated_at: r.updated_at,
    }
}

async fn all_issues_impl<C: ConnectionTrait>(db: &C) -> DbResult<Vec<Issue>> {
    let mut items: Vec<Issue> = issue::Entity::find()
        .find_also_related(note::Entity)
        .order_by_asc(issue::Column::Number)
        .all(db)
        .await?
        .into_iter()
        .map(|(r, n)| read_issue(r, n.as_ref().and_then(|m| m.preview_json.as_deref())))
        .collect();
    super::link::hydrate_issue_links(db, &mut items).await?;
    Ok(items)
}

async fn get_issue_with_revision_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<(Issue, i64)>> {
    let found = issue::Entity::find_by_id(id).find_also_related(note::Entity).one(db).await?.map(|(r, n)| {
        let rev = r.revision;
        (read_issue(r, n.as_ref().and_then(|m| m.preview_json.as_deref())), rev)
    });
    let Some((mut item, rev)) = found else {
        return Ok(None);
    };
    super::link::hydrate_issue_links(db, std::slice::from_mut(&mut item)).await?;
    Ok(Some((item, rev)))
}

async fn get_issue_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<Issue>> {
    Ok(get_issue_with_revision_impl(db, id).await?.map(|(item, _)| item))
}

const ISSUE_BATCH_ROWS: usize = batch_chunk_rows(36);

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

async fn ensure_issue_body_notes_impl<C: ConnectionTrait>(db: &C, issues: &[&Issue]) -> DbResult<()> {
    if issues.is_empty() {
        return Ok(());
    }
    let mut unique_refs: HashMap<&str, &Issue> = HashMap::with_capacity(issues.len());
    for item in issues {
        unique_refs.entry(item.body_note_id.as_str()).or_insert(item);
    }
    let note_ids: Vec<String> = unique_refs.keys().map(|s| (*s).to_owned()).collect();
    let existing_rows: Vec<(String, i64)> = super::query_chunked(&note_ids, |chunk| async move {
        Ok(note::Entity::find()
            .select_only()
            .columns([note::Column::Id, note::Column::Seq])
            .filter(note::Column::Id.is_in(chunk))
            .into_tuple()
            .all(db)
            .await?)
    })
    .await?;
    let existing_seq: HashMap<String, i64> = existing_rows.into_iter().collect();

    for (note_id, iss) in unique_refs {
        match existing_seq.get(note_id).copied() {
            None => {
                let preview = preview_for_markdown(&iss.description);
                note::ActiveModel {
                    id: Set(note_id.to_owned()),
                    title: Set(iss.title.clone()),
                    note_type: Set(DbNoteType::Doc),
                    parent_id: Set(None),
                    sort_order: Set(0),
                    in_tree: Set(false),
                    preview_json: Set(Some(DbJson(preview))),
                    by_id: Set("user:self".to_owned()),
                    by_name: Set("User".to_owned()),
                    version: Set(0),
                    seq: Set(0),
                    human_touched_paths: Set(DbJson(Vec::new())),
                    created_at: Set(iss.created_at),
                    updated_at: Set(iss.created_at),
                }
                .insert(db)
                .await?;
            }
            Some(0) => {
                let preview = preview_for_markdown(&iss.description);
                Update::many(note::Entity)
                    .col_expr(note::Column::Title, Expr::value(iss.title.clone()))
                    .col_expr(note::Column::PreviewJson, Expr::value(Some(DbJson(preview))))
                    .filter(note::Column::Id.eq(note_id))
                    .filter(note::Column::Seq.eq(0))
                    .exec(db)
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

fn issue_active_model(t: &Issue, existing_auto_review: Option<StoredAutoReview>) -> issue::ActiveModel {
    let delivery_evidence = stored_delivery_evidence(t).map(DbJson);
    let auto_review = merge_auto_review_refining(existing_auto_review, t.refining.as_ref());
    issue::ActiveModel {
        id: Set(t.id.clone()),
        number: Set(t.number),
        title: Set(t.title.clone()),
        repo: Set(t.repo.clone()),
        machine_id: Set(t.machine_id.clone()),
        priority: Set(t.priority.into()),
        status: Set(t.status.into()),
        rank: Set(t.rank),
        deliver: Set(t.deliver.into()),
        parent: Set(t.parent.clone()),
        created_at: Set(t.created_at),
        queued_at: Set(t.queued_at),
        closed_at: Set(t.closed_at),
        reviewed_at: Set(t.reviewed_at),
        canceled: Set(t.canceled.map(Into::into)),
        delivered: Set(t.delivered.map(Into::into)),
        mandate: Set(DbJson(t.mandate.clone())),
        constraints: Set(t.constraints.clone().map(DbJson)),
        conflict: Set(t.conflict.clone().map(DbJson)),
        last_run: Set(t.last_run.clone().map(DbJson)),
        answer: Set(t.answer.clone().map(DbJson)),
        delivery_evidence: Set(delivery_evidence),
        blocked_by: Set(DbJson(t.blocked_by.clone())),
        findings: Set(DbJson(t.findings.clone())),
        questions: Set(DbJson(t.questions.clone())),
        assignments: Set(DbJson(t.assignments.clone())),
        attachments: Set(DbJson(t.attachments.clone())),
        tags_json: Set(DbJson(t.tags.clone())),
        start_at: Set(t.start_at.map(|v| v.get().round() as i64)),
        due_at: Set(t.due_at.map(|v| v.get().round() as i64)),
        owner: Set(t.owner.clone().map(DbJson)),
        body_note_id: Set(t.body_note_id.clone()),
        auto_review: Set(auto_review),
        acceptance_note_id: Set(t.acceptance_note_id.clone()),
        acceptance: Set(t.acceptance.map(DbJson)),
        revision: Set(1),
    }
}

fn issue_on_conflict() -> OnConflict {
    OnConflict::column(issue::Column::Id)
        .update_columns([
            issue::Column::Number,
            issue::Column::Title,
            issue::Column::Repo,
            issue::Column::MachineId,
            issue::Column::Priority,
            issue::Column::Status,
            issue::Column::Rank,
            issue::Column::Deliver,
            issue::Column::Parent,
            issue::Column::CreatedAt,
            issue::Column::QueuedAt,
            issue::Column::ClosedAt,
            issue::Column::ReviewedAt,
            issue::Column::Canceled,
            issue::Column::Delivered,
            issue::Column::Mandate,
            issue::Column::Constraints,
            issue::Column::Conflict,
            issue::Column::LastRun,
            issue::Column::Answer,
            issue::Column::DeliveryEvidence,
            issue::Column::BlockedBy,
            issue::Column::Findings,
            issue::Column::Questions,
            issue::Column::Assignments,
            issue::Column::Attachments,
            issue::Column::TagsJson,
            issue::Column::StartAt,
            issue::Column::DueAt,
            issue::Column::Owner,
            issue::Column::BodyNoteId,
            issue::Column::AutoReview,
            issue::Column::AcceptanceNoteId,
            issue::Column::Acceptance,
        ])
        .value(issue::Column::Revision, Expr::col((issue::Entity, issue::Column::Revision)).add(1))
        .to_owned()
}

async fn put_issue_checked_impl<C: ConnectionTrait>(db: &C, t: &Issue, expected_revision: i64) -> DbResult<i64> {
    ensure_issue_body_notes_impl(db, &[t]).await?;
    let existing: Option<(Option<DbJson<StoredAutoReview>>, i64)> = issue::Entity::find_by_id(t.id.clone())
        .select_only()
        .columns([issue::Column::AutoReview, issue::Column::Revision])
        .into_tuple()
        .one(db)
        .await?;
    let Some((existing_auto_review, actual_rev)) = existing else {
        return Err(DbError::RevisionConflict {
            entity: "issue",
            id: t.id.clone(),
            expected: expected_revision,
            actual: None,
        });
    };
    if actual_rev != expected_revision {
        return Err(DbError::RevisionConflict {
            entity: "issue",
            id: t.id.clone(),
            expected: expected_revision,
            actual: Some(actual_rev),
        });
    }
    let next_rev = expected_revision.saturating_add(1);
    let mut model = issue_active_model(t, existing_auto_review.map(DbJson::into_inner));
    model.revision = Set(next_rev);
    super::exec_cas_update::<issue::Entity, _>(db, "issue", issue::Column::Id, issue::Column::Revision, &t.id, expected_revision, model).await
}

async fn put_issue_impl<C: ConnectionTrait>(db: &C, t: &Issue) -> DbResult<()> {
    ensure_issue_body_notes_impl(db, &[t]).await?;
    let existing_auto_review: Option<StoredAutoReview> = issue::Entity::find_by_id(t.id.clone())
        .select_only()
        .column(issue::Column::AutoReview)
        .into_tuple::<Option<DbJson<StoredAutoReview>>>()
        .one(db)
        .await?
        .flatten()
        .map(DbJson::into_inner);
    let model = issue_active_model(t, existing_auto_review);
    issue::Entity::insert(model).on_conflict(issue_on_conflict()).exec(db).await?;
    Ok(())
}

async fn put_issues_batch_impl<C: ConnectionTrait>(db: &C, issues: &[Issue]) -> DbResult<()> {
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
    ensure_issue_body_notes_impl(db, &deduped).await?;

    let on_conflict = issue_on_conflict();
    for chunk in deduped.chunks(ISSUE_BATCH_ROWS) {
        let ids: Vec<String> = chunk.iter().map(|item| item.id.clone()).collect();
        let existing_rows: Vec<(String, Option<DbJson<StoredAutoReview>>)> = issue::Entity::find()
            .select_only()
            .columns([issue::Column::Id, issue::Column::AutoReview])
            .filter(issue::Column::Id.is_in(ids))
            .into_tuple()
            .all(db)
            .await?;
        let mut existing_map: HashMap<String, Option<StoredAutoReview>> = existing_rows.into_iter().map(|(id, ar)| (id, ar.map(DbJson::into_inner))).collect();
        let models: Vec<issue::ActiveModel> = chunk
            .iter()
            .map(|item| issue_active_model(item, existing_map.remove(&item.id).flatten()))
            .collect();
        issue::Entity::insert_many(models)
            .on_conflict(on_conflict.clone())
            .exec_without_returning(db)
            .await?;
    }
    Ok(())
}

/// Ranking rule choosing the primary pull request for an issue (Open > newest > highest number).
pub fn prefers_pull_for_issue(candidate: &PullRecord, current: &PullRecord) -> bool {
    let cand_open = candidate.state == PullRequestState::Open;
    let curr_open = current.state == PullRequestState::Open;
    if cand_open != curr_open {
        return cand_open;
    }
    if candidate.updated_at != current.updated_at {
        return candidate.updated_at > current.updated_at;
    }
    candidate.number >= current.number
}

pub fn pull_record_to_summary(row: &PullRecord) -> PullRequest {
    PullRequest {
        url: row.url.clone(),
        number: row.number,
        state: row.state,
    }
}

async fn upsert_pull_impl<C: ConnectionTrait>(db: &C, input: UpsertPullInput) -> DbResult<PullRecord> {
    let clear_events = input.state != PullRequestState::Open;
    let model = pull::ActiveModel {
        id: Set(uuid::Uuid::now_v7().to_string()),
        platform: Set(input.platform.into()),
        repo: Set(input.repo),
        number: Set(input.number),
        url: Set(input.url),
        branch: Set(input.branch),
        base: Set(input.base),
        state: Set(input.state.into()),
        issue_id: Set(input.issue_id),
        check_fingerprint: Set(String::new()),
        check_revision: Set(0),
        known_events: Set(DbJson(Vec::new())),
        created_at: Set(input.at),
        updated_at: Set(input.at),
    };
    let mut on_conflict = OnConflict::columns([pull::Column::Repo, pull::Column::Number]);
    on_conflict
        .update_columns([
            pull::Column::Platform,
            pull::Column::Url,
            pull::Column::Branch,
            pull::Column::Base,
            pull::Column::State,
            pull::Column::UpdatedAt,
        ])
        .value(
            pull::Column::IssueId,
            Expr::expr(Func::coalesce([
                Expr::col((Alias::new("excluded"), pull::Column::IssueId)),
                Expr::col((pull::Entity, pull::Column::IssueId)),
            ])),
        );
    if clear_events {
        on_conflict.value(pull::Column::KnownEvents, Expr::value(DbJson(Vec::<KnownPullEvent>::new())));
    }
    let saved = pull::Entity::insert(model).on_conflict(on_conflict).exec_with_returning(db).await?;
    Ok(read_pull(saved))
}

async fn set_pull_state_impl<C: ConnectionTrait>(db: &C, id: &str, state: PullRequestState, at: i64) -> DbResult<PullRecord> {
    let mut update = Update::many(pull::Entity)
        .col_expr(pull::Column::State, Expr::value(DbPullRequestState::from(state)))
        .col_expr(pull::Column::UpdatedAt, Expr::value(at))
        .filter(pull::Column::Id.eq(id));
    if state != PullRequestState::Open {
        update = update.col_expr(pull::Column::KnownEvents, Expr::value(DbJson(Vec::<KnownPullEvent>::new())));
    }
    let rows = update.exec_with_returning(db).await?;
    let saved = rows.into_iter().next().ok_or_else(|| DbError::not_found(format!("pull {id} not found")))?;
    Ok(read_pull(saved))
}

async fn observe_pull_checks_impl<C: ConnectionTrait>(db: &C, id: &str, fingerprint: &str, revision: i64, at: i64) -> DbResult<PullRecord> {
    let rows = Update::many(pull::Entity)
        .col_expr(pull::Column::CheckFingerprint, Expr::value(fingerprint))
        .col_expr(pull::Column::CheckRevision, Expr::value(revision))
        .col_expr(pull::Column::UpdatedAt, Expr::value(at))
        .filter(pull::Column::Id.eq(id))
        .exec_with_returning(db)
        .await?;
    let saved = rows.into_iter().next().ok_or_else(|| DbError::not_found(format!("pull {id} not found")))?;
    Ok(read_pull(saved))
}

#[derive(Clone)]
pub struct IssueService {
    db: Arc<Database>,
}

impl IssueService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    pub async fn all(&self) -> DbResult<Vec<Issue>> {
        all_issues_impl(self.db.read_conn()).await
    }

    pub async fn get(&self, id: &str) -> DbResult<Option<Issue>> {
        get_issue_impl(self.db.read_conn(), id).await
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
            if let Some((row, note_opt)) = issue::Entity::find()
                .filter(issue::Column::Number.eq(number))
                .find_also_related(note::Entity)
                .one(self.db.read_conn())
                .await?
            {
                let mut item = read_issue(row, note_opt.as_ref().and_then(|n| n.preview_json.as_deref()));
                super::link::hydrate_issue_links(self.db.read_conn(), std::slice::from_mut(&mut item)).await?;
                return Ok(Some(item));
            }
            return get_issue_impl(self.db.read_conn(), stripped).await;
        }
        if let Some(found) = get_issue_impl(self.db.read_conn(), stripped).await? {
            return Ok(Some(found));
        }
        if let Ok(number) = stripped.parse::<i64>()
            && let Some((r, n)) = issue::Entity::find()
                .filter(issue::Column::Number.eq(number))
                .find_also_related(note::Entity)
                .one(self.db.read_conn())
                .await?
        {
            let mut item = read_issue(r, n.as_ref().and_then(|m| m.preview_json.as_deref()));
            super::link::hydrate_issue_links(self.db.read_conn(), std::slice::from_mut(&mut item)).await?;
            return Ok(Some(item));
        }
        Ok(None)
    }

    /// Loads all descendant sub-issues of `root_id` via indexed `issue_parent` traversal.
    pub async fn list_descendants(&self, root_id: &str) -> DbResult<Vec<Issue>> {
        let mut out = Vec::new();
        let mut visited: HashSet<String> = HashSet::from([root_id.to_owned()]);
        let mut frontier: Vec<String> = vec![root_id.to_owned()];
        while !frontier.is_empty() {
            let mut next = Vec::new();
            let rows = super::query_chunked(&frontier, |chunk| async move {
                Ok(issue::Entity::find()
                    .filter(issue::Column::Parent.is_in(chunk))
                    .find_also_related(note::Entity)
                    .order_by_asc(issue::Column::Number)
                    .all(self.db.read_conn())
                    .await?)
            })
            .await?;
            for (row, note_opt) in rows {
                let item = read_issue(row, note_opt.as_ref().and_then(|n| n.preview_json.as_deref()));
                if visited.insert(item.id.clone()) {
                    next.push(item.id.clone());
                    out.push(item);
                }
            }
            frontier = next;
        }
        super::link::hydrate_issue_links(self.db.read_conn(), &mut out).await?;
        Ok(out)
    }

    /// Loads the active board window: all open issues (`closed_at IS NULL`), the latest
    /// `keep_closed` closed top-level issues and their descendants, plus any explicit `include_ids`
    /// (e.g. issues currently bound to active sessions). Avoids deserializing archived history.
    pub async fn list_board_window(&self, keep_closed: usize, include_ids: &[String]) -> DbResult<Vec<Issue>> {
        self.db
            .query_metrics()
            .observe("issue.list_board_window", "SELECT issue (board window)", async {
                list_board_window_impl(self.db.read_conn(), keep_closed, include_ids).await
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
        let tx = crate::db::begin_read_tx(self.db.read_conn()).await?;
        let result = async {
            let raw_sessions = sessions.all_in_tx(&tx).await?;
            let raw_issues = self
                .db
                .query_metrics()
                .observe("issue.list_board_window", "SELECT issue (board window)", async {
                    list_board_window_impl(&tx, keep_closed, &[]).await
                })
                .await?;
            Ok::<_, DbError>((raw_sessions, raw_issues))
        }
        .await;
        let _ = crate::db::rollback_tx(tx).await;
        result
    }

    pub async fn get_in_tx(&self, tx: &Tx, id: &str) -> DbResult<Option<Issue>> {
        get_issue_impl(tx, id).await
    }

    pub async fn resolve_id_or_number(&self, raw_ref: &str) -> DbResult<Option<String>> {
        let trimmed = raw_ref.trim();
        if trimmed.is_empty() {
            return Ok(None);
        }
        let num_str = trimmed.trim_start_matches('#');
        let mut query = issue::Entity::find().select_only().column(issue::Column::Id);
        if let Ok(num) = num_str.parse::<i64>() {
            query = query.filter(Condition::any().add(issue::Column::Id.eq(trimmed)).add(issue::Column::Number.eq(num)));
        } else {
            query = query.filter(issue::Column::Id.eq(trimmed));
        }
        Ok(query.into_tuple::<String>().one(self.db.read_conn()).await?)
    }

    async fn find_by_body_note_id_impl<C: ConnectionTrait>(conn: &C, note_id: &str) -> DbResult<Option<Issue>> {
        Ok(issue::Entity::find()
            .filter(issue::Column::BodyNoteId.eq(note_id))
            .find_also_related(note::Entity)
            .one(conn)
            .await?
            .map(|(r, n)| read_issue(r, n.as_ref().and_then(|m| m.preview_json.as_deref()))))
    }

    pub async fn find_by_body_note_id_in_tx(&self, tx: &Tx, note_id: &str) -> DbResult<Option<Issue>> {
        Self::find_by_body_note_id_impl(tx, note_id).await
    }

    /// The issue whose acceptance table is `note_id`.
    pub async fn find_by_acceptance_note_id(&self, note_id: &str) -> DbResult<Option<Issue>> {
        Ok(issue::Entity::find()
            .filter(issue::Column::AcceptanceNoteId.eq(note_id))
            .find_also_related(note::Entity)
            .one(self.db.read_conn())
            .await?
            .map(|(r, n)| read_issue(r, n.as_ref().and_then(|m| m.preview_json.as_deref()))))
    }

    /// Records the tally of the acceptance table `note_id` on the issue that owns it; false when no issue does.
    pub async fn set_acceptance_progress_in_tx(&self, tx: &Tx, note_id: &str, progress: &AcceptanceProgress) -> DbResult<bool> {
        let res = issue::Entity::update_many()
            .col_expr(issue::Column::Acceptance, Expr::value(DbJson(*progress)))
            .filter(issue::Column::AcceptanceNoteId.eq(note_id))
            .exec(tx)
            .await?;
        Ok(res.rows_affected > 0)
    }

    pub async fn count_referencing_body_note(&self, note_id: &str) -> DbResult<u64> {
        Ok(issue::Entity::find()
            .filter(issue::Column::BodyNoteId.eq(note_id))
            .count(self.db.read_conn())
            .await?)
    }

    #[cfg(any(test, feature = "fake"))]
    pub async fn put(&self, issue: &Issue) -> DbResult<()> {
        put_issue_impl(self.db.write_conn(), issue).await
    }

    pub async fn put_in_tx(&self, tx: &Tx, issue: &Issue) -> DbResult<()> {
        put_issue_impl(tx, issue).await
    }

    /// Reads an issue alongside its optimistic-locking `revision`.
    pub async fn get_with_revision(&self, id: &str) -> DbResult<Option<(Issue, i64)>> {
        get_issue_with_revision_impl(self.db.read_conn(), id).await
    }

    /// Reads an issue alongside its optimistic-locking `revision` inside `tx`.
    pub async fn get_with_revision_in_tx(&self, tx: &Tx, id: &str) -> DbResult<Option<(Issue, i64)>> {
        get_issue_with_revision_impl(tx, id).await
    }

    /// Updates an existing issue inside `tx` only if its stored `revision == expected_revision`,
    /// bumping `revision` by 1 and returning the new revision (or [`DbError::RevisionConflict`]).
    pub async fn put_checked_in_tx(&self, tx: &Tx, issue: &Issue, expected_revision: i64) -> DbResult<i64> {
        put_issue_checked_impl(tx, issue, expected_revision).await
    }

    /// Updates an existing issue only if its stored `revision == expected_revision`,
    /// bumping `revision` by 1 and returning the new revision (or [`DbError::RevisionConflict`]).
    pub async fn put_checked(&self, issue: &Issue, expected_revision: i64) -> DbResult<i64> {
        with_write_tx(&self.db, async |tx| put_issue_checked_impl(tx, issue, expected_revision).await).await
    }

    pub async fn put_batch(&self, issues: &[Issue]) -> DbResult<()> {
        if issues.is_empty() {
            return Ok(());
        }
        with_write_tx(&self.db, async |tx| put_issues_batch_impl(tx, issues).await).await
    }

    pub async fn remove(&self, id: &str) -> DbResult<()> {
        super::delete_by_id::<issue::Entity, _>(self.db.write_conn(), id).await
    }

    pub async fn get_auto_review(&self, issue_id: &str) -> DbResult<Option<String>> {
        let found: Option<Option<DbJson<StoredAutoReview>>> = issue::Entity::find_by_id(issue_id.to_owned())
            .select_only()
            .column(issue::Column::AutoReview)
            .into_tuple()
            .one(self.db.read_conn())
            .await?;
        found
            .flatten()
            .map(|ar| serde_json::to_string(&ar.0).map_err(|e| DbError::custom(e.to_string())))
            .transpose()
    }

    pub async fn set_auto_review(&self, issue_id: &str, raw: Option<&str>) -> DbResult<()> {
        let incoming = raw
            .map(|r| {
                serde_json::from_str::<StoredAutoReview>(r).map_err(|err| {
                    tracing::error!(issue_id, error = %err, "failed to decode auto_review payload");
                    DbError::custom(err.to_string())
                })
            })
            .transpose()?;
        with_write_tx(&self.db, async |tx| {
            let existing: Option<DbJson<StoredAutoReview>> = issue::Entity::find_by_id(issue_id.to_owned())
                .select_only()
                .column(issue::Column::AutoReview)
                .into_tuple::<Option<DbJson<StoredAutoReview>>>()
                .one(tx)
                .await?
                .flatten();
            let refining = existing.and_then(|s| s.into_inner().refining);
            let next = merge_auto_review_refining(incoming, refining.as_ref());
            super::update_col_by_id::<issue::Entity, _, _>(tx, issue::Column::Id, issue_id, issue::Column::AutoReview, next).await
        })
        .await
    }

    pub async fn find_pull(&self, repo: &str, number: i64) -> DbResult<Option<PullRecord>> {
        Ok(pull::Entity::find()
            .filter(pull::Column::Repo.eq(repo))
            .filter(pull::Column::Number.eq(number))
            .one(self.db.read_conn())
            .await?
            .map(read_pull))
    }

    pub async fn open_pulls(&self) -> DbResult<Vec<PullRecord>> {
        Ok(pull::Entity::find()
            .filter(pull::Column::State.eq(DbPullRequestState::Open))
            .order_by_asc(pull::Column::CreatedAt)
            .order_by_asc(pull::Column::Id)
            .all(self.db.read_conn())
            .await?
            .into_iter()
            .map(read_pull)
            .collect())
    }

    pub async fn pull_of_issue(&self, issue_id: &str) -> DbResult<Option<PullRequest>> {
        let rows: Vec<PullRecord> = pull::Entity::find()
            .filter(pull::Column::IssueId.eq(issue_id))
            .all(self.db.read_conn())
            .await?
            .into_iter()
            .map(read_pull)
            .collect();
        let mut best: Option<&PullRecord> = None;
        for row in &rows {
            if best.is_none_or(|curr| prefers_pull_for_issue(row, curr)) {
                best = Some(row);
            }
        }
        Ok(best.map(pull_record_to_summary))
    }

    pub async fn pulls_by_issue_map(&self, issue_ids: &[String]) -> DbResult<HashMap<String, PullRequest>> {
        let mut best: HashMap<String, PullRecord> = HashMap::new();
        let rows = super::query_chunked(issue_ids, |chunk| async move {
            Ok(pull::Entity::find().filter(pull::Column::IssueId.is_in(chunk)).all(self.db.read_conn()).await?)
        })
        .await?;
        for model in rows {
            let row = read_pull(model);
            let Some(issue_id) = row.issue_id.as_deref() else {
                continue;
            };
            match best.get(issue_id) {
                Some(curr) if !prefers_pull_for_issue(&row, curr) => {}
                _ => {
                    best.insert(issue_id.to_owned(), row);
                }
            }
        }
        Ok(best.into_iter().map(|(id, row)| (id, pull_record_to_summary(&row))).collect())
    }

    pub async fn list_pulls(&self) -> DbResult<Vec<PullRecord>> {
        Ok(pull::Entity::find()
            .order_by_asc(pull::Column::CreatedAt)
            .order_by_asc(pull::Column::Id)
            .all(self.db.read_conn())
            .await?
            .into_iter()
            .map(read_pull)
            .collect())
    }

    pub async fn upsert_pull(&self, input: UpsertPullInput) -> DbResult<PullRecord> {
        upsert_pull_impl(self.db.write_conn(), input).await
    }

    pub async fn set_pull_state(&self, id: &str, state: PullRequestState, at: i64) -> DbResult<PullRecord> {
        set_pull_state_impl(self.db.write_conn(), id, state, at).await
    }

    pub async fn observe_pull_checks(&self, id: &str, fingerprint: &str, revision: i64, at: i64) -> DbResult<PullRecord> {
        observe_pull_checks_impl(self.db.write_conn(), id, fingerprint, revision, at).await
    }

    pub async fn known_pull_events(&self, pull_id: &str) -> DbResult<Vec<KnownPullEvent>> {
        let Some(events) = pull::Entity::find_by_id(pull_id.to_owned())
            .select_only()
            .column(pull::Column::KnownEvents)
            .into_tuple::<DbJson<Vec<KnownPullEvent>>>()
            .one(self.db.read_conn())
            .await?
        else {
            return Ok(Vec::new());
        };
        Ok(events.into_inner())
    }

    pub async fn keep_pull_event(&self, pull_id: &str, key: &str, bot_round_key: Option<&str>, bot_round: Option<i64>) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            let Some(events_col) = pull::Entity::find_by_id(pull_id.to_owned())
                .select_only()
                .column(pull::Column::KnownEvents)
                .into_tuple::<DbJson<Vec<KnownPullEvent>>>()
                .one(tx)
                .await?
            else {
                return Ok(());
            };
            let mut events = events_col.into_inner();
            if events.iter().any(|e| e.key == key) {
                return Ok(());
            }
            events.push(KnownPullEvent {
                key: key.to_owned(),
                bot_round_key: bot_round_key.map(str::to_owned),
                bot_round,
            });
            Update::many(pull::Entity)
                .col_expr(pull::Column::KnownEvents, Expr::value(DbJson(events)))
                .filter(pull::Column::Id.eq(pull_id))
                .exec(tx)
                .await?;
            Ok(())
        })
        .await
    }
}

async fn list_board_window_impl(conn: &impl ConnectionTrait, keep_closed: usize, include_ids: &[String]) -> DbResult<Vec<Issue>> {
    let mut by_id: HashMap<String, Issue> = HashMap::new();

    // 1. All non-closed issues.
    let open_rows = issue::Entity::find()
        .filter(issue::Column::ClosedAt.is_null())
        .find_also_related(note::Entity)
        .order_by_asc(issue::Column::Number)
        .all(conn)
        .await?;
    for (row, note_opt) in open_rows {
        let item = read_issue(row, note_opt.as_ref().and_then(|n| n.preview_json.as_deref()));
        by_id.insert(item.id.clone(), item);
    }

    // 2. Latest `keep_closed` closed top-level issues.
    if keep_closed > 0 {
        let recent_closed = issue::Entity::find()
            .filter(issue::Column::Parent.is_null())
            .filter(issue::Column::ClosedAt.is_not_null())
            .find_also_related(note::Entity)
            .order_by_desc(issue::Column::ClosedAt)
            .order_by_desc(issue::Column::Number)
            .limit(keep_closed as u64)
            .all(conn)
            .await?;
        for (row, note_opt) in recent_closed {
            let item = read_issue(row, note_opt.as_ref().and_then(|n| n.preview_json.as_deref()));
            by_id.insert(item.id.clone(), item);
        }
    }

    // 3. Closed descendants of retained issues.
    let mut frontier: Vec<String> = by_id.keys().cloned().collect();
    let mut expanded: HashSet<String> = frontier.iter().cloned().collect();
    while !frontier.is_empty() {
        let mut next = Vec::new();
        let rows = super::query_chunked(&frontier, |chunk| async move {
            Ok(issue::Entity::find()
                .filter(issue::Column::Parent.is_in(chunk))
                .filter(issue::Column::ClosedAt.is_not_null())
                .find_also_related(note::Entity)
                .all(conn)
                .await?)
        })
        .await?;
        for (row, note_opt) in rows {
            let item = read_issue(row, note_opt.as_ref().and_then(|n| n.preview_json.as_deref()));
            if expanded.insert(item.id.clone()) {
                next.push(item.id.clone());
            }
            by_id.entry(item.id.clone()).or_insert(item);
        }
        frontier = next;
    }

    // 4. Any explicitly requested IDs (e.g. issues bound to active sessions).
    let missing_ids: Vec<String> = include_ids.iter().filter(|id| !by_id.contains_key(id.as_str())).cloned().collect();
    let missing_rows = super::query_chunked(&missing_ids, |chunk| async move {
        Ok(issue::Entity::find()
            .filter(issue::Column::Id.is_in(chunk))
            .find_also_related(note::Entity)
            .all(conn)
            .await?)
    })
    .await?;
    for (row, note_opt) in missing_rows {
        let item = read_issue(row, note_opt.as_ref().and_then(|n| n.preview_json.as_deref()));
        by_id.insert(item.id.clone(), item);
    }

    let mut out: Vec<Issue> = by_id.into_values().collect();
    out.sort_by_key(|i| i.number);
    super::link::hydrate_issue_links(conn, &mut out).await?;
    Ok(out)
}

impl IssueService {
    /// Lists standalone comments for `issue_id` ordered oldest-first by `(created_at, id)`.
    /// When `before` is provided, returns comments strictly older than `before`; when `limit`
    /// is provided, returns the most recent `limit` matching comments in ascending order.
    pub async fn list_comments(&self, issue_id: &str, limit: Option<u64>, before: Option<i64>) -> DbResult<Vec<IssueComment>> {
        let mut query = issue_comment::Entity::find().filter(issue_comment::Column::IssueId.eq(issue_id));
        if let Some(before_ts) = before {
            query = query.filter(issue_comment::Column::CreatedAt.lt(before_ts));
        }
        let rows = if let Some(limit) = limit {
            let mut desc = query
                .order_by_desc(issue_comment::Column::CreatedAt)
                .order_by_desc(issue_comment::Column::Id)
                .limit(limit)
                .all(self.db.read_conn())
                .await?;
            desc.reverse();
            desc
        } else {
            query
                .order_by_asc(issue_comment::Column::CreatedAt)
                .order_by_asc(issue_comment::Column::Id)
                .all(self.db.read_conn())
                .await?
        };
        Ok(rows.into_iter().map(read_issue_comment).collect())
    }

    /// Loads one standalone comment belonging to `issue_id`.
    pub async fn get_comment(&self, issue_id: &str, comment_id: &str) -> DbResult<Option<IssueComment>> {
        Ok(issue_comment::Entity::find_by_id(comment_id.to_owned())
            .filter(issue_comment::Column::IssueId.eq(issue_id))
            .one(self.db.read_conn())
            .await?
            .map(read_issue_comment))
    }

    /// Persists a standalone comment on `input.issue_id`, deduplicating on `(issue_id, send_key)`.
    /// Returns `(comment, true)` when inserted or `(existing, false)` on idempotent replay.
    pub async fn create_comment(&self, input: NewIssueComment) -> DbResult<(IssueComment, bool)> {
        let send_key = input.send_key.as_deref().map(str::trim).filter(|k| !k.is_empty()).map(str::to_owned);
        with_write_tx(&self.db, async |tx| {
            if let Some(ref key) = send_key
                && let Some(existing) = issue_comment::Entity::find()
                    .filter(issue_comment::Column::IssueId.eq(&input.issue_id))
                    .filter(issue_comment::Column::SendKey.eq(key.as_str()))
                    .one(tx)
                    .await?
            {
                return Ok((read_issue_comment(existing), false));
            }
            let model = issue_comment::Model {
                id: input.id,
                issue_id: input.issue_id,
                author: DbJson(input.author),
                body: input.body,
                attachments: DbJson(input.attachments),
                send_key,
                created_at: input.created_at,
                updated_at: None,
            };
            let active = issue_comment::ActiveModel {
                id: Set(model.id.clone()),
                issue_id: Set(model.issue_id.clone()),
                author: Set(model.author.clone()),
                body: Set(model.body.clone()),
                attachments: Set(model.attachments.clone()),
                send_key: Set(model.send_key.clone()),
                created_at: Set(model.created_at),
                updated_at: Set(model.updated_at),
            };
            active.insert(tx).await?;
            Ok((read_issue_comment(model), true))
        })
        .await
    }

    /// Deletes one standalone comment owned by `issue_id`. Returns `true` if a row was removed.
    pub async fn delete_comment(&self, issue_id: &str, comment_id: &str) -> DbResult<bool> {
        let res = issue_comment::Entity::delete_many()
            .filter(issue_comment::Column::Id.eq(comment_id))
            .filter(issue_comment::Column::IssueId.eq(issue_id))
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected > 0)
    }

    /// Deletes every standalone comment attached to `issue_id` (parent cascade cleanup).
    pub async fn delete_comments_for_issue(&self, issue_id: &str) -> DbResult<u64> {
        let res = issue_comment::Entity::delete_many()
            .filter(issue_comment::Column::IssueId.eq(issue_id))
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected)
    }

    /// Counts standalone comments attached to `issue_id`.
    pub async fn count_comments(&self, issue_id: &str) -> DbResult<u64> {
        Ok(issue_comment::Entity::find()
            .filter(issue_comment::Column::IssueId.eq(issue_id))
            .count(self.db.read_conn())
            .await?)
    }
}

impl super::Service {
    /// Resolves the [`Issue`] owned by a worker, drafting, or readonly helper session.
    pub async fn issue_for_session(&self, session_id: &str) -> DbResult<Option<Issue>> {
        let issues = self.issue.all().await?;
        if let Some(found) = vibevalley_protocol::session_issue(&issues, session_id)
            .or_else(|| issues.iter().find(|i| i.refining.as_ref().is_some_and(|r| r.session == session_id)))
        {
            return Ok(Some(found.clone()));
        }
        if let Some(issue_id) = self
            .link
            .find_primary_source(EntityKind::Session, session_id, RelationKind::HelperSession)
            .await?
        {
            return Ok(issues.into_iter().find(|i| i.id == issue_id));
        }
        Ok(None)
    }

    /// Loads only the sessions needed to derive a single issue (and its descendants):
    /// targeted PK lookups for `session_ids` plus any refining or readonly helper sessions attached to `issue_ids`.
    pub async fn sessions_for_issues(&self, session_ids: &[String], issue_ids: &[String]) -> DbResult<Vec<vibevalley_protocol::Session>> {
        let mut needed: HashSet<String> = session_ids.iter().cloned().collect();
        if !issue_ids.is_empty() {
            let rows: Vec<Option<DbJson<StoredAutoReview>>> = super::query_chunked(issue_ids, |chunk| async move {
                Ok(issue::Entity::find()
                    .select_only()
                    .column(issue::Column::AutoReview)
                    .filter(issue::Column::Id.is_in(chunk))
                    .filter(issue::Column::AutoReview.is_not_null())
                    .into_tuple()
                    .all(self.database.read_conn())
                    .await?)
            })
            .await?;
            for stored in rows.into_iter().flatten() {
                if let Some(refining) = stored.into_inner().refining {
                    needed.insert(refining.session);
                }
            }
            needed.extend(self.link.helper_session_ids_for_issues(issue_ids).await?);
        }

        let mut out = Vec::with_capacity(needed.len());
        for sid in needed {
            if let Some(sess) = self.session.get(&sid).await? {
                out.push(sess);
            }
        }
        Ok(out)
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
            vibevalley_kit::db::tx(self)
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
}
