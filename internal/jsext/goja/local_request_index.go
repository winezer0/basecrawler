package goja

import (
	"github.com/dop251/goja/ast"
	"strings"
)

// One transient syntax index serves URL, Request and URLSearchParams proofs.
type localRequestIndex struct {
	lists    map[int][]ast.Statement
	uses     map[*lexicalBinding][]int
	guards   []ast.Node
	modified map[string]bool
}

func localConstructor(name string) bool {
	return name == "URL" || name == "Request" || name == "URLSearchParams"
}
func globalObject(name string) bool {
	return name == "globalThis" || name == "window" || name == "self"
}

func (e *extractor) indexLocalRequests() *localRequestIndex {
	if e.localRequests != nil {
		return e.localRequests
	}
	p := &localRequestIndex{lists: map[int][]ast.Statement{}, uses: map[*lexicalBinding][]int{}, modified: map[string]bool{}}
	e.localRequests = p
	if e.program == nil {
		return p
	}
	p.lists[0] = e.program.Body
	constructors := map[int]bool{}
	modifyAll := func() {
		for _, name := range []string{"URL", "Request", "URLSearchParams", "location"} {
			p.modified[name] = true
		}
	}
	walk(e.program, func(n any) {
		switch v := n.(type) {
		case *ast.NewExpression:
			if id, ok := v.Callee.(*ast.Identifier); ok && localConstructor(id.Name.String()) {
				constructors[int(id.Idx0())] = true
			}
		case *ast.BlockStatement:
			p.lists[e.lexicalScopeAt(int(v.Idx0()))] = v.List
		case *ast.Identifier:
			if b := e.lexicalBindingAt(v.Name.String(), int(v.Idx0())); b != nil {
				p.uses[b] = append(p.uses[b], int(v.Idx0()))
			} else if localConstructor(v.Name.String()) && !constructors[int(v.Idx0())] {
				p.modified[v.Name.String()] = true
			}
		case *ast.PropertyShort:
			if b := e.lexicalBindingAt(v.Name.Name.String(), int(v.Name.Idx0())); b != nil {
				p.uses[b] = append(p.uses[b], int(v.Name.Idx0()))
			}
		case *ast.IfStatement:
			p.guards = append(p.guards, v)
		case *ast.ForStatement:
			p.guards = append(p.guards, v)
		case *ast.ForInStatement:
			p.guards = append(p.guards, v)
		case *ast.ForOfStatement:
			p.guards = append(p.guards, v)
		case *ast.WhileStatement:
			p.guards = append(p.guards, v)
		case *ast.DoWhileStatement:
			p.guards = append(p.guards, v)
		case *ast.TryStatement:
			p.guards = append(p.guards, v)
		case *ast.SwitchStatement:
			p.guards = append(p.guards, v)
		case *ast.AssignExpression:
			if id := rootIdentifier(v.Left); id != nil {
				if globalObject(id.Name.String()) {
					if property, known := globalWriteProperty(v.Left); !known {
						modifyAll()
					} else if localConstructor(property) || property == "location" {
						p.modified[property] = true
					}
				} else if localConstructor(id.Name.String()) || id.Name.String() == "location" {
					p.modified[id.Name.String()] = true
				} else if id.Name.String() == "document" && strings.HasPrefix(expressionPath(v.Left), "document.location") {
					p.modified["location"] = true
				}
			}
			// A receiver can be an escaped alias of a global object.
			if m, ok := v.Left.(*ast.DotExpression); ok && (localConstructor(m.Identifier.Name.String()) || m.Identifier.Name.String() == "location") {
				p.modified[m.Identifier.Name.String()] = true
			}
			if m, ok := v.Left.(*ast.BracketExpression); ok {
				if key, ok := m.Member.(*ast.StringLiteral); ok && (localConstructor(key.Value.String()) || key.Value.String() == "location") {
					p.modified[key.Value.String()] = true
				}
			}
		case *ast.CallExpression:
			obj, name := calleeOf(v.Callee)
			if obj == "Object" && (name == "assign" || name == "defineProperty" || name == "defineProperties" || name == "setPrototypeOf") && len(v.ArgumentList) > 0 {
				if id := rootIdentifier(v.ArgumentList[0]); id != nil && (globalObject(id.Name.String()) || id.Name.String() == "location" || id.Name.String() == "document") {
					modifyAll()
				}
			}
		}
	})
	return p
}

// Identify the first property below a known global. Unrelated application
// globals do not replace URL/Request; dynamic global writes remain unproven.
func globalWriteProperty(value ast.Expression) (string, bool) {
	for depth := 0; depth < 32; depth++ {
		switch v := value.(type) {
		case *ast.DotExpression:
			if id, ok := v.Left.(*ast.Identifier); ok && globalObject(id.Name.String()) {
				return v.Identifier.Name.String(), true
			}
			value = v.Left
		case *ast.BracketExpression:
			if id, ok := v.Left.(*ast.Identifier); ok && globalObject(id.Name.String()) {
				key, literal := v.Member.(*ast.StringLiteral)
				if literal {
					return key.Value.String(), true
				}
				return "", false
			}
			value = v.Left
		default:
			return "", false
		}
	}
	return "", false
}

// Prove a single straight-line local builder ending at one request argument.
func (e *extractor) localBuilderCalls(id *ast.Identifier, constructor *ast.NewExpression, receiver func(*ast.CallExpression) *ast.Identifier) ([]*ast.CallExpression, bool) {
	b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
	p := e.indexLocalRequests()
	for _, g := range p.guards {
		if id.Idx0() >= g.Idx0() && id.Idx0() < g.Idx1() {
			return nil, false
		}
	}
	for _, g := range e.conditionalRanges {
		if int(id.Idx0()) >= g.start && int(id.Idx0()) < g.end {
			return nil, false
		}
	}
	start := -1
	allowed := map[int]bool{int(id.Idx0()): true}
	var calls []*ast.CallExpression
	for i, statement := range p.lists[e.lexicalScopeAt(int(id.Idx0()))] {
		if start < 0 {
			var bindings []*ast.Binding
			switch v := statement.(type) {
			case *ast.LexicalDeclaration:
				bindings = v.List
			case *ast.VariableStatement:
				bindings = v.List
			}
			if len(bindings) == 1 && bindings[0].Initializer == constructor {
				decl, ok := bindings[0].Target.(*ast.Identifier)
				if !ok || e.lexicalBindingAt(decl.Name.String(), int(decl.Idx0())) != b {
					return nil, false
				}
				allowed[int(decl.Idx0())] = true
				start = i
			}
			continue
		}
		if i-start > 64 {
			return nil, false
		}
		expr, ok := statement.(*ast.ExpressionStatement)
		if !ok {
			return nil, false
		}
		if id.Idx0() >= statement.Idx0() && id.Idx0() < statement.Idx1() {
			for _, index := range p.uses[b] {
				if !allowed[index] {
					return nil, false
				}
			}
			return calls, true
		}
		call, ok := expr.Expression.(*ast.CallExpression)
		if !ok {
			return nil, false
		}
		ref := receiver(call)
		if ref == nil || e.lexicalBindingAt(ref.Name.String(), int(ref.Idx0())) != b {
			return nil, false
		}
		allowed[int(ref.Idx0())] = true
		calls = append(calls, call)
	}
	return nil, false
}
