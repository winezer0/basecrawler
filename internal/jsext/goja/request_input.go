package goja

import (
	"github.com/dop251/goja/ast"
	"strings"
)

func (e *extractor) staticRequestInput(call *ast.CallExpression) *ast.NewExpression {
	if e.damaged["Request"] || e.damaged["fetch"] {
		return nil
	}
	if id, ok := call.Callee.(*ast.Identifier); ok && e.lexicalBindingAt(id.Name.String(), int(id.Idx0())) != nil {
		return nil
	}
	value := call.ArgumentList[0]
	if id, ok := value.(*ast.Identifier); ok {
		b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
		if b == nil || b.invalid || b.index >= int(id.Idx0()) || e.damaged[id.Name.String()] || e.lexicalScopeAt(b.index) != e.lexicalScopeAt(int(id.Idx0())) {
			return nil
		}
		// Only a directly constructed, unescaped local Request is supported.
		if _, ok := b.init.(*ast.NewExpression); !ok {
			return nil
		}
		for _, index := range e.indexLocalRequests().uses[b] {
			if index != b.index && index != int(id.Idx0()) {
				return nil
			}
		}
		value = b.init
	}
	constructor, ok := value.(*ast.NewExpression)
	if !ok || len(constructor.ArgumentList) < 1 || len(constructor.ArgumentList) > 2 {
		return nil
	}
	id, ok := constructor.Callee.(*ast.Identifier)
	if !ok || id.Name.String() != "Request" || e.lexicalBindingAt("Request", int(id.Idx0())) != nil || e.indexLocalRequests().modified["Request"] {
		return nil
	}
	// A literal/constant URL prevents recursion through nested Request inputs.
	if raw, certain := e.eval(constructor.ArgumentList[0]); !certain || !urlLike(raw) {
		return nil
	}
	if len(constructor.ArgumentList) == 2 {
		options, ok := e.objectLiteral(constructor.ArgumentList[1]).(*ast.ObjectLiteral)
		if !ok {
			return nil
		}
		for _, property := range options.Value {
			p, ok := property.(*ast.PropertyKeyed)
			if !ok || p.Computed || p.Kind != ast.PropertyKindValue {
				return nil
			}
		}
		method := "GET"
		if value := e.objField(options, "method"); value != nil {
			literal, ok := value.(*ast.StringLiteral)
			if !ok {
				return nil
			}
			method = strings.ToUpper(literal.Value.String())
		}
		if method == "CONNECT" || method == "TRACE" || method == "TRACK" || ((method == "GET" || method == "HEAD") && e.objField(options, "body") != nil) {
			return nil
		}
	}
	return constructor
}
