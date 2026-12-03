//! Unified single-direction cross-system association layer (`entity_link`).
//!
//! Stores canonical edges with 5-column PK `(source_kind, source_id, kind, target_kind, target_id)`,
//! reverse index `(target_kind, target_id, kind)`, lifecycle governance via `origin`
//! (`parsed | explicit | agent`), and single-slot enforcement for `primary_thread` and `primary_project`.

use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::sync::Arc;

use vibevalley_core::CanonicalLink;
use vibevalley_kit::db::{IntoExec, RawQuery, RowSetter, SqlVal, UpsertSpec, table};
use vibevalley_protocol::{
    EntityKind, EntityLink, EntityLinkListRequest, EntityLinkListResult, EntityRef, IssueRelation, IssueRelationKind, LinkOrigin, NoteLinkRef, NoteType,
    RelationKind,
};

use super::sql::ReborrowExec;
use super::{MAX_SQL_BIND_PARAMS, query_chunked_with, with_write_tx};
use crate::db::entity::{channel_message, entity_link};
use crate::db::enums::{DbEntityKind, DbLinkOrigin, DbNoteType, DbRelationKind};
use crate::db::{Database, DbError, DbResult, Tx};

const ENTITY_LINK_PK: [&str; 5] = [
    entity_link::cols::source_kind.name(),
    entity_link::cols::source_id.name(),
    entity_link::cols::kind.name(),
    entity_link::cols::target_kind.name(),
    entity_link::cols::target_id.name(),
];

#[derive(Clone)]
pub struct EntityLinkService {
    db: Arc<Database>,
}

fn synthetic_link_id(source_kind: &str, source_id: &str, kind: &str, target_kind: &str, target_id: &str) -> String {
    format!("{source_kind}:{source_id}:{kind}:{target_kind}:{target_id}")
}

fn set_canonical_link(s: RowSetter, link: &CanonicalLink) -> RowSetter {
    use entity_link::cols as c;
    s.set(c::source_kind, DbEntityKind::from(link.source.entity_kind()))
        .set(c::source_id, link.source.id())
        .set(c::kind, DbRelationKind::from(link.kind))
        .set(c::target_kind, DbEntityKind::from(link.target.entity_kind()))
        .set(c::target_id, link.target.id())
        .set(c::origin, DbLinkOrigin::from(link.origin))
        .set(c::reason, link.reason.as_deref())
        .set(c::created_by, link.created_by.as_str())
        .set(c::created_at, link.created_at)
}

fn entity_link_upsert_spec(u: UpsertSpec) -> UpsertSpec {
    use entity_link::cols as c;
    u.update_cols(&[c::origin.name(), c::reason.name(), c::created_by.name(), c::created_at.name()])
}

async fn resolve_issue_numbers_map(mut db: impl ReborrowExec, ids: &[String]) -> DbResult<HashMap<String, String>> {
    let nums: Vec<i64> = ids
        .iter()
        .filter_map(|raw| {
            let trimmed = raw.trim().trim_start_matches('#');
            (!trimmed.is_empty() && trimmed.bytes().all(|b| b.is_ascii_digit()))
                .then(|| trimmed.parse::<i64>().ok())
                .flatten()
        })
        .collect();
    if nums.is_empty() {
        return Ok(HashMap::new());
    }
    let mut out = HashMap::with_capacity(nums.len());
    for chunk in nums.chunks(MAX_SQL_BIND_PARAMS) {
        let exec = db.as_exec();
        let vals: Vec<SqlVal> = chunk.iter().copied().map(SqlVal::Int).collect();
        let mut q = RawQuery::new(exec.backend());
        q.sql("SELECT \"number\", \"id\" FROM \"issue\" WHERE \"number\" IN (")
            .bind_in(&vals)
            .sql(")");
        for row in q.query_all(exec).await? {
            let num: i64 = row.get_index(0)?;
            let id: String = row.get_index(1)?;
            out.insert(num.to_string(), id);
        }
    }
    Ok(out)
}

async fn upsert_link_exec(mut db: impl ReborrowExec, link: &CanonicalLink) -> DbResult<EntityLink> {
    use entity_link::cols as c;
    let sk = DbEntityKind::from(link.source.entity_kind());
    let sid = link.source.id();
    let k = DbRelationKind::from(link.kind);
    let tk = DbEntityKind::from(link.target.entity_kind());
    let tid = link.target.id();

    if link.kind.is_primary_slot() {
        table(entity_link::TABLE)
            .where_eq(c::source_kind, sk)
            .where_eq(c::source_id, sid)
            .where_eq(c::kind, k)
            .delete(db.as_exec())
            .await?;
    }
    if link.kind == RelationKind::HelperSession {
        table(entity_link::TABLE)
            .where_eq(c::target_kind, tk)
            .where_eq(c::target_id, tid)
            .where_eq(c::kind, k)
            .delete(db.as_exec())
            .await?;
    }

    table(entity_link::TABLE)
        .upsert(&ENTITY_LINK_PK, |s| set_canonical_link(s, link), entity_link_upsert_spec)
        .exec(db.as_exec())
        .await?;

    Ok(EntityLink {
        id: synthetic_link_id(sk.as_str(), sid, k.as_str(), tk.as_str(), tid),
        source_kind: link.source.entity_kind(),
        source_id: sid.to_owned(),
        kind: link.kind,
        target_kind: link.target.entity_kind(),
        target_id: tid.to_owned(),
        origin: link.origin,
        reason: link.reason.clone(),
        created_by: link.created_by.clone(),
        title: None,
        note_type: None,
        created_at: link.created_at,
    })
}

async fn delete_link<'a>(db: impl IntoExec<'a>, source: &EntityRef, kind: RelationKind, target: &EntityRef) -> DbResult<()> {
    use entity_link::cols as c;
    let (src, dst) = if kind.is_symmetric() {
        vibevalley_core::normalize_entity_pair(source.clone(), target.clone())
    } else {
        (source.clone(), target.clone())
    };
    table(entity_link::TABLE)
        .where_eq(c::source_kind, DbEntityKind::from(src.entity_kind()))
        .where_eq(c::source_id, src.id())
        .where_eq(c::kind, DbRelationKind::from(kind))
        .where_eq(c::target_kind, DbEntityKind::from(dst.entity_kind()))
        .where_eq(c::target_id, dst.id())
        .delete(db)
        .await?;
    Ok(())
}

async fn delete_for_entity_exec<'a>(db: impl IntoExec<'a>, kind: EntityKind, id: &str) -> DbResult<()> {
    use entity_link::cols as c;
    let dk = DbEntityKind::from(kind);
    table(entity_link::TABLE)
        .where_any(|q| {
            q.where_all(|q| q.where_eq(c::source_kind, dk).where_eq(c::source_id, id))
                .where_all(|q| q.where_eq(c::target_kind, dk).where_eq(c::target_id, id))
        })
        .delete(db)
        .await?;
    Ok(())
}

pub(super) async fn delete_for_entity_conn(tx: &Tx, kind: EntityKind, id: &str) -> DbResult<()> {
    let mut guard = tx.lock().await;
    delete_for_entity_exec(&mut *guard, kind, id).await
}

pub(super) async fn replace_parsed_links_conn(
    tx: &Tx,
    source: &EntityRef,
    links: &[NoteLinkRef],
    created_by: &str,
    created_at: i64,
) -> DbResult<()> {
    use entity_link::cols as c;
    let mut guard = tx.lock().await;
    let sk = DbEntityKind::from(source.entity_kind());
    let sid = source.id();
    table(entity_link::TABLE)
        .where_eq(c::source_kind, sk)
        .where_eq(c::source_id, sid)
        .where_eq(c::origin, DbLinkOrigin::Parsed)
        .delete(&mut *guard)
        .await?;

    if links.is_empty() {
        return Ok(());
    }

    let issue_candidates: Vec<String> = links.iter().filter(|l| l.kind == EntityKind::Issue).map(|l| l.id.clone()).collect();
    let issue_num_map = resolve_issue_numbers_map(&mut *guard, &issue_candidates).await?;

    let mut deduped: BTreeMap<(String, String, String), CanonicalLink> = BTreeMap::new();
    for raw in links {
        let trimmed = raw.id.trim();
        if trimmed.is_empty() {
            continue;
        }
        let target_id = if raw.kind == EntityKind::Issue {
            let num_key = trimmed.trim_start_matches('#');
            issue_num_map.get(num_key).cloned().unwrap_or_else(|| trimmed.to_owned())
        } else {
            trimmed.to_owned()
        };
        let target = EntityRef::from_parts(raw.kind, target_id);
        let rel_kind = if source.entity_kind() == EntityKind::Message && raw.relation == RelationKind::Link {
            RelationKind::Mentions
        } else {
            raw.relation
        };
        let Ok(canon) = CanonicalLink::from_wire(source.clone(), rel_kind, target, LinkOrigin::Parsed, None, created_by, created_at) else {
            continue;
        };
        let key = (
            canon.kind.as_str().to_owned(),
            canon.target.entity_kind().as_str().to_owned(),
            canon.target.id().to_owned(),
        );
        deduped.entry(key).or_insert(canon);
    }

    let rows: Vec<CanonicalLink> = deduped.into_values().collect();
    table(entity_link::TABLE)
        .insert_all_on_conflict(&rows, &ENTITY_LINK_PK, set_canonical_link, |u| u, &mut *guard)
        .await?;
    Ok(())
}

async fn set_explicit_note_owner(
    tx: &Tx,
    owner_kind: EntityKind,
    owner_id: Option<&str>,
    note_id: &str,
    created_by: &str,
    at: i64,
) -> DbResult<()> {
    use entity_link::cols as c;
    let mut guard = tx.lock().await;
    table(entity_link::TABLE)
        .where_eq(c::source_kind, DbEntityKind::from(owner_kind))
        .where_eq(c::target_kind, DbEntityKind::Note)
        .where_eq(c::target_id, note_id)
        .where_eq(c::kind, DbRelationKind::Link)
        .where_eq(c::origin, DbLinkOrigin::Explicit)
        .delete(&mut *guard)
        .await?;
    if let Some(oid) = owner_id.map(str::trim).filter(|s| !s.is_empty())
        && let Ok(canon) = CanonicalLink::from_wire(
            EntityRef::from_parts(owner_kind, oid.to_owned()),
            RelationKind::Link,
            EntityRef::Note { id: note_id.to_owned() },
            LinkOrigin::Explicit,
            None,
            created_by,
            at,
        )
    {
        let _ = upsert_link_exec(&mut *guard, &canon).await?;
    }
    Ok(())
}

pub(super) async fn set_explicit_note_issue(tx: &Tx, note_id: &str, issue_id: Option<&str>, created_by: &str, at: i64) -> DbResult<()> {
    set_explicit_note_owner(tx, EntityKind::Issue, issue_id, note_id, created_by, at).await
}

pub(super) async fn set_explicit_note_channel(tx: &Tx, note_id: &str, channel_id: &str, created_by: &str, at: i64) -> DbResult<()> {
    if channel_id.trim().is_empty() {
        return Ok(());
    }
    set_explicit_note_owner(tx, EntityKind::Channel, Some(channel_id), note_id, created_by, at).await
}

pub(super) async fn set_primary_thread(tx: &Tx, issue_id: &str, channel_id: &str, at: i64) -> DbResult<()> {
    let canon = CanonicalLink::primary_thread(issue_id, channel_id, "system", at).map_err(|e| DbError::custom(e.to_string()))?;
    let mut guard = tx.lock().await;
    upsert_link_exec(&mut *guard, &canon).await.map(|_| ())
}

pub(super) async fn set_helper_session(tx: &Tx, issue_id: &str, session_id: &str, at: i64) -> DbResult<()> {
    let canon = CanonicalLink::helper_session(issue_id, session_id, "system", at).map_err(|e| DbError::custom(e.to_string()))?;
    let mut guard = tx.lock().await;
    upsert_link_exec(&mut *guard, &canon).await.map(|_| ())
}

pub(super) async fn sync_primary_project_conn(
    tx: &Tx,
    subject: &EntityRef,
    project: Option<&str>,
    created_by: &str,
    at: i64,
) -> DbResult<()> {
    use entity_link::cols as c;
    let mut guard = tx.lock().await;
    match project.map(str::trim).filter(|s| !s.is_empty()) {
        Some(repo_id) => {
            if let Ok(primary) = CanonicalLink::primary_project(subject.clone(), repo_id, created_by, at) {
                let _ = upsert_link_exec(&mut *guard, &primary).await?;
            }
            if let Ok(member) = CanonicalLink::in_project(subject.clone(), repo_id, LinkOrigin::Explicit, None, created_by, at) {
                let _ = upsert_link_exec(&mut *guard, &member).await?;
            }
        }
        None => {
            table(entity_link::TABLE)
                .where_eq(c::source_kind, DbEntityKind::from(subject.entity_kind()))
                .where_eq(c::source_id, subject.id())
                .where_eq(c::kind, DbRelationKind::PrimaryProject)
                .delete(&mut *guard)
                .await?;
        }
    }
    Ok(())
}

pub(super) async fn replace_issue_relations_conn(
    tx: &Tx,
    issue_id: &str,
    relations: &[IssueRelation],
    created_by: &str,
    at: i64,
) -> DbResult<()> {
    use entity_link::cols as c;
    let mut guard = tx.lock().await;
    table(entity_link::TABLE)
        .where_eq(c::origin, DbLinkOrigin::Explicit)
        .where_any(|q| {
            q.where_all(|q| {
                q.where_eq(c::source_kind, DbEntityKind::Issue)
                    .where_eq(c::source_id, issue_id)
                    .where_eq(c::target_kind, DbEntityKind::Issue)
                    .where_in(c::kind, [DbRelationKind::Related, DbRelationKind::Duplicate])
            })
            .where_all(|q| {
                q.where_eq(c::target_kind, DbEntityKind::Issue)
                    .where_eq(c::target_id, issue_id)
                    .where_eq(c::source_kind, DbEntityKind::Issue)
                    .where_in(c::kind, [DbRelationKind::Related, DbRelationKind::Duplicate])
            })
        })
        .delete(&mut *guard)
        .await?;

    for rel in relations {
        let link = match rel.kind {
            IssueRelationKind::Related => CanonicalLink::related(
                EntityRef::Issue { id: issue_id.to_owned() },
                EntityRef::Issue { id: rel.issue.clone() },
                LinkOrigin::Explicit,
                None,
                created_by,
                at,
            ),
            IssueRelationKind::Duplicate => CanonicalLink::duplicate_of(issue_id, rel.issue.clone(), LinkOrigin::Explicit, None, created_by, at),
        };
        let canon = link.map_err(|e| DbError::custom(e.to_string()))?;
        upsert_link_exec(&mut *guard, &canon).await?;
    }
    Ok(())
}

impl EntityLinkService {
    pub fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    pub async fn upsert(&self, link: &CanonicalLink) -> DbResult<EntityLink> {
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
            upsert_link_exec(&mut *guard, link).await
        })
        .await
    }

    pub async fn delete(&self, source: &EntityRef, kind: RelationKind, target: &EntityRef) -> DbResult<()> {
        delete_link(self.db.write_pool(), source, kind, target).await
    }

    pub async fn delete_for_entity(&self, kind: EntityKind, id: &str) -> DbResult<()> {
        delete_for_entity_exec(self.db.write_pool(), kind, id).await
    }

    /// Atomically replaces all `origin = 'parsed'` outgoing links for `source`, preserving all `explicit` and `agent` edges.
    pub async fn replace_parsed_links(&self, source: &EntityRef, links: &[NoteLinkRef], created_by: &str, created_at: i64) -> DbResult<()> {
        let source = source.clone();
        let links = links.to_vec();
        let created_by = created_by.to_owned();
        with_write_tx(&self.db, async |tx| {
            replace_parsed_links_conn(tx, &source, &links, &created_by, created_at).await
        })
        .await
    }

    pub async fn replace_parsed_links_in_tx(&self, tx: &Tx, source: &EntityRef, links: &[NoteLinkRef], created_by: &str, created_at: i64) -> DbResult<()> {
        replace_parsed_links_conn(tx, source, links, created_by, created_at).await
    }

    pub async fn sync_primary_project_in_tx(&self, tx: &Tx, subject: &EntityRef, project: Option<&str>, created_by: &str, at: i64) -> DbResult<()> {
        sync_primary_project_conn(tx, subject, project, created_by, at).await
    }

    pub async fn find_primary_source(&self, target_kind: EntityKind, target_id: &str, kind: RelationKind) -> DbResult<Option<String>> {
        use entity_link::cols as c;
        Ok(table(entity_link::TABLE)
            .where_eq(c::target_kind, DbEntityKind::from(target_kind))
            .where_eq(c::target_id, target_id)
            .where_eq(c::kind, DbRelationKind::from(kind))
            .value(c::source_id, self.db.read_pool())
            .await?)
    }

    pub async fn list_links_by_kind(&self, kind: RelationKind) -> DbResult<Vec<(String, String, String)>> {
        let pool = self.db.read_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql("SELECT \"source_kind\", \"source_id\", \"target_id\" FROM \"entity_link\" WHERE \"kind\" = ")
            .bind(SqlVal::Text(DbRelationKind::from(kind).as_str().to_owned()))
            .sql(" ORDER BY \"created_at\" ASC, \"target_id\" ASC");
        let rows = q.query_all(pool).await?;
        let mut out = Vec::with_capacity(rows.len());
        for row in rows {
            let sk: DbEntityKind = row.get_index(0)?;
            let sid: String = row.get_index(1)?;
            let tid: String = row.get_index(2)?;
            out.push((sk.as_str().to_owned(), sid, tid));
        }
        Ok(out)
    }

    pub async fn helper_session_ids_for_issues(&self, issue_ids: &[String]) -> DbResult<Vec<String>> {
        use entity_link::cols as c;
        query_chunked_with(issue_ids, MAX_SQL_BIND_PARAMS - 3, |chunk| async move {
            Ok(table(entity_link::TABLE)
                .where_eq(c::source_kind, DbEntityKind::Issue)
                .where_in(c::source_id, chunk)
                .where_eq(c::target_kind, DbEntityKind::Session)
                .where_eq(c::kind, DbRelationKind::HelperSession)
                .pluck(c::target_id, self.db.read_pool())
                .await?)
        })
        .await
    }

    pub async fn replace_issue_relations(&self, issue_id: &str, relations: &[IssueRelation], created_by: &str, at: i64) -> DbResult<()> {
        let issue_id = issue_id.to_owned();
        let relations = relations.to_vec();
        let created_by = created_by.to_owned();
        with_write_tx(&self.db, async |tx| {
            replace_issue_relations_conn(tx, &issue_id, &relations, &created_by, at).await
        })
        .await
    }

    pub async fn linked_channel_ids_for_note(&self, note_id: &str) -> DbResult<Vec<String>> {
        use entity_link::cols as c;
        let direct: Vec<String> = table(entity_link::TABLE)
            .where_eq(c::source_kind, DbEntityKind::Channel)
            .where_eq(c::target_kind, DbEntityKind::Note)
            .where_eq(c::target_id, note_id)
            .pluck(c::source_id, self.db.read_pool())
            .await?;

        let msg_ids: Vec<String> = table(entity_link::TABLE)
            .where_eq(c::source_kind, DbEntityKind::Message)
            .where_eq(c::target_kind, DbEntityKind::Note)
            .where_eq(c::target_id, note_id)
            .pluck(c::source_id, self.db.read_pool())
            .await?;

        let mut seen: BTreeSet<String> = direct.into_iter().collect();
        let channels: Vec<String> = super::query_chunked(&msg_ids, |chunk| async move {
            use channel_message::cols as mc;
            Ok(table(channel_message::TABLE)
                .where_in(mc::id, chunk)
                .where_null(mc::deleted_at)
                .pluck(mc::channel_id, self.db.read_pool())
                .await?)
        })
        .await?;
        seen.extend(channels);
        Ok(seen.into_iter().collect())
    }

    pub async fn replace_issue_relations_in_tx(&self, tx: &Tx, issue_id: &str, relations: &[IssueRelation], created_by: &str, at: i64) -> DbResult<()> {
        replace_issue_relations_conn(tx, issue_id, relations, created_by, at).await
    }

    pub async fn list_for_entity(&self, req: &EntityLinkListRequest) -> DbResult<EntityLinkListResult> {
        use entity_link::cols as c;
        let dk = DbEntityKind::from(req.entity_kind);
        let filter_kind = req.kind.map(DbRelationKind::from);
        let filter_origin = req.origin.map(DbLinkOrigin::from);

        let outgoing_rows = table(entity_link::TABLE)
            .where_eq(c::source_kind, dk)
            .where_eq(c::source_id, req.entity_id.as_str())
            .when_some(filter_kind, |q, k| q.where_eq(c::kind, k))
            .when(filter_kind.is_none(), |q| q.where_ne(c::kind, DbRelationKind::HelperSession))
            .when_some(filter_origin, |q, o| q.where_eq(c::origin, o))
            .order_asc(c::created_at)
            .get(self.db.read_pool())
            .await?;

        let backlink_rows = table(entity_link::TABLE)
            .where_eq(c::target_kind, dk)
            .where_eq(c::target_id, req.entity_id.as_str())
            .when_some(filter_kind, |q, k| q.where_eq(c::kind, k))
            .when(filter_kind.is_none(), |q| q.where_ne(c::kind, DbRelationKind::HelperSession))
            .when_some(filter_origin, |q, o| q.where_eq(c::origin, o))
            .order_asc(c::created_at)
            .get(self.db.read_pool())
            .await?;

        let mut needed_notes: HashSet<String> = HashSet::new();
        let mut needed_issues: HashSet<String> = HashSet::new();
        let mut needed_issue_nums: HashSet<i64> = HashSet::new();
        let mut needed_channels: HashSet<String> = HashSet::new();

        let collect_target =
            |kind: EntityKind, id: &str, notes: &mut HashSet<String>, issues: &mut HashSet<String>, nums: &mut HashSet<i64>, chans: &mut HashSet<String>| {
                match kind {
                    EntityKind::Note => {
                        notes.insert(id.to_owned());
                    }
                    EntityKind::Issue => {
                        issues.insert(id.to_owned());
                        if let Ok(n) = id.trim_start_matches('#').parse::<i64>() {
                            nums.insert(n);
                        }
                    }
                    EntityKind::Channel => {
                        chans.insert(id.to_owned());
                    }
                    EntityKind::Message | EntityKind::Project | EntityKind::Session | EntityKind::Pull => {}
                }
            };

        for row in &outgoing_rows {
            collect_target(
                row.target_kind.into(),
                &row.target_id,
                &mut needed_notes,
                &mut needed_issues,
                &mut needed_issue_nums,
                &mut needed_channels,
            );
        }
        for row in &backlink_rows {
            collect_target(
                row.source_kind.into(),
                &row.source_id,
                &mut needed_notes,
                &mut needed_issues,
                &mut needed_issue_nums,
                &mut needed_channels,
            );
        }

        let pool = self.db.read_pool();
        let backend = pool.backend();

        let note_ids: Vec<String> = needed_notes.into_iter().collect();
        let note_rows: Vec<(String, String, DbNoteType)> = super::query_chunked(&note_ids, |chunk| async move {
            let vals: Vec<SqlVal> = chunk.into_iter().map(SqlVal::Text).collect();
            let mut q = RawQuery::new(backend);
            q.sql("SELECT \"id\", \"title\", \"note_type\" FROM \"note\" WHERE \"id\" IN (")
                .bind_in(&vals)
                .sql(")");
            let rows = q.query_all(pool).await?;
            let mut out = Vec::with_capacity(rows.len());
            for row in rows {
                out.push((row.get_index(0)?, row.get_index(1)?, row.get_index(2)?));
            }
            Ok(out)
        })
        .await?;
        let resolved_notes: HashMap<String, (String, Option<NoteType>)> = note_rows.into_iter().map(|(id, title, nt)| (id, (title, Some(nt.into())))).collect();

        let mut resolved_issues: HashMap<String, (String, i64)> = HashMap::with_capacity(needed_issues.len());
        let mut issue_by_num: HashMap<String, String> = HashMap::with_capacity(needed_issue_nums.len());
        let issue_ids: Vec<String> = needed_issues.into_iter().collect();
        let issue_rows: Vec<(String, String, i64)> = super::query_chunked(&issue_ids, |chunk| async move {
            let vals: Vec<SqlVal> = chunk.into_iter().map(SqlVal::Text).collect();
            let mut q = RawQuery::new(backend);
            q.sql("SELECT \"id\", \"title\", \"number\" FROM \"issue\" WHERE \"id\" IN (")
                .bind_in(&vals)
                .sql(")");
            let rows = q.query_all(pool).await?;
            let mut out = Vec::with_capacity(rows.len());
            for row in rows {
                out.push((row.get_index(0)?, row.get_index(1)?, row.get_index(2)?));
            }
            Ok(out)
        })
        .await?;
        for (id, title, number) in issue_rows {
            issue_by_num.insert(number.to_string(), format!("#{number} {title}"));
            resolved_issues.insert(id, (title, number));
        }
        let missing_nums: Vec<i64> = needed_issue_nums.into_iter().filter(|n| !issue_by_num.contains_key(&n.to_string())).collect();
        let missing_rows: Vec<(String, String, i64)> = super::query_chunked(&missing_nums, |chunk| async move {
            let vals: Vec<SqlVal> = chunk.into_iter().map(SqlVal::Int).collect();
            let mut q = RawQuery::new(backend);
            q.sql("SELECT \"id\", \"title\", \"number\" FROM \"issue\" WHERE \"number\" IN (")
                .bind_in(&vals)
                .sql(")");
            let rows = q.query_all(pool).await?;
            let mut out = Vec::with_capacity(rows.len());
            for row in rows {
                out.push((row.get_index(0)?, row.get_index(1)?, row.get_index(2)?));
            }
            Ok(out)
        })
        .await?;
        for (id, title, number) in missing_rows {
            issue_by_num.insert(number.to_string(), format!("#{number} {title}"));
            resolved_issues.insert(id, (title, number));
        }

        let channel_ids: Vec<String> = needed_channels.into_iter().collect();
        let channel_rows: Vec<(String, Option<String>, String)> = super::query_chunked(&channel_ids, |chunk| async move {
            let vals: Vec<SqlVal> = chunk.into_iter().map(SqlVal::Text).collect();
            let mut q = RawQuery::new(backend);
            q.sql("SELECT \"id\", \"name\", \"type\" FROM \"channel\" WHERE \"id\" IN (")
                .bind_in(&vals)
                .sql(")");
            let rows = q.query_all(pool).await?;
            let mut out = Vec::with_capacity(rows.len());
            for row in rows {
                out.push((row.get_index(0)?, row.get_index(1)?, row.get_index(2)?));
            }
            Ok(out)
        })
        .await?;
        let mut resolved_channels: HashMap<String, String> = HashMap::with_capacity(channel_rows.len());
        for (id, name, ty) in channel_rows {
            let display = match name.filter(|n| !n.trim().is_empty()) {
                Some(n) => format!("#{n}"),
                None if ty == "thread" => format!("Thread {id}"),
                None => id.clone(),
            };
            resolved_channels.insert(id, display);
        }

        let resolve_meta = |kind: EntityKind, id: &str| -> (Option<String>, Option<NoteType>) {
            match kind {
                EntityKind::Note => match resolved_notes.get(id) {
                    Some((t, nt)) => (Some(t.clone()), *nt),
                    None => (None, None),
                },
                EntityKind::Issue => (
                    resolved_issues
                        .get(id)
                        .map(|(t, n)| format!("#{n} {t}"))
                        .or_else(|| issue_by_num.get(id).cloned()),
                    None,
                ),
                EntityKind::Channel => (resolved_channels.get(id).cloned(), None),
                EntityKind::Project => (Some(id.to_owned()), None),
                EntityKind::Message | EntityKind::Session | EntityKind::Pull => (None, None),
            }
        };

        let to_wire = |r: entity_link::Row, for_target: bool| -> EntityLink {
            let sk: EntityKind = r.source_kind.into();
            let tk: EntityKind = r.target_kind.into();
            let rel: RelationKind = r.kind.into();
            let origin: LinkOrigin = r.origin.into();
            let (title, note_type) = if for_target {
                resolve_meta(tk, &r.target_id)
            } else {
                resolve_meta(sk, &r.source_id)
            };
            EntityLink {
                id: synthetic_link_id(sk.as_str(), &r.source_id, rel.as_str(), tk.as_str(), &r.target_id),
                source_kind: sk,
                source_id: r.source_id,
                kind: rel,
                target_kind: tk,
                target_id: r.target_id,
                origin,
                reason: r.reason,
                created_by: r.created_by,
                title,
                note_type,
                created_at: r.created_at,
            }
        };

        Ok(EntityLinkListResult {
            outgoing: outgoing_rows.into_iter().map(|r| to_wire(r, true)).collect(),
            backlinks: backlink_rows.into_iter().map(|r| to_wire(r, false)).collect(),
        })
    }
}

async fn load_issue_links_map(
    mut db: impl ReborrowExec,
    issue_ids: &[String],
) -> DbResult<(HashMap<String, Vec<IssueRelation>>, HashMap<String, Vec<String>>)> {
    use entity_link::cols as c;
    if issue_ids.is_empty() {
        return Ok((HashMap::new(), HashMap::new()));
    }
    let mut relations_map: HashMap<String, Vec<IssueRelation>> = HashMap::new();
    let mut projects_map: HashMap<String, BTreeSet<String>> = HashMap::new();
    let mut primary_projects: HashMap<String, String> = HashMap::new();

    for chunk in issue_ids.chunks(MAX_SQL_BIND_PARAMS - 5) {
        let out_rows = table(entity_link::TABLE)
            .where_eq(c::source_kind, DbEntityKind::Issue)
            .where_in(c::source_id, chunk.iter().map(String::as_str))
            .where_in(
                c::kind,
                [
                    DbRelationKind::Related,
                    DbRelationKind::Duplicate,
                    DbRelationKind::PrimaryProject,
                    DbRelationKind::InProject,
                ],
            )
            .order_asc(c::created_at)
            .get(db.as_exec())
            .await?;

        for row in out_rows {
            match (row.kind.into(), row.target_kind.into()) {
                (RelationKind::Related, EntityKind::Issue) => {
                    let rel = IssueRelation {
                        kind: IssueRelationKind::Related,
                        issue: row.target_id,
                    };
                    let entry = relations_map.entry(row.source_id).or_default();
                    if !entry.contains(&rel) {
                        entry.push(rel);
                    }
                }
                (RelationKind::Duplicate, EntityKind::Issue) => {
                    let rel = IssueRelation {
                        kind: IssueRelationKind::Duplicate,
                        issue: row.target_id,
                    };
                    let entry = relations_map.entry(row.source_id).or_default();
                    if !entry.contains(&rel) {
                        entry.push(rel);
                    }
                }
                (RelationKind::PrimaryProject, EntityKind::Project) => {
                    primary_projects.insert(row.source_id.clone(), row.target_id.clone());
                    projects_map.entry(row.source_id).or_default().insert(row.target_id);
                }
                (RelationKind::InProject, EntityKind::Project) => {
                    projects_map.entry(row.source_id).or_default().insert(row.target_id);
                }
                _ => {}
            }
        }

        let back_rows = table(entity_link::TABLE)
            .where_eq(c::target_kind, DbEntityKind::Issue)
            .where_in(c::target_id, chunk.iter().map(String::as_str))
            .where_in(c::kind, [DbRelationKind::Related, DbRelationKind::Duplicate])
            .order_asc(c::created_at)
            .get(db.as_exec())
            .await?;

        for row in back_rows {
            if EntityKind::from(row.source_kind) != EntityKind::Issue {
                continue;
            }
            let kind = if RelationKind::from(row.kind) == RelationKind::Duplicate {
                IssueRelationKind::Duplicate
            } else {
                IssueRelationKind::Related
            };
            let rel = IssueRelation { kind, issue: row.source_id };
            let entry = relations_map.entry(row.target_id).or_default();
            if !entry.contains(&rel) {
                entry.push(rel);
            }
        }
    }

    let ordered_projects: HashMap<String, Vec<String>> = projects_map
        .into_iter()
        .map(|(issue_id, set)| {
            let primary = primary_projects.get(&issue_id);
            let mut list: Vec<String> = Vec::with_capacity(set.len());
            if let Some(p) = primary
                && set.contains(p)
            {
                list.push(p.clone());
            }
            for p in set {
                if primary != Some(&p) {
                    list.push(p);
                }
            }
            (issue_id, list)
        })
        .collect();

    Ok((relations_map, ordered_projects))
}

pub(super) async fn hydrate_issue_links(db: impl ReborrowExec, issues: &mut [vibevalley_protocol::Issue]) -> DbResult<()> {
    if issues.is_empty() {
        return Ok(());
    }
    let issue_ids: Vec<String> = issues.iter().map(|i| i.id.clone()).collect();
    let (mut relations_map, mut projects_map) = load_issue_links_map(db, &issue_ids).await?;
    for issue in issues.iter_mut() {
        issue.relations = relations_map.remove(&issue.id).unwrap_or_default();
        let mut projects = projects_map.remove(&issue.id).unwrap_or_default();
        if let Some(repo) = issue.repo.as_deref().map(str::trim).filter(|s| !s.is_empty())
            && !projects.iter().any(|p| p == repo)
        {
            projects.insert(0, repo.to_owned());
        }
        issue.projects = projects;
    }
    Ok(())
}
