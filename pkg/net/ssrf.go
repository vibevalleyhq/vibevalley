package net

import (
	"context"
	"errors"
	"fmt"
	stdnet "net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

var (
	ErrSSRFBadURL           = errors.New("not a public https address")
	ErrSSRFRejectedTarget   = errors.New("target rejected by SSRF guard")
	ErrSSRFDisallowedIP     = errors.New("resolved IP address is disallowed")
	ErrSSRFTooManyRedirects = errors.New("too many redirects")
)

// IsPublicV4 reports whether ip is a globally routable IPv4 address (blocking loopback,
// private RFC 1918, CGNAT/Tailscale, link-local/cloud metadata, docs, benchmarking, multicast, reserved).
func IsPublicV4(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if !ip.Is4() {
		return false
	}
	b := ip.As4()
	a, b1, c := b[0], b[1], b[2]
	if a == 0 ||
		a == 10 ||
		a == 127 ||
		a >= 224 ||
		(a == 100 && b1 >= 64 && b1 <= 127) ||
		(a == 169 && b1 == 254) ||
		(a == 172 && b1 >= 16 && b1 <= 31) ||
		(a == 192 && (b1 == 168 || (b1 == 0 && (c == 0 || c == 2)) || (b1 == 88 && c == 99))) ||
		(a == 198 && (b1 == 18 || b1 == 19 || (b1 == 51 && c == 100))) ||
		(a == 203 && b1 == 0 && c == 113) {
		return false
	}
	return true
}

// IsForbiddenIP reports whether ip is NOT globally routable (IPv4 or IPv6).
func IsForbiddenIP(ip netip.Addr) bool {
	if !ip.IsValid() {
		return true
	}
	if ip.Is4() {
		return !IsPublicV4(ip)
	}
	if ip.Is4In6() {
		return !IsPublicV4(ip.Unmap())
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsPrivate() {
		return true
	}
	raw := ip.As16()
	seg0 := uint16(raw[0])<<8 | uint16(raw[1])
	seg1 := uint16(raw[2])<<8 | uint16(raw[3])
	seg2 := uint16(raw[4])<<8 | uint16(raw[5])
	seg3 := uint16(raw[6])<<8 | uint16(raw[7])
	// Discard prefix (100::/64)
	if seg0 == 0x0100 && seg1 == 0 && seg2 == 0 && seg3 == 0 {
		return true
	}
	// Unique Local (fc00::/7)
	if (seg0 & 0xfe00) == 0xfc00 {
		return true
	}
	// Link-local unicast (fe80::/10) or deprecated site-local (fec0::/10)
	if (seg0&0xffc0) == 0xfe80 || (seg0&0xffc0) == 0xfec0 {
		return true
	}
	// Documentation (2001:db8::/32)
	if seg0 == 0x2001 && seg1 == 0x0db8 {
		return true
	}
	// NAT64 well-known prefix (64:ff9b::/96)
	if seg0 == 0x0064 && seg1 == 0xff9b &&
		raw[4] == 0 && raw[5] == 0 && raw[6] == 0 && raw[7] == 0 &&
		raw[8] == 0 && raw[9] == 0 && raw[10] == 0 && raw[11] == 0 {
		return true
	}
	// IPv4-compatible deprecated (::/96)
	if raw[0] == 0 && raw[1] == 0 && raw[2] == 0 && raw[3] == 0 &&
		raw[4] == 0 && raw[5] == 0 && raw[6] == 0 && raw[7] == 0 &&
		raw[8] == 0 && raw[9] == 0 && raw[10] == 0 && raw[11] == 0 {
		return true
	}
	return false
}

// IsInternalHostname reports whether host targets localhost, mDNS (.local), internal, ARPA, or cloud metadata names.
func IsInternalHostname(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "" ||
		h == "localhost" ||
		strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".arpa") ||
		h == "metadata"
}

// IsPublicHTTPS reports whether u is HTTPS on default port 443 with no userinfo/fragment
// and a non-internal domain name or globally routable public IP literal.
func IsPublicHTTPS(u *url.URL) bool {
	if u == nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if u.User != nil || u.Fragment != "" {
		return false
	}
	port := u.Port()
	if port != "" && port != "443" {
		return false
	}
	host := u.Hostname()
	if IsInternalHostname(host) {
		return false
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return !IsForbiddenIP(addr)
	}
	// Reject malformed colons in non-IP hostnames.
	if strings.ContainsRune(host, ':') {
		return false
	}
	return true
}

// ValidatePublicHTTPSURL parses raw (up to 8192 bytes) and enforces IsPublicHTTPS.
func ValidatePublicHTTPSURL(raw string) (*url.URL, error) {
	if len(raw) == 0 || len(raw) > 8192 {
		return nil, ErrSSRFBadURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if !IsPublicHTTPS(u) {
		return nil, ErrSSRFBadURL
	}
	return u, nil
}

// ValidatePublicRedirect resolves location against current and ensures the target satisfies IsPublicHTTPS.
func ValidatePublicRedirect(current *url.URL, location string) (*url.URL, error) {
	ref, err := url.Parse(strings.TrimSpace(location))
	if err != nil {
		return nil, fmt.Errorf("invalid redirect location: %w", err)
	}
	target := current.ResolveReference(ref)
	if !IsPublicHTTPS(target) {
		return nil, fmt.Errorf("%w: %s", ErrSSRFRejectedTarget, target.String())
	}
	return target, nil
}

// ValidateResolvedAddrs ensures addrs is non-empty and contains ONLY globally routable public addresses.
func ValidateResolvedAddrs(addrs []netip.Addr) error {
	if len(addrs) == 0 || slices.ContainsFunc(addrs, IsForbiddenIP) {
		return ErrSSRFDisallowedIP
	}
	return nil
}

// SSRFSafeDialer resolves DNS explicitly, validates every resolved IP via IsForbiddenIP,
// and dials the verified IP directly so DNS rebinding cannot bypass the check.
type SSRFSafeDialer struct {
	Dialer   *stdnet.Dialer
	Resolver *stdnet.Resolver
}

// NewSSRFSafeDialer creates a DNS-validating, IP-pinning dialer.
func NewSSRFSafeDialer(timeout time.Duration) *SSRFSafeDialer {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &SSRFSafeDialer{
		Dialer:   &stdnet.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second},
		Resolver: stdnet.DefaultResolver,
	}
}

// DialContext resolves host, verifies all returned IPs are globally routable, and connects to the pinned IP.
func (d *SSRFSafeDialer) DialContext(ctx context.Context, network, address string) (stdnet.Conn, error) {
	host, port, err := stdnet.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSSRFRejectedTarget, err)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if IsForbiddenIP(addr) {
			return nil, fmt.Errorf("%w: %s", ErrSSRFRejectedTarget, host)
		}
		return d.Dialer.DialContext(ctx, network, stdnet.JoinHostPort(addr.String(), port))
	}

	resolver := d.Resolver
	if resolver == nil {
		resolver = stdnet.DefaultResolver
	}
	ips, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSSRFDisallowedIP, err)
	}
	if err := ValidateResolvedAddrs(ips); err != nil {
		return nil, err
	}

	var lastErr error
	for _, ip := range ips {
		conn, dialErr := d.Dialer.DialContext(ctx, network, stdnet.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

// NewSSRFSafeClient builds an *http.Client with proxy disabled, SSRF-safe DNS-pinned dialer,
// and redirect validation enforcing IsPublicHTTPS on every hop up to maxRedirects.
func NewSSRFSafeClient(timeout time.Duration, maxRedirects int) *http.Client {
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	safeDialer := NewSSRFSafeDialer(timeout)
	transport := &http.Transport{
		Proxy:               nil,
		DialContext:         safeDialer.DialContext,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        16,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if maxRedirects <= 0 || len(via) > maxRedirects {
				return ErrSSRFTooManyRedirects
			}
			if !IsPublicHTTPS(req.URL) {
				return fmt.Errorf("%w: %s", ErrSSRFRejectedTarget, req.URL.String())
			}
			return nil
		},
	}
}
