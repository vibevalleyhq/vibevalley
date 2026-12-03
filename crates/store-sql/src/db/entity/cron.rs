use vibevalley_protocol::CronWhen;

use crate::db::column::DbJson;
use crate::db::enums::DbActorKind;

vibevalley_kit::sql_table! {
    pub cols ("cron") -> Row {
        pub id: String,
        pub name: String,
        pub body: String,
        pub channel_id: String,
        pub agent: Option<String>,
        pub repo: Option<String>,
        pub issue_id: Option<String>,
        pub spec: DbJson<CronWhen>,
        pub tz: String,
        pub enabled: bool,
        pub created_at: i64,
        pub last_run: Option<i64>,
        pub set_by: DbActorKind,
        pub pending: bool,
        pub revision: i64,
    }
}

pub use cols::TABLE;
