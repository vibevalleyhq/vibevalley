#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;

crate::wire_enum! {
    pub enum InboxKind {
        Review => "review",
        Ask => "ask",
        Fix => "fix",
        Interrupted => "interrupted",
        Conflict => "conflict",
        Quiet => "quiet",
        Mention => "mention",
        CronAsk => "cron-ask",
        BudgetReached => "budget_reached",
    }
}

crate::wire_types! {
    pub struct InboxFromSession {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        pub id: SessionId,
        pub name: String,
        pub agent: String,
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct InboxFromOrchestrator {}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct InboxFromRuntime {}

crate::wire_types! {
    /// Told apart by `kind`.
    #[serde(tag = "kind")]
    pub enum InboxFrom {
        #[serde(rename = "session")]
        Session(InboxFromSession),
        #[serde(rename = "orchestrator")]
        Orchestrator(InboxFromOrchestrator),
        #[serde(rename = "runtime")]
        Runtime(InboxFromRuntime),
    }

    pub struct InboxTargetSession {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        pub id: SessionId,
    }

    pub struct InboxTargetIssue {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
        pub id: IssueId,
    }

    #[derive(Default)]
    pub struct InboxTargetChat {
        pub channel: String,
    }

    #[derive(Default)]
    pub struct InboxTargetRuntime {
        pub task_id: String,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
        pub session_id: Option<SessionId>,
    }

    /// Told apart by `kind`.
    #[serde(tag = "kind")]
    pub enum InboxTarget {
        #[serde(rename = "session")]
        Session(InboxTargetSession),
        #[serde(rename = "issue")]
        Issue(InboxTargetIssue),
        #[serde(rename = "chat")]
        Chat(InboxTargetChat),
        #[serde(rename = "runtime")]
        Runtime(InboxTargetRuntime),
    }

    /// What an item says on each route the user hears it on.
    #[derive(Default)]
    pub struct InboxWords {
        pub label: String,
        pub title: String,
        pub body: String,
        pub tray: String,
    }

    pub struct InboxItem {
        pub id: String,
        pub kind: InboxKind,
        pub from: InboxFrom,
        /// Who it is from, as the routes say it: the helper's name, or the orchestrator.
        pub who: String,
        pub text: String,
        pub at: i64,
        pub target: InboxTarget,
        pub words: InboxWords,
    }

    #[derive(Default)]
    pub struct FactRuntimeInboxChanged {
        pub at: i64,
        pub items: Vec<InboxItem>,
    }
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "inbox";
    types: [InboxKind,
    InboxFromSession,
    InboxFromOrchestrator,
    InboxFromRuntime,
    InboxFrom,
    InboxTargetSession,
    InboxTargetIssue,
    InboxTargetChat,
    InboxTargetRuntime,
    InboxTarget,
    InboxWords,
    InboxItem,
    FactRuntimeInboxChanged];
    aliases: [];
}
