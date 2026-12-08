package shiki

import (
	"errors"
	"fmt"
)

// Sentinel errors for errors.Is checks.
var (
	ErrMissingTheme = errors.New("shiki: theme not found")
	ErrInvalidTheme = errors.New("shiki: invalid theme")
	ErrInvalidColor = errors.New("shiki: invalid hex color")
	ErrTokenize     = errors.New("shiki: tokenization failed")
)

// ErrorKind classifies structured Shiki errors.
type ErrorKind uint8

const (
	ErrKindMissingTheme ErrorKind = iota
	ErrKindInvalidTheme
	ErrKindInvalidColor
	ErrKindTokenize
)

// Error is the typed error returned by kit/shiki operations.
type Error struct {
	Kind   ErrorKind
	Detail string
	Cause  error
}

// Error implements error.
func (e *Error) Error() string {
	base := "shiki error"
	switch e.Kind {
	case ErrKindMissingTheme:
		base = "shiki: missing theme"
	case ErrKindInvalidTheme:
		base = "shiki: invalid theme"
	case ErrKindInvalidColor:
		base = "shiki: invalid color"
	case ErrKindTokenize:
		base = "shiki: tokenize"
	}
	if e.Detail != "" && e.Cause != nil {
		return fmt.Sprintf("%s (%s): %v", base, e.Detail, e.Cause)
	}
	if e.Detail != "" {
		return fmt.Sprintf("%s: %s", base, e.Detail)
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", base, e.Cause)
	}
	return base
}

// Unwrap returns the underlying sentinel or cause error for errors.Is / errors.As.
func (e *Error) Unwrap() error {
	if e.Cause != nil {
		return e.Cause
	}
	return e.sentinel()
}

// Is supports matching against package sentinel errors even when Cause is also set.
func (e *Error) Is(target error) bool {
	return target == e.sentinel()
}

func (e *Error) sentinel() error {
	switch e.Kind {
	case ErrKindMissingTheme:
		return ErrMissingTheme
	case ErrKindInvalidTheme:
		return ErrInvalidTheme
	case ErrKindInvalidColor:
		return ErrInvalidColor
	case ErrKindTokenize:
		return ErrTokenize
	default:
		return nil
	}
}
