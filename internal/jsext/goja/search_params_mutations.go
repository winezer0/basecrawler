package goja

import (
	"github.com/dop251/goja/ast"
	"github.com/winezer0/basecrawler/internal/jsext"
)

// Prove one straight-line local builder and one body use. Escapes, aliases,
// branches, additional uses and unknown coercions remain unproven.
func (e *extractor) localSearchParamsKeys(value ast.Expression) ([]string, bool) {
	if call, ok := value.(*ast.CallExpression); ok {
		m, ok := call.Callee.(*ast.DotExpression)
		if !ok || m.Identifier.Name.String() != "toString" || len(call.ArgumentList) != 0 {
			return nil, false
		}
		value = m.Left
	}
	id, ok := value.(*ast.Identifier)
	if !ok {
		return nil, false
	}
	b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
	if b == nil || e.damaged[id.Name.String()] || b.index >= int(id.Idx0()) {
		return nil, false
	}
	constructor, ok := b.init.(*ast.NewExpression)
	if !ok || len(constructor.ArgumentList) != 0 {
		return nil, false
	}
	name, ok := constructor.Callee.(*ast.Identifier)
	if !ok || name.Name.String() != "URLSearchParams" || e.damaged["URLSearchParams"] || e.lexicalBindingAt("URLSearchParams", int(name.Idx0())) != nil {
		return nil, false
	}
	p := e.indexLocalRequests()
	if p.modified["URLSearchParams"] {
		return nil, false
	}
	calls, ok := e.localBuilderCalls(id, constructor, func(call *ast.CallExpression) *ast.Identifier {
		member, ok := call.Callee.(*ast.DotExpression)
		if !ok || (member.Identifier.Name.String() != "set" && member.Identifier.Name.String() != "append") {
			return nil
		}
		receiver, _ := member.Left.(*ast.Identifier)
		return receiver
	})
	if !ok {
		return nil, false
	}
	var keys []string
	for _, call := range calls {
		if len(call.ArgumentList) != 2 {
			return nil, false
		}
		key, ok := call.ArgumentList[0].(*ast.StringLiteral)
		if !ok {
			return nil, false
		}
		switch call.ArgumentList[1].(type) {
		case *ast.StringLiteral, *ast.NumberLiteral, *ast.BooleanLiteral, *ast.NullLiteral:
		default:
			return nil, false
		}
		keys = jsext.AddParam(keys, key.Value.String())
	}
	return keys, true
}
