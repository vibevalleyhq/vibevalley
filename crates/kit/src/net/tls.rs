//! Process-wide default TLS crypto provider installation (`ring`).

/// Installs the process-wide `ring` TLS crypto provider once (idempotent).
pub fn install_default_tls() {
    let _ = rustls::crypto::ring::default_provider().install_default();
}
