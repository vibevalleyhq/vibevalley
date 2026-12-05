//! Path traversal guards and content-addressed SHA-256 verification helpers.

pub mod cas;
pub mod path;

pub use cas::{CasError, cas_sha256_stem, extract_sha256_tokens, is_cas_blob_id, is_sha256_hex, verify_expected_hash, verify_file_cas};
pub use path::{normalize_key, normalize_prefix, safe_join};
