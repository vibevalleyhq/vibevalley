package crdt

import "fmt"

// ErrorKind classifies errors returned by the CRDT engine.
type ErrorKind uint8

const (
	ErrEncoding ErrorKind = iota + 1
	ErrCursor
	ErrNotFound
	ErrShallowHistory
	ErrCycle
	ErrInvalidArg
)

// Error is a typed error returned by kit/crdt operations.
type Error struct {
	Kind ErrorKind
	Msg  string
}

func (e *Error) Error() string {
	return e.Msg
}

func newErr(kind ErrorKind, format string, args ...any) error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

// IsKind reports whether err is a *crdt.Error of the given kind.
func IsKind(err error, kind ErrorKind) bool {
	if err == nil {
		return false
	}
	ce, ok := err.(*Error)
	return ok && ce.Kind == kind
}
