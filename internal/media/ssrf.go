package media

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrNotPublicHTTPS signals that a URL violates the public HTTPS-on-443 download boundary.
	ErrNotPublicHTTPS = errors.New("not a public https address on port 443")
	// ErrRedirectDisallowed signals that an outbound download attempted an HTTP redirect.
	ErrRedirectDisallowed = errors.New("redirects are disallowed")
	// ErrDisallowedIP signals that DNS resolved to a private, loopback, metadata, or 198.18/15 address.
	ErrDisallowedIP = errors.New("resolved IP address is disallowed")

	prefixRFC2544Benchmark = netip.MustParsePrefix("198.18.0.0/15")
	prefixCGNAT            = netip.MustParsePrefix("100.64.0.0/10")
	prefixIPv4Mapped       = netip.MustParsePrefix("::ffff:0:0/96")
	prefixDoc1             = netip.MustParsePrefix("192.0.2.0/24")
	prefixDoc2             = netip.MustParsePrefix("198.51.100.0/24")
	prefixDoc3             = netip.MustParsePrefix("203.0.113.0/24")
	prefixIETF             = netip.MustParsePrefix("192.0.0.0/24")
	prefixThisNet          = netip.MustParsePrefix("0.0.0.0/8")
	prefixReservedV4       = netip.MustParsePrefix("240.0.0.0/4")
)

// ValidatePublicHTTPSURL enforces that raw is an https:// URL on the default port 443
// with no embedded credentials and a non-private host.
func ValidatePublicHTTPSURL(raw string) (*url.URL, error) {
	if len(raw) == 0 || len(raw) > 8192 {
		return nil, ErrNotPublicHTTPS
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(u.Scheme, "https") || u.User != nil {
		return nil, ErrNotPublicHTTPS
	}
	host := u.Hostname()
	if host == "" {
		return nil, ErrNotPublicHTTPS
	}
	if port := u.Port(); port != "" && port != "443" {
		return nil, ErrNotPublicHTTPS
	}
	lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
	if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") || strings.HasSuffix(lowerHost, ".local") || strings.HasSuffix(lowerHost, ".internal") {
		return nil, ErrNotPublicHTTPS
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if IsDisallowedIP(addr) {
			return nil, ErrDisallowedIP
		}
	}
	return u, nil
}

// IsDisallowedIP returns true for any private, loopback, link-local, metadata,
// multicast, unspecified, CGNAT, RFC 2544 benchmark (198.18.0.0/15), or reserved IP.
func IsDisallowedIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	if addr.Is4In6() || prefixIPv4Mapped.Contains(addr) {
		addr = addr.Unmap()
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() || addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() {
		if prefixRFC2544Benchmark.Contains(addr) ||
			prefixCGNAT.Contains(addr) ||
			prefixDoc1.Contains(addr) ||
			prefixDoc2.Contains(addr) ||
			prefixDoc3.Contains(addr) ||
			prefixIETF.Contains(addr) ||
			prefixThisNet.Contains(addr) ||
			prefixReservedV4.Contains(addr) {
			return true
		}
		b := addr.As4()
		// Broadcast 255.255.255.255
		if b[0] == 255 && b[1] == 255 && b[2] == 255 && b[3] == 255 {
			return true
		}
	}
	return false
}

// NewSafeDownloadFetcher returns an outbound HTTP Fetcher enforcing:
//   - HTTPS on port 443 only
//   - No redirects
//   - No Authorization / Cookie headers forwarded
//   - Custom socket DialContext checking ALL DNS-resolved IPs against IsDisallowedIP
func NewSafeDownloadFetcher(defaultTimeout time.Duration) Fetcher {
	if defaultTimeout <= 0 {
		defaultTimeout = 60 * time.Second
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	resolver := net.DefaultResolver
	transport := &http.Transport{
		Proxy: nil, // Never route SSRF-guarded downloads through ambient proxy bypasses.
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if port != "443" {
				return nil, ErrNotPublicHTTPS
			}
			ips, err := resolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("dns returned no addresses for %s", host)
			}
			// Reject the entire lookup if ANY returned IP is disallowed.
			for _, ip := range ips {
				if IsDisallowedIP(ip) {
					return nil, ErrDisallowedIP
				}
			}
			// Dial the first validated IP directly so DNS rebinding cannot occur.
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
		TLSHandshakeTimeout: 15 * time.Second,
		DisableCompression:  false,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   defaultTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}
	return FetchFunc(func(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
		if _, err := ValidatePublicHTTPSURL(req.URL); err != nil {
			return nil, err
		}
		if req.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, req.Timeout)
			defer cancel()
		}
		httpReq, err := http.NewRequestWithContext(ctx, req.Method, req.URL, req.Body)
		if err != nil {
			return nil, err
		}
		for _, h := range req.Headers {
			// Strip sensitive auth headers on public asset downloads.
			if strings.EqualFold(h[0], "authorization") || strings.EqualFold(h[0], "cookie") {
				continue
			}
			httpReq.Header.Set(h[0], h[1])
		}
		resp, err := client.Do(httpReq)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, ErrFetchTimeout
			}
			return nil, err
		}
		headers := make([][2]string, 0, len(resp.Header))
		for k, vals := range resp.Header {
			if len(vals) > 0 {
				headers = append(headers, [2]string{strings.ToLower(k), vals[0]})
			}
		}
		return &HTTPResponse{
			Status:  resp.StatusCode,
			Headers: headers,
			Body:    resp.Body,
		}, nil
	})
}

// NewStandardHTTPFetcher returns a no-redirect HTTP client suitable for MOSS API calls.
func NewStandardHTTPFetcher(defaultTimeout time.Duration) Fetcher {
	if defaultTimeout <= 0 {
		defaultTimeout = 120 * time.Second
	}
	client := &http.Client{
		Timeout: defaultTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}
	return FetchFunc(func(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
		if req.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, req.Timeout)
			defer cancel()
		}
		httpReq, err := http.NewRequestWithContext(ctx, req.Method, req.URL, req.Body)
		if err != nil {
			return nil, err
		}
		for _, h := range req.Headers {
			httpReq.Header.Set(h[0], h[1])
		}
		resp, err := client.Do(httpReq)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, ErrFetchTimeout
			}
			return nil, err
		}
		headers := make([][2]string, 0, len(resp.Header))
		for k, vals := range resp.Header {
			if len(vals) > 0 {
				headers = append(headers, [2]string{strings.ToLower(k), vals[0]})
			}
		}
		return &HTTPResponse{
			Status:  resp.StatusCode,
			Headers: headers,
			Body:    resp.Body,
		}, nil
	})
}
