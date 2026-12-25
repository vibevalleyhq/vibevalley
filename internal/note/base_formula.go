package note

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type formulaValKind uint8

const (
	formulaValEmpty formulaValKind = iota
	formulaValNumber
	formulaValBool
	formulaValText
	formulaValList
)

type formulaVal struct {
	kind   formulaValKind
	number float64
	boolV  bool
	text   string
	list   []string
}

func formulaValFromCell(cell *protocol.BaseCellValue) formulaVal {
	if cell == nil {
		return formulaVal{kind: formulaValEmpty}
	}
	switch cell.Tag {
	case protocol.BaseCellValueTagBool:
		return formulaVal{kind: formulaValBool, boolV: cell.Bool}
	case protocol.BaseCellValueTagNumber, protocol.BaseCellValueTagProgress:
		n, _ := cellAsNumber(*cell)
		return formulaVal{kind: formulaValNumber, number: n}
	case protocol.BaseCellValueTagStrings:
		return formulaVal{kind: formulaValList, list: append([]string(nil), cell.Strings...)}
	case protocol.BaseCellValueTagCompare:
		labels := make([]string, len(cell.Shots))
		for i, p := range cell.Shots {
			labels[i] = p.Label
		}
		return formulaVal{kind: formulaValList, list: labels}
	default:
		return formulaVal{kind: formulaValText, text: CellAsText(*cell)}
	}
}

func (v formulaVal) asNumber() (float64, error) {
	switch v.kind {
	case formulaValNumber:
		return v.number, nil
	case formulaValBool:
		if v.boolV {
			return 1.0, nil
		}
		return 0.0, nil
	case formulaValEmpty:
		return 0.0, nil
	case formulaValText:
		t := strings.TrimSpace(v.text)
		if t == "" {
			return 0.0, nil
		}
		n, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return 0, invalidInputErr(fmt.Sprintf("non-numeric text: %s", v.text), nil)
		}
		return n, nil
	case formulaValList:
		return 0, invalidInputErr("list value is not numeric", nil)
	default:
		return 0.0, nil
	}
}

func (v formulaVal) asBool() bool {
	switch v.kind {
	case formulaValBool:
		return v.boolV
	case formulaValNumber:
		return v.number != 0.0 && !math.IsNaN(v.number)
	case formulaValText:
		return strings.TrimSpace(v.text) != ""
	case formulaValList:
		return len(v.list) > 0
	default:
		return false
	}
}

func (v formulaVal) intoText() string {
	switch v.kind {
	case formulaValText:
		return v.text
	case formulaValNumber:
		return formatJsNumber(v.number)
	case formulaValBool:
		if v.boolV {
			return "true"
		}
		return "false"
	case formulaValList:
		return strings.Join(v.list, ", ")
	default:
		return ""
	}
}

func (v formulaVal) countUnits() int {
	switch v.kind {
	case formulaValEmpty:
		return 0
	case formulaValList:
		return len(v.list)
	case formulaValText:
		if strings.TrimSpace(v.text) != "" {
			return 1
		}
		return 0
	case formulaValNumber, formulaValBool:
		return 1
	default:
		return 0
	}
}

func formulaValToCell(v formulaVal) protocol.BaseCellValue {
	switch v.kind {
	case formulaValNumber:
		if isFinite(v.number) {
			return protocol.BaseCellValue{Tag: protocol.BaseCellValueTagNumber, Number: protocol.JsNumber(v.number)}
		}
		return TextCell("—")
	case formulaValBool:
		return protocol.BaseCellValue{Tag: protocol.BaseCellValueTagBool, Bool: v.boolV}
	case formulaValText:
		return TextCell(v.text)
	case formulaValList:
		return protocol.BaseCellValue{Tag: protocol.BaseCellValueTagStrings, Strings: protocol.NonNilSlice(v.list)}
	default:
		return TextCell("")
	}
}

func compareFormulaValues(lhs, rhs formulaVal) int {
	if lhs.kind == formulaValEmpty && rhs.kind == formulaValEmpty {
		return 0
	}
	if lhs.kind == formulaValNumber || rhs.kind == formulaValNumber {
		if na, errA := lhs.asNumber(); errA == nil {
			if nb, errB := rhs.asNumber(); errB == nil {
				return compareFloat(na, nb)
			}
		}
	}
	if lhs.kind == formulaValBool && rhs.kind == formulaValBool {
		if lhs.boolV == rhs.boolV {
			return 0
		}
		if !lhs.boolV && rhs.boolV {
			return -1
		}
		return 1
	}
	return strings.Compare(lhs.intoText(), rhs.intoText())
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }
func isASCIIAlpha(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

const maxFormulaDepth = 64

// baseFormulaEnv is the strongly-typed expr-lang/expr evaluation environment.
type baseFormulaEnv struct {
	lookup *columnLookup
	row    *protocol.BaseRow
}

func (e *baseFormulaEnv) Num(n float64) formulaVal {
	return formulaVal{kind: formulaValNumber, number: n}
}
func (e *baseFormulaEnv) Str(s string) formulaVal  { return formulaVal{kind: formulaValText, text: s} }
func (e *baseFormulaEnv) Bool(b bool) formulaVal   { return formulaVal{kind: formulaValBool, boolV: b} }
func (e *baseFormulaEnv) AsBool(v formulaVal) bool { return v.asBool() }
func (e *baseFormulaEnv) Not(v formulaVal) formulaVal {
	return formulaVal{kind: formulaValBool, boolV: !v.asBool()}
}

func (e *baseFormulaEnv) Col(key formulaVal) formulaVal {
	return e.lookup.resolveCell(key.text, e.row)
}

func (e *baseFormulaEnv) Neg(v formulaVal) (formulaVal, error) {
	n, err := v.asNumber()
	if err != nil {
		return formulaVal{}, err
	}
	return formulaVal{kind: formulaValNumber, number: -n}, nil
}

func (e *baseFormulaEnv) Pos(v formulaVal) (formulaVal, error) {
	n, err := v.asNumber()
	if err != nil {
		return formulaVal{}, err
	}
	return formulaVal{kind: formulaValNumber, number: n}, nil
}

func (e *baseFormulaEnv) Add(a, b formulaVal) (formulaVal, error) { return e.arith("+", a, b) }
func (e *baseFormulaEnv) Sub(a, b formulaVal) (formulaVal, error) { return e.arith("-", a, b) }
func (e *baseFormulaEnv) Mul(a, b formulaVal) (formulaVal, error) { return e.arith("*", a, b) }
func (e *baseFormulaEnv) Div(a, b formulaVal) (formulaVal, error) { return e.arith("/", a, b) }

func (e *baseFormulaEnv) arith(op string, a, b formulaVal) (formulaVal, error) {
	na, err := a.asNumber()
	if err != nil {
		return formulaVal{}, err
	}
	nb, err := b.asNumber()
	if err != nil {
		return formulaVal{}, err
	}
	var out float64
	switch op {
	case "+":
		out = na + nb
	case "-":
		out = na - nb
	case "*":
		out = na * nb
	case "/":
		if nb == 0.0 {
			return formulaVal{}, invalidInputErr("division by zero", nil)
		}
		out = na / nb
	}
	if !isFinite(out) {
		return formulaVal{}, invalidInputErr("non-finite result", nil)
	}
	return formulaVal{kind: formulaValNumber, number: out}, nil
}

func (e *baseFormulaEnv) Eq(a, b formulaVal) formulaVal {
	return e.Bool(compareFormulaValues(a, b) == 0)
}
func (e *baseFormulaEnv) Neq(a, b formulaVal) formulaVal {
	return e.Bool(compareFormulaValues(a, b) != 0)
}
func (e *baseFormulaEnv) Lt(a, b formulaVal) formulaVal {
	return e.Bool(compareFormulaValues(a, b) < 0)
}
func (e *baseFormulaEnv) Le(a, b formulaVal) formulaVal {
	return e.Bool(compareFormulaValues(a, b) <= 0)
}
func (e *baseFormulaEnv) Gt(a, b formulaVal) formulaVal {
	return e.Bool(compareFormulaValues(a, b) > 0)
}
func (e *baseFormulaEnv) Ge(a, b formulaVal) formulaVal {
	return e.Bool(compareFormulaValues(a, b) >= 0)
}

func (e *baseFormulaEnv) Concat(args ...formulaVal) formulaVal {
	var sb strings.Builder
	for _, v := range args {
		sb.WriteString(v.intoText())
	}
	return formulaVal{kind: formulaValText, text: sb.String()}
}

func (e *baseFormulaEnv) Count(args ...formulaVal) formulaVal {
	total := 0
	for _, v := range args {
		total += v.countUnits()
	}
	return formulaVal{kind: formulaValNumber, number: float64(total)}
}

// normalizeBaseFormula rewrites Base formula surface syntax ({Col}, <>, =, .5,
// case-insensitive booleans/functions) into clean expr-lang/expr source.
func normalizeBaseFormula(src string) (string, error) {
	var out strings.Builder
	out.Grow(len(src) + 16)
	n := len(src)
	i := 0
	parenDepth := 0

	for i < n {
		ch := src[i]
		if ch == '"' || ch == '\'' {
			quote := ch
			out.WriteByte(quote)
			i++
			closed := false
			for i < n {
				c := src[i]
				out.WriteByte(c)
				i++
				if c == '\\' && i < n {
					out.WriteByte(src[i])
					i++
					continue
				}
				if c == quote {
					closed = true
					break
				}
			}
			if !closed {
				return "", invalidInputErr("unterminated string literal", nil)
			}
			continue
		}
		if ch == '{' {
			i++
			start := i
			for i < n && src[i] != '}' {
				i++
			}
			if i >= n {
				return "", invalidInputErr("unterminated column reference", nil)
			}
			key := strings.TrimSpace(src[start:i])
			if key == "" {
				return "", invalidInputErr("empty column reference", nil)
			}
			i++
			out.WriteString("__fn_col(")
			out.WriteString(strconv.Quote(key))
			out.WriteByte(')')
			continue
		}
		if ch == '(' {
			parenDepth++
			if parenDepth > maxFormulaDepth {
				return "", invalidInputErr("formula nesting too deep", nil)
			}
			out.WriteByte(ch)
			i++
			continue
		}
		if ch == ')' {
			parenDepth--
			out.WriteByte(ch)
			i++
			continue
		}
		if ch == '<' && i+1 < n && src[i+1] == '>' {
			out.WriteString("!=")
			i += 2
			continue
		}
		if (ch == '=' || ch == '!' || ch == '<' || ch == '>') && i+1 < n && src[i+1] == '=' {
			out.WriteByte(ch)
			out.WriteByte('=')
			i += 2
			continue
		}
		if ch == '=' {
			out.WriteString("==")
			i++
			continue
		}
		if ch == '.' && i+1 < n && isASCIIDigit(src[i+1]) && (i == 0 || !isASCIIDigit(src[i-1])) {
			out.WriteString("0.")
			i++
			continue
		}
		if isASCIIAlpha(ch) || ch == '_' {
			start := i
			i++
			for i < n && (isASCIIAlpha(src[i]) || isASCIIDigit(src[i]) || src[i] == '_') {
				i++
			}
			ident := src[start:i]
			lower := asciiLower(ident)
			j := i
			for j < n && (src[j] == ' ' || src[j] == '\t' || src[j] == '\r' || src[j] == '\n') {
				j++
			}
			if j < n && src[j] == '(' {
				out.WriteString("__fn_")
				out.WriteString(lower)
				continue
			}
			if lower == "true" || lower == "false" {
				out.WriteString(lower)
				continue
			}
			return "", invalidInputErr(fmt.Sprintf("unexpected identifier '%s'", ident), nil)
		}
		out.WriteByte(ch)
		i++
	}
	return out.String(), nil
}

type baseFormulaPatcher struct {
	err error
}

func bfCall(name string, args ...ast.Node) ast.Node {
	return &ast.CallNode{
		Callee:    &ast.IdentifierNode{Value: name},
		Arguments: args,
	}
}

// Visit runs in post-order (children are already patched before their parent).
func (p *baseFormulaPatcher) Visit(node *ast.Node) {
	if p.err != nil || node == nil || *node == nil {
		return
	}
	switch x := (*node).(type) {
	case *ast.IntegerNode:
		ast.Patch(node, bfCall("Num", &ast.FloatNode{Value: float64(x.Value)}))
	case *ast.FloatNode:
		ast.Patch(node, bfCall("Num", x))
	case *ast.StringNode:
		ast.Patch(node, bfCall("Str", x))
	case *ast.BoolNode:
		ast.Patch(node, bfCall("Bool", x))
	case *ast.IdentifierNode:
		// Callee identifiers are handled by their enclosing CallNode.
	case *ast.UnaryNode:
		switch x.Operator {
		case "-":
			ast.Patch(node, bfCall("Neg", x.Node))
		case "+":
			ast.Patch(node, bfCall("Pos", x.Node))
		case "!":
			ast.Patch(node, bfCall("Not", x.Node))
		default:
			p.err = invalidInputErr("unsupported unary operator "+x.Operator, nil)
		}
	case *ast.BinaryNode:
		switch x.Operator {
		case "+":
			ast.Patch(node, bfCall("Add", x.Left, x.Right))
		case "-":
			ast.Patch(node, bfCall("Sub", x.Left, x.Right))
		case "*":
			ast.Patch(node, bfCall("Mul", x.Left, x.Right))
		case "/":
			ast.Patch(node, bfCall("Div", x.Left, x.Right))
		case "==":
			ast.Patch(node, bfCall("Eq", x.Left, x.Right))
		case "!=":
			ast.Patch(node, bfCall("Neq", x.Left, x.Right))
		case "<":
			ast.Patch(node, bfCall("Lt", x.Left, x.Right))
		case "<=":
			ast.Patch(node, bfCall("Le", x.Left, x.Right))
		case ">":
			ast.Patch(node, bfCall("Gt", x.Left, x.Right))
		case ">=":
			ast.Patch(node, bfCall("Ge", x.Left, x.Right))
		case "&&", "||":
			ast.Patch(node, bfCall("Bool", &ast.BinaryNode{
				Operator: x.Operator,
				Left:     bfCall("AsBool", x.Left),
				Right:    bfCall("AsBool", x.Right),
			}))
		default:
			p.err = invalidInputErr("unsupported binary operator "+x.Operator, nil)
		}
	case *ast.CallNode:
		ident, ok := x.Callee.(*ast.IdentifierNode)
		if !ok || !strings.HasPrefix(ident.Value, "__fn_") {
			p.err = invalidInputErr("unsupported call expression", nil)
			return
		}
		fnName := strings.TrimPrefix(ident.Value, "__fn_")
		switch fnName {
		case "col":
			if len(x.Arguments) != 1 {
				p.err = invalidInputErr("invalid column reference", nil)
				return
			}
			ast.Patch(node, bfCall("Col", x.Arguments[0]))
		case "if":
			if len(x.Arguments) != 3 {
				p.err = invalidInputErr("if(cond, a, b) requires 3 arguments", nil)
				return
			}
			ast.Patch(node, &ast.ConditionalNode{
				Cond: bfCall("AsBool", x.Arguments[0]),
				Exp1: x.Arguments[1],
				Exp2: x.Arguments[2],
			})
		case "concat":
			ast.Patch(node, bfCall("Concat", x.Arguments...))
		case "count":
			ast.Patch(node, bfCall("Count", x.Arguments...))
		default:
			p.err = invalidInputErr(fmt.Sprintf("unknown function '%s'", fnName), nil)
		}
	default:
		p.err = invalidInputErr("unsupported formula syntax", nil)
	}
}

func compileFormula(formula string) (*vm.Program, error) {
	trimmed := strings.TrimSpace(formula)
	if trimmed == "" {
		return nil, nil
	}
	norm, err := normalizeBaseFormula(trimmed)
	if err != nil {
		return nil, err
	}
	patcher := &baseFormulaPatcher{}
	prog, err := expr.Compile(
		norm,
		expr.Env(&baseFormulaEnv{}),
		expr.DisableAllBuiltins(),
		expr.Patch(patcher),
	)
	if patcher.err != nil {
		return nil, patcher.err
	}
	if err != nil {
		return nil, err
	}
	return prog, nil
}

type columnLookup struct {
	byID        map[string]string
	byName      map[string]string
	byLowerName map[string]string
}

func newColumnLookup(columns []protocol.BaseColumn) columnLookup {
	byID := make(map[string]string, len(columns))
	byName := make(map[string]string, len(columns))
	byLowerName := make(map[string]string, len(columns))
	for _, col := range columns {
		byID[col.ID] = col.ID
		if _, exists := byName[col.Name]; !exists {
			byName[col.Name] = col.ID
		}
		lower := asciiLower(col.Name)
		if _, exists := byLowerName[lower]; !exists {
			byLowerName[lower] = col.ID
		}
	}
	return columnLookup{byID: byID, byName: byName, byLowerName: byLowerName}
}

func (l *columnLookup) resolveCell(key string, row *protocol.BaseRow) formulaVal {
	if row == nil || row.Cells == nil {
		return formulaVal{kind: formulaValEmpty}
	}
	colID, ok := l.byID[key]
	if !ok {
		colID, ok = l.byName[key]
	}
	if !ok {
		colID, ok = l.byLowerName[asciiLower(key)]
	}
	if ok {
		if cell, exists := row.Cells[colID]; exists {
			return formulaValFromCell(&cell)
		}
	}
	if cell, exists := row.Cells[key]; exists {
		return formulaValFromCell(&cell)
	}
	return formulaVal{kind: formulaValEmpty}
}

type compiledFormulaEntry struct {
	colID string
	prog  *vm.Program
	err   error
}

type compiledSheetFormulas struct {
	entries []compiledFormulaEntry
}

func compileSheetFormulas(columns []protocol.BaseColumn) compiledSheetFormulas {
	var entries []compiledFormulaEntry
	for _, col := range columns {
		if col.Kind != protocol.BaseColumnKindFormula {
			continue
		}
		if col.Formula == nil {
			entries = append(entries, compiledFormulaEntry{colID: col.ID})
			continue
		}
		prog, err := compileFormula(*col.Formula)
		entries = append(entries, compiledFormulaEntry{colID: col.ID, prog: prog, err: err})
	}
	return compiledSheetFormulas{entries: entries}
}

func runFormulaProg(machine *vm.VM, prog *vm.Program, lookup *columnLookup, row *protocol.BaseRow) (formulaVal, error) {
	env := &baseFormulaEnv{lookup: lookup, row: row}
	raw, err := machine.Run(prog, env)
	if err != nil {
		return formulaVal{}, err
	}
	val, ok := raw.(formulaVal)
	if !ok {
		return formulaVal{}, errors.New("unexpected formula result type")
	}
	return val, nil
}

func cloneBaseRow(row protocol.BaseRow) protocol.BaseRow {
	out := row
	out.Cells = make(map[string]protocol.BaseCellValue, len(row.Cells))
	for k, v := range row.Cells {
		out.Cells[k] = cloneBaseCellValue(v)
	}
	if row.AnnotationRef != nil {
		cp := *row.AnnotationRef
		if row.AnnotationRef.Number != nil {
			num := *row.AnnotationRef.Number
			cp.Number = &num
		}
		out.AnnotationRef = &cp
	}
	return out
}

func cloneBaseCellValue(v protocol.BaseCellValue) protocol.BaseCellValue {
	out := v
	if v.Strings != nil {
		out.Strings = append([]string(nil), v.Strings...)
	}
	if v.Progress != nil {
		cp := *v.Progress
		if v.Progress.Total != nil {
			t := *v.Progress.Total
			cp.Total = &t
		}
		out.Progress = &cp
	}
	if v.DateRange != nil {
		cp := *v.DateRange
		if v.DateRange.End != nil {
			e := *v.DateRange.End
			cp.End = &e
		}
		out.DateRange = &cp
	}
	if v.AgentRun != nil {
		cp := *v.AgentRun
		if v.AgentRun.Summary != nil {
			s := *v.AgentRun.Summary
			cp.Summary = &s
		}
		if v.AgentRun.SessionId != nil {
			s := *v.AgentRun.SessionId
			cp.SessionId = &s
		}
		if v.AgentRun.SpawnedIssueId != nil {
			s := *v.AgentRun.SpawnedIssueId
			cp.SpawnedIssueId = &s
		}
		out.AgentRun = &cp
	}
	if v.Shots != nil {
		out.Shots = make([]protocol.ComparePair, len(v.Shots))
		for i, shot := range v.Shots {
			cp := shot
			if shot.Before != nil {
				b := *shot.Before
				cp.Before = &b
			}
			if shot.Annotations != nil {
				cp.Annotations = append([]protocol.MediaAnnotation(nil), shot.Annotations...)
			}
			out.Shots[i] = cp
		}
	}
	return out
}

func evaluateRowFormulasCompiled(compiled *compiledSheetFormulas, lookup *columnLookup, row protocol.BaseRow) protocol.BaseRow {
	out := cloneBaseRow(row)
	if len(compiled.entries) == 0 {
		return out
	}
	var machine vm.VM
	for _, entry := range compiled.entries {
		var val protocol.BaseCellValue
		if entry.err != nil {
			val = TextCell("—")
		} else if entry.prog == nil {
			val = TextCell("")
		} else {
			res, err := runFormulaProg(&machine, entry.prog, lookup, &out)
			if err != nil {
				val = TextCell("—")
			} else {
				val = formulaValToCell(res)
			}
		}
		out.Cells[entry.colID] = val
	}
	return out
}

// EvaluateRowFormulas evaluates all BaseColumnKindFormula columns in columns against row
// without panicking, populating computed cells on a cloned BaseRow.
func evaluateRowFormulasImpl(columns []protocol.BaseColumn, row protocol.BaseRow) protocol.BaseRow {
	lookup := newColumnLookup(columns)
	compiled := compileSheetFormulas(columns)
	return evaluateRowFormulasCompiled(&compiled, &lookup, row)
}

// EvaluateFormula evaluates a single deterministic Base formula expression against columns and row.
// Returns a clean fallback string BaseCellValue (text) on syntax or runtime errors.
func evaluateFormula(formula string, columns []protocol.BaseColumn, row *protocol.BaseRow) protocol.BaseCellValue {
	trimmed := strings.TrimSpace(formula)
	if trimmed == "" {
		return TextCell("")
	}
	lookup := newColumnLookup(columns)
	prog, err := compileFormula(trimmed)
	if err != nil {
		return TextCell("—")
	}
	if prog == nil {
		return TextCell("")
	}
	var machine vm.VM
	res, err := runFormulaProg(&machine, prog, &lookup, row)
	if err != nil {
		return TextCell("—")
	}
	return formulaValToCell(res)
}
