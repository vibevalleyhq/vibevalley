package db

import (
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

// DefaultSlowQueryThreshold is the latency threshold above which a query is logged at WARN level.
const DefaultSlowQueryThreshold = 50 * time.Millisecond

// QueryStatsSnapshot is a point-in-time snapshot of database query latency counters and histogram buckets.
type QueryStatsSnapshot struct {
	TotalQueries uint64
	SlowQueries  uint64
	TotalMicros  uint64
	MaxMicros    uint64
	Lt1ms        uint64
	Ms1To5       uint64
	Ms5To20      uint64
	Ms20To50     uint64
	Ge50ms       uint64
}

// QueryMetrics is a lock-free atomic database query counter and latency histogram.
type QueryMetrics struct {
	slowThresholdMicros atomic.Uint64
	totalQueries        atomic.Uint64
	slowQueries         atomic.Uint64
	totalMicros         atomic.Uint64
	maxMicros           atomic.Uint64
	lt1ms               atomic.Uint64
	ms1To5              atomic.Uint64
	ms5To20             atomic.Uint64
	ms20To50            atomic.Uint64
	ge50ms              atomic.Uint64
	logger              *slog.Logger
}

// NewQueryMetrics creates a QueryMetrics tracker with the specified slow-query threshold.
func NewQueryMetrics(slowThreshold time.Duration) *QueryMetrics {
	m := &QueryMetrics{}
	m.SetSlowThreshold(slowThreshold)
	return m
}

// SetLogger overrides the slog.Logger used for slow-query warnings.
func (m *QueryMetrics) SetLogger(l *slog.Logger) {
	m.logger = l
}

// SlowThreshold returns the current slow-query threshold.
func (m *QueryMetrics) SlowThreshold() time.Duration {
	return time.Duration(m.slowThresholdMicros.Load()) * time.Microsecond
}

// SetSlowThreshold updates the slow-query threshold atomically.
func (m *QueryMetrics) SetSlowThreshold(d time.Duration) {
	if d <= 0 {
		m.slowThresholdMicros.Store(0)
		return
	}
	m.slowThresholdMicros.Store(uint64(d.Microseconds()))
}

// Record logs a completed query's duration into the lock-free histogram and emits a
// redacted slow-query warning when elapsed >= SlowThreshold (if threshold > 0).
func (m *QueryMetrics) Record(op string, sqlHint string, elapsed time.Duration) {
	if m == nil {
		return
	}
	micros := uint64(0)
	if elapsed > 0 {
		micros = uint64(elapsed.Microseconds())
	}
	m.totalQueries.Add(1)
	m.totalMicros.Add(micros)

	for {
		cur := m.maxMicros.Load()
		if micros <= cur || m.maxMicros.CompareAndSwap(cur, micros) {
			break
		}
	}

	switch {
	case micros < 1_000:
		m.lt1ms.Add(1)
	case micros < 5_000:
		m.ms1To5.Add(1)
	case micros < 20_000:
		m.ms5To20.Add(1)
	case micros < 50_000:
		m.ms20To50.Add(1)
	default:
		m.ge50ms.Add(1)
	}

	thresh := m.slowThresholdMicros.Load()
	if thresh > 0 && micros >= thresh {
		m.slowQueries.Add(1)
		logger := m.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("slow database query",
			slog.String("op", op),
			slog.Float64("elapsed_ms", float64(elapsed.Nanoseconds())/1e6),
			slog.Float64("threshold_ms", float64(thresh)/1000.0),
			slog.String("sql", RedactSQLLiterals(sqlHint)),
		)
	}
}

// Snapshot returns a point-in-time copy of all counters.
func (m *QueryMetrics) Snapshot() QueryStatsSnapshot {
	if m == nil {
		return QueryStatsSnapshot{}
	}
	return QueryStatsSnapshot{
		TotalQueries: m.totalQueries.Load(),
		SlowQueries:  m.slowQueries.Load(),
		TotalMicros:  m.totalMicros.Load(),
		MaxMicros:    m.maxMicros.Load(),
		Lt1ms:        m.lt1ms.Load(),
		Ms1To5:       m.ms1To5.Load(),
		Ms5To20:      m.ms5To20.Load(),
		Ms20To50:     m.ms20To50.Load(),
		Ge50ms:       m.ge50ms.Load(),
	}
}

// RedactSQLLiterals strips single-quoted string literals and standalone numeric literals
// from a SQL string while preserving identifiers containing digits (e.g. col_2).
func RedactSQLLiterals(sql string) string {
	var out strings.Builder
	out.Grow(len(sql))
	runes := []rune(sql)
	n := len(runes)
	prevIdent := false

	for i := 0; i < n; i++ {
		ch := runes[i]
		if ch == '\'' {
			out.WriteByte('?')
			i++
			for i < n {
				if runes[i] == '\'' {
					if i+1 < n && runes[i+1] == '\'' {
						i += 2
						continue
					}
					break
				}
				i++
			}
			prevIdent = false
			continue
		}
		if ch >= '0' && ch <= '9' && !prevIdent {
			out.WriteByte('?')
			for i+1 < n && ((runes[i+1] >= '0' && runes[i+1] <= '9') || runes[i+1] == '.') {
				i++
			}
			prevIdent = false
			continue
		}
		if unicode.IsSpace(ch) {
			if out.Len() > 0 && out.String()[out.Len()-1] != ' ' {
				out.WriteByte(' ')
			}
			prevIdent = false
			continue
		}
		prevIdent = (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '$'
		out.WriteRune(ch)
	}

	return strings.TrimSpace(out.String())
}
