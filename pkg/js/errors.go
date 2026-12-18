package js

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/syntax"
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
	je, ok := errors.AsType[*Error](err)
	return ok && je.Kind == kind
}

type interruptSignal struct {
	kind ErrorKind
	msg  string
}

func (s interruptSignal) String() string { return s.msg }

var reStackLineCol = regexp.MustCompile(`:(\d+):(\d+)`)

func classifyError(err error) *Error {
	if err == nil {
		return nil
	}
	if existing, ok := errors.AsType[*Error](err); ok {
		return existing
	}
	if errors.Is(err, moejs.ErrMemoryLimit) {
		return &Error{Kind: ErrMemoryLimit, Message: err.Error(), Cause: err}
	}
	if interrupted, ok := errors.AsType[*moejs.InterruptedError](err); ok {
		if sig, ok := interrupted.Value.(interruptSignal); ok {
			return &Error{Kind: sig.kind, Message: sig.msg, Cause: err}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return &Error{Kind: ErrTimeout, Message: "script timeout", Cause: err}
		}
		if errors.Is(err, context.Canceled) {
			return &Error{Kind: ErrCancelled, Message: "execution cancelled", Cause: err}
		}
		if _, ok := interrupted.Value.(*moejs.MemoryLimitError); ok {
			return &Error{Kind: ErrMemoryLimit, Message: interrupted.Error(), Cause: err}
		}
		msg := fmt.Sprint(interrupted.Value)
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

	if synErr, ok := errors.AsType[*moejs.SyntaxError](err); ok {
		return &Error{
			Kind:    ErrSyntax,
			Message: synErr.Message,
			Line:    synErr.Line,
			Col:     synErr.Column,
			Cause:   err,
		}
	}
	if parseErr, ok := errors.AsType[*syntax.Error](err); ok {
		return &Error{
			Kind:    ErrSyntax,
			Message: parseErr.Message(),
			Line:    parseErr.Line,
			Col:     parseErr.Col,
			Cause:   err,
		}
	}

	if jsEx, ok := errors.AsType[*moejs.Exception](err); ok {
		msg := jsEx.Error()
		line, col := extractStackLocation(jsEx.Stack)
		return classifyMessage(msg, line, col, err)
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: ErrTimeout, Message: "script timeout", Cause: err}
	}
	if errors.Is(err, context.Canceled) {
		return &Error{Kind: ErrCancelled, Message: "execution cancelled", Cause: err}
	}

	return classifyMessage(err.Error(), 0, 0, err)
}

func extractStackLocation(stack string) (int, int) {
	if stack == "" {
		return 0, 0
	}
	m := reStackLineCol.FindStringSubmatch(stack)
	if len(m) != 3 {
		return 0, 0
	}
	line, _ := strconv.Atoi(m[1])
	col, _ := strconv.Atoi(m[2])
	return line, col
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
