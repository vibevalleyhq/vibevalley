package desktop_test

import (
	"archive/zip"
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
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/locales"
)

func TestShellOpeningToWorkbenchNavigationAndShortcuts(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := desktop.NewShell(b, platform.NewHost(), true)

	tester := myui.NewTester(sh.View, 1280, 760)
	defer tester.Close()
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

	if err := tester.Click(locales.WebBasePlaceContentLabel()); err != nil {
		t.Fatalf("click Notes rail button: %v", err)
	}
	if sh.CurrentRoute() != state.RouteNotes {
		t.Fatalf("expected RouteNotes, got %s", sh.CurrentRoute())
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
	sh := desktop.NewShell(b, platform.NewHost(), false)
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
	tester := myui.NewTester(sh.View, 1280, 760)
	defer tester.Close()
	tester.Frame()
	if sh.OpeningVisible {
		t.Fatalf("expected OpeningVisible=false when Bridge reached ConnReady before MainWindow")
	}
	if _, ok := tester.Find("opening-view"); ok {
		t.Fatalf("expected opening-view not rendered once Bridge is ready")
	}
	if got := sh.Store.Board.Peek().Seq; got < 7 {
		t.Fatalf("expected Board.Seq synced to >= 7, got %d", got)
	}
	if got := sh.Store.Sessions.Peek().Seq; got < 9 {
		t.Fatalf("expected Sessions.Seq synced to >= 9, got %d", got)
	}
}

func TestShellFineGrainedSliceSignalsDoNotRebuildUnrelatedViews(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := desktop.NewDefaultShell(b, platform.NewHost())
	sh.Navigate(string(state.RouteProjects))

	var projectsRenders atomic.Int32
	sh.RouteView = func(_ *myui.Route) {
		myui.Dynamic(func() {
			_ = sh.Store.Sessions.Get()
			projectsRenders.Add(1)
		})
	}

	tester := myui.NewTester(sh.View, 1280, 760)
	defer tester.Close()
	tester.Frame()
	if got := projectsRenders.Load(); got != 1 {
		t.Fatalf("expected 1 initial projects render, got %d", got)
	}

	chromeBefore := sh.ChromeRev.Get()
	revBefore := sh.Store.Rev.Get()
	sessBefore := sh.Store.Sessions.Peek().Seq
	farmBefore := sh.Store.Farm.Peek().Seq

	// Advance only Farm slice: Farm.Seq increments; ChromeRev, Rev, Sessions.Seq, and /projects view stay untouched.
	b.ApplyBundle(protocol.SliceMaskFor(protocol.SliceKindFarm), protocol.SliceBundle{
		Farm: protocol.FarmFrame{Seq: 42},
	})
	sh.BumpSlice(protocol.SliceMaskFor(protocol.SliceKindFarm))
	tester.Frame()

	if sh.Store.Farm.Peek().Seq != 42 || sh.Store.Farm.Peek().Seq == farmBefore {
		t.Fatalf("expected Farm.Seq=42, got %d", sh.Store.Farm.Peek().Seq)
	}
	if sh.ChromeRev.Get() != chromeBefore {
		t.Fatalf("expected ChromeRev unchanged on Farm slice update: got %d want %d", sh.ChromeRev.Get(), chromeBefore)
	}
	if sh.Store.Rev.Get() != revBefore {
		t.Fatalf("expected Rev unchanged on Farm slice update: got %d want %d", sh.Store.Rev.Get(), revBefore)
	}
	if sh.Store.Sessions.Peek().Seq != sessBefore {
		t.Fatalf("expected Sessions.Seq unchanged on Farm slice update: got %d want %d", sh.Store.Sessions.Peek().Seq, sessBefore)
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

	// Page-local BumpLocal wakes ONLY TrackLocal subscribers without advancing Shell.Rev or ChromeRev.
	localRev := myui.NewSignal(uint64(0))
	var localRenders atomic.Int32
	sh.RenderSplitPane = func(s *desktop.Shell) {
		myui.Dynamic(func() {
			desktop.TrackLocal(localRev)
			localRenders.Add(1)
		})
	}
	sh.ToggleSplitPane()
	tester.Frame()
	baseProjects := projectsRenders.Load()
	baseLocal := localRenders.Load()
	baseRev := sh.Store.Rev.Get()
	baseChrome := sh.ChromeRev.Get()

	sh.BumpLocal(localRev)
	tester.Frame()
	if sh.Store.Rev.Get() != baseRev || sh.ChromeRev.Get() != baseChrome {
		t.Fatalf("BumpLocal polluted Shell.Rev (%d->%d) or ChromeRev (%d->%d)", baseRev, sh.Store.Rev.Get(), baseChrome, sh.ChromeRev.Get())
	}
	if projectsRenders.Load() != baseProjects {
		t.Fatalf("BumpLocal triggered sibling pane rebuild: %d -> %d", baseProjects, projectsRenders.Load())
	}
	if localRenders.Load() != baseLocal+1 {
		t.Fatalf("BumpLocal did not wake TrackLocal subscriber: %d -> %d", baseLocal, localRenders.Load())
	}
}

func TestPapertrailsDefaultLightShellAndRailNavigation(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := desktop.NewDefaultShell(b, platform.NewHost())
	if sh.Env.Palette.Dark {
		t.Fatalf("expected NewDefaultShell to start in Papertrails Warm Light (Dark=false)")
	}
	if sh.LocaleCode() != "zh" {
		t.Fatalf("expected default locale zh, got %q", sh.LocaleCode())
	}
	if got := locales.WebBasePlaceIssuesLabel(); got != "工单" {
		t.Fatalf("expected zh i18n label 工单, got %q", got)
	}
	if png := desktop.ResolveEmbeddedAvatarPNG("owner", "owner"); len(png) == 0 {
		t.Fatalf("expected embedded owner Papertrails avatar PNG bytes")
	}
	if png := desktop.ResolveEmbeddedAvatarPNG("沈括", "backend"); len(png) == 0 {
		t.Fatalf("expected embedded backend Papertrails avatar PNG bytes")
	}

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	for _, tc := range []struct {
		click     string
		wantRoute state.RouteID
		wantSub   string
	}{
		{click: locales.WebBasePlaceChatLabel(), wantRoute: state.RouteChannels},
		{click: locales.WebBasePlaceIssuesLabel(), wantRoute: state.RouteBoard},
		{click: locales.WebBasePlaceWorkspaceName(), wantRoute: state.RouteProjects},
		{click: locales.WebBasePlaceRunsLabel(), wantRoute: state.RouteSessions},
		{click: locales.WebBasePlaceContentLabel(), wantRoute: state.RouteNotes},
		{click: locales.WebBasePlaceMediaLabel(), wantRoute: state.RouteMedia},
		{click: locales.WebBasePlaceFarmLabel(), wantRoute: state.RouteFarm},
		{click: locales.RuntimesRuntimes(), wantRoute: state.RouteRuntimes},
		{click: locales.WebBasePlaceTeamLabel(), wantRoute: state.RouteAgents},
		{click: locales.InboxInbox(), wantRoute: state.RouteInbox},
		{click: locales.WebBasePlaceSettingsLabel(), wantRoute: state.RouteSettings},
		{click: locales.WebBasePlaceDashboardLabel(), wantRoute: state.RouteDashboard},
	} {
		if err := tester.Click(tc.click); err != nil {
			t.Fatalf("click %q rail button: %v", tc.click, err)
		}
		if sh.CurrentRoute() != tc.wantRoute || sh.CurrentSubRoute() != tc.wantSub {
			t.Fatalf("after clicking %q: got route=%s sub=%q, want route=%s sub=%q",
				tc.click, sh.CurrentRoute(), sh.CurrentSubRoute(), tc.wantRoute, tc.wantSub)
		}
	}

	// Verify legacy route aliases (/inbox, /sessions, /media, /devtools) stay valid.
	for _, alias := range []struct {
		path      string
		wantRoute state.RouteID
	}{
		{"/inbox", state.RouteInbox},
		{"/sessions", state.RouteSessions},
		{"/media", state.RouteMedia},
		{"/dev", state.RouteDev},
	} {
		sh.Navigate(alias.path)
		if sh.CurrentRoute() != alias.wantRoute {
			t.Fatalf("Navigate(%q): got route=%s, want %s", alias.path, sh.CurrentRoute(), alias.wantRoute)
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
		sh.Navigate(string(state.RouteBoard))
		query := myui.NewSignal("")
		sh.RouteView = func(_ *myui.Route) {
			p := sh.Env.Palette
			design.Toolbar(p, func() {
				design.SearchField(query, "搜索工单", p)
				design.ActionButtonWithIcon("filter", "筛选", design.ButtonSecondary, p)
			}, func() {
				design.Segmented(myui.NewSignal(0), []design.SegmentedOption{
					{ID: "kanban", Label: "看板"},
					{ID: "list", Label: "列表"},
					{ID: "gantt", Label: "甘特图"},
					{ID: "cal", Label: "日历"},
				}, false, p)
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

func TestShellUpdaterCheckAndInstall(t *testing.T) {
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

	sh := desktop.NewShell(bridge.NewBridge(nil), platform.NewHost(), false)
	defer sh.Close()
	sh.SetUpdater(upd)

	var quitCalled atomic.Bool
	sh.OnQuit = func() { quitCalled.Store(true) }

	sh.CheckForUpdates()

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

	wire := sh.UpdateSnapshot().ToProtocol()
	if wire.Tag != hostproto.UpdateStateTagReady || wire.Ready == nil || wire.Ready.Next != "0.0.1-alpha.2" {
		t.Fatalf("unexpected wire state: %+v", wire)
	}

	waiter := exec.Command("/bin/sleep", "0.2")
	if err := waiter.Start(); err != nil {
		t.Fatal(err)
	}
	upd.WaitPID = waiter.Process.Pid
	if err := sh.InstallUpdateAndRestart(); err != nil {
		_ = waiter.Process.Kill()
		t.Fatalf("InstallUpdateAndRestart failed: %v", err)
	}
	_ = waiter.Wait()
	if !quitCalled.Load() {
		t.Fatalf("expected InstallUpdateAndRestart to invoke OnQuit for relaunch")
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
	sh := desktop.NewShell(b, platform.NewHost(), false)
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

func TestShellSingleLocationHookFireAndVDPResolvedThemeDark(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := desktop.NewDefaultShell(b, platform.NewHost())
	defer sh.Close()
	sh.OpeningVisible = false

	var locations []string
	sh.OnRouterLocation = func(loc string) {
		locations = append(locations, loc)
	}

	tt := myui.NewTester(sh.View, 1280, 800)
	defer tt.Close()
	tt.Frame()

	// Navigate must fire OnRouterLocation exactly ONCE (no duplicate Watch fire).
	sh.Navigate("/notes/doc-1")
	tt.Frame()
	if len(locations) != 1 || locations[0] != "/notes/doc-1" {
		t.Fatalf("expected OnRouterLocation fired once with /notes/doc-1, got %v", locations)
	}

	// Direct Router.Push must also fire OnRouterLocation once and sync CurrentRoute/CurrentSubRoute.
	sh.Store.Router.Push("/board/iss-7")
	tt.Frame()
	if len(locations) != 2 || locations[1] != "/board/iss-7" {
		t.Fatalf("expected second OnRouterLocation /board/iss-7, got %v", locations)
	}
	if sh.CurrentRoute() != state.RouteBoard || sh.CurrentSubRoute() != "/iss-7" {
		t.Fatalf("expected route=/board sub=/iss-7, got %s %q", sh.CurrentRoute(), sh.CurrentSubRoute())
	}

	// VDP metrics ThemeDark must report actual resolved dark mode (Store.Dark), even when ThemeChoice == "system".
	sh.Port.ResolveSystemDark = func() bool { return true }
	sh.SetTheme("system")
	raw, err := json.Marshal(sh.VDPMetricsJSON(1280, 800))
	if err != nil {
		t.Fatalf("marshal VDPMetricsJSON: %v", err)
	}
	var parsed struct {
		ThemeDark bool   `json:"themeDark"`
		Route     string `json:"route"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal VDPMetricsJSON: %v", err)
	}
	if !parsed.ThemeDark || parsed.Route != "/board" {
		t.Fatalf("expected ThemeDark=true Route=/board for system dark theme, got %+v", parsed)
	}
}
