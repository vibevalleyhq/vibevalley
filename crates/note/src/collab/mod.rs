//! Loro 1.18.0 collaborative content-plane kernel (`crates/core/src/collab/`).
//!
//! Strictly scoped to VibeValley's **Content Plane** (notes: doc,
//! base, canvas, media). Never
//! used for the control plane (`SpaceState`), event stream plane, or code plane.

pub mod cache;
pub mod doc;
pub mod presence;

use thiserror::Error;

#[derive(Debug, Error)]
pub enum CollabError {
    #[error("loro error: {0}")]
    Loro(String),
    #[error("invalid binary encoding: {0}")]
    Encoding(String),
    #[error("json codec error: {0}")]
    Json(#[from] serde_json::Error),
    #[error("invalid cursor or range: {0}")]
    Cursor(String),
    #[error("node not found: {0}")]
    NotFound(String),
}

impl From<loro::LoroError> for CollabError {
    fn from(err: loro::LoroError) -> Self {
        Self::Loro(err.to_string())
    }
}

impl From<loro::LoroEncodeError> for CollabError {
    fn from(err: loro::LoroEncodeError) -> Self {
        Self::Encoding(err.to_string())
    }
}

impl vibevalley_kit::core::fault::Reportable for CollabError {
    fn error_class(&self) -> vibevalley_kit::core::fault::ErrorClass {
        use vibevalley_kit::core::fault::ErrorClass;
        match self {
            Self::NotFound(_) => ErrorClass::NotFound,
            Self::Encoding(_) | Self::Json(_) | Self::Cursor(_) => ErrorClass::InvalidInput,
            Self::Loro(_) => ErrorClass::Internal,
        }
    }
}

impl From<CollabError> for vibevalley_protocol::ApiError {
    fn from(err: CollabError) -> Self {
        use vibevalley_protocol::BizCode;
        let code = match &err {
            CollabError::NotFound(_) => BizCode::NotFound,
            CollabError::Encoding(_) | CollabError::Json(_) | CollabError::Cursor(_) => BizCode::InvalidInput,
            CollabError::Loro(_) => BizCode::InternalError,
        };
        Self::new(code, err.to_string())
    }
}

pub use cache::{
    CollabCacheConfig, CollabCacheStats, CollabRoomCache, DEFAULT_COLLAB_CACHE_CAPACITY, DEFAULT_COMPACT_AFTER_EDITS, DEFAULT_FLUSH_AFTER_EDITS,
    DEFAULT_MAX_DIRTY_AGE_MS, FileSyncDelta, FlushMode, FlushPayload, RoomDirtyState, compute_file_sync_delta,
};
pub use doc::{
    BlockNodeSnapshot, CollabDoc, CommitMeta, DocSnapshot, HTML_TEXT_KEY, HistoryEntry, ResolvedRange, StoreEntrySnapshot, SuggestionSpan, SyncExport,
    TextRangeAnchor, TreeNode, coalesce_suggestions, decode_frontiers, decode_version_vector, encode_frontiers, encode_version_vector,
};
pub use loro::VersionVector;
pub use presence::{DEFAULT_PRESENCE_TTL_MS, PresenceHub, PresenceKind, PresencePayload, PresenceViewport};
