package genui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/expr-lang/expr/ast"
)

type genuiPatcher struct {
	limits EvalLimits
	bound  []string
	keys   map[string]struct{}
	gerr   *GenUiError
}

func guCall(name string, args ...ast.Node) ast.Node {
	return &ast.CallNode{
		Callee:    &ast.IdentifierNode{Value: name},
		Arguments: args,
	}
}

func (p *genuiPatcher) checkArity(name string, got, minA, maxA int) bool {
	if got < minA || (maxA >= 0 && got > maxA) {
		exp := strconv.Itoa(minA)
		if maxA < 0 {
			exp = fmt.Sprintf(">=%d", minA)
		} else if minA != maxA {
			exp = fmt.Sprintf("%d..%d", minA, maxA)
		}
		p.gerr = &GenUiError{Code: ErrCodeArityMismatch, Function: name, Expected: exp, ActualN: got}
		return false
	}
	return true
}

// Visit rewrites expr AST nodes in post-order onto typed *genuiEvalEnv methods.
func (p *genuiPatcher) Visit(node *ast.Node) {
	if p.gerr != nil || node == nil || *node == nil {
		return
	}
	switch x := (*node).(type) {
	case *ast.NilNode:
		ast.Patch(node, guCall("NullVal"))
	case *ast.BoolNode:
		ast.Patch(node, guCall("BoolLit", x))
	case *ast.IntegerNode:
		ast.Patch(node, guCall("NumLit", &ast.FloatNode{Value: float64(x.Value)}))
	case *ast.FloatNode:
		ast.Patch(node, guCall("NumLit", x))
	case *ast.StringNode:
		ast.Patch(node, guCall("StrLit", x))
	case *ast.PairNode:
		// Handled by enclosing MapNode.
	case *ast.IdentifierNode:
		if strings.HasPrefix(x.Value, "__fn_") {
			return // Callee identifier handled by CallNode.
		}
		name := strings.TrimPrefix(x.Value, "__var_")
		if !slices.Contains(p.bound, name) {
			p.keys[name] = struct{}{}
		}
		ast.Patch(node, guCall("Var", &ast.StringNode{Value: name}))
	case *ast.ArrayNode:
		if len(x.Nodes) > p.limits.MaxCollectionLen {
			p.gerr = &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: p.limits.MaxCollectionLen}
			return
		}
		ast.Patch(node, guCall("MakeList", x.Nodes...))
	case *ast.MapNode:
		if len(x.Pairs) > p.limits.MaxCollectionLen {
			p.gerr = &GenUiError{Code: ErrCodeCollectionLimitExceeded, Limit: p.limits.MaxCollectionLen}
			return
		}
		args := make([]ast.Node, 0, len(x.Pairs)*2)
		for _, pair := range x.Pairs {
			pn, ok := pair.(*ast.PairNode)
			if !ok {
				p.gerr = &GenUiError{Code: ErrCodeExprParse, Message: "invalid record entry"}
				return
			}
			args = append(args, pn.Key, pn.Value)
		}
		ast.Patch(node, guCall("MakeRecord", args...))
	case *ast.MemberNode:
		ast.Patch(node, guCall("Index", x.Node, x.Property))
	case *ast.UnaryNode:
		switch x.Operator {
		case "-":
			ast.Patch(node, guCall("Neg", x.Node))
		case "+":
			ast.Patch(node, guCall("Pos", x.Node))
		case "!":
			ast.Patch(node, guCall("Not", x.Node))
		default:
			p.gerr = &GenUiError{Code: ErrCodeExprParse, Message: "unsupported unary operator " + x.Operator}
		}
	case *ast.ConditionalNode:
		ast.Patch(node, &ast.ConditionalNode{
			Cond: guCall("Truthy", x.Cond),
			Exp1: x.Exp1,
			Exp2: x.Exp2,
		})
	case *ast.BinaryNode:
		switch x.Operator {
		case "+":
			ast.Patch(node, guCall("Add", x.Left, x.Right))
		case "-":
			ast.Patch(node, guCall("Sub", x.Left, x.Right))
		case "*":
			ast.Patch(node, guCall("Mul", x.Left, x.Right))
		case "/":
			ast.Patch(node, guCall("Div", x.Left, x.Right))
		case "%":
			ast.Patch(node, guCall("Mod", x.Left, x.Right))
		case "^":
			ast.Patch(node, guCall("Pow", x.Left, x.Right))
		case "==":
			ast.Patch(node, guCall("Eq", x.Left, x.Right))
		case "!=":
			ast.Patch(node, guCall("Ne", x.Left, x.Right))
		case "<":
			ast.Patch(node, guCall("Lt", x.Left, x.Right))
		case "<=":
			ast.Patch(node, guCall("Le", x.Left, x.Right))
		case ">":
			ast.Patch(node, guCall("Gt", x.Left, x.Right))
		case ">=":
			ast.Patch(node, guCall("Ge", x.Left, x.Right))
		case "&&", "||":
			ast.Patch(node, guCall("BoolLit", &ast.BinaryNode{
				Operator: x.Operator,
				Left:     guCall("Truthy", x.Left),
				Right:    guCall("Truthy", x.Right),
			}))
		default:
			p.gerr = &GenUiError{Code: ErrCodeExprParse, Message: "unsupported binary operator " + x.Operator}
		}
	case *ast.CallNode:
		ident, ok := x.Callee.(*ast.IdentifierNode)
		if !ok || !strings.HasPrefix(ident.Value, "__fn_") {
			p.gerr = &GenUiError{Code: ErrCodeExprParse, Message: "unsupported call target"}
			return
		}
		fnName := strings.TrimPrefix(ident.Value, "__fn_")
		p.patchCall(node, fnName, x.Arguments)
	default:
		p.gerr = &GenUiError{Code: ErrCodeExprParse, Message: "unsupported expression syntax"}
	}
}

func (p *genuiPatcher) patchCall(node *ast.Node, fnName string, args []ast.Node) {
	switch fnName {
	case "__tpl":
		ast.Patch(node, guCall("Tpl", args...))
	case "__coalesce":
		ast.Patch(node, guCall("Coalesce", args...))
	case "__ho_map":
		ast.Patch(node, guCall("HoMap", args[0], args[1]))
	case "__ho_filter":
		ast.Patch(node, guCall("HoFilter", args[0], args[1]))
	case "__ho_sort_by":
		ast.Patch(node, guCall("HoSortBy", args[0], args[1], args[2]))
	case "__ho_any":
		ast.Patch(node, guCall("HoAny", args[0], args[1]))
	case "__ho_all":
		ast.Patch(node, guCall("HoAll", args[0], args[1]))
	case "if":
		if !p.checkArity("if", len(args), 3, 3) {
			return
		}
		ast.Patch(node, &ast.ConditionalNode{
			Cond: guCall("Truthy", args[0]),
			Exp1: args[1],
			Exp2: args[2],
		})
	case "min", "max", "sum", "avg":
		if !p.checkArity(fnName, len(args), 1, -1) {
			return
		}
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	case "clamp":
		if !p.checkArity(fnName, len(args), 3, 3) {
			return
		}
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	case "abs", "floor", "ceil", "sqrt", "ln", "log10", "len", "lower", "upper", "trim", "str", "num":
		if !p.checkArity(fnName, len(args), 1, 1) {
			return
		}
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	case "round":
		if !p.checkArity(fnName, len(args), 1, 2) {
			return
		}
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	case "pow", "contains":
		if !p.checkArity(fnName, len(args), 2, 2) {
			return
		}
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	case "range":
		if !p.checkArity(fnName, len(args), 1, 3) {
			return
		}
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	case "format":
		if !p.checkArity(fnName, len(args), 2, 3) {
			return
		}
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	case "concat":
		ast.Patch(node, guCall("CallBuiltin", append([]ast.Node{&ast.StringNode{Value: fnName}}, args...)...))
	default:
		p.gerr = &GenUiError{Code: ErrCodeUnknownFunction, Name: fnName}
	}
}
