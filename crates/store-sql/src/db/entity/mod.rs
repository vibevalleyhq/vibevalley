//! Dual-backend (SQLite + PostgreSQL) typed SQL table descriptors (one table per file).

pub mod attachment;
pub mod channel;
pub mod channel_delivery;
pub mod channel_mention;
pub mod channel_message;
pub mod channel_participant;
pub mod connector_account;
pub mod connector_inbound;
pub mod connector_outbox;
pub mod cron;
pub mod entity_link;
pub mod issue;
pub mod issue_activity;
pub mod issue_comment;
pub mod media_input;
pub mod media_input_pin;
pub mod media_job;
pub mod media_library_item;
pub mod memory;
pub mod note;
pub mod note_change;
pub mod note_collab;
pub mod note_suggestion;
pub mod note_version;
pub mod pull;
pub mod remote_device;
pub mod session;
pub mod session_event;
pub mod session_mailbox;
pub mod session_run;

/// Exhaustive catalog of every SQL table owned by `vibevalley-store-sql` and `vibevalley-kit`
/// in `server.db` (excluding `durable_*` tables, which live in [`vibevalley_agent::durable::DurableTable`]).
///
/// Adding a new entity under `db/entity/` requires adding a variant here (enforced by unit test),
/// which in turn forces an explicit retention strategy in `crates/server/src/storage/retention.rs`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum SchemaTable {
    Attachment,
    Channel,
    ChannelDelivery,
    ChannelMention,
    ChannelMessage,
    ChannelParticipant,
    ConnectorAccount,
    ConnectorInbound,
    ConnectorOutbox,
    Cron,
    EntityLink,
    Issue,
    IssueActivity,
    IssueComment,
    MediaInput,
    MediaInputPin,
    MediaJob,
    MediaLibraryItem,
    Memory,
    Note,
    NoteChange,
    NoteCollab,
    NoteSuggestion,
    NoteVersion,
    OutboxItem,
    Pull,
    RemoteDevice,
    SeqCounter,
    Session,
    SessionEvent,
    SessionMailbox,
    SessionRun,
}

impl SchemaTable {
    pub const ALL: &'static [Self] = &[
        Self::Attachment,
        Self::Channel,
        Self::ChannelDelivery,
        Self::ChannelMention,
        Self::ChannelMessage,
        Self::ChannelParticipant,
        Self::ConnectorAccount,
        Self::ConnectorInbound,
        Self::ConnectorOutbox,
        Self::Cron,
        Self::EntityLink,
        Self::Issue,
        Self::IssueActivity,
        Self::IssueComment,
        Self::MediaInput,
        Self::MediaInputPin,
        Self::MediaJob,
        Self::MediaLibraryItem,
        Self::Memory,
        Self::Note,
        Self::NoteChange,
        Self::NoteCollab,
        Self::NoteSuggestion,
        Self::NoteVersion,
        Self::OutboxItem,
        Self::Pull,
        Self::RemoteDevice,
        Self::SeqCounter,
        Self::Session,
        Self::SessionEvent,
        Self::SessionMailbox,
        Self::SessionRun,
    ];

    pub const fn table_name(self) -> &'static str {
        match self {
            Self::Attachment => "attachment",
            Self::Channel => "channel",
            Self::ChannelDelivery => "channel_delivery",
            Self::ChannelMention => "channel_mention",
            Self::ChannelMessage => "channel_message",
            Self::ChannelParticipant => "channel_participant",
            Self::ConnectorAccount => "connector_account",
            Self::ConnectorInbound => "connector_inbound",
            Self::ConnectorOutbox => "connector_outbox",
            Self::Cron => "cron",
            Self::EntityLink => "entity_link",
            Self::Issue => "issue",
            Self::IssueActivity => "issue_activity",
            Self::IssueComment => "issue_comment",
            Self::MediaInput => "media_input",
            Self::MediaInputPin => "media_input_pin",
            Self::MediaJob => "media_job",
            Self::MediaLibraryItem => "media_library_item",
            Self::Memory => "memory",
            Self::Note => "note",
            Self::NoteChange => "note_change",
            Self::NoteCollab => "note_collab",
            Self::NoteSuggestion => "note_suggestion",
            Self::NoteVersion => "note_version",
            Self::OutboxItem => "outbox_item",
            Self::Pull => "pull",
            Self::RemoteDevice => "remote_device",
            Self::SeqCounter => "seq_counter",
            Self::Session => "session",
            Self::SessionEvent => "session_event",
            Self::SessionMailbox => "session_mailbox",
            Self::SessionRun => "session_run",
        }
    }
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeSet;
    use std::path::Path;

    use super::SchemaTable;

    #[test]
    fn schema_table_enum_matches_every_entity_file() {
        let dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("src/db/entity");
        let mut entity_files = BTreeSet::new();
        for entry in std::fs::read_dir(&dir).expect("read entity dir") {
            let entry = entry.expect("dir entry");
            let name = entry.file_name().to_string_lossy().into_owned();
            if name == "mod.rs" || !name.ends_with(".rs") {
                continue;
            }
            entity_files.insert(name.trim_end_matches(".rs").to_owned());
        }

        // `outbox_item` and `seq_counter` are kit-owned parameterized SQL tables rather than SeaORM entity files.
        let mut expected = entity_files;
        expected.insert("outbox_item".to_owned());
        expected.insert("seq_counter".to_owned());

        let actual: BTreeSet<String> = SchemaTable::ALL.iter().map(|t| t.table_name().to_owned()).collect();
        assert_eq!(actual.len(), SchemaTable::ALL.len(), "duplicate variant in SchemaTable::ALL");
        assert_eq!(
            actual, expected,
            "SchemaTable::ALL must match every table under src/db/entity/ plus outbox_item and seq_counter"
        );
    }
}
