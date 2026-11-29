//! Dual-backend persistence for unified room-scoped channel participants,
//! mentions, and read watermarks (`channel_participant`, `channel_mention`).

use sea_orm::sea_query::{Alias, Expr, Func, OnConflict};
use sea_orm::{ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, QueryFilter, QueryOrder, Update};

use super::ChannelService;
use crate::db::entity::{channel_mention, channel_participant};
use crate::db::{DbResult, Tx};

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ParticipantRow {
    pub channel_id: String,
    pub id: String,
    pub kind: String,
    pub name: String,
    pub agent_id: Option<String>,
    pub is_home: bool,
    pub from_number: Option<i64>,
    pub read_number: i64,
    pub read_at: Option<i64>,
    pub joined_at: i64,
    pub left_at: Option<i64>,
}

impl ParticipantRow {
    pub(crate) fn directory(id: impl Into<String>, kind: impl Into<String>, name: impl Into<String>, agent_id: Option<String>, at: i64) -> Self {
        Self {
            channel_id: String::new(),
            id: id.into(),
            kind: kind.into(),
            name: name.into(),
            agent_id,
            is_home: false,
            from_number: None,
            read_number: 0,
            read_at: None,
            joined_at: at,
            left_at: None,
        }
    }
}

impl From<channel_participant::Model> for ParticipantRow {
    fn from(r: channel_participant::Model) -> Self {
        Self {
            channel_id: r.channel_id,
            id: r.participant_id,
            kind: r.kind,
            name: r.name,
            agent_id: r.agent_id,
            is_home: r.is_home,
            from_number: r.from_number,
            read_number: r.read_number,
            read_at: r.read_at,
            joined_at: r.joined_at,
            left_at: r.left_at,
        }
    }
}

fn infer_identity(participant_id: &str, dir: Option<ParticipantRow>, at: i64) -> (String, String, Option<String>, i64) {
    if let Some(p) = dir {
        return (p.kind, p.name, p.agent_id, std::cmp::Ord::max(p.joined_at, at));
    }
    if participant_id == "user:self" || participant_id == "user" {
        return ("user".into(), "用户".into(), None, at);
    }
    if let Some(agent) = participant_id.strip_prefix("agent:") {
        return ("agent".into(), agent.to_owned(), Some(agent.to_owned()), at);
    }
    if participant_id == "system" {
        return ("system".into(), "System".into(), None, at);
    }
    ("agent".into(), participant_id.to_owned(), None, at)
}

async fn directory_row<C: ConnectionTrait>(conn: &C, participant_id: &str) -> DbResult<Option<ParticipantRow>> {
    Ok(channel_participant::Entity::find_by_id((String::new(), participant_id.to_owned()))
        .one(conn)
        .await?
        .map(Into::into))
}

async fn upsert_directory_and_optional_room_impl<C: ConnectionTrait>(conn: &C, p: &ParticipantRow) -> DbResult<()> {
    // 1. Always keep global directory row `(channel_id = "", participant_id)` fresh.
    let dir_model = channel_participant::ActiveModel {
        channel_id: Set(String::new()),
        participant_id: Set(p.id.clone()),
        kind: Set(p.kind.clone()),
        name: Set(p.name.clone()),
        agent_id: Set(p.agent_id.clone()),
        is_home: Set(false),
        from_number: Set(None),
        read_number: Set(0),
        read_at: Set(None),
        joined_at: Set(p.joined_at),
        left_at: Set(p.left_at),
    };
    let dir_conflict = OnConflict::columns([channel_participant::Column::ChannelId, channel_participant::Column::ParticipantId])
        .update_columns([
            channel_participant::Column::Kind,
            channel_participant::Column::Name,
            channel_participant::Column::AgentId,
        ])
        .value(channel_participant::Column::LeftAt, Expr::val(p.left_at))
        .to_owned();
    channel_participant::Entity::insert(dir_model)
        .on_conflict(dir_conflict)
        .exec_without_returning(conn)
        .await?;

    // 2. If room-scoped fields are set (`!p.channel_id.is_empty()`), upsert that room row too.
    if !p.channel_id.is_empty() {
        let room_model = channel_participant::ActiveModel {
            channel_id: Set(p.channel_id.clone()),
            participant_id: Set(p.id.clone()),
            kind: Set(p.kind.clone()),
            name: Set(p.name.clone()),
            agent_id: Set(p.agent_id.clone()),
            is_home: Set(p.is_home),
            from_number: Set(p.from_number),
            read_number: Set(p.read_number),
            read_at: Set(p.read_at),
            joined_at: Set(p.joined_at),
            left_at: Set(p.left_at),
        };
        let existing_from = Expr::col((channel_participant::Entity, channel_participant::Column::FromNumber));
        let incoming_from = Expr::col((Alias::new("excluded"), channel_participant::Column::FromNumber));
        let existing_home = Expr::col((channel_participant::Entity, channel_participant::Column::IsHome));
        let incoming_home = Expr::col((Alias::new("excluded"), channel_participant::Column::IsHome));
        let existing_read = Expr::col((channel_participant::Entity, channel_participant::Column::ReadNumber));
        let incoming_read = Expr::col((Alias::new("excluded"), channel_participant::Column::ReadNumber));
        let next_read = Expr::case(existing_read.clone().gte(incoming_read.clone()), existing_read).finally(incoming_read);

        let room_conflict = OnConflict::columns([channel_participant::Column::ChannelId, channel_participant::Column::ParticipantId])
            .update_columns([
                channel_participant::Column::Kind,
                channel_participant::Column::Name,
                channel_participant::Column::AgentId,
            ])
            .value(channel_participant::Column::IsHome, Expr::expr(existing_home.or(incoming_home)))
            .value(channel_participant::Column::FromNumber, Func::coalesce([existing_from, incoming_from]))
            .value(channel_participant::Column::ReadNumber, Expr::expr(next_read))
            .value(
                channel_participant::Column::ReadAt,
                Func::coalesce([
                    Expr::col((Alias::new("excluded"), channel_participant::Column::ReadAt)),
                    Expr::col((channel_participant::Entity, channel_participant::Column::ReadAt)),
                ]),
            )
            .value(channel_participant::Column::LeftAt, Expr::val(p.left_at))
            .to_owned();
        channel_participant::Entity::insert(room_model)
            .on_conflict(room_conflict)
            .exec_without_returning(conn)
            .await?;
    }
    Ok(())
}

async fn add_participant_impl<C: ConnectionTrait>(conn: &C, id: &str, kind: &str, name: &str, at: i64) -> DbResult<()> {
    let model = channel_participant::ActiveModel {
        channel_id: Set(String::new()),
        participant_id: Set(id.to_owned()),
        kind: Set(kind.to_owned()),
        name: Set(name.to_owned()),
        agent_id: Set(None),
        is_home: Set(false),
        from_number: Set(None),
        read_number: Set(0),
        read_at: Set(None),
        joined_at: Set(at),
        left_at: Set(None),
    };
    channel_participant::Entity::insert(model)
        .on_conflict(
            OnConflict::columns([channel_participant::Column::ChannelId, channel_participant::Column::ParticipantId])
                .do_nothing()
                .to_owned(),
        )
        .exec_without_returning(conn)
        .await?;
    Ok(())
}

async fn participant_left_impl<C: ConnectionTrait>(conn: &C, id: &str, at: i64) -> DbResult<()> {
    Update::many(channel_participant::Entity)
        .col_expr(channel_participant::Column::LeftAt, Expr::value(Some(at)))
        .filter(channel_participant::Column::ParticipantId.eq(id))
        .filter(channel_participant::Column::LeftAt.is_null())
        .exec(conn)
        .await?;
    Ok(())
}

async fn participants_impl<C: ConnectionTrait>(conn: &C) -> DbResult<Vec<ParticipantRow>> {
    Ok(channel_participant::Entity::find()
        .order_by_asc(channel_participant::Column::JoinedAt)
        .order_by_asc(channel_participant::Column::ChannelId)
        .order_by_asc(channel_participant::Column::ParticipantId)
        .all(conn)
        .await?
        .into_iter()
        .map(Into::into)
        .collect())
}

async fn add_member_impl<C: ConnectionTrait>(conn: &C, channel_id: &str, participant: &str, from: i64, is_home: bool) -> DbResult<()> {
    let dir = directory_row(conn, participant).await?;
    let (kind, name, agent_id, joined_at) = infer_identity(participant, dir, 0);
    let model = channel_participant::ActiveModel {
        channel_id: Set(channel_id.to_owned()),
        participant_id: Set(participant.to_owned()),
        kind: Set(kind),
        name: Set(name),
        agent_id: Set(agent_id),
        is_home: Set(is_home),
        from_number: Set(Some(from)),
        read_number: Set(0),
        read_at: Set(None),
        joined_at: Set(joined_at),
        left_at: Set(None),
    };
    let existing_from = Expr::col((channel_participant::Entity, channel_participant::Column::FromNumber));
    let incoming_from = Expr::col((Alias::new("excluded"), channel_participant::Column::FromNumber));
    let existing_home = Expr::col((channel_participant::Entity, channel_participant::Column::IsHome));
    let incoming_home = Expr::col((Alias::new("excluded"), channel_participant::Column::IsHome));
    let on_conflict = OnConflict::columns([channel_participant::Column::ChannelId, channel_participant::Column::ParticipantId])
        .value(channel_participant::Column::FromNumber, Func::coalesce([existing_from, incoming_from]))
        .value(channel_participant::Column::IsHome, Expr::expr(existing_home.or(incoming_home)))
        .value(channel_participant::Column::LeftAt, Expr::val(Option::<i64>::None))
        .to_owned();
    channel_participant::Entity::insert(model)
        .on_conflict(on_conflict)
        .exec_without_returning(conn)
        .await?;
    Ok(())
}

async fn mark_member_left_impl<C: ConnectionTrait>(conn: &C, channel_id: Option<&str>, participant: &str, at: i64) -> DbResult<()> {
    let mut query = Update::many(channel_participant::Entity)
        .col_expr(channel_participant::Column::LeftAt, Expr::value(Some(at)))
        .filter(channel_participant::Column::ParticipantId.eq(participant))
        .filter(channel_participant::Column::FromNumber.is_not_null())
        .filter(channel_participant::Column::LeftAt.is_null());
    if let Some(ch) = channel_id {
        query = query.filter(channel_participant::Column::ChannelId.eq(ch));
    } else {
        query = query.filter(channel_participant::Column::ChannelId.ne(""));
    }
    query.exec(conn).await?;
    Ok(())
}

async fn insert_mention_impl<C: ConnectionTrait>(conn: &C, message: &str, target: &str) -> DbResult<()> {
    let model = channel_mention::ActiveModel {
        message_id: Set(message.to_owned()),
        target_id: Set(target.to_owned()),
    };
    channel_mention::Entity::insert(model)
        .on_conflict(
            OnConflict::columns([channel_mention::Column::MessageId, channel_mention::Column::TargetId])
                .do_nothing()
                .to_owned(),
        )
        .exec_without_returning(conn)
        .await?;
    Ok(())
}

async fn delete_mentions_for_message_impl<C: ConnectionTrait>(conn: &C, message: &str) -> DbResult<()> {
    channel_mention::Entity::delete_many()
        .filter(channel_mention::Column::MessageId.eq(message))
        .exec(conn)
        .await?;
    Ok(())
}

pub(super) async fn set_read_cursor_impl<C: ConnectionTrait>(conn: &C, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
    let dir = directory_row(conn, participant).await?;
    let (kind, name, agent_id, joined_at) = infer_identity(participant, dir, at);
    let model = channel_participant::ActiveModel {
        channel_id: Set(channel_id.to_owned()),
        participant_id: Set(participant.to_owned()),
        kind: Set(kind),
        name: Set(name),
        agent_id: Set(agent_id),
        is_home: Set(false),
        from_number: Set(None),
        read_number: Set(upto),
        read_at: Set(Some(at)),
        joined_at: Set(joined_at),
        left_at: Set(None),
    };
    let existing = Expr::col((channel_participant::Entity, channel_participant::Column::ReadNumber));
    let incoming = Expr::col((Alias::new("excluded"), channel_participant::Column::ReadNumber));
    let next_num = Expr::case(existing.clone().gte(incoming.clone()), existing).finally(incoming);
    let on_conflict = OnConflict::columns([channel_participant::Column::ChannelId, channel_participant::Column::ParticipantId])
        .value(channel_participant::Column::ReadNumber, Expr::expr(next_num))
        .update_column(channel_participant::Column::ReadAt)
        .to_owned();
    channel_participant::Entity::insert(model)
        .on_conflict(on_conflict)
        .exec_without_returning(conn)
        .await?;
    Ok(())
}

async fn read_cursor_impl<C: ConnectionTrait>(conn: &C, participant: &str, channel_id: &str) -> DbResult<Option<i64>> {
    Ok(channel_participant::Entity::find_by_id((channel_id.to_owned(), participant.to_owned()))
        .one(conn)
        .await?
        .map(|r| r.read_number))
}

async fn mark_unread_impl<C: ConnectionTrait>(conn: &C, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
    let dir = directory_row(conn, participant).await?;
    let (kind, name, agent_id, joined_at) = infer_identity(participant, dir, at);
    let model = channel_participant::ActiveModel {
        channel_id: Set(channel_id.to_owned()),
        participant_id: Set(participant.to_owned()),
        kind: Set(kind),
        name: Set(name),
        agent_id: Set(agent_id),
        is_home: Set(false),
        from_number: Set(None),
        read_number: Set(upto),
        read_at: Set(Some(at)),
        joined_at: Set(joined_at),
        left_at: Set(None),
    };
    let on_conflict = OnConflict::columns([channel_participant::Column::ChannelId, channel_participant::Column::ParticipantId])
        .update_columns([channel_participant::Column::ReadNumber, channel_participant::Column::ReadAt])
        .to_owned();
    channel_participant::Entity::insert(model)
        .on_conflict(on_conflict)
        .exec_without_returning(conn)
        .await?;
    Ok(())
}

impl ChannelService {
    pub(crate) async fn upsert_participant(&self, p: &ParticipantRow) -> DbResult<()> {
        upsert_directory_and_optional_room_impl(self.db.write_conn(), p).await
    }

    pub(crate) async fn upsert_participant_in_tx(&self, tx: &Tx, p: &ParticipantRow) -> DbResult<()> {
        upsert_directory_and_optional_room_impl(tx, p).await
    }

    pub(crate) async fn add_participant(&self, id: &str, kind: &str, name: &str, at: i64) -> DbResult<()> {
        add_participant_impl(self.db.write_conn(), id, kind, name, at).await
    }

    pub(crate) async fn participant_left_in_tx(&self, tx: &Tx, id: &str, at: i64) -> DbResult<()> {
        participant_left_impl(tx, id, at).await
    }

    pub(crate) async fn participants(&self) -> DbResult<Vec<ParticipantRow>> {
        participants_impl(self.db.read_conn()).await
    }

    pub(crate) async fn add_member(&self, channel_id: &str, participant: &str, from: i64) -> DbResult<()> {
        add_member_impl(self.db.write_conn(), channel_id, participant, from, false).await
    }

    pub(crate) async fn add_member_in_tx(&self, tx: &Tx, channel_id: &str, participant: &str, from: i64, is_home: bool) -> DbResult<()> {
        add_member_impl(tx, channel_id, participant, from, is_home).await
    }

    pub(crate) async fn remove_member_in_tx(&self, tx: &Tx, channel_id: &str, participant: &str, at: i64) -> DbResult<()> {
        mark_member_left_impl(tx, Some(channel_id), participant, at).await
    }

    pub(crate) async fn remove_from_all_in_tx(&self, tx: &Tx, participant: &str, at: i64) -> DbResult<()> {
        mark_member_left_impl(tx, None, participant, at).await
    }

    pub(crate) async fn insert_mention_in_tx(&self, tx: &Tx, message: &str, target: &str) -> DbResult<()> {
        insert_mention_impl(tx, message, target).await
    }

    pub(crate) async fn delete_mentions_for_message_in_tx(&self, tx: &Tx, message: &str) -> DbResult<()> {
        delete_mentions_for_message_impl(tx, message).await
    }

    pub(crate) async fn set_read_cursor(&self, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
        set_read_cursor_impl(self.db.write_conn(), participant, channel_id, upto, at).await
    }

    pub(crate) async fn set_read_cursor_in_tx(&self, tx: &Tx, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
        set_read_cursor_impl(tx, participant, channel_id, upto, at).await
    }

    pub(crate) async fn read_cursor(&self, participant: &str, channel_id: &str) -> DbResult<Option<i64>> {
        read_cursor_impl(self.db.read_conn(), participant, channel_id).await
    }

    pub(crate) async fn mark_unread_in_tx(&self, tx: &Tx, participant: &str, channel_id: &str, upto: i64, at: i64) -> DbResult<()> {
        mark_unread_impl(tx, participant, channel_id, upto, at).await
    }
}
