package goja

import "github.com/dop251/goja/ast"

type domEventFlow struct {
	analysis     *domEventAnalysis
	target       DOMEventTarget
	event        *lexicalBinding
	values       map[*lexicalBinding]ast.Expression
	nodes        map[*lexicalBinding]bool
	uncertainDOM bool
}

func (a *domEventAnalysis) newFlow(fn *ast.FunctionLiteral, target DOMEventTarget) *domEventFlow {
	if fn.Async || fn.Generator || fn.ParameterList == nil || fn.ParameterList.Rest != nil || len(fn.ParameterList.List) > 1 {
		return nil
	}
	f := &domEventFlow{analysis: a, target: target, values: map[*lexicalBinding]ast.Expression{}, nodes: map[*lexicalBinding]bool{}}
	if len(fn.ParameterList.List) == 1 {
		id, ok := fn.ParameterList.List[0].Target.(*ast.Identifier)
		if !ok || fn.ParameterList.List[0].Initializer != nil {
			return nil
		}
		f.event = a.e.lexicalBindingAt(id.Name.String(), int(fn.Body.Idx0()))
	}
	return f
}

func (f *domEventFlow) binding(expr ast.Expression) *lexicalBinding {
	if id, ok := expr.(*ast.Identifier); ok {
		return f.analysis.e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
	}
	return nil
}

func (f *domEventFlow) scalar(expr ast.Expression) (ast.Expression, bool) {
	if b := f.binding(expr); b != nil && f.values[b] != nil {
		return f.values[b], true
	}
	if _, known := f.analysis.e.queryValue(expr); known {
		return expr, true
	}
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.ArgumentList) != 1 || f.uncertainDOM {
		return nil, false
	}
	dot, ok := call.Callee.(*ast.DotExpression)
	if !ok || dot.Identifier.Name.String() != "attr" || !f.node(dot.Left) {
		return nil, false
	}
	attribute, ok := call.ArgumentList[0].(*ast.StringLiteral)
	if !ok {
		return nil, false
	}
	value, exists := f.target.Attributes[attribute.Value.String()]
	if !exists || len(value) > 2048 {
		return nil, false
	}
	return domString(value), true
}

func (f *domEventFlow) node(expr ast.Expression) bool {
	if b := f.binding(expr); b != nil && f.nodes[b] {
		return true
	}
	wrapped := f.analysis.jqueryCall(expr)
	if wrapped == nil || len(wrapped.ArgumentList) != 1 {
		return false
	}
	if _, ok := wrapped.ArgumentList[0].(*ast.ThisExpression); ok {
		return true
	}
	dot, ok := wrapped.ArgumentList[0].(*ast.DotExpression)
	if !ok || f.event == nil || f.binding(dot.Left) != f.event {
		return false
	}
	return dot.Identifier.Name.String() == "currentTarget" || dot.Identifier.Name.String() == "target" && f.target.Leaf
}

// Only straight-line statements and one named forwarding function are followed.
// Unknown branches, loops, early exits and parameter mutation stop propagation.
func (f *domEventFlow) run(fn *ast.FunctionLiteral, depth int) {
	mutated := false
	walk(fn.Body, func(n any) {
		f.analysis.work--
		if f.analysis.work <= 0 {
			mutated = true
			return
		}
		var target ast.Expression
		switch node := n.(type) {
		case *ast.AssignExpression:
			target = node.Left
		case *ast.UnaryExpression:
			if node.Operator.String() == "++" || node.Operator.String() == "--" || node.Operator.String() == "delete" {
				target = node.Operand
			}
		case *ast.CallExpression:
			if dot, ok := node.Callee.(*ast.DotExpression); ok && (dot.Identifier.Name.String() == "attr" && len(node.ArgumentList) > 1 || dot.Identifier.Name.String() == "removeAttr") {
				mutated = true
			}
		}
		if id := rootIdentifier(target); id != nil {
			b := f.binding(id)
			if b != nil && (b == f.event || f.values[b] != nil || f.nodes[b]) {
				mutated = true
			}
		}
	})
	if mutated {
		return
	}
	for _, statement := range fn.Body.List {
		f.analysis.work--
		if f.analysis.work <= 0 || len(f.analysis.out) >= maxDOMEventRequests {
			return
		}
		var declarations []*ast.Binding
		switch node := statement.(type) {
		case *ast.VariableStatement:
			declarations = node.List
		case *ast.LexicalDeclaration:
			declarations = node.List
		case *ast.FunctionDeclaration, *ast.EmptyStatement:
			continue
		case *ast.ExpressionStatement:
			call, ok := node.Expression.(*ast.CallExpression)
			if !ok {
				if assignment, ok := node.Expression.(*ast.AssignExpression); ok && expressionPath(assignment.Left) == "document.location.hash" {
					continue // Hash navigation does not change the request pathname.
				}
				return
			}
			f.analysis.request(call, f.values)
			if depth == 0 {
				f.forward(call)
			}
			_, method := calleeOf(call.Callee)
			dot, member := call.Callee.(*ast.DotExpression)
			eventControl := member && f.event != nil && f.binding(dot.Left) == f.event && (method == "preventDefault" || method == "stopPropagation")
			if !eventControl {
				f.uncertainDOM = true // Later DOM reads need fresh evidence after opaque calls.
			}
			continue
		default:
			return
		}
		for _, declaration := range declarations {
			id, ok := declaration.Target.(*ast.Identifier)
			if !ok {
				return
			}
			b := f.binding(id)
			if b == nil || b.invalid {
				return
			}
			if f.node(declaration.Initializer) {
				f.nodes[b] = true
			} else if value, known := f.scalar(declaration.Initializer); known {
				f.values[b] = value
			} else {
				return
			}
		}
	}
}

func (f *domEventFlow) forward(call *ast.CallExpression) {
	id, ok := call.Callee.(*ast.Identifier)
	if !ok || len(call.ArgumentList) == 0 || len(call.ArgumentList) > 4 {
		return
	}
	b := f.binding(id)
	if b == nil || b.invalid {
		return
	}
	fn, ok := b.init.(*ast.FunctionLiteral)
	if !ok || fn.Async || fn.Generator || fn.ParameterList == nil || fn.ParameterList.Rest != nil || len(fn.ParameterList.List) != len(call.ArgumentList) {
		return
	}
	child := &domEventFlow{analysis: f.analysis, target: f.target, values: map[*lexicalBinding]ast.Expression{}, nodes: map[*lexicalBinding]bool{}}
	for i, parameter := range fn.ParameterList.List {
		name, ok := parameter.Target.(*ast.Identifier)
		if !ok || parameter.Initializer != nil {
			return
		}
		value, known := f.scalar(call.ArgumentList[i])
		if !known {
			return
		}
		binding := f.analysis.e.lexicalBindingAt(name.Name.String(), int(fn.Body.Idx0()))
		if binding == nil {
			return
		}
		child.values[binding] = value
	}
	child.run(fn, 1)
}
