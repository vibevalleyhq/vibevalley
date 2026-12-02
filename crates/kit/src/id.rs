//! Monotonic UUID v7 entity identifiers and random UUID v4 tokens.
//!
//! - [`new_v7`] / [`new_v7_prefixed`]: canonical lowercase hyphenated RFC 9562 UUID v7
//!   identifiers generated with a monotonic sub-millisecond counter so rapid sequential
//!   calls remain strictly lexicographically time-sortable.
//! - [`v7_timestamp_ms`]: extracts the 48-bit Unix millisecond timestamp from a raw or
//!   `<prefix>_<uuid>` UUID v7 string.
//! - [`new_v4_token`]: cryptographically random, non-sortable 32-char lowercase hex
//!   UUID v4 for opaque tokens and nonces.

use std::sync::LazyLock;

pub use uuid::Uuid;
use uuid::{ContextV7, Timestamp, Version};

use crate::sync::Mutex;

static V7_CONTEXT: LazyLock<Mutex<ContextV7>> = LazyLock::new(|| Mutex::new(ContextV7::new()));

/// Generates a canonical hyphenated lowercase UUID v7 that is monotonic and
/// lexicographically time-sortable.
pub fn new_v7() -> String {
    let ctx = V7_CONTEXT.lock();
    Uuid::new_v7(Timestamp::now(&*ctx)).hyphenated().to_string()
}

/// Generates a prefixed monotonic UUID v7 formatted as `{prefix}_{uuid}`.
///
/// If `prefix` is empty, returns the unprefixed canonical UUID v7.
pub fn new_v7_prefixed(prefix: &str) -> String {
    if prefix.is_empty() { new_v7() } else { format!("{prefix}_{}", new_v7()) }
}

/// Extracts the 48-bit Unix epoch millisecond timestamp from a raw or `<prefix>_<uuid>`
/// UUID v7 string.
///
/// Returns `None` for non-UUID inputs or UUIDs whose version is not v7.
pub fn v7_timestamp_ms(id: &str) -> Option<i64> {
    let parsed = Uuid::parse_str(id).ok().or_else(|| {
        let (_, tail) = id.rsplit_once('_')?;
        Uuid::parse_str(tail).ok()
    })?;
    if parsed.get_version() != Some(Version::SortRand) {
        return None;
    }
    let bytes = parsed.as_bytes();
    let ms = ((u64::from(bytes[0])) << 40)
        | ((u64::from(bytes[1])) << 32)
        | ((u64::from(bytes[2])) << 24)
        | ((u64::from(bytes[3])) << 16)
        | ((u64::from(bytes[4])) << 8)
        | u64::from(bytes[5]);
    i64::try_from(ms).ok()
}

/// Generates a cryptographically random, non-sortable 32-character lowercase hex
/// UUID v4 suitable for opaque tokens and nonces.
pub fn new_v4_token() -> String {
    Uuid::new_v4().simple().to_string()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn new_v7_is_strictly_monotonic_and_canonical_lowercase() {
        let mut prev = new_v7();
        assert_eq!(prev.len(), 36);
        assert_eq!(prev, prev.to_ascii_lowercase());
        for _ in 0..1024 {
            let next = new_v7();
            assert_eq!(next.len(), 36);
            assert!(prev < next, "expected strictly monotonic v7: {prev} < {next}");
            prev = next;
        }
    }

    #[test]
    fn v7_timestamp_ms_round_trips_raw_and_prefixed_ids() {
        let before = crate::time::now_ms();
        let raw = new_v7();
        let prefixed = new_v7_prefixed("iss");
        let multi_prefix = new_v7_prefixed("run_step");
        let after = crate::time::now_ms();

        let raw_ts = v7_timestamp_ms(&raw).expect("raw v7 timestamp");
        let prefixed_ts = v7_timestamp_ms(&prefixed).expect("prefixed v7 timestamp");
        let multi_ts = v7_timestamp_ms(&multi_prefix).expect("multi-prefix v7 timestamp");

        assert!(prefixed.starts_with("iss_"));
        assert!(multi_prefix.starts_with("run_step_"));
        assert!(raw_ts >= before && raw_ts <= after, "raw_ts={raw_ts} not in [{before}, {after}]");
        assert!(prefixed_ts >= raw_ts && prefixed_ts <= after);
        assert!(multi_ts >= prefixed_ts && multi_ts <= after);
    }

    #[test]
    fn empty_prefix_returns_unprefixed_v7() {
        let id = new_v7_prefixed("");
        assert!(!id.starts_with('_'));
        assert_eq!(id.len(), 36);
        assert!(v7_timestamp_ms(&id).is_some());
    }

    #[test]
    fn v7_timestamp_ms_rejects_v4_and_invalid_inputs() {
        let v4_token = new_v4_token();
        assert_eq!(v4_token.len(), 32);
        assert!(v4_token.bytes().all(|b| b.is_ascii_hexdigit() && !b.is_ascii_uppercase()));
        assert_eq!(v7_timestamp_ms(&v4_token), None);
        assert_eq!(v7_timestamp_ms(&Uuid::new_v4().to_string()), None);
        assert_eq!(v7_timestamp_ms(&format!("tok_{}", Uuid::new_v4())), None);
        assert_eq!(v7_timestamp_ms("not-a-uuid"), None);
        assert_eq!(v7_timestamp_ms("iss_not-a-uuid"), None);
        assert_eq!(v7_timestamp_ms(""), None);
    }

    #[test]
    fn v7_timestamp_ms_matches_explicit_timestamp() {
        let expected_ms: u64 = 1_735_689_600_123;
        let ts = Timestamp::from_unix_time(expected_ms / 1000, ((expected_ms % 1000) * 1_000_000) as u32, 0, 0);
        let id = Uuid::new_v7(ts).hyphenated().to_string();
        assert_eq!(v7_timestamp_ms(&id), Some(expected_ms as i64));
        assert_eq!(v7_timestamp_ms(&format!("note_{id}")), Some(expected_ms as i64));
    }
}
