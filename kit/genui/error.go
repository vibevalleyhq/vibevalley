package genui

import (
	"fmt"
)

// ErrorCode identifies the machine-readable GenUI error variant matching Rust serde snake_case tags.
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
	ErrCodeInvalidPatchJSON        ErrorCode = "invalid_patch_json"
	ErrCodeLineTooLong             ErrorCode = "line_too_long"
	ErrCodePatchLimitExceeded      ErrorCode = "patch_limit_exceeded"
	ErrCodeStreamAlreadyComplete   ErrorCode = "stream_already_complete"
	ErrCodeNodeNotFound            ErrorCode = "node_not_found"
	ErrCodeNotAContainer           ErrorCode = "not_a_container"
	ErrCodeTabNotFound             ErrorCode = "tab_not_found"
	ErrCodeNodeKindMismatch        ErrorCode = "node_kind_mismatch"
	ErrCodeChildIDMismatch         ErrorCode = "child_id_mismatch"
	ErrCodeCycleDetected           ErrorCode = "cycle_detected"
	ErrCodeInvalidNodeProp         ErrorCode = "invalid_node_prop"
	ErrCodeNodeLimitExceeded       ErrorCode = "node_limit_exceeded"
	ErrCodeInvalidUTF8             ErrorCode = "invalid_utf8"
	ErrCodeSerialization           ErrorCode = "serialization"
)

// GenUiError represents a structured, JSON-serializable error produced by the GenUI engine.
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
	ChildID  string    `json:"child_id,omitempty"`
}

// Error formats the error message matching v-genui diagnostics.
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
	case ErrCodeInvalidPatchJSON:
		return fmt.Sprintf("invalid patch JSON: %s", e.Message)
	case ErrCodeLineTooLong:
		return fmt.Sprintf("stream line exceeded byte limit (%d)", e.Limit)
	case ErrCodePatchLimitExceeded:
		return fmt.Sprintf("stream patch limit (%d) exceeded", e.Limit)
	case ErrCodeStreamAlreadyComplete:
		return "stream already completed; ignoring trailing patch"
	case ErrCodeNodeNotFound:
		return fmt.Sprintf("node `%s` not found", e.ID)
	case ErrCodeNotAContainer:
		return fmt.Sprintf("node `%s` is `%s`, which cannot hold child nodes", e.ID, e.Kind)
	case ErrCodeTabNotFound:
		return fmt.Sprintf("tab `%s` not found in tabs node `%s`", e.TabID, e.NodeID)
	case ErrCodeNodeKindMismatch:
		return fmt.Sprintf("node `%s` kind mismatch: expected `%s`, got `%s`", e.ID, e.Expected, e.Actual)
	case ErrCodeChildIDMismatch:
		return fmt.Sprintf("append_child inline node id `%s` does not match child_id `%s`", e.NodeID, e.ChildID)
	case ErrCodeCycleDetected:
		return fmt.Sprintf("cycle detected involving node `%s`", e.NodeID)
	case ErrCodeInvalidNodeProp:
		return fmt.Sprintf("invalid property on node `%s`: %s", e.ID, e.Message)
	case ErrCodeNodeLimitExceeded:
		return fmt.Sprintf("node count limit (%d) exceeded", e.Limit)
	case ErrCodeInvalidUTF8:
		return "invalid UTF-8 in stream chunk"
	case ErrCodeSerialization:
		return fmt.Sprintf("serialization error: %s", e.Message)
	default:
		return string(e.Code)
	}
}
