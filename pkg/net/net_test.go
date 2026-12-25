package net

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func TestHTTPClientAndMiddleware(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		tok, ok := ExtractBearerToken(r.Header.Get("Authorization"))
		if !ok || tok != "demo-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Msg string `json:"msg"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Echo    string `json:"echo"`
			TraceID string `json:"traceId"`
		}{Echo: req.Msg, TraceID: xid.TraceFromContext(r.Context())})
	})
	mux.HandleFunc("GET /panic", func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})

	srv := httptest.NewServer(Chain(mux, RecoverMiddleware, TraceIDMiddleware))
	defer srv.Close()

	client := NewClient(5 * time.Second)
	type reqT struct {
		Msg string `json:"msg"`
	}
	type respT struct {
		Echo    string `json:"echo"`
		TraceID string `json:"traceId"`
	}
	res, err := DoJSON[reqT, respT](
		context.Background(),
		client,
		http.MethodPost,
		srv.URL+"/echo",
		map[string]string{"Authorization": "Bearer demo-tok", "X-Trace-Id": "tr-99"},
		&reqT{Msg: "hello"},
	)
	if err != nil {
		t.Fatalf("DoJSON failed: %v", err)
	}
	if res.Echo != "hello" || res.TraceID != "tr-99" {
		t.Fatalf("unexpected echo response: %+v", res)
	}

	// Panic recovery middleware returns 500.
	resp, err := http.Get(srv.URL + "/panic")
	if err != nil {
		t.Fatalf("GET /panic failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 from panic middleware, got %d", resp.StatusCode)
	}
}

func TestSSEDecoderAndEncoder(t *testing.T) {
	raw := "\uFEFF: keepalive\r\nevent: message_delta\r\nid: 7\r\nretry: 1500\r\ndata: 你好深度求索\r\ndata: 第二行 🚀\r\n\r\n"
	dec := NewSSEDecoder()
	var emitted []SSEEvent
	// Feed 1 byte at a time so every multi-byte UTF-8 rune and CRLF boundary is split.
	for i := 0; i < len(raw); i++ {
		evs, err := dec.PushChunk([]byte{raw[i]})
		if err != nil {
			t.Fatalf("PushChunk failed at byte %d: %v", i, err)
		}
		emitted = append(emitted, evs...)
	}
	tail, err := dec.Finish()
	if err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	emitted = append(emitted, tail...)

	if len(emitted) != 1 {
		t.Fatalf("expected 1 event, got %d: %+v", len(emitted), emitted)
	}
	ev := emitted[0]
	if ev.Event != "message_delta" || ev.ID != "7" || ev.Retry != 1500 || ev.Data != "你好深度求索\n第二行 🚀" {
		t.Fatalf("unexpected decoded SSE event: %+v", ev)
	}
	if dec.LastEventID() != "7" {
		t.Fatalf("expected LastEventID=7, got %q", dec.LastEventID())
	}

	// Line size cap enforcement.
	small := NewSSEDecoderWithLimit(32)
	if _, err := small.PushChunk([]byte("data: " + strings.Repeat("x", 64))); !errors.Is(err, ErrSSELineTooLarge) {
		t.Fatalf("expected ErrSSELineTooLarge, got %v", err)
	}

	// Encoder -> Decoder roundtrip over httptest streaming server.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastID := LastEventID(r)
		sw, err := NewSSEWriter(w)
		if err != nil {
			t.Errorf("NewSSEWriter: %v", err)
			return
		}
		_ = sw.SendComment("ping")
		_ = sw.Send(SSEEvent{Event: "slice", ID: "seq-10", Data: "from:" + lastID + "\nline2"})
	}))
	defer srv.Close()

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	req.Header.Set("Last-Event-ID", "seq-9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE request failed: %v", err)
	}
	defer resp.Body.Close()

	var streamed []SSEEvent
	if err := ReadSSEStream(context.Background(), resp.Body, func(e SSEEvent) (bool, error) {
		streamed = append(streamed, e)
		return false, nil
	}); err != nil {
		t.Fatalf("ReadSSEStream failed: %v", err)
	}
	if len(streamed) != 1 || streamed[0].ID != "seq-10" || streamed[0].Data != "from:seq-9\nline2" {
		t.Fatalf("unexpected streamed events: %+v", streamed)
	}

	// Zero-alloc AppendSSEEvent sanity check.
	var b bytes.Buffer
	if err := WriteSSEEvent(&b, SSEEvent{Event: "ok", ID: "1", Data: "payload"}); err != nil {
		t.Fatalf("WriteSSEEvent failed: %v", err)
	}
	if !strings.Contains(b.String(), "event: ok\nid: 1\ndata: payload\n\n") {
		t.Fatalf("unexpected encoded SSE: %q", b.String())
	}
}

func TestWebSocketRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := AcceptWS(w, r, &WSAcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		var msg struct {
			Ping string `json:"ping"`
		}
		if err := conn.ReadJSON(r.Context(), &msg); err != nil {
			return
		}
		_ = conn.WriteJSON(r.Context(), struct {
			Pong string `json:"pong"`
		}{Pong: msg.Ping})
		_ = conn.CloseNormal("done")
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := DialWS(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("DialWS failed: %v", err)
	}
	defer conn.CloseNow()

	if err := conn.WriteJSON(ctx, struct {
		Ping string `json:"ping"`
	}{Ping: "hello-ws"}); err != nil {
		t.Fatalf("WriteJSON failed: %v", err)
	}
	var reply struct {
		Pong string `json:"pong"`
	}
	if err := conn.ReadJSON(ctx, &reply); err != nil {
		t.Fatalf("ReadJSON failed: %v", err)
	}
	if reply.Pong != "hello-ws" {
		t.Fatalf("unexpected ws reply: %+v", reply)
	}
}

func TestSSRFGuard(t *testing.T) {
	for _, forbidden := range []string{
		"0.0.0.0", "10.0.0.1", "100.64.0.1", "127.0.0.1",
		"169.254.169.254", "172.16.0.1", "172.31.255.254",
		"192.0.2.1", "192.168.1.1", "198.18.0.1", "203.0.113.5",
		"224.0.0.1", "255.255.255.255",
		"::", "::1", "::ffff:127.0.0.1", "::ffff:169.254.169.254",
		"fc00::1", "fd12:3456::1", "fe80::1", "ff02::1", "2001:db8::1", "64:ff9b::10.0.0.1",
	} {
		ip := netip.MustParseAddr(forbidden)
		if !IsForbiddenIP(ip) {
			t.Fatalf("%s must be forbidden", forbidden)
		}
	}
	for _, allowed := range []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"} {
		ip := netip.MustParseAddr(allowed)
		if IsForbiddenIP(ip) {
			t.Fatalf("%s must be allowed", allowed)
		}
	}

	if err := ValidateResolvedAddrs(nil); err == nil {
		t.Fatalf("empty addrs must fail")
	}
	if err := ValidateResolvedAddrs([]netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("169.254.169.254")}); err == nil {
		t.Fatalf("mixed private addrs must fail")
	}
	if err := ValidateResolvedAddrs([]netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1")}); err != nil {
		t.Fatalf("public IPv4 addrs should pass: %v", err)
	}

	base, _ := url.Parse("https://cdn.example.com/assets/a.png")
	if got, err := ValidatePublicRedirect(base, "/assets/b.png"); err != nil || got.String() != "https://cdn.example.com/assets/b.png" {
		t.Fatalf("relative public redirect failed: %v %v", got, err)
	}
	for _, bad := range []string{
		"http://cdn.example.com/downgrade",
		"https://127.0.0.1/admin",
		"https://169.254.169.254/latest/meta-data/",
		"https://10.0.0.5/internal",
		"https://[::ffff:127.0.0.1]/loopback",
		"https://user:pass@cdn.example.com/secret",
		"https://cdn.example.com:8443/alt-port",
		"https://cdn.example.com/a#frag",
		"file:///etc/passwd",
	} {
		if _, err := ValidatePublicRedirect(base, bad); err == nil {
			t.Fatalf("redirect to %s must fail", bad)
		}
	}

	dialer := NewSSRFSafeDialer(time.Second)
	if _, err := dialer.DialContext(context.Background(), "tcp", "127.0.0.1:443"); err == nil {
		t.Fatalf("dialer must reject loopback IP")
	}
	if _, err := ValidatePublicHTTPSURL("http://example.com/a"); !errors.Is(err, ErrSSRFBadURL) {
		t.Fatalf("non-https URL must return ErrSSRFBadURL, got %v", err)
	}
	if _, err := ValidatePublicHTTPSURL("https://localhost/admin"); !errors.Is(err, ErrSSRFBadURL) {
		t.Fatalf("internal hostname must return ErrSSRFBadURL, got %v", err)
	}
}

func TestS3SigV4OfficialVectorsAndXML(t *testing.T) {
	// RFC 4231 test vector 2.
	mac := HMACSHA256([]byte("Jefe"), []byte("what do ya want for nothing?"))
	if hex.EncodeToString(mac[:]) != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Fatalf("HMAC-SHA256 mismatch")
	}

	ts := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	secret := core.NewSecret("wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY")

	// Official AWS SigV4 GET Object test vector.
	signed := SignV4Request(
		"GET",
		"/test.txt",
		nil,
		"examplebucket.s3.amazonaws.com",
		map[string]string{"range": "bytes=0-9"},
		emptySHA256,
		"AKIAIOSFODNN7EXAMPLE",
		secret,
		"us-east-1",
		ts,
	)
	if signed.XAmzDate != "20130524T000000Z" {
		t.Fatalf("unexpected X-Amz-Date: %s", signed.XAmzDate)
	}
	if signed.Signature != "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41" {
		t.Fatalf("SigV4 signature mismatch: got %s", signed.Signature)
	}

	// Official AWS SigV4 Presigned GET URL test vector.
	presigned := PresignV4Get(
		"https",
		"examplebucket.s3.amazonaws.com",
		"/test.txt",
		"AKIAIOSFODNN7EXAMPLE",
		secret,
		"us-east-1",
		ts,
		86400,
	)
	wantPresigned := "https://examplebucket.s3.amazonaws.com/test.txt?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request&X-Amz-Date=20130524T000000Z&X-Amz-Expires=86400&X-Amz-SignedHeaders=host&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if presigned != wantPresigned {
		t.Fatalf("presigned URL mismatch:\ngot:  %s\nwant: %s", presigned, wantPresigned)
	}

	// XML ListObjectsV2 parsing.
	rawXML := `<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult>
  <IsTruncated>true</IsTruncated>
  <NextContinuationToken>tok-2</NextContinuationToken>
  <Contents>
    <Key>prod/attachments/a&amp;b</Key>
    <LastModified>2026-11-26T12:00:00.000Z</LastModified>
    <ETag>&quot;deadbeef&quot;</ETag>
    <Size>128</Size>
  </Contents>
</ListBucketResult>`
	page, err := ParseListObjectsV2XML([]byte(rawXML), "prod/")
	if err != nil {
		t.Fatalf("ParseListObjectsV2XML failed: %v", err)
	}
	if !page.IsTruncated || page.NextContinuationToken != "tok-2" || len(page.Objects) != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
	if page.Objects[0].Key != "attachments/a&b" || page.Objects[0].ETag != "deadbeef" || page.Objects[0].Size != 128 {
		t.Fatalf("unexpected object: %+v", page.Objects[0])
	}

	// S3Client mock roundtrip (Put/Get/Head/Delete).
	store := make(map[string][]byte)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			http.Error(w, "missing sigv4", http.StatusForbidden)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/mybucket/")
		switch r.Method {
		case http.MethodPut:
			body, _ := ReadBounded(r.Body, 1024*1024)
			store[key] = body
			w.Header().Set("ETag", `"abc123"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			b, ok := store[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		case http.MethodHead:
			b, ok := store[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Length", "5")
			w.Header().Set("ETag", `"abc123"`)
			_ = b
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			if _, ok := store[key]; !ok {
				http.NotFound(w, r)
				return
			}
			delete(store, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	clk := core.NewManualClock(ts.UnixMilli())
	s3c, err := NewS3Client(S3Config{
		Endpoint:        srv.URL,
		Region:          "us-east-1",
		Bucket:          "mybucket",
		AccessKeyID:     "AKIAIOSFODNN7EXAMPLE",
		SecretAccessKey: secret,
		PathStyle:       true,
	})
	if err != nil {
		t.Fatalf("NewS3Client failed: %v", err)
	}
	s3c.WithClock(clk)

	meta, err := s3c.Put(context.Background(), "notes/a.txt", []byte("hello"), "text/plain")
	if err != nil || meta.ETag != "abc123" || meta.Size != 5 {
		t.Fatalf("Put failed: %+v %v", meta, err)
	}
	got, ok, err := s3c.Get(context.Background(), "notes/a.txt")
	if err != nil || !ok || string(got) != "hello" {
		t.Fatalf("Get failed: %q %v %v", string(got), ok, err)
	}
	hmeta, ok, err := s3c.Head(context.Background(), "notes/a.txt")
	if err != nil || !ok || hmeta.ETag != "abc123" {
		t.Fatalf("Head failed: %+v %v %v", hmeta, ok, err)
	}
	deleted, err := s3c.Delete(context.Background(), "notes/a.txt")
	if err != nil || !deleted {
		t.Fatalf("Delete failed: %v %v", deleted, err)
	}
}
