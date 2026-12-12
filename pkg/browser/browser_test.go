package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

func TestPolicy_SSRFAndSelfLoopbackProtection(t *testing.T) {
	pol := Policy{
		BlockedLoopbackPorts: func() []int { return []int{43123} },
		AllowedLocalPorts:    []int{3000, 5173},
		SkipDNSResolution:    true,
	}

	denied := []string{
		"file:///etc/passwd",
		"javascript:alert(1)",
		"http://user:pass@example.com/",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5:8080/admin",
		"http://192.168.1.1/",
		"http://127.0.0.1:43123/mcp",
		"http://localhost:43123/api/v1/issue/list",
		"http://[::1]:43123/mcp",
		"http://127.0.0.1:9999/",
	}
	for _, raw := range denied {
		if _, err := pol.CheckURL(raw); err == nil {
			t.Fatalf("expected Policy.CheckURL(%q) to fail", raw)
		}
	}

	allowed := []string{
		"https://vibevalley.dev/docs",
		"http://localhost:3000/app",
		"http://127.0.0.1:5173/preview",
	}
	for _, raw := range allowed {
		if _, err := pol.CheckURL(raw); err != nil {
			t.Fatalf("expected Policy.CheckURL(%q) to succeed, got %v", raw, err)
		}
	}

	// Even with AllowLocalDev=true, VibeValley's own BlockedLoopbackPorts MUST still be blocked!
	pol.AllowLocalDev = true
	if _, err := pol.CheckURL("http://localhost:43123/mcp"); err == nil {
		t.Fatalf("BlockedLoopbackPorts must override AllowLocalDev")
	}
	if _, err := pol.CheckURL("http://localhost:8787/"); err != nil {
		t.Fatalf("AllowLocalDev should permit non-blocked port 8787: %v", err)
	}
}

type mockCDPServer struct {
	mu          sync.Mutex
	currentURL  string
	typedTexts  []string
	mouseClicks [][2]float64
	pressedKeys []string
}

func startMockCDPServer(t *testing.T) (*httptest.Server, *mockCDPServer) {
	t.Helper()
	state := &mockCDPServer{currentURL: "about:blank"}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, _ *http.Request) {
		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/browser/mock"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"webSocketDebuggerUrl": wsURL,
		})
	})
	mux.HandleFunc("/devtools/browser/mock", func(w http.ResponseWriter, r *http.Request) {
		ws, err := kitnet.AcceptWS(w, r, &kitnet.WSAcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		ctx := r.Context()

		for {
			var req struct {
				ID        int64           `json:"id"`
				Method    string          `json:"method"`
				Params    json.RawMessage `json:"params"`
				SessionID string          `json:"sessionId"`
			}
			if err := ws.ReadJSON(ctx, &req); err != nil {
				return
			}
			res := state.dispatch(req.Method, req.Params)
			reply := map[string]any{
				"id":     req.ID,
				"result": res,
			}
			if req.SessionID != "" {
				reply["sessionId"] = req.SessionID
			}
			if err := ws.WriteJSON(ctx, reply); err != nil {
				return
			}
			if req.Method == "Page.navigate" {
				// Also emit console + 502 network error events to verify asynchronous event ring buffers.
				_ = ws.WriteJSON(ctx, map[string]any{
					"sessionId": req.SessionID,
					"method":    "Runtime.consoleAPICalled",
					"params": map[string]any{
						"type": "info",
						"args": []map[string]any{{"value": "navigated-ready"}},
					},
				})
				_ = ws.WriteJSON(ctx, map[string]any{
					"sessionId": req.SessionID,
					"method":    "Network.responseReceived",
					"params": map[string]any{
						"response": map[string]any{
							"url":        "http://localhost:3000/api/login",
							"status":     502,
							"statusText": "Bad Gateway",
						},
					},
				})
			}
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, state
}

func (m *mockCDPServer) dispatch(method string, params json.RawMessage) any {
	m.mu.Lock()
	defer m.mu.Unlock()

	switch method {
	case "Target.getTargets":
		return map[string]any{
			"targetInfos": []map[string]any{
				{"targetId": "tab-1", "type": "page", "title": "Login Portal", "url": m.currentURL, "attached": true},
			},
		}
	case "Target.createTarget":
		return map[string]any{"targetId": "tab-2"}
	case "Target.attachToTarget":
		return map[string]any{"sessionId": "sess-1"}
	case "Page.navigate":
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(params, &p)
		m.currentURL = p.URL
		return map[string]any{"frameId": "frame-main"}
	case "Runtime.evaluate":
		return map[string]any{
			"result": map[string]any{
				"value": map[string]any{
					"url":   m.currentURL,
					"title": "Login Portal",
				},
			},
		}
	case "Accessibility.getFullAXTree":
		rawStr := func(s string) *AXValue {
			b, _ := json.Marshal(s)
			return &AXValue{Type: "string", Value: b}
		}
		return map[string]any{
			"nodes": []RawAXNode{
				{NodeID: "1", Role: rawStr("RootWebArea"), Name: rawStr("Login Portal"), ChildIDs: []string{"2", "3", "4"}},
				{NodeID: "2", Role: rawStr("heading"), Name: rawStr("Welcome back")},
				{NodeID: "3", Role: rawStr("textbox"), Name: rawStr("Email"), BackendDOMNodeID: 101},
				{NodeID: "4", Role: rawStr("button"), Name: rawStr("Sign in"), BackendDOMNodeID: 202},
			},
		}
	case "DOM.getBoxModel":
		return map[string]any{
			"model": map[string]any{
				"content": []float64{100, 200, 180, 200, 180, 240, 100, 240},
			},
		}
	case "Input.dispatchMouseEvent":
		var p struct {
			Type string  `json:"type"`
			X    float64 `json:"x"`
			Y    float64 `json:"y"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Type == "mousePressed" {
			m.mouseClicks = append(m.mouseClicks, [2]float64{p.X, p.Y})
		}
		return map[string]any{}
	case "Input.insertText":
		var p struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(params, &p)
		m.typedTexts = append(m.typedTexts, p.Text)
		return map[string]any{}
	case "Input.dispatchKeyEvent":
		var p struct {
			Type string `json:"type"`
			Key  string `json:"key"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Type == "keyDown" {
			m.pressedKeys = append(m.pressedKeys, p.Key)
		}
		return map[string]any{}
	case "Page.captureScreenshot":
		return map[string]any{
			"data": base64.StdEncoding.EncodeToString([]byte("FAKE_JPEG_BYTES")),
		}
	default:
		return map[string]any{}
	}
}

func TestEngine_EndToEndSnapshotClickTypeStaleEpochAndScreenshot(t *testing.T) {
	ctx := context.Background()
	srv, mock := startMockCDPServer(t)

	eng := NewEngine(Options{
		CDPURL: srv.URL,
		Policy: Policy{
			AllowedLocalPorts: []int{3000},
			SkipDNSResolution: true,
		},
	})
	defer func() { _ = eng.Close() }()

	// 1. Navigate to localhost:3000/login.
	nav, err := eng.Navigate(ctx, "http://localhost:3000/login")
	if err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if nav.SnapshotID == "" {
		t.Fatalf("expected non-empty SnapshotID")
	}

	// 2. Capture AX snapshot -> assigns [e1] Email textbox and [e2] Sign in button.
	snap, err := eng.Snapshot(ctx, 0)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.RefCount != 2 || !strings.Contains(snap.Text, `[e1] textbox "Email"`) || !strings.Contains(snap.Text, `[e2] button "Sign in"`) {
		t.Fatalf("unexpected distilled AX snapshot:\n%s", snap.Text)
	}

	// 3. Type into e1 AND click e2 using the SAME snapshotId (form-fill without extra round-trips).
	if err := eng.Type(ctx, snap.SnapshotID, "e1", "dev@vibevalley.dev", false); err != nil {
		t.Fatalf("Type(e1): %v", err)
	}
	if err := eng.Click(ctx, snap.SnapshotID, "[e2]"); err != nil {
		t.Fatalf("Click(e2): %v", err)
	}

	mock.mu.Lock()
	if len(mock.typedTexts) != 1 || mock.typedTexts[0] != "dev@vibevalley.dev" {
		t.Fatalf("unexpected typedTexts: %+v", mock.typedTexts)
	}
	if len(mock.mouseClicks) != 1 || mock.mouseClicks[0] != [2]float64{140, 220} {
		t.Fatalf("expected center click at (140,220), got %+v", mock.mouseClicks)
	}
	mock.mu.Unlock()

	// 4. After navigating to a new page, old snapshotId MUST fail closed with ErrStaleSnapshot!
	if _, err := eng.Navigate(ctx, "http://localhost:3000/dashboard"); err != nil {
		t.Fatalf("second Navigate: %v", err)
	}
	if err := eng.Click(ctx, snap.SnapshotID, "e2"); !errors.Is(err, ErrStaleSnapshot) {
		t.Fatalf("expected ErrStaleSnapshot after navigation, got %v", err)
	}

	// 5. Screenshot saves to disk; Tabs & Console work; Evaluate fails closed by default.
	shotPath := filepath.Join(t.TempDir(), "shot.jpg")
	shot, err := eng.Screenshot(ctx, "jpeg", shotPath)
	if err != nil || shot.SavedPath != shotPath || shot.ByteLength != len("FAKE_JPEG_BYTES") {
		t.Fatalf("Screenshot failed: shot=%+v err=%v", shot, err)
	}
	if raw, err := os.ReadFile(shotPath); err != nil || string(raw) != "FAKE_JPEG_BYTES" {
		t.Fatalf("saved screenshot mismatch: %v", err)
	}
	tabs, err := eng.Tabs(ctx)
	if err != nil || len(tabs) != 1 || tabs[0].TargetID != "tab-1" {
		t.Fatalf("Tabs unexpected: tabs=%+v err=%v", tabs, err)
	}
	if _, err := eng.Evaluate(ctx, "1+1"); !errors.Is(err, ErrEvaluateDisabled) {
		t.Fatalf("expected ErrEvaluateDisabled by default, got %v", err)
	}

	// 6. WaitForText, Scroll, TabOpen (advances snapshotId!), and Network (>=400) ring buffer.
	waited, err := eng.WaitForText(ctx, "Welcome back", false, 0)
	if err != nil || !strings.Contains(waited.Text, "Welcome back") {
		t.Fatalf("WaitForText failed: snap=%+v err=%v", waited, err)
	}
	if err := eng.Scroll(ctx, waited.SnapshotID, "", 0, 320); err != nil {
		t.Fatalf("Scroll failed: %v", err)
	}
	newTab, newSnapID, err := eng.TabOpen(ctx, "http://localhost:3000/settings")
	if err != nil || newTab.TargetID != "tab-2" || newSnapID == waited.SnapshotID {
		t.Fatalf("TabOpen expected tab-2 and bumped snapshotId, got tab=%+v snap=%q err=%v", newTab, newSnapID, err)
	}
	netErrs := eng.Network()
	if len(netErrs) == 0 || netErrs[0].Status != 502 {
		t.Fatalf("expected 502 captured in Network() ring buffer, got %+v", netErrs)
	}
}
