package js

import (
	"fmt"
	"sort"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

// Guards holds collision-free internal identifier names injected during AST
// instrumentation for step metering and string-length charging.
type Guards struct {
	Tick   string
	String string
}

// NewGuards derives collision-free internal guard identifier names from source
// and seed using FNV-1a, matching v/agent/src/codemode/instrument.rs.
func NewGuards(source string, seed uint64) Guards {
	key := uint64(0xcbf29ce484222325)
	for i := 0; i < len(source); i++ {
		key = (key ^ uint64(source[i])) * 0x100000001b3
	}
	key ^= seed
	for {
		base := fmt.Sprintf("__vv_meter_%x", key)
		if !strings.Contains(source, base) {
			return Guards{
				Tick:   base + "t",
				String: base + "s",
			}
		}
		key++
	}
}

// Instrument parses JS source via goja/parser, enforces maxVars declared
// bindings, injects step-meter calls at statement/loop/function boundaries,
// and wraps string-producing expressions (template literals, +, +=) with the
// string guard helper.
//
// If top-level parsing fails (e.g. due to a top-level `return`), it retries
// wrapped in `(function(){\n...\n})()`, matching v/agent codemode behavior.
func Instrument(source string, guards Guards, maxVars int) (string, error) {
	prog, err := parser.ParseFile(nil, "", source, 0)
	actualSrc := source
	if err != nil {
		wrapped := "(function(){\n" + source + "\n})()"
		prog2, err2 := parser.ParseFile(nil, "", wrapped, 0)
		if err2 != nil {
			return "", classifyError(err2)
		}
		actualSrc = wrapped
		prog = prog2
	}

	inst := &instrumenter{
		guards: guards,
		src:    actualSrc,
		base:   prog.File.Base(),
		srcLen: len(actualSrc),
		edits:  make(map[int][]string),
	}
	inst.visitStatements(prog.Body, 0)

	if maxVars > 0 && inst.vars > maxVars {
		return "", &Error{
			Kind:    ErrVariableQuota,
			Message: fmt.Sprintf("script quota exceeded: variable limit %d exceeded (%d declared)", maxVars, inst.vars),
		}
	}

	positions := make([]int, 0, len(inst.edits))
	for pos := range inst.edits {
		positions = append(positions, pos)
	}
	sort.Ints(positions)

	var out strings.Builder
	out.Grow(len(actualSrc) + len(positions)*20)
	last := 0
	for _, pos := range positions {
		if pos < last || pos > len(actualSrc) {
			continue
		}
		out.WriteString(actualSrc[last:pos])
		for _, ins := range inst.edits[pos] {
			out.WriteString(ins)
		}
		last = pos
	}
	out.WriteString(actualSrc[last:])
	return out.String(), nil
}

type instrumenter struct {
	guards Guards
	src    string
	base   int
	srcLen int
	edits  map[int][]string
	vars   int
}

func (in *instrumenter) stmtStart(stmt ast.Statement, minPos int) int {
	pos := in.offset(stmt.Idx0())
	if _, ok := stmt.(*ast.ExpressionStatement); ok {
		// goja's parser reports Idx0 inside leading '(' for parenthesized
		// expression statements like `(function(){ ... })()`.
		// Walk back across any leading '(' + whitespace back to minPos.
		p := pos
		for p > minPos {
			ch := in.src[p-1]
			if ch == '(' || ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
				p--
				if ch == '(' {
					pos = p
				}
			} else {
				break
			}
		}
	}
	return pos
}

func (in *instrumenter) offset(idx file.Idx) int {
	off := int(idx) - in.base
	if off < 0 {
		return 0
	}
	if off > in.srcLen {
		return in.srcLen
	}
	return off
}

func (in *instrumenter) add(pos int, content string) {
	in.edits[pos] = append(in.edits[pos], content)
}

func (in *instrumenter) tick(pos int) {
	in.add(pos, ";"+in.guards.Tick+"();")
}

func meteredStatement(stmt ast.Statement) bool {
	if stmt == nil {
		return false
	}
	switch stmt.(type) {
	case *ast.FunctionDeclaration, *ast.EmptyStatement:
		return false
	default:
		return true
	}
}

func (in *instrumenter) loopStart(body ast.Statement) (closePos int, wrapped bool) {
	if body == nil {
		return 0, false
	}
	if block, ok := body.(*ast.BlockStatement); ok {
		hasMetered := false
		for _, s := range block.List {
			if meteredStatement(s) {
				hasMetered = true
				break
			}
		}
		if !hasMetered {
			in.tick(in.offset(block.RightBrace))
		}
		return 0, false
	}
	start := in.offset(body.Idx0())
	end := in.offset(body.Idx1())
	in.add(start, "{"+in.guards.Tick+"();")
	return end, true
}

func (in *instrumenter) visitStatements(stmts []ast.Statement, minPos int) {
	prevEnd := minPos
	for _, stmt := range stmts {
		if stmt == nil {
			continue
		}
		if meteredStatement(stmt) {
			in.tick(in.stmtStart(stmt, prevEnd))
		}
		in.visitStatement(stmt)
		if end := in.offset(stmt.Idx1()); end > prevEnd {
			prevEnd = end
		}
	}
}

func (in *instrumenter) visitBlockBody(block *ast.BlockStatement, isFuncBody bool) {
	if block == nil {
		return
	}
	if isFuncBody {
		hasMetered := false
		for _, s := range block.List {
			if meteredStatement(s) {
				hasMetered = true
				break
			}
		}
		if !hasMetered {
			in.tick(in.offset(block.RightBrace))
		}
	}
	minPos := in.offset(block.LeftBrace) + 1
	in.visitStatements(block.List, minPos)
}

func (in *instrumenter) visitStatement(stmt ast.Statement) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStatement:
		in.visitStatements(s.List, in.offset(s.LeftBrace)+1)
	case *ast.WhileStatement:
		in.visitExpression(s.Test)
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStatement(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
	case *ast.DoWhileStatement:
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStatement(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
		in.visitExpression(s.Test)
	case *ast.ForStatement:
		in.visitForInit(s.Initializer)
		in.visitExpression(s.Test)
		in.visitExpression(s.Update)
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStatement(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
	case *ast.ForInStatement:
		in.visitForInto(s.Into)
		in.visitExpression(s.Source)
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStatement(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
	case *ast.ForOfStatement:
		in.visitForInto(s.Into)
		in.visitExpression(s.Source)
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStatement(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
	case *ast.IfStatement:
		in.visitExpression(s.Test)
		in.visitStatement(s.Consequent)
		in.visitStatement(s.Alternate)
	case *ast.SwitchStatement:
		in.visitExpression(s.Discriminant)
		for _, c := range s.Body {
			in.visitExpression(c.Test)
			caseMin := in.offset(c.Case)
			if c.Test != nil {
				caseMin = in.offset(c.Test.Idx1())
			}
			in.visitStatements(c.Consequent, caseMin)
		}
	case *ast.TryStatement:
		in.visitBlockBody(s.Body, false)
		if s.Catch != nil {
			if s.Catch.Parameter != nil {
				in.visitBindingTarget(s.Catch.Parameter)
			}
			in.visitBlockBody(s.Catch.Body, false)
		}
		if s.Finally != nil {
			in.visitBlockBody(s.Finally, false)
		}
	case *ast.WithStatement:
		in.visitExpression(s.Object)
		in.visitStatement(s.Body)
	case *ast.LabelledStatement:
		in.visitStatement(s.Statement)
	case *ast.ReturnStatement:
		in.visitExpression(s.Argument)
	case *ast.ThrowStatement:
		in.visitExpression(s.Argument)
	case *ast.ExpressionStatement:
		in.visitExpression(s.Expression)
	case *ast.VariableStatement:
		for _, b := range s.List {
			in.visitBinding(b)
		}
	case *ast.LexicalDeclaration:
		for _, b := range s.List {
			in.visitBinding(b)
		}
	case *ast.FunctionDeclaration:
		in.visitFunctionLiteral(s.Function)
	case *ast.ClassDeclaration:
		in.visitClassLiteral(s.Class)
	}
}

func (in *instrumenter) visitForInit(init ast.ForLoopInitializer) {
	if init == nil {
		return
	}
	switch fi := init.(type) {
	case *ast.ForLoopInitializerExpression:
		in.visitExpression(fi.Expression)
	case *ast.ForLoopInitializerLexicalDecl:
		for _, b := range fi.LexicalDeclaration.List {
			in.visitBinding(b)
		}
	case *ast.ForLoopInitializerVarDeclList:
		for _, b := range fi.List {
			in.visitBinding(b)
		}
	}
}

func (in *instrumenter) visitForInto(into ast.ForInto) {
	if into == nil {
		return
	}
	switch fi := into.(type) {
	case *ast.ForIntoVar:
		in.visitBinding(fi.Binding)
	case *ast.ForDeclaration:
		in.visitBindingTarget(fi.Target)
	case *ast.ForIntoExpression:
		in.visitExpression(fi.Expression)
	}
}

func (in *instrumenter) visitBinding(b *ast.Binding) {
	if b == nil {
		return
	}
	in.visitBindingTarget(b.Target)
	in.visitExpression(b.Initializer)
}

func (in *instrumenter) visitBindingTarget(t ast.BindingTarget) {
	if t == nil {
		return
	}
	switch bt := t.(type) {
	case *ast.Identifier:
		in.vars++
	case *ast.ArrayPattern:
		for _, el := range bt.Elements {
			in.visitExpression(el)
			if id, ok := el.(*ast.Identifier); ok && id != nil {
				in.vars++
			}
		}
		if bt.Rest != nil {
			if id, ok := bt.Rest.(*ast.Identifier); ok && id != nil {
				in.vars++
			}
		}
	case *ast.ObjectPattern:
		for _, prop := range bt.Properties {
			switch p := prop.(type) {
			case *ast.PropertyShort:
				in.vars++
				in.visitExpression(p.Initializer)
			case *ast.PropertyKeyed:
				if id, ok := p.Value.(*ast.Identifier); ok && id != nil {
					in.vars++
				} else {
					in.visitExpression(p.Value)
				}
			case *ast.SpreadElement:
				if id, ok := p.Expression.(*ast.Identifier); ok && id != nil {
					in.vars++
				}
			}
		}
	}
}

func (in *instrumenter) visitParams(params *ast.ParameterList) {
	if params == nil {
		return
	}
	for _, b := range params.List {
		in.visitBinding(b)
	}
	if params.Rest != nil {
		if id, ok := params.Rest.(*ast.Identifier); ok && id != nil {
			in.vars++
		}
	}
}

func (in *instrumenter) visitFunctionLiteral(fn *ast.FunctionLiteral) {
	if fn == nil {
		return
	}
	if fn.Name != nil {
		in.vars++
	}
	in.visitParams(fn.ParameterList)
	in.visitBlockBody(fn.Body, true)
}

func (in *instrumenter) visitClassLiteral(cls *ast.ClassLiteral) {
	if cls == nil {
		return
	}
	if cls.Name != nil {
		in.vars++
	}
	in.visitExpression(cls.SuperClass)
	for _, el := range cls.Body {
		switch e := el.(type) {
		case *ast.FieldDefinition:
			in.visitExpression(e.Key)
			in.visitExpression(e.Initializer)
		case *ast.MethodDefinition:
			in.visitExpression(e.Key)
			in.visitFunctionLiteral(e.Body)
		case *ast.ClassStaticBlock:
			in.visitBlockBody(e.Block, true)
		}
	}
}

func (in *instrumenter) visitExpression(expr ast.Expression) {
	if expr == nil {
		return
	}
	wrapString := false
	switch e := expr.(type) {
	case *ast.TemplateLiteral:
		wrapString = true
	case *ast.AssignExpression:
		if e.Operator == token.PLUS {
			wrapString = true
		}
	case *ast.BinaryExpression:
		if e.Operator == token.PLUS {
			wrapString = true
		}
	}

	if wrapString {
		in.add(in.offset(expr.Idx0()), in.guards.String+"(")
	}

	switch e := expr.(type) {
	case *ast.ArrayLiteral:
		for _, el := range e.Value {
			in.visitExpression(el)
		}
	case *ast.ObjectLiteral:
		for _, prop := range e.Value {
			switch p := prop.(type) {
			case *ast.PropertyKeyed:
				if p.Computed {
					in.visitExpression(p.Key)
				}
				in.visitExpression(p.Value)
			case *ast.PropertyShort:
				in.visitExpression(p.Initializer)
			case *ast.SpreadElement:
				in.visitExpression(p.Expression)
			}
		}
	case *ast.AssignExpression:
		in.visitExpression(e.Left)
		in.visitExpression(e.Right)
	case *ast.BinaryExpression:
		in.visitExpression(e.Left)
		in.visitExpression(e.Right)
	case *ast.CallExpression:
		in.visitExpression(e.Callee)
		for _, arg := range e.ArgumentList {
			in.visitExpression(arg)
		}
	case *ast.NewExpression:
		in.visitExpression(e.Callee)
		for _, arg := range e.ArgumentList {
			in.visitExpression(arg)
		}
	case *ast.ConditionalExpression:
		in.visitExpression(e.Test)
		in.visitExpression(e.Consequent)
		in.visitExpression(e.Alternate)
	case *ast.SequenceExpression:
		for _, sub := range e.Sequence {
			in.visitExpression(sub)
		}
	case *ast.UnaryExpression:
		in.visitExpression(e.Operand)
	case *ast.DotExpression:
		in.visitExpression(e.Left)
	case *ast.PrivateDotExpression:
		in.visitExpression(e.Left)
	case *ast.BracketExpression:
		in.visitExpression(e.Left)
		in.visitExpression(e.Member)
	case *ast.Optional:
		in.visitExpression(e.Expression)
	case *ast.OptionalChain:
		in.visitExpression(e.Expression)
	case *ast.SpreadElement:
		in.visitExpression(e.Expression)
	case *ast.AwaitExpression:
		in.visitExpression(e.Argument)
	case *ast.YieldExpression:
		in.visitExpression(e.Argument)
	case *ast.TemplateLiteral:
		in.visitExpression(e.Tag)
		for _, sub := range e.Expressions {
			in.visitExpression(sub)
		}
	case *ast.FunctionLiteral:
		in.visitFunctionLiteral(e)
	case *ast.ClassLiteral:
		in.visitClassLiteral(e)
	case *ast.ArrowFunctionLiteral:
		in.visitParams(e.ParameterList)
		switch body := e.Body.(type) {
		case *ast.BlockStatement:
			in.visitBlockBody(body, true)
		case *ast.ExpressionBody:
			in.add(in.offset(body.Expression.Idx0()), "("+in.guards.Tick+"(),")
			in.visitExpression(body.Expression)
			in.add(in.offset(body.Expression.Idx1()), ")")
		}
	}

	if wrapString {
		in.add(in.offset(expr.Idx1()), ")")
	}
}
