package genui

import "slices"

// EvalLimits bounds parsing and evaluation resource usage to prevent hostile or runaway formulas.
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

// UnaryOp identifies a unary expression operator.
type UnaryOp uint8

const (
	UnaryNeg UnaryOp = iota
	UnaryNot
	UnaryPos
)

// BinaryOp identifies a binary expression operator.
type BinaryOp uint8

const (
	BinaryAdd BinaryOp = iota
	BinarySub
	BinaryMul
	BinaryDiv
	BinaryMod
	BinaryPow
	BinaryEq
	BinaryNe
	BinaryLt
	BinaryLe
	BinaryGt
	BinaryGe
	BinaryAnd
	BinaryOr
)

// BuiltinFn identifies a built-in scalar or collection function.
type BuiltinFn uint8

const (
	BuiltinMin BuiltinFn = iota + 1
	BuiltinMax
	BuiltinClamp
	BuiltinAbs
	BuiltinRound
	BuiltinFloor
	BuiltinCeil
	BuiltinPow
	BuiltinSqrt
	BuiltinLn
	BuiltinLog10
	BuiltinSum
	BuiltinAvg
	BuiltinLen
	BuiltinRange
	BuiltinFormat
	BuiltinContains
	BuiltinLower
	BuiltinUpper
	BuiltinTrim
	BuiltinConcat
	BuiltinCoalesce
	BuiltinStr
	BuiltinNum
	BuiltinIf
)

func builtinFromName(name string) (BuiltinFn, bool) {
	switch name {
	case "min":
		return BuiltinMin, true
	case "max":
		return BuiltinMax, true
	case "clamp":
		return BuiltinClamp, true
	case "abs":
		return BuiltinAbs, true
	case "round":
		return BuiltinRound, true
	case "floor":
		return BuiltinFloor, true
	case "ceil":
		return BuiltinCeil, true
	case "pow":
		return BuiltinPow, true
	case "sqrt":
		return BuiltinSqrt, true
	case "ln":
		return BuiltinLn, true
	case "log10":
		return BuiltinLog10, true
	case "sum":
		return BuiltinSum, true
	case "avg":
		return BuiltinAvg, true
	case "len":
		return BuiltinLen, true
	case "range":
		return BuiltinRange, true
	case "format":
		return BuiltinFormat, true
	case "contains":
		return BuiltinContains, true
	case "lower":
		return BuiltinLower, true
	case "upper":
		return BuiltinUpper, true
	case "trim":
		return BuiltinTrim, true
	case "concat":
		return BuiltinConcat, true
	case "coalesce":
		return BuiltinCoalesce, true
	case "str":
		return BuiltinStr, true
	case "num":
		return BuiltinNum, true
	case "if":
		return BuiltinIf, true
	default:
		return 0, false
	}
}

// Name returns the canonical function name.
func (b BuiltinFn) Name() string {
	switch b {
	case BuiltinMin:
		return "min"
	case BuiltinMax:
		return "max"
	case BuiltinClamp:
		return "clamp"
	case BuiltinAbs:
		return "abs"
	case BuiltinRound:
		return "round"
	case BuiltinFloor:
		return "floor"
	case BuiltinCeil:
		return "ceil"
	case BuiltinPow:
		return "pow"
	case BuiltinSqrt:
		return "sqrt"
	case BuiltinLn:
		return "ln"
	case BuiltinLog10:
		return "log10"
	case BuiltinSum:
		return "sum"
	case BuiltinAvg:
		return "avg"
	case BuiltinLen:
		return "len"
	case BuiltinRange:
		return "range"
	case BuiltinFormat:
		return "format"
	case BuiltinContains:
		return "contains"
	case BuiltinLower:
		return "lower"
	case BuiltinUpper:
		return "upper"
	case BuiltinTrim:
		return "trim"
	case BuiltinConcat:
		return "concat"
	case BuiltinCoalesce:
		return "coalesce"
	case BuiltinStr:
		return "str"
	case BuiltinNum:
		return "num"
	case BuiltinIf:
		return "if"
	default:
		return ""
	}
}

// TemplatePart is either a literal string segment or an interpolated expression.
type TemplatePart struct {
	IsExpr  bool
	Literal string
	Expr    *Expr
}

// Template is a compiled `${...}` interpolation template.
type Template struct {
	Parts []TemplatePart
}

// IsStatic reports whether the template contains no expression interpolations.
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

// ExprKind discriminates AST nodes in the GenUI expression language.
type ExprKind uint8

const (
	ExprLiteral ExprKind = iota
	ExprVar
	ExprTemplate
	ExprList
	ExprRecord
	ExprUnary
	ExprBinary
	ExprTernary
	ExprField
	ExprIndex
	ExprCall
	ExprMap
	ExprFilter
	ExprSortBy
	ExprAny
	ExprAll
)

// RecordExprEntry is a key-expression entry inside a record literal AST node.
type RecordExprEntry struct {
	Key   string
	Value *Expr
}

// Expr is an AST node in the GenUI expression language.
type Expr struct {
	Kind          ExprKind
	Literal       StateValue
	Name          string
	Parts         []TemplatePart
	Items         []*Expr
	RecordEntries []RecordExprEntry
	UnaryOp       UnaryOp
	BinaryOp      BinaryOp
	Left          *Expr
	Right         *Expr
	Cond          *Expr
	ThenBranch    *Expr
	ElseBranch    *Expr
	Target        *Expr
	Index         *Expr
	Func          BuiltinFn
	Args          []*Expr
	List          *Expr
	Param         string
	IndexParam    string
	HasIndexParam bool
	Body          *Expr
	Descending    bool
}

// ReferencedKeys returns the sorted list of free state variable names referenced by expr.
func ReferencedKeys(expr *Expr) []string {
	keys := make(map[string]struct{})
	var bound []string
	collectExprKeys(expr, &bound, keys)
	return sortedMapKeys(keys)
}

// TemplateReferencedKeys returns the sorted list of free state variable names referenced by template.
func TemplateReferencedKeys(template *Template) []string {
	if template == nil {
		return nil
	}
	keys := make(map[string]struct{})
	var bound []string
	for i := range template.Parts {
		if template.Parts[i].IsExpr {
			collectExprKeys(template.Parts[i].Expr, &bound, keys)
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

func collectExprKeys(expr *Expr, bound *[]string, keys map[string]struct{}) {
	if expr == nil {
		return
	}
	switch expr.Kind {
	case ExprLiteral:
	case ExprVar:
		if !slices.Contains(*bound, expr.Name) {
			keys[expr.Name] = struct{}{}
		}
	case ExprTemplate:
		for i := range expr.Parts {
			if expr.Parts[i].IsExpr {
				collectExprKeys(expr.Parts[i].Expr, bound, keys)
			}
		}
	case ExprList:
		for _, item := range expr.Items {
			collectExprKeys(item, bound, keys)
		}
	case ExprRecord:
		for _, entry := range expr.RecordEntries {
			collectExprKeys(entry.Value, bound, keys)
		}
	case ExprUnary:
		collectExprKeys(expr.Left, bound, keys)
	case ExprBinary:
		collectExprKeys(expr.Left, bound, keys)
		collectExprKeys(expr.Right, bound, keys)
	case ExprTernary:
		collectExprKeys(expr.Cond, bound, keys)
		collectExprKeys(expr.ThenBranch, bound, keys)
		collectExprKeys(expr.ElseBranch, bound, keys)
	case ExprField:
		collectExprKeys(expr.Target, bound, keys)
	case ExprIndex:
		collectExprKeys(expr.Target, bound, keys)
		collectExprKeys(expr.Index, bound, keys)
	case ExprCall:
		for _, arg := range expr.Args {
			collectExprKeys(arg, bound, keys)
		}
	case ExprMap, ExprFilter, ExprSortBy, ExprAny, ExprAll:
		collectExprKeys(expr.List, bound, keys)
		saved := len(*bound)
		*bound = append(*bound, expr.Param)
		if expr.HasIndexParam {
			*bound = append(*bound, expr.IndexParam)
		}
		collectExprKeys(expr.Body, bound, keys)
		*bound = (*bound)[:saved]
	}
}
