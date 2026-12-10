package net

import (
	"context"
	"errors"
	"fmt"
	stdnet "net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
)

var (
	ErrSSRFBadURL             = errors.New("not a public https address")
	ErrSSRFRejectedTarget     = errors.New("target rejected by SSRF guard")
	ErrSSRFPublicIPv4Required = errors.New("public IPv4 resolution required")
	ErrSSRFTooManyRedirects   = errors.New("too many redirects")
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
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsPrivate() {
		return true
	}
	raw := ip.As16()
	seg0 := uint16(raw[0])<<8 | uint16(raw[1])
	seg1 := uint16(raw[2])<<8 | uint16(raw[3])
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

// IsPublicHTTPS reports whether u is HTTPS on default port 443 with no userinfo/fragment
// and either a domain name or a public IPv4 literal.
func IsPublicHTTPS(u *url.URL) bool {
	if u == nil || u.Scheme != "https" {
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
	if host == "" {
		return false
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Is4() && IsPublicV4(addr)
	}
	// Reject literal IPv6 bracketed hosts or malformed colons.
	if strings.ContainsRune(host, ':') {
		return false
	}
	return true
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

// ValidateResolvedAddrs ensures addrs is non-empty and contains ONLY globally routable public IPv4 addresses.
func ValidateResolvedAddrs(addrs []netip.Addr) error {
	if len(addrs) == 0 {
		return ErrSSRFPublicIPv4Required
	}
	for _, a := range addrs {
		if !a.Is4() || IsForbiddenIP(a) {
			return ErrSSRFPublicIPv4Required
		}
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

// DialContext resolves host, verifies all returned IPs are public IPv4, and connects to the pinned IP.
func (d *SSRFSafeDialer) DialContext(ctx context.Context, network, address string) (stdnet.Conn, error) {
	host, port, err := stdnet.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSSRFRejectedTarget, err)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !addr.Is4() || IsForbiddenIP(addr) {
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
		return nil, fmt.Errorf("%w: %v", ErrSSRFPublicIPv4Required, err)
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

// PublicBytes holds the downloaded bytes and metadata from PublicDownloadBytes.
type PublicBytes struct {
	Bytes     []byte
	MediaType string
	URL       *url.URL
}

// PublicDownloadBytes downloads a public HTTPS resource with SSRF guarding, DNS pinning,
// redirect re-validation, HTTP 200 enforcement, and streaming maxBytes cap.
func PublicDownloadBytes(ctx context.Context, rawURL string, timeout time.Duration, maxBytes int64, maxRedirects int) (PublicBytes, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || !IsPublicHTTPS(parsed) {
		return PublicBytes{}, ErrSSRFBadURL
	}
	client := NewSSRFSafeClient(timeout, maxRedirects)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return PublicBytes{}, ErrSSRFBadURL
	}
	resp, err := client.Do(req)
	if err != nil {
		return PublicBytes{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return PublicBytes{}, &HTTPError{
			Kind:      HTTPErrStatus,
			Status:    resp.StatusCode,
			Retryable: core.IsRetryableHTTPStatus(resp.StatusCode),
		}
	}
	data, err := ReadBounded(resp.Body, maxBytes)
	if err != nil {
		return PublicBytes{}, err
	}
	mediaType := resp.Header.Get("Content-Type")
	if mt, _, ok := strings.Cut(mediaType, ";"); ok {
		mediaType = mt
	}
	return PublicBytes{
		Bytes:     data,
		MediaType: strings.TrimSpace(mediaType),
		URL:       resp.Request.URL,
	}, nil
}
