package parse

import (
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
)

type webpackLoaderProof struct {
	e                  *webpackScope
	parameters         map[*webpackScope]*webpackBinding
	fields             map[string]bool
	names              map[*webpackScope]string
	dispatched         map[string]bool
	direct, indirect   bool
	delegates, invalid bool
}

func webpackWithin(scope, parent *webpackScope) bool {
	for ; scope != nil; scope = scope.parent {
		if scope == parent {
			return true
		}
	}
	return false
}

// Verify the runtime actually relates publicPath and the filename function in
// its loader, directly or through webpack's e -> f.<handler> delegation.
func webpackLoaders(nodes []webpackScopedNode) map[*webpackBinding]*webpackLoaderProof {
	scopes := map[ast.Node]*webpackScope{}
	for _, node := range nodes {
		scopes[node.node] = node.scope
	}
	proofs := map[*webpackBinding]*webpackLoaderProof{}
	for _, item := range nodes {
		a, ok := item.node.(*ast.AssignExpression)
		if !ok {
			continue
		}
		id, field := webpackMember(a.Left)
		indirect := false
		if member, ok := a.Left.(*ast.DotExpression); ok && id == nil {
			if runtime, key := webpackMember(member.Left); runtime != nil && key == "f" {
				id, field, indirect = runtime, member.Identifier.Name.String(), true
			}
		}
		if id == nil || !indirect && field != "e" {
			continue
		}
		b := item.scope.resolve(id)
		if b == nil {
			continue
		}
		if proofs[b] == nil {
			proofs[b] = &webpackLoaderProof{parameters: map[*webpackScope]*webpackBinding{}, fields: map[string]bool{}, names: map[*webpackScope]string{}, dispatched: map[string]bool{}}
		}
		p := proofs[b]
		if p.fields[field] || a.Operator != token.ASSIGN {
			p.invalid = true
		}
		p.fields[field] = true
		var params *ast.ParameterList
		switch fn := a.Right.(type) {
		case *ast.FunctionLiteral:
			params = fn.ParameterList
		case *ast.ArrowFunctionLiteral:
			params = fn.ParameterList
		}
		if params == nil || len(params.List) == 0 {
			p.invalid = true
			continue
		}
		parameter, ok := params.List[0].Target.(*ast.Identifier)
		if !ok {
			p.invalid = true
			continue
		}
		scope := scopes[a.Right]
		p.parameters[scope] = scope.resolve(parameter)
		p.names[scope] = field
		if !indirect {
			p.e = scope
		}
	}
	keys := webpackEnumeratedKeys(nodes, scopes)
	for _, item := range nodes {
		if id, ok := item.node.(*ast.Identifier); ok && id.Name.String() == "arguments" {
			for _, p := range proofs {
				for scope := range p.parameters {
					if webpackWithin(item.scope, scope) {
						p.invalid = true
					}
				}
			}
		}
		if call, ok := item.node.(*ast.CallExpression); ok && len(call.ArgumentList) > 0 {
			b, field := webpackDelegate(call.Callee, item.scope, keys)
			if p := proofs[b]; p != nil && p.e != nil && webpackWithin(item.scope, p.e) {
				arg, literal := call.ArgumentList[0].(*ast.Identifier)
				param := p.parameters[p.e]
				if literal && param != nil && !param.invalid && param.declarations == 1 && item.scope.resolve(arg) == param {
					p.delegates = true
					p.dispatched[field] = true
				}
			}
		}
	}
	for _, item := range nodes {
		binary, ok := item.node.(*ast.BinaryExpression)
		if !ok || binary.Operator != token.PLUS {
			continue
		}
		left, key := webpackMember(binary.Left)
		call, ok := binary.Right.(*ast.CallExpression)
		if left == nil || key != "p" || !ok || len(call.ArgumentList) != 1 {
			continue
		}
		right, key := webpackMember(call.Callee)
		arg, ok := call.ArgumentList[0].(*ast.Identifier)
		b := item.scope.resolve(left)
		if right == nil || key != "u" || !ok || b != item.scope.resolve(right) {
			continue
		}
		if p := proofs[b]; p != nil {
			for scope, param := range p.parameters {
				if param != nil && !param.invalid && param.declarations == 1 && webpackWithin(item.scope, scope) && item.scope.resolve(arg) == param {
					if scope == p.e {
						p.direct = true
					} else if p.dispatched[p.names[scope]] || p.dispatched["*"] {
						p.indirect = true
					}
				}
			}
		}
	}
	return proofs
}
