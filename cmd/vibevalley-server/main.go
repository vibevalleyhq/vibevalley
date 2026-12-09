package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/alecthomas/kong"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/server"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/kit/core"
	kitnet "vibevalley.dev/vibevalley/kit/net"
	"vibevalley.dev/vibevalley/kit/telemetry"
)

const version = "0.1.0-go"

type cliFlags struct {
	ReadyJSON   bool   `name:"ready-json" help:"Print {\"url\",\"pid\"} JSON line on stdout once listening."`
	DatabaseURL string `name:"database-url" help:"Override database URL (SQLite path or postgres:// with -tags team)."`
	StorageURL  string `name:"storage-url" help:"Override attachment storage URL (file:// or s3://)."`
	Home        string `name:"home" help:"Override VibeValley home directory."`
	Port        uint16 `name:"port" help:"Override loopback listen port (0 for ephemeral)."`
	Debug       bool   `name:"debug" help:"Enable VIBEVALLEY_DEBUG diagnostics."`
	Fake        bool   `name:"fake" help:"Enable scripted offline test runtime."`
	Team        bool   `name:"team" help:"Enable multi-user team mode (auto-enabled with postgres:// database URL)."`
	Version     bool   `name:"version" short:"v" help:"Print version and build mode and exit."`
}

func main() {
	var flags cliFlags
	kong.Parse(&flags,
		kong.Name("vibevalley-server"),
		kong.Description("VibeValley headless server ("+teamModeLabel+")."),
	)
	if flags.Version {
		fmt.Printf("vibevalley-server %s [%s]\n", version, teamModeLabel)
		return
	}
	if err := run(flags); err != nil {
		fmt.Fprintf(os.Stderr, "vibevalley-server: %v\n", err)
		os.Exit(1)
	}
}

func run(flags cliFlags) error {
	home := strings.TrimSpace(flags.Home)
	if home == "" {
		home = env.Home()
	}

	logLevel := slog.LevelInfo
	if flags.Debug || env.VarFlag("VIBEVALLEY_DEBUG") {
		logLevel = slog.LevelDebug
	}
	sink := telemetry.OpenRotatingLogSink(telemetry.DefaultRotatingLogConfig(filepath.Join(home, env.LogsDir, "server.log")))
	defer func() { _ = sink.Close() }()
	logger := slog.New(telemetry.NewRedactingHandler(telemetry.RedactingHandlerOptions{
		Sink:  sink,
		Level: logLevel,
	}))
	slog.SetDefault(logger)
	logger.Info("vibevalley-server booting", "version", version, "mode", teamModeLabel, "home", home)

	cfg, err := server.ConfigFromEnv(home, version)
	if err != nil {
		return err
	}
	if strings.TrimSpace(flags.DatabaseURL) != "" {
		cfg.DatabaseURL = strings.TrimSpace(flags.DatabaseURL)
	}
	if flags.Debug {
		cfg.DebugEnabled = true
	}
	if flags.Fake {
		cfg.FakeMode = true
	}
	if flags.Team {
		cfg.TeamMode = true
	}

	var overrides server.TestOverrides
	storageURL := strings.TrimSpace(flags.StorageURL)
	if storageURL == "" {
		storageURL, _ = env.VarTrimmed("VIBEVALLEY_STORAGE_URL")
	}
	if storageURL != "" {
		sc, err := parseStorageURL(storageURL, home)
		if err != nil {
			return fmt.Errorf("storage: %w", err)
		}
		overrides.Storage = &sc
	}

	ctx := context.Background()
	app, err := server.CreateAppWithOverrides(ctx, cfg, overrides)
	if err != nil {
		return err
	}

	port := flags.Port
	if port == 0 && !flagPassed("--port") {
		if parsed, err := env.FromProcess(); err == nil && parsed.Port != nil {
			port = *parsed.Port
		} else {
			port = env.DefaultPort()
		}
	}

	listenAddr := fmt.Sprintf("127.0.0.1:%d", port)
	listener, err := app.ServeLoopback(listenAddr)
	if err != nil {
		_ = app.Close(ctx)
		return fmt.Errorf("listening on %s: %w", listenAddr, err)
	}
	serverURL := listener.URL()
	announced, err := env.Announce(home, serverURL, listener.LocalToken())
	if err != nil {
		_ = listener.Shutdown(ctx)
		_ = app.Close(ctx)
		return fmt.Errorf("server.json: %w", err)
	}

	fmt.Fprintf(os.Stderr, "vibevalley: listening on %s (%s)\n", serverURL, teamModeLabel)
	if flags.ReadyJSON {
		type readyPayload struct {
			URL string `json:"url"`
			PID int    `json:"pid"`
		}
		raw, _ := json.Marshal(readyPayload{URL: serverURL, PID: os.Getpid()})
		fmt.Println(string(raw))
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	signal.Stop(sigCh)

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = listener.Shutdown(shutCtx)
	_ = app.Close(shutCtx)
	_ = announced.Close()
	return nil
}

func flagPassed(name string) bool {
	for _, a := range os.Args[1:] {
		if a == name || strings.HasPrefix(a, name+"=") {
			return true
		}
	}
	return false
}

func parseStorageURL(rawURL, home string) (storage.Config, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return storage.Config{}, err
	}
	switch strings.ToLower(u.Scheme) {
	case "", "file":
		root := u.Path
		if root == "" {
			root = env.HomeSubdirAttachments.PathUnder(home)
		}
		return storage.LocalConfig(root), nil
	case "memory":
		return storage.MemoryConfig(), nil
	case "s3":
		endpoint, _ := env.VarTrimmed("VIBEVALLEY_S3_ENDPOINT")
		region, _ := env.VarTrimmed("VIBEVALLEY_S3_REGION")
		accessKey, _ := env.VarTrimmed("VIBEVALLEY_S3_ACCESS_KEY_ID")
		secretKey, _ := env.VarTrimmed("VIBEVALLEY_S3_SECRET_ACCESS_KEY")
		if region == "" {
			region = "us-east-1"
		}
		return storage.Config{
			Kind: storage.KindS3,
			S3: &kitnet.S3Config{
				Endpoint:        endpoint,
				Region:          region,
				Bucket:          u.Host,
				Prefix:          strings.TrimPrefix(u.Path, "/"),
				AccessKeyID:     accessKey,
				SecretAccessKey: core.NewSecret(secretKey),
			},
		}, nil
	default:
		return storage.Config{}, fmt.Errorf("unsupported storage scheme %q", u.Scheme)
	}
}
