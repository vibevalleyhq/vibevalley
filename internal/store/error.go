package store

import (
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/db"
)

// DbErrorKind classifies opaque persistence errors exposed by internal/store.
type dbErrorKind uint8

const (
	dbErrInternal dbErrorKind = iota
	dbErrNotFound
	dbErrRevisionConflict
	dbErrSchemaMismatch
	dbErrRefused
)

// DbError is the opaque error type returned by Database and Service methods so callers
// outside internal/storesql never depend on database/sql or SQLite/PG driver internals.
type dbError struct {
	Kind           dbErrorKind
	Msg            string
	Cause          error
	schemaReport   *db.SchemaMismatchReport
	ConflictEntity string
	ConflictID     string
	ExpectedRev    int64
	ActualRev      *int64
}

func (e *dbError) Error() string {
	if e.schemaReport != nil {
		return e.schemaReport.Error()
	}
	if e.Kind == dbErrRevisionConflict {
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

func (e *dbError) Unwrap() error { return e.Cause }

func wrapErr(msg string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*dbError](err); ok {
		return err
	}
	if rc, ok := errors.AsType[*db.RevisionConflictError](err); ok {
		return &dbError{
			Kind:           dbErrRevisionConflict,
			ConflictEntity: rc.Table,
			ConflictID:     rc.ID,
			ExpectedRev:    rc.Expected,
			ActualRev:      rc.Actual,
			Cause:          err,
		}
	}
	if db.IsNotFound(err) {
		return &dbError{Kind: dbErrNotFound, Msg: msg, Cause: err}
	}
	return &dbError{Kind: dbErrInternal, Msg: msg, Cause: err}
}

func errCustom(msg string) *dbError {
	return &dbError{Kind: dbErrInternal, Msg: msg}
}

func errNotFound(msg string) *dbError {
	return &dbError{Kind: dbErrNotFound, Msg: msg}
}

func errRefused(msg string) *dbError {
	return &dbError{Kind: dbErrRefused, Msg: msg}
}

func errSchemaMismatch(report *db.SchemaMismatchReport) *dbError {
	return &dbError{Kind: dbErrSchemaMismatch, schemaReport: report}
}

func schemaMismatch(err error) *db.SchemaMismatchReport {
	var de *dbError
	if errors.As(err, &de) && de.schemaReport != nil {
		return de.schemaReport
	}
	if rep, ok := errors.AsType[*db.SchemaMismatchReport](err); ok {
		return rep
	}
	return nil
}

// SchemaMismatchMessage returns the formatted schema mismatch error text when err
// reports missing/incompatible tables or columns.
func schemaMismatchMessageImpl(err error) (string, bool) {
	rep := schemaMismatch(err)
	if rep == nil {
		return "", false
	}
	return rep.Error(), true
}

// IsRevisionConflict reports whether err is an optimistic-locking CAS revision conflict.
func isRevisionConflict(err error) bool {
	var de *dbError
	if errors.As(err, &de) && de.Kind == dbErrRevisionConflict {
		return true
	}
	return db.IsRevisionConflict(err)
}

// IsNotFound reports whether err represents a missing row or entity.
func isNotFoundImpl(err error) bool {
	var de *dbError
	if errors.As(err, &de) && de.Kind == dbErrNotFound {
		return true
	}
	return db.IsNotFound(err)
}

// IsRefused reports whether err is a domain refusal (e.g. note move cycle).
func isRefused(err error) bool {
	var de *dbError
	return errors.As(err, &de) && de.Kind == dbErrRefused
}
