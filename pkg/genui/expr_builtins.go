package genui

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (e *genuiEvalEnv) CallBuiltin(name string, args ...StateValue) (StateValue, error) {
	if err := e.step(); err != nil {
		return NullValue(), err
	}
	switch name {
	case "min", "max", "sum", "avg":
		return evalAggregateBuiltin(e, name, args)
	case "clamp":
		return evalClampBuiltin(e, args)
	case "abs", "floor", "ceil", "sqrt", "ln", "log10":
		return evalUnaryMathBuiltin(e, name, args[0])
	case "round":
		return evalRoundBuiltin(e, args)
	case "pow":
		return evalPowBuiltin(e, args)
	case "len":
		return evalLenBuiltin(e, args[0])
	case "range":
		return e.evalRange(args)
	case "format":
		return e.evalFormat(args)
	case "contains":
		return evalContainsBuiltin(e, args[0], args[1])
	case "lower", "upper", "trim":
		return evalStringCaseBuiltin(e, name, args[0])
	case "concat":
		return evalConcatBuiltin(e, args)
	case "str":
		return TextValue(args[0].ToDisplayString()), nil
	case "num":
		return evalNumBuiltin(e, args[0])
	default:
		return e.fail(&GenUiError{Code: ErrCodeUnknownFunction, Name: name})
	}
}

func evalAggregateBuiltin(e *genuiEvalEnv, name string, args []StateValue) (StateValue, error) {
	nums, gerr := collectNumbers(name, args)
	if gerr != nil {
		return e.fail(gerr)
	}
	if len(nums) == 0 {
		if name == "sum" || name == "avg" {
			return MustNumberValue(0), nil
		}
		return NullValue(), nil
	}
	switch name {
	case "min":
		return e.checkedNumber(slices.Min(nums))
	case "max":
		return e.checkedNumber(slices.Max(nums))
	case "sum":
		return e.checkedNumber(sumFloat64(nums))
	default:
		return e.checkedNumber(sumFloat64(nums) / float64(len(nums)))
	}
}

func sumFloat64(nums []float64) float64 {
	total := 0.0
	for _, n := range nums {
		total += n
	}
	return total
}

func evalClampBuiltin(e *genuiEvalEnv, args []StateValue) (StateValue, error) {
	x, gx := expectNumber(args[0], "clamp")
	if gx != nil {
		return e.fail(gx)
	}
	lo, glo := expectNumber(args[1], "clamp")
	if glo != nil {
		return e.fail(glo)
	}
	hi, ghi := expectNumber(args[2], "clamp")
	if ghi != nil {
		return e.fail(ghi)
	}
	if lo > hi {
		return e.fail(&GenUiError{Code: ErrCodeInvalidRange, Message: "clamp min > max"})
	}
	return e.checkedNumber(min(max(x, lo), hi))
}

func evalUnaryMathBuiltin(e *genuiEvalEnv, name string, arg StateValue) (StateValue, error) {
	n, g := expectNumber(arg, name)
	if g != nil {
		return e.fail(g)
	}
	switch name {
	case "abs":
		return e.checkedNumber(math.Abs(n))
	case "floor":
		return e.checkedNumber(math.Floor(n))
	case "ceil":
		return e.checkedNumber(math.Ceil(n))
	case "sqrt":
		if n < 0 {
			return e.fail(&GenUiError{Code: ErrCodeNonFiniteResult})
		}
		return e.checkedNumber(math.Sqrt(n))
	case "ln":
		if n <= 0 {
			return e.fail(&GenUiError{Code: ErrCodeNonFiniteResult})
		}
		return e.checkedNumber(math.Log(n))
	default: // log10
		if n <= 0 {
			return e.fail(&GenUiError{Code: ErrCodeNonFiniteResult})
		}
		return e.checkedNumber(math.Log10(n))
	}
}

func evalRoundBuiltin(e *genuiEvalEnv, args []StateValue) (StateValue, error) {
	n, g := expectNumber(args[0], "round")
	if g != nil {
		return e.fail(g)
	}
	digits := 0
	if len(args) == 2 {
		d, gd := expectNumber(args[1], "round")
		if gd != nil {
			return e.fail(gd)
		}
		if math.Trunc(d) != d || d < 0 || d > 12 {
			return e.fail(&GenUiError{Code: ErrCodeInvalidRange, Message: "round digits must be 0..12"})
		}
		digits = int(d)
	}
	scale := math.Pow10(digits)
	return e.checkedNumber(math.Round(n*scale) / scale)
}

func evalPowBuiltin(e *genuiEvalEnv, args []StateValue) (StateValue, error) {
	b, gb := expectNumber(args[0], "pow")
	if gb != nil {
		return e.fail(gb)
	}
	ex, ge := expectNumber(args[1], "pow")
	if ge != nil {
		return e.fail(ge)
	}
	return e.checkedNumber(math.Pow(b, ex))
}

func evalLenBuiltin(e *genuiEvalEnv, arg StateValue) (StateValue, error) {
	switch arg.Kind {
	case ValueList:
		return MustNumberValue(float64(len(arg.List))), nil
	case ValueText:
		return MustNumberValue(float64(utf8.RuneCountInString(arg.Text))), nil
	case ValueRecord:
		return MustNumberValue(float64(len(arg.Record))), nil
	default:
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "len", Expected: "list, text, or record", Actual: arg.TypeName()})
	}
}

func evalContainsBuiltin(e *genuiEvalEnv, haystack, needle StateValue) (StateValue, error) {
	switch haystack.Kind {
	case ValueText:
		if needle.Kind != ValueText {
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "contains", Expected: "text", Actual: needle.TypeName()})
		}
		return BoolValue(strings.Contains(haystack.Text, needle.Text)), nil
	case ValueList:
		for _, it := range haystack.List {
			if it.StructuralEq(needle) {
				return BoolValue(true), nil
			}
		}
		return BoolValue(false), nil
	case ValueRecord:
		if needle.Kind != ValueText {
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "contains", Expected: "text", Actual: needle.TypeName()})
		}
		_, ok := haystack.GetField(needle.Text)
		return BoolValue(ok), nil
	default:
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "contains", Expected: "text, list, or record", Actual: haystack.TypeName()})
	}
}

func evalStringCaseBuiltin(e *genuiEvalEnv, name string, arg StateValue) (StateValue, error) {
	if arg.Kind != ValueText {
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: name, Expected: "text", Actual: arg.TypeName()})
	}
	switch name {
	case "lower":
		return TextValue(strings.ToLower(arg.Text)), nil
	case "upper":
		return TextValue(strings.ToUpper(arg.Text)), nil
	default:
		return TextValue(strings.TrimSpace(arg.Text)), nil
	}
}

func evalConcatBuiltin(e *genuiEvalEnv, args []StateValue) (StateValue, error) {
	if len(args) == 0 {
		return TextValue(""), nil
	}
	if args[0].Kind == ValueList {
		return evalConcatListBuiltin(e, args)
	}
	var sb strings.Builder
	for _, a := range args {
		sb.WriteString(a.ToDisplayString())
		if sb.Len() > e.limits.MaxStringLen {
			return e.fail(&GenUiError{Code: ErrCodeStringLimitExceeded, Limit: e.limits.MaxStringLen})
		}
	}
	return TextValue(sb.String()), nil
}

func evalConcatListBuiltin(e *genuiEvalEnv, args []StateValue) (StateValue, error) {
	var out []StateValue
	for _, a := range args {
		if a.Kind == ValueList {
			out = append(out, a.List...)
		} else {
			out = append(out, a.Clone())
		}
		if len(out) > e.limits.MaxCollectionLen {
			return e.fail(&GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: e.limits.MaxCollectionLen})
		}
	}
	return ListValue(out), nil
}

func evalNumBuiltin(e *genuiEvalEnv, arg StateValue) (StateValue, error) {
	switch arg.Kind {
	case ValueNumber:
		return arg, nil
	case ValueBool:
		if arg.Bool {
			return MustNumberValue(1), nil
		}
		return MustNumberValue(0), nil
	case ValueText:
		n, err := strconv.ParseFloat(strings.TrimSpace(arg.Text), 64)
		if err != nil {
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "num", Expected: "numeric text", Actual: arg.Text})
		}
		return e.checkedNumber(n)
	default:
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "num", Expected: "number, bool, or numeric text", Actual: arg.TypeName()})
	}
}

func (e *genuiEvalEnv) evalRange(args []StateValue) (StateValue, error) {
	start, end, step := 0.0, 0.0, 1.0
	var g *GenUiError
	switch len(args) {
	case 1:
		end, g = expectNumber(args[0], "range")
	case 2:
		start, g = expectNumber(args[0], "range")
		if g == nil {
			end, g = expectNumber(args[1], "range")
		}
	case 3:
		start, g = expectNumber(args[0], "range")
		if g == nil {
			end, g = expectNumber(args[1], "range")
		}
		if g == nil {
			step, g = expectNumber(args[2], "range")
		}
	}
	if g != nil {
		return e.fail(g)
	}
	if step == 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return e.fail(&GenUiError{Code: ErrCodeInvalidRange, Message: "range step must be finite and non-zero"})
	}
	var out []StateValue
	for cur := start; (step > 0 && cur < end) || (step < 0 && cur > end); cur += step {
		if err := e.step(); err != nil {
			return NullValue(), err
		}
		if len(out) >= e.limits.MaxCollectionLen {
			return e.fail(&GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: e.limits.MaxCollectionLen})
		}
		out = append(out, MustNumberValue(cur))
	}
	return ListValue(out), nil
}

func (e *genuiEvalEnv) evalFormat(args []StateValue) (StateValue, error) {
	if args[1].Kind != ValueText {
		return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "format", Expected: "text", Actual: args[1].TypeName()})
	}
	kind, gerr := ParseFormatKind(args[1].Text)
	if gerr != nil {
		return e.fail(gerr)
	}
	var prec *uint8
	if len(args) == 3 {
		p, g := expectNumber(args[2], "format")
		if g != nil {
			return e.fail(g)
		}
		if math.Trunc(p) != p || p < 0 || p > 8 {
			return e.fail(&GenUiError{Code: ErrCodeInvalidRange, Message: "format precision must be 0..8"})
		}
		v := uint8(p)
		prec = &v
	}
	formatted, gerr := FormatValue(args[0], kind, prec)
	if gerr != nil {
		return e.fail(gerr)
	}
	return TextValue(formatted), nil
}

func (e *genuiEvalEnv) checkedNumber(n float64) (StateValue, error) {
	v, gerr := NumberValue(n)
	if gerr != nil {
		return e.fail(&GenUiError{Code: ErrCodeNonFiniteResult})
	}
	return v, nil
}

func expectNumber(v StateValue, ctx string) (float64, *GenUiError) {
	if v.Kind != ValueNumber {
		return 0, &GenUiError{Code: ErrCodeTypeMismatch, Context: ctx, Expected: "number", Actual: v.TypeName()}
	}
	return v.Number, nil
}

func collectNumbers(name string, args []StateValue) ([]float64, *GenUiError) {
	if len(args) == 1 && args[0].Kind == ValueList {
		nums := make([]float64, 0, len(args[0].List))
		for _, item := range args[0].List {
			if item.Kind == ValueNull {
				continue
			}
			n, g := expectNumber(item, name)
			if g != nil {
				return nil, g
			}
			nums = append(nums, n)
		}
		return nums, nil
	}
	nums := make([]float64, 0, len(args))
	for _, a := range args {
		n, g := expectNumber(a, name)
		if g != nil {
			return nil, g
		}
		nums = append(nums, n)
	}
	return nums, nil
}

func compareOrdered(a, b StateValue, op string) (int, *GenUiError) {
	if a.Kind != b.Kind {
		return 0, &GenUiError{Code: ErrCodeTypeMismatch, Context: op, Expected: a.TypeName(), Actual: b.TypeName()}
	}
	switch a.Kind {
	case ValueNumber:
		return cmp.Compare(a.Number, b.Number), nil
	case ValueText:
		return cmp.Compare(a.Text, b.Text), nil
	case ValueBool:
		if a.Bool == b.Bool {
			return 0, nil
		}
		if !a.Bool {
			return -1, nil
		}
		return 1, nil
	default:
		return 0, &GenUiError{Code: ErrCodeTypeMismatch, Context: op, Expected: "number, text, or bool", Actual: a.TypeName()}
	}
}

func compareSortKeys(a, b StateValue) int {
	rank := func(k ValueKind) int {
		switch k {
		case ValueNull:
			return 0
		case ValueBool:
			return 1
		case ValueNumber:
			return 2
		case ValueText:
			return 3
		case ValueList:
			return 4
		default:
			return 5
		}
	}
	if a.Kind != b.Kind {
		return cmp.Compare(rank(a.Kind), rank(b.Kind))
	}
	switch a.Kind {
	case ValueNull:
		return 0
	case ValueBool:
		if a.Bool == b.Bool {
			return 0
		}
		if !a.Bool {
			return -1
		}
		return 1
	case ValueNumber:
		return cmp.Compare(a.Number, b.Number)
	case ValueText:
		return cmp.Compare(a.Text, b.Text)
	default:
		return cmp.Compare(a.ToDisplayString(), b.ToDisplayString())
	}
}
