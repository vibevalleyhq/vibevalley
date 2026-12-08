package note

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
	kitnet "vibevalley.dev/vibevalley/kit/net"
)

func TestNewUnfurlerUsesSSRFSafeClientAndBlocksResolvedLoopback(t *testing.T) {
	clock := core.NewManualClock(1_700_000_000_000)
	u := NewUnfurler(clock, nil, true)

	client, ok := u.fetcher.(*http.Client)
	if !ok {
		t.Fatalf("expected default fetcher to be *http.Client, got %T", u.fetcher)
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil || tr == http.DefaultTransport {
		t.Fatalf("expected dedicated SSRF-safe *http.Transport, got %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Fatalf("expected Proxy to be nil on SSRF-safe transport")
	}
	if tr.DialContext == nil {
		t.Fatalf("expected custom SSRF-safe DialContext")
	}
	if client.CheckRedirect == nil {
		t.Fatalf("expected CheckRedirect to be set")
	}
	if err := client.CheckRedirect(&http.Request{}, nil); err != http.ErrUseLastResponse {
		t.Fatalf("expected CheckRedirect to return http.ErrUseLastResponse, got %v", err)
	}

	// Start a real loopback HTTP server that serves a secret title.
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>INTERNAL SECRET</title></head><body>ok</body></html>`))
	}))
	defer srv.Close()

	parsedSrv, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port := parsedSrv.Port()

	// Test SSRF-safe dialer directly with a domain that resolves to loopback via /etc/hosts or custom dialer:
	// First verify ValidateResolvedAddrs / SSRFSafeDialer blocks loopback/RFC1918/metadata targets.
	dialer := kitnet.NewSSRFSafeDialer(2 * time.Second)
	for _, blocked := range []string{"127.0.0.1:" + port, "10.0.0.1:80", "169.254.169.254:80"} {
		conn, dialErr := dialer.DialContext(context.Background(), "tcp", blocked)
		if conn != nil {
			_ = conn.Close()
		}
		if dialErr == nil {
			t.Fatalf("expected SSRFSafeDialer to reject %s", blocked)
		}
	}

	// Now build a DNS server stub returning 127.0.0.1 for "rebind.example.test" and wire it into SSRFSafeDialer.Resolver.
	// Using an in-process UDP DNS responder ensures zero external network dependency.
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	defer func() { _ = pc.Close() }()

	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil || n < 12 {
				return
			}
			// Minimal DNS A-record response pointing to 127.0.0.1.
			resp := make([]byte, 0, n+16)
			resp = append(resp, buf[0], buf[1])             // Transaction ID
			resp = append(resp, 0x81, 0x80)                 // Standard response, no error
			resp = append(resp, 0x00, 0x01, 0x00, 0x01)     // QDCOUNT=1, ANCOUNT=1
			resp = append(resp, 0x00, 0x00, 0x00, 0x00)     // NSCOUNT=0, ARCOUNT=0
			resp = append(resp, buf[12:n]...)               // Echo original question
			resp = append(resp, 0xc0, 0x0c)                 // Name pointer to offset 12
			resp = append(resp, 0x00, 0x01, 0x00, 0x01)     // TYPE A, CLASS IN
			resp = append(resp, 0x00, 0x00, 0x00, 0x3c)     // TTL 60
			resp = append(resp, 0x00, 0x04, 127, 0, 0, 1)   // RDLENGTH 4, 127.0.0.1
			_, _ = pc.WriteTo(resp, addr)
		}
	}()

	customResolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "udp", pc.LocalAddr().String())
		},
	}
	rebindDialer := kitnet.NewSSRFSafeDialer(2 * time.Second)
	rebindDialer.Resolver = customResolver

	rebindClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			Proxy:       nil,
			DialContext: rebindDialer.DialContext,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	unfurler := NewUnfurler(clock, rebindClient, true)
	meta, err := unfurler.Unfurl(context.Background(), "http://rebind.example.test:"+port+"/secret")
	if err != nil {
		// If rejected as error, that's also fine; ensure zero hits to local server.
		if hits.Load() != 0 {
			t.Fatalf("local server was hit %d times despite SSRF guard", hits.Load())
		}
		return
	}
	if hits.Load() != 0 {
		t.Fatalf("local server was hit %d times despite SSRF guard", hits.Load())
	}
	if meta.Title != nil && *meta.Title == "INTERNAL SECRET" {
		t.Fatalf("SSRF guard failed: leaked internal page title %q", *meta.Title)
	}
}
