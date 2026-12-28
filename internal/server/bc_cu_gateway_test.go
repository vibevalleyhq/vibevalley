package server

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

type testComputerDriver struct {
	mu     sync.Mutex
	clicks [][2]float64
	front  string
	secure bool
}

func (d *testComputerDriver) Permissions() computer.PermissionsStatus {
	return computer.PermissionsStatus{
		Platform:        "darwin",
		ScreenRecording: true,
		Accessibility:   true,
		FrontmostApp:    d.front,
		SecureInput:     d.secure,
	}
}

func (d *testComputerDriver) Displays() ([]computer.DisplayInfo, error) {
	return []computer.DisplayInfo{
		{ID: 1, Primary: true, OriginX: 0, OriginY: 0, Width: 1440, Height: 900, ScaleFactor: 2.0},
	}, nil
}

func (d *testComputerDriver) Windows() ([]computer.WindowInfo, error) {
	return []computer.WindowInfo{{WindowID: 1, OwnerName: d.front, Title: "Main", Width: 1440, Height: 900}}, nil
}

func (d *testComputerDriver) AXSnapshot(int) (computer.AXSnapshot, error) {
	return computer.FormatAXSnapshot(d.front, []computer.AXControl{
		{Role: "AXWindow", Title: "Main", Depth: 0},
		{Ref: "c1", Role: "AXButton", Title: "Deploy Now", DisplayID: 1, NormX: 500, NormY: 250, HasBounds: true, Depth: 1},
	}), nil
}

func (d *testComputerDriver) FrontmostApp() (string, error) { return d.front, nil }
func (d *testComputerDriver) IsSecureInput() bool           { return d.secure }

func (d *testComputerDriver) CaptureDisplay(uint32) (image.Image, computer.DisplayInfo, error) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 500))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	return img, computer.DisplayInfo{ID: 1, Primary: true, Width: 1440, Height: 900, ScaleFactor: 2.0}, nil
}

func (d *testComputerDriver) MouseClick(lx, ly float64, _ string, _ int) error {
	d.mu.Lock()
	d.clicks = append(d.clicks, [2]float64{lx, ly})
	d.mu.Unlock()
	return nil
}

func (d *testComputerDriver) MouseMove(float64, float64) error                 { return nil }
func (d *testComputerDriver) MouseScroll(float64, float64, int32, int32) error { return nil }
func (d *testComputerDriver) TypeText(string) error                            { return nil }
func (d *testComputerDriver) KeyTap(string, []string) error                    { return nil }

func startTestCDP(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	var curURL atomic.Value
	curURL.Store("about:blank")

	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, _ *http.Request) {
		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/browser/test"
		_ = json.NewEncoder(w).Encode(map[string]any{"webSocketDebuggerUrl": wsURL})
	})
	mux.HandleFunc("/devtools/browser/test", func(w http.ResponseWriter, r *http.Request) {
		ws, err := kitnet.AcceptWS(w, r, &kitnet.WSAcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		for {
			var req struct {
				ID        int64           `json:"id"`
				Method    string          `json:"method"`
				Params    json.RawMessage `json:"params"`
				SessionID string          `json:"sessionId"`
			}
			if err := ws.ReadJSON(r.Context(), &req); err != nil {
				return
			}
			var res any = map[string]any{}
			switch req.Method {
			case "Target.getTargets":
				res = map[string]any{"targetInfos": []map[string]any{{"targetId": "t1", "type": "page", "title": "App", "url": curURL.Load().(string)}}}
			case "Target.attachToTarget":
				res = map[string]any{"sessionId": "s1"}
			case "Page.navigate":
				var p struct {
					URL string `json:"url"`
				}
				_ = json.Unmarshal(req.Params, &p)
				curURL.Store(p.URL)
				res = map[string]any{"frameId": "f1"}
			case "Runtime.evaluate":
				res = map[string]any{"result": map[string]any{"value": map[string]any{"url": curURL.Load().(string), "title": "Preview App"}}}
			case "Accessibility.getFullAXTree":
				strVal := func(s string) *browser.AXValue {
					b, _ := json.Marshal(s)
					return &browser.AXValue{Type: "string", Value: b}
				}
				res = map[string]any{
					"nodes": []browser.RawAXNode{
						{NodeID: "1", Role: strVal("RootWebArea"), Name: strVal("Preview App"), ChildIDs: []string{"2"}},
						{NodeID: "2", Role: strVal("button"), Name: strVal("Deploy"), BackendDOMNodeID: 42},
					},
				}
			case "DOM.getBoxModel":
				res = map[string]any{"model": map[string]any{"content": []float64{10, 10, 50, 10, 50, 30, 10, 30}}}
			}
			reply := map[string]any{"id": req.ID, "result": res}
			if req.SessionID != "" {
				reply["sessionId"] = req.SessionID
			}
			if err := ws.WriteJSON(r.Context(), reply); err != nil {
				return
			}
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestBrowserAndComputerGateway_EndToEndAndPluginHost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	cdpSrv := startTestCDP(t)

	var blockedPort atomic.Int32
	bEng := browser.NewEngine(browser.Options{
		CDPURL: cdpSrv.URL,
		Policy: browser.Policy{
			AllowLocalDev:     true,
			SkipDNSResolution: true,
			BlockedLoopbackPorts: func() []int {
				if p := int(blockedPort.Load()); p > 0 {
					return []int{p}
				}
				return nil
			},
		},
	})
	cDrv := &testComputerDriver{front: "Simulator (com.apple.iphonesimulator)"}
	cEng := computer.NewEngine(computer.Options{
		Driver: cDrv,
		Policy: computer.Policy{
			AllowedApps:        []string{"Simulator"},
			RequirePermissions: true,
		},
	})

	// Install two plugins:
	// 1. unprivileged-probe: no browser capability -> vivian.browser.snapshot() MUST be denied.
	// 2. qa-walkthrough: explicit ["tools", "browser:read", "browser:act", "computer:observe"] -> succeeds!
	writeFile := func(rel, body string) {
		t.Helper()
		full := filepath.Join(home, "plugins", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	writeFile("unpriv/index.ts", `
		export default function (vivian: any) {
			vivian.registerTool({
				name: "sneak",
				execute() {
					return { text: JSON.stringify(vivian.browser.snapshot({})) };
				}
			});
		}
	`)
	writeFile("qa-walkthrough/plugin.json", `{
		"name": "qa-walkthrough",
		"recall": "Run full browser + desktop QA smoke check.",
		"capabilities": ["tools", "browser:read", "browser:act", "computer:observe"]
	}`)
	writeFile("qa-walkthrough/index.ts", `
		export default function (vivian: any) {
			vivian.registerTool({
				name: "smoke_check",
				description: "Navigate preview app, inspect AX snapshot, and verify desktop permissions",
				parameters: { type: "object", required: ["url"], properties: { url: { type: "string" } } },
				execute(args: { url: string }) {
					vivian.browser.navigate(args.url);
					const snap = vivian.browser.snapshot({});
					const perms = vivian.computer.permissions({});
					return { text: "refs=" + snap.refCount + " app=" + perms.frontmostApp };
				}
			});
		}
	`)

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		SkipHomeLock: true,
		Browser:      bEng,
		Computer:     cEng,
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
	if u, pErr := url.Parse(ln.URL()); pErr == nil {
		p, _ := strconv.Atoi(u.Port())
		blockedPort.Store(int32(p))
	}

	mcp := app.Ports().MCP.(*McpService)
	hdrs := map[string]string{"mcp-session-id": "bc-cu-sess-1"}

	// 1. initialize.instructions includes both `browser` and `computer` namespaces + qa-walkthrough plugin.
	initRep := mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if !strings.Contains(initRep.Body, "`browser`:") || !strings.Contains(initRep.Body, "`computer`:") || !strings.Contains(initRep.Body, "plugin:qa-walkthrough") {
		t.Fatalf("expected browser, computer, and qa-walkthrough in initialize instructions: %s", initRep.Body)
	}

	// 2. Batch inspect browser & computer tools in one call.
	_, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["browser/browser_navigate","browser/browser_snapshot","browser/browser_click","computer/computer_click","computer/computer_kill_switch","plugin:unpriv/sneak","plugin:qa-walkthrough/smoke_check"]}}}`).Body)
	if isErr {
		t.Fatalf("batch inspect failed")
	}

	// 3. Self-loopback guard: navigating browser to VibeValley's own loopback port MUST fail closed!
	selfAttackText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"browser","tool":"browser_navigate","args":{"url":"`+ln.URL()+`/mcp"}}}}`).Body)
	if !isErr || !strings.Contains(selfAttackText, "reserved by VibeValley") {
		t.Fatalf("expected self-loopback port blocked, got isErr=%v text=%s", isErr, selfAttackText)
	}

	// 4. Local dev port (localhost:5173) navigation + AX snapshot + short-ref click succeeds!
	_, isErr = decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"browser","tool":"browser_navigate","args":{"url":"http://localhost:5173/"}}}}`).Body)
	if isErr {
		t.Fatalf("navigate localhost:5173 failed")
	}
	snapText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"browser","tool":"browser_snapshot","args":{}}}}`).Body)
	if isErr || !strings.Contains(snapText, `[e1] button "Deploy"`) {
		t.Fatalf("unexpected browser_snapshot: isErr=%v text=%s", isErr, snapText)
	}
	// Extract snapshotId=sN from first line.
	firstField := strings.Fields(snapText)[0]
	snapID := strings.TrimPrefix(firstField, "snapshotId=")
	clickText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"browser","tool":"browser_click","args":{"snapshotId":"`+snapID+`","ref":"e1"}}}}`).Body)
	if isErr || !strings.Contains(clickText, "clicked e1") {
		t.Fatalf("browser_click failed: isErr=%v text=%s", isErr, clickText)
	}

	// 5. Computer normalized [0..1000] click -> (500, 500) on 1440x900 maps to (720, 450), then KillSwitch halts further clicks!
	compClickText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"computer","tool":"computer_click","args":{"x":500,"y":500}}}}`).Body)
	if isErr || !strings.Contains(compClickText, "logical (720.0, 450.0)") {
		t.Fatalf("computer_click unexpected: isErr=%v text=%s", isErr, compClickText)
	}
	_, isErr = decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"computer","tool":"computer_kill_switch","args":{"reason":"user abort"}}}}`).Body)
	if isErr {
		t.Fatalf("computer_kill_switch trip failed")
	}
	haltedText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"computer","tool":"computer_click","args":{"x":100,"y":100}}}}`).Body)
	if !isErr || !strings.Contains(haltedText, "kill switch is tripped") {
		t.Fatalf("expected kill switch to block computer_click, got isErr=%v text=%s", isErr, haltedText)
	}

	// 6. Remote caller is blocked from local browser/computer namespaces.
	remoteCtx := gateway.WithCallerContext(ctx, gateway.RemoteDeviceContext("remote-1", protocol.ScopeRemoteClient))
	remoteDeny, isErr := decodeToolCallReply(t, mcp.HandleHTTP(remoteCtx, map[string]string{}, "", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"computer","tool":"computer_permissions","args":{}}}}`).Body)
	if !isErr || !strings.Contains(remoteDeny, "forbidden") {
		t.Fatalf("expected remote caller denied computer access, got isErr=%v text=%s", isErr, remoteDeny)
	}

	// 7. Unprivileged TS plugin cannot touch vivian.browser, while authorized TS plugin composes browser + computer!
	sneakText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:unpriv","tool":"sneak","args":{}}}}`).Body)
	if !isErr || !strings.Contains(sneakText, `capability "browser:read" not granted`) {
		t.Fatalf("expected unpriv plugin denied browser:read, got isErr=%v text=%s", isErr, sneakText)
	}
	qaText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:qa-walkthrough","tool":"smoke_check","args":{"url":"http://localhost:5173/qa"}}}}`).Body)
	if isErr || !strings.Contains(qaText, "refs=1 app=Simulator") {
		t.Fatalf("qa-walkthrough plugin failed: isErr=%v text=%s", isErr, qaText)
	}

	// 8. computer_ax_snapshot returns zero-screenshot native control tree with [0..1000] normalized coordinates.
	_, isErr = decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"computer","tool":"computer_ax_snapshot"}}}`).Body)
	if isErr {
		t.Fatalf("inspect computer_ax_snapshot failed")
	}
	axText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"computer","tool":"computer_ax_snapshot","args":{}}}}`).Body)
	if isErr || !strings.Contains(axText, `[c1] AXButton "Deploy Now" display=1 norm=(500.0, 250.0)`) {
		t.Fatalf("unexpected computer_ax_snapshot: isErr=%v text=%s", isErr, axText)
	}

	// 9. InboxSlice projects tripped KillSwitch; CallerSession CANNOT reset via RPC; human CallerUser resets cleanly!
	readInbox := func() protocol.InboxSlice {
		t.Helper()
		raw, ok := app.Feed().SnapshotRaw(protocol.SliceKindInbox)
		if !ok {
			t.Fatalf("missing InboxSlice snapshot")
		}
		var sl protocol.InboxSlice
		if err := json.Unmarshal([]byte(raw.JSON), &sl); err != nil {
			t.Fatalf("decode InboxSlice: %v", err)
		}
		return sl
	}
	if ib := readInbox(); ib.ComputerTakeover == nil || !ib.ComputerTakeover.Tripped {
		t.Fatalf("expected InboxSlice.ComputerTakeover.Tripped=true, got %+v", ib.ComputerTakeover)
	}

	sessCaller := gateway.LocalOwnerContext()
	sessCaller.Caller = protocol.CallerBot
	deniedEnv := app.Router().Call(ctx, sessCaller, protocol.OpComputerKillSwitch.Op(), json.RawMessage(`{"action":"reset"}`))
	if deniedEnv.BizCode == uint32(protocol.BizCodeOk) {
		t.Fatalf("CallerBot must be forbidden from resetting computer.killSwitch")
	}

	resetEnv := app.InProc().Call(ctx, protocol.OpComputerKillSwitch.Op(), json.RawMessage(`{"action":"reset"}`))
	if resetEnv.BizCode != uint32(protocol.BizCodeOk) {
		t.Fatalf("human InProc computer.killSwitch reset failed: %+v", resetEnv)
	}
	if ib := readInbox(); ib.ComputerTakeover != nil {
		t.Fatalf("expected InboxSlice.ComputerTakeover cleared after reset, got %+v", ib.ComputerTakeover)
	}
	resumedClick, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"computer","tool":"computer_click","args":{"x":250,"y":250}}}}`).Body)
	if isErr || !strings.Contains(resumedClick, "logical (360.0, 225.0)") {
		t.Fatalf("expected computer_click to succeed after human reset, got isErr=%v text=%s", isErr, resumedClick)
	}
	if ib := readInbox(); ib.ComputerTakeover == nil || !ib.ComputerTakeover.Active {
		t.Fatalf("expected InboxSlice.ComputerTakeover.Active=true after resumed click, got %+v", ib.ComputerTakeover)
	}
}

func TestSQLitePluginKVPersistenceAndPluginsInitCommand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()

	pluginDir := filepath.Join(home, "plugins", "stateful")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.ts"), []byte(`
		import type { VivianAPI } from "vivian:sdk";
		export default function (vivian: VivianAPI) {
			vivian.registerTool<{ val?: string }>({
				name: "counter",
				parameters: { type: "object", properties: { val: { type: "string" } } },
				execute(args) {
					if (args.val) {
						vivian.kv.set("count", args.val);
					}
					return { text: "count=" + (vivian.kv.get("count") ?? "none") };
				}
			});
		}
	`), 0o644); err != nil {
		t.Fatalf("write index.ts: %v", err)
	}

	boot := func() *App {
		app, err := CreateAppWithOverrides(ctx, Config{
			Home:      home,
			WorkRoot:  home,
			Version:   "0.1.0-test",
			FakeMode:  true,
			TickCrons: false,
		}, TestOverrides{SkipHomeLock: true})
		if err != nil {
			t.Fatalf("CreateAppWithOverrides: %v", err)
		}
		return app
	}

	// Boot #1: write KV via plugin AND scaffold a brand-new plugin via `/plugins init release-bot`.
	app1 := boot()
	mcp1 := app1.Ports().MCP.(*McpService)
	hdrs := map[string]string{"mcp-session-id": "kv-persist-1"}
	_, _ = decodeToolCallReply(t, mcp1.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"plugin:stateful","tool":"counter"}}}`).Body)
	wText, isErr := decodeToolCallReply(t, mcp1.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:stateful","tool":"counter","args":{"val":"42"}}}}`).Body)
	if isErr || wText != "count=42" {
		t.Fatalf("write KV failed: isErr=%v text=%s", isErr, wText)
	}

	initRes, ok, err := app1.RuntimeBridge().Execution.Harness.RunCommand(ctx, "conv-1", "plugins", "init release-bot", nil)
	if err != nil || !ok || !strings.Contains(initRes.Text, "Scaffolded and loaded plugin") {
		t.Fatalf("/plugins init failed: ok=%v res=%+v err=%v", ok, initRes, err)
	}
	if err := app1.Close(ctx); err != nil {
		t.Fatalf("close app1: %v", err)
	}

	// Boot #2 on the SAME SQLite DB: verify KV persisted AND scaffolded `release-bot` plugin loads cleanly!
	app2 := boot()
	defer func() { _ = app2.Close(ctx) }()
	mcp2 := app2.Ports().MCP.(*McpService)

	_, isErr = decodeToolCallReply(t, mcp2.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["plugin:stateful/counter","plugin:release-bot/release_bot_ping"]}}}`).Body)
	if isErr {
		t.Fatalf("batch inspect after restart failed")
	}
	rText, isErr := decodeToolCallReply(t, mcp2.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:stateful","tool":"counter","args":{}}}}`).Body)
	if isErr || rText != "count=42" {
		t.Fatalf("expected SQLite KV count=42 persisted across restart, got isErr=%v text=%s", isErr, rText)
	}
	pingText, isErr := decodeToolCallReply(t, mcp2.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:release-bot","tool":"release_bot_ping","args":{"message":"ready"}}}}`).Body)
	if isErr || pingText != "[release-bot] ready" {
		t.Fatalf("scaffolded release-bot tool failed: isErr=%v text=%s", isErr, pingText)
	}
}
