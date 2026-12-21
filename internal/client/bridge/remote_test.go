package bridge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestRemoteTransportClientTimeoutsConfigured(t *testing.T) {
	rt, err := NewRemoteTransport("http://127.0.0.1:1", "tok")
	if err != nil {
		t.Fatalf("NewRemoteTransport: %v", err)
	}
	defer rt.Close()

	if rt.client == nil || rt.client.Timeout <= 0 {
		t.Fatalf("expected non-SSE client to configure explicit Timeout, got %+v", rt.client)
	}
	tr, ok := rt.client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected non-SSE client Transport to be *http.Transport")
	}
	if tr.ResponseHeaderTimeout <= 0 || tr.TLSHandshakeTimeout <= 0 {
		t.Fatalf("expected non-SSE transport header/TLS timeouts, got header=%v tls=%v", tr.ResponseHeaderTimeout, tr.TLSHandshakeTimeout)
	}

	if rt.sseClient == nil {
		t.Fatalf("expected dedicated sseClient")
	}
	if rt.sseClient.Timeout != 0 {
		t.Fatalf("expected SSE client to keep Timeout=0 for long-lived streams, got %v", rt.sseClient.Timeout)
	}
	sseTr, ok := rt.sseClient.Transport.(*http.Transport)
	if !ok || sseTr == nil || sseTr.ResponseHeaderTimeout <= 0 {
		t.Fatalf("expected SSE transport to configure dial/header timeouts")
	}
}

func TestRemoteTransportHydrateAllConcurrentSpeedup(t *testing.T) {
	const perSliceDelay = 100 * time.Millisecond
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/slice/") {
			http.NotFound(w, r)
			return
		}
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)

		time.Sleep(perSliceDelay)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"seq":42}`))
	}))
	defer srv.Close()

	rt, err := NewRemoteTransport(srv.URL, "secret")
	if err != nil {
		t.Fatalf("NewRemoteTransport: %v", err)
	}
	defer rt.Close()

	b := NewBridge(nil)
	start := time.Now()
	if err := rt.HydrateAll(context.Background(), b); err != nil {
		t.Fatalf("HydrateAll: %v", err)
	}
	elapsed := time.Since(start)

	if maxInFlight.Load() < 2 {
		t.Fatalf("expected concurrent slice fetches, max in-flight was %d", maxInFlight.Load())
	}
	// Serial would take >= 600ms; concurrent should finish well under 400ms.
	if elapsed >= 450*time.Millisecond {
		t.Fatalf("expected concurrent HydrateAll speedup (<450ms for 6x100ms), took %v", elapsed)
	}
	if b.Board().Seq != 42 || b.Farm().Seq != 42 {
		t.Fatalf("expected hydrated slices to populate bridge, got board=%d farm=%d", b.Board().Seq, b.Farm().Seq)
	}
	if len(protocol.AllSliceKinds) != 6 {
		t.Fatalf("unexpected slice count: %d", len(protocol.AllSliceKinds))
	}
}

func TestRemoteTransportTimeoutOnUnresponsiveServer(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	rt, err := NewRemoteTransport(srv.URL, "")
	if err != nil {
		t.Fatalf("NewRemoteTransport: %v", err)
	}
	defer rt.Close()
	rt.client.Timeout = 120 * time.Millisecond

	b := NewBridge(nil)
	start := time.Now()
	err = rt.HydrateAll(context.Background(), b)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("expected HydrateAll to fail on unresponsive server")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected HydrateAll timeout within client budget, took %v", elapsed)
	}
}

func TestRemoteTransportCallChecksBizCodeOn2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/issue/create":
			_, _ = w.Write([]byte(`{"bizCode":300002,"message":"issue refused"}`))
		case "/api/v1/auth/logout":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rt, err := NewRemoteTransport(srv.URL, "tok")
	if err != nil {
		t.Fatalf("NewRemoteTransport: %v", err)
	}
	defer rt.Close()

	_, err = rt.Call(context.Background(), protocol.OpIssueCreate.Op(), nil)
	var apiErr *protocol.ApiError
	if !errors.As(err, &apiErr) || apiErr.BizCode != protocol.BizCodeIssueRefused {
		t.Fatalf("expected *protocol.ApiError(BizCodeIssueRefused) on 2xx bizCode!=0, got %v", err)
	}

	reply, err := rt.Call(context.Background(), protocol.OpAuthLogout.Op(), nil)
	if err != nil || len(reply.Payload) != 0 {
		t.Fatalf("expected void 2xx ok envelope to return empty payload, got reply=%+v err=%v", reply, err)
	}
}
