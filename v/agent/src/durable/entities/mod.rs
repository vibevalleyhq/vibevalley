//! Typed SQL table definitions for the dual-backend (SQLite + PostgreSQL) durable store.

pub mod durable_conversation;
pub mod durable_document;
pub mod durable_entry;
pub mod durable_signal;
pub mod durable_submission;
pub mod durable_task;

/// Exhaustive catalog of every durable SQL table owned by `vibevalley-agent`.
///
/// Adding a new entity file under `durable/entities/` requires adding a variant here
/// (enforced by unit test), which forces an explicit retention strategy in `Housekeeper`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum DurableTable {
    Conversation,
    Document,
    Entry,
    Signal,
    Submission,
    Task,
}

impl DurableTable {
    pub const ALL: &'static [Self] = &[Self::Conversation, Self::Document, Self::Entry, Self::Signal, Self::Submission, Self::Task];

    pub const fn table_name(self) -> &'static str {
        match self {
            Self::Conversation => "durable_conversation",
            Self::Document => "durable_document",
            Self::Entry => "durable_entry",
            Self::Signal => "durable_signal",
            Self::Submission => "durable_submission",
            Self::Task => "durable_task",
        }
    }
}

/// Returns expected table + column descriptors for all 6 durable execution tables.
pub fn expected_durable_schema() -> Vec<v_db::ExpectedTable> {
    vec![
        v_db::ExpectedTable::new(durable_conversation::TABLE.name, durable_conversation::TABLE.columns.iter().copied()),
        v_db::ExpectedTable::new(durable_document::TABLE.name, durable_document::TABLE.columns.iter().copied()),
        v_db::ExpectedTable::new(durable_entry::TABLE.name, durable_entry::TABLE.columns.iter().copied()),
        v_db::ExpectedTable::new(durable_signal::TABLE.name, durable_signal::TABLE.columns.iter().copied()),
        v_db::ExpectedTable::new(durable_submission::TABLE.name, durable_submission::TABLE.columns.iter().copied()),
        v_db::ExpectedTable::new(durable_task::TABLE.name, durable_task::TABLE.columns.iter().copied()),
    ]
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeSet;
    use std::path::Path;

    use super::DurableTable;

    #[test]
    fn durable_table_enum_matches_every_entity_file() {
        let dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("src/durable/entities");
        let mut expected = BTreeSet::new();
        for entry in std::fs::read_dir(&dir).expect("read durable entities dir") {
            let entry = entry.expect("dir entry");
            let name = entry.file_name().to_string_lossy().into_owned();
            if name == "mod.rs" || !name.ends_with(".rs") {
                continue;
            }
            expected.insert(name.trim_end_matches(".rs").to_owned());
        }
        let actual: BTreeSet<String> = DurableTable::ALL.iter().map(|t| t.table_name().to_owned()).collect();
        assert_eq!(actual.len(), DurableTable::ALL.len(), "duplicate variant in DurableTable::ALL");
        assert_eq!(actual, expected, "DurableTable::ALL must match every table under src/durable/entities/");
    }
}
