package goja

import "github.com/dop251/goja/ast"

const (
	maxJQueryContexts        = 64
	maxJQueryContextRequests = 128
	maxJQueryContextWork     = 16384
)

// Specialize scalar parameters from a proven straight-line call prefix. Mutable
// captured state in deferred callbacks is deliberately not unrolled into values.
func (e *extractor) collectJQueryContexts(root ast.Node) {
	budget, requests, work := maxJQueryContexts, maxJQueryContextRequests, maxJQueryContextWork
	e.walkStatic(root, func(n any) {
		caller, ok := n.(*ast.CallExpression)
		if !ok || budget <= 0 || requests <= 0 || work <= 0 {
			return
		}
		id, ok := caller.Callee.(*ast.Identifier)
		if !ok {
			return
		}
		binding := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
		if binding == nil || binding.invalid {
			return
		}
		fn, ok := binding.init.(*ast.FunctionLiteral)
		if !ok || fn.Async || fn.Generator || fn.ParameterList == nil || fn.ParameterList.Rest != nil || len(fn.ParameterList.List) > 8 || len(fn.ParameterList.List) != len(caller.ArgumentList) {
			return
		}
		prefix, ok := e.jqueryCallPrefix(caller)
		if !ok {
			return
		}
		values := map[*lexicalBinding]ast.Expression{}
		for i, param := range fn.ParameterList.List {
			name, ok := param.Target.(*ast.Identifier)
			if !ok || param.Initializer != nil {
				return
			}
			value := caller.ArgumentList[i]
			if arg, ok := value.(*ast.Identifier); ok {
				value = prefix[e.lexicalBindingAt(arg.Name.String(), int(arg.Idx0()))]
			}
			if _, known := e.queryValue(value); !known {
				return
			}
			values[e.lexicalBindingAt(name.Name.String(), int(fn.Body.Idx0()))] = value
		}
		modified := false
		walk(fn.Body, func(n any) {
			work--
			if work <= 0 {
				modified = true
				return
			}
			var target ast.Expression
			switch v := n.(type) {
			case *ast.AssignExpression:
				target = v.Left
			case *ast.UnaryExpression:
				if v.Operator.String() == "++" || v.Operator.String() == "--" {
					target = v.Operand
				}
			}
			if id := rootIdentifier(target); id != nil && values[e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))] != nil {
				modified = true
			}
		})
		if modified {
			return
		}
		budget--
		e.walkStatic(fn.Body, func(n any) {
			work--
			if work <= 0 || requests <= 0 {
				return
			}
			call, ok := n.(*ast.CallExpression)
			if !ok {
				return
			}
			if e.lexicalScopeAt(int(call.Idx0())) != e.lexicalScopeAt(int(fn.Body.Idx0())) {
				return
			}
			for _, r := range e.conditionalRanges {
				if r.start >= int(fn.Body.Idx0()) && r.start <= int(call.Idx0()) && int(call.Idx0()) < r.end {
					return
				}
			}
			for _, statement := range fn.Body.List {
				if statement.Idx1() > call.Idx0() {
					break
				}
				switch statement.(type) {
				case *ast.ReturnStatement, *ast.ThrowStatement, *ast.IfStatement, *ast.ForStatement, *ast.ForInStatement, *ast.ForOfStatement, *ast.WhileStatement, *ast.DoWhileStatement, *ast.TryStatement, *ast.SwitchStatement:
					return
				}
			}
			for _, guard := range e.indexLocalRequests().guards {
				if guard.Idx0() >= fn.Body.Idx0() && call.Idx0() >= guard.Idx0() && call.Idx0() < guard.Idx1() {
					return
				}
			}
			obj, _ := calleeOf(call.Callee)
			if obj != "$" && obj != "jQuery" {
				return
			}
			record, ok := e.objectLiteral(e.jqueryData(call)).(*ast.ObjectLiteral)
			if !ok {
				return
			}
			needsContext := false
			check := func(n any) {
				if id, ok := n.(*ast.Identifier); ok && values[e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))] != nil {
					needsContext = true
				}
			}
			for _, property := range record.Value {
				switch p := property.(type) {
				case *ast.PropertyKeyed:
					walk(p.Value, check)
				case *ast.PropertyShort:
					check(&p.Name)
				}
			}
			if !needsContext {
				return
			}
			req, ok := e.fromCall(call)
			if !ok {
				return
			}
			resolved := e.jqueryRequest(req, call, values)
			if resolved.URL == req.URL {
				return
			}
			resolved.Conditional = true
			e.out = append(e.out, resolved)
			requests--
		})
	})
}

func (e *extractor) jqueryCallPrefix(call *ast.CallExpression) (map[*lexicalBinding]ast.Expression, bool) {
	values := map[*lexicalBinding]ast.Expression{}
	for _, statement := range e.indexLocalRequests().lists[e.lexicalScopeAt(int(call.Idx0()))] {
		if statement.Idx0() > call.Idx0() {
			break
		}
		var declarations []*ast.Binding
		switch s := statement.(type) {
		case *ast.FunctionDeclaration, *ast.EmptyStatement:
			continue
		case *ast.VariableStatement:
			declarations = s.List
		case *ast.LexicalDeclaration:
			declarations = s.List
		case *ast.ExpressionStatement:
			if s.Expression == call {
				return values, true
			}
			return nil, false
		default:
			return nil, false
		}
		for _, declaration := range declarations {
			id, ok := declaration.Target.(*ast.Identifier)
			if !ok {
				return nil, false
			}
			value := declaration.Initializer
			if _, fn := value.(*ast.FunctionLiteral); fn {
				continue
			}
			if other, ok := value.(*ast.Identifier); ok {
				value = values[e.lexicalBindingAt(other.Name.String(), int(other.Idx0()))]
			}
			if _, known := e.queryValue(value); !known {
				return nil, false
			}
			values[e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))] = value
		}
	}
	return nil, false
}
