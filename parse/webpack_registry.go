package parse

import (
	"sort"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
)

type webpackRegistryContext struct {
	nodes      []webpackScopedNode
	scopes     map[ast.Node]*webpackScope
	functions  map[*webpackBinding]ast.Expression
	registries map[*webpackBinding]string
	valid      bool
	limited    bool
}

func newWebpackRegistryContext(nodes []webpackScopedNode) *webpackRegistryContext {
	c := &webpackRegistryContext{nodes: nodes, scopes: map[ast.Node]*webpackScope{}, functions: map[*webpackBinding]ast.Expression{}, registries: map[*webpackBinding]string{}, valid: true}
	for _, item := range nodes {
		c.scopes[item.node] = item.scope
	}
	// Index bodies by source position so a large module table is visited
	// linearly, rather than scanning the entire AST once per module factory.
	sort.SliceStable(c.nodes, func(i, j int) bool { return c.nodes[i].node.Idx0() < c.nodes[j].node.Idx0() })
	for _, item := range nodes {
		switch n := item.node.(type) {
		case *ast.Binding:
			id, ok := n.Target.(*ast.Identifier)
			if !ok {
				continue
			}
			binding := item.scope.resolve(id)
			if webpackFunctionParameters(n.Initializer) != nil {
				c.functions[binding] = n.Initializer
			}
			if a, ok := n.Initializer.(*ast.AssignExpression); ok {
				if key := webpackRegistryInit(a, item.scope); key != "" {
					c.registries[binding] = key
				}
			}
		case *ast.FunctionDeclaration:
			if n.Function.Name != nil {
				c.functions[item.scope.resolve(n.Function.Name)] = n.Function
			}
		case *ast.AssignExpression:
			if id, key := webpackMember(n.Left); id != nil && webpackGlobalName(id.Name.String()) {
				if item.scope.resolve(id) != nil || key == "" || webpackRegistryInit(n, item.scope) == "" {
					c.valid = false
				}
			}
		case *ast.CallExpression:
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name.String() == "eval" {
				c.valid = false
			}
		}
	}
	return c
}

func webpackFunctionParameters(fn ast.Expression) *ast.ParameterList {
	switch fn := fn.(type) {
	case *ast.FunctionLiteral:
		return fn.ParameterList
	case *ast.ArrowFunctionLiteral:
		return fn.ParameterList
	}
	return nil
}

func webpackGlobalName(name string) bool {
	return name == "self" || name == "window" || name == "globalThis"
}

func webpackRegistryKey(expr ast.Expression, scope *webpackScope) string {
	id, key := webpackMember(expr)
	if id == nil || !webpackGlobalName(id.Name.String()) || scope.resolve(id) != nil || len(key) == 0 || len(key) > 200 {
		return ""
	}
	return key
}

func webpackRegistryInit(a *ast.AssignExpression, scope *webpackScope) string {
	if a.Operator != token.ASSIGN {
		return ""
	}
	key := webpackRegistryKey(a.Left, scope)
	or, ok := a.Right.(*ast.BinaryExpression)
	if key == "" || !ok || or.Operator != token.LOGICAL_OR || webpackRegistryKey(or.Left, scope) != key {
		return ""
	}
	array, ok := or.Right.(*ast.ArrayLiteral)
	if !ok || len(array.Value) != 0 {
		return ""
	}
	return key
}

func webpackBindingOf(expr ast.Expression, scope *webpackScope) *webpackBinding {
	id, ok := expr.(*ast.Identifier)
	if !ok {
		return nil
	}
	return scope.resolve(id)
}

func webpackUnique(b *webpackBinding) bool { return b != nil && !b.invalid && b.declarations == 1 }

func (c *webpackRegistryContext) parameter(fn ast.Expression, index int) *webpackBinding {
	p := webpackFunctionParameters(fn)
	if p == nil || p.Rest != nil || len(p.List) <= index || p.List[index].Initializer != nil {
		return nil
	}
	id, ok := p.List[index].Target.(*ast.Identifier)
	if !ok {
		return nil
	}
	b := c.scopes[fn].resolve(id)
	if !webpackUnique(b) {
		return nil
	}
	return b
}

// Runtime ownership is established by both module-table invocation and the
// registry callback's installation of factories and invocation of runtime(r).
// A matching global string alone is never sufficient.
func (c *webpackRegistryContext) runtimeKeys(runtime *webpackBinding) []string {
	fn := c.functions[runtime]
	if fn == nil {
		return nil
	}
	var modules *webpackBinding
	for _, item := range c.nodes {
		a, ok := item.node.(*ast.AssignExpression)
		if !ok {
			continue
		}
		id, key := webpackMember(a.Left)
		if id != nil && key == "m" && item.scope.resolve(id) == runtime {
			if modules != nil || a.Operator != token.ASSIGN {
				return nil
			}
			modules = webpackBindingOf(a.Right, item.scope)
		}
	}
	// The explicit r.m = table exposure is an alias, so the general binding
	// analyser marks table invalid. Ownership here is proved by that exposure
	// and the invocation relation, rather than treating it as a runtime object.
	if modules == nil || modules.declarations != 1 || c.reassigned(modules) {
		return nil
	}
	invokes := false
	for _, item := range c.nodes {
		call, ok := item.node.(*ast.CallExpression)
		if !ok || len(call.ArgumentList) != 3 || !webpackWithin(item.scope, c.scopes[fn]) {
			continue
		}
		member, ok := call.Callee.(*ast.BracketExpression)
		if ok && webpackBindingOf(member.Left, item.scope) == modules && webpackBindingOf(call.ArgumentList[2], item.scope) == runtime {
			invokes = true
		}
	}
	if !invokes {
		return nil
	}
	var keys []string
	for registry, key := range c.registries {
		if !webpackUnique(registry) || !c.registryUsesSafe(registry) {
			continue
		}
		var callback *webpackBinding
		pushes, iterations := 0, 0
		for _, item := range c.nodes {
			if a, ok := item.node.(*ast.AssignExpression); ok {
				id, field := webpackMember(a.Left)
				if id == nil || item.scope.resolve(id) != registry {
					continue
				}
				if field != "push" || a.Operator != token.ASSIGN {
					pushes += 2
					continue
				}
				pushes++
				bound, ok := a.Right.(*ast.CallExpression)
				if !ok || len(bound.ArgumentList) != 2 {
					continue
				}
				owner, field := webpackMember(bound.Callee)
				if owner == nil || field != "bind" {
					continue
				}
				if _, ok := bound.ArgumentList[0].(*ast.NullLiteral); !ok {
					continue
				}
				parent, ok := bound.ArgumentList[1].(*ast.CallExpression)
				if !ok || len(parent.ArgumentList) != 1 || webpackBindingOf(parent.ArgumentList[0], item.scope) != registry {
					continue
				}
				method, ok := parent.Callee.(*ast.DotExpression)
				if !ok || method.Identifier.Name.String() != "bind" {
					continue
				}
				global, field := webpackMember(method.Left)
				if global == nil || field != "push" || item.scope.resolve(global) != registry {
					continue
				}
				callback = item.scope.resolve(owner)
			}
		}
		if pushes != 1 || !webpackUnique(callback) {
			continue
		}
		for _, item := range c.nodes {
			call, ok := item.node.(*ast.CallExpression)
			if !ok || len(call.ArgumentList) != 1 {
				continue
			}
			id, field := webpackMember(call.Callee)
			if id == nil || field != "forEach" || item.scope.resolve(id) != registry {
				continue
			}
			bound, ok := call.ArgumentList[0].(*ast.CallExpression)
			if !ok || len(bound.ArgumentList) != 2 {
				continue
			}
			owner, field := webpackMember(bound.Callee)
			if owner != nil && field == "bind" && item.scope.resolve(owner) == callback {
				iterations++
			}
		}
		if iterations == 1 && c.callbackInstalls(c.functions[callback], runtime) {
			keys = append(keys, key)
		}
	}
	return keys
}

func (c *webpackRegistryContext) callbackInstalls(fn ast.Expression, runtime *webpackBinding) bool {
	params := webpackFunctionParameters(fn)
	if params == nil || len(params.List) != 2 {
		return false
	}
	data := webpackBindingOf(params.List[1].Target, c.scopes[fn])
	if data == nil || data.declarations != 1 || c.reassigned(data) {
		return false
	}
	var factories, entry *webpackBinding
	for _, item := range c.nodes {
		binding, ok := item.node.(*ast.Binding)
		if !ok || webpackBindingOf(binding.Initializer, item.scope) != data {
			continue
		}
		pattern, ok := binding.Target.(*ast.ArrayPattern)
		if !ok || pattern.Rest != nil || len(pattern.Elements) != 3 {
			continue
		}
		factories = webpackBindingOf(pattern.Elements[1], item.scope)
		entry = webpackBindingOf(pattern.Elements[2], item.scope)
	}
	if !webpackUnique(factories) || !webpackUnique(entry) {
		return false
	}
	installs, starts := false, false
	for _, item := range c.nodes {
		if !webpackWithin(item.scope, c.scopes[fn]) {
			continue
		}
		if call, ok := item.node.(*ast.CallExpression); ok && webpackBindingOf(call.Callee, item.scope) == entry && len(call.ArgumentList) == 1 && webpackBindingOf(call.ArgumentList[0], item.scope) == runtime {
			starts = true
		}
		a, ok := item.node.(*ast.AssignExpression)
		if !ok || a.Operator != token.ASSIGN {
			continue
		}
		left, lok := a.Left.(*ast.BracketExpression)
		right, rok := a.Right.(*ast.BracketExpression)
		if !lok || !rok {
			continue
		}
		owner, field := webpackMember(left.Left)
		index := webpackBindingOf(left.Member, item.scope)
		if owner != nil && field == "m" && item.scope.resolve(owner) == runtime && webpackBindingOf(right.Left, item.scope) == factories && index != nil && index == webpackBindingOf(right.Member, item.scope) {
			installs = true
		}
	}
	return installs && starts
}

func (c *webpackRegistryContext) reassigned(binding *webpackBinding) bool {
	for _, item := range c.nodes {
		switch n := item.node.(type) {
		case *ast.AssignExpression:
			if webpackBindingOf(n.Left, item.scope) == binding {
				return true
			}
		case *ast.UnaryExpression:
			if (n.Operator == token.DELETE || n.Operator == token.INCREMENT || n.Operator == token.DECREMENT) && webpackBindingOf(n.Operand, item.scope) == binding {
				return true
			}
		}
	}
	return false
}

func (c *webpackRegistryContext) registryUsesSafe(registry *webpackBinding) bool {
	for _, item := range c.nodes {
		call, ok := item.node.(*ast.CallExpression)
		if !ok {
			continue
		}
		owner, field := webpackMember(call.Callee)
		if owner != nil && item.scope.resolve(owner) == registry && field != "forEach" {
			return false
		}
		for _, arg := range call.ArgumentList {
			if webpackBindingOf(arg, item.scope) != registry {
				continue
			}
			method, ok := call.Callee.(*ast.DotExpression)
			if !ok || method.Identifier.Name.String() != "bind" {
				return false
			}
			owner, field := webpackMember(method.Left)
			if owner == nil || field != "push" || item.scope.resolve(owner) != registry {
				return false
			}
		}
	}
	return true
}

func (c *webpackRegistryContext) registration(call *ast.CallExpression, scope *webpackScope) (string, *ast.ArrayLiteral) {
	method, ok := call.Callee.(*ast.DotExpression)
	if !ok || method.Identifier.Name.String() != "push" || len(call.ArgumentList) != 1 {
		return "", nil
	}
	assignment, ok := method.Left.(*ast.AssignExpression)
	if !ok {
		return "", nil
	}
	key := webpackRegistryInit(assignment, scope)
	payload, ok := call.ArgumentList[0].(*ast.ArrayLiteral)
	if key == "" || !ok || len(payload.Value) < 2 || len(payload.Value) > 3 {
		return "", nil
	}
	return key, payload
}

func (c *webpackRegistryContext) factoryIDs(payload *ast.ArrayLiteral) (map[string]bool, bool) {
	ids := map[string]bool{}
	table, ok := payload.Value[1].(*ast.ObjectLiteral)
	if !ok {
		return nil, false
	}
	var functions []ast.Expression
	for _, property := range table.Value {
		p, ok := property.(*ast.PropertyKeyed)
		if !ok || p.Computed || p.Kind != ast.PropertyKindValue {
			return nil, false
		}
		functions = append(functions, p.Value)
	}
	for _, fn := range functions {
		if !c.functionIDs(fn, 2, ids) {
			return nil, false
		}
	}
	if len(payload.Value) == 3 && !c.functionIDs(payload.Value[2], 0, ids) {
		return nil, false
	}
	return ids, true
}

func (c *webpackRegistryContext) functionIDs(fn ast.Expression, index int, ids map[string]bool) bool {
	params := webpackFunctionParameters(fn)
	if params == nil {
		return false
	}
	if len(params.List) <= index {
		return true
	}
	runtime := c.parameter(fn, index)
	if runtime == nil {
		return false
	}
	for _, item := range c.functionNodes(fn) {
		if !webpackWithin(item.scope, c.scopes[fn]) {
			continue
		}
		if assignment, ok := item.node.(*ast.AssignExpression); ok {
			owner, field := webpackMember(assignment.Left)
			if owner != nil && item.scope.resolve(owner) == runtime && field != "s" {
				return false
			}
		}
		call, ok := item.node.(*ast.CallExpression)
		if !ok {
			continue
		}
		owner, field := webpackMember(call.Callee)
		if owner != nil && item.scope.resolve(owner) == runtime && field == "e" && len(call.ArgumentList) == 1 {
			if id, ok := webpackLiteralID(call.ArgumentList[0]); ok {
				ids[id] = true
			}
		}
		for _, arg := range call.ArgumentList {
			if webpackBindingOf(arg, item.scope) == runtime && !(owner != nil && field == "bind" && item.scope.resolve(owner) == runtime) {
				return false
			}
		}
		if len(ids) > 256 {
			c.limited = true
			return false
		}
	}
	return true
}

func (c *webpackRegistryContext) functionNodes(fn ast.Expression) []webpackScopedNode {
	start := sort.Search(len(c.nodes), func(i int) bool { return c.nodes[i].node.Idx0() >= fn.Idx0() })
	end := sort.Search(len(c.nodes), func(i int) bool { return c.nodes[i].node.Idx0() >= fn.Idx1() })
	return c.nodes[start:end]
}
