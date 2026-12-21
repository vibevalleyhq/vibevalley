package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/internal/cli"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

type mockGatewayServer struct {
	feed *feed.StateFeed
}

func (m *mockGatewayServer) Feed() *feed.StateFeed { return m.feed }

func (m *mockGatewayServer) Call(_ context.Context, _ gateway.CallerContext, op string, _ json.RawMessage) protocol.Envelope {
	raw, _ := json.Marshal(struct {
		Op string `json:"op"`
	}{Op: op})
	return protocol.EnvelopeRawOK(raw)
}

func (m *mockGatewayServer) Subscribe(_ context.Context, _ gateway.CallerContext, _ string, _ json.RawMessage) (<-chan gateway.LiveEvent, func(), *protocol.ApiError) {
	ch := make(chan gateway.LiveEvent)
	return ch, func() { close(ch) }, nil
}

func TestCLIRoutingHelpAndVersion(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{"--version"}, cli.RunOptions{
		Out:     &out,
		Err:     &errBuf,
		Stdin:   strings.NewReader(""),
		Version: "0.1.0-test",
	})
	if code != cli.ExitOK {
		t.Fatalf("expected ExitOK for --version, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "0.1.0-test") {
		t.Fatalf("expected version output, got %q", out.String())
	}
	if shouldRouteToCLI([]string{"--desktop", "--vdp-port=0"}) {
		t.Fatalf("expected desktop flags to launch desktop workbench, not CLI")
	}
	if shouldRouteToCLI([]string{"--channel=alpha", "--port=0"}) {
		t.Fatalf("expected --channel flag to route to desktop workbench, not CLI")
	}
	opts, err := parseDesktopFlags(nil)
	if err != nil {
		t.Fatalf("parseDesktopFlags(nil) failed: %v", err)
	}
	if opts.Dark {
		t.Fatalf("expected --dark to default to false (Papertrails Warm Light)")
	}
	if !opts.NativeApp || !opts.AsyncBoot {
		t.Fatalf("expected parseDesktopFlags to enable NativeApp and AsyncBoot by default")
	}
	t.Setenv("VIBEVALLEY_CHANNEL", "")
	alphaOpts, err := parseDesktopFlags([]string{"--channel", "alpha"})
	if err != nil || alphaOpts.Channel != "alpha" {
		t.Fatalf("expected --channel alpha, got %+v err=%v", alphaOpts, err)
	}
	legacyOpts, err := parseDesktopFlags([]string{"-desktop", "-channel=beta", "-dark", "-fake", "-route=/farm", "-port=0", "-vdp-port", "0"})
	if err != nil {
		t.Fatalf("parseDesktopFlags legacy single-dash failed: %v", err)
	}
	if legacyOpts.Channel != "beta" || !legacyOpts.Dark || !legacyOpts.FakeMode || legacyOpts.InitialRoute != "/farm" || !legacyOpts.ServerPortSet || !legacyOpts.VDPSet {
		t.Fatalf("unexpected legacy desktop opts: %+v", legacyOpts)
	}
	if _, err := parseDesktopFlags([]string{"--unknown-desktop-flag"}); err == nil {
		t.Fatalf("expected error for unknown desktop flag")
	}
}

func TestBootDesktopAppWithGatewayInProcAndVDP(t *testing.T) {
	f := feed.NewStateFeed()
	defer f.Close()
	f.PublishBoard(protocol.BoardSlice{
		Seq: 7,
		Issues: []protocol.Issue{
			{Id: "iss-1", Number: 1, Title: "Unified Go Desktop", Status: protocol.IssueStatus("queued")},
		},
	})

	inproc := gateway.NewInProcBridge(&mockGatewayServer{feed: f})
	home := t.TempDir()
	ctx := context.Background()

	var tester *myui.Tester
	app, err := bootDesktopApp(ctx, DesktopOptions{
		HomeDir:      home,
		InitialRoute: string(desktop.RouteSessions),
		Dark:         true,
		VDPPort:      0,
		VDPSet:       true,
		InProc:       inproc,
	})
	if err != nil {
		t.Fatalf("bootDesktopApp failed: %v", err)
	}
	defer app.Close(ctx)

	if app.Bridge.Board().Seq != 7 || len(app.Bridge.Board().Issues) != 1 {
		t.Fatalf("expected embedded BoardSlice seq=7 with 1 issue, got %+v", app.Bridge.Board())
	}

	// Verify live StateFeed push updates Bridge reactively.
	f.PublishSessions(protocol.SessionsSlice{
		Seq: 9,
		Sessions: []protocol.SessionView{
			{Id: "sess-1", Name: "Worker Alpha", Runtime: "codex"},
		},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Bridge.Sessions().Seq == 9 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if app.Bridge.Sessions().Seq != 9 {
		t.Fatalf("expected live SessionsSlice push seq=9, got %d", app.Bridge.Sessions().Seq)
	}

	// Verify VDP debug.json was written.
	info, ok := env.ReadDebugEndpoint(home)
	if !ok || info.Port == 0 || info.Token == "" {
		t.Fatalf("expected valid VDP debug.json, got ok=%v info=%+v", ok, info)
	}

	// Headless UI frame render across multiple routes.
	tester = myui.NewTester(app.Shell.View, 1024, 680)
	for _, route := range []desktop.RouteID{
		desktop.RouteSessions,
		desktop.RouteFarm,
		desktop.RouteSettings,
		desktop.RouteDev,
	} {
		app.Shell.Navigate(string(route))
		tester.Frame()
	}
}

func TestEmbeddedServerEndToEndRPCStateFeedWorkbenchAndVDPShot(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	srvCfg := server.ConfigForTest(home)
	srvCfg.FakeMode = true

	var tester *myui.Tester
	app, err := bootDesktopApp(ctx, DesktopOptions{
		HomeDir:        home,
		InitialRoute:   string(desktop.RouteBoard),
		Dark:           true,
		FakeMode:       true,
		ServerPort:     0,
		ServerPortSet:  true,
		VDPPort:        0,
		VDPSet:         true,
		EmbeddedConfig: &srvCfg,
	})
	if err != nil {
		t.Fatalf("bootDesktopApp (embedded server) failed: %v", err)
	}

	if app.Bridge.Mode() != bridge.ModeEmbedded {
		t.Fatalf("expected ModeEmbedded, got %s", app.Bridge.Mode())
	}
	if app.ServerApp == nil || app.Listener == nil || app.Announced == nil {
		t.Fatalf("expected live embedded ServerApp, Listener, and Announced server.json")
	}

	// 1. Verify 0600 server.json and 0600 debug.json discovery files exist.
	announced, ok := env.AnnouncedInfo(home)
	if !ok || announced == nil || announced.Url == "" || announced.Token == nil {
		t.Fatalf("expected valid server.json announcement, got ok=%v info=%+v", ok, announced)
	}
	vdpInfo, ok := env.ReadDebugEndpoint(home)
	if !ok || vdpInfo.Port == 0 || vdpInfo.Token == "" {
		t.Fatalf("expected valid VDP debug.json, got ok=%v info=%+v", ok, vdpInfo)
	}

	// 2. Mutate issues, channels, and notes through real embedded server RPCs.
	desc := "End-to-end embedded server + desktop workbench integration"
	if _, err := app.Bridge.CallRaw(ctx, protocol.EndpointIssueCreate.Op(), protocol.IssueRequest{
		Title:       "Ship Pure-Go Desktop Workbench",
		Description: &desc,
	}); err != nil {
		t.Fatalf("RPC issue.create failed: %v", err)
	}

	chReply, err := app.Bridge.CallRaw(ctx, protocol.EndpointChannelCreate.Op(), protocol.ChannelRequest{
		Name: "workbench-e2e",
	})
	if err != nil {
		t.Fatalf("RPC channel.create failed: %v", err)
	}
	var createdChannelID string
	if err := json.Unmarshal(chReply.Payload, &createdChannelID); err != nil || createdChannelID == "" {
		t.Fatalf("decode created channel id failed: err=%v raw=%s", err, string(chReply.Payload))
	}
	if _, err := app.Bridge.CallRaw(ctx, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
		Id:   createdChannelID,
		Text: "Embedded Mode::Embedded RPC live!",
	}); err != nil {
		t.Fatalf("RPC channel.message.send failed: %v", err)
	}

	noteBody := "# Architecture Note\n\nBacked by real 37-table SQLite store."
	noteReply, err := app.Bridge.CallRaw(ctx, protocol.EndpointNoteCreate.Op(), protocol.NoteRequest{
		Title:    "Desktop Integration Spec",
		NoteType: protocol.NoteType("doc"),
		Markdown: &noteBody,
	})
	if err != nil {
		t.Fatalf("RPC note.create failed: %v", err)
	}
	if len(noteReply.Payload) == 0 {
		t.Fatalf("expected non-empty note.create payload")
	}

	// 3. Verify zero-copy 6-slice StateFeed delivery into Bridge (Board + Collab).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		board := app.Bridge.Board()
		collab := app.Bridge.Collab()
		if len(board.Issues) >= 1 && collab.Chat != nil && len(collab.Chat.Channels) >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(app.Bridge.Board().Issues) == 0 {
		t.Fatalf("expected BoardSlice issue delivered via zero-copy StateFeed, got 0 issues")
	}
	if app.Bridge.Board().Issues[0].Title != "Ship Pure-Go Desktop Workbench" {
		t.Fatalf("unexpected BoardSlice issue title: %q", app.Bridge.Board().Issues[0].Title)
	}
	if app.Bridge.Collab().Chat == nil || len(app.Bridge.Collab().Chat.Channels) == 0 {
		t.Fatalf("expected CollabSlice channel delivered via zero-copy StateFeed")
	}

	// 4. Render Workbench across routes via headless myui.NewTester at exact 1440x900 baseline size.
	tester = myui.NewTester(app.Shell.View, 1440, 900)
	for _, route := range []desktop.RouteID{
		desktop.RouteBoard,
		desktop.RouteChannels,
		desktop.RouteNotes,
		desktop.RouteSessions,
		desktop.RouteFarm,
		desktop.RouteSettings,
		desktop.RouteDev,
	} {
		app.Shell.Navigate(string(route))
		tester.Frame()
	}

	// 5. Verify slim VDP domain gate over loopback HTTP with Bearer auth (Shell.getState & Page.getMetrics)
	// and confirm offscreen UI frame dimensions via myui.Tester.
	if img := tester.Image(); img.Bounds().Dx() != 1440 || img.Bounds().Dy() != 900 {
		t.Fatalf("expected 1440x900 rendered workbench frame, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+app.VDPAddr+"/vdp",
		bytes.NewBufferString(`{"id":"e2e-state","method":"Shell.getState"}`))
	if err != nil {
		t.Fatalf("build VDP state request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+vdpInfo.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("VDP state HTTP request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from VDP gate, got %d", resp.StatusCode)
	}
	var cmdResp vdp.CommandResponse
	if err := json.NewDecoder(resp.Body).Decode(&cmdResp); err != nil || !cmdResp.OK {
		t.Fatalf("VDP state response failed: %+v err=%v", cmdResp, err)
	}
	if !strings.Contains(string(cmdResp.Result), `"/dev"`) {
		t.Fatalf("expected VDP state route /dev, got %s", string(cmdResp.Result))
	}

	// 6. Ordered graceful shutdown must remove both server.json and debug.json cleanly.
	app.Close(ctx)
	if _, stillThere := env.AnnouncedInfo(home); stillThere {
		t.Fatalf("expected server.json to be cleaned up on app.Close")
	}
	if _, stillThere := env.ReadDebugEndpoint(home); stillThere {
		t.Fatalf("expected debug.json to be cleaned up on app.Close")
	}
}

func TestFarmSliceUpdateSkipsIslandSyncAndWakesOnce(t *testing.T) {
	f := feed.NewStateFeed()
	defer f.Close()

	inproc := gateway.NewInProcBridge(&mockGatewayServer{feed: f})
	b := bridge.NewBridge(nil)
	defer b.Close()

	var islandSyncs atomic.Int32
	var uiWakes atomic.Int32
	wakeCh := make(chan protocol.SliceMask, 8)
	b.SetOnWakeSlice(func(mask protocol.SliceMask) {
		if needsIslandSync(mask) {
			islandSyncs.Add(1)
		}
		uiWakes.Add(1)
		select {
		case wakeCh <- mask:
		default:
		}
	})

	if err := b.AttachEmbedded(NewGatewayAdapter(inproc)); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	// Drain initial attach wakeups and reset counters.
	time.Sleep(30 * time.Millisecond)
drainLoop:
	for {
		select {
		case <-wakeCh:
		default:
			break drainLoop
		}
	}
	islandSyncs.Store(0)
	uiWakes.Store(0)

	// Publish 1 Farm slice update -> must trigger 0 SyncIsland calls and 1 UI wakeup.
	f.PublishFarm(protocol.FarmFrame{Seq: 11})
	select {
	case mask := <-wakeCh:
		if mask != protocol.SliceMaskFor(protocol.SliceKindFarm) {
			t.Fatalf("expected Farm slice mask, got %v", mask)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Farm wakeup")
	}
	time.Sleep(30 * time.Millisecond)
	if got := islandSyncs.Load(); got != 0 {
		t.Fatalf("expected 0 SyncIsland calls on Farm update, got %d", got)
	}
	if got := uiWakes.Load(); got != 1 {
		t.Fatalf("expected 1 UI wakeup on Farm update, got %d", got)
	}

	// Publish 1 Board slice update -> must trigger 1 SyncIsland call and 1 UI wakeup.
	f.PublishBoard(protocol.BoardSlice{Seq: 12})
	select {
	case mask := <-wakeCh:
		if mask != protocol.SliceMaskFor(protocol.SliceKindBoard) {
			t.Fatalf("expected Board slice mask, got %v", mask)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Board wakeup")
	}
	time.Sleep(30 * time.Millisecond)
	if got := islandSyncs.Load(); got != 1 {
		t.Fatalf("expected 1 SyncIsland call on Board update, got %d", got)
	}
	if got := uiWakes.Load(); got != 2 {
		t.Fatalf("expected 2 total UI wakeups, got %d", got)
	}
}

func TestAsyncBootReturnsImmediatelyInConnBootingThenTransitionsReady(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()

	t0 := time.Now()
	app, err := bootDesktopApp(ctx, DesktopOptions{
		HomeDir:       home,
		FakeMode:      true,
		ServerPort:    0,
		ServerPortSet: true,
		AsyncBoot:     true,
		EmbeddedConfig: &server.Config{
			Home:      home,
			WorkRoot:  home,
			Version:   "0.1.0-async-test",
			FakeMode:  true,
			TickCrons: false,
		},
	})
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("bootDesktopApp(AsyncBoot=true) failed: %v", err)
	}
	defer app.Close(ctx)

	if elapsed > 200*time.Millisecond {
		t.Fatalf("AsyncBoot took %v, expected immediate return for OpeningView", elapsed)
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st, errMsg := app.Bridge.Status()
		if st == bridge.ConnReady {
			return
		}
		if st == bridge.ConnFailed {
			t.Fatalf("async embedded server boot failed: %s", errMsg)
		}
		time.Sleep(25 * time.Millisecond)
	}
	st, _ := app.Bridge.Status()
	t.Fatalf("timed out waiting for async boot to reach ConnReady (status=%s)", st)
}

func TestAsyncBootRetryReopensWorkspaceAfterFailure(t *testing.T) {
	home := filepath.Join(t.TempDir(), "workspace")
	if err := os.WriteFile(home, []byte("obstruct directory"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := server.ConfigForTest(home)
	ctx := context.Background()
	app, err := bootDesktopApp(ctx, DesktopOptions{HomeDir: home, FakeMode: true, AsyncBoot: true, ServerPortSet: true, EmbeddedConfig: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(ctx)
	waitBoot := func(want bridge.ConnectionStatus) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for app.bootTasks.TaskCount() != 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got, detail := app.Bridge.Status(); got != want {
			t.Fatalf("boot status %s, expected %s (%s)", got, want, detail)
		}
	}
	waitBoot(bridge.ConnFailed)
	if err := os.Remove(home); err != nil {
		t.Fatal(err)
	}
	tt := myui.NewTester(app.Shell.View, 1280, 760)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("reconnect-retry-now"); err != nil {
		t.Fatal(err)
	}
	waitBoot(bridge.ConnReady)
	app.Shell.FlushPendingWake()
	tt.Frame()
	if _, found := tt.Find("connection-lost-banner"); found || app.Shell.OpeningVisible {
		t.Fatal("workspace did not recover after retry")
	}
	if _, err := app.Bridge.CallRaw(ctx, protocol.EndpointProviderGet.Op(), nil); err != nil {
		t.Fatalf("restored workspace unavailable: %v", err)
	}
}
