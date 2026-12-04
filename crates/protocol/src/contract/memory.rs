#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use super::*;
use crate::wire::*;

crate::wire_types! {
    #[derive(Default)]
    pub struct RecallPreview {
        pub lines: Vec<String>,
        pub chars: i64,
        pub limit: i64,
    }
}

crate::wire_enum! {
    pub enum MemoryKind {
        Note => "note",
        Issue => "issue",
        Profile => "profile",
        Episode => "episode",
    }
}

crate::wire_types! {
    pub struct Memory {
        pub id: String,
        pub agent: String,
        pub kind: MemoryKind,
        pub text: String,
        pub author: ActorKind,
        pub repo: Option<String>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
        pub session: Option<SessionId>,
        pub at: i64,
        pub recalled: i64,
        pub recalled_at: Option<i64>,
        pub fading: bool,
        pub source: Option<String>,
        #[serde(default)]
        pub scope: Option<String>,
        #[serde(default)]
        pub title: Option<String>,
        #[serde(default)]
        pub importance: Option<i64>,
        #[serde(default)]
        pub replaced_by: Option<String>,
    }

    #[derive(Default)]
    pub struct MemoryRequest {
        pub text: String,
        pub repo: Option<String>,
        /// The client's key for this request: the same key again within a while returns the first one's result and does it once (a retry after a lost reply).
        pub request_key: Option<String>,
        #[serde(default)]
        pub kind: Option<MemoryKind>,
        #[serde(default)]
        pub scope: Option<String>,
        #[serde(default)]
        pub title: Option<String>,
        #[serde(default)]
        pub importance: Option<i64>,
    }

    /// "unknown": the source did not declare a scope.
    #[serde(tag = "kind")]
    pub enum MemoryScope {
        #[serde(rename = "global")]
        Global {},
        #[serde(rename = "repo", rename_all = "camelCase")]
        Repo { repo: String },
        #[serde(rename = "farm")]
        Farm {},
        #[serde(rename = "unknown")]
        Unknown {},
    }

    /// A memory a search found, with the source it came from and how well it matched.
    pub struct MemoryFound {
        pub id: String,
        pub agent: String,
        pub kind: MemoryKind,
        pub text: String,
        pub author: ActorKind,
        pub repo: Option<String>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
        pub session: Option<SessionId>,
        pub at: i64,
        pub recalled: i64,
        pub recalled_at: Option<i64>,
        pub fading: bool,
        pub source: String,
        pub score: JsNumber,
        pub scope: MemoryScope,
        #[serde(default)]
        pub title: Option<String>,
        #[serde(default)]
        pub importance: Option<i64>,
        #[serde(default)]
        pub replaced_by: Option<String>,
    }

    #[derive(Default)]
    pub struct MemorySearch {
        pub found: Vec<MemoryFound>,
        /// The sources asked, as each says it covered the search.
        pub coverage: Vec<String>,
    }

    #[derive(Default)]
    pub struct MemoryList {
        pub memories: Vec<Memory>,
        pub sources: Vec<MemorySourceInfo>,
    }

    #[derive(Default)]
    pub struct MemoryListInput {
        pub agent: String,
    }

    #[derive(Default)]
    pub struct MemoryRecallInput {
        pub agent: String,
        pub repo: Option<String>,
        pub text: Option<String>,
    }

    #[derive(Default)]
    pub struct MemoryCreateInput {
        pub agent: String,
        pub text: String,
        pub repo: Option<String>,
        pub request_key: Option<String>,
        #[serde(default)]
        pub kind: Option<MemoryKind>,
        #[serde(default)]
        pub scope: Option<String>,
        #[serde(default)]
        pub title: Option<String>,
        #[serde(default)]
        pub importance: Option<i64>,
    }

    #[derive(Default)]
    pub struct MemorySearchInput {
        pub agent: Option<String>,
        pub repo: Option<String>,
        pub text: Option<String>,
    }

    #[derive(Default)]
    pub struct MemoryDeleteInput {
        pub agent: String,
        pub memory: String,
    }
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "memory";
    types: [RecallPreview,
    MemoryKind,
    Memory,
    MemoryRequest,
    MemoryScope,
    MemoryFound,
    MemorySearch,
    MemoryList,
    MemoryListInput,
    MemoryRecallInput,
    MemoryCreateInput,
    MemorySearchInput,
    MemoryDeleteInput];
    aliases: [];
}
