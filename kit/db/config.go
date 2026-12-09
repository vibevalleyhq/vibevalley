// Package db provides VibeValley's domain-agnostic SQL database primitives:
//   - Unified SqlPool with mandatory pure-Go SQLite (WAL, physically split
//     single-writer and concurrent read-only pools) and optional PostgreSQL
//     behind the `team` build tag.
//   - Thin typed SQL query builder (qb) with 900-param batch chunking and CAS updates.
//   - Transactional PostCommitHooks (FIFO on commit only), DirtyMask aggregation,
//     and bounded CAS retry helpers.
//   - Versioned forward migration runner and column-level schema drift verification.
//   - Transactional SqlOutbox and monotonic SeqAllocator mechanism tables.
package db

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultSQLiteBusyTimeout           = 5 * time.Second
	DefaultSQLiteAcquireTimeout        = 10 * time.Second
	DefaultSQLiteCacheSizeKiB          = "-16000"
	DefaultSQLiteReaderCacheSizeKiB    = "-16000"
	DefaultSQLiteTempStore             = "MEMORY"
	DefaultSQLiteMmapSizeBytes         = "134217728"
	DefaultSQLiteJournalSizeLimitBytes = "67108864"

	DefaultPostgresMaxConnections = 16
	DefaultPostgresMinConnections = 2
	DefaultPostgresAcquireTimeout = 10 * time.Second
	DefaultPostgresIdleTimeout    = 5 * time.Minute
	DefaultPostgresMaxLifetime    = 30 * time.Minute
)

// Backend identifies the SQL dialect and driver backend.
type Backend uint8

const (
	BackendSQLite Backend = iota
	BackendPostgres
)

// String returns the canonical lowercase backend name ("sqlite" or "postgres").
func (b Backend) String() string {
	switch b {
	case BackendSQLite:
		return "sqlite"
	case BackendPostgres:
		return "postgres"
	default:
		return "unknown"
	}
}

// Placeholder formats a 1-based positional bind parameter placeholder for the dialect.
func (b Backend) Placeholder(index1Based int) string {
	if b == BackendPostgres {
		return fmt.Sprintf("$%d", index1Based)
	}
	return "?"
}

// IndexedPlaceholder formats an explicitly numbered placeholder (?N for SQLite, $N for Postgres).
func (b Backend) IndexedPlaceholder(index1Based int) string {
	if b == BackendPostgres {
		return fmt.Sprintf("$%d", index1Based)
	}
	return fmt.Sprintf("?%d", index1Based)
}

// RedactDBURL masks any password embedded in a database URL before logging or formatting.
func RedactDBURL(raw string) string {
	if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" {
		if parsed.User != nil {
			if _, hasPass := parsed.User.Password(); hasPass {
				user := parsed.User.Username()
				parsed.User = url.UserPassword(user, "***")
				// url.URL.String() percent-encodes "***" as "%2A%2A%2A"; restore literal "***".
				return strings.Replace(parsed.String(), "%2A%2A%2A", "***", 1)
			}
		}
		return parsed.String()
	}
	if atIdx := strings.IndexByte(raw, '@'); atIdx > 0 {
		schemeUser := raw[:atIdx]
		rest := raw[atIdx+1:]
		if colonIdx := strings.LastIndexByte(schemeUser, ':'); colonIdx > 0 && strings.Contains(schemeUser[:colonIdx], "://") {
			return schemeUser[:colonIdx] + ":***@" + rest
		}
	}
	return raw
}

// ParseSQLiteURL parses a sqlite:// or sqlite: file URL into a local filesystem path,
// rejecting :memory: or empty paths.
func ParseSQLiteURL(rawURL string) (string, error) {
	var raw string
	switch {
	case strings.HasPrefix(rawURL, "sqlite://"):
		raw = strings.TrimPrefix(rawURL, "sqlite://")
	case strings.HasPrefix(rawURL, "sqlite:"):
		raw = strings.TrimPrefix(rawURL, "sqlite:")
	default:
		return "", &EngineError{Kind: EngineErrConfig, Msg: "expected sqlite: database URL"}
	}
	pathPart := raw
	if q := strings.IndexByte(raw, '?'); q >= 0 {
		pathPart = raw[:q]
	}
	if unescaped, err := url.PathUnescape(pathPart); err == nil {
		pathPart = unescaped
	}
	if pathPart == "" || pathPart == ":memory:" {
		return "", &EngineError{Kind: EngineErrConfig, Msg: "sqlite URL must reference a database file path"}
	}
	return filepath.Clean(pathPart), nil
}

// SQLiteFileURL encodes a local filesystem path as a sqlite://...?mode=rwc URL,
// escaping RFC 3986 special characters identically to v/db.
func SQLiteFileURL(path string) string {
	var b strings.Builder
	b.Grow(len(path) + 20)
	b.WriteString("sqlite://")
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '%':
			b.WriteString("%25")
		case ' ':
			b.WriteString("%20")
		case '"':
			b.WriteString("%22")
		case '#':
			b.WriteString("%23")
		case '<':
			b.WriteString("%3C")
		case '>':
			b.WriteString("%3E")
		case '?':
			b.WriteString("%3F")
		case '`':
			b.WriteString("%60")
		case '{':
			b.WriteString("%7B")
		case '}':
			b.WriteString("%7D")
		default:
			b.WriteByte(path[i])
		}
	}
	b.WriteString("?mode=rwc")
	return b.String()
}

// SQLiteConfig holds tuning parameters for opening a SQLite connection pool.
type SQLiteConfig struct {
	// Path is the database file path, or empty string for an in-memory database.
	Path               string
	CreateIfMissing    bool
	ReadOnly           bool
	WALMode            bool
	ForeignKeys        bool
	BusyTimeout        time.Duration
	MaxConnections     int
	MinConnections     int
	AcquireTimeout     time.Duration
	KeepAlive          bool
	CacheSizeKiB       string
	TempStore          string
	MmapSizeBytes      string
	SlowQueryThreshold time.Duration
}

// WriterSQLiteConfig returns the default single-writer WAL configuration for a file-backed database.
func WriterSQLiteConfig(path string) SQLiteConfig {
	return SQLiteConfig{
		Path:               path,
		CreateIfMissing:    true,
		ReadOnly:           false,
		WALMode:            true,
		ForeignKeys:        true,
		BusyTimeout:        DefaultSQLiteBusyTimeout,
		MaxConnections:     1,
		MinConnections:     1,
		AcquireTimeout:     DefaultSQLiteAcquireTimeout,
		KeepAlive:          true,
		SlowQueryThreshold: DefaultSlowQueryThreshold,
	}
}

// ReaderSQLiteConfig returns the default read-only pool configuration for a file-backed WAL database.
func ReaderSQLiteConfig(path string, maxConns int) SQLiteConfig {
	if maxConns < 1 {
		maxConns = 1
	}
	return SQLiteConfig{
		Path:               path,
		CreateIfMissing:    false,
		ReadOnly:           true,
		WALMode:            false,
		ForeignKeys:        false,
		BusyTimeout:        DefaultSQLiteBusyTimeout,
		MaxConnections:     maxConns,
		MinConnections:     maxConns,
		AcquireTimeout:     DefaultSQLiteAcquireTimeout,
		KeepAlive:          true,
		SlowQueryThreshold: DefaultSlowQueryThreshold,
	}
}

// InMemorySQLiteConfig returns a single-connection in-memory SQLite configuration.
func InMemorySQLiteConfig() SQLiteConfig {
	return SQLiteConfig{
		Path:            "",
		CreateIfMissing: true,
		ReadOnly:        false,
		WALMode:         false,
		ForeignKeys:     true,
		BusyTimeout:     DefaultSQLiteBusyTimeout,
		MaxConnections:  1,
		MinConnections:  1,
		AcquireTimeout:  DefaultSQLiteAcquireTimeout,
		KeepAlive:       true,
	}
}

// WithServerPragmas enables server-grade SQLite memory/mmap pragmas.
// Read-only pools use a smaller per-connection page cache (-4000 KiB) while sharing the 128 MiB mmap window.
func (c SQLiteConfig) WithServerPragmas() SQLiteConfig {
	if c.ReadOnly {
		c.CacheSizeKiB = DefaultSQLiteReaderCacheSizeKiB
	} else {
		c.CacheSizeKiB = DefaultSQLiteCacheSizeKiB
	}
	c.TempStore = DefaultSQLiteTempStore
	c.MmapSizeBytes = DefaultSQLiteMmapSizeBytes
	return c
}

// PostgresConfig holds tuning parameters for opening a PostgreSQL connection pool (team build only).
type PostgresConfig struct {
	URL                string
	MaxConnections     int32
	MinConnections     int32
	AcquireTimeout     time.Duration
	IdleTimeout        time.Duration
	MaxLifetime        time.Duration
	SlowQueryThreshold time.Duration
}

// NewPostgresConfig validates a postgres:// or postgresql:// URL and returns defaults.
func NewPostgresConfig(rawURL string) (PostgresConfig, error) {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, "postgres://") && !strings.HasPrefix(trimmed, "postgresql://") {
		return PostgresConfig{}, &EngineError{
			Kind: EngineErrConfig,
			Msg:  fmt.Sprintf("expected postgres:// or postgresql:// URL: %s", RedactDBURL(trimmed)),
		}
	}
	if _, err := url.Parse(trimmed); err != nil {
		return PostgresConfig{}, &EngineError{
			Kind:  EngineErrConfig,
			Msg:   fmt.Sprintf("invalid postgres URL (%s)", RedactDBURL(trimmed)),
			Cause: err,
		}
	}
	return PostgresConfig{
		URL:                trimmed,
		MaxConnections:     DefaultPostgresMaxConnections,
		MinConnections:     DefaultPostgresMinConnections,
		AcquireTimeout:     DefaultPostgresAcquireTimeout,
		IdleTimeout:        DefaultPostgresIdleTimeout,
		MaxLifetime:        DefaultPostgresMaxLifetime,
		SlowQueryThreshold: DefaultSlowQueryThreshold,
	}, nil
}

// ClampedMaxConnections returns max(1, MaxConnections).
func (c PostgresConfig) ClampedMaxConnections() int32 {
	if c.MaxConnections < 1 {
		return 1
	}
	return c.MaxConnections
}

// ClampedMinConnections returns min(max(0, MinConnections), ClampedMaxConnections()).
func (c PostgresConfig) ClampedMinConnections() int32 {
	maxC := c.ClampedMaxConnections()
	if c.MinConnections < 0 {
		return 0
	}
	if c.MinConnections > maxC {
		return maxC
	}
	return c.MinConnections
}

// String redacts embedded credentials.
func (c PostgresConfig) String() string {
	return fmt.Sprintf("PostgresConfig{URL:%q, MaxConns:%d, MinConns:%d}", RedactDBURL(c.URL), c.MaxConnections, c.MinConnections)
}

// DatabaseConfig is the top-level dual-backend database configuration.
type DatabaseConfig struct {
	Backend  Backend
	Path     string         // populated for BackendSQLite
	Postgres PostgresConfig // populated for BackendPostgres
}

// SQLiteDatabaseConfig constructs a file-backed SQLite DatabaseConfig.
func SQLiteDatabaseConfig(path string) DatabaseConfig {
	return DatabaseConfig{
		Backend: BackendSQLite,
		Path:    path,
	}
}

// ParseDatabaseURL parses sqlite:, postgres://, or postgresql:// URLs into DatabaseConfig.
func ParseDatabaseURL(rawURL string) (DatabaseConfig, error) {
	trimmed := strings.TrimSpace(rawURL)
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		pg, err := NewPostgresConfig(trimmed)
		if err != nil {
			return DatabaseConfig{}, err
		}
		return DatabaseConfig{
			Backend:  BackendPostgres,
			Postgres: pg,
		}, nil
	}
	if strings.HasPrefix(trimmed, "sqlite:") {
		p, err := ParseSQLiteURL(trimmed)
		if err != nil {
			return DatabaseConfig{}, err
		}
		return DatabaseConfig{
			Backend: BackendSQLite,
			Path:    p,
		}, nil
	}
	return DatabaseConfig{}, &EngineError{
		Kind: EngineErrConfig,
		Msg:  fmt.Sprintf("unsupported database URL scheme: %s", RedactDBURL(trimmed)),
	}
}

// String redacts credentials for safe diagnostic output.
func (c DatabaseConfig) String() string {
	if c.Backend == BackendPostgres {
		return fmt.Sprintf("DatabaseConfig{Backend:postgres, %s}", c.Postgres.String())
	}
	return fmt.Sprintf("DatabaseConfig{Backend:sqlite, Path:%q}", c.Path)
}
