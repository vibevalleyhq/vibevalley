package genui

import (
	"encoding/json"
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
		{"coalesce(null, missing_var == null ? null : 1, 'fallback')", ""},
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
		if tc.want == "" {
			continue
		}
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

	// Verify limits (step limit and division by zero).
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

func TestStreamIncrementalUTF8AndRuntimeReactive(t *testing.T) {
	rt := NewRuntime()

	jsonl := strings.Join([]string{
		`{"op":"title","title":"收益分析","subtitle":"实时测算"}`,
		`{"op":"state_init","state":{"principal":10000,"rate":0.05,"active_tab":"overview","show_note":true,"rows":[{"month":"Jan","rev":1200},{"month":"Feb","rev":1800}]}}`,
		`{"op":"set_node","root":true,"node":{"id":"root","kind":"stack","direction":"vertical","gap":16,"children":["m1","s1","tbl","ch","t1"]}}`,
		`{"op":"set_node","node":{"id":"m1","kind":"metric","label":"年化收益","value":"=principal * rate","delta":"+${format(rate,'percent')}","format":"currency"}}`,
		`{"op":"set_node","node":{"id":"s1","kind":"slider","bind":"principal","label":"本金 ${format(principal,'currency')}","min":1000,"max":100000,"step":1000,"unit":"USD"}}`,
		`{"op":"set_node","node":{"id":"tbl","kind":"table","columns":[{"key":"month","label":"Month"},{"key":"rev","label":"Rev","align":"right","format":"currency"}],"rows":"=rows"}}`,
		`{"op":"set_node","node":{"id":"ch","kind":"chart","title":"Revenue","source":{"mode":"reactive","chart_kind":"bar","y_format":"currency","categories":"=map(rows, r => r.month)","series":[{"name":"Rev","values":"=map(rows, r => r.rev * (1 + rate))"}]}}}`,
		`{"op":"set_node","node":{"id":"t1","kind":"tabs","bind":"active_tab","tabs":[{"id":"overview","label":"Overview","children":["note"]},{"id":"detail","label":"Detail","children":[]}]}}`,
		`{"op":"append_child","parent_id":"t1","tab_id":"overview","child_id":"note","node":{"id":"note","kind":"callout","visible":"show_note","callout_kind":"tip","title":"Note","body":"Rate is ${format(rate,'percent')}"}}`,
		`{"op":"done"}`,
	}, "\n") + "\n"

	// Feed byte-by-byte to stress UTF-8 multi-byte boundary splitting!
	raw := []byte(jsonl)
	var allEvents []RuntimeEvent
	for i := 0; i < len(raw); i += 3 {
		end := min(i+3, len(raw))
		allEvents = append(allEvents, rt.PushBytes(raw[i:end])...)
	}
	allEvents = append(allEvents, rt.FinishStream()...)

	for _, ev := range allEvents {
		if ev.Kind == RuntimeEventError {
			t.Fatalf("unexpected stream error on line %d: %v", ev.Line, ev.Error)
		}
	}
	if !rt.IsComplete() {
		t.Fatalf("expected runtime to be complete after done patch")
	}

	// Trailing patch after done must error.
	trailing := rt.PushChunk(`{"op":"title","title":"late"}` + "\n")
	if len(trailing) != 1 || trailing[0].Kind != RuntimeEventError || trailing[0].Error.Code != ErrCodeStreamAlreadyComplete {
		t.Fatalf("expected StreamAlreadyComplete error, got %+v", trailing)
	}

	// Verify dependency tracking.
	deps := rt.DependentNodes("rate")
	wantDeps := "ch,m1,note"
	if strings.Join(deps, ",") != wantDeps {
		t.Fatalf("DependentNodes(rate) = %v, want [%s]", deps, wantDeps)
	}

	doc, err := rt.TryResolveTree()
	if err != nil {
		t.Fatalf("TryResolveTree failed: %v", err)
	}
	m1 := doc.FindNode("m1")
	if m1 == nil || m1.Kind.ValueText != "$500.00" {
		t.Fatalf("unexpected m1 resolved: %+v", m1)
	}
	tbl := doc.FindNode("tbl")
	if tbl == nil || len(tbl.Kind.TableRows) != 2 || tbl.Kind.TableRows[1].Cells[1] != "$1,800.00" {
		t.Fatalf("unexpected tbl resolved: %+v", tbl)
	}
	ch := doc.FindNode("ch")
	if ch == nil || ch.Kind.Chart == nil {
		t.Fatalf("missing resolved chart")
	}
	chartJSON, err := ch.Kind.Chart.ToChartSpecJSON()
	if err != nil {
		t.Fatalf("ToChartSpecJSON failed: %v", err)
	}
	if !strings.Contains(chartJSON, `"type":"bar"`) || !strings.Contains(chartJSON, `"Feb"`) {
		t.Fatalf("unexpected chart spec JSON: %s", chartJSON)
	}

	// User modifies principal -> state_init(overwrite: false) must NOT clobber it.
	dirty, err := rt.SetState("principal", MustNumberValue(20000))
	if err != nil {
		t.Fatalf("SetState failed: %v", err)
	}
	if strings.Join(dirty, ",") != "m1,s1" {
		t.Fatalf("SetState dirty = %v, want [m1 s1]", dirty)
	}
	if _, err := rt.ApplyPatch(PatchOp{
		Op:        OpStateInit,
		State:     map[string]StateValue{"principal": MustNumberValue(5000), "rate": MustNumberValue(0.1)},
		Overwrite: false,
	}); err != nil {
		t.Fatalf("state_init failed: %v", err)
	}
	doc2, err := rt.TryResolveTree()
	if err != nil {
		t.Fatalf("TryResolveTree 2 failed: %v", err)
	}
	// principal stayed 20000, rate became 0.1 -> metric = $2,000.00.
	if got := doc2.FindNode("m1").Kind.ValueText; got != "$2,000.00" {
		t.Fatalf("expected user-modified principal preserved ($2,000.00), got %q", got)
	}

	// Visibility toggle hides note.
	if _, err := rt.SetState("show_note", BoolValue(false)); err != nil {
		t.Fatalf("SetState show_note failed: %v", err)
	}
	doc3 := rt.ResolveTree()
	if doc3.FindNode("note") != nil {
		t.Fatalf("expected note to be hidden when show_note=false")
	}
}

func TestUpdatePropsClearCycleAndRemove(t *testing.T) {
	rt := NewRuntime()
	stack := NewNode("s1", NodeKind{Kind: KindStack, Direction: StackVertical, Children: []string{"c1"}})
	cardTitle := TextExpr("Initial")
	card := NewNode("c1", NodeKind{Kind: KindCard, Title: &cardTitle, Children: []string{"t1"}})
	text := NewNode("t1", NodeKind{Kind: KindText, TextValue: TextExpr("hi")})

	for _, n := range []GenUiNode{stack, card, text} {
		nCopy := n
		if _, err := rt.ApplyPatch(PatchOp{Op: OpSetNode, Node: &nCopy}); err != nil {
			t.Fatalf("set_node %s failed: %v", n.ID, err)
		}
	}

	// Cycle detection: appending s1 inside c1 must fail.
	if _, err := rt.ApplyPatch(PatchOp{Op: OpAppendChild, ParentID: "c1", ChildID: "s1"}); err == nil || err.Code != ErrCodeCycleDetected {
		t.Fatalf("expected CycleDetected, got %v", err)
	}

	// UpdateProps JSON with explicit null clears Title, omitted Subtitle stays Keep.
	var op PatchOp
	if err := json.Unmarshal([]byte(`{"op":"update_props","id":"c1","props":{"kind":"card","title":null}}`), &op); err != nil {
		t.Fatalf("unmarshal update_props failed: %v", err)
	}
	if _, err := rt.ApplyPatch(op); err != nil {
		t.Fatalf("apply update_props failed: %v", err)
	}
	c1Node, _ := rt.Doc().Node("c1")
	if c1Node.Kind.Title != nil {
		t.Fatalf("expected title cleared to nil")
	}

	// Recursive remove of c1 removes c1 and t1, detaches c1 from s1.
	outcome, err := rt.ApplyPatch(PatchOp{Op: OpRemoveNode, ID: "c1", Recursive: true})
	if err != nil {
		t.Fatalf("remove_node failed: %v", err)
	}
	if _, ok := rt.Doc().Node("c1"); ok {
		t.Fatalf("c1 should be removed")
	}
	if _, ok := rt.Doc().Node("t1"); ok {
		t.Fatalf("t1 should be removed recursively")
	}
	if len(outcome.DirtyNodes) != 1 || outcome.DirtyNodes[0] != "s1" {
		t.Fatalf("expected s1 marked dirty after child detach, got %v", outcome.DirtyNodes)
	}
}
