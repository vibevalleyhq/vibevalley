package tools

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// IsForbiddenIP reports whether addr is a non-public IP blocked by SSRF protections:
// loopback, RFC1918 private, link-local (incl. 169.254.169.254 metadata), CGNAT (100.64.0.0/10),
// unspecified, multicast, ULA IPv6, benchmark/documentation/reserved ranges.
func IsForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() || addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() {
		// 100.64.0.0/10 (RFC 6598 CGNAT)
		cgnat := netip.MustParsePrefix("100.64.0.0/10")
		// 192.0.0.0/24 (IETF protocol assignments)
		ietf := netip.MustParsePrefix("192.0.0.0/24")
		// 192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24 (TEST-NET)
		doc1 := netip.MustParsePrefix("192.0.2.0/24")
		doc2 := netip.MustParsePrefix("198.51.100.0/24")
		doc3 := netip.MustParsePrefix("203.0.113.0/24")
		// 198.18.0.0/15 (Benchmarking)
		bench := netip.MustParsePrefix("198.18.0.0/15")
		// 240.0.0.0/4 (Reserved / Broadcast 255.255.255.255)
		reserved := netip.MustParsePrefix("240.0.0.0/4")
		// 0.0.0.0/8 ("This network")
		thisNet := netip.MustParsePrefix("0.0.0.0/8")
		for _, p := range []netip.Prefix{cgnat, ietf, doc1, doc2, doc3, bench, reserved, thisNet} {
			if p.Contains(addr) {
				return true
			}
		}
		return false
	}
	if addr.Is6() {
		// 100::/64 (Discard), 2001:db8::/32 (Documentation), fc00::/7 (ULA already caught by IsPrivate)
		discard := netip.MustParsePrefix("100::/64")
		doc := netip.MustParsePrefix("2001:db8::/32")
		if discard.Contains(addr) || doc.Contains(addr) {
			return true
		}
	}
	return false
}

// IsPublicHTTPS verifies that parsed uses https on port 443 with no userinfo
// and a public hostname/IP (blocking localhost, *.local, *.internal, and forbidden IPs).
func IsPublicHTTPS(parsed *url.URL) bool {
	if parsed == nil || !strings.EqualFold(parsed.Scheme, "https") {
		return false
	}
	if parsed.User != nil {
		return false
	}
	if p := parsed.Port(); p != "" && p != "443" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		host == "metadata.google.internal" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !IsForbiddenIP(ip)
	}
	return true
}

// safeDialContext resolves DNS and refuses to dial any forbidden IP address (DNS-rebinding safe).
func safeDialContext(timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("SSRF guard: invalid address %q: %w", addr, err)
		}
		if ip := net.ParseIP(host); ip != nil {
			if IsForbiddenIP(ip) {
				return nil, fmt.Errorf("URL rejected by SSRF guard: forbidden IP %s", ip.String())
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("SSRF guard: no IP resolved for host %q", host)
		}
		for _, ipAddr := range ips {
			if IsForbiddenIP(ipAddr.IP) {
				return nil, fmt.Errorf("URL rejected by SSRF guard: host %q resolved to forbidden IP %s", host, ipAddr.IP.String())
			}
		}
		var lastErr error
		for _, ipAddr := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
}
