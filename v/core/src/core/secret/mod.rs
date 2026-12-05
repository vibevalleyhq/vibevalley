//! Redacted credentials, unified secret redactor, and constant-time SHA-256 token hashing.

mod hash;
pub mod redact;
mod value;

pub use hash::{constant_time_eq, has_token_prefix, sha256_hex, verify_sha256_hex};
pub use redact::{REDACTED, Redactor, contains_ascii_ci, global_redactor, is_sensitive_key, set_global_redactor, set_global_secrets};
pub use value::{IntoBearer, Secret};
