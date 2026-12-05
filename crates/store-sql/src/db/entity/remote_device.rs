use crate::db::enums::DbRemotePlatform;

v_db::sql_table! {
    pub cols ("remote_device") -> Row {
        pub id: String,
        pub name: String,
        pub platform: DbRemotePlatform,
        pub token_hash: String,
        pub scope: String,
        pub created_at: i64,
        pub last_seen_at: Option<i64>,
        pub expires_at: Option<i64>,
        pub revoked_at: Option<i64>,
    }
}

pub use cols::TABLE;
