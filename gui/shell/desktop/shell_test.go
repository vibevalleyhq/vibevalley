package shell_test

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/locales"
)

func TestShellOpeningToWorkbenchNavigationAndShortcuts(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := shell.NewShell(b, platform.NewHost(), true)

	tester := myui.NewTester(sh.View, 1024, 680)
	tester.Frame()
	if !sh.OpeningVisible {
		t.Fatalf("expected OpeningVisible=true while booting")
	}

	b.SetStatus(bridge.ConnReady, "")
	sh.Bump()
	tester.Frame()
	if sh.OpeningVisible {
		t.Fatalf("expected OpeningVisible=false once bridge is ready")
	}

	if err := tester.Click("Notes"); err != nil {
		t.Fatalf("click Notes rail button: %v", err)
	}
	if sh.Route != shell.RouteNotes {
		t.Fatalf("expected RouteNotes, got %s", sh.Route)
	}

	sh.ToggleCommandPalette()
	tester.Frame()
	if !sh.PaletteState.Open.Get() || sh.Env.Layers.Len() != 1 {
		t.Fatalf("expected command palette open in LayerStack")
	}
	if !sh.Env.Layers.HandleEscape() || sh.PaletteState.Open.Get() {
		t.Fatalf("expected Escape to dismiss command palette")
	}
}

func TestShellOpeningExitsWhenBridgeReadyBeforeMainWindow(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := shell.NewShell(b, platform.NewHost(), false)
	b.SetOnWakeSlice(func(mask protocol.SliceMask) {
		sh.WakeSliceFromBackground(mask)
	})

	// Simulate AsyncBoot finishing before Host.OpenMainWindow creates MainWindow.
	b.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Board:    protocol.BoardSlice{Seq: 7},
		Sessions: protocol.SessionsSlice{Seq: 9},
	})
	b.SetStatus(bridge.ConnReady, "")

	// Mounting Shell.View() must replay latched wakeups and exit OpeningView on the first frame.
	tester := myui.NewTester(sh.View, 1024, 680)
	tester.Frame()
	if sh.OpeningVisible {
		t.Fatalf("expected OpeningVisible=false when Bridge reached ConnReady before MainWindow")
	}
	if _, ok := tester.Find("opening-view"); ok {
		t.Fatalf("expected opening-view not rendered once Bridge is ready")
	}
	if got := sh.BoardSeq.Peek(); got < 7 {
		t.Fatalf("expected BoardSeq synced to >= 7, got %d", got)
	}
	if got := sh.SessionsSeq.Peek(); got < 9 {
		t.Fatalf("expected SessionsSeq synced to >= 9, got %d", got)
	}
}

func TestShellFineGrainedSliceSignalsDoNotRebuildUnrelatedViews(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewDefaultShell(b, platform.NewHost())
	sh.ReactiveMainView = true
	sh.Navigate(string(shell.RouteProjects))

	var projectsRenders atomic.Int32
	sh.RenderMainView = func(s *shell.Shell) {
		myui.Dynamic(func() {
			_ = s.SessionsSeq.Get()
			projectsRenders.Add(1)
		})
	}

	tester := myui.NewTester(sh.View, 1024, 680)
	tester.Frame()
	if got := projectsRenders.Load(); got != 1 {
		t.Fatalf("expected 1 initial projects render, got %d", got)
	}

	chromeBefore := sh.ChromeRev.Get()
	revBefore := sh.Rev.Get()
	sessBefore := sh.SessionsSeq.Get()
	farmBefore := sh.FarmSeq.Get()

	// Advance only Farm slice: FarmSeq increments; ChromeRev, Rev, SessionsSeq, and /projects view stay untouched.
	b.ApplyBundle(protocol.SliceMaskFor(protocol.SliceKindFarm), protocol.SliceBundle{
		Farm: protocol.FarmFrame{Seq: 42},
	})
	sh.BumpSlice(protocol.SliceMaskFor(protocol.SliceKindFarm))
	tester.Frame()

	if sh.FarmSeq.Get() != 42 || sh.FarmSeq.Get() == farmBefore {
		t.Fatalf("expected FarmSeq=42, got %d", sh.FarmSeq.Get())
	}
	if sh.ChromeRev.Get() != chromeBefore {
		t.Fatalf("expected ChromeRev unchanged on Farm slice update: got %d want %d", sh.ChromeRev.Get(), chromeBefore)
	}
	if sh.Rev.Get() != revBefore {
		t.Fatalf("expected Rev unchanged on Farm slice update: got %d want %d", sh.Rev.Get(), revBefore)
	}
	if sh.SessionsSeq.Get() != sessBefore {
		t.Fatalf("expected SessionsSeq unchanged on Farm slice update: got %d want %d", sh.SessionsSeq.Get(), sessBefore)
	}
	if got := projectsRenders.Load(); got != 1 {
		t.Fatalf("expected 0 /projects rebuilds on Farm slice update, got %d total renders", got)
	}

	// Advancing Sessions slice MUST rebuild /projects once.
	b.ApplyBundle(protocol.SliceMaskFor(protocol.SliceKindSessions), protocol.SliceBundle{
		Sessions: protocol.SessionsSlice{Seq: 9},
	})
	sh.BumpSlice(protocol.SliceMaskFor(protocol.SliceKindSessions))
	tester.Frame()
	if got := projectsRenders.Load(); got != 2 {
		t.Fatalf("expected /projects to rebuild once on Sessions slice update, got %d", got)
	}
}

func TestPapertrailsDefaultLightShellAndRailNavigation(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewDefaultShell(b, platform.NewHost())
	if sh.Env.Palette.Dark {
		t.Fatalf("expected NewDefaultShell to start in Papertrails Warm Light (Dark=false)")
	}
	if sh.LocaleCode() != "zh" {
		t.Fatalf("expected default locale zh, got %q", sh.LocaleCode())
	}
	if got := locales.WebBasePlaceIssuesLabel(); got != "工单" {
		t.Fatalf("expected zh i18n label 工单, got %q", got)
	}
	if png := shell.ResolveEmbeddedAvatarPNG("owner", "owner"); len(png) == 0 {
		t.Fatalf("expected embedded owner Papertrails avatar PNG bytes")
	}
	if png := shell.ResolveEmbeddedAvatarPNG("沈括", "backend"); len(png) == 0 {
		t.Fatalf("expected embedded backend Papertrails avatar PNG bytes")
	}

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	for _, tc := range []struct {
		click     string
		wantRoute shell.RouteID
		wantSub   string
	}{
		{click: "Channels", wantRoute: shell.RouteChannels},
		{click: "Board", wantRoute: shell.RouteBoard},
		{click: "Projects", wantRoute: shell.RouteProjects},
		{click: "Video", wantRoute: shell.RouteVideo},
		{click: "Notes", wantRoute: shell.RouteNotes},
		{click: "Farm", wantRoute: shell.RouteFarm},
		{click: "Runtimes", wantRoute: shell.RouteRuntimes},
		{click: "Teammates", wantRoute: shell.RouteAgents},
		{click: "Story", wantRoute: shell.RouteStory},
		{click: "Settings", wantRoute: shell.RouteSettings},
		{click: "Dashboard", wantRoute: shell.RouteDashboard},
	} {
		if err := tester.Click(tc.click); err != nil {
			t.Fatalf("click %q rail button: %v", tc.click, err)
		}
		if sh.Route != tc.wantRoute || sh.SubRoute != tc.wantSub {
			t.Fatalf("after clicking %q: got route=%s sub=%q, want route=%s sub=%q",
				tc.click, sh.Route, sh.SubRoute, tc.wantRoute, tc.wantSub)
		}
	}

	// Verify legacy route aliases (/inbox, /sessions, /media, /devtools) stay valid.
	for _, alias := range []struct {
		path      string
		wantRoute shell.RouteID
	}{
		{"/inbox", shell.RouteInbox},
		{"/sessions", shell.RouteSessions},
		{"/media", shell.RouteMedia},
		{"/devtools", shell.RouteDevTools},
	} {
		sh.Navigate(alias.path)
		if sh.Route != alias.wantRoute {
			t.Fatalf("Navigate(%q): got route=%s, want %s", alias.path, sh.Route, alias.wantRoute)
		}
	}

	// Verify locale switching and MyGo pseudo-locale support work cleanly.
	sh.SetLocale(protocol.LocaleEn)
	if sh.LocaleCode() != "en" || locales.WebBasePlaceIssuesLabel() != "Issues" {
		t.Fatalf("expected en locale Issues, got %q", locales.WebBasePlaceIssuesLabel())
	}
	tester.Frame()
	tester.SetLocale("en-XA")
	if got := locales.WebBasePlaceIssuesLabel(); !strings.HasPrefix(got, "[") || !strings.HasSuffix(got, "]") {
		t.Fatalf("expected en-XA pseudo-localized label in brackets, got %q", got)
	}
	tester.SetLocale("")
	sh.SetLocale(protocol.LocaleZh)
	if got := locales.WebBasePlaceIssuesLabel(); got != "工单" {
		t.Fatalf("expected restored zh label 工单, got %q", got)
	}

	// Verify light/dark theme toggle.
	sh.ToggleTheme()
	if !sh.Env.Palette.Dark {
		t.Fatalf("expected dark mode after ToggleTheme")
	}
	tester.Frame()
	sh.ToggleTheme()
	if sh.Env.Palette.Dark {
		t.Fatalf("expected light mode after second ToggleTheme")
	}

	if dir := os.Getenv("VV_SHELL_PREVIEW_DIR"); dir != "" {
		sh.SetLocale(protocol.LocaleZh)
		sh.Navigate(string(shell.RouteBoard))
		query := myui.NewSignal("")
		sh.RenderMainView = func(s *shell.Shell) {
			p := s.Env.Palette
			design.Toolbar(p, func() {
				design.SearchField(query, "搜索工单", p)
				design.ActionButtonWithIcon("filter", "筛选", design.ButtonSecondary, p)
			}, func() {
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "kanban", Label: "看板"},
					{ID: "list", Label: "列表"},
					{ID: "gantt", Label: "甘特图"},
					{ID: "cal", Label: "日历"},
				}, "kanban", nil, p)
				design.ActionButtonWithIcon("settings", "显示", design.ButtonSecondary, p)
				design.IconButton("refresh", "刷新", false, p)
				design.ActionButtonWithIcon("add", "新工单", design.ButtonPrimary, p)
			})
			myui.Row().Style(style.Grow(1), style.Align(style.Start), style.Padding(12), style.Gap(12)).Children(func() {
				design.ColumnWell(p, func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						design.Icon("clock", 14, p.Water)
						myui.Text("进行中").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
						design.CountPill("6", false, p)
					})
					design.Card(p, func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text("#4 · core-gateway").Style(style.FontSize(11), style.TextColor(p.Faint))
							design.PriorityBars("high", p)
						})
						myui.Text("网关 OAuth2 PKCE 令牌轮换与多租户限流改造").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.Tag("执行中", design.TagToneInfo, p)
							design.ProgressRing(1, 3, p)
							myui.Text("12-11").Style(style.FontSize(11), style.TextColor(p.Faint))
						})
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Row().Style(style.Gap(4)).Children(func() {
								design.Tag("Backend", design.TagToneNeutral, p)
								design.Tag("Gateway", design.TagToneNeutral, p)
								design.Tag("Security", design.TagToneNeutral, p)
							})
							myui.Row().Style(style.Gap(4)).Children(func() {
								design.AgentAvatar("沈括", "backend", 18, p)
								design.AgentAvatar("林徽", "frontend", 18, p)
							})
						})
					})
					design.Card(p, func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text("#7 · core-gateway").Style(style.FontSize(11), style.TextColor(p.Faint))
							design.PriorityBars("urgent", p)
						})
						myui.Text("排查晚高峰 Webhook 投递队列偶发积压与死信重放死锁").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Row().Style(style.Gap(4)).Children(func() {
								design.TagWithIcon("lock", "被 #5 阻塞", design.TagToneWait, p)
								design.Tag("Outbox", design.TagToneNeutral, p)
							})
							design.AgentAvatar("周密", "tester", 18, p)
						})
					})
				}).Style(style.Width(320))
				design.ColumnWell(p, func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						myui.Text("待办").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
						design.CountPill("0", false, p)
					})
					design.EmptyCard("待办还是空的", "选好仓库和角色就能派发，或由外部 Agent 认领推进。", "新工单", "C", nil, p)
				}).Style(style.Width(300))
			})
		}
		b.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{
			Collab: protocol.CollabSlice{
				ChannelSummary: protocol.ChannelSummary{UnreadTotal: 2},
			},
		})
		_ = os.MkdirAll(dir, 0o755)
		for _, mode := range []struct {
			name string
			dark bool
		}{{"light", false}, {"dark", true}} {
			sh.Env.SetDark(mode.dark)
			sh.Bump()
			tester.Frame()
			f, err := os.Create(filepath.Join(dir, "shell-"+mode.name+".png"))
			if err == nil {
				_ = png.Encode(f, tester.Image())
				_ = f.Close()
			}
		}
	}
}

func TestDispatchHostOpCoversAll55Ops(t *testing.T) {
	sh := shell.NewShell(bridge.NewBridge(nil), platform.NewHost(), false)
	ctx := context.Background()

	res, err := sh.DispatchHostOp(ctx, hostproto.HostOp{
		Op:     hostproto.HostOpSha256,
		Sha256: &hostproto.HostSha256Payload{Text: "hello"},
	})
	if err != nil || !res.OK {
		t.Fatalf("host.sha256 failed: %+v err=%v", res, err)
	}

	callID := "call-1"
	res, err = sh.DispatchHostOp(ctx, hostproto.HostOp{
		Op:        hostproto.HostOpVoiceStart,
		IdPayload: &hostproto.HostIdPayload{ID: &callID},
	})
	if err != nil || !res.OK || !sh.Voice.Snapshot().Active {
		t.Fatalf("host.voiceStart failed: %+v err=%v", res, err)
	}

	skipDialog := map[hostproto.HostOpName]bool{
		hostproto.HostOpPickFile:      true,
		hostproto.HostOpPickFolder:    true,
		hostproto.HostOpSaveFile:      true,
		hostproto.HostOpReadFile:      true,
		hostproto.HostOpAppletInstall: true,
		hostproto.HostOpAppletOpen:    true,
	}
	for _, ep := range protocol.HostEndpoints {
		name := hostproto.HostOpName(ep.Op)
		if skipDialog[name] {
			continue
		}
		_, err := sh.DispatchHostOp(ctx, hostproto.HostOp{Op: name})
		if err != nil {
			t.Fatalf("DispatchHostOp(%s) returned error: %v", name, err)
		}
	}
}

func TestShellUpdaterCheckInstallAndHostOp(t *testing.T) {
	tmp := t.TempDir()
	bundleDir := filepath.Join(tmp, "apps", "VibeValley-Alpha.app")
	_ = os.MkdirAll(filepath.Join(bundleDir, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(bundleDir, "Contents", "Info.plist"), []byte(
		`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.1</string></dict></plist>`,
	), 0o644)

	feedDir := filepath.Join(tmp, "feed")
	_ = os.MkdirAll(feedDir, 0o755)
	zipName := "VibeValley-0.0.1-alpha.2.zip"
	zipPath := filepath.Join(feedDir, zipName)
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("VibeValley-Alpha.app/Contents/Info.plist")
	_, _ = w.Write([]byte(`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.2</string></dict></plist>`))
	_ = zw.Close()
	_ = zf.Close()

	rawZip, _ := os.ReadFile(zipPath)
	sum := sha512.Sum512(rawZip)
	manifestPath := filepath.Join(feedDir, "release.json")
	rawManifest, _ := json.Marshal(updater.ReleaseManifest{
		Version: "0.0.1-alpha.2",
		Notes:   []string{"alpha 2"},
		Builds: []updater.ReleaseBuild{{
			Arch:   updater.CurrentUpdateArch(),
			File:   zipName,
			Size:   int64(len(rawZip)),
			SHA512: hex.EncodeToString(sum[:]),
		}},
	})
	_ = os.WriteFile(manifestPath, rawManifest, 0o644)

	feedURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(manifestPath)}).String()
	upd := updater.NewUpdater(updater.UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		BundlePath:     bundleDir,
		FeedURL:        feedURL,
		StageDir:       filepath.Join(tmp, "updates"),
		SkipCodesign:   true,
	})

	sh := shell.NewShell(bridge.NewBridge(nil), platform.NewHost(), false)
	defer sh.Close()
	sh.SetUpdater(upd)

	var quitCalled atomic.Bool
	sh.OnQuit = func() { quitCalled.Store(true) }

	ctx := context.Background()
	res, err := sh.DispatchHostOp(ctx, hostproto.HostOp{Op: hostproto.HostOpUpdateCheck})
	if err != nil || !res.OK {
		t.Fatalf("host.updateCheck failed: %+v err=%v", res, err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sh.UpdateSnapshot().Phase == updater.UpdateReady {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := sh.UpdateSnapshot(); got.Phase != updater.UpdateReady || got.NextVersion != "0.0.1-alpha.2" {
		t.Fatalf("expected UpdateReady 0.0.1-alpha.2, got %+v", got)
	}

	stateRes, err := sh.DispatchHostOp(ctx, hostproto.HostOp{Op: hostproto.HostOpUpdateState})
	if err != nil || !stateRes.OK {
		t.Fatalf("host.updateState failed: %+v err=%v", stateRes, err)
	}
	var wire hostproto.UpdateState
	if err := json.Unmarshal(stateRes.Payload, &wire); err != nil {
		t.Fatalf("unmarshal hostproto.UpdateState: %v", err)
	}
	if wire.Tag != hostproto.UpdateStateTagReady || wire.Ready == nil || wire.Ready.Next != "0.0.1-alpha.2" {
		t.Fatalf("unexpected wire state: %+v", wire)
	}

	waiter := exec.Command("/bin/sleep", "0.2")
	if err := waiter.Start(); err != nil {
		t.Fatal(err)
	}
	upd.WaitPID = waiter.Process.Pid
	installRes, err := sh.DispatchHostOp(ctx, hostproto.HostOp{Op: hostproto.HostOpUpdateInstall})
	if err != nil || !installRes.OK {
		_ = waiter.Process.Kill()
		t.Fatalf("host.updateInstall failed: %+v err=%v", installRes, err)
	}
	_ = waiter.Wait()
	if !quitCalled.Load() {
		t.Fatalf("expected host.updateInstall to invoke OnQuit for relaunch")
	}
}

func TestShellRailUpdateReadyOneClickInstall(t *testing.T) {
	tmp := t.TempDir()
	bundleDir := filepath.Join(tmp, "apps", "VibeValley-Alpha.app")
	_ = os.MkdirAll(filepath.Join(bundleDir, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(bundleDir, "Contents", "Info.plist"), []byte(
		`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.1</string></dict></plist>`,
	), 0o644)

	feedDir := filepath.Join(tmp, "feed")
	_ = os.MkdirAll(feedDir, 0o755)
	zipName := "VibeValley-0.0.1-alpha.2.zip"
	zipPath := filepath.Join(feedDir, zipName)
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("VibeValley-Alpha.app/Contents/Info.plist")
	_, _ = w.Write([]byte(`<plist><dict><key>CFBundleIdentifier</key><string>dev.vibevalley.app.alpha</string><key>VibeValleyVersion</key><string>0.0.1-alpha.2</string></dict></plist>`))
	_ = zw.Close()
	_ = zf.Close()

	rawZip, _ := os.ReadFile(zipPath)
	sum := sha512.Sum512(rawZip)
	manifestPath := filepath.Join(feedDir, "release.json")
	rawManifest, _ := json.Marshal(updater.ReleaseManifest{
		Version: "0.0.1-alpha.2",
		Notes:   []string{"alpha 2"},
		Builds: []updater.ReleaseBuild{{
			Arch:   updater.CurrentUpdateArch(),
			File:   zipName,
			Size:   int64(len(rawZip)),
			SHA512: hex.EncodeToString(sum[:]),
		}},
	})
	_ = os.WriteFile(manifestPath, rawManifest, 0o644)

	feedURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(manifestPath)}).String()
	upd := updater.NewUpdater(updater.UpdaterConfig{
		CurrentVersion: "0.0.1-alpha.1",
		BundlePath:     bundleDir,
		FeedURL:        feedURL,
		StageDir:       filepath.Join(tmp, "updates"),
		SkipCodesign:   true,
	})

	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	defer sh.Close()
	sh.OpeningVisible = false
	sh.SetUpdater(upd)

	var quitCalled atomic.Bool
	sh.OnQuit = func() { quitCalled.Store(true) }

	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("rail-update-ready"); ok {
		t.Fatalf("did not expect rail-update-ready while updater is idle")
	}

	sh.CheckForUpdates()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sh.UpdateSnapshot().Phase == updater.UpdateReady {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	sh.BumpChrome()
	tester.Frame()

	if _, ok := tester.Find("rail-update-ready"); !ok {
		t.Fatalf("expected rail-update-ready button in bottom-left rail once UpdateReady")
	}

	waiter := exec.Command("/bin/sleep", "0.2")
	if err := waiter.Start(); err != nil {
		t.Fatal(err)
	}
	upd.WaitPID = waiter.Process.Pid
	if err := tester.Click("rail-update-ready"); err != nil {
		_ = waiter.Process.Kill()
		t.Fatalf("click rail-update-ready: %v", err)
	}
	_ = waiter.Wait()
	if !quitCalled.Load() {
		t.Fatalf("expected clicking rail-update-ready to invoke InstallUpdateAndRestart -> OnQuit")
	}
	if got := sh.UpdateSnapshot().Phase; got != updater.UpdateInstalling {
		t.Fatalf("expected UpdateInstalling phase after click, got %q", got)
	}
}
