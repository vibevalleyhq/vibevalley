package storesql

import (
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/kit/db"
)

// DbErrorKind classifies opaque persistence errors exposed by internal/storesql.
type DbErrorKind uint8

const (
	DbErrInternal DbErrorKind = iota
	DbErrNotFound
	DbErrRevisionConflict
	DbErrSchemaMismatch
	DbErrRefused
)

// DbError is the opaque error type returned by Database and Service methods so callers
// outside internal/storesql never depend on database/sql or SQLite/PG driver internals.
type DbError struct {
	Kind           DbErrorKind
	Msg            string
	Cause          error
	SchemaReport   *db.SchemaMismatchReport
	ConflictEntity string
	ConflictID     string
	ExpectedRev    int64
	ActualRev      *int64
}

func (e *DbError) Error() string {
	if e.SchemaReport != nil {
		return e.SchemaReport.Error()
	}
	if e.Kind == DbErrRevisionConflict {
		actual := "none"
		if e.ActualRev != nil {
			actual = fmt.Sprintf("%d", *e.ActualRev)
		}
		return fmt.Sprintf("%s %s revision conflict: expected %d, actual %s", e.ConflictEntity, e.ConflictID, e.ExpectedRev, actual)
	}
	if e.Cause != nil && e.Msg != "" {
		return fmt.Sprintf("%s: %v", e.Msg, e.Cause)
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return e.Msg
}

func (e *DbError) Unwrap() error { return e.Cause }

func wrapErr(msg string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*DbError](err); ok {
		return err
	}
	if rc, ok := errors.AsType[*db.RevisionConflictError](err); ok {
		return &DbError{
			Kind:           DbErrRevisionConflict,
			ConflictEntity: rc.Table,
			ConflictID:     rc.ID,
			ExpectedRev:    rc.Expected,
			ActualRev:      rc.Actual,
			Cause:          err,
		}
	}
	if db.IsNotFound(err) {
		return &DbError{Kind: DbErrNotFound, Msg: msg, Cause: err}
	}
	return &DbError{Kind: DbErrInternal, Msg: msg, Cause: err}
}

func errCustom(msg string) *DbError {
	return &DbError{Kind: DbErrInternal, Msg: msg}
}

func errNotFound(msg string) *DbError {
	return &DbError{Kind: DbErrNotFound, Msg: msg}
}

func errRefused(msg string) *DbError {
	return &DbError{Kind: DbErrRefused, Msg: msg}
}

func errSchemaMismatch(report *db.SchemaMismatchReport) *DbError {
	return &DbError{Kind: DbErrSchemaMismatch, SchemaReport: report}
}

// SchemaMismatch extracts the SchemaMismatchReport from err if present.
func SchemaMismatch(err error) *db.SchemaMismatchReport {
	var de *DbError
	if errors.As(err, &de) && de.SchemaReport != nil {
		return de.SchemaReport
	}
	if rep, ok := errors.AsType[*db.SchemaMismatchReport](err); ok {
		return rep
	}
	return nil
}

// IsSchemaMismatch reports whether err is a startup schema verification failure.
func IsSchemaMismatch(err error) bool { return SchemaMismatch(err) != nil }

// IsRevisionConflict reports whether err is an optimistic-locking CAS revision conflict.
func IsRevisionConflict(err error) bool {
	var de *DbError
	if errors.As(err, &de) && de.Kind == DbErrRevisionConflict {
		return true
	}
	return db.IsRevisionConflict(err)
}

// IsNotFound reports whether err represents a missing row or entity.
func IsNotFound(err error) bool {
	var de *DbError
	if errors.As(err, &de) && de.Kind == DbErrNotFound {
		return true
	}
	return db.IsNotFound(err)
}

// IsRefused reports whether err is a domain refusal (e.g. note move cycle).
func IsRefused(err error) bool {
	var de *DbError
	return errors.As(err, &de) && de.Kind == DbErrRefused
}

// IsUniqueViolation reports whether err is a SQL unique/PK violation.
func IsUniqueViolation(err error) bool { return db.IsUniqueViolation(err) }

// IsFKViolation reports whether err is a SQL foreign key constraint violation.
func IsFKViolation(err error) bool { return db.IsForeignKeyViolation(err) }
