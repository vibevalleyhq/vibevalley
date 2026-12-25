package genui

import "fmt"

// Error formats the error message for diagnostics.
func (e *Error) Error() string {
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
