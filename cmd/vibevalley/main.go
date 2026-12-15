// Command vibevalley is VibeValley's unified pure-Go native desktop workbench and CLI binary.
// When invoked with CLI subcommands, it delegates directly to internal/cli.
// Otherwise it launches the native GPU desktop workbench on github.com/egoist/mygo with an
// embedded in-process VibeValley server (Mode::Embedded) or remote HTTP/SSE connection (Mode::Remote).
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alecthomas/kong"
	"github.com/egoist/mygo"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/cli"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/env"
	mediavoice "vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// DesktopOptions configures a desktop workbench session.
type DesktopOptions struct {
	HomeDir        string
	Channel        string
	RemoteURL      string
	RemoteToken    string
	InitialRoute   string
	Dark           bool
	FakeMode       bool
	ServerPort     uint16
	ServerPortSet  bool
	VDPPort        int
	VDPSet         bool
	EmbeddedConfig *server.Config
	InProc         *gateway.InProcBridge
	NativeApp      bool
	AsyncBoot      bool
}

// DesktopApp holds the wired native desktop workbench and embedded server lifecycle components.
type DesktopApp struct {
	Host       *platform.Host
	Bridge     *bridge.Bridge
	Shell      *shell.Shell
	Workbench  *desktop.Workbench
	ServerApp  *server.App
	Listener   *gateway.Listener
	Announced  *env.Announced
	ServerURL  string
	VDPGate    *vdp.Gate
	VDPAddr    string
	Menu       *mygo.Menu
	MainWindow atomic.Pointer[mygo.Window]

	bootMu    sync.Mutex
	bootTasks *kitcore.TaskGroup
	closeOnce sync.Once
}

// Close performs ordered graceful shutdown of VDP gate, bridge, embedded HTTP listener,
// embedded Go server (SQLite WAL + home lock), server.json announcement, and platform hooks.
func (d *DesktopApp) Close(ctx context.Context) {
	if d == nil {
		return
	}
	d.closeOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		shutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		if d.bootTasks != nil {
			_ = d.bootTasks.Shutdown(5 * time.Second)
		}

		d.bootMu.Lock()
		listener := d.Listener
		srvApp := d.ServerApp
		announced := d.Announced
		d.bootMu.Unlock()

		if d.VDPGate != nil {
			_ = d.VDPGate.Close(shutCtx)
		}
		if d.Workbench != nil {
			d.Workbench.Close()
		}
		if d.Shell != nil {
			d.Shell.Close()
		}
		if d.Bridge != nil {
			d.Bridge.Close()
		}
		if listener != nil {
			_ = listener.Shutdown(shutCtx)
		}
		if srvApp != nil {
			_ = srvApp.Close(shutCtx)
		}
		if announced != nil {
			_ = announced.Close()
		}
		if d.Host != nil {
			d.Host.Cleanup()
		}
	})
}

func main() {
	code := run(context.Background(), os.Args[1:], cli.DefaultRunOptions())
	if code != 0 {
		os.Exit(code)
	}
}

func run(ctx context.Context, args []string, cliOpts cli.RunOptions) int {
	if shouldRouteToCLI(args) {
		return cli.Run(ctx, args, cliOpts)
	}

	bootStart := time.Now()
	opts, parseErr := parseDesktopFlags(args)
	if parseErr != nil {
		slog.Error("invalid desktop flags", "err", parseErr)
		return cli.ExitUsage
	}

	// Disable CoreGraphics font-smoothing stroke dilation (10–22% heavier ink)
	// before MyGo/CoreText initializes, preserving any explicit user preference.
	platform.DisableDefaultFontSmoothing()
	runtimebridge.EnsureUserToolPath()

	ch := opts.Channel
	if ch == "" {
		ch = env.CurrentChannel().AsStr()
	}

	app, err := bootDesktopApp(ctx, opts)
	if err != nil {
		slog.Error("failed to boot VibeValley desktop", "err", err)
		return cli.ExitOther
	}
	defer app.Close(ctx)

	slog.Info("vibevalley.desktop.boot",
		"channel", ch,
		"desktop_boot_ms", time.Since(bootStart).Milliseconds(),
		"server_url", app.ServerURL,
		"vdp_addr", app.VDPAddr,
	)

	mygo.App.OnReady(func() {
		platform.SetAppRunning(true)
		if iconErr := platform.SetAppIcon(assets.BrandAppIconPNG(ch)); iconErr != nil {
			slog.Warn("set dock app icon failed", "channel", ch, "err", iconErr)
		}

		winTitle := platform.ChannelWindowTitle(ch)
		cfg := platform.DefaultWindowConfig(app.Shell.View)
		cfg.Title = winTitle
		cfg.OnClose = func() {
			app.MainWindow.Store(nil)
			platform.SetAppRunning(false)
			app.Close(ctx)
			mygo.App.Quit()
		}
		win := app.Host.OpenMainWindow(cfg)
		app.MainWindow.Store(win)
		app.Shell.FlushPendingWake()
		if win != nil && app.Menu != nil {
			win.SetMenu(app.Menu)
		}

		trayMenu := platform.BuildTrayMenu(
			ch,
			func() {
				if w := app.MainWindow.Load(); w != nil && !w.IsDestroyed() {
					w.Show()
					w.Focus()
				}
				mygo.App.Focus()
			},
			func() {
				app.Shell.Navigate(string(shell.RouteFarm))
				if w := app.MainWindow.Load(); w != nil && !w.IsDestroyed() {
					w.Show()
					w.Focus()
				}
				mygo.App.Focus()
			},
			func() {
				app.MainWindow.Store(nil)
				platform.SetAppRunning(false)
				app.Close(ctx)
				mygo.App.Quit()
			},
		)
		if trayErr := app.Host.SetupBrandTray(ch, "", winTitle, assets.BrandTrayPNG(ch), trayMenu); trayErr != nil {
			slog.Warn("setup brand tray failed", "channel", ch, "err", trayErr)
		}

		if !env.VarFlag("VIBEVALLEY_NO_ISLAND") && app.Shell.Island != nil {
			app.Host.ConfigureIslandFlyout(func() {
				nowMs := time.Now().UnixMilli()
				app.Shell.Island.RenderMyGoFlyout(nowMs, float64(nowMs)/1000.0)
			})
			app.Host.SyncIslandFlyout(app.Shell.Island.ShouldShowMyGoFlyout())
		}

		if app.Shell != nil {
			app.Shell.StartAutoUpdateLoop(ctx, 5*time.Second, 30*time.Minute)
		}

		slog.Info("vibevalley.desktop.ready",
			"channel", ch,
			"title", winTitle,
			"window_ready_ms", time.Since(bootStart).Milliseconds(),
		)
	})
	mygo.App.Run()
	return cli.ExitOK
}

// shouldRouteToCLI returns true when args invoke a headless CLI subcommand or CLI flag.
func shouldRouteToCLI(args []string) bool {
	if len(args) == 0 {
		return false
	}
	first := args[0]
	desktopFlags := map[string]bool{
		"--desktop":      true,
		"--channel":      true,
		"--remote-url":   true,
		"--remote-token": true,
		"--route":        true,
		"--dark":         true,
		"--fake":         true,
		"--port":         true,
		"--vdp-port":     true,
		"--home":         true,
	}
	if desktopFlags[first] {
		return false
	}
	for prefix := range desktopFlags {
		if strings.HasPrefix(first, prefix+"=") {
			return false
		}
	}
	return true
}

type desktopCLI struct {
	Desktop     bool   `name:"desktop" help:"Launch the native desktop workbench."`
	Channel     string `name:"channel" help:"Override release channel (dev, alpha, beta, release)."`
	Home        string `name:"home" help:"Override VibeValley home directory."`
	RemoteURL   string `name:"remote-url" help:"Connect to a remote VibeValley HTTP/SSE server."`
	RemoteToken string `name:"remote-token" help:"Bearer token for remote server authentication."`
	Route       string `name:"route" default:"/board" help:"Initial workbench route."`
	Dark        bool   `name:"dark" help:"Start in dark theme."`
	Fake        bool   `name:"fake" help:"Use offline fake runtime for the embedded server."`
	Port        string `name:"port" help:"Override embedded loopback server port (0 for ephemeral)."`
	VDPPort     string `name:"vdp-port" help:"Enable loopback VDP debug gate on this port (0 for ephemeral)."`
}

var desktopLegacyFlags = map[string]bool{
	"desktop":      true,
	"channel":      true,
	"home":         true,
	"remote-url":   true,
	"remote-token": true,
	"route":        true,
	"dark":         true,
	"fake":         true,
	"port":         true,
	"vdp-port":     true,
}

func normalizeDesktopArgs(args []string) []string {
	norm := make([]string, 0, len(args))
	stopFlags := false
	for _, arg := range args {
		if stopFlags {
			norm = append(norm, arg)
			continue
		}
		if arg == "--" {
			stopFlags = true
			norm = append(norm, arg)
			continue
		}
		if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 2 {
			name, rest, hasEq := strings.Cut(arg[1:], "=")
			if desktopLegacyFlags[name] {
				if hasEq {
					norm = append(norm, "--"+name+"="+rest)
				} else {
					norm = append(norm, "--"+name)
				}
				continue
			}
		}
		norm = append(norm, arg)
	}
	return norm
}

func parseDesktopFlags(args []string) (DesktopOptions, error) {
	var cliCfg desktopCLI
	parser, err := kong.New(&cliCfg,
		kong.Name("vibevalley"),
		kong.Description("Launch the VibeValley native desktop workbench."),
		kong.Writers(io.Discard, io.Discard),
		kong.Exit(func(int) {}),
	)
	if err != nil {
		return DesktopOptions{}, err
	}
	if _, err := parser.Parse(normalizeDesktopArgs(args)); err != nil {
		return DesktopOptions{}, err
	}

	opts := DesktopOptions{
		Channel:      cliCfg.Channel,
		HomeDir:      cliCfg.Home,
		RemoteURL:    cliCfg.RemoteURL,
		RemoteToken:  cliCfg.RemoteToken,
		InitialRoute: cliCfg.Route,
		Dark:         cliCfg.Dark,
		FakeMode:     cliCfg.Fake,
		NativeApp:    true,
		AsyncBoot:    true,
	}
	serverPortStr := cliCfg.Port
	vdpPortStr := cliCfg.VDPPort

	if strings.TrimSpace(opts.Channel) != "" {
		parsed, ok := env.ParseReleaseChannel(opts.Channel)
		if !ok {
			return DesktopOptions{}, fmt.Errorf("invalid --channel %q (expected dev, alpha, beta, or release)", opts.Channel)
		}
		opts.Channel = parsed.AsStr()
		_ = os.Setenv("VIBEVALLEY_CHANNEL", opts.Channel)
	} else {
		opts.Channel = env.CurrentChannel().AsStr()
	}
	if opts.HomeDir == "" {
		opts.HomeDir = env.Home()
	}
	if opts.RemoteURL == "" {
		opts.RemoteURL = strings.TrimSpace(os.Getenv("VIBEVALLEY_SERVER"))
	}
	if opts.RemoteToken == "" {
		opts.RemoteToken = strings.TrimSpace(os.Getenv("VIBEVALLEY_REMOTE_TOKEN"))
	}
	if serverPortStr != "" {
		p, err := strconv.Atoi(serverPortStr)
		if err != nil || p < 0 || p > 65535 {
			return DesktopOptions{}, fmt.Errorf("invalid --port %q", serverPortStr)
		}
		opts.ServerPort = uint16(p)
		opts.ServerPortSet = true
	}
	if vdpPortStr == "" {
		vdpPortStr = strings.TrimSpace(os.Getenv("VIBEVALLEY_DEBUG_PORT"))
	}
	if vdpPortStr != "" {
		p, err := strconv.Atoi(vdpPortStr)
		if err != nil {
			return DesktopOptions{}, err
		}
		opts.VDPPort = p
		opts.VDPSet = true
	}
	return opts, nil
}

func needsIslandSync(mask protocol.SliceMask) bool {
	return mask == protocol.SliceMaskEmpty ||
		mask.Contains(protocol.SliceKindBoard) ||
		mask.Contains(protocol.SliceKindSessions) ||
		mask.Contains(protocol.SliceKindInbox)
}

// bootDesktopApp wires all 4 desktop layers (platform <- bridge <- shell <- views),
// boots the embedded Go server in Mode::Embedded (with 0600 server.json announcement & zero-copy
// InProcBridge) unless Mode::Remote or an explicit InProc bridge is supplied, and optionally
// starts the loopback VDP gate.
func bootDesktopApp(ctx context.Context, opts DesktopOptions) (*DesktopApp, error) {
	if opts.HomeDir == "" {
		opts.HomeDir = env.Home()
	}
	if _, hostErr := mediavoice.InstalledAudioHost(); hostErr != nil {
		mediavoice.InstallAudioHost(mediavoice.NewEngineAudioHost(nil))
	}

	host := platform.NewHost()
	var sh *shell.Shell
	b := bridge.NewBridge(nil)
	b.SetOnWakeSlice(func(mask protocol.SliceMask) {
		if sh == nil {
			return
		}
		if mask == protocol.SliceMaskEmpty || mask.Contains(protocol.SliceKindInbox) {
			sh.SyncVoiceFromInbox()
		}
		if needsIslandSync(mask) {
			sh.SyncIsland()
		}
		sh.WakeSliceFromBackground(mask)
	})
	sh = shell.NewShellWithOptions(b, host, opts.Dark, shell.Options{NativeLocale: opts.NativeApp})
	sh.SetUpdater(updater.NewUpdaterFromEnv(opts.HomeDir))
	if opts.NativeApp {
		mygo.App.OnLocaleChanged(func(lang string) {
			sh.SyncFromAppLocale(lang)
		})
	}
	wb := desktop.NewWorkbench()
	wb.Bind(sh)
	sh.SetTerminalHooks(
		func(terminalID string) shell.TerminalGridSnapshot {
			cols, rows, text, ok := wb.ActiveTerminalGrid()
			if !ok {
				return shell.TerminalGridSnapshot{TerminalID: terminalID}
			}
			var lines []string
			if text != "" {
				lines = strings.Split(text, "\n")
			}
			return shell.TerminalGridSnapshot{
				TerminalID: terminalID,
				Cols:       cols,
				Rows:       rows,
				Text:       lines,
			}
		},
		func(text string, enter bool) error {
			payload := text
			if enter {
				payload += "\r"
			}
			return wb.SendActiveTerminalInput([]byte(payload))
		},
	)

	if opts.InitialRoute != "" {
		sh.Navigate(opts.InitialRoute)
	}

	app := &DesktopApp{
		Host:      host,
		Bridge:    b,
		Shell:     sh,
		Workbench: wb,
	}

	switch {
	case opts.InProc != nil:
		_ = b.AttachEmbedded(NewGatewayAdapter(opts.InProc))
	case opts.AsyncBoot:
		app.startAsync(ctx, opts)
	case opts.RemoteURL != "":
		if err := b.AttachRemote(ctx, opts.RemoteURL, opts.RemoteToken); err != nil {
			slog.Warn("remote bridge connect deferred", "err", err)
		}
	default:
		if err := bootEmbeddedServer(ctx, app, opts); err != nil {
			app.Close(ctx)
			return nil, err
		}
	}

	if sh.Island != nil {
		sh.Island.Start(ctx)
		sh.SyncIsland()
	}

	quitApp := func() {
		app.MainWindow.Store(nil)
		wasRunning := platform.IsAppRunning()
		platform.SetAppRunning(false)
		app.Close(ctx)
		if wasRunning {
			mygo.App.Quit()
		}
	}
	sh.OnQuit = quitApp

	app.Menu = platform.BuildAppMenu(platform.MenuActions{
		NewLabel:         sh.NewLabel(),
		OnNewItem:        sh.NewItem,
		OnNewTerminal:    func() { sh.Navigate(string(shell.RouteSessions)) },
		OnCommandPalette: func() { sh.ToggleCommandPalette() },
		OnToggleSidebar:  func() { sh.SidebarOpen = !sh.SidebarOpen; sh.BumpChrome() },
		OnToggleIsland: func() {
			if sh.Island != nil {
				next := !sh.Island.Settings().IslandEnabled
				sh.Island.UpdateSettings(&hostproto.HostIslandPayload{Enabled: &next})
				sh.SyncIsland()
			}
			sh.BumpChrome()
		},
		OnSettings: func() { sh.Navigate(string(shell.RouteSettings)) },
		OnCheckUpdates: func() {
			sh.Navigate("/settings/updates")
			sh.CheckForUpdates()
			sh.BumpChrome()
		},
		OnQuit: quitApp,
	})
	sh.OnNewLabel = app.Menu.ItemByID("new-item").SetLabel

	if opts.VDPSet {
		gate := vdp.NewGate(sh, opts.HomeDir)
		addr, err := gate.Start(ctx, opts.VDPPort)
		if err != nil {
			app.Close(ctx)
			return nil, err
		}
		app.VDPGate = gate
		app.VDPAddr = addr
	}

	return app, nil
}

// Retry the original bootstrap until a transport is attached. The normal
// reconnect probe can only run after the first successful attachment.
func (app *DesktopApp) startAsync(ctx context.Context, opts DesktopOptions) {
	app.bootTasks = kitcore.NewTaskGroup(ctx)
	var running atomic.Bool
	start := func() {
		if !running.CompareAndSwap(false, true) {
			return
		}
		if status, _ := app.Bridge.Status(); status == bridge.ConnReady {
			running.Store(false)
			return
		}
		app.Bridge.SetStatus(bridge.ConnBooting, "")
		app.bootTasks.Go("desktop-boot", func(bootCtx context.Context) {
			defer running.Store(false)
			started := time.Now()
			var err error
			if opts.RemoteURL != "" {
				err = app.Bridge.AttachRemote(bootCtx, opts.RemoteURL, opts.RemoteToken)
			} else {
				err = bootEmbeddedServer(bootCtx, app, opts)
			}
			if err != nil {
				if bootCtx.Err() == nil {
					slog.Warn("desktop connection deferred", "err", err)
					app.Bridge.SetStatus(bridge.ConnFailed, err.Error())
				}
				return
			}
			app.Shell.SetReconnectHook(nil)
			app.bootMu.Lock()
			srvURL := app.ServerURL
			app.bootMu.Unlock()
			slog.Info("vibevalley.desktop.server_ready", "server_boot_ms", time.Since(started).Milliseconds(), "server_url", srvURL)
		})
	}
	app.Shell.SetReconnectHook(start)
	start()
}

func bootEmbeddedServer(ctx context.Context, app *DesktopApp, opts DesktopOptions) error {
	var cfg server.Config
	if opts.EmbeddedConfig != nil {
		cfg = *opts.EmbeddedConfig
	} else {
		var err error
		cfg, err = server.ConfigFromEnv(opts.HomeDir, cli.Version)
		if err != nil {
			return fmt.Errorf("server config: %w", err)
		}
	}
	if cfg.Home == "" {
		cfg.Home = opts.HomeDir
	}
	if opts.FakeMode {
		cfg.FakeMode = true
	}

	app.Shell.SetOpeningStep(locales.ShellBootOpeningData)
	srvApp, err := server.CreateApp(ctx, cfg)
	if err != nil {
		var startErr *server.StartError
		if errors.As(err, &startErr) && startErr.Kind == server.StartErrorKindAlreadyRunning {
			if info, ok := env.AnnouncedInfo(opts.HomeDir); ok && info != nil && info.Url != "" {
				tok := ""
				if info.Token != nil {
					tok = info.Token.Expose()
				}
				app.bootMu.Lock()
				app.ServerURL = info.Url
				app.bootMu.Unlock()
				app.Shell.SetOpeningStep(locales.ShellConnectingService)
				return app.Bridge.AttachRemote(ctx, info.Url, tok)
			}
		}
		return fmt.Errorf("embedded server boot: %w", err)
	}
	// Keep a failed attempt from holding the home lock or listener on retry.
	var listener *gateway.Listener
	var announced *env.Announced
	defer func() {
		if err == nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if listener != nil {
			_ = listener.Shutdown(cleanup)
		}
		_ = srvApp.Close(cleanup)
		if announced != nil {
			_ = announced.Close()
		}
	}()
	app.Shell.SetOpeningStep(locales.ShellBootStartingListener)
	port := opts.ServerPort
	if !opts.ServerPortSet {
		port = env.DefaultPort()
	}
	listener, err = srvApp.ServeLoopback(fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil && port != 0 {
		listener, err = srvApp.ServeLoopback("127.0.0.1:0")
	}
	if err != nil {
		return fmt.Errorf("embedded server listen: %w", err)
	}
	announced, err = env.Announce(opts.HomeDir, listener.URL(), listener.LocalToken())
	if err != nil {
		return fmt.Errorf("announce server.json: %w", err)
	}
	app.Shell.SetOpeningStep(locales.ShellConnectingService)
	inproc := gateway.NewInProcBridge(srvApp.Router())
	if err = app.Bridge.AttachEmbedded(NewGatewayAdapter(inproc)); err != nil {
		return err
	}
	app.bootMu.Lock()
	app.ServerApp = srvApp
	app.Listener = listener
	app.ServerURL = listener.URL()
	app.Announced = announced
	app.bootMu.Unlock()
	return nil
}
