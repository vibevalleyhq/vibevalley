use serde::{Deserialize, Serialize};

use crate::db::column::DbJson;
use crate::db::enums::{DbPublishPlatform, DbPullRequestState};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct KnownPullEvent {
    pub key: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bot_round_key: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bot_round: Option<i64>,
}

vibevalley_kit::sql_table! {
    pub cols ("pull") -> Row {
        pub id: String,
        pub platform: DbPublishPlatform,
        pub repo: String,
        pub number: i64,
        pub url: String,
        pub branch: String,
        pub base: String,
        pub state: DbPullRequestState,
        pub issue_id: Option<String>,
        pub check_fingerprint: String,
        pub check_revision: i64,
        pub known_events: DbJson<Vec<KnownPullEvent>>,
        pub created_at: i64,
        pub updated_at: i64,
    }
}

pub use cols::TABLE;
