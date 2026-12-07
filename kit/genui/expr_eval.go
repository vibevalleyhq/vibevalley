package genui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// EvalExpr evaluates expr against state under limits.
func EvalExpr(expr *Expr, state *StateStore, limits EvalLimits) (StateValue, *GenUiError) {
	ctx := evalCtx{state: state, limits: limits}
	return ctx.eval(expr)
}

// EvalTemplate evaluates template against state under limits.
func EvalTemplate(template *Template, state *StateStore, limits EvalLimits) (string, *GenUiError) {
	if template == nil {
		return "", nil
	}
	ctx := evalCtx{state: state, limits: limits}
	return ctx.evalTemplateParts(template.Parts)
}

type localBinding struct {
	name  string
	value StateValue
}

type evalCtx struct {
	state  *StateStore
	limits EvalLimits
	steps  int
	depth  int
	locals []localBinding
}

func (c *evalCtx) step() *GenUiError {
	c.steps++
	if c.steps > c.limits.MaxSteps {
		return &GenUiError{Code: ErrCodeStepLimitExceeded, Limit: c.limits.MaxSteps}
	}
	return nil
}

func (c *evalCtx) enterDepth() *GenUiError {
	c.depth++
	if c.depth > c.limits.MaxDepth {
		return &GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: c.limits.MaxDepth}
	}
	return nil
}

func (c *evalCtx) leaveDepth() {
	if c.depth > 0 {
		c.depth--
	}
}

func (c *evalCtx) lookup(name string) (StateValue, *GenUiError) {
	for i := len(c.locals) - 1; i >= 0; i-- {
		if c.locals[i].name == name {
			return c.locals[i].value.Clone(), nil
		}
	}
	if v, ok := c.state.Get(name); ok {
		return v.Clone(), nil
	}
	return StateValue{}, &GenUiError{Code: ErrCodeUndefinedVariable, Name: name}
}

func (c *evalCtx) evalTemplateParts(parts []TemplatePart) (string, *GenUiError) {
	var out strings.Builder
	for i := range parts {
		if err := c.step(); err != nil {
			return "", err
		}
		if !parts[i].IsExpr {
			if out.Len()+len(parts[i].Literal) > c.limits.MaxStringLen {
				return "", &GenUiError{Code: ErrCodeStringLimitExceeded, Limit: c.limits.MaxStringLen}
			}
			out.WriteString(parts[i].Literal)
		} else {
			val, err := c.eval(parts[i].Expr)
			if err != nil {
				return "", err
			}
			piece := val.ToDisplayString()
			if out.Len()+len(piece) > c.limits.MaxStringLen {
				return "", &GenUiError{Code: ErrCodeStringLimitExceeded, Limit: c.limits.MaxStringLen}
			}
			out.WriteString(piece)
		}
	}
	return out.String(), nil
}

func (c *evalCtx) eval(expr *Expr) (StateValue, *GenUiError) {
	if err := c.step(); err != nil {
		return StateValue{}, err
	}
	if err := c.enterDepth(); err != nil {
		return StateValue{}, err
	}
	defer c.leaveDepth()
	return c.evalInner(expr)
}

func (c *evalCtx) evalInner(expr *Expr) (StateValue, *GenUiError) {
	if expr == nil {
		return NullValue(), nil
	}
	switch expr.Kind {
	case ExprLiteral:
		return expr.Literal.Clone(), nil
	case ExprVar:
		return c.lookup(expr.Name)
	case ExprTemplate:
		s, err := c.evalTemplateParts(expr.Parts)
		if err != nil {
			return StateValue{}, err
		}
		return TextValue(s), nil
	case ExprList:
		if len(expr.Items) > c.limits.MaxCollectionLen {
			return StateValue{}, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: c.limits.MaxCollectionLen}
		}
		out := make([]StateValue, 0, len(expr.Items))
		for _, item := range expr.Items {
			v, err := c.eval(item)
			if err != nil {
				return StateValue{}, err
			}
			out = append(out, v)
		}
		return ListValue(out), nil
	case ExprRecord:
		if len(expr.RecordEntries) > c.limits.MaxCollectionLen {
			return StateValue{}, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: c.limits.MaxCollectionLen}
		}
		out := make([]RecordEntry, 0, len(expr.RecordEntries))
		for _, entry := range expr.RecordEntries {
			v, err := c.eval(entry.Value)
			if err != nil {
				return StateValue{}, err
			}
			out = append(out, RecordEntry{Key: entry.Key, Value: v})
		}
		return RecordValue(out), nil
	case ExprUnary:
		val, err := c.eval(expr.Left)
		if err != nil {
			return StateValue{}, err
		}
		switch expr.UnaryOp {
		case UnaryNot:
			return BoolValue(!val.IsTruthy()), nil
		case UnaryNeg:
			n, err := expectNumber(val, "unary `-`")
			if err != nil {
				return StateValue{}, err
			}
			return NumberValue(-n)
		case UnaryPos:
			n, err := expectNumber(val, "unary `+`")
			if err != nil {
				return StateValue{}, err
			}
			return NumberValue(n)
		}
	case ExprBinary:
		return c.evalBinary(expr.BinaryOp, expr.Left, expr.Right)
	case ExprTernary:
		cond, err := c.eval(expr.Cond)
		if err != nil {
			return StateValue{}, err
		}
		if cond.IsTruthy() {
			return c.eval(expr.ThenBranch)
		}
		return c.eval(expr.ElseBranch)
	case ExprField:
		val, err := c.eval(expr.Target)
		if err != nil {
			return StateValue{}, err
		}
		switch val.Kind {
		case ValueRecord:
			if f, ok := val.GetField(expr.Name); ok {
				return f.Clone(), nil
			}
			return NullValue(), nil
		case ValueNull:
			return NullValue(), nil
		default:
			return StateValue{}, &GenUiError{
				Code:     ErrCodeTypeMismatch,
				Context:  fmt.Sprintf("field access `.%s`", expr.Name),
				Expected: "record",
				Actual:   val.TypeName(),
			}
		}
	case ExprIndex:
		container, err := c.eval(expr.Target)
		if err != nil {
			return StateValue{}, err
		}
		idx, err := c.eval(expr.Index)
		if err != nil {
			return StateValue{}, err
		}
		switch container.Kind {
		case ValueList:
			n, err := expectNumber(idx, "list index")
			if err != nil {
				return StateValue{}, err
			}
			if n < 0 || math.Trunc(n) != n {
				return StateValue{}, &GenUiError{
					Code:     ErrCodeTypeMismatch,
					Context:  "list index",
					Expected: "non-negative integer",
					Actual:   strconv.FormatFloat(n, 'g', -1, 64),
				}
			}
			i := int(n)
			if i >= len(container.List) {
				return NullValue(), nil
			}
			return container.List[i].Clone(), nil
		case ValueRecord:
			key, err := expectText(idx, "record index")
			if err != nil {
				return StateValue{}, err
			}
			if f, ok := container.GetField(key); ok {
				return f.Clone(), nil
			}
			return NullValue(), nil
		case ValueNull:
			return NullValue(), nil
		default:
			return StateValue{}, &GenUiError{
				Code:     ErrCodeTypeMismatch,
				Context:  "index access",
				Expected: "list or record",
				Actual:   container.TypeName(),
			}
		}
	case ExprCall:
		return c.evalBuiltin(expr.Func, expr.Args)
	case ExprMap:
		items, err := c.evalList(expr.List, "map")
		if err != nil {
			return StateValue{}, err
		}
		if len(items) > c.limits.MaxCollectionLen {
			return StateValue{}, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: c.limits.MaxCollectionLen}
		}
		out := make([]StateValue, 0, len(items))
		for i, item := range items {
			if err := c.step(); err != nil {
				return StateValue{}, err
			}
			mapped, err := c.withItemBinding(expr.Param, expr.IndexParam, expr.HasIndexParam, item, i, expr.Body)
			if err != nil {
				return StateValue{}, err
			}
			out = append(out, mapped)
		}
		return ListValue(out), nil
	case ExprFilter:
		items, err := c.evalList(expr.List, "filter")
		if err != nil {
			return StateValue{}, err
		}
		var out []StateValue
		for i, item := range items {
			if err := c.step(); err != nil {
				return StateValue{}, err
			}
			keep, err := c.withItemBinding(expr.Param, expr.IndexParam, expr.HasIndexParam, item, i, expr.Body)
			if err != nil {
				return StateValue{}, err
			}
			if keep.IsTruthy() {
				out = append(out, item)
			}
		}
		return ListValue(out), nil
	case ExprSortBy:
		items, err := c.evalList(expr.List, "sort_by")
		if err != nil {
			return StateValue{}, err
		}
		type keyedItem struct {
			key StateValue
			val StateValue
		}
		keyed := make([]keyedItem, 0, len(items))
		for i, item := range items {
			if err := c.step(); err != nil {
				return StateValue{}, err
			}
			k, err := c.withItemBinding(expr.Param, expr.IndexParam, expr.HasIndexParam, item, i, expr.Body)
			if err != nil {
				return StateValue{}, err
			}
			keyed = append(keyed, keyedItem{key: k, val: item})
		}
		slices.SortStableFunc(keyed, func(a, b keyedItem) int {
			ord := compareSortKeys(a.key, b.key)
			if expr.Descending {
				return -ord
			}
			return ord
		})
		out := make([]StateValue, len(keyed))
		for i := range keyed {
			out[i] = keyed[i].val
		}
		return ListValue(out), nil
	case ExprAny:
		items, err := c.evalList(expr.List, "any")
		if err != nil {
			return StateValue{}, err
		}
		for i, item := range items {
			if err := c.step(); err != nil {
				return StateValue{}, err
			}
			matched, err := c.withItemBinding(expr.Param, expr.IndexParam, expr.HasIndexParam, item, i, expr.Body)
			if err != nil {
				return StateValue{}, err
			}
			if matched.IsTruthy() {
				return BoolValue(true), nil
			}
		}
		return BoolValue(false), nil
	case ExprAll:
		items, err := c.evalList(expr.List, "all")
		if err != nil {
			return StateValue{}, err
		}
		for i, item := range items {
			if err := c.step(); err != nil {
				return StateValue{}, err
			}
			matched, err := c.withItemBinding(expr.Param, expr.IndexParam, expr.HasIndexParam, item, i, expr.Body)
			if err != nil {
				return StateValue{}, err
			}
			if !matched.IsTruthy() {
				return BoolValue(false), nil
			}
		}
		return BoolValue(true), nil
	}
	return NullValue(), nil
}

func (c *evalCtx) withItemBinding(param, idxParam string, hasIdx bool, item StateValue, idx int, body *Expr) (StateValue, *GenUiError) {
	saved := len(c.locals)
	c.locals = append(c.locals, localBinding{name: param, value: item})
	if hasIdx {
		c.locals = append(c.locals, localBinding{name: idxParam, value: MustNumberValue(float64(idx))})
	}
	res, err := c.eval(body)
	c.locals = c.locals[:saved]
	return res, err
}

func (c *evalCtx) evalList(expr *Expr, context string) ([]StateValue, *GenUiError) {
	val, err := c.eval(expr)
	if err != nil {
		return nil, err
	}
	if val.Kind != ValueList {
		return nil, &GenUiError{
			Code:     ErrCodeTypeMismatch,
			Context:  context,
			Expected: "list",
			Actual:   val.TypeName(),
		}
	}
	return val.List, nil
}

func (c *evalCtx) evalBinary(op BinaryOp, leftExpr, rightExpr *Expr) (StateValue, *GenUiError) {
	switch op {
	case BinaryAnd:
		left, err := c.eval(leftExpr)
		if err != nil {
			return StateValue{}, err
		}
		if !left.IsTruthy() {
			return BoolValue(false), nil
		}
		right, err := c.eval(rightExpr)
		if err != nil {
			return StateValue{}, err
		}
		return BoolValue(right.IsTruthy()), nil
	case BinaryOr:
		left, err := c.eval(leftExpr)
		if err != nil {
			return StateValue{}, err
		}
		if left.IsTruthy() {
			return BoolValue(true), nil
		}
		right, err := c.eval(rightExpr)
		if err != nil {
			return StateValue{}, err
		}
		return BoolValue(right.IsTruthy()), nil
	}

	left, err := c.eval(leftExpr)
	if err != nil {
		return StateValue{}, err
	}
	right, err := c.eval(rightExpr)
	if err != nil {
		return StateValue{}, err
	}

	switch op {
	case BinaryAdd:
		if left.Kind == ValueNumber && right.Kind == ValueNumber {
			return checkedFinite(left.Number+right.Number, "`+`")
		}
		if left.Kind == ValueText || right.Kind == ValueText {
			a := left.ToDisplayString()
			b := right.ToDisplayString()
			if len(a)+len(b) > c.limits.MaxStringLen {
				return StateValue{}, &GenUiError{Code: ErrCodeStringLimitExceeded, Limit: c.limits.MaxStringLen}
			}
			return TextValue(a + b), nil
		}
		return StateValue{}, &GenUiError{
			Code:     ErrCodeTypeMismatch,
			Context:  "`+`",
			Expected: "number or text",
			Actual:   fmt.Sprintf("%s and %s", left.TypeName(), right.TypeName()),
		}
	case BinarySub:
		a, err := expectNumber(left, "`-`")
		if err != nil {
			return StateValue{}, err
		}
		b, err := expectNumber(right, "`-`")
		if err != nil {
			return StateValue{}, err
		}
		return checkedFinite(a-b, "`-`")
	case BinaryMul:
		a, err := expectNumber(left, "`*`")
		if err != nil {
			return StateValue{}, err
		}
		b, err := expectNumber(right, "`*`")
		if err != nil {
			return StateValue{}, err
		}
		return checkedFinite(a*b, "`*`")
	case BinaryDiv:
		a, err := expectNumber(left, "`/`")
		if err != nil {
			return StateValue{}, err
		}
		b, err := expectNumber(right, "`/`")
		if err != nil {
			return StateValue{}, err
		}
		if b == 0 {
			return StateValue{}, &GenUiError{Code: ErrCodeDivisionByZero}
		}
		return checkedFinite(a/b, "`/`")
	case BinaryMod:
		a, err := expectNumber(left, "`%`")
		if err != nil {
			return StateValue{}, err
		}
		b, err := expectNumber(right, "`%`")
		if err != nil {
			return StateValue{}, err
		}
		if b == 0 {
			return StateValue{}, &GenUiError{Code: ErrCodeDivisionByZero}
		}
		return checkedFinite(math.Mod(a, b), "`%`")
	case BinaryPow:
		a, err := expectNumber(left, "`^`")
		if err != nil {
			return StateValue{}, err
		}
		b, err := expectNumber(right, "`^`")
		if err != nil {
			return StateValue{}, err
		}
		return checkedFinite(math.Pow(a, b), "`^`")
	case BinaryEq:
		return BoolValue(left.StructuralEq(right)), nil
	case BinaryNe:
		return BoolValue(!left.StructuralEq(right)), nil
	case BinaryLt:
		ord, err := compareOrdered(left, right, "`<`")
		if err != nil {
			return StateValue{}, err
		}
		return BoolValue(ord < 0), nil
	case BinaryLe:
		ord, err := compareOrdered(left, right, "`<=`")
		if err != nil {
			return StateValue{}, err
		}
		return BoolValue(ord <= 0), nil
	case BinaryGt:
		ord, err := compareOrdered(left, right, "`>`")
		if err != nil {
			return StateValue{}, err
		}
		return BoolValue(ord > 0), nil
	case BinaryGe:
		ord, err := compareOrdered(left, right, "`>=`")
		if err != nil {
			return StateValue{}, err
		}
		return BoolValue(ord >= 0), nil
	}
	return NullValue(), nil
}

func (c *evalCtx) evalBuiltin(fn BuiltinFn, args []*Expr) (StateValue, *GenUiError) {
	name := fn.Name()
	switch fn {
	case BuiltinIf:
		if len(args) != 3 {
			return StateValue{}, &GenUiError{Code: ErrCodeArityMismatch, Function: name, Expected: "3", ActualN: len(args)}
		}
		cond, err := c.eval(args[0])
		if err != nil {
			return StateValue{}, err
		}
		if cond.IsTruthy() {
			return c.eval(args[1])
		}
		return c.eval(args[2])
	case BuiltinCoalesce:
		if len(args) == 0 {
			return StateValue{}, &GenUiError{Code: ErrCodeArityMismatch, Function: name, Expected: ">= 1", ActualN: 0}
		}
		for _, arg := range args {
			val, err := c.eval(arg)
			if err != nil {
				return StateValue{}, err
			}
			if val.Kind != ValueNull {
				return val, nil
			}
		}
		return NullValue(), nil
	case BuiltinMin:
		nums, err := c.evalNumericArgs(args, name)
		if err != nil {
			return StateValue{}, err
		}
		if len(nums) == 0 {
			return NullValue(), nil
		}
		best := nums[0]
		for _, n := range nums[1:] {
			best = math.Min(best, n)
		}
		return checkedFinite(best, name)
	case BuiltinMax:
		nums, err := c.evalNumericArgs(args, name)
		if err != nil {
			return StateValue{}, err
		}
		if len(nums) == 0 {
			return NullValue(), nil
		}
		best := nums[0]
		for _, n := range nums[1:] {
			best = math.Max(best, n)
		}
		return checkedFinite(best, name)
	case BuiltinClamp:
		vals, err := c.evalExactArgs(args, 3, name)
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		lo, err := expectNumber(vals[1], name)
		if err != nil {
			return StateValue{}, err
		}
		hi, err := expectNumber(vals[2], name)
		if err != nil {
			return StateValue{}, err
		}
		if lo > hi {
			return StateValue{}, &GenUiError{Code: ErrCodeInvalidRange, Message: fmt.Sprintf("clamp min (%g) exceeds max (%g)", lo, hi)}
		}
		return checkedFinite(math.Min(hi, math.Max(lo, x)), name)
	case BuiltinAbs:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		return checkedFinite(math.Abs(x), name)
	case BuiltinRound:
		if len(args) == 0 || len(args) > 2 {
			return StateValue{}, &GenUiError{Code: ErrCodeArityMismatch, Function: name, Expected: "1..=2", ActualN: len(args)}
		}
		v0, err := c.eval(args[0])
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(v0, name)
		if err != nil {
			return StateValue{}, err
		}
		if len(args) == 1 {
			return checkedFinite(math.Round(x), name)
		}
		v1, err := c.eval(args[1])
		if err != nil {
			return StateValue{}, err
		}
		dec, err := expectNumber(v1, name)
		if err != nil {
			return StateValue{}, err
		}
		if dec < 0 || dec > 12 || math.Trunc(dec) != dec {
			return StateValue{}, &GenUiError{Code: ErrCodeInvalidRange, Message: fmt.Sprintf("round precision must be an integer in 0..=12, got %g", dec)}
		}
		factor := math.Pow10(int(dec))
		return checkedFinite(math.Round(x*factor)/factor, name)
	case BuiltinFloor:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		return checkedFinite(math.Floor(x), name)
	case BuiltinCeil:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		return checkedFinite(math.Ceil(x), name)
	case BuiltinPow:
		vals, err := c.evalExactArgs(args, 2, name)
		if err != nil {
			return StateValue{}, err
		}
		base, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		exp, err := expectNumber(vals[1], name)
		if err != nil {
			return StateValue{}, err
		}
		return checkedFinite(math.Pow(base, exp), name)
	case BuiltinSqrt:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		if x < 0 {
			return StateValue{}, &GenUiError{Code: ErrCodeNonFiniteResult, Context: name}
		}
		return checkedFinite(math.Sqrt(x), name)
	case BuiltinLn:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		if x <= 0 {
			return StateValue{}, &GenUiError{Code: ErrCodeNonFiniteResult, Context: name}
		}
		return checkedFinite(math.Log(x), name)
	case BuiltinLog10:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		x, err := expectNumber(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		if x <= 0 {
			return StateValue{}, &GenUiError{Code: ErrCodeNonFiniteResult, Context: name}
		}
		return checkedFinite(math.Log10(x), name)
	case BuiltinSum:
		nums, err := c.evalNumericArgs(args, name)
		if err != nil {
			return StateValue{}, err
		}
		var total float64
		for _, n := range nums {
			total += n
		}
		return checkedFinite(total, name)
	case BuiltinAvg:
		nums, err := c.evalNumericArgs(args, name)
		if err != nil {
			return StateValue{}, err
		}
		if len(nums) == 0 {
			return MustNumberValue(0), nil
		}
		var total float64
		for _, n := range nums {
			total += n
		}
		return checkedFinite(total/float64(len(nums)), name)
	case BuiltinLen:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		switch vals[0].Kind {
		case ValueList:
			return MustNumberValue(float64(len(vals[0].List))), nil
		case ValueText:
			return MustNumberValue(float64(len([]rune(vals[0].Text)))), nil
		case ValueRecord:
			return MustNumberValue(float64(len(vals[0].Record))), nil
		default:
			return StateValue{}, &GenUiError{
				Code:     ErrCodeTypeMismatch,
				Context:  name,
				Expected: "list, text, or record",
				Actual:   vals[0].TypeName(),
			}
		}
	case BuiltinRange:
		if len(args) == 0 || len(args) > 3 {
			return StateValue{}, &GenUiError{Code: ErrCodeArityMismatch, Function: name, Expected: "1..=3", ActualN: len(args)}
		}
		var start, end, step float64
		switch len(args) {
		case 1:
			v0, err := c.eval(args[0])
			if err != nil {
				return StateValue{}, err
			}
			end, err = expectNumber(v0, name)
			if err != nil {
				return StateValue{}, err
			}
			start, step = 0, 1
		case 2:
			v0, err := c.eval(args[0])
			if err != nil {
				return StateValue{}, err
			}
			start, err = expectNumber(v0, name)
			if err != nil {
				return StateValue{}, err
			}
			v1, err := c.eval(args[1])
			if err != nil {
				return StateValue{}, err
			}
			end, err = expectNumber(v1, name)
			if err != nil {
				return StateValue{}, err
			}
			step = 1
		default:
			v0, err := c.eval(args[0])
			if err != nil {
				return StateValue{}, err
			}
			start, err = expectNumber(v0, name)
			if err != nil {
				return StateValue{}, err
			}
			v1, err := c.eval(args[1])
			if err != nil {
				return StateValue{}, err
			}
			end, err = expectNumber(v1, name)
			if err != nil {
				return StateValue{}, err
			}
			v2, err := c.eval(args[2])
			if err != nil {
				return StateValue{}, err
			}
			step, err = expectNumber(v2, name)
			if err != nil {
				return StateValue{}, err
			}
		}
		if math.IsNaN(step) || math.IsInf(step, 0) || step == 0 {
			return StateValue{}, &GenUiError{Code: ErrCodeInvalidRange, Message: "step must be a finite non-zero number"}
		}
		var out []StateValue
		for idx := 0; ; idx++ {
			cur := normalizeZero(start + float64(idx)*step)
			if step > 0 {
				if cur >= end {
					break
				}
			} else {
				if cur <= end {
					break
				}
			}
			if len(out) >= c.limits.MaxCollectionLen {
				return StateValue{}, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: c.limits.MaxCollectionLen}
			}
			if err := c.step(); err != nil {
				return StateValue{}, err
			}
			out = append(out, MustNumberValue(cur))
		}
		return ListValue(out), nil
	case BuiltinFormat:
		if len(args) < 2 || len(args) > 3 {
			return StateValue{}, &GenUiError{Code: ErrCodeArityMismatch, Function: name, Expected: "2..=3", ActualN: len(args)}
		}
		val, err := c.eval(args[0])
		if err != nil {
			return StateValue{}, err
		}
		kindVal, err := c.eval(args[1])
		if err != nil {
			return StateValue{}, err
		}
		kindName, err := expectText(kindVal, name)
		if err != nil {
			return StateValue{}, err
		}
		fmtKind, err := ParseFormatKind(kindName)
		if err != nil {
			return StateValue{}, err
		}
		var prec *uint8
		if len(args) == 3 {
			pVal, err := c.eval(args[2])
			if err != nil {
				return StateValue{}, err
			}
			p, err := expectNumber(pVal, name)
			if err != nil {
				return StateValue{}, err
			}
			if p < 0 || p > 8 || math.Trunc(p) != p {
				return StateValue{}, &GenUiError{Code: ErrCodeInvalidRange, Message: fmt.Sprintf("format precision must be an integer in 0..=8, got %g", p)}
			}
			pu := uint8(p)
			prec = &pu
		}
		formatted, err := FormatValue(val, fmtKind, prec)
		if err != nil {
			return StateValue{}, err
		}
		return TextValue(formatted), nil
	case BuiltinContains:
		vals, err := c.evalExactArgs(args, 2, name)
		if err != nil {
			return StateValue{}, err
		}
		switch vals[0].Kind {
		case ValueText:
			needle, err := expectText(vals[1], name)
			if err != nil {
				return StateValue{}, err
			}
			return BoolValue(strings.Contains(vals[0].Text, needle)), nil
		case ValueList:
			for _, item := range vals[0].List {
				if item.StructuralEq(vals[1]) {
					return BoolValue(true), nil
				}
			}
			return BoolValue(false), nil
		case ValueRecord:
			key, err := expectText(vals[1], name)
			if err != nil {
				return StateValue{}, err
			}
			_, ok := vals[0].GetField(key)
			return BoolValue(ok), nil
		default:
			return StateValue{}, &GenUiError{
				Code:     ErrCodeTypeMismatch,
				Context:  name,
				Expected: "text, list, or record",
				Actual:   vals[0].TypeName(),
			}
		}
	case BuiltinLower:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		s, err := expectText(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		return TextValue(strings.ToLower(s)), nil
	case BuiltinUpper:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		s, err := expectText(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		return TextValue(strings.ToUpper(s)), nil
	case BuiltinTrim:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		s, err := expectText(vals[0], name)
		if err != nil {
			return StateValue{}, err
		}
		return TextValue(strings.TrimSpace(s)), nil
	case BuiltinConcat:
		if len(args) == 0 {
			return TextValue(""), nil
		}
		first, err := c.eval(args[0])
		if err != nil {
			return StateValue{}, err
		}
		if first.Kind == ValueList {
			items := slices.Clone(first.List)
			if len(items) > c.limits.MaxCollectionLen {
				return StateValue{}, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: c.limits.MaxCollectionLen}
			}
			for _, arg := range args[1:] {
				next, err := c.eval(arg)
				if err != nil {
					return StateValue{}, err
				}
				if next.Kind == ValueList {
					if len(items)+len(next.List) > c.limits.MaxCollectionLen {
						return StateValue{}, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: c.limits.MaxCollectionLen}
					}
					items = append(items, next.List...)
				} else {
					if len(items) >= c.limits.MaxCollectionLen {
						return StateValue{}, &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: c.limits.MaxCollectionLen}
					}
					items = append(items, next)
				}
			}
			return ListValue(items), nil
		}
		var out strings.Builder
		firstStr := first.ToDisplayString()
		if len(firstStr) > c.limits.MaxStringLen {
			return StateValue{}, &GenUiError{Code: ErrCodeStringLimitExceeded, Limit: c.limits.MaxStringLen}
		}
		out.WriteString(firstStr)
		for _, arg := range args[1:] {
			v, err := c.eval(arg)
			if err != nil {
				return StateValue{}, err
			}
			piece := v.ToDisplayString()
			if out.Len()+len(piece) > c.limits.MaxStringLen {
				return StateValue{}, &GenUiError{Code: ErrCodeStringLimitExceeded, Limit: c.limits.MaxStringLen}
			}
			out.WriteString(piece)
		}
		return TextValue(out.String()), nil
	case BuiltinStr:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		return TextValue(vals[0].ToDisplayString()), nil
	case BuiltinNum:
		vals, err := c.evalExactArgs(args, 1, name)
		if err != nil {
			return StateValue{}, err
		}
		switch vals[0].Kind {
		case ValueNumber:
			return checkedFinite(vals[0].Number, name)
		case ValueBool:
			if vals[0].Bool {
				return MustNumberValue(1), nil
			}
			return MustNumberValue(0), nil
		case ValueText:
			parsed, pErr := strconv.ParseFloat(strings.TrimSpace(vals[0].Text), 64)
			if pErr != nil {
				return StateValue{}, &GenUiError{
					Code:     ErrCodeTypeMismatch,
					Context:  name,
					Expected: "numeric text",
					Actual:   vals[0].Text,
				}
			}
			return checkedFinite(parsed, name)
		default:
			return StateValue{}, &GenUiError{
				Code:     ErrCodeTypeMismatch,
				Context:  name,
				Expected: "number, bool, or numeric text",
				Actual:   vals[0].TypeName(),
			}
		}
	}
	return NullValue(), nil
}

func (c *evalCtx) evalExactArgs(args []*Expr, expected int, fnName string) ([]StateValue, *GenUiError) {
	if len(args) != expected {
		return nil, &GenUiError{
			Code:     ErrCodeArityMismatch,
			Function: fnName,
			Expected: strconv.Itoa(expected),
			ActualN:  len(args),
		}
	}
	out := make([]StateValue, expected)
	for i, arg := range args {
		v, err := c.eval(arg)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (c *evalCtx) evalNumericArgs(args []*Expr, fnName string) ([]float64, *GenUiError) {
	if len(args) == 0 {
		return nil, &GenUiError{Code: ErrCodeArityMismatch, Function: fnName, Expected: ">= 1", ActualN: 0}
	}
	if len(args) == 1 {
		val, err := c.eval(args[0])
		if err != nil {
			return nil, err
		}
		switch val.Kind {
		case ValueList:
			nums := make([]float64, 0, len(val.List))
			for _, item := range val.List {
				if err := c.step(); err != nil {
					return nil, err
				}
				switch item.Kind {
				case ValueNumber:
					nums = append(nums, item.Number)
				case ValueNull:
				default:
					return nil, &GenUiError{
						Code:     ErrCodeTypeMismatch,
						Context:  fnName,
						Expected: "number",
						Actual:   item.TypeName(),
					}
				}
			}
			return nums, nil
		case ValueNumber:
			return []float64{val.Number}, nil
		default:
			return nil, &GenUiError{
				Code:     ErrCodeTypeMismatch,
				Context:  fnName,
				Expected: "number or list of numbers",
				Actual:   val.TypeName(),
			}
		}
	}
	nums := make([]float64, 0, len(args))
	for _, arg := range args {
		val, err := c.eval(arg)
		if err != nil {
			return nil, err
		}
		n, err := expectNumber(val, fnName)
		if err != nil {
			return nil, err
		}
		nums = append(nums, n)
	}
	return nums, nil
}

func expectNumber(val StateValue, context string) (float64, *GenUiError) {
	if val.Kind != ValueNumber {
		return 0, &GenUiError{
			Code:     ErrCodeTypeMismatch,
			Context:  context,
			Expected: "number",
			Actual:   val.TypeName(),
		}
	}
	if math.IsNaN(val.Number) || math.IsInf(val.Number, 0) {
		return 0, &GenUiError{Code: ErrCodeNonFiniteResult, Context: context}
	}
	return val.Number, nil
}

func expectText(val StateValue, context string) (string, *GenUiError) {
	if val.Kind != ValueText {
		return "", &GenUiError{
			Code:     ErrCodeTypeMismatch,
			Context:  context,
			Expected: "text",
			Actual:   val.TypeName(),
		}
	}
	return val.Text, nil
}

func checkedFinite(value float64, context string) (StateValue, *GenUiError) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return StateValue{}, &GenUiError{Code: ErrCodeNonFiniteResult, Context: context}
	}
	return MustNumberValue(value), nil
}

func compareOrdered(left, right StateValue, context string) (int, *GenUiError) {
	if left.Kind == right.Kind {
		switch left.Kind {
		case ValueNumber:
			if math.IsNaN(left.Number) || math.IsNaN(right.Number) {
				return 0, &GenUiError{Code: ErrCodeNonFiniteResult, Context: context}
			}
			return cmp.Compare(left.Number, right.Number), nil
		case ValueText:
			return cmp.Compare(left.Text, right.Text), nil
		case ValueBool:
			if left.Bool == right.Bool {
				return 0, nil
			}
			if !left.Bool && right.Bool {
				return -1, nil
			}
			return 1, nil
		}
	}
	return 0, &GenUiError{
		Code:     ErrCodeTypeMismatch,
		Context:  context,
		Expected: "matching comparable types (number, text, or bool)",
		Actual:   fmt.Sprintf("%s and %s", left.TypeName(), right.TypeName()),
	}
}

func compareSortKeys(left, right StateValue) int {
	if left.Kind != right.Kind {
		return cmp.Compare(left.Kind, right.Kind)
	}
	switch left.Kind {
	case ValueNull:
		return 0
	case ValueBool:
		if left.Bool == right.Bool {
			return 0
		}
		if !left.Bool {
			return -1
		}
		return 1
	case ValueNumber:
		return cmp.Compare(left.Number, right.Number)
	case ValueText:
		return cmp.Compare(left.Text, right.Text)
	case ValueList:
		return cmp.Compare(len(left.List), len(right.List))
	case ValueRecord:
		return cmp.Compare(len(left.Record), len(right.Record))
	default:
		return 0
	}
}
