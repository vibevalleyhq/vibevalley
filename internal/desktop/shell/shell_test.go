package shell_test

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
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
			components.Toolbar(p, func() {
				components.SearchField(query, "搜索工单", p)
				components.ActionButtonWithIcon("filter", "筛选", components.ButtonSecondary, p)
			}, func() {
				components.SegmentedControl([]components.SegmentedOption{
					{ID: "kanban", Label: "看板"},
					{ID: "list", Label: "列表"},
					{ID: "gantt", Label: "甘特图"},
					{ID: "cal", Label: "日历"},
				}, "kanban", nil, p)
				components.ActionButtonWithIcon("settings", "显示", components.ButtonSecondary, p)
				components.IconButton("refresh", "刷新", false, p)
				components.ActionButtonWithIcon("add", "新工单", components.ButtonPrimary, p)
			})
			myui.Row().Style(style.Grow(1), style.Align(style.Start), style.Padding(12), style.Gap(12)).Children(func() {
				components.ColumnWell(p, func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.Icon("clock", 14, p.Water)
						myui.Text("进行中").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
						components.CountPill("6", false, p)
					})
					components.Card(p, func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text("#4 · core-gateway").Style(style.FontSize(11), style.TextColor(p.Faint))
							components.PriorityBars("high", p)
						})
						myui.Text("网关 OAuth2 PKCE 令牌轮换与多租户限流改造").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.Tag("执行中", components.TagToneInfo, p)
							components.ProgressRing(1, 3, p)
							myui.Text("12-11").Style(style.FontSize(11), style.TextColor(p.Faint))
						})
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Row().Style(style.Gap(4)).Children(func() {
								components.PillBadge("Backend", p)
								components.PillBadge("Gateway", p)
								components.PillBadge("Security", p)
							})
							myui.Row().Style(style.Gap(4)).Children(func() {
								components.AgentAvatar("沈括", "backend", 18, p)
								components.AgentAvatar("林徽", "frontend", 18, p)
							})
						})
					})
					components.Card(p, func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text("#7 · core-gateway").Style(style.FontSize(11), style.TextColor(p.Faint))
							components.PriorityBars("urgent", p)
						})
						myui.Text("排查晚高峰 Webhook 投递队列偶发积压与死信重放死锁").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Row().Style(style.Gap(4)).Children(func() {
								components.TagWithIcon("lock", "被 #5 阻塞", components.TagToneWait, p)
								components.PillBadge("Outbox", p)
							})
							components.AgentAvatar("周密", "tester", 18, p)
						})
					})
				}).Style(style.Width(320))
				components.ColumnWell(p, func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						myui.Text("待办").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
						components.CountPill("0", false, p)
					})
					components.EmptyCard("待办还是空的", "选好仓库和角色就能派发，或由外部 Agent 认领推进。", "新工单", "C", nil, p)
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

	res, err := sh.DispatchHostOp(ctx, protocol.HostOp{
		Op:     protocol.HostOpSha256,
		Sha256: &protocol.HostSha256Payload{Text: "hello"},
	})
	if err != nil || !res.OK {
		t.Fatalf("host.sha256 failed: %+v err=%v", res, err)
	}

	callID := "call-1"
	res, err = sh.DispatchHostOp(ctx, protocol.HostOp{
		Op:        protocol.HostOpVoiceStart,
		IdPayload: &protocol.HostIdPayload{ID: &callID},
	})
	if err != nil || !res.OK || !sh.Voice.Snapshot().Active {
		t.Fatalf("host.voiceStart failed: %+v err=%v", res, err)
	}

	skipDialog := map[protocol.HostOpName]bool{
		protocol.HostOpPickFile:      true,
		protocol.HostOpPickFolder:    true,
		protocol.HostOpSaveFile:      true,
		protocol.HostOpReadFile:      true,
		protocol.HostOpAppletInstall: true,
		protocol.HostOpAppletOpen:    true,
	}
	for _, ep := range protocol.HostEndpoints {
		name := protocol.HostOpName(ep.Op)
		if skipDialog[name] {
			continue
		}
		_, err := sh.DispatchHostOp(ctx, protocol.HostOp{Op: name})
		if err != nil {
			t.Fatalf("DispatchHostOp(%s) returned error: %v", name, err)
		}
	}
}
