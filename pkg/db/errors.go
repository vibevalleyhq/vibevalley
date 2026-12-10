package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors for kit/db operations.
var (
	ErrRowNotFound    = errors.New("db: row not found")
	ErrTeamNotEnabled = errors.New("db: PostgreSQL requires building with -tags team")
)

// EngineErrorKind classifies pool/configuration errors.
type EngineErrorKind uint8

const (
	EngineErrConfig EngineErrorKind = iota
	EngineErrIO
	EngineErrDriver
)

// EngineError represents an error configuring or opening a SQL connection pool.
type EngineError struct {
	Kind  EngineErrorKind
	Msg   string
	Cause error
}

func (e *EngineError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("db engine error: %s: %v", e.Msg, e.Cause)
	}
	return fmt.Sprintf("db engine error: %s", e.Msg)
}

func (e *EngineError) Unwrap() error { return e.Cause }

// RevisionConflictError is returned by optimistic-locking CAS updates when the expected
// revision did not match the row's current revision (or the row was deleted).
type RevisionConflictError struct {
	Table    string
	ID       string
	Expected int64
	Actual   *int64
}

func (e *RevisionConflictError) Error() string {
	actual := "none"
	if e.Actual != nil {
		actual = fmt.Sprintf("%d", *e.Actual)
	}
	if e.ID != "" {
		return fmt.Sprintf("%s %s revision conflict: expected %d, actual %s", e.Table, e.ID, e.Expected, actual)
	}
	return fmt.Sprintf("%s revision conflict: expected %d, actual %s", e.Table, e.Expected, actual)
}

// BuildError represents an invalid SQL query builder construction.
type BuildError struct {
	Msg string
}

func (e *BuildError) Error() string { return "db query build error: " + e.Msg }

// CodecError represents a column value encoding/decoding failure.
type CodecError struct {
	Msg   string
	Cause error
}

func (e *CodecError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("db codec error: %s: %v", e.Msg, e.Cause)
	}
	return "db codec error: " + e.Msg
}

func (e *CodecError) Unwrap() error { return e.Cause }

// OutboxError represents an error in SqlOutbox operations.
type OutboxError struct {
	InvalidTable bool
	Msg          string
	Cause        error
}

func (e *OutboxError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("outbox error: %s: %v", e.Msg, e.Cause)
	}
	return "outbox error: " + e.Msg
}

func (e *OutboxError) Unwrap() error { return e.Cause }

// SeqError represents an error in SeqAllocator operations.
type SeqError struct {
	InvalidTable bool
	Msg          string
	Cause        error
}

func (e *SeqError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("seq allocator error: %s: %v", e.Msg, e.Cause)
	}
	return "seq allocator error: " + e.Msg
}

func (e *SeqError) Unwrap() error { return e.Cause }

// IsNotFound reports whether err represents a missing row.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrRowNotFound) || errors.Is(err, sql.ErrNoRows)
}

// IsRevisionConflict reports whether err is a RevisionConflictError.
func IsRevisionConflict(err error) bool {
	var rc *RevisionConflictError
	return errors.As(err, &rc)
}

// sqlStateProvider matches pgconn.PgError without importing pgx in non-team builds.
type sqlStateProvider interface {
	SQLState() string
}

// sqliteCodeProvider matches modernc.org/sqlite.Error without hard-coupling error checks.
type sqliteCodeProvider interface {
	Code() int
}

const (
	sqliteConstraintUnique     = 2067 // SQLITE_CONSTRAINT_UNIQUE
	sqliteConstraintPrimaryKey = 1555 // SQLITE_CONSTRAINT_PRIMARYKEY
	sqliteConstraintForeignKey = 787  // SQLITE_CONSTRAINT_FOREIGNKEY
	sqliteBusy                 = 5    // SQLITE_BUSY
	sqliteLocked               = 6    // SQLITE_LOCKED
)

// IsUniqueViolation reports whether err represents a SQLite or PostgreSQL unique/PK constraint violation.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var pg sqlStateProvider
	if errors.As(err, &pg) && pg.SQLState() == "23505" {
		return true
	}
	var sq sqliteCodeProvider
	if errors.As(err, &sq) {
		code := sq.Code()
		if code == sqliteConstraintUnique || code == sqliteConstraintPrimaryKey {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "primary key constraint failed") ||
		strings.Contains(msg, "duplicate key value violates unique constraint")
}

// IsForeignKeyViolation reports whether err represents a SQLite or PostgreSQL foreign key violation.
func IsForeignKeyViolation(err error) bool {
	if err == nil {
		return false
	}
	var pg sqlStateProvider
	if errors.As(err, &pg) && pg.SQLState() == "23503" {
		return true
	}
	var sq sqliteCodeProvider
	if errors.As(err, &sq) && sq.Code() == sqliteConstraintForeignKey {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "foreign key constraint failed") ||
		strings.Contains(msg, "violates foreign key constraint")
}

// IsBusyOrLocked reports whether err represents a transient SQLite BUSY/LOCKED or Postgres serialization failure.
func IsBusyOrLocked(err error) bool {
	if err == nil {
		return false
	}
	var pg sqlStateProvider
	if errors.As(err, &pg) {
		st := pg.SQLState()
		if st == "40001" || st == "40P01" {
			return true
		}
	}
	var sq sqliteCodeProvider
	if errors.As(err, &sq) {
		base := sq.Code() & 0xff
		if base == sqliteBusy || base == sqliteLocked {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "database table is locked") || strings.Contains(msg, "sqlite_busy")
}
