use vibevalley_protocol::{ActorRef, IssueActivityPayload};

use v_db::Json;

v_db::sql_table! {
    pub cols ("issue_activity") -> Row {
        pub id: String,
        pub issue_id: String,
        pub kind: String,
        pub actor: Json<ActorRef>,
        pub payload: Json<IssueActivityPayload>,
        pub created_at: i64,
    }
}

pub use cols::TABLE;
