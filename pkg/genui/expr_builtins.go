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
			total := 0.0
			for _, n := range nums {
				total += n
			}
			return e.checkedNumber(total)
		default: // avg
			total := 0.0
			for _, n := range nums {
				total += n
			}
			return e.checkedNumber(total / float64(len(nums)))
		}
	case "clamp":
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
	case "abs":
		n, g := expectNumber(args[0], "abs")
		if g != nil {
			return e.fail(g)
		}
		return e.checkedNumber(math.Abs(n))
	case "floor":
		n, g := expectNumber(args[0], "floor")
		if g != nil {
			return e.fail(g)
		}
		return e.checkedNumber(math.Floor(n))
	case "ceil":
		n, g := expectNumber(args[0], "ceil")
		if g != nil {
			return e.fail(g)
		}
		return e.checkedNumber(math.Ceil(n))
	case "round":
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
	case "pow":
		b, gb := expectNumber(args[0], "pow")
		if gb != nil {
			return e.fail(gb)
		}
		ex, ge := expectNumber(args[1], "pow")
		if ge != nil {
			return e.fail(ge)
		}
		return e.checkedNumber(math.Pow(b, ex))
	case "sqrt":
		n, g := expectNumber(args[0], "sqrt")
		if g != nil {
			return e.fail(g)
		}
		if n < 0 {
			return e.fail(&GenUiError{Code: ErrCodeNonFiniteResult})
		}
		return e.checkedNumber(math.Sqrt(n))
	case "ln":
		n, g := expectNumber(args[0], "ln")
		if g != nil {
			return e.fail(g)
		}
		if n <= 0 {
			return e.fail(&GenUiError{Code: ErrCodeNonFiniteResult})
		}
		return e.checkedNumber(math.Log(n))
	case "log10":
		n, g := expectNumber(args[0], "log10")
		if g != nil {
			return e.fail(g)
		}
		if n <= 0 {
			return e.fail(&GenUiError{Code: ErrCodeNonFiniteResult})
		}
		return e.checkedNumber(math.Log10(n))
	case "len":
		switch args[0].Kind {
		case ValueList:
			return MustNumberValue(float64(len(args[0].List))), nil
		case ValueText:
			return MustNumberValue(float64(utf8.RuneCountInString(args[0].Text))), nil
		case ValueRecord:
			return MustNumberValue(float64(len(args[0].Record))), nil
		default:
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "len", Expected: "list, text, or record", Actual: args[0].TypeName()})
		}
	case "range":
		return e.evalRange(args)
	case "format":
		return e.evalFormat(args)
	case "contains":
		switch args[0].Kind {
		case ValueText:
			if args[1].Kind != ValueText {
				return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "contains", Expected: "text", Actual: args[1].TypeName()})
			}
			return BoolValue(strings.Contains(args[0].Text, args[1].Text)), nil
		case ValueList:
			for _, it := range args[0].List {
				if it.StructuralEq(args[1]) {
					return BoolValue(true), nil
				}
			}
			return BoolValue(false), nil
		case ValueRecord:
			if args[1].Kind != ValueText {
				return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "contains", Expected: "text", Actual: args[1].TypeName()})
			}
			_, ok := args[0].GetField(args[1].Text)
			return BoolValue(ok), nil
		default:
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "contains", Expected: "text, list, or record", Actual: args[0].TypeName()})
		}
	case "lower", "upper", "trim":
		if args[0].Kind != ValueText {
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: name, Expected: "text", Actual: args[0].TypeName()})
		}
		switch name {
		case "lower":
			return TextValue(strings.ToLower(args[0].Text)), nil
		case "upper":
			return TextValue(strings.ToUpper(args[0].Text)), nil
		default:
			return TextValue(strings.TrimSpace(args[0].Text)), nil
		}
	case "concat":
		if len(args) == 0 {
			return TextValue(""), nil
		}
		if args[0].Kind == ValueList {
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
		var sb strings.Builder
		for _, a := range args {
			sb.WriteString(a.ToDisplayString())
			if sb.Len() > e.limits.MaxStringLen {
				return e.fail(&GenUiError{Code: ErrCodeStringLimitExceeded, Limit: e.limits.MaxStringLen})
			}
		}
		return TextValue(sb.String()), nil
	case "str":
		return TextValue(args[0].ToDisplayString()), nil
	case "num":
		switch args[0].Kind {
		case ValueNumber:
			return args[0], nil
		case ValueBool:
			if args[0].Bool {
				return MustNumberValue(1), nil
			}
			return MustNumberValue(0), nil
		case ValueText:
			n, err := strconv.ParseFloat(strings.TrimSpace(args[0].Text), 64)
			if err != nil {
				return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "num", Expected: "numeric text", Actual: args[0].Text})
			}
			return e.checkedNumber(n)
		default:
			return e.fail(&GenUiError{Code: ErrCodeTypeMismatch, Context: "num", Expected: "number, bool, or numeric text", Actual: args[0].TypeName()})
		}
	default:
		return e.fail(&GenUiError{Code: ErrCodeUnknownFunction, Name: name})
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
