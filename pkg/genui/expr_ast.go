package genui

import (
	"slices"

	"github.com/expr-lang/expr/vm"
)

// EvalLimits bounds expression/template compilation and runtime evaluation.
type EvalLimits struct {
	MaxSteps         int
	MaxDepth         int
	MaxCollectionLen int
	MaxStringLen     int
}

// DefaultEvalLimits returns the standard GenUI evaluation limits.
func DefaultEvalLimits() EvalLimits {
	return EvalLimits{
		MaxSteps:         10_000,
		MaxDepth:         64,
		MaxCollectionLen: 4_096,
		MaxStringLen:     65_536,
	}
}

type subProgram struct {
	param         string
	indexParam    string
	hasIndexParam bool
	prog          *vm.Program
}

// Expr is a compiled GenUI expression backed by github.com/expr-lang/expr.
type Expr struct {
	prog     *vm.Program
	subProgs []subProgram
	freeKeys []string
}

// TemplatePart is either a literal text segment or a compiled ${...} expression.
type TemplatePart struct {
	IsExpr bool
	Text   string
	Expr   *Expr
}

// Template is a compiled `${...}` interpolation template.
type Template struct {
	Parts []TemplatePart
}

// IsStatic reports whether template has no dynamic `${...}` expression parts.
func (t *Template) IsStatic() bool {
	if t == nil {
		return true
	}
	for i := range t.Parts {
		if t.Parts[i].IsExpr {
			return false
		}
	}
	return true
}

// ReferencedKeys returns the sorted list of free state variable names referenced by expr.
func ReferencedKeys(expr *Expr) []string {
	if expr == nil || len(expr.freeKeys) == 0 {
		return nil
	}
	return append([]string(nil), expr.freeKeys...)
}

// TemplateReferencedKeys returns the sorted list of free state variable names referenced by template.
func TemplateReferencedKeys(template *Template) []string {
	if template == nil {
		return nil
	}
	keys := make(map[string]struct{})
	for i := range template.Parts {
		if template.Parts[i].IsExpr && template.Parts[i].Expr != nil {
			for _, k := range template.Parts[i].Expr.freeKeys {
				keys[k] = struct{}{}
			}
		}
	}
	return sortedMapKeys(keys)
}

func sortedMapKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
