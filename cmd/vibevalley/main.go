// Command vibevalley is VibeValley's unified pure-Go native desktop workbench and CLI binary.
// When invoked with CLI subcommands, it delegates directly to internal/cli.
// Otherwise it launches the native GPU desktop workbench on github.com/egoist/mygo with an
// embedded in-process VibeValley server (Mode::Embedded) or remote HTTP/SSE connection (Mode::Remote).
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/cli"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/platform/island"
	"vibevalley.dev/vibevalley/internal/desktop/platform/updater"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/views"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
	kitcore "vibevalley.dev/vibevalley/kit/core"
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
	CaptureFrame   vdp.CaptureFunc
	NativeApp      bool
	AsyncBoot      bool
}

// DesktopApp holds the wired native desktop workbench and embedded server lifecycle components.
type DesktopApp struct {
	Host       *platform.Host
	Bridge     *bridge.Bridge
	Shell      *shell.Shell
	Workbench  *views.Workbench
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
		if app.VDPGate != nil && win != nil {
			app.VDPGate.SetWindow(win)
		}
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

		if os.Getenv("VIBEVALLEY_NO_ISLAND") != "1" &&
			app.Shell.Island != nil &&
			app.Shell.Island.Backend() == island.IslandBackendMyGoFlyout {
			app.Host.OpenIslandFlyout(func() {
				app.Shell.Island.RenderMyGoFlyout(time.Now().UnixMilli(), float64(time.Now().UnixMilli())/1000.0)
			})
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

func parseDesktopFlags(args []string) (DesktopOptions, error) {
	fs := flag.NewFlagSet("vibevalley", flag.ContinueOnError)
	opts := DesktopOptions{NativeApp: true, AsyncBoot: true}
	var desktopDummy bool
	var vdpPortStr string
	var serverPortStr string

	fs.BoolVar(&desktopDummy, "desktop", false, "Launch the native desktop workbench")
	fs.StringVar(&opts.Channel, "channel", "", "Override release channel (dev, alpha, beta, release)")
	fs.StringVar(&opts.HomeDir, "home", "", "Override VibeValley home directory")
	fs.StringVar(&opts.RemoteURL, "remote-url", "", "Connect to a remote VibeValley HTTP/SSE server")
	fs.StringVar(&opts.RemoteToken, "remote-token", "", "Bearer token for remote server authentication")
	fs.StringVar(&opts.InitialRoute, "route", "/board", "Initial workbench route")
	fs.BoolVar(&opts.Dark, "dark", false, "Start in dark theme")
	fs.BoolVar(&opts.FakeMode, "fake", false, "Use offline fake runtime for the embedded server")
	fs.StringVar(&serverPortStr, "port", "", "Override embedded loopback server port (0 for ephemeral)")
	fs.StringVar(&vdpPortStr, "vdp-port", "", "Enable loopback VDP debug gate on this port (0 for ephemeral)")

	if err := fs.Parse(args); err != nil {
		return DesktopOptions{}, err
	}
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

	host := platform.NewHost()
	var sh *shell.Shell
	b := bridge.NewBridge(nil)
	b.SetOnWakeSlice(func(mask protocol.SliceMask) {
		if sh == nil {
			return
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
	wb := views.NewWorkbench()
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
	case opts.RemoteURL != "":
		if opts.AsyncBoot {
			app.bootTasks = kitcore.NewTaskGroup(ctx)
			app.bootTasks.Go("desktop-remote-boot", func(bootCtx context.Context) {
				if err := b.AttachRemote(bootCtx, opts.RemoteURL, opts.RemoteToken); err != nil && bootCtx.Err() == nil {
					slog.Warn("remote bridge connect deferred", "url", opts.RemoteURL, "err", err)
				}
			})
		} else if err := b.AttachRemote(ctx, opts.RemoteURL, opts.RemoteToken); err != nil {
			slog.Warn("remote bridge connect deferred", "url", opts.RemoteURL, "err", err)
		}
	case opts.AsyncBoot:
		// Keep Bridge in ConnBooting so mygo.App.Run() renders OpeningView immediately (<100ms)
		// while the embedded server initializes in the background and transitions to ConnReady.
		app.bootTasks = kitcore.NewTaskGroup(ctx)
		app.bootTasks.Go("desktop-embedded-boot", func(bootCtx context.Context) {
			bootStart := time.Now()
			if err := bootEmbeddedServer(bootCtx, app, opts); err != nil {
				if bootCtx.Err() != nil {
					return
				}
				slog.Error("embedded server async boot failed", "err", err)
				b.SetStatus(bridge.ConnFailed, err.Error())
				return
			}
			app.bootMu.Lock()
			srvURL := app.ServerURL
			app.bootMu.Unlock()
			slog.Info("vibevalley.desktop.server_ready",
				"server_boot_ms", time.Since(bootStart).Milliseconds(),
				"server_url", srvURL,
			)
		})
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
		OnNewNote:        func() { sh.Navigate(string(shell.RouteNotes)) },
		OnNewTerminal:    func() { sh.Navigate(string(shell.RouteSessions)) },
		OnCommandPalette: func() { sh.ToggleCommandPalette() },
		OnToggleSidebar:  func() { sh.SidebarOpen = !sh.SidebarOpen; sh.BumpChrome() },
		OnToggleIsland: func() {
			if sh.IslandMode == island.IslandHidden {
				sh.IslandMode = island.IslandCompact
			} else {
				sh.IslandMode = island.IslandHidden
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

	if opts.VDPSet {
		capture := opts.CaptureFrame
		if capture == nil {
			var fallbackMu sync.Mutex
			var fallbackTester *myui.Tester
			capture = func() (*image.RGBA, error) {
				if win := app.MainWindow.Load(); win != nil && !win.IsDestroyed() {
					if raw, err := win.CapturePage(); err == nil && len(raw) > 0 {
						if img, derr := png.Decode(bytes.NewReader(raw)); derr == nil {
							return toRGBAImage(img), nil
						}
					}
				}
				fallbackMu.Lock()
				defer fallbackMu.Unlock()
				if fallbackTester == nil {
					fallbackTester = myui.NewTester(sh.View, 1440, 900)
				} else {
					fallbackTester.Frame()
				}
				return fallbackTester.Image(), nil
			}
		}
		gate := vdp.NewGate(sh, opts.HomeDir, capture)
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
				return app.Bridge.AttachRemote(ctx, info.Url, tok)
			}
		}
		return fmt.Errorf("embedded server boot: %w", err)
	}
	app.bootMu.Lock()
	app.ServerApp = srvApp
	app.bootMu.Unlock()

	port := opts.ServerPort
	if !opts.ServerPortSet {
		port = env.DefaultPort()
	}
	listener, err := srvApp.ServeLoopback(fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil && port != 0 {
		listener, err = srvApp.ServeLoopback("127.0.0.1:0")
	}
	if err != nil {
		return fmt.Errorf("embedded server listen: %w", err)
	}
	app.bootMu.Lock()
	app.Listener = listener
	app.ServerURL = listener.URL()
	app.bootMu.Unlock()

	announced, err := env.Announce(opts.HomeDir, listener.URL(), listener.LocalToken())
	if err != nil {
		return fmt.Errorf("announce server.json: %w", err)
	}
	app.bootMu.Lock()
	app.Announced = announced
	app.bootMu.Unlock()

	inproc := gateway.NewInProcBridge(srvApp.Router())
	return app.Bridge.AttachEmbedded(NewGatewayAdapter(inproc))
}

func toRGBAImage(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}
