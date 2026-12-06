//! Typed SQL enum wrappers for string-backed `TEXT` columns.
//!
//! Every enum maps 1:1 to a `TEXT` column across SQLite and PostgreSQL, failing
//! loudly with `QbError::Codec` on unknown database values instead of falling back.

use v_db::sql_enum;
use vibevalley_protocol::{
    ActorKind, AgentRole, ChannelType, Deliverable, EntityKind, IssueCanceled, IssueStatus, Landing, LibraryOriginKind, LinkOrigin, MediaInputPhase,
    MemoryKind, MessageKind, Missing, NoteType, Notify, Outcome, ParticipantId, Priority, PublishPlatform, PullRequestState, RelationKind, RemotePlatform,
    SessionController, SessionMode, SessionPermissionMode, SuggestionStatus,
};

sql_enum! {
    pub(crate) enum DbNoteType <=> NoteType {
        Doc = "doc",
        Base = "base",
        Canvas = "canvas",
        Media = "media",
    }
}

sql_enum! {
    pub(crate) enum DbSuggestionStatus <=> SuggestionStatus {
        Open = "open",
        Accepted = "accepted",
        Rejected = "rejected",
    }
}

sql_enum! {
    pub(crate) enum DbNoteChangeKind {
        Files = "files",
    }
}

sql_enum! {
    pub(crate) enum DbPublishPlatform <=> PublishPlatform {
        Github = "github",
        Gitlab = "gitlab",
    }
}

sql_enum! {
    pub(crate) enum DbPullRequestState <=> PullRequestState {
        Open = "open",
        Merged = "merged",
        Closed = "closed",
    }
}

sql_enum! {
    pub(crate) enum DbActorKind <=> ActorKind {
        User = "user",
        Agent = "agent",
        System = "system",
    }
}

sql_enum! {
    pub(crate) enum DbMemoryKind <=> MemoryKind {
        Note = "note",
        Issue = "issue",
        Profile = "profile",
        Episode = "episode",
    }
}

sql_enum! {
    pub(crate) enum DbRemotePlatform <=> RemotePlatform {
        Ios = "ios",
        Android = "android",
        Cli = "cli",
        Machine = "machine",
        Sandbox = "sandbox",
        Other = "other",
    }
}

sql_enum! {
    pub(crate) enum DbPriority <=> Priority {
        Urgent = "urgent",
        High = "high",
        Medium = "medium",
        Low = "low",
    }
}

sql_enum! {
    pub(crate) enum DbIssueStatus <=> IssueStatus {
        Backlog = "backlog",
        Todo = "todo",
        InProgress = "in_progress",
        InReview = "in_review",
        Done = "done",
        Canceled = "canceled",
    }
}

sql_enum! {
    pub(crate) enum DbDeliverable <=> Deliverable {
        Change = "change",
        Branch = "branch",
        Answer = "answer",
        PullRequest = "pull_request",
    }
}

sql_enum! {
    pub(crate) enum DbIssueCanceled <=> IssueCanceled {
        Dismissed = "dismissed",
        Lost = "lost",
    }
}

sql_enum! {
    pub(crate) enum DbLanding <=> Landing {
        Merged = "merged",
        PullRequest = "pull_request",
        Submitted = "submitted",
        Kept = "kept",
        None = "none",
    }
}

sql_enum! {
    pub(crate) enum DbSessionController <=> SessionController {
        User = "user",
        IssueBoard = "issueBoard",
        Channel = "channel",
        Daemon = "daemon",
    }
}

sql_enum! {
    pub(crate) enum DbAgentRole <=> AgentRole {
        Orchestrator = "orchestrator",
        Worker = "worker",
    }
}

sql_enum! {
    pub(crate) enum DbSessionPermissionMode <=> SessionPermissionMode {
        Ask = "ask",
        AcceptEdits = "acceptEdits",
        Bypass = "bypass",
        ReadOnly = "readOnly",
        Plan = "plan",
    }
}

sql_enum! {
    pub(crate) enum DbOutcome <=> Outcome {
        Completed = "completed",
        Failed = "failed",
        Interrupted = "interrupted",
    }
}

sql_enum! {
    pub(crate) enum DbMissing <=> Missing {
        DeepseekKey = "deepseekKey",
        MossAccount = "mossAccount",
        MossKey = "mossKey",
        MossOff = "mossOff",
        Binding = "binding",
    }
}

sql_enum! {
    pub(crate) enum DbInboxSource {
        Channel = "channel",
        WorkspaceUser = "workspace_user",
        ChannelDirect = "channel_direct",
        ChannelOrchestrator = "channel_orchestrator",
        IssueComment = "issue_comment",
        PassiveContext = "passive_context",
    }
}

v_core::mirror_enum!(
    fn inbox_source_from_mailbox(vibevalley_core::store_types::MailboxSource) -> DbInboxSource {
        WorkspaceUser, ChannelDirect, ChannelOrchestrator, IssueComment, PassiveContext
    }
);

impl From<vibevalley_core::store_types::MailboxSource> for DbInboxSource {
    fn from(s: vibevalley_core::store_types::MailboxSource) -> Self {
        inbox_source_from_mailbox(s)
    }
}

v_core::mirror_enum!(
    fn mailbox_source_from_inbox(DbInboxSource) -> vibevalley_core::store_types::MailboxSource {
        WorkspaceUser, ChannelDirect, ChannelOrchestrator, IssueComment, PassiveContext
    }
    extra {
        DbInboxSource::Channel => vibevalley_core::store_types::MailboxSource::PassiveContext,
    }
);

impl From<DbInboxSource> for vibevalley_core::store_types::MailboxSource {
    fn from(s: DbInboxSource) -> Self {
        mailbox_source_from_inbox(s)
    }
}

sql_enum! {
    pub(crate) enum DbInboxStatus <=> vibevalley_core::store_types::MailboxStatus {
        Pending = "pending",
        Claimed = "claimed",
        Done = "done",
        Failed = "failed",
        Withdrawn = "withdrawn",
    }
}

v_core::mirror_enum!(
    fn inbox_status_from_delivery(crate::store_types::DeliveryStatus) -> DbInboxStatus {
        Pending, Withdrawn, Failed
    }
    extra {
        crate::store_types::DeliveryStatus::Delivered => DbInboxStatus::Done,
    }
);

impl From<crate::store_types::DeliveryStatus> for DbInboxStatus {
    fn from(s: crate::store_types::DeliveryStatus) -> Self {
        inbox_status_from_delivery(s)
    }
}

v_core::mirror_enum!(
    fn delivery_status_from_inbox(DbInboxStatus) -> crate::store_types::DeliveryStatus {
        Pending, Withdrawn, Failed
    }
    extra {
        DbInboxStatus::Claimed => crate::store_types::DeliveryStatus::Pending,
        DbInboxStatus::Done => crate::store_types::DeliveryStatus::Delivered,
    }
);

impl From<DbInboxStatus> for crate::store_types::DeliveryStatus {
    fn from(s: DbInboxStatus) -> Self {
        delivery_status_from_inbox(s)
    }
}

sql_enum! {
    pub(crate) enum DbMediaInputPhase <=> MediaInputPhase {
        Reserved = "reserved",
        Uploading = "uploading",
        Ready = "ready",
        Failed = "failed",
        Deleting = "deleting",
    }
}

sql_enum! {
    pub(crate) enum DbLibraryOriginKind <=> LibraryOriginKind {
        Generated = "generated",
        Uploaded = "uploaded",
        Fetched = "fetched",
    }
}

sql_enum! {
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

sql_enum! {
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
    }
}

sql_enum! {
    pub enum DbSessionMode <=> SessionMode {
        Interactive = "interactive",
        Execute = "execute",
        Draft = "draft",
        Review = "review",
        Collaborate = "collaborate",
        Daemon = "daemon",
    }
}

sql_enum! {
    pub(crate) enum DbLinkOrigin <=> LinkOrigin {
        Parsed = "parsed",
        Explicit = "explicit",
        Agent = "agent",
    }
}

sql_enum! {
    pub(crate) enum DbConnectorOutboxState {
        Pending = "pending",
        Processing = "processing",
        Sent = "sent",
        Dropped = "dropped",
    }
}

sql_enum! {
    pub(crate) enum DbChannelType <=> ChannelType {
        Channel = "channel",
        Direct = "direct",
        Thread = "thread",
    }
}

sql_enum! {
    pub(crate) enum DbChannelNotify <=> Notify {
        All = "all",
        Mentions = "mentions",
        None = "none",
    }
}

sql_enum! {
    pub(crate) enum DbMessageKind <=> MessageKind {
        Chat = "chat",
        Dispatch = "dispatch",
        Report = "report",
        Notice = "notice",
    }
}

sql_enum! {
    pub(crate) enum DbDeliveryRecipientKind {
        User = "user",
        Agent = "agent",
        Session = "session",
    }
}

impl DbDeliveryRecipientKind {
    pub(crate) fn split(recipient: &ParticipantId) -> (Self, &str) {
        match recipient {
            ParticipantId::User(id) => (Self::User, id.as_str()),
            ParticipantId::Agent(id) => (Self::Agent, id.as_str()),
            ParticipantId::Session(id) => (Self::Session, id.as_str()),
        }
    }

    pub(crate) fn into_participant(self, id: String) -> ParticipantId {
        match self {
            Self::User => ParticipantId::User(id),
            Self::Agent => ParticipantId::Agent(id),
            Self::Session => ParticipantId::Session(id),
        }
    }
}
