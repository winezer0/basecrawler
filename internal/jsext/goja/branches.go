package goja

import (
	"math"
	"reflect"

	"github.com/dop251/goja/ast"
)

type deadRange struct{ start, end int }

func (e *extractor) collectDeadBranches(root ast.Node) {
	add := func(node ast.Node) {
		if node != nil {
			e.deadRanges = append(e.deadRanges, deadRange{int(node.Idx0()), int(node.Idx1())})
		}
	}
	walk(root, func(n any) {
		switch v := n.(type) {
		case *ast.IfStatement:
			if truth, known := e.staticTruth(v.Test, 0); known {
				if truth {
					add(v.Alternate)
				} else {
					add(v.Consequent)
				}
			}
		case *ast.ConditionalExpression:
			if truth, known := e.staticTruth(v.Test, 0); known {
				if truth {
					add(v.Alternate)
				} else {
					add(v.Consequent)
				}
			}
		case *ast.BinaryExpression:
			if truth, known := e.staticTruth(v.Left, 0); known {
				if v.Operator.String() == "&&" && !truth || v.Operator.String() == "||" && truth {
					add(v.Right)
				}
			}
		}
	})
}
func (e *extractor) walkStatic(root ast.Node, fn func(any)) {
	walk(root, func(n any) {
		if node, ok := n.(ast.Node); ok {
			index := int(node.Idx0())
			for _, r := range e.deadRanges {
				if r.start <= index && index < r.end {
					return
				}
			}
		}
		fn(n)
	})
}
func (e *extractor) staticTruth(expr ast.Expression, depth int) (bool, bool) {
	value, known := e.staticValue(expr, depth+1)
	if !known {
		return false, false
	}
	switch v := value.(type) {
	case nil:
		return false, true
	case bool:
		return v, true
	case string:
		return v != "", true
	case float64:
		return v != 0 && !math.IsNaN(v), true
	}
	return false, false
}
func (e *extractor) staticValue(expr ast.Expression, depth int) (any, bool) {
	if depth > 64 {
		return nil, false
	}
	switch v := expr.(type) {
	case *ast.StringLiteral:
		return v.Value.String(), true
	case *ast.BooleanLiteral:
		return v.Value, true
	case *ast.NumberLiteral:
		switch n := v.Value.(type) {
		case int64:
			return float64(n), true
		case float64:
			return n, true
		}
	case *ast.NullLiteral:
		return nil, true
	case *ast.Identifier:
		b := e.lexicalBindingAt(v.Name.String(), int(v.Idx0()))
		if b != nil && !b.invalid && b.init != nil && b.index <= int(v.Idx0()) {
			return e.staticValue(b.init, depth+1)
		}
	case *ast.UnaryExpression:
		if v.Operator.String() == "!" {
			truth, ok := e.staticTruth(v.Operand, depth+1)
			return !truth, ok
		}
	case *ast.BinaryExpression:
		op := v.Operator.String()
		if op == "&&" || op == "||" {
			truth, ok := e.staticTruth(v.Left, depth+1)
			if !ok {
				return nil, false
			}
			if op == "&&" && !truth || op == "||" && truth {
				return e.staticValue(v.Left, depth+1)
			}
			return e.staticValue(v.Right, depth+1)
		}
		a, aOK := e.staticValue(v.Left, depth+1)
		b, bOK := e.staticValue(v.Right, depth+1)
		if !aOK || !bOK {
			return nil, false
		}
		if op == "===" || op == "!==" || ((op == "==" || op == "!=") && reflect.TypeOf(a) == reflect.TypeOf(b)) {
			same := reflect.DeepEqual(a, b)
			if op == "!==" || op == "!=" {
				same = !same
			}
			return same, true
		}
	}
	return nil, false
}
