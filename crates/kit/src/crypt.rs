//! Hashing, hex encoding, and constant-time comparison primitives.
//!
//! Encapsulates `sha2`, `hex`, and `subtle` so workspace crates do not depend on
//! third-party cryptography/encoding crates directly.

pub use hex::FromHexError as HexError;
pub use sha2::{Digest, Sha256, Sha512};

pub use crate::core::secret::{constant_time_eq, sha256_hex, verify_sha256_hex};

/// Computes the raw 32-byte SHA-256 digest of `bytes`.
pub fn sha256_bytes(bytes: &[u8]) -> [u8; 32] {
    Sha256::digest(bytes).into()
}

/// Computes lowercase hex-encoded SHA-512 digest of `bytes`.
pub fn sha512_hex(bytes: &[u8]) -> String {
    hex::encode(Sha512::digest(bytes))
}

/// Encodes `bytes` as lowercase hexadecimal.
pub fn hex_encode(bytes: impl AsRef<[u8]>) -> String {
    hex::encode(bytes)
}

/// Decodes a hexadecimal string into raw bytes.
pub fn hex_decode(input: impl AsRef<[u8]>) -> Result<Vec<u8>, HexError> {
    hex::decode(input)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sha256_sha512_hex_and_constant_time_eq_work() {
        let h256 = sha256_hex(b"vibevalley");
        assert_eq!(h256.len(), 64);
        assert_eq!(hex_encode(sha256_bytes(b"vibevalley")), h256);
        assert_eq!(hex_decode(&h256).unwrap(), sha256_bytes(b"vibevalley"));

        let h512 = sha512_hex(b"vibevalley");
        assert_eq!(h512.len(), 128);

        assert!(constant_time_eq(b"secret", b"secret"));
        assert!(!constant_time_eq(b"secret", b"public"));
    }
}
