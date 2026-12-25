package genui

import (
	"slices"

	"github.com/expr-lang/expr/vm"
)

// EvalLimits bounds expression/template compilation and runtime evaluation.
type evalLimits struct {
	MaxSteps         int
	MaxDepth         int
	MaxCollectionLen int
	MaxStringLen     int
}

// DefaultEvalLimits returns the standard GenUI evaluation limits.
func defaultEvalLimits() evalLimits {
	return evalLimits{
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
type intExpr struct {
	prog     *vm.Program
	subProgs []subProgram
	freeKeys []string
}

// TemplatePart is either a literal text segment or a compiled ${...} expression.
type templatePart struct {
	IsExpr bool
	Text   string
	Expr   *intExpr
}

// Template is a compiled `${...}` interpolation template.
type intTemplate struct {
	Parts []templatePart
}

// ReferencedKeys returns the sorted list of free state variable names referenced by expr.
func referencedKeys(expr *intExpr) []string {
	if expr == nil || len(expr.freeKeys) == 0 {
		return nil
	}
	return append([]string(nil), expr.freeKeys...)
}

// TemplateReferencedKeys returns the sorted list of free state variable names referenced by template.
func templateReferencedKeys(template *intTemplate) []string {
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
