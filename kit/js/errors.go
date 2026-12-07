package js

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

// ErrorKind classifies sandbox execution failures cleanly for callers.
type ErrorKind string

const (
	ErrSyntax        ErrorKind = "syntax"
	ErrTimeout       ErrorKind = "timeout"
	ErrCancelled     ErrorKind = "cancelled"
	ErrQuotaExceeded ErrorKind = "quota_exceeded"
	ErrStepQuota     ErrorKind = "step_quota"
	ErrVariableQuota ErrorKind = "variable_quota"
	ErrMemoryLimit   ErrorKind = "memory_limit"
	ErrStackOverflow ErrorKind = "stack_overflow"
	ErrSecurity      ErrorKind = "security"
	ErrRuntime       ErrorKind = "runtime"
)

// Error is a structured error returned by Sandbox operations.
type Error struct {
	Kind    ErrorKind
	Message string
	Line    int
	Col     int
	Cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Line > 0 {
		if e.Col > 0 {
			return fmt.Sprintf("js %s (line %d, col %d): %s", e.Kind, e.Line, e.Col, e.Message)
		}
		return fmt.Sprintf("js %s (line %d): %s", e.Kind, e.Line, e.Message)
	}
	return fmt.Sprintf("js %s: %s", e.Kind, e.Message)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// IsKind reports whether err (or any wrapped error) is a *js.Error with kind.
func IsKind(err error, kind ErrorKind) bool {
	var je *Error
	return errors.As(err, &je) && je.Kind == kind
}

type interruptSignal struct {
	kind ErrorKind
	msg  string
}

func (s interruptSignal) String() string { return s.msg }

func classifyError(err error) *Error {
	if err == nil {
		return nil
	}
	var existing *Error
	if errors.As(err, &existing) {
		return existing
	}

	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if sig, ok := interrupted.Value().(interruptSignal); ok {
			return &Error{Kind: sig.kind, Message: sig.msg, Cause: err}
		}
		msg := fmt.Sprint(interrupted.Value())
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "cancel") {
			return &Error{Kind: ErrCancelled, Message: msg, Cause: err}
		}
		if strings.Contains(lower, "step") {
			return &Error{Kind: ErrStepQuota, Message: msg, Cause: err}
		}
		if strings.Contains(lower, "memory") || strings.Contains(lower, "quota") {
			return &Error{Kind: ErrQuotaExceeded, Message: msg, Cause: err}
		}
		return &Error{Kind: ErrTimeout, Message: msg, Cause: err}
	}

	var syntaxErr *goja.CompilerSyntaxError
	if errors.As(err, &syntaxErr) {
		return &Error{
			Kind:    ErrSyntax,
			Message: syntaxErr.Message,
			Line:    syntaxErr.File.Position(syntaxErr.Offset).Line,
			Col:     syntaxErr.File.Position(syntaxErr.Offset).Column,
			Cause:   err,
		}
	}

	var parseErrList parser.ErrorList
	if errors.As(err, &parseErrList) && len(parseErrList) > 0 {
		first := parseErrList[0]
		var line, col int
		if first.File != nil {
			pos := first.File.Position(first.Offset)
			line, col = pos.Line, pos.Column
		}
		return &Error{
			Kind:    ErrSyntax,
			Message: first.Message,
			Line:    line,
			Col:     col,
			Cause:   err,
		}
	}

	var jsEx *goja.Exception
	if errors.As(err, &jsEx) {
		msg := jsEx.Value().String()
		line, col := extractExceptionLocation(jsEx)
		return classifyMessage(msg, line, col, err)
	}

	var stackErr *goja.StackOverflowError
	if errors.As(err, &stackErr) {
		return &Error{Kind: ErrStackOverflow, Message: stackErr.Error(), Cause: err}
	}

	return classifyMessage(err.Error(), 0, 0, err)
}

func extractExceptionLocation(ex *goja.Exception) (int, int) {
	if ex == nil {
		return 0, 0
	}
	frames := ex.Stack()
	if len(frames) == 0 {
		return 0, 0
	}
	pos := frames[0].Position()
	return pos.Line, pos.Column
}

func classifyMessage(msg string, line, col int, cause error) *Error {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "execution cancelled"):
		return &Error{Kind: ErrCancelled, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "script timeout") || strings.Contains(lower, "timed out"):
		return &Error{Kind: ErrTimeout, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "step quota exceeded"):
		return &Error{Kind: ErrStepQuota, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "variable limit"):
		return &Error{Kind: ErrVariableQuota, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "maximum call stack") || strings.Contains(lower, "stack overflow"):
		return &Error{Kind: ErrStackOverflow, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "memory") || strings.Contains(lower, "out of memory"):
		return &Error{Kind: ErrMemoryLimit, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "script quota exceeded"):
		return &Error{Kind: ErrQuotaExceeded, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "syntaxerror") || strings.Contains(lower, "unexpected token"):
		return &Error{Kind: ErrSyntax, Message: msg, Line: line, Col: col, Cause: cause}
	case strings.Contains(lower, "module imports are disabled") || strings.Contains(lower, "ambient io"):
		return &Error{Kind: ErrSecurity, Message: msg, Line: line, Col: col, Cause: cause}
	default:
		return &Error{Kind: ErrRuntime, Message: msg, Line: line, Col: col, Cause: cause}
	}
}
