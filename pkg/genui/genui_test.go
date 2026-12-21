package genui

import (
	"strings"
	"testing"
)

func TestExprEvalAndBuiltins(t *testing.T) {
	st := NewStateStore()
	st.Set("price", MustNumberValue(1200))
	st.Set("rate", MustNumberValue(0.125))
	st.Set("name", TextValue("  VibeValley  "))
	st.Set("flag", BoolValue(true))
	st.Set("items", ListValue([]StateValue{
		RecordValue([]RecordEntry{{Key: "name", Value: TextValue("B")}, {Key: "score", Value: MustNumberValue(30)}}),
		RecordValue([]RecordEntry{{Key: "name", Value: TextValue("A")}, {Key: "score", Value: MustNumberValue(80)}}),
		RecordValue([]RecordEntry{{Key: "name", Value: TextValue("C")}, {Key: "score", Value: MustNumberValue(50)}}),
	}))

	cases := []struct {
		expr string
		want string
	}{
		{"=price * (1 + rate)", "1350"},
		{"2 ^ 3 ^ 2", "512"},
		{"flag ? 'yes' : 'no'", "yes"},
		{"if(false, 1, 2)", "2"},
		{"coalesce(null, 'ok')", "ok"},
		{"format(price, 'currency')", "$1,200.00"},
		{"format(rate, 'percent', 1)", "12.5%"},
		{"format(1250000, 'compact', 1)", "1.3M"},
		{"format(125, 'duration')", "2m 5s"},
		{"upper(trim(name))", "VIBEVALLEY"},
		{"lower('ABC')", "abc"},
		{"contains(trim(name), 'Valley')", "true"},
		{"clamp(150, 0, 100)", "100"},
		{"round(3.14159, 2)", "3.14"},
		{"floor(3.9) + ceil(1.1) + abs(-5) + sqrt(9)", "13"},
		{"sum(range(1, 5))", "10"},
		{"avg([10, 20, null, 30])", "20"},
		{"min(4, 2, 9)", "2"},
		{"max([4, 2, 9])", "9"},
		{"len(items)", "3"},
		{"len('中文ab')", "4"},
		{"num('42.5')", "42.5"},
		{"str(123)", "123"},
		{"concat([1, 2], [3], 4)", "[1, 2, 3, 4]"},
		{"concat('a', 1, true)", "a1true"},
		{"map(items, x => x.score * 2)", "[60, 160, 100]"},
		{"map(filter(items, x => x.score >= 50), x => x.name)", "[A, C]"},
		{"map(sort_by(items, x => x.score, 'desc'), (x, i) => \"${i}:${x.name}\")", "[0:A, 1:C, 2:B]"},
		{"any(items, x => x.score > 70)", "true"},
		{"all(items, x => x.score > 40)", "false"},
		{"$price + 50", "1250"},
	}

	for _, tc := range cases {
		expr, err := ParseExpr(tc.expr)
		if err != nil {
			t.Fatalf("ParseExpr(%q) failed: %v", tc.expr, err)
		}
		val, err := EvalExpr(expr, st, DefaultEvalLimits())
		if err != nil {
			t.Fatalf("EvalExpr(%q) failed: %v", tc.expr, err)
		}
		if got := val.ToDisplayString(); got != tc.want {
			t.Errorf("EvalExpr(%q) = %q, want %q", tc.expr, got, tc.want)
		}
	}

	// Verify short-circuiting does not evaluate RHS division by zero.
	expr, err := ParseExpr("false && (1 / 0 == 0)")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	v, err := EvalExpr(expr, st, DefaultEvalLimits())
	if err != nil || v.Kind != ValueBool || v.Bool {
		t.Fatalf("short-circuit && failed: v=%+v err=%v", v, err)
	}

	// Verify limits (collection limit and division by zero).
	divExpr, _ := ParseExpr("1 / 0")
	if _, err := EvalExpr(divExpr, st, DefaultEvalLimits()); err == nil || err.Code != ErrCodeDivisionByZero {
		t.Fatalf("expected division by zero error, got %v", err)
	}
	rangeExpr, _ := ParseExpr("range(0, 100)")
	smallLimits := DefaultEvalLimits()
	smallLimits.MaxCollectionLen = 10
	if _, err := EvalExpr(rangeExpr, st, smallLimits); err == nil || err.Code != ErrCodeCollectionLimitExceeded {
		t.Fatalf("expected collection limit error, got %v", err)
	}
}

func TestTemplatesAndReferencedKeys(t *testing.T) {
	tpl, err := ParseTemplate(`Hello ${name}, total=\${escaped} ${sum(map(items, x => x.score + bonus))}`)
	if err != nil {
		t.Fatalf("ParseTemplate failed: %v", err)
	}
	keys := TemplateReferencedKeys(tpl)
	wantKeys := "bonus,items,name"
	if strings.Join(keys, ",") != wantKeys {
		t.Fatalf("TemplateReferencedKeys = %v, want [%s]", keys, wantKeys)
	}

	st := NewStateStore()
	st.Set("name", TextValue("Alice"))
	st.Set("bonus", MustNumberValue(5))
	st.Set("items", ListValue([]StateValue{
		RecordValue([]RecordEntry{{Key: "score", Value: MustNumberValue(10)}}),
		RecordValue([]RecordEntry{{Key: "score", Value: MustNumberValue(20)}}),
	}))
	out, err := EvalTemplate(tpl, st, DefaultEvalLimits())
	if err != nil {
		t.Fatalf("EvalTemplate failed: %v", err)
	}
	want := "Hello Alice, total=${escaped} 40"
	if out != want {
		t.Fatalf("EvalTemplate = %q, want %q", out, want)
	}
}

func TestRuntimeDependencyTrackingAndUserEditProtection(t *testing.T) {
	rt := NewRuntime()
	var stream ComponentStream
	const src = `<Slider label="Principal" bind="principal" min="1000" max="50000" step="1000" initial="10000"/>
<Metric label="Annual Yield" value="principal * 0.05" format="currency"/>
<Chart label="Plan" bind="plan" categories="Half|Full" values="principal * 0.025|principal * 0.05"/>`
	if err := stream.Push(rt, src, true); err != nil {
		t.Fatalf("Push failed: %v", err)
	}
	deps := rt.DependentNodes("principal")
	if strings.Join(deps, ",") != "1,2,3" {
		t.Fatalf("DependentNodes(principal) = %v, want [1 2 3]", deps)
	}
	dirty, err := rt.SetState("principal", MustNumberValue(20000))
	if err != nil {
		t.Fatalf("SetState failed: %v", err)
	}
	if strings.Join(dirty, ",") != "1,2,3" {
		t.Fatalf("SetState dirty = %v, want [1 2 3]", dirty)
	}
	if err := rt.initState("principal", MustNumberValue(5000)); err != nil {
		t.Fatalf("initState failed: %v", err)
	}
	doc, err := rt.TryResolveTree()
	if err != nil {
		t.Fatalf("TryResolveTree failed: %v", err)
	}
	if got := doc.FindNode("2").Kind.ValueText; got != "$1,000.00" {
		t.Fatalf("expected user-modified principal preserved ($1,000.00), got %q", got)
	}
}
