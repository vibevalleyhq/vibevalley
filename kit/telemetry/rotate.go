package telemetry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

const (
	DefaultMaxLogBytes   uint64 = 5 * 1024 * 1024
	DefaultMaxLogFiles   int    = 5
	DefaultMaxLogAgeDays uint64 = 7
	MaxRecentLogLines    int    = 400
)

// RotatingLogConfig configures RotatingLogSink.
type RotatingLogConfig struct {
	Path       string
	MaxBytes   uint64
	MaxFiles   int
	MaxAgeDays uint64
	Clock      core.Clock
}

// DefaultRotatingLogConfig returns a config with standard defaults for path.
func DefaultRotatingLogConfig(path string) RotatingLogConfig {
	return RotatingLogConfig{
		Path:       path,
		MaxBytes:   DefaultMaxLogBytes,
		MaxFiles:   DefaultMaxLogFiles,
		MaxAgeDays: DefaultMaxLogAgeDays,
		Clock:      core.DefaultClock(),
	}
}

type calendarDay struct {
	year  int
	month time.Month
	day   int
}

func dayOf(t time.Time) calendarDay {
	y, m, d := t.Date()
	return calendarDay{year: y, month: m, day: d}
}

func rotatedPath(base string, index int) string {
	dir := filepath.Dir(base)
	name := filepath.Base(base)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem = "app"
	}
	if ext == "" {
		ext = ".log"
	}
	return filepath.Join(dir, fmt.Sprintf("%s.%d%s", stem, index, ext))
}

// RotatingLogSink writes log lines to a size- and calendar-day-rotating file
// while keeping a bounded in-memory ring of the latest MaxRecentLogLines lines.
type RotatingLogSink struct {
	mu           sync.Mutex
	config       RotatingLogConfig
	file         *os.File
	currentBytes uint64
	currentDay   calendarDay
	lines        []string
}

// OpenRotatingLogSink opens a RotatingLogSink using cfg.
func OpenRotatingLogSink(cfg RotatingLogConfig) *RotatingLogSink {
	if cfg.Clock == nil {
		cfg.Clock = core.DefaultClock()
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = DefaultMaxLogBytes
	}
	if cfg.MaxFiles <= 0 {
		cfg.MaxFiles = DefaultMaxLogFiles
	}
	return openRotatingLogSinkForDay(cfg, dayOf(cfg.Clock.Now()))
}

func openRotatingLogSinkForDay(cfg RotatingLogConfig, day calendarDay) *RotatingLogSink {
	s := &RotatingLogSink{
		config:     cfg,
		currentDay: day,
		lines:      make([]string, 0, MaxRecentLogLines),
	}
	s.pruneExpiredLocked()
	s.openActiveLocked()
	return s
}

// Path returns the active log file path.
func (s *RotatingLogSink) Path() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.config.Path
}

// RecentLines returns a copy of the bounded recent log line ring.
func (s *RotatingLogSink) RecentLines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.lines))
	copy(out, s.lines)
	return out
}

// PushLine appends one line (without trailing newline) to the active log file and ring buffer.
func (s *RotatingLogSink) PushLine(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushLineOnDayLocked(line, dayOf(s.config.Clock.Now()))
}

func (s *RotatingLogSink) pushLineOnDayLocked(line string, day calendarDay) {
	added := uint64(len(line) + 1)
	dayChanged := day != s.currentDay
	sizeExceeded := s.currentBytes > 0 && s.currentBytes+added > s.config.MaxBytes
	if dayChanged || sizeExceeded {
		s.currentDay = day
		s.rotateLocked()
		s.openActiveLocked()
	}
	if s.file != nil {
		if _, err := s.file.WriteString(line + "\n"); err == nil {
			s.currentBytes += added
		}
	}
	if len(s.lines) >= MaxRecentLogLines {
		copy(s.lines, s.lines[1:])
		s.lines[len(s.lines)-1] = line
	} else {
		s.lines = append(s.lines, line)
	}
}

// Close closes the underlying log file descriptor.
func (s *RotatingLogSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

func (s *RotatingLogSink) openActiveLocked() {
	if s.config.Path == "" {
		return
	}
	if dir := filepath.Dir(s.config.Path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			s.file = nil
			return
		}
	}
	if info, err := os.Stat(s.config.Path); err == nil && uint64(info.Size()) >= s.config.MaxBytes {
		s.rotateLocked()
	}
	f, err := os.OpenFile(s.config.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		s.file = nil
		s.currentBytes = 0
		return
	}
	s.file = f
	if info, err := f.Stat(); err == nil {
		s.currentBytes = uint64(info.Size())
	} else {
		s.currentBytes = 0
	}
}

func (s *RotatingLogSink) rotateLocked() {
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	maxFiles := s.config.MaxFiles
	if maxFiles < 1 {
		maxFiles = 1
	}
	_ = os.Remove(rotatedPath(s.config.Path, maxFiles))
	for idx := maxFiles - 1; idx >= 1; idx-- {
		from := rotatedPath(s.config.Path, idx)
		to := rotatedPath(s.config.Path, idx+1)
		if _, err := os.Stat(from); err == nil {
			_ = os.Rename(from, to)
		}
	}
	if _, err := os.Stat(s.config.Path); err == nil {
		_ = os.Rename(s.config.Path, rotatedPath(s.config.Path, 1))
	}
	s.pruneExpiredLocked()
}

func (s *RotatingLogSink) pruneExpiredLocked() {
	if s.config.MaxAgeDays == 0 || s.config.Path == "" {
		return
	}
	maxAge := time.Duration(s.config.MaxAgeDays) * 24 * time.Hour
	now := s.config.Clock.Now()
	for idx := 1; idx <= s.config.MaxFiles+4; idx++ {
		candidate := rotatedPath(s.config.Path, idx)
		info, err := os.Stat(candidate)
		if err == nil && now.Sub(info.ModTime()) > maxAge {
			_ = os.Remove(candidate)
		}
	}
}
