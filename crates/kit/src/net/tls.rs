//! Process-wide default TLS crypto provider installation (`ring`).

/// Installs the process-wide `ring` TLS crypto provider once (idempotent).
pub fn install_default_tls() {
    // `ring` is intentionally selected over `aws-lc-rs` to avoid CMake/NASM build requirements.
    #[allow(deprecated)]
    let _ = rustls::crypto::ring::default_provider().install_default();
}
