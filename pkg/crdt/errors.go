package crdt

import "fmt"

// ErrorKind classifies errors returned by the CRDT engine.
type errorKind uint8

const (
	errEncoding errorKind = iota + 1
	errCursor
	errNotFound
	errShallowHistory
	errCycle
	errInvalidArg
)

// Error is a typed error returned by kit/crdt operations.
type intError struct {
	Kind errorKind
	Msg  string
}

func (e *intError) Error() string {
	return e.Msg
}

func newErr(kind errorKind, format string, args ...any) error {
	return &intError{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

// IsKind reports whether err is a *crdt.Error of the given kind.
func isKind(err error, kind errorKind) bool {
	if err == nil {
		return false
	}
	ce, ok := err.(*intError)
	return ok && ce.Kind == kind
}
