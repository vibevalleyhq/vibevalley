// Package vfs provides fast .gitignore-aware parallel directory walking and
// directory listing. Zero internal/* dependencies; compiles with CGO_ENABLED=0.
package vfs

import "fmt"

// ErrorKind classifies filesystem errors.
type ErrorKind uint8

const (
	ErrIO ErrorKind = iota
)

// Error represents a vfs operation failure.
type Error struct {
	Kind  ErrorKind
	Msg   string
	Cause error
}

func (e *Error) Error() string {
	if e.Kind == ErrIO {
		return fmt.Sprintf("io: %s", e.Msg)
	}
	return e.Msg
}

func (e *Error) Unwrap() error { return e.Cause }

func ioErr(path string, err any) error {
	cause, _ := err.(error)
	return &Error{Kind: ErrIO, Msg: fmt.Sprintf("%s: %v", path, err), Cause: cause}
}

// EntryKind classifies a directory entry.
type EntryKind uint8

const (
	EntryDir EntryKind = iota
	EntryFile
	EntrySymlink
)

// Entry represents a single child entry returned by ListDir.
type Entry struct {
	Path    string
	Name    string
	Kind    EntryKind
	Ignored bool
	Hidden  bool
}
