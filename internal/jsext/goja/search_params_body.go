package goja

import (
	"github.com/dop251/goja/ast"

	"github.com/winezer0/basecrawler/internal/jsext"
)

// searchParamsBodyKeys reports declared body keys, never serialized values or
// execution evidence. Only an unshadowed constructor and an unchanged local
// record or a proven straight-line local builder are supported. Dynamic keys,
// spreads and custom serializers are not.
func (e *extractor) searchParamsBodyKeys(value ast.Expression) []string {
	if keys, ok := e.localSearchParamsKeys(value); ok {
		return keys
	}
	value = e.objectLiteral(value)
	if call, ok := value.(*ast.CallExpression); ok {
		member, ok := call.Callee.(*ast.DotExpression)
		if !ok || member.Identifier.Name.String() != "toString" || len(call.ArgumentList) != 0 {
			return nil
		}
		value = e.objectLiteral(member.Left)
	}
	constructor, ok := value.(*ast.NewExpression)
	if !ok || len(constructor.ArgumentList) != 1 {
		return nil
	}
	id, ok := constructor.Callee.(*ast.Identifier)
	if !ok || id.Name.String() != "URLSearchParams" || e.damaged["URLSearchParams"] || e.lexicalBindingAt("URLSearchParams", int(id.Idx0())) != nil {
		return nil
	}
	record, ok := e.objectLiteral(constructor.ArgumentList[0]).(*ast.ObjectLiteral)
	if !ok {
		return nil
	}
	var keys []string
	for _, property := range record.Value {
		switch p := property.(type) {
		case *ast.PropertyKeyed:
			if p.Computed || p.Kind != ast.PropertyKindValue {
				return nil
			}
			key := keyName(p.Key)
			if key == "" {
				return nil
			}
			if key == "__proto__" {
				continue // A non-computed prototype setter is not an own field.
			}
			keys = jsext.AddParam(keys, key)
		case *ast.PropertyShort:
			keys = jsext.AddParam(keys, p.Name.Name.String())
		default:
			return nil
		}
	}
	return keys
}
