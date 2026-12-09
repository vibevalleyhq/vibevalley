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
	"strings"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/mobile"
	"vibevalley.dev/vibevalley/internal/mobile/device"
	"vibevalley.dev/vibevalley/internal/mobile/shell"
	_ "vibevalley.dev/vibevalley/locales"
)

func main() {
	app := mobile.NewApp(shell.Options{
		ConfigDir:   device.ConfigDir(),
		AppVersion:  "0.9.0",
		Dark:        os.Getenv("VIBEVALLEY_DARK") == "1",
		PairURL:     os.Getenv("VIBEVALLEY_PAIR_URL"),
		RemoteURL:   os.Getenv("VIBEVALLEY_REMOTE_URL"),
		RemoteToken: os.Getenv("VIBEVALLEY_REMOTE_TOKEN"),
	})
	defer app.Close()

	mygo.App.OnOpenURL(func(rawURL string) {
		app.Shell.HandleOpenURL(rawURL)
	})

	var vdpGate *vdp.Gate
	if rawPort, ok := os.LookupEnv("VIBEVALLEY_DEBUG_PORT"); ok {
		port, err := strconv.Atoi(strings.TrimSpace(rawPort))
		if err == nil && port >= 0 {
			vdpHome := strings.TrimSpace(os.Getenv("VIBEVALLEY_MOBILE_HOME"))
			if vdpHome == "" {
				vdpHome = device.ConfigDir()
			}
			vdpGate = vdp.NewGate(app.Shell, vdpHome, nil)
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
		if vdpGate != nil {
			vdpGate.SetWindow(win)
		}
		app.Shell.Bootstrap()
	})

	if err := mygo.App.Run(); err != nil {
		slog.Error("vibevalley-mobile exited with error", "err", err)
		os.Exit(1)
	}
}
