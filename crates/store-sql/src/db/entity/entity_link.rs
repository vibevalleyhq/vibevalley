use crate::db::enums::{DbEntityKind, DbLinkOrigin, DbRelationKind};

vibevalley_kit::sql_table! {
    pub cols ("entity_link") -> Row {
        pub source_kind: DbEntityKind,
        pub source_id: String,
        pub kind: DbRelationKind,
        pub target_kind: DbEntityKind,
        pub target_id: String,
        pub origin: DbLinkOrigin,
        pub reason: Option<String>,
        pub created_by: String,
        pub created_at: i64,
    }
}

pub use cols::TABLE;
