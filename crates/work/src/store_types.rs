//! Domain persistence value types for channels, threads, participants, deliveries, and external connectors.

#[derive(Clone, PartialEq, Eq)]
pub struct ConnectorAccountRow {
    pub secrets: String,
    /// `""` until the user pairs by a message.
    pub user: String,
    pub pair_code: String,
    pub cursor: String,
    pub reply_context: String,
    pub last_inbound: i64,
    pub paused_until: i64,
    pub connected_at: i64,
    pub channel: Option<String>,
}

impl std::fmt::Debug for ConnectorAccountRow {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("ConnectorAccountRow")
            .field("secrets", &"***")
            .field("user", &self.user)
            .field("pair_code", &self.pair_code)
            .field("cursor", &self.cursor)
            .field("reply_context", &self.reply_context)
            .field("last_inbound", &self.last_inbound)
            .field("paused_until", &self.paused_until)
            .field("connected_at", &self.connected_at)
            .field("channel", &self.channel)
            .finish()
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ConnectorInboundRow {
    pub id: String,
    pub from: String,
    pub text: String,
    pub reply: String,
    pub quoted: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ConnectorOutgoingRow {
    pub seq: i64,
    pub message: String,
    pub body: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ChannelRow {
    pub id: String,
    pub r#type: String,
    pub is_default: bool,
    pub root_id: Option<String>,
    pub root_number: Option<i64>,
    pub last_number: Option<i64>,
    pub reply_count: i64,
    pub created_at: i64,
    pub name: Option<String>,
    pub description: Option<String>,
    pub repo: Option<String>,
    pub parent_id: Option<String>,
    pub revision: i64,
    pub category: Option<String>,
    pub position: Option<i64>,
    pub archived_at: Option<i64>,
    pub notify: String,
}

impl ChannelRow {
    pub fn empty(id: &str, kind: &str, created_at: i64) -> ChannelRow {
        ChannelRow {
            id: id.into(),
            r#type: kind.into(),
            is_default: false,
            root_id: None,
            root_number: None,
            last_number: None,
            reply_count: 0,
            created_at,
            name: None,
            description: None,
            repo: None,
            parent_id: None,
            revision: 0,
            category: None,
            position: None,
            archived_at: None,
            notify: "all".into(),
        }
    }
}

#[derive(Debug, Clone)]
pub struct NewThread<'a> {
    pub id: &'a str,
    pub root_id: &'a str,
    pub root_number: i64,
    pub parent_id: &'a str,
    pub at: i64,
}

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
    pub fn directory(id: impl Into<String>, kind: impl Into<String>, name: impl Into<String>, agent_id: Option<String>, at: i64) -> Self {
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

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MsgRow {
    pub id: String,
    pub channel_id: String,
    pub number: i64,
    pub sender_id: String,
    pub kind: String,
    pub body: String,
    pub meta: Option<String>,
    pub send_key: Option<String>,
    pub created_at: i64,
    pub revision: i64,
    pub reply_number: Option<i64>,
    pub edited_at: Option<i64>,
    pub deleted_at: Option<i64>,
    pub pinned_at: Option<i64>,
    pub reactions: Option<String>,
    pub sender_name: String,
    pub sender_kind: String,
    pub sender_agent: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DeliveryRow {
    pub id: i64,
    pub message_id: String,
    pub channel_id: String,
    pub recipient_kind: String,
    pub recipient_id: String,
    pub reason: String,
    pub wakes: bool,
    pub held_by: Option<String>,
    pub status: String,
    pub created_at: i64,
    pub settled_at: Option<i64>,
}

#[derive(Debug, Clone)]
pub struct PlacedRow {
    pub row: MsgRow,
    pub channel_type: String,
    pub root_number: Option<i64>,
    pub top_id: String,
    pub channel_name: String,
}

#[derive(Debug, Clone)]
pub struct UnreadRow {
    pub r#type: String,
    pub root_number: Option<i64>,
    pub channel_name: String,
    pub unread: i64,
    pub mentions_you: bool,
    pub latest_sender_name: Option<String>,
}

#[derive(Debug, Clone)]
pub struct SearchParams<'a> {
    pub text: &'a str,
    pub channel: &'a str,
    pub sender: &'a str,
    pub has_file: bool,
    pub has_image: bool,
    pub has_link: bool,
    pub after: i64,
    pub before: i64,
    pub n: i64,
}

#[derive(Debug, Clone)]
pub struct NewMessage<'a> {
    pub id: &'a str,
    pub channel_id: &'a str,
    pub sender: &'a str,
    pub sender_kind: &'a str,
    pub sender_name: &'a str,
    pub sender_agent: Option<&'a str>,
    pub kind: &'a str,
    pub body: &'a str,
    pub meta: Option<&'a str>,
    pub system_code: Option<&'a str>,
    pub send_key: Option<&'a str>,
    pub at: i64,
    pub revision: i64,
    pub reply_number: Option<i64>,
}

#[derive(Debug, Clone)]
pub struct NewDelivery<'a> {
    pub message_id: &'a str,
    pub channel_id: &'a str,
    pub recipient_kind: &'a str,
    pub recipient_id: &'a str,
    pub reason: &'a str,
    pub wakes: bool,
    pub held_by: Option<&'a str>,
    pub at: i64,
}
