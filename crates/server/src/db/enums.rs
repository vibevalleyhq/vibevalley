//! Typed SeaORM `ActiveEnum` wrappers for string-backed enum columns.
//!
//! Every enum here maps 1:1 to a `TEXT` column with `db_type = "String(StringLen::None)"`
//! so existing SQLite and PostgreSQL schemas remain unchanged without migrations, while
//! invalid database values fail loudly at `TryGetable` decode time instead of falling back.

use sea_orm::entity::prelude::*;
use serde::{Deserialize, Serialize};
use vibevalley_protocol::{
    ActorKind, AgentRole, ChannelType, Deliverable, EntityKind, IssueCanceled, IssueStatus, Landing, LibraryOriginKind, LinkOrigin, MediaInputPhase,
    MemoryKind, MessageKind, Missing, NoteType, Outcome, Priority, PublishPlatform, PullRequestState, RelationKind, RemotePlatform, SessionController,
    SessionPermissionMode, SuggestionStatus,
};

macro_rules! db_active_enum {
    ($(#[$meta:meta])* $vis:vis enum $Db:ident <=> $Domain:ty { $($Variant:ident = $str:literal),+ $(,)? }) => {
        $(#[$meta])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, EnumIter, DeriveActiveEnum)]
        #[sea_orm(rs_type = "String", db_type = "String(StringLen::None)")]
        $vis enum $Db {
            $(
                #[sea_orm(string_value = $str)]
                $Variant,
            )+
        }

        impl $Db {
            #[allow(dead_code)]
            pub(crate) const fn as_str(self) -> &'static str {
                match self {
                    $(Self::$Variant => $str,)+
                }
            }
        }

        impl From<$Domain> for $Db {
            fn from(value: $Domain) -> Self {
                match value {
                    $(<$Domain>::$Variant => Self::$Variant,)+
                }
            }
        }

        impl From<$Db> for $Domain {
            fn from(value: $Db) -> Self {
                match value {
                    $($Db::$Variant => <$Domain>::$Variant,)+
                }
            }
        }
    };
    ($(#[$meta:meta])* $vis:vis enum $Db:ident { $($Variant:ident = $str:literal),+ $(,)? }) => {
        $(#[$meta])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, EnumIter, DeriveActiveEnum)]
        #[sea_orm(rs_type = "String", db_type = "String(StringLen::None)")]
        $vis enum $Db {
            $(
                #[sea_orm(string_value = $str)]
                $Variant,
            )+
        }

        impl $Db {
            #[allow(dead_code)]
            pub(crate) const fn as_str(self) -> &'static str {
                match self {
                    $(Self::$Variant => $str,)+
                }
            }
        }
    };
}

db_active_enum! {
    pub(crate) enum DbNoteType <=> NoteType {
        Doc = "doc",
        Base = "base",
        Canvas = "canvas",
        Media = "media",
    }
}

db_active_enum! {
    pub(crate) enum DbSuggestionStatus <=> SuggestionStatus {
        Open = "open",
        Accepted = "accepted",
        Rejected = "rejected",
    }
}

db_active_enum! {
    pub(crate) enum DbNoteChangeKind {
        Files = "files",
    }
}

db_active_enum! {
    pub(crate) enum DbPublishPlatform <=> PublishPlatform {
        Github = "github",
        Gitlab = "gitlab",
    }
}

db_active_enum! {
    pub(crate) enum DbPullRequestState <=> PullRequestState {
        Open = "open",
        Merged = "merged",
        Closed = "closed",
    }
}

db_active_enum! {
    pub(crate) enum DbActorKind <=> ActorKind {
        User = "user",
        Agent = "agent",
        System = "system",
    }
}

db_active_enum! {
    pub(crate) enum DbMemoryKind <=> MemoryKind {
        Note = "note",
        Issue = "issue",
        Profile = "profile",
        Episode = "episode",
    }
}

db_active_enum! {
    pub(crate) enum DbRemotePlatform <=> RemotePlatform {
        Ios = "ios",
        Android = "android",
        Cli = "cli",
        Machine = "machine",
        Sandbox = "sandbox",
        Other = "other",
    }
}

db_active_enum! {
    pub(crate) enum DbPriority <=> Priority {
        Urgent = "urgent",
        High = "high",
        Medium = "medium",
        Low = "low",
    }
}

db_active_enum! {
    pub(crate) enum DbIssueStatus <=> IssueStatus {
        Backlog = "backlog",
        Todo = "todo",
        InProgress = "in_progress",
        InReview = "in_review",
        Done = "done",
        Canceled = "canceled",
    }
}

db_active_enum! {
    pub(crate) enum DbDeliverable <=> Deliverable {
        Change = "change",
        Branch = "branch",
        Answer = "answer",
        PullRequest = "pull_request",
    }
}

db_active_enum! {
    pub(crate) enum DbIssueCanceled <=> IssueCanceled {
        Dismissed = "dismissed",
        Lost = "lost",
    }
}

db_active_enum! {
    pub(crate) enum DbLanding <=> Landing {
        Merged = "merged",
        PullRequest = "pull_request",
        Submitted = "submitted",
        Kept = "kept",
        None = "none",
    }
}

db_active_enum! {
    pub(crate) enum DbSessionController <=> SessionController {
        User = "user",
        IssueBoard = "issueBoard",
        Channel = "channel",
        Daemon = "daemon",
    }
}

db_active_enum! {
    pub(crate) enum DbAgentRole <=> AgentRole {
        Orchestrator = "orchestrator",
        Worker = "worker",
    }
}

db_active_enum! {
    pub(crate) enum DbSessionPermissionMode <=> SessionPermissionMode {
        Ask = "ask",
        AcceptEdits = "acceptEdits",
        Bypass = "bypass",
        ReadOnly = "readOnly",
        Plan = "plan",
    }
}

db_active_enum! {
    pub(crate) enum DbOutcome <=> Outcome {
        Completed = "completed",
        Failed = "failed",
        Interrupted = "interrupted",
    }
}

db_active_enum! {
    pub(crate) enum DbMissing <=> Missing {
        DeepseekKey = "deepseekKey",
        MossAccount = "mossAccount",
        MossKey = "mossKey",
        MossOff = "mossOff",
        Binding = "binding",
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize, EnumIter, DeriveActiveEnum)]
#[serde(rename_all = "snake_case")]
#[sea_orm(rs_type = "String", db_type = "String(StringLen::None)")]
pub enum MailboxSource {
    #[sea_orm(string_value = "workspace_user")]
    WorkspaceUser,
    #[sea_orm(string_value = "channel_direct")]
    ChannelDirect,
    #[sea_orm(string_value = "channel_orchestrator")]
    ChannelOrchestrator,
    #[sea_orm(string_value = "issue_comment")]
    IssueComment,
    /// Durable passive context written for `wakes: false` deliveries; drained on next `wakes: true` turn.
    #[sea_orm(string_value = "passive_context")]
    PassiveContext,
}

impl MailboxSource {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::WorkspaceUser => "workspace_user",
            Self::ChannelDirect => "channel_direct",
            Self::ChannelOrchestrator => "channel_orchestrator",
            Self::IssueComment => "issue_comment",
            Self::PassiveContext => "passive_context",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize, EnumIter, DeriveActiveEnum)]
#[serde(rename_all = "snake_case")]
#[sea_orm(rs_type = "String", db_type = "String(StringLen::None)")]
pub enum MailboxStatus {
    #[sea_orm(string_value = "pending")]
    Pending,
    #[sea_orm(string_value = "claimed")]
    Claimed,
    #[sea_orm(string_value = "done")]
    Done,
    #[sea_orm(string_value = "failed")]
    Failed,
    #[sea_orm(string_value = "withdrawn")]
    Withdrawn,
}

impl MailboxStatus {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Pending => "pending",
            Self::Claimed => "claimed",
            Self::Done => "done",
            Self::Failed => "failed",
            Self::Withdrawn => "withdrawn",
        }
    }
}

db_active_enum! {
    pub(crate) enum DbMediaInputPhase <=> MediaInputPhase {
        Reserved = "reserved",
        Uploading = "uploading",
        Ready = "ready",
        Failed = "failed",
        Deleting = "deleting",
    }
}

db_active_enum! {
    pub(crate) enum DbLibraryOriginKind <=> LibraryOriginKind {
        Generated = "generated",
        Uploaded = "uploaded",
        Fetched = "fetched",
    }
}

db_active_enum! {
    pub enum DbEntityKind <=> EntityKind {
        Channel = "channel",
        Message = "message",
        Issue = "issue",
        Project = "project",
        Note = "note",
        Session = "session",
        Pull = "pull",
    }
}

db_active_enum! {
    pub enum DbRelationKind <=> RelationKind {
        Link = "link",
        Embed = "embed",
        Mentions = "mentions",
        PrimaryThread = "primary_thread",
        Discusses = "discusses",
        PrimaryProject = "primary_project",
        InProject = "in_project",
        Related = "related",
        Duplicate = "duplicate",
        HelperSession = "helper_session",
    }
}

db_active_enum! {
    pub(crate) enum DbLinkOrigin <=> LinkOrigin {
        Parsed = "parsed",
        Explicit = "explicit",
        Agent = "agent",
    }
}

db_active_enum! {
    pub(crate) enum DbConnectorOutboxState {
        Pending = "pending",
        Sent = "sent",
        Dropped = "dropped",
    }
}

db_active_enum! {
    pub(crate) enum DbChannelType <=> ChannelType {
        Channel = "channel",
        Direct = "direct",
        Thread = "thread",
    }
}

db_active_enum! {
    pub(crate) enum DbChannelNotify {
        All = "all",
        Mentions = "mentions",
        None = "none",
    }
}

db_active_enum! {
    pub(crate) enum DbMessageKind <=> MessageKind {
        Chat = "chat",
        Dispatch = "dispatch",
        Report = "report",
        Notice = "notice",
    }
}

db_active_enum! {
    pub(crate) enum DbDeliveryRecipientKind {
        User = "user",
        Agent = "agent",
        Session = "session",
    }
}

db_active_enum! {
    pub(crate) enum DbDeliveryStatus {
        Pending = "pending",
        Delivered = "delivered",
        Withdrawn = "withdrawn",
        Failed = "failed",
    }
}
