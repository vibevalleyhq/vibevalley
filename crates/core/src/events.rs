//! Shared cross-domain live telemetry snapshots and durable outbox event envelopes.

use serde::{Deserialize, Serialize};
use vibevalley_protocol::{ApiError, ConnectorID, Cron, Millis, Outcome, Phase, SessionSubagents, SessionTelemetry, Spent, ToolConnection};

use crate::error::ApiResultExt as _;

pub const OUTBOX_SESSION_REPORTED: &str = "work.session.reported";
pub const OUTBOX_SESSION_REMEMBER: &str = "memory.session_remember";
pub const OUTBOX_ISSUE_EPISODE: &str = "memory.issue_episode";
pub const OUTBOX_CONNECTOR_NOTIFY: &str = "connector.notify";
pub const OUTBOX_CRON_DUE: &str = "cron.due";

/// Ephemeral telemetry snapshot for an active session while it is running in memory.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct LiveSessionSnapshot {
    pub run_id: Option<String>,
    pub phase: Option<Phase>,
    pub channel: Option<Option<String>>,
    pub brief: Option<String>,
    pub spent: Option<Spent>,
    pub tool_connections: Option<Vec<ToolConnection>>,
    pub subagents: Option<SessionSubagents>,
    pub telemetry: Option<SessionTelemetry>,
    pub last_event_at: Option<Millis>,
}

/// Durable report payload persisted via `Outbox` when a session round finishes.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct OutboxSessionReported {
    pub id: String,
    pub at: Millis,
    pub outcome: Outcome,
    pub summary: String,
    pub spent: Option<Spent>,
    pub run: Option<String>,
}

/// Durable connector push/digest notification persisted via `Outbox`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct OutboxConnectorNotify {
    pub connector: Option<ConnectorID>,
    pub dedupe_key: String,
    pub message_id: String,
    pub issue_id: Option<String>,
    pub channel_id: Option<String>,
    pub body: String,
    pub created_at: Millis,
    pub urgent: bool,
}

/// Durable due-cron trigger persisted atomically with `cron.last_run` via `Outbox`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct OutboxCronDue {
    pub cron: Cron,
    pub words: String,
    pub prev_last_run: Option<Millis>,
    pub at: Millis,
}

/// Closed typed event catalog carried by the durable outbox.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "topic", content = "payload")]
pub enum OutboxEvent {
    #[serde(rename = "work.session.reported")]
    SessionReported(OutboxSessionReported),
    #[serde(rename = "memory.session_remember")]
    SessionRemember { agent: String, text: String, repo: Option<String> },
    #[serde(rename = "memory.issue_episode")]
    IssueEpisode {
        agent: String,
        title: Option<String>,
        text: String,
        repo: Option<String>,
        session: Option<String>,
    },
    #[serde(rename = "connector.notify")]
    ConnectorNotify(OutboxConnectorNotify),
    #[serde(rename = "cron.due")]
    CronDue(OutboxCronDue),
}

#[derive(Serialize)]
struct RememberPayload<'a> {
    agent: &'a str,
    text: &'a str,
    repo: &'a Option<String>,
}

#[derive(Serialize)]
struct IssueEpisodePayload<'a> {
    agent: &'a str,
    title: &'a Option<String>,
    text: &'a str,
    repo: &'a Option<String>,
    session: &'a Option<String>,
}

impl OutboxEvent {
    pub const fn topic(&self) -> &'static str {
        match self {
            Self::SessionReported(_) => OUTBOX_SESSION_REPORTED,
            Self::SessionRemember { .. } => OUTBOX_SESSION_REMEMBER,
            Self::IssueEpisode { .. } => OUTBOX_ISSUE_EPISODE,
            Self::ConnectorNotify(_) => OUTBOX_CONNECTOR_NOTIFY,
            Self::CronDue(_) => OUTBOX_CRON_DUE,
        }
    }

    pub fn serialize_payload_json(&self) -> Result<String, ApiError> {
        let res = match self {
            Self::SessionReported(report) => serde_json::to_string(report),
            Self::SessionRemember { agent, text, repo } => serde_json::to_string(&RememberPayload { agent, text, repo }),
            Self::IssueEpisode {
                agent,
                title,
                text,
                repo,
                session,
            } => serde_json::to_string(&IssueEpisodePayload {
                agent,
                title,
                text,
                repo,
                session,
            }),
            Self::ConnectorNotify(notify) => serde_json::to_string(notify),
            Self::CronDue(due) => serde_json::to_string(due),
        };
        res.internal_ctx("outbox payload serialize failed")
    }
}
