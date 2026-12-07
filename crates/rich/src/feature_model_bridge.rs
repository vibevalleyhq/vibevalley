//! Strongly-typed `JsObject` bridge types connecting `vibevalley_core::{issue_model, channel_model}` to [`crate::VvCore`].

use nsh_core::prelude::{JsObject, SharedString};
use v_component::wire::Wire;
use vibevalley_core::{channel_model, issue_model};
use vibevalley_protocol::{IssueScheduleSpan, Priority};

/// Lightweight row sorting/grouping key passed from the board view.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvIssueRowSortKey {
    /// Optional priority string (`urgent`, `high`, `medium`, `low`).
    pub priority: Option<SharedString>,
    /// Issue creation timestamp in Unix ms.
    pub created_at: i64,
    /// Latest update timestamp in Unix ms.
    pub updated_at: i64,
    /// Optional repository name.
    pub repo: Option<SharedString>,
    /// Optional encoded owner ref (`user:self`, `agent:id`, etc.).
    pub owner: Option<SharedString>,
    /// Optional assigned agent ID.
    pub agent: Option<SharedString>,
    /// Optional parent issue ID.
    pub parent: Option<SharedString>,
}

/// One parent issue number entry for `parent` grouping order.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvParentNumber {
    /// Parent issue ID.
    pub id: SharedString,
    /// Parent issue number.
    pub number: i64,
}

/// One grouped bucket of indices into the caller's card slice.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvIssueGroupBucket {
    /// Group key (`repo`, `owner`, `agent`, `priority`, `parent`, or `""`).
    pub key: SharedString,
    /// Indices into the input card slice belonging to this group.
    pub indices: Vec<u32>,
}

/// One daily tick along the schedule timeline horizontal axis.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvScheduleTick {
    /// UTC midnight timestamp in Unix ms.
    pub day_ms: i64,
    /// ISO date string (`YYYY-MM-DD`).
    pub date_key: SharedString,
    /// Day of month (`1..=31`).
    pub day_of_month: u32,
    /// Monday-first weekday index (`0..=6`).
    pub weekday_index: u32,
    /// True when Monday.
    pub is_monday: bool,
    /// True when Saturday or Sunday.
    pub is_weekend: bool,
    /// True when equal to `today_day_ms`.
    pub is_today: bool,
    /// True when first day of month.
    pub is_first_of_month: bool,
}

/// One month header band along the schedule timeline axis.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvScheduleMonthBand {
    /// Stable band key (`YYYY-M`).
    pub key: SharedString,
    /// Full year.
    pub year: i32,
    /// 1-based month (`1..=12`).
    pub month: u32,
    /// Index of the first tick belonging to this month.
    pub start_index: u32,
    /// Number of daily ticks spanned by this month.
    pub span_days: u32,
}

/// Complete schedule timeline axis range, ticks, and month bands.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvScheduleAxis {
    /// Inclusive UTC start day in Unix ms.
    pub range_start_ms: i64,
    /// Inclusive UTC end day in Unix ms.
    pub range_end_ms: i64,
    /// Total days covered.
    pub total_days: u32,
    /// Ordered daily ticks.
    pub ticks: Vec<VvScheduleTick>,
    /// Ordered month header bands.
    pub months: Vec<VvScheduleMonthBand>,
}

/// One cell in a Mon–Sun UTC calendar month grid.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMonthCell {
    /// UTC midnight timestamp in Unix ms.
    pub day_ms: i64,
    /// ISO date string (`YYYY-MM-DD`).
    pub date_key: SharedString,
    /// Full year.
    pub year: i32,
    /// 1-based month (`1..=12`).
    pub month: u32,
    /// Day of month (`1..=31`).
    pub day: u32,
    /// Monday-first weekday index (`0..=6`).
    pub weekday_index: u32,
    /// True when inside the target month.
    pub in_month: bool,
    /// True when equal to `today_day_ms`.
    pub is_today: bool,
    /// True when Saturday or Sunday.
    pub is_weekend: bool,
}

/// Mon–Sun calendar month grid projected in Rust.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMonthGrid {
    /// Normalized target year.
    pub year: i32,
    /// Normalized 1-based target month (`1..=12`).
    pub month: u32,
    /// First cell UTC day in Unix ms.
    pub start_ms: i64,
    /// Last cell UTC day in Unix ms.
    pub end_ms: i64,
    /// Reference today UTC day in Unix ms.
    pub today_day_ms: i64,
    /// Flat cells (length is always a multiple of 7).
    pub cells: Vec<VvMonthCell>,
}

/// Result of dragging or resizing a timeline bar.
#[derive(Debug, Clone, PartialEq, JsObject)]
pub struct VvScheduleDragResult {
    /// Updated start day in Unix ms.
    pub start_ms: i64,
    /// Updated end day in Unix ms.
    pub end_ms: i64,
    /// Updated inclusive duration in days.
    pub duration_days: i64,
    /// Optional `startAt` patch value.
    pub start_at: Option<i64>,
    /// Optional `dueAt` patch value.
    pub due_at: Option<i64>,
    /// Updated `IssueScheduleSpan`.
    pub span: Wire<IssueScheduleSpan>,
}

/// Picked display mention mapped to its canonical wire token.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvPickedMention {
    /// Display form in draft text (e.g. `@沈括`).
    pub shown: SharedString,
    /// Wire token sent to server (e.g. `@agent:arch`).
    pub token: SharedString,
}

/// Detected `@name` or `#ref` trigger before a caret offset.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvComposerTrigger {
    /// UTF-16 offset of the trigger prefix (`@` or `#`).
    pub start: u32,
    /// Query substring typed after the trigger prefix.
    pub query: SharedString,
}

/// Extracted internal `/chat/...?m=N` message link.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvLinkedChatMessage {
    /// Target channel ID.
    pub channel: SharedString,
    /// Message sequence number inside `channel`.
    pub number: u32,
}

/// One reaction entry passed to [`crate::VvCore::channel_latest_handed_by_message`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvReactionReceipt {
    /// Reaction emoji (e.g. `👀`).
    pub emoji: SharedString,
    /// Participants who reacted.
    pub by: Vec<SharedString>,
}

/// Lightweight message receipt input passed to [`crate::VvCore::channel_latest_handed_by_message`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMessageReceipts {
    /// Message ID.
    pub id: SharedString,
    /// Reactions attached to the message.
    pub reactions: Vec<VvReactionReceipt>,
}

/// Lightweight session projection passed to [`crate::VvCore::channel_active_stop_target`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvStopSession {
    /// Session ID.
    pub id: SharedString,
    /// Optional agent role (`worker`, `orchestrator`).
    pub role: Option<SharedString>,
    /// Optional profile ID.
    pub profile: Option<SharedString>,
    /// Optional bound channel ID.
    pub channel: Option<SharedString>,
    /// True for interactive user sessions excluded from stop routing.
    pub free_user: bool,
    /// True when the session phase is actively working.
    pub working: bool,
}

/// Lightweight channel projection passed to [`crate::VvCore::channel_active_stop_target`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvStopChannel {
    /// Channel ID.
    pub id: SharedString,
    /// Channel kind (`channel`, `direct`, `thread`).
    pub kind: SharedString,
    /// Optional DM peer participant ID.
    pub peer: Option<SharedString>,
}

/// Message ID paired with automated participants whose latest `👀` landed on it.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvHandedReceiptGroup {
    /// Target message ID.
    pub message_id: SharedString,
    /// Automated non-human participant IDs.
    pub participants: Vec<SharedString>,
}

fn parse_priority(raw: Option<&str>) -> Option<Priority> {
    match raw {
        Some("urgent") => Some(Priority::Urgent),
        Some("high") => Some(Priority::High),
        Some("medium") => Some(Priority::Medium),
        Some("low") => Some(Priority::Low),
        _ => None,
    }
}

pub(crate) fn to_sort_keys(entries: Vec<VvIssueRowSortKey>) -> Vec<issue_model::IssueRowSortKey> {
    entries
        .into_iter()
        .map(|e| issue_model::IssueRowSortKey {
            priority: parse_priority(e.priority.as_deref()),
            created_at: e.created_at,
            updated_at: e.updated_at,
            repo: e.repo.map(|s| s.to_string()),
            owner: e.owner.map(|s| s.to_string()),
            agent: e.agent.map(|s| s.to_string()),
            parent: e.parent.map(|s| s.to_string()),
        })
        .collect()
}

pub(crate) fn to_picked_mentions(picked: Vec<VvPickedMention>) -> Vec<channel_model::PickedMention> {
    picked
        .into_iter()
        .map(|p| channel_model::PickedMention {
            shown: p.shown.to_string(),
            token: p.token.to_string(),
        })
        .collect()
}

pub(crate) fn to_message_receipts(messages: Vec<VvMessageReceipts>) -> Vec<channel_model::MessageReceipts> {
    messages
        .into_iter()
        .map(|m| channel_model::MessageReceipts {
            id: m.id.to_string(),
            reactions: m
                .reactions
                .into_iter()
                .map(|r| channel_model::ReactionReceipt {
                    emoji: r.emoji.to_string(),
                    by: r.by.into_iter().map(|s| s.to_string()).collect(),
                })
                .collect(),
        })
        .collect()
}

pub(crate) fn to_stop_sessions(sessions: Vec<VvStopSession>) -> Vec<channel_model::StopSession> {
    sessions
        .into_iter()
        .map(|s| channel_model::StopSession {
            id: s.id.to_string(),
            role: s.role.map(|v| v.to_string()),
            profile: s.profile.map(|v| v.to_string()),
            channel: s.channel.map(|v| v.to_string()),
            free_user: s.free_user,
            working: s.working,
        })
        .collect()
}

pub(crate) fn to_stop_channel(channel: VvStopChannel) -> channel_model::StopChannel {
    channel_model::StopChannel {
        id: channel.id.to_string(),
        kind: channel.kind.to_string(),
        peer: channel.peer.map(|v| v.to_string()),
    }
}
