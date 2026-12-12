// Package browser implements a pure-Go (CGO_ENABLED=0) Chrome DevTools Protocol
// (CDP) automation engine with AX-tree short-ref snapshots, snapshot epoch
// stale-ref protection, and SSRF / self-loopback guards.
package browser

import (
	"errors"
	"fmt"
	stdnet "net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

var (
	// ErrDisallowedScheme is returned when navigating to a non-http(s) URL (e.g. file://, javascript:).
	ErrDisallowedScheme = errors.New("browser: only http and https URLs are permitted")
	// ErrBlockedHostPort is returned when navigating to VibeValley's own loopback port or a forbidden private IP.
	ErrBlockedHostPort = errors.New("browser: target host or port is blocked by navigation policy")
	// ErrEvaluateDisabled is returned when browser_evaluate is called without explicit Policy.AllowEvaluate.
	ErrEvaluateDisabled = errors.New("browser: arbitrary JavaScript evaluation is disabled by policy")
	// ErrStaleSnapshot is returned when an action references an outdated snapshotId after navigation.
	ErrStaleSnapshot = errors.New("browser: stale snapshotId; call browser_snapshot to refresh element refs")
	// ErrUnknownRef is returned when an action references an element ref not present in the active snapshot.
	ErrUnknownRef = errors.New("browser: element ref not found in active snapshot")
)

// Policy enforces URL navigation boundaries, SSRF protection, and self-loopback isolation.
type Policy struct {
	// BlockedLoopbackPorts dynamically returns local ports that must NEVER be
	// reachable by the browser (e.g. VibeValley's own loopback /api and /mcp port).
	BlockedLoopbackPorts func() []int
	// AllowedLocalPorts lists local development server ports permitted on loopback
	// (e.g. 3000, 5173, 8080). Ignored for ports returned by BlockedLoopbackPorts.
	AllowedLocalPorts []int
	// AllowLocalDev permits any loopback port EXCEPT those in BlockedLoopbackPorts.
	AllowLocalDev bool
	// AllowEvaluate permits arbitrary JS execution via Engine.Evaluate (default false).
	AllowEvaluate bool
	// SkipDNSResolution disables live DNS lookup in CheckURL (for deterministic unit tests).
	SkipDNSResolution bool
}

// CheckURL validates rawURL against scheme, userinfo, self-loopback, local-dev, and SSRF rules.
func (p Policy) CheckURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty URL", ErrDisallowedScheme)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("browser: invalid URL %q: %w", trimmed, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: %q", ErrDisallowedScheme, u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: URL userinfo is forbidden", ErrBlockedHostPort)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%w: missing hostname", ErrBlockedHostPort)
	}
	port, err := effectivePort(u)
	if err != nil {
		return nil, err
	}

	if isLoopbackHost(host) {
		return u, p.checkLoopbackPort(port)
	}

	if addr, parseErr := netip.ParseAddr(host); parseErr == nil {
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsUnspecified() {
			return u, p.checkLoopbackPort(port)
		}
		if kitnet.IsForbiddenIP(addr) {
			return nil, fmt.Errorf("%w: private or reserved IP %s", ErrBlockedHostPort, addr)
		}
		return u, nil
	}

	if !p.SkipDNSResolution {
		ips, lookupErr := stdnet.LookupIP(host)
		if lookupErr != nil {
			return nil, fmt.Errorf("browser: resolve host %q: %w", host, lookupErr)
		}
		for _, stdIP := range ips {
			addr, ok := netip.AddrFromSlice(stdIP)
			if !ok {
				continue
			}
			addr = addr.Unmap()
			if addr.IsLoopback() || addr.IsUnspecified() {
				if err := p.checkLoopbackPort(port); err != nil {
					return nil, err
				}
				continue
			}
			if kitnet.IsForbiddenIP(addr) {
				return nil, fmt.Errorf("%w: host %q resolves to non-public IP %s", ErrBlockedHostPort, host, addr)
			}
		}
	}
	return u, nil
}

func (p Policy) checkLoopbackPort(port int) error {
	if p.BlockedLoopbackPorts != nil && slices.Contains(p.BlockedLoopbackPorts(), port) {
		return fmt.Errorf("%w: loopback port %d is reserved by VibeValley", ErrBlockedHostPort, port)
	}
	if p.AllowLocalDev || slices.Contains(p.AllowedLocalPorts, port) {
		return nil
	}
	return fmt.Errorf("%w: loopback port %d is not in AllowedLocalPorts", ErrBlockedHostPort, port)
}

func effectivePort(u *url.URL) (int, error) {
	if rawPort := u.Port(); rawPort != "" {
		n, err := strconv.Atoi(rawPort)
		if err != nil || n <= 0 || n > 65535 {
			return 0, fmt.Errorf("%w: invalid port %q", ErrBlockedHostPort, rawPort)
		}
		return n, nil
	}
	if strings.EqualFold(u.Scheme, "https") {
		return 443, nil
	}
	return 80, nil
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "0.0.0.0" {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return addr.Unmap().IsLoopback() || addr.IsUnspecified()
	}
	return false
}
