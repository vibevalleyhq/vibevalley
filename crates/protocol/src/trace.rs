//! ULID-based distributed trace identifiers generated at gateway boundaries.

const CROCKFORD: &[u8; 32] = b"0123456789ABCDEFGHJKMNPQRSTVWXYZ";

/// Generates a 26-character Crockford Base32 ULID string backed by UUIDv7
/// (48-bit Unix millisecond timestamp + 80 bits of OS CSPRNG randomness).
pub fn new_trace_id() -> String {
    encode_ulid(uuid::Uuid::now_v7().as_u128())
}

/// Normalizes an optional trace identifier, discarding blank strings or legacy `"0"`.
pub fn normalize_trace_id(trace_id: Option<String>) -> Option<String> {
    trace_id.and_then(|raw| {
        let trimmed = raw.trim();
        if trimmed.is_empty() || trimmed == "0" {
            None
        } else if trimmed.len() == raw.len() {
            Some(raw)
        } else {
            Some(trimmed.to_string())
        }
    })
}

/// Returns `true` when `trace_id` is a valid 26-character Crockford Base32 ULID.
pub fn is_valid_trace_id(trace_id: &str) -> bool {
    trace_id.len() == 26 && trace_id.bytes().all(|b| CROCKFORD.contains(&b))
}

fn encode_ulid(mut value: u128) -> String {
    let mut buf = [0u8; 26];
    for slot in buf.iter_mut().rev() {
        *slot = CROCKFORD[(value & 0x1f) as usize];
        value >>= 5;
    }
    // SAFETY: every byte in `buf` comes from ASCII `CROCKFORD`.
    String::from_utf8(buf.to_vec()).expect("Crockford Base32 is valid UTF-8")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn new_trace_id_produces_unique_valid_ulids() {
        let a = new_trace_id();
        let b = new_trace_id();
        assert_eq!(a.len(), 26);
        assert_eq!(b.len(), 26);
        assert!(is_valid_trace_id(&a), "expected valid ULID, got {a}");
        assert!(is_valid_trace_id(&b), "expected valid ULID, got {b}");
        assert_ne!(a, b);
    }

    #[test]
    fn normalize_trace_id_filters_empty_and_zero() {
        assert_eq!(normalize_trace_id(None), None);
        assert_eq!(normalize_trace_id(Some(String::new())), None);
        assert_eq!(normalize_trace_id(Some("   ".into())), None);
        assert_eq!(normalize_trace_id(Some("0".into())), None);
        let id = new_trace_id();
        assert_eq!(normalize_trace_id(Some(format!("  {id}  "))), Some(id));
    }
}
