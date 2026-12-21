package genui

import "fmt"

// ErrorCode identifies the machine-readable GenUI error variant.
type ErrorCode string

const (
	ErrCodeExprParse               ErrorCode = "expr_parse"
	ErrCodeUnknownFunction         ErrorCode = "unknown_function"
	ErrCodeArityMismatch           ErrorCode = "arity_mismatch"
	ErrCodeUndefinedVariable       ErrorCode = "undefined_variable"
	ErrCodeTypeMismatch            ErrorCode = "type_mismatch"
	ErrCodeDivisionByZero          ErrorCode = "division_by_zero"
	ErrCodeNonFiniteResult         ErrorCode = "non_finite_result"
	ErrCodeStepLimitExceeded       ErrorCode = "step_limit_exceeded"
	ErrCodeDepthLimitExceeded      ErrorCode = "depth_limit_exceeded"
	ErrCodeCollectionLimitExceeded ErrorCode = "collection_limit_exceeded"
	ErrCodeStringLimitExceeded     ErrorCode = "string_limit_exceeded"
	ErrCodeInvalidRange            ErrorCode = "invalid_range"
	ErrCodeUnknownFormat           ErrorCode = "unknown_format"
	ErrCodeNodeNotFound            ErrorCode = "node_not_found"
	ErrCodeNotAContainer           ErrorCode = "not_a_container"
	ErrCodeTabNotFound             ErrorCode = "tab_not_found"
	ErrCodeCycleDetected           ErrorCode = "cycle_detected"
	ErrCodeInvalidNodeProp         ErrorCode = "invalid_node_prop"
	ErrCodeNodeLimitExceeded       ErrorCode = "node_limit_exceeded"
)

// GenUiError represents a structured error produced by the GenUI expression or runtime engine.
type GenUiError struct {
	Code     ErrorCode `json:"code"`
	Pos      int       `json:"pos,omitempty"`
	Message  string    `json:"message,omitempty"`
	Name     string    `json:"name,omitempty"`
	Function string    `json:"function,omitempty"`
	Expected string    `json:"expected,omitempty"`
	Actual   string    `json:"actual,omitempty"`
	ActualN  int       `json:"actual_count,omitempty"`
	Context  string    `json:"context,omitempty"`
	Limit    int       `json:"limit,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	ID       string    `json:"id,omitempty"`
	NodeID   string    `json:"node_id,omitempty"`
	TabID    string    `json:"tab_id,omitempty"`
}

// Error formats the error message for diagnostics.
func (e *GenUiError) Error() string {
	switch e.Code {
	case ErrCodeExprParse:
		return fmt.Sprintf("expression parse error at byte %d: %s", e.Pos, e.Message)
	case ErrCodeUnknownFunction:
		return fmt.Sprintf("unknown function `%s`", e.Name)
	case ErrCodeArityMismatch:
		return fmt.Sprintf("invalid argument count for `%s`: expected %s, got %d", e.Function, e.Expected, e.ActualN)
	case ErrCodeUndefinedVariable:
		return fmt.Sprintf("undefined state variable `%s`", e.Name)
	case ErrCodeTypeMismatch:
		return fmt.Sprintf("type mismatch in %s: expected %s, got %s", e.Context, e.Expected, e.Actual)
	case ErrCodeDivisionByZero:
		return "division by zero"
	case ErrCodeNonFiniteResult:
		return fmt.Sprintf("non-finite numeric result in %s", e.Context)
	case ErrCodeStepLimitExceeded:
		return fmt.Sprintf("evaluation step limit (%d) exceeded", e.Limit)
	case ErrCodeDepthLimitExceeded:
		return fmt.Sprintf("nesting depth limit (%d) exceeded", e.Limit)
	case ErrCodeCollectionLimitExceeded:
		return fmt.Sprintf("collection length limit (%d) exceeded", e.Limit)
	case ErrCodeStringLimitExceeded:
		return fmt.Sprintf("string length limit (%d) exceeded", e.Limit)
	case ErrCodeInvalidRange:
		return fmt.Sprintf("invalid range step: %s", e.Message)
	case ErrCodeUnknownFormat:
		return fmt.Sprintf("unknown format kind `%s`", e.Kind)
	case ErrCodeNodeNotFound:
		return fmt.Sprintf("node `%s` not found", e.ID)
	case ErrCodeNotAContainer:
		return fmt.Sprintf("node `%s` is `%s`, which cannot hold child nodes", e.ID, e.Kind)
	case ErrCodeTabNotFound:
		return fmt.Sprintf("tab `%s` not found in tabs node `%s`", e.TabID, e.NodeID)
	case ErrCodeCycleDetected:
		return fmt.Sprintf("cycle detected involving node `%s`", e.NodeID)
	case ErrCodeInvalidNodeProp:
		return fmt.Sprintf("invalid property on node `%s`: %s", e.ID, e.Message)
	case ErrCodeNodeLimitExceeded:
		return fmt.Sprintf("node count limit (%d) exceeded", e.Limit)
	default:
		return string(e.Code)
	}
}
