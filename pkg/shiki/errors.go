package shiki

import (
	"errors"
	"fmt"
)

// Sentinel errors for errors.Is checks.
var (
	errMissingTheme = errors.New("shiki: theme not found")
	errInvalidTheme = errors.New("shiki: invalid theme")
	errInvalidColor = errors.New("shiki: invalid hex color")
	errTokenize     = errors.New("shiki: tokenization failed")
)

// ErrorKind classifies structured Shiki errors.
type errorKind uint8

const (
	errKindMissingTheme errorKind = iota
	errKindInvalidTheme
	errKindInvalidColor
	errKindTokenize
)

// Error is the typed error returned by kit/shiki operations.
type intError struct {
	Kind   errorKind
	Detail string
	Cause  error
}

// Error implements error.
func (e *intError) Error() string {
	base := "shiki error"
	switch e.Kind {
	case errKindMissingTheme:
		base = "shiki: missing theme"
	case errKindInvalidTheme:
		base = "shiki: invalid theme"
	case errKindInvalidColor:
		base = "shiki: invalid color"
	case errKindTokenize:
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
func (e *intError) Unwrap() error {
	if e.Cause != nil {
		return e.Cause
	}
	return e.sentinel()
}

// Is supports matching against package sentinel errors even when Cause is also set.
func (e *intError) Is(target error) bool {
	return target == e.sentinel()
}

func (e *intError) sentinel() error {
	switch e.Kind {
	case errKindMissingTheme:
		return errMissingTheme
	case errKindInvalidTheme:
		return errInvalidTheme
	case errKindInvalidColor:
		return errInvalidColor
	case errKindTokenize:
		return errTokenize
	default:
		return nil
	}
}
