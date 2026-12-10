package genui

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/expr-lang/expr/vm"
)

// EvalExpr evaluates a compiled GenUI expression against state under limits.
func EvalExpr(ex *Expr, state *StateStore, limits EvalLimits) (StateValue, *GenUiError) {
	if ex == nil || ex.prog == nil {
		return NullValue(), nil
	}
	env := &genuiEvalEnv{
		state:    state,
		limits:   limits,
		subProgs: ex.subProgs,
	}
	return env.runProg(ex.prog)
}

// EvalTemplate evaluates a compiled `${...}` template against state under limits.
func EvalTemplate(template *Template, state *StateStore, limits EvalLimits) (string, *GenUiError) {
	if template == nil {
		return "", nil
	}
	var out strings.Builder
	steps := 0
	for i := range template.Parts {
		steps++
		if steps > limits.MaxSteps {
			return "", &GenUiError{Code: ErrCodeStepLimitExceeded, Limit: limits.MaxSteps}
		}
		p := &template.Parts[i]
		if !p.IsExpr {
			out.WriteString(p.Text)
		} else {
			v, gerr := EvalExpr(p.Expr, state, limits)
			if gerr != nil {
				return "", gerr
			}
			out.WriteString(v.ToDisplayString())
		}
		if out.Len() > limits.MaxStringLen {
			return "", &GenUiError{Code: ErrCodeStringLimitExceeded, Limit: limits.MaxStringLen}
		}
	}
	return out.String(), nil
}

type localBinding struct {
	name  string
	value StateValue
}

type genuiEvalEnv struct {
	state    *StateStore
	limits   EvalLimits
	steps    int
	depth    int
	locals   []localBinding
	subProgs []subProgram
	lastErr  *GenUiError
}

func (e *genuiEvalEnv) fail(gerr *GenUiError) (StateValue, error) {
	e.lastErr = gerr
	return NullValue(), gerr
}

func (e *genuiEvalEnv) step() error {
	e.steps++
	if e.steps > e.limits.MaxSteps {
		e.lastErr = &GenUiError{Code: ErrCodeStepLimitExceeded, Limit: e.limits.MaxSteps}
		return e.lastErr
	}
	return nil
}

func (e *genuiEvalEnv) runProg(prog *vm.Program) (StateValue, *GenUiError) {
	e.depth++
	if e.depth > e.limits.MaxDepth {
		e.depth--
		gerr := &GenUiError{Code: ErrCodeDepthLimitExceeded, Limit: e.limits.MaxDepth}
		e.lastErr = gerr
		return NullValue(), gerr
	}
	defer func() { e.depth-- }()

	var machine vm.VM
	raw, err := machine.Run(prog, e)
	if err != nil {
		if e.lastErr != nil {
			return NullValue(), e.lastErr
		}
		return NullValue(), &GenUiError{Code: ErrCodeExprParse, Message: err.Error()}
	}
	val, ok := raw.(StateValue)
	if !ok {
		return NullValue(), &GenUiError{Code: ErrCodeTypeMismatch, Expected: "StateValue", Actual: fmt.Sprintf("%T", raw)}
	}
	return val, nil
}

func (e *genuiEvalEnv) NullVal() StateValue         { return NullValue() }
func (e *genuiEvalEnv) BoolLit(b bool) StateValue   { return BoolValue(b) }
func (e *genuiEvalEnv) NumLit(n float64) StateValue { return MustNumberValue(n) }
func (e *genuiEvalEnv) StrLit(s string) StateValue  { return TextValue(s) }
func (e *genuiEvalEnv) Truthy(v StateValue) bool    { return v.IsTruthy() }

func (e *genuiEvalEnv) Var(name string) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	for _, b := range slices.Backward(e.locals) {
		if b.name == name {
			return b.value.Clone(), nil
		}
	}
	if e.state != nil {
		if v, ok := e.state.Get(name); ok {
			return v.Clone(), nil
		}
	}
	return e.fail(&GenUiError{Code: ErrCodeUndefinedVariable, Name: name})
}

func (e *genuiEvalEnv) MakeList(items ...StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	if len(items) > e.limits.MaxCollectionLen {
		return e.fail(&GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: e.limits.MaxCollectionLen})
	}
	return ListValue(items), nil
}

func (e *genuiEvalEnv) MakeRecord(kv ...StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	pairs := len(kv) / 2
	if pairs > e.limits.MaxCollectionLen {
		return e.fail(&GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: e.limits.MaxCollectionLen})
	}
	entries := make([]RecordEntry, 0, pairs)
	for i := 0; i+1 < len(kv); i += 2 {
		entries = append(entries, RecordEntry{Key: kv[i].ToDisplayString(), Value: kv[i+1]})
	}
	return RecordValue(entries), nil
}

func (e *genuiEvalEnv) Index(target, prop StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	if target.Kind == ValueNull {
		return NullValue(), nil
	}
	switch target.Kind {
	case ValueRecord:
		if prop.Kind != ValueText {
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "record index", Expected: "text", Actual: prop.TypeName()})
		}
		if v, ok := target.GetField(prop.Text); ok {
			return v.Clone(), nil
		}
		return NullValue(), nil
	case ValueList:
		if prop.Kind != ValueNumber || prop.Number < 0 || math.Trunc(prop.Number) != prop.Number {
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "list index", Expected: "non-negative integer", Actual: prop.TypeName()})
		}
		idx := int(prop.Number)
		if idx < 0 || idx >= len(target.List) {
			return NullValue(), nil
		}
		return target.List[idx].Clone(), nil
	default:
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "index/field access", Expected: "list or record", Actual: target.TypeName()})
	}
}

func (e *genuiEvalEnv) Neg(v StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	n, gerr := expectNumber(v, "unary '-'")
	if gerr != nil {
		return e.fail(gerr)
	}
	return e.checkedNumber(-n)
}

func (e *genuiEvalEnv) Pos(v StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	n, gerr := expectNumber(v, "unary '+'")
	if gerr != nil {
		return e.fail(gerr)
	}
	return e.checkedNumber(n)
}

func (e *genuiEvalEnv) Not(v StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	return BoolValue(!v.IsTruthy()), nil
}

func (e *genuiEvalEnv) Add(a, b StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	if a.Kind == ValueText || b.Kind == ValueText {
		s := a.ToDisplayString() + b.ToDisplayString()
		if len(s) > e.limits.MaxStringLen {
			return e.fail(&GenUiError{Code: ErrCodeStringLimitExceeded, Limit: e.limits.MaxStringLen})
		}
		return TextValue(s), nil
	}
	na, ga := expectNumber(a, "'+'")
	if ga != nil {
		return e.fail(ga)
	}
	nb, gb := expectNumber(b, "'+'")
	if gb != nil {
		return e.fail(gb)
	}
	return e.checkedNumber(na + nb)
}

func (e *genuiEvalEnv) Sub(a, b StateValue) (StateValue, error) {
	return e.binNum("-", a, b, func(x, y float64) (float64, *GenUiError) { return x - y, nil })
}

func (e *genuiEvalEnv) Mul(a, b StateValue) (StateValue, error) {
	return e.binNum("*", a, b, func(x, y float64) (float64, *GenUiError) { return x * y, nil })
}

func (e *genuiEvalEnv) Div(a, b StateValue) (StateValue, error) {
	return e.binNum("/", a, b, func(x, y float64) (float64, *GenUiError) {
		if y == 0 {
			return 0, &GenUiError{Code: ErrCodeDivisionByZero}
		}
		return x / y, nil
	})
}

func (e *genuiEvalEnv) Mod(a, b StateValue) (StateValue, error) {
	return e.binNum("%", a, b, func(x, y float64) (float64, *GenUiError) {
		if y == 0 {
			return 0, &GenUiError{Code: ErrCodeDivisionByZero}
		}
		return math.Mod(x, y), nil
	})
}

func (e *genuiEvalEnv) Pow(a, b StateValue) (StateValue, error) {
	return e.binNum("^", a, b, func(x, y float64) (float64, *GenUiError) { return math.Pow(x, y), nil })
}

func (e *genuiEvalEnv) binNum(op string, a, b StateValue, fn func(float64, float64) (float64, *GenUiError)) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	na, ga := expectNumber(a, "'"+op+"'")
	if ga != nil {
		return e.fail(ga)
	}
	nb, gb := expectNumber(b, "'"+op+"'")
	if gb != nil {
		return e.fail(gb)
	}
	res, gerr := fn(na, nb)
	if gerr != nil {
		return e.fail(gerr)
	}
	return e.checkedNumber(res)
}

func (e *genuiEvalEnv) Eq(a, b StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	return BoolValue(a.StructuralEq(b)), nil
}

func (e *genuiEvalEnv) Ne(a, b StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	return BoolValue(!a.StructuralEq(b)), nil
}

func (e *genuiEvalEnv) Lt(a, b StateValue) (StateValue, error) {
	return e.cmpOrd("<", a, b, func(c int) bool { return c < 0 })
}
func (e *genuiEvalEnv) Le(a, b StateValue) (StateValue, error) {
	return e.cmpOrd("<=", a, b, func(c int) bool { return c <= 0 })
}
func (e *genuiEvalEnv) Gt(a, b StateValue) (StateValue, error) {
	return e.cmpOrd(">", a, b, func(c int) bool { return c > 0 })
}
func (e *genuiEvalEnv) Ge(a, b StateValue) (StateValue, error) {
	return e.cmpOrd(">=", a, b, func(c int) bool { return c >= 0 })
}

func (e *genuiEvalEnv) cmpOrd(op string, a, b StateValue, pred func(int) bool) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	ord, gerr := compareOrdered(a, b, op)
	if gerr != nil {
		return e.fail(gerr)
	}
	return BoolValue(pred(ord)), nil
}

func (e *genuiEvalEnv) Tpl(parts ...StateValue) (StateValue, error) {
	var sb strings.Builder
	for _, p := range parts {
		if err := e.step(); err != nil {
			return NullValue(), err
		}
		sb.WriteString(p.ToDisplayString())
		if sb.Len() > e.limits.MaxStringLen {
			return e.fail(&GenUiError{Code: ErrCodeStringLimitExceeded, Limit: e.limits.MaxStringLen})
		}
	}
	return TextValue(sb.String()), nil
}

func (e *genuiEvalEnv) Coalesce(subIDs ...StateValue) (StateValue, error) {
	for _, idVal := range subIDs {
		idx := int(idVal.Number)
		if idx < 0 || idx >= len(e.subProgs) {
			continue
		}
		v, gerr := e.runProg(e.subProgs[idx].prog)
		if gerr != nil {
			return NullValue(), gerr
		}
		if v.Kind != ValueNull {
			return v, nil
		}
	}
	return NullValue(), nil
}

func (e *genuiEvalEnv) evalSubWith(sub subProgram, item StateValue, idx int) (StateValue, *GenUiError) {
	saved := len(e.locals)
	e.locals = append(e.locals, localBinding{name: sub.param, value: item})
	if sub.hasIndexParam {
		e.locals = append(e.locals, localBinding{name: sub.indexParam, value: MustNumberValue(float64(idx))})
	}
	v, gerr := e.runProg(sub.prog)
	e.locals = e.locals[:saved]
	return v, gerr
}

func (e *genuiEvalEnv) HoMap(listVal, subIDVal StateValue) (StateValue, error) {
	if listVal.Kind != ValueList {
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "map", Expected: "list", Actual: listVal.TypeName()})
	}
	sub := e.subProgs[int(subIDVal.Number)]
	out := make([]StateValue, 0, len(listVal.List))
	for i, item := range listVal.List {
		if err := e.step(); err != nil {
			return NullValue(), err
		}
		v, gerr := e.evalSubWith(sub, item, i)
		if gerr != nil {
			return NullValue(), gerr
		}
		out = append(out, v)
		if len(out) > e.limits.MaxCollectionLen {
			return e.fail(&GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: e.limits.MaxCollectionLen})
		}
	}
	return ListValue(out), nil
}

func (e *genuiEvalEnv) HoFilter(listVal, subIDVal StateValue) (StateValue, error) {
	if listVal.Kind != ValueList {
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "filter", Expected: "list", Actual: listVal.TypeName()})
	}
	sub := e.subProgs[int(subIDVal.Number)]
	out := make([]StateValue, 0, len(listVal.List))
	for i, item := range listVal.List {
		if err := e.step(); err != nil {
			return NullValue(), err
		}
		v, gerr := e.evalSubWith(sub, item, i)
		if gerr != nil {
			return NullValue(), gerr
		}
		if v.IsTruthy() {
			out = append(out, item.Clone())
		}
	}
	return ListValue(out), nil
}

func (e *genuiEvalEnv) HoSortBy(listVal, subIDVal, descVal StateValue) (StateValue, error) {
	if listVal.Kind != ValueList {
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "sort_by", Expected: "list", Actual: listVal.TypeName()})
	}
	sub := e.subProgs[int(subIDVal.Number)]
	type keyed struct {
		item StateValue
		key  StateValue
	}
	pairs := make([]keyed, len(listVal.List))
	for i, item := range listVal.List {
		if err := e.step(); err != nil {
			return NullValue(), err
		}
		k, gerr := e.evalSubWith(sub, item, i)
		if gerr != nil {
			return NullValue(), gerr
		}
		pairs[i] = keyed{item: item.Clone(), key: k}
	}
	desc := descVal.IsTruthy()
	slices.SortStableFunc(pairs, func(a, b keyed) int {
		c := compareSortKeys(a.key, b.key)
		if desc {
			return -c
		}
		return c
	})
	out := make([]StateValue, len(pairs))
	for i, p := range pairs {
		out[i] = p.item
	}
	return ListValue(out), nil
}

func (e *genuiEvalEnv) HoAny(listVal, subIDVal StateValue) (StateValue, error) {
	if listVal.Kind != ValueList {
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "any", Expected: "list", Actual: listVal.TypeName()})
	}
	sub := e.subProgs[int(subIDVal.Number)]
	for i, item := range listVal.List {
		if err := e.step(); err != nil {
			return NullValue(), err
		}
		v, gerr := e.evalSubWith(sub, item, i)
		if gerr != nil {
			return NullValue(), gerr
		}
		if v.IsTruthy() {
			return BoolValue(true), nil
		}
	}
	return BoolValue(false), nil
}

func (e *genuiEvalEnv) HoAll(listVal, subIDVal StateValue) (StateValue, error) {
	if listVal.Kind != ValueList {
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "all", Expected: "list", Actual: listVal.TypeName()})
	}
	sub := e.subProgs[int(subIDVal.Number)]
	for i, item := range listVal.List {
		if err := e.step(); err != nil {
			return NullValue(), err
		}
		v, gerr := e.evalSubWith(sub, item, i)
		if gerr != nil {
			return NullValue(), gerr
		}
		if !v.IsTruthy() {
			return BoolValue(false), nil
		}
	}
	return BoolValue(true), nil
}
