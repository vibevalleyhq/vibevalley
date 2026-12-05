//! Domain persistence value types shared across `vibevalley-agent` and `vibevalley-store-sql`.

use serde::{Deserialize, Serialize};
use vibevalley_protocol::{ActorKind, MemoryKind, SessionPermissionMode};

#[derive(Debug, Clone)]
pub struct NewMemory {
    pub id: String,
    pub agent: String,
    pub kind: MemoryKind,
    pub scope: String,
    pub title: Option<String>,
    pub body: String,
    pub repo: Option<String>,
    pub session: Option<String>,
    pub author: ActorKind,
    pub importance: i64,
    pub created_at: i64,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SessionConfig {
    pub title: Option<String>,
    pub model: Option<String>,
    pub effort: Option<String>,
    pub permission_mode: Option<SessionPermissionMode>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct SessionExtra {
    pub agent_session: Option<String>,
    pub base: Option<String>,
    #[serde(default)]
    pub run: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum MailboxSource {
    WorkspaceUser,
    ChannelDirect,
    ChannelOrchestrator,
    IssueComment,
    PassiveContext,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum MailboxStatus {
    Pending,
    Claimed,
    Done,
    Failed,
    Withdrawn,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MailboxEntry {
    pub id: i64,
    pub session_id: String,
    pub idempotency_key: String,
    pub source: MailboxSource,
    pub source_message_id: Option<String>,
    pub payload: String,
    pub status: MailboxStatus,
    pub created_at: i64,
    pub updated_at: i64,
    pub result: Option<String>,
}
