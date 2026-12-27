package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/audio"
	"vibevalley.dev/vibevalley/pkg/dictation"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

func TestVoiceTranscribeHTTPOpenAICompatAndValidation(t *testing.T) {
	ctx := context.Background()
	var (
		gotAuth        string
		gotURL         string
		gotContentType string
		gotBody        string
	)
	fetcher := media.FetchFunc(func(_ context.Context, req media.HTTPRequest) (*media.HTTPResponse, error) {
		gotURL = req.URL
		for _, h := range req.Headers {
			switch strings.ToLower(h[0]) {
			case "authorization":
				gotAuth = h[1]
			case "content-type":
				gotContentType = h[1]
			}
		}
		raw, _ := io.ReadAll(req.Body)
		gotBody = string(raw)
		return &media.HTTPResponse{
			Status: http.StatusOK,
			Body:   io.NopCloser(strings.NewReader(`{"text":"修复登录重定向"}`)),
		}, nil
	})

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      t.TempDir(),
		WorkRoot:  t.TempDir(),
		Version:   "0.1.0-dictation-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		SkipHomeLock: true,
		MediaHTTP:    fetcher,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ServeLoopback: %v", err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	wav := audio.EncodeWavPCM16(16000, 1, []int16{1000, -1000, 1500, -1500})
	postWAV := func(token string) (*http.Response, []byte) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ln.URL()+"/api/v1/voice/transcribe?lang=zh", bytes.NewReader(wav))
		req.Header.Set("Content-Type", "audio/wav")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /api/v1/voice/transcribe: %v", err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, raw
	}

	// Unauthenticated POST must be rejected.
	if resp, _ := postWAV(""); resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 401/403 without token, got %d", resp.StatusCode)
	}

	// Without configured transcription key, endpoint returns 503.
	if resp, _ := postWAV(ln.LocalToken()); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when unconfigured, got %d", resp.StatusCode)
	}

	// Configure an OpenAI-compatible transcription provider.
	prevProv := callServerTyped[protocol.ProviderStatus](t, app, protocol.OpProviderGet.ID(), nil)
	_ = callServerTyped[protocol.ProviderStatus](t, app, protocol.OpProviderUpdate.ID(), protocol.ProviderUpdate{
		Revision: prevProv.Revision,
		Providers: []protocol.ProviderItemUpdate{{
			Id:      "openai-stt",
			Name:    "OpenAI STT",
			Kind:    protocol.ProviderKindOpenAi,
			Enabled: true,
			Key:     protocol.SetString("sk-stt-secret"),
			BaseUrl: protocol.SetString("https://stt.example.test/v1"),
		}},
		Transcription: &protocol.ProviderBinding{
			Provider: "openai-stt",
			Model:    "whisper-1",
		},
	})

	resp, raw := postWAV(ln.LocalToken())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", resp.StatusCode, string(raw))
	}
	var res struct {
		Text     string `json:"text"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if res.Text != "修复登录重定向" || res.Provider != "openai-stt" || res.Model != "whisper-1" {
		t.Fatalf("unexpected transcribe result: %+v", res)
	}
	if gotURL != "https://stt.example.test/v1/audio/transcriptions" || gotAuth != "Bearer sk-stt-secret" {
		t.Fatalf("unexpected upstream request url=%q auth=%q", gotURL, gotAuth)
	}
	if !strings.HasPrefix(gotContentType, "multipart/form-data;") || !strings.Contains(gotBody, "whisper-1") || !strings.Contains(gotBody, "RIFF") {
		t.Fatalf("expected multipart WAV upload, contentType=%q", gotContentType)
	}
}

func TestVoiceDictateWebSocketProxyEndToEndAndAuthGate(t *testing.T) {
	ctx := context.Background()

	// Offline fake upstream MOSS Live WebSocket server.
	var (
		mu             sync.Mutex
		upstreamPCM    int
		sentTranscript bool
	)
	fakeMoss := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer moss-live-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()

		for {
			typ, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				mu.Lock()
				upstreamPCM += len(data)
				shouldSend := !sentTranscript
				sentTranscript = true
				mu.Unlock()
				if shouldSend {
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"input.transcript","data":{"text":"流式听写"}}`))
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"input.transcript.done","data":{"text":"流式听写成功"}}`))
				}
				continue
			}
			txt := string(data)
			switch {
			case strings.Contains(txt, `"attach_session"`):
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"session_attached","data":{"session_id":"moss-dict-1","memory_scope":"session","delegation":"none"}}`))
			case strings.Contains(txt, `"session.update"`):
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"session.updated","data":{"error":""}}`))
			case strings.Contains(txt, `"media.configure"`):
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"media.configured","data":{"profile":"standard","input_audio":{"format":"pcm16"}}}`))
			case strings.Contains(txt, `"session.close"`):
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"session.closed","data":{"session_id":"moss-dict-1"}}`))
				return
			}
		}
	}))
	defer fakeMoss.Close()

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      t.TempDir(),
		WorkRoot:  t.TempDir(),
		Version:   "0.1.0-dictation-ws-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// Configure MOSS provider pointing at fakeMoss.
	mossWS := "ws" + strings.TrimPrefix(fakeMoss.URL, "http") + "/v1/realtime"
	prevProv := callServerTyped[protocol.ProviderStatus](t, app, protocol.OpProviderGet.ID(), nil)
	_ = callServerTyped[protocol.ProviderStatus](t, app, protocol.OpProviderUpdate.ID(), protocol.ProviderUpdate{
		Revision: prevProv.Revision,
		Providers: []protocol.ProviderItemUpdate{{
			Id:      "moss",
			Name:    "MOSS",
			Kind:    protocol.ProviderKindMoss,
			Enabled: true,
			Key:     protocol.SetString("moss-live-key"),
			BaseUrl: protocol.SetString(mossWS),
		}},
		Live: &protocol.ProviderBinding{
			Provider: "moss",
			Model:    "moss-live-1.1",
		},
	})

	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ServeLoopback: %v", err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	// 1. Unauthenticated request to /api/v1/voice/dictate/stream must be rejected (401).
	resp, err := http.Get(ln.URL() + "/api/v1/voice/dictate/stream")
	if err != nil {
		t.Fatalf("unauth GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 401/403 for unauthenticated dictate WS, got %d", resp.StatusCode)
	}

	// 2. Drive real pkg/dictation Controller + WSStreamEngine + LoopbackBackend against the gateway!
	lb := voiceio.NewLoopbackBackend()
	veng := voiceio.NewEngine(lb)
	ctrl := dictation.NewController(dictation.VoiceIOHost(veng))

	wsURL := "ws" + strings.TrimPrefix(ln.URL(), "http") + "/api/v1/voice/dictate/stream"
	eng := dictation.NewWSStreamEngine(dictation.WSStreamConfig{
		Name:         "moss-live-proxy",
		URL:          wsURL,
		Headers:      http.Header{"Authorization": []string{"Bearer " + ln.LocalToken()}},
		TickInterval: 10 * time.Millisecond,
	})
	if _, err := ctrl.Start("e2e-ws", eng); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && ctrl.Snapshot().Phase != dictation.PhaseListening {
		time.Sleep(15 * time.Millisecond)
	}
	if ctrl.Snapshot().Phase != dictation.PhaseListening {
		t.Fatalf("expected PhaseListening, got %+v", ctrl.Snapshot())
	}

	// Inject 100ms loud PCM into loopback capture and wait for live transcript.
	pcm := make([]byte, 3200)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:i+2], uint16(8000))
	}
	lb.InjectCapture(pcm)

	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(ctrl.Snapshot().DisplayText(), "流式听写成功") {
		time.Sleep(15 * time.Millisecond)
	}
	ctrl.Stop("e2e-ws")

	waitCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if !ctrl.WaitIdle(waitCtx) {
		t.Fatal("timed out waiting for dictation idle")
	}
	final := ctrl.Snapshot()
	if final.Text != "流式听写成功" || final.Problem != "" {
		t.Fatalf("unexpected WS dictation result: %+v", final)
	}
	mu.Lock()
	sentBytes := upstreamPCM
	mu.Unlock()
	if sentBytes == 0 {
		t.Fatal("expected binary PCM forwarded to upstream MOSS Live server")
	}
}
