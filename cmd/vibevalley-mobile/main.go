// Command vibevalley-mobile is VibeValley's pure-Go native GPU mobile client for
// iOS, iPadOS (Metal), and Android (OpenGL ES) built on github.com/egoist/mygo.
// It runs strictly in ModeRemote (zero embedded server, SQLite, local PTY, or self-updater),
// pairing with a desktop workstation or team server via `vibevalley://pair` or Tailscale.
package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/mobile"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/env"
	_ "vibevalley.dev/vibevalley/locales"
)

func main() {
	if err := run(); err != nil {
		slog.Error("vibevalley-mobile exited with error", "err", err)
		os.Exit(1)
	}
}

func run() error {
	pairURL, _ := env.VarTrimmed("VIBEVALLEY_PAIR_URL")
	remoteURL, _ := env.VarTrimmed("VIBEVALLEY_REMOTE_URL")
	remoteToken, _ := env.VarTrimmed("VIBEVALLEY_REMOTE_TOKEN")
	app := mobile.NewApp(shell.Options{
		ConfigDir:   device.ConfigDir(),
		AppVersion:  "0.9.0",
		Dark:        env.VarFlag("VIBEVALLEY_DARK"),
		PairURL:     pairURL,
		RemoteURL:   remoteURL,
		RemoteToken: remoteToken,
	})
	defer app.Close()

	mygo.App.OnOpenURL(func(rawURL string) {
		app.Shell.HandleOpenURL(rawURL)
	})

	var vdpGate *vdp.Gate
	if rawPort, ok := env.VarTrimmed("VIBEVALLEY_DEBUG_PORT"); ok {
		port, err := strconv.Atoi(rawPort)
		if err == nil && port >= 0 {
			vdpHome, _ := env.VarTrimmed("VIBEVALLEY_MOBILE_HOME")
			if vdpHome == "" {
				vdpHome = device.ConfigDir()
			}
			vdpGate = vdp.NewGate(app.Shell, vdpHome)
			if addr, startErr := vdpGate.Start(context.Background(), port); startErr == nil {
				slog.Info("mobile VDP gate listening", "addr", addr, "home", vdpHome)
			}
		}
	}
	defer func() {
		if vdpGate != nil {
			_ = vdpGate.Close(context.Background())
		}
	}()

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:   "VibeValley",
			Width:   402,
			Height:  874,
			Content: myui.View(app.Shell.View),
		})
		app.Shell.BindWindow(win)
		app.Shell.Bootstrap()
	})

	return mygo.App.Run()
}
