package goja

import (
	"strings"

	"github.com/dop251/goja/ast"

	"github.com/winezer0/basecrawler/internal/jsext"
)

func fetchLike(name string) bool {
	switch strings.ToLower(name) {
	case "fetch", "$fetch", "ofetch", "usefetch":
		return true
	}
	return false
}
func (e *extractor) fetchOptionsSafe(value ast.Expression) bool {
	object, ok := e.objectLiteral(value).(*ast.ObjectLiteral)
	if !ok {
		return false
	}
	method := e.objField(object, "method")
	if method == nil {
		return true
	}
	s, ok := method.(*ast.StringLiteral)
	return ok && jsext.IsHTTPVerb(s.Value.String())
}
func (e *extractor) invalidateObjectAliases(root ast.Node) {
	invalidate := func(value ast.Expression) {
		if id := rootIdentifier(value); id != nil {
			if b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0())); b != nil {
				b.invalid = true
			}
		}
	}
	walk(root, func(n any) {
		switch value := n.(type) {
		case *ast.UnaryExpression:
			if value.Operator.String() == "delete" {
				invalidate(value.Operand)
			}
		case *ast.CallExpression:
			obj, name := calleeOf(value.Callee)
			switch name {
			case "assign", "defineProperty", "defineProperties", "setPrototypeOf":
				if obj == "Object" && len(value.ArgumentList) > 0 {
					invalidate(value.ArgumentList[0])
				}
			case "set", "add", "delete", "clear", "push", "pop", "shift", "unshift", "splice", "sort", "reverse", "fill", "copyWithin":
				if member, ok := value.Callee.(*ast.DotExpression); ok {
					invalidate(member.Left)
				}
			}
		}
	})
	for pass := 0; pass < 32; pass++ {
		changed := false
		for _, scope := range e.lexicalScopes {
			for _, binding := range scope.bindings {
				if id, ok := binding.init.(*ast.Identifier); ok {
					other := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
					if other != nil && (binding.invalid || other.invalid) && (!binding.invalid || !other.invalid) {
						binding.invalid = true
						other.invalid = true
						changed = true
					}
				}
			}
		}
		if !changed {
			break
		}
	}
}
