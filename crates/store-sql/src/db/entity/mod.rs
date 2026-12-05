//! Single-source catalog of all 30 business `sql_table!` entities in `server.db`.

use v_db::ExpectedTable;

macro_rules! define_business_entities {
    ($(($variant:ident, $mod_name:ident, $table_name:literal)),+ $(,)?) => {
        $(pub mod $mod_name;)+

        /// Exhaustive catalog of every SQL table owned by `vibevalley-store-sql` and `v-db`
        /// in `server.db` (excluding `durable_*` tables, which live in [`v_agent::durable::DurableTable`]).
        ///
        /// Adding a new entity under `db/entity/` requires adding an entry here (enforced by unit test),
        /// which in turn forces an explicit retention strategy in `crates/server/src/storage/retention.rs`.
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
        pub enum SchemaTable {
            $($variant,)+
            OutboxItem,
            SeqCounter,
        }

        impl SchemaTable {
            pub const ALL: &'static [Self] = &[
                $(Self::$variant,)+
                Self::OutboxItem,
                Self::SeqCounter,
            ];

            pub const fn table_name(self) -> &'static str {
                match self {
                    $(Self::$variant => $table_name,)+
                    Self::OutboxItem => "outbox_item",
                    Self::SeqCounter => "seq_counter",
                }
            }
        }

        pub(crate) fn expected_server_entity_schema() -> Vec<ExpectedTable> {
            vec![
                $(ExpectedTable::new($mod_name::TABLE.name, $mod_name::TABLE.columns.iter().copied()),)+
            ]
        }
    };
}

define_business_entities!(
    (Attachment, attachment, "attachment"),
    (Channel, channel, "channel"),
    (ChannelDelivery, channel_delivery, "channel_delivery"),
    (ChannelMention, channel_mention, "channel_mention"),
    (ChannelMessage, channel_message, "channel_message"),
    (ChannelParticipant, channel_participant, "channel_participant"),
    (ConnectorAccount, connector_account, "connector_account"),
    (ConnectorInbound, connector_inbound, "connector_inbound"),
    (ConnectorOutbox, connector_outbox, "connector_outbox"),
    (Cron, cron, "cron"),
    (EntityLink, entity_link, "entity_link"),
    (Issue, issue, "issue"),
    (IssueActivity, issue_activity, "issue_activity"),
    (IssueComment, issue_comment, "issue_comment"),
    (MediaInput, media_input, "media_input"),
    (MediaInputPin, media_input_pin, "media_input_pin"),
    (MediaJob, media_job, "media_job"),
    (MediaLibraryItem, media_library_item, "media_library_item"),
    (Memory, memory, "memory"),
    (Note, note, "note"),
    (NoteChange, note_change, "note_change"),
    (NoteCollab, note_collab, "note_collab"),
    (NoteSuggestion, note_suggestion, "note_suggestion"),
    (NoteVersion, note_version, "note_version"),
    (Pull, pull, "pull"),
    (RemoteDevice, remote_device, "remote_device"),
    (Session, session, "session"),
    (SessionEvent, session_event, "session_event"),
    (SessionMailbox, session_mailbox, "session_mailbox"),
    (SessionRun, session_run, "session_run"),
);

#[cfg(test)]
mod tests {
    use std::collections::BTreeSet;
    use std::path::Path;

    use super::SchemaTable;

    #[test]
    fn schema_table_enum_matches_every_entity_file() {
        let dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("src/db/entity");
        let mut expected = BTreeSet::new();
        for entry in std::fs::read_dir(&dir).expect("read entity dir") {
            let entry = entry.expect("dir entry");
            let name = entry.file_name().to_string_lossy().into_owned();
            if name != "mod.rs" && name.ends_with(".rs") {
                expected.insert(name.trim_end_matches(".rs").to_owned());
            }
        }
        expected.insert("outbox_item".to_owned());
        expected.insert("seq_counter".to_owned());

        let actual: BTreeSet<String> = SchemaTable::ALL.iter().map(|t| t.table_name().to_owned()).collect();
        assert_eq!(actual.len(), SchemaTable::ALL.len(), "duplicate variant in SchemaTable::ALL");
        assert_eq!(
            actual, expected,
            "SchemaTable::ALL must match every table under src/db/entity/ plus mechanism tables"
        );
    }
}
