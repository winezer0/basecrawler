package parse

import "github.com/dop251/goja/ast"

// A computed handler key must come from Object.keys(the same runtime.f), not
// an arbitrary loop variable or a different runtime's table.
func webpackEnumeratedKeys(nodes []webpackScopedNode, scopes map[ast.Node]*webpackScope) map[*webpackBinding]*webpackBinding {
	keys := map[*webpackBinding]*webpackBinding{}
	for _, item := range nodes {
		if assign, ok := item.node.(*ast.AssignExpression); ok {
			if id, ok := assign.Left.(*ast.Identifier); ok && id.Name.String() == "Object" && item.scope.resolve(id) == nil {
				return keys
			}
			if id, key := webpackMember(assign.Left); id != nil && id.Name.String() == "Object" && key == "keys" {
				return keys
			}
		}
	}
	for _, item := range nodes {
		call, ok := item.node.(*ast.CallExpression)
		if !ok || len(call.ArgumentList) == 0 {
			continue
		}
		method, ok := call.Callee.(*ast.DotExpression)
		if !ok {
			continue
		}
		index := 0
		switch method.Identifier.Name.String() {
		case "reduce":
			index = 1
		case "forEach":
		default:
			continue
		}
		input, ok := method.Left.(*ast.CallExpression)
		if !ok || len(input.ArgumentList) != 1 {
			continue
		}
		object, key := webpackMember(input.Callee)
		if object == nil || object.Name.String() != "Object" || key != "keys" || item.scope.resolve(object) != nil {
			continue
		}
		owner, key := webpackMember(input.ArgumentList[0])
		if owner == nil || key != "f" {
			continue
		}
		var params *ast.ParameterList
		switch fn := call.ArgumentList[0].(type) {
		case *ast.FunctionLiteral:
			params = fn.ParameterList
		case *ast.ArrowFunctionLiteral:
			params = fn.ParameterList
		}
		if params == nil || len(params.List) <= index {
			continue
		}
		id, ok := params.List[index].Target.(*ast.Identifier)
		if !ok {
			continue
		}
		scope := scopes[call.ArgumentList[0]]
		if param := scope.resolve(id); param != nil && !param.invalid && param.declarations == 1 {
			keys[param] = item.scope.resolve(owner)
		}
	}
	return keys
}

func webpackDelegate(expression ast.Expression, scope *webpackScope, keys map[*webpackBinding]*webpackBinding) (*webpackBinding, string) {
	var owner ast.Expression
	var field string
	switch node := expression.(type) {
	case *ast.DotExpression:
		owner, field = node.Left, node.Identifier.Name.String()
	case *ast.BracketExpression:
		owner = node.Left
		switch member := node.Member.(type) {
		case *ast.StringLiteral:
			field = member.Value.String()
		case *ast.Identifier:
			id, name := webpackMember(owner)
			if id != nil && name == "f" {
				b := scope.resolve(id)
				if b != nil && keys[scope.resolve(member)] == b {
					return b, "*"
				}
			}
			return nil, ""
		default:
			return nil, ""
		}
	default:
		return nil, ""
	}
	id, key := webpackMember(owner)
	if id == nil || key != "f" {
		return nil, ""
	}
	return scope.resolve(id), field
}
