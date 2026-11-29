//! Unified single-direction cross-system association layer (`entity_link`).
//!
//! Stores canonical edges with 5-column PK `(source_kind, source_id, kind, target_kind, target_id)`,
//! reverse index `(target_kind, target_id, kind)`, lifecycle governance via `origin`
//! (`parsed | explicit | agent`), and single-slot enforcement for `primary_thread` and `primary_project`.

use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::sync::Arc;

use sea_orm::sea_query::{Condition, OnConflict};
use sea_orm::{ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, QueryFilter, QueryOrder, QuerySelect};
use vibevalley_core::CanonicalLink;
use vibevalley_protocol::{
    EntityKind, EntityLink, EntityLinkListRequest, EntityLinkListResult, EntityRef, IssueRelation, IssueRelationKind, LinkOrigin, NoteLinkRef, NoteType,
    RelationKind,
};

use super::{MAX_SQL_BIND_PARAMS, batch_chunk_rows, with_write_tx};
use crate::db::entity::{channel, channel_message, entity_link, issue, note};
use crate::db::{Database, DbError, DbResult, Tx};

const ENTITY_LINK_BATCH_ROWS: usize = batch_chunk_rows(9);

#[derive(Clone)]
pub(crate) struct EntityLinkService {
    db: Arc<Database>,
}

fn synthetic_link_id(source_kind: &str, source_id: &str, kind: &str, target_kind: &str, target_id: &str) -> String {
    format!("{source_kind}:{source_id}:{kind}:{target_kind}:{target_id}")
}

fn canonical_active_model(link: &CanonicalLink) -> entity_link::ActiveModel {
    entity_link::ActiveModel {
        source_kind: Set(link.source.entity_kind().as_str().to_owned()),
        source_id: Set(link.source.id().to_owned()),
        kind: Set(link.kind.as_str().to_owned()),
        target_kind: Set(link.target.entity_kind().as_str().to_owned()),
        target_id: Set(link.target.id().to_owned()),
        origin: Set(link.origin.as_str().to_owned()),
        reason: Set(link.reason.clone()),
        created_by: Set(link.created_by.clone()),
        created_at: Set(link.created_at),
    }
}

fn entity_link_on_conflict() -> OnConflict {
    OnConflict::columns([
        entity_link::Column::SourceKind,
        entity_link::Column::SourceId,
        entity_link::Column::Kind,
        entity_link::Column::TargetKind,
        entity_link::Column::TargetId,
    ])
    .update_columns([
        entity_link::Column::Origin,
        entity_link::Column::Reason,
        entity_link::Column::CreatedBy,
        entity_link::Column::CreatedAt,
    ])
    .to_owned()
}

fn kind_cond(kind: &str, id: &str, as_source: bool) -> Condition {
    if as_source {
        Condition::all()
            .add(entity_link::Column::SourceKind.eq(kind))
            .add(entity_link::Column::SourceId.eq(id))
    } else {
        Condition::all()
            .add(entity_link::Column::TargetKind.eq(kind))
            .add(entity_link::Column::TargetId.eq(id))
    }
}

async fn resolve_issue_numbers_map<C: ConnectionTrait>(conn: &C, ids: &[String]) -> DbResult<HashMap<String, String>> {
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
        let rows: Vec<(i64, String)> = issue::Entity::find()
            .select_only()
            .columns([issue::Column::Number, issue::Column::Id])
            .filter(issue::Column::Number.is_in(chunk.iter().copied()))
            .into_tuple()
            .all(conn)
            .await?;
        for (num, id) in rows {
            out.insert(num.to_string(), id);
        }
    }
    Ok(out)
}

impl EntityLinkService {
    pub(crate) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    pub(crate) async fn upsert(&self, link: &CanonicalLink) -> DbResult<EntityLink> {
        with_write_tx(&self.db, async |tx| self.upsert_in_tx(tx, link).await).await
    }

    pub(crate) async fn upsert_in_tx(&self, tx: &Tx, link: &CanonicalLink) -> DbResult<EntityLink> {
        let sk = link.source.entity_kind().as_str();
        let sid = link.source.id();
        let k = link.kind.as_str();
        let tk = link.target.entity_kind().as_str();
        let tid = link.target.id();

        if link.kind.is_primary_slot() {
            entity_link::Entity::delete_many()
                .filter(entity_link::Column::SourceKind.eq(sk))
                .filter(entity_link::Column::SourceId.eq(sid))
                .filter(entity_link::Column::Kind.eq(k))
                .exec(tx)
                .await?;
        }
        if link.kind == RelationKind::HelperSession {
            entity_link::Entity::delete_many()
                .filter(entity_link::Column::TargetKind.eq(tk))
                .filter(entity_link::Column::TargetId.eq(tid))
                .filter(entity_link::Column::Kind.eq(k))
                .exec(tx)
                .await?;
        }

        entity_link::Entity::insert(canonical_active_model(link))
            .on_conflict(entity_link_on_conflict())
            .exec_without_returning(tx)
            .await?;

        Ok(EntityLink {
            id: synthetic_link_id(sk, sid, k, tk, tid),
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

    pub(crate) async fn delete(&self, source: &EntityRef, kind: RelationKind, target: &EntityRef) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| self.delete_in_tx(tx, source, kind, target).await).await
    }

    pub(crate) async fn delete_in_tx(&self, tx: &Tx, source: &EntityRef, kind: RelationKind, target: &EntityRef) -> DbResult<()> {
        let (src, dst) = if kind.is_symmetric() {
            vibevalley_core::normalize_entity_pair(source.clone(), target.clone())
        } else {
            (source.clone(), target.clone())
        };
        entity_link::Entity::delete_many()
            .filter(entity_link::Column::SourceKind.eq(src.entity_kind().as_str()))
            .filter(entity_link::Column::SourceId.eq(src.id()))
            .filter(entity_link::Column::Kind.eq(kind.as_str()))
            .filter(entity_link::Column::TargetKind.eq(dst.entity_kind().as_str()))
            .filter(entity_link::Column::TargetId.eq(dst.id()))
            .exec(tx)
            .await?;
        Ok(())
    }

    pub(crate) async fn delete_for_entity(&self, kind: EntityKind, id: &str) -> DbResult<()> {
        let id = id.to_owned();
        with_write_tx(&self.db, async |tx| self.delete_for_entity_in_tx(tx, kind, &id).await).await
    }

    pub(crate) async fn delete_for_entity_in_tx(&self, tx: &Tx, kind: EntityKind, id: &str) -> DbResult<()> {
        let k = kind.as_str();
        entity_link::Entity::delete_many()
            .filter(Condition::any().add(kind_cond(k, id, true)).add(kind_cond(k, id, false)))
            .exec(tx)
            .await?;
        Ok(())
    }

    /// Atomically replaces all `origin = 'parsed'` outgoing links for `source`, preserving all `explicit` and `agent` edges.
    pub(crate) async fn replace_parsed_links(&self, source: &EntityRef, links: &[NoteLinkRef], created_by: &str, created_at: i64) -> DbResult<()> {
        let source = source.clone();
        let links = links.to_vec();
        let created_by = created_by.to_owned();
        with_write_tx(&self.db, async |tx| {
            self.replace_parsed_links_in_tx(tx, &source, &links, &created_by, created_at).await
        })
        .await
    }

    pub(crate) async fn replace_parsed_links_in_tx(
        &self,
        tx: &Tx,
        source: &EntityRef,
        links: &[NoteLinkRef],
        created_by: &str,
        created_at: i64,
    ) -> DbResult<()> {
        let sk = source.entity_kind().as_str();
        let sid = source.id();
        entity_link::Entity::delete_many()
            .filter(entity_link::Column::SourceKind.eq(sk))
            .filter(entity_link::Column::SourceId.eq(sid))
            .filter(entity_link::Column::Origin.eq(LinkOrigin::Parsed.as_str()))
            .exec(tx)
            .await?;

        if links.is_empty() {
            return Ok(());
        }

        let issue_candidates: Vec<String> = links.iter().filter(|l| l.kind == EntityKind::Issue).map(|l| l.id.clone()).collect();
        let issue_num_map = resolve_issue_numbers_map(tx, &issue_candidates).await?;

        let mut deduped: BTreeMap<(String, String, String), entity_link::ActiveModel> = BTreeMap::new();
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
            deduped.entry(key).or_insert_with(|| canonical_active_model(&canon));
        }

        let rows: Vec<entity_link::ActiveModel> = deduped.into_values().collect();
        for chunk in rows.chunks(ENTITY_LINK_BATCH_ROWS) {
            entity_link::Entity::insert_many(chunk.iter().cloned())
                .on_conflict(
                    OnConflict::columns([
                        entity_link::Column::SourceKind,
                        entity_link::Column::SourceId,
                        entity_link::Column::Kind,
                        entity_link::Column::TargetKind,
                        entity_link::Column::TargetId,
                    ])
                    .do_nothing()
                    .to_owned(),
                )
                .exec_without_returning(tx)
                .await?;
        }
        Ok(())
    }

    pub(crate) async fn set_explicit_note_issue_in_tx(&self, tx: &Tx, note_id: &str, issue_id: Option<&str>, created_by: &str, at: i64) -> DbResult<()> {
        entity_link::Entity::delete_many()
            .filter(entity_link::Column::SourceKind.eq(EntityKind::Issue.as_str()))
            .filter(entity_link::Column::TargetKind.eq(EntityKind::Note.as_str()))
            .filter(entity_link::Column::TargetId.eq(note_id))
            .filter(entity_link::Column::Kind.eq(RelationKind::Link.as_str()))
            .filter(entity_link::Column::Origin.eq(LinkOrigin::Explicit.as_str()))
            .exec(tx)
            .await?;
        if let Some(iss) = issue_id.map(str::trim).filter(|s| !s.is_empty())
            && let Ok(canon) = CanonicalLink::from_wire(
                EntityRef::Issue { id: iss.to_owned() },
                RelationKind::Link,
                EntityRef::Note { id: note_id.to_owned() },
                LinkOrigin::Explicit,
                None,
                created_by,
                at,
            )
        {
            let _ = self.upsert_in_tx(tx, &canon).await?;
        }
        Ok(())
    }

    pub(crate) async fn set_explicit_note_channel_in_tx(&self, tx: &Tx, note_id: &str, channel_id: &str, created_by: &str, at: i64) -> DbResult<()> {
        let ch = channel_id.trim();
        if ch.is_empty() {
            return Ok(());
        }
        entity_link::Entity::delete_many()
            .filter(entity_link::Column::SourceKind.eq(EntityKind::Channel.as_str()))
            .filter(entity_link::Column::TargetKind.eq(EntityKind::Note.as_str()))
            .filter(entity_link::Column::TargetId.eq(note_id))
            .filter(entity_link::Column::Kind.eq(RelationKind::Link.as_str()))
            .filter(entity_link::Column::Origin.eq(LinkOrigin::Explicit.as_str()))
            .exec(tx)
            .await?;
        if let Ok(canon) = CanonicalLink::from_wire(
            EntityRef::Channel { id: ch.to_owned() },
            RelationKind::Link,
            EntityRef::Note { id: note_id.to_owned() },
            LinkOrigin::Explicit,
            None,
            created_by,
            at,
        ) {
            let _ = self.upsert_in_tx(tx, &canon).await?;
        }
        Ok(())
    }

    pub(crate) async fn set_primary_thread_in_tx(tx: &Tx, issue_id: &str, channel_id: &str, at: i64) -> DbResult<()> {
        let canon = CanonicalLink::primary_thread(issue_id, channel_id, "system", at).map_err(|e| DbError::custom(e.to_string()))?;
        entity_link::Entity::delete_many()
            .filter(entity_link::Column::SourceKind.eq(EntityKind::Issue.as_str()))
            .filter(entity_link::Column::SourceId.eq(canon.source.id()))
            .filter(entity_link::Column::Kind.eq(RelationKind::PrimaryThread.as_str()))
            .exec(tx)
            .await?;
        entity_link::Entity::insert(canonical_active_model(&canon))
            .on_conflict(entity_link_on_conflict())
            .exec_without_returning(tx)
            .await?;
        Ok(())
    }

    pub(crate) async fn set_helper_session_in_tx(tx: &Tx, issue_id: &str, session_id: &str, at: i64) -> DbResult<()> {
        let canon = CanonicalLink::helper_session(issue_id, session_id, "system", at).map_err(|e| DbError::custom(e.to_string()))?;
        entity_link::Entity::delete_many()
            .filter(entity_link::Column::TargetKind.eq(EntityKind::Session.as_str()))
            .filter(entity_link::Column::TargetId.eq(canon.target.id()))
            .filter(entity_link::Column::Kind.eq(RelationKind::HelperSession.as_str()))
            .exec(tx)
            .await?;
        entity_link::Entity::insert(canonical_active_model(&canon))
            .on_conflict(entity_link_on_conflict())
            .exec_without_returning(tx)
            .await?;
        Ok(())
    }

    pub(crate) async fn sync_primary_project_in_tx(&self, tx: &Tx, subject: &EntityRef, project: Option<&str>, created_by: &str, at: i64) -> DbResult<()> {
        let clean = project.map(str::trim).filter(|s| !s.is_empty());
        match clean {
            Some(repo_id) => {
                if let Ok(primary) = CanonicalLink::primary_project(subject.clone(), repo_id, created_by, at) {
                    let _ = self.upsert_in_tx(tx, &primary).await?;
                }
                if let Ok(member) = CanonicalLink::in_project(subject.clone(), repo_id, LinkOrigin::Explicit, None, created_by, at) {
                    let _ = self.upsert_in_tx(tx, &member).await?;
                }
            }
            None => {
                entity_link::Entity::delete_many()
                    .filter(entity_link::Column::SourceKind.eq(subject.entity_kind().as_str()))
                    .filter(entity_link::Column::SourceId.eq(subject.id()))
                    .filter(entity_link::Column::Kind.eq(RelationKind::PrimaryProject.as_str()))
                    .exec(tx)
                    .await?;
            }
        }
        Ok(())
    }

    pub(crate) async fn find_primary_source(&self, target_kind: EntityKind, target_id: &str, kind: RelationKind) -> DbResult<Option<String>> {
        let found: Option<(String,)> = entity_link::Entity::find()
            .select_only()
            .column(entity_link::Column::SourceId)
            .filter(entity_link::Column::TargetKind.eq(target_kind.as_str()))
            .filter(entity_link::Column::TargetId.eq(target_id))
            .filter(entity_link::Column::Kind.eq(kind.as_str()))
            .into_tuple()
            .one(self.db.read_conn())
            .await?;
        Ok(found.map(|(s,)| s))
    }

    pub(crate) async fn list_links_by_kind(&self, kind: RelationKind) -> DbResult<Vec<(String, String, String)>> {
        let rows: Vec<(String, String, String)> = entity_link::Entity::find()
            .select_only()
            .columns([entity_link::Column::SourceKind, entity_link::Column::SourceId, entity_link::Column::TargetId])
            .filter(entity_link::Column::Kind.eq(kind.as_str()))
            .order_by_asc(entity_link::Column::CreatedAt)
            .order_by_asc(entity_link::Column::TargetId)
            .into_tuple()
            .all(self.db.read_conn())
            .await?;
        Ok(rows)
    }

    pub(crate) async fn helper_session_ids_for_issues(&self, issue_ids: &[String]) -> DbResult<Vec<String>> {
        let mut out = Vec::new();
        for chunk in issue_ids.chunks(MAX_SQL_BIND_PARAMS) {
            let ids: Vec<String> = entity_link::Entity::find()
                .select_only()
                .column(entity_link::Column::TargetId)
                .filter(entity_link::Column::SourceKind.eq(EntityKind::Issue.as_str()))
                .filter(entity_link::Column::SourceId.is_in(chunk.iter().cloned()))
                .filter(entity_link::Column::TargetKind.eq(EntityKind::Session.as_str()))
                .filter(entity_link::Column::Kind.eq(RelationKind::HelperSession.as_str()))
                .into_tuple()
                .all(self.db.read_conn())
                .await?;
            out.extend(ids);
        }
        Ok(out)
    }

    pub(crate) async fn replace_issue_relations(&self, issue_id: &str, relations: &[IssueRelation], created_by: &str, at: i64) -> DbResult<()> {
        let issue_id = issue_id.to_owned();
        let relations = relations.to_vec();
        let created_by = created_by.to_owned();
        with_write_tx(&self.db, async |tx| {
            self.replace_issue_relations_in_tx(tx, &issue_id, &relations, &created_by, at).await
        })
        .await
    }

    pub(crate) async fn linked_channel_ids_for_note(&self, note_id: &str) -> DbResult<Vec<String>> {
        let direct: Vec<String> = entity_link::Entity::find()
            .select_only()
            .column(entity_link::Column::SourceId)
            .filter(entity_link::Column::SourceKind.eq(EntityKind::Channel.as_str()))
            .filter(entity_link::Column::TargetKind.eq(EntityKind::Note.as_str()))
            .filter(entity_link::Column::TargetId.eq(note_id))
            .into_tuple()
            .all(self.db.read_conn())
            .await?;

        let msg_ids: Vec<String> = entity_link::Entity::find()
            .select_only()
            .column(entity_link::Column::SourceId)
            .filter(entity_link::Column::SourceKind.eq(EntityKind::Message.as_str()))
            .filter(entity_link::Column::TargetKind.eq(EntityKind::Note.as_str()))
            .filter(entity_link::Column::TargetId.eq(note_id))
            .into_tuple()
            .all(self.db.read_conn())
            .await?;

        let mut seen: BTreeSet<String> = direct.into_iter().collect();
        for chunk in msg_ids.chunks(MAX_SQL_BIND_PARAMS) {
            let channels: Vec<String> = channel_message::Entity::find()
                .select_only()
                .column(channel_message::Column::ChannelId)
                .filter(channel_message::Column::Id.is_in(chunk.iter().cloned()))
                .filter(channel_message::Column::DeletedAt.is_null())
                .into_tuple()
                .all(self.db.read_conn())
                .await?;
            seen.extend(channels);
        }
        Ok(seen.into_iter().collect())
    }

    pub(crate) async fn replace_issue_relations_in_tx(&self, tx: &Tx, issue_id: &str, relations: &[IssueRelation], created_by: &str, at: i64) -> DbResult<()> {
        // Delete existing explicit issue-to-issue `related` (either direction) and outgoing `duplicate`.
        entity_link::Entity::delete_many()
            .filter(entity_link::Column::Origin.eq(LinkOrigin::Explicit.as_str()))
            .filter(
                Condition::any()
                    .add(
                        Condition::all()
                            .add(entity_link::Column::SourceKind.eq(EntityKind::Issue.as_str()))
                            .add(entity_link::Column::SourceId.eq(issue_id))
                            .add(entity_link::Column::TargetKind.eq(EntityKind::Issue.as_str()))
                            .add(entity_link::Column::Kind.is_in([RelationKind::Related.as_str(), RelationKind::Duplicate.as_str()])),
                    )
                    .add(
                        Condition::all()
                            .add(entity_link::Column::TargetKind.eq(EntityKind::Issue.as_str()))
                            .add(entity_link::Column::TargetId.eq(issue_id))
                            .add(entity_link::Column::SourceKind.eq(EntityKind::Issue.as_str()))
                            .add(entity_link::Column::Kind.is_in([RelationKind::Related.as_str(), RelationKind::Duplicate.as_str()])),
                    ),
            )
            .exec(tx)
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
            self.upsert_in_tx(tx, &canon).await?;
        }
        Ok(())
    }

    pub(crate) async fn list_for_entity(&self, req: &EntityLinkListRequest) -> DbResult<EntityLinkListResult> {
        let kind_str = req.entity_kind.as_str();
        let mut out_q = entity_link::Entity::find()
            .filter(entity_link::Column::SourceKind.eq(kind_str))
            .filter(entity_link::Column::SourceId.eq(&req.entity_id));
        let mut back_q = entity_link::Entity::find()
            .filter(entity_link::Column::TargetKind.eq(kind_str))
            .filter(entity_link::Column::TargetId.eq(&req.entity_id));

        match req.kind {
            Some(filter_kind) => {
                out_q = out_q.filter(entity_link::Column::Kind.eq(filter_kind.as_str()));
                back_q = back_q.filter(entity_link::Column::Kind.eq(filter_kind.as_str()));
            }
            None => {
                out_q = out_q.filter(entity_link::Column::Kind.ne(RelationKind::HelperSession.as_str()));
                back_q = back_q.filter(entity_link::Column::Kind.ne(RelationKind::HelperSession.as_str()));
            }
        }
        if let Some(origin) = req.origin {
            out_q = out_q.filter(entity_link::Column::Origin.eq(origin.as_str()));
            back_q = back_q.filter(entity_link::Column::Origin.eq(origin.as_str()));
        }

        let outgoing_rows = out_q.order_by_asc(entity_link::Column::CreatedAt).all(self.db.read_conn()).await?;
        let backlink_rows = back_q.order_by_asc(entity_link::Column::CreatedAt).all(self.db.read_conn()).await?;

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
            if let Some(tk) = EntityKind::parse(&row.target_kind) {
                collect_target(
                    tk,
                    &row.target_id,
                    &mut needed_notes,
                    &mut needed_issues,
                    &mut needed_issue_nums,
                    &mut needed_channels,
                );
            }
        }
        for row in &backlink_rows {
            if let Some(sk) = EntityKind::parse(&row.source_kind) {
                collect_target(
                    sk,
                    &row.source_id,
                    &mut needed_notes,
                    &mut needed_issues,
                    &mut needed_issue_nums,
                    &mut needed_channels,
                );
            }
        }

        let mut resolved_notes: HashMap<String, (String, Option<NoteType>)> = HashMap::with_capacity(needed_notes.len());
        let note_ids: Vec<String> = needed_notes.into_iter().collect();
        for chunk in note_ids.chunks(MAX_SQL_BIND_PARAMS) {
            let rows: Vec<(String, String, String)> = note::Entity::find()
                .select_only()
                .columns([note::Column::Id, note::Column::Title, note::Column::NoteType])
                .filter(note::Column::Id.is_in(chunk.iter().cloned()))
                .into_tuple()
                .all(self.db.read_conn())
                .await?;
            for (id, title, note_type) in rows {
                resolved_notes.insert(id, (title, NoteType::parse(&note_type)));
            }
        }

        let mut resolved_issues: HashMap<String, (String, i64)> = HashMap::with_capacity(needed_issues.len());
        let mut issue_by_num: HashMap<String, String> = HashMap::with_capacity(needed_issue_nums.len());
        let issue_ids: Vec<String> = needed_issues.into_iter().collect();
        for chunk in issue_ids.chunks(MAX_SQL_BIND_PARAMS) {
            let rows: Vec<(String, String, i64)> = issue::Entity::find()
                .select_only()
                .columns([issue::Column::Id, issue::Column::Title, issue::Column::Number])
                .filter(issue::Column::Id.is_in(chunk.iter().cloned()))
                .into_tuple()
                .all(self.db.read_conn())
                .await?;
            for (id, title, number) in rows {
                issue_by_num.insert(number.to_string(), format!("#{number} {title}"));
                resolved_issues.insert(id, (title, number));
            }
        }
        let missing_nums: Vec<i64> = needed_issue_nums.into_iter().filter(|n| !issue_by_num.contains_key(&n.to_string())).collect();
        for chunk in missing_nums.chunks(MAX_SQL_BIND_PARAMS) {
            let rows: Vec<(String, String, i64)> = issue::Entity::find()
                .select_only()
                .columns([issue::Column::Id, issue::Column::Title, issue::Column::Number])
                .filter(issue::Column::Number.is_in(chunk.iter().copied()))
                .into_tuple()
                .all(self.db.read_conn())
                .await?;
            for (id, title, number) in rows {
                issue_by_num.insert(number.to_string(), format!("#{number} {title}"));
                resolved_issues.insert(id, (title, number));
            }
        }

        let mut resolved_channels: HashMap<String, String> = HashMap::with_capacity(needed_channels.len());
        let channel_ids: Vec<String> = needed_channels.into_iter().collect();
        for chunk in channel_ids.chunks(MAX_SQL_BIND_PARAMS) {
            let rows: Vec<(String, Option<String>, String)> = channel::Entity::find()
                .select_only()
                .columns([channel::Column::Id, channel::Column::Name, channel::Column::ChannelType])
                .filter(channel::Column::Id.is_in(chunk.iter().cloned()))
                .into_tuple()
                .all(self.db.read_conn())
                .await?;
            for (id, name, ty) in rows {
                let display = match name.filter(|n| !n.trim().is_empty()) {
                    Some(n) => format!("#{n}"),
                    None if ty == "thread" => format!("Thread {id}"),
                    None => id.clone(),
                };
                resolved_channels.insert(id, display);
            }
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

        let to_wire = |r: entity_link::Model, for_target: bool| -> Option<EntityLink> {
            let sk = EntityKind::parse(&r.source_kind)?;
            let tk = EntityKind::parse(&r.target_kind)?;
            let rel = RelationKind::parse(&r.kind)?;
            let origin = LinkOrigin::parse(&r.origin).unwrap_or(LinkOrigin::Explicit);
            let (title, note_type) = if for_target {
                resolve_meta(tk, &r.target_id)
            } else {
                resolve_meta(sk, &r.source_id)
            };
            Some(EntityLink {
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
            })
        };

        Ok(EntityLinkListResult {
            outgoing: outgoing_rows.into_iter().filter_map(|r| to_wire(r, true)).collect(),
            backlinks: backlink_rows.into_iter().filter_map(|r| to_wire(r, false)).collect(),
        })
    }
}

async fn load_issue_links_map<C: ConnectionTrait>(
    conn: &C,
    issue_ids: &[String],
) -> DbResult<(HashMap<String, Vec<IssueRelation>>, HashMap<String, Vec<String>>)> {
    if issue_ids.is_empty() {
        return Ok((HashMap::new(), HashMap::new()));
    }
    let mut relations_map: HashMap<String, Vec<IssueRelation>> = HashMap::new();
    let mut projects_map: HashMap<String, BTreeSet<String>> = HashMap::new();
    let mut primary_projects: HashMap<String, String> = HashMap::new();

    for chunk in issue_ids.chunks(MAX_SQL_BIND_PARAMS) {
        let out_rows = entity_link::Entity::find()
            .filter(entity_link::Column::SourceKind.eq(EntityKind::Issue.as_str()))
            .filter(entity_link::Column::SourceId.is_in(chunk.iter().cloned()))
            .filter(entity_link::Column::Kind.is_in([
                RelationKind::Related.as_str(),
                RelationKind::Duplicate.as_str(),
                RelationKind::PrimaryProject.as_str(),
                RelationKind::InProject.as_str(),
            ]))
            .order_by_asc(entity_link::Column::CreatedAt)
            .all(conn)
            .await?;

        for row in out_rows {
            match RelationKind::parse(&row.kind) {
                Some(RelationKind::Related) if row.target_kind == EntityKind::Issue.as_str() => {
                    let rel = IssueRelation {
                        kind: IssueRelationKind::Related,
                        issue: row.target_id,
                    };
                    let entry = relations_map.entry(row.source_id).or_default();
                    if !entry.contains(&rel) {
                        entry.push(rel);
                    }
                }
                Some(RelationKind::Duplicate) if row.target_kind == EntityKind::Issue.as_str() => {
                    let rel = IssueRelation {
                        kind: IssueRelationKind::Duplicate,
                        issue: row.target_id,
                    };
                    let entry = relations_map.entry(row.source_id).or_default();
                    if !entry.contains(&rel) {
                        entry.push(rel);
                    }
                }
                Some(RelationKind::PrimaryProject) if row.target_kind == EntityKind::Project.as_str() => {
                    primary_projects.insert(row.source_id.clone(), row.target_id.clone());
                    projects_map.entry(row.source_id).or_default().insert(row.target_id);
                }
                Some(RelationKind::InProject) if row.target_kind == EntityKind::Project.as_str() => {
                    projects_map.entry(row.source_id).or_default().insert(row.target_id);
                }
                _ => {}
            }
        }

        let back_rows = entity_link::Entity::find()
            .filter(entity_link::Column::TargetKind.eq(EntityKind::Issue.as_str()))
            .filter(entity_link::Column::TargetId.is_in(chunk.iter().cloned()))
            .filter(entity_link::Column::Kind.is_in([RelationKind::Related.as_str(), RelationKind::Duplicate.as_str()]))
            .order_by_asc(entity_link::Column::CreatedAt)
            .all(conn)
            .await?;

        for row in back_rows {
            if row.source_kind != EntityKind::Issue.as_str() {
                continue;
            }
            let kind = if row.kind == RelationKind::Duplicate.as_str() {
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

pub(super) async fn hydrate_issue_links<C: ConnectionTrait>(conn: &C, issues: &mut [vibevalley_protocol::Issue]) -> DbResult<()> {
    if issues.is_empty() {
        return Ok(());
    }
    let issue_ids: Vec<String> = issues.iter().map(|i| i.id.clone()).collect();
    let (mut relations_map, mut projects_map) = load_issue_links_map(conn, &issue_ids).await?;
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
