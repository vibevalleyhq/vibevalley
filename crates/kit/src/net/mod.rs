//! Network helpers: canonical loopback detection, outbound HTTP with SSRF guards (`net-client`), and
//! domain-agnostic gateway feed, RPC, HTTP range, bridge, and remote auth primitives (`net-gateway`).

#[cfg(feature = "net-gateway")]
pub mod gateway;
#[cfg(feature = "net-client")]
pub mod outbound;
mod tls;
pub mod ws_frame;

pub use tls::install_default_tls;
pub use ws_frame::{WsCloseFrame, WsFrame};

/// Returns `true` when `host` is a loopback host (`localhost`, IPv4 `127.0.0.0/8`, or IPv6 `::1` / `[::1]`)
/// with an optional numeric `:port` suffix.
pub fn is_loopback_host(host: &str) -> bool {
    let trimmed = host.trim();
    if trimmed.is_empty() {
        return false;
    }
    if let Ok(ip) = trimmed.parse::<std::net::IpAddr>() {
        return ip.is_loopback();
    }
    let (hostname, port) = if let Some(rest) = trimmed.strip_prefix('[') {
        let Some((inner, after)) = rest.split_once(']') else {
            return false;
        };
        if after.is_empty() {
            (inner, None)
        } else if let Some(p) = after.strip_prefix(':') {
            (inner, Some(p))
        } else {
            return false;
        }
    } else if let Some((h, p)) = trimmed.split_once(':') {
        (h, Some(p))
    } else {
        (trimmed, None)
    };
    if let Some(p) = port
        && (p.is_empty() || !p.bytes().all(|b| b.is_ascii_digit()))
    {
        return false;
    }
    hostname.eq_ignore_ascii_case("localhost") || hostname.parse::<std::net::IpAddr>().is_ok_and(|ip| ip.is_loopback())
}

/// Returns `true` when `url` has an authority whose host is a loopback address (`localhost`, `127.0.0.0/8`, or `[::1]`).
pub fn is_loopback_url(url: &str) -> bool {
    let trimmed = url.trim();
    let authority = match trimmed.split_once("://") {
        Some((_scheme, rest)) => rest,
        None => trimmed,
    }
    .split(['/', '?', '#'])
    .next()
    .unwrap_or("");
    if authority.contains('@') {
        return false;
    }
    is_loopback_host(authority)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn loopback_host_and_url_detection() {
        assert!(is_loopback_host("127.0.0.1:8790"));
        assert!(is_loopback_host("localhost"));
        assert!(is_loopback_host("LOCALHOST:3000"));
        assert!(is_loopback_host("[::1]:8080"));
        assert!(is_loopback_host("::1"));
        assert!(!is_loopback_host("127.0.0.1.evil.com"));
        assert!(!is_loopback_host("localhost:abc"));
        assert!(!is_loopback_host(""));

        assert!(is_loopback_url("http://127.0.0.1:8789/api/v1/health"));
        assert!(is_loopback_url("ws://localhost:9222/devtools"));
        assert!(is_loopback_url("http://[::1]:8080"));
        assert!(!is_loopback_url("https://evil.example:8789"));
        assert!(!is_loopback_url("http://127.0.0.1@evil.example/"));
    }
}
