package js

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/MoeForge/moejs/syntax"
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

// Instrument parses JS source via moejs/syntax, enforces maxVars declared
// bindings, injects step-meter calls at statement/loop/function boundaries,
// and wraps string-producing expressions (template literals, +, +=) with the
// string guard helper.
//
// If top-level parsing fails (e.g. due to a top-level `return`), it retries
// wrapped in `(function(){\n...\n})()`, matching v/agent codemode behavior.
func Instrument(source string, guards Guards, maxVars int) (string, error) {
	sc, err := syntax.ParseScript("", source, syntax.Options{})
	actualSrc := source
	if err != nil {
		wrapped := "(function(){\n" + source + "\n})()"
		sc2, err2 := syntax.ParseScript("", wrapped, syntax.Options{})
		if err2 != nil {
			return "", classifyError(err2)
		}
		actualSrc = wrapped
		sc = sc2
	}

	inst := &instrumenter{
		guards: guards,
		src:    actualSrc,
		srcLen: len(actualSrc),
		edits:  make(map[int][]string),
	}
	inst.visitStatements(sc.Body, 0)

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
	srcLen int
	edits  map[int][]string
	vars   int
}

func (in *instrumenter) clamp(pos int) int {
	if pos < 0 {
		return 0
	}
	if pos > in.srcLen {
		return in.srcLen
	}
	return pos
}

func (in *instrumenter) add(pos int, content string) {
	p := in.clamp(pos)
	in.edits[p] = append(in.edits[p], content)
}

func (in *instrumenter) tick(pos int) {
	in.add(pos, ";"+in.guards.Tick+"();")
}

func (in *instrumenter) stmtStart(stmt syntax.Stmt, minPos int) int {
	pos, _ := stmt.Range()
	pos = in.clamp(pos)
	if _, ok := stmt.(*syntax.ExprStmt); ok {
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

func meteredStatement(stmt syntax.Stmt) bool {
	if stmt == nil {
		return false
	}
	switch stmt.(type) {
	case *syntax.FuncDecl, *syntax.EmptyStmt:
		return false
	default:
		return true
	}
}

func (in *instrumenter) loopStart(body syntax.Stmt) (closePos int, wrapped bool) {
	if body == nil {
		return 0, false
	}
	if block, ok := body.(*syntax.BlockStmt); ok {
		hasMetered := slices.ContainsFunc(block.Body, meteredStatement)
		if !hasMetered {
			_, end := block.Range()
			if end > 0 {
				in.tick(end - 1)
			}
		}
		return 0, false
	}
	start, end := body.Range()
	in.add(start, "{"+in.guards.Tick+"();")
	return end, true
}

func (in *instrumenter) visitStatements(stmts []syntax.Stmt, minPos int) {
	prevEnd := minPos
	for _, stmt := range stmts {
		if stmt == nil {
			continue
		}
		if meteredStatement(stmt) {
			in.tick(in.stmtStart(stmt, prevEnd))
		}
		in.visitStmt(stmt)
		if _, end := stmt.Range(); end > prevEnd {
			prevEnd = end
		}
	}
}

func (in *instrumenter) visitBlock(block *syntax.BlockStmt, isFuncBody bool) {
	if block == nil {
		return
	}
	start, end := block.Range()
	if isFuncBody {
		hasMetered := slices.ContainsFunc(block.Body, meteredStatement)
		if !hasMetered && end > 0 {
			in.tick(end - 1)
		}
	}
	in.visitStatements(block.Body, start+1)
}

func (in *instrumenter) countPattern(pat syntax.Pattern) {
	if pat == nil {
		return
	}
	in.vars += len(syntax.BoundNames(pat))
}

func (in *instrumenter) visitStmt(stmt syntax.Stmt) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *syntax.BlockStmt:
		in.visitBlock(s, false)
	case *syntax.WhileStmt:
		in.visitExpr(s.Cond)
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStmt(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
	case *syntax.DoWhileStmt:
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStmt(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
		in.visitExpr(s.Cond)
	case *syntax.ForStmt:
		switch init := s.Init.(type) {
		case *syntax.VarDecl:
			in.visitVarDecl(init)
		case syntax.Expr:
			in.visitExpr(init)
		}
		in.visitExpr(s.Cond)
		in.visitExpr(s.Update)
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStmt(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
	case *syntax.ForInOfStmt:
		switch left := s.Left.(type) {
		case *syntax.VarDecl:
			in.visitVarDecl(left)
		case syntax.Expr:
			in.visitExpr(left)
		}
		in.visitExpr(s.Right)
		closePos, wrapped := in.loopStart(s.Body)
		in.visitStmt(s.Body)
		if wrapped {
			in.add(closePos, "}")
		}
	case *syntax.IfStmt:
		in.visitExpr(s.Cond)
		in.visitStmt(s.Then)
		in.visitStmt(s.Else)
	case *syntax.SwitchStmt:
		in.visitExpr(s.Disc)
		for _, c := range s.Cases {
			in.visitExpr(c.Test)
			caseMin, _ := c.Range()
			if c.Test != nil {
				_, caseMin = c.Test.Range()
			}
			in.visitStatements(c.Body, caseMin)
		}
	case *syntax.TryStmt:
		in.visitBlock(s.Block, false)
		if s.Handler != nil {
			in.countPattern(s.Param)
			in.visitBlock(s.Handler, false)
		}
		if s.Finalizer != nil {
			in.visitBlock(s.Finalizer, false)
		}
	case *syntax.WithStmt:
		in.visitExpr(s.Object)
		in.visitStmt(s.Body)
	case *syntax.LabeledStmt:
		in.visitStmt(s.Body)
	case *syntax.ReturnStmt:
		in.visitExpr(s.Result)
	case *syntax.ThrowStmt:
		in.visitExpr(s.X)
	case *syntax.ExprStmt:
		in.visitExpr(s.X)
	case *syntax.VarDecl:
		in.visitVarDecl(s)
	case *syntax.FuncDecl:
		in.visitFunc(s.Func)
	case *syntax.ClassDecl:
		in.visitClass(s.Class)
	}
}

func (in *instrumenter) visitVarDecl(vd *syntax.VarDecl) {
	if vd == nil {
		return
	}
	for _, d := range vd.Decls {
		in.countPattern(d.Target)
		in.visitPatternDefaults(d.Target)
		in.visitExpr(d.Init)
	}
}

func (in *instrumenter) visitPatternDefaults(pat syntax.Pattern) {
	if pat == nil {
		return
	}
	switch p := pat.(type) {
	case *syntax.AssignPattern:
		in.visitPatternDefaults(p.Target)
		in.visitExpr(p.Default)
	case *syntax.ArrayPattern:
		for _, el := range p.Elems {
			in.visitPatternDefaults(el)
		}
		in.visitPatternDefaults(p.Rest)
	case *syntax.ObjectPattern:
		for _, prop := range p.Props {
			if prop.Computed {
				in.visitExpr(prop.Key)
			}
			in.visitPatternDefaults(prop.Value)
		}
		in.visitPatternDefaults(p.Rest)
	}
}

func (in *instrumenter) visitFunc(fn *syntax.Function) {
	if fn == nil {
		return
	}
	if fn.Name != nil {
		in.vars++
	}
	for _, p := range fn.Params {
		in.countPattern(p)
		in.visitPatternDefaults(p)
	}
	if fn.Rest != nil {
		in.countPattern(fn.Rest)
	}
	if fn.Body != nil {
		in.visitBlock(fn.Body, true)
	} else if fn.ExprBody != nil {
		start, end := fn.ExprBody.Range()
		in.add(start, "("+in.guards.Tick+"(),")
		in.visitExpr(fn.ExprBody)
		in.add(end, ")")
	}
}

func (in *instrumenter) visitClass(cls *syntax.Class) {
	if cls == nil {
		return
	}
	if cls.Name != nil {
		in.vars++
	}
	in.visitExpr(cls.Super)
	for _, m := range cls.Members {
		if m.Computed {
			in.visitExpr(m.Key)
		}
		in.visitExpr(m.Value)
		if m.Body != nil {
			in.visitBlock(m.Body, true)
		}
	}
}

func (in *instrumenter) visitExpr(expr syntax.Expr) {
	if expr == nil {
		return
	}
	wrapString := false
	switch e := expr.(type) {
	case *syntax.TemplateLit:
		wrapString = true
	case *syntax.AssignExpr:
		if e.Op.String() == "+=" {
			wrapString = true
		}
	case *syntax.BinaryExpr:
		if e.Op.String() == "+" {
			wrapString = true
		}
	}

	start, end := expr.Range()
	if wrapString {
		in.add(start, in.guards.String+"(")
	}

	switch e := expr.(type) {
	case *syntax.ArrayLit:
		for _, el := range e.Elems {
			in.visitExpr(el)
		}
	case *syntax.ObjectLit:
		for _, prop := range e.Props {
			if prop.Computed {
				in.visitExpr(prop.Key)
			}
			in.visitExpr(prop.Value)
		}
	case *syntax.AssignExpr:
		if targetExpr, ok := e.Target.(syntax.Expr); ok {
			in.visitExpr(targetExpr)
		} else {
			in.visitPatternDefaults(e.Target)
		}
		in.visitExpr(e.Value)
	case *syntax.BinaryExpr:
		in.visitExpr(e.X)
		in.visitExpr(e.Y)
	case *syntax.LogicalExpr:
		in.visitExpr(e.X)
		in.visitExpr(e.Y)
	case *syntax.CallExpr:
		in.visitExpr(e.Callee)
		for _, arg := range e.Args {
			in.visitExpr(arg)
		}
	case *syntax.NewExpr:
		in.visitExpr(e.Callee)
		for _, arg := range e.Args {
			in.visitExpr(arg)
		}
	case *syntax.CondExpr:
		in.visitExpr(e.Test)
		in.visitExpr(e.Cons)
		in.visitExpr(e.Alt)
	case *syntax.SeqExpr:
		for _, sub := range e.Exprs {
			in.visitExpr(sub)
		}
	case *syntax.UnaryExpr:
		in.visitExpr(e.X)
	case *syntax.UpdateExpr:
		in.visitExpr(e.X)
	case *syntax.MemberExpr:
		in.visitExpr(e.Object)
		if e.Computed {
			in.visitExpr(e.Prop)
		}
	case *syntax.OptChain:
		in.visitExpr(e.X)
	case *syntax.SpreadElem:
		in.visitExpr(e.X)
	case *syntax.AwaitExpr:
		in.visitExpr(e.X)
	case *syntax.YieldExpr:
		in.visitExpr(e.X)
	case *syntax.TemplateLit:
		for _, sub := range e.Exprs {
			in.visitExpr(sub)
		}
	case *syntax.TaggedTemplate:
		in.visitExpr(e.Tag)
		if e.Quasi != nil {
			for _, sub := range e.Quasi.Exprs {
				in.visitExpr(sub)
			}
		}
	case *syntax.Function:
		in.visitFunc(e)
	case *syntax.Class:
		in.visitClass(e)
	}

	if wrapString {
		in.add(end, ")")
	}
}
