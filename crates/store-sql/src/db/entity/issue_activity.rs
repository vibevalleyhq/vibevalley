use vibevalley_protocol::{ActorRef, IssueActivityPayload};

use crate::db::column::DbJson;

v_db::sql_table! {
    pub cols ("issue_activity") -> Row {
        pub id: String,
        pub issue_id: String,
        pub kind: String,
        pub actor: DbJson<ActorRef>,
        pub payload: DbJson<IssueActivityPayload>,
        pub created_at: i64,
    }
}

pub use cols::TABLE;
