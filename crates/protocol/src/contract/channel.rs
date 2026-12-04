#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;

crate::wire_enum! {
    pub enum MessageKind {
        Chat => "chat",
        Dispatch => "dispatch",
        Report => "report",
        Notice => "notice",
    }
}

crate::wire_enum! {
    pub enum Notify {
        All => "all",
        Mentions => "mentions",
        None => "none",
    }
}

crate::wire_types! {
    #[derive(Default)]
    pub struct Embed {
        pub url: String,
        pub title: String,
        pub description: String,
        pub site: String,
        pub image: String,
    }

    #[derive(Default)]
    pub struct Reaction {
        pub emoji: String,
        pub by: Vec<String>,
    }

    pub struct ChatMessage {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::MessageId"))]
        pub id: MessageId,
        pub number: i64,
        pub channel: String,
        pub from: String,
        pub actor: Actor,
        pub name: String,
        pub agent: Option<String>,
        pub kind: MessageKind,
        pub text: String,
        pub mentions: Vec<String>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
        pub session: Option<SessionId>,
        pub run: Option<String>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        pub outcome: Option<Outcome>,
        pub spent: Option<Spent>,
        pub spoken: bool,
        /// Client-supplied idempotency key echoed on user messages so pending UI rows reconcile.
        pub send_key: Option<String>,
        pub at: i64,
        /// Channel revision at last write; higher revision wins when reconciling copies.
        pub revision: i64,
        pub reply_to: Option<i64>,
        pub edited: Option<i64>,
        /// Timestamp of deletion; text and attachments are cleared while `number` is preserved.
        pub deleted: Option<i64>,
        pub pinned: Option<i64>,
        pub reactions: Vec<Reaction>,
        pub attachments: Vec<Attachment>,
        pub embeds: Vec<Embed>,
        pub note: Option<NoteCard>,
        pub view_context: Option<NoteViewContext>,
    }
}

crate::wire_enum! {
    pub enum ChannelType {
        Channel => "channel",
        Direct => "direct",
        Thread => "thread",
    }
}

crate::wire_enum! {
    pub enum SubjectKind {
        Issue => "issue",
        Talk => "talk",
    }
}

crate::wire_types! {
    #[derive(Default)]
    pub struct ChannelLast {
        pub from: String,
        pub name: String,
        pub text: String,
        pub at: i64,
    }

    pub struct Channel {
        pub id: String,
        pub r#type: ChannelType,
        /// Fallback destination when no channel is specified (e.g. connectors, voice calls); true on exactly one channel.
        pub default: bool,
        pub peer: Option<String>,
        /// Resolved orchestrator profile id for unaddressed @orchestrator mentions or delegated work in this place.
        pub orchestrator: Option<String>,
        pub members: Option<Vec<String>>,
        pub parent: Option<String>,
        pub category: String,
        /// Where the user placed it in the sidebar (ascending); unplaced ones follow by latest activity.
        pub position: Option<i64>,
        pub archived: Option<i64>,
        pub notify: Notify,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::MessageId>"))]
        pub root: Option<MessageId>,
        pub root_number: Option<i64>,
        pub name: Option<String>,
        pub description: String,
        pub repo: Option<String>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        pub subject_kind: Option<SubjectKind>,
        pub subject_id: Option<String>,
        pub last_number: Option<i64>,
        pub replies: i64,
        pub read: Option<i64>,
        /// Count of non-notice messages from others after `read`; omitted when 0.
        pub unread: Option<i64>,
        pub title: String,
        pub last: Option<ChannelLast>,
        pub at: i64,
    }

    pub struct UserMention {
        pub message: ChatMessage,
        pub channel: String,
        pub address: String,
    }

    #[derive(Default)]
    pub struct Chat {
        pub channels: Vec<Channel>,
        pub user_mentions: Vec<UserMention>,
    }

    /// `Reset` is emitted when the subscriber falls too far behind to catch up incrementally.
    #[serde(tag = "_tag")]
    pub enum ChannelEvent {
        #[serde(rename = "Message", rename_all = "camelCase")]
        Message { message: ChatMessage },
        #[serde(rename = "Delta", rename_all = "camelCase")]
        Delta { message_id: String, chunk: String },
        #[serde(rename = "Reset")]
        Reset {},
    }

    /// Structured slash-command invocation sent with a channel message.
    #[derive(Default)]
    pub struct ChannelCommand {
        pub name: String,
        pub args: String,
    }

    #[derive(Default)]
    pub struct SayRequest {
        pub id: String,
        pub text: String,
        pub from: Option<ParticipantId>,
        pub from_name: Option<String>,
        pub view_context: Option<NoteViewContext>,
        pub reply_to: Option<i64>,
        pub attachments: Option<Vec<String>>,
        pub station: Option<i64>,
        pub agent: Option<String>,
        pub repo: Option<String>,
        pub send_key: Option<String>,
        /// Orchestrator profile id that alone receives this message (e.g. `/imagegen`).
        pub to: Option<String>,
        /// Optional slash skill invocation parsed by the channel composer.
        pub command: Option<ChannelCommand>,
    }

    #[derive(Default)]
    pub struct ChannelUpdate {
        pub description: Option<String>,
        pub repo: Option<String>,
        pub name: Option<String>,
        /// "" removes the channel from its category.
        pub category: Option<String>,
        /// Sidebar placement before this channel id; "" places it last.
        pub before: Option<String>,
        /// Orchestrator profile ids only.
        pub members: Option<Vec<String>>,
    }

    #[derive(Default)]
    pub struct ChannelRequest {
        pub name: String,
        pub description: Option<String>,
        pub repo: Option<String>,
    }

    #[derive(Default)]
    pub struct ChatReadRequest {
        pub number: i64,
    }

    pub struct MessageEdit {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::MessageId"))]
        pub id: MessageId,
        pub text: String,
        pub from: Option<ParticipantId>,
        /// Omit to keep all existing attachments; pass a subset to remove the rest.
        pub attachments: Option<Vec<String>>,
    }

    pub struct NotifyRequest {
        pub id: String,
        pub notify: Notify,
    }

    pub struct ReactionSet {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::MessageId"))]
        pub id: MessageId,
        pub emoji: String,
        pub on: bool,
        pub from: Option<ParticipantId>,
    }

    #[derive(Default)]
    pub struct OnSet {
        pub id: String,
        pub on: bool,
    }

    #[derive(Default)]
    pub struct MessageSearch {
        pub text: String,
        /// Searches this channel and its threads; omit to search the entire space.
        pub channel: Option<String>,
    }

    #[derive(Default)]
    pub struct ChannelUnread {
        /// Address format: `#channel`, `#channel:n` for threads, `@user` for direct channels.
        pub channel: String,
        pub unread: i64,
        pub mentions_you: bool,
        pub latest: Option<String>,
    }

    pub struct MessageHit {
        pub message: ChatMessage,
        pub channel: String,
        pub address: String,
    }

    pub struct FactMessageChanged {
        pub at: i64,
        pub message: ChatMessage,
        pub thread: Option<String>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
        pub answers: Option<SessionId>,
    }

    pub struct FactChannelChanged {
        pub at: i64,
        pub channel: Channel,
    }

    #[derive(Default)]
    pub struct FactChannelRemoved {
        pub at: i64,
        pub id: String,
    }

    #[derive(Default)]
    pub struct FactUserMentionsChanged {
        pub at: i64,
        pub mentions: Vec<UserMention>,
    }

    #[derive(Default)]
    pub struct ChannelUpdateInput {
        pub id: String,
        pub description: Option<String>,
        pub repo: Option<String>,
        pub name: Option<String>,
        pub category: Option<String>,
        pub before: Option<String>,
        pub members: Option<Vec<String>>,
    }

    #[derive(Default)]
    pub struct ChannelDefaultSetInput {
        pub id: String,
    }

    #[derive(Default)]
    pub struct ChannelMessageListInput {
        pub id: String,
        pub before: Option<i64>,
        pub limit: Option<i64>,
    }

    #[derive(Default)]
    pub struct ChannelMarkReadInput {
        pub id: String,
        pub number: i64,
        pub from: Option<ParticipantId>,
    }

    pub struct ChannelMessageDeleteInput {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::MessageId"))]
        pub id: MessageId,
    }

    pub struct ChannelPinSetInput {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::MessageId"))]
        pub id: MessageId,
        pub on: bool,
    }

    #[derive(Default)]
    pub struct ChannelPinListInput {
        pub id: String,
    }

    pub struct ChannelThreadCreateInput {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::MessageId"))]
        pub id: MessageId,
        pub request_key: Option<String>,
    }

    #[derive(Default)]
    pub struct ChannelDirectCreateInput {
        pub agent: String,
        pub from: Option<ParticipantId>,
    }

    #[derive(Default)]
    pub struct ChannelMarkUnreadInput {
        pub id: String,
        pub number: i64,
        pub from: Option<ParticipantId>,
    }

    #[derive(Default, Eq)]
    pub struct ChannelSummary {
        pub unread_total: i64,
        pub unread_under: BTreeMap<String, i64>,
    }
}

/// One message as the channel feed folder needs it (`vibevalley_core::channel::fold_feed`): no text or payloads cross the bridge.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct FeedFoldEntry {
    /// Who said it; empty for a notice, which never joins a run.
    pub sender: String,
    pub at: i64,
    /// Calendar day bucket (local `YYYY-M-D`): a new day starts with a day line.
    pub day_key: String,
    pub is_reply: bool,
    pub has_reactions: bool,
    pub starts_thread: bool,
}

/// How the feed draws one message, in the order the entries came.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct FeedFoldRow {
    /// Drawn under the previous message's sender header.
    pub continues: bool,
    /// A day line goes above it.
    pub new_day: bool,
}

/// What a quick-switcher row leads to.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum SwitchTargetKind {
    #[serde(rename = "channel")]
    Channel,
    #[serde(rename = "direct")]
    Direct,
    #[serde(rename = "thread")]
    Thread,
    /// A teammate with no direct channel yet: choosing it opens one.
    #[serde(rename = "profile")]
    Profile,
}

/// One quick-switcher row (`vibevalley_core::channel::rank_switch_targets` orders them).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct SwitchTarget {
    pub kind: SwitchTargetKind,
    /// Channel id, or profile id when no direct channel exists yet.
    pub id: String,
    pub label: String,
    pub hint: String,
    pub unread: i64,
    pub at: i64,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "channel";
    types: [MessageKind,
    FeedFoldEntry,
    FeedFoldRow,
    SwitchTargetKind,
    SwitchTarget,
    ChannelSummary,
    Notify,
    Embed,
    Reaction,
    ChatMessage,
    ChannelType,
    SubjectKind,
    ChannelLast,
    Channel,
    UserMention,
    Chat,
    ChannelEvent,
    ChannelCommand,
    SayRequest,
    ChannelUpdate,
    ChannelRequest,
    ChatReadRequest,
    MessageEdit,
    NotifyRequest,
    ReactionSet,
    OnSet,
    MessageSearch,
    ChannelUnread,
    MessageHit,
    FactMessageChanged,
    FactChannelChanged,
    FactChannelRemoved,
    FactUserMentionsChanged,
    ChannelUpdateInput,
    ChannelDefaultSetInput,
    ChannelMessageListInput,
    ChannelMarkReadInput,
    ChannelMessageDeleteInput,
    ChannelPinSetInput,
    ChannelPinListInput,
    ChannelThreadCreateInput,
    ChannelDirectCreateInput,
    ChannelMarkUnreadInput];
    aliases: [];
}
