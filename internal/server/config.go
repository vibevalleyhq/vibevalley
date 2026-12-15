package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

// Config holds server startup configuration read from environment, CLI flags, or test harnesses.
type Config struct {
	Home                string
	WorkRoot            string
	Version             string
	Channel             string
	DeepSeekAPIKey      protocol.Secret
	DeepSeekBaseURL     string
	MossAPIKey          protocol.Secret
	GitHubToken         *protocol.Secret
	Starters            []string
	ProbeRuntimes       bool
	PollPullsSeconds    uint64
	TickCrons           bool
	LinkPreviews        bool
	GitEmails           []string
	OrchestratorListens bool
	DebugEnabled        bool
	FakeMode            bool
	DatabaseURL         string
	WeixinBaseURL       string
	TeamMode            bool
}

// ConfigUnder returns a default server Config rooted under a single directory.
func ConfigUnder(dir string) Config {
	return Config{
		Home:                dir,
		WorkRoot:            dir,
		Version:             "0.1.0-go",
		Channel:             string(env.ReleaseChannelDev),
		ProbeRuntimes:       true,
		TickCrons:           true,
		LinkPreviews:        true,
		OrchestratorListens: true,
	}
}

// ConfigForTest returns a test-oriented Config under dir with background pollers disabled.
func ConfigForTest(dir string) Config {
	cfg := ConfigUnder(dir)
	cfg.ProbeRuntimes = false
	cfg.TickCrons = false
	cfg.LinkPreviews = false
	cfg.OrchestratorListens = false
	return cfg
}

// ConfigFromEnv decodes process environment variables into a server Config.
func ConfigFromEnv(home, version string) (Config, error) {
	if home == "" {
		home = env.Home()
	}
	if version == "" {
		version = "0.1.0-go"
	}
	parsed, err := env.FromProcess()
	if err != nil {
		return Config{}, err
	}
	userHome, _ := os.UserHomeDir()
	envWorkRoot, _ := env.VarTrimmed("VIBEVALLEY_WORK_ROOT")
	cfg := ConfigUnder(home)
	cfg.WorkRoot = env.WorkRootFrom(envWorkRoot, userHome)
	cfg.Version = version
	cfg.DeepSeekAPIKey = parsed.DeepSeekAPIKey
	if parsed.DeepSeekBaseURL != nil {
		cfg.DeepSeekBaseURL = strings.TrimSpace(*parsed.DeepSeekBaseURL)
	}
	if mossKey, ok := env.VarTrimmed("MOSS_API_KEY"); ok {
		cfg.MossAPIKey = protocol.NewSecret(mossKey)
	}
	cfg.GitHubToken = parsed.GitHubToken
	cfg.Starters = parsed.AgentStarters
	cfg.GitEmails = parsed.GitEmails
	cfg.PollPullsSeconds = parsed.GitHubPRPollSeconds
	cfg.DebugEnabled = parsed.Debug
	cfg.FakeMode = env.VarFlag("VIBEVALLEY_FAKE_SERVER")
	if parsed.DatabaseURL != nil {
		cfg.DatabaseURL = *parsed.DatabaseURL
	}
	cfg.TeamMode = env.VarFlag("VIBEVALLEY_TEAM")
	if ch, ok := env.VarTrimmed("VIBEVALLEY_CHANNEL"); ok {
		cfg.Channel = ch
	}
	if wxURL, ok := env.VarTrimmed("VIBEVALLEY_WEIXIN_BASE_URL"); ok {
		cfg.WeixinBaseURL = wxURL
	}
	return cfg, nil
}

func openSQLService(ctx context.Context, cfg Config) (*store.Service, string, error) {
	rawURL := strings.TrimSpace(cfg.DatabaseURL)
	if rawURL != "" {
		svc, err := store.OpenServiceURL(ctx, rawURL)
		return svc, rawURL, err
	}
	dbPath := filepath.Join(cfg.Home, "server.db")
	svc, err := store.OpenService(ctx, cfg.Home)
	return svc, dbPath, err
}

// StartErrorKind classifies fatal server startup failures.
type StartErrorKind string

const (
	StartErrorKindAlreadyRunning StartErrorKind = "already_running"
	StartErrorKindDatabaseSchema StartErrorKind = "database_schema"
	StartErrorKindDatabase       StartErrorKind = "database"
	StartErrorKindStorage        StartErrorKind = "storage"
	StartErrorKindBoot           StartErrorKind = "boot"
)

// StartError is returned by CreateApp / CreateAppWithOverrides on boot failure.
type StartError struct {
	Kind    StartErrorKind
	Message string
	Detail  string
	DBPath  string
	Cause   error
}

func (e *StartError) Error() string {
	return fmt.Sprintf("the server did not start (%s): %s", e.Kind, e.Message)
}

func (e *StartError) Unwrap() error { return e.Cause }

func startErrFromLock(err error) *StartError {
	var le *env.HomeLockError
	if errors.As(err, &le) && le.AlreadyLocked {
		msg := "already running"
		if le.Pid != nil {
			msg = fmt.Sprintf("already running (pid %d)", *le.Pid)
		}
		return &StartError{
			Kind:    StartErrorKindAlreadyRunning,
			Message: msg,
			Detail:  fmt.Sprintf("exclusive lock held on %s", le.Path),
			Cause:   err,
		}
	}
	return &StartError{
		Kind:    StartErrorKindBoot,
		Message: err.Error(),
		Cause:   err,
	}
}

func startErrFromDB(err error, dbPath string) *StartError {
	if report := store.SchemaMismatch(err); report != nil {
		return &StartError{
			Kind:    StartErrorKindDatabaseSchema,
			Message: report.Error(),
			Detail:  report.Error(),
			DBPath:  dbPath,
			Cause:   err,
		}
	}
	return &StartError{
		Kind:    StartErrorKindDatabase,
		Message: err.Error(),
		DBPath:  dbPath,
		Cause:   err,
	}
}

func ensureHomeDirs(home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	for _, sub := range env.AllHomeSubdirs {
		if err := os.MkdirAll(sub.PathUnder(home), 0o755); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Clean(sub.RelPath()), err)
		}
	}
	return nil
}
