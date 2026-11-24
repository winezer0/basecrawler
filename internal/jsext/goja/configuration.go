package goja

import "github.com/dop251/goja/ast"

func (e *extractor) stringLoaderConfiguration(object *ast.ObjectLiteral) bool {
	if _, ok := e.objField(object, "loader").(*ast.StringLiteral); !ok {
		return false
	}
	for _, key := range []string{"component", "element", "children", "method", "handler"} {
		if e.objField(object, key) != nil {
			return false
		}
	}
	return true
}
