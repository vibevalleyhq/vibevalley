//! Pluggable domain-agnostic object storage, path/CAS guards, bounded streaming staging,
//! and orphan-key garbage collection.

pub mod backend;
pub mod gc;
pub mod guard;
pub mod staging;

pub use backend::LocalFsStorage;
pub use backend::{MemoryStorage, ObjectMeta, S3Config, StorageBackend, StorageConfig, StorageError, StorageKind};
pub use gc::{OrphanCandidate, OrphanSweepReport, OrphanSweeper};
pub use guard::{
    CasError, cas_sha256_stem, extract_sha256_tokens, is_cas_blob_id, is_sha256_hex, normalize_key, normalize_prefix, safe_join, verify_expected_hash,
    verify_file_cas,
};
pub use staging::{StageError, StageLimits, StagedFile, StagingArea};
