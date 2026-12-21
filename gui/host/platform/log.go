package platform

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"vibevalley.dev/vibevalley/pkg/telemetry"
)

// DesktopLogConfig configures structured rotating file + console + macOS os_log logging.
type DesktopLogConfig struct {
	LogDir      string
	FileName    string
	Subsystem   string
	Category    string
	Level       slog.Level
	MaxBytes    uint64
	MaxBackups  int
	AlsoStderr  bool
	ConsoleSink io.Writer
}

// DesktopLogger manages the desktop process's structured logger, rotating file sink,
// and macOS os_log unified logging handle.
type DesktopLogger struct {
	Logger  *slog.Logger
	OSLog   OSLogHandle
	LogPath string

	closeOnce sync.Once
	sink      *telemetry.RotatingLogSink
}

// NewDesktopLogger constructs a secret-redacting structured slog.Logger backed by a
// rotating log file in cfg.LogDir, optional stderr output, and a macOS os_log handle.
func NewDesktopLogger(cfg DesktopLogConfig) (*DesktopLogger, error) {
	if cfg.FileName == "" {
		cfg.FileName = "desktop.log"
	}
	if cfg.Subsystem == "" {
		cfg.Subsystem = "dev.vibevalley.mac"
	}
	if cfg.Category == "" {
		cfg.Category = "desktop"
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = telemetry.DefaultMaxLogBytes
	}
	if cfg.MaxBackups <= 0 {
		cfg.MaxBackups = 4
	}

	var rotSink *telemetry.RotatingLogSink
	logPath := ""
	if cfg.LogDir != "" {
		if err := os.MkdirAll(cfg.LogDir, 0o700); err != nil {
			return nil, err
		}
		logPath = filepath.Join(cfg.LogDir, cfg.FileName)
		rcfg := telemetry.DefaultRotatingLogConfig(logPath)
		rcfg.MaxBytes = cfg.MaxBytes
		rcfg.MaxFiles = cfg.MaxBackups
		rotSink = telemetry.OpenRotatingLogSink(rcfg)
	}

	var writer io.Writer
	if cfg.ConsoleSink != nil {
		writer = cfg.ConsoleSink
	} else if cfg.AlsoStderr || rotSink == nil {
		writer = os.Stderr
	}

	handler := telemetry.NewRedactingHandler(telemetry.RedactingHandlerOptions{
		Level:  cfg.Level,
		Sink:   rotSink,
		Writer: writer,
	})
	osHandle := NewOSLog(cfg.Subsystem, cfg.Category)

	return &DesktopLogger{
		Logger:  slog.New(handler),
		OSLog:   osHandle,
		LogPath: logPath,
		sink:    rotSink,
	}, nil
}

// Log emits a structured event to the desktop logger.
func (d *DesktopLogger) Log(ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	if d == nil || d.Logger == nil {
		return
	}
	d.Logger.LogAttrs(ctx, level, msg, attrs...)
}

// Close flushes and closes the underlying rotating file sink cleanly.
func (d *DesktopLogger) Close() error {
	if d == nil {
		return nil
	}
	var err error
	d.closeOnce.Do(func() {
		if d.sink != nil {
			err = d.sink.Close()
		}
	})
	return err
}
