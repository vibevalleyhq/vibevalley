//! Typed MOSS Live client-delegation wire frames and domain value types.
//!
//! Inbound frames are decoded once at the WebSocket boundary into [`InboundEvent`];
//! non-delegation actions land in [`InboundEvent::Other`] so voice/media pipelines
//! sharing the same socket continue to process them untouched.

use serde::{Deserialize, Deserializer, Serialize, Serializer};

use super::error::{LiveError, LiveErrorCode};

/// Safety cap on a single inbound WebSocket text frame.
pub(crate) const TEXT_FRAME_MAX: usize = 256 * 1024;
/// Maximum UTF-8 byte length of a delegation id.
pub const MAX_DELEGATION_ID_BYTES: usize = 256;
/// Maximum Unicode scalar values in a delegation objective or append payload.
pub const MAX_CONTENT_CHARS: usize = 2000;
/// Maximum recent conversation turns carried on a delegated task.
pub const MAX_CONTEXT_LINES: usize = 6;
/// Maximum UTF-8 byte length of a context line role name.
pub const MAX_CONTEXT_ROLE_BYTES: usize = 64;
/// Maximum Unicode scalar values in one context line.
pub const MAX_CONTEXT_CONTENT_CHARS: usize = 600;

/// Memory scope requested during `attach_session`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum MemoryScope {
    #[default]
    Session,
    User,
}

/// Why MOSS delegated work to the client runner.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TaskPurpose {
    /// Background long-running task; conversation continues concurrently.
    Task,
    /// Current turn waits briefly (`timeout_ms`) for the result before continuing.
    Reasoning,
}

/// One recent dialogue excerpt attached to a delegated [`Task`].
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct ContextLine {
    pub role: String,
    pub content: String,
}

/// Immutable delegated task handed to a [`super::TaskRunner`].
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct Task {
    pub session_id: String,
    pub delegation_id: String,
    pub objective: String,
    pub purpose: TaskPurpose,
    pub context: Vec<ContextLine>,
}

/// Delivery status for `session.{thinking,commentary,instructions}.append`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AppendStatus {
    InProgress,
    Completed,
    Failed,
}

/// Typed outbound frames emitted by [`super::DelegationBridge`] and [`super::connect_live`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "action")]
pub enum OutboundFrame {
    #[serde(rename = "attach_session")]
    AttachSession {
        session_id: Option<String>,
        #[serde(skip_serializing_if = "Option::is_none")]
        memory_scope: Option<MemoryScope>,
        #[serde(serialize_with = "serialize_client_delegation")]
        delegation: (),
    },
    #[serde(rename = "session.thinking.append")]
    ThinkingAppend {
        event_id: String,
        delegation_id: String,
        content: String,
        status: AppendStatus,
    },
    #[serde(rename = "session.commentary.append")]
    CommentaryAppend {
        event_id: String,
        delegation_id: String,
        content: String,
        status: AppendStatus,
    },
    #[serde(rename = "session.instructions.append")]
    InstructionsAppend {
        event_id: String,
        delegation_id: Option<String>,
        content: String,
        #[serde(skip_serializing_if = "Option::is_none")]
        status: Option<AppendStatus>,
    },
    #[serde(rename = "session.delegation.cancel")]
    DelegationCancel { delegation_id: String },
}

fn serialize_client_delegation<S: Serializer>(_: &(), s: S) -> Result<S::Ok, S::Error> {
    #[derive(Serialize)]
    struct Wire<'a> {
        #[serde(rename = "type")]
        kind: &'a str,
    }
    Wire { kind: "client" }.serialize(s)
}

impl OutboundFrame {
    /// Serializes this frame into a JSON WebSocket text payload.
    pub fn to_json(&self) -> String {
        serde_json::to_string(self).expect("mosslive outbound frames have string keys and finite shapes")
    }

    /// Returns the `event_id` for append frames tracked against server acknowledgements.
    pub fn event_id(&self) -> Option<&str> {
        match self {
            Self::ThinkingAppend { event_id, .. } | Self::CommentaryAppend { event_id, .. } | Self::InstructionsAppend { event_id, .. } => {
                Some(event_id.as_str())
            }
            Self::AttachSession { .. } | Self::DelegationCancel { .. } => None,
        }
    }
}

/// Validated `session.delegation.created` payload before binding to `session_id`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DelegationCreated {
    pub delegation_id: String,
    pub objective: String,
    pub purpose: TaskPurpose,
    pub context: Vec<ContextLine>,
    pub event_id: Option<String>,
    pub owner_turn_id: Option<String>,
    pub offset_ms: Option<u64>,
    pub timeout_ms: Option<u64>,
}

/// Inbound WebSocket event decoded once at the boundary for [`super::DelegationBridge`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum InboundEvent {
    SessionAttached {
        session_id: String,
        delegation: String,
        memory_scope: Option<String>,
    },
    DelegationCreated(DelegationCreated),
    DelegationCancelled {
        delegation_id: String,
        reason: Option<String>,
        event_id: Option<String>,
    },
    ThinkingAppended {
        client_event_id: Option<String>,
        delegation_id: Option<String>,
    },
    CommentaryAppended {
        client_event_id: Option<String>,
        delegation_id: Option<String>,
    },
    InstructionsAppended {
        client_event_id: Option<String>,
        delegation_id: Option<String>,
    },
    Error {
        code: Option<String>,
        message: Option<String>,
        client_event_id: Option<String>,
    },
    /// Any valid JSON frame belonging to another subsystem (audio, transcripts, tools, etc.).
    Other,
}

#[derive(Deserialize)]
struct RawEnvelope<'a> {
    action: String,
    #[serde(default, borrow)]
    data: Option<&'a serde_json::value::RawValue>,
}

fn deserialize_delegation_mode<'de, D: Deserializer<'de>>(d: D) -> Result<Option<String>, D::Error> {
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum Wire {
        Bare(String),
        Tagged {
            #[serde(rename = "type")]
            kind: String,
        },
    }
    Ok(Option::<Wire>::deserialize(d)?.map(|w| match w {
        Wire::Bare(s) | Wire::Tagged { kind: s } => s,
    }))
}

#[derive(Deserialize, Default)]
struct RawSessionAttached {
    #[serde(default)]
    session_id: Option<String>,
    #[serde(default, deserialize_with = "deserialize_delegation_mode")]
    delegation: Option<String>,
    #[serde(default)]
    memory_scope: Option<String>,
}

#[derive(Deserialize)]
struct RawDelegationMeta {
    id: Option<String>,
    target: Option<String>,
}

#[derive(Deserialize)]
struct RawContextLine {
    role: Option<String>,
    content: Option<String>,
}

#[derive(Deserialize)]
struct RawDelegationCreated {
    delegation: Option<RawDelegationMeta>,
    objective: Option<String>,
    purpose: Option<String>,
    context: Option<Vec<RawContextLine>>,
    event_id: Option<String>,
    owner_turn_id: Option<String>,
    offset_ms: Option<u64>,
    timeout_ms: Option<u64>,
}

#[derive(Deserialize, Default)]
struct RawDelegationCancelled {
    #[serde(default)]
    delegation_id: Option<String>,
    #[serde(default)]
    reason: Option<String>,
    #[serde(default)]
    event_id: Option<String>,
}

#[derive(Deserialize, Default)]
struct RawAppended {
    #[serde(default)]
    client_event_id: Option<String>,
    #[serde(default)]
    delegation_id: Option<String>,
}

#[derive(Deserialize, Default)]
struct RawErrorDetail {
    #[serde(default)]
    code: Option<String>,
    #[serde(default)]
    message: Option<String>,
    #[serde(default)]
    client_event_id: Option<String>,
}

#[derive(Deserialize, Default)]
struct RawErrorFrame {
    #[serde(default)]
    error: Option<RawErrorDetail>,
}

/// Validates that `text` is non-empty after trimming and at most `MAX_CONTENT_CHARS` Unicode chars.
pub(crate) fn is_valid_content(text: &str) -> bool {
    !text.trim().is_empty() && text.chars().count() <= MAX_CONTENT_CHARS
}

/// Decodes one inbound WebSocket text frame into a typed [`InboundEvent`].
///
/// Only delegation-relevant actions are strictly validated; unrelated valid JSON
/// frames return `Ok(InboundEvent::Other)` so shared sockets continue operating.
pub fn decode_inbound(raw: &str) -> Result<InboundEvent, LiveError> {
    if raw.len() > TEXT_FRAME_MAX {
        return Err(LiveError::with_detail(
            LiveErrorCode::InvalidEvent,
            format!("frame is {} bytes (max {TEXT_FRAME_MAX})", raw.len()),
        ));
    }
    let env: RawEnvelope<'_> = serde_json::from_str(raw).map_err(|e| LiveError::with_detail(LiveErrorCode::InvalidEvent, e.to_string()))?;
    let data_str = env.data.map(|r| r.get()).unwrap_or("{}");

    match env.action.as_str() {
        "session_attached" => {
            let payload: RawSessionAttached = serde_json::from_str(data_str).map_err(|_| LiveError::new(LiveErrorCode::ClientDelegationRequired))?;
            let session_id = payload
                .session_id
                .filter(|s| !s.is_empty())
                .ok_or_else(|| LiveError::new(LiveErrorCode::ClientDelegationRequired))?;
            let delegation = payload.delegation.ok_or_else(|| LiveError::new(LiveErrorCode::ClientDelegationRequired))?;
            Ok(InboundEvent::SessionAttached {
                session_id,
                delegation,
                memory_scope: payload.memory_scope,
            })
        }
        "session.delegation.created" => {
            let payload: RawDelegationCreated = serde_json::from_str(data_str).map_err(|_| LiveError::new(LiveErrorCode::InvalidDelegation))?;
            let meta = payload.delegation.ok_or_else(|| LiveError::new(LiveErrorCode::InvalidDelegation))?;
            let delegation_id = meta
                .id
                .filter(|id| !id.is_empty() && id.len() <= MAX_DELEGATION_ID_BYTES)
                .ok_or_else(|| LiveError::new(LiveErrorCode::InvalidDelegation))?;
            if let Some(target) = meta.target.as_deref()
                && target != "client"
            {
                return Err(LiveError::new(LiveErrorCode::InvalidDelegation));
            }
            let objective = payload
                .objective
                .filter(|obj| is_valid_content(obj))
                .ok_or_else(|| LiveError::new(LiveErrorCode::InvalidDelegation))?;
            let purpose = match payload.purpose.as_deref() {
                Some("task") => TaskPurpose::Task,
                Some("reasoning") => TaskPurpose::Reasoning,
                _ => return Err(LiveError::new(LiveErrorCode::InvalidDelegation)),
            };
            let raw_context = payload.context.unwrap_or_default();
            if raw_context.len() > MAX_CONTEXT_LINES {
                return Err(LiveError::new(LiveErrorCode::InvalidContext));
            }
            let mut context = Vec::with_capacity(raw_context.len());
            for line in raw_context {
                let role = line
                    .role
                    .filter(|r| r.len() <= MAX_CONTEXT_ROLE_BYTES)
                    .ok_or_else(|| LiveError::new(LiveErrorCode::InvalidContext))?;
                let content = line
                    .content
                    .filter(|c| c.chars().count() <= MAX_CONTEXT_CONTENT_CHARS)
                    .ok_or_else(|| LiveError::new(LiveErrorCode::InvalidContext))?;
                context.push(ContextLine { role, content });
            }
            Ok(InboundEvent::DelegationCreated(DelegationCreated {
                delegation_id,
                objective,
                purpose,
                context,
                event_id: payload.event_id,
                owner_turn_id: payload.owner_turn_id,
                offset_ms: payload.offset_ms,
                timeout_ms: payload.timeout_ms,
            }))
        }
        "session.delegation.cancelled" => {
            let payload: RawDelegationCancelled = serde_json::from_str(data_str).map_err(|_| LiveError::new(LiveErrorCode::InvalidEvent))?;
            Ok(InboundEvent::DelegationCancelled {
                delegation_id: payload.delegation_id.unwrap_or_default(),
                reason: payload.reason,
                event_id: payload.event_id,
            })
        }
        "session.thinking.appended" => {
            let payload: RawAppended = serde_json::from_str(data_str).map_err(|_| LiveError::new(LiveErrorCode::InvalidEvent))?;
            Ok(InboundEvent::ThinkingAppended {
                client_event_id: payload.client_event_id,
                delegation_id: payload.delegation_id,
            })
        }
        "session.commentary.appended" => {
            let payload: RawAppended = serde_json::from_str(data_str).map_err(|_| LiveError::new(LiveErrorCode::InvalidEvent))?;
            Ok(InboundEvent::CommentaryAppended {
                client_event_id: payload.client_event_id,
                delegation_id: payload.delegation_id,
            })
        }
        "session.instructions.appended" => {
            let payload: RawAppended = serde_json::from_str(data_str).map_err(|_| LiveError::new(LiveErrorCode::InvalidEvent))?;
            Ok(InboundEvent::InstructionsAppended {
                client_event_id: payload.client_event_id,
                delegation_id: payload.delegation_id,
            })
        }
        "error" => {
            let payload: RawErrorFrame = serde_json::from_str(data_str).unwrap_or_default();
            let detail = payload.error.unwrap_or_default();
            Ok(InboundEvent::Error {
                code: detail.code,
                message: detail.message,
                client_event_id: detail.client_event_id,
            })
        }
        _ => Ok(InboundEvent::Other),
    }
}

#[cfg(test)]
mod tests {
    use serde_json::{Value, json};

    use super::*;

    #[test]
    fn outbound_frames_match_documented_wire_shapes() {
        let attach = OutboundFrame::AttachSession {
            session_id: None,
            memory_scope: Some(MemoryScope::User),
            delegation: (),
        };
        let wire: Value = serde_json::from_str(&attach.to_json()).unwrap();
        assert_eq!(
            wire,
            json!({
                "action": "attach_session",
                "session_id": null,
                "memory_scope": "user",
                "delegation": { "type": "client" }
            })
        );

        let thinking = OutboundFrame::ThinkingAppend {
            event_id: "ev-1".into(),
            delegation_id: "del-1".into(),
            content: "checking files".into(),
            status: AppendStatus::InProgress,
        };
        assert_eq!(
            serde_json::from_str::<Value>(&thinking.to_json()).unwrap(),
            json!({
                "action": "session.thinking.append",
                "event_id": "ev-1",
                "delegation_id": "del-1",
                "content": "checking files",
                "status": "in_progress"
            })
        );

        let commentary = OutboundFrame::CommentaryAppend {
            event_id: "ev-2".into(),
            delegation_id: "del-1".into(),
            content: "done".into(),
            status: AppendStatus::Completed,
        };
        assert_eq!(
            serde_json::from_str::<Value>(&commentary.to_json()).unwrap(),
            json!({
                "action": "session.commentary.append",
                "event_id": "ev-2",
                "delegation_id": "del-1",
                "content": "done",
                "status": "completed"
            })
        );
    }

    #[test]
    fn inbound_decoder_validates_delegation_and_passes_other_events_through() {
        let attached = decode_inbound(r#"{"action":"session_attached","data":{"session_id":"s1","delegation":"client"}}"#).unwrap();
        assert!(matches!(
            attached,
            InboundEvent::SessionAttached { session_id, delegation, .. } if session_id == "s1" && delegation == "client"
        ));

        let tagged = decode_inbound(r#"{"action":"session_attached","data":{"session_id":"s2","delegation":{"type":"client"}}}"#).unwrap();
        assert!(matches!(
            tagged,
            InboundEvent::SessionAttached { session_id, delegation, .. } if session_id == "s2" && delegation == "client"
        ));

        let created = decode_inbound(
            &json!({
                "action": "session.delegation.created",
                "data": {
                    "delegation": { "id": "d1", "type": "delegation", "target": "client" },
                    "objective": "summarize repo",
                    "purpose": "task",
                    "context": [{ "role": "user", "content": "hi" }]
                }
            })
            .to_string(),
        )
        .unwrap();
        assert!(matches!(
            created,
            InboundEvent::DelegationCreated(d) if d.delegation_id == "d1" && d.purpose == TaskPurpose::Task && d.context.len() == 1
        ));

        // Non-delegation frame passes through untouched.
        assert_eq!(
            decode_inbound(r#"{"action":"output.transcript.done","data":{"text":"hello"}}"#).unwrap(),
            InboundEvent::Other
        );

        // Overlong context fails with InvalidContext.
        let too_many = json!({
            "action": "session.delegation.created",
            "data": {
                "delegation": { "id": "d1" },
                "objective": "go",
                "purpose": "reasoning",
                "context": vec![json!({"role": "user", "content": "x"}); 7]
            }
        });
        assert_eq!(decode_inbound(&too_many.to_string()).unwrap_err().code(), LiveErrorCode::InvalidContext);

        // Non-client target fails with InvalidDelegation.
        let wrong_target = json!({
            "action": "session.delegation.created",
            "data": {
                "delegation": { "id": "d1", "target": "server" },
                "objective": "go",
                "purpose": "task"
            }
        });
        assert_eq!(decode_inbound(&wrong_target.to_string()).unwrap_err().code(), LiveErrorCode::InvalidDelegation);
    }
}
